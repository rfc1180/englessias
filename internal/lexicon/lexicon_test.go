package lexicon

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRememberRejectsSensitiveNotes(t *testing.T) {
	dir := t.TempDir()
	_, err := RememberWithOptions("MyTool", "Internal helper", RememberOptions{
		Notes: `{"api_key": "example_secret_1234"}`,
	}, dir)
	if err == nil {
		t.Fatal("expected error when storing sensitive data in notes")
	}
}

func TestSanitizeStripsControlChars(t *testing.T) {
	dir := t.TempDir()
	e, err := RememberWithOptions("Term\nInjected", "Line1\nLine2\r\tLine3", RememberOptions{
		Aliases: []string{"alias\none"},
	}, dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.ContainsAny(e.Term+e.Meaning+strings.Join(e.Aliases, ""), "\r\n\t") {
		t.Fatalf("expected control chars stripped, got %+v", e)
	}
}

func TestExportWrites0600(t *testing.T) {
	dir := t.TempDir()
	if _, err := Remember("Docker", "Container runtime", nil, nil, nil, "manual", dir); err != nil {
		t.Fatalf("remember failed: %v", err)
	}
	outPath := filepath.Join(dir, "export.json")
	if _, err := Export("json", outPath, dir); err != nil {
		t.Fatalf("export failed: %v", err)
	}
	info, err := os.Stat(outPath)
	if err != nil {
		t.Fatalf("stat failed: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions on export, got %o", info.Mode().Perm())
	}
}

func TestEntryKindRememberImportExportAndVocabTxt(t *testing.T) {
	dir := t.TempDir()

	// Invalid kind rejected.
	if _, err := RememberWithOptions("Alpha", "Demo", RememberOptions{Kind: "bogus"}, dir); err == nil {
		t.Fatal("expected error on invalid kind")
	}

	// Default empty kind behaves as "term".
	if _, err := RememberWithOptions("Docker", "Container runtime", RememberOptions{Aliases: []string{"докер"}}, dir); err != nil {
		t.Fatalf("remember Docker: %v", err)
	}
	if _, err := RememberWithOptions("RunChecks", "Execute full local verification suite", RememberOptions{Kind: "phrase", Aliases: []string{"прогони проверки"}}, dir); err != nil {
		t.Fatalf("remember phrase: %v", err)
	}
	if _, err := RememberWithOptions("DeployGuide", "Release runbook", RememberOptions{Kind: "ref", Ref: "docs/deploy.md"}, dir); err != nil {
		t.Fatalf("remember ref: %v", err)
	}
	if _, err := RememberWithOptions("Redis", "In-memory cache", RememberOptions{Kind: "term"}, dir); err != nil {
		t.Fatalf("remember term: %v", err)
	}

	if EffectiveKind("") != "term" || EffectiveKind("term") != "term" || EffectiveKind("phrase") != "phrase" || EffectiveKind("ref") != "ref" {
		t.Fatalf("unexpected EffectiveKind mapping")
	}

	// vocab-txt default skips kind=="phrase", keeps term and ref.
	vocabDefault, err := ExportWithOptions(ExportOptions{Format: "vocab-txt", Base: dir})
	if err != nil {
		t.Fatalf("vocab-txt default: %v", err)
	}
	for _, want := range []string{"Docker", "Redis", "DeployGuide"} {
		if !strings.Contains(vocabDefault, want) {
			t.Errorf("vocab-txt default missing %q:\n%s", want, vocabDefault)
		}
	}
	if strings.Contains(vocabDefault, "RunChecks") {
		t.Errorf("vocab-txt default must skip kind==phrase:\n%s", vocabDefault)
	}

	// vocab-txt --kind all includes phrase.
	vocabAll, err := ExportWithOptions(ExportOptions{Format: "vocab-txt", Base: dir, Kind: "all"})
	if err != nil {
		t.Fatalf("vocab-txt all: %v", err)
	}
	if !strings.Contains(vocabAll, "RunChecks") {
		t.Errorf("vocab-txt --kind all missing phrase:\n%s", vocabAll)
	}

	// vocab-txt --kind phrase returns ONLY phrase.
	vocabPhrase, err := ExportWithOptions(ExportOptions{Format: "vocab-txt", Base: dir, Kind: "phrase"})
	if err != nil {
		t.Fatalf("vocab-txt phrase: %v", err)
	}
	if strings.TrimSpace(vocabPhrase) != "RunChecks" {
		t.Errorf("vocab-txt --kind phrase = %q, want RunChecks", vocabPhrase)
	}

	// Invalid export kind filter rejected.
	if _, err := ExportWithOptions(ExportOptions{Format: "json", Base: dir, Kind: "unknown"}); err == nil {
		t.Fatal("expected error for invalid export kind filter")
	}

	// Lossless TSV export + re-import into fresh dir preserves Kind.
	tsvOut, err := ExportWithOptions(ExportOptions{Format: "tsv", Base: dir})
	if err != nil {
		t.Fatalf("tsv export: %v", err)
	}
	if !strings.Contains(tsvOut, "\tkind") {
		t.Fatalf("expected kind column in tsv header:\n%s", tsvOut)
	}
	dir2 := t.TempDir()
	if _, err := ImportTSVText(tsvOut, dir2, "import"); err != nil {
		t.Fatalf("tsv re-import: %v", err)
	}
	loaded, err := Load(dir2, true)
	if err != nil {
		t.Fatalf("load dir2: %v", err)
	}
	kindByTerm := make(map[string]string)
	for _, e := range loaded {
		kindByTerm[e.Term] = EffectiveKind(e.Kind)
	}
	if kindByTerm["RunChecks"] != "phrase" || kindByTerm["DeployGuide"] != "ref" || kindByTerm["Docker"] != "term" {
		t.Fatalf("TSV round-trip lost kinds: %+v", kindByTerm)
	}

	// Markdown, CSV, and JSON import with Kind/Type columns.
	dir3 := t.TempDir()
	mdTable := `| Term | Aliases | Meaning | Type |
| --- | --- | --- | --- |
| ShipBuild | выкатывай сборку | Deploy release build | phrase |
| ArchDoc | архдок | System architecture guide | ref |
`
	if _, err := ImportText(mdTable, ".md", dir3, "import"); err != nil {
		t.Fatalf("md import: %v", err)
	}
	csvData := "term,meaning,kind\nKubectl,Kubernetes CLI,term\nQuickCheck,Fast smoke check,phrase\n"
	if _, err := ImportCSVText(csvData, dir3, "import"); err != nil {
		t.Fatalf("csv import: %v", err)
	}
	jsonData := `[{"term":"Runbook","meaning":"Ops handbook","type":"ref"}]`
	if _, err := ImportJSONText(jsonData, dir3, "import"); err != nil {
		t.Fatalf("json import: %v", err)
	}
	loaded3, err := Load(dir3, true)
	if err != nil {
		t.Fatalf("load dir3: %v", err)
	}
	k3 := make(map[string]string)
	for _, e := range loaded3 {
		k3[e.Term] = EffectiveKind(e.Kind)
	}
	for term, want := range map[string]string{
		"ShipBuild":  "phrase",
		"ArchDoc":    "ref",
		"Kubectl":    "term",
		"QuickCheck": "phrase",
		"Runbook":    "ref",
	} {
		if k3[term] != want {
			t.Errorf("import %s: kind=%q, want %q", term, k3[term], want)
		}
	}
}

func TestImportReplacesNonEmptyGuardsAndPreservesEmpty(t *testing.T) {
	dir := t.TempDir()

	// Seed entry with initial when / not_when guards (including a stale self-blocking word).
	initialTSV := strings.Join([]string{
		"term\taliases\tmeaning\twhen\tnot_when",
		"BuildQueue\tqueue\tInternal build queue service\tci, pipeline\tstale_block, legacy_word",
	}, "\n") + "\n"
	if _, err := ImportTSVText(initialTSV, dir, "import"); err != nil {
		t.Fatalf("initial import failed: %v", err)
	}

	// 1. Re-import with updated not_when (and deduplicated/mixed-case when): must replace stale words cleanly.
	updatedMD := `| Term | Aliases | Meaning | When | NotWhen |
| --- | --- | --- | --- | --- |
| BuildQueue | buildq | Internal build queue service | Deploy, deploy, Release | fresh_guard, Fresh_Guard |
`
	if _, err := ImportText(updatedMD, ".md", dir, "import"); err != nil {
		t.Fatalf("updated markdown import failed: %v", err)
	}
	loaded, err := Load(dir, true)
	if err != nil {
		t.Fatalf("load after replacement failed: %v", err)
	}
	if len(loaded) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(loaded))
	}
	got := loaded[0]
	wantWhen := []string{"deploy", "release"}
	wantNotWhen := []string{"fresh_guard"}
	if strings.Join(got.When, ",") != strings.Join(wantWhen, ",") {
		t.Fatalf("When after replacement = %v, want %v", got.When, wantWhen)
	}
	if strings.Join(got.NotWhen, ",") != strings.Join(wantNotWhen, ",") {
		t.Fatalf("NotWhen after replacement = %v, want %v (stale words must be removed)", got.NotWhen, wantNotWhen)
	}

	// 2. Re-import with empty when / not_when columns: must preserve existing guards unchanged.
	partialTSV := strings.Join([]string{
		"term\taliases\tmeaning\twhen\tnot_when",
		"BuildQueue\tbq\tUpdated meaning text\t\t",
	}, "\n") + "\n"
	if _, err := ImportTSVText(partialTSV, dir, "import"); err != nil {
		t.Fatalf("partial import failed: %v", err)
	}
	loaded2, err := Load(dir, true)
	if err != nil {
		t.Fatalf("load after partial import failed: %v", err)
	}
	got2 := loaded2[0]
	if got2.Meaning != "Updated meaning text" {
		t.Fatalf("expected updated meaning, got %q", got2.Meaning)
	}
	if strings.Join(got2.When, ",") != strings.Join(wantWhen, ",") {
		t.Fatalf("When wiped on empty import: got %v, want %v", got2.When, wantWhen)
	}
	if strings.Join(got2.NotWhen, ",") != strings.Join(wantNotWhen, ",") {
		t.Fatalf("NotWhen wiped on empty import: got %v, want %v", got2.NotWhen, wantNotWhen)
	}
}
