package audit

import (
	"errors"
	"os"
	"slices"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/hooks"
	"github.com/rfc1180/englessias/internal/lexicon"
	"github.com/rfc1180/englessias/internal/matcher"
)

// Replay compares two complete glossaries under the same local hint limits.
// ResolvePromptStateless never writes receipts, metrics or memory.
type Replay struct {
	before, after      *matcher.Matcher
	maxHints, maxChars int
}

func NewReplay(before, after string, cfg config.Config) (*Replay, error) {
	load := func(path string) (*matcher.Matcher, error) {
		path = config.ExpandHome(path)
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() {
			return nil, errors.New("expected a readable glossary file")
		}
		rows, err := lexicon.ParseFile(path)
		if err != nil || len(rows) == 0 {
			return nil, errors.New("expected a nonempty glossary")
		}
		return matcher.New(rows, cfg.Languages), nil
	}
	old, err := load(before)
	if err != nil {
		return nil, err
	}
	next, err := load(after)
	if err != nil {
		return nil, err
	}
	return &Replay{old, next, cfg.MaxHintsPerPrompt, cfg.MaxHintChars}, nil
}

type ReplayReport struct {
	Prompts      int             `json:"prompts"`
	Changed      int             `json:"changed_prompts"`
	Added        int             `json:"prompts_with_additions"`
	Removed      int             `json:"prompts_with_removals"`
	AddedTerms   map[string]int  `json:"added_terms,omitempty"`
	RemovedTerms map[string]int  `json:"removed_terms,omitempty"`
	Examples     []ReplayExample `json:"examples,omitempty"`
}

// Use local session and turn references for review. No prompt, definition
// or filesystem reference is copied into a replay example.
type ReplayExample struct {
	Source    string   `json:"source"`
	SessionID string   `json:"session_id"`
	Turn      int      `json:"turn"`
	Before    []string `json:"before"`
	After     []string `json:"after"`
}

const maxReplayExamples = 50

func (r *Replay) compare(chat *ChatTurn, redact bool) *ReplayReport {
	rep := &ReplayReport{AddedTerms: map[string]int{}, RemovedTerms: map[string]int{}}
	for i, prompt := range chat.UserMessages {
		rep.Prompts++
		a := hooks.ResolvePromptStateless(prompt, r.before, r.maxHints, r.maxChars)
		b := hooks.ResolvePromptStateless(prompt, r.after, r.maxHints, r.maxChars)
		if a.AdditionalContext == b.AdditionalContext {
			continue
		}
		rep.Changed++
		if countDifference(rep.AddedTerms, b.MatchedTerms, a.MatchedTerms) {
			rep.Added++
		}
		if countDifference(rep.RemovedTerms, a.MatchedTerms, b.MatchedTerms) {
			rep.Removed++
		}
		if !redact && len(rep.Examples) < maxReplayExamples {
			rep.Examples = append(rep.Examples, ReplayExample{chat.App, chat.SessionID, i + 1, a.MatchedTerms, b.MatchedTerms})
		}
	}
	return rep
}

func countDifference(dst map[string]int, names, other []string) bool {
	changed := false
	for i, name := range names {
		if !slices.Contains(other, name) && !slices.Contains(names[:i], name) {
			dst[name]++
			changed = true
		}
	}
	return changed
}

func (rep *ReplayReport) merge(other *ReplayReport) {
	rep.Prompts += other.Prompts
	rep.Changed += other.Changed
	rep.Added += other.Added
	rep.Removed += other.Removed
	for name, n := range other.AddedTerms {
		rep.AddedTerms[name] += n
	}
	for name, n := range other.RemovedTerms {
		rep.RemovedTerms[name] += n
	}
	n := min(len(other.Examples), maxReplayExamples-len(rep.Examples))
	rep.Examples = append(rep.Examples, other.Examples[:n]...)
}
