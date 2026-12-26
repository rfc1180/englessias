package codemap

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanWorkspaceExplicitDirs(t *testing.T) {
	tmp := t.TempDir()
	skillsDir := filepath.Join(tmp, "skills")
	binDir := filepath.Join(tmp, "bin")
	projDir := filepath.Join(tmp, "projects")

	// 1. Valid skill + generic-named skill (must be skipped)
	if err := os.MkdirAll(filepath.Join(skillsDir, "invoice-check"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillsDir, "invoice-check", "SKILL.md"), []byte("---\nname: invoice-check\ndescription: Verify invoice totals and tax rates offline.\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(skillsDir, "plan"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillsDir, "plan", "SKILL.md"), []byte("---\nname: plan\ndescription: Generic common word name.\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Documented CLI script + secret-bearing script (must be skipped)
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "deploy-preview"), []byte("#!/usr/bin/env bash\n# deploy-preview: Build and upload an isolated staging preview.\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "leaky-tool"), []byte("#!/usr/bin/env bash\n# api_key=sk-123456789012345678901234567890\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 3. Git repo with README
	repo := filepath.Join(projDir, "ledger-sync")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# ledger-sync\n\nSynchronizes double-entry accounting ledgers across local SQLite replicas.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := ScanWorkspace(WorkspaceOptions{
		SkillsDirs:   []string{skillsDir},
		BinDirs:      []string{binDir},
		ProjectsDirs: []string{projDir},
	})
	if err != nil {
		t.Fatalf("ScanWorkspace error: %v", err)
	}
	got := map[string]Entry{}
	for _, e := range rep.Entries {
		got[e.Term] = e
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 entries, got %d: %+v", len(got), rep.Entries)
	}
	for _, want := range []string{"invoice-check", "deploy-preview", "ledger-sync"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing expected workspace entry %q in %+v", want, rep.Entries)
		}
	}
	if _, leaked := got["leaky-tool"]; leaked {
		t.Errorf("secret-containing script must never be included")
	}
	if _, common := got["plan"]; common {
		t.Errorf("common English word 'plan' must not be auto-included")
	}
}
