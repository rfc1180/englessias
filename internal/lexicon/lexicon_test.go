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
