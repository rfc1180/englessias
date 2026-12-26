package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestConfigCLIAndSkipPrefixes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ENGLESSIAS_HOME", home)

	var out, errBuf bytes.Buffer
	if code := run([]string{"config", "set", "--max-hints", "4", "--max-chars", "900", "--languages", "en,ru"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("config set failed (%d): stdout=%s stderr=%s", code, out.String(), errBuf.String())
	}

	out.Reset()
	if code := run([]string{"config", "skip-prefix", "add", "Weekly digest:", "Cron runner:"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("skip-prefix add failed (%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Added 2 skip prefix") {
		t.Fatalf("unexpected add output: %s", out.String())
	}

	out.Reset()
	if code := run([]string{"config", "show"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("config show failed (%d): %s", code, errBuf.String())
	}
	for _, want := range []string{"Max hints:       4", "Max hint chars:  900", "Skip prefixes:   2", "Weekly digest:", "Cron runner:"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("config show missing %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	if code := run([]string{"config", "skip-prefix", "remove", "weekly digest:"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("skip-prefix remove failed (%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Removed 1 skip prefix") {
		t.Fatalf("unexpected remove output: %s", out.String())
	}

	out.Reset()
	if code := run([]string{"impact", "--metrics-only", "--json"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("impact --metrics-only failed (%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"status": "skipped"`) {
		t.Fatalf("expected skipped status in --metrics-only output:\n%s", out.String())
	}
}
