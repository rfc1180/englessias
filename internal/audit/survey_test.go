package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rfc1180/englessias/internal/config"
)

func testTranscript(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name+".jsonl")
	if err := os.WriteFile(p, []byte(body+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSourceCountsBalanceAndNoSilentAdvance(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	opt := AuditOptions{Base: home, Full: true, SaveCheckpoint: true, Sources: []config.SourceSpec{
		{Name: "alpha", Glob: filepath.Join(dir, "*.jsonl")},
		{Name: "beta", Glob: filepath.Join(dir, "*.jsonl")},
		{Name: "empty", Glob: filepath.Join(dir, "*.md")},
	}}
	testTranscript(t, dir, "live", `{"role":"user","content":"check the meadow notes"}`)
	testTranscript(t, dir, "auto", `{"type":"session_meta","payload":{"source":"exec"}}`)
	testTranscript(t, dir, "stub", `{"role":"user","content":"check a project name"}
{"role":"assistant","model":"<synthetic>","content":"no reply"}`)
	testTranscript(t, dir, "no_user", `{"role":"assistant","content":"no user text"}`)
	r := RunAudit(opt)
	a := r.SourceCoverage["alpha"]
	b := r.SourceCoverage["beta"]
	if a.Matched != 4 || a.Accepted != 1 || a.Automated != 1 || a.Synthetic != 1 || a.NoPrompt != 1 || a.NotScanned != 0 || a.UserMessages != 1 || b.DuplicatePaths != 4 || b.NotScanned != 0 || r.SourceCoverage["empty"].EmptyPatterns != 1 {
		t.Fatalf("unexpected file counts %+v %+v", a, b)
	}
	if r.SessionsScanned != 1 || r.SkippedAutomatedSessions != 1 || r.CheckpointSavedTo == "" {
		t.Fatalf("checkpoint for complete scan: %+v", r)
	}
	before, err := os.ReadFile(r.CheckpointSavedTo)
	if err != nil {
		t.Fatal(err)
	}
	testTranscript(t, dir, "invalid", `{"role":"user","content":"a second project"}
bad json`)
	r = RunAudit(opt)
	if r.SessionsScanned != 2 || r.SourceCoverage["alpha"].PartialFiles != 1 || r.SourceCoverage["alpha"].InvalidLines != 1 || r.CheckpointWarning == "" || r.CheckpointSavedTo != "" {
		t.Fatalf("partially read transcript: %+v", r)
	}
	after, err := os.ReadFile(ScanStatePath(home))
	if err != nil || string(before) != string(after) {
		t.Fatal("prior checkpoint modified")
	}
	if !strings.Contains(FormatAuditMarkdown(r, false), r.CheckpointWarning) {
		t.Fatal("missing warning")
	}
	payload, _ := json.Marshal(r.SourceCoverage)
	if strings.Contains(string(payload), dir) || strings.Contains(string(payload), "meadow") {
		t.Fatal("unexpected path or content in source counts")
	}
}

func TestBoundedCountsTrackOnlyConsumedFiles(t *testing.T) {
	dir := t.TempDir()
	opts := AuditOptions{Limit: 1, Base: t.TempDir(), SaveCheckpoint: true, SinceTS: float64(time.Now().Unix() - 3600)}
	for i := 0; i < 4; i++ {
		p := testTranscript(t, dir, fmt.Sprint(i), `{"role":"user","content":"check orchard folder"}`)
		if i == 0 {
			old := time.Now().Add(-24 * time.Hour)
			if err := os.Chtimes(p, old, old); err != nil {
				t.Fatal(err)
			}
		}
		opts.ChatFiles = append(opts.ChatFiles, ChatFileRef{App: "alpha", Path: p})
	}
	opts.ChatFiles = append(opts.ChatFiles, ChatFileRef{App: "alpha", Path: filepath.Join(dir, "missing")})
	r := RunAudit(opts)
	c := r.SourceCoverage["alpha"]
	if c.Matched != 5 || c.Accepted != 1 || c.NotScanned != 2 || c.OutsideWindow != 1 || c.Unreadable != 1 || r.CheckpointSavedTo != "" || r.CheckpointWarning == "" {
		t.Fatalf("invalid accounting %+v", c)
	}
	if _, err := os.Stat(ScanStatePath(opts.Base)); !os.IsNotExist(err) {
		t.Fatal("incomplete scan advanced checkpoint")
	}
}

func TestAuditAllCandidatesIncludesTailAndSources(t *testing.T) {
	dir := t.TempDir()
	opts := AuditOptions{Base: t.TempDir(), TopTerms: 1, TopSessions: 1, Full: true, Uncovered: true}
	for i, name := range []string{"north", "south", "north"} {
		p := testTranscript(t, dir, fmt.Sprint(i), `{"role":"user","content":"Bluefin notes, ZQX, Sparrowpeak. Check the morning forecast."}
{"role":"user","content":"Bluefin again. Sparrowpeak."}`)
		opts.ChatFiles = append(opts.ChatFiles, ChatFileRef{App: name, Path: p})
	}
	short := RunAudit(opts)
	key := "top_recurring_terms"
	c := short.CandidateCounts[key]
	if c.Returned != 1 || c.Eligible < 2 || len(short.TopRecurringTerms) != 1 || len(short.TopRecurringTerms[0].SourceSessions) != 0 {
		t.Fatalf("unexpected preview %+v", short)
	}
	opts.AllCandidates = true
	r := RunAudit(opts)
	if r.CandidateCounts[key].Returned != c.Eligible || len(r.TopRecurringTerms) != c.Eligible || r.TopRecurringTerms[0].Term != short.TopRecurringTerms[0].Term {
		t.Fatalf("different ranking %+v", r)
	}
	for _, row := range r.TopRecurringTerms {
		if row.Sessions != 3 || row.SourceSessions["north"] != 2 || row.SourceSessions["south"] != 1 {
			t.Errorf("counts must be by session: %+v", row)
		}
	}
	for k, v := range r.CandidateCounts {
		if v.Eligible != v.Returned {
			t.Errorf("lost candidate in %s", k)
		}
	}
	opts.Redact = true
	opts.ControlCues = true
	opts.SampleUtterances = 1
	r = RunAudit(opts)
	if len(r.ShortUtteranceSample) > 0 || len(r.ControlLanguageCues) > 0 || len(r.TopRecurringTerms[0].Examples) > 0 {
		t.Fatal("redaction overridden")
	}
}

func TestLongRankedListAndBoundedSample(t *testing.T) {
	counts := make(map[string]CandidateCount)
	input := make([]string, 710)
	if len(candidates(counts, "terms", input, 300, false)) != 300 || counts["terms"].Eligible != 710 {
		t.Fatal("wrong preview")
	}
	if len(candidates(counts, "terms", input, 300, true)) != 710 {
		t.Fatal("tail missing")
	}
}

func TestSourceDiscoveryBeforeCheckpoint(t *testing.T) {
	dir := t.TempDir()
	for _, pattern := range []string{"", filepath.Join(dir, "**", "[.jsonl"), filepath.Join(dir, "missing", "*.jsonl"), filepath.Join(dir, "*.jsonl")} {
		opt := AuditOptions{Base: t.TempDir(), SaveCheckpoint: true, Sources: []config.SourceSpec{}}
		if pattern != "" {
			opt.Sources = append(opt.Sources, config.SourceSpec{Name: "test", Glob: pattern})
		}
		rep := RunAudit(opt)
		if rep.CheckpointWarning == "" || rep.CheckpointSavedTo != "" {
			t.Fatal("advanced without input", pattern)
		}
		if pattern != "" && pattern != filepath.Join(dir, "*.jsonl") && rep.SourceCoverage["test"].DiscoveryErrors == 0 {
			t.Fatal("missing discovery error", pattern)
		}
	}
	p := testTranscript(t, dir, "live", `{"role":"user","content":"check the orchard map"}`)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(wd, p)
	if err != nil {
		t.Skip("relative path unavailable")
	}
	opt := AuditOptions{Base: t.TempDir(), Sources: []config.SourceSpec{{Name: "first", Glob: rel}, {Name: "next", Glob: p}}}
	rep := RunAudit(opt)
	if rep.SessionsScanned != 1 || rep.SourceCoverage["next"].DuplicatePaths != 1 || len(rep.TopRecurringTerms) != 0 {
		t.Fatal("relative path counted twice")
	}
}

func TestScanWindowBeforeLimit(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	for i := 0; i < 402; i++ {
		p := testTranscript(t, dir, fmt.Sprint(i), `{"role":"user","content":"compare the orchard maps"}`)
		if i > 0 {
			if err := os.Chtimes(p, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	opt := AuditOptions{Base: t.TempDir(), SaveCheckpoint: true, SinceCheckpoint: true, Days: 1, Limit: 1, Sources: []config.SourceSpec{{Name: "test", Glob: filepath.Join(dir, "*.jsonl")}}}
	for _, want := range []int{1, 0} {
		rep := RunAudit(opt)
		st := rep.SourceCoverage["test"]
		if st.OutsideWindow != 402-want || st.Accepted != want || st.NotScanned != 0 || rep.CheckpointSavedTo == "" {
			t.Fatalf("bad window %+v", st)
		}
	}
	if _, err := SaveScanState(ScanState{LastScanTS: 1}, opt.Base); err == nil {
		t.Fatal("saved outdated checkpoint")
	}
	if st, ok, err := LoadScanState(opt.Base); err != nil || !ok || st.LastScanTS <= 1 {
		t.Fatal("checkpoint went backwards")
	}
}

func TestDamagedRecordAndAnalysisLimit(t *testing.T) {
	dir := t.TempDir()
	for _, ext := range []string{".json", ".md", ".jsonl"} {
		if err := os.WriteFile(filepath.Join(dir, "bad"+ext), []byte("{\"role\":\"us\xffer\"}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	testTranscript(t, dir, "long", `{"role":"user","content":"please check `+strings.Repeat("word ", 5000)+`"}`)
	opt := AuditOptions{Base: t.TempDir(), SaveCheckpoint: true, Full: true, Sources: []config.SourceSpec{{Name: "test", Glob: filepath.Join(dir, "*")}}}
	rep := RunAudit(opt)
	c := rep.SourceCoverage["test"]
	if c.InvalidLines != 3 || c.PartialFiles != 3 || c.LongUserMessages != 1 || rep.CheckpointSavedTo != "" {
		t.Fatalf("bad record counts %+v", c)
	}
}

func TestInventoryMatchingUsesOnlyObservedNames(t *testing.T) {
	inv := Inventory{"c++": true, "copperlake": true, "dry hill": true, "клен": true}
	got := inv.matches([]RecurringTermRecord{{Term: "other", Sessions: 4, SpellingSessions: map[string]int{"other": 3, "CopperLake": 1, "c++": 2}}}, []RecurringTermRecord{{Term: "C"}, {Term: "C#"}}, []RecurringPhraseRecord{{Phrase: "Dry   Hill"}}, []SearchTargetRecord{{Target: "Клён"}})
	if len(got) != 4 || got[0].Name != "CopperLake" || got[0].NameSessions != 1 || got[0].Sessions != 4 || got[1].Name != "c++" || got[2].Name != "Dry   Hill" || got[3].List != "recurring_search_targets" {
		t.Fatalf("unexpected matches %+v", got)
	}
}
