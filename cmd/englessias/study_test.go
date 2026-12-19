package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStudyExport(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "not-initialized")
	t.Setenv("ENGLESSIAS_HOME", home)
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	invoke := func(ok bool, args ...string) string {
		t.Helper()
		var out, err bytes.Buffer
		status := run(append([]string{"study"}, args...), strings.NewReader(""), &out, &err)
		if (status == 0) != ok {
			t.Fatalf("%q: exit %d %s", args, status, err.String())
		}
		return out.String()
	}
	dest := filepath.Join(dir, "study files")
	invoke(false, "--lang", "other", "--out", dest)
	invoke(false, "--out", dest, "ignored")
	invoke(false, "--out", "")
	invoke(true, "--help")
	invoke(false, "--mode", "wrong", "--out", dest)
	invoke(false, "--mode", "")
	for _, lang := range []string{"en", "ru"} {
		for _, kind := range []string{"quick", "full", "panel", "sources", "weekly", "rounds"} {
			text := invoke(true, "--lang", lang, "--mode", kind)
			if !strings.Contains(text, "`"+kind+"`") || strings.Contains(text, "<!--") ||
				strings.Contains(text, "`panel`") != (kind == "panel") {
				t.Fatalf("wrong instructions for %s %s", lang, kind)
			}
			dir := filepath.Join(dir, kind+"-"+lang)
			path := strings.TrimSpace(invoke(true, "--lang", lang, "--mode", kind, "--out", dir))
			got, e := os.ReadFile(path)
			if e != nil || string(got) != text {
				t.Errorf("mode export mismatch for %s %s", lang, kind)
			}
		}
	}
	invoke(true, "--out", dest)
	for _, name := range []string{"SKILL.md", "references/start.md", "references/start.ru.md", "references/discover.en.md", "references/choose.en.md", "references/discover.md", "references/choose.md", "references/workflow.md", "references/field-study.md", "references/setup.md", "references/study.ru.md", "scripts/paired.py", "scripts/guide.py", "scripts/study.py", "scripts/selftest.py", "assets/decisions.json", "scripts/review.py", "scripts/cycle.py", "scripts/rounds.py", "references/modes.md", "references/modes.ru.md"} {
		b, e := os.ReadFile(filepath.Join(dest, name))
		if e != nil || len(b) == 0 {
			t.Errorf("%s: missing or empty %v", name, e)
		}
		if name == "references/start.md" && string(b) != invoke(true) {
			t.Error("English guide mismatch")
		}
		if name == "references/start.ru.md" && string(b) != invoke(true, "--lang", "ru") {
			t.Error("Russian guide mismatch")
		}
	}
	existing := filepath.Join(dest, "SKILL.md")
	if err := os.WriteFile(existing, []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	invoke(false, "--out", dest)
	invoke(false, "--out", existing)
	if b, _ := os.ReadFile(existing); string(b) != "edited" {
		t.Fatal("existing directory modified")
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Fatal("study accessed user profile")
	}
}
