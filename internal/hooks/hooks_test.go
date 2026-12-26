package hooks_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rfc1180/englessias/internal/audit"
	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/hooks"
	"github.com/rfc1180/englessias/internal/lexicon"
)

func setupDemoDir(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "data")
	if _, err := lexicon.ImportTSVText(lexicon.DemoTSV(), root, "example"); err != nil {
		t.Fatalf("import demo: %v", err)
	}
	return root
}

func TestInlineMemoryOptInAndNoSelfEcho(t *testing.T) {
	root := setupDemoDir(t)

	// Default allow_inline_memory is false -> must NOT mutate lexicon
	rOff := hooks.ResolvePrompt("запомни: башкли — локальная оболочка bash", "", 0, root, true)
	if rOff.MemoryAction != "" {
		t.Fatalf("expected empty MemoryAction when disabled, got %q", rOff.MemoryAction)
	}
	entries, _ := lexicon.Load(root, true)
	for _, e := range entries {
		if e.Term == "башкли" {
			t.Fatalf("term should not be added when allow_inline_memory=false")
		}
	}

	// Enable allow_inline_memory explicitly
	cfg, _ := config.Load(root, true)
	cfg.AllowInlineMemory = true
	if _, err := config.Save(cfg, root); err != nil {
		t.Fatalf("save config: %v", err)
	}

	rOn := hooks.ResolvePrompt("запомни: башкли — локальная оболочка bash", "", 0, root, true)
	if rOn.MemoryAction != "remembered:башкли" {
		t.Fatalf("MemoryAction = %q, want remembered:башкли", rOn.MemoryAction)
	}
	if strings.Contains(rOn.AdditionalContext, "башкли") {
		t.Fatalf("must not self-echo just-added term: %q", rOn.AdditionalContext)
	}

	rNext := hooks.ResolvePrompt("проверь конфиг башкли", "", 0, root, true)
	if rNext.Stage != "stage1_hit" || !strings.Contains(rNext.AdditionalContext, "башкли") {
		t.Fatalf("expected stage1_hit with башкли, got %+v", rNext)
	}

	rFgt := hooks.ResolvePrompt("убери из словаря башкли", "", 0, root, true)
	if rFgt.MemoryAction != "forgotten:башкли" {
		t.Fatalf("MemoryAction = %q, want forgotten:башкли", rFgt.MemoryAction)
	}
}

func TestSessionDedupOrderingMaxCharsAndFastInvZeroIO(t *testing.T) {
	root := setupDemoDir(t)

	// Zero-IO fast_inv on non-existent dir must NOT create dir or metrics.jsonl
	untouched := filepath.Join(t.TempDir(), "untouched")
	rFast := hooks.ResolvePrompt("проверь гит", "s0", 1, untouched, true)
	if rFast.Stage != "fast_inv" || rFast.AdditionalContext != "" {
		t.Fatalf("unexpected fast_inv result: %+v", rFast)
	}
	if _, err := os.Stat(untouched); !os.IsNotExist(err) {
		t.Fatalf("fast_inv must not create data dir")
	}

	// Turn 1: Docker; Turn 2: Docker + Git -> only Git; Turn 3: Docker -> dedup_skip
	r1 := hooks.ResolvePrompt("подними контейнер докером", "sess-1", 0, root, true)
	if r1.Stage != "stage1_hit" || !strings.Contains(r1.AdditionalContext, "Docker") {
		t.Fatalf("turn 1: %+v", r1)
	}
	r2 := hooks.ResolvePrompt("подними контейнер докером и проверь гит", "sess-1", 0, root, true)
	if r2.Stage != "stage1_hit" || strings.Contains(r2.AdditionalContext, "Docker") || !strings.Contains(r2.AdditionalContext, "Git") {
		t.Fatalf("turn 2: %+v", r2)
	}
	r3 := hooks.ResolvePrompt("подними контейнер докером", "sess-1", 0, root, true)
	if r3.Stage != "dedup_skip" || r3.AdditionalContext != "" {
		t.Fatalf("turn 3: %+v", r3)
	}

	// Cap max_hints=2: Turn 2 new term isn't crowded out by Turn 1 seen terms
	cfg, _ := config.Load(root, true)
	cfg.MaxHintsPerPrompt = 2
	_, _ = config.Save(cfg, root)

	ro1 := hooks.ResolvePrompt("проверь докер и гит", "sess-ord", 0, root, true)
	if ro1.HintsCount != 2 {
		t.Fatalf("expected 2 hints on turn 1, got %d", ro1.HintsCount)
	}
	ro2 := hooks.ResolvePrompt("проверь докер и гит и webhook", "sess-ord", 0, root, true)
	if ro2.Stage != "stage1_hit" || len(ro2.MatchedTerms) != 1 || ro2.MatchedTerms[0] != "Webhook" {
		t.Fatalf("expected Webhook on turn 2, got %+v", ro2)
	}

	// Tight max_hint_chars: only emitted term is saved to receipt, 2nd term fires on Turn 2
	cfg.MaxHintChars = 140
	_, _ = config.Save(cfg, root)
	rt1 := hooks.ResolvePrompt("проверь гит и webhook", "sess-tight", 0, root, true)
	if rt1.HintsCount != 1 {
		t.Fatalf("expected 1 hint under tight max_chars, got %+v", rt1)
	}
	rt2 := hooks.ResolvePrompt("проверь гит и webhook", "sess-tight", 0, root, true)
	if rt2.HintsCount != 1 || rt2.MatchedTerms[0] == rt1.MatchedTerms[0] {
		t.Fatalf("expected second term on turn 2, got t1=%v t2=%v", rt1.MatchedTerms, rt2.MatchedTerms)
	}
}

func TestHookStdioNestedPayloadsAndFailOpen(t *testing.T) {
	root := setupDemoDir(t)

	// Nested fields + non-int invocationNum must not crash
	p, sid, inv := hooks.ExtractHookFields(map[string]any{
		"event": map[string]any{
			"userPrompt":     "проверь гит",
			"conversationId": "c-7",
			"invocationNum":  "not-a-number",
		},
	})
	if p != "проверь гит" || sid != "c-7" || inv != 0 {
		t.Fatalf("ExtractHookFields = (%q, %q, %d)", p, sid, inv)
	}

	// Richer hook payload + dynamic hookEventName
	rich := map[string]any{
		"hookInput": map[string]any{
			"message":       map[string]any{"content": []any{map[string]any{"type": "text", "text": "проверь гит"}}},
			"threadId":      "thr-9",
			"hookEventName": "BeforePrompt",
		},
	}
	p2, s2, _ := hooks.ExtractHookFields(rich)
	if p2 != "проверь гит" || s2 != "thr-9" || hooks.ExtractHookEventName(rich) != "BeforePrompt" {
		t.Fatalf("rich payload mismatch: p=%q s=%q ev=%q", p2, s2, hooks.ExtractHookEventName(rich))
	}

	// Standard format
	var buf bytes.Buffer
	rc := hooks.RunHookStdio("standard", strings.NewReader(`{"prompt":"проверь гит","session_id":"hk1"}`), &buf, root)
	if rc != 0 {
		t.Fatalf("expected rc=0, got %d", rc)
	}
	var outStd map[string]any
	if err := json.Unmarshal(buf.Bytes(), &outStd); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if ctx, _ := outStd["additionalContext"].(string); !strings.Contains(ctx, "Git") {
		t.Fatalf("expected Git in standard output: %v", outStd)
	}

	// Wrapped format
	buf.Reset()
	rc2 := hooks.RunHookStdio("wrapped", strings.NewReader(`{"request":{"prompt":"проверь гит"},"session_id":"hk2"}`), &buf, root)
	if rc2 != 0 {
		t.Fatalf("expected rc=0, got %d", rc2)
	}
	var outWrap map[string]any
	_ = json.Unmarshal(buf.Bytes(), &outWrap)
	hso, _ := outWrap["hookSpecificOutput"].(map[string]any)
	if hso["hookEventName"] != "UserPromptSubmit" || !strings.Contains(hso["additionalContext"].(string), "Git") {
		t.Fatalf("unexpected wrapped output: %v", outWrap)
	}

	// Invalid JSON -> fail-open {}
	buf.Reset()
	rc3 := hooks.RunHookStdio("standard", strings.NewReader(`{broken json`), &buf, root)
	if rc3 != 0 || strings.TrimSpace(buf.String()) != "{}" {
		t.Fatalf("expected fail-open {}, got rc=%d out=%q", rc3, buf.String())
	}
}

func TestCorruptJSONSensitiveGuardAndLosslessRoundTrip(t *testing.T) {
	root := filepath.Join(t.TempDir(), "corrupt")
	_ = os.MkdirAll(root, 0o700)
	lexPath := filepath.Join(root, "lexicon.json")
	cfgPath := filepath.Join(root, "config.json")
	_ = os.WriteFile(lexPath, []byte("{corrupt json"), 0o600)
	_ = os.WriteFile(cfgPath, []byte("{corrupt cfg"), 0o600)

	// Fail-open non-strict reads stay safe
	if entries, err := lexicon.Load(root, false); err != nil || len(entries) != 0 {
		t.Fatalf("non-strict lexicon load failed: %v %v", entries, err)
	}
	if _, err := config.Load(root, false); err != nil {
		t.Fatalf("non-strict config load failed: %v", err)
	}

	// Strict loads & mutating paths fail and preserve original bytes
	if _, err := lexicon.Load(root, true); err == nil {
		t.Fatalf("strict lexicon load should fail")
	}
	if _, err := config.Load(root, true); err == nil {
		t.Fatalf("strict config load should fail")
	}
	if _, err := lexicon.Remember("TestTerm", "Meaning", nil, nil, nil, "manual", root); err == nil {
		t.Fatalf("Remember should fail on corrupt lexicon")
	}
	if _, err := lexicon.Forget("TestTerm", root); err == nil {
		t.Fatalf("Forget should fail on corrupt lexicon")
	}
	if _, err := lexicon.ImportTSVText("Foo\tfoo\tBar", root, "import"); err == nil {
		t.Fatalf("ImportTSVText should fail on corrupt lexicon")
	}
	if raw, _ := os.ReadFile(lexPath); string(raw) != "{corrupt json" {
		t.Fatalf("corrupt lexicon was modified!")
	}

	// Sensitive data blocked in aliases, when, not_when
	cleanRoot := setupDemoDir(t)
	if _, err := lexicon.Remember("Safe", "Meaning", []string{"alice@example.com"}, nil, nil, "manual", cleanRoot); err == nil {
		t.Errorf("expected error for email in aliases")
	}
	if _, err := lexicon.Remember("Safe", "Meaning", nil, []string{"sk-1234567890abcdefghijklmnop"}, nil, "manual", cleanRoot); err == nil {
		t.Errorf("expected error for API key in when")
	}
	if _, err := lexicon.Remember("Safe", "Meaning", nil, nil, []string{"+7 999 123-45-67"}, "manual", cleanRoot); err == nil {
		t.Errorf("expected error for phone in not_when")
	}

	// Lossless TSV & JSON export/import round-trip (including '|' and '\t'/'\n' sanitization)
	if _, err := lexicon.Remember("PipeTest", "Supports A | B\tsyntax\nline2", []string{"пайп", "pipetest"}, []string{"конвейер"}, []string{"труба"}, "manual", cleanRoot); err != nil {
		t.Fatalf("remember PipeTest: %v", err)
	}
	tsvOut, err := lexicon.Export("tsv", "", cleanRoot)
	if err != nil {
		t.Fatalf("export tsv: %v", err)
	}
	vocabOut, err := lexicon.Export("vocab-txt", "", cleanRoot)
	if err != nil || !strings.Contains(vocabOut, "Kubernetes") {
		t.Fatalf("export vocab-txt failed: %v", err)
	}
	jsonFile := filepath.Join(t.TempDir(), "lex.json")
	if _, err := lexicon.Export("json", jsonFile, cleanRoot); err != nil {
		t.Fatalf("export json: %v", err)
	}

	freshTSV := filepath.Join(t.TempDir(), "fresh_tsv")
	tsvFile := filepath.Join(t.TempDir(), "exp.tsv")
	_ = os.WriteFile(tsvFile, []byte(tsvOut), 0o600)
	n, err := lexicon.ImportFile(tsvFile, freshTSV, "import")
	if err != nil || n < 15 {
		t.Fatalf("import tsv failed: n=%d err=%v", n, err)
	}
	reloaded, _ := lexicon.Load(freshTSV, true)
	byTerm := map[string]lexicon.TermEntry{}
	for _, e := range reloaded {
		byTerm[e.Term] = e
	}
	pt := byTerm["PipeTest"]
	if pt.Meaning != "Supports A | B syntax line2" || len(pt.When) != 1 || pt.When[0] != "конвейер" || len(pt.NotWhen) != 1 || pt.NotWhen[0] != "труба" {
		t.Fatalf("lossless TSV round-trip mismatch: %+v", pt)
	}

	freshJSON := filepath.Join(t.TempDir(), "fresh_json")
	n2, err := lexicon.ImportFile(jsonFile, freshJSON, "import")
	if err != nil || n2 != n {
		t.Fatalf("import json failed: n=%d err=%v", n2, err)
	}

	// Metrics rotation (> 5 MB) & script-aware token estimate
	mpath := filepath.Join(t.TempDir(), "metrics.jsonl")
	row := strings.Repeat("a", 500) + "\n"
	_ = os.WriteFile(mpath, []byte(strings.Repeat(row, 11000)), 0o600)
	hooks.MaybeRotateMetrics(mpath)
	rotRaw, _ := os.ReadFile(mpath)
	rotLines := strings.Split(strings.TrimRight(string(rotRaw), "\n"), "\n")
	if len(rotLines) > 10000 {
		t.Fatalf("metrics rotation left %d lines (>10000)", len(rotLines))
	}
	if hooks.EstimateTokens("проверь докер") <= hooks.EstimateTokens("check docker") {
		t.Fatalf("expected Cyrillic token estimate > Latin token estimate")
	}
}

func TestExpandHomeNewHookKeysRulesMDAndFlexibleImports(t *testing.T) {
	// 1. ExpandHome with $VAR, ${VAR}, and Windows %VAR%
	t.Setenv("TEST_ENG_DIR", "/opt/demo")
	if got := config.ExpandHome("$TEST_ENG_DIR/logs/*.jsonl"); got != "/opt/demo/logs/*.jsonl" {
		t.Errorf("ExpandHome($VAR) = %q", got)
	}
	if got := config.ExpandHome("${TEST_ENG_DIR}/logs/*.jsonl"); got != "/opt/demo/logs/*.jsonl" {
		t.Errorf("ExpandHome(${VAR}) = %q", got)
	}
	if got := config.ExpandHome(`%TEST_ENG_DIR%\logs\*.jsonl`); got != `/opt/demo\logs\*.jsonl` {
		t.Errorf("ExpandHome(%%VAR%%) = %q", got)
	}

	// 2. New hook payload keys (tool_info, userPromptSubmit, trajectory_id, task_id, agent_action_name, hook_name)
	p1, s1, _ := hooks.ExtractHookFields(map[string]any{
		"tool_info":         map[string]any{"user_prompt": "проверь апишку"},
		"trajectory_id":     "traj-42",
		"agent_action_name": "pre_user_prompt",
	})
	if p1 != "проверь апишку" || s1 != "traj-42" || hooks.ExtractHookEventName(map[string]any{"agent_action_name": "pre_user_prompt"}) != "pre_user_prompt" {
		t.Errorf("tool_info/trajectory_id/agent_action_name failed: p=%q s=%q", p1, s1)
	}
	p2, s2, _ := hooks.ExtractHookFields(map[string]any{
		"userPromptSubmit": map[string]any{"prompt": "check cicd", "taskId": "task-9", "hook_name": "BeforeAgent"},
	})
	if p2 != "check cicd" || s2 != "task-9" || hooks.ExtractHookEventName(map[string]any{"userPromptSubmit": map[string]any{"hook_name": "BeforeAgent"}}) != "BeforeAgent" {
		t.Errorf("userPromptSubmit/taskId/hook_name failed: p=%q s=%q", p2, s2)
	}

	// 3. Export rules-md format
	root := setupDemoDir(t)
	mdRules, err := lexicon.Export("rules-md", "", root)
	if err != nil {
		t.Fatalf("export rules-md: %v", err)
	}
	if !strings.HasPrefix(mdRules, "# User Term Glossary (englessias)") ||
		!strings.Contains(mdRules, "- **Docker** (`докер`, `док`) — Container runtime and image builder *(only near:") ||
		!strings.Contains(mdRules, "ignore near:") {
		t.Fatalf("rules-md output unexpected:\n%s", mdRules)
	}

	// 4. Flexible imports: Markdown table with outer |, separator row, header row, 2-col rows, and CSV
	mdTable := strings.Join([]string{
		"| Term | Aliases | Meaning | Guards |",
		"|------|---------|---------|--------|",
		"| NebulaOps | небула, nebula | Demo platform | when:deploy |",
		"| PlainTerm | Two column meaning |",
		"Термин\tАлиасы\tЗначение",
		"TabTwo\tTwo-column tab meaning",
	}, "\n")
	impRoot := filepath.Join(t.TempDir(), "imp_md")
	nMD, err := lexicon.ImportReader(strings.NewReader(mdTable), "", impRoot, "import")
	if err != nil || nMD != 3 {
		t.Fatalf("ImportReader md table: n=%d err=%v", nMD, err)
	}
	loadedMD, _ := lexicon.Load(impRoot, true)
	if len(loadedMD) != 3 || loadedMD[0].Term != "NebulaOps" || loadedMD[1].Term != "PlainTerm" || loadedMD[2].Term != "TabTwo" {
		t.Fatalf("unexpected imported entries: %+v", loadedMD)
	}

	csvPath := filepath.Join(t.TempDir(), "terms.csv")
	csvData := "Term,Aliases,Meaning,Guards\nK9s,\"к9с, k9s\",Kubernetes TUI,when:cluster\nSolo,Simple two-column CSV\n"
	_ = os.WriteFile(csvPath, []byte(csvData), 0o644)
	impCSV := filepath.Join(t.TempDir(), "imp_csv")
	nCSV, err := lexicon.ImportFile(csvPath, impCSV, "import")
	if err != nil || nCSV != 2 {
		t.Fatalf("ImportFile CSV: n=%d err=%v", nCSV, err)
	}
	// Stdin CSV auto-detection (ext == "")
	impStdinCSV := filepath.Join(t.TempDir(), "imp_stdin_csv")
	nStdinCSV, err := lexicon.ImportReader(strings.NewReader(csvData), "", impStdinCSV, "import")
	if err != nil || nStdinCSV != 2 {
		t.Fatalf("ImportReader stdin CSV auto-detect: n=%d err=%v", nStdinCSV, err)
	}
}

func TestAntigravityPreInvocationFormatUnwrapAndSubagentGuard(t *testing.T) {
	root := setupDemoDir(t)

	// 1. FormatHookResponse for antigravity (hint vs empty)
	emptyResp := hooks.FormatHookResponse("antigravity", "", "PreInvocation")
	if len(emptyResp) != 0 {
		t.Fatalf("expected empty map for empty context, got %v", emptyResp)
	}
	agResp := hooks.FormatHookResponse("antigravity", "hint text", "PreInvocation")
	rawAG, err := json.Marshal(agResp)
	if err != nil {
		t.Fatalf("marshal antigravity response: %v", err)
	}
	const wantAG = `{"injectSteps":[{"systemMessage":{"systemMessage":"hint text"}}]}`
	if string(rawAG) != wantAG {
		t.Fatalf("antigravity JSON = %s, want %s", rawAG, wantAG)
	}

	// 2. ExtractHookFields reads lastUserInput and unwraps <USER_REQUEST>...</USER_REQUEST>
	agPayload := map[string]any{
		"hookEventName":  "PreInvocation",
		"conversationId": "conv-ag-1",
		"lastUserInput":  "<SYSTEM_MESSAGE>session context</SYSTEM_MESSAGE>\n<USER_REQUEST>\nподними контейнер докером\n</USER_REQUEST>",
	}
	p, sid, inv := hooks.ExtractHookFields(agPayload)
	if p != "подними контейнер докером" || sid != "conv-ag-1" || inv != 0 {
		t.Fatalf("ExtractHookFields(antigravity) = (%q, %q, %d)", p, sid, inv)
	}

	// 3. RunHookStdio explicit --format antigravity + auto-detect on PreInvocation
	for _, mode := range []string{"antigravity", "", "auto"} {
		var buf bytes.Buffer
		in := `{"hookEventName":"PreInvocation","lastUserInput":"<USER_REQUEST>подними контейнер докером</USER_REQUEST>"}`
		rc := hooks.RunHookStdio(mode, strings.NewReader(in), &buf, root)
		if rc != 0 {
			t.Fatalf("RunHookStdio(%q) rc=%d", mode, rc)
		}
		var out map[string]any
		if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
			t.Fatalf("invalid json for mode %q: %v (%q)", mode, err, buf.String())
		}
		steps, ok := out["injectSteps"].([]any)
		if !ok || len(steps) != 1 {
			t.Fatalf("mode %q expected 1 injectStep, got %v", mode, out)
		}
		sm := steps[0].(map[string]any)["systemMessage"].(map[string]any)["systemMessage"].(string)
		if !strings.Contains(sm, "Docker") {
			t.Fatalf("mode %q expected Docker in systemMessage, got %q", mode, sm)
		}
	}

	// Explicit "standard" stays backward-compatible even on Antigravity payload
	var stdBuf bytes.Buffer
	hooks.RunHookStdio("standard", strings.NewReader(`{"lastUserInput":"<USER_REQUEST>проверь гит</USER_REQUEST>"}`), &stdBuf, root)
	var stdOut map[string]any
	_ = json.Unmarshal(stdBuf.Bytes(), &stdOut)
	if ctx, _ := stdOut["additionalContext"].(string); !strings.Contains(ctx, "Git") {
		t.Fatalf("explicit standard mode failed on lastUserInput: %v", stdOut)
	}

	// 4. Subagent / background / automated fast-skip guard (zero-IO on untouched dir)
	skipPayloads := []string{
		`{"lastUserInput":"<USER_REQUEST>проверь гит</USER_REQUEST>","is_background_agent":true}`,
		`{"prompt":"проверь гит","parent_agent_id":"agent-parent-1"}`,
		`{"prompt":"проверь гит","subagent_id":"sub-42"}`,
		`{"lastUserInput":"<USER_REQUEST>проверь гит</USER_REQUEST>","parentConversationId":"conv-parent-7"}`,
		`{"event":{"prompt":"проверь гит","parent_conversation_id":"conv-parent-8"}}`,
		`{"lastUserInput":"<SYSTEM_MESSAGE>\n[Message] timestamp=2026-12-14T00:00:00Z sender=parent проверь гит\n</SYSTEM_MESSAGE>"}`,
		`{"prompt":"You are a prompt classifier. Classify: проверь гит"}`,
	}
	for i, rawIn := range skipPayloads {
		untouched := filepath.Join(t.TempDir(), "untouched")
		var buf bytes.Buffer
		rc := hooks.RunHookStdio("antigravity", strings.NewReader(rawIn), &buf, untouched)
		if rc != 0 || strings.TrimSpace(buf.String()) != "{}" {
			t.Errorf("skip case %d (%s): got rc=%d out=%q, want {}", i, rawIn, rc, buf.String())
		}
		if _, err := os.Stat(untouched); !os.IsNotExist(err) {
			t.Errorf("skip case %d must be zero-IO and not create data dir", i)
		}
	}

	// Control: explicit false/empty subagent fields must NOT skip
	var okBuf bytes.Buffer
	rc := hooks.RunHookStdio("antigravity", strings.NewReader(`{"lastUserInput":"<USER_REQUEST>проверь гит</USER_REQUEST>","is_background_agent":false,"parentConversationId":""}`), &okBuf, root)
	if rc != 0 || !strings.Contains(okBuf.String(), "Git") {
		t.Fatalf("non-subagent payload unexpectedly skipped: rc=%d out=%q", rc, okBuf.String())
	}
}

func TestRefHintRenderingValidationAndImports(t *testing.T) {
	root := filepath.Join(t.TempDir(), "ref_data")
	docDir := t.TempDir()
	existingDoc := filepath.Join(docDir, "runbook.md")
	if err := os.WriteFile(existingDoc, []byte("# Runbook\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	missingDoc := filepath.Join(docDir, "does-not-exist.md")

	// 1. Validation rejects control chars/newlines, overly long refs, credentialed URLs, and secret query params
	badRefs := []string{
		"docs/a\nb.md",
		strings.Repeat("a", 241),
		"docs/sk-1234567890abcdefghijklmnop.md",
		"https://user:secret@host/repo",
		"https://token@host/repo",
		"ssh://user:pass@host/org/repo.git",
		"git:secret@github.com:org/repo.git",
		"https://docs.example.com/spec?token=abc123",
		"https://docs.example.com/spec?key=abc123",
		"https://docs.example.com/spec?secret=abc123",
		"https://docs.example.com/spec?password=abc123",
	}
	for _, bad := range badRefs {
		if _, err := lexicon.RememberWithOptions("BadRef", "Test", lexicon.RememberOptions{Ref: bad}, root); err == nil {
			t.Errorf("expected error for unsafe ref %q", bad)
		}
	}

	// 2a. Existing local file & directory + env-expanded path ARE included; missing local file is omitted
	t.Setenv("TEST_REF_DIR", docDir)
	if _, err := lexicon.RememberWithOptions("BillingAPI", "Internal billing service", lexicon.RememberOptions{
		Aliases: []string{"биллинг"}, Ref: existingDoc, Source: "manual",
	}, root); err != nil {
		t.Fatalf("remember BillingAPI: %v", err)
	}
	if _, err := lexicon.RememberWithOptions("RepoDir", "Local repository directory", lexicon.RememberOptions{
		Aliases: []string{"реподир"}, Ref: docDir, Source: "manual",
	}, root); err != nil {
		t.Fatalf("remember RepoDir: %v", err)
	}
	if _, err := lexicon.RememberWithOptions("EnvDoc", "Env-expanded doc term", lexicon.RememberOptions{
		Aliases: []string{"енвдок"}, Ref: "$TEST_REF_DIR/runbook.md", Source: "manual",
	}, root); err != nil {
		t.Fatalf("remember EnvDoc: %v", err)
	}
	if _, err := lexicon.RememberWithOptions("GhostSvc", "Service with missing doc", lexicon.RememberOptions{
		Aliases: []string{"гостсервис"}, Ref: missingDoc, Source: "manual",
	}, root); err != nil {
		t.Fatalf("remember GhostSvc: %v", err)
	}

	// 2b. Remote canonical pointers (https://, git@, ssh://) ARE included strictly offline (zero network calls)
	if _, err := lexicon.RememberWithOptions("BillingRepo", "Billing GitHub repo", lexicon.RememberOptions{
		Aliases: []string{"биллингрепо"}, Ref: "https://github.com/example/billing", Source: "manual",
	}, root); err != nil {
		t.Fatalf("remember BillingRepo: %v", err)
	}
	if _, err := lexicon.RememberWithOptions("BillingGit", "Billing Git SSH remote", lexicon.RememberOptions{
		Aliases: []string{"биллинггит"}, Ref: "git@github.com:example/billing.git", Source: "manual",
	}, root); err != nil {
		t.Fatalf("remember BillingGit: %v", err)
	}
	if _, err := lexicon.RememberWithOptions("BillingSSH", "Billing SSH URI", lexicon.RememberOptions{
		Aliases: []string{"биллингссш"}, Ref: "ssh://git@github.com/example/billing.git", Source: "manual",
	}, root); err != nil {
		t.Fatalf("remember BillingSSH: %v", err)
	}

	rHit := hooks.ResolvePrompt("проверь биллинг и реподир и енвдок", "", 0, root, false)
	if rHit.Stage != "stage1_hit" ||
		!strings.Contains(rHit.AdditionalContext, "["+existingDoc+"]") ||
		!strings.Contains(rHit.AdditionalContext, "["+docDir+"]") ||
		!strings.Contains(rHit.AdditionalContext, "[$TEST_REF_DIR/runbook.md]") {
		t.Fatalf("expected existing local file/dir refs in hint, got: %q", rHit.AdditionalContext)
	}
	rRemote := hooks.ResolvePrompt("проверь биллингрепо и биллинггит и биллингссш", "", 0, root, false)
	if rRemote.Stage != "stage1_hit" ||
		!strings.Contains(rRemote.AdditionalContext, "[https://github.com/example/billing]") ||
		!strings.Contains(rRemote.AdditionalContext, "[git@github.com:example/billing.git]") ||
		!strings.Contains(rRemote.AdditionalContext, "[ssh://git@github.com/example/billing.git]") {
		t.Fatalf("expected remote refs in hint offline, got: %q", rRemote.AdditionalContext)
	}
	rMiss := hooks.ResolvePrompt("проверь гостсервис", "", 0, root, false)
	if rMiss.Stage != "stage1_hit" || !strings.Contains(rMiss.AdditionalContext, "GhostSvc") {
		t.Fatalf("expected GhostSvc hit, got: %+v", rMiss)
	}
	if strings.Contains(rMiss.AdditionalContext, missingDoc) || strings.Contains(rMiss.AdditionalContext, "[") {
		t.Fatalf("missing ref file must be silently omitted from hint, got: %q", rMiss.AdditionalContext)
	}

	// 2c. Hand-edited lexicon.json with credentialed URL must be omitted cleanly on Load/Resolve
	credRoot := filepath.Join(t.TempDir(), "cred_data")
	_ = os.MkdirAll(credRoot, 0o700)
	_ = os.WriteFile(filepath.Join(credRoot, "lexicon.json"), []byte(`{"version":1,"entries":[{"term":"LeakySvc","aliases":["лики"],"meaning":"Test svc","ref":"https://user:secret@host/repo"}]}`), 0o600)
	rCred := hooks.ResolvePrompt("проверь лики", "", 0, credRoot, false)
	if rCred.Stage != "stage1_hit" || strings.Contains(rCred.AdditionalContext, "secret") || strings.Contains(rCred.AdditionalContext, "host/repo") {
		t.Fatalf("credentialed URL must be omitted from hint, got: %q", rCred.AdditionalContext)
	}

	// 3. Tight max_hint_chars keeps term meaning and drops ref suffix instead of dropping the hit
	cfg, _ := config.Load(root, true)
	cfg.MaxHintChars = 115
	if _, err := config.Save(cfg, root); err != nil {
		t.Fatal(err)
	}
	rTight := hooks.ResolvePrompt("проверь биллинг", "", 0, root, false)
	if rTight.Stage != "stage1_hit" || !strings.Contains(rTight.AdditionalContext, "BillingAPI — Internal billing service") {
		t.Fatalf("expected base hint under tight budget, got: %+v", rTight)
	}
	if strings.Contains(rTight.AdditionalContext, existingDoc) {
		t.Fatalf("ref exceeding tight max_hint_chars should be dropped, got: %q", rTight.AdditionalContext)
	}

	// 4. Exports: TSV without refs stays 4-col; with refs adds ref col; rules-md appends (`<ref>`)
	noRefRoot := setupDemoDir(t)
	noRefTSV, err := lexicon.Export("tsv", "", noRefRoot)
	if err != nil || strings.Contains(strings.Split(noRefTSV, "\n")[0], "\tref") {
		t.Fatalf("TSV without refs should not add ref header: %q (err=%v)", strings.Split(noRefTSV, "\n")[0], err)
	}

	withRefTSV, err := lexicon.Export("tsv", "", root)
	if err != nil || !strings.HasPrefix(withRefTSV, "# Term\taliases\tMeaning\tcontext\tref\n") {
		t.Fatalf("TSV with refs header unexpected:\n%s (err=%v)", withRefTSV, err)
	}
	rulesMD, err := lexicon.Export("rules-md", "", root)
	if err != nil || !strings.Contains(rulesMD, "- **BillingAPI** (`биллинг`) — Internal billing service (`"+existingDoc+"`)") {
		t.Fatalf("rules-md ref formatting unexpected:\n%s (err=%v)", rulesMD, err)
	}

	// 5. Import recognizes ref/path/doc/file across JSON, CSV, TSV (5-col, 6-col, named header), and Markdown tables
	impRoot := filepath.Join(t.TempDir(), "imp_refs")
	jsonIn := `[
		{"term":"JsonRef","meaning":"From ref","ref":"docs/a.md"},
		{"term":"JsonPath","meaning":"From path","path":"docs/b.md"},
		{"term":"JsonDoc","meaning":"From doc","doc":"docs/c.md"},
		{"term":"JsonFile","meaning":"From file","file":"docs/d.md"}
	]`
	if n, err := lexicon.ImportJSONText(jsonIn, impRoot, "import"); err != nil || n != 4 {
		t.Fatalf("ImportJSONText refs: n=%d err=%v", n, err)
	}
	csvIn := "Term,Aliases,Meaning,Path\nCsvTerm,цсв,CSV ref term,docs/csv.md\n"
	if n, err := lexicon.ImportCSVText(csvIn, impRoot, "import"); err != nil || n != 1 {
		t.Fatalf("ImportCSVText refs: n=%d err=%v", n, err)
	}
	mdIn := strings.Join([]string{
		"| Term | Aliases | Meaning | Guards | Doc |",
		"| --- | --- | --- | --- | --- |",
		"| MdTerm | мд | Markdown ref term | when:docs | `docs/md.md` |",
	}, "\n")
	if n, err := lexicon.ImportTSVText(mdIn, impRoot, "import"); err != nil || n != 1 {
		t.Fatalf("ImportTSVText md ref: n=%d err=%v", n, err)
	}
	tsv6In := strings.Join([]string{
		"Term\tAliases\tMeaning\tWhen\tNotWhen\tFile",
		"TsvSixNamed\tтсв6\tSix-col named header\tapi\tnoise\tdocs/tsv6-named.md",
	}, "\n")
	if n, err := lexicon.ImportTSVText(tsv6In, impRoot, "import"); err != nil || n != 1 {
		t.Fatalf("ImportTSVText 6-col named: n=%d err=%v", n, err)
	}
	tsvHeaderless := "TsvFiveRaw\tтсв5\tFive-col headerless\twhen:cli\tdocs/tsv5.md\n" +
		"TsvSixRaw\tтсв6р\tSix-col headerless\tcli\tnoise\tdocs/tsv6-raw.md\n"
	if n, err := lexicon.ImportTSVText(tsvHeaderless, impRoot, "import"); err != nil || n != 2 {
		t.Fatalf("ImportTSVText headerless 5/6-col: n=%d err=%v", n, err)
	}

	loaded, err := lexicon.Load(impRoot, true)
	if err != nil {
		t.Fatalf("load imported refs: %v", err)
	}
	wantRefs := map[string]string{
		"JsonRef":     "docs/a.md",
		"JsonPath":    "docs/b.md",
		"JsonDoc":     "docs/c.md",
		"JsonFile":    "docs/d.md",
		"CsvTerm":     "docs/csv.md",
		"MdTerm":      "docs/md.md",
		"TsvSixNamed": "docs/tsv6-named.md",
		"TsvFiveRaw":  "docs/tsv5.md",
		"TsvSixRaw":   "docs/tsv6-raw.md",
	}
	gotRefs := map[string]string{}
	for _, e := range loaded {
		gotRefs[e.Term] = e.Ref
	}
	for term, want := range wantRefs {
		if gotRefs[term] != want {
			t.Errorf("term %q ref = %q, want %q", term, gotRefs[term], want)
		}
	}
}

func TestMetricsAgentAndMatchTriggersInImpact(t *testing.T) {
	root := setupDemoDir(t)
	var buf bytes.Buffer

	// 1. Antigravity hook -> agent="antigravity", matches=["докером->Docker(stem)"]
	if rc := hooks.RunHookStdio("antigravity", strings.NewReader(`{"hookEventName":"PreInvocation","lastUserInput":"<USER_REQUEST>подними контейнер докером</USER_REQUEST>"}`), &buf, root); rc != 0 {
		t.Fatalf("antigravity hook rc=%d", rc)
	}
	// 2. Claude Code wrapped hook (via permission_mode) -> agent="claude"
	buf.Reset()
	if rc := hooks.RunHookStdio("wrapped", strings.NewReader(`{"hook_event_name":"UserPromptSubmit","permission_mode":"default","prompt":"подними контейнер докером"}`), &buf, root); rc != 0 {
		t.Fatalf("claude hook rc=%d", rc)
	}
	// 3. Codex wrapped hook (via thread_id) -> agent="codex"
	buf.Reset()
	if rc := hooks.RunHookStdio("wrapped", strings.NewReader(`{"hook_event_name":"UserPromptSubmit","thread_id":"thr-1","prompt":"check docker container"}`), &buf, root); rc != 0 {
		t.Fatalf("codex hook rc=%d", rc)
	}
	// 4. Gemini wrapped hook (via BeforeAgent) -> agent="gemini"
	buf.Reset()
	if rc := hooks.RunHookStdio("wrapped", strings.NewReader(`{"hook_event_name":"BeforeAgent","prompt":"проверь webhook"}`), &buf, root); rc != 0 {
		t.Fatalf("gemini hook rc=%d", rc)
	}
	// 5. Direct CLI resolve -> agent="resolve"
	res := hooks.ResolvePrompt("посмотри пше статус", "", 0, root, true)
	if len(res.Matches) != 1 || res.Matches[0] != "пше->Git(layout)" {
		t.Fatalf("expected Matches=[пше->Git(layout)], got %v", res.Matches)
	}

	// Verify metrics.jsonl structure & zero raw prompt leakage
	raw, err := os.ReadFile(filepath.Join(root, "metrics.jsonl"))
	if err != nil {
		t.Fatalf("read metrics.jsonl: %v", err)
	}
	metricsText := string(raw)
	if strings.Contains(metricsText, "подними контейнер") || strings.Contains(metricsText, "посмотри пше статус") {
		t.Fatalf("raw prompt leaked into metrics.jsonl: %s", metricsText)
	}
	if !strings.Contains(metricsText, `"agent":"antigravity"`) || !strings.Contains(metricsText, `"докером-\u003eDocker(stem)"`) && !strings.Contains(metricsText, `"докером->Docker(stem)"`) {
		t.Fatalf("expected agent and matches in metrics.jsonl: %s", metricsText)
	}

	// Verify ComputeImpact & FormatImpactMarkdown surface Agents + per-term Triggers
	imp := audit.ComputeImpact(audit.ImpactOptions{Days: 7, Base: root})
	if imp.Observed.Agents["antigravity"] != 1 || imp.Observed.Agents["claude"] != 1 ||
		imp.Observed.Agents["codex"] != 1 || imp.Observed.Agents["gemini"] != 1 || imp.Observed.Agents["resolve"] != 1 {
		t.Fatalf("unexpected Observed.Agents: %+v", imp.Observed.Agents)
	}
	var dockerHit *audit.TermHitCount
	for i := range imp.Observed.TopHelpedTerms {
		if imp.Observed.TopHelpedTerms[i].Term == "Docker" {
			dockerHit = &imp.Observed.TopHelpedTerms[i]
			break
		}
	}
	if dockerHit == nil || dockerHit.Count != 3 || len(dockerHit.Triggers) < 2 {
		t.Fatalf("expected Docker count=3 with >=2 triggers, got %+v", dockerHit)
	}
	if dockerHit.Triggers[0].Token != "докером" || dockerHit.Triggers[0].MatchType != "stem" || dockerHit.Triggers[0].Count != 2 {
		t.Fatalf("unexpected top Docker trigger: %+v", dockerHit.Triggers)
	}
	md := audit.FormatImpactMarkdown(imp)
	if !strings.Contains(md, "| Agents |") || !strings.Contains(md, "докером[stem]×2") || !strings.Contains(md, "docker[exact]×1") {
		t.Fatalf("impact markdown missing agents or triggers:\n%s", md)
	}
}

func TestDictionaryDirectiveSkipsHintsAndMemory(t *testing.T) {
	root := setupDemoDir(t)
	cfg, err := config.Load(root, true)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AllowInlineMemory = true
	if _, err := config.Save(cfg, root); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(lexicon.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"без словаря, проверь Docker",
		"запомни: Лагуна — учебная карточка. Без словаря.",
		"убери из словаря Docker. Не используй словарь.",
	} {
		if result := hooks.ResolvePrompt(q, "", 0, root, false); result.Stage != "opt_out" || result.MemoryAction != "" || result.AdditionalContext != "" {
			t.Fatalf("opt-out failure: %+v", result)
		}
	}
	after, err := os.ReadFile(lexicon.Path(root))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("glossary modified after opt-out")
	}
	if result := hooks.ResolvePrompt("проверь Docker", "", 0, root, false); result.Stage != "stage1_hit" {
		t.Fatal("next request stayed muted")
	}
}

func TestMultiWordSessionDedupAndPromptRepeat(t *testing.T) {
	root := t.TempDir()
	entries := []lexicon.TermEntry{
		{Term: "Project Alpha", Meaning: "Main service workspace", Aliases: []string{"project alpha"}},
		{Term: "Project", Meaning: "Generic project command", Aliases: []string{"project"}},
		{Term: "Quick Note", Meaning: "Short behavioral reminder", Aliases: []string{"quick note"}, Kind: "phrase"},
	}
	if _, err := lexicon.Save(entries, root); err != nil {
		t.Fatal(err)
	}
	sid := "multiword-dedup-sess"
	r1 := hooks.ResolvePrompt("check project alpha and quick note", sid, 0, root, false)
	if r1.Stage != "stage1_hit" || len(r1.MatchedTerms) < 2 {
		t.Fatalf("turn 1 expected hits, got %+v", r1)
	}
	// Exact repeated prompt (e.g. wakeup turn) must skip immediately
	r2 := hooks.ResolvePrompt("check project alpha and quick note", sid, 0, root, false)
	if r2.Stage != "dedup_skip" || len(r2.MatchedTerms) != 0 {
		t.Fatalf("turn 2 expected dedup_skip, got %+v", r2)
	}
	// Different prompt mentioning the same multi-word terms must stay deduplicated,
	// while single-word "Project" must NOT be poisoned by "project alpha"
	r3 := hooks.ResolvePrompt("another quick note about project alpha", sid, 0, root, false)
	for _, term := range r3.MatchedTerms {
		if term == "Project Alpha" || term == "Quick Note" {
			t.Fatalf("turn 3 re-emitted multi-word term %q: %+v", term, r3)
		}
	}
	r4 := hooks.ResolvePrompt("open project now", sid, 0, root, false)
	if !slices.Contains(r4.MatchedTerms, "Project") && !slices.Contains(r1.MatchedTerms, "Project") {
		t.Fatalf("single-word Project was poisoned by multi-word receipt: r1=%+v r4=%+v", r1, r4)
	}
}

func TestPhraseCappedBehindProjectTerms(t *testing.T) {
	root := t.TempDir()
	entries := []lexicon.TermEntry{
		{Term: "AlphaService", Meaning: "Primary backend", Aliases: []string{"alpha"}, Kind: "term"},
		{Term: "BetaWorker", Meaning: "Queue worker", Aliases: []string{"beta"}, Kind: "term"},
		{Term: "Be Brief", Meaning: "Style phrase A", Aliases: []string{"be brief"}, Kind: "phrase"},
		{Term: "Go Ahead", Meaning: "Style phrase B", Aliases: []string{"go ahead"}, Kind: "phrase"},
		{Term: "No Fluff", Meaning: "Style phrase C", Aliases: []string{"no fluff"}, Kind: "phrase"},
	}
	if _, err := lexicon.Save(entries, root); err != nil {
		t.Fatal(err)
	}
	r := hooks.ResolvePrompt("be brief go ahead no fluff check alpha and beta", "tier-sess", 0, root, false)
	if !slices.Contains(r.MatchedTerms, "AlphaService") || !slices.Contains(r.MatchedTerms, "BetaWorker") {
		t.Fatalf("expected both project terms ahead of phrases, got %+v", r.MatchedTerms)
	}
	if len(r.MatchedTerms) > 3 {
		t.Fatalf("expected at most 3 hints, got %+v", r.MatchedTerms)
	}
}
