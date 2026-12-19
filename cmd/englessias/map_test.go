package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfc1180/englessias/internal/codemap"
)

func TestCmdMapGenerateCheckAndImport(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ENGLESSIAS_HOME", home)

	repo := t.TempDir()
	srcDir := filepath.Join(repo, "internal", "payments")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "webhook_router.go"), []byte(`package payments

// PaymentWebhookRouter verifies signed provider callbacks.
type PaymentWebhookRouter struct{}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Write portable project-glossary.tsv via --out
	tsvOut := filepath.Join(repo, "project-glossary.tsv")
	var out, errBuf bytes.Buffer
	if rc := run([]string{"map", "--dir", repo, "--out", tsvOut}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("map --out failed (%d): %s %s", rc, out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), "Mapped ") {
		t.Fatalf("unexpected stdout: %s", out.String())
	}

	// 2. Verify with --check
	out.Reset()
	errBuf.Reset()
	if rc := run([]string{"map", "--dir", repo, "--check", tsvOut}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("map --check failed (%d): %s %s", rc, out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), "PASS:") {
		t.Fatalf("expected PASS, got: %s", out.String())
	}

	// 3. Verify JSON output parses cleanly
	out.Reset()
	if rc := run([]string{"map", "--dir", repo, "--json"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("map --json failed (%d): %s", rc, errBuf.String())
	}
	var rep codemap.Report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out.String())
	}
	if len(rep.Entries) == 0 {
		t.Fatalf("expected entries from map --json")
	}

	// 4. Import into isolated lexicon and verify resolve hits natural spaced alias
	out.Reset()
	if rc := run([]string{"map", "--dir", repo, "--import"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("map --import failed (%d): %s %s", rc, out.String(), errBuf.String())
	}
	out.Reset()
	if rc := run([]string{"resolve", "--no-metrics", "check payment webhook router logic"}, strings.NewReader(""), &out, &errBuf); rc != 0 {
		t.Fatalf("resolve after map --import failed (%d): %s", rc, errBuf.String())
	}
	if !strings.Contains(out.String(), "PaymentWebhookRouter") || !strings.Contains(out.String(), "webhook_router.go") {
		t.Fatalf("expected resolve to return PaymentWebhookRouter with file ref, got:\n%s", out.String())
	}
}
