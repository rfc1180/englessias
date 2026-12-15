// Package audit parses local AI agent JSONL transcripts, measures term-lookup friction,
// computes honest before/after impact, and runs local setup diagnostics.
package audit

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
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
	"unicode/utf8"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/linguistics"
)

const (
	DefaultMaxBytes     = 12_000_000
	DefaultMaxLineBytes = 150_000
	fullMaxBytes        = 512 << 20
	fullMaxLineBytes    = 12 << 20
	fullMaxTurns        = 10_000
	fullMaxRetained     = 64 << 20
	maxQueryChars       = 2000
	maxUserMessages     = 200
	maxAsstMessages     = 100
	maxAsstTextBytes    = 1200
)

// readInfo contains counts only. A nil chat is automated, synthetic, unreadable,
// or has no usable prompt. Limits and bad records can affect any of these.
type readInfo struct {
	Automated, Synthetic, Unreadable bool
	Truncated, TurnLimit             bool
	OversizedLines, InvalidLines     int
	SkippedAutoTurns                 int
	LongUserMessages                 int
}

type transcriptLimits struct {
	maxBytes, maxLineBytes, maxTurns int
	maxRetained                      int // zero for the legacy, smaller stream
}

func limitsForTranscript(full bool) transcriptLimits {
	if full {
		return transcriptLimits{fullMaxBytes, fullMaxLineBytes, fullMaxTurns, fullMaxRetained}
	}
	return transcriptLimits{DefaultMaxBytes, DefaultMaxLineBytes, maxUserMessages, 0}
}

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
	shellSearchCmd, jsWebCall, jsLocalExec, hookHint, hookTermLine, memoryLookup, completedAt, userRequest, autoBracketTag *regexp.Regexp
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
	automatedPromptExact    = linguistics.WordSet("ping pong keepalive healthcheck heartbeat")
	automatedPromptPrefixes = []string{
		"<system_message>", "<task-notification>", "<subagent>", "<subagent_",
		"<background_task>", "<background-task>", "<classifier>",
		"[message] ", "[subagent]", "[background]", "[automated]", "[classifier]",
		"keepalive ", "keepalive:", "diagnostic probe", "health check:",
		"you are a ", "you are an ", "act as a ", "act as an ",
		"return only json", "return only valid json", "output valid json", "output only json",
		"respond with only", "reply with only", "reply with one word", "reply with a single",
		"analyze if this message indicates a new conversation topic",
		"please write a 5-10 word title",
		"ответь одной точкой", "ответь ровно одним словом", "ответь только json", "верни только json",
		"разбей список", "классифицируй",
		"ты — ", "ты - ", "ты исследователь", "ты редактор", "ты проводишь",
		"ты эксперт", "ты ассистент", "ты агент", "ты критик", "ты аудитор",
	}
	automatedSingleTurnCues = []string{
		"return only valid json", "return only json", "output valid json", "output only valid json",
		"reply with one word", "ответь одной точкой", "ответь ровно одним словом",
	}
	delegatedBriefCues = []string{
		"critical constraints", "критические ограничения", "your task is",
		"do not ask questions", "не задавай вопросов", "you are running as a subagent",
	}
	subagentBoolKeys = []string{"isSubagent", "is_subagent", "isBackgroundAgent", "is_background_agent"}
	subagentIDKeys   = []string{
		"parent_thread_id", "parentThreadId", "parentConversationId", "parent_conversation_id",
		"parent_agent_id", "parentAgentId", "subagent_id", "subagentId",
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
			autoBracketTag: regexp.MustCompile(`^\[[a-z0-9_.-]*(?:classifier|automation|cron|keepalive|healthcheck|smoke|probe|heartbeat|subagent|background|automated|system|worker|bot)[a-z0-9_.-]*\]`),
		}
	})
)

func canonicalPath(p string) (string, error) {

	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// GlobFiles resolves glob patterns including recursive `**` and hidden directories (e.g. `.system_generated`).
func GlobFiles(pattern string) []string {
	return globFiles(pattern, &SourceCoverage{})
}

func globFiles(pattern string, stats *SourceCoverage) []string {
	pat := config.ExpandHome(strings.TrimSpace(pattern))
	if pat == "" {
		return nil
	}

	var matches []string
	pat, err := filepath.Abs(pat)
	if err != nil {
		stats.DiscoveryErrors++
		return nil
	}
	if !strings.ContainsAny(pat, "*?[") {
		if info, err := os.Stat(pat); err != nil {
			stats.DiscoveryErrors++
		} else if !info.IsDir() {
			matches = append(matches, pat)
		}
		return matches
	}
	// filepath.Glob ignores directory read failures. Do not let a failed
	// enumeration advance an incremental scan past inaccessible transcripts.
	vol := filepath.VolumeName(pat)
	root := vol + string(filepath.Separator)
	segs := strings.Split(strings.TrimPrefix(pat, root), string(filepath.Separator))
	for _, part := range segs {
		if _, err := filepath.Match(part, ""); err != nil {
			stats.DiscoveryErrors++
			return nil
		}
	}
	pref := 0
	for pref < len(segs) && !strings.ContainsAny(segs[pref], "*?[") {
		root = filepath.Join(root, segs[pref])
		pref++
	}
	if !slices.Contains(segs[pref:], "**") {
		paths := []string{root}
		for i := pref; i < len(segs); i++ {
			var next []string
			for _, dir := range paths {
				entries, err := os.ReadDir(dir)
				if err != nil {
					stats.DiscoveryErrors++
					continue
				}
				for _, e := range entries {
					if ok, _ := filepath.Match(segs[i], e.Name()); !ok {
						continue
					}
					path := filepath.Join(dir, e.Name())
					isDir := e.IsDir()
					if e.Type()&os.ModeSymlink != 0 {
						target, err := os.Stat(path)
						if err != nil {
							stats.DiscoveryErrors++
							continue
						}
						isDir = target.IsDir()
					}
					if isDir == (i < len(segs)-1) {
						next = append(next, path)
					}
				}
			}
			paths = next
		}
		return paths
	}
	// WalkDir does not follow a symbolic link used as the walk root.
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		stats.DiscoveryErrors++
		return nil
	}
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			stats.DiscoveryErrors++
			return nil
		}
		if !d.IsDir() {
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

func inferSourceLabel(src config.SourceSpec, idx int) string {
	if name := strings.TrimSpace(src.Name); name != "" {
		return name
	}
	pat := strings.ToLower(filepath.ToSlash(strings.TrimSpace(src.EffectivePattern())))
	switch {
	case strings.Contains(pat, "antigravity-cli/brain") || strings.Contains(pat, "antigravity"):
		return "antigravity"
	case strings.Contains(pat, ".codex/sessions") || strings.Contains(pat, "/.codex/"):
		return "codex"
	case strings.Contains(pat, ".claude/projects") || strings.Contains(pat, "/.claude/"):
		return "claude"
	case strings.Contains(pat, ".gemini/tmp"):
		return "gemini"
	case strings.Contains(pat, "opencode"):
		return "opencode"
	case strings.Contains(pat, "claude-dev") || strings.Contains(pat, "/cline") || strings.Contains(pat, "roo-cline"):
		return "cline"
	case strings.Contains(pat, ".aider") || strings.Contains(pat, "aider"):
		return "aider"
	default:
		return "source" + strconv.Itoa(idx+1)
	}
}

// DiscoverChatFiles finds JSONL transcript files strictly from configured or explicit sources.
func DiscoverChatFiles(sources []config.SourceSpec, limitPerSource int, base string) []ChatFileRef {
	return discoverChatFiles(sources, limitPerSource, base, make(sourceCounts))
}

func discoverChatFiles(sources []config.SourceSpec, limitPerSource int, base string, counts sourceCounts) []ChatFileRef {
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
		label := inferSourceLabel(src, idx)
		type dated struct {
			mtime float64
			path  string
		}
		var matched []dated
		stats := counts.source(label)
		paths := globFiles(pat, stats)
		if len(paths) == 0 {
			stats.EmptyPatterns++
		}
		for _, rawP := range paths {
			stats.Matched++
			abs, err := canonicalPath(rawP)
			if err != nil {
				stats.Unreadable++
				continue
			}
			if seen[abs] {
				stats.DuplicatePaths++
				continue
			}
			info, err := os.Stat(abs)
			if err != nil || !info.Mode().IsRegular() {
				stats.Unreadable++
				continue
			}
			seen[abs] = true
			stats.NotScanned++
			matched = append(matched, dated{float64(info.ModTime().UnixNano()) / 1e9, abs})
		}
		slices.SortFunc(matched, func(a, b dated) int {
			return cmp.Or(cmp.Compare(b.mtime, a.mtime), cmp.Compare(a.path, b.path))
		})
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

const maxClassifyScanBytes = 2048

func hasMemoryHint(s string) bool {
	if s == "" {
		return false
	}
	low := strings.ToLower(s)
	return strings.Contains(low, "englessias") ||
		strings.Contains(low, "transcript.jsonl") ||
		strings.Contains(low, "memor") ||
		strings.Contains(low, "session") ||
		strings.Contains(low, "history")
}

func classifyToolCall(name string, argsObj any) (isLocal, isMem bool, query string) {
	tname := strings.ToLower(strings.TrimSpace(name))
	if slices.ContainsFunc(webSearchSubstrs, func(sub string) bool { return strings.Contains(tname, sub) }) {
		return false, false, ""
	}
	isSearchName := searchToolNames[tname] || slices.ContainsFunc(searchNameSubstrs, func(k string) bool { return strings.Contains(tname, k) })
	isShellName := !isSearchName && (shellToolNames[tname] || strings.Contains(tname, "command") || strings.Contains(tname, "shell"))
	nameHasMem := hasMemoryHint(tname)

	re, normObj, argsStr := getTranscriptRe(), argsObj, ""
	switch v := argsObj.(type) {
	case string:
		if len(v) > maxClassifyScanBytes {
			argsStr = v[:maxClassifyScanBytes]
		} else {
			argsStr = v
		}
		if isShellName && strings.HasPrefix(strings.TrimSpace(v), "{") {
			var parsed map[string]any
			if json.Unmarshal([]byte(v), &parsed) == nil && parsed != nil {
				normObj = parsed
			}
		}
	case map[string]any, []any:
		if isSearchName || nameHasMem {
			b, _ := json.Marshal(v)
			if len(b) > maxClassifyScanBytes {
				b = b[:maxClassifyScanBytes]
			}
			argsStr = string(b)
		} else if isShellName {
			// Extract shell command directly without marshaling huge unrelated fields.
			argsStr = extractCmdStr(v)
			if len(argsStr) > maxClassifyScanBytes {
				argsStr = argsStr[:maxClassifyScanBytes]
			}
		} else if m, ok := v.(map[string]any); ok {
			// For non-search, non-shell tools (e.g. write_file/edit_file), avoid marshaling massive file contents;
			// scan only short path/query/command fields for memory-lookup cues.
			var sb strings.Builder
			for _, k := range []string{"query", "pattern", "path", "file_path", "target_file", "command", "cmd"} {
				if s, ok := m[k].(string); ok && s != "" {
					if len(s) > 512 {
						s = s[:512]
					}
					sb.WriteString(s)
					sb.WriteByte(' ')
				}
			}
			argsStr = sb.String()
		}
	}
	isJSWeb := func(s string) bool {
		if (tname != "exec" && tname != "js") || s == "" || strings.IndexByte(s, '(') < 0 {
			return false
		}
		low := strings.ToLower(s)
		if !strings.Contains(low, "web") && !strings.Contains(low, "fetch") && !strings.Contains(low, "search") {
			return false
		}
		return re.jsWebCall.MatchString(s) && !re.jsLocalExec.MatchString(s)
	}
	if isSearchName {
		isLocal, query = true, argsStr[:min(len(argsStr), maxQueryChars)]
	} else if isShellName {
		cmdStr := extractCmdStr(normObj)
		if len(cmdStr) > maxClassifyScanBytes {
			cmdStr = cmdStr[:maxClassifyScanBytes]
		}
		if cmdStr != "" && !isJSWeb(cmdStr) {
			lowCmd := strings.ToLower(cmdStr)
			maybeShellSearch := strings.Contains(lowCmd, "rg") || strings.Contains(lowCmd, "grep") ||
				strings.Contains(lowCmd, "find") || strings.Contains(lowCmd, "fd") ||
				strings.Contains(lowCmd, "ag") || strings.Contains(lowCmd, "ack")
			if (maybeShellSearch && re.shellSearchCmd.MatchString(cmdStr)) || (hasMemoryHint(cmdStr) && re.memoryLookup.MatchString(cmdStr)) {
				isLocal, query = true, cmdStr[:min(len(cmdStr), maxQueryChars)]
			}
		}
	}
	if !isJSWeb(argsStr) && ((nameHasMem && re.memoryLookup.MatchString(tname)) || (hasMemoryHint(argsStr) && re.memoryLookup.MatchString(argsStr))) {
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

func hasSubagentMetadata(m map[string]any) bool {
	if m == nil {
		return false
	}
	for _, k := range subagentBoolKeys {
		if b, ok := m[k].(bool); ok && b {
			return true
		}
	}
	for _, k := range subagentIDKeys {
		if strings.TrimSpace(asStr(m[k])) != "" {
			return true
		}
	}
	return false
}

func isSkippedSessionMeta(payload any) bool {
	pm := asMap(payload)
	if pm == nil {
		return false
	}
	if hasSubagentMetadata(pm) {
		return true
	}
	if tsrc := strings.ToLower(strings.TrimSpace(asStr(pm["thread_source"]))); tsrc != "" {
		if tsrc == "exec" || tsrc == "automation" || tsrc == "agent_created_thread" ||
			strings.Contains(tsrc, "subagent") || strings.Contains(tsrc, "cron") || strings.Contains(tsrc, "guardian") {
			return true
		}
	}
	switch src := pm["source"].(type) {
	case string:
		low := strings.ToLower(strings.TrimSpace(src))
		return low == "exec" || low == "codex_exec" || low == "automation" ||
			strings.Contains(low, "subagent") || strings.Contains(low, "cron") || strings.Contains(low, "guardian")
	case map[string]any:
		for k := range src {
			if kl := strings.ToLower(k); strings.Contains(kl, "subagent") || strings.Contains(kl, "cron") ||
				strings.Contains(kl, "guardian") || strings.Contains(kl, "automation") {
				return true
			}
		}
	}
	return false
}

func isAutomatedUserPrompt(text string) bool {
	low := strings.ToLower(strings.TrimSpace(text))
	if low == "" {
		return true
	}
	if automatedPromptExact[strings.TrimRight(low, ".!?")] {
		return true
	}
	if getTranscriptRe().autoBracketTag.MatchString(low) {
		return true
	}
	for _, pref := range automatedPromptPrefixes {
		if strings.HasPrefix(low, pref) {
			return true
		}
	}
	return false
}

func isAutomatedSingleTurnPrompt(text string) bool {
	if isAutomatedUserPrompt(text) {
		return true
	}
	low := strings.ToLower(strings.TrimSpace(text))
	head := low
	n := 0
	for offset := range low {
		if n == 600 {
			head = low[:offset]
			break
		}
		n++
	}
	for _, cue := range automatedSingleTurnCues {
		if strings.Contains(head, cue) {
			return true
		}
	}
	if strings.Contains(head, "diagnostic") && strings.Contains(head, "smoke") {
		return true
	}
	if utf8.RuneCountInString(text) > 1500 {
		for _, cue := range delegatedBriefCues {
			if strings.Contains(head, cue) || strings.Contains(low, cue) {
				return true
			}
		}
	}
	return false
}

// isAutomatedSession reports whether every user turn (or the sole turn of a 1-turn session)
// is an automated classifier, health-check ping, or delegated system brief rather than a human prompt.
func isAutomatedSession(turns []ParsedTurn) bool {
	if len(turns) == 0 {
		return false
	}
	if len(turns) == 1 {
		return isAutomatedSingleTurnPrompt(turns[0].UserText)
	}
	for _, t := range turns {
		if !isAutomatedUserPrompt(t.UserText) {
			return false
		}
	}
	return true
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

func findZstdBinary() string {
	if p, err := exec.LookPath("zstd"); err == nil && p != "" {
		return p
	}
	for _, cand := range []string{"/opt/homebrew/bin/zstd", "/usr/local/bin/zstd"} {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return cand
		}
	}
	return ""
}

// ZstdAvailable reports whether the `zstd` binary is installed on PATH or standard Homebrew paths.
func ZstdAvailable() bool { return findZstdBinary() != "" }

// The finalizer checks decompression status at EOF. An intentional early stop
// must terminate the producer without treating a broken pipe as corruption.
func openTranscriptReader(path string) (io.Reader, func(early bool) error, error) {
	low := strings.ToLower(path)
	if strings.HasSuffix(low, ".zst") {
		zstdPath := findZstdBinary()
		if zstdPath == "" {
			return nil, nil, exec.ErrNotFound
		}
		cmd := exec.Command(zstdPath, "-dc", "--", path)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return nil, nil, err
		}
		if err := cmd.Start(); err != nil {
			return nil, nil, err
		}
		return stdout, func(early bool) error {
			if early {
				_ = stdout.Close()
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
				return nil
			}
			return cmd.Wait()
		}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	if strings.HasSuffix(low, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			_ = f.Close()
			return nil, nil, err
		}
		return gz, func(bool) error { return errors.Join(gz.Close(), f.Close()) }, nil
	}
	return f, func(bool) error { return f.Close() }, nil
}

type chatParser struct {
	limits                                transcriptLimits
	info                                  readInfo
	retained                              int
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
	seenSysMessage, skippingAutoTurn      bool
}

// Large streams can be almost entirely retained prompts or small tool events.
// Charge their text and an allowance for the corresponding slice entries.
func (p *chatParser) reserve(n int) bool {
	if p.limits.maxRetained == 0 {
		return true
	}
	if n > p.limits.maxRetained-p.retained {
		p.retained = p.limits.maxRetained
		p.info.Truncated = true
		return false
	}
	p.retained += n
	return true
}

func (p *chatParser) recordModel(raw string) {
	if m := strings.TrimSpace(raw); m != "" {
		if strings.EqualFold(m, "<synthetic>") {
			p.seenSynthetic = true
		} else if !p.seenRealModel && p.reserve(len(m)) {
			p.seenRealModel, p.model = true, strings.Clone(m)
		}
	}
}

func (p *chatParser) addEvent(ev TurnEvent) {
	if p.turnIdx >= 0 && p.reserve(80) {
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
	full := p.limits.maxRetained > 0
	summary := full || len(p.asstMsgs) < maxAsstMessages
	inTurn := p.turnIdx >= 0 && (full || len(p.turns[p.turnIdx].AssistantTexts) < 20)
	if (!summary && !inTurn) || !p.reserve(min(len(txt), maxAsstTextBytes)+32) {
		return
	}
	clipped := strings.Clone(txt[:min(len(txt), maxAsstTextBytes)])
	if summary {
		p.asstMsgs = append(p.asstMsgs, clipped)
	}
	if inTurn {
		p.turns[p.turnIdx].AssistantTexts = append(p.turns[p.turnIdx].AssistantTexts, clipped)
	}
}

func (p *chatParser) recordHookContext(txt string) {
	if txt == "" {
		return
	}
	low := strings.ToLower(txt)
	if !strings.Contains(low, "englessias") && !strings.Contains(low, "lexicon") {
		return
	}
	if !getTranscriptRe().hookHint.MatchString(txt) {
		return
	}
	snippet := strings.Clone(txt[:min(len(txt), 2000)])
	terms := extractHookTerms(snippet)
	if !p.reserve(len(snippet) + 32 + 64*len(terms)) {
		return
	}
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
	if len(p.userMsgs) >= p.limits.maxTurns {
		p.info.TurnLimit = true
		p.turnIdx = -1
	} else if p.reserve(len(txt) + 160) {
		if len(txt) > maxTurnAnalyzeBytes {
			p.info.LongUserMessages++
		}
		txt = strings.Clone(txt)
		p.userMsgs = append(p.userMsgs, txt)
		var initTerms []string
		appendUniqueFold(&initTerms, make(map[string]bool, len(p.pendingHookTerms)), p.pendingHookTerms)
		p.turns = append(p.turns, ParsedTurn{
			UserText: txt, StartTS: ts, HasStartTS: hasTS,
			HookContext: strings.TrimSpace(strings.Join(p.pendingHookCtx, "\n")), HookInjectedTerms: initTerms,
		})
		p.pendingHookCtx, p.pendingHookTerms, p.turnIdx = nil, nil, len(p.turns)-1
	}
	p.modelStep = 0
}

func (p *chatParser) recordTool(name string, argsObj any, ts float64, hasTS bool, tok int) {
	p.toolCalls++
	isSearch, isMem, q := classifyToolCall(name, argsObj)
	if q != "" {
		if !p.reserve(len(q) + 16) {
			return
		}
		q = strings.Clone(q)
	}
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
	// A later manual task can repeat the previous cumulative snapshot.
	p.prevCodexTotalTok = cum
	if p.skippingAutoTurn {
		return
	}
	p.tokensTotal += stepTok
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

// A task boundary can isolate automation inside a human conversation.
// Without a clear boundary, keep the conservative whole-session exclusion.
func (p *chatParser) observeTurnTrigger(obj, pm map[string]any) {
	started := asStr(pm["type"]) == "task_started"
	var auto, composer bool
	for _, value := range []any{obj["turn_trigger"], pm["turn_trigger"], asMap(pm["turn_attribution"])["turn_trigger"]} {
		trigger := strings.ToLower(strings.TrimSpace(asStr(value)))
		auto = auto || strings.Contains(trigger, "cron") || strings.Contains(trigger, "automation")
		composer = composer || trigger == "composer"
	}
	switch {
	case auto && (!started || composer):
		p.info.Automated = true
	case auto:
		p.info.SkippedAutoTurns++
		p.skippingAutoTurn = true
		p.turnIdx, p.modelStep = -1, 0
		p.pendingHookCtx, p.pendingHookTerms = nil, nil
	case started && composer:
		p.skippingAutoTurn = false
	}
}

func (p *chatParser) processRecord(obj map[string]any) bool {
	if obj == nil {
		return false
	}
	msub, pm := asMap(obj["message"]), asMap(obj["payload"])
	evType := asStr(obj["type"])
	if evType == "session_meta" && (hasSubagentMetadata(obj) || isSkippedSessionMeta(pm)) {
		p.info.Automated = true
		return true
	}
	if evType == "event_msg" {
		p.observeTurnTrigger(obj, pm)
		if p.info.Automated {
			return true
		}
	}
	if p.skippingAutoTurn {
		if evType == "event_msg" && asStr(pm["type"]) == "token_count" {
			p.applyCodexTokens(pm)
		}
		return false
	}
	if isMeta, _ := obj["isMeta"].(bool); isMeta {
		p.recordHookContext(extractContentText(firstMap(msub, obj)["content"]))
		return false
	}
	if hasSubagentMetadata(obj) || hasSubagentMetadata(pm) {
		p.info.Automated = true
		return true
	}
	ts, hasTS := extractTS(obj)
	if hasTS && p.firstTS == 0 {
		p.firstTS = ts
	}
	p.recordModel(asStr(obj["model"]))
	p.recordModel(asStr(pm["model"]))
	p.recordModel(asStr(msub["model"]))
	switch evType {
	case "session_meta", "turn_context":
		return false
	case "event_msg":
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
		sysTxt := extractContentText(obj["content"])
		p.seenSysMessage = true
		lowSys := strings.ToLower(sysTxt)
		if strings.Contains(lowSys, "<subagent_reminder>") || strings.Contains(lowSys, "you are running as a subagent") {
			p.info.Automated = true
			return true
		}
		p.recordHookContext(sysTxt)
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

// Read one extra byte to distinguish EOF at the limit from a cut record.
// ReadSlice lets us discard arbitrarily long lines without buffering them.
func (p *chatParser) scanBoundedLines(r io.Reader, onLine func([]byte) bool) {
	remaining, maxLine := p.limits.maxBytes, p.limits.maxLineBytes
	br := bufio.NewReaderSize(io.LimitReader(r, int64(remaining)+1), 64<<10)
	var partial []byte
	oversized := false
	for {
		frag, err := br.ReadSlice('\n')
		if len(frag) > remaining {
			p.info.Truncated = true
			return
		}
		remaining -= len(frag)
		switch err {
		case nil:
			frag = frag[:len(frag)-1]
		case io.EOF, bufio.ErrBufferFull:
		default:
			p.info.Unreadable = true
			return
		}
		// Leave space for a CR split from the LF at a buffer boundary.
		if len(partial)+len(frag)-1 > maxLine {
			oversized = true
		}
		if !oversized && (len(partial) != 0 || err == bufio.ErrBufferFull) {
			partial = append(partial, frag...)
			frag = partial
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		line := bytes.TrimSuffix(frag, []byte{'\r'})
		if oversized || len(line) > maxLine {
			p.info.OversizedLines++
		} else if (err != io.EOF || len(line) > 0) && onLine(line) {
			return
		}
		if err == io.EOF || p.info.Truncated {
			return
		}
		partial, oversized = partial[:0], false
	}
}

func (p *chatParser) parseMarkdown(r io.Reader) {
	var userBuf, asstBuf strings.Builder
	inFence := false
	flushUser := func() {
		if userBuf.Len() > 0 {
			p.startTurn(strings.TrimSpace(userBuf.String()), 0, false)
			userBuf.Reset()
		}
	}
	flushAsst := func() {
		if asstBuf.Len() > 0 {
			if txt := strings.TrimSpace(asstBuf.String()); txt != "" {
				if p.turnIdx >= 0 {
					p.modelStep++
				}
				p.addAsstText(txt)
				p.addEvent(TurnEvent{Kind: "asst", ModelStep: p.modelStep})
			}
			asstBuf.Reset()
		}
	}
	p.scanBoundedLines(r, func(raw []byte) bool {
		if !utf8.Valid(raw) {
			p.info.InvalidLines++
			return false
		}
		line := string(raw)
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
		}
		switch {
		case !inFence && strings.HasPrefix(trimmed, "#### "):
			flushAsst()
			if prompt := strings.TrimSpace(trimmed[5:]); prompt != "" {
				if userBuf.Len() > 0 {
					userBuf.WriteByte('\n')
				}
				if n := p.limits.maxRetained; n > 0 && len(prompt)+userBuf.Len() > n-p.retained {
					p.info.Truncated = true
					userBuf.Reset()
					return true
				}
				userBuf.WriteString(prompt)
			}
		case !inFence && strings.HasPrefix(trimmed, "# "):
			flushUser()
			flushAsst()
		case userBuf.Len() > 0 && trimmed == "":
			flushUser()
		default:
			flushUser()
			if p.turnIdx >= 0 && asstBuf.Len() < maxAsstTextBytes && (trimmed != "" || asstBuf.Len() > 0) {
				if asstBuf.Len() == 0 {
					line = strings.TrimSpace(line)
				} else {
					asstBuf.WriteByte('\n')
				}
				asstBuf.WriteString(line[:min(len(line), maxAsstTextBytes-asstBuf.Len())])
			}
		}
		return false
	})
	flushUser()
	flushAsst()
}

// extractLineTSFast extracts a leading RFC3339 "timestamp":"..." value without full JSON decoding.
func extractLineTSFast(line string) (float64, bool) {
	head := line[:min(len(line), 256)]
	const marker = `"timestamp":"`
	idx := strings.Index(head, marker)
	if idx < 0 {
		return 0, false
	}
	rest := head[idx+len(marker):]
	end := strings.IndexByte(rest, '"')
	if end <= 0 {
		return 0, false
	}
	return parseISOTS(rest[:end])
}

// fastHandleCodexLine avoids full map[string]any JSON decoding for massive transcript lines
// whose payloads are ignored by processRecord (encrypted thought blocks, item_completed, tool outputs, world_state).
func (p *chatParser) fastHandleCodexLine(line []byte) bool {
	head := string(line[:min(len(line), 256)])
	if line[0] != '{' {
		return false
	}
	contains := func(key string) bool { return bytes.Contains(line, []byte(key)) }
	hasUsage := func() bool {
		return strings.Contains(head, `"usage"`) || bytes.Contains(line[max(0, len(line)-256):], []byte(`"usage"`))
	}
	toolResult := false
	switch {
	case strings.Contains(head, `"type":"world_state"`), strings.Contains(head, `"type":"token_usage_record"`):
	case strings.Contains(head, `"type":"turn_context"`):
		if contains(`"model"`) {
			return false
		}
	case strings.Contains(head, `"type":"event_msg"`):
		if contains(`"token_count"`) || contains(`"turn_trigger"`) || contains(`"subagent"`) {
			return false
		}
	case strings.Contains(head, `"type":"TOOL_RESULT"`), strings.Contains(head, `"type":"TOOL_OUTPUT"`), strings.Contains(head, `"type":"GENERIC"`):
		if hasUsage() || contains("Completed At:") {
			return false
		}
		toolResult = true
	case strings.Contains(head, `"type":"CHECKPOINT"`), strings.Contains(head, `"type":"ERROR_MESSAGE"`):
		if strings.Contains(head, `"usage"`) {
			return false
		}
	case strings.Contains(head, `"type":"response_item"`):
		toolResult = strings.Contains(head, `"type":"custom_tool_call_output"`) || strings.Contains(head, `"type":"function_call_output"`)
		if hasUsage() || (!toolResult && !strings.Contains(head, `"encrypted_content"`)) {
			return false
		}
	default:
		return false
	}
	// Session flags can follow a large payload. Resolve their actual values
	// through processRecord before accepting an otherwise ignorable record.
	hasKey := func(key string) bool { return contains(`"` + key + `"`) }
	if hasKey("isMeta") || slices.ContainsFunc(subagentBoolKeys, hasKey) || slices.ContainsFunc(subagentIDKeys, hasKey) {
		return false
	}
	// Validate before mutating counters, but do not decode large ignored payloads.
	if !json.Valid(line) {
		p.info.InvalidLines++
	} else if toolResult && !p.skippingAutoTurn {
		ts, hasTS := extractLineTSFast(head)
		if hasTS && p.firstTS == 0 {
			p.firstTS = ts
		}
		p.addToolRes(ts, hasTS, 0)
	}
	return true
}

// ParseChatFile parses a `.jsonl`, `.jsonl.gz`, `.jsonl.zst`, single-document `.json`, or Markdown `.md`
// transcript read-only up to maxBytes, skipping individual lines > maxLineBytes.
func ParseChatFile(app, path string, maxBytes, maxLineBytes int) *ChatTurn {
	chat, _ := parseChatFileWithStatus(app, path, maxBytes, maxLineBytes)
	return chat
}

func parseChatFileWithStatus(app, path string, maxBytes, maxLineBytes int) (*ChatTurn, bool) {
	limits := limitsForTranscript(false)
	limits.maxBytes = cmp.Or(maxBytes, limits.maxBytes)
	limits.maxLineBytes = cmp.Or(maxLineBytes, limits.maxLineBytes)
	chat, info := readTranscript(app, path, limits)
	return chat, info.Automated
}

func parseTranscript(app, path string, full bool) (*ChatTurn, readInfo) {
	limits := limitsForTranscript(full)
	// Whole JSON documents must fit in memory even in a full audit.
	if strings.HasSuffix(strings.ToLower(path), ".json") {
		limits.maxBytes = DefaultMaxBytes
	}
	return readTranscript(app, path, limits)
}

func readTranscript(app, path string, limits transcriptLimits) (*ChatTurn, readInfo) {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, readInfo{Unreadable: true}
	}
	low := strings.ToLower(path)
	if strings.HasSuffix(low, ".json") && fi.Size() > int64(limits.maxBytes) {
		return nil, readInfo{Truncated: true}
	}
	r, finish, err := openTranscriptReader(path)
	if err != nil {
		return nil, readInfo{Unreadable: true}
	}
	p := &chatParser{limits: limits, turnIdx: -1, prevCodexTotalTok: -1, sessionHookSeen: make(map[string]bool)}
	switch {
	case strings.HasSuffix(low, ".md"):
		p.parseMarkdown(r)
	case strings.HasSuffix(low, ".json"):
		p.parseDocument(r)
	default:
		p.scanBoundedLines(r, func(raw []byte) bool {
			line := bytes.TrimSpace(raw)
			if len(line) == 0 {
				return false
			}
			if !utf8.Valid(line) {
				p.info.InvalidLines++
				return false
			}
			if p.fastHandleCodexLine(line) {
				return false
			}
			var obj map[string]any
			if json.Unmarshal(line, &obj) != nil || obj == nil {
				p.info.InvalidLines++
				return false
			}
			return p.processRecord(obj)
		})
	}
	if err := finish(p.info.Automated || p.info.Truncated || p.info.Unreadable); err != nil {
		p.info.Unreadable, p.info.Automated = true, false
	}
	if p.info.Unreadable || p.info.Automated {
		return nil, p.info
	}
	if len(p.userMsgs) == 0 {
		p.info.Automated = p.info.SkippedAutoTurns > 0 || (p.seenSysMessage && p.toolCalls > 0)
		return nil, p.info
	}
	if p.seenSynthetic && !p.seenRealModel && p.toolCalls == 0 {
		p.info.Synthetic = true
		return nil, p.info
	}
	if isAutomatedSession(p.turns) {
		p.info.Automated = true
		return nil, p.info
	}
	canon, _ := canonicalPath(path)
	return &ChatTurn{
		SessionID: deriveSessionID(path), App: app, Path: canon, Model: p.model,
		UserMessages: p.userMsgs, AssistantMessages: p.asstMsgs,
		ToolCalls: p.toolCalls, SearchToolCalls: p.searchCalls, SearchQueries: p.searchQueries,
		ApproxTokens: p.tokensTotal, Mtime: float64(fi.ModTime().UnixNano()) / 1e9,
		FirstTS: p.firstTS, Turns: p.turns, HookInjectedTerms: p.sessionHookTerms,
	}, p.info
}

func (p *chatParser) parseDocument(r io.Reader) {
	var doc any
	raw, readErr := io.ReadAll(io.LimitReader(r, int64(p.limits.maxBytes)+1))
	if readErr != nil {
		p.info.Unreadable = true
		return
	}
	if len(raw) > p.limits.maxBytes {
		p.info.Truncated = true
		return
	}
	if !utf8.Valid(raw) {
		p.info.InvalidLines++
		return
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	err := dec.Decode(&doc)
	if err == nil {
		// A second top-level value, even a valid one, violates the document format.
		_, err = dec.Token()
		if err == io.EOF {
			err = nil
		} else if err == nil {
			p.info.InvalidLines++
			return
		}
	}
	if err != nil {
		var syntax *json.SyntaxError
		switch {
		case err == io.EOF:
			// Empty document.
		case err == io.ErrUnexpectedEOF || errors.As(err, &syntax):
			p.info.InvalidLines++
		default:
			p.info.Unreadable = true
		}
		return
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
		if records == nil {
			p.processRecord(v)
			return
		}
		if isSkippedSessionMeta(v) {
			p.info.Automated = true
			return
		}
	default:
		p.info.InvalidLines++
		return
	}
	for _, el := range records {
		if obj := asMap(el); obj == nil {
			p.info.InvalidLines++
		} else if p.processRecord(obj) || p.info.Truncated {
			return
		}
	}
}
