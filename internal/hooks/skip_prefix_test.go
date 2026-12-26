package hooks

import (
	"testing"

	"github.com/rfc1180/englessias/internal/lexicon"
	"github.com/rfc1180/englessias/internal/matcher"
)

func TestHasSkipPrefix(t *testing.T) {
	pref := []string{"Ты редактор, который", " "}
	for prompt, want := range map[string]bool{
		"  ты редактор, который читает каналы":     true,
		"посмотри, что пишет ты редактор, который": false,
		"открой панель":                            false,
	} {
		if got := hasSkipPrefix(prompt, pref); got != want {
			t.Errorf("%q: got %v, want %v", prompt, got, want)
		}
	}
	if hasSkipPrefix("anything", nil) {
		t.Error("no prefixes must skip nothing")
	}
}

func TestStripServiceBlocksAndAutomatedPrefixes(t *testing.T) {
	m := matcher.New([]lexicon.TermEntry{
		{Term: "Docker", Meaning: "Containers", Aliases: []string{"докер"}},
		{Term: "Postgres", Meaning: "Database", Aliases: []string{"постгрес"}},
	}, []string{"ru", "en"})

	// Embedded XML reminder mentioning Docker must not fire when the real prompt only mentions Postgres.
	prompt := "<system-reminder>Use docker carefully</system-reminder>\nпроверь постгрес\n<local-command-stdout>docker ps</local-command-stdout>"
	res := ResolvePromptStateless(prompt, m, 3, 650)
	if len(res.MatchedTerms) != 1 || res.MatchedTerms[0] != "Postgres" {
		t.Fatalf("expected only Postgres after stripping service blocks, got %+v", res.MatchedTerms)
	}

	// Continuation & wrapper system prefixes must fast-skip via ShouldSkipHook.
	for _, sysPrompt := range []string{
		"[SYSTEM NOTIFICATION - NOT USER INPUT] check docker",
		"[Request interrupted by user for tool use]",
		"This session is being continued from a previous conversation that ran out of context. Check docker.",
		"Base directory for this skill: /tmp/demo\ncheck docker",
	} {
		if !ShouldSkipHook(map[string]any{"prompt": sysPrompt}) {
			t.Errorf("expected ShouldSkipHook=true for %q", sysPrompt)
		}
	}
}
