package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rfc1180/englessias/internal/lexicon"
)

func TestCLISmokeAndHookFailOpen(t *testing.T) {
	home := filepath.Join(t.TempDir(), "englessias_home")
	t.Setenv("ENGLESSIAS_HOME", home)

	var out, errBuf bytes.Buffer

	// --version
	if rc := run([]string{"--version"}, strings.NewReader(""), &out, &errBuf); rc != 0 || !strings.Contains(out.String(), "englessias ") {
		t.Fatalf("--version failed: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}

	// init --with-demo
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"init", "--with-demo"}, strings.NewReader(""), &out, &errBuf); rc != 0 || !strings.Contains(out.String(), "Initialized") {
		t.Fatalf("init failed: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}

	// doctor --json
	out.Reset()
	if rc := run([]string{"doctor", "--json"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("doctor failed: rc=%d err=%q", rc, errBuf.String())
	}
	var doc map[string]any
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("doctor json invalid: %v", err)
	}
	lexObj := doc["lexicon"].(map[string]any)
	if int(lexObj["terms"].(float64)) < 15 {
		t.Fatalf("expected >=15 demo terms, got %v", lexObj["terms"])
	}

	// resolve --json (flags AFTER positional prompt!)
	out.Reset()
	if rc := run([]string{"resolve", "подними контейнер докером", "--json"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("resolve failed: rc=%d err=%q", rc, errBuf.String())
	}
	var res map[string]any
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || res["stage"] != "stage1_hit" {
		t.Fatalf("resolve json unexpected: %s", out.String())
	}

	// remember + lexicon + forget
	out.Reset()
	if rc := run([]string{"remember", "K9s", "Kubernetes terminal UI", "--aliases", "к9с"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("remember failed: rc=%d err=%q", rc, errBuf.String())
	}
	out.Reset()
	if rc := run([]string{"lexicon"}, strings.NewReader(""), &out, &errBuf); rc != 0 || !strings.Contains(out.String(), "K9s") {
		t.Fatalf("lexicon failed: rc=%d out=%q", rc, out.String())
	}
	out.Reset()
	if rc := run([]string{"forget", "K9s"}, strings.NewReader(""), &out, &errBuf); rc != 0 || !strings.Contains(out.String(), "Removed.") {
		t.Fatalf("forget failed: rc=%d out=%q", rc, out.String())
	}

	// export + import
	expPath := filepath.Join(t.TempDir(), "out.tsv")
	out.Reset()
	if rc := run([]string{"export", "--format", "tsv", "--out", expPath}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("export failed: rc=%d err=%q", rc, errBuf.String())
	}
	out.Reset()
	if rc := run([]string{"import", expPath}, strings.NewReader(""), &out, &errBuf); rc != 0 || !strings.Contains(out.String(), "Imported") {
		t.Fatalf("import failed: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}

	// hook with unknown flags & LC_ALL=C (fail-open)
	t.Setenv("LC_ALL", "C")
	t.Setenv("LANG", "C")
	out.Reset()
	errBuf.Reset()
	rc := run(
		[]string{"hook", "--format", "wrapped", "--unknown-flag", "123"},
		strings.NewReader(`{"prompt":"подними контейнер докером"}`),
		&out,
		&errBuf,
	)
	if rc != 0 {
		t.Fatalf("hook fail-open failed: rc=%d err=%q", rc, errBuf.String())
	}
	var hk map[string]any
	if err := json.Unmarshal(out.Bytes(), &hk); err != nil {
		t.Fatalf("hook invalid json: %v (%q)", err, out.String())
	}
	if !strings.Contains(hk["hookSpecificOutput"].(map[string]any)["additionalContext"].(string), "Docker") {
		t.Fatalf("expected Docker in hook output: %v", hk)
	}

	// hook --format antigravity + <USER_REQUEST> unwrap + subagent skip
	out.Reset()
	errBuf.Reset()
	rc = run(
		[]string{"hook", "--format", "antigravity"},
		strings.NewReader(`{"hookEventName":"PreInvocation","lastUserInput":"<USER_REQUEST>подними контейнер докером</USER_REQUEST>"}`),
		&out,
		&errBuf,
	)
	if rc != 0 {
		t.Fatalf("hook antigravity failed: rc=%d err=%q", rc, errBuf.String())
	}
	var hkAG map[string]any
	if err := json.Unmarshal(out.Bytes(), &hkAG); err != nil {
		t.Fatalf("hook antigravity invalid json: %v (%q)", err, out.String())
	}
	steps, _ := hkAG["injectSteps"].([]any)
	if len(steps) != 1 || !strings.Contains(steps[0].(map[string]any)["systemMessage"].(map[string]any)["systemMessage"].(string), "Docker") {
		t.Fatalf("expected Docker in antigravity injectSteps: %v", hkAG)
	}
	out.Reset()
	rc = run(
		[]string{"hook", "--format", "antigravity"},
		strings.NewReader(`{"lastUserInput":"<USER_REQUEST>подними контейнер докером</USER_REQUEST>","parentConversationId":"parent-1"}`),
		&out,
		&errBuf,
	)
	if rc != 0 || strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("expected subagent skip {}, got rc=%d out=%q", rc, out.String())
	}

	// audit --markdown --redact --days 7
	sessFile := filepath.Join(t.TempDir(), "s1.jsonl")
	_ = os.WriteFile(sessFile, []byte(`{"role":"user","timestamp":"2026-12-12T10:00:00Z","content":"проверь фоксбот"}`+"\n"+
		`{"role":"assistant","timestamp":"2026-12-12T10:00:05Z","content":[{"type":"tool_use","name":"grep","input":{"pattern":"foxbot"}}]}`+"\n"), 0o644)
	out.Reset()
	if rc := run([]string{"audit", "--source", sessFile, "--days", "7", "--markdown", "--redact"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("audit failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "# englessias Term-Friction Audit") || strings.Contains(out.String(), "| Prompt |") || !strings.Contains(out.String(), "anon-") {
		t.Fatalf("audit markdown output unexpected:\n%s", out.String())
	}

	// impact (human, markdown, html, limit)
	out.Reset()
	if rc := run([]string{"impact", "--days", "7", "--limit", "20"}, strings.NewReader(""), &out, &errBuf); rc != 0 || !strings.Contains(out.String(), "englessias impact") {
		t.Fatalf("impact failed: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}
	out.Reset()
	if rc := run([]string{"impact", "--days", "7", "--markdown"}, strings.NewReader(""), &out, &errBuf); rc != 0 || !strings.Contains(out.String(), "# englessias Impact Report") {
		t.Fatalf("impact markdown failed: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}
	impactHTML := filepath.Join(t.TempDir(), "impact.html")
	out.Reset()
	if rc := run([]string{"impact", "--days", "7", "--html", impactHTML}, strings.NewReader(""), &out, &errBuf); rc != 0 || !strings.Contains(out.String(), "HTML report written") {
		t.Fatalf("impact html failed: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}
	rawHTML, err := os.ReadFile(impactHTML)
	if err != nil || !strings.Contains(string(rawHTML), "englessias") || !strings.Contains(string(rawHTML), "github.com/rfc1180/englessias") {
		t.Fatalf("impact html content invalid: err=%v", err)
	}

	// init refuses to overwrite corrupt config.json
	corruptHome := filepath.Join(t.TempDir(), "corrupt_home")
	_ = os.MkdirAll(corruptHome, 0o700)
	_ = os.WriteFile(filepath.Join(corruptHome, "config.json"), []byte("{corrupt cfg"), 0o600)
	t.Setenv("ENGLESSIAS_HOME", corruptHome)
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"init"}, strings.NewReader(""), &out, &errBuf); rc != 1 || !strings.Contains(strings.ToLower(errBuf.String()), "error:") {
		t.Fatalf("init should fail on corrupt config: rc=%d err=%q", rc, errBuf.String())
	}
	if raw, _ := os.ReadFile(filepath.Join(corruptHome, "config.json")); string(raw) != "{corrupt cfg" {
		t.Fatalf("corrupt config was overwritten!")
	}
}

func TestCLIAuditHTMLFlag(t *testing.T) {
	home := filepath.Join(t.TempDir(), "englessias_home")
	t.Setenv("ENGLESSIAS_HOME", home)

	sessDir := t.TempDir()
	sessFile := filepath.Join(sessDir, "secret-chat-42.jsonl")
	content := strings.Join([]string{
		`{"role":"user","timestamp":"2026-12-12T10:00:00Z","content":"проверь фоксбот PRIVATE_TOKEN_PHRASE"}`,
		`{"role":"assistant","timestamp":"2026-12-12T10:00:05Z","content":[{"type":"tool_use","name":"grep","input":{"pattern":"foxbot"}}]}`,
		`{"role":"tool","timestamp":"2026-12-12T10:00:07Z","content":"foxbot.go:1"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(sessFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1) --html <path> --redact (space-separated path + strict 0o600 + zero leaks)
	outPath := filepath.Join(t.TempDir(), "dash.html")
	var out, errBuf bytes.Buffer
	rc := run([]string{"audit", "--source", sessFile, "--html", outPath, "--redact"}, strings.NewReader(""), &out, &errBuf)
	if rc != 0 {
		t.Fatalf("audit --html failed: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), outPath) {
		t.Fatalf("expected confirmation line containing %q, got %q", outPath, out.String())
	}
	info, err := os.Stat(outPath)
	if err != nil {
		t.Fatalf("expected HTML output file: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("expected 0600 permissions on HTML file, got %04o", perm)
		}
	}
	rawBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	htmlStr := string(rawBytes)
	if !strings.Contains(strings.ToLower(htmlStr), "<!doctype html>") || !strings.Contains(htmlStr, "chats affected") {
		t.Fatalf("unexpected HTML content")
	}
	if strings.Contains(htmlStr, "secret-chat-42") || strings.Contains(htmlStr, "PRIVATE_TOKEN_PHRASE") || strings.Contains(htmlStr, "фоксбот") {
		t.Fatalf("redacted CLI HTML leaked session ID, prompt text, or personal words!")
	}
	if strings.Contains(htmlStr, "http://") || strings.Contains(htmlStr, "https://") {
		t.Fatalf("CLI HTML must be 100%% offline")
	}

	// 2) Bare --html defaults to englessias-audit.html in cwd (and works right before another flag)
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	workDir := t.TempDir()
	if err := os.Chdir(workDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	out.Reset()
	errBuf.Reset()
	rc = run([]string{"audit", "--source", sessFile, "--html", "--redact"}, strings.NewReader(""), &out, &errBuf)
	if rc != 0 {
		t.Fatalf("bare --html failed: rc=%d err=%q", rc, errBuf.String())
	}
	defPath := filepath.Join(workDir, "englessias-audit.html")
	if _, err := os.Stat(defPath); err != nil {
		t.Fatalf("expected default englessias-audit.html to exist: %v", err)
	}
}

func TestCLIInitSourceResolveExplainExportRulesMDImportStdinAndEmptyAuditHint(t *testing.T) {
	home := filepath.Join(t.TempDir(), "englessias_home")
	t.Setenv("ENGLESSIAS_HOME", home)
	var out, errBuf bytes.Buffer

	// 1. Empty audit hint when no history_sources configured
	if rc := run([]string{"audit"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("empty audit failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "no history_sources configured") {
		t.Fatalf("expected empty history_sources hint, got:\n%s", out.String())
	}

	// 2. init --with-demo --source (repeatable + deduplicated)
	out.Reset()
	errBuf.Reset()
	src1 := filepath.Join(t.TempDir(), "*.jsonl")
	src2 := filepath.Join(t.TempDir(), "*.json")
	if rc := run([]string{"init", "--with-demo", "--source", src1, "--source", src2, "--source", src1}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("init --source failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "history sources: 2") {
		t.Fatalf("expected 2 deduplicated history sources, got %q", out.String())
	}

	// 3. Empty audit hint when sources configured but 0 matched
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"audit"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("0-match audit failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "0 transcripts matched") {
		t.Fatalf("expected 0-match hint, got:\n%s", out.String())
	}

	// 4. resolve --explain --no-metrics (human + JSON)
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"resolve", "подними докеровый образ и пи ар и реклама", "--explain", "--no-metrics"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("resolve --explain failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "Trace:") || !strings.Contains(out.String(), "Docker") || !strings.Contains(out.String(), "rejected: not_when:") {
		t.Fatalf("resolve --explain human output unexpected:\n%s", out.String())
	}

	out.Reset()
	if rc := run([]string{"resolve", "проверь APIшку и док", "--json", "--explain", "--no-metrics"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("resolve --json --explain failed: rc=%d err=%q", rc, errBuf.String())
	}
	var res map[string]any
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("resolve json invalid: %v", err)
	}
	if traces, ok := res["trace"].([]any); !ok || len(traces) < 2 {
		t.Fatalf("expected >=2 trace entries in json output, got %v", res["trace"])
	}

	// 5. import - from stdin (Markdown table) + export --format rules-md
	out.Reset()
	stdinTable := "| Term | Aliases | Meaning |\n|---|---|---|\n| StdinTool | стдин | Tool imported via stdin |\n"
	if rc := run([]string{"import", "-"}, strings.NewReader(stdinTable), &out, &errBuf); rc != 0 || !strings.Contains(out.String(), "Imported 1 entries.") {
		t.Fatalf("import - failed: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}

	out.Reset()
	if rc := run([]string{"export", "--format", "rules-md"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("export rules-md failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "# User Term Glossary (englessias)") || !strings.Contains(out.String(), "**StdinTool**") {
		t.Fatalf("export rules-md output unexpected:\n%s", out.String())
	}
}

func TestCLIRememberRefLexiconExportImportRoundTrip(t *testing.T) {
	home := filepath.Join(t.TempDir(), "englessias_home")
	t.Setenv("ENGLESSIAS_HOME", home)

	docPath := filepath.Join(t.TempDir(), "deploy-runbook.md")
	if err := os.WriteFile(docPath, []byte("# Deploy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	missingPath := filepath.Join(t.TempDir(), "missing.md")

	var out, errBuf bytes.Buffer
	// remember --ref (existing & missing)
	if rc := run([]string{"remember", "ReleaseBot", "Internal release pipeline", "--aliases", "релизбот", "--ref", docPath}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("remember --ref failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "[ref: "+docPath+"]") {
		t.Fatalf("remember output missing ref: %q", out.String())
	}
	out.Reset()
	if rc := run([]string{"remember", "MissingRefTerm", "Term with missing ref", "--aliases", "миссингреф", "--ref", missingPath}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("remember missing ref failed: rc=%d err=%q", rc, errBuf.String())
	}
	out.Reset()
	if rc := run([]string{"remember", "DocsPortal", "Internal docs portal", "--aliases", "докпортал", "--ref", "https://github.com/example/docs"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("remember remote ref failed: rc=%d err=%q", rc, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"remember", "BadCred", "Should fail", "--ref", "https://user:secret@host/repo"}, strings.NewReader(""), &out, &errBuf); rc == 0 {
		t.Fatalf("remember credentialed ref should fail, got rc=0 out=%q", out.String())
	}

	// lexicon shows [ref: ...]
	out.Reset()
	if rc := run([]string{"lexicon"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("lexicon failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "ReleaseBot (релизбот): Internal release pipeline [ref: "+docPath+"]") ||
		!strings.Contains(out.String(), "DocsPortal (докпортал): Internal docs portal [ref: https://github.com/example/docs]") {
		t.Fatalf("lexicon output missing ref:\n%s", out.String())
	}

	// resolve includes existing local ref and remote URL ref, omits missing local ref
	out.Reset()
	if rc := run([]string{"resolve", "проверь релизбот и докпортал и миссингреф", "--no-metrics"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("resolve failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "["+docPath+"]") || !strings.Contains(out.String(), "[https://github.com/example/docs]") || strings.Contains(out.String(), missingPath) {
		t.Fatalf("resolve ref handling unexpected:\n%s", out.String())
	}

	// export TSV, JSON, rules-md and import round-trip into fresh homes
	tsvFile := filepath.Join(t.TempDir(), "lex.tsv")
	jsonFile := filepath.Join(t.TempDir(), "lex.json")
	out.Reset()
	if rc := run([]string{"export", "--format", "tsv", "--out", tsvFile}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("export tsv failed: rc=%d err=%q", rc, errBuf.String())
	}
	out.Reset()
	if rc := run([]string{"export", "--format", "json", "--out", jsonFile}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("export json failed: rc=%d err=%q", rc, errBuf.String())
	}
	out.Reset()
	if rc := run([]string{"export", "--format", "rules-md"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("export rules-md failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "(`"+docPath+"`)") {
		t.Fatalf("rules-md missing ref:\n%s", out.String())
	}

	for _, tc := range []struct {
		name string
		path string
	}{
		{"tsv", tsvFile},
		{"json", jsonFile},
	} {
		freshHome := filepath.Join(t.TempDir(), "fresh_"+tc.name)
		t.Setenv("ENGLESSIAS_HOME", freshHome)
		out.Reset()
		errBuf.Reset()
		if rc := run([]string{"import", tc.path}, strings.NewReader(""), &out, &errBuf); rc != 0 {
			t.Fatalf("import %s failed: rc=%d err=%q", tc.name, rc, errBuf.String())
		}
		out.Reset()
		if rc := run([]string{"lexicon"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
			t.Fatalf("lexicon after %s import failed: rc=%d err=%q", tc.name, rc, errBuf.String())
		}
		if !strings.Contains(out.String(), "[ref: "+docPath+"]") || !strings.Contains(out.String(), "[ref: "+missingPath+"]") {
			t.Fatalf("round-trip %s lost ref:\n%s", tc.name, out.String())
		}
	}
}

func TestCLIAuditVerboseSessionTailsAndShortReasons(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "englessias_home")
	t.Setenv("ENGLESSIAS_HOME", home)

	sessDir := filepath.Join(dir, ".codex", "sessions")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	f1 := filepath.Join(sessDir, "rollout-2026-12-14T10-00-00-aaaa11112222.jsonl")
	f2 := filepath.Join(sessDir, "rollout-2026-12-14T10-05-00-bbbb33334444.jsonl")
	writeLines := func(path string, lines ...string) {
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	writeLines(f1,
		`{"role":"user","timestamp":"2026-12-14T10:00:00Z","content":"проверь фоксбот конфиг"}`,
		`{"role":"assistant","timestamp":"2026-12-14T10:00:08Z","usage":{"total_tokens":2000},"content":[{"type":"tool_use","name":"memory_search","input":{"query":"foxbot"}},{"type":"tool_use","name":"grep","input":{"pattern":"foxbot"}}]}`,
	)
	writeLines(f2,
		`{"role":"user","timestamp":"2026-12-14T10:05:00Z","content":"нет, я имел в виду фоксбот сервис"}`,
		`{"role":"assistant","timestamp":"2026-12-14T10:05:06Z","usage":{"total_tokens":1500},"content":"Уточните, что такое фоксбот?"}`,
	)

	var out, errBuf bytes.Buffer
	rc := run([]string{"audit", "--source", filepath.Join(sessDir, "*.jsonl"), "--verbose"}, strings.NewReader(""), &out, &errBuf)
	if rc != 0 {
		t.Fatalf("audit --verbose failed: rc=%d err=%q", rc, errBuf.String())
	}
	got := out.String()
	if strings.Contains(got, "rollout-2026") {
		t.Errorf("verbose Top sessions should show unique tails instead of rollout-2026:\n%s", got)
	}
	if !strings.Contains(got, "…aaa11112222") || !strings.Contains(got, "…bbb33334444") {
		t.Errorf("expected unique rollout tails in Top sessions:\n%s", got)
	}
	for _, want := range []string{"memory, cross-script", "clarify, confusion"} {
		if !strings.Contains(got, want) {
			t.Errorf("expected short reason label %q in output:\n%s", want, got)
		}
	}
	for _, raw := range []string{"memory_lookup", "cross_script_search", "targeted_search", "agent_confusion"} {
		if strings.Contains(got, raw) {
			t.Errorf("raw reason code %q should not appear in CLI verbose table:\n%s", raw, got)
		}
	}
}

func TestCLIScanFullKindExportAndVerify(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "englessias_home")
	t.Setenv("ENGLESSIAS_HOME", home)

	var out, errBuf bytes.Buffer

	// 1. remember --kind + export --kind (vocab-txt default skips phrase)
	if rc := run([]string{"remember", "Docker", "Container runtime", "--aliases", "докер", "--kind", "term"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("remember term failed: rc=%d err=%q", rc, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"remember", "ShipNow", "Deploy staging", "--aliases", "выкати сборку", "--kind", "phrase"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("remember phrase failed: rc=%d err=%q", rc, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"remember", "Runbook", "Ops docs", "--aliases", "ранбук", "--ref", "docs/ops.md", "--kind", "ref"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("remember ref failed: rc=%d err=%q", rc, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"remember", "Nomad", "Cluster scheduler", "--aliases", "номад", "--when", "кластер,джоба"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("remember Nomad failed: rc=%d err=%q", rc, errBuf.String())
	}

	out.Reset()
	if rc := run([]string{"export", "--format", "vocab-txt"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("export vocab-txt failed: rc=%d err=%q", rc, errBuf.String())
	}
	if strings.Contains(out.String(), "ShipNow") || !strings.Contains(out.String(), "Docker") || !strings.Contains(out.String(), "Runbook") {
		t.Fatalf("vocab-txt default should include term+ref and skip phrase, got:\n%s", out.String())
	}
	out.Reset()
	if rc := run([]string{"export", "--format", "vocab-txt", "--kind", "all"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("export vocab-txt --kind all failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "ShipNow") {
		t.Fatalf("vocab-txt --kind all should include phrase, got:\n%s", out.String())
	}

	// 2. verify command: positive, negative (-|), anti-collision (!Term|), stdin & file, JSON & exit codes, zero metrics mutation!
	verifySuite := strings.Join([]string{
		"# Regression & anti-collision suite",
		"",
		"Docker|подними контейнер докером",
		"-|обычный разговор без терминов",
		"!Nomad|подними контейнер докером",
		"Nomad|обнови кластер в номад",
	}, "\n") + "\n"
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"verify", "-"}, strings.NewReader(verifySuite), &out, &errBuf); rc != 0 || !strings.Contains(out.String(), "PASS: 4/4") {
		t.Fatalf("verify stdin pass failed: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(home, "metrics.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("verify must never create metrics.jsonl")
	}

	// Failing verify case returns exit 1 with structured JSON and zero stderr noise.
	verifyFailPath := filepath.Join(dir, "fail.txt")
	if err := os.WriteFile(verifyFailPath, []byte("Docker|обычный текст\n-|подними докером\n!Docker|подними докером\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"verify", verifyFailPath, "--json"}, strings.NewReader(""), &out, &errBuf); rc != 1 {
		t.Fatalf("expected verify exit 1 on failure, got %d (out=%q err=%q)", rc, out.String(), errBuf.String())
	}
	if errBuf.Len() != 0 {
		t.Fatalf("failing verify should not print extra stderr noise: %q", errBuf.String())
	}
	var vrep map[string]any
	if err := json.Unmarshal(out.Bytes(), &vrep); err != nil {
		t.Fatalf("verify --json invalid: %v (%s)", err, out.String())
	}
	if vrep["pass"] != false || int(vrep["failed"].(float64)) != 3 {
		t.Fatalf("unexpected verify --json report: %+v", vrep)
	}

	// verify --lexicon PATH tests against standalone lexicon file read-only.
	altLex := filepath.Join(dir, "alt.tsv")
	if err := os.WriteFile(altLex, []byte("term\taliases\tmeaning\nK9s\tк9с\tKubernetes UI\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"verify", "-", "--lexicon", altLex}, strings.NewReader("K9s|открой к9с\n!Docker|подними докером\n"), &out, &errBuf); rc != 0 {
		t.Fatalf("verify --lexicon failed: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}

	// 3. audit --limit 0 / --full + scan incremental checkpointing
	sessDir := filepath.Join(dir, "sessions")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		p := filepath.Join(sessDir, "s"+string(rune('a'+i))+".jsonl")
		lines := []string{
			`{"role":"user","timestamp":"2026-12-14T10:00:00Z","content":"запусти ночной прогон пожалуйста"}`,
			`{"role":"assistant","timestamp":"2026-12-14T10:00:05Z","content":"Ок."}`,
		}
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	glob := filepath.Join(sessDir, "*.jsonl")

	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"audit", "--source", glob, "--limit", "0", "--top", "0", "--json"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("audit --limit 0 failed: rc=%d err=%q", rc, errBuf.String())
	}
	var arep map[string]any
	if err := json.Unmarshal(out.Bytes(), &arep); err != nil || int(arep["sessions_scanned"].(float64)) != 4 {
		t.Fatalf("audit --limit 0 unexpected: %s", out.String())
	}

	// scan read-only does not save scan_state.json
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"scan", "--source", glob}, strings.NewReader(""), &out, &errBuf); rc != 0 || !strings.Contains(out.String(), "Read-only scan") {
		t.Fatalf("scan read-only failed: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(home, "scan_state.json")); !os.IsNotExist(err) {
		t.Fatalf("scan read-only must not create scan_state.json")
	}

	// scan --advance saves scan_state.json, next scan sees 0 new sessions
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"scan", "--source", glob, "--advance"}, strings.NewReader(""), &out, &errBuf); rc != 0 || !strings.Contains(out.String(), "Checkpoint saved:") {
		t.Fatalf("scan --advance failed: rc=%d out=%q err=%q", rc, out.String(), errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"scan", "--source", glob, "--json"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("second scan failed: rc=%d err=%q", rc, errBuf.String())
	}
	var srep map[string]any
	if err := json.Unmarshal(out.Bytes(), &srep); err != nil || int(srep["sessions_scanned"].(float64)) != 0 {
		t.Fatalf("expected 0 new sessions after checkpoint advance, got: %s", out.String())
	}
}

func TestCLIAuditAndScanUncoveredFlags(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "englessias_home")
	t.Setenv("ENGLESSIAS_HOME", home)

	sessDir := filepath.Join(dir, "sessions")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		p := filepath.Join(sessDir, "u"+string(rune('a'+i))+".jsonl")
		lines := []string{
			`{"role":"user","timestamp":"2026-12-14T10:00:00Z","content":"проверь zephyrus и quasar для k8s и b2b"}`,
			`{"role":"assistant","timestamp":"2026-12-14T10:00:05Z","content":"Ок."}`,
			`{"role":"user","timestamp":"2026-12-14T10:01:00Z","content":"разверни"}`,
			`{"role":"assistant","timestamp":"2026-12-14T10:01:02Z","content":"Ок."}`,
			`{"role":"user","timestamp":"2026-12-14T10:02:00Z","content":"и далее"}`,
			`{"role":"assistant","timestamp":"2026-12-14T10:02:02Z","content":"Ок."}`,
		}
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	glob := filepath.Join(sessDir, "*.jsonl")

	// Standalone lexicon file passed via --lexicon PATH
	lexPath := filepath.Join(dir, "wave1.tsv")
	if err := os.WriteFile(lexPath, []byte("term\taliases\tmeaning\nZephyrus\tзефирус\tBuild runner\nK8s\tк8с\tCluster\nDeepDive\tразверни\tGo deeper\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	rc := run([]string{"audit", "--source", glob, "--full", "--uncovered", "--lexicon", lexPath, "--top", "250", "--json"}, strings.NewReader(""), &out, &errBuf)
	if rc != 0 {
		t.Fatalf("audit --uncovered failed: rc=%d err=%q", rc, errBuf.String())
	}
	var rep map[string]any
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("invalid json: %v (%s)", err, out.String())
	}
	cov, ok := rep["coverage_stats"].(map[string]any)
	if !ok || int(cov["lexicon_entries"].(float64)) != 3 || int(cov["acronyms_covered"].(float64)) != 1 || int(cov["utterances_covered"].(float64)) != 1 {
		t.Fatalf("unexpected coverage_stats: %+v", rep["coverage_stats"])
	}
	if strings.Contains(out.String(), `"term": "k8s"`) {
		t.Fatalf("covered acronym k8s leaked into --uncovered audit JSON:\n%s", out.String())
	}
	if !strings.Contains(out.String(), `"term": "b2b"`) || !strings.Contains(out.String(), `"phrase": "и далее"`) {
		t.Fatalf("expected uncovered b2b and 'и далее' in audit JSON:\n%s", out.String())
	}

	// scan --uncovered --lexicon PATH --json also works cleanly
	out.Reset()
	errBuf.Reset()
	rc = run([]string{"scan", "--source", glob, "--uncovered", "--lexicon", lexPath, "--json"}, strings.NewReader(""), &out, &errBuf)
	if rc != 0 {
		t.Fatalf("scan --uncovered failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), `"coverage_stats"`) || !strings.Contains(out.String(), `"top_recurring_acronyms"`) || !strings.Contains(out.String(), `"top_short_utterances"`) {
		t.Fatalf("scan --uncovered JSON missing expected keys:\n%s", out.String())
	}

	// Invalid --lexicon path returns non-zero error
	out.Reset()
	errBuf.Reset()
	rc = run([]string{"audit", "--source", glob, "--uncovered", "--lexicon", filepath.Join(dir, "missing.json")}, strings.NewReader(""), &out, &errBuf)
	if rc == 0 {
		t.Fatalf("expected error on missing --lexicon path")
	}
}

func TestCLISampleUtterancesDoctorCheckRefsAndImpactHygiene(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "englessias_home")
	t.Setenv("ENGLESSIAS_HOME", home)

	sessDir := filepath.Join(dir, "sessions")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	s1 := filepath.Join(sessDir, "s1.jsonl")
	s2 := filepath.Join(sessDir, "s2.jsonl")
	lines1 := `{"role":"user","timestamp":"2026-12-10T10:00:00Z","content":"check build logs"}` + "\n" +
		`{"role":"assistant","timestamp":"2026-12-10T10:00:02Z","content":"Ok."}` + "\n" +
		`{"role":"user","timestamp":"2026-12-10T10:00:10Z","content":"refresh local index"}` + "\n" +
		`{"role":"assistant","timestamp":"2026-12-10T10:00:12Z","content":"Done."}` + "\n"
	lines2 := `{"role":"user","timestamp":"2026-12-10T11:00:00Z","content":"check build logs"}` + "\n" +
		`{"role":"assistant","timestamp":"2026-12-10T11:00:02Z","content":"Ok."}` + "\n"
	if err := os.WriteFile(s1, []byte(lines1), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s2, []byte(lines2), 0o600); err != nil {
		t.Fatal(err)
	}
	glob := filepath.Join(sessDir, "*.jsonl")

	var out, errBuf bytes.Buffer
	// 1. audit --sample-utterances N --json
	rc := run([]string{"audit", "--source", glob, "--full", "--sample-utterances", "20", "--json"}, strings.NewReader(""), &out, &errBuf)
	if rc != 0 {
		t.Fatalf("audit --sample-utterances failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), `"short_utterance_sample"`) || !strings.Contains(out.String(), `"check build logs"`) || !strings.Contains(out.String(), `"refresh local index"`) {
		t.Fatalf("audit --sample-utterances JSON missing expected utterances:\n%s", out.String())
	}

	// 2. scan --sample-utterances N --json
	out.Reset()
	errBuf.Reset()
	rc = run([]string{"scan", "--source", glob, "--sample-utterances", "20", "--json"}, strings.NewReader(""), &out, &errBuf)
	if rc != 0 {
		t.Fatalf("scan --sample-utterances failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), `"short_utterance_sample"`) || !strings.Contains(out.String(), `"check build logs"`) {
		t.Fatalf("scan --sample-utterances JSON missing expected utterances:\n%s", out.String())
	}

	// 3. audit --sample-utterances N --redact --json suppresses short_utterance_sample
	out.Reset()
	errBuf.Reset()
	rc = run([]string{"audit", "--source", glob, "--full", "--sample-utterances", "20", "--redact", "--json"}, strings.NewReader(""), &out, &errBuf)
	if rc != 0 {
		t.Fatalf("audit --redact --sample-utterances failed: rc=%d err=%q", rc, errBuf.String())
	}
	if strings.Contains(out.String(), `"short_utterance_sample"`) {
		t.Fatalf("expected short_utterance_sample omitted under --redact:\n%s", out.String())
	}

	// 4. doctor --check-refs (valid then with broken ref)
	validRef := filepath.Join(dir, "spec.md")
	if err := os.WriteFile(validRef, []byte("spec\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"init"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("init failed: rc=%d err=%q", rc, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"remember", "spec_doc", "local spec", "--ref", validRef}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("remember valid ref failed: rc=%d err=%q", rc, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"remember", "remote_doc", "remote spec", "--ref", "https://example.invalid/doc"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("remember remote ref failed: rc=%d err=%q", rc, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"doctor", "--check-refs"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("doctor --check-refs (all valid) failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "All 1 local --ref paths valid (1 remote skipped)") {
		t.Fatalf("unexpected doctor --check-refs valid summary:\n%s", out.String())
	}

	// Add broken ref and re-check both text and JSON
	missingRef := filepath.Join(dir, "gone.md")
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"remember", "broken_doc", "missing spec", "--ref", missingRef}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("remember broken ref failed: rc=%d err=%q", rc, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"doctor", "--check-refs"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("doctor --check-refs (broken) should exit 0: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "Broken --ref paths:") || !strings.Contains(out.String(), "broken_doc") || !strings.Contains(out.String(), "[not_found]") {
		t.Fatalf("unexpected doctor --check-refs broken text output:\n%s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"doctor", "--check-refs", "--json"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("doctor --check-refs --json failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), `"ref_check"`) || !strings.Contains(out.String(), `"broken_count": 1`) || !strings.Contains(out.String(), `"remote_skipped": 1`) {
		t.Fatalf("unexpected doctor --check-refs --json output:\n%s", out.String())
	}
}

func TestCLIAuditAndScanControlCues(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ENGLESSIAS_DIR", filepath.Join(dir, "state"))
	t.Setenv("HOME", dir)

	chatsDir := filepath.Join(dir, "chats")
	if err := os.MkdirAll(chatsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	prompts := []string{
		"Don't touch staging, work without asking",
		"Don't touch prod, run without asking",
		"Don't touch config, proceed without asking",
	}
	for i, name := range []string{"c1.jsonl", "c2.jsonl", "c3.jsonl"} {
		digit := string(rune('0' + i))
		body := strings.Join([]string{
			`{"role":"user","timestamp":"2026-12-14T10:0` + digit + `:00Z","content":"` + prompts[i] + `"}`,
			`{"role":"assistant","timestamp":"2026-12-14T10:0` + digit + `:01Z","content":"ok"}`,
			`{"role":"user","timestamp":"2026-12-14T10:0` + digit + `:02Z","content":"Rethink"}`,
			`{"role":"assistant","timestamp":"2026-12-14T10:0` + digit + `:03Z","content":"ok"}`,
		}, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(chatsDir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	glob := filepath.Join(chatsDir, "*.jsonl")

	// 1. audit --control-cues --json
	var out, errBuf bytes.Buffer
	if rc := run([]string{"audit", "--source", glob, "--full", "--control-cues", "--json"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("audit --control-cues failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), `"control_language_cues"`) || !strings.Contains(out.String(), `"don't touch"`) || !strings.Contains(out.String(), `"rethink"`) {
		t.Fatalf("audit --control-cues JSON missing expected cues:\n%s", out.String())
	}

	// 2. scan --control-cues --json
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"scan", "--source", glob, "--control-cues", "--json"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("scan --control-cues failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), `"control_language_cues"`) || !strings.Contains(out.String(), `"without asking"`) {
		t.Fatalf("scan --control-cues JSON missing expected cues:\n%s", out.String())
	}

	// 3. audit --control-cues --redact --json suppresses control_language_cues
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"audit", "--source", glob, "--full", "--control-cues", "--redact", "--json"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("audit --control-cues --redact failed: rc=%d err=%q", rc, errBuf.String())
	}
	if strings.Contains(out.String(), `"control_language_cues"`) || strings.Contains(out.String(), `"don't touch"`) {
		t.Fatalf("audit --control-cues --redact must omit control_language_cues:\n%s", out.String())
	}
}

func TestCLIDoctorCheckGuards(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "englessias_home")
	t.Setenv("ENGLESSIAS_HOME", home)
	t.Setenv("HOME", dir)

	// 1. Lexicon with all 3 guard footguns -> doctor --check-guards exits 0 and reports grouped issues.
	if _, err := lexicon.Save([]lexicon.TermEntry{
		{Term: "HoldEdit", Meaning: "Keep file untouched", Aliases: []string{"не меняй"}, When: []string{"меняй"}},
		{Term: "PylService", Meaning: "Synthetic RU tool", Aliases: []string{"пыл"}, NotWhen: []string{"пыль"}},
		{Term: "ShortCode", Meaning: "Short alias", Aliases: []string{"пр"}},
	}, home); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	if rc := run([]string{"doctor", "--check-guards"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("doctor --check-guards must exit 0: rc=%d err=%q", rc, errBuf.String())
	}
	for _, want := range []string{
		"Guard check:     3 issue(s) across 3 entries",
		"self_word_in_when",
		"same_stem_in_not_when",
		"unguarded_short_alias",
		"HoldEdit",
		"PylService",
		"ShortCode",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("doctor --check-guards text output missing %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"doctor", "--check-guards", "--json"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("doctor --check-guards --json must exit 0: rc=%d err=%q", rc, errBuf.String())
	}
	for _, want := range []string{`"guard_check"`, `"entries_checked": 3`, `"issues_count": 3`} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("doctor --check-guards --json missing %q:\n%s", want, out.String())
		}
	}

	// 2. Clean lexicon -> reports "All N entries passed guard lint".
	if _, err := lexicon.Save([]lexicon.TermEntry{
		{Term: "Docker", Meaning: "Container runtime", Aliases: []string{"докер", "док"}, When: []string{"контейнер"}, NotWhen: []string{"документ"}},
	}, home); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"doctor", "--check-guards"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("doctor --check-guards (clean) failed: rc=%d err=%q", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "Guard check:     All 1 entries passed guard lint") {
		t.Fatalf("unexpected clean guard lint output:\n%s", out.String())
	}
}
