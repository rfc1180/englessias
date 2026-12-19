package codemap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSplitIdentifier(t *testing.T) {
	cases := map[string][]string{
		"MarkReturnCleared": {"mark", "return", "cleared"},
		"payment_webhook":   {"payment", "webhook"},
		"billing-ledger":    {"billing", "ledger"},
		"HTTPServerProxy":   {"http", "server", "proxy"},
	}
	for in, want := range cases {
		got := SplitIdentifier(in)
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("SplitIdentifier(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestScanAndCheckGlossary(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("internal/billing/order_ledger.go", `package billing

// OrderLedger reconciles settlement entries for paid invoices.
type OrderLedger struct{}

// MarkReturnCleared finalizes a customer return after inspection.
func MarkReturnCleared(id string) error { return nil }
`)
	mustWrite("internal/billing/order_ledger_test.go", `package billing
func TestIgnoredSymbol() {}
`)
	mustWrite("web/checkout_banner.ts", `// CheckoutBanner renders promo totals on checkout screens.
export function renderCheckoutBanner() {}
`)
	mustWrite("web/next-env.d.ts", `/// <reference types="next" />`)
	mustWrite("web/src/app/api/webhooks/route.ts", `export async function POST() {}`)
	mustWrite("scripts/invoice_sync.py", `"""Syncs pending invoices into the warehouse."""
class InvoiceSyncWorker:
    pass
`)
	mustWrite("Makefile", "deploy-staging:\n\techo ok\n")
	mustWrite(".env", "SECRET_KEY=topsecret\n")
	mustWrite("node_modules/pkg/index.js", "export function ShouldSkip() {}\n")

	rep, err := Scan(Options{Dir: dir, Limit: 30, IncludeDocs: true})
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}
	if rep.FilesScanned < 4 {
		t.Fatalf("expected >=4 files scanned, got %d", rep.FilesScanned)
	}

	byTerm := make(map[string]Entry, len(rep.Entries))
	for _, e := range rep.Entries {
		byTerm[e.Term] = e
	}
	for _, want := range []string{"OrderLedger", "MarkReturnCleared", "renderCheckoutBanner", "webhooks-api", "InvoiceSyncWorker", "make deploy-staging"} {
		if _, ok := byTerm[want]; !ok {
			t.Errorf("missing expected term %q (got keys: %v)", want, rep.Entries)
		}
	}
	for _, forbidden := range []string{"TestIgnoredSymbol", "ShouldSkip", ".env", "next-env.d", "POST", "route"} {
		if _, ok := byTerm[forbidden]; ok {
			t.Errorf("unexpected leaked term %q", forbidden)
		}
	}
	if got := strings.Join(byTerm["MarkReturnCleared"].Aliases, ","); !strings.Contains(got, "mark return cleared") {
		t.Errorf("expected spaced alias for MarkReturnCleared, got %q", got)
	}

	// Write TSV and verify CheckGlossary passes 100%
	tsvPath := filepath.Join(dir, "project-glossary.tsv")
	if err := os.WriteFile(tsvPath, []byte(FormatTSV(rep.Entries)), 0o644); err != nil {
		t.Fatal(err)
	}
	chk, err := CheckGlossary(tsvPath, dir)
	if err != nil {
		t.Fatalf("CheckGlossary failed: %v", err)
	}
	if chk.BrokenCount != 0 || chk.Valid != chk.Checked || chk.Checked < 5 {
		t.Fatalf("expected all refs valid, got %+v", chk)
	}

	// Append broken + traversal + absolute + sensitive rows and verify CheckGlossary catches every single one
	badTSV := FormatTSV(rep.Entries) +
		"StaleTarget\tstale\tMissing file\t\tinternal/billing/deleted.go\n" +
		"EscapeTarget\tescape\tTraversal\t\t../outside.go\n" +
		"AbsTarget\tabs\tAbsolute path\t\t/etc/hosts\n" +
		"EnvLeak\tenv\tSensitive file\t\t.env\n"
	badPath := filepath.Join(dir, "bad-glossary.tsv")
	if err := os.WriteFile(badPath, []byte(badTSV), 0o644); err != nil {
		t.Fatal(err)
	}
	badChk, err := CheckGlossary(badPath, dir)
	if err != nil {
		t.Fatalf("CheckGlossary(bad) failed: %v", err)
	}
	if badChk.BrokenCount != 4 {
		t.Fatalf("expected 4 broken refs, got %d: %+v", badChk.BrokenCount, badChk.Issues)
	}
}
