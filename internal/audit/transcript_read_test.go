package audit

import (
	"bytes"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testPrompt = `{"role":"user","content":"check the demo build"}`
	testReply  = `{"role":"assistant","content":"build checked"}`
)

func transcriptFixture(t *testing.T, ext, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample"+ext)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFullTranscriptTail(t *testing.T) {
	// Cross both legacy caps before the last prompt. Large ignored records
	// exercise the streaming path without retaining their content.
	ignored := `{"type":"world_state","data":"` + strings.Repeat("x", 1_000_000) + "\"}\n"
	tail := strings.Repeat("x", 5<<20) + " final marker"
	data := strings.Repeat(testPrompt+"\n"+testReply+"\n", maxUserMessages+1) +
		strings.Repeat(ignored, 12) + `{"role":"user","content":"` + tail + "\"}\n" + testReply
	path := transcriptFixture(t, ".jsonl", data)
	chat, info := parseTranscript("demo", path, false)
	if chat == nil || len(chat.Turns) != 200 || len(chat.AssistantMessages) != 100 ||
		info != (readInfo{Truncated: true, TurnLimit: true, OversizedLines: 11}) {
		t.Fatalf("unexpected default limits, info=%+v", info)
	}
	legacy := ParseChatFile("demo", path, 0, 0)
	if legacy == nil || len(legacy.Turns) != 200 {
		t.Fatal("ParseChatFile defaults changed")
	}
	chat, info = parseTranscript("demo", path, true)
	if info != (readInfo{LongUserMessages: 1}) || chat == nil || len(chat.UserMessages) != 202 || len(chat.Turns) != 202 ||
		len(chat.AssistantMessages) != 202 || chat.Turns[201].UserText != tail || len(chat.Turns[201].AssistantTexts) != 1 {
		t.Fatalf("full audit missed the tail, info=%+v", info)
	}
}

func TestFullTranscriptTurnAndRetentionLimits(t *testing.T) {
	for _, n := range []int{10_000, 10_001} {
		path := transcriptFixture(t, ".jsonl", strings.Repeat(testPrompt+"\n", n))
		chat, info := parseTranscript("demo", path, true)
		if chat == nil || len(chat.Turns) != 10_000 || info != (readInfo{TurnLimit: n > 10_000}) {
			t.Fatalf("%d prompts, info=%+v", n, info)
		}
	}
	limits := limitsForTranscript(true)
	limits.maxRetained = 512
	for _, tail := range []string{
		`{"role":"user","content":"` + strings.Repeat("z", 600) + `"}`,
		strings.Repeat("{\"type\":\"TOOL_RESULT\"}\n", 100),
	} {
		path := transcriptFixture(t, ".jsonl", testPrompt+"\n"+tail)
		chat, info := readTranscript("demo", path, limits)
		if info != (readInfo{Truncated: true}) || chat == nil || len(chat.Turns) != 1 || len(chat.Turns[0].Events) >= 100 {
			t.Fatalf("retention limit lost the complete prefix or went unreported, info=%+v", info)
		}
	}
}

func TestTranscriptLineAndByteBoundaries(t *testing.T) {
	head := testPrompt + "\n"
	follow := `{"role":"user","content":"next step"}`
	splitCRLF := testPrompt + strings.Repeat(" ", (64<<10)-1-len(testPrompt)) + "\r\n"
	for _, tc := range []struct {
		name, data         string
		bytes, line, turns int
		info               readInfo
	}{
		{"EOF", testPrompt, len(testPrompt), len(testPrompt), 1, readInfo{}},
		{"LF", head, len(head), len(testPrompt), 1, readInfo{}},
		{"one byte too long", testPrompt + " \n" + follow, 100, len(testPrompt), 1, readInfo{OversizedLines: 1}},
		{"CRLF split", splitCRLF, len(splitCRLF), len(splitCRLF) - 2, 1, readInfo{}},
		{"exact prefix", head + follow, len(head), len(testPrompt), 1, readInfo{Truncated: true}},
		{"unfinished JSON", head + follow, len(head) + 5, len(testPrompt), 1, readInfo{Truncated: true}},
		{"valid prefix of damaged line", head + follow + "x", len(head) + len(follow), len(testPrompt), 1, readInfo{Truncated: true}},
		{"oversized", head + strings.Repeat("x", 200_000) + "\n" + follow, 250_000, len(testPrompt), 2, readInfo{OversizedLines: 1}},
		{"oversized EOF", head + strings.Repeat("x", 64<<10), 100_000, len(testPrompt), 1, readInfo{OversizedLines: 1}},
		{"cut oversized", head + strings.Repeat("x", 200_000), 150_000, len(testPrompt), 1, readInfo{Truncated: true}},
		{"broken records", head + "\nnull\n{}\n[\n{\"type\":\"TOOL_RESULT\",}\n" + follow, 1000, 100, 2, readInfo{InvalidLines: 3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := transcriptFixture(t, ".jsonl", tc.data)
			limits := limitsForTranscript(true)
			limits.maxBytes, limits.maxLineBytes = tc.bytes, tc.line
			chat, info := readTranscript("demo", path, limits)
			if info != tc.info || chat == nil || len(chat.Turns) != tc.turns || len(chat.Turns[0].Events) != 0 {
				t.Fatalf("invalid prefix or read counts, got %+v, want %+v", info, tc.info)
			}
		})
	}
}

func TestTranscriptExclusionsAndDocuments(t *testing.T) {
	stub := `{"role":"assistant","model":"<synthetic>","content":"placeholder"}`
	automated := `{"type":"session_meta","payload":{"source":"automation"}}`
	for _, tc := range []struct {
		name, ext, data string
		accepted        bool
		info            readInfo
	}{
		{"empty", ".jsonl", "", false, readInfo{}},
		{"no prompt", ".jsonl", testReply, false, readInfo{}},
		{"automation", ".jsonl", automated + "\n" + testPrompt, false, readInfo{Automated: true}},
		{"late metadata", ".jsonl", testPrompt + "\n" + `{"type":"event_msg","pad":"` + strings.Repeat("x", 500) + `","payload":{"is_background_agent":true}}`, false, readInfo{Automated: true}},
		{"ping", ".jsonl", `{"role":"user","content":"ping"}`, false, readInfo{Automated: true}},
		{"synthetic", ".jsonl", testPrompt + "\n" + stub, false, readInfo{Synthetic: true}},
		{"recovery", ".jsonl", testPrompt + "\n" + stub + "\n" + `{"role":"assistant","model":"demo"}`, true, readInfo{}},
		{"broken JSON", ".json", "[" + testPrompt, false, readInfo{InvalidLines: 1}},
		{"two documents", ".json", testPrompt + "\n" + testPrompt, false, readInfo{InvalidLines: 1}},
		{"bad element", ".json", "[null," + testPrompt + "]", true, readInfo{InvalidLines: 1}},
		{"subagent", ".json", `{"isSubagent":true,"messages":[` + testPrompt + "]}", false, readInfo{Automated: true}},
		{"bad gzip header", ".jsonl.gz", "not compressed", false, readInfo{Unreadable: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := transcriptFixture(t, tc.ext, tc.data)
			chat, info := parseTranscript("demo", path, true)
			if info != tc.info || (chat != nil) != tc.accepted {
				t.Fatalf("accepted=%t, got %+v, want %+v", chat != nil, info, tc.info)
			}
		})
	}
	path := transcriptFixture(t, ".json", testPrompt)
	if err := os.Truncate(path, DefaultMaxBytes+1); err != nil {
		t.Fatal(err)
	}
	if chat, info := parseTranscript("demo", path, true); chat != nil || info != (readInfo{Truncated: true}) {
		t.Fatalf("full audit must respect the whole document cap, info=%+v", info)
	}
	for _, badPath := range []string{t.TempDir(), path + ".missing"} {
		if chat, info := parseTranscript("demo", badPath, true); chat != nil || info != (readInfo{Unreadable: true}) {
			t.Fatalf("missing or non-file input, info=%+v", info)
		}
	}
}

func TestTranscriptGzipReadStatus(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	raw := testPrompt + "\n" + testReply
	if _, err := gz.Write([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	path := transcriptFixture(t, ".jsonl.gz", buf.String())
	for _, cut := range []bool{false, true} {
		limits := limitsForTranscript(true)
		limits.maxBytes = len(raw)
		if cut {
			limits.maxBytes--
		}
		chat, info := readTranscript("demo", path, limits)
		if info != (readInfo{Truncated: cut}) || chat == nil || len(chat.Turns) != 1 || (len(chat.AssistantMessages) == 0) != cut {
			t.Fatalf("wrong expanded byte limit, cut=%t, info=%+v", cut, info)
		}
	}
	buf.Bytes()[buf.Len()-1] ^= 1
	path = transcriptFixture(t, ".jsonl.gz", buf.String())
	if chat, info := parseTranscript("demo", path, true); chat != nil || info != (readInfo{Unreadable: true}) {
		t.Fatalf("corrupt gzip trailer should reject its prefix, info=%+v", info)
	}
}

func TestTranscriptZstdReadStatus(t *testing.T) {
	binary := findZstdBinary()
	if binary == "" {
		t.Skip("zstd unavailable")
	}
	compress := func(data string) string {
		t.Helper()
		cmd := exec.Command(binary, "-q", "-c")
		cmd.Stdin = strings.NewReader(data)
		compressed, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(compressed)
	}
	path := transcriptFixture(t, ".jsonl.zst", compress(testPrompt+"\n")+"damaged frame")
	if chat, info := parseTranscript("demo", path, true); chat != nil || info != (readInfo{Unreadable: true}) {
		t.Fatalf("zstd exit error should reject its prefix, info=%+v", info)
	}
	data := `{"type":"session_meta","payload":{"source":"exec"}}` + "\n" + strings.Repeat(testPrompt+"\n", 20_000)
	path = transcriptFixture(t, ".jsonl.zst", compress(data))
	if chat, info := parseTranscript("demo", path, true); chat != nil || info != (readInfo{Automated: true}) {
		t.Fatalf("intentional early stop misclassified, info=%+v", info)
	}
}

func TestTranscriptMarkdownCut(t *testing.T) {
	head := "#### check demo\n"
	path := transcriptFixture(t, ".md", head+"#### unfinished request")
	limits := limitsForTranscript(true)
	limits.maxBytes = len(head) + 10
	chat, info := readTranscript("demo", path, limits)
	if info != (readInfo{Truncated: true}) || chat == nil || len(chat.Turns) != 1 || chat.Turns[0].UserText != "check demo" {
		t.Fatalf("markdown must preserve only complete lines, info=%+v", info)
	}
}

const (
	composerStart  = `{"type":"event_msg","timestamp":20,"payload":{"type":"task_started","turn_trigger":"composer"}}`
	heartbeatStart = `{"type":"event_msg","timestamp":1,"payload":{"type":"task_started","turn_attribution":{"turn_trigger":"automation_heartbeat"}}}`
	cronStart      = `{"type":"event_msg","turn_trigger":"cron_daily","payload":{"type":"task_started"}}`
)

func TestTranscriptIsolatesAutomatedTurns(t *testing.T) {
	snapshot := `{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":107},"last_token_usage":{"total_tokens":100}}}}`
	data := strings.Join([]string{
		composerStart, testPrompt,
		`{"role":"assistant","content":"first reply","usage":{"total_tokens":7}}`,
		heartbeatStart,
		`{"role":"user","content":"scheduled request"}`,
		`{"type":"response_item","payload":{"type":"function_call","name":"grep","arguments":"hidden"}}`,
		`{"type":"response_item","payload":{"type":"function_call_output","output":"result"}}`,
		`{"type":"TOOL_RESULT","content":"another result"}`,
		`{"role":"assistant","model":"robot","content":"scheduled reply","usage":{"total_tokens":42}}`,
		`{"isMeta":true,"content":"englessias lexicon\n- Hidden — scheduled hint"}`,
		`{"role":"system","content":"englessias lexicon\n- Extra — scheduled hint"}`,
		snapshot,
		`{"type":"event_msg","payload":{"type":"task_complete"}}`,
		`{"type":"event_msg","payload":{"type":"task_started","turn_trigger":"unknown"}}`,
		`{"role":"user","content":"still unconfirmed"}`,
		`{"type":"event_msg","payload":{"type":"task_started","turn_attribution":{"turn_trigger":"composer"}}}`,
		snapshot,
		`{"role":"developer","content":"englessias lexicon\n- Visible — manual hint"}`,
		`{"role":"user","content":"check the final step"}`,
		`{"role":"assistant","model":"manual","content":"final reply"}`,
		`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":116},"last_token_usage":{"total_tokens":9}}}}`,
		cronStart, testPrompt, testReply,
	}, "\n")
	path := transcriptFixture(t, ".jsonl", data)
	for _, full := range []bool{false, true} {
		chat, info := parseTranscript("demo", path, full)
		if chat == nil || info != (readInfo{SkippedAutoTurns: 2}) || len(chat.Turns) != 2 ||
			len(chat.UserMessages) != 2 || chat.UserMessages[0] != "check the demo build" || chat.UserMessages[1] != "check the final step" {
			t.Fatalf("manual prompts lost or automation retained, full=%t info=%+v", full, info)
		}
		first, last := chat.Turns[0], chat.Turns[1]
		if chat.ToolCalls != 0 || len(chat.SearchQueries) != 0 || chat.Model != "manual" || len(chat.AssistantMessages) != 2 ||
			len(first.Events) != 1 || first.Events[0].Tokens != 7 || len(last.Events) != 1 || last.Events[0].Tokens != 9 || chat.ApproxTokens != 16 {
			t.Fatal("scheduled events, replies, model or repeated usage leaked into manual accounting")
		}
		if first.HookContext != "" || len(chat.HookInjectedTerms) != 1 || chat.HookInjectedTerms[0] != "Visible" ||
			len(last.HookInjectedTerms) != 1 || last.HookInjectedTerms[0] != "Visible" {
			t.Fatal("hook context crossed a task boundary")
		}
	}
}

func TestTranscriptAutomatedBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines []string
		info  readInfo
	}{
		{"scheduled only", []string{heartbeatStart, testPrompt, cronStart, testReply}, readInfo{Automated: true, SkippedAutoTurns: 2}},
		{"no manual start", []string{cronStart, `{"type":"event_msg","payload":{"type":"task_started"}}`, testPrompt}, readInfo{Automated: true, SkippedAutoTurns: 1}},
		{"unbounded trigger", []string{composerStart, testPrompt, `{"type":"event_msg","payload":{"turn_trigger":"automation"}}`}, readInfo{Automated: true}},
		{"session metadata", []string{composerStart, testPrompt, `{"type":"session_meta","payload":{"source":"automation"}}`}, readInfo{Automated: true}},
		{"conflicting labels", []string{testPrompt, `{"type":"event_msg","turn_trigger":"composer","payload":{"type":"task_started","turn_trigger":"cron"}}`}, readInfo{Automated: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := transcriptFixture(t, ".jsonl", strings.Join(tc.lines, "\n"))
			if chat, info := parseTranscript("demo", path, true); chat != nil || info != tc.info {
				t.Fatalf("expected automation exclusion, got %+v", info)
			}
		})
	}
	data := strings.Join([]string{heartbeatStart, `{"type":"TOOL_RESULT","timestamp":"2024-01-01T00:00:00Z"}`, composerStart, testPrompt}, "\n")
	path := transcriptFixture(t, ".jsonl", data)
	if chat, info := parseTranscript("demo", path, true); info != (readInfo{SkippedAutoTurns: 1}) || chat == nil || len(chat.Turns) != 1 || chat.FirstTS != 20 {
		t.Fatalf("expected session to start with the first manual task, got %+v", info)
	}
}
