package audit_test

import (
	"compress/gzip"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/rfc1180/englessias/internal/audit"
	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/hooks"
	"github.com/rfc1180/englessias/internal/lexicon"
)

func writeJSONL(t *testing.T, path string, rows ...map[string]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	var lines []string
	for _, r := range rows {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		lines = append(lines, string(b))
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestParseChatFileTokensStructuredSearchAndStreaming(t *testing.T) {
	dir := t.TempDir()
	c := filepath.Join(dir, "tokens.jsonl")
	writeJSONL(t, c,
		map[string]any{
			"role":    "user",
			"content": "check why prose mentions grep without calling a tool",
			"usage":   map[string]any{"input_tokens": 1000, "output_tokens": 500, "total_tokens": 1500},
		},
		map[string]any{"type": "PLANNER_RESPONSE", "content": "You can run grep manually later."},
		map[string]any{
			"role":    "assistant",
			"usage":   map[string]any{"input_tokens": 200, "output_tokens": 100, "cache_read_input_tokens": 50},
			"content": []any{map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "foxbot"}}},
		},
	)

	turn := audit.ParseChatFile("src", c, 0, 0)
	if turn == nil {
		t.Fatalf("expected non-nil ChatTurn")
	}
	if turn.ApproxTokens != 1850 {
		t.Errorf("ApproxTokens = %d, want 1850 (no double-counting)", turn.ApproxTokens)
	}
	if turn.ToolCalls != 1 || turn.SearchToolCalls != 1 || len(turn.SearchQueries) != 1 || !strings.Contains(turn.SearchQueries[0], "foxbot") {
		t.Errorf("unexpected tool stats: calls=%d search=%d queries=%v", turn.ToolCalls, turn.SearchToolCalls, turn.SearchQueries)
	}

	// Large file streaming prefix + hidden dir ** glob + Codex list shell + >150KB line skip
	hiddenTr := filepath.Join(dir, "sessions", "sess-abc", ".system_generated", "logs", "transcript.jsonl")
	_ = os.MkdirAll(filepath.Dir(hiddenTr), 0o755)
	hugeLine, _ := json.Marshal(map[string]any{"role": "assistant", "content": strings.Repeat("A", 170_000)})
	l1, _ := json.Marshal(map[string]any{"role": "user", "content": "<environment_context>hidden</environment_context>"})
	l2, _ := json.Marshal(map[string]any{"role": "user", "isMeta": true, "content": "meta ignored"})
	l3, _ := json.Marshal(map[string]any{"role": "user", "content": "проверь ёжик и фоксбот"})
	l4, _ := json.Marshal(map[string]any{
		"type": "response_item",
		"payload": map[string]any{
			"type":      "function_call",
			"name":      "shell",
			"arguments": `{"command":["bash","-lc","\"rg\" 'foxbot' ."]}`,
		},
	})
	var bigBuf strings.Builder
	bigBuf.WriteString(string(l1) + "\n" + string(l2) + "\n" + string(l3) + "\n" + string(l4) + "\n")
	for i := 0; i < 16; i++ {
		bigBuf.Write(hugeLine)
		bigBuf.WriteByte('\n')
	}
	_ = os.WriteFile(hiddenTr, []byte(bigBuf.String()), 0o644)

	parsedBig := audit.ParseChatFile("codex", hiddenTr, 0, 0)
	if parsedBig == nil || len(parsedBig.UserMessages) != 1 || parsedBig.UserMessages[0] != "проверь ёжик и фоксбот" || parsedBig.SearchToolCalls != 1 {
		t.Fatalf("streaming large transcript mismatch: %+v", parsedBig)
	}
	foundHidden := audit.DiscoverChatFiles([]config.SourceSpec{{Glob: filepath.Join(dir, "sessions", "**", "*.jsonl")}}, 10, "")
	if len(foundHidden) != 1 {
		t.Fatalf("expected hidden ** glob to find 1 file, got %d", len(foundHidden))
	}

	// Prefix streaming when file exceeds maxBytes
	smallCap := filepath.Join(dir, "big_cap.jsonl")
	head1, _ := json.Marshal(map[string]any{"role": "user", "content": "проверь пайплайн"})
	head2, _ := json.Marshal(map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "pipeline"}}}})
	tail, _ := json.Marshal(map[string]any{"role": "user", "content": "позднее сообщение после лимита"})
	_ = os.WriteFile(smallCap, []byte(string(head1)+"\n"+string(head2)+"\n"+strings.Repeat(string(tail)+"\n", 200)), 0o644)
	capped := audit.ParseChatFile("codex", smallCap, 1200, 0)
	if capped == nil || capped.UserMessages[0] != "проверь пайплайн" || capped.SearchToolCalls != 1 || len(capped.UserMessages) >= 50 {
		t.Fatalf("maxBytes prefix streaming failed: %+v", capped)
	}

	// .jsonl.zst support (via zstd CLI when available)
	if audit.ZstdAvailable() {
		srcPlain := filepath.Join(dir, "rollout-sample.jsonl")
		zstPath := filepath.Join(dir, "rollout-sample.jsonl.zst")
		_ = os.WriteFile(srcPlain, []byte(string(head1)+"\n"+string(head2)+"\n"), 0o644)
		if err := exec.Command("zstd", "-q", "-f", srcPlain, "-o", zstPath).Run(); err == nil {
			zParsed := audit.ParseChatFile("codex", zstPath, 0, 0)
			if zParsed == nil || zParsed.SessionID != "rollout-sample" || zParsed.SearchToolCalls != 1 {
				t.Fatalf("zst parse failed: %+v", zParsed)
			}
		}
	}
}

func TestAuditCompletedAtWallTimeCapWebExclusionCronSkipAndHookAssist(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")

	// Nested .system_generated/logs transcript with args, Completed At, email redaction
	t1 := filepath.Join(dir, "sessions", "11111111-2222-3333-4444-555555555555", ".system_generated", "logs", "transcript.jsonl")
	writeJSONL(t, t1,
		map[string]any{"type": "USER_INPUT", "timestamp": "2026-12-10T10:00:00Z", "content": "<USER_REQUEST>проверь фоксботом логи для alice@example.com</USER_REQUEST>"},
		map[string]any{"type": "PLANNER_RESPONSE", "timestamp": "2026-12-10T10:00:04Z", "usage": map[string]any{"total_tokens": 1800}, "tool_calls": []any{map[string]any{"name": "grep_search", "args": map[string]any{"Query": "foxbot"}}}},
		map[string]any{"type": "GENERIC", "timestamp": "2026-12-10T10:00:05Z", "content": "3 matches\nCompleted At: 2026-12-10T10:00:09Z"},
		map[string]any{"type": "PLANNER_RESPONSE", "timestamp": "2026-12-10T10:00:25Z", "usage": map[string]any{"total_tokens": 3000}, "content": "Found foxbot logs."},
	)

	// Idle gap 400s -> capped at 90.0s
	t2 := filepath.Join(dir, "sessions", "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", ".system_generated", "logs", "transcript.jsonl")
	writeJSONL(t, t2,
		map[string]any{"type": "USER_INPUT", "timestamp": "2026-12-11T10:00:00Z", "content": "<USER_REQUEST>посмотри nebulaops конфиг</USER_REQUEST>"},
		map[string]any{"type": "PLANNER_RESPONSE", "timestamp": "2026-12-11T10:06:40Z", "usage": map[string]any{"total_tokens": 900}, "tool_calls": []any{map[string]any{"name": "grep_search", "args": map[string]any{"Query": "nebulaops"}}}},
		map[string]any{"type": "GENERIC", "timestamp": "2026-12-11T10:06:41Z", "content": "ok\nCompleted At: 2026-12-11T10:06:44Z"},
	)

	rep := audit.RunAudit(audit.AuditOptions{
		Limit:       10,
		TopSessions: 10,
		Base:        root,
		ChatFiles:   []audit.ChatFileRef{{App: "agent", Path: t1}, {App: "agent", Path: t2}},
	})
	if rep.SessionsScanned != 2 || rep.ChatsWithTermFriction != 2 || rep.CrossScriptSearchSessions != 1 {
		t.Fatalf("unexpected audit counts: %+v", rep)
	}
	if rep.FrictionTokens != 2700 || math.Abs(rep.FrictionWallTimeSec-99.0) > 0.1 || math.Abs(rep.FrictionSecMax-90.0) > 0.1 || math.Abs(rep.FrictionSecMedian-49.5) > 0.1 {
		t.Fatalf("unexpected wall time/tokens: sec=%.1f max=%.1f med=%.1f tok=%d",
			rep.FrictionWallTimeSec, rep.FrictionSecMax, rep.FrictionSecMedian, rep.FrictionTokens)
	}
	if rep.TopFrictionSessions[0].SessionID != "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee" {
		t.Fatalf("expected 90s session first, got %s", rep.TopFrictionSessions[0].SessionID)
	}
	prev1 := rep.TopFrictionSessions[1].PromptPreview
	if strings.Contains(prev1, "alice@example.com") || !strings.Contains(prev1, "<REDACTED:email>") {
		t.Errorf("email not redacted from preview: %q", prev1)
	}

	// Web search exclusion, cron skip, exec/subagent skip, memory lookup
	cWeb := filepath.Join(dir, "web.jsonl")
	writeJSONL(t, cWeb,
		map[string]any{"role": "user", "content": "найди документацию про foxbot", "timestamp": "2026-12-12T08:00:00Z"},
		map[string]any{"role": "assistant", "timestamp": "2026-12-12T08:00:06Z", "content": []any{
			map[string]any{"type": "tool_use", "name": "search_web", "args": map[string]any{"query": "foxbot"}},
			map[string]any{"type": "tool_use", "name": "browser_search", "args": map[string]any{"query": "foxbot"}},
		}},
	)
	cCron := filepath.Join(dir, "cron.jsonl")
	writeJSONL(t, cCron,
		map[string]any{"type": "event_msg", "payload": map[string]any{"turn_trigger": "automation_cron_daily"}},
		map[string]any{"payload": map[string]any{"type": "message", "role": "user", "content": "проверь foxbot"}},
	)
	cExec := filepath.Join(dir, "exec.jsonl")
	writeJSONL(t, cExec,
		map[string]any{"type": "session_meta", "payload": map[string]any{"source": "exec"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "проверь пайплайн"}},
	)
	cSub := filepath.Join(dir, "sub.jsonl")
	writeJSONL(t, cSub,
		map[string]any{"type": "session_meta", "payload": map[string]any{"source": map[string]any{"subagent": map[string]any{"depth": 1}}}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "проверь пайплайн"}},
	)
	cMem := filepath.Join(dir, "mem.jsonl")
	writeJSONL(t, cMem,
		map[string]any{"type": "USER_INPUT", "timestamp": "2026-12-12T09:00:00Z", "content": "что там с кэшем?"},
		map[string]any{"type": "PLANNER_RESPONSE", "timestamp": "2026-12-12T09:00:05Z", "usage": map[string]any{"total_tokens": 700}, "tool_calls": []any{map[string]any{"name": "run_command", "args": map[string]any{"CommandLine": "memory-search 'кэш'"}}}},
		map[string]any{"type": "GENERIC", "timestamp": "2026-12-12T09:00:07Z", "content": "hit\nCompleted At: 2026-12-12T09:00:07Z"},
	)

	if audit.ParseChatFile("codex", cCron, 0, 0) != nil || audit.ParseChatFile("codex", cExec, 0, 0) != nil || audit.ParseChatFile("codex", cSub, 0, 0) != nil {
		t.Fatalf("cron/exec/subagent sessions must be skipped")
	}
	repFilt := audit.RunAudit(audit.AuditOptions{
		Limit: 10, Base: root,
		ChatFiles: []audit.ChatFileRef{
			{App: "agent", Path: cWeb}, {App: "codex", Path: cCron},
			{App: "codex", Path: cExec}, {App: "codex", Path: cSub}, {App: "agent", Path: cMem},
		},
	})
	if repFilt.SessionsScanned != 2 || repFilt.ChatsWithTermFriction != 1 || repFilt.MemoryLookupSessions != 1 || math.Abs(repFilt.FrictionWallTimeSec-7.0) > 0.1 {
		t.Fatalf("unexpected filtered audit: %+v", repFilt)
	}

	// Codex JS exec web exclusion & long Promise.allSettled
	cJS := filepath.Join(dir, "codex_js.jsonl")
	jsWeb := `await tools.web__run({search_query:[{q:"find pipeline docs"}]});`
	jsLocal := "const pad = '" + strings.Repeat("x", 450) + "';\n" +
		`await Promise.allSettled([tools.exec_command({cmd:"rg -i 'pipeline' ~/Projects"}), tools.exec_command({cmd:"grep -rn 'foxbot' ."})]);`
	writeJSONL(t, cJS,
		map[string]any{"type": "session_meta", "payload": map[string]any{"source": "vscode"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "# AGENTS.md\nrules"}},
		map[string]any{"type": "response_item", "timestamp": "2026-12-12T10:00:00Z", "payload": map[string]any{"type": "message", "role": "user", "content": "проверь пайплайн и фоксбот"}},
		map[string]any{"type": "response_item", "timestamp": "2026-12-12T10:00:04Z", "payload": map[string]any{"type": "custom_tool_call", "name": "exec", "input": jsWeb}},
		map[string]any{"type": "response_item", "timestamp": "2026-12-12T10:00:08Z", "payload": map[string]any{"type": "custom_tool_call", "name": "exec", "input": jsLocal}},
	)
	repJS := audit.RunAudit(audit.AuditOptions{Limit: 10, TopSessions: 5, Base: root, ChatFiles: []audit.ChatFileRef{{App: "codex", Path: cJS}}})
	if repJS.CrossScriptSearchSessions != 1 || repJS.TargetedSearchCalls != 1 {
		t.Fatalf("codex JS audit mismatch: %+v", repJS)
	}

	// Hook-assisted turn suppresses false-positive friction for covered terms while keeping uncovered terms
	cHooked := filepath.Join(dir, "hooked.jsonl")
	writeJSONL(t, cHooked,
		map[string]any{"type": "USER_INPUT", "timestamp": "2026-12-12T12:00:00Z", "content": "<USER_REQUEST>почини графана на сервере</USER_REQUEST>"},
		map[string]any{"type": "SYSTEM_MESSAGE", "timestamp": "2026-12-12T12:00:01Z", "content": "[englessias] Grafana — observability dashboard"},
		map[string]any{"type": "PLANNER_RESPONSE", "timestamp": "2026-12-12T12:00:04Z", "tool_calls": []any{map[string]any{"name": "run_command", "args": map[string]any{"CommandLine": "rg -i grafana /etc/grafana"}}}},
	)
	cPartial := filepath.Join(dir, "partial_hook.jsonl")
	writeJSONL(t, cPartial,
		map[string]any{"type": "session_meta", "payload": map[string]any{"source": "vscode"}},
		map[string]any{"type": "response_item", "timestamp": "2026-12-12T12:10:00Z", "payload": map[string]any{"type": "message", "role": "user", "content": "проверь графана и фоксбот"}},
		map[string]any{"type": "response_item", "timestamp": "2026-12-12T12:10:01Z", "payload": map[string]any{"type": "message", "role": "developer", "content": []any{map[string]any{"type": "input_text", "text": "Lexicon hint.\nGrafana — observability dashboard"}}}},
		map[string]any{"type": "response_item", "timestamp": "2026-12-12T12:10:04Z", "payload": map[string]any{"type": "custom_tool_call", "name": "exec", "input": `await tools.exec_command({cmd:"rg -i grafana /etc/grafana"})`}},
		map[string]any{"type": "response_item", "timestamp": "2026-12-12T12:10:07Z", "payload": map[string]any{"type": "custom_tool_call", "name": "exec", "input": `await tools.exec_command({cmd:"rg -i foxbot ."})`}},
	)
	repHook := audit.RunAudit(audit.AuditOptions{Limit: 10, TopSessions: 5, Base: root, ChatFiles: []audit.ChatFileRef{{App: "agent", Path: cHooked}, {App: "codex", Path: cPartial}}})
	if repHook.HookAssistedSessions != 2 || repHook.ChatsWithTermFriction != 1 || len(repHook.TopFrictionSessions) != 1 ||
		len(repHook.TopFrictionSessions[0].HuntedTerms) != 1 || repHook.TopFrictionSessions[0].HuntedTerms[0] != "фоксбот" {
		t.Fatalf("hook-assisted suppression mismatch: %+v", repHook)
	}
}

func TestDiacriticsRedactMarkdownImpactAndDoctor(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	_, _ = lexicon.ImportTSVText(lexicon.DemoTSV(), root, "example")

	// German diacritic cross-script hunt & Spanish clarification + Markdown redaction
	cDE := filepath.Join(dir, "de_session.jsonl")
	writeJSONL(t, cDE,
		map[string]any{"role": "user", "timestamp": "2026-12-12T10:00:00Z", "content": "Prüfe die Straße Einstellung für bob@example.com"},
		map[string]any{"role": "assistant", "timestamp": "2026-12-12T10:00:06Z", "usage": map[string]any{"total_tokens": 1100}, "content": []any{map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "strasse"}}}},
	)
	cES := filepath.Join(dir, "es_session.jsonl")
	writeJSONL(t, cES,
		map[string]any{"role": "user", "timestamp": "2026-12-12T11:00:00Z", "content": "No, me refiero a configuración del módulo para bob@example.com"},
		map[string]any{"role": "assistant", "timestamp": "2026-12-12T11:00:05Z", "content": "Entendido."},
	)
	repOpen := audit.RunAudit(audit.AuditOptions{Limit: 10, TopSessions: 10, Base: root, ChatFiles: []audit.ChatFileRef{{App: "src", Path: cDE}, {App: "src", Path: cES}}})
	if repOpen.CrossScriptSearchSessions != 1 || repOpen.ClarificationSessions != 1 {
		t.Fatalf("diacritics audit mismatch: %+v", repOpen)
	}
	mdOpen := audit.FormatAuditMarkdown(repOpen, false)
	mdRed := audit.FormatAuditMarkdown(repOpen, true)
	if !strings.Contains(mdOpen, "| Prompt |") || strings.Contains(mdRed, "| Prompt |") || strings.Contains(mdRed, "de_session") || !strings.Contains(mdRed, "anon-") {
		t.Fatalf("markdown redact check failed")
	}

	// 0-session baseline guard
	emptyRoot := filepath.Join(dir, "empty_base")
	rep0 := audit.RunAudit(audit.AuditOptions{Limit: 10, SaveBaseline: true, Base: emptyRoot, ChatFiles: []audit.ChatFileRef{}})
	if rep0.BaselineWarning == "" {
		t.Errorf("expected baseline warning on 0 sessions")
	}
	if _, err := os.Stat(filepath.Join(emptyRoot, "baseline.json")); !os.IsNotExist(err) {
		t.Errorf("baseline.json must not be created for 0 sessions")
	}

	// Honest impact lifecycle: insufficient_baseline -> insufficient_data -> ready
	cFric := filepath.Join(dir, "fric.jsonl")
	writeJSONL(t, cFric,
		map[string]any{"role": "user", "content": "подключи foxbot к локальному индексу"},
		map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"q": "foxbot"}}}},
	)
	cClean := filepath.Join(dir, "clean.jsonl")
	writeJSONL(t, cClean,
		map[string]any{"role": "user", "content": "посмотри код и исправь ошибку в файле"},
		map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"q": "def main"}}}},
	)

	hooks.ResolvePrompt("подними контейнер докером", "", 0, root, true)
	hooks.ResolvePrompt("проверь webhook", "", 0, root, true)

	// 2-session baseline -> insufficient_baseline
	audit.RunAudit(audit.AuditOptions{Limit: 10, SaveBaseline: true, Base: root, ChatFiles: []audit.ChatFileRef{{App: "s", Path: cFric}, {App: "s", Path: cClean}}})
	impSmall := audit.ComputeImpact(audit.ImpactOptions{Days: 7, Base: root, PostChatFiles: []audit.ChatFileRef{{App: "s", Path: cFric}}})
	if impSmall.Observed.HintsFired < 2 || impSmall.Observed.DeformedTermRescues < 1 || impSmall.BeforeAfter.Status != "insufficient_baseline" {
		t.Fatalf("expected insufficient_baseline, got %+v", impSmall)
	}

	// 10-session baseline (50% friction)
	var baseFiles []audit.ChatFileRef
	for i := 0; i < 5; i++ {
		bf := filepath.Join(dir, "base10", "bf"+string(rune('a'+i))+".jsonl")
		bc := filepath.Join(dir, "base10", "bc"+string(rune('a'+i))+".jsonl")
		rawF, _ := os.ReadFile(cFric)
		rawC, _ := os.ReadFile(cClean)
		_ = os.MkdirAll(filepath.Dir(bf), 0o755)
		_ = os.WriteFile(bf, rawF, 0o644)
		_ = os.WriteFile(bc, rawC, 0o644)
		baseFiles = append(baseFiles, audit.ChatFileRef{App: "s", Path: bf}, audit.ChatFileRef{App: "s", Path: bc})
	}
	rep10 := audit.RunAudit(audit.AuditOptions{Limit: 20, SaveBaseline: true, Base: root, ChatFiles: baseFiles})
	if rep10.SessionsScanned != 10 || rep10.ChatsWithTermFrictionPct != 50.0 {
		t.Fatalf("expected 10 sessions 50%% friction, got %+v", rep10)
	}

	// <10 post sessions -> insufficient_data
	impWait := audit.ComputeImpact(audit.ImpactOptions{Days: 7, Base: root, PostChatFiles: []audit.ChatFileRef{{App: "s", Path: cClean}}})
	if impWait.BeforeAfter.Status != "insufficient_data" {
		t.Fatalf("expected insufficient_data, got %+v", impWait.BeforeAfter)
	}

	// 10 strictly post-baseline sessions -> ready (-50% delta)
	future := time.Now().Add(20 * time.Second)
	var postFiles []audit.ChatFileRef
	for i := 0; i < 10; i++ {
		pf := filepath.Join(dir, "post10", "p"+string(rune('a'+i))+".jsonl")
		writeJSONL(t, pf, map[string]any{"role": "user", "content": "проверь docker контейнер"})
		mt := future.Add(time.Duration(i) * time.Second)
		_ = os.Chtimes(pf, mt, mt)
		postFiles = append(postFiles, audit.ChatFileRef{App: "post", Path: pf})
	}
	impReady := audit.ComputeImpact(audit.ImpactOptions{Days: 7, Base: root, PostChatFiles: postFiles})
	if impReady.BeforeAfter.Status != "ready" || impReady.BeforeAfter.PostSessions != 10 || impReady.BeforeAfter.DeltaFrictionPct != -50.0 {
		t.Fatalf("expected ready -50%% delta, got %+v", impReady.BeforeAfter)
	}

	// ParseUTC exactness
	if got := audit.ParseUTC("2026-07-01T00:00:00Z"); got != 1782864000.0 {
		t.Fatalf("ParseUTC = %f, want 1782864000", got)
	}

	// Doctor checks: 0-match glob & scalar history_sources
	cfg, _ := config.Load(root, true)
	cfg.HistorySources = []config.SourceSpec{{Glob: filepath.Join(dir, "nonexistent", "*.jsonl")}}
	_, _ = config.Save(cfg, root)
	doc := audit.RunDoctor(root)
	hasZeroWarn := false
	for _, w := range doc.Warnings {
		if strings.Contains(w, "matched 0 files") {
			hasZeroWarn = true
		}
	}
	if !hasZeroWarn {
		t.Errorf("expected 0-match glob warning in doctor: %v", doc.Warnings)
	}

	_ = os.WriteFile(filepath.Join(root, "config.json"), []byte(`{"version":1,"history_sources":"~/wrong/*.jsonl"}`), 0o600)
	doc2 := audit.RunDoctor(root)
	hasScalarWarn := false
	for _, w := range doc2.Warnings {
		if strings.Contains(w, "must be a JSON list") {
			hasScalarWarn = true
		}
	}
	if !hasScalarWarn {
		t.Errorf("expected scalar history_sources warning in doctor: %v", doc2.Warnings)
	}
}

func TestMultiFormatTranscriptsJSONClaudeMultiBlockAndAiderMD(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")

	// 1. Gemini CLI single-file .json transcript (messages[], gemini role, toolCalls[], tokens{})
	gemPath := filepath.Join(dir, "gemini-session.json")
	gemDoc := map[string]any{
		"messages": []any{
			map[string]any{"type": "user", "timestamp": "2026-12-13T10:00:00Z", "content": "проверь фоксбот конфиг"},
			map[string]any{
				"type":      "gemini",
				"timestamp": "2026-12-13T10:00:04Z",
				"content":   "Looking for foxbot.",
				"tokens":    map[string]any{"input": 800, "output": 200, "cached": 100},
				"toolCalls": []any{
					map[string]any{"name": "grep_search", "args": map[string]any{"query": "foxbot"}},
				},
			},
		},
	}
	bGem, _ := json.Marshal(gemDoc)
	_ = os.WriteFile(gemPath, bGem, 0o644)
	gTurn := audit.ParseChatFile("gemini", gemPath, 0, 0)
	if gTurn == nil || len(gTurn.UserMessages) != 1 || gTurn.ApproxTokens != 1100 || gTurn.SearchToolCalls != 1 {
		t.Fatalf("Gemini .json parse failed: %+v", gTurn)
	}

	// 2. Cline array .json transcript + model role
	clinePath := filepath.Join(dir, "api_conversation_history.json")
	clineDoc := []any{
		map[string]any{"role": "user", "timestamp": "2026-12-13T11:00:00Z", "content": []any{map[string]any{"type": "text", "text": "посмотри небула сервис"}}},
		map[string]any{
			"role":      "model",
			"timestamp": "2026-12-13T11:00:05Z",
			"content":   []any{map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "nebulaops"}}},
		},
	}
	bCline, _ := json.Marshal(clineDoc)
	_ = os.WriteFile(clinePath, bCline, 0o644)
	cTurn := audit.ParseChatFile("cline", clinePath, 0, 0)
	if cTurn == nil || len(cTurn.UserMessages) != 1 || cTurn.SearchToolCalls != 1 {
		t.Fatalf("Cline array .json parse failed: %+v", cTurn)
	}

	// 3. Claude Code multi-block <system-reminder> user message + isMeta hook context
	claudePath := filepath.Join(dir, "claude-multiblock.jsonl")
	writeJSONL(t, claudePath,
		map[string]any{
			"role":    "user",
			"isMeta":  true,
			"content": "englessias lexicon (advisory):\n- Redis — In-memory store",
		},
		map[string]any{
			"role":      "user",
			"timestamp": "2026-12-13T12:00:00Z",
			"content": []any{
				map[string]any{"type": "text", "text": "<system-reminder>\nenglessias lexicon (advisory):\n- Grafana — Observability dashboard\n</system-reminder>"},
				map[string]any{"type": "text", "text": "почини графана на сервере"},
			},
		},
		map[string]any{
			"role":      "assistant",
			"timestamp": "2026-12-13T12:00:03Z",
			"content":   []any{map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "grafana"}}},
		},
	)
	clTurn := audit.ParseChatFile("claude", claudePath, 0, 0)
	if clTurn == nil || len(clTurn.UserMessages) != 1 || clTurn.UserMessages[0] != "почини графана на сервере" {
		t.Fatalf("Claude multi-block parse failed: %+v", clTurn)
	}
	if len(clTurn.HookInjectedTerms) < 2 {
		t.Fatalf("expected both isMeta (Redis) and <system-reminder> (Grafana) hook terms, got %v", clTurn.HookInjectedTerms)
	}
	repClaude := audit.RunAudit(audit.AuditOptions{
		Limit: 10, Base: root, ChatFiles: []audit.ChatFileRef{{App: "claude", Path: claudePath}},
	})
	if repClaude.HookAssistedSessions != 1 || repClaude.ChatsWithTermFriction != 0 {
		t.Fatalf("expected hook-assisted suppression on Claude multi-block session, got %+v", repClaude)
	}

	// 4. Aider Markdown .md transcript (fenced #### ignored)
	aiderPath := filepath.Join(dir, ".aider.chat.history.md")
	aiderMD := strings.Join([]string{
		"# aider chat started at 2026-12-13 13:00:00",
		"",
		"#### fix the docker config",
		"",
		"Sure, here is a snippet:",
		"```markdown",
		"#### not a real user prompt",
		"```",
		"",
		"#### check redis cache",
		"",
		"Done.",
	}, "\n") + "\n"
	_ = os.WriteFile(aiderPath, []byte(aiderMD), 0o644)
	aTurn := audit.ParseChatFile("aider", aiderPath, 0, 0)
	if aTurn == nil || len(aTurn.UserMessages) != 2 || aTurn.UserMessages[0] != "fix the docker config" || aTurn.UserMessages[1] != "check redis cache" {
		t.Fatalf("Aider .md parse failed: %+v", aTurn)
	}
}

func writeJSONLGz(t *testing.T, path string, rows ...map[string]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create gz: %v", err)
	}
	gz := gzip.NewWriter(f)
	for _, r := range rows {
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if _, err := gz.Write(append(b, '\n')); err != nil {
			t.Fatalf("write gz: %v", err)
		}
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gz: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close file: %v", err)
	}
}

func TestGzipTranscriptWrappersSyntheticModelsAndHomePathStripping(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")

	// 1. .jsonl.gz streaming parse & audit (clean stem + nested transcript.jsonl.gz + corrupt gz guard)
	gzPath := filepath.Join(dir, "rollout-2026-01.jsonl.gz")
	writeJSONLGz(t, gzPath,
		map[string]any{"type": "session_meta", "payload": map[string]any{"source": "vscode", "model": "gpt-5.4"}},
		map[string]any{"type": "response_item", "timestamp": "2026-12-13T10:00:00Z", "payload": map[string]any{"type": "message", "role": "user", "content": "проверь фоксбот в архиве"}},
		map[string]any{"type": "response_item", "timestamp": "2026-12-13T10:00:04Z", "payload": map[string]any{"type": "function_call", "name": "shell", "arguments": `{"command":["bash","-lc","rg -i foxbot ."]}`}},
	)
	gzTurn := audit.ParseChatFile("codex", gzPath, 0, 0)
	if gzTurn == nil || gzTurn.SessionID != "rollout-2026-01" || gzTurn.Model != "gpt-5.4" || len(gzTurn.UserMessages) != 1 || gzTurn.SearchToolCalls != 1 {
		t.Fatalf("jsonl.gz parse failed: %+v", gzTurn)
	}

	nestedGz := filepath.Join(dir, "sessions", "conv-gz-123", ".system_generated", "logs", "transcript.jsonl.gz")
	writeJSONLGz(t, nestedGz,
		map[string]any{"type": "USER_INPUT", "timestamp": "2026-12-13T10:05:00Z", "content": "<USER_REQUEST>посмотри небула конфиг</USER_REQUEST>"},
		map[string]any{"type": "PLANNER_RESPONSE", "timestamp": "2026-12-13T10:05:03Z", "model": "gemini-2.5-pro", "content": "Checking."},
	)
	nestedTurn := audit.ParseChatFile("antigravity", nestedGz, 0, 0)
	if nestedTurn == nil || nestedTurn.SessionID != "conv-gz-123" || nestedTurn.Model != "gemini-2.5-pro" {
		t.Fatalf("nested transcript.jsonl.gz parse failed: %+v", nestedTurn)
	}

	badGz := filepath.Join(dir, "corrupt.jsonl.gz")
	_ = os.WriteFile(badGz, []byte("not-a-gzip-stream"), 0o644)
	if audit.ParseChatFile("codex", badGz, 0, 0) != nil {
		t.Fatalf("expected corrupt .jsonl.gz to return nil")
	}

	// 2. Skip the 12 Codex system wrappers (case-insensitive, string & multi-block content)
	wrapPath := filepath.Join(dir, "codex-wrappers.jsonl")
	writeJSONL(t, wrapPath,
		map[string]any{"type": "turn_context", "payload": map[string]any{"model": "gpt-5.4-codex"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "<user_info>workspace metadata zebrakey</user_info>"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "<COLLABORATION_MODE>plan mode</COLLABORATION_MODE>"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "<skill>name: deploy</skill>"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "<subagent_notification>worker finished</subagent_notification>"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "<subagent-stop>done</subagent-stop>"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "<external_codex_apps_open_page url=\"https://example.com\">page</external_codex_apps_open_page>"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "<codex_internal_context>internal</codex_internal_context>"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "<send_user_message_question id=\"1\">q</send_user_message_question>"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "# Files mentioned by the user:\n- main.go"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "<turn_aborted>cancelled</turn_aborted>"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "<user_instructions>rules</user_instructions>"}},
		map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "<skills_instructions>skills</skills_instructions>"}},
		map[string]any{
			"type": "response_item", "timestamp": "2026-12-13T11:00:00Z",
			"payload": map[string]any{
				"type": "message", "role": "user",
				"content": []any{
					map[string]any{"type": "input_text", "text": "<user_info>mixed block</user_info>"},
					map[string]any{"type": "input_text", "text": "actual user prompt only"},
				},
			},
		},
	)
	wrapTurn := audit.ParseChatFile("codex", wrapPath, 0, 0)
	if wrapTurn == nil || len(wrapTurn.UserMessages) != 1 || wrapTurn.UserMessages[0] != "actual user prompt only" || wrapTurn.Model != "gpt-5.4-codex" {
		t.Fatalf("wrapper filtering failed: %+v", wrapTurn)
	}

	// 3. Skip <synthetic>-only stub sessions; keep real sessions & populate AuditReport.Models
	synthStub := filepath.Join(dir, "oauth-stub.jsonl")
	writeJSONL(t, synthStub,
		map[string]any{"type": "user", "timestamp": "2026-12-13T12:00:00Z", "message": map[string]any{"role": "user", "content": "fix the build"}},
		map[string]any{"type": "assistant", "timestamp": "2026-12-13T12:00:01Z", "isApiErrorMessage": true, "message": map[string]any{"role": "assistant", "model": "<synthetic>", "content": []any{map[string]any{"type": "text", "text": "OAuth token expired. Please run /login"}}}},
	)
	if got := audit.ParseChatFile("claude", synthStub, 0, 0); got != nil {
		t.Fatalf("expected <synthetic>-only stub to be skipped, got %+v", got)
	}

	// Mixed session: <synthetic> error followed by real model recovery -> kept with first real model
	recoveredClaude := filepath.Join(dir, "claude-recovered.jsonl")
	writeJSONL(t, recoveredClaude,
		map[string]any{"type": "user", "timestamp": "2026-12-13T12:10:00Z", "message": map[string]any{"role": "user", "content": "check billing service"}},
		map[string]any{"type": "assistant", "timestamp": "2026-12-13T12:10:01Z", "message": map[string]any{"role": "assistant", "model": "<synthetic>", "content": "Temporary error"}},
		map[string]any{"type": "assistant", "timestamp": "2026-12-13T12:10:05Z", "message": map[string]any{"role": "assistant", "model": "claude-opus-4-6", "content": "Checked billing service."}},
		map[string]any{"type": "assistant", "timestamp": "2026-12-13T12:10:09Z", "message": map[string]any{"role": "assistant", "model": "claude-sonnet-4-6", "content": "All good."}},
	)
	recTurn := audit.ParseChatFile("claude", recoveredClaude, 0, 0)
	if recTurn == nil || recTurn.Model != "claude-opus-4-6" {
		t.Fatalf("expected recovered Claude session with first real model claude-opus-4-6, got %+v", recTurn)
	}

	repModels := audit.RunAudit(audit.AuditOptions{
		Limit: 20, TopSessions: 10, Base: root,
		ChatFiles: []audit.ChatFileRef{
			{App: "codex", Path: gzPath},
			{App: "antigravity", Path: nestedGz},
			{App: "codex", Path: wrapPath},
			{App: "claude", Path: synthStub},
			{App: "claude", Path: recoveredClaude},
		},
	})
	if repModels.SessionsScanned != 4 {
		t.Fatalf("expected 4 clean sessions (1 synthetic stub skipped), got %d", repModels.SessionsScanned)
	}
	if repModels.Models["gpt-5.4"] != 1 || repModels.Models["gpt-5.4-codex"] != 1 ||
		repModels.Models["gemini-2.5-pro"] != 1 || repModels.Models["claude-opus-4-6"] != 1 {
		t.Fatalf("unexpected AuditReport.Models: %+v", repModels.Models)
	}
	if _, hasSynth := repModels.Models["<synthetic>"]; hasSynth {
		t.Fatalf("<synthetic> must never appear in AuditReport.Models: %+v", repModels.Models)
	}
	if repModels.CrossScriptSearchSessions != 1 {
		t.Fatalf("expected .jsonl.gz cross-script hunt to be counted in RunAudit, got %+v", repModels)
	}

	// Verify Models is omitted in JSON when no session carries a model field
	noModelPath := filepath.Join(dir, "no-model.jsonl")
	writeJSONL(t, noModelPath, map[string]any{"role": "user", "content": "hello world"})
	repNoModel := audit.RunAudit(audit.AuditOptions{Limit: 10, Base: root, ChatFiles: []audit.ChatFileRef{{App: "raw", Path: noModelPath}}})
	bNoModel, err := json.Marshal(repNoModel)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	if strings.Contains(string(bNoModel), `"models"`) {
		t.Fatalf("expected models key omitted when empty, got %s", string(bNoModel))
	}

	// 4. Home-path username stripping (/Users/alice/, /home/bob/, C:\Users\charlie\) + routineTechWords
	homeMac := filepath.Join(dir, "home-mac.jsonl")
	writeJSONL(t, homeMac,
		map[string]any{"role": "user", "timestamp": "2026-12-13T13:00:00Z", "content": "check what alice changed in worktree runtime context"},
		map[string]any{"role": "assistant", "timestamp": "2026-12-13T13:00:03Z", "content": []any{
			map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"path": "/Users/alice/project/foo.go", "pattern": "worktree runtime context"}},
		}},
	)
	homeLinux := filepath.Join(dir, "home-linux.jsonl")
	writeJSONL(t, homeLinux,
		map[string]any{"role": "user", "timestamp": "2026-12-13T13:05:00Z", "content": "review bob pull request evidence documents"},
		map[string]any{"role": "assistant", "timestamp": "2026-12-13T13:05:03Z", "content": []any{
			map[string]any{"type": "tool_use", "name": "run_command", "input": map[string]any{"cmd": "rg -n existing /home/bob/work/bar.py"}},
		}},
	)
	homeWin := filepath.Join(dir, "home-win.jsonl")
	writeJSONL(t, homeWin,
		map[string]any{"role": "user", "timestamp": "2026-12-13T13:10:00Z", "content": "inspect charlie browser scope"},
		map[string]any{"role": "assistant", "timestamp": "2026-12-13T13:10:03Z", "content": []any{
			map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"path": `C:\Users\charlie\project\baz.go`, "pattern": "browser scope"}},
		}},
	)
	repHome := audit.RunAudit(audit.AuditOptions{
		Limit: 10, TopSessions: 10, Base: root,
		ChatFiles: []audit.ChatFileRef{
			{App: "claude", Path: homeMac},
			{App: "claude", Path: homeLinux},
			{App: "claude", Path: homeWin},
		},
	})
	if repHome.SessionsScanned != 3 || repHome.ChatsWithTermFriction != 0 {
		t.Fatalf("OS username in home path or routine tech words falsely flagged as friction: %+v", repHome)
	}

	// Sanity check: explicitly grepping for 'alice' outside the /Users/alice/ prefix STILL flags 'alice'
	realAlice := filepath.Join(dir, "real-alice.jsonl")
	writeJSONL(t, realAlice,
		map[string]any{"role": "user", "timestamp": "2026-12-13T13:20:00Z", "content": "find where alice is configured"},
		map[string]any{"role": "assistant", "timestamp": "2026-12-13T13:20:03Z", "content": []any{
			map[string]any{"type": "tool_use", "name": "run_command", "input": map[string]any{"cmd": "rg -n alice /Users/alice/project/foo.go"}},
		}},
	)
	repRealAlice := audit.RunAudit(audit.AuditOptions{
		Limit: 10, TopSessions: 10, Base: root,
		ChatFiles: []audit.ChatFileRef{{App: "claude", Path: realAlice}},
	})
	if repRealAlice.ChatsWithTermFriction != 1 || len(repRealAlice.TopFrictionSessions) != 1 ||
		len(repRealAlice.TopFrictionSessions[0].HuntedTerms) != 1 || repRealAlice.TopFrictionSessions[0].HuntedTerms[0] != "alice" {
		t.Fatalf("explicit search for alice should still be flagged, got %+v", repRealAlice)
	}
}

func TestMultiSourceRoundRobinInferredLabelsAndAutomatedFiltering(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	now := time.Now()

	// Source 1: Antigravity-shaped path (6 valid + 4 automated classifier/subagent sessions, newer mtime)
	agRoot := filepath.Join(dir, ".gemini", "antigravity-cli", "brain")
	for i := 0; i < 6; i++ {
		p := filepath.Join(agRoot, "conv-valid-"+string(rune('a'+i)), ".system_generated", "logs", "transcript.jsonl")
		writeJSONL(t, p,
			map[string]any{"type": "USER_INPUT", "timestamp": "2026-12-14T10:00:00Z", "content": "<USER_REQUEST>почему падает докер на порту?</USER_REQUEST>"},
			map[string]any{"type": "PLANNER_RESPONSE", "timestamp": "2026-12-14T10:00:02Z", "content": "Проверяю контейнер."},
		)
		mt := now.Add(-time.Duration(i) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}
	autoPrompts := []string{
		"[work-classifier]\nРазбей список активных задач на группы.",
		"You are a prompt classifier. Return only JSON.",
		"keepalive",
		"Ответь ровно одним словом: ok",
	}
	for i, ap := range autoPrompts {
		p := filepath.Join(agRoot, "conv-auto-"+string(rune('a'+i)), ".system_generated", "logs", "transcript.jsonl")
		writeJSONL(t, p,
			map[string]any{"type": "USER_INPUT", "timestamp": "2026-12-14T11:00:00Z", "content": "<USER_REQUEST>" + ap + "</USER_REQUEST>"},
			map[string]any{"type": "PLANNER_RESPONSE", "timestamp": "2026-12-14T11:00:01Z", "content": "{}"},
		)
		// Newer mtime than valid sessions to verify automated sessions do not burn the limit.
		mt := now.Add(time.Duration(i+1) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}

	// Source 2: Codex-shaped path (6 valid + 3 exec/guardian_review/automation sessions, older mtime)
	cxRoot := filepath.Join(dir, ".codex", "sessions", "2026", "12", "14")
	for i := 0; i < 6; i++ {
		p := filepath.Join(cxRoot, "rollout-valid-"+string(rune('a'+i))+".jsonl")
		writeJSONL(t, p,
			map[string]any{"type": "session_meta", "payload": map[string]any{"source": "vscode", "thread_source": "user"}},
			map[string]any{"type": "response_item", "timestamp": "2026-12-13T09:00:00Z", "payload": map[string]any{"type": "message", "role": "user", "content": "fix the broken webhook test"}},
			map[string]any{"type": "response_item", "timestamp": "2026-12-13T09:00:03Z", "payload": map[string]any{"type": "message", "role": "assistant", "content": "Fixed."}},
		)
		mt := now.Add(-time.Duration(100+i) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}
	for i, tsrc := range []string{"guardian_review", "automation", "agent_created_thread"} {
		p := filepath.Join(cxRoot, "rollout-skip-"+string(rune('a'+i))+".jsonl")
		writeJSONL(t, p,
			map[string]any{"type": "session_meta", "payload": map[string]any{"source": "vscode", "thread_source": tsrc}},
			map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": "automated job payload"}},
		)
		mt := now.Add(-time.Duration(50+i) * time.Minute)
		_ = os.Chtimes(p, mt, mt)
	}

	// Source 3: Claude-shaped path with 0 valid sessions (only synthetic stub)
	clRoot := filepath.Join(dir, ".claude", "projects", "demo")
	clStub := filepath.Join(clRoot, "stub.jsonl")
	writeJSONL(t, clStub,
		map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": "ping"}},
		map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "model": "<synthetic>", "content": "expired"}},
	)

	sources := []config.SourceSpec{
		{Glob: filepath.Join(agRoot, "*", ".system_generated", "logs", "transcript.jsonl")},
		{Glob: filepath.Join(cxRoot, "*.jsonl")},
		{Glob: filepath.Join(clRoot, "*.jsonl")},
	}
	rep := audit.RunAudit(audit.AuditOptions{Limit: 8, Base: root, Sources: sources})
	if rep.SessionsScanned != 8 {
		t.Fatalf("expected 8 valid sessions scanned, got %d (%+v)", rep.SessionsScanned, rep.Sources)
	}
	if rep.Sources["antigravity"] != 4 || rep.Sources["codex"] != 4 {
		t.Fatalf("expected fair 4/4 round-robin split between antigravity and codex, got %+v", rep.Sources)
	}
	if rep.SkippedAutomatedSessions < 7 {
		t.Fatalf("expected >=7 skipped automated/guardian sessions, got %d", rep.SkippedAutomatedSessions)
	}

	// Verify human 1-turn questions are preserved while delegated subagent / role prompts are skipped
	humanOne := filepath.Join(dir, "human_one.jsonl")
	writeJSONL(t, humanOne, map[string]any{"type": "USER_INPUT", "content": "<USER_REQUEST>почему падает докер?</USER_REQUEST>"})
	if audit.ParseChatFile("antigravity", humanOne, 0, 0) == nil {
		t.Fatalf("normal 1-turn human question must not be filtered as automated")
	}
	delegated := filepath.Join(dir, "delegated.jsonl")
	writeJSONL(t, delegated,
		map[string]any{"type": "SYSTEM_MESSAGE", "content": "<subagent_reminder>You are running as a subagent</subagent_reminder>"},
		map[string]any{"type": "USER_INPUT", "content": "<USER_REQUEST>Ты исследователь, разбери логи</USER_REQUEST>"},
	)
	if audit.ParseChatFile("antigravity", delegated, 0, 0) != nil {
		t.Fatalf("delegated subagent session must be filtered out")
	}
}

func TestTermRankingCapFallbackClusteringAndExamples(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	var files []audit.ChatFileRef

	// 1. One long unattributed memory-lookup session full of ordinary Russian words -> must NOT pollute top terms
	noiseFile := filepath.Join(dir, "noise.jsonl")
	writeJSONL(t, noiseFile,
		map[string]any{"role": "user", "timestamp": "2026-12-10T10:00:00Z", "content": "физика математика наука энергия материя пространство закон закономерность описание сессия кэш словарь приватный остальное прогресс фундамент /Users/alice/scratch/test.go"},
		map[string]any{"role": "assistant", "timestamp": "2026-12-10T10:00:40Z", "content": []any{
			map[string]any{"type": "tool_use", "name": "run_command", "input": map[string]any{"cmd": "memory-search 'notes'"}},
		}},
	)
	files = append(files, audit.ChatFileRef{App: "codex", Path: noiseFile})

	// 2. One single hung session (600s -> capped <=90s) hunting a one-off term "singlehung"
	hungFile := filepath.Join(dir, "hung.jsonl")
	writeJSONL(t, hungFile,
		map[string]any{"role": "user", "timestamp": "2026-12-10T11:00:00Z", "content": "проверь singlehung сервис"},
		map[string]any{"role": "assistant", "timestamp": "2026-12-10T11:10:00Z", "content": []any{
			map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "singlehung"}},
		}},
	)
	files = append(files, audit.ChatFileRef{App: "codex", Path: hungFile})

	// 3. Three sessions with inflected Russian variants (фоксбот, фоксбота, фоксботом) + email redaction check
	foxPrompts := []string{
		"проверь фоксбот конфиг для alice@example.com",
		"посмотри логи фоксбота на стенде",
		"перезапусти воркер фоксботом срочно",
	}
	for i, pr := range foxPrompts {
		p := filepath.Join(dir, "fox-"+string(rune('a'+i))+".jsonl")
		writeJSONL(t, p,
			map[string]any{"role": "user", "timestamp": "2026-12-11T10:00:00Z", "content": pr},
			map[string]any{"role": "assistant", "timestamp": "2026-12-11T10:00:05Z", "content": []any{
				map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "foxbot"}},
			}},
		)
		files = append(files, audit.ChatFileRef{App: "antigravity", Path: p})
	}

	// 4. Two sessions with cross-script RU+EN duplicates (антигравити + antigravity, инглесиас + englessias)
	crossPrompts := []struct {
		prompt string
		query  string
	}{
		{"проверь хуки в антигравити и инглесиас", "antigravity"},
		{"update antigravity hook for englessias", "englessias"},
	}
	for i, cp := range crossPrompts {
		p := filepath.Join(dir, "cross-"+string(rune('a'+i))+".jsonl")
		writeJSONL(t, p,
			map[string]any{"role": "user", "timestamp": "2026-12-12T10:00:00Z", "content": cp.prompt},
			map[string]any{"role": "assistant", "timestamp": "2026-12-12T10:00:06Z", "content": []any{
				map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": cp.query}},
			}},
		)
		files = append(files, audit.ChatFileRef{App: "codex", Path: p})
	}

	rep := audit.RunAudit(audit.AuditOptions{Limit: 20, TopSessions: 25, Base: root, ChatFiles: files})
	if len(rep.TopRecurringTerms) == 0 {
		t.Fatalf("expected non-empty TopRecurringTerms")
	}

	// Ordinary words from unattributed session and home username must not appear
	byTerm := make(map[string]audit.RecurringTermRecord)
	for _, rt := range rep.TopRecurringTerms {
		byTerm[rt.Term] = rt
		for _, bad := range []string{"физика", "математика", "энергия", "сессия", "кэш", "словарь", "приватный", "alice"} {
			if rt.Term == bad {
				t.Errorf("ordinary/path word %q leaked into TopRecurringTerms: %+v", bad, rt)
			}
		}
	}

	// Clustered фоксбот/фоксбота/фоксботом must be #1 above single-session hung term!
	top0 := rep.TopRecurringTerms[0]
	if top0.Term != "фоксбот" || top0.Sessions != 3 || top0.PainSessions != 3 {
		t.Fatalf("expected clustered фоксбот (3/3) first ahead of 1-session hung term, got %+v (all=%+v)", top0, rep.TopRecurringTerms)
	}
	if len(top0.Variants) < 2 {
		t.Errorf("expected inflected variants merged into фоксбот cluster, got %+v", top0)
	}
	if len(top0.Examples) == 0 {
		t.Errorf("expected context examples populated when Redact=false")
	}
	for _, ex := range top0.Examples {
		if strings.Contains(ex, "alice@example.com") {
			t.Errorf("email leaked into example snippet: %q", ex)
		}
	}

	// Cross-script clusters: antigravity+антигравити and englessias+инглесиас must each merge into 1 entry with Sessions==2
	foundAG, foundENG := false, false
	for _, rt := range rep.TopRecurringTerms {
		allForms := append([]string{rt.Term}, rt.Variants...)
		hasAGLat, hasAGCyr := false, false
		hasENGLat, hasENGCyr := false, false
		for _, f := range allForms {
			if f == "antigravity" {
				hasAGLat = true
			}
			if f == "антигравити" {
				hasAGCyr = true
			}
			if f == "englessias" {
				hasENGLat = true
			}
			if f == "инглесиас" {
				hasENGCyr = true
			}
		}
		if hasAGLat && hasAGCyr && rt.Sessions == 2 {
			foundAG = true
		}
		if hasENGLat && hasENGCyr && rt.Sessions == 2 {
			foundENG = true
		}
		if rt.Term == "singlehung" && rt.FrictionSec > 90.0 {
			t.Errorf("single-session friction for singlehung must be capped <=90s, got %.1f", rt.FrictionSec)
		}
	}
	if !foundAG {
		t.Errorf("expected antigravity + антигравити merged into 1 cluster (sessions=2), got %+v", rep.TopRecurringTerms)
	}
	if !foundENG {
		t.Errorf("expected englessias + инглесиас merged into 1 cluster (sessions=2), got %+v", rep.TopRecurringTerms)
	}

	// Redact=true must strip Examples completely
	repRed := audit.RunAudit(audit.AuditOptions{Limit: 20, TopSessions: 25, Redact: true, Base: root, ChatFiles: files})
	for _, rt := range repRed.TopRecurringTerms {
		if len(rt.Examples) != 0 {
			t.Errorf("expected empty Examples when Redact=true for %q, got %v", rt.Term, rt.Examples)
		}
	}
}

func TestShortStemThreeLetterCrossScriptDeterminismSnippetsAndSessionID(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "data")
	var files []audit.ChatFileRef

	// 1. Common RU words + technical host IDs must be filtered out; non-common шахты vs шахти stay separate.
	noisePrompts := []string{
		"проверь исследование компании почты почти превью архивы мышление леверидж server-12345678 host-998877 и шахты",
		"еще одно исследование компании почте архивное мышления левериджи server-12345678 host-998877 и шахти",
	}
	for i, pr := range noisePrompts {
		p := filepath.Join(dir, "rollout-2026-12-14T10-00-0"+string(rune('0'+i))+"-noise1112223"+string(rune('a'+i))+".jsonl")
		writeJSONL(t, p,
			map[string]any{"role": "user", "timestamp": "2026-12-13T10:00:00Z", "content": pr},
			map[string]any{"role": "assistant", "timestamp": "2026-12-13T10:00:08Z", "content": []any{
				map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "шахт"}},
			}},
		)
		files = append(files, audit.ChatFileRef{App: "codex", Path: p})
	}

	// 2. Short 3-rune Russian noun stem: руна / руны / руну / руной -> 1 cluster with canonical "руна"
	shortPrompts := []string{
		"посмотри что выдает руна в конфиге",
		"проверь все настройки руны на стенде",
		"обнови локальную руну после сборки",
		"посмотри прошлый запуск с руной напрямую",
	}
	for i, pr := range shortPrompts {
		p := filepath.Join(dir, "short-"+string(rune('a'+i))+".jsonl")
		writeJSONL(t, p,
			map[string]any{"role": "user", "timestamp": "2026-12-13T11:00:00Z", "content": pr},
			map[string]any{"role": "assistant", "timestamp": "2026-12-13T11:00:07Z", "content": []any{
				map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "runa"}},
			}},
		)
		files = append(files, audit.ChatFileRef{App: "antigravity", Path: p})
	}

	// 3. 3-letter RU<->EN abbreviations: гпт <-> gpt and впн <-> vpn
	abbrSessions := []struct {
		prompt string
		query  string
	}{
		{"проверь гпт и впн роутинг сейчас", "gpt"},
		{"configure gpt and vpn tunnel settings", "vpn"},
	}
	for i, as := range abbrSessions {
		p := filepath.Join(dir, "abbr-"+string(rune('a'+i))+".jsonl")
		writeJSONL(t, p,
			map[string]any{"role": "user", "timestamp": "2026-12-13T12:00:00Z", "content": as.prompt},
			map[string]any{"role": "assistant", "timestamp": "2026-12-13T12:00:06Z", "content": []any{
				map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": as.query}},
			}},
		)
		files = append(files, audit.ChatFileRef{App: "codex", Path: p})
	}

	// 4. Canonical base title stability + HuntedTerms determinism when multiple inflections share one turn
	canonPrompts := []string{
		"инкрементальной и инкрементальная проверка фоксботом на стенде",
		"запусти фоксботом тестовую сборку еще раз",
		"посмотри логи фоксботом и инкрементальная ветка",
		"сверь фоксбот с релизной сборкой",
		"проверь фоксбот после обновления конфига",
	}
	for i, pr := range canonPrompts {
		p := filepath.Join(dir, "canon-"+string(rune('a'+i))+".jsonl")
		writeJSONL(t, p,
			map[string]any{"role": "user", "timestamp": "2026-12-13T13:00:00Z", "content": pr},
			map[string]any{"role": "assistant", "timestamp": "2026-12-13T13:00:09Z", "content": []any{
				map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "инкрементальн"}},
				map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "foxbot"}},
			}},
		)
		files = append(files, audit.ChatFileRef{App: "antigravity", Path: p})
	}

	// 5. Long prompt with bare URL, macOS/Linux/tilde/Windows paths, and UUID -> cleaned & centered <= 70 runes
	noisyLong := "Посмотри https://example.com/org/repo/issues/123456 и /Users/alice/projects/demo/main.go и /home/bob/work/app.go и ~/notes/todo.md и C:\\Users\\alice\\repo\\cfg.yaml с 550e8400-e29b-41d4-a716-446655440000 а также длинный вводный текст перед редким словом квантор затем длинное продолжение фразы после нужного слова для проверки центрирования"
	for i := 0; i < 2; i++ {
		p := filepath.Join(dir, "snip-"+string(rune('a'+i))+".jsonl")
		writeJSONL(t, p,
			map[string]any{"role": "user", "timestamp": "2026-12-13T14:00:00Z", "content": noisyLong},
			map[string]any{"role": "assistant", "timestamp": "2026-12-13T14:00:05Z", "content": []any{
				map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "квантор"}},
			}},
		)
		files = append(files, audit.ChatFileRef{App: "codex", Path: p})
	}

	// RunAudit must be 100% deterministic across repeated invocations.
	normalizeReport := func(r audit.AuditReport) string {
		r.GeneratedAt = ""
		r.BaselineTS = 0
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatalf("marshal report: %v", err)
		}
		return string(b)
	}
	rep1 := audit.RunAudit(audit.AuditOptions{Limit: 30, TopSessions: 25, Base: root, ChatFiles: files})
	snap1 := normalizeReport(rep1)
	for runIdx := 0; runIdx < 8; runIdx++ {
		repN := audit.RunAudit(audit.AuditOptions{Limit: 30, TopSessions: 25, Base: root, ChatFiles: files})
		if snapN := normalizeReport(repN); snapN != snap1 {
			t.Fatalf("non-deterministic RunAudit on iteration %d:\nwant=%s\ngot =%s", runIdx+2, snap1, snapN)
		}
	}

	// Check filtered common words & technical host IDs never appear.
	banned := map[string]bool{
		"исследование": true, "компании": true, "почты": true, "почти": true,
		"превью": true, "архивы": true, "мышление": true, "леверидж": true,
		"server-12345678": true, "host-998877": true,
	}
	foundRuna, foundGPT, foundVPN, foundFoxbot, foundKvantor := false, false, false, false, false
	for _, rt := range rep1.TopRecurringTerms {
		allForms := append([]string{rt.Term}, rt.Variants...)
		for _, f := range allForms {
			if banned[f] {
				t.Errorf("filtered common word or host ID %q leaked into cluster %+v", f, rt)
			}
		}
		hasShahty, hasShahti := false, false
		hasGPTLat, hasGPTCyr := false, false
		hasVPNLat, hasVPNCyr := false, false
		for _, f := range allForms {
			switch f {
			case "шахты":
				hasShahty = true
			case "шахти":
				hasShahti = true
			case "gpt":
				hasGPTLat = true
			case "гпт":
				hasGPTCyr = true
			case "vpn":
				hasVPNLat = true
			case "впн":
				hasVPNCyr = true
			}
		}
		if hasShahty && hasShahti {
			t.Errorf("hard -ы and soft -и tokens шахты+шахти must not merge: %+v", rt)
		}
		if rt.Term == "руна" && rt.Sessions == 4 && len(rt.Variants) == 3 {
			foundRuna = true
		}
		if hasGPTLat && hasGPTCyr && rt.Sessions == 2 {
			foundGPT = true
		}
		if hasVPNLat && hasVPNCyr && rt.Sessions == 2 {
			foundVPN = true
		}
		if rt.Term == "фоксбот" && rt.Sessions == 5 {
			foundFoxbot = true
		}
		if rt.Term == "квантор" {
			foundKvantor = true
			if len(rt.Examples) == 0 {
				t.Fatalf("expected snippet example for квантор")
			}
			ex := rt.Examples[0]
			if rl := utf8.RuneCountInString(ex); rl > 70 {
				t.Errorf("example snippet exceeds 70 runes (%d): %q", rl, ex)
			}
			if !strings.Contains(strings.ToLower(ex), "квантор") {
				t.Errorf("example snippet lost target keyword квантор: %q", ex)
			}
			for _, badFrag := range []string{"https://", "/Users/", "/home/", "~/", `C:\Users`, "550e8400"} {
				if strings.Contains(ex, badFrag) {
					t.Errorf("example snippet leaked noisy fragment %q: %q", badFrag, ex)
				}
			}
		}
	}
	if !foundRuna {
		t.Errorf("expected 3-rune stem cluster руна (4 sessions, 3 variants), got %+v", rep1.TopRecurringTerms)
	}
	if !foundGPT {
		t.Errorf("expected 3-letter cross-script cluster гпт+gpt (2 sessions), got %+v", rep1.TopRecurringTerms)
	}
	if !foundVPN {
		t.Errorf("expected 3-letter cross-script cluster впн+vpn (2 sessions), got %+v", rep1.TopRecurringTerms)
	}
	if !foundFoxbot {
		t.Errorf("expected canonical short base title фоксбот (5 sessions) over oblique фоксботом, got %+v", rep1.TopRecurringTerms)
	}
	if !foundKvantor {
		t.Errorf("expected квантор cluster with cleaned <=70-rune example, got %+v", rep1.TopRecurringTerms)
	}

	// Session display IDs for rollout-2026-... and YYYY-MM-DD-... must preserve unique trailing tails.
	sA := audit.FormatSessionDisplayID("rollout-2026-12-14T10-20-30-019d61d3-aaaa-111122223333", false)
	sB := audit.FormatSessionDisplayID("rollout-2026-12-14T10-20-30-019d61d3-bbbb-444455556666", false)
	if !strings.HasPrefix(sA, "…") || !strings.HasPrefix(sB, "…") || sA == sB {
		t.Errorf("expected distinct trailing tails for rollout IDs, got %q and %q", sA, sB)
	}
	if utf8.RuneCountInString(sA) != 12 || utf8.RuneCountInString(sB) != 12 {
		t.Errorf("expected 12-rune display IDs, got %q (%d) and %q (%d)", sA, utf8.RuneCountInString(sA), sB, utf8.RuneCountInString(sB))
	}
	sDate := audit.FormatSessionDisplayID("2026-12-14-session-xyz987654321", false)
	if sDate != "…yz987654321" {
		t.Errorf("expected date-prefixed ID to keep tail, got %q", sDate)
	}
	sUUID := audit.FormatSessionDisplayID("cc6736d7-9654-4824-a75c-97216c76c372", false)
	if sUUID != "cc6736d7-965" {
		t.Errorf("expected standard UUID to keep first 12 chars, got %q", sUUID)
	}
}
