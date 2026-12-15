package matcher_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/rfc1180/englessias/internal/lexicon"
	"github.com/rfc1180/englessias/internal/matcher"
)

func TestMatcherCacheHitInvalidateAndFailOpen(t *testing.T) {
	dir := t.TempDir()
	lexPath := filepath.Join(dir, "lexicon.json")
	cachePath := filepath.Join(dir, "matcher.cache")
	if err := os.WriteFile(lexPath, []byte(`{"version":1,"entries":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	entries := []lexicon.TermEntry{
		{Term: "Docker", Meaning: "Container runtime", Aliases: []string{"докер", "док"}, When: []string{"контейнер", "порт"}, Kind: "term"},
		{Term: "Git", Meaning: "Version control", Aliases: []string{"гит"}, Kind: "ref"},
		{Term: "PostgreSQL", Meaning: "Relational DB", Aliases: []string{"постгрес", "постгре"}, Kind: "phrase"},
	}

	loads := 0
	loader := func() ([]lexicon.TermEntry, error) {
		loads++
		return entries, nil
	}

	// 1. Cold build populates cache
	m1 := matcher.LoadOrBuild(lexPath, cachePath, []string{"ru", "en"}, loader)
	if loads != 1 {
		t.Fatalf("expected 1 load on cold build, got %d", loads)
	}
	fi, err := os.Stat(cachePath)
	if err != nil {
		t.Fatalf("cache file was not created: %v", err)
	}
	if !fi.Mode().IsRegular() {
		t.Fatalf("cache is not a regular file: %v", fi.Mode())
	}
	// Windows exposes the read-only attribute through the owner write bit.
	// The remaining Unix mode bits say nothing about the Windows ACL.
	if runtime.GOOS == "windows" {
		if fi.Mode().Perm()&0o200 == 0 {
			t.Error("expected a writable cache for subsequent updates")
		}
	} else if fi.Mode().Perm() != 0o600 {
		t.Errorf("expected cache mode 0600, got %04o", fi.Mode().Perm())
	}

	// 2. Warm load hits cache without calling loader
	m2 := matcher.LoadOrBuild(lexPath, cachePath, []string{"ru", "en"}, loader)
	if loads != 1 {
		t.Fatalf("expected cache hit (loads=1), got loads=%d", loads)
	}

	// 3. Matching parity across exact, stem, layout, split, and context guard
	for _, prompt := range []string{
		"посмотри пше статус",
		"подними докером на порту",
		"посмотри пост гре",
		"посмотри док",
	} {
		h1 := m1.MatchPrompt(prompt, 5)
		h2 := m2.MatchPrompt(prompt, 5)
		if len(h1) != len(h2) {
			t.Fatalf("parity mismatch on %q: cold=%d cached=%d", prompt, len(h1), len(h2))
		}
		for i := range h1 {
			if h1[i].Entry.Term != h2[i].Entry.Term || h1[i].MatchType != h2[i].MatchType || h1[i].Entry.Kind != h2[i].Entry.Kind {
				t.Errorf("hit %d mismatch on %q: cold=%+v cached=%+v", i, prompt, h1[i], h2[i])
			}
		}
	}

	// 4. Language change invalidates cache
	_ = matcher.LoadOrBuild(lexPath, cachePath, []string{"en"}, loader)
	if loads != 2 {
		t.Fatalf("expected cache miss on language change (loads=2), got %d", loads)
	}

	// 5. Lexicon mtime/size change invalidates cache
	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(lexPath, []byte(`{"version":1,"entries":[{}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = matcher.LoadOrBuild(lexPath, cachePath, []string{"en"}, loader)
	if loads != 3 {
		t.Fatalf("expected cache miss on lexicon change (loads=3), got %d", loads)
	}

	// 6. Corrupt cache fails open and rebuilds
	if err := os.WriteFile(cachePath, []byte("not-a-valid-gob"), 0o600); err != nil {
		t.Fatal(err)
	}
	m3 := matcher.LoadOrBuild(lexPath, cachePath, []string{"en"}, loader)
	if loads != 4 {
		t.Fatalf("expected rebuild on corrupt cache (loads=4), got %d", loads)
	}
	if len(m3.MatchPrompt("git status", 3)) == 0 {
		t.Errorf("expected rebuilt matcher to still resolve git")
	}
}
