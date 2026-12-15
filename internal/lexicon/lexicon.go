// Package lexicon manages personal lexicon persistence (JSON/TSV), export/import,
// inline correction parsing, and opt-in chat memory commands.
package lexicon

import (
	"cmp"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/linguistics"
	"github.com/rfc1180/englessias/internal/privacy"
)

//go:embed demo_lexicon.tsv
var demoTSV string

// DemoTSV returns the embedded starter RU+EN tech lexicon.
func DemoTSV() string { return demoTSV }

// TermEntry represents a single canonical term with aliases and optional homonym context guards.
type TermEntry struct {
	Term    string   `json:"term"`
	Meaning string   `json:"meaning"`
	Aliases []string `json:"aliases"`
	When    []string `json:"when,omitempty"`
	NotWhen []string `json:"not_when,omitempty"`
	Ref     string   `json:"ref,omitempty"`
	Kind    string   `json:"kind,omitempty"`
	Lang    string   `json:"lang,omitempty"`
	Notes   string   `json:"notes,omitempty"`
	Source  string   `json:"source,omitempty"`
}

// NormalizeKind validates and normalizes an entry kind ("", "term", "phrase", or "ref").
func NormalizeKind(raw string) (string, error) {
	k := strings.ToLower(strings.TrimSpace(raw))
	switch k {
	case "", "term", "phrase", "ref":
		return k, nil
	default:
		return "", fmt.Errorf("invalid kind %q: use term, phrase, or ref", raw)
	}
}

// EffectiveKind returns the canonical kind for an entry, treating empty as "term".
func EffectiveKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "phrase":
		return "phrase"
	case "ref":
		return "ref"
	default:
		return "term"
	}
}

const maxRefRunes = 240

var secretQueryKeys = linguistics.WordSet("token key secret password passwd pwd api_key apikey access_token auth_token private_token")

// IsRemoteRef reports whether ref is a supported remote URL or Git/SSH URI.
func IsRemoteRef(ref string) bool {
	low := strings.ToLower(strings.TrimSpace(ref))
	return strings.HasPrefix(low, "https://") ||
		strings.HasPrefix(low, "http://") ||
		strings.HasPrefix(low, "ssh://") ||
		strings.HasPrefix(low, "git@")
}

func hasSecretQueryParam(rawQuery string) bool {
	if rawQuery == "" {
		return false
	}
	for _, part := range strings.Split(rawQuery, "&") {
		if part == "" {
			continue
		}
		k, _, _ := strings.Cut(part, "=")
		if decoded, err := url.QueryUnescape(k); err == nil {
			k = decoded
		}
		kl := strings.ToLower(strings.TrimSpace(k))
		if secretQueryKeys[kl] || strings.HasSuffix(kl, "_token") || strings.HasSuffix(kl, "_key") || strings.HasSuffix(kl, "_secret") || strings.HasSuffix(kl, "_password") {
			return true
		}
	}
	return false
}

// ValidateRef validates and trims a canonical source-of-truth ref pointer
// (local file/dir path, http(s) URL, or git@/ssh:// repo URI).
func ValidateRef(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if strings.ContainsFunc(s, unicode.IsControl) {
		return "", errors.New("ref must not contain control characters or newlines")
	}
	if utf8.RuneCountInString(s) > maxRefRunes {
		return "", fmt.Errorf("ref exceeds max length (%d chars)", maxRefRunes)
	}
	privacyTarget := s
	low := strings.ToLower(s)
	switch {
	case strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "ssh://"):
		if strings.ContainsAny(s, " \t") {
			return "", errors.New("ref URL must not contain whitespace")
		}
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return "", errors.New("invalid ref URL")
		}
		if u.User != nil {
			_, hasPass := u.User.Password()
			if hasPass || !strings.HasPrefix(low, "ssh://") {
				return "", errors.New("ref URL must not contain embedded credentials")
			}
			// Safe passwordless ssh://user@host/repo — strip user@ so git@host isn't flagged as an email.
			if idx := strings.Index(s, "@"); idx > 0 {
				privacyTarget = s[:strings.Index(s, "://")+3] + s[idx+1:]
			}
		}
		if hasSecretQueryParam(u.RawQuery) || hasSecretQueryParam(u.Fragment) {
			return "", errors.New("ref URL must not contain secret query parameters")
		}
	case strings.HasPrefix(low, "git@"):
		if strings.ContainsAny(s, " \t") {
			return "", errors.New("ref URI must not contain whitespace")
		}
		_, rest, ok := strings.Cut(s, "@")
		if !ok || !strings.Contains(rest, ":") {
			return "", errors.New("invalid git@ ref URI")
		}
		if _, q, ok := strings.Cut(s, "?"); ok && hasSecretQueryParam(q) {
			return "", errors.New("ref URI must not contain secret query parameters")
		}
		privacyTarget = rest
	default:
		// Reject credentialed git:pass@... or other user:pass@ remote URIs
		if at := strings.IndexByte(s, '@'); at > 0 && strings.ContainsRune(s[:at], ':') && !strings.ContainsAny(s[:at], `/\`) {
			return "", errors.New("ref must not contain embedded credentials")
		}
	}
	if privacy.ContainsSensitiveData(privacyTarget) {
		return "", errors.New("refusing to store sensitive data in ref")
	}
	return s, nil
}

func cleanRef(raw string) string {
	s, err := ValidateRef(raw)
	if err != nil {
		return ""
	}
	return s
}

type lexiconFile struct {
	Version int         `json:"version"`
	Entries []TermEntry `json:"entries"`
}

// Path returns the path to lexicon.json inside base (or $ENGLESSIAS_HOME / ~/.englessias).
func Path(base string) string { return filepath.Join(config.ResolveBase(base), "lexicon.json") }

func cleanOneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func cleanSlice(in []string, lower bool) []string {
	out, seen := make([]string, 0, len(in)), make(map[string]bool, len(in))
	for _, s := range in {
		if s = cleanOneLine(s); s == "" {
			continue
		}
		if lower {
			s = strings.ToLower(s)
		}
		if !seen[s] {
			seen[s], out = true, append(out, s)
		}
	}
	return out
}

func sanitizeEntry(e TermEntry) TermEntry {
	e.Term, e.Meaning = cleanOneLine(e.Term), cleanOneLine(e.Meaning)
	e.Aliases, e.When, e.NotWhen = cleanSlice(e.Aliases, false), cleanSlice(e.When, true), cleanSlice(e.NotWhen, true)
	e.Ref = cleanRef(e.Ref)
	if k, err := NormalizeKind(e.Kind); err == nil {
		e.Kind = k
	} else {
		e.Kind = ""
	}
	e.Lang, e.Notes, e.Source = cleanOneLine(e.Lang), cleanOneLine(e.Notes), cleanOneLine(e.Source)
	return e
}

// Load reads lexicon.json. When strict is true, corrupt JSON returns an error instead of empty slice.
func Load(base string, strict bool) ([]TermEntry, error) {
	p := Path(base)
	raw, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || !strict {
			return nil, nil
		}
		return nil, fmt.Errorf("failed reading lexicon %s: %w", p, err)
	}
	entries, err := ParseJSON(string(raw), "manual")
	if err != nil && strict {
		return nil, fmt.Errorf("corrupt lexicon file %s: %w", p, err)
	}
	return entries, nil
}

// Save atomically writes entries to lexicon.json with 0600 permissions.
func Save(entries []TermEntry, base string) (string, error) {
	root, err := config.EnsureDataDir(base)
	if err != nil {
		return "", err
	}
	clean := make([]TermEntry, 0, len(entries))
	for _, e := range entries {
		if e = sanitizeEntry(e); e.Term != "" && e.Meaning != "" {
			if e.Source == "manual" {
				e.Source = ""
			}
			clean = append(clean, e)
		}
	}
	p := filepath.Join(root, "lexicon.json")
	return p, config.AtomicWriteJSON(p, lexiconFile{Version: 1, Entries: clean})
}

func withLockedLexicon(base string, fn func(*[]TermEntry) (bool, error)) error {
	root, err := config.EnsureDataDir(base)
	if err != nil {
		return err
	}
	return config.WithFileLock(filepath.Join(root, ".lexicon.lock"), func() error {
		entries, err := Load(root, true)
		if err != nil {
			return err
		}
		if save, err := fn(&entries); err != nil || !save {
			return err
		}
		_, err = Save(entries, root)
		return err
	})
}

func upsertInMemory(entries *[]TermEntry, item TermEntry) (TermEntry, error) {
	validRef, err := ValidateRef(item.Ref)
	if err != nil {
		return TermEntry{}, err
	}
	validKind, err := NormalizeKind(item.Kind)
	if err != nil {
		return TermEntry{}, err
	}
	item.Ref, item.Kind = validRef, validKind
	item = sanitizeEntry(item)
	if item.Term == "" || item.Meaning == "" {
		return TermEntry{}, errors.New("term and meaning must be non-empty")
	}
	for _, list := range [][]string{{item.Term, item.Meaning, item.Notes, item.Lang, item.Source}, item.Aliases, item.When, item.NotWhen} {
		for _, v := range list {
			if privacy.ContainsSensitiveData(v) {
				return TermEntry{}, errors.New("refusing to store sensitive data in lexicon")
			}
		}
	}
	normKey := linguistics.NormalizeText(item.Term)
	for i := range *entries {
		if linguistics.NormalizeText((*entries)[i].Term) != normKey {
			continue
		}
		ex := &(*entries)[i]
		ex.Meaning = item.Meaning
		seen := make(map[string]bool, len(ex.Aliases))
		for _, a := range ex.Aliases {
			seen[linguistics.NormalizeText(a)] = true
		}
		for _, a := range item.Aliases {
			if na := linguistics.NormalizeText(a); !seen[na] {
				ex.Aliases, seen[na] = append(ex.Aliases, a), true
			}
		}
		if len(item.When) > 0 {
			ex.When = cleanSlice(append(ex.When, item.When...), true)
		}
		if len(item.NotWhen) > 0 {
			ex.NotWhen = cleanSlice(append(ex.NotWhen, item.NotWhen...), true)
		}
		ex.Ref = cmp.Or(item.Ref, ex.Ref)
		ex.Kind = cmp.Or(item.Kind, ex.Kind)
		ex.Lang, ex.Notes = cmp.Or(item.Lang, ex.Lang), cmp.Or(item.Notes, ex.Notes)
		return *ex, nil
	}
	item.Source = cmp.Or(item.Source, "manual")
	*entries = append(*entries, item)
	return item, nil
}

// RememberOptions holds optional metadata for RememberWithOptions.
type RememberOptions struct {
	Aliases []string
	When    []string
	NotWhen []string
	Ref     string
	Kind    string
	Lang    string
	Notes   string
	Source  string
}

// RememberWithOptions adds or updates a term entry with optional aliases, context guards, kind, and ref pointer.
func RememberWithOptions(term, meaning string, opts RememberOptions, base string) (TermEntry, error) {
	var saved TermEntry
	err := withLockedLexicon(base, func(entries *[]TermEntry) (bool, error) {
		var err error
		saved, err = upsertInMemory(entries, TermEntry{
			Term: term, Meaning: meaning,
			Aliases: opts.Aliases, When: opts.When, NotWhen: opts.NotWhen,
			Ref: opts.Ref, Kind: opts.Kind, Lang: opts.Lang, Notes: opts.Notes, Source: opts.Source,
		})
		return err == nil, err
	})
	return saved, err
}

// Remember adds or updates a term entry under an advisory file lock with strict load and privacy checks.
func Remember(term, meaning string, aliases, when, notWhen []string, source, base string) (TermEntry, error) {
	return RememberWithOptions(term, meaning, RememberOptions{
		Aliases: aliases, When: when, NotWhen: notWhen, Source: source,
	}, base)
}

// Forget removes a matching term or alias from lexicon.json under file lock.
func Forget(termOrAlias, base string) (bool, error) {
	key, changed := linguistics.NormalizeText(strings.TrimSpace(termOrAlias)), false
	err := withLockedLexicon(base, func(entries *[]TermEntry) (bool, error) {
		kept := make([]TermEntry, 0, len(*entries))
		for _, e := range *entries {
			if linguistics.NormalizeText(e.Term) == key {
				changed = true
				continue
			}
			newAl := e.Aliases[:0]
			for _, a := range e.Aliases {
				if linguistics.NormalizeText(a) == key {
					changed = true
				} else {
					newAl = append(newAl, a)
				}
			}
			e.Aliases = newAl
			kept = append(kept, e)
		}
		*entries = kept
		return changed, nil
	})
	return changed, err
}

var (
	headerTermWords    = linguistics.WordSet("term термин word слово")
	headerAliasesWords = linguistics.WordSet("aliases alias алиасы алиас синонимы")
	headerMeaningWords = linguistics.WordSet("meaning definition description значение смысл описание")
	headerContextWords = linguistics.WordSet("context guards guard контекст гарды")
	headerWhenWords    = linguistics.WordSet("when only_when include")
	headerNotWhenWords = linguistics.WordSet("not_when not-when not notwhen exclude")
	headerRefWords     = linguistics.WordSet("ref path doc file ссылка файл путь")
	headerKindWords    = linguistics.WordSet("kind type category вид тип категория")
	headerNotesWords   = linguistics.WordSet("notes note примечание")
	headerLangWords    = linguistics.WordSet("lang language язык")
)

type colMap struct {
	term, aliases, meaning, context, when, notWhen, ref, kind, notes, lang int
}

func parseHeaderMap(cols []string) (colMap, bool) {
	cm := colMap{term: -1, aliases: -1, meaning: -1, context: -1, when: -1, notWhen: -1, ref: -1, kind: -1, notes: -1, lang: -1}
	for i, raw := range cols {
		h := strings.ToLower(strings.TrimSpace(raw))
		if i == 0 {
			h = strings.TrimSpace(strings.TrimPrefix(h, "#"))
		}
		switch {
		case headerTermWords[h] && cm.term < 0:
			cm.term = i
		case headerAliasesWords[h] && cm.aliases < 0:
			cm.aliases = i
		case headerMeaningWords[h] && cm.meaning < 0:
			cm.meaning = i
		case headerContextWords[h] && cm.context < 0:
			cm.context = i
		case headerWhenWords[h] && cm.when < 0:
			cm.when = i
		case headerNotWhenWords[h] && cm.notWhen < 0:
			cm.notWhen = i
		case headerRefWords[h] && cm.ref < 0:
			cm.ref = i
		case headerKindWords[h] && cm.kind < 0:
			cm.kind = i
		case headerNotesWords[h] && cm.notes < 0:
			cm.notes = i
		case headerLangWords[h] && cm.lang < 0:
			cm.lang = i
		}
	}
	return cm, cm.term >= 0 && cm.meaning >= 0
}

func isMarkdownSeparatorRow(cells []string) bool {
	hasDash := false
	for _, c := range cells {
		if s := strings.TrimSpace(c); s != "" {
			if strings.ContainsFunc(s, func(r rune) bool { return r != '-' && r != ':' && r != ' ' }) {
				return false
			}
			hasDash = hasDash || strings.ContainsRune(s, '-')
		}
	}
	return hasDash
}

func trimBackticks(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '`' && s[len(s)-1] == '`' {
		return strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

func entryFromColumns(cols []string, cmap *colMap, source string) (TermEntry, bool) {
	if len(cols) < 2 {
		return TermEntry{}, false
	}
	getCol := func(idx int) string {
		if idx >= 0 && idx < len(cols) {
			return strings.TrimSpace(cols[idx])
		}
		return ""
	}
	var term, meaning, aliasesRaw, ctxRaw, whenRaw, notWhenRaw, refRaw, kindRaw, notesRaw, langRaw string
	switch {
	case len(cols) == 2:
		term, meaning = strings.TrimSpace(cols[0]), strings.TrimSpace(cols[1])
	case cmap != nil && cmap.term < len(cols) && cmap.meaning < len(cols):
		term, meaning = getCol(cmap.term), getCol(cmap.meaning)
		aliasesRaw, ctxRaw = getCol(cmap.aliases), getCol(cmap.context)
		whenRaw, notWhenRaw = getCol(cmap.when), getCol(cmap.notWhen)
		refRaw, kindRaw, notesRaw, langRaw = getCol(cmap.ref), getCol(cmap.kind), getCol(cmap.notes), getCol(cmap.lang)
		if cmap.ref < 0 && len(cols) >= 5 && cmap.kind != 4 && cmap.notes != 4 && cmap.lang != 4 && cmap.notWhen != 4 && cmap.when != 4 {
			refRaw = getCol(4)
		}
	default:
		term, aliasesRaw, meaning = strings.TrimSpace(cols[0]), cols[1], strings.TrimSpace(cols[2])
		switch len(cols) {
		case 4:
			ctxRaw = cols[3]
		case 5:
			ctxRaw, refRaw = cols[3], strings.TrimSpace(cols[4])
		default:
			if len(cols) >= 6 {
				c3, c4 := strings.TrimSpace(cols[3]), strings.TrimSpace(cols[4])
				if strings.Contains(c3, "when:") || strings.Contains(c3, "not:") {
					ctxRaw = c3
					if strings.Contains(c4, "when:") || strings.Contains(c4, "not:") {
						ctxRaw += ";" + c4
					}
				} else {
					whenRaw, notWhenRaw = c3, c4
				}
				refRaw = strings.TrimSpace(cols[5])
			}
		}
	}
	if term == "" || meaning == "" || (headerTermWords[strings.ToLower(term)] && headerMeaningWords[strings.ToLower(meaning)]) {
		return TermEntry{}, false
	}
	var when, notWhen, aliases []string
	for _, chunk := range strings.Split(ctxRaw, ";") {
		chunk = strings.TrimSpace(chunk)
		if rest, ok := strings.CutPrefix(chunk, "when:"); ok {
			when = append(when, strings.Split(rest, ",")...)
		} else if rest, ok := strings.CutPrefix(chunk, "not:"); ok {
			notWhen = append(notWhen, strings.Split(rest, ",")...)
		}
	}
	if whenRaw != "" {
		when = append(when, strings.Split(strings.TrimPrefix(whenRaw, "when:"), ",")...)
	}
	if notWhenRaw != "" {
		notWhenRaw = strings.TrimPrefix(strings.TrimPrefix(notWhenRaw, "not_when:"), "not:")
		notWhen = append(notWhen, strings.Split(notWhenRaw, ",")...)
	}
	if strings.TrimSpace(aliasesRaw) != "" {
		aliases = strings.Split(aliasesRaw, ",")
	}
	return sanitizeEntry(TermEntry{
		Term: term, Meaning: meaning, Aliases: aliases, When: when, NotWhen: notWhen,
		Ref: trimBackticks(refRaw), Kind: trimBackticks(kindRaw), Notes: notesRaw, Lang: langRaw, Source: source,
	}), true
}

// ParseTSV parses tab- or pipe-separated lexicon lines (including Markdown tables and 2-column rows) without saving.
func ParseTSV(text, source string) []TermEntry {
	var parsed []TermEntry
	var cmap *colMap
	cmapSep := ""
	for _, rawLine := range strings.Split(strings.TrimPrefix(text, "\uFEFF"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			commentBody := strings.TrimSpace(strings.TrimPrefix(line, "#"))
			if strings.Contains(commentBody, "\t") {
				if cm, ok := parseHeaderMap(strings.Split(commentBody, "\t")); ok {
					cmap, cmapSep = &cm, "\t"
				}
			}
			continue
		}
		sep := "\t"
		if !strings.Contains(line, "\t") {
			if !strings.Contains(line, "|") {
				continue
			}
			sep, line = "|", strings.TrimSuffix(strings.TrimPrefix(line, "|"), "|")
		}
		parts := strings.Split(line, sep)
		if sep == "|" && isMarkdownSeparatorRow(parts) {
			continue
		}
		if cm, ok := parseHeaderMap(parts); ok {
			cmap, cmapSep = &cm, sep
			continue
		}
		activeMap := cmap
		if cmapSep != sep {
			activeMap = nil
		}
		if entry, ok := entryFromColumns(parts, activeMap, source); ok {
			parsed = append(parsed, entry)
		}
	}
	return parsed
}

// ParseCSV parses comma-separated lexicon rows (with optional header mapping for ref/path/doc/file) without saving.
func ParseCSV(text, source string) ([]TermEntry, error) {
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(text, "\uFEFF")))
	r.FieldsPerRecord, r.Comment, r.TrimLeadingSpace = -1, '#', true
	rows, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	var parsed []TermEntry
	var cmap *colMap
	for _, row := range rows {
		if cm, ok := parseHeaderMap(row); ok {
			cmap = &cm
			continue
		}
		if entry, ok := entryFromColumns(row, cmap, source); ok {
			parsed = append(parsed, entry)
		}
	}
	return parsed, nil
}

// ParseJSON parses JSON lexicon text (either {"entries":[...]} or a top-level list).
func ParseJSON(text, defaultSource string) ([]TermEntry, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, errors.New("empty JSON")
	}
	type rawEntry struct {
		TermEntry
		Not  []string `json:"not"`
		Path string   `json:"path"`
		Doc  string   `json:"doc"`
		File string   `json:"file"`
		Type string   `json:"type"`
	}
	var rawItems []rawEntry
	switch trimmed[0] {
	case '[':
		if err := json.Unmarshal([]byte(trimmed), &rawItems); err != nil {
			return nil, err
		}
	case '{':
		var wrap struct {
			Entries json.RawMessage `json:"entries"`
		}
		if err := json.Unmarshal([]byte(trimmed), &wrap); err != nil {
			return nil, err
		}
		if len(wrap.Entries) == 0 || json.Unmarshal(wrap.Entries, &rawItems) != nil {
			return nil, errors.New("expected top-level 'entries' list")
		}
	default:
		return nil, errors.New("expected JSON object or list")
	}
	out := make([]TermEntry, 0, len(rawItems))
	for _, r := range rawItems {
		e := r.TermEntry
		e.Ref = cmp.Or(e.Ref, r.Path, r.Doc, r.File)
		e.Kind = cmp.Or(e.Kind, r.Type)
		e.Source, e.NotWhen = cmp.Or(e.Source, defaultSource), append(e.NotWhen, r.Not...)
		if e = sanitizeEntry(e); e.Term != "" && e.Meaning != "" {
			out = append(out, e)
		}
	}
	return out, nil
}

func importEntries(parsed []TermEntry, base string) (int, error) {
	if len(parsed) == 0 {
		return 0, nil
	}
	added := 0
	err := withLockedLexicon(base, func(entries *[]TermEntry) (bool, error) {
		for _, item := range parsed {
			if _, err := upsertInMemory(entries, item); err != nil {
				return false, err
			}
			added++
		}
		return true, nil
	})
	return added, err
}

// ImportTSVText imports tab- or pipe-separated lexicon entries in a single atomic save.
func ImportTSVText(text, base, source string) (int, error) {
	return importEntries(ParseTSV(text, cmp.Or(source, "import")), base)
}

// ImportJSONText imports JSON lexicon entries in a single atomic save.
func ImportJSONText(text, base, source string) (int, error) {
	parsed, err := ParseJSON(text, cmp.Or(source, "import"))
	if err != nil {
		return 0, fmt.Errorf("invalid JSON import: %w", err)
	}
	return importEntries(parsed, base)
}

// ImportCSVText imports CSV lexicon entries in a single atomic save.
func ImportCSVText(text, base, source string) (int, error) {
	parsed, err := ParseCSV(text, cmp.Or(source, "import"))
	if err != nil {
		return 0, fmt.Errorf("invalid CSV import: %w", err)
	}
	return importEntries(parsed, base)
}

func looksLikeCSV(text string) bool {
	if strings.ContainsAny(text, "\t|") {
		return false
	}
	for _, rawLine := range strings.Split(text, "\n") {
		if line := strings.TrimSpace(rawLine); line != "" && !strings.HasPrefix(line, "#") {
			return strings.Contains(line, ",")
		}
	}
	return false
}

// ImportText auto-detects JSON, CSV (by extension or content), or TSV/pipe/Markdown text and imports into lexicon.json.
func ImportText(text, ext, base, source string) (int, error) {
	text = strings.TrimPrefix(text, "\uFEFF")
	trimmed := strings.TrimLeftFunc(text, unicode.IsSpace)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") || strings.EqualFold(ext, ".json") {
		return ImportJSONText(text, base, source)
	}
	if strings.EqualFold(ext, ".csv") || (ext == "" && looksLikeCSV(trimmed)) {
		return ImportCSVText(text, base, source)
	}
	return ImportTSVText(text, base, source)
}

// ImportReader reads UTF-8 lexicon data from r (e.g. stdin, capped at 16 MB) and imports it into lexicon.json.
func ImportReader(r io.Reader, ext, base, source string) (int, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 16<<20))
	if err != nil {
		return 0, err
	}
	return ImportText(string(raw), ext, base, source)
}

// ParseFile reads and parses a JSON, CSV, or TSV/pipe/Markdown lexicon file read-only without saving.
func ParseFile(filePath string) ([]TermEntry, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	text := strings.TrimPrefix(string(raw), "\uFEFF")
	ext := filepath.Ext(filePath)
	trimmed := strings.TrimLeftFunc(text, unicode.IsSpace)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") || strings.EqualFold(ext, ".json") {
		return ParseJSON(text, "file")
	}
	if strings.EqualFold(ext, ".csv") || (ext == "" && looksLikeCSV(trimmed)) {
		return ParseCSV(text, "file")
	}
	return ParseTSV(text, "file"), nil
}

// ImportFile auto-detects JSON, CSV, or TSV/pipe/Markdown file and imports into lexicon.json.
func ImportFile(filePath, base, source string) (int, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return 0, err
	}
	return ImportText(string(raw), filepath.Ext(filePath), base, source)
}

var tsvRepl = strings.NewReplacer("\t", " ", "\r", " ", "\n", " ")

func tsvCell(s string) string { return strings.Join(strings.Fields(tsvRepl.Replace(s)), " ") }

func joinCells(items []string, sep string) string {
	out := make([]string, len(items))
	for i, s := range items {
		out[i] = tsvCell(s)
	}
	return strings.Join(out, sep)
}

// ExportOptions configures ExportWithOptions.
type ExportOptions struct {
	Format     string
	OutputPath string
	Base       string
	Kind       string // "" (format default), "all", "term", "phrase", or "ref"
}

// Export renders lexicon entries as json, lossless tsv (with when:/not:), vocab-txt, or rules-md.
func Export(format, outputPath, base string) (string, error) {
	return ExportWithOptions(ExportOptions{Format: format, OutputPath: outputPath, Base: base})
}

func filterEntriesByKind(entries []TermEntry, format, kindFilter string) ([]TermEntry, error) {
	kf := strings.ToLower(strings.TrimSpace(kindFilter))
	switch kf {
	case "", "all", "term", "phrase", "ref":
	default:
		return nil, fmt.Errorf("invalid kind filter %q: use term, phrase, ref, or all", kindFilter)
	}
	if kf == "all" || (kf == "" && format != "vocab-txt") {
		return entries, nil
	}
	out := make([]TermEntry, 0, len(entries))
	for _, e := range entries {
		ek := EffectiveKind(e.Kind)
		if kf == "" {
			// Default vocab-txt excludes conversational phrases so they never pollute dictation vocabularies.
			if ek == "term" || ek == "ref" {
				out = append(out, e)
			}
		} else if ek == kf {
			out = append(out, e)
		}
	}
	return out, nil
}

// ExportWithOptions renders lexicon entries with optional Kind filtering.
func ExportWithOptions(opts ExportOptions) (string, error) {
	entries, err := Load(opts.Base, true)
	if err != nil {
		return "", err
	}
	format := strings.ToLower(strings.TrimSpace(opts.Format))
	entries, err = filterEntriesByKind(entries, format, opts.Kind)
	if err != nil {
		return "", err
	}
	var content string
	switch format {
	case "json":
		for i := range entries {
			if entries[i].Source == "manual" {
				entries[i].Source = ""
			}
		}
		data, err := json.MarshalIndent(lexiconFile{Version: 1, Entries: entries}, "", "  ")
		if err != nil {
			return "", err
		}
		content = string(data) + "\n"
	case "tsv":
		hasRef, hasKind := false, false
		for _, e := range entries {
			if e.Ref != "" {
				hasRef = true
			}
			if e.Kind != "" {
				hasKind = true
			}
		}
		header := "# Term\taliases\tMeaning\tcontext"
		if hasRef {
			header += "\tref"
		}
		if hasKind {
			header += "\tkind"
		}
		lines := []string{header}
		for _, e := range entries {
			var meta []string
			if len(e.When) > 0 {
				meta = append(meta, "when:"+joinCells(e.When, ","))
			}
			if len(e.NotWhen) > 0 {
				meta = append(meta, "not:"+joinCells(e.NotWhen, ","))
			}
			row := tsvCell(e.Term) + "\t" + joinCells(e.Aliases, ", ") + "\t" + tsvCell(e.Meaning)
			switch {
			case hasKind:
				row += "\t" + strings.Join(meta, ";")
				if hasRef {
					row += "\t" + tsvCell(e.Ref)
				}
				row += "\t" + tsvCell(e.Kind)
			case e.Ref != "":
				row += "\t" + strings.Join(meta, ";") + "\t" + tsvCell(e.Ref)
			case len(meta) > 0:
				row += "\t" + strings.Join(meta, ";")
			}
			lines = append(lines, row)
		}
		content = strings.Join(lines, "\n") + "\n"
	case "vocab-txt":
		var terms []string
		seen := make(map[string]bool, len(entries))
		for _, e := range entries {
			if e.Term != "" && !seen[e.Term] {
				seen[e.Term], terms = true, append(terms, e.Term)
			}
		}
		if len(terms) > 0 {
			content = strings.Join(terms, "\n") + "\n"
		}
	case "rules-md":
		lines := []string{"# User Term Glossary (englessias)", ""}
		for _, e := range entries {
			al, ref, kindTag, ctx := "", "", "", ""
			if len(e.Aliases) > 0 {
				al = " (`" + strings.Join(e.Aliases, "`, `") + "`)"
			}
			if e.Ref != "" {
				ref = " (`" + e.Ref + "`)"
			}
			if e.Kind != "" && e.Kind != "term" {
				kindTag = " [" + e.Kind + "]"
			}
			var guards []string
			if len(e.When) > 0 {
				guards = append(guards, "only near: "+strings.Join(e.When, ", "))
			}
			if len(e.NotWhen) > 0 {
				guards = append(guards, "ignore near: "+strings.Join(e.NotWhen, ", "))
			}
			if len(guards) > 0 {
				ctx = " *(" + strings.Join(guards, "; ") + ")*"
			}
			lines = append(lines, "- **"+e.Term+"**"+al+kindTag+" — "+e.Meaning+ref+ctx)
		}
		content = strings.Join(lines, "\n") + "\n"
	default:
		return "", fmt.Errorf("unsupported export format: %s. Use json, tsv, vocab-txt, or rules-md", opts.Format)
	}
	if outPath := config.ExpandHome(strings.TrimSpace(opts.OutputPath)); outPath != "" {
		if err := config.AtomicWriteFile(outPath, []byte(content), 0o600); err != nil {
			return "", err
		}
	}
	return content, nil
}

// ---- Opt-in chat memory commands (lazy-compiled RE2) ----

const trimEdgeChars = " .,;:!?\"'«»"

type cmdRegexSet struct {
	forget, remColon, remMean *regexp.Regexp
}

var (
	getCmdRe = sync.OnceValue(func() cmdRegexSet {
		return cmdRegexSet{
			forget:   regexp.MustCompile(`(?im)^\s*(?:убери\s+из\s+словаря|забудь\s+термин|забудь\s+слово|удали\s+из\s+словаря|forget\s+term|remove\s+from\s+lexicon)\s*:?\s*["«']?([^"»'\n.!?]{2,40}?)["»']?\s*$`),
			remColon: regexp.MustCompile(`(?im)^\s*(?:запомни|добавь\s+в\s+словарь|remember|add\s+to\s+lexicon)\s*:\s*["«']?([^"»'—–=\n]{2,40}?)["»']?\s*(?:—|–|->|=|\s-\s)\s*([^\n]{3,160})`),
			remMean:  regexp.MustCompile(`(?im)^\s*(?:когда\s+я\s+говорю|под)\s+["«']?([^"»'\n]{2,40}?)["»']?\s*,?\s*(?:я\s+)?имею\s+в\s+виду\s+([^\n]{3,160})`),
		}
	})
)

func cutSentence(s string) string {
	runes := []rune(strings.TrimSpace(s))
	for i, r := range runes {
		if (r == '.' || r == '!' || r == '?') && (i+1 >= len(runes) || unicode.IsSpace(runes[i+1])) {
			return strings.Trim(string(runes[:i]), trimEdgeChars)
		}
	}
	return strings.Trim(string(runes), trimEdgeChars)
}

// ParseChatMemoryCommand detects explicit start-of-line remember/forget commands.
func ParseChatMemoryCommand(text string) (action, alias, meaning string, ok bool) {
	if text == "" || privacy.IsOptOut(text) || privacy.ContainsSensitiveData(text) {
		return "", "", "", false
	}
	re := getCmdRe()
	if m := re.forget.FindStringSubmatch(text); len(m) >= 2 {
		if a := strings.Trim(m[1], trimEdgeChars); utf8.RuneCountInString(a) >= 2 && utf8.RuneCountInString(a) <= 40 {
			return "forget", a, "", true
		}
	}
	for _, r := range []*regexp.Regexp{re.remColon, re.remMean} {
		if m := r.FindStringSubmatch(text); len(m) >= 3 {
			a := strings.Trim(m[1], trimEdgeChars)
			if r == re.remMean && strings.HasSuffix(strings.ToLower(a), " я") {
				a = strings.Trim(a[:len(a)-len(" я")], trimEdgeChars)
			}
			mean := cutSentence(m[2])
			if al, ml := utf8.RuneCountInString(a), utf8.RuneCountInString(mean); al >= 2 && al <= 40 && ml >= 3 && ml <= 160 {
				return "remember", a, mean, true
			}
		}
	}
	return "", "", "", false
}
