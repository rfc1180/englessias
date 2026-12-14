// Package audit parses local AI agent JSONL transcripts, measures term-lookup friction,
// computes honest before/after impact, and runs local setup diagnostics.
package audit

import (
	"bufio"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/linguistics"
)

const (
	DefaultMaxBytes     = 12_000_000
	DefaultMaxLineBytes = 150_000
	maxQueryChars       = 2000
	maxUserMessages     = 200
	maxAsstMessages     = 100
)

// ChatFileRef pairs a configured source label with a transcript path.
type ChatFileRef struct{ App, Path string }

// TurnEvent represents a single assistant or tool event within a user turn.
type TurnEvent struct {
	Kind              string // "tool" | "asst" | "tool_res"
	TS                float64
	HasTS             bool
	Tokens, ModelStep int
	IsLocal, IsMemory bool
	Query             string
}

// ParsedTurn represents one user turn and its subsequent agent events.
type ParsedTurn struct {
	UserText, HookContext             string
	StartTS                           float64
	HasStartTS                        bool
	AssistantTexts, HookInjectedTerms []string
	Events                            []TurnEvent
}

// ChatTurn holds the parsed summary of a single transcript file.
type ChatTurn struct {
	SessionID, App, Path, Model                    string
	UserMessages, AssistantMessages, SearchQueries []string
	ToolCalls, SearchToolCalls, ApproxTokens       int
	Mtime, FirstTS                                 float64
	Turns                                          []ParsedTurn
	HookInjectedTerms                              []string
}

type transcriptRegexSet struct {
	shellSearchCmd, jsWebCall, jsLocalExec, hookHint, hookTermLine, memoryLookup, completedAt, userRequest *regexp.Regexp
}

var (
	webSearchSubstrs      = strings.Fields("web browser fetch crawl http url google")
	searchToolNames       = linguistics.WordSet("grep ripgrep rg glob find search lookup lexicon grep_search find_by_name codebase_search file_search text_search")
	shellToolNames        = linguistics.WordSet("run_command bash shell exec js terminal execute_command exec_command shell_command cmd")
	searchNameSubstrs     = strings.Fields("grep search glob find lexicon lookup")
	cmdArgKeys            = strings.Fields("command CommandLine cmd script code input")
	systemWrapperPrefixes = []string{
		"# agents.md", "# files mentioned by the user:", "<environment_context>", "<instructions>", "<permissions",
		"<local-command-stdout>", "<system-reminder>", "<command-name>", "<external_codex_apps_open_page",
		"<codex_internal_context", "<skill>", "<subagent-stop>", "<subagent_notification>",
		"<send_user_message_question", "<collaboration_mode>", "<turn_aborted>", "<user_info>",
		"<user_instructions>", "<skills_instructions>",
	}
	getTranscriptRe = sync.OnceValue(func() transcriptRegexSet {
		return transcriptRegexSet{
			shellSearchCmd: regexp.MustCompile(`(?i)(?:^|[;&|"'` + "`" + `({\[,:/\s])(?:rg|grep|egrep|fgrep|ag|fd|find|ack)["']?\s+`),
			jsWebCall:      regexp.MustCompile(`(?i)\b(?:tools\.)?(?:web__run|search_web|web_search|web_fetch|fetch_url)\s*\(`),
			jsLocalExec:    regexp.MustCompile(`(?i)\b(?:exec_command|shell_command|run_command|execute_command|eval\s*\(\s*load|child_process)\b`),
			hookHint:       regexp.MustCompile(`(?i)(?:\[englessias\]|\benglessias\s+lexicon\b|\blexicon\s+hint\b)`),
			hookTermLine:   regexp.MustCompile(`(?i)^\s*(?:[-•*]\s*)?(?:\[englessias\]\s*)?([^\n—–:]{2,64}?)(?:\s*\(check context\))?\s*(?:—|–|\s-\s)\s*`),
			memoryLookup:   regexp.MustCompile(`(?i)(?:\benglessias\s+(?:resolve|find|lookup)\b|\btranscript\.jsonl\b|\bmemories\b|\bsession[-_.\s]*search\b|\bhistory[-_.\s]*search\b|\bmemory[-_.\s]*(?:search|lookup|find)\b)`),
			completedAt:    regexp.MustCompile(`Completed At:\s*(\d{4}-\d{2}-\d{2}T[0-9:.+\-Z]+)`),
			userRequest:    regexp.MustCompile(`(?s)<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>`),
		}
	})
)

func canonicalPath(p string) (string, error) {
	if abs, err := filepath.EvalSymlinks(p); err == nil {
		return abs, nil
	}
	return filepath.Abs(p)
}

// GlobFiles resolves glob patterns including recursive `**` and hidden directories (e.g. `.system_generated`).
func GlobFiles(pattern string) []string {
	pat := config.ExpandHome(strings.TrimSpace(pattern))
	if pat == "" {
		return nil
	}
	var matches []string
	if !strings.Contains(pat, "**") {
		raw, _ := filepath.Glob(pat)
		for _, m := range raw {
			if info, err := os.Stat(m); err == nil && !info.IsDir() {
				matches = append(matches, m)
			}
		}
		return matches
	}
	segs, pref := strings.Split(filepath.ToSlash(filepath.Clean(pat)), "/"), 0
	for pref < len(segs) && segs[pref] != "**" && !strings.ContainsAny(segs[pref], "*?[") {
		pref++
	}
	root := "."
	if pref > 0 {
		root = cmp.Or(filepath.FromSlash(strings.Join(segs[:pref], "/")), "/")
		if len(root) == 2 && root[1] == ':' {
			root += string(os.PathSeparator)
		}
	}
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if rel, err := filepath.Rel(root, p); err == nil && matchGlobSegments(segs[pref:], strings.Split(filepath.ToSlash(rel), "/")) {
				matches = append(matches, p)
			}
		}
		return nil
	})
	return matches
}

func matchGlobSegments(pat, path []string) bool {
	for pi, si := 0, 0; ; pi, si = pi+1, si+1 {
		if pi == len(pat) {
			return si == len(path)
		}
		if pat[pi] == "**" {
			for pi+1 < len(pat) && pat[pi+1] == "**" {
				pi++
			}
			if pi == len(pat)-1 {
				return true
			}
			for k := si; k <= len(path); k++ {
				if matchGlobSegments(pat[pi+1:], path[k:]) {
					return true
				}
			}
			return false
		}
		if si >= len(path) {
			return false
		}
		if ok, err := filepath.Match(pat[pi], path[si]); err != nil || !ok {
			return false
		}
	}
}

// DiscoverChatFiles finds JSONL transcript files strictly from configured or explicit sources.
func DiscoverChatFiles(sources []config.SourceSpec, limitPerSource int, base string) []ChatFileRef {
	if sources == nil {
		cfg, _ := config.Load(base, false)
		sources = cfg.HistorySources
	}
	limitPerSource = cmp.Or(limitPerSource, 120)
	var found []ChatFileRef
	seen := make(map[string]bool)
	for idx, src := range sources {
		pat := src.EffectivePattern()
		if pat == "" {
			continue
		}
		label := cmp.Or(strings.TrimSpace(src.Name), "source"+strconv.Itoa(idx+1))
		type dated struct {
			mtime float64
			path  string
		}
		var matched []dated
		for _, rawP := range GlobFiles(pat) {
			abs, err := canonicalPath(rawP)
			if err != nil {
				continue
			}
			if info, err := os.Stat(abs); err == nil && !info.IsDir() && !seen[abs] {
				seen[abs] = true
				matched = append(matched, dated{float64(info.ModTime().UnixNano()) / 1e9, abs})
			}
		}
		slices.SortFunc(matched, func(a, b dated) int { return cmp.Compare(b.mtime, a.mtime) })
		for _, m := range matched[:min(len(matched), limitPerSource)] {
			found = append(found, ChatFileRef{label, m.path})
		}
	}
	return found
}

func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }
func asStr(v any) string         { s, _ := v.(string); return s }
func firstMap(a, b map[string]any) map[string]any {
	if a != nil {
		return a
	}
	return b
}

func asFloat(val any) (float64, bool) {
	switch v := val.(type) {
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case float64:
		return v, true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	}
	return 0, false
}

func safePosInt(val any) int {
	if f, ok := asFloat(val); ok && f > 0 {
		return int(f)
	}
	return 0
}

func maxPosKey(m map[string]any, keys ...string) (best int) {
	for _, k := range keys {
		best = max(best, safePosInt(m[k]))
	}
	return best
}

func parseISOTS(val any) (float64, bool) {
	if f, ok := asFloat(val); ok && f > 0 {
		if f > 1e12 {
			f /= 1000.0
		}
		return f, true
	}
	if s := strings.TrimSpace(asStr(val)); s != "" {
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05"} {
			if t, err := time.Parse(layout, s); err == nil {
				return float64(t.UnixNano()) / 1e9, true
			}
		}
	}
	return 0, false
}

func extractTS(obj map[string]any) (float64, bool) {
	for _, box := range []map[string]any{obj, asMap(obj["message"])} {
		for _, k := range []string{"timestamp", "ts", "created_at"} {
			if ts, ok := parseISOTS(box[k]); ok {
				return ts, true
			}
		}
	}
	return 0, false
}

func extractToolArgs(d map[string]any) any {
	return cmp.Or(d["args"], d["arguments"], d["input"], any(""))
}

func extractLineTokens(obj map[string]any) int {
	src := obj
	for _, c := range []map[string]any{
		asMap(obj["usage"]), asMap(obj["token_usage"]), asMap(obj["tokens"]),
		asMap(asMap(obj["payload"])["usage"]), asMap(asMap(obj["payload"])["tokens"]),
		asMap(asMap(obj["message"])["usage"]), asMap(asMap(obj["message"])["tokens"]),
	} {
		if c != nil {
			src = c
			break
		}
	}
	if total := maxPosKey(src, "total_tokens", "total"); total > 0 {
		return total
	}
	return maxPosKey(src, "input_tokens", "prompt_tokens", "input") +
		maxPosKey(src, "output_tokens", "completion_tokens", "output") +
		maxPosKey(src, "cache_read_input_tokens", "cache_read_tokens", "cached") +
		safePosInt(src["cache_creation_input_tokens"])
}

func joinAnySlice(items []any) string {
	var parts []string
	for _, x := range items {
		if s := asStr(x); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

func extractCmdStr(v any) string {
	switch x := v.(type) {
	case map[string]any:
		for _, k := range cmdArgKeys {
			if s := extractCmdStr(x[k]); s != "" {
				return s
			}
		}
	case []any:
		return joinAnySlice(x)
	case string:
		return strings.TrimSpace(x)
	}
	return ""
}

func classifyToolCall(name string, argsObj any) (isLocal, isMem bool, query string) {
	tname := strings.ToLower(strings.TrimSpace(name))
	if slices.ContainsFunc(webSearchSubstrs, func(sub string) bool { return strings.Contains(tname, sub) }) {
		return false, false, ""
	}
	re, normObj, argsStr := getTranscriptRe(), argsObj, ""
	switch v := argsObj.(type) {
	case string:
		argsStr = v
		var parsed map[string]any
		if strings.HasPrefix(strings.TrimSpace(v), "{") && json.Unmarshal([]byte(v), &parsed) == nil && parsed != nil {
			normObj = parsed
		}
	case map[string]any, []any:
		b, _ := json.Marshal(v)
		argsStr = string(b)
	}
	isJSWeb := func(s string) bool {
		return (tname == "exec" || tname == "js") && s != "" && re.jsWebCall.MatchString(s) && !re.jsLocalExec.MatchString(s)
	}
	if searchToolNames[tname] || slices.ContainsFunc(searchNameSubstrs, func(k string) bool { return strings.Contains(tname, k) }) {
		isLocal, query = true, argsStr[:min(len(argsStr), maxQueryChars)]
	} else if shellToolNames[tname] || strings.Contains(tname, "command") || strings.Contains(tname, "shell") {
		if cmdStr := extractCmdStr(normObj); cmdStr != "" && !isJSWeb(cmdStr) && (re.shellSearchCmd.MatchString(cmdStr) || re.memoryLookup.MatchString(cmdStr)) {
			isLocal, query = true, cmdStr[:min(len(cmdStr), maxQueryChars)]
		}
	}
	if !isJSWeb(argsStr) && (re.memoryLookup.MatchString(tname) || re.memoryLookup.MatchString(argsStr)) {
		isMem, query = true, cmp.Or(query, argsStr[:min(len(argsStr), maxQueryChars)])
	}
	return isLocal, isMem, query
}

func appendUniqueFold(dst *[]string, seen map[string]bool, items []string) {
	for _, t := range items {
		if k := strings.ToLower(t); !seen[k] {
			seen[k], *dst = true, append(*dst, t)
		}
	}
}

func extractHookTerms(txt string) []string {
	re := getTranscriptRe()
	if txt == "" || !re.hookHint.MatchString(txt) {
		return nil
	}
	var terms []string
	seen := make(map[string]bool)
	for _, rawLine := range strings.Split(txt, "\n") {
		line := strings.TrimSpace(rawLine)
		low := strings.ToLower(line)
		if line == "" || strings.HasPrefix(low, "lexicon hint") || strings.HasPrefix(low, "englessias lexicon") || strings.HasPrefix(low, "the following") {
			continue
		}
		if m := re.hookTermLine.FindStringSubmatch(line); len(m) >= 2 {
			if term := strings.Trim(m[1], " `\"'[]"); len([]rune(term)) >= 2 {
				appendUniqueFold(&terms, seen, []string{term})
			}
		}
	}
	return terms
}

func isSkippedSessionMeta(payload any) bool {
	switch src := asMap(payload)["source"].(type) {
	case string:
		low := strings.ToLower(strings.TrimSpace(src))
		return low == "exec" || low == "codex_exec" || strings.Contains(low, "subagent") || strings.Contains(low, "cron")
	case map[string]any:
		for k := range src {
			if kl := strings.ToLower(k); strings.Contains(kl, "subagent") || strings.Contains(kl, "cron") {
				return true
			}
		}
	}
	return false
}

func deriveSessionID(path string) string {
	base, parent := filepath.Base(path), filepath.Dir(path)
	low := strings.ToLower(base)
	if low == "transcript.jsonl" || low == "transcript.jsonl.zst" || low == "transcript.jsonl.gz" {
		if filepath.Base(parent) == "logs" && filepath.Base(filepath.Dir(parent)) == ".system_generated" {
			return filepath.Base(filepath.Dir(filepath.Dir(parent)))
		}
		return filepath.Base(parent)
	}
	for _, suf := range []string{".jsonl.zst", ".jsonl.gz"} {
		if strings.HasSuffix(low, suf) {
			return base[:len(base)-len(suf)]
		}
	}
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func isSystemWrapper(txt string) bool {
	low := strings.ToLower(strings.TrimLeft(txt, " \t\r\n"))
	return slices.ContainsFunc(systemWrapperPrefixes, func(pref string) bool { return strings.HasPrefix(low, pref) })
}

func parseContent(content any, splitWrappers bool) (text string, wrappers []string, hasToolRes bool) {
	var parts []string
	push := func(s string) {
		if splitWrappers {
			if s = strings.TrimSpace(s); s == "" {
				return
			}
			if isSystemWrapper(s) {
				wrappers = append(wrappers, s)
				return
			}
		}
		parts = append(parts, s)
	}
	switch v := content.(type) {
	case string:
		push(v)
	case []any:
		for _, item := range v {
			switch it := item.(type) {
			case string:
				push(it)
			case map[string]any:
				if splitWrappers && asStr(it["type"]) == "tool_result" {
					hasToolRes = true
					continue
				}
				if s := cmp.Or(asStr(it["text"]), asStr(it["input_text"]), asStr(it["output_text"])); s != "" {
					push(s)
				}
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n")), wrappers, hasToolRes
}

func extractContentText(content any) string { txt, _, _ := parseContent(content, false); return txt }

// ZstdAvailable reports whether the `zstd` binary is installed on PATH.
func ZstdAvailable() bool { _, err := exec.LookPath("zstd"); return err == nil }

func openTranscriptReader(path string) (io.Reader, func(), error) {
	low, noop := strings.ToLower(path), func() {}
	if strings.HasSuffix(low, ".zst") {
		zstdPath, err := exec.LookPath("zstd")
		if err != nil {
			return nil, noop, err
		}
		cmd := exec.Command(zstdPath, "-dc", "--", path)
		stdout, err := cmd.StdoutPipe()
		if err != nil || cmd.Start() != nil {
			return nil, noop, cmp.Or(err, io.EOF)
		}
		return stdout, func() {
			_ = stdout.Close()
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			_ = cmd.Wait()
		}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, noop, err
	}
	if strings.HasSuffix(low, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			_ = f.Close()
			return nil, noop, err
		}
		return gz, func() { _ = gz.Close(); _ = f.Close() }, nil
	}
	return f, func() { _ = f.Close() }, nil
}

type chatParser struct {
	userMsgs, asstMsgs, searchQueries     []string
	toolCalls, searchCalls, tokensTotal   int
	firstTS                               float64
	turns                                 []ParsedTurn
	turnIdx, modelStep, prevCodexTotalTok int
	pendingHookCtx, pendingHookTerms      []string
	sessionHookTerms                      []string
	sessionHookSeen                       map[string]bool
	model                                 string
	seenRealModel, seenSynthetic          bool
}

func (p *chatParser) recordModel(raw string) {
	if m := strings.TrimSpace(raw); m != "" {
		if strings.EqualFold(m, "<synthetic>") {
			p.seenSynthetic = true
		} else {
			p.seenRealModel, p.model = true, cmp.Or(p.model, m)
		}
	}
}

func (p *chatParser) addEvent(ev TurnEvent) {
	if p.turnIdx >= 0 {
		p.turns[p.turnIdx].Events = append(p.turns[p.turnIdx].Events, ev)
	}
}

func (p *chatParser) addToolRes(ts float64, hasTS bool, tok int) {
	p.addEvent(TurnEvent{Kind: "tool_res", TS: ts, HasTS: hasTS, Tokens: tok, ModelStep: p.modelStep})
}

func (p *chatParser) bumpIfDiff(kind string) {
	if p.turnIdx >= 0 {
		if evs := p.turns[p.turnIdx].Events; len(evs) == 0 || evs[len(evs)-1].Kind != kind {
			p.modelStep++
		}
	}
}

func (p *chatParser) addAsstText(txt string) {
	clipped := txt[:min(len(txt), 1200)]
	if len(p.asstMsgs) < maxAsstMessages {
		p.asstMsgs = append(p.asstMsgs, clipped)
	}
	if p.turnIdx >= 0 && len(p.turns[p.turnIdx].AssistantTexts) < 20 {
		p.turns[p.turnIdx].AssistantTexts = append(p.turns[p.turnIdx].AssistantTexts, clipped)
	}
}

func (p *chatParser) recordHookContext(txt string) {
	if txt == "" || !getTranscriptRe().hookHint.MatchString(txt) {
		return
	}
	snippet := txt[:min(len(txt), 2000)]
	terms := extractHookTerms(snippet)
	appendUniqueFold(&p.sessionHookTerms, p.sessionHookSeen, terms)
	if p.turnIdx >= 0 && p.modelStep == 0 {
		ct := &p.turns[p.turnIdx]
		ct.HookContext = strings.TrimSpace(ct.HookContext + "\n" + snippet)
		tSeen := make(map[string]bool, len(ct.HookInjectedTerms))
		for _, x := range ct.HookInjectedTerms {
			tSeen[strings.ToLower(x)] = true
		}
		appendUniqueFold(&ct.HookInjectedTerms, tSeen, terms)
	} else {
		p.pendingHookCtx, p.pendingHookTerms = append(p.pendingHookCtx, snippet), append(p.pendingHookTerms, terms...)
	}
}

func (p *chatParser) startTurn(txt string, ts float64, hasTS bool) {
	if isSystemWrapper(txt) {
		p.recordHookContext(txt)
		return
	}
	if len(p.userMsgs) < maxUserMessages {
		p.userMsgs = append(p.userMsgs, txt)
		var initTerms []string
		appendUniqueFold(&initTerms, make(map[string]bool, len(p.pendingHookTerms)), p.pendingHookTerms)
		p.turns = append(p.turns, ParsedTurn{
			UserText: txt, StartTS: ts, HasStartTS: hasTS,
			HookContext: strings.TrimSpace(strings.Join(p.pendingHookCtx, "\n")), HookInjectedTerms: initTerms,
		})
		p.pendingHookCtx, p.pendingHookTerms, p.turnIdx = nil, nil, len(p.turns)-1
	} else {
		p.turnIdx = -1
	}
	p.modelStep = 0
}

func (p *chatParser) recordTool(name string, argsObj any, ts float64, hasTS bool, tok int) {
	p.toolCalls++
	isSearch, isMem, q := classifyToolCall(name, argsObj)
	if isSearch {
		p.searchCalls++
		if q != "" {
			p.searchQueries = append(p.searchQueries, q)
		}
	}
	p.addEvent(TurnEvent{Kind: "tool", TS: ts, HasTS: hasTS, Tokens: tok, IsLocal: isSearch, IsMemory: isMem, Query: q, ModelStep: p.modelStep})
}

func (p *chatParser) recordAssistantBlock(box map[string]any, ts float64, hasTS bool, tokRem int) {
	if p.turnIdx >= 0 {
		p.modelStep++
	}
	for _, tcKey := range []string{"tool_calls", "toolCalls"} {
		if tcs, ok := box[tcKey].([]any); ok {
			for _, tcRaw := range tcs {
				if tc := asMap(tcRaw); tc != nil {
					fn := firstMap(asMap(tc["function"]), tc)
					p.recordTool(asStr(fn["name"]), extractToolArgs(fn), ts, hasTS, tokRem)
					tokRem = 0
				}
			}
		}
	}
	if parts, ok := box["content"].([]any); ok {
		for _, pRaw := range parts {
			if part := asMap(pRaw); part != nil {
				if pt := asStr(part["type"]); pt == "tool_use" || pt == "function_call" || pt == "tool_call" {
					p.recordTool(asStr(part["name"]), extractToolArgs(part), ts, hasTS, tokRem)
					tokRem = 0
				}
			}
		}
	}
	txt := extractContentText(box["content"])
	if txt != "" {
		p.addAsstText(txt)
	}
	if txt != "" || tokRem > 0 {
		p.addEvent(TurnEvent{Kind: "asst", TS: ts, HasTS: hasTS, Tokens: tokRem, ModelStep: p.modelStep})
	}
}

func (p *chatParser) recordUserContent(content any, ts float64, hasTS bool, tok int) {
	txt, wrappers, hasToolRes := parseContent(content, true)
	if txt != "" {
		p.startTurn(txt, ts, hasTS)
	}
	for _, wb := range wrappers {
		p.recordHookContext(wb)
	}
	if hasToolRes && txt == "" {
		p.addToolRes(ts, hasTS, tok)
	}
}

func (p *chatParser) applyCodexTokens(pm map[string]any) {
	infoObj := asMap(pm["info"])
	lastU := asMap(infoObj["last_token_usage"])
	if lastU == nil {
		return
	}
	cum, stepTok := safePosInt(asMap(infoObj["total_token_usage"])["total_tokens"]), extractLineTokens(map[string]any{"usage": lastU})
	if stepTok <= 0 || (cum != 0 && cum == p.prevCodexTotalTok) {
		return
	}
	p.prevCodexTotalTok, p.tokensTotal = cum, p.tokensTotal+stepTok
	if p.turnIdx >= 0 {
		evs := p.turns[p.turnIdx].Events
		for i := len(evs) - 1; i >= 0; i-- {
			if evs[i].Kind == "tool" || evs[i].Kind == "asst" {
				evs[i].Tokens += stepTok
				return
			}
		}
	}
}

func (p *chatParser) processRecord(obj map[string]any) bool {
	if obj == nil {
		return false
	}
	msub, pm := asMap(obj["message"]), asMap(obj["payload"])
	if isMeta, _ := obj["isMeta"].(bool); isMeta {
		p.recordHookContext(extractContentText(firstMap(msub, obj)["content"]))
		return false
	}
	ts, hasTS := extractTS(obj)
	if hasTS && p.firstTS == 0 {
		p.firstTS = ts
	}
	evType := asStr(obj["type"])
	p.recordModel(asStr(obj["model"]))
	p.recordModel(asStr(pm["model"]))
	p.recordModel(asStr(msub["model"]))
	switch evType {
	case "session_meta":
		return isSkippedSessionMeta(pm)
	case "turn_context":
		return false
	case "event_msg":
		for _, trig := range []any{obj["turn_trigger"], pm["turn_trigger"], asMap(pm["turn_attribution"])["turn_trigger"]} {
			if strings.Contains(strings.ToLower(asStr(trig)), "cron") {
				return true
			}
		}
		if asStr(pm["type"]) == "token_count" {
			p.applyCodexTokens(pm)
		}
		return false
	}

	tok := extractLineTokens(obj)
	p.tokensTotal += tok
	re := getTranscriptRe()
	switch evType {
	case "SYSTEM_MESSAGE":
		p.recordHookContext(extractContentText(obj["content"]))
		return false
	case "USER_INPUT":
		rawTxt := extractContentText(obj["content"])
		txt := strings.TrimSpace(rawTxt)
		if m := re.userRequest.FindStringSubmatch(rawTxt); len(m) >= 2 {
			txt = strings.TrimSpace(m[1])
		}
		if txt != "" {
			p.startTurn(txt, ts, hasTS)
		}
		if rawTxt != "" && rawTxt != txt {
			p.recordHookContext(strings.Replace(rawTxt, txt, "", 1))
		}
		return false
	case "PLANNER_RESPONSE":
		p.recordAssistantBlock(obj, ts, hasTS, tok)
		return false
	case "GENERIC", "TOOL_RESULT", "TOOL_OUTPUT":
		resTS, hasResTS := ts, hasTS
		if gtxt := extractContentText(obj["content"]); gtxt != "" {
			var maxCA float64
			foundCA := false
			for _, m := range re.completedAt.FindAllStringSubmatch(gtxt, -1) {
				if ca, ok := parseISOTS(m[1]); ok && (!foundCA || ca > maxCA) {
					maxCA, foundCA = ca, true
				}
			}
			if foundCA {
				resTS, hasResTS = maxCA, true
			}
		}
		if hasResTS && p.firstTS == 0 {
			p.firstTS = resTS
		}
		p.addToolRes(resTS, hasResTS, tok)
		return false
	}

	if pm != nil {
		ptype, role := asStr(pm["type"]), strings.ToLower(asStr(pm["role"]))
		switch {
		case ptype == "message" && (role == "developer" || role == "system"):
			p.recordHookContext(extractContentText(pm["content"]))
		case ptype == "message" && role == "user":
			p.recordUserContent(pm["content"], ts, hasTS, 0)
		case ptype == "message" && (role == "assistant" || role == "gemini" || role == "model"):
			if txt := extractContentText(pm["content"]); txt != "" {
				p.bumpIfDiff("asst")
				p.addAsstText(txt)
				p.addEvent(TurnEvent{Kind: "asst", TS: ts, HasTS: hasTS, Tokens: tok, ModelStep: p.modelStep})
			}
		case ptype == "function_call" || ptype == "custom_tool_call" || ptype == "tool_use":
			p.bumpIfDiff("tool")
			p.recordTool(asStr(pm["name"]), extractToolArgs(pm), ts, hasTS, tok)
		case ptype == "function_call_output" || ptype == "custom_tool_call_output" || ptype == "tool_result":
			p.addToolRes(ts, hasTS, tok)
		}
		return false
	}

	msg := firstMap(msub, obj)
	switch role := strings.ToLower(cmp.Or(asStr(msg["role"]), evType)); {
	case role == "system" || role == "developer":
		p.recordHookContext(extractContentText(msg["content"]))
	case role == "tool" || role == "tool_result" || strings.EqualFold(evType, "tool_result"):
		p.addToolRes(ts, hasTS, tok)
	case role == "user" || role == "human":
		p.recordUserContent(msg["content"], ts, hasTS, tok)
	case role == "assistant" || role == "gemini" || role == "model":
		p.recordAssistantBlock(msg, ts, hasTS, tok)
	}
	return false
}

func scanBoundedLines(r io.Reader, maxBytes, maxLineBytes int, onLine func(string) bool) bool {
	br := bufio.NewReaderSize(io.LimitReader(r, int64(maxBytes)+1), 64*1024)
	for bytesRead := 0; bytesRead < maxBytes; {
		lineBytes, readErr := br.ReadBytes('\n')
		if len(lineBytes) == 0 && readErr != nil {
			break
		}
		bytesRead += len(lineBytes)
		if len(lineBytes) <= maxLineBytes && onLine(string(lineBytes)) {
			return true
		}
		if readErr != nil {
			break
		}
	}
	return false
}

func (p *chatParser) parseMarkdown(r io.Reader, maxBytes, maxLineBytes int) {
	var userBuf, asstBuf []string
	inFence := false
	flushUser := func() {
		if len(userBuf) > 0 {
			p.startTurn(strings.TrimSpace(strings.Join(userBuf, "\n")), 0, false)
			userBuf = nil
		}
	}
	flushAsst := func() {
		if len(asstBuf) > 0 {
			if txt := strings.TrimSpace(strings.Join(asstBuf, "\n")); txt != "" {
				if p.turnIdx >= 0 {
					p.modelStep++
				}
				p.addAsstText(txt)
				p.addEvent(TurnEvent{Kind: "asst", ModelStep: p.modelStep})
			}
			asstBuf = nil
		}
	}
	scanBoundedLines(r, maxBytes, maxLineBytes, func(raw string) bool {
		line := strings.TrimRight(raw, "\r\n")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
		}
		switch {
		case !inFence && strings.HasPrefix(trimmed, "#### "):
			flushAsst()
			if prompt := strings.TrimSpace(trimmed[5:]); prompt != "" {
				userBuf = append(userBuf, prompt)
			}
		case !inFence && strings.HasPrefix(trimmed, "# "):
			flushUser()
			flushAsst()
		case len(userBuf) > 0 && trimmed == "":
			flushUser()
		default:
			flushUser()
			if p.turnIdx >= 0 && (trimmed != "" || len(asstBuf) > 0) {
				asstBuf = append(asstBuf, line)
			}
		}
		return false
	})
	flushUser()
	flushAsst()
}

// ParseChatFile parses a `.jsonl`, `.jsonl.gz`, `.jsonl.zst`, single-document `.json`, or Markdown `.md`
// transcript read-only up to maxBytes, skipping individual lines > maxLineBytes.
func ParseChatFile(app, path string, maxBytes, maxLineBytes int) *ChatTurn {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return nil
	}
	canon, _ := canonicalPath(path)
	maxBytes, maxLineBytes = cmp.Or(maxBytes, DefaultMaxBytes), cmp.Or(maxLineBytes, DefaultMaxLineBytes)
	r, cleanup, err := openTranscriptReader(path)
	if err != nil {
		return nil
	}
	defer cleanup()

	p, lowPath := &chatParser{turnIdx: -1, prevCodexTotalTok: -1, sessionHookSeen: make(map[string]bool)}, strings.ToLower(path)
	switch {
	case strings.HasSuffix(lowPath, ".md"):
		p.parseMarkdown(r, maxBytes, maxLineBytes)
	case strings.HasSuffix(lowPath, ".json"):
		if info.Size() > int64(maxBytes) {
			return nil
		}
		var doc any
		dec := json.NewDecoder(io.LimitReader(r, int64(maxBytes)))
		dec.UseNumber()
		if dec.Decode(&doc) != nil || doc == nil {
			return nil
		}
		var records []any
		switch v := doc.(type) {
		case []any:
			records = v
		case map[string]any:
			p.recordModel(asStr(v["model"]))
			for _, k := range []string{"messages", "conversation", "history"} {
				if arr, ok := v[k].([]any); ok {
					records = arr
					break
				}
			}
			if records == nil && p.processRecord(v) {
				return nil
			}
		}
		for _, el := range records {
			if m := asMap(el); m != nil && p.processRecord(m) {
				return nil
			}
		}
	default:
		aborted := scanBoundedLines(r, maxBytes, maxLineBytes, func(raw string) bool {
			line := strings.TrimSpace(raw)
			if line == "" {
				return false
			}
			var obj map[string]any
			dec := json.NewDecoder(strings.NewReader(line))
			dec.UseNumber()
			return dec.Decode(&obj) == nil && obj != nil && p.processRecord(obj)
		})
		if aborted {
			return nil
		}
	}
	if len(p.userMsgs) == 0 || (p.seenSynthetic && !p.seenRealModel && p.toolCalls == 0) {
		return nil
	}
	return &ChatTurn{
		SessionID: deriveSessionID(path), App: app, Path: canon, Model: p.model,
		UserMessages: p.userMsgs, AssistantMessages: p.asstMsgs,
		ToolCalls: p.toolCalls, SearchToolCalls: p.searchCalls, SearchQueries: p.searchQueries,
		ApproxTokens: p.tokensTotal, Mtime: float64(info.ModTime().UnixNano()) / 1e9,
		FirstTS: p.firstTS, Turns: p.turns, HookInjectedTerms: p.sessionHookTerms,
	}
}
