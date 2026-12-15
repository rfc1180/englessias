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
