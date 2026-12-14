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
