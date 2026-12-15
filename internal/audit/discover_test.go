package audit_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/rfc1180/englessias/internal/audit"
	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/lexicon"
)

func TestRunAuditFullCorpusAndTopLimit(t *testing.T) {
	dir := t.TempDir()
	sessDir := filepath.Join(dir, "sessions")
	now := time.Now().UTC().Add(-time.Hour)

	// Create 95 live sessions (> default limit 80).
	for i := 0; i < 95; i++ {
		p := filepath.Join(sessDir, fmt.Sprintf("sess-%03d.jsonl", i))
		ts := now.Add(time.Duration(i) * time.Second).Format(time.RFC3339)
		writeJSONL(t, p,
			map[string]any{"role": "user", "timestamp": ts, "content": fmt.Sprintf("проверь квантор %d и локальный индекс", i)},
			map[string]any{"role": "assistant", "timestamp": ts, "content": "Готово."},
		)
	}

	src := []config.SourceSpec{{Glob: filepath.Join(sessDir, "*.jsonl")}}

	// Default (Full: false, Limit: 0) still defaults to 80 for backwards compatibility.
	repDef := audit.RunAudit(audit.AuditOptions{Sources: src, Base: dir})
	if repDef.SessionsScanned != 80 {
		t.Fatalf("default audit scanned %d sessions, want 80", repDef.SessionsScanned)
	}

	// Full: true scans all 95 live sessions without truncating.
	repFull := audit.RunAudit(audit.AuditOptions{Full: true, TopTerms: 50, Sources: src, Base: dir})
	if repFull.SessionsScanned != 95 {
		t.Fatalf("full audit scanned %d sessions, want 95", repFull.SessionsScanned)
	}
}

func TestRunAuditIncrementalScanCheckpointPrivacy(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "home")
	sessDir := filepath.Join(dir, "sessions")
	t0 := time.Now().UTC().Add(-10 * time.Minute)

	f1 := filepath.Join(sessDir, "s1.jsonl")
	writeJSONL(t, f1,
		map[string]any{"role": "user", "timestamp": t0.Format(time.RFC3339), "content": "super secret prompt phrase alpha beta"},
		map[string]any{"role": "assistant", "timestamp": t0.Format(time.RFC3339), "content": "Done."},
	)
	_ = os.Chtimes(f1, t0, t0)

	src := []config.SourceSpec{{Glob: filepath.Join(sessDir, "*.jsonl")}}

	// 1. Read-only scan does NOT create scan_state.json.
	rep1 := audit.RunAudit(audit.AuditOptions{
		Full: true, SinceCheckpoint: true, SaveCheckpoint: false,
		Sources: src, Base: base,
	})
	if rep1.SessionsScanned != 1 {
		t.Fatalf("initial read-only scan got %d sessions, want 1", rep1.SessionsScanned)
	}
	if _, err := os.Stat(audit.ScanStatePath(base)); !os.IsNotExist(err) {
		t.Fatalf("read-only scan must not create scan_state.json")
	}

	// 2. Scan with SaveCheckpoint creates scan_state.json (0600, strictly 4 metadata keys, zero prompt text).
	rep2 := audit.RunAudit(audit.AuditOptions{
		Full: true, SinceCheckpoint: true, SaveCheckpoint: true,
		Sources: src, Base: base,
	})
	if rep2.SessionsScanned != 1 || rep2.CheckpointSavedTo == "" {
		t.Fatalf("expected checkpoint save on scan: scanned=%d saved=%q", rep2.SessionsScanned, rep2.CheckpointSavedTo)
	}
	info, err := os.Stat(rep2.CheckpointSavedTo)
	if err != nil {
		t.Fatalf("stat scan_state.json: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 on scan_state.json, got %04o", info.Mode().Perm())
	}
	raw, err := os.ReadFile(rep2.CheckpointSavedTo)
	if err != nil {
		t.Fatalf("read scan_state.json: %v", err)
	}
	if strings.Contains(string(raw), "super secret prompt") {
		t.Fatalf("scan_state.json leaked prompt text: %s", string(raw))
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("invalid scan_state.json: %v", err)
	}
	if len(obj) != 4 {
		t.Fatalf("scan_state.json must have exactly 4 fields, got %v", obj)
	}
	for _, k := range []string{"last_scan_ts", "updated_at", "sessions_scanned", "sources_count"} {
		if _, ok := obj[k]; !ok {
			t.Fatalf("scan_state.json missing key %q: %v", k, obj)
		}
	}

	// 3. Re-running SinceCheckpoint immediately finds 0 new sessions.
	rep3 := audit.RunAudit(audit.AuditOptions{
		Full: true, SinceCheckpoint: true, SaveCheckpoint: false,
		Sources: src, Base: base,
	})
	if rep3.SessionsScanned != 0 {
		t.Fatalf("immediate incremental re-scan should see 0 sessions, got %d", rep3.SessionsScanned)
	}

	// 4. Adding a newer file is picked up on the next incremental scan.
	f2 := filepath.Join(sessDir, "s2.jsonl")
	tNew := time.Now().UTC().Add(5 * time.Second)
	writeJSONL(t, f2,
		map[string]any{"role": "user", "timestamp": tNew.Format(time.RFC3339), "content": "проверь новый фоксбот модуль"},
		map[string]any{"role": "assistant", "timestamp": tNew.Format(time.RFC3339), "content": "Ок."},
	)
	_ = os.Chtimes(f2, tNew, tNew)

	rep4 := audit.RunAudit(audit.AuditOptions{
		Full: true, SinceCheckpoint: true, SaveCheckpoint: false,
		Sources: src, Base: base,
	})
	if rep4.SessionsScanned != 1 {
		t.Fatalf("incremental scan after new file got %d sessions, want 1", rep4.SessionsScanned)
	}
}

func TestRunAuditDiscoveryLayersAndPrivacy(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "home")
	now := time.Now().UTC().Add(-2 * time.Hour)
	var files []audit.ChatFileRef

	// 4 sessions with recurring phrases (no grep calls needed!), corrections, and search targets.
	prompts := []string{
		"Запусти ночной прогон и cold launch checklist! У меня есть вопрос https://example.com/secret/path.",
		"Повтори ночной прогон, проверь cold launch checklist. Я сказал Foxbot, а написало Фокстрот в чате.",
		"Сделай ночной прогон и cold launch checklist. Вместо Redis написало редис. Also i meant Docker not Podman.",
		"Нужен ночной прогон и cold launch checklist. Не только тест, а фича. Диктовка сломала k9s. Instead of Nomad it wrote normal.",
	}
	for i, ptxt := range prompts {
		p := filepath.Join(dir, fmt.Sprintf("live-%d.jsonl", i))
		ts := now.Add(time.Duration(i) * time.Minute)
		rows := []map[string]any{
			{"role": "user", "timestamp": ts.Format(time.RFC3339), "content": ptxt},
		}
		if i < 3 {
			rows = append(rows, map[string]any{
				"role": "assistant", "timestamp": ts.Add(3 * time.Second).Format(time.RFC3339),
				"content": []any{
					map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "billing_ledger"}},
					map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "func"}},
					map[string]any{"type": "tool_use", "name": "bash", "input": map[string]any{"command": `find . -name "*invoice_worker*"`}},
				},
			})
		} else {
			rows = append(rows, map[string]any{
				"role": "assistant", "timestamp": ts.Add(2 * time.Second).Format(time.RFC3339),
				"content": "Готово.",
			})
		}
		writeJSONL(t, p, rows...)
		files = append(files, audit.ChatFileRef{App: "codex", Path: p})
	}

	// Extra session with a secret inside a correction statement + a phrase appearing only in 2 sessions.
	pSecret := filepath.Join(dir, "live-secret.jsonl")
	tsSec := now.Add(10 * time.Minute)
	writeJSONL(t, pSecret,
		map[string]any{
			"role":      "user",
			"timestamp": tsSec.Format(time.RFC3339),
			"content":   "Я сказал Alpha, а написало Beta ключ sk-1234567890abcdef1234567890 и user@example.com. Rare pair alpha beta.",
		},
		map[string]any{
			"role":      "assistant",
			"timestamp": tsSec.Add(2 * time.Second).Format(time.RFC3339),
			"content": []any{
				map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "one_time_target"}},
				map[string]any{"type": "tool_use", "name": "memory_search", "input": map[string]any{"query": "staging_deploy"}},
			},
		},
	)
	files = append(files, audit.ChatFileRef{App: "codex", Path: pSecret})

	pMem2 := filepath.Join(dir, "live-mem2.jsonl")
	tsMem2 := now.Add(11 * time.Minute)
	writeJSONL(t, pMem2,
		map[string]any{"role": "user", "timestamp": tsMem2.Format(time.RFC3339), "content": "Not Alpha, but Gamma. Rare pair alpha beta. Rare pair alpha beta."},
		map[string]any{
			"role":      "assistant",
			"timestamp": tsMem2.Add(2 * time.Second).Format(time.RFC3339),
			"content": []any{
				map[string]any{"type": "tool_use", "name": "memory_search", "input": map[string]any{"query": "staging_deploy"}},
			},
		},
	)
	files = append(files, audit.ChatFileRef{App: "codex", Path: pMem2})

	rep := audit.RunAudit(audit.AuditOptions{Full: true, TopTerms: 25, Base: base, ChatFiles: files})

	// 1. Verify TopRecurringPhrases
	phraseMap := make(map[string]audit.RecurringPhraseRecord)
	for _, ph := range rep.TopRecurringPhrases {
		phraseMap[ph.Phrase] = ph
	}
	if ph, ok := phraseMap["ночной прогон"]; !ok || ph.Sessions != 4 {
		t.Errorf("expected recurring Cyrillic phrase 'ночной прогон' (4 sessions), got %+v", rep.TopRecurringPhrases)
	}
	if ph, ok := phraseMap["cold launch checklist"]; !ok || ph.Sessions != 4 {
		t.Errorf("expected recurring 3-gram 'cold launch checklist' (4 sessions), got %+v", rep.TopRecurringPhrases)
	}
	// Subsumed 2-grams with identical session count (4) must be deduplicated!
	if _, leaked := phraseMap["cold launch"]; leaked {
		t.Errorf("subsumed 2-gram 'cold launch' should be deduplicated when 3-gram has identical count")
	}
	if _, leaked := phraseMap["launch checklist"]; leaked {
		t.Errorf("subsumed 2-gram 'launch checklist' should be deduplicated when 3-gram has identical count")
	}
	// Stopword-only and <3 session phrases must be absent.
	for _, bad := range []string{"у меня есть", "у меня", "rare pair", "alpha beta"} {
		if _, leaked := phraseMap[bad]; leaked {
			t.Errorf("phrase %q should not appear in TopRecurringPhrases", bad)
		}
	}

	// 2. Verify DetectedCorrections
	if len(rep.DetectedCorrections) < 3 {
		t.Fatalf("expected >= 3 detected corrections, got %+v", rep.DetectedCorrections)
	}
	patterns := make(map[string]bool)
	for _, c := range rep.DetectedCorrections {
		patterns[c.Pattern] = true
		if utf8.RuneCountInString(c.Snippet) > 110 {
			t.Errorf("correction snippet exceeds 110 runes: %q", c.Snippet)
		}
		if strings.Contains(c.Snippet, "sk-1234567890") || strings.Contains(c.Snippet, "user@example.com") {
			t.Fatalf("correction leaked secret/PII: %+v", c)
		}
	}
	for _, wantPat := range []string{"ru_said_wrote", "ru_instead_wrote", "en_not_x_but_y"} {
		if !patterns[wantPat] {
			t.Errorf("expected correction pattern %q in %+v", wantPat, rep.DetectedCorrections)
		}
	}

	// 3. Verify RecurringSearchTargets
	targetMap := make(map[string]audit.SearchTargetRecord)
	for _, st := range rep.RecurringSearchTargets {
		targetMap[st.Target] = st
	}
	if st, ok := targetMap["billing_ledger"]; !ok || st.Sessions != 3 || st.ToolKind != "grep_search" {
		t.Errorf("expected billing_ledger (3 sessions, grep_search), got %+v", rep.RecurringSearchTargets)
	}
	if st, ok := targetMap["invoice_worker"]; !ok || st.Sessions != 3 || st.ToolKind != "find_ls" {
		t.Errorf("expected invoice_worker (3 sessions, find_ls), got %+v", rep.RecurringSearchTargets)
	}
	if st, ok := targetMap["staging_deploy"]; !ok || st.Sessions != 2 || st.ToolKind != "memory_history" {
		t.Errorf("expected staging_deploy (2 sessions, memory_history), got %+v", rep.RecurringSearchTargets)
	}
	for _, bad := range []string{"func", "one_time_target"} {
		if _, leaked := targetMap[bad]; leaked {
			t.Errorf("target %q must not appear in RecurringSearchTargets", bad)
		}
	}

	// 4. Verify --redact privacy in report, Markdown, and HTML.
	repRed := audit.RunAudit(audit.AuditOptions{Full: true, TopTerms: 25, Redact: true, Base: base, ChatFiles: files})
	for _, ph := range repRed.TopRecurringPhrases {
		if len(ph.Examples) > 0 {
			t.Errorf("redacted phrase must omit examples: %+v", ph)
		}
	}
	for _, c := range repRed.DetectedCorrections {
		if !strings.HasPrefix(c.SessionID, "anon-") || c.Snippet != "" {
			t.Errorf("redacted correction must hash session ID and omit snippet: %+v", c)
		}
	}

	md := audit.FormatAuditMarkdown(rep, false)
	for _, sec := range []string{"## Top Recurring Phrases", "## Detected User Corrections", "## Recurring Search Targets", "billing_ledger", "ночной прогон"} {
		if !strings.Contains(md, sec) {
			t.Errorf("Markdown missing %q:\n%s", sec, md)
		}
	}
	mdRed := audit.FormatAuditMarkdown(repRed, true)
	if strings.Contains(mdRed, "Фокстрот") || strings.Contains(mdRed, "live-1") {
		t.Errorf("Redacted Markdown leaked raw snippet or session ID:\n%s", mdRed)
	}

	// HTML must remain 100% pure numeric stats — NEVER leak phrases, snippets, or target strings!
	htmlOut := audit.FormatAuditHTML(rep, false)
	for _, want := range []string{"Recurring phrases", "Detected corrections", "Recurring search targets"} {
		if !strings.Contains(htmlOut, want) {
			t.Errorf("HTML missing pure stat label %q", want)
		}
	}
	for _, forbidden := range []string{"ночной прогон", "cold launch checklist", "billing_ledger", "Фокстрот"} {
		if strings.Contains(htmlOut, forbidden) {
			t.Errorf("HTML must NOT leak text %q", forbidden)
		}
	}
}

func TestDetectedCorrectionsCapAt60AndDedup(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC().Add(-time.Hour)
	var files []audit.ChatFileRef
	for i := 0; i < 66; i++ {
		p := filepath.Join(dir, fmt.Sprintf("c-%02d.jsonl", i))
		ts := now.Add(time.Duration(i) * time.Minute).Format(time.RFC3339)
		writeJSONL(t, p,
			map[string]any{"role": "user", "timestamp": ts, "content": fmt.Sprintf("I meant module_%02d not old_%02d", i, i)},
			map[string]any{"role": "assistant", "timestamp": ts, "content": "OK"},
		)
		files = append(files, audit.ChatFileRef{App: "codex", Path: p})
	}
	rep := audit.RunAudit(audit.AuditOptions{Full: true, ChatFiles: files})
	if len(rep.DetectedCorrections) != 60 {
		t.Fatalf("expected corrections capped at 60, got %d", len(rep.DetectedCorrections))
	}
	if !strings.Contains(rep.DetectedCorrections[0].Snippet, "module_65") {
		t.Errorf("expected most recent correction first, got %+v", rep.DetectedCorrections[0])
	}
}

func TestTemplatePromptSuppressionAndNoiseFiltering(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC().Add(-time.Hour)
	var files []audit.ChatFileRef

	// 200+ rune repeated automation template prompt across 5 sessions with a distinctive phrase & fake correction cue.
	longTemplate := "Automated nightly verification workflow for distributed cluster telemetry nodes and deterministic benchmark checks. " +
		"Please run full synthetic pipeline sweep across staging replicas without altering thresholds, verify latency budgets, " +
		"and summarize any anomalies cleanly. I meant nothing personal here, just automated boilerplate."

	for i := 0; i < 5; i++ {
		p := filepath.Join(dir, fmt.Sprintf("tpl-%d.jsonl", i))
		ts := now.Add(time.Duration(i) * time.Minute)
		writeJSONL(t, p,
			map[string]any{"role": "user", "timestamp": ts.Format(time.RFC3339), "content": longTemplate + fmt.Sprintf(" run #%d", i)},
			map[string]any{"role": "assistant", "timestamp": ts.Add(2 * time.Second).Format(time.RFC3339), "content": "Done."},
			map[string]any{
				"role":      "user",
				"timestamp": ts.Add(5 * time.Second).Format(time.RFC3339),
				"content":   "Canary build! В одном чате с этим в начале на русском, by the way. Do not replace, restyle, recolor the image. Качество не упало, а скорость выросла.",
			},
			map[string]any{"role": "assistant", "timestamp": ts.Add(7 * time.Second).Format(time.RFC3339), "content": "OK."},
		)
		files = append(files, audit.ChatFileRef{App: "codex", Path: p})
	}

	// Instruction-header prompt ("Правила: 1." / "Rules: 1.") must also be suppressed.
	pInstr := filepath.Join(dir, "instr.jsonl")
	writeJSONL(t, pInstr,
		map[string]any{"role": "user", "timestamp": now.Add(10 * time.Minute).Format(time.RFC3339), "content": "Правила: 1. Учитывай опечатки голосовой диктовки и контекст."},
		map[string]any{"role": "assistant", "timestamp": now.Add(11 * time.Minute).Format(time.RFC3339), "content": "OK."},
	)
	files = append(files, audit.ChatFileRef{App: "codex", Path: pInstr})

	rep := audit.RunAudit(audit.AuditOptions{Full: true, TopTerms: 40, ChatFiles: files})

	phraseSet := make(map[string]int)
	for _, ph := range rep.TopRecurringPhrases {
		phraseSet[ph.Phrase] = ph.Sessions
	}
	if phraseSet["canary build"] != 5 {
		t.Errorf("expected genuine organic phrase 'canary build' (5 sessions), got %+v", rep.TopRecurringPhrases)
	}
	// Template phrases and discourse fillers must NOT leak.
	for _, bad := range []string{
		"distributed cluster telemetry", "synthetic pipeline sweep", "automated nightly verification",
		"в одном", "с этим", "в начале", "на русском", "by the way",
	} {
		if _, leaked := phraseSet[bad]; leaked {
			t.Errorf("template/filler phrase %q leaked into TopRecurringPhrases: %+v", bad, rep.TopRecurringPhrases)
		}
	}
	// Neither template boilerplate, nor "Rules: 1.", nor "Do not replace, restyle", nor "не упало, а" should trigger corrections.
	if len(rep.DetectedCorrections) != 0 {
		t.Errorf("expected 0 false-positive corrections, got %+v", rep.DetectedCorrections)
	}
}

func TestAcronymsShortUtterancesAndUncoveredResidual(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "home")
	now := time.Now().UTC().Add(-2 * time.Hour)
	var files []audit.ChatFileRef

	// 4 live sessions containing:
	// - Recurring terms: "zephyrus" (covered in lexicon), "quasar" (uncovered, non-pain 4 sessions!)
	// - Recurring acronyms: "pr", "k8s", "b2b", "тз", "кп" (plus noise: "не", "на", "the", "and", "123", "10s", "2x")
	// - Recurring phrases: "ночной прогон" (covered), "cold launch" (uncovered)
	// - Short conversational utterances (1-6 words): "и далее", "разверни", "по плану", "шаг вперед", "keep going"
	//   plus noise keepalives/fillers: "ок", "да", "привет", "thanks", "."
	// - Recurring search targets:
	//   - "billing_ledger": in lexicon WITH Ref -> dropped by --uncovered (counted in TargetsWithRef)
	//   - "invoice_worker": in lexicon WITHOUT Ref -> KEPT by --uncovered (counted in TargetsNeedingRef!)
	//   - "queue_dispatcher": NOT in lexicon -> KEPT by --uncovered (counted in TargetsNeedingRef)
	for i := 0; i < 4; i++ {
		p := filepath.Join(dir, fmt.Sprintf("wave-%d.jsonl", i))
		ts := now.Add(time.Duration(i) * time.Minute)
		rows := []map[string]any{
			{
				"role":      "user",
				"timestamp": ts.Format(time.RFC3339),
				"content":   "Проверь zephyrus и quasar, подготовь PR для k8s и b2b, обнови ТЗ и КП. Не на the and 123 10s 2x. Сделай ночной прогон и cold launch.",
			},
			{
				"role":      "assistant",
				"timestamp": ts.Add(2 * time.Second).Format(time.RFC3339),
				"content": []any{
					map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "billing_ledger"}},
					map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "invoice_worker"}},
					map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "queue_dispatcher"}},
					map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "k8s"}},
					map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "zephyrus"}},
				},
			},
			{"role": "user", "timestamp": ts.Add(10 * time.Second).Format(time.RFC3339), "content": "разверни"},
			{"role": "assistant", "timestamp": ts.Add(11 * time.Second).Format(time.RFC3339), "content": "Ок."},
			{"role": "user", "timestamp": ts.Add(12 * time.Second).Format(time.RFC3339), "content": "по плану"},
			{"role": "assistant", "timestamp": ts.Add(13 * time.Second).Format(time.RFC3339), "content": "Ок."},
			{"role": "user", "timestamp": ts.Add(14 * time.Second).Format(time.RFC3339), "content": "и далее"},
			{"role": "assistant", "timestamp": ts.Add(15 * time.Second).Format(time.RFC3339), "content": "Ок."},
			{"role": "user", "timestamp": ts.Add(16 * time.Second).Format(time.RFC3339), "content": "ок, шаг вперед!"},
			{"role": "assistant", "timestamp": ts.Add(17 * time.Second).Format(time.RFC3339), "content": "Ок."},
			{"role": "user", "timestamp": ts.Add(18 * time.Second).Format(time.RFC3339), "content": "keep going"},
			{"role": "assistant", "timestamp": ts.Add(19 * time.Second).Format(time.RFC3339), "content": "OK."},
			// Noise short messages that must never surface
			{"role": "user", "timestamp": ts.Add(20 * time.Second).Format(time.RFC3339), "content": "ок"},
			{"role": "assistant", "timestamp": ts.Add(21 * time.Second).Format(time.RFC3339), "content": "Ок."},
			{"role": "user", "timestamp": ts.Add(22 * time.Second).Format(time.RFC3339), "content": "да"},
			{"role": "assistant", "timestamp": ts.Add(23 * time.Second).Format(time.RFC3339), "content": "Ок."},
			{"role": "user", "timestamp": ts.Add(24 * time.Second).Format(time.RFC3339), "content": "привет"},
			{"role": "assistant", "timestamp": ts.Add(25 * time.Second).Format(time.RFC3339), "content": "Привет."},
			{"role": "user", "timestamp": ts.Add(26 * time.Second).Format(time.RFC3339), "content": "thanks"},
			{"role": "assistant", "timestamp": ts.Add(27 * time.Second).Format(time.RFC3339), "content": "Welcome."},
			{"role": "user", "timestamp": ts.Add(28 * time.Second).Format(time.RFC3339), "content": "."},
			{"role": "assistant", "timestamp": ts.Add(29 * time.Second).Format(time.RFC3339), "content": "Ready."},
		}
		writeJSONL(t, p, rows...)
		files = append(files, audit.ChatFileRef{App: "codex", Path: p})
	}

	// Wave 1 (empty lexicon): all 5 discovery streams should surface cleanly.
	rep1 := audit.RunAudit(audit.AuditOptions{Full: true, TopTerms: 50, Base: base, ChatFiles: files})
	if rep1.CoverageStats != nil {
		t.Fatalf("expected nil CoverageStats when lexicon is empty and Uncovered=false, got %+v", rep1.CoverageStats)
	}

	// Verify TopRecurringAcronyms
	acrMap := make(map[string]audit.RecurringTermRecord)
	for _, a := range rep1.TopRecurringAcronyms {
		acrMap[a.Term] = a
	}
	for _, want := range []string{"pr", "k8s", "b2b", "тз", "кп"} {
		rec, ok := acrMap[want]
		if !ok || rec.Sessions != 4 {
			t.Errorf("expected acronym %q in 4 sessions, got %+v", want, rep1.TopRecurringAcronyms)
		}
	}
	if acrMap["k8s"].PainSessions != 4 {
		t.Errorf("expected k8s pain_sessions=4 (hunted via grep), got %+v", acrMap["k8s"])
	}
	for _, bad := range []string{"не", "на", "the", "and", "123", "10s", "2x"} {
		if _, leaked := acrMap[bad]; leaked {
			t.Errorf("stop/noise token %q leaked into TopRecurringAcronyms", bad)
		}
	}

	// Verify TopShortUtterances
	uttMap := make(map[string]audit.RecurringPhraseRecord)
	for _, u := range rep1.TopShortUtterances {
		uttMap[u.Phrase] = u
	}
	for _, want := range []string{"и далее", "разверни", "по плану", "шаг вперед", "keep going"} {
		rec, ok := uttMap[want]
		if !ok || rec.Sessions != 4 {
			t.Errorf("expected short utterance %q in 4 sessions, got %+v", want, rep1.TopShortUtterances)
		}
	}
	for _, bad := range []string{"ок", "да", "привет", "thanks", "."} {
		if _, leaked := uttMap[bad]; leaked {
			t.Errorf("filler/keepalive %q leaked into TopShortUtterances", bad)
		}
	}

	// Verify non-pain recurring term "quasar" is present in TopRecurringTerms alongside hunted "zephyrus".
	termMap1 := make(map[string]audit.RecurringTermRecord)
	for _, tr := range rep1.TopRecurringTerms {
		termMap1[tr.Term] = tr
	}
	if tr, ok := termMap1["quasar"]; !ok || tr.Sessions != 4 || tr.PainSessions != 0 {
		t.Errorf("expected non-pain domain term 'quasar' (4 sessions, 0 pain), got %+v", rep1.TopRecurringTerms)
	}

	// Save a partial Wave-1 lexicon into base:
	// - Zephyrus (term)
	// - K8s (acronym)
	// - NightlyRun with alias "ночной прогон" (phrase)
	// - DeepDive with alias "разверни" and "по плану" (utterances)
	// - BillingLedger with alias "billing_ledger" AND Ref -> covers search target!
	// - InvoiceWorker with alias "invoice_worker" WITHOUT Ref -> MUST remain in recurring_search_targets!
	_, err := lexicon.Save([]lexicon.TermEntry{
		{Term: "Zephyrus", Meaning: "Internal build orchestrator", Aliases: []string{"зефирус"}},
		{Term: "K8s", Meaning: "Kubernetes cluster", Aliases: []string{"к8с"}},
		{Term: "NightlyRun", Meaning: "Nightly verification sweep", Aliases: []string{"ночной прогон"}, Kind: "phrase"},
		{Term: "DeepDive", Meaning: "Go deeper into technical details", Aliases: []string{"разверни", "по плану"}, Kind: "phrase"},
		{Term: "BillingLedger", Meaning: "Billing ledger service", Aliases: []string{"billing_ledger"}, Ref: "internal/billing/ledger.go", Kind: "ref"},
		{Term: "InvoiceWorker", Meaning: "Invoice background worker", Aliases: []string{"invoice_worker"}},
	}, base)
	if err != nil {
		t.Fatalf("save lexicon: %v", err)
	}

	// Wave 2 with Uncovered: true (loads default lexicon from opts.Base)
	rep2 := audit.RunAudit(audit.AuditOptions{Full: true, TopTerms: 50, Uncovered: true, Base: base, ChatFiles: files})
	if rep2.CoverageStats == nil {
		t.Fatalf("expected CoverageStats to be populated in --uncovered mode")
	}
	cs := rep2.CoverageStats
	if cs.LexiconEntries != 6 {
		t.Errorf("expected LexiconEntries=6, got %+v", cs)
	}
	if cs.TermsCovered < 1 || cs.TermsUncovered < 1 {
		t.Errorf("expected both covered and uncovered terms, got %+v", cs)
	}
	if cs.AcronymsCovered != 1 || cs.AcronymsUncovered != 4 {
		t.Errorf("expected AcronymsCovered=1 (k8s), AcronymsUncovered=4 (pr,b2b,тз,кп), got %+v", cs)
	}
	if cs.PhrasesCovered < 1 || cs.PhrasesUncovered < 1 {
		t.Errorf("expected covered+uncovered phrases, got %+v", cs)
	}
	if cs.UtterancesCovered != 2 || cs.UtterancesUncovered != 3 {
		t.Errorf("expected UtterancesCovered=2 (разверни, по плану), UtterancesUncovered=3 (и далее, шаг вперед, keep going), got %+v", cs)
	}
	if cs.TargetsWithRef != 1 || cs.TargetsNeedingRef != 4 {
		t.Errorf("expected TargetsWithRef=1 (billing_ledger), TargetsNeedingRef=4 (invoice_worker, queue_dispatcher, k8s, zephyrus), got %+v", cs)
	}

	// Verify filtered Wave 2 streams:
	for _, tr := range rep2.TopRecurringTerms {
		if tr.Term == "zephyrus" || tr.Term == "k8s" {
			t.Errorf("covered term %q must be filtered out by --uncovered", tr.Term)
		}
	}
	foundQuasar := false
	for _, tr := range rep2.TopRecurringTerms {
		if tr.Term == "quasar" {
			foundQuasar = true
		}
	}
	if !foundQuasar {
		t.Errorf("uncovered non-pain term 'quasar' must surface in Wave 2: %+v", rep2.TopRecurringTerms)
	}

	for _, a := range rep2.TopRecurringAcronyms {
		if a.Term == "k8s" {
			t.Errorf("covered acronym 'k8s' must be filtered out by --uncovered")
		}
	}
	if len(rep2.TopRecurringAcronyms) != 4 {
		t.Errorf("expected 4 uncovered acronyms, got %+v", rep2.TopRecurringAcronyms)
	}

	for _, ph := range rep2.TopRecurringPhrases {
		if ph.Phrase == "ночной прогон" {
			t.Errorf("covered phrase 'ночной прогон' must be filtered out by --uncovered")
		}
	}

	utt2 := make(map[string]bool)
	for _, u := range rep2.TopShortUtterances {
		utt2[u.Phrase] = true
	}
	if utt2["разверни"] || utt2["по плану"] {
		t.Errorf("covered utterances must be filtered out by --uncovered: %+v", rep2.TopShortUtterances)
	}
	for _, want := range []string{"и далее", "шаг вперед", "keep going"} {
		if !utt2[want] {
			t.Errorf("uncovered utterance %q missing in Wave 2: %+v", want, rep2.TopShortUtterances)
		}
	}

	tgt2 := make(map[string]audit.SearchTargetRecord)
	for _, st := range rep2.RecurringSearchTargets {
		tgt2[st.Target] = st
	}
	if _, ok := tgt2["billing_ledger"]; ok {
		t.Errorf("target 'billing_ledger' WITH Ref must be filtered out by --uncovered")
	}
	if st, ok := tgt2["invoice_worker"]; !ok || !st.NeedsRef {
		t.Errorf("target 'invoice_worker' WITHOUT Ref MUST be kept with NeedsRef=true, got %+v", st)
	}
	if st, ok := tgt2["queue_dispatcher"]; !ok || st.NeedsRef {
		t.Errorf("brand-new uncovered target 'queue_dispatcher' must have NeedsRef=false, got %+v", st)
	}

	// Verify Markdown includes new sections + [needs --ref] marker, and HTML stays 100% pure numeric (zero text leaks).
	md := audit.FormatAuditMarkdown(rep2, false)
	for _, want := range []string{"## Lexicon Coverage", "## Top Recurring Acronyms", "## Top Short Utterances", "и далее", "b2b", "`invoice_worker` [needs --ref]"} {
		if !strings.Contains(md, want) {
			t.Errorf("Markdown missing %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "`queue_dispatcher` [needs --ref]") {
		t.Errorf("brand-new target 'queue_dispatcher' must NOT be tagged [needs --ref] in Markdown:\n%s", md)
	}
	htmlOut := audit.FormatAuditHTML(rep2, false)
	for _, want := range []string{"Recurring acronyms", "Short utterances", "Lexicon terms covered"} {
		if !strings.Contains(htmlOut, want) {
			t.Errorf("HTML missing pure stat label %q", want)
		}
	}
	for _, forbidden := range []string{"quasar", "zephyrus", "b2b", "и далее", "шаг вперед", "keep going", "invoice_worker"} {
		if strings.Contains(htmlOut, forbidden) {
			t.Errorf("HTML leaked non-numeric token %q", forbidden)
		}
	}
}

func TestUncoveredFiltersPrepCoveredTwoGramsAndMarksNeedsRef(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "home")
	now := time.Now().UTC().Add(-time.Hour)
	var files []audit.ChatFileRef

	prompts := []string{
		"Первая проверка в зефирусе. Запусти контейнер in docker. Посмотри данные в квазаре. Нужен cold launch.",
		"Вторая задача в зефирусе. Собери образ in docker. Открой вкладку в квазаре. Повтори cold launch.",
		"Третий статус в зефирусе. Обнови конфиг in docker. Проверь метрики в квазаре. Сделай cold launch.",
		"Четвертый шаг в зефирусе. Перезапусти процесс in docker. Сверь логи в квазаре. Финальный cold launch.",
	}
	for i, ptxt := range prompts {
		p := filepath.Join(dir, fmt.Sprintf("prep-%d.jsonl", i))
		ts := now.Add(time.Duration(i) * time.Minute)
		writeJSONL(t, p,
			map[string]any{
				"role":      "user",
				"timestamp": ts.Format(time.RFC3339),
				"content":   ptxt,
			},
			map[string]any{
				"role":      "assistant",
				"timestamp": ts.Add(2 * time.Second).Format(time.RFC3339),
				"content": []any{
					map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "zephyrus"}},
					map[string]any{"type": "tool_use", "name": "grep", "input": map[string]any{"pattern": "quasar_engine"}},
				},
			},
		)
		files = append(files, audit.ChatFileRef{App: "codex", Path: p})
	}

	_, err := lexicon.Save([]lexicon.TermEntry{
		{Term: "Zephyrus", Meaning: "Internal build orchestrator", Aliases: []string{"зефирус"}},
		{Term: "Docker", Meaning: "Container runtime", Aliases: []string{"докер"}},
	}, base)
	if err != nil {
		t.Fatalf("save lexicon: %v", err)
	}

	// Non-uncovered run with loaded lexicon still populates NeedsRef on existing entries lacking --ref
	// and keeps all recurring 2-grams before --uncovered filtering.
	repAll := audit.RunAudit(audit.AuditOptions{Full: true, TopTerms: 50, Base: base, ChatFiles: files})
	allTargets := make(map[string]audit.SearchTargetRecord)
	for _, st := range repAll.RecurringSearchTargets {
		allTargets[st.Target] = st
	}
	if !allTargets["zephyrus"].NeedsRef {
		t.Errorf("expected NeedsRef=true on 'zephyrus' when lexicon loaded, got %+v", allTargets["zephyrus"])
	}
	if allTargets["quasar_engine"].NeedsRef {
		t.Errorf("expected NeedsRef=false on uncovered 'quasar_engine', got %+v", allTargets["quasar_engine"])
	}
	allPhr := make(map[string]bool)
	for _, ph := range repAll.TopRecurringPhrases {
		allPhr[ph.Phrase] = true
	}
	for _, present := range []string{"в зефирусе", "in docker", "в квазаре", "cold launch"} {
		if !allPhr[present] {
			t.Errorf("expected 2-gram %q in non-uncovered report, got %+v", present, repAll.TopRecurringPhrases)
		}
	}

	// Uncovered run filters out "в зефирусе" and "in docker" (prep + already-covered term),
	// while keeping "в квазаре" (prep + uncovered term) and "cold launch".
	repUnc := audit.RunAudit(audit.AuditOptions{Full: true, TopTerms: 50, Uncovered: true, Base: base, ChatFiles: files})
	phrSet := make(map[string]bool)
	for _, ph := range repUnc.TopRecurringPhrases {
		phrSet[ph.Phrase] = true
	}
	for _, filtered := range []string{"в зефирусе", "in docker"} {
		if phrSet[filtered] {
			t.Errorf("preposition + already-covered-term %q must be filtered out by --uncovered, got %+v", filtered, repUnc.TopRecurringPhrases)
		}
	}
	for _, kept := range []string{"в квазаре", "cold launch"} {
		if !phrSet[kept] {
			t.Errorf("uncovered phrase %q should remain in --uncovered, got %+v", kept, repUnc.TopRecurringPhrases)
		}
	}
	// JSON serialization omits needs_ref when false and includes needs_ref:true when true.
	rawJSON, err := json.Marshal(repUnc.RecurringSearchTargets)
	if err != nil {
		t.Fatalf("marshal targets: %v", err)
	}
	if !strings.Contains(string(rawJSON), `"needs_ref":true`) {
		t.Errorf("expected needs_ref:true in JSON for zephyrus, got %s", string(rawJSON))
	}
}

func TestShortUtteranceSamplePoolFilteringRankingUncoveredAndRedact(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "englessias_home")
	now := time.Now().UTC().Add(-time.Hour)

	if _, err := lexicon.Save([]lexicon.TermEntry{
		{Term: "сделай короче", Meaning: "compress response", Kind: "phrase"},
	}, base); err != nil {
		t.Fatalf("save lexicon: %v", err)
	}

	makeSess := func(name string, offset int, msgs ...string) audit.ChatFileRef {
		p := filepath.Join(dir, name+".jsonl")
		var rows []map[string]any
		for idx, m := range msgs {
			ts := now.Add(time.Duration(offset*60+idx*5) * time.Second).Format(time.RFC3339)
			rows = append(rows,
				map[string]any{"role": "user", "timestamp": ts, "content": m},
				map[string]any{"role": "assistant", "timestamp": ts, "content": "Done."},
			)
		}
		writeJSONL(t, p, rows...)
		return audit.ChatFileRef{App: "cli", Path: p}
	}

	files := []audit.ChatFileRef{
		makeSess("s1", 1,
			"Сделай короче!",
			"Проверь логи сборки",
			"обнови схему таблиц",
			"пересобери",
			"ок",
			"спасибо большое",
			"use sk-1234567890abcdef123456",
			"mail user@example.com",
			"call +1 555 123-4567",
			"open /etc/hosts",
			"check https://example.com/status",
			"run `make test`",
			"keepalive ping",
			"fix main.go",
			"Правила: 1. Следуй инструкции",
			"эта фраза содержит ровно девять обычных русских слов подряд",
		),
		makeSess("s2", 2,
			"сделай короче",
			"проверь логи сборки.",
			"run local build",
			"собери короткий отчет по всем тестам модуля",
			"thanks",
			"thank you",
			"```go\nfmt.Println(1)\n```\nfix this",
		),
	}

	// Default (SampleUtterances == 0) leaves ShortUtteranceSample empty/omitted.
	repOff := audit.RunAudit(audit.AuditOptions{Full: true, Base: base, ChatFiles: files})
	if len(repOff.ShortUtteranceSample) != 0 {
		t.Fatalf("expected empty ShortUtteranceSample when off, got %+v", repOff.ShortUtteranceSample)
	}

	// Enabled: collects frequency 1 and 2 clean directives, skips secrets/paths/URLs/code/acks/templates/>8 words.
	rep := audit.RunAudit(audit.AuditOptions{Full: true, SampleUtterances: 50, Base: base, ChatFiles: files})
	if len(rep.ShortUtteranceSample) == 0 {
		t.Fatalf("expected non-empty ShortUtteranceSample")
	}

	gotOrder := make([]string, 0, len(rep.ShortUtteranceSample))
	gotSessions := make(map[string]int, len(rep.ShortUtteranceSample))
	for _, r := range rep.ShortUtteranceSample {
		gotOrder = append(gotOrder, r.Phrase)
		gotSessions[r.Phrase] = r.Sessions
		if len(r.Examples) > 0 {
			t.Errorf("expected no raw Examples on ShortUtteranceSample entry %q, got %+v", r.Phrase, r.Examples)
		}
	}

	wantOrder := []string{
		"сделай короче",                            // 2 sess, 2 words
		"проверь логи сборки",                      // 2 sess, 3 words
		"обнови схему таблиц",                      // 1 sess, tier 0 (2-6 words), 3 words (or "run local build" -> ASCII 'r' < Cyrillic 'о')
		"run local build",                          // wait: let's check exact alphabetical order below
		"собери короткий отчет по всем тестам модуля", // 1 sess, tier 1 (7 words)
		"пересобери",                               // 1 sess, tier 2 (1 word)
	}
	// Fix expected alphabetical order for equal (1 sess, 3 words): ASCII 'r' < Cyrillic 'о'.
	wantOrder[2], wantOrder[3] = "run local build", "обнови схему таблиц"

	if len(gotOrder) != len(wantOrder) {
		t.Fatalf("unexpected ShortUtteranceSample (%d vs %d): %+v", len(gotOrder), len(wantOrder), rep.ShortUtteranceSample)
	}
	for i, w := range wantOrder {
		if gotOrder[i] != w {
			t.Fatalf("sample[%d] = %q, want %q (full: %+v)", i, gotOrder[i], w, rep.ShortUtteranceSample)
		}
	}
	if gotSessions["сделай короче"] != 2 || gotSessions["проверь логи сборки"] != 2 || gotSessions["run local build"] != 1 {
		t.Fatalf("unexpected session counts: %+v", gotSessions)
	}

	// Uncovered filters out phrases already covered by the lexicon ("сделай короче").
	repUnc := audit.RunAudit(audit.AuditOptions{Full: true, SampleUtterances: 50, Uncovered: true, Base: base, ChatFiles: files})
	for _, r := range repUnc.ShortUtteranceSample {
		if r.Phrase == "сделай короче" {
			t.Fatalf("covered utterance %q must be filtered out when Uncovered=true", r.Phrase)
		}
	}
	if len(repUnc.ShortUtteranceSample) != len(wantOrder)-1 {
		t.Fatalf("expected %d uncovered sample utterances, got %+v", len(wantOrder)-1, repUnc.ShortUtteranceSample)
	}

	// Redact suppresses ShortUtteranceSample completely.
	repRed := audit.RunAudit(audit.AuditOptions{Full: true, SampleUtterances: 50, Redact: true, Base: base, ChatFiles: files})
	if len(repRed.ShortUtteranceSample) != 0 {
		t.Fatalf("Redact=true must omit ShortUtteranceSample, got %+v", repRed.ShortUtteranceSample)
	}

	// Cap enforcement: SampleUtterances > 600 is capped at 600.
	var capFiles []audit.ChatFileRef
	for sIdx := 0; sIdx < 5; sIdx++ {
		var msgs []string
		for j := 0; j < 150; j++ {
			msgs = append(msgs, fmt.Sprintf("check module %s", numToAlpha(sIdx*150+j)))
		}
		capFiles = append(capFiles, makeSess(fmt.Sprintf("many_%d", sIdx), 10+sIdx, msgs...))
	}
	repCap := audit.RunAudit(audit.AuditOptions{Full: true, SampleUtterances: 999, Base: base, ChatFiles: capFiles})
	if len(repCap.ShortUtteranceSample) != 600 {
		t.Fatalf("expected ShortUtteranceSample cap at 600, got %d", len(repCap.ShortUtteranceSample))
	}
}

func TestControlLanguageCuesDiscovery(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base")
	now := time.Now().UTC()

	// Seed a small lexicon covering one English cue and one Russian cue for --uncovered tests.
	if _, err := lexicon.RememberWithOptions("StepByStep", "Explain step by step", lexicon.RememberOptions{
		Kind:    "phrase",
		Aliases: []string{"step by step"},
	}, base); err != nil {
		t.Fatal(err)
	}
	if _, err := lexicon.RememberWithOptions("NoTouchMode", "Hold edits until confirmed", lexicon.RememberOptions{
		Kind:    "phrase",
		Aliases: []string{"без спешки"},
	}, base); err != nil {
		t.Fatal(err)
	}

	makeSess := func(name string, minsAgo int, userMsgs ...string) audit.ChatFileRef {
		t.Helper()
		p := filepath.Join(dir, name+".jsonl")
		var lines []string
		ts := now.Add(-time.Duration(minsAgo) * time.Minute)
		for i, msg := range userMsgs {
			b, err := json.Marshal(msg)
			if err != nil {
				t.Fatal(err)
			}
			lines = append(lines, `{"role":"user","timestamp":"`+ts.Add(time.Duration(i*2)*time.Second).Format(time.RFC3339)+`","content":`+string(b)+`}`)
			lines = append(lines, `{"role":"assistant","timestamp":"`+ts.Add(time.Duration(i*2+1)*time.Second).Format(time.RFC3339)+`","content":"ok"}`)
		}
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return audit.ChatFileRef{App: "testsrc", Path: p}
	}

	// Repeated template prompt (>=180 runes across 4 sessions) must be suppressed from control cues.
	repeatedTemplate := "Rules: 1. Always keep patches small and isolated. Never alter unrelated modules. Explain your approach cleanly before running checks. Do not skip verification steps or ignore warnings in build output."

	files := []audit.ChatFileRef{
		makeSess("s1", 60,
			"Сделай без спешки, не ломай сборку",
			"Подожди!",
			"Don't touch staging config, explain step by step",
			"Rethink.",
			"Show minimal diff",
			"По умолчанию в этом файле все ок",
			"Check https://example.invalid/docs and /tmp/demo_file.go",
			"```go\nfunc never_extract_code() {}\n```",
			"token sk-1234567890abcdefghijklmnop don't leak",
			repeatedTemplate,
		),
		makeSess("s2", 50,
			"Работай без спешки, пожалуйста",
			"Не ломай сборку в этом месте",
			"Подожди, пожалуйста",
			"Don't touch production settings",
			"Explain step by step",
			"Rethink this",
			"Show minimal diff",
			"In general i think it is fine",
			repeatedTemplate,
		),
		makeSess("s3", 40,
			"Подожди",
			"Rethink!",
			"Show minimal diff",
			"В итоге в принципе все нормально",
			"by the way i don't know",
			repeatedTemplate,
		),
		makeSess("s4", 30,
			"без спешки",
			"собери в тишине",
			repeatedTemplate,
		),
		makeSess("s5", 20,
			"сделай в тишине",
		),
	}

	// Default (ControlCues=false) must leave ControlLanguageCues empty.
	repOff := audit.RunAudit(audit.AuditOptions{Full: true, Base: base, ChatFiles: files})
	if len(repOff.ControlLanguageCues) != 0 {
		t.Fatalf("expected empty ControlLanguageCues when ControlCues=false, got %+v", repOff.ControlLanguageCues)
	}

	// Enabled (ControlCues=true) extracts both Shape A (RU+EN boundary/mode/standalone clauses) and Shape B (RU+EN 1-word cues).
	rep := audit.RunAudit(audit.AuditOptions{Full: true, ControlCues: true, Base: base, ChatFiles: files})
	gotSess := make(map[string]int, len(rep.ControlLanguageCues))
	for _, r := range rep.ControlLanguageCues {
		gotSess[r.Phrase] = r.Sessions
	}
	for want, minSess := range map[string]int{
		"без спешки":        3, // Shape A RU boundary lead (>=2 sess)
		"не ломай сборку":   2, // Shape A RU negation lead (>=2 sess)
		"в тишине":          2, // Shape A RU mode prep (>=2 sess)
		"don't touch":       2, // Shape A EN contraction lead (>=2 sess)
		"step by step":      2, // Shape A EN mode phrase (>=2 sess)
		"show minimal diff": 3, // Shape A standalone 3-word clause (>=3 sess)
		"подожди":           3, // Shape B RU 1-word directive (>=3 sess)
		"rethink":           3, // Shape B EN 1-word directive (>=3 sess)
	} {
		if gotSess[want] < minSess {
			t.Errorf("missing or low-count control cue %q: got %d, want >= %d (all=%+v)", want, gotSess[want], minSess, rep.ControlLanguageCues)
		}
	}

	// Reject fillers, code identifiers, URLs/paths, secrets, and repeated templates.
	for _, forbidden := range []string{
		"по умолчанию", "в итоге", "в принципе", "в этом", "в файле", "все ок",
		"in general", "by the way", "i think", "i don't know",
		"never_extract_code", "sk-1234567890abcdefghijklmnop", "do not skip",
	} {
		if _, found := gotSess[forbidden]; found {
			t.Errorf("control_language_cues must reject %q, got %+v", forbidden, rep.ControlLanguageCues)
		}
	}

	// CoverageStats tracks covered vs uncovered control cues.
	if rep.CoverageStats == nil {
		t.Fatal("expected non-nil CoverageStats")
	}
	if rep.CoverageStats.ControlCuesCovered < 2 || rep.CoverageStats.ControlCuesUncovered < 4 {
		t.Fatalf("unexpected ControlCues coverage stats: %+v", rep.CoverageStats)
	}

	// Uncovered=true filters out cues covered in lexicon ("step by step", "без спешки").
	repUnc := audit.RunAudit(audit.AuditOptions{Full: true, ControlCues: true, Uncovered: true, Base: base, ChatFiles: files})
	for _, r := range repUnc.ControlLanguageCues {
		if r.Phrase == "step by step" || r.Phrase == "без спешки" {
			t.Fatalf("covered control cue %q must be filtered when Uncovered=true", r.Phrase)
		}
	}

	// Redact=true must suppress ControlLanguageCues completely.
	repRed := audit.RunAudit(audit.AuditOptions{Full: true, ControlCues: true, Redact: true, Base: base, ChatFiles: files})
	if len(repRed.ControlLanguageCues) != 0 {
		t.Fatalf("Redact=true must omit ControlLanguageCues, got %+v", repRed.ControlLanguageCues)
	}

	// Cap enforcement: default 80 when TopTerms==0, max 150 when TopTerms>150.
	var capFiles []audit.ChatFileRef
	var msgs []string
	for j := 0; j < 180; j++ {
		msgs = append(msgs, "without "+numToAlpha(j))
	}
	for sIdx := 0; sIdx < 2; sIdx++ {
		capFiles = append(capFiles, makeSess(fmt.Sprintf("ccap_%d", sIdx), 5+sIdx, msgs...))
	}
	repDefCap := audit.RunAudit(audit.AuditOptions{Full: true, ControlCues: true, Base: base, ChatFiles: capFiles})
	if len(repDefCap.ControlLanguageCues) != 80 {
		t.Fatalf("expected default ControlLanguageCues cap 80 when TopTerms=0, got %d", len(repDefCap.ControlLanguageCues))
	}
	repMaxCap := audit.RunAudit(audit.AuditOptions{Full: true, ControlCues: true, TopTerms: 250, Base: base, ChatFiles: capFiles})
	if len(repMaxCap.ControlLanguageCues) != 150 {
		t.Fatalf("expected max ControlLanguageCues cap 150 when TopTerms=250, got %d", len(repMaxCap.ControlLanguageCues))
	}
}

func TestControlCuesBoilerplateLineSuppression(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base")
	now := time.Now().UTC()

	makeSess := func(name string, minsAgo int, userMsgs ...string) audit.ChatFileRef {
		t.Helper()
		p := filepath.Join(dir, name+".jsonl")
		var lines []string
		ts := now.Add(-time.Duration(minsAgo) * time.Minute)
		for i, msg := range userMsgs {
			b, err := json.Marshal(msg)
			if err != nil {
				t.Fatal(err)
			}
			lines = append(lines, `{"role":"user","timestamp":"`+ts.Add(time.Duration(i*2)*time.Second).Format(time.RFC3339)+`","content":`+string(b)+`}`)
			lines = append(lines, `{"role":"assistant","timestamp":"`+ts.Add(time.Duration(i*2+1)*time.Second).Format(time.RFC3339)+`","content":"ok"}`)
		}
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return audit.ChatFileRef{App: "testsrc", Path: p}
	}

	// Each of 5 sessions has a DIFFERENT opening header (>80 runes unique prefix so whole-prompt templatePromptKey
	// will NOT match), followed by verbatim pasted boilerplate lines (>=24 runes) inside long turns (>=120 runes),
	// plus genuine organic short-turn cues that MUST survive.
	topics := []string{
		"Разбери архитектуру кеширования маршрутизатора для сервиса альфа версии один",
		"Проверь миграцию схемы индексации каталога для сервиса бета версии два",
		"Собери сравнительную таблицу метрик задержки для сервиса гамма версии три",
		"Оцени стабильность фонового планировщика очередей для сервиса дельта версии четыре",
		"Подготовь ревью контрактов сериализации событий для сервиса эпсилон версии пять",
	}
	boilerplateBlock := "\nСоблюдай строго, чтобы уложиться в короткий бюджет времени.\nРаботай локально, не создавай файлов и не читай их целиком.\nОтветь только блоком итогов, без повторов пересказа."

	var files []audit.ChatFileRef
	for i, topic := range topics {
		longTurn := topic + boilerplateBlock
		files = append(files, makeSess(
			fmt.Sprintf("bp_%d", i),
			50-i*5,
			longTurn,
			"подожди, без спешки, не ломай сборку",
		))
	}

	rep := audit.RunAudit(audit.AuditOptions{Full: true, ControlCues: true, Base: base, ChatFiles: files})
	cues := make(map[string]int, len(rep.ControlLanguageCues))
	for _, r := range rep.ControlLanguageCues {
		cues[r.Phrase] = r.Sessions
	}
	phrases := make(map[string]int, len(rep.TopRecurringPhrases))
	for _, r := range rep.TopRecurringPhrases {
		phrases[r.Phrase] = r.Sessions
	}

	// Pasted boilerplate lines across >=4 sessions must be suppressed from BOTH control_language_cues and top_recurring_phrases.
	for _, forbiddenCue := range []string{
		"чтобы уложиться",
		"не создавай файлов",
		"не создавай",
		"не читай их",
		"не читай",
		"только блоком",
		"без повторов пересказа",
	} {
		if _, found := cues[forbiddenCue]; found {
			t.Errorf("boilerplate cue %q leaked into control_language_cues: %+v", forbiddenCue, rep.ControlLanguageCues)
		}
	}
	for _, forbiddenPhrase := range []string{
		"короткий бюджет",
		"бюджет времени",
		"работай локально",
		"повторов пересказа",
	} {
		if _, found := phrases[forbiddenPhrase]; found {
			t.Errorf("boilerplate phrase %q leaked into top_recurring_phrases: %+v", forbiddenPhrase, rep.TopRecurringPhrases)
		}
	}

	// Genuine organic short-turn cues from the same sessions MUST remain intact.
	for _, wantCue := range []string{"подожди", "без спешки", "не ломай сборку"} {
		if cues[wantCue] < 5 {
			t.Errorf("organic control cue %q lost or undercounted: got %d, want 5 (all=%+v)", wantCue, cues[wantCue], rep.ControlLanguageCues)
		}
	}
}

func numToAlpha(n int) string {
	var b [4]byte
	for i := 3; i >= 0; i-- {
		b[i] = byte('a' + (n % 26))
		n /= 26
	}
	return string(b[:])
}
