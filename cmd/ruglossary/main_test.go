//go:build !js

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/hooks"
	"github.com/rfc1180/englessias/internal/lexicon"
	"github.com/rfc1180/englessias/internal/matcher"
)

func TestRussianGlossary(t *testing.T) {
	src := filepath.Join("..", "..", "docs", "ru", "slovar")
	groups, all, err := load(src)
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	t.Setenv("ENGLESSIAS_HOME", base)
	count, err := lexicon.ImportTSVText(all, base, "glossary")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := lexicon.Load(base, true)
	if err != nil || len(entries) != count {
		t.Fatalf("import: %d vs %d, %v", len(entries), count, err)
	}
	cfg := config.DefaultConfig()
	together := matcher.New(entries, cfg.Languages)
	n := 0
	verify := func(m *matcher.Matcher, phrase string, expected []string, ref string) {
		t.Helper()
		r := hooks.ResolvePromptStateless(phrase, m, cfg.MaxHintsPerPrompt, cfg.MaxHintChars)
		if !slices.Equal(r.MatchedTerms, expected) || !strings.Contains(r.AdditionalContext, ref) {
			t.Errorf("%q: got %v, want %v with %s", phrase, r.MatchedTerms, expected, ref)
		}
	}
	dest := t.TempDir()
	for _, g := range groups {
		single := matcher.New(g.Entries, cfg.Languages)
		for _, e := range g.Entries {
			for _, word := range append([]string{e.Term}, e.Aliases...) {
				for _, m := range []*matcher.Matcher{single, together} {
					verify(m, "Открой "+word, []string{e.Term}, e.Ref)
				}
				n++
			}
		}
		b, err := os.ReadFile(filepath.Join(src, g.ID+".tsv"))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dest, g.ID+".tsv"), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cases, err := os.ReadFile(filepath.Join(src, "checks.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(cases)), "\n") {
		name, phrase, ok := strings.Cut(strings.TrimSpace(line), "|")
		if !ok || phrase == "" {
			t.Fatal(line)
		}
		var want []string
		if name != "-" {
			want = []string{name}
		}
		verify(together, phrase, want, "")
		n++
	}
	t.Logf("%d terms, %d test phrases", count, n)
	if err := build(dest); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"index.html", "glossary.md", "vocab.txt", "ru-it.tsv"} {
		data, err := os.ReadFile(filepath.Join(dest, file))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if !strings.Contains(string(data), e.Term) {
				t.Errorf("%s omits %s", file, e.Term)
			}
		}
	}
}
