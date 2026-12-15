package audit

import (
	"cmp"
	"encoding/json"
	"errors"
	"hash/fnv"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/lexicon"
	"github.com/rfc1180/englessias/internal/linguistics"
	"github.com/rfc1180/englessias/internal/privacy"
)

const (
	maxFullCorpusFiles    = 50_000
	maxCorrectionsOut     = 60
	maxPhraseWordsTurn    = 260
	maxSampleUtterances   = 600
	defaultControlCuesOut = 80
	maxControlCuesOut     = 150
)

// ScanState records the last incremental scan checkpoint in scan_state.json.
// Privacy guard: stores strictly numeric/timestamp metadata and zero prompt text or PII.
type ScanState struct {
	LastScanTS      float64 `json:"last_scan_ts"`
	UpdatedAt       string  `json:"updated_at"`
	SessionsScanned int     `json:"sessions_scanned"`
	SourcesCount    int     `json:"sources_count"`
}

// ScanStatePath returns the path to scan_state.json inside base (or default data dir).
func ScanStatePath(base string) string {
	return filepath.Join(config.ResolveBase(base), "scan_state.json")
}

// LoadScanState reads scan_state.json from base. Returns (state, exists, err).
func LoadScanState(base string) (ScanState, bool, error) {
	p := ScanStatePath(base)
	raw, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ScanState{}, false, nil
		}
		return ScanState{}, false, err
	}
	var st ScanState
	if err := json.Unmarshal(raw, &st); err != nil {
		return ScanState{}, false, err
	}
	return st, st.LastScanTS > 0, nil
}

// SaveScanState atomically writes scan_state.json with 0600 permissions.
func SaveScanState(state ScanState, base string) (string, error) {
	root, err := config.EnsureDataDir(base)
	if err != nil {
		return "", err
	}
	p := filepath.Join(root, "scan_state.json")
	err = config.WithFileLock(filepath.Join(root, ".scan.lock"), func() error {
		previous, ok, err := LoadScanState(root)
		if err != nil {
			return err
		}
		if ok && previous.LastScanTS > state.LastScanTS {
			return errors.New("a newer checkpoint is already saved")
		}
		return config.AtomicWriteJSON(p, state)
	})
	if err != nil {
		return "", err
	}
	return p, nil
}

// RecurringPhraseRecord tracks a recurring 2-3 word user phrase across distinct live sessions.
type RecurringPhraseRecord struct {
	SourceSessions map[string]int `json:"source_sessions,omitempty"`
	Phrase         string         `json:"phrase"`
	Sessions       int            `json:"sessions"`
	Examples       []string       `json:"examples,omitempty"`
}

// CorrectionRecord captures an explicit user self-correction or dictation repair statement.
type CorrectionRecord struct {
	Date      string `json:"date"`
	Source    string `json:"source"`
	SessionID string `json:"session_id"`
	Pattern   string `json:"pattern"`
	Snippet   string `json:"snippet,omitempty"`
}

// SearchTargetRecord tracks a normalized search target repeatedly queried across live sessions.
type SearchTargetRecord struct {
	SourceSessions map[string]int `json:"source_sessions,omitempty"`
	Target         string         `json:"target"`
	Sessions       int            `json:"sessions"`
	SearchCalls    int            `json:"search_calls"`
	ToolKind       string         `json:"tool_kind"`
	NeedsRef       bool           `json:"needs_ref,omitempty"`
}

// CoverageStats summarizes how much of the discovered vocabulary is already covered by the loaded lexicon.
type CoverageStats struct {
	LexiconEntries       int `json:"lexicon_entries"`
	TermsCovered         int `json:"terms_covered"`
	TermsUncovered       int `json:"terms_uncovered"`
	AcronymsCovered      int `json:"acronyms_covered"`
	AcronymsUncovered    int `json:"acronyms_uncovered"`
	PhrasesCovered       int `json:"phrases_covered"`
	PhrasesUncovered     int `json:"phrases_uncovered"`
	UtterancesCovered    int `json:"utterances_covered"`
	UtterancesUncovered  int `json:"utterances_uncovered"`
	ControlCuesCovered   int `json:"control_cues_covered,omitempty"`
	ControlCuesUncovered int `json:"control_cues_uncovered,omitempty"`
	TargetsWithRef       int `json:"targets_with_ref"`
	TargetsNeedingRef    int `json:"targets_needing_ref"`
}

type correctionRule struct {
	name  string
	re    *regexp.Regexp
	quick func(norm string) bool
}

type discoverRegexSet struct {
	inlineCode  *regexp.Regexp
	hexBlob     *regexp.Regexp
	extGlob     *regexp.Regexp
	corrections []correctionRule
	ruNotXButY  *regexp.Regexp
	enNotXButY  *regexp.Regexp
}

var (
	// Pure grammatical function words (connectors, pronouns, auxiliaries, particles, courtesies)
	// used to reject content-free n-grams while preserving real multi-word domain/workflow phrases.
	phraseFunctionWords = linguistics.WordSet(
		"и а но да или же бы ли не ни в во на с со к ко у о об от до из за по про при без под над для через перед после между " +
			"я ты он она оно мы вы они меня мне мной тебя тебе тобой его ему им нее ней нас нам нами вас вам вами их ими себя себе собой " +
			"мой моя мое мои твой твоя твое твои наш наша наше наши ваш ваша ваше ваши свой своя свое свои " +
			"этот эта это эти этого этому этим этой эту этих этом тот та то те того тому тем той ту тех том такой такая такое такие какой какая какое какие который которая которое которые " +
			"кто что где куда откуда когда зачем почему как сколько чем чего кого кому кем что-то как-то какой-то какая-то " +
			"быть был была было были будет будут есть нет нету вот там тут здесь тогда потом сейчас уже еще снова опять так ну " +
			"все весь вся всех всем всею сам сама само сами тоже также очень просто только лишь даже почти совсем вообще много мало " +
			"если чтобы хотя пока ведь разве неужели можно нужно надо нельзя могу можешь может можем могут хочу хочешь хочет хотим хотят " +
			"давай давайте пожалуйста спасибо привет здравствуй пока ладно хорошо ок окей угу ага " +
			"the a an and or but if then else when while as than so yet nor " +
			"in on at to of for by with from into onto out off up down over under about through between before after " +
			"i you he she it we they me him her us them my your his its our their mine yours ours theirs myself yourself itself " +
			"this that these those who what which where why how whose whom " +
			"am is are was were be been being have has had do does did will would shall should can could may might must " +
			"not no yes very too just also only still already again here there now some any all each every much many more most " +
			"please thanks thank hi hello hey okay ok sure",
	)
	phraseLeadConj = linguistics.WordSet("и а но или либо однако and or but nor yet")
	phraseTrailEnd = linguistics.WordSet(
		"и а но или либо в во на с со к ко у о об от до из за по про при без под над для через перед после между не ни бы ли же " +
			"the a an and or but if of to in on at by for with from into onto as",
	)
	notXIgnoreWords = linguistics.WordSet(
		"только просто совсем здесь там сейчас потом сразу вообще точно так это этот эта эти то того " +
			"понял поняла понимаю знаю знает знал видит вижу видел было был была были есть нет могу может хочет нужно надо стоит получается получилось работает работать " +
			"упало упал падает стало стал стала будет будут кажется делай сделать делает пробовал " +
			"че что как где когда ведь он она оно они мы вы я ты тут еще уже давай ну вот тоже даже типа",
	)
	enNotXIgnoreWords = linguistics.WordSet(
		"only just even really here there now then very much so that this these those " +
			"sure know think want need have been will would could should " +
			"replace restyle recolor change edit delete remove create add touch modify update break use run make do set get brighten blur crop move resize keep show hide send write read check",
	)
	discourseFillers = linguistics.WordSet(
		"целом общем рамках части начале типа кажется знаю будто знал понимал понимаю поняла " +
			"русском языке формате чате одном один одна одно деле принципе итоге числе " +
			"раз далее момент данный умолчанию случая случай " +
			"general course think know basically actually something anything everything way default least sure " +
			"don doesn didn won isn aren wasn weren make get set go see",
	)
	templatePromptMarkers = []string{
		"правила: 1.", "rules: 1.", "жесткое правило:", "hard rule:", "инструкция: 1.", "system prompt:",
	}
	phraseIgnoreExact = map[string]bool{
		"так далее": true, "еще раз": true,
		"то есть": true, "при этом": true, "в итоге": true, "в том числе": true,
		"в принципе": true, "на самом деле": true, "как раз": true, "пока что": true,
		"на данный момент": true, "по умолчанию": true,
		"in general": true, "as well": true, "right now": true, "so far": true,
		"by default": true, "at least": true, "of course": true, "make sure": true,
		"by the way": true, "at all": true,
	}
	extraRoutineSearchWords = linguistics.WordSet(
		"todo fixme hack xxx def bak history head tail cat sed awk cut sort uniq wc echo printf xargs " +
			"struct interface package module default string int int64 uint bool byte rune nil undefined self this args opts version readme license changelog makefile dockerfile",
	)
	shellNonSearchBins = linguistics.WordSet(
		"head tail cat wc sort uniq awk sed cut tr jq ls echo printf xargs python python3 node bash sh zsh cd pwd rm mv cp mkdir chmod touch curl wget git",
	)
	shellSearchBins = linguistics.WordSet("rg ripgrep grep egrep fgrep ag ack find fd fdfind locate")
	shellValueFlags = linguistics.WordSet(
		"-g --glob -t --type -T --type-not -m --max-count --max-columns --max-filesize -A -B -C -d --max-depth --maxdepth -f --file -s --color --engine --sort -j --threads",
	)
	shellFindTargetFlags = linguistics.WordSet("-name -iname -path -ipath -regex -iregex")
	jsonTargetKeys       = []string{"pattern", "query", "search_term", "regex", "term", "glob", "glob_pattern", "file_pattern", "name", "text", "keyword"}

	getDiscoverRe = sync.OnceValue(func() discoverRegexSet {
		return discoverRegexSet{
			inlineCode: regexp.MustCompile("`[^`\n]{1,120}`"),
			hexBlob:    regexp.MustCompile(`^[0-9a-f]{8,}$`),
			extGlob:    regexp.MustCompile(`^\*?\.[a-z0-9]{1,8}$`),
			ruNotXButY: regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:это\s+)?не\s+["«']?([\p{L}\p{N}_-]{2,32})["»']?\s*,?\s+а\s+["«']?([\p{L}\p{N}_-]{2,32})["»']?`),
			enNotXButY: regexp.MustCompile(`(?i)\bnot\s+["']?([A-Za-z0-9_-]{2,32})["']?\s*(?:,\s*(?:but\s+)?|\s+but\s+)["']?([A-Za-z0-9_-]{2,32})["']?`),
			corrections: []correctionRule{
				{"ru_said_wrote", regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])я\s+сказал(?:а)?\s+.{1,60}?(?:,?\s*а\s+)?(?:написал[ао]?|распознал[ао]?|вышло|получилось)(?:[^\p{L}\p{N}_]|$)`), func(n string) bool { return strings.Contains(n, "сказал") }},
				{"ru_instead_wrote", regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])вместо\s+\S+(?:\s+\S+){0,3}\s+(?:написал[ао]?|распознал[ао]?|вышло|получилось)(?:[^\p{L}\p{N}_]|$)`), func(n string) bool { return strings.Contains(n, "вместо") }},
				{"ru_i_meant", regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:я\s+имел(?:а)?\s+в\s+виду|имею\s+в\s+виду|имелось\s+в\s+виду)(?:[^\p{L}\p{N}_]|$)`), func(n string) bool { return strings.Contains(n, "в виду") }},
				{"ru_dictation", regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:диктовк\p{L}*|транскрибац\p{L}*|распознавани\p{L}*\s+(?:голос\p{L}*|реч\p{L}*))`), func(n string) bool {
					return strings.Contains(n, "диктовк") || strings.Contains(n, "транскрибац") || strings.Contains(n, "распознавани")
				}},
				{"en_said_wrote", regexp.MustCompile(`(?i)\bi\s+said\s+.{1,60}?(?:,?\s*but\s+)?(?:it\s+)?(?:wrote|typed|transcribed)\b`), func(n string) bool { return strings.Contains(n, "i said") }},
				{"en_instead_wrote", regexp.MustCompile(`(?i)\binstead\s+of\s+\S+(?:\s+\S+){0,3}\s+(?:it\s+)?(?:wrote|typed|transcribed)\b`), func(n string) bool { return strings.Contains(n, "instead of") }},
				{"en_i_meant", regexp.MustCompile(`(?i)\b(?:i\s+meant|meant\s+to\s+say)\b`), func(n string) bool { return strings.Contains(n, "meant") }},
			},
		}
	})
)

func isClauseBreak(r rune) bool {
	switch r {
	case '.', ',', ';', ':', '!', '?', '(', ')', '[', ']', '{', '}', '/', '\\', '|', '"', '\'', '«', '»', '—', '–', '\n', '\r', '\t':
		return true
	}
	return false
}

func isValidPhraseToken(tok string) bool {
	rl := utf8.RuneCountInString(tok)
	if rl < 1 || rl > 26 {
		return false
	}
	if strings.ContainsRune(tok, '_') {
		return false
	}
	hasLetter := false
	for _, r := range tok {
		if unicode.IsLetter(r) {
			hasLetter = true
			break
		}
	}
	if !hasLetter {
		return false
	}
	re := getAuditRe()
	dre := getDiscoverRe()
	if re.techHostID.MatchString(tok) || dre.hexBlob.MatchString(tok) {
		return false
	}
	return true
}

const (
	templateMinRunes        = 180
	templatePrefixRunes     = 70
	templateMinSessions     = 4
	boilerplateTurnMinRunes = 120
	boilerplateLineMinRunes = 20
	boilerplateMinSessions  = 4
)

type boilerplateSeg struct {
	text    string
	segHash uint64 // non-zero iff normalized line/sentence has >= boilerplateLineMinRunes runes
}

func normalizeBoilerplateSegment(seg string) string {
	norm := linguistics.NormalizeText(seg)
	var b strings.Builder
	b.Grow(len(norm))
	lastSpace := true
	inDigit := false
	for _, r := range norm {
		switch {
		case unicode.IsLetter(r):
			b.WriteRune(r)
			lastSpace = false
			inDigit = false
		case unicode.IsDigit(r):
			if !inDigit {
				b.WriteByte('#')
				inDigit = true
			}
			lastSpace = false
		default:
			inDigit = false
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func hashBoilerplateText(norm string) uint64 {
	if utf8.RuneCountInString(norm) < boilerplateLineMinRunes {
		return 0
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(norm))
	v := h.Sum64()
	if v == 0 {
		return 1
	}
	return v
}

// splitBoilerplateSentences splits a single line into sentences/header segments on '!', '?', '.' followed by
// whitespace/EOF (without splitting numbered list prefixes like "1. " or decimals like "0.4"), and ':' / " - "
// when the preceding header already has >= boilerplateLineMinRunes runes.
func splitBoilerplateSentences(line string) []string {
	var out []string
	start := 0
	var prevR rune
	for i := 0; i < len(line); {
		r, sz := utf8.DecodeRuneInString(line[i:])
		nextIdx := i + sz
		split := false
		switch r {
		case '!', '?':
			split = true
		case '.':
			if !unicode.IsDigit(prevR) {
				if nextIdx >= len(line) {
					split = true
				} else {
					nr, _ := utf8.DecodeRuneInString(line[nextIdx:])
					if unicode.IsSpace(nr) {
						split = true
					}
				}
			}
		case ':':
			if nextIdx < len(line) {
				nr, _ := utf8.DecodeRuneInString(line[nextIdx:])
				if unicode.IsSpace(nr) && utf8.RuneCountInString(strings.TrimSpace(line[start:i])) >= boilerplateLineMinRunes {
					split = true
				}
			}
		case '-', '—', '–':
			if unicode.IsSpace(prevR) && nextIdx < len(line) {
				nr, _ := utf8.DecodeRuneInString(line[nextIdx:])
				if unicode.IsSpace(nr) && utf8.RuneCountInString(strings.TrimSpace(line[start:i])) >= boilerplateLineMinRunes {
					split = true
				}
			}
		}
		if split {
			if chunk := strings.TrimSpace(line[start:nextIdx]); chunk != "" {
				out = append(out, chunk)
			}
			start = nextIdx
		}
		prevR = r
		i = nextIdx
	}
	if start < len(line) {
		if chunk := strings.TrimSpace(line[start:]); chunk != "" {
			out = append(out, chunk)
		}
	}
	return out
}

// splitBoilerplateSegments splits an already-cleaned long turn into line/sentence segments,
// attaching FNV-1a 64-bit hashes for normalized lines/sentences >= 24 runes.
func splitBoilerplateSegments(cleaned string) []boilerplateSeg {
	if strings.TrimSpace(cleaned) == "" {
		return nil
	}
	lines := strings.FieldsFunc(cleaned, func(r rune) bool { return r == '\n' || r == '\r' })
	out := make([]boilerplateSeg, 0, len(lines))
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		for _, s := range splitBoilerplateSentences(line) {
			out = append(out, boilerplateSeg{
				text:    s,
				segHash: hashBoilerplateText(normalizeBoilerplateSegment(s)),
			})
		}
	}
	return out
}

// isInstructionTemplatePrompt detects structured pasted instruction headers (e.g. "Правила: 1.", "Rules: 1.").
func isInstructionTemplatePrompt(norm string) bool {
	if norm == "" {
		return false
	}
	for _, m := range templatePromptMarkers {
		if strings.Contains(norm, m) {
			return true
		}
	}
	return false
}

// templatePromptKey returns a normalized 70-rune non-space prefix for long prompts (>=180 runes)
// so prompts repeated verbatim across >=4 sessions can be suppressed from phrase/correction discovery.
func templatePromptKey(prep preparedSnippet) string {
	if len(prep.runes) < templateMinRunes || prep.norm == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(templatePrefixRunes * 2)
	n := 0
	for _, r := range prep.norm {
		if unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(r)
		n++
		if n >= templatePrefixRunes {
			break
		}
	}
	if n < 30 {
		return ""
	}
	return b.String()
}

func isPhraseCandidateValid(words []string) bool {
	if len(words) < 2 || len(words) > 3 {
		return false
	}
	if phraseLeadConj[words[0]] || phraseTrailEnd[words[len(words)-1]] {
		return false
	}
	strongCount := 0
	for _, w := range words {
		if !phraseFunctionWords[w] && !discourseFillers[w] && !routineTechWords[w] && utf8.RuneCountInString(w) >= 3 {
			strongCount++
		}
	}
	if len(words) == 2 {
		if strongCount < 1 {
			return false
		}
		// Allow leading short prepositions/modifiers (e.g. "в архив", "на прод", "по коду"),
		// but skip trailing function/filler words paired with one word.
		if strongCount == 1 && (phraseFunctionWords[words[1]] || discourseFillers[words[1]]) {
			return false
		}
		return true
	}
	// 3-grams require at least 2 strong content words to avoid generic filler phrases.
	return strongCount >= 2
}

// cleanRedactedForClauses strips redacted tags, XML tags, URLs, paths, UUIDs, and code-like inline spans
// from an already-redacted turn, replacing removed spans with " | " so adjacent words never glue across gaps.
func cleanRedactedForClauses(redacted string) string {
	re := getAuditRe()
	dre := getDiscoverRe()
	cleaned := redacted
	if strings.Contains(cleaned, "<REDACTED:") {
		cleaned = re.redactedTag.ReplaceAllString(cleaned, " | ")
	}
	if strings.IndexByte(cleaned, '<') >= 0 {
		cleaned = re.xmlTag.ReplaceAllString(cleaned, " | ")
	}
	if strings.Contains(cleaned, "://") {
		cleaned = re.snippetURL.ReplaceAllString(cleaned, " | ")
	}
	if strings.IndexByte(cleaned, '/') >= 0 || strings.IndexByte(cleaned, '\\') >= 0 {
		cleaned = re.snippetLocalPath.ReplaceAllString(cleaned, " | ")
		cleaned = re.homePathPrefix.ReplaceAllString(cleaned, " | ")
	}
	if strings.IndexByte(cleaned, '-') >= 0 {
		cleaned = re.snippetUUID.ReplaceAllString(cleaned, " | ")
	}
	if strings.IndexByte(cleaned, '`') >= 0 {
		cleaned = dre.inlineCode.ReplaceAllStringFunc(cleaned, func(span string) string {
			inner := strings.Trim(span, "`")
			if strings.ContainsAny(inner, `/\=(){}[];:.<>_`) {
				return " | "
			}
			return " " + inner + " "
		})
	}
	return cleaned
}

func extractUserPhrasesFromCleanedSegment(cleaned string, wordsSeen *int) map[string]bool {
	if *wordsSeen >= maxPhraseWordsTurn || strings.TrimSpace(cleaned) == "" {
		return nil
	}
	clauses := strings.FieldsFunc(cleaned, isClauseBreak)
	var out map[string]bool
	for _, cl := range clauses {
		if *wordsSeen >= maxPhraseWordsTurn {
			break
		}
		norm := linguistics.NormalizeText(cl)
		rawFields := strings.Fields(norm)
		var toks []string
		for _, f := range rawFields {
			if *wordsSeen >= maxPhraseWordsTurn {
				break
			}
			*wordsSeen++
			w := strings.TrimFunc(f, func(r rune) bool {
				return !unicode.IsLetter(r) && !unicode.IsDigit(r)
			})
			if w == "" || !isValidPhraseToken(w) {
				// Break sequence at code/invalid tokens so phrases never glue across stripped identifiers.
				if len(toks) >= 2 {
					if out == nil {
						out = make(map[string]bool)
					}
					collectNgrams(out, toks)
				}
				toks = toks[:0]
				continue
			}
			toks = append(toks, w)
		}
		if len(toks) >= 2 {
			if out == nil {
				out = make(map[string]bool)
			}
			collectNgrams(out, toks)
		}
	}
	return out
}

// extractUserPhrasesFromRedacted extracts normalized 2-3 word candidate phrases from an already-redacted,
// fence-stripped user message (avoids redundant RedactSensitive passes per turn).
func extractUserPhrasesFromRedacted(redacted string) map[string]bool {
	if strings.TrimSpace(redacted) == "" {
		return nil
	}
	cleaned := cleanRedactedForClauses(redacted)
	ws := 0
	out := extractUserPhrasesFromCleanedSegment(cleaned, &ws)
	if out == nil {
		return make(map[string]bool)
	}
	return out
}

func collectNgrams(dst map[string]bool, toks []string) {
	for i := 0; i < len(toks); i++ {
		for n := 2; n <= 3 && i+n <= len(toks); n++ {
			win := toks[i : i+n]
			if !isPhraseCandidateValid(win) {
				continue
			}
			phrase := strings.Join(win, " ")
			if phraseIgnoreExact[phrase] || privacy.ContainsSensitiveData(phrase) {
				continue
			}
			dst[phrase] = true
		}
	}
}

func rankRecurringPhrases(
	phraseSess map[string]map[int]bool,
	phraseExamples map[string][]string,
	redact bool,
	topN int,
) []RecurringPhraseRecord {
	counts := make(map[string]int)
	for p, sm := range phraseSess {
		if len(sm) >= 3 {
			counts[p] = len(sm)
		}
	}
	if len(counts) == 0 {
		return nil
	}
	// Deduplicate 2-grams subsumed by a 3-gram with identical session count.
	subsumed := make(map[string]bool)
	for p, cnt := range counts {
		parts := strings.Split(p, " ")
		if len(parts) != 3 {
			continue
		}
		left := parts[0] + " " + parts[1]
		right := parts[1] + " " + parts[2]
		if counts[left] == cnt {
			subsumed[left] = true
		}
		if counts[right] == cnt {
			subsumed[right] = true
		}
	}
	var out []RecurringPhraseRecord
	for p, cnt := range counts {
		if subsumed[p] {
			continue
		}
		rec := RecurringPhraseRecord{Phrase: p, Sessions: cnt}
		if !redact && len(phraseExamples[p]) > 0 {
			rec.Examples = phraseExamples[p]
		}
		out = append(out, rec)
	}
	slices.SortFunc(out, func(a, b RecurringPhraseRecord) int {
		return cmp.Or(
			cmp.Compare(b.Sessions, a.Sessions),
			cmp.Compare(strings.Count(b.Phrase, " "), strings.Count(a.Phrase, " ")),
			cmp.Compare(a.Phrase, b.Phrase),
		)
	})
	if topN > 0 && len(out) > topN {
		out = out[:topN]
	}
	return out
}

type rawCorrectionMatch struct {
	ts      float64
	normKey string
	rec     CorrectionRecord
}

func extractCorrectionMatchesPrepared(prep preparedSnippet, dateStr, source, sessionID string, ts float64, redact bool) []rawCorrectionMatch {
	cleaned, norm := prep.cleaned, prep.norm
	if cleaned == "" {
		return nil
	}
	dre := getDiscoverRe()

	type hit struct {
		pattern    string
		start, end int
	}
	var hits []hit
	for _, rule := range dre.corrections {
		if rule.quick != nil && !rule.quick(norm) {
			continue
		}
		if loc := rule.re.FindStringIndex(cleaned); loc != nil {
			hits = append(hits, hit{rule.name, loc[0], loc[1]})
		}
	}
	if strings.Contains(norm, "не ") && strings.Contains(norm, " а ") {
		if m := dre.ruNotXButY.FindStringSubmatchIndex(cleaned); len(m) >= 6 {
			x := linguistics.NormalizeText(cleaned[m[2]:m[3]])
			y := linguistics.NormalizeText(cleaned[m[4]:m[5]])
			if x != y && utf8.RuneCountInString(x) >= 3 && utf8.RuneCountInString(y) >= 3 &&
				!notXIgnoreWords[x] && !notXIgnoreWords[y] &&
				!phraseFunctionWords[x] && !phraseFunctionWords[y] {
				hits = append(hits, hit{"ru_not_x_but_y", m[0], m[1]})
			}
		}
	}
	if strings.Contains(norm, "not ") {
		if m := dre.enNotXButY.FindStringSubmatchIndex(cleaned); len(m) >= 6 {
			x := linguistics.NormalizeText(cleaned[m[2]:m[3]])
			y := linguistics.NormalizeText(cleaned[m[4]:m[5]])
			if x != y && utf8.RuneCountInString(x) >= 3 && utf8.RuneCountInString(y) >= 3 &&
				!enNotXIgnoreWords[x] && !enNotXIgnoreWords[y] &&
				!phraseFunctionWords[x] && !phraseFunctionWords[y] {
				hits = append(hits, hit{"en_not_x_but_y", m[0], m[1]})
			}
		}
	}
	if len(hits) == 0 {
		return nil
	}
	// Take the earliest pattern match in this message to avoid duplicate records for one sentence.
	slices.SortFunc(hits, func(a, b hit) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.pattern, b.pattern))
	})
	best := hits[0]

	// Extract <=110 rune window centered on the matched span using pre-cleaned text (zero extra regex scans).
	matchText := cleaned[best.start:best.end]
	snip := extractContextSnippetPrepared(prep, matchText, 110)
	if snip == "" {
		return nil
	}
	// Privacy guard: prep.cleaned was already passed through privacy.RedactSensitive, so any secret/PII
	// became "<REDACTED:...>". Skip ANY snippet containing a redaction marker or sensitive data!
	if strings.Contains(snip, "<REDACTED:") || privacy.ContainsSensitiveData(snip) {
		return nil
	}

	sid := sessionID
	if redact {
		sid = anonSessionID(sid)
	}
	rec := CorrectionRecord{
		Date:      dateStr,
		Source:    source,
		SessionID: sid,
		Pattern:   best.pattern,
	}
	if !redact {
		rec.Snippet = snip
	}
	return []rawCorrectionMatch{{
		ts:      ts,
		normKey: linguistics.NormalizeText(snip),
		rec:     rec,
	}}
}

func rankCorrections(items []rawCorrectionMatch) []CorrectionRecord {
	if len(items) == 0 {
		return nil
	}
	slices.SortFunc(items, func(a, b rawCorrectionMatch) int {
		return cmp.Or(
			cmp.Compare(b.ts, a.ts),
			cmp.Compare(b.rec.Date, a.rec.Date),
			cmp.Compare(a.rec.Source, b.rec.Source),
			cmp.Compare(a.rec.SessionID, b.rec.SessionID),
			cmp.Compare(a.rec.Pattern, b.rec.Pattern),
			cmp.Compare(a.normKey, b.normKey),
		)
	})
	seen := make(map[string]bool, len(items))
	out := make([]CorrectionRecord, 0, min(len(items), maxCorrectionsOut))
	for _, it := range items {
		if it.normKey == "" || seen[it.normKey] {
			continue
		}
		seen[it.normKey] = true
		out = append(out, it.rec)
	}
	return out
}

// splitShellWords performs a lightweight quote-aware shell tokenization for search command parsing.
func splitShellWords(cmd string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	escaped := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range cmd {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
		case ' ', '\t', '\n', '\r':
			flush()
		case ';', '|', '&':
			flush()
			out = append(out, string(r))
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

func normalizeSearchTarget(raw string, langs []string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	re := getAuditRe()
	dre := getDiscoverRe()
	if privacy.ContainsSensitiveData(raw) {
		return nil
	}
	if strings.Contains(privacy.RedactSensitive(raw), "<REDACTED:") {
		return nil
	}
	cleaned := re.homePathPrefix.ReplaceAllString(raw, " ")
	cleaned = re.snippetURL.ReplaceAllString(cleaned, " ")
	cleaned = re.snippetLocalPath.ReplaceAllString(cleaned, " ")
	cleaned = re.snippetUUID.ReplaceAllString(cleaned, " ")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return nil
	}

	// Support simple regex alternations like "alpha|beta" up to 4 branches.
	candidates := []string{cleaned}
	if strings.Contains(cleaned, "|") && !strings.ContainsAny(cleaned, "()[]{}") {
		parts := strings.Split(cleaned, "|")
		if len(parts) <= 4 {
			candidates = parts
		}
	}

	var out []string
	seen := make(map[string]bool, len(candidates))
	for _, cand := range candidates {
		c := strings.TrimSpace(cand)
		c = strings.Trim(c, `"'`+"`^$*?")
		c = strings.TrimPrefix(c, `\b`)
		c = strings.TrimSuffix(c, `\b`)
		c = strings.Trim(c, `"'`+"`^$*?.,:;()[]{}")
		c = strings.Join(strings.Fields(c), " ")
		if c == "" {
			continue
		}
		if strings.ContainsAny(c, `/\~`) || strings.Contains(c, "://") || strings.Contains(c, " -") {
			continue
		}
		norm := linguistics.NormalizeText(c)
		rl := utf8.RuneCountInString(norm)
		if rl < 3 || rl > 48 {
			continue
		}
		if dre.extGlob.MatchString(norm) || dre.hexBlob.MatchString(norm) || re.techHostID.MatchString(norm) {
			continue
		}
		if !strings.ContainsFunc(norm, unicode.IsLetter) {
			continue
		}
		if privacy.ContainsSensitiveData(norm) {
			continue
		}
		// Skip single routine code/common words or shell pipeline commands (e.g. "head -n 30").
		if !strings.ContainsRune(norm, ' ') {
			if shellNonSearchBins[norm] || isRoutineOrCommon(norm, langs) || extraRoutineSearchWords[norm] || linguistics.IsCommonVerbOrWord(norm, langs) {
				continue
			}
			if slices.ContainsFunc(linguistics.StemVariants(norm, langs), func(st string) bool {
				return isRoutineOrCommon(st, langs) || extraRoutineSearchWords[st] || linguistics.IsCommonVerbOrWord(st, langs)
			}) {
				continue
			}
		} else {
			words := strings.Fields(norm)
			if len(words) > 0 && shellNonSearchBins[words[0]] {
				continue
			}
			hasNonRoutine := false
			for _, w := range words {
				if utf8.RuneCountInString(w) >= 3 && !phraseFunctionWords[w] && !routineTechWords[w] && !extraRoutineSearchWords[w] {
					hasNonRoutine = true
					break
				}
			}
			if !hasNonRoutine {
				continue
			}
		}
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out
}

func extractSearchTargets(query string, isMem bool, langs []string) []string {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil
	}
	var rawTargets []string

	// 1. Structured JSON tool arguments (e.g. {"pattern":"foxbot"}, {"query":"..."})
	if strings.HasPrefix(q, "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(q), &obj) == nil && obj != nil {
			for _, k := range jsonTargetKeys {
				if s, ok := obj[k].(string); ok && strings.TrimSpace(s) != "" {
					rawTargets = append(rawTargets, s)
				}
			}
			if len(rawTargets) > 0 {
				var out []string
				seen := make(map[string]bool)
				for _, rt := range rawTargets {
					for _, nt := range normalizeSearchTarget(rt, langs) {
						if !seen[nt] {
							seen[nt] = true
							out = append(out, nt)
						}
					}
				}
				return out
			}
		}
	}

	// 2. Shell command parsing (rg, grep, find, fd, etc.)
	toks := splitShellWords(q)
	for i := 0; i < len(toks); i++ {
		base := strings.ToLower(filepath.Base(toks[i]))
		if !shellSearchBins[base] {
			continue
		}
		if base == "find" {
			for j := i + 1; j < len(toks) && toks[j] != ";" && toks[j] != "|" && toks[j] != "&"; j++ {
				if shellFindTargetFlags[toks[j]] && j+1 < len(toks) {
					rawTargets = append(rawTargets, toks[j+1])
					j++
				}
			}
			continue
		}
		// rg / grep / ag / ack / fd / locate
		endOfFlags := false
		for j := i + 1; j < len(toks) && toks[j] != ";" && toks[j] != "|" && toks[j] != "&"; j++ {
			t := toks[j]
			if t == "--" {
				endOfFlags = true
				continue
			}
			if !endOfFlags && strings.HasPrefix(t, "-") {
				if (t == "-e" || t == "--regexp") && j+1 < len(toks) {
					rawTargets = append(rawTargets, toks[j+1])
					j++
					continue
				}
				if v, ok := strings.CutPrefix(t, "--regexp="); ok {
					rawTargets = append(rawTargets, v)
					continue
				}
				if shellValueFlags[t] && j+1 < len(toks) {
					j++
				}
				continue
			}
			// First positional argument after command/flags is the search pattern.
			if t != "." && t != "./" && !strings.HasPrefix(t, "/") && !strings.HasPrefix(t, "~/") {
				rawTargets = append(rawTargets, t)
			}
			break
		}
	}

	// 3. Plain-text or CLI memory lookup query fallback.
	if len(rawTargets) == 0 && isMem && !strings.HasPrefix(q, "{") {
		if len(toks) == 1 && !shellNonSearchBins[strings.ToLower(filepath.Base(toks[0]))] {
			rawTargets = append(rawTargets, toks[0])
		} else if len(toks) >= 2 && !shellNonSearchBins[strings.ToLower(filepath.Base(toks[0]))] {
			for j := 1; j < len(toks) && toks[j] != ";" && toks[j] != "|" && toks[j] != "&"; j++ {
				t := toks[j]
				if strings.HasPrefix(t, "-") || t == "." || strings.HasPrefix(t, "/") || strings.HasPrefix(t, "~/") {
					continue
				}
				rawTargets = append(rawTargets, t)
				break
			}
		}
	}

	var out []string
	seen := make(map[string]bool)
	for _, rt := range rawTargets {
		for _, nt := range normalizeSearchTarget(rt, langs) {
			if !seen[nt] {
				seen[nt] = true
				out = append(out, nt)
			}
		}
	}
	return out
}

func rankSearchTargets(
	targetSess map[string]map[int]bool,
	targetCalls map[string]int,
	targetKinds map[string]map[string]int,
	topN int,
) []SearchTargetRecord {
	var out []SearchTargetRecord
	for tgt, sm := range targetSess {
		if len(sm) < 2 {
			continue
		}
		bestKind, bestCnt := "other_search", -1
		for _, k := range sortedMapKeys(targetKinds[tgt]) {
			if c := targetKinds[tgt][k]; c > bestCnt {
				bestKind, bestCnt = k, c
			}
		}
		out = append(out, SearchTargetRecord{
			Target:      tgt,
			Sessions:    len(sm),
			SearchCalls: targetCalls[tgt],
			ToolKind:    bestKind,
		})
	}
	slices.SortFunc(out, func(a, b SearchTargetRecord) int {
		return cmp.Or(
			cmp.Compare(b.Sessions, a.Sessions),
			cmp.Compare(b.SearchCalls, a.SearchCalls),
			cmp.Compare(a.Target, b.Target),
		)
	})
	if topN > 0 && len(out) > topN {
		out = out[:topN]
	}
	return out
}

// ---- Short Acronyms (2-3 runes) & Short Conversational Utterances (1-6 words) ----

var (
	// Common 2-3 rune function words, pronouns, prepositions, particles, interjections,
	// boilerplate tokens, generic file extensions, and version/heading markers excluded from acronyms.
	shortStopWords = linguistics.WordSet(
		// Russian 2-3 rune stop words & everyday short words
		"не на по из от до за со ко во об бы ли же ну да но то те та ту мы вы он ты их им ей ем ею " +
			"ой ай ох ах эх ух ха хи хе уж аж че чо шо ль ка ся сь мб хз го гг ок пж спс кст " +
			"тд тп др см ст ул кв га кг мм см км лт мг шт пп гл экз стр рис таб руб коп мин сек час мес год тыс млн " +
			"был она оно они его ему ней них ним нам вам нас вас мой моя мое мои наш ваш сам все вся еще уже вот тут там " +
			"так как кто что где чем ком кем чей чья чье чьи тот тая тех тем том эту эта эти нет даж про сто две два три " +
			"раз дня дню дне лет век дом зал пол рот нос лоб ухо шея бок вид вес ход бег шаг сон дух ум мир рай ад лес сад " +
			"луг бор дуб ель мед чай суп сыр рис лук мак сок лед пар дым жар пыл газ ток шум гул пик тип род чин сан быт " +
			"лад ряд тон фон низ тыл дат дал дам даю дай ест ем ел ела иду шел шла шло шли шлю жму жди жду зря вон мол " +
			"ого угу ага ало ура фиг топ плз крч щас ща чет хош мож нуж над бум буд нед при для без под над " +
			// English 2-3 rune stop words, everyday short words, shell built-ins & file extensions
			"am an as at be by do go he hi if in is it me my no of oh ok on or ox so to up us we ya yo ah eh ha hm mm um uh re vs ie eg ex et al " +
			"the and for are but not you all any can had her was one our out day get has him his how its may new now old see two way who " +
			"boy did let put say she too use dad mom ago air age arm art ask bad bag bar bed big bit box bus buy car cat cut die dog dry " +
			"ear eat end eye far fat fee few fit fix fly fun gap gas god got gun guy hat hit hot ice ill job joy key kid law lay led leg " +
			"lie lip lot low mad man map max men met mid min mix mob mod net nor odd off oil opt own pad pan pay per pet pie pig pin pit " +
			"pop pot pro pub raw red rep rid row rub run sad sat saw sea set sex shy sin sir sit six sky son sub sum sun tab tag tap tax " +
			"tea ten tie tip toe ton top toy try tub van war web wet win wit won yes yet zoo hey bye wow yay nah yep yup lol omg wtf btw " +
			"imo tbh fyi etc via aka non pre avg qty num len idx ptr buf str val arg var err req res cfg msg ctx doc src dst tmp usr lib " +
			"sys out inc add del ins upd rem chk fmt cmd cli env pub pri sec ver rev rel ref def fig col row hdr ftr div nav img hex oct " +
			"dec int nil nan inf eof nul ack syn fin rst " +
			"cd ls cp mv rm ps df du wc tr jq rg fd sh vi id " +
			"py js ts md gz xz bz2 zip tar dmg pkg exe dll txt csv tsv jpg png gif svg mp3 mp4 wav mov pdf xls ppt bak ini " +
			"v1 v2 v3 v4 v5 v6 v7 v8 v9 h1 h2 h3 h4 h5 h6",
	)

	numericUnitSuffixes = linguistics.WordSet(
		"s m h d w y k x b g t kb mb gb tb ms us ns px pt em rem vw vh f c p r v l " +
			"с м ч д н г р к т мс кб мб гб тб ф п шт",
	)

	// 1-word fillers, acknowledgements, pronouns, connectors, and profanity rejected from top_short_utterances.
	shortUtteranceStop1 = linguistics.WordSet(
		"да нет ок окей оки окс ага угу агась угусь неа нету нетс ладно хорошо привет здравствуй здравствуйте " +
			"спасибо спс благодарю пожалуйста плз пож пжлст понял понятно ясно супер круто крутяк отлично класс классно " +
			"норм нормально шикарно огонь топ топчик пойдет сойдет сгодится верно точно именно конечно естественно " +
			"согласен согласна принято готово молодец молодцы пока прощай сори сорри извини прости упс ой ах ох эх ого вау " +
			"блин короче крч кароче типа вообще вобще кстати тоже просто только очень сейчас щас ща потом здесь там тут " +
			"что как где почему зачем кто все вся весь это этот эта эти вот ну давай давайте сделай сделать сделал сделала " +
			"хм хмм ммм эээ нуу ахах ахаха хаха хахах нифига фигня бля блять блядь сука пиздец нахуй хуй хрен черт елки " +
			"тест test ping пинг ау ку " +
			"ok okay yes no yeah yea yep yup nope nah sure thanks thank thx ty please hi hello hey bye welcome sorry oops " +
			"good great nice cool awesome perfect amazing sweet alright right done fine got it true false maybe hmm uh um ah oh " +
			"what why how where when here there now all this that these those well so just only very really still already again " +
			"also too much more most some any none both each every either neither cheers wow fuck shit damn crap hell wtf lol lmao haha",
	)

	// Trivial multi-word acknowledgements / greetings / keepalives rejected from top_short_utterances.
	shortUtteranceIgnoreMulti = map[string]bool{
		"да да": true, "нет нет": true, "ок да": true, "да ок": true, "ок хорошо": true, "окей хорошо": true,
		"ок спасибо": true, "спасибо ок": true, "понял спасибо": true, "спасибо большое": true, "большое спасибо": true,
		"все ок": true, "все хорошо": true, "все супер": true, "все отлично": true, "все понял": true, "все понятно": true,
		"привет привет": true, "добрый день": true, "доброе утро": true, "добрый вечер": true, "хорошо спасибо": true,
		"ладно хорошо": true, "да конечно": true, "ок понял": true, "ага понял": true, "ну да": true, "ну ок": true,
		"thank you": true, "thanks a lot": true, "sounds good": true, "looks good": true, "got it": true,
		"all good": true, "ok thanks": true, "okay thanks": true, "yes please": true, "no thanks": true,
		"good morning": true, "hi there": true, "hello there": true, "yes ok": true, "ok sure": true,
	}
)

func isNumericUnitToken(tok string) bool {
	if tok == "" || tok[0] < '0' || tok[0] > '9' {
		return false
	}
	i := 0
	for i < len(tok) && tok[i] >= '0' && tok[i] <= '9' {
		i++
	}
	if i == 0 || i >= len(tok) {
		return false
	}
	return numericUnitSuffixes[tok[i:]]
}

func isValidShortAcronym(tok string, langs []string) bool {
	rl := utf8.RuneCountInString(tok)
	if rl < 2 || rl > 3 {
		return false
	}
	hasLetter := false
	for _, r := range tok {
		if unicode.IsLetter(r) {
			hasLetter = true
		} else if !unicode.IsDigit(r) {
			return false
		}
	}
	if !hasLetter || isNumericUnitToken(tok) {
		return false
	}
	if shortStopWords[tok] || phraseFunctionWords[tok] || routineTechWords[tok] || linguistics.IsCommonWord(tok, langs) {
		return false
	}
	if privacy.ContainsSensitiveData(tok) {
		return false
	}
	return true
}

func rankRecurringAcronyms(
	acrSess map[string]map[int]bool,
	acrPainSess map[string]map[int]bool,
	acrPainExamples map[string][]string,
	acrAnyExamples map[string][]string,
	redact bool,
	topN int,
) []RecurringTermRecord {
	var out []RecurringTermRecord
	for acr, sm := range acrSess {
		if len(sm) < 3 {
			continue
		}
		var examples []string
		if !redact {
			for _, sn := range acrPainExamples[acr] {
				if !slices.Contains(examples, sn) {
					examples = append(examples, sn)
					if len(examples) >= 2 {
						break
					}
				}
			}
			if len(examples) < 2 {
				for _, sn := range acrAnyExamples[acr] {
					if !slices.Contains(examples, sn) {
						examples = append(examples, sn)
						if len(examples) >= 2 {
							break
						}
					}
				}
			}
		}
		out = append(out, RecurringTermRecord{
			Term:         acr,
			Sessions:     len(sm),
			PainSessions: len(acrPainSess[acr]),
			Examples:     examples,
		})
	}
	slices.SortFunc(out, func(a, b RecurringTermRecord) int {
		return cmp.Or(
			cmp.Compare(b.PainSessions, a.PainSessions),
			cmp.Compare(b.Sessions, a.Sessions),
			cmp.Compare(a.Term, b.Term),
		)
	})
	if topN > 0 && len(out) > topN {
		out = out[:topN]
	}
	return out
}

func isValidShortUtteranceClause(words []string) bool {
	n := len(words)
	if n < 1 || n > 4 {
		return false
	}
	if n == 1 {
		w := words[0]
		if utf8.RuneCountInString(w) < 3 {
			return false
		}
		if shortUtteranceStop1[w] || phraseFunctionWords[w] {
			return false
		}
		return !privacy.ContainsSensitiveData(w)
	}
	// Reject repeated identical filler words like "да да да".
	allSame := true
	for i := 1; i < n; i++ {
		if words[i] != words[0] {
			allSame = false
			break
		}
	}
	if allSame {
		return false
	}
	// Require at least one non-function word so idiomatic cues (e.g. short 2-3 word directives
	// starting with conjunctions or prepositions, "keep going", "show me") pass while pure grammatical glue is dropped.
	hasContent := false
	for _, w := range words {
		if !phraseFunctionWords[w] {
			hasContent = true
			break
		}
	}
	if !hasContent {
		return false
	}
	phrase := strings.Join(words, " ")
	if shortUtteranceIgnoreMulti[phrase] || phraseIgnoreExact[phrase] || privacy.ContainsSensitiveData(phrase) {
		return false
	}
	return true
}

// extractShortUtterancesFromRedacted extracts recurring 1-4 word conversational directives/cues
// from short (1-6 word) user messages without extra redaction passes.
func extractShortUtterancesFromRedacted(redacted string) map[string]bool {
	trimmed := strings.TrimSpace(redacted)
	if trimmed == "" || len(trimmed) > 220 {
		return nil
	}
	if strings.Contains(trimmed, "<REDACTED:") || strings.Contains(trimmed, "://") ||
		strings.IndexByte(trimmed, '<') >= 0 || strings.IndexByte(trimmed, '/') >= 0 || strings.IndexByte(trimmed, '\\') >= 0 ||
		strings.Contains(strings.ToLower(trimmed), "keepalive") {
		return nil
	}
	// Quick full-message word count check: must be 1..6 words.
	clauses := strings.FieldsFunc(trimmed, isClauseBreak)
	totalWords := 0
	clauseWords := make([][]string, 0, len(clauses))
	for _, cl := range clauses {
		norm := linguistics.NormalizeText(cl)
		rawFields := strings.Fields(norm)
		var words []string
		for _, f := range rawFields {
			w := strings.TrimFunc(f, func(r rune) bool {
				return !unicode.IsLetter(r) && !unicode.IsDigit(r)
			})
			if w == "" {
				continue
			}
			totalWords++
			if totalWords > 6 {
				return nil
			}
			if !isValidPhraseToken(w) {
				// Invalid code/numeric token inside a short utterance -> skip this clause.
				words = nil
				break
			}
			words = append(words, w)
		}
		if len(words) > 0 {
			clauseWords = append(clauseWords, words)
		}
	}
	if totalWords < 1 || totalWords > 6 || len(clauseWords) == 0 {
		return nil
	}
	out := make(map[string]bool, len(clauseWords))
	for _, words := range clauseWords {
		if isValidShortUtteranceClause(words) {
			out[strings.Join(words, " ")] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func rankShortUtterances(
	uttSess map[string]map[int]bool,
	uttExamples map[string][]string,
	redact bool,
	topN int,
) []RecurringPhraseRecord {
	var out []RecurringPhraseRecord
	for u, sm := range uttSess {
		if len(sm) < 3 {
			continue
		}
		rec := RecurringPhraseRecord{Phrase: u, Sessions: len(sm)}
		if !redact && len(uttExamples[u]) > 0 {
			rec.Examples = uttExamples[u]
		}
		out = append(out, rec)
	}
	slices.SortFunc(out, func(a, b RecurringPhraseRecord) int {
		return cmp.Or(
			cmp.Compare(b.Sessions, a.Sessions),
			cmp.Compare(strings.Count(b.Phrase, " "), strings.Count(a.Phrase, " ")),
			cmp.Compare(a.Phrase, b.Phrase),
		)
	})
	if topN > 0 && len(out) > topN {
		out = out[:topN]
	}
	return out
}

func isValidShortUtterancePoolWords(words []string) bool {
	n := len(words)
	if n < 1 || n > 8 {
		return false
	}
	if n == 1 {
		w := words[0]
		if utf8.RuneCountInString(w) < 3 {
			return false
		}
		if shortUtteranceStop1[w] || phraseFunctionWords[w] {
			return false
		}
		return !privacy.ContainsSensitiveData(w)
	}
	allSame := true
	for i := 1; i < n; i++ {
		if words[i] != words[0] {
			allSame = false
			break
		}
	}
	if allSame {
		return false
	}
	hasContent := false
	for _, w := range words {
		if !phraseFunctionWords[w] {
			hasContent = true
			break
		}
	}
	if !hasContent {
		return false
	}
	phrase := strings.Join(words, " ")
	if shortUtteranceIgnoreMulti[phrase] || phraseIgnoreExact[phrase] || privacy.ContainsSensitiveData(phrase) {
		return false
	}
	return true
}

// extractShortUtterancePoolFromRedacted returns a clean, normalized 1-8 word live user utterance
// suitable for downstream semantic clustering, skipping paths/URLs/code/secrets/keepalives/fillers.
func extractShortUtterancePoolFromRedacted(redacted string) string {
	trimmed := strings.TrimSpace(redacted)
	if trimmed == "" || len(trimmed) > 320 || utf8.RuneCountInString(trimmed) > 160 {
		return ""
	}
	if strings.ContainsAny(trimmed, "\n\r\t<>/\\`@={}[]|~$") ||
		strings.Contains(trimmed, "<REDACTED:") ||
		strings.Contains(trimmed, "://") ||
		strings.Contains(strings.ToLower(trimmed), "keepalive") ||
		privacy.ContainsSensitiveData(trimmed) {
		return ""
	}
	norm := linguistics.NormalizeText(trimmed)
	rawFields := strings.Fields(norm)
	if len(rawFields) == 0 || len(rawFields) > 12 {
		return ""
	}
	words := make([]string, 0, len(rawFields))
	for _, f := range rawFields {
		if strings.HasPrefix(f, "--") {
			return ""
		}
		w := strings.TrimFunc(f, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		if w == "" {
			continue
		}
		for _, r := range w {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '\'' && r != '’' {
				return ""
			}
		}
		if !isValidPhraseToken(w) {
			return ""
		}
		words = append(words, w)
		if len(words) > 8 {
			return ""
		}
	}
	if !isValidShortUtterancePoolWords(words) {
		return ""
	}
	return strings.Join(words, " ")
}

func shortUtteranceSampleWordTier(sessions, wordCount int) int {
	if sessions >= 2 {
		return 0
	}
	switch {
	case wordCount >= 2 && wordCount <= 6:
		return 0
	case wordCount >= 7:
		return 1
	default:
		return 2
	}
}

func rankShortUtteranceSample(uttSess map[string]map[int]bool, maxOut int) []RecurringPhraseRecord {
	if len(uttSess) == 0 {
		return nil
	}
	out := make([]RecurringPhraseRecord, 0, len(uttSess))
	for u, sm := range uttSess {
		if len(sm) < 1 {
			continue
		}
		out = append(out, RecurringPhraseRecord{Phrase: u, Sessions: len(sm)})
	}
	slices.SortFunc(out, func(a, b RecurringPhraseRecord) int {
		wa := strings.Count(a.Phrase, " ") + 1
		wb := strings.Count(b.Phrase, " ") + 1
		return cmp.Or(
			cmp.Compare(b.Sessions, a.Sessions),
			cmp.Compare(shortUtteranceSampleWordTier(a.Sessions, wa), shortUtteranceSampleWordTier(b.Sessions, wb)),
			cmp.Compare(wa, wb),
			cmp.Compare(a.Phrase, b.Phrase),
		)
	})
	if maxOut > 0 && len(out) > maxOut {
		out = out[:maxOut]
	}
	return out
}

// ---- Generic Structural Control-Language & Behavioral-Directive Detector (--control-cues) ----

var (
	// Closed-class grammatical boundary, negation, restriction, quantifier, and modal starters
	// that introduce behavioral / autonomy / mode clauses (2-5 words, >=2 live sessions).
	controlLeadStrong = linguistics.WordSet(
		"без пока не ни чтобы чтоб только вместо кроме один одна одно одним одной " +
			"давай давайте надо нужно нельзя можно сразу " +
			"without don't do never no not only just instead before after until wait " +
			"keep stop one step end hands plain high think plan dig go skip avoid",
	)

	// Closed-class prepositions that can introduce short mode/manner clauses when paired with a non-routine noun.
	controlLeadPrep = linguistics.WordSet(
		"в во на по с со под до от за из при через " +
			"in on at by from with",
	)

	// Mid-clause restriction/boundary triggers scanned inside clauses of <=8 words.
	controlMidTriggers = linguistics.WordSet(
		"без пока чтобы чтоб только не вместо кроме один одна одно одним одной " +
			"without don't do never only instead step end",
	)

	// Boundary/restriction leads that form valid 2-word control phrases with a personal pronoun or modal.
	controlPronounBoundaryLeads = linguistics.WordSet(
		"без не только кроме вместо without only never instead",
	)
	controlBoundaryTargets = linguistics.WordSet(
		"меня нас него нее них себя надо нужно стоит me us them",
	)

	// Generic A1/A2 lead verbs for 2-word [verb] [modifier] clauses (surfaces the trailing modifier in Shape B).
	controlGenericLeadVerbs = linguistics.WordSet(
		"давай давайте сделай сделать делай пиши напиши ответь отвечай объясни покажи работай иди смотри " +
			"go be keep make do write answer explain show work dig think stay",
	)

	// Trailing closed-class words (demonstratives, possessives, particles, auxiliaries) that cannot end a control cue.
	controlTrailDeny = linguistics.WordSet(
		"этот эта это эти этого этому этим этой эту этих этом " +
			"тот та то те того тому тем той ту тех том " +
			"мой моя мое мои твой твоя твое твои наш наша наше наши ваш ваша ваше ваши свой своя свое свои " +
			"какой какая какое какие который которая которое которые кто что где куда откуда когда как же бы ли уже еще вот ну " +
			"this that these those my your our their his her its it so is are was were be do does did will would can could should " +
			"the a an to of for in on at with from by and or but if not don't",
	)

	// Routine generic chat/dev object nouns excluded from bare [preposition + noun] 2-grams.
	controlPrepNounDeny = linguistics.WordSet(
		"файл файле файла файлы файлах файлом код коде кода проект проекте проекта чате чат чата чатах " +
			"окне окно строке строку папке папку директории сервере сервер базе базу таблице скрипте тесте тестах " +
			"логе логах ветке коммите репозитории интерфейсе браузере терминале консоли системе памяти диске сети " +
			"списке документе сообщении ответе запросе задаче русском английском целом общем рамках принципе итоге " +
			"числе начале конце случае момент " +
			"file files code repo project folder dir directory server database db table script test tests log logs " +
			"branch commit chat window line browser terminal console system memory disk network list doc message " +
			"response request task general fact case order english russian",
	)

	// Generic non-directive nouns/modals/parentheticals/time words excluded from Shape B 1-word cues.
	controlSingleWordDeny = linguistics.WordSet(
		"файл файлы файла файле проект проекта проекте задача задачу задачи вопрос вопросы ответ ответы " +
			"ошибка ошибку ошибки проблема проблему список текст данные данных работа работу работы время место " +
			"вариант варианты результат пример примеры статус версия версию сервер сервере скрипт скрипты " +
			"таблица таблицу папка папку ветка ветку коммит тесты тест логи логов браузер система систему память " +
			"пользователь клиент сайт страница кнопка экран окно меню ссылка ссылку письмо письма почта почту " +
			"видео аудио фото картинка документ отчет план идея тема тему цель смысл причина решение число поиск " +
			"правда кстати вроде может будет было была были есть нету надо нужно можно нельзя хочу нужен нужна нужны " +
			"должен должна должны сегодня вчера завтра утром вечером ночью чтоб вместо кроме один одна одно одним одной " +
			"слушай слушайте возможно наверное наверно понимаешь понимаете поэтому потому получается странно " +
			"ничего остальное проч прочее прочего видимо значит впрочем однако причем стало стал стала стали " +
			"больше меньше лучше хуже бывает открытые " +
			"file files project task tasks question answer error errors issue issues problem list text data " +
			"work time option options result results example status version server script table folder branch " +
			"commit test tests logs browser system memory user client site page button screen window menu link " +
			"email mail video audio photo image document report plan idea topic goal reason today yesterday tomorrow " +
			"never instead until hands plain number search open sources listen actually basically probably maybe " +
			"perhaps however therefore because seems weird strange nothing anything something everything",
	)

	// Generic discourse fillers and descriptive status phrases excluded from Shape A control cues.
	controlIgnorePhrases = map[string]bool{
		"я не знаю": true, "на русском": true, "в чате": true, "в этом": true, "с этим": true, "для того": true,
		"так как": true, "потому что": true, "то что": true, "в том": true, "о том": true,
		"к тому": true, "из за": true, "уже есть": true, "все равно": true,
		"скорее всего": true, "на самом": true, "по факту": true, "в любом случае": true,
		"на всякий случай": true, "с другой стороны": true, "в конце концов": true,
		"не знаю": true, "не уверен": true, "не помню": true, "не вижу": true,
		"не работает": true, "не получается": true, "не могу": true, "не смог": true, "не было": true,
		"не будет": true, "не стал": true, "не дает": true, "не нашел": true, "не находит": true,
		"не выходит": true, "не хватает": true, "не подходит": true,
		"in general": true, "by the way": true, "i think": true, "i don't know": true, "i do not know": true,
		"in fact": true, "for example": true, "for now": true, "in case": true, "in order": true,
		"not sure": true, "don't know": true, "do not know": true, "does not work": true, "doesn't work": true,
		"didn't work": true, "not working": true, "can you": true, "could you": true, "would you": true,
		"do you": true, "what is": true, "where is": true, "how to": true, "how do": true, "why is": true,
		"why does": true,
	}
)

// isControlClauseBreak splits text into clauses while preserving apostrophes inside contractions (e.g. "don't").
func isControlClauseBreak(r rune) bool {
	switch r {
	case '.', ',', ';', ':', '!', '?', '(', ')', '[', ']', '{', '}', '/', '\\', '|', '"', '«', '»', '—', '–', '\n', '\r', '\t':
		return true
	}
	return false
}

// isValidControlToken accepts clean single-script alphabetic tokens (allowing one internal hyphen or apostrophe).
func isValidControlToken(tok string) bool {
	rl := utf8.RuneCountInString(tok)
	if rl < 1 || rl > 24 {
		return false
	}
	var hasLat, hasCyr, hasOtherLetter bool
	sepCount := 0
	var prev rune
	for i, r := range tok {
		switch {
		case unicode.IsLetter(r):
			switch {
			case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
				hasLat = true
			case unicode.In(r, unicode.Cyrillic):
				hasCyr = true
			default:
				hasOtherLetter = true
			}
		case r == '-' || r == '\'':
			if i == 0 || i+utf8.RuneLen(r) == len(tok) || prev == '-' || prev == '\'' {
				return false
			}
			sepCount++
			if sepCount > 1 {
				return false
			}
		default:
			return false
		}
		prev = r
	}
	if !(hasLat || hasCyr || hasOtherLetter) {
		return false
	}
	if hasLat && hasCyr {
		return false
	}
	return true
}

func isValidControlSingleWord(w string) bool {
	if utf8.RuneCountInString(w) < 4 || strings.ContainsRune(w, '\'') {
		return false
	}
	if phraseFunctionWords[w] || shortUtteranceStop1[w] || discourseFillers[w] ||
		routineTechWords[w] || extraRoutineSearchWords[w] || shellNonSearchBins[w] ||
		controlSingleWordDeny[w] || controlLeadPrep[w] || controlGenericLeadVerbs[w] {
		return false
	}
	return !privacy.ContainsSensitiveData(w)
}

func isValidControlPhrase(words []string, prepStart bool) bool {
	n := len(words)
	if n < 2 || n > 5 {
		return false
	}
	first, last := words[0], words[n-1]
	if phraseLeadConj[first] || phraseTrailEnd[last] || controlTrailDeny[last] {
		return false
	}
	// Reject repeated identical words ("да да", "no no").
	allSame := true
	for i := 1; i < n; i++ {
		if words[i] != first {
			allSame = false
			break
		}
	}
	if allSame {
		return false
	}
	if prepStart && n == 2 {
		if controlPrepNounDeny[last] || phraseFunctionWords[last] ||
			routineTechWords[last] || extraRoutineSearchWords[last] || shellNonSearchBins[last] ||
			utf8.RuneCountInString(last) < 3 {
			return false
		}
	}
	if !prepStart && n == 2 {
		if shortUtteranceStop1[last] || (phraseFunctionWords[first] && discourseFillers[last]) {
			return false
		}
	}
	// Require at least one content word, or an explicit boundary-lead + personal pronoun/modal pair.
	hasContent := false
	for _, w := range words {
		if !phraseFunctionWords[w] && !routineTechWords[w] && !extraRoutineSearchWords[w] && !shellNonSearchBins[w] {
			hasContent = true
			break
		}
	}
	if !hasContent {
		if !(n == 2 && controlPronounBoundaryLeads[first] && controlBoundaryTargets[last] && utf8.RuneCountInString(last) >= 2) {
			return false
		}
	}
	// For 3+ word phrases, ensure not purely tech/routine glue.
	if n >= 3 {
		nonFunc := 0
		for _, w := range words {
			if !phraseFunctionWords[w] {
				nonFunc++
			}
		}
		if nonFunc < 1 {
			return false
		}
	}
	phrase := strings.Join(words, " ")
	if controlIgnorePhrases[phrase] || phraseIgnoreExact[phrase] || shortUtteranceIgnoreMulti[phrase] ||
		privacy.ContainsSensitiveData(phrase) {
		return false
	}
	return true
}

func emitControlPhrase(dst map[string]bool, words []string, prepStart bool) {
	if isValidControlPhrase(words, prepStart) {
		dst[strings.Join(words, " ")] = true
	}
}

func tokenizeControlText(cleaned string, wordsSeen *int) [][]string {
	if *wordsSeen >= maxPhraseWordsTurn || strings.TrimSpace(cleaned) == "" {
		return nil
	}
	// Strip JSON-like key-value fragments ("key": ...) so schema templates do not emit control cues.
	if strings.Contains(cleaned, "\":") {
		cleaned = strings.ReplaceAll(cleaned, "\":", " | ")
	}
	clauses := strings.FieldsFunc(cleaned, isControlClauseBreak)
	var runs [][]string
	for _, cl := range clauses {
		if *wordsSeen >= maxPhraseWordsTurn {
			break
		}
		norm := linguistics.NormalizeText(cl)
		rawFields := strings.Fields(norm)
		var run []string
		for _, f := range rawFields {
			if *wordsSeen >= maxPhraseWordsTurn {
				break
			}
			*wordsSeen++
			f = strings.ReplaceAll(f, "’", "'")
			if strings.HasPrefix(f, "--") {
				if len(run) > 0 {
					runs = append(runs, run)
					run = nil
				}
				continue
			}
			w := strings.TrimFunc(f, func(r rune) bool {
				return !unicode.IsLetter(r) && !unicode.IsDigit(r)
			})
			if w == "" || !isValidControlToken(w) {
				if len(run) > 0 {
					runs = append(runs, run)
					run = nil
				}
				continue
			}
			run = append(run, w)
		}
		if len(run) > 0 {
			runs = append(runs, run)
		}
	}
	return runs
}

func emitControlCuesFromRun(out map[string]bool, words []string, runIdx, totalRuns int, allowShortShapes bool) {
	n := len(words)
	if n == 0 {
		return
	}
	// Shape B: single-word directive / modifier / mode cues from short 1-3 word clauses in conversational turns.
	// Skip single-word mid-sentence parentheticals (runIdx strictly inside a multi-clause message).
	if allowShortShapes {
		if n == 1 {
			if (runIdx == 0 || runIdx == totalRuns-1) && isValidControlSingleWord(words[0]) {
				out[words[0]] = true
			}
			return
		}
		if n <= 3 {
			if isValidControlSingleWord(words[0]) {
				out[words[0]] = true
			}
			if n == 2 && controlGenericLeadVerbs[words[0]] && isValidControlSingleWord(words[1]) {
				out[words[1]] = true
			}
		}
	} else if n == 1 {
		return
	}

	// Shape A: 2-5 word boundary / mode / style clauses and standalone 2-4 word clauses.
	first := words[0]
	isStrongStart := controlLeadStrong[first]
	isPrepStart := controlLeadPrep[first]

	if isStrongStart {
		if n <= 5 {
			emitControlPhrase(out, words, false)
		}
		if n >= 3 && n <= 8 {
			emitControlPhrase(out, words[:2], false)
			emitControlPhrase(out, words[:3], false)
		}
	} else if isPrepStart && allowShortShapes {
		if n == 2 {
			emitControlPhrase(out, words, true)
		} else if n <= 4 {
			emitControlPhrase(out, words[:2], true)
			emitControlPhrase(out, words, false)
		}
	} else if allowShortShapes && n <= 4 {
		// Standalone 2-4 word clause (requires >=3 distinct live sessions during ranking).
		emitControlPhrase(out, words, false)
	}

	// Mid-clause boundary/restriction triggers and clause-final mode prepositions inside short clauses (<=8 words).
	if n >= 3 && n <= 8 {
		for i := 1; i < n-1; i++ {
			w := words[i]
			if controlMidTriggers[w] {
				rem := n - i
				if rem >= 2 && rem <= 5 {
					emitControlPhrase(out, words[i:], false)
				}
				emitControlPhrase(out, words[i:i+2], false)
				if i+3 <= n && (words[i+1] == "не" || words[i+1] == "not" || words[i+1] == "by" || words[i+1] == "to") {
					emitControlPhrase(out, words[i:i+3], false)
				}
			}
		}
		if allowShortShapes && n <= 6 && controlLeadPrep[words[n-2]] {
			emitControlPhrase(out, words[n-2:], true)
		}
	}
}

// extractControlCuesBySegments extracts control cues attributed to each pre-split boilerplate segment,
// preserving whole-turn word-count gating (allowShortShapes) and boundary runIdx semantics.
func extractControlCuesBySegments(redacted string, segs []boilerplateSeg) []map[string]bool {
	trimmed := strings.TrimSpace(redacted)
	if trimmed == "" || len(segs) == 0 || strings.Contains(strings.ToLower(trimmed), "keepalive") {
		return nil
	}
	type taggedRun struct {
		words  []string
		segIdx int
	}
	var runs []taggedRun
	wordsSeen := 0
	for i, seg := range segs {
		if wordsSeen >= maxPhraseWordsTurn {
			break
		}
		for _, r := range tokenizeControlText(seg.text, &wordsSeen) {
			runs = append(runs, taggedRun{words: r, segIdx: i})
		}
	}
	if len(runs) == 0 {
		return nil
	}
	allowShortShapes := wordsSeen <= 40
	perSeg := make([]map[string]bool, len(segs))
	for runIdx, tr := range runs {
		dst := perSeg[tr.segIdx]
		if dst == nil {
			dst = make(map[string]bool)
		}
		emitControlCuesFromRun(dst, tr.words, runIdx, len(runs), allowShortShapes)
		if len(dst) > 0 {
			perSeg[tr.segIdx] = dst
		}
	}
	return perSeg
}

// extractControlCuesFromRedacted extracts generic structural RU+EN behavioral directives,
// mode/boundary clauses (Shape A, 2-5 words), and single-word control cues (Shape B, 1 word)
// from an already-redacted, fence-stripped user turn without extra RedactSensitive passes.
func extractControlCuesFromRedacted(redacted string) map[string]bool {
	trimmed := strings.TrimSpace(redacted)
	if trimmed == "" || strings.Contains(strings.ToLower(trimmed), "keepalive") {
		return nil
	}
	cleaned := cleanRedactedForClauses(trimmed)
	wordsSeen := 0
	runs := tokenizeControlText(cleaned, &wordsSeen)
	if len(runs) == 0 {
		return nil
	}
	allowShortShapes := wordsSeen <= 40
	out := make(map[string]bool)
	for runIdx, words := range runs {
		emitControlCuesFromRun(out, words, runIdx, len(runs), allowShortShapes)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func controlCueMinSessions(cue string) int {
	first, _, hasSpace := strings.Cut(cue, " ")
	if !hasSpace {
		return 3 // Shape B: single-word directive / modifier cue
	}
	if controlLeadStrong[first] || controlLeadPrep[first] {
		return 2 // Shape A: boundary / mode / restriction lead clause (2-5 words)
	}
	return 3 // Shape A: standalone short clause (2-4 words)
}

func rankControlCues(
	cueSess map[string]map[int]bool,
	cueExamples map[string][]string,
	redact bool,
	topN int,
) []RecurringPhraseRecord {
	counts := make(map[string]int)
	for cue, sm := range cueSess {
		if len(sm) >= controlCueMinSessions(cue) {
			counts[cue] = len(sm)
		}
	}
	if len(counts) == 0 {
		return nil
	}
	// Deduplicate shorter phrases subsumed by a longer contiguous phrase with identical session count.
	subsumed := make(map[string]bool)
	for cue, cnt := range counts {
		parts := strings.Split(cue, " ")
		if len(parts) < 3 {
			continue
		}
		for subLen := 2; subLen < len(parts); subLen++ {
			for i := 0; i+subLen <= len(parts); i++ {
				sub := strings.Join(parts[i:i+subLen], " ")
				if counts[sub] == cnt {
					subsumed[sub] = true
				}
			}
		}
	}
	out := make([]RecurringPhraseRecord, 0, len(counts))
	for cue, cnt := range counts {
		if subsumed[cue] {
			continue
		}
		rec := RecurringPhraseRecord{Phrase: cue, Sessions: cnt}
		if !redact && len(cueExamples[cue]) > 0 {
			rec.Examples = cueExamples[cue]
		}
		out = append(out, rec)
	}
	slices.SortFunc(out, func(a, b RecurringPhraseRecord) int {
		return cmp.Or(
			cmp.Compare(b.Sessions, a.Sessions),
			cmp.Compare(strings.Count(b.Phrase, " "), strings.Count(a.Phrase, " ")),
			cmp.Compare(a.Phrase, b.Phrase),
		)
	})
	if topN > 0 && len(out) > topN {
		out = out[:topN]
	}
	return out
}

// ---- Fast Read-Only Lexicon Coverage Index (for --uncovered and coverage_stats) ----

type lexiconCoverage struct {
	entryCount       int
	exactTokens      map[string]bool
	stems            map[string]bool
	crossSkels       map[string]bool
	phrases          map[string]bool
	multiWordList    []string
	refExactTokens   map[string]bool
	refStems         map[string]bool
	refCrossSkels    map[string]bool
	refPhrases       map[string]bool
	refMultiWordList []string
}

func loadCoverageLexicon(opts AuditOptions) []lexicon.TermEntry {
	if p := strings.TrimSpace(opts.LexiconPath); p != "" {
		entries, err := lexicon.ParseFile(config.ExpandHome(p))
		if err != nil {
			return nil
		}
		return entries
	}
	entries, err := lexicon.Load(opts.Base, false)
	if err != nil {
		return nil
	}
	return entries
}

var (
	sepCompactRepl = strings.NewReplacer(" ", "", "_", "", "-", "")
	sepSpaceRepl   = strings.NewReplacer("_", " ", "-", " ")

	phraseLeadingPrepositions = linguistics.WordSet(
		"в во на с со к ко у о об от до из за по про при без под над для через " +
			"in on at to of for by with from into about",
	)
)

func buildLexiconCoverage(entries []lexicon.TermEntry, langs []string) *lexiconCoverage {
	cov := &lexiconCoverage{
		entryCount:     len(entries),
		exactTokens:    make(map[string]bool, len(entries)*4),
		stems:          make(map[string]bool, len(entries)*6),
		crossSkels:     make(map[string]bool, len(entries)*4),
		phrases:        make(map[string]bool, len(entries)*4),
		refExactTokens: make(map[string]bool, len(entries)*2),
		refStems:       make(map[string]bool, len(entries)*2),
		refCrossSkels:  make(map[string]bool, len(entries)*2),
		refPhrases:     make(map[string]bool, len(entries)*2),
	}
	seenMW := make(map[string]bool)
	seenRefMW := make(map[string]bool)

	indexSingle := func(tok string, hasRef bool) {
		if tok == "" {
			return
		}
		cov.exactTokens[tok] = true
		cov.phrases[tok] = true
		if hasRef {
			cov.refExactTokens[tok] = true
			cov.refPhrases[tok] = true
		}
		if strings.ContainsAny(tok, "-_") {
			u := strings.ReplaceAll(tok, "-", "_")
			d := strings.ReplaceAll(tok, "_", "-")
			sp := strings.Join(strings.Fields(sepSpaceRepl.Replace(tok)), " ")
			cov.exactTokens[u], cov.exactTokens[d] = true, true
			if sp != "" {
				cov.phrases[sp] = true
			}
			if compact := sepCompactRepl.Replace(tok); utf8.RuneCountInString(compact) >= 5 {
				cov.exactTokens[compact] = true
			}
			if hasRef {
				cov.refExactTokens[u], cov.refExactTokens[d] = true, true
				if sp != "" {
					cov.refPhrases[sp] = true
				}
				if compact := sepCompactRepl.Replace(tok); utf8.RuneCountInString(compact) >= 5 {
					cov.refExactTokens[compact] = true
				}
			}
		}
		rl := utf8.RuneCountInString(tok)
		if rl == 3 && linguistics.HasCyrillic(tok) && !linguistics.HasLatin(tok) {
			if lat := linguistics.RuToLatin(tok); len(lat) == 3 && !isRoutineOrCommon(lat, langs) {
				cov.exactTokens[lat] = true
				if hasRef {
					cov.refExactTokens[lat] = true
				}
			}
		}
		if rl < 4 {
			return
		}
		addStem := func(st string) {
			if st == "" || isRoutineOrCommon(st, langs) {
				return
			}
			cov.stems[st] = true
			if hasRef {
				cov.refStems[st] = true
			}
		}
		for _, st := range linguistics.StemVariants(tok, langs) {
			if utf8.RuneCountInString(st) >= 4 {
				addStem(st)
			}
		}
		if linguistics.HasCyrillic(tok) && !linguistics.HasLatin(tok) {
			for _, st := range auditRuInflectionStems(tok, langs) {
				addStem(st)
			}
			if stem3, ok := linguistics.RuSplitShortNounInflection(tok); ok && !isRoutineOrCommon(stem3, langs) {
				addStem(stem3)
			}
		}
		if ph := linguistics.PhoneticSkeleton(tok); len(ph) >= 4 && !isRoutineOrCommon(ph, langs) {
			cov.crossSkels[ph] = true
			if hasRef {
				cov.refCrossSkels[ph] = true
			}
		}
	}

	indexForm := func(raw string, hasRef bool) {
		norm := strings.Join(strings.Fields(linguistics.NormalizeText(raw)), " ")
		norm = strings.TrimFunc(norm, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		if norm == "" {
			return
		}
		if !strings.ContainsRune(norm, ' ') {
			indexSingle(norm, hasRef)
			return
		}
		cov.phrases[norm] = true
		if !seenMW[norm] {
			seenMW[norm] = true
			cov.multiWordList = append(cov.multiWordList, norm)
		}
		u := strings.ReplaceAll(norm, " ", "_")
		d := strings.ReplaceAll(norm, " ", "-")
		cov.exactTokens[u], cov.exactTokens[d] = true, true
		if compact := sepCompactRepl.Replace(norm); utf8.RuneCountInString(compact) >= 5 {
			cov.exactTokens[compact] = true
		}
		if hasRef {
			cov.refPhrases[norm] = true
			if !seenRefMW[norm] {
				seenRefMW[norm] = true
				cov.refMultiWordList = append(cov.refMultiWordList, norm)
			}
			cov.refExactTokens[u], cov.refExactTokens[d] = true, true
			if compact := sepCompactRepl.Replace(norm); utf8.RuneCountInString(compact) >= 5 {
				cov.refExactTokens[compact] = true
			}
		}
	}

	for _, e := range entries {
		hasRef := strings.TrimSpace(e.Ref) != ""
		indexForm(e.Term, hasRef)
		for _, a := range e.Aliases {
			indexForm(a, hasRef)
		}
	}
	slices.Sort(cov.multiWordList)
	slices.Sort(cov.refMultiWordList)
	return cov
}

func containsPhraseBoundary(haystack, needle string) bool {
	if needle == "" || len(needle) > len(haystack) {
		return false
	}
	if haystack == needle {
		return true
	}
	start := 0
	for {
		idx := strings.Index(haystack[start:], needle)
		if idx < 0 {
			return false
		}
		pos := start + idx
		end := pos + len(needle)
		leftOK := pos == 0 || haystack[pos-1] == ' '
		rightOK := end == len(haystack) || haystack[end] == ' '
		if leftOK && rightOK {
			return true
		}
		start = pos + 1
	}
}

func (c *lexiconCoverage) matchesToken(tok string, langs []string, requireRef bool) bool {
	if c == nil || c.entryCount == 0 {
		return false
	}
	norm := linguistics.NormalizeText(strings.TrimSpace(tok))
	if norm == "" {
		return false
	}
	exact, stems, skels, phrases := c.exactTokens, c.stems, c.crossSkels, c.phrases
	if requireRef {
		exact, stems, skels, phrases = c.refExactTokens, c.refStems, c.refCrossSkels, c.refPhrases
	}
	if exact[norm] || phrases[norm] {
		return true
	}
	if strings.ContainsAny(norm, "-_") {
		if exact[strings.ReplaceAll(norm, "-", "_")] || exact[strings.ReplaceAll(norm, "_", "-")] {
			return true
		}
		if sp := strings.Join(strings.Fields(sepSpaceRepl.Replace(norm)), " "); sp != "" && phrases[sp] {
			return true
		}
		if compact := sepCompactRepl.Replace(norm); utf8.RuneCountInString(compact) >= 5 && exact[compact] {
			return true
		}
	}
	rl := utf8.RuneCountInString(norm)
	if rl == 3 && linguistics.HasCyrillic(norm) && !linguistics.HasLatin(norm) {
		if lat := linguistics.RuToLatin(norm); len(lat) == 3 && exact[lat] {
			return true
		}
	}
	if rl < 4 {
		return false
	}
	if stems[norm] {
		return true
	}
	for _, st := range linguistics.StemVariants(norm, langs) {
		if utf8.RuneCountInString(st) >= 4 && (exact[st] || stems[st]) {
			return true
		}
		if utf8.RuneCountInString(st) >= 4 && !isRoutineOrCommon(st, langs) {
			if ph := linguistics.PhoneticSkeleton(st); len(ph) >= 4 && !isRoutineOrCommon(ph, langs) && skels[ph] {
				return true
			}
		}
	}
	if linguistics.HasCyrillic(norm) && !linguistics.HasLatin(norm) {
		for _, st := range auditRuInflectionStems(norm, langs) {
			if exact[st] || stems[st] {
				return true
			}
			if !isRoutineOrCommon(st, langs) {
				if ph := linguistics.PhoneticSkeleton(st); len(ph) >= 4 && !isRoutineOrCommon(ph, langs) && skels[ph] {
					return true
				}
			}
		}
		if stem3, ok := linguistics.RuSplitShortNounInflection(norm); ok && (exact[stem3] || stems[stem3]) {
			return true
		}
	}
	if ph := linguistics.PhoneticSkeleton(norm); len(ph) >= 4 && !isRoutineOrCommon(ph, langs) && skels[ph] {
		return true
	}
	return false
}

func (c *lexiconCoverage) matchesTermCluster(rec RecurringTermRecord, langs []string) bool {
	if c == nil || c.entryCount == 0 {
		return false
	}
	if c.matchesToken(rec.Term, langs, false) {
		return true
	}
	if len(rec.Variants) == 0 {
		return false
	}
	// Primary variant (highest-session variant, index 0) or majority of variants covered.
	if c.matchesToken(rec.Variants[0], langs, false) {
		return true
	}
	matched := 0
	for _, v := range rec.Variants[1:] {
		if c.matchesToken(v, langs, false) {
			matched++
		}
	}
	return matched*2 >= len(rec.Variants)
}

func (c *lexiconCoverage) matchesAcronym(rec RecurringTermRecord, langs []string) bool {
	if c == nil || c.entryCount == 0 {
		return false
	}
	if c.matchesToken(rec.Term, langs, false) {
		return true
	}
	for _, v := range rec.Variants {
		if c.matchesToken(v, langs, false) {
			return true
		}
	}
	return false
}

func (c *lexiconCoverage) matchesPhrase(phrase string, langs []string) bool {
	if c == nil || c.entryCount == 0 {
		return false
	}
	norm := strings.Join(strings.Fields(linguistics.NormalizeText(phrase)), " ")
	if norm == "" {
		return false
	}
	if c.phrases[norm] || c.exactTokens[norm] {
		return true
	}
	if !strings.ContainsRune(norm, ' ') {
		return c.matchesToken(norm, langs, false)
	}
	for _, mw := range c.multiWordList {
		if containsPhraseBoundary(norm, mw) {
			return true
		}
	}
	return false
}

func (c *lexiconCoverage) matchesPrepCoveredTerm(phrase string, langs []string) bool {
	if c == nil || c.entryCount == 0 {
		return false
	}
	norm := strings.Join(strings.Fields(linguistics.NormalizeText(phrase)), " ")
	p0, p1, ok := strings.Cut(norm, " ")
	if !ok || strings.ContainsRune(p1, ' ') {
		return false
	}
	if !phraseLeadingPrepositions[p0] {
		return false
	}
	return c.matchesToken(p1, langs, false)
}

func (c *lexiconCoverage) matchesSearchTarget(target string, langs []string, requireRef bool) bool {
	if c == nil || c.entryCount == 0 {
		return false
	}
	norm := strings.Join(strings.Fields(linguistics.NormalizeText(target)), " ")
	if norm == "" {
		return false
	}
	if !strings.ContainsRune(norm, ' ') {
		return c.matchesToken(norm, langs, requireRef)
	}
	phrases, exact, mwList := c.phrases, c.exactTokens, c.multiWordList
	if requireRef {
		phrases, exact, mwList = c.refPhrases, c.refExactTokens, c.refMultiWordList
	}
	if phrases[norm] {
		return true
	}
	if exact[strings.ReplaceAll(norm, " ", "_")] || exact[strings.ReplaceAll(norm, " ", "-")] {
		return true
	}
	if compact := sepCompactRepl.Replace(norm); utf8.RuneCountInString(compact) >= 5 && exact[compact] {
		return true
	}
	for _, mw := range mwList {
		if containsPhraseBoundary(norm, mw) {
			return true
		}
	}
	return false
}

func (c *lexiconCoverage) matchesSearchTargetWithRef(target string, langs []string) bool {
	return c.matchesSearchTarget(target, langs, true)
}
