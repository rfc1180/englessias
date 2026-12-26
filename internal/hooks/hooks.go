// Package hooks provides the fail-open stdin/stdout JSON pre-prompt hook runtime,
// session receipt deduplication, and compact metrics.jsonl telemetry.
package hooks

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/lexicon"
	"github.com/rfc1180/englessias/internal/linguistics"
	"github.com/rfc1180/englessias/internal/matcher"
	"github.com/rfc1180/englessias/internal/privacy"
)

const (
	maxReceiptFiles = 200
	metricsMaxBytes = 5 * 1024 * 1024
	metricsKeepRows = 10000
)

// ResolveResult captures the outcome of resolving a single user prompt.
type ResolveResult struct {
	Stage             string               `json:"stage"`
	LatencyMS         float64              `json:"latency_ms"`
	HintsCount        int                  `json:"hints_count"`
	SoftHits          int                  `json:"soft_hits"`
	ApproxHintTokens  int                  `json:"approx_hint_tokens"`
	MatchTypes        []string             `json:"match_types"`
	MatchedTerms      []string             `json:"matched_terms"`
	Matches           []string             `json:"matches,omitempty"`
	AdditionalContext string               `json:"additional_context"`
	MemoryAction      string               `json:"memory_action,omitempty"`
	Trace             []matcher.MatchTrace `json:"trace,omitempty"`
}

// EstimateTokens computes a script-aware token estimate (~2 chars/tok Cyrillic, ~4 chars/tok Latin/ASCII).
func EstimateTokens(text string) int {
	if text == "" {
		return 0
	}
	cyr, total := 0, 0
	for _, r := range text {
		total++
		if r >= 0x0400 && r <= 0x04FF {
			cyr++
		}
	}
	return max(1, int(math.Round(float64(cyr)/2.0+float64(total-cyr)/4.0)))
}

func elapsedMS(t0 time.Time) float64 {
	return math.Round(float64(time.Since(t0).Microseconds())/100.0) / 10.0
}

func emptyResult(stage string, t0 time.Time) ResolveResult {
	return ResolveResult{Stage: stage, LatencyMS: elapsedMS(t0), MatchTypes: []string{}, MatchedTerms: []string{}}
}

// ResolvePrompt runs Stage-1 offline resolution with session dedup and optional telemetry.
func ResolvePrompt(prompt, sessionID string, invocationNum int, base string, recordMetrics bool) ResolveResult {
	return resolvePrompt(prompt, sessionID, invocationNum, base, recordMetrics, false, "resolve")
}

// ResolvePromptExplain runs Stage-1 offline resolution and optionally attaches matcher trace details.
func ResolvePromptExplain(prompt, sessionID string, invocationNum int, base string, recordMetrics, explain bool) ResolveResult {
	return resolvePrompt(prompt, sessionID, invocationNum, base, recordMetrics, explain, "resolve")
}

// ResolvePromptStateless runs 100% offline, read-only Stage-1 resolution against an already-built Matcher
// without touching metrics.jsonl, receipts, matcher.cache, or inline memory state.
func ResolvePromptStateless(prompt string, m *matcher.Matcher, maxHints, maxChars int) ResolveResult {
	t0 := time.Now()
	prompt = stripServiceBlocks(prompt)
	if strings.TrimSpace(prompt) == "" {
		return emptyResult("noop", t0)
	}
	if privacy.IsOptOut(prompt) {
		return emptyResult("opt_out", t0)
	}
	if maxHints < 1 {
		maxHints = 3
	}
	if maxChars < 80 {
		maxChars = 650
	}
	rawHits := m.MatchPrompt(prompt, maxHints+4)
	candidates := selectTopCandidates(rawHits, maxHints)
	for i := range candidates {
		if ref := candidates[i].Entry.Ref; ref != "" && !isUsableRef(ref) {
			candidates[i].Entry.Ref = ""
		}
	}
	hintText, emitted := matcher.FormatHintsWithEmitted(candidates, maxChars)
	stage := "noop"
	if len(emitted) > 0 {
		stage = "stage1_hit"
	}
	mtSet, terms, matches, softCount := make(map[string]bool, len(emitted)), make([]string, 0, len(emitted)), make([]string, 0, len(emitted)), 0
	for _, h := range emitted {
		mtSet[h.MatchType], terms = true, append(terms, h.Entry.Term)
		matches = append(matches, sanitizeMatchToken(h.MatchedToken)+"->"+h.Entry.Term+"("+h.MatchType+")")
		if h.Soft {
			softCount++
		}
	}
	matchTypes := make([]string, 0, len(mtSet))
	for mt := range mtSet {
		matchTypes = append(matchTypes, mt)
	}
	slices.Sort(matchTypes)
	return ResolveResult{
		Stage: stage, LatencyMS: elapsedMS(t0), HintsCount: len(emitted), SoftHits: softCount,
		ApproxHintTokens: EstimateTokens(hintText), MatchTypes: matchTypes, MatchedTerms: terms,
		Matches: matches, AdditionalContext: hintText,
	}
}

func sanitizeMatchToken(raw string) string {
	tok := strings.Join(strings.Fields(raw), " ")
	if tok == "" {
		return "?"
	}
	if privacy.ContainsSensitiveData(tok) {
		return "<redacted>"
	}
	if r := []rune(tok); len(r) > 32 {
		return string(r[:32])
	}
	return tok
}

func resolvePrompt(prompt, sessionID string, invocationNum int, base string, recordMetrics, explain bool, agent string) ResolveResult {
	t0 := time.Now()
	if invocationNum > 0 {
		return emptyResult("fast_inv", t0)
	}
	root := config.ResolveBase(base)
	cfg, _ := config.Load(root, false)
	if isAutomatedPrompt(prompt) {
		return finish(emptyResult("skip_robot", t0), agent, root, recordMetrics)
	}
	prompt = stripServiceBlocks(prompt)
	if strings.TrimSpace(prompt) == "" {
		return finish(emptyResult("noop", t0), agent, root, recordMetrics)
	}
	if privacy.IsOptOut(prompt) {
		return finish(emptyResult("opt_out", t0), agent, root, recordMetrics)
	}
	if hasSkipPrefix(prompt, cfg.SkipPrefixes) {
		return finish(emptyResult("skip_robot", t0), agent, root, recordMetrics)
	}

	var memAction, justRememberedKey string
	if cfg.AllowInlineMemory {
		if action, alias, meaning, ok := lexicon.ParseChatMemoryCommand(prompt); ok {
			if action == "remember" {
				if saved, err := lexicon.Remember(alias, meaning, nil, nil, nil, "chat", root); err == nil {
					memAction, justRememberedKey = "remembered:"+alias, linguistics.NormalizeText(saved.Term)
				}
			} else if action == "forget" {
				if removed, err := lexicon.Forget(alias, root); err == nil && removed {
					memAction = "forgotten:" + alias
				}
			}
		}
	}

	maxHints, maxChars := max(1, cfg.MaxHintsPerPrompt), cfg.MaxHintChars
	if maxChars < 80 {
		maxChars = 650
	}
	seenKeys := loadSessionSeenKeys(root, sessionID)
	var promptKey string
	if sessionID != "" && memAction == "" {
		sum := sha256.Sum256([]byte(strings.TrimSpace(prompt)))
		promptKey = "__prompt:" + hex.EncodeToString(sum[:8])
		if seenKeys[promptKey] {
			return finish(emptyResult("dedup_skip", t0), agent, root, recordMetrics)
		}
	}
	lexPath := lexicon.Path(root)
	cachePath := filepath.Join(config.ResolveBase(root), "matcher.cache")
	m := matcher.LoadOrBuild(lexPath, cachePath, cfg.Languages, func() ([]lexicon.TermEntry, error) {
		return lexicon.Load(root, false)
	})
	var rawHits []matcher.MatchHit
	var traces []matcher.MatchTrace
	if explain {
		rawHits, traces = m.MatchPromptExplain(prompt, maxHints+len(seenKeys))
	} else {
		rawHits = m.MatchPrompt(prompt, maxHints+len(seenKeys))
	}
	if justRememberedKey != "" {
		rawHits = slices.DeleteFunc(rawHits, func(h matcher.MatchHit) bool {
			return linguistics.NormalizeText(h.Entry.Term) == justRememberedKey
		})
	}
	s1Hits := make([]matcher.MatchHit, 0, len(rawHits))
	for _, h := range rawHits {
		if !seenKeys[linguistics.NormalizeText(h.Entry.Term)] {
			s1Hits = append(s1Hits, h)
		}
	}
	candidates := selectTopCandidates(s1Hits, maxHints)
	for i := range candidates {
		if ref := candidates[i].Entry.Ref; ref != "" && !isUsableRef(ref) {
			candidates[i].Entry.Ref = ""
		}
	}
	hintText, emitted := matcher.FormatHintsWithEmitted(candidates, maxChars)
	if sessionID != "" && len(emitted) > 0 {
		keys := make([]string, 0, len(emitted)+1)
		for _, h := range emitted {
			keys = append(keys, linguistics.NormalizeText(h.Entry.Term))
		}
		if promptKey != "" && len(emitted) == len(s1Hits) {
			keys = append(keys, promptKey)
		}
		persistSessionKeys(root, sessionID, keys)
	}

	stage := "noop"
	if len(emitted) > 0 {
		stage = "stage1_hit"
	} else if len(rawHits) > 0 && len(s1Hits) == 0 {
		stage = "dedup_skip"
	}

	mtSet, terms, matches, softCount := make(map[string]bool, len(emitted)), make([]string, 0, len(emitted)), make([]string, 0, len(emitted)), 0
	for _, h := range emitted {
		mtSet[h.MatchType], terms = true, append(terms, h.Entry.Term)
		matches = append(matches, sanitizeMatchToken(h.MatchedToken)+"->"+h.Entry.Term+"("+h.MatchType+")")
		if h.Soft {
			softCount++
		}
	}
	matchTypes := make([]string, 0, len(mtSet))
	for mt := range mtSet {
		matchTypes = append(matchTypes, mt)
	}
	slices.Sort(matchTypes)

	return finish(ResolveResult{
		Stage: stage, LatencyMS: elapsedMS(t0), HintsCount: len(emitted), SoftHits: softCount,
		ApproxHintTokens: EstimateTokens(hintText), MatchTypes: matchTypes, MatchedTerms: terms,
		Matches: matches, AdditionalContext: hintText, MemoryAction: memAction, Trace: traces,
	}, agent, root, recordMetrics)
}

func isUsableRef(ref string) bool {
	valid, err := lexicon.ValidateRef(ref)
	if err != nil || valid == "" {
		return false
	}
	if lexicon.IsRemoteRef(valid) {
		return true // strictly offline: zero network calls
	}
	expanded := strings.TrimSpace(config.ExpandHome(valid))
	if expanded == "" {
		return false
	}
	_, err = os.Stat(expanded)
	return err == nil
}

func receiptPath(root, sessionID string) string {
	sum := sha256.Sum256([]byte(sessionID))
	return filepath.Join(root, "receipts", hex.EncodeToString(sum[:])[:16]+".txt")
}

func selectTopCandidates(hits []matcher.MatchHit, maxHints int) []matcher.MatchHit {
	if len(hits) == 0 || maxHints <= 0 {
		return nil
	}
	hasNonPhrase := slices.ContainsFunc(hits, func(h matcher.MatchHit) bool {
		return lexicon.EffectiveKind(h.Entry.Kind) != "phrase"
	})
	out := make([]matcher.MatchHit, 0, min(len(hits), maxHints))
	phrases := 0
	for _, h := range hits {
		if len(out) >= maxHints {
			break
		}
		if lexicon.EffectiveKind(h.Entry.Kind) == "phrase" {
			if hasNonPhrase && phrases >= 1 {
				continue
			}
			phrases++
		}
		out = append(out, h)
	}
	return out
}

func loadSessionSeenKeys(root, sessionID string) map[string]bool {
	if sessionID == "" {
		return nil
	}
	raw, err := os.ReadFile(receiptPath(root, sessionID))
	if err != nil {
		return nil
	}
	seen := make(map[string]bool)
	for _, line := range strings.Split(string(raw), "\n") {
		if k := strings.TrimSpace(line); k != "" {
			seen[k] = true
		}
	}
	return seen
}

func persistSessionKeys(root, sessionID string, newKeys []string) {
	var b strings.Builder
	seen := make(map[string]bool, len(newKeys))
	for _, k := range newKeys {
		if !seen[k] {
			seen[k] = true
			b.WriteString(k + "\n")
		}
	}
	rp := receiptPath(root, sessionID)
	if config.AppendFile(rp, []byte(b.String()), 0o600) == nil {
		if base := filepath.Base(rp); len(base) > 0 && base[0] == '0' {
			pruneReceipts(filepath.Dir(rp), maxReceiptFiles)
		}
	}
}

func pruneReceipts(rDir string, maxFiles int) {
	entries, err := os.ReadDir(rDir)
	if err != nil || len(entries) <= maxFiles+40 {
		return
	}
	type fileMtime struct {
		path  string
		mtime time.Time
	}
	var files []fileMtime
	for _, de := range entries {
		if info, err := de.Info(); err == nil && !de.IsDir() && strings.HasSuffix(de.Name(), ".txt") {
			files = append(files, fileMtime{filepath.Join(rDir, de.Name()), info.ModTime()})
		}
	}
	if len(files) <= maxFiles {
		return
	}
	slices.SortFunc(files, func(a, b fileMtime) int { return a.mtime.Compare(b.mtime) })
	for _, old := range files[:len(files)-maxFiles] {
		_ = os.Remove(old.path)
	}
}

// MaybeRotateMetrics keeps metrics.jsonl bounded under 5 MB (retaining last 10,000 lines).
func MaybeRotateMetrics(mpath string) {
	if info, err := os.Stat(mpath); err != nil || info.Size() <= metricsMaxBytes {
		return
	}
	if raw, err := os.ReadFile(mpath); err == nil {
		lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
		if len(lines) > metricsKeepRows {
			lines = lines[len(lines)-metricsKeepRows:]
		}
		if len(lines) > 0 {
			_ = config.AtomicWriteFile(mpath, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
		}
	}
}

type metricsRow struct {
	TS         string   `json:"ts"`
	Stage      string   `json:"stage"`
	Agent      string   `json:"agent,omitempty"`
	MS         float64  `json:"ms"`
	HintsN     int      `json:"hints_n"`
	SoftHits   int      `json:"soft_hits"`
	HintTokens int      `json:"hint_tokens"`
	MatchTypes []string `json:"match_types"`
	Terms      []string `json:"terms"`
	Matches    []string `json:"matches,omitempty"`
}

func finish(res ResolveResult, agent, root string, recordMetrics bool) ResolveResult {
	if !recordMetrics {
		return res
	}
	if _, err := config.EnsureDataDir(root); err != nil {
		return res
	}
	mpath := filepath.Join(root, "metrics.jsonl")
	MaybeRotateMetrics(mpath)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(metricsRow{
		TS: time.Now().UTC().Format("2006-01-02T15:04:05Z"), Stage: res.Stage, Agent: agent, MS: res.LatencyMS,
		HintsN: res.HintsCount, SoftHits: res.SoftHits, HintTokens: res.ApproxHintTokens,
		MatchTypes: res.MatchTypes, Terms: res.MatchedTerms, Matches: res.Matches,
	}); err == nil {
		_ = config.AppendFile(mpath, buf.Bytes(), 0o600)
	}
	return res
}

// ---- Fail-open stdin/stdout JSON hook protocol ----

var (
	containerKeys = strings.Fields("request data event payload hookInput tool_info toolInfo userPromptSubmit")
	sessionKeys   = strings.Fields("session_id conversation_id thread_id chat_id trajectory_id task_id sessionId conversationId threadId chatId trajectoryId taskId")
	promptKeys    = strings.Fields("prompt user_prompt userPrompt lastUserInput last_user_input input message text")
	eventNameKeys = strings.Fields("hook_event_name hookEventName event_name eventName agent_action_name agentActionName hook_name hookName")
	nestedTxtKeys = strings.Fields("content text prompt user_prompt userPrompt lastUserInput last_user_input message input")
	skipBoolKeys  = strings.Fields("is_background_agent isBackgroundAgent is_subagent isSubagent")
	skipIDKeys    = strings.Fields("parent_agent_id parentAgentId subagent_id subagentId parentConversationId parent_conversation_id")

	serviceBlockTags = []string{
		"system-reminder",
		"task-notification",
		"side-sessions-event",
		"ci-monitor-event",
		"local-command-stdout",
		"local-command-stderr",
		"local-command-caveat",
		"command-name",
		"command-message",
		"bash-input",
		"bash-stdout",
		"bash-stderr",
	}

	automatedPromptPrefixes = []string{
		"<system_message>",
		"<task-notification>",
		"<subagent>",
		"<subagent_",
		"<background_task>",
		"<background-task>",
		"<classifier>",
		"[system notification",
		"[request interrupted by user",
		"this session is being continued from a previous conversation",
		"base directory for this skill:",
		"[message] ",
		"[subagent]",
		"[background]",
		"[automated]",
		"[classifier]",
		"you are a classifier",
		"you are a prompt classifier",
		"you are a topic classifier",
		"analyze if this message indicates a new conversation topic",
		"please write a 5-10 word title",
	}
)

func collectContainers(payload map[string]any) []map[string]any {
	boxes := []map[string]any{payload}
	for _, k := range containerKeys {
		if sub, ok := payload[k].(map[string]any); ok && sub != nil {
			boxes = append(boxes, sub)
		}
	}
	return boxes
}

func safeInt(val any) int {
	switch v := val.(type) {
	case int:
		return v
	case float64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	}
	return 0
}

func extractTextValue(val any, depth int) string {
	if depth > 4 || val == nil {
		return ""
	}
	switch v := val.(type) {
	case string:
		return strings.TrimSpace(v)
	case []any:
		var parts []string
		for _, item := range v {
			switch elem := item.(type) {
			case string:
				if s := strings.TrimSpace(elem); s != "" {
					parts = append(parts, s)
				}
			case map[string]any:
				bt := strings.ToLower(trimStrVal(elem["type"]))
				if bt != "" && bt != "text" && bt != "input_text" && bt != "output_text" {
					continue
				}
				for _, k := range []string{"text", "input_text", "content"} {
					if elem[k] != nil {
						if s := extractTextValue(elem[k], depth+1); s != "" {
							parts = append(parts, s)
						}
						break
					}
				}
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	case map[string]any:
		for _, k := range nestedTxtKeys {
			if s := extractTextValue(v[k], depth+1); s != "" {
				return s
			}
		}
	}
	return ""
}

func findFirst(boxes []map[string]any, keys []string, extract func(any) string) string {
	for _, box := range boxes {
		for _, k := range keys {
			if v := box[k]; v != nil {
				if s := extract(v); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

func trimStrVal(v any) string { s, _ := v.(string); return strings.TrimSpace(s) }

func isTruthy(val any) bool {
	switch v := val.(type) {
	case bool:
		return v
	case int:
		return v != 0
	case float64:
		return v != 0
	case json.Number:
		n, err := v.Int64()
		return err == nil && n != 0
	case string:
		s := strings.ToLower(strings.TrimSpace(v))
		return s == "true" || s == "1" || s == "yes"
	}
	return false
}

// stripServiceBlocks removes harness-injected XML service blocks (e.g. <system-reminder>,
// <task-notification>, <local-command-stdout>) without regex compilation overhead.
func stripServiceBlocks(s string) string {
	if !strings.ContainsRune(s, '<') {
		return s
	}
	cur := s
	for _, tag := range serviceBlockTags {
		openPrefix := "<" + tag
		closeTag := "</" + tag + ">"
		searchFrom := 0
		for searchFrom < len(cur) {
			low := strings.ToLower(cur)
			rel := strings.Index(low[searchFrom:], openPrefix)
			if rel < 0 {
				break
			}
			idx := searchFrom + rel
			afterOpen := idx + len(openPrefix)
			if afterOpen < len(cur) {
				ch := cur[afterOpen]
				if ch != '>' && ch != ' ' && ch != '\t' && ch != '\n' && ch != '\r' && ch != '/' {
					searchFrom = afterOpen
					continue
				}
			}
			gt := strings.IndexByte(cur[afterOpen:], '>')
			if gt < 0 {
				break
			}
			end := strings.Index(low[afterOpen+gt+1:], closeTag)
			if end < 0 {
				cur = strings.TrimSpace(cur[:idx])
				break
			}
			cutEnd := afterOpen + gt + 1 + end + len(closeTag)
			cur = cur[:idx] + " " + cur[cutEnd:]
			searchFrom = idx
		}
	}
	return strings.TrimSpace(cur)
}

func unwrapUserRequest(s string) string {
	const openTag, closeTag = "<USER_REQUEST>", "</USER_REQUEST>"
	if !strings.Contains(s, openTag) {
		return s
	}
	var parts []string
	for rest := s; ; {
		_, after, ok := strings.Cut(rest, openTag)
		if !ok {
			break
		}
		inner, tail, ok2 := strings.Cut(after, closeTag)
		if !ok2 {
			if t := strings.TrimSpace(after); t != "" {
				parts = append(parts, t)
			}
			break
		}
		if t := strings.TrimSpace(inner); t != "" {
			parts = append(parts, t)
		}
		rest = tail
	}
	return strings.Join(parts, "\n")
}

// hasSkipPrefix reports whether prompt opens like one of the user's own scheduled robots (config "skip_prefixes").
func hasSkipPrefix(prompt string, prefixes []string) bool {
	low := strings.ToLower(strings.TrimSpace(prompt))
	for _, p := range prefixes {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" && strings.HasPrefix(low, p) {
			return true
		}
	}
	return false
}

func isAutomatedPrompt(prompt string) bool {
	low := strings.ToLower(strings.TrimSpace(prompt))
	if low == "" {
		return false
	}
	for _, pref := range automatedPromptPrefixes {
		if strings.HasPrefix(low, pref) {
			return true
		}
	}
	return false
}

func isAntigravityPayload(payload map[string]any) bool {
	if payload == nil {
		return false
	}
	if strings.EqualFold(ExtractHookEventName(payload), "PreInvocation") {
		return true
	}
	for _, box := range collectContainers(payload) {
		if box["lastUserInput"] != nil || box["last_user_input"] != nil {
			return true
		}
	}
	return false
}

// ExtractHookEventName extracts incoming hook event name (defaults to "UserPromptSubmit").
func ExtractHookEventName(payload map[string]any) string {
	if payload == nil {
		return "UserPromptSubmit"
	}
	return cmp.Or(findFirst(collectContainers(payload), eventNameKeys, trimStrVal), "UserPromptSubmit")
}

// ExtractHookFields safely extracts (prompt, session_id, invocation_num) from top-level or nested JSON shapes.
func ExtractHookFields(payload map[string]any) (prompt, sessionID string, invNum int) {
	if payload == nil {
		return "", "", 0
	}
	boxes := collectContainers(payload)
	sessionID = findFirst(boxes, sessionKeys, trimStrVal)
	prompt = unwrapUserRequest(findFirst(boxes, promptKeys, func(v any) string { return extractTextValue(v, 0) }))
	for _, box := range boxes {
		for _, k := range []string{"invocationNum", "invocation_num"} {
			if v := box[k]; v != nil {
				return prompt, sessionID, safeInt(v)
			}
		}
	}
	return prompt, sessionID, 0
}

// ShouldSkipHook reports whether a hook payload belongs to a background agent, subagent,
// repeat invocation, or automated wrapper/classifier prompt that must fast-skip with {}.
func ShouldSkipHook(payload map[string]any) bool {
	if payload == nil {
		return false
	}
	for _, box := range collectContainers(payload) {
		for _, k := range skipBoolKeys {
			if isTruthy(box[k]) {
				return true
			}
		}
		for _, k := range skipIDKeys {
			if trimStrVal(box[k]) != "" {
				return true
			}
		}
	}
	prompt, _, invNum := ExtractHookFields(payload)
	return invNum > 0 || isAutomatedPrompt(prompt)
}

// FormatHookResponse formats the advisory hint in "standard", "wrapped", or "antigravity" JSON schema.
func FormatHookResponse(fmtMode, additionalContext, hookEventName string) map[string]any {
	if additionalContext == "" {
		return map[string]any{}
	}
	switch strings.ToLower(strings.TrimSpace(fmtMode)) {
	case "wrapped":
		return map[string]any{"hookSpecificOutput": map[string]any{
			"hookEventName": cmp.Or(hookEventName, "UserPromptSubmit"), "additionalContext": additionalContext,
		}}
	case "antigravity":
		return map[string]any{"injectSteps": []map[string]any{
			{"systemMessage": map[string]any{"systemMessage": additionalContext}},
		}}
	default:
		return map[string]any{"additionalContext": additionalContext}
	}
}

func detectHookAgent(resolvedMode string, payload map[string]any) string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ENGLESSIAS_AGENT"))) {
	case "antigravity", "claude", "codex", "gemini":
		return strings.ToLower(strings.TrimSpace(os.Getenv("ENGLESSIAS_AGENT")))
	}
	if resolvedMode == "antigravity" || isAntigravityPayload(payload) {
		return "antigravity"
	}
	ev := strings.ToLower(ExtractHookEventName(payload))
	if ev == "preinvocation" {
		return "antigravity"
	}
	if ev == "beforeagent" {
		return "gemini"
	}
	for _, box := range collectContainers(payload) {
		for _, k := range []string{"agent", "client", "app", "source"} {
			v := strings.ToLower(trimStrVal(box[k]))
			switch {
			case strings.Contains(v, "antigravity"):
				return "antigravity"
			case strings.Contains(v, "claude"):
				return "claude"
			case strings.Contains(v, "codex"):
				return "codex"
			case strings.Contains(v, "gemini"):
				return "gemini"
			}
		}
		for _, k := range []string{"transcript_path", "transcriptPath", "session_file", "sessionFile"} {
			p := strings.ToLower(filepath.ToSlash(trimStrVal(box[k])))
			switch {
			case strings.Contains(p, "antigravity"):
				return "antigravity"
			case strings.Contains(p, "/.claude/") || strings.Contains(p, "claude"):
				return "claude"
			case strings.Contains(p, "/.codex/") || strings.Contains(p, "codex"):
				return "codex"
			case strings.Contains(p, "/.gemini/tmp"):
				return "gemini"
			}
		}
		if box["permission_mode"] != nil || box["permissionMode"] != nil || box["claude_session_id"] != nil {
			return "claude"
		}
		if box["thread_id"] != nil || box["threadId"] != nil {
			return "codex"
		}
	}
	if resolvedMode == "wrapped" {
		switch {
		case os.Getenv("CLAUDECODE") != "" || os.Getenv("CLAUDE_PROJECT_DIR") != "":
			return "claude"
		case os.Getenv("CODEX_THREAD_ID") != "" || os.Getenv("CODEX_SANDBOX") != "" || os.Getenv("CODEX_CI") != "":
			return "codex"
		case os.Getenv("GEMINI_CLI") != "":
			return "gemini"
		}
	}
	return cmp.Or(resolvedMode, "standard")
}

// RunHookStdio executes as a fail-open pre-prompt hook reading JSON from r and writing JSON to w.
func RunHookStdio(fmtMode string, r io.Reader, w io.Writer, base string) int {
	var payload map[string]any
	if rawBytes, err := io.ReadAll(io.LimitReader(r, 4<<20)); err == nil {
		if rawStr := strings.TrimSpace(strings.ToValidUTF8(string(rawBytes), "\uFFFD")); rawStr != "" {
			dec := json.NewDecoder(strings.NewReader(rawStr))
			dec.UseNumber()
			_ = dec.Decode(&payload)
		}
	}
	if ShouldSkipHook(payload) {
		_, _ = w.Write([]byte("{}\n"))
		return 0
	}
	mode := strings.ToLower(strings.TrimSpace(fmtMode))
	if mode == "" || mode == "auto" {
		if isAntigravityPayload(payload) {
			mode = "antigravity"
		} else {
			mode = "standard"
		}
	}
	prompt, sessionID, invNum := ExtractHookFields(payload)
	res := resolvePrompt(prompt, sessionID, invNum, base, true, false, detectHookAgent(mode, payload))
	enc, err := json.Marshal(FormatHookResponse(mode, res.AdditionalContext, ExtractHookEventName(payload)))
	if err != nil {
		enc = []byte("{}")
	}
	_, _ = w.Write(append(enc, '\n'))
	return 0
}
