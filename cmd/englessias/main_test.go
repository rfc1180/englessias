package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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
