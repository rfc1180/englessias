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

	"github.com/rfc1180/englessias/internal/audit"
	"github.com/rfc1180/englessias/internal/lexicon"
)

func TestDoctorCheckRefsOfflineHygiene(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "englessias_home")
	refDir := filepath.Join(dir, "refs")
	if err := os.MkdirAll(filepath.Join(refDir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	validFile := filepath.Join(refDir, "guide.md")
	if err := os.WriteFile(validFile, []byte("# Guide\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	goodLink := filepath.Join(refDir, "guide-link.md")
	danglingLink := filepath.Join(refDir, "dangling-link.md")
	hasSymlinks := runtime.GOOS != "windows"
	if hasSymlinks {
		if err := os.Symlink(validFile, goodLink); err != nil {
			t.Fatalf("create valid symlink: %v", err)
		}
		if err := os.Symlink(filepath.Join(refDir, "does-not-exist-target.md"), danglingLink); err != nil {
			t.Fatalf("create dangling symlink: %v", err)
		}
	}
	t.Setenv("TEST_ENG_REF_ROOT", refDir)

	entries := []lexicon.TermEntry{
		{Term: "alpha_doc", Meaning: "local guide file", Ref: validFile},
		{Term: "beta_dir", Meaning: "local docs dir", Ref: filepath.Join(refDir, "docs")},
		{Term: "env_doc", Meaning: "env expanded ref", Ref: "$TEST_ENG_REF_ROOT/guide.md"},
		{Term: "missing_doc", Meaning: "missing file", Ref: filepath.Join(refDir, "missing.md")},
		{Term: "remote_https", Meaning: "remote https docs", Ref: "https://example.invalid/spec"},
		{Term: "remote_http", Meaning: "remote http docs", Ref: "http://example.invalid/spec"},
		{Term: "remote_git", Meaning: "remote git repo", Ref: "git@example.invalid:org/repo.git"},
		{Term: "remote_ssh", Meaning: "remote ssh repo", Ref: "ssh://git@example.invalid/org/repo.git"},
		{Term: "no_ref_term", Meaning: "entry without ref"},
	}
	if hasSymlinks {
		entries = append(entries,
			lexicon.TermEntry{Term: "valid_symlink_doc", Meaning: "valid symlink", Ref: goodLink},
			lexicon.TermEntry{Term: "dangling_symlink_doc", Meaning: "broken symlink", Ref: danglingLink},
		)
	}
	if _, err := lexicon.Save(entries, home); err != nil {
		t.Fatalf("save lexicon: %v", err)
	}

	// Without CheckRefs, RefCheck is nil and omitted from JSON.
	repPlain := audit.RunDoctor(home)
	if repPlain.RefCheck != nil {
		t.Fatalf("expected nil RefCheck when CheckRefs=false, got %+v", repPlain.RefCheck)
	}
	rawPlain, err := json.Marshal(repPlain)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawPlain), `"ref_check"`) {
		t.Fatalf("expected ref_check omitted when CheckRefs=false: %s", string(rawPlain))
	}

	// With CheckRefs=true, offline local verification + remote skip.
	rep := audit.RunDoctorWithOptions(audit.DoctorOptions{Base: home, CheckRefs: true})
	if rep.RefCheck == nil {
		t.Fatalf("expected non-nil RefCheck")
	}
	wantValid, wantBroken, wantChecked := 3, 1, 8
	if hasSymlinks {
		wantValid, wantBroken, wantChecked = 4, 2, 10
	}
	rc := rep.RefCheck
	if rc.Checked != wantChecked || rc.LocalValid != wantValid || rc.RemoteSkipped != 4 || rc.BrokenCount != wantBroken {
		t.Fatalf("unexpected RefCheck counts: got %+v, want checked=%d valid=%d remote=4 broken=%d",
			rc, wantChecked, wantValid, wantBroken)
	}
	reasons := make(map[string]string, len(rc.Broken))
	for _, b := range rc.Broken {
		reasons[b.Term] = b.Reason
	}
	if reasons["missing_doc"] != "not_found" {
		t.Fatalf("expected missing_doc -> not_found, got %+v", rc.Broken)
	}
	if hasSymlinks && reasons["dangling_symlink_doc"] != "dangling_symlink" {
		t.Fatalf("expected dangling_symlink_doc -> dangling_symlink, got %+v", rc.Broken)
	}

	rawJSON, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"ref_check"`, `"checked"`, `"local_valid"`, `"remote_skipped"`, `"broken_count"`, `"broken"`, `"not_found"`} {
		if !strings.Contains(string(rawJSON), key) {
			t.Fatalf("doctor JSON missing %s: %s", key, string(rawJSON))
		}
	}

	// Explicit LexiconPath override works against an otherwise empty data dir.
	emptyHome := filepath.Join(dir, "empty_home")
	repOverride := audit.RunDoctorWithOptions(audit.DoctorOptions{
		Base:        emptyHome,
		CheckRefs:   true,
		LexiconPath: lexicon.Path(home),
	})
	if repOverride.RefCheck == nil || repOverride.RefCheck.BrokenCount != wantBroken || repOverride.RefCheck.LocalValid != wantValid {
		t.Fatalf("LexiconPath override failed: %+v", repOverride.RefCheck)
	}
}

func TestImpactNoisyAndStaleTermsHygiene(t *testing.T) {
	nowStr := time.Now().UTC().Format("2006-01-02T15:04:05Z")

	// Case 1: < 20 hook invocations -> NoisyTerms works, StaleTerms MUST stay empty.
	smallHome := filepath.Join(t.TempDir(), "small_home")
	if _, err := lexicon.Save([]lexicon.TermEntry{
		{Term: "alpha_term", Meaning: "internal service"},
		{Term: "unused_term", Meaning: "rare service"},
	}, smallHome); err != nil {
		t.Fatal(err)
	}
	var smallRows []string
	for i := 0; i < 6; i++ {
		smallRows = append(smallRows, fmt.Sprintf(`{"ts":"%s","stage":"stage1_hit","ms":0.4,"hints_n":1,"hint_tokens":18,"match_types":["exact"],"terms":["alpha_term"]}`, nowStr))
	}
	for i := 0; i < 4; i++ {
		smallRows = append(smallRows, fmt.Sprintf(`{"ts":"%s","stage":"noop","ms":0.2,"hints_n":0}`, nowStr))
	}
	if err := os.WriteFile(filepath.Join(smallHome, "metrics.jsonl"), []byte(strings.Join(smallRows, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	repSmall := audit.ComputeImpact(audit.ImpactOptions{Days: 7, Base: smallHome})
	if repSmall.Observed.HookInvocations != 10 {
		t.Fatalf("expected 10 hook invocations, got %d", repSmall.Observed.HookInvocations)
	}
	if len(repSmall.NoisyTerms) != 1 || repSmall.NoisyTerms[0].Term != "alpha_term" || repSmall.NoisyTerms[0].Hits != 6 || repSmall.NoisyTerms[0].SharePct != 60.0 || repSmall.NoisyTerms[0].Guarded {
		t.Fatalf("unexpected NoisyTerms for small window: %+v", repSmall.NoisyTerms)
	}
	if repSmall.StaleTermsCount != 0 || len(repSmall.StaleTermsSample) != 0 {
		t.Fatalf("expected no stale terms when invocations < 20, got count=%d sample=%+v", repSmall.StaleTermsCount, repSmall.StaleTermsSample)
	}

	// Case 2: >= 20 hook invocations -> NoisyTerms (both high share and unguarded short/homonym) + StaleTerms capped at 25.
	bigHome := filepath.Join(t.TempDir(), "big_home")
	lexEntries := []lexicon.TermEntry{
		{Term: "box", Meaning: "short unguarded entry"},
		{Term: "hub", Meaning: "short guarded entry", When: []string{"deploy"}},
		{Term: "deploy_tool", Meaning: "high share guarded entry", NotWhen: []string{"test"}},
		{Term: "window", Meaning: "common English homonym unguarded"},
		{Term: "hyperwidget", Meaning: "long distinct unguarded entry"},
	}
	for i := 1; i <= 30; i++ {
		lexEntries = append(lexEntries, lexicon.TermEntry{
			Term:    fmt.Sprintf("stale_term_%02d", i),
			Meaning: "unused entry",
		})
	}
	if _, err := lexicon.Save(lexEntries, bigHome); err != nil {
		t.Fatal(err)
	}

	var rows []string
	addHits := func(term string, n int) {
		for i := 0; i < n; i++ {
			rows = append(rows, fmt.Sprintf(`{"ts":"%s","stage":"stage1_hit","ms":0.5,"hints_n":1,"hint_tokens":20,"match_types":["exact"],"terms":["%s"]}`, nowStr, term))
		}
	}
	addHits("deploy_tool", 25) // 25% share -> high_trigger_share (guarded=true)
	addHits("box", 12)         // 12% share, >=10 on unguarded <=4 rune term -> unguarded_short_or_homonym
	addHits("hub", 12)         // 12% share, guarded -> NOT noisy
	addHits("window", 11)      // 11% share, >=10 on unguarded common word -> unguarded_short_or_homonym
	addHits("hyperwidget", 12) // 12% share, long non-common -> NOT noisy
	for len(rows) < 100 {
		rows = append(rows, fmt.Sprintf(`{"ts":"%s","stage":"noop","ms":0.2,"hints_n":0}`, nowStr))
	}
	if err := os.WriteFile(filepath.Join(bigHome, "metrics.jsonl"), []byte(strings.Join(rows, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	rep := audit.ComputeImpact(audit.ImpactOptions{Days: 7, Base: bigHome})
	if rep.Observed.HookInvocations != 100 {
		t.Fatalf("expected 100 hook invocations, got %d", rep.Observed.HookInvocations)
	}

	noisyByTerm := make(map[string]audit.TermHygieneRecord, len(rep.NoisyTerms))
	for _, nt := range rep.NoisyTerms {
		noisyByTerm[nt.Term] = nt
	}
	if len(noisyByTerm) != 3 {
		t.Fatalf("expected 3 noisy terms (deploy_tool, box, window), got %+v", rep.NoisyTerms)
	}
	if nt := noisyByTerm["deploy_tool"]; nt.Hits != 25 || nt.SharePct != 25.0 || !nt.Guarded || nt.Reason != "high_trigger_share" {
		t.Fatalf("unexpected deploy_tool hygiene record: %+v", nt)
	}
	if nt := noisyByTerm["box"]; nt.Hits != 12 || nt.Guarded || nt.Reason != "unguarded_short_or_homonym" {
		t.Fatalf("unexpected box hygiene record: %+v", nt)
	}
	if nt := noisyByTerm["window"]; nt.Hits != 11 || nt.Guarded || nt.Reason != "unguarded_short_or_homonym" {
		t.Fatalf("unexpected window hygiene record: %+v", nt)
	}
	if _, bad := noisyByTerm["hub"]; bad {
		t.Fatalf("guarded short term hub must not be flagged at 12%% share")
	}
	if _, bad := noisyByTerm["hyperwidget"]; bad {
		t.Fatalf("long non-common term hyperwidget must not be flagged at 12%% share")
	}

	if rep.StaleTermsCount != 30 {
		t.Fatalf("expected StaleTermsCount=30, got %d", rep.StaleTermsCount)
	}
	if len(rep.StaleTermsSample) != 25 {
		t.Fatalf("expected StaleTermsSample capped at 25, got %d", len(rep.StaleTermsSample))
	}
	if rep.StaleTermsSample[0] != "stale_term_01" || rep.StaleTermsSample[24] != "stale_term_25" {
		t.Fatalf("unexpected StaleTermsSample sort/cap: first=%q last=%q", rep.StaleTermsSample[0], rep.StaleTermsSample[24])
	}

	// Markdown includes Lexicon Hygiene section.
	md := audit.FormatImpactMarkdown(rep)
	for _, want := range []string{"## Lexicon Hygiene", "`deploy_tool`", "`box`", "Stale lexicon entries", "30"} {
		if !strings.Contains(md, want) {
			t.Fatalf("FormatImpactMarkdown missing %q:\n%s", want, md)
		}
	}

	// HTML includes pure numeric counts ONLY — zero term names!
	htmlOut := audit.FormatImpactHTML(rep)
	for _, want := range []string{"Noisy terms flagged", "Stale terms (0 hits)", ">3<", ">30<"} {
		if !strings.Contains(htmlOut, want) {
			t.Fatalf("FormatImpactHTML missing numeric count %q", want)
		}
	}
	for _, forbidden := range []string{"deploy_tool", "hyperwidget", "stale_term_01", "stale_term_25"} {
		if strings.Contains(htmlOut, forbidden) {
			t.Fatalf("FormatImpactHTML leaked personal/lexicon term %q", forbidden)
		}
	}
}

func TestDoctorCheckGuardsAllThreeKinds(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "englessias_home")

	entries := []lexicon.TermEntry{
		// 1. self_word_in_when: single-word verbatim match + token inside short multi-word alias
		{Term: "HoldEdit", Meaning: "Keep file untouched", Aliases: []string{"не меняй"}, When: []string{"меняй", "файл"}},
		{Term: "QuantumTool", Meaning: "Synthetic compute tool", Aliases: []string{"квант"}, When: []string{"квант", "задача"}},
		// 2. same_stem_in_not_when: RU soft-sign / case stem collisions + EN plural stem collision
		{Term: "PylService", Meaning: "Synthetic RU tool", Aliases: []string{"пыл"}, NotWhen: []string{"пыль"}},
		{Term: "KotsRunner", Meaning: "Synthetic RU runner", Aliases: []string{"котс"}, NotWhen: []string{"кота"}},
		{Term: "NodeRunner", Meaning: "Synthetic EN runner", Aliases: []string{"nodes"}, NotWhen: []string{"node"}},
		// 3. unguarded_short_alias: <= 3 runes with both When and NotWhen empty
		{Term: "ShortCode", Meaning: "Pull request or DB shorthand", Aliases: []string{"пр", "db", "longalias"}},
		// Clean entries that must produce ZERO issues:
		// - "док" vs "документ" do NOT share a stem in matcher.go
		// - "докер контейнер" is a compound "shorter_alias + guard_word" (intentional pre-disambiguated form)
		// - "pg" is <= 3 runes but has When guard
		// - "docker" in When is the canonical Term (not an alias)
		{Term: "Docker", Meaning: "Container runtime", Aliases: []string{"докер", "док", "докер контейнер"}, When: []string{"контейнер", "docker"}, NotWhen: []string{"документ", "документация"}},
		{Term: "Postgres", Meaning: "SQL database", Aliases: []string{"pg", "пг"}, When: []string{"sql", "таблица"}},
	}
	if _, err := lexicon.Save(entries, home); err != nil {
		t.Fatalf("save lexicon: %v", err)
	}

	// Without CheckGuards, GuardCheck is nil and omitted from JSON.
	repPlain := audit.RunDoctor(home)
	if repPlain.GuardCheck != nil {
		t.Fatalf("expected nil GuardCheck when CheckGuards=false, got %+v", repPlain.GuardCheck)
	}
	rawPlain, err := json.Marshal(repPlain)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawPlain), `"guard_check"`) {
		t.Fatalf("expected guard_check omitted when CheckGuards=false: %s", string(rawPlain))
	}

	// With CheckGuards=true, catches all 3 kinds and emits zero false alarms on clean entries.
	rep := audit.RunDoctorWithOptions(audit.DoctorOptions{Base: home, CheckGuards: true})
	gc := rep.GuardCheck
	if gc == nil {
		t.Fatal("expected non-nil GuardCheck")
	}
	if gc.EntriesChecked != len(entries) {
		t.Fatalf("EntriesChecked = %d, want %d", gc.EntriesChecked, len(entries))
	}
	// Expect 7 issues: HoldEdit, QuantumTool (self_word_in_when), PylService, KotsRunner, CatRunner (same_stem_in_not_when), ShortCode x2 (unguarded_short_alias).
	if gc.IssuesCount != 7 || len(gc.Issues) != 7 {
		t.Fatalf("expected 7 guard issues, got %d: %+v", gc.IssuesCount, gc.Issues)
	}
	type key struct{ term, alias, guard, kind string }
	got := make(map[key]bool, len(gc.Issues))
	for _, iss := range gc.Issues {
		if iss.Message == "" {
			t.Errorf("empty Message on issue: %+v", iss)
		}
		got[key{iss.Term, iss.Alias, iss.GuardWord, iss.Kind}] = true
	}
	for _, want := range []key{
		{"HoldEdit", "не меняй", "меняй", "self_word_in_when"},
		{"QuantumTool", "квант", "квант", "self_word_in_when"},
		{"PylService", "пыл", "пыль", "same_stem_in_not_when"},
		{"KotsRunner", "котс", "кота", "same_stem_in_not_when"},
		{"NodeRunner", "nodes", "node", "same_stem_in_not_when"},
		{"ShortCode", "пр", "", "unguarded_short_alias"},
		{"ShortCode", "db", "", "unguarded_short_alias"},
	} {
		if !got[want] {
			t.Errorf("missing expected guard issue %+v; got=%+v", want, gc.Issues)
		}
	}

	rawJSON, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"guard_check"`, `"entries_checked"`, `"issues_count"`, `"self_word_in_when"`, `"same_stem_in_not_when"`, `"unguarded_short_alias"`} {
		if !strings.Contains(string(rawJSON), field) {
			t.Fatalf("doctor JSON missing %s: %s", field, string(rawJSON))
		}
	}

	// Clean lexicon produces IssuesCount == 0 and empty issues array.
	cleanHome := filepath.Join(dir, "clean_home")
	if _, err := lexicon.Save([]lexicon.TermEntry{
		{Term: "Docker", Meaning: "Container runtime", Aliases: []string{"докер", "док"}, When: []string{"контейнер", "docker"}, NotWhen: []string{"документ"}},
		{Term: "Postgres", Meaning: "SQL database", Aliases: []string{"pg", "пг"}, When: []string{"sql"}},
	}, cleanHome); err != nil {
		t.Fatal(err)
	}
	repClean := audit.RunDoctorWithOptions(audit.DoctorOptions{Base: cleanHome, CheckGuards: true})
	if repClean.GuardCheck == nil || repClean.GuardCheck.EntriesChecked != 2 || repClean.GuardCheck.IssuesCount != 0 || len(repClean.GuardCheck.Issues) != 0 {
		t.Fatalf("expected clean GuardCheck with 0 issues, got %+v", repClean.GuardCheck)
	}

	// Explicit all-uppercase acronyms (VPS, DNS) and alphanumeric codes (2FA) are exempt from unguarded_short_alias.
	acrHome := filepath.Join(dir, "acr_home")
	if _, err := lexicon.Save([]lexicon.TermEntry{
		{Term: "CloudVPS", Meaning: "Virtual server", Aliases: []string{"VPS", "VDS"}},
		{Term: "TwoFactor", Meaning: "Second auth factor", Aliases: []string{"2fa", "2FA"}},
	}, acrHome); err != nil {
		t.Fatal(err)
	}
	repAcr := audit.RunDoctorWithOptions(audit.DoctorOptions{Base: acrHome, CheckGuards: true})
	if repAcr.GuardCheck == nil || repAcr.GuardCheck.IssuesCount != 0 {
		t.Fatalf("expected explicit uppercase acronyms/alphanumeric codes to pass guard check, got %+v", repAcr.GuardCheck)
	}
}

func TestImpactPhraseTriggerNotFlaggedAsShortHomonymAndMetricsOnly(t *testing.T) {
	nowStr := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	home := filepath.Join(t.TempDir(), "phrase_hygiene")
	if _, err := lexicon.Save([]lexicon.TermEntry{
		{Term: "MailDelivery", Meaning: "Email deliverability", Aliases: []string{"mail delivery", "MX"}},
	}, home); err != nil {
		t.Fatal(err)
	}
	var rows []string
	for i := 0; i < 15; i++ {
		rows = append(rows, fmt.Sprintf(`{"ts":"%s","stage":"stage1_hit","ms":1.2,"hints_n":1,"hint_tokens":20,"match_types":["phrase"],"terms":["MailDelivery"],"matches":["mail delivery->MailDelivery(phrase)"]}`, nowStr))
	}
	for len(rows) < 100 {
		rows = append(rows, fmt.Sprintf(`{"ts":"%s","stage":"noop","ms":0.5,"hints_n":0}`, nowStr))
	}
	if err := os.WriteFile(filepath.Join(home, "metrics.jsonl"), []byte(strings.Join(rows, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep := audit.ComputeImpact(audit.ImpactOptions{Days: 7, Base: home, MetricsOnly: true})
	if rep.BeforeAfter.Status != "skipped" {
		t.Fatalf("expected MetricsOnly before_after status=skipped, got %q", rep.BeforeAfter.Status)
	}
	if len(rep.NoisyTerms) != 0 {
		t.Fatalf("entry triggered 100%% by multi-word phrase must not be flagged as unguarded_short_or_homonym: %+v", rep.NoisyTerms)
	}
}
