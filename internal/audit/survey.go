package audit

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/linguistics"
	"github.com/rfc1180/englessias/internal/privacy"
)

// SourceCoverage accounts for file matches, not people. One file has one
// outcome. PartialFiles and the record counters overlap the outcomes.
type SourceCoverage struct {
	SkippedAutoTurns int `json:"skipped_auto_turns"`
	LongUserMessages int `json:"long_user_messages"`
	Matched          int `json:"matched"`
	DuplicatePaths   int `json:"duplicate_paths"`
	OutsideWindow    int `json:"outside_window"`
	NotScanned       int `json:"not_scanned"`
	Accepted         int `json:"accepted"`
	Automated        int `json:"automated"`
	Synthetic        int `json:"synthetic"`
	NoPrompt         int `json:"no_prompt"`
	Unreadable       int `json:"unreadable"`
	UserMessages     int `json:"user_messages"`
	PartialFiles     int `json:"partial_files"`
	TruncatedFiles   int `json:"truncated_files"`
	TurnLimitedFiles int `json:"turn_limited_files"`
	OversizedLines   int `json:"oversized_lines"`
	InvalidLines     int `json:"invalid_lines"`
	EmptyPatterns    int `json:"empty_patterns"`
	DiscoveryErrors  int `json:"discovery_errors"`
}

type sourceCounts map[string]*SourceCoverage

func (counts sourceCounts) source(label string) *SourceCoverage {
	if counts[label] == nil {
		counts[label] = &SourceCoverage{}
	}
	return counts[label]
}

// Count only outcomes consumed by the ordered merge. A bounded run can
// prefetch files whose results will not be used.
func (s *SourceCoverage) record(info readInfo, messages int) {
	s.NotScanned--
	s.SkippedAutoTurns += info.SkippedAutoTurns
	s.LongUserMessages += info.LongUserMessages
	switch {
	case messages > 0:
		s.Accepted++
		s.UserMessages += messages
	case info.Unreadable:
		s.Unreadable++
	case info.Automated:
		s.Automated++
	case info.Synthetic:
		s.Synthetic++
	default:
		s.NoPrompt++
	}
	if info.Truncated || info.TurnLimit || info.OversizedLines > 0 || info.InvalidLines > 0 {
		s.PartialFiles++
	}
	if info.Truncated {
		s.TruncatedFiles++
	}
	if info.TurnLimit {
		s.TurnLimitedFiles++
	}
	s.OversizedLines += info.OversizedLines
	s.InvalidLines += info.InvalidLines
}

// CandidateCount is measured after eligibility and optional glossary filtering,
// before shortening a list for display. Different lists can overlap.
type CandidateCount struct {
	Eligible int `json:"eligible"`
	Returned int `json:"returned"`
}

func candidates[T any](counts map[string]CandidateCount, key string, items []T, maxItems int, all bool) []T {
	n := len(items)
	if !all && len(items) > maxItems {
		items = items[:maxItems]
	}
	counts[key] = CandidateCount{Eligible: n, Returned: len(items)}
	return items
}

func sessionCounts(sources map[int]string, ids map[int]bool) map[string]int {
	if sources == nil || len(ids) == 0 {
		return nil
	}
	counts := make(map[string]int)
	for id := range ids {
		counts[sources[id]]++
	}
	return counts
}

func (r AuditReport) incompleteRead() bool {
	matched := 0
	for _, s := range r.SourceCoverage {
		matched += s.Matched
		if s.NotScanned+s.Unreadable+s.PartialFiles+s.DiscoveryErrors > 0 {
			return true
		}
	}
	return matched == 0
}

// CoverageNotes is also used by the compact console and Markdown reports.
func (r AuditReport) CoverageNotes() []string {
	var notes []string
	for _, label := range sortedMapKeys(r.SourceCoverage) {
		s := r.SourceCoverage[label]
		if s.LongUserMessages > 0 {
			notes = append(notes, fmt.Sprintf("%s — %d long user messages analyzed only in part.", label, s.LongUserMessages))
		}
		if s.Unreadable+s.PartialFiles+s.NotScanned+s.EmptyPatterns+s.DiscoveryErrors > 0 || s.Accepted == 0 && s.Matched > s.OutsideWindow {
			notes = append(notes, fmt.Sprintf("%s — %d sessions, %d automated, %d synthetic, %d without a prompt, %d unreadable, %d partial, %d not scanned, %d empty patterns, %d discovery errors.", label, s.Accepted, s.Automated, s.Synthetic, s.NoPrompt, s.Unreadable, s.PartialFiles, s.NotScanned, s.EmptyPatterns, s.DiscoveryErrors))
		}
	}
	for _, c := range r.CandidateCounts {
		if c.Eligible > c.Returned {
			notes = append(notes, "Some ranked lists are shortened. Use --json --all-candidates to review all eligible rows.")
			break
		}
	}
	if r.CheckpointWarning != "" {
		notes = append(notes, r.CheckpointWarning)
	}
	return notes
}

// Inventory holds explicitly supplied names. Its entries are never copied
// into a glossary or used to change the ranking.
type Inventory map[string]bool

func inventoryKey(s string) string {
	return linguistics.NormalizeText(strings.Join(strings.Fields(s), " "))
}

// ReadInventory accepts a UTF-8 name per line, preserving punctuation.
func ReadInventory(path string) (Inventory, error) {
	const size = 4 << 20
	path = config.ExpandHome(path)
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > size {
		return nil, errors.New("inventory must be a readable regular file up to 4 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open inventory")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, size+1))
	if err != nil || len(raw) > size || !utf8.Valid(raw) {
		return nil, errors.New("cannot read inventory as UTF-8 up to 4 MiB")
	}
	names := make(Inventory)
	for i, line := range strings.Split(strings.TrimPrefix(string(raw), "\ufeff"), "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		if utf8.RuneCountInString(name) > 256 || strings.ContainsAny(name, "\t\x00\r") || privacy.ContainsSensitiveData(name) {
			return nil, fmt.Errorf("inventory line %d must contain one non-sensitive name up to 256 characters", i+1)
		}
		names[inventoryKey(name)] = true
	}
	if len(names) == 0 {
		return nil, errors.New("inventory has no names")
	}
	return names, nil
}

// InventoryMatch identifies one observed spelling in a ranked row. A
// cluster may have more sessions than the spelling that matched.
type InventoryMatch struct {
	List           string         `json:"list"`
	Rank           int            `json:"rank"`
	Name           string         `json:"name"`
	NameSessions   int            `json:"name_sessions"`
	Sessions       int            `json:"sessions"`
	SourceSessions map[string]int `json:"source_sessions"`
}

func (inv Inventory) matches(terms, acronyms []RecurringTermRecord, phrases []RecurringPhraseRecord, targets []SearchTargetRecord) []InventoryMatch {
	var out []InventoryMatch
	match := func(list string, i int, name string, exact, sessions int, bySource map[string]int) {
		if inv[inventoryKey(name)] {
			out = append(out, InventoryMatch{List: list, Rank: i + 1, Name: name, NameSessions: exact, Sessions: sessions, SourceSessions: bySource})
		}
	}
	termRows := func(list string, rows []RecurringTermRecord) {
		for i, row := range rows {
			if len(row.SpellingSessions) == 0 {
				match(list, i, row.Term, row.Sessions, row.Sessions, row.SourceSessions)
				continue
			}
			for _, name := range sortedMapKeys(row.SpellingSessions) {
				match(list, i, name, row.SpellingSessions[name], row.Sessions, row.SourceSessions)
			}
		}
	}
	termRows("top_recurring_terms", terms)
	termRows("top_recurring_acronyms", acronyms)
	for i, row := range phrases {
		match("top_recurring_phrases", i, row.Phrase, row.Sessions, row.Sessions, row.SourceSessions)
	}
	for i, row := range targets {
		match("recurring_search_targets", i, row.Target, row.Sessions, row.Sessions, row.SourceSessions)
	}
	return out
}
