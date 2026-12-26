package audit

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/linguistics"
	"github.com/rfc1180/englessias/internal/matcher"
	"github.com/rfc1180/englessias/internal/privacy"
)

const (
	maxStepDeltaSec = 90.0
	openingMaxStep  = 3
)

type auditRegexSet struct {
	clarification, agentConfusion, xmlTag, redactedTag, nonAlnumASCII  *regexp.Regexp
	toolMemory, toolGrep, toolFind, toolPatternVal, homePathPrefix     *regexp.Regexp
	techHostID, snippetURL, snippetLocalPath, snippetUUID, emptyParens *regexp.Regexp
}

var (
	routineTechWords   = linguistics.WordSet(`api json jsonl yaml yml toml xml html http https css sql git file files dir test tests main init diff log logs path port host url uri ssh ssl tls dns tcp udp cpu ram gpu ssd env src bin tmp app web dev cli sdk utf ascii regex grep ripgrep find bash zsh npm pip node python script config status error debug info warn true false null none build check code line text data list name type value key item user func class import export return async await const index query token tokens server client branch commit bytes truncated com org net www run_command read_file write_file edit_file stdout stderr stdin exit output current existing exists required completes cover evidence documents scope context runtime worktree browser exec scratch antigravity-cli user_input tool_calls system_message planner_response tool_result tool_output session_meta turn_context event_msg response_item input_text output_text function_call custom_tool_call tool_use cache session sessions progress private public markdown`)
	auditCommonRuWords = linguistics.WordSet(`кэш кеш кэша кеша кэшу кешу кэше кеше кэшем кешем кэшей кешей исследование исследования исследований исследовать исследуй исследовал исследовала исследовали исследовании исследованию исследованием исследованиям исследованиях компания компании компаний компаниям компанию компанией компаниею компаниями компаниях почта почты почте почту почтой почтою почтам почтами почтах почти превью архив архива архиву архиве архивом архивы архивов архивам архивах архивами архивный архивная архивное архивные архивного архивных мышление мышления мышлению мышлении мышлением подход подхода подходу подходом подходе подходы`)

	// Strictly inflectional Russian noun/adjective case endings for unsupervised audit clustering
	// (no trailing "-с" or derivational "-н" stripping, avoiding false merges between unrelated stems).
	auditRuClusterEndings = strings.Fields("иями ями ами ого его ому ему ыми ими ою ею ией иею иям иях ой ей ом ем ов ев ам ям ах ях ия ие ий ию ии ый ая яя ое ее ые ую юю ым им ых их у ю а я е и ы о ь")
	auditRuObliqueEndings = strings.Fields("иями ями ами ого его ому ему ыми ими ою ею ией иею иям иях ой ей ом ем ов ев ам ям ах ях ую юю ым им ых их ию у ю е ы")
	auditRuHardSeriesEnds = linguistics.WordSet("а ы у ой ою ом ов ам ами ах")

	getAuditRe = sync.OnceValue(func() auditRegexSet {
		return auditRegexSet{
			clarification:    regexp.MustCompile(`(?i)(?:я\s+имел(?:а)?\s+в\s+виду|имелось\s+в\s+виду|имею\s+в\s+виду\s+не\s+|я\s+сказал(?:а)?\s+\S+\s*,?\s*а\s+(?:написал[ао]?|распознал[ао]?|вышло)|вместо\s+\S+\s+(?:написал[ао]?|распознал[ао]?|вышло|получилось)|диктовк\p{L}*\s+(?:криво|неправильно|переврал\p{L}*|испортил\p{L}*|написал\p{L}*)|(?:не\s+то|нет)[.,!]?\s+я\s+(?:про|имел)|это\s+не\s+про\s+\S+\s*,?\s*а\s+про\s+|i\s+meant\s+|not\s+\S+\s*,\s*i\s+mean|what\s+i\s+meant\s+(?:was|is)|dictation\s+(?:wrote|typed|mangled)|me\s+refiero\s+a|quise\s+decir|no\s+me\s+refiero|quer[ií]a\s+decir|ich\s+meinte|statt\s+\S+\s+schrieb|damit\s+meinte\s+ich|je\s+voulais\s+dire|je\s+parlais\s+de|je\s+ne\s+parle\s+pas\s+de|eu\s+quis\s+dizer|mia[łl](?:em|am)\s+na\s+my[śs]li|chodzi[łl]o\s+mi\s+o|я\s+мав\s+на\s+увазі|я\s+мала\s+на\s+увазі|малося\s+на\s+увазі)`),
			agentConfusion:   regexp.MustCompile(`(?i)(?:что\s+вы\s+имеете\s+в\s+виду|не\s+наш[её]л\s+упоминаний|непонятн\p{L}+\s+термин|уточните\s*,?\s*что\s+такое|не\s+уверен\s*,?\s*что\s+такое|what\s+do\s+you\s+mean\s+by|couldn'?t\s+find\s+any\s+reference\s+to|not\s+sure\s+what\s+you\s+mean\s+by|a\s+qu[eé]\s+te\s+refieres\s+con|no\s+encontr[eé]\s+ninguna\s+referencia\s+a|was\s+meinst\s+du\s+mit|was\s+meinen\s+sie\s+mit|konnte\s+keinen\s+hinweis\s+auf|que\s+veux[- ]tu\s+dire\s+par|que\s+voulez[- ]vous\s+dire\s+par|je\s+n'ai\s+trouv[eé]\s+aucune\s+r[eé]f[eé]rence|o\s+que\s+voc[eê]\s+quer\s+dizer\s+com|co\s+masz\s+na\s+my[śs]li\s+przez|що\s+ви\s+маєте\s+на\s+увазі|не\s+знайшов\s+згадок)`),
			xmlTag:           regexp.MustCompile(`<[^>]{1,200}>`),
			redactedTag:      regexp.MustCompile(`<REDACTED:[^>]+>`),
			nonAlnumASCII:    regexp.MustCompile(`[^a-z0-9]`),
			toolMemory:       regexp.MustCompile(`(?i)(?:\benglessias\b|\btranscript\.jsonl\b|\bmemories\b|\blexicon\b|\bsession[-_.\s]*search\b|\bhistory[-_.\s]*search\b|\bmemory[-_.\s]*(?:search|lookup|find)\b)`),
			toolGrep:         regexp.MustCompile(`(?i)(?:^|[;&|"'` + "`" + `({\[,:/\s])(?:rg|ripgrep|grep|egrep|fgrep|ag|ack)\b|"(?:query|regex|search_term|fixedstrings|matchperline|grep)"\s*:`),
			toolFind:         regexp.MustCompile(`(?i)(?:^|[;&|"'` + "`" + `({\[,:/\s])(?:find|fd|ls|tree|locate|glob)\b|"(?:glob|glob_pattern|file_pattern|searchdirectory|includes|extensions|maxdepth)"\s*:`),
			toolPatternVal:   regexp.MustCompile(`(?i)"pattern"\s*:\s*"([^"]+)"`),
			homePathPrefix:   regexp.MustCompile(`/(?:Users|home)/[^/\s"'` + "`" + `,;)}\]]+(?:/|\b)|[A-Za-z]:\\+[Uu]sers\\+[^\\\s"'` + "`" + `,;)}\]]+(?:\\+|\b)`),
			techHostID:       regexp.MustCompile(`^[a-z][a-z0-9_-]*-[0-9]{5,}$`),
			snippetURL:       regexp.MustCompile(`(?i)(?:https?|file)://[^\s"'` + "`" + `)\]}<>]+`),
			snippetLocalPath: regexp.MustCompile(`(?:/(?:Users|home|private|var|tmp|opt|etc|Library)/[^\s"'` + "`" + `)\]}<>]+|~/[^\s"'` + "`" + `)\]}<>]+|[A-Za-z]:\\[^\s"'` + "`" + `)\]}<>]+)`),
			snippetUUID:      regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`),
			emptyParens:      regexp.MustCompile(`\(\s*\)`),
		}
	})
)

func classifySearchTool(query string, isMem bool) string {
	re, q := getAuditRe(), strings.TrimSpace(query)
	switch {
	case isMem || (q != "" && re.toolMemory.MatchString(q)):
		return "memory_history"
	case q == "":
		return "other_search"
	case re.toolGrep.MatchString(q):
		return "grep_search"
	case re.toolFind.MatchString(q):
		return "find_ls"
	}
	if m := re.toolPatternVal.FindStringSubmatch(q); len(m) == 2 {
		if strings.ContainsAny(m[1], "*?") || strings.HasPrefix(m[1], ".") {
			return "find_ls"
		}
		return "grep_search"
	}
	return "other_search"
}

func hasAnySubstr(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// MatchClarification reports whether text contains a multilingual user clarification cue.
func MatchClarification(text string) bool {
	if text == "" {
		return false
	}
	low := strings.ToLower(text)
	if !hasAnySubstr(low,
		"в виду", "сказал", "вместо", "диктовк", "не то", "не про", "я про ",
		"meant", "mean", "dictation", "refiero", "decir", "meinte", "statt",
		"voulais", "parl", "dizer", "my", "chodzi", "уваз",
	) {
		return false
	}
	return getAuditRe().clarification.MatchString(text)
}

// MatchAgentConfusion reports whether text contains a multilingual agent confusion cue.
func MatchAgentConfusion(text string) bool {
	if text == "" {
		return false
	}
	low := strings.ToLower(text)
	if !hasAnySubstr(low,
		"имеете в виду", "упоминан", "термин", "что такое",
		"mean by", "reference", "refieres", "referencia",
		"meinst", "meinen", "hinweis", "veux", "voulez", "aucune",
		"quer dizer", "masz", "уваз", "згадок",
	) {
		return false
	}
	return getAuditRe().agentConfusion.MatchString(text)
}

func isRoutineOrCommon(w string, langs []string) bool {
	return routineTechWords[w] || auditCommonRuWords[w] || linguistics.IsCommonWord(w, langs)
}

const maxTurnAnalyzeBytes = 24_000

func redactTurnOnce(rawText string) string {
	if rawText == "" {
		return ""
	}
	if len(rawText) > maxTurnAnalyzeBytes {
		rawText = TruncateRunes(rawText, 6000)
	}
	return privacy.RedactSensitive(matcher.StripFencedCode(rawText))
}

func extractRareUserTokens(text string, langs []string) map[string]bool {
	if text == "" {
		return nil
	}
	return extractRareUserTokensFromRedacted(redactTurnOnce(text), langs)
}

func cleanRedactedForTokens(redacted string) string {
	re := getAuditRe()
	step1 := redacted
	if strings.Contains(step1, "<REDACTED:") {
		step1 = re.redactedTag.ReplaceAllString(step1, " ")
	}
	if strings.IndexByte(step1, '<') >= 0 {
		step1 = re.xmlTag.ReplaceAllString(step1, " ")
	}
	step2 := step1
	if strings.IndexByte(step2, '/') >= 0 || strings.IndexByte(step2, '\\') >= 0 {
		step2 = re.homePathPrefix.ReplaceAllString(step2, " ")
	}
	cleaned := step2
	if strings.Contains(cleaned, "://") || strings.IndexByte(cleaned, '/') >= 0 || strings.IndexByte(cleaned, '\\') >= 0 {
		cleaned = matcher.StripURLsAndPaths(cleaned)
	}
	return cleaned
}

func extractUserTokensAndAcronymsFromRedacted(redacted string, langs []string) (map[string]bool, map[string]bool) {
	if redacted == "" {
		return nil, nil
	}
	re := getAuditRe()
	cleaned := cleanRedactedForTokens(redacted)
	out := make(map[string]bool)
	var acronyms map[string]bool
	for _, tok := range linguistics.Tokenize(linguistics.NormalizeText(cleaned)) {
		rl := utf8.RuneCountInString(tok)
		if rl >= 2 && rl <= 3 && isValidShortAcronym(tok, langs) {
			if acronyms == nil {
				acronyms = make(map[string]bool, 4)
			}
			acronyms[tok] = true
		}
		if rl >= 3 && rl <= 26 && strings.ContainsFunc(tok, func(r rune) bool { return r < '0' || r > '9' }) &&
			!re.techHostID.MatchString(tok) &&
			!isRoutineOrCommon(tok, langs) && !linguistics.IsCommonVerbOrWord(tok, langs) &&
			!slices.ContainsFunc(linguistics.StemVariants(tok, langs), func(st string) bool {
				return isRoutineOrCommon(st, langs) || linguistics.IsCommonVerbOrWord(st, langs)
			}) {
			out[tok] = true
		}
	}
	return out, acronyms
}

func extractRareUserTokensFromRedacted(redacted string, langs []string) map[string]bool {
	rare, _ := extractUserTokensAndAcronymsFromRedacted(redacted, langs)
	return rare
}

type preparedSnippet struct {
	cleaned   string
	norm      string
	runes     []rune
	normRunes []rune
}

func prepareSnippetFromRedacted(redacted string) preparedSnippet {
	if redacted == "" {
		return preparedSnippet{}
	}
	re := getAuditRe()
	cleaned := redacted
	if strings.IndexByte(cleaned, '<') >= 0 {
		cleaned = re.xmlTag.ReplaceAllString(cleaned, " ")
	}
	if strings.Contains(cleaned, "://") {
		cleaned = re.snippetURL.ReplaceAllString(cleaned, " ")
	}
	if strings.IndexByte(cleaned, '/') >= 0 || strings.IndexByte(cleaned, '\\') >= 0 {
		cleaned = re.snippetLocalPath.ReplaceAllString(cleaned, " ")
		cleaned = re.homePathPrefix.ReplaceAllString(cleaned, " ")
	}
	if strings.IndexByte(cleaned, '-') >= 0 {
		cleaned = re.snippetUUID.ReplaceAllString(cleaned, " ")
	}
	if strings.IndexByte(cleaned, '(') >= 0 {
		cleaned = re.emptyParens.ReplaceAllString(cleaned, " ")
	}
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	if cleaned == "" {
		return preparedSnippet{}
	}
	norm := linguistics.NormalizeText(cleaned)
	return preparedSnippet{
		cleaned:   cleaned,
		norm:      norm,
		runes:     []rune(cleaned),
		normRunes: []rune(norm),
	}
}

func extractContextSnippet(rawText, tok string, maxRunes int) string {
	if rawText == "" || tok == "" || maxRunes <= 0 {
		return ""
	}
	return extractContextSnippetPrepared(prepareSnippetFromRedacted(redactTurnOnce(rawText)), tok, maxRunes)
}

func extractContextSnippetPrepared(prep preparedSnippet, tok string, maxRunes int) string {
	if prep.cleaned == "" || tok == "" || maxRunes <= 0 {
		return ""
	}
	runes := prep.runes
	if len(runes) <= maxRunes {
		return prep.cleaned
	}
	// Map normalized lowercase runes to original rune positions (1:1 for NFC text).
	normRunes := prep.normRunes
	tokRunes := []rune(linguistics.NormalizeText(tok))
	pos := -1
	if len(tokRunes) > 0 && len(normRunes) >= len(tokRunes) {
		isWordRune := func(r rune) bool {
			return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || (r >= 'а' && r <= 'я')
		}
		for i := 0; i <= len(normRunes)-len(tokRunes); i++ {
			match := true
			for j := range tokRunes {
				if normRunes[i+j] != tokRunes[j] {
					match = false
					break
				}
			}
			if !match {
				continue
			}
			leftOK := i == 0 || !isWordRune(normRunes[i-1])
			rightOK := i+len(tokRunes) == len(normRunes) || !isWordRune(normRunes[i+len(tokRunes)])
			if leftOK && rightOK {
				pos = i
				break
			}
			if pos < 0 {
				pos = i
			}
		}
	}
	if pos < 0 {
		return TruncateRunes(prep.cleaned, maxRunes)
	}
	// Scale pos safely if NFD composition changed rune length slightly.
	if len(normRunes) != len(runes) && len(normRunes) > 0 {
		pos = min(len(runes)-1, pos*len(runes)/len(normRunes))
	}
	tokLen := max(1, len(tokRunes))
	innerMax := max(tokLen, maxRunes-2)
	if innerMax > maxRunes {
		innerMax = maxRunes
	}
	leftSpace := max(0, (innerMax-tokLen)/2)
	start := max(0, pos-leftSpace)
	end := min(len(runes), start+innerMax)
	if end-start < innerMax {
		start = max(0, end-innerMax)
	}
	// Snap window edges to whitespace boundaries without clipping the target token.
	if start > 0 {
		for k := start; k < min(pos, start+14); k++ {
			if runes[k] == ' ' {
				start = k + 1
				break
			}
		}
	}
	if end < len(runes) {
		for k := end; k > max(pos+tokLen, end-14); k-- {
			if runes[k-1] == ' ' {
				end = k - 1
				break
			}
		}
	}
	seg := strings.TrimSpace(string(runes[start:end]))
	if start > 0 {
		seg = "…" + seg
	}
	if end < len(runes) {
		seg = seg + "…"
	}
	return TruncateRunes(seg, maxRunes)
}

func isObliqueRuForm(tok string) bool {
	if utf8.RuneCountInString(tok) < 4 || !linguistics.HasCyrillic(tok) || linguistics.HasLatin(tok) {
		return false
	}
	for _, end := range auditRuObliqueEndings {
		if strings.HasSuffix(tok, end) {
			return true
		}
	}
	return false
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func setIfAbsent(m map[string]string, k, v string) {
	if _, ok := m[k]; !ok {
		m[k] = v
	}
}

type tokenMatchTables struct {
	direct, crossASCII, crossSkel map[string]string
}

func buildTokenMatchTables(tokens map[string]bool, langs []string) tokenMatchTables {
	re := getAuditRe()
	t := tokenMatchTables{make(map[string]string, len(tokens)*2), make(map[string]string), make(map[string]string)}
	ordered := sortedMapKeys(tokens)
	slices.SortFunc(ordered, func(a, b string) int {
		return cmp.Or(
			cmp.Compare(boolInt(isObliqueRuForm(a)), boolInt(isObliqueRuForm(b))),
			cmp.Compare(utf8.RuneCountInString(a), utf8.RuneCountInString(b)),
			cmp.Compare(a, b),
		)
	})
	for _, tok := range ordered {
		if utf8.RuneCountInString(tok) < 3 {
			continue
		}
		setIfAbsent(t.direct, tok, tok)
		forms := []string{tok}
		for _, st := range linguistics.StemVariants(tok, langs) {
			if utf8.RuneCountInString(st) >= 3 && !isRoutineOrCommon(st, langs) {
				forms = append(forms, st)
				setIfAbsent(t.direct, st, tok)
			}
		}
		if linguistics.IsASCII(tok) {
			continue
		}
		for _, f := range forms {
			for _, raw := range []string{linguistics.LatinFold(f), linguistics.RuToLatin(f)} {
				if v := re.nonAlnumASCII.ReplaceAllString(raw, ""); len(v) >= 3 && v != f && !isRoutineOrCommon(v, langs) {
					setIfAbsent(t.crossASCII, v, tok)
					setIfAbsent(t.direct, v, tok)
				}
			}
			if skel := linguistics.PhoneticSkeleton(f); len(skel) >= 4 && !isRoutineOrCommon(skel, langs) {
				setIfAbsent(t.crossSkel, skel, tok)
			}
		}
	}
	return t
}

func (t tokenMatchTables) matchQuery(query string, langs []string) (crossHits, targetedHits map[string]bool) {
	if query == "" || len(t.direct) == 0 {
		return nil, nil
	}
	qNorm := linguistics.NormalizeText(getAuditRe().homePathPrefix.ReplaceAllString(query, " "))
	qToks := linguistics.Tokenize(qNorm)
	qTokens, qASCII := make(map[string]bool, len(qToks)), make(map[string]bool)
	for _, qt := range qToks {
		qTokens[qt] = true
		if linguistics.IsASCII(qt) && len(qt) >= 3 && !isRoutineOrCommon(qt, langs) {
			qASCII[qt] = true
		}
	}
	origInQ := func(orig string) bool { return qTokens[orig] || strings.Contains(qNorm, orig) }
	crossHits, targetedHits = make(map[string]bool), make(map[string]bool)
	for ascVar, orig := range t.crossASCII {
		if !origInQ(orig) && (qASCII[ascVar] || (len(ascVar) >= 5 && strings.Contains(qNorm, ascVar))) {
			crossHits[orig] = true
		}
	}
	if len(t.crossSkel) > 0 {
		for qt := range qASCII {
			qSkel := linguistics.PhoneticSkeleton(qt)
			if len(qt) < 4 || len(qSkel) < 4 {
				continue
			}
			if orig, ok := t.crossSkel[qSkel]; ok {
				if !origInQ(orig) {
					crossHits[orig] = true
				}
			} else if len(qSkel) >= 6 {
				for tSkel, orig := range t.crossSkel {
					if len(tSkel) >= 6 && qSkel[0] == tSkel[0] && !origInQ(orig) && linguistics.DamerauLevenshtein(qSkel, tSkel, 1) <= 1 {
						crossHits[orig] = true
					}
				}
			}
		}
	}
	for v, orig := range t.direct {
		if qTokens[v] || (utf8.RuneCountInString(v) >= 5 && strings.Contains(qNorm, v)) {
			targetedHits[orig] = true
		}
	}
	return crossHits, targetedHits
}

func (t tokenMatchTables) copyBoth(dst map[string]bool, query string, langs []string) {
	ch, th := t.matchQuery(query, langs)
	maps.Copy(dst, ch)
	maps.Copy(dst, th)
}

func round1(v float64) float64 { return math.Round(v*10.0) / 10.0 }

func pctOf(num, den int) float64 {
	if den <= 0 {
		return 0.0
	}
	return round1(float64(num) / float64(den) * 100.0)
}

func percentileSorted(sorted []float64, pct int) float64 {
	if len(sorted) == 0 {
		return 0.0
	}
	return round1(sorted[min(len(sorted)-1, int(math.Round((float64(pct)/100.0)*float64(len(sorted)-1))))])
}

func percentile(vals []float64, pct int) float64 {
	cp := slices.Clone(vals)
	slices.Sort(cp)
	return percentileSorted(cp, pct)
}

func anonSessionID(sessionID string) string {
	if strings.HasPrefix(sessionID, "anon-") {
		return sessionID
	}
	sum := sha256.Sum256([]byte(sessionID))
	return "anon-" + hex.EncodeToString(sum[:])[:8]
}

// AuditOptions configures RunAudit.
type AuditOptions struct {
	Replay                             *Replay
	Inventory                          Inventory
	AllCandidates                      bool
	Limit, Days, TopSessions, TopTerms int
	SampleUtterances                   int
	Full                               bool
	ControlCues                        bool
	SinceCheckpoint, SaveCheckpoint    bool
	SaveBaseline, Redact, AllTurns     bool
	Uncovered                          bool
	LexiconPath                        string
	Base                               string
	ChatFiles                          []ChatFileRef
	Sources                            []config.SourceSpec
	SinceTS                            float64
	Languages                          []string
	SkipPrefixes                       []string
}

// FrictionSessionRecord summarizes a high-friction session.
type FrictionSessionRecord struct {
	Date           string   `json:"date"`
	Source         string   `json:"source"`
	SessionID      string   `json:"session_id"`
	FrictionSec    float64  `json:"friction_sec"`
	FrictionTokens int      `json:"friction_tokens"`
	SearchCalls    int      `json:"search_calls"`
	Reasons        []string `json:"reasons"`
	HuntedTerms    []string `json:"hunted_terms"`
	PromptPreview  string   `json:"prompt_preview,omitempty"`
}

// RecurringTermRecord tracks a recurring or hunted candidate term cluster.
type RecurringTermRecord struct {
	SpellingSessions map[string]int `json:"spelling_sessions,omitempty"`
	SourceSessions   map[string]int `json:"source_sessions,omitempty"`
	Term             string         `json:"term"`
	Variants         []string       `json:"variants,omitempty"`
	Sessions         int            `json:"sessions"`
	PainSessions     int            `json:"pain_sessions"`
	FrictionSec      float64        `json:"friction_sec"`
	Examples         []string       `json:"examples,omitempty"`
}

// DailyPoint summarizes term-friction metrics for a single UTC calendar day.
type DailyPoint struct {
	Date             string  `json:"date"`
	Sessions         int     `json:"sessions"`
	FrictionSessions int     `json:"friction_sessions"`
	FrictionPct      float64 `json:"friction_pct"`
	FrictionSec      float64 `json:"friction_sec"`
}

// AuditReport is the JSON/Markdown/HTML output of `englessias audit`.
type AuditReport struct {
	Replay                    *ReplayReport              `json:"replay,omitempty"`
	InventoryChecked          int                        `json:"inventory_checked,omitempty"`
	InventoryMatches          []InventoryMatch           `json:"inventory_matches,omitempty"`
	SourceCoverage            map[string]*SourceCoverage `json:"source_coverage"`
	CandidateCounts           map[string]CandidateCount  `json:"candidate_counts"`
	CheckpointWarning         string                     `json:"checkpoint_warning,omitempty"`
	GeneratedAt               string                     `json:"generated_at"`
	BaselineTS                float64                    `json:"baseline_ts"`
	SessionsScanned           int                        `json:"sessions_scanned"`
	SkippedAutomatedSessions  int                        `json:"skipped_automated_sessions,omitempty"`
	Sources                   map[string]int             `json:"sources"`
	Models                    map[string]int             `json:"models,omitempty"`
	SourcesUsed               []config.SourceSpec        `json:"sources_used"`
	UserMessages              int                        `json:"user_messages"`
	ChatsWithTermFriction     int                        `json:"chats_with_term_friction"`
	ChatsWithTermFrictionPct  float64                    `json:"chats_with_term_friction_pct"`
	ClarificationSessions     int                        `json:"clarification_sessions"`
	AgentConfusionSessions    int                        `json:"agent_confusion_sessions"`
	MemoryLookupSessions      int                        `json:"memory_lookup_sessions"`
	CrossScriptSearchSessions int                        `json:"cross_script_search_sessions"`
	TargetedSearchSessions    int                        `json:"targeted_search_sessions"`
	HookAssistedSessions      int                        `json:"hook_assisted_sessions"`
	TargetedSearchCalls       int                        `json:"targeted_search_calls"`
	TotalSearchToolCalls      int                        `json:"total_search_tool_calls"`
	FrictionWallTimeSec       float64                    `json:"friction_wall_time_sec"`
	FrictionWallTimeMin       float64                    `json:"friction_wall_time_min"`
	FrictionSecMedian         float64                    `json:"friction_sec_median"`
	FrictionSecMean           float64                    `json:"friction_sec_mean"`
	FrictionSecP90            float64                    `json:"friction_sec_p90"`
	FrictionSecMax            float64                    `json:"friction_sec_max"`
	FrictionTokens            int                        `json:"friction_tokens"`
	ToolBreakdown             map[string]int             `json:"tool_breakdown,omitempty"`
	DailyTrend                []DailyPoint               `json:"daily_trend,omitempty"`
	TopFrictionSessions       []FrictionSessionRecord    `json:"top_friction_sessions"`
	TopRecurringTerms         []RecurringTermRecord      `json:"top_recurring_terms"`
	TopRecurringAcronyms      []RecurringTermRecord      `json:"top_recurring_acronyms,omitempty"`
	TopRecurringPhrases       []RecurringPhraseRecord    `json:"top_recurring_phrases,omitempty"`
	TopShortUtterances        []RecurringPhraseRecord    `json:"top_short_utterances,omitempty"`
	ShortUtteranceSample      []RecurringPhraseRecord    `json:"short_utterance_sample,omitempty"`
	ControlLanguageCues       []RecurringPhraseRecord    `json:"control_language_cues,omitempty"`
	DetectedCorrections       []CorrectionRecord         `json:"detected_corrections,omitempty"`
	RecurringSearchTargets    []SearchTargetRecord       `json:"recurring_search_targets,omitempty"`
	CoverageStats             *CoverageStats             `json:"coverage_stats,omitempty"`
	CheckpointSinceTS         float64                    `json:"checkpoint_since_ts,omitempty"`
	CheckpointSavedTo         string                     `json:"checkpoint_saved_to,omitempty"`
	BaselineSavedTo           string                     `json:"baseline_saved_to,omitempty"`
	BaselineWarning           string                     `json:"baseline_warning,omitempty"`
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func effectiveLangs(explicit, fromCfg []string) []string {
	if len(explicit) > 0 {
		return explicit
	}
	if len(fromCfg) > 0 {
		return fromCfg
	}
	return []string{"ru", "en"}
}

func sumFrictionSteps(t ParsedTurn, frictionSteps map[int]bool) (sec float64, tok int) {
	if len(frictionSteps) == 0 || len(t.Events) == 0 {
		return 0, 0
	}
	prevTS, hasPrevTS, stepSec := t.StartTS, t.HasStartTS, make(map[int]float64)
	for _, ev := range t.Events {
		delta := 0.0
		if ev.HasTS && hasPrevTS && ev.TS >= prevTS {
			delta = min(maxStepDeltaSec, ev.TS-prevTS)
		}
		if frictionSteps[ev.ModelStep] {
			stepSec[ev.ModelStep] = min(maxStepDeltaSec, stepSec[ev.ModelStep]+delta)
			tok += ev.Tokens
		}
		if ev.HasTS && (!hasPrevTS || ev.TS > prevTS) {
			prevTS, hasPrevTS = ev.TS, true
		}
	}
	steps := make([]int, 0, len(stepSec))
	for step := range stepSec {
		steps = append(steps, step)
	}
	slices.Sort(steps)
	for _, step := range steps {
		sec += stepSec[step]
	}
	return sec, tok
}

// RunAudit scans local JSONL sessions read-only and quantifies term-lookup friction.
func RunAudit(opts AuditOptions) AuditReport {
	scanStartTS := float64(time.Now().UnixNano()) / 1e9
	effectiveLimit := cmp.Or(opts.Limit, 80)
	if opts.Full {
		effectiveLimit = maxFullCorpusFiles
	}
	opts.TopSessions = max(0, opts.TopSessions)
	sampleLimit := min(max(0, opts.SampleUtterances), maxSampleUtterances)
	collectSample := sampleLimit > 0 && !opts.Redact
	collectControlCues := opts.ControlCues && !opts.Redact
	sinceTS := opts.SinceTS
	strictSince := false
	var checkpointSinceTS float64
	if sinceTS <= 0 && opts.SinceCheckpoint {
		if st, ok, err := LoadScanState(opts.Base); err == nil && ok {
			sinceTS, strictSince, checkpointSinceTS = st.LastScanTS, true, st.LastScanTS
		}
	}
	if sinceTS <= 0 && opts.Days > 0 {
		sinceTS = float64(time.Now().Unix()) - float64(opts.Days)*86400.0
	}
	cfg, _ := config.Load(opts.Base, false)
	langs, sourcesUsed, files := effectiveLangs(opts.Languages, cfg.Languages), opts.Sources, opts.ChatFiles
	skipPrefixes := opts.SkipPrefixes
	if skipPrefixes == nil {
		skipPrefixes = cfg.SkipPrefixes
	}
	normSkipPrefixes := make([]string, 0, len(skipPrefixes))
	for _, p := range skipPrefixes {
		if lp := strings.ToLower(strings.TrimSpace(p)); lp != "" {
			normSkipPrefixes = append(normSkipPrefixes, lp)
		}
	}
	matchesSkipPrefix := func(prompt string) bool {
		if len(normSkipPrefixes) == 0 {
			return false
		}
		low := strings.ToLower(strings.TrimSpace(prompt))
		for _, p := range normSkipPrefixes {
			if strings.HasPrefix(low, p) {
				return true
			}
		}
		return false
	}
	if sourcesUsed == nil {
		sourcesUsed = cfg.HistorySources
	}
	if sourcesUsed == nil {
		sourcesUsed = []config.SourceSpec{}
	}
	counts := make(sourceCounts)
	if files == nil {
		// Classify every file by date before bounding the queues. Otherwise
		// old files beyond the discovery cap look like pending new work.
		files = discoverChatFiles(sourcesUsed, math.MaxInt, opts.Base, counts)
	} else {
		for _, ref := range files {
			stats := counts.source(ref.App)
			stats.Matched++
			stats.NotScanned++
		}
	}

	type datedFile struct {
		mtime float64
		ref   ChatFileRef
	}
	type targetSessStats struct {
		calls int
		kinds map[string]int
	}
	type deferredSegment struct {
		segHash     uint64
		phrases     map[string]bool
		controlCues map[string]bool
	}
	type deferredLongTurn struct {
		key                string
		sessNum            int
		segments           []deferredSegment
		phraseExamples     map[string]string
		controlCueExamples map[string]string
		corrections        []rawCorrectionMatch
	}
	type sessionAnalysis struct {
		replay              *ReplayReport
		app                 string
		model               string
		userMessages        int
		searchToolCalls     int
		dateStr             string
		tokens              map[string]bool
		acronyms            map[string]bool
		acronymPain         map[string]bool
		phrases             map[string]bool
		utterances          map[string]bool
		sampleUtterances    map[string]bool
		controlCues         map[string]bool
		termAnyExamples     map[string]string
		termPainExamples    map[string]string
		acronymAnyExamples  map[string]string
		acronymPainExamples map[string]string
		phraseExamples      map[string]string
		utteranceExamples   map[string]string
		controlCueExamples  map[string]string
		corrections         []rawCorrectionMatch
		longTurns           []deferredLongTurn
		targets             map[string]*targetSessStats
		toolBreakdown       map[string]int
		explicitHunted      map[string]bool
		hunted              []string
		termSec             map[string]float64
		clarifTokens        map[string]bool
		hasHookCtx          bool
		clarif              bool
		confuse             bool
		mem                 bool
		cross               bool
		targeted            bool
		targetedCalls       int
		frictionTokens      int
		frictionSec         float64
		hasFriction         bool
		frictionRec         FrictionSessionRecord
	}
	type fileParseResult struct {
		app      string
		info     readInfo
		analysis *sessionAnalysis
	}
	type sourceQueue struct {
		app      string
		files    []datedFile
		idx      int
		attempts int
		buf      []fileParseResult
		bufIdx   int
	}
	queueByApp := make(map[string]*sourceQueue)
	var queues []*sourceQueue
	for _, ref := range files {
		if info, err := os.Stat(ref.Path); err == nil && !info.IsDir() {
			mt := float64(info.ModTime().UnixNano()) / 1e9
			inWindow := sinceTS <= 0 || (strictSince && mt > sinceTS) || (!strictSince && mt >= sinceTS)
			if inWindow {
				q := queueByApp[ref.App]
				if q == nil {
					q = &sourceQueue{app: ref.App}
					queueByApp[ref.App] = q
					queues = append(queues, q)
				}
				q.files = append(q.files, datedFile{mt, ref})
			} else {
				counts[ref.App].OutsideWindow++
				counts[ref.App].NotScanned--
			}
		} else {
			counts[ref.App].record(readInfo{Unreadable: true}, 0)
		}
	}
	for _, q := range queues {
		slices.SortFunc(q.files, func(a, b datedFile) int {
			return cmp.Or(cmp.Compare(b.mtime, a.mtime), cmp.Compare(a.ref.Path, b.ref.Path))
		})
	}

	now := time.Now().UTC()
	rep := AuditReport{
		SourceCoverage: counts, CandidateCounts: make(map[string]CandidateCount),
		GeneratedAt: now.Format("2006-01-02T15:04:05Z"), BaselineTS: math.Round(float64(now.UnixNano())/1e6) / 1000.0,
		Sources: make(map[string]int), SourcesUsed: sourcesUsed,
		ToolBreakdown:     map[string]int{"grep_search": 0, "find_ls": 0, "memory_history": 0, "other_search": 0},
		CheckpointSinceTS: checkpointSinceTS,
	}

	if opts.Replay != nil {
		rep.Replay = &ReplayReport{AddedTerms: map[string]int{}, RemovedTerms: map[string]int{}}
	}
	var frictionSessSecs []float64
	var frictionRecords []FrictionSessionRecord
	termSessSet := make(map[string]map[int]bool)
	termPainSessSet := make(map[string]map[int]bool)
	termSessSec := make(map[string]map[int]float64)
	termExplicitHunted := make(map[string]bool)
	termPainExamples := make(map[string][]string)
	termAnyExamples := make(map[string][]string)
	acronymSessSet := make(map[string]map[int]bool)
	acronymPainSessSet := make(map[string]map[int]bool)
	acronymPainExamples := make(map[string][]string)
	acronymAnyExamples := make(map[string][]string)
	phraseSessSet := make(map[string]map[int]bool)
	phraseExamples := make(map[string][]string)
	utteranceSessSet := make(map[string]map[int]bool)
	utteranceExamples := make(map[string][]string)
	var sampleUtteranceSessSet map[string]map[int]bool
	if collectSample {
		sampleUtteranceSessSet = make(map[string]map[int]bool)
	}
	var controlCueSessSet map[string]map[int]bool
	var controlCueExamples map[string][]string
	if collectControlCues {
		controlCueSessSet = make(map[string]map[int]bool)
		controlCueExamples = make(map[string][]string)
	}
	var rawCorrections []rawCorrectionMatch
	templateKeySess := make(map[string]map[int]bool)
	boilerplateLineSess := make(map[uint64]map[int]bool)
	var deferredLongTurns []deferredLongTurn
	targetSessSet := make(map[string]map[int]bool)
	targetCalls := make(map[string]int)
	targetKinds := make(map[string]map[string]int)
	appendExample := func(dst map[string][]string, tok, snip string) {
		if opts.Redact || snip == "" || len(dst[tok]) >= 2 || slices.Contains(dst[tok], snip) {
			return
		}
		dst[tok] = append(dst[tok], snip)
	}
	markSess := func(m map[string]map[int]bool, tok string, sid int) {
		if m[tok] == nil {
			m[tok] = make(map[int]bool, 2)
		}
		m[tok][sid] = true
	}
	markSessHash := func(m map[uint64]map[int]bool, h uint64, sid int) {
		if m[h] == nil {
			m[h] = make(map[int]bool, 2)
		}
		m[h][sid] = true
	}
	type dailyBucket struct {
		sessions, frictionSessions int
		frictionSec                float64
	}
	dailyBuckets := make(map[string]*dailyBucket)

	// Pure, goroutine-safe per-session analysis (computes RedactSensitive & preparedSnippet ONCE per turn).
	analyzeChat := func(app string, chat *ChatTurn) *sessionAnalysis {
		sa := &sessionAnalysis{
			app:             app,
			model:           chat.Model,
			userMessages:    len(chat.UserMessages),
			searchToolCalls: chat.SearchToolCalls,
			tokens:          make(map[string]bool),
			acronyms:        make(map[string]bool),
			acronymPain:     make(map[string]bool),
			phrases:         make(map[string]bool),
			utterances:      make(map[string]bool),
			explicitHunted:  make(map[string]bool),
			termSec:         make(map[string]float64),
			clarifTokens:    make(map[string]bool),
			hasHookCtx:      len(chat.HookInjectedTerms) > 0,
		}
		if collectControlCues {
			sa.controlCues = make(map[string]bool)
		}
		if !opts.Redact {
			sa.termAnyExamples = make(map[string]string)
			sa.termPainExamples = make(map[string]string)
			sa.acronymAnyExamples = make(map[string]string)
			sa.acronymPainExamples = make(map[string]string)
			sa.phraseExamples = make(map[string]string)
			sa.utteranceExamples = make(map[string]string)
			if collectControlCues {
				sa.controlCueExamples = make(map[string]string)
			}
		}

		if opts.Replay != nil {
			sa.replay = opts.Replay.compare(chat, opts.Redact)
		}
		turns := chat.Turns
		if len(turns) == 0 {
			for _, m := range chat.UserMessages {
				turns = append(turns, ParsedTurn{UserText: m})
			}
		}

		sessHuntedSeen := make(map[string]bool)
		var sessReasons, sessHookParts []string
		var sessFrictionSearchCalls int
		var firstFrictionPrompt string
		singleMassive := len(turns) == 1 && utf8.RuneCountInString(turns[0].UserText) > 2500
		chatTS := cmp.Or(chat.FirstTS, chat.Mtime)
		if chatTS > 0 {
			sa.dateStr = time.Unix(int64(chatTS), 0).UTC().Format("2006-01-02")
		}

		for _, t := range turns {
			redacted := redactTurnOnce(t.UserText)
			tTokens, tAcronyms := extractUserTokensAndAcronymsFromRedacted(redacted, langs)
			maps.Copy(sa.tokens, tTokens)
			maps.Copy(sa.acronyms, tAcronyms)

			// Prepare cleaned snippet text ONCE per turn for tokens, acronyms, phrases, utterances, and corrections.
			var prep preparedSnippet
			prepReady := false
			getPrep := func() preparedSnippet {
				if !prepReady {
					prep = prepareSnippetFromRedacted(redacted)
					prepReady = true
				}
				return prep
			}

			if !opts.Redact && len(tTokens) <= 30 && len(tTokens) > 0 {
				p := getPrep()
				for tok := range tTokens {
					if _, exists := sa.termAnyExamples[tok]; !exists {
						if snip := extractContextSnippetPrepared(p, tok, 70); snip != "" {
							sa.termAnyExamples[tok] = snip
						}
					}
				}
			}
			if !opts.Redact && len(tAcronyms) <= 20 && len(tAcronyms) > 0 {
				p := getPrep()
				for acr := range tAcronyms {
					if _, exists := sa.acronymAnyExamples[acr]; !exists {
						if snip := extractContextSnippetPrepared(p, acr, 70); snip != "" {
							sa.acronymAnyExamples[acr] = snip
						}
					}
				}
			}
			// Orthogonal discovery layers: recurring 2-3 word phrases, short conversational utterances, explicit user corrections.
			if !singleMassive && redacted != "" {
				p := getPrep()
				if !isInstructionTemplatePrompt(p.norm) {
					tKey := templatePromptKey(p)
					isLongTurn := tKey != "" || len(p.runes) >= boilerplateTurnMinRunes
					turnTS := chatTS
					if t.HasStartTS && t.StartTS > 0 {
						turnTS = t.StartTS
					}
					turnDate := sa.dateStr
					if turnTS > 0 {
						turnDate = time.Unix(int64(turnTS), 0).UTC().Format("2006-01-02")
					}
					corr := extractCorrectionMatchesPrepared(p, turnDate, app, chat.SessionID, turnTS, opts.Redact)
					if isLongTurn {
						// Defer long turns (>=120 runes) so both repeated pasted whole prompts (>=180 runes, >=4 sessions)
						// and repeated verbatim lines/sentences (>=24 runes, >=4 sessions) are suppressed cleanly.
						cleaned := cleanRedactedForClauses(redacted)
						segs := splitBoilerplateSegments(cleaned)
						var perSegCues []map[string]bool
						if collectControlCues && len(segs) > 0 {
							perSegCues = extractControlCuesBySegments(redacted, segs)
						}
						var deferredSegs []deferredSegment
						var ltEx, ltCtrlEx map[string]string
						phraseWordsSeen := 0
						for i, seg := range segs {
							segPhrases := extractUserPhrasesFromCleanedSegment(seg.text, &phraseWordsSeen)
							var segCues map[string]bool
							if i < len(perSegCues) {
								segCues = perSegCues[i]
							}
							if seg.segHash == 0 && len(segPhrases) == 0 && len(segCues) == 0 {
								continue
							}
							deferredSegs = append(deferredSegs, deferredSegment{
								segHash:     seg.segHash,
								phrases:     segPhrases,
								controlCues: segCues,
							})
							if !opts.Redact && len(segPhrases) > 0 {
								if ltEx == nil {
									ltEx = make(map[string]string, len(segPhrases))
								}
								for ph := range segPhrases {
									if _, exists := ltEx[ph]; !exists {
										if snip := extractContextSnippetPrepared(p, ph, 70); snip != "" {
											ltEx[ph] = snip
										}
									}
								}
							}
							if !opts.Redact && len(segCues) > 0 {
								if ltCtrlEx == nil {
									ltCtrlEx = make(map[string]string, len(segCues))
								}
								for cc := range segCues {
									if _, exists := ltCtrlEx[cc]; !exists {
										if snip := extractContextSnippetPrepared(p, cc, 70); snip != "" {
											ltCtrlEx[cc] = snip
										}
									}
								}
							}
						}
						sa.longTurns = append(sa.longTurns, deferredLongTurn{
							key:                tKey,
							segments:           deferredSegs,
							phraseExamples:     ltEx,
							controlCueExamples: ltCtrlEx,
							corrections:        corr,
						})
					} else {
						phrases := extractUserPhrasesFromRedacted(redacted)
						for ph := range phrases {
							sa.phrases[ph] = true
							if !opts.Redact {
								if _, exists := sa.phraseExamples[ph]; !exists {
									if snip := extractContextSnippetPrepared(p, ph, 70); snip != "" {
										sa.phraseExamples[ph] = snip
									}
								}
							}
						}
						if collectControlCues {
							for cc := range extractControlCuesFromRedacted(redacted) {
								sa.controlCues[cc] = true
								if !opts.Redact {
									if _, exists := sa.controlCueExamples[cc]; !exists {
										if snip := extractContextSnippetPrepared(p, cc, 70); snip != "" {
											sa.controlCueExamples[cc] = snip
										}
									}
								}
							}
						}
						if len(corr) > 0 {
							sa.corrections = append(sa.corrections, corr...)
						}
					}
					if tKey == "" {
						if utts := extractShortUtterancesFromRedacted(redacted); len(utts) > 0 {
							var uttEx string
							if !opts.Redact && p.cleaned != "" && !strings.Contains(p.cleaned, "<REDACTED:") && !privacy.ContainsSensitiveData(p.cleaned) {
								uttEx = TruncateRunes(p.cleaned, 70)
							}
							for u := range utts {
								sa.utterances[u] = true
								if uttEx != "" {
									if _, exists := sa.utteranceExamples[u]; !exists {
										sa.utteranceExamples[u] = uttEx
									}
								}
							}
						}
						if collectSample && !strings.Contains(t.UserText, "```") {
							if su := extractShortUtterancePoolFromRedacted(redacted); su != "" {
								if sa.sampleUtterances == nil {
									sa.sampleUtterances = make(map[string]bool, 4)
								}
								sa.sampleUtterances[su] = true
							}
						}
					}
				}
			}
			// Orthogonal discovery layer 3: recurring normalized search targets across all search tool calls
			// plus acronym search-hunt tracking (read-only, does not alter session friction metrics).
			for _, ev := range t.Events {
				if ev.Kind == "tool" && (ev.IsLocal || ev.IsMemory) && ev.Query != "" {
					kind := classifySearchTool(ev.Query, ev.IsMemory)
					for _, tgt := range extractSearchTargets(ev.Query, ev.IsMemory, langs) {
						if sa.targets == nil {
							sa.targets = make(map[string]*targetSessStats)
						}
						st := sa.targets[tgt]
						if st == nil {
							st = &targetSessStats{kinds: make(map[string]int, 2)}
							sa.targets[tgt] = st
						}
						st.calls++
						st.kinds[kind]++
					}
					if len(tAcronyms) > 0 {
						for _, qt := range linguistics.Tokenize(linguistics.NormalizeText(ev.Query)) {
							if tAcronyms[qt] {
								sa.acronymPain[qt] = true
								if !opts.Redact {
									if _, exists := sa.acronymPainExamples[qt]; !exists {
										if snip := extractContextSnippetPrepared(getPrep(), qt, 70); snip != "" {
											sa.acronymPainExamples[qt] = snip
										}
									}
								}
							}
						}
					}
				}
			}
			if hc := strings.TrimSpace(t.HookContext); hc != "" {
				sa.hasHookCtx, sessHookParts = true, append(sessHookParts, hc)
			}
			if singleMassive {
				continue
			}

			tbl := buildTokenMatchTables(tTokens, langs)
			hookCovered := make(map[string]bool)
			if len(sessHookParts) > 0 {
				tbl.copyBoth(hookCovered, strings.Join(sessHookParts, "\n"), langs)
			}

			frictionSteps, turnHunted, turnHasFriction := make(map[int]bool), make(map[string]bool), false
			var turnClarif, turnConfuse bool
			var minStep int
			var asstSteps []int
			for _, ev := range t.Events {
				if ev.ModelStep > 0 {
					if minStep == 0 || ev.ModelStep < minStep {
						minStep = ev.ModelStep
					}
					if ev.Kind == "asst" {
						asstSteps = append(asstSteps, ev.ModelStep)
					}
				}
			}
			clarifText := t.UserText
			if len(clarifText) > 2048 {
				clarifText = clarifText[:2048]
			}
			if MatchClarification(clarifText) {
				sa.clarif, turnClarif, turnHasFriction = true, true, true
				if minStep > 0 {
					frictionSteps[minStep] = true
				}
			}
			for idx, atxt := range t.AssistantTexts {
				if len(atxt) > 1500 {
					atxt = atxt[:1500]
				}
				if MatchAgentConfusion(atxt) {
					sa.confuse, turnConfuse, turnHasFriction = true, true, true
					if len(asstSteps) > 0 {
						frictionSteps[asstSteps[min(idx, len(asstSteps)-1)]] = true
					}
				}
			}

			for _, ev := range t.Events {
				if ev.Kind != "tool" || ev.ModelStep <= 0 || (!opts.AllTurns && ev.ModelStep > openingMaxStep) {
					continue
				}
				evTriggered := false
				if ev.IsMemory {
					sa.mem, turnHasFriction, evTriggered, frictionSteps[ev.ModelStep] = true, true, true, true
					tbl.copyBoth(turnHunted, ev.Query, langs)
				}
				if ev.IsLocal && ev.Query != "" {
					ch, th := tbl.matchQuery(ev.Query, langs)
					for k := range hookCovered {
						delete(ch, k)
						delete(th, k)
					}
					hitSet := th
					if len(ch) > 0 {
						sa.cross, hitSet = true, ch
					}
					if len(hitSet) > 0 {
						sa.targeted, turnHasFriction, evTriggered, frictionSteps[ev.ModelStep] = true, true, true, true
						sa.targetedCalls++
						maps.Copy(turnHunted, hitSet)
					}
				}
				if evTriggered {
					sessFrictionSearchCalls++
					if sa.toolBreakdown == nil {
						sa.toolBreakdown = make(map[string]int, 4)
					}
					sa.toolBreakdown[classifySearchTool(ev.Query, ev.IsMemory)]++
				}
			}

			if turnHasFriction {
				turnSec, turnTok := sumFrictionSteps(t, frictionSteps)
				cappedTurnSec := min(turnSec, 60.0)
				firstFrictionPrompt = cmp.Or(firstFrictionPrompt, t.UserText)
				sa.frictionSec, sa.frictionTokens = sa.frictionSec+turnSec, sa.frictionTokens+turnTok
				for _, ht := range sortedMapKeys(turnHunted) {
					sa.explicitHunted[ht] = true
					if !sessHuntedSeen[ht] {
						sessHuntedSeen[ht], sa.hunted = true, append(sa.hunted, ht)
					}
					if cappedTurnSec > 0 {
						sa.termSec[ht] = min(90.0, sa.termSec[ht]+cappedTurnSec)
					}
					if !opts.Redact {
						if _, exists := sa.termPainExamples[ht]; !exists {
							if snip := extractContextSnippetPrepared(getPrep(), ht, 70); snip != "" {
								sa.termPainExamples[ht] = snip
							}
						}
					}
				}
				if len(turnHunted) == 0 && (turnClarif || turnConfuse) && len(tTokens) <= 8 {
					maps.Copy(sa.clarifTokens, tTokens)
					if !opts.Redact {
						p := getPrep()
						for tok := range tTokens {
							if _, exists := sa.termPainExamples[tok]; !exists {
								if snip := extractContextSnippetPrepared(p, tok, 70); snip != "" {
									sa.termPainExamples[tok] = snip
								}
							}
						}
					}
				}
			}
		}

		if sa.clarif {
			sessReasons = append(sessReasons, "clarification")
		}
		if sa.confuse {
			sessReasons = append(sessReasons, "agent_confusion")
		}
		if sa.mem {
			sessReasons = append(sessReasons, "memory_lookup")
		}
		if sa.cross {
			sessReasons = append(sessReasons, "cross_script_search")
		}
		if sa.targeted && !sa.cross {
			sessReasons = append(sessReasons, "targeted_search")
		}
		if len(sessReasons) > 0 {
			sa.hasFriction = true
			sid, huntedClip := chat.SessionID, sa.hunted[:min(len(sa.hunted), 6)]
			if opts.Redact {
				sid = anonSessionID(sid)
			}
			if huntedClip == nil {
				huntedClip = []string{}
			}
			rec := FrictionSessionRecord{
				Date: sa.dateStr, Source: app, SessionID: sid, FrictionSec: round1(sa.frictionSec),
				FrictionTokens: sa.frictionTokens, SearchCalls: sessFrictionSearchCalls, Reasons: sessReasons, HuntedTerms: huntedClip,
			}
			if !opts.Redact {
				rec.PromptPreview = TruncateRunes(privacy.RedactSensitive(strings.Join(strings.Fields(firstFrictionPrompt), " ")), 140)
			}
			sa.frictionRec = rec
		}
		return sa
	}

	var sessionSources map[int]string
	if opts.AllCandidates || len(opts.Inventory) > 0 {
		sessionSources = make(map[int]string)
	}
	mergeAnalysis := func(sa *sessionAnalysis) {
		if sa.replay != nil {
			rep.Replay.merge(sa.replay)
		}
		rep.SessionsScanned++
		sessNum := rep.SessionsScanned
		if sessionSources != nil {
			sessionSources[sessNum] = sa.app
		}
		rep.Sources[sa.app]++
		if sa.model != "" {
			if rep.Models == nil {
				rep.Models = make(map[string]int)
			}
			rep.Models[sa.model]++
		}
		rep.UserMessages += sa.userMessages
		rep.TotalSearchToolCalls += sa.searchToolCalls
		for k, v := range sa.toolBreakdown {
			rep.ToolBreakdown[k] += v
		}
		for tok := range sa.tokens {
			markSess(termSessSet, tok, sessNum)
		}
		for tok, snip := range sa.termAnyExamples {
			appendExample(termAnyExamples, tok, snip)
		}
		for tok, snip := range sa.termPainExamples {
			appendExample(termPainExamples, tok, snip)
		}
		for acr := range sa.acronyms {
			markSess(acronymSessSet, acr, sessNum)
		}
		for acr := range sa.acronymPain {
			markSess(acronymPainSessSet, acr, sessNum)
		}
		for acr, snip := range sa.acronymAnyExamples {
			appendExample(acronymAnyExamples, acr, snip)
		}
		for acr, snip := range sa.acronymPainExamples {
			appendExample(acronymPainExamples, acr, snip)
		}
		for ph := range sa.phrases {
			markSess(phraseSessSet, ph, sessNum)
		}
		for ph, snip := range sa.phraseExamples {
			appendExample(phraseExamples, ph, snip)
		}
		for u := range sa.utterances {
			markSess(utteranceSessSet, u, sessNum)
		}
		for u, snip := range sa.utteranceExamples {
			appendExample(utteranceExamples, u, snip)
		}
		if collectSample {
			for u := range sa.sampleUtterances {
				markSess(sampleUtteranceSessSet, u, sessNum)
			}
		}
		if collectControlCues {
			for cc := range sa.controlCues {
				markSess(controlCueSessSet, cc, sessNum)
			}
			for cc, snip := range sa.controlCueExamples {
				appendExample(controlCueExamples, cc, snip)
			}
		}
		if len(sa.corrections) > 0 {
			rawCorrections = append(rawCorrections, sa.corrections...)
		}
		for _, lt := range sa.longTurns {
			if lt.key != "" {
				markSess(templateKeySess, lt.key, sessNum)
			}
			for _, seg := range lt.segments {
				if seg.segHash != 0 {
					markSessHash(boilerplateLineSess, seg.segHash, sessNum)
				}
			}
			lt.sessNum = sessNum
			deferredLongTurns = append(deferredLongTurns, lt)
		}
		for tgt, st := range sa.targets {
			markSess(targetSessSet, tgt, sessNum)
			targetCalls[tgt] += st.calls
			if targetKinds[tgt] == nil {
				targetKinds[tgt] = make(map[string]int, len(st.kinds))
			}
			for k, c := range st.kinds {
				targetKinds[tgt][k] += c
			}
		}
		for ht := range sa.explicitHunted {
			termExplicitHunted[ht] = true
		}
		if sa.hasHookCtx {
			rep.HookAssistedSessions++
		}
		if sa.clarif {
			rep.ClarificationSessions++
		}
		if sa.confuse {
			rep.AgentConfusionSessions++
		}
		if sa.mem {
			rep.MemoryLookupSessions++
		}
		if sa.cross {
			rep.CrossScriptSearchSessions++
		}
		if sa.targeted {
			rep.TargetedSearchSessions++
			rep.TargetedSearchCalls += sa.targetedCalls
		}
		if sa.dateStr != "" {
			b := dailyBuckets[sa.dateStr]
			if b == nil {
				b = &dailyBucket{}
				dailyBuckets[sa.dateStr] = b
			}
			b.sessions++
			if sa.hasFriction {
				b.frictionSessions++
				b.frictionSec += sa.frictionSec
			}
		}
		if !sa.hasFriction {
			return
		}
		rep.ChatsWithTermFriction++
		rep.FrictionTokens += sa.frictionTokens
		if sa.frictionSec > 0 {
			frictionSessSecs = append(frictionSessSecs, sa.frictionSec)
		}
		if len(sa.hunted) > 0 {
			for _, ht := range sa.hunted {
				markSess(termPainSessSet, ht, sessNum)
			}
			for ht, sec := range sa.termSec {
				if sec > 0 {
					if termSessSec[ht] == nil {
						termSessSec[ht] = make(map[int]float64, 2)
					}
					termSessSec[ht][sessNum] = sec
				}
			}
		} else if (sa.clarif || sa.confuse) && len(sa.clarifTokens) > 0 && len(sa.clarifTokens) <= 8 {
			for tok := range sa.clarifTokens {
				markSess(termPainSessSet, tok, sessNum)
			}
		}
		frictionRecords = append(frictionRecords, sa.frictionRec)
	}

	parseFile := func(df datedFile) fileParseResult {
		chat, info := parseTranscript(df.ref.App, df.ref.Path, opts.Full)
		if chat != nil && len(chat.UserMessages) > 0 && matchesSkipPrefix(chat.UserMessages[0]) {
			chat = nil
			info.Automated = true
		}
		res := fileParseResult{app: df.ref.App, info: info}
		if chat != nil {
			res.analysis = analyzeChat(df.ref.App, chat)
		}
		return res
	}
	consume := func(res fileParseResult) bool {
		if res.analysis == nil {
			counts[res.app].record(res.info, 0)
			if res.info.Automated {
				rep.SkippedAutomatedSessions++
			}
			return false
		}
		counts[res.app].record(res.info, res.analysis.userMessages)
		mergeAnalysis(res.analysis)
		return true
	}

	// Bounded worker pool for parallel file parsing + per-session extraction.
	workers := min(max(1, runtime.NumCPU()), 8)
	parseBatch := func(jobs []datedFile) []fileParseResult {
		results := make([]fileParseResult, len(jobs))
		if len(jobs) == 0 {
			return results
		}
		if len(jobs) == 1 || workers == 1 {
			for i, df := range jobs {
				res := parseFile(df)
				results[i] = res
			}
			return results
		}
		nWorkers := min(workers, len(jobs))
		ch := make(chan int, len(jobs))
		for i := range jobs {
			ch <- i
		}
		close(ch)
		var wg sync.WaitGroup
		wg.Add(nWorkers)
		for range nWorkers {
			go func() {
				defer wg.Done()
				for i := range ch {
					df := jobs[i]
					res := parseFile(df)
					results[i] = res
				}
			}()
		}
		wg.Wait()
		return results
	}

	// Fair round-robin selection of valid sessions across sources so high-volume sources
	// or bursts of automated/subagent sessions never starve other sources.
	maxAttemptsPerSource := max(300, effectiveLimit*6)
	if opts.Full {
		maxAttemptsPerSource = maxFullCorpusFiles
	}

	if opts.Full {
		// In full-corpus mode every discovered file (up to maxAttemptsPerSource per source) is parsed.
		// Stream all jobs continuously across a bounded worker pool (zero wave barriers so 1 slow file
		// never stalls the other workers) while merging results in exact deterministic index order.
		var allJobs []datedFile
		for {
			added := false
			for _, q := range queues {
				if q.idx < len(q.files) && q.attempts < maxAttemptsPerSource {
					allJobs = append(allJobs, q.files[q.idx])
					q.idx++
					q.attempts++
					added = true
				}
			}
			if !added {
				break
			}
		}
		if len(allJobs) > 0 {
			nWorkers := min(workers, len(allJobs))
			type indexedRes struct {
				idx int
				res fileParseResult
			}
			jobCh := make(chan int, nWorkers*2)
			resCh := make(chan indexedRes, nWorkers*2)
			var wg sync.WaitGroup
			wg.Add(nWorkers)
			for range nWorkers {
				go func() {
					defer wg.Done()
					for i := range jobCh {
						df := allJobs[i]
						res := parseFile(df)
						resCh <- indexedRes{idx: i, res: res}
					}
				}()
			}
			go func() {
				for i := range allJobs {
					jobCh <- i
				}
				close(jobCh)
				wg.Wait()
				close(resCh)
			}()
			pending := make(map[int]fileParseResult, nWorkers*4)
			nextIdx := 0
			for ir := range resCh {
				pending[ir.idx] = ir.res
				for {
					res, ok := pending[nextIdx]
					if !ok {
						break
					}
					delete(pending, nextIdx)
					nextIdx++
					if rep.SessionsScanned >= effectiveLimit {
						continue
					}
					consume(res)
				}
			}
		}
	} else {
		// In bounded mode, prefetch small per-queue chunks in parallel while preserving exact round-robin semantics.
		refillEmptyQueues := func(remaining int) {
			type slot struct {
				q   *sourceQueue
				cnt int
			}
			var need []*sourceQueue
			for _, q := range queues {
				if q.bufIdx >= len(q.buf) && q.idx < len(q.files) && q.attempts < maxAttemptsPerSource {
					need = append(need, q)
				}
			}
			if len(need) == 0 {
				return
			}
			wantTotal := min(max(remaining, 1), workers*2)
			perQ := max(1, (wantTotal+len(need)-1)/len(need))
			var jobs []datedFile
			slots := make([]slot, 0, len(need))
			for _, q := range need {
				start := len(jobs)
				for k := 0; k < perQ && q.idx < len(q.files) && q.attempts < maxAttemptsPerSource; k++ {
					jobs = append(jobs, q.files[q.idx])
					q.idx++
					q.attempts++
				}
				if len(jobs) > start {
					slots = append(slots, slot{q: q, cnt: len(jobs) - start})
				}
			}
			parsed := parseBatch(jobs)
			off := 0
			for _, sl := range slots {
				sl.q.buf = parsed[off : off+sl.cnt]
				sl.q.bufIdx = 0
				off += sl.cnt
			}
		}
		for rep.SessionsScanned < effectiveLimit {
			progressed := false
			for _, q := range queues {
				if rep.SessionsScanned >= effectiveLimit {
					break
				}
				for {
					if q.bufIdx >= len(q.buf) {
						refillEmptyQueues(effectiveLimit - rep.SessionsScanned)
					}
					if q.bufIdx >= len(q.buf) {
						break
					}
					res := q.buf[q.bufIdx]
					q.bufIdx++
					if !consume(res) {
						continue
					}
					progressed = true
					break
				}
			}
			if !progressed {
				break
			}
		}
	}

	rep.ChatsWithTermFrictionPct = pctOf(rep.ChatsWithTermFriction, rep.SessionsScanned)
	if n := len(frictionSessSecs); n > 0 {
		slices.Sort(frictionSessSecs)
		sum, med := 0.0, frictionSessSecs[n/2]
		for _, v := range frictionSessSecs {
			sum += v
		}
		if n%2 == 0 {
			med = (frictionSessSecs[n/2-1] + frictionSessSecs[n/2]) / 2.0
		}
		rep.FrictionWallTimeSec = round1(sum)
		rep.FrictionWallTimeMin = math.Round(rep.FrictionWallTimeSec/60.0*100.0) / 100.0
		rep.FrictionSecMedian, rep.FrictionSecMean = round1(med), round1(sum/float64(n))
		rep.FrictionSecP90, rep.FrictionSecMax = percentileSorted(frictionSessSecs, 90), round1(frictionSessSecs[n-1])
	}

	slices.SortFunc(frictionRecords, func(a, b FrictionSessionRecord) int {
		return cmp.Or(
			cmp.Compare(b.FrictionSec, a.FrictionSec),
			cmp.Compare(b.SearchCalls, a.SearchCalls),
			cmp.Compare(b.FrictionTokens, a.FrictionTokens),
			cmp.Compare(b.Date, a.Date),
			cmp.Compare(a.Source, b.Source),
			cmp.Compare(a.SessionID, b.SessionID),
		)
	})
	if frictionRecords == nil {
		frictionRecords = []FrictionSessionRecord{}
	}
	rep.TopFrictionSessions = frictionRecords[:min(len(frictionRecords), opts.TopSessions)]

	for _, lt := range deferredLongTurns {
		if lt.key != "" && len(templateKeySess[lt.key]) >= templateMinSessions {
			continue
		}
		for _, seg := range lt.segments {
			if seg.segHash != 0 && len(boilerplateLineSess[seg.segHash]) >= boilerplateMinSessions {
				continue
			}
			for ph := range seg.phrases {
				markSess(phraseSessSet, ph, lt.sessNum)
				if snip := lt.phraseExamples[ph]; snip != "" {
					appendExample(phraseExamples, ph, snip)
				}
			}
			if collectControlCues {
				for cc := range seg.controlCues {
					markSess(controlCueSessSet, cc, lt.sessNum)
					if snip := lt.controlCueExamples[cc]; snip != "" {
						appendExample(controlCueExamples, cc, snip)
					}
				}
			}
		}
		if len(lt.corrections) > 0 {
			rawCorrections = append(rawCorrections, lt.corrections...)
		}
	}

	maxTopTerms := opts.TopTerms
	if maxTopTerms <= 0 {
		maxTopTerms = max(25, opts.TopSessions)
	}
	maxTopTerms = min(maxTopTerms, 300)

	maxControlCues := opts.TopTerms
	if maxControlCues <= 0 {
		maxControlCues = defaultControlCuesOut
	}
	maxControlCues = min(maxControlCues, maxControlCuesOut)

	allTerms := clusterAndRankTerms(
		termSessSet, termPainSessSet, termSessSec, termExplicitHunted,
		termPainExamples, termAnyExamples, langs, opts.Redact, 0, sessionSources,
	)
	allAcronyms := rankRecurringAcronyms(
		acronymSessSet, acronymPainSessSet, acronymPainExamples, acronymAnyExamples, opts.Redact, 0,
	)
	allPhrases := rankRecurringPhrases(phraseSessSet, phraseExamples, opts.Redact, 0)
	allUtterances := rankShortUtterances(utteranceSessSet, utteranceExamples, opts.Redact, 0)
	var allSampleUtterances []RecurringPhraseRecord
	if collectSample {
		allSampleUtterances = rankShortUtteranceSample(sampleUtteranceSessSet, 0)
	}
	var allControlCues []RecurringPhraseRecord
	if collectControlCues {
		allControlCues = rankControlCues(controlCueSessSet, controlCueExamples, opts.Redact, 0)
	}
	allTargets := rankSearchTargets(targetSessSet, targetCalls, targetKinds, 0)

	lexEntries := loadCoverageLexicon(opts)
	if opts.Uncovered || len(lexEntries) > 0 {
		cov := buildLexiconCoverage(lexEntries, langs)
		stats := &CoverageStats{LexiconEntries: len(lexEntries)}

		var uncovTerms []RecurringTermRecord
		for _, rec := range allTerms {
			if cov.matchesTermCluster(rec, langs) {
				stats.TermsCovered++
			} else {
				stats.TermsUncovered++
				if opts.Uncovered {
					uncovTerms = append(uncovTerms, rec)
				}
			}
		}
		if opts.Uncovered {
			allTerms = uncovTerms
		}

		var uncovAcronyms []RecurringTermRecord
		for _, rec := range allAcronyms {
			if cov.matchesAcronym(rec, langs) {
				stats.AcronymsCovered++
			} else {
				stats.AcronymsUncovered++
				if opts.Uncovered {
					uncovAcronyms = append(uncovAcronyms, rec)
				}
			}
		}
		if opts.Uncovered {
			allAcronyms = uncovAcronyms
		}

		var uncovPhrases []RecurringPhraseRecord
		for _, rec := range allPhrases {
			if cov.matchesPhrase(rec.Phrase, langs) || cov.matchesPrepCoveredTerm(rec.Phrase, langs) {
				stats.PhrasesCovered++
			} else {
				stats.PhrasesUncovered++
				if opts.Uncovered {
					uncovPhrases = append(uncovPhrases, rec)
				}
			}
		}
		if opts.Uncovered {
			allPhrases = uncovPhrases
		}

		var uncovUtterances []RecurringPhraseRecord
		for _, rec := range allUtterances {
			if cov.matchesPhrase(rec.Phrase, langs) {
				stats.UtterancesCovered++
			} else {
				stats.UtterancesUncovered++
				if opts.Uncovered {
					uncovUtterances = append(uncovUtterances, rec)
				}
			}
		}
		if opts.Uncovered {
			allUtterances = uncovUtterances
		}

		if opts.Uncovered && len(allSampleUtterances) > 0 {
			var uncovSample []RecurringPhraseRecord
			for _, rec := range allSampleUtterances {
				if !cov.matchesPhrase(rec.Phrase, langs) {
					uncovSample = append(uncovSample, rec)
				}
			}
			allSampleUtterances = uncovSample
		}

		if collectControlCues {
			var uncovControl []RecurringPhraseRecord
			for _, rec := range allControlCues {
				if cov.matchesPhrase(rec.Phrase, langs) {
					stats.ControlCuesCovered++
				} else {
					stats.ControlCuesUncovered++
					if opts.Uncovered {
						uncovControl = append(uncovControl, rec)
					}
				}
			}
			if opts.Uncovered {
				allControlCues = uncovControl
			}
		}

		var uncovTargets []SearchTargetRecord
		for i := range allTargets {
			rec := allTargets[i]
			if cov.matchesSearchTargetWithRef(rec.Target, langs) {
				stats.TargetsWithRef++
			} else {
				stats.TargetsNeedingRef++
				if cov.matchesSearchTarget(rec.Target, langs, false) {
					rec.NeedsRef = true
					allTargets[i].NeedsRef = true
				}
				if opts.Uncovered {
					uncovTargets = append(uncovTargets, rec)
				}
			}
		}
		if opts.Uncovered {
			allTargets = uncovTargets
		}

		rep.CoverageStats = stats
	}

	if opts.AllCandidates || len(opts.Inventory) > 0 {
		for i, r := range allAcronyms {
			allAcronyms[i].SourceSessions = sessionCounts(sessionSources, acronymSessSet[r.Term])
		}
		for i, r := range allTargets {
			allTargets[i].SourceSessions = sessionCounts(sessionSources, targetSessSet[r.Target])
		}
		addSources := func(rows []RecurringPhraseRecord, bySession map[string]map[int]bool) {
			for i, r := range rows {
				rows[i].SourceSessions = sessionCounts(sessionSources, bySession[r.Phrase])
			}
		}
		addSources(allPhrases, phraseSessSet)
		addSources(allUtterances, utteranceSessSet)
		addSources(allControlCues, controlCueSessSet)
	}
	if len(opts.Inventory) > 0 {
		rep.InventoryChecked = len(opts.Inventory)
		rep.InventoryMatches = opts.Inventory.matches(allTerms, allAcronyms, allPhrases, allTargets)
	}
	cc := rep.CandidateCounts
	rep.TopRecurringTerms = candidates(cc, "top_recurring_terms", allTerms, maxTopTerms, opts.AllCandidates)
	rep.TopRecurringAcronyms = candidates(cc, "top_recurring_acronyms", allAcronyms, maxTopTerms, opts.AllCandidates)
	rep.TopRecurringPhrases = candidates(cc, "top_recurring_phrases", allPhrases, maxTopTerms, opts.AllCandidates)
	rep.TopShortUtterances = candidates(cc, "top_short_utterances", allUtterances, maxTopTerms, opts.AllCandidates)
	rep.RecurringSearchTargets = candidates(cc, "recurring_search_targets", allTargets, maxTopTerms, opts.AllCandidates)
	rep.DetectedCorrections = candidates(cc, "detected_corrections", rankCorrections(rawCorrections), maxCorrectionsOut, opts.AllCandidates)
	if collectControlCues {
		rep.ControlLanguageCues = candidates(cc, "control_language_cues", allControlCues, maxControlCues, opts.AllCandidates)
	}
	if collectSample {
		rep.ShortUtteranceSample = allSampleUtterances[:min(len(allSampleUtterances), sampleLimit)]
	}

	for _, d := range sortedMapKeys(dailyBuckets) {
		b := dailyBuckets[d]
		rep.DailyTrend = append(rep.DailyTrend, DailyPoint{d, b.sessions, b.frictionSessions, pctOf(b.frictionSessions, b.sessions), round1(b.frictionSec)})
	}

	if opts.SaveBaseline {
		if rep.SessionsScanned == 0 {
			rep.BaselineWarning = "No sessions scanned (0 files matched); baseline.json was NOT written. Pass --source <glob> or set history_sources in config.json."
		} else if root, err := config.EnsureDataDir(opts.Base); err == nil {
			if bpath := filepath.Join(root, "baseline.json"); config.AtomicWriteJSON(bpath, rep) == nil {
				rep.BaselineSavedTo = bpath
			}
		}
	}
	if opts.SaveCheckpoint && rep.incompleteRead() {
		rep.CheckpointWarning = "Checkpoint unchanged. No files matched or some data was skipped. Check source_coverage before retrying."
	} else if opts.SaveCheckpoint {
		lastTS := scanStartTS
		srcCount := len(rep.Sources)
		if srcCount == 0 {
			srcCount = len(sourcesUsed)
		}
		st := ScanState{
			LastScanTS:      lastTS,
			UpdatedAt:       rep.GeneratedAt,
			SessionsScanned: rep.SessionsScanned,
			SourcesCount:    srcCount,
		}
		if cpath, err := SaveScanState(st, opts.Base); err == nil {
			rep.CheckpointSavedTo = cpath
		} else {
			rep.CheckpointWarning = "Could not save the checkpoint."
		}
	}
	return rep
}

func isPureASCIIAlpha(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r < 'a' || r > 'z' })
}

func isPureCyrLetters(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r < 'а' || r > 'я' })
}

func isRuVowel(r rune) bool {
	return strings.ContainsRune("аеиоуыэюя", r)
}

func isRuConsonantOnly(s string) bool {
	return isPureCyrLetters(s) && !strings.ContainsFunc(s, isRuVowel)
}

func auditRuInflectionStems(tok string, langs []string) []string {
	rl := utf8.RuneCountInString(tok)
	if rl < 5 || !isPureCyrLetters(tok) {
		return nil
	}
	var out []string
	seen := make(map[string]bool, 4)
	for _, end := range auditRuClusterEndings {
		if base, ok := strings.CutSuffix(tok, end); ok {
			bLen := utf8.RuneCountInString(base)
			if bLen >= 4 && !seen[base] && !isRoutineOrCommon(base, langs) {
				seen[base] = true
				out = append(out, base)
			}
		}
	}
	return out
}

// ruClusterTailsCompatible prevents merging distinct Russian words that share a hard-consonant
// stem only via incompatible hard (-а/-ы/-у/-ой) vs soft (-и) endings (e.g. почты vs почти).
func ruClusterTailsCompatible(stem, tokA, tokB string) bool {
	tailA := strings.TrimPrefix(tokA, stem)
	tailB := strings.TrimPrefix(tokB, stem)
	if tailA == tailB {
		return true
	}
	if (tailA == "ы" && tailB == "и") || (tailA == "и" && tailB == "ы") {
		return false
	}
	lastR, _ := utf8.DecodeLastRuneInString(stem)
	if !strings.ContainsRune("гкхжчшщ", lastR) {
		if (tailA == "и" && auditRuHardSeriesEnds[tailB]) || (tailB == "и" && auditRuHardSeriesEnds[tailA]) {
			return false
		}
	}
	return true
}

func clusterAndRankTerms(
	termSessSet map[string]map[int]bool,
	termPainSessSet map[string]map[int]bool,
	termSessSec map[string]map[int]float64,
	termExplicitHunted map[string]bool,
	termPainExamples map[string][]string,
	termAnyExamples map[string][]string,
	langs []string,
	redact bool,
	maxTerms int,
	sessionSources map[int]string,
) []RecurringTermRecord {
	tokens := sortedMapKeys(termSessSet)
	n := len(tokens)
	if n == 0 {
		return nil
	}

	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			if ra < rb {
				parent[rb] = ra
			} else {
				parent[ra] = rb
			}
		}
	}

	type tokMeta struct {
		tok      string
		rl       int
		hasLat   bool
		hasCyr   bool
		isCommon bool
		oblique  bool
		skels    []string
		longSkel string
	}
	metas := make([]tokMeta, n)
	type stemKey struct {
		lat, cyr bool
		stem     string
	}
	stemBuckets := make(map[stemKey][]int, n*2)
	shortRuStem3Buckets := make(map[string][]int)
	crossSkelLat := make(map[string][]int)
	crossSkelCyr := make(map[string][]int)
	crossExactLat := make(map[string][]int)
	crossExactCyr := make(map[string][]int)
	sameLongSkel := make(map[stemKey][]int)

	for i, tok := range tokens {
		rl := utf8.RuneCountInString(tok)
		lat, cyr := linguistics.HasLatin(tok), linguistics.HasCyrillic(tok)
		common := isRoutineOrCommon(tok, langs)
		m := tokMeta{tok: tok, rl: rl, hasLat: lat, hasCyr: cyr, isCommon: common, oblique: isObliqueRuForm(tok)}

		if common {
			metas[i] = m
			continue
		}

		forms := make([]string, 0, 4)
		if rl >= 4 {
			forms = append(forms, tok)
		}
		if cyr && !lat {
			for _, st := range auditRuInflectionStems(tok, langs) {
				forms = append(forms, st)
			}
			// 3-rune short Russian noun stems (e.g. руна/руны/руну/руной -> рун, бот/бота/ботом -> бот).
			if rl == 3 && isPureCyrLetters(tok) {
				if lr, _ := utf8.DecodeLastRuneInString(tok); !isRuVowel(lr) {
					shortRuStem3Buckets[tok] = append(shortRuStem3Buckets[tok], i)
				}
				if lat3 := linguistics.RuToLatin(tok); len(lat3) == 3 && isPureASCIIAlpha(lat3) && !isRoutineOrCommon(lat3, langs) {
					crossExactCyr[lat3] = append(crossExactCyr[lat3], i)
				}
			} else if stem3, ok := linguistics.RuSplitShortNounInflection(tok); ok {
				if !isRoutineOrCommon(stem3, langs) && !linguistics.IsCommonVerbOrWord(tok, langs) {
					shortRuStem3Buckets[stem3] = append(shortRuStem3Buckets[stem3], i)
					if isRuConsonantOnly(stem3) {
						if lat3 := linguistics.RuToLatin(stem3); len(lat3) == 3 && isPureASCIIAlpha(lat3) && !isRoutineOrCommon(lat3, langs) {
							crossExactCyr[lat3] = append(crossExactCyr[lat3], i)
						}
					}
				}
			}
		} else if lat && !cyr {
			for _, st := range linguistics.StemVariants(tok, langs) {
				if utf8.RuneCountInString(st) >= 4 && strings.HasPrefix(tok, st) && !isRoutineOrCommon(st, langs) {
					forms = append(forms, st)
				}
			}
			if len(tok) == 3 && isPureASCIIAlpha(tok) {
				crossExactLat[tok] = append(crossExactLat[tok], i)
			}
		}

		seenForm := make(map[string]bool, len(forms))
		seenSkel := make(map[string]bool, len(forms))
		seenExact := make(map[string]bool, len(forms))
		for _, f := range forms {
			if seenForm[f] {
				continue
			}
			seenForm[f] = true
			sk := stemKey{lat, cyr, f}
			stemBuckets[sk] = append(stemBuckets[sk], i)
			if lat != cyr {
				if lat {
					if isPureASCIIAlpha(f) && len(f) >= 4 && !seenExact[f] {
						seenExact[f] = true
						crossExactLat[f] = append(crossExactLat[f], i)
					}
				} else {
					if latF := linguistics.RuToLatin(f); len(latF) >= 4 && isPureASCIIAlpha(latF) && !isRoutineOrCommon(latF, langs) && !seenExact[latF] {
						seenExact[latF] = true
						crossExactCyr[latF] = append(crossExactCyr[latF], i)
					}
				}
				if ph := linguistics.PhoneticSkeleton(f); len(ph) >= 4 && !isRoutineOrCommon(ph, langs) && !seenSkel[ph] {
					seenSkel[ph] = true
					m.skels = append(m.skels, ph)
					if lat {
						crossSkelLat[ph] = append(crossSkelLat[ph], i)
					} else {
						crossSkelCyr[ph] = append(crossSkelCyr[ph], i)
					}
					if f == tok && len(ph) >= 7 {
						m.longSkel = ph
						sameLongSkel[stemKey{lat, cyr, ph}] = append(sameLongSkel[stemKey{lat, cyr, ph}], i)
					}
				}
			}
		}
		metas[i] = m
	}

	// 1. Same-script morphological stem clusters (min stem len >= 4, covering >= 2/3 of longer form,
	// with Russian hard/soft ending compatibility).
	for sk, idxs := range stemBuckets {
		if len(idxs) < 2 {
			continue
		}
		sLen := utf8.RuneCountInString(sk.stem)
		for a := 0; a < len(idxs); a++ {
			ia := idxs[a]
			for b := a + 1; b < len(idxs); b++ {
				ib := idxs[b]
				if metas[ia].isCommon || metas[ib].isCommon {
					continue
				}
				maxRL := max(metas[ia].rl, metas[ib].rl)
				if sLen*3 < maxRL*2 {
					continue
				}
				if sk.cyr && !sk.lat && !ruClusterTailsCompatible(sk.stem, metas[ia].tok, metas[ib].tok) {
					continue
				}
				union(ia, ib)
			}
		}
	}

	// 1b. Short 3-rune Russian noun stem clusters (e.g. руна/руны/руну/руной, бот/бота/ботом).
	for stem3, idxs := range shortRuStem3Buckets {
		if len(idxs) < 2 {
			continue
		}
		for a := 0; a < len(idxs); a++ {
			ia := idxs[a]
			for b := a + 1; b < len(idxs); b++ {
				ib := idxs[b]
				if metas[ia].isCommon || metas[ib].isCommon {
					continue
				}
				if !ruClusterTailsCompatible(stem3, metas[ia].tok, metas[ib].tok) {
					continue
				}
				union(ia, ib)
			}
		}
	}

	// 2. Exact cross-script transliteration (incl. 3-letter acronyms like гпт <-> gpt, впн <-> vpn)
	// and exact cross-script phonetic clusters (e.g. antigravity <-> антигравити).
	for key, latIdxs := range crossExactLat {
		if cyrIdxs := crossExactCyr[key]; len(cyrIdxs) > 0 {
			for _, li := range latIdxs {
				for _, ci := range cyrIdxs {
					union(li, ci)
				}
			}
		}
	}
	for ph, latIdxs := range crossSkelLat {
		if cyrIdxs := crossSkelCyr[ph]; len(cyrIdxs) > 0 {
			for _, li := range latIdxs {
				for _, ci := range cyrIdxs {
					union(li, ci)
				}
			}
		}
	}

	// 3. Same-script exact long phonetic skeleton clusters (e.g. doubled consonant variants).
	for _, idxs := range sameLongSkel {
		for k := 1; k < len(idxs); k++ {
			union(idxs[0], idxs[k])
		}
	}

	// 4. Near cross-script phonetic clusters for long terms (len >= 7, Damerau-Levenshtein <= 1,
	// matching first byte or both starting with a vowel, e.g. englessias <-> инглесиас).
	isVowel := func(b byte) bool { return b == 'a' || b == 'e' || b == 'i' || b == 'o' || b == 'u' }
	var longLatKeys, longCyrKeys []string
	for ph := range crossSkelLat {
		if len(ph) >= 7 {
			longLatKeys = append(longLatKeys, ph)
		}
	}
	for ph := range crossSkelCyr {
		if len(ph) >= 7 {
			longCyrKeys = append(longCyrKeys, ph)
		}
	}
	slices.Sort(longLatKeys)
	slices.Sort(longCyrKeys)
	for _, lk := range longLatKeys {
		for _, ck := range longCyrKeys {
			if lk == ck || (lk[0] != ck[0] && !(isVowel(lk[0]) && isVowel(ck[0]))) {
				continue
			}
			if linguistics.DamerauLevenshtein(lk, ck, 1) <= 1 {
				for _, li := range crossSkelLat[lk] {
					for _, ci := range crossSkelCyr[ck] {
						union(li, ci)
					}
				}
			}
		}
	}

	// Group members by DSU root.
	clusters := make(map[int][]int)
	for i := range tokens {
		r := find(i)
		clusters[r] = append(clusters[r], i)
	}

	type rankedCluster struct {
		rec            RecurringTermRecord
		tier           int
		explicitHunted bool
	}
	var out []rankedCluster
	for _, members := range clusters {
		uSess := make(map[int]bool)
		uPain := make(map[int]bool)
		uSec := make(map[int]float64)
		explicitHunted := false
		maxMemberSess := 0

		for _, idx := range members {
			t := tokens[idx]
			maxMemberSess = max(maxMemberSess, len(termSessSet[t]))
			maps.Copy(uSess, termSessSet[t])
			maps.Copy(uPain, termPainSessSet[t])
			if termExplicitHunted[t] {
				explicitHunted = true
			}
			for sid, sec := range termSessSec[t] {
				if sec > uSec[sid] {
					uSec[sid] = min(90.0, sec)
				}
			}
		}

		sessCnt, painCnt := len(uSess), len(uPain)
		if !(sessCnt >= 2 || painCnt >= 2 || (explicitHunted && painCnt >= 1)) {
			continue
		}
		secKeys := make([]int, 0, len(uSec))
		for sid := range uSec {
			secKeys = append(secKeys, sid)
		}
		slices.Sort(secKeys)
		totalSec := 0.0
		for _, sid := range secKeys {
			totalSec += uSec[sid]
		}

		// Pick canonical representative deterministically: among forms reaching >= 30% of
		// the cluster's max per-form session count, prefer base/nominative over oblique forms,
		// then shorter rune length, then higher pain/session count, then lexicographical order.
		canonCandidates := slices.Clone(members)
		slices.SortFunc(canonCandidates, func(ai, bi int) int {
			ta, tb := tokens[ai], tokens[bi]
			sa, sb := len(termSessSet[ta]), len(termSessSet[tb])
			qualA, qualB := sa*10 >= maxMemberSess*3, sb*10 >= maxMemberSess*3
			if qualA != qualB {
				if qualA {
					return -1
				}
				return 1
			}
			return cmp.Or(
				cmp.Compare(boolInt(metas[ai].oblique), boolInt(metas[bi].oblique)),
				cmp.Compare(metas[ai].rl, metas[bi].rl),
				cmp.Compare(len(termPainSessSet[tb]), len(termPainSessSet[ta])),
				cmp.Compare(sb, sa),
				cmp.Compare(ta, tb),
			)
		})
		primaryIdx := canonCandidates[0]
		primary := tokens[primaryIdx]

		var variants []string
		var spellings map[string]int
		if len(members) > 1 {
			// Keep the original variant preview for glossary filtering. A
			// review needs counts even for members outside that preview.
			if sessionSources != nil {
				spellings = make(map[string]int, len(members))
				for _, idx := range members {
					name := tokens[idx]
					spellings[name] = len(termSessSet[name])
				}
			}
			rest := make([]int, 0, len(members)-1)
			for _, idx := range members {
				if idx != primaryIdx {
					rest = append(rest, idx)
				}
			}
			slices.SortFunc(rest, func(ai, bi int) int {
				ta, tb := tokens[ai], tokens[bi]
				return cmp.Or(
					cmp.Compare(len(termSessSet[tb]), len(termSessSet[ta])),
					cmp.Compare(len(termPainSessSet[tb]), len(termPainSessSet[ta])),
					cmp.Compare(metas[ai].rl, metas[bi].rl),
					cmp.Compare(ta, tb),
				)
			})
			for _, idx := range rest[:min(len(rest), 6)] {
				variants = append(variants, tokens[idx])
			}
		}

		// Sort members deterministically by pain/frequency for selecting representative examples.
		exampleOrder := slices.Clone(members)
		slices.SortFunc(exampleOrder, func(ai, bi int) int {
			ta, tb := tokens[ai], tokens[bi]
			return cmp.Or(
				cmp.Compare(len(termPainSessSet[tb]), len(termPainSessSet[ta])),
				cmp.Compare(len(termSessSet[tb]), len(termSessSet[ta])),
				cmp.Compare(boolInt(metas[ai].oblique), boolInt(metas[bi].oblique)),
				cmp.Compare(metas[ai].rl, metas[bi].rl),
				cmp.Compare(ta, tb),
			)
		})
		var examples []string
		if !redact {
			for _, idx := range exampleOrder {
				for _, sn := range termPainExamples[tokens[idx]] {
					if !slices.Contains(examples, sn) {
						examples = append(examples, sn)
						if len(examples) >= 2 {
							break
						}
					}
				}
				if len(examples) >= 2 {
					break
				}
			}
			if len(examples) < 2 {
				for _, idx := range exampleOrder {
					for _, sn := range termAnyExamples[tokens[idx]] {
						if !slices.Contains(examples, sn) {
							examples = append(examples, sn)
							if len(examples) >= 2 {
								break
							}
						}
					}
					if len(examples) >= 2 {
						break
					}
				}
			}
		}

		tier := 0
		switch {
		case painCnt >= 2:
			tier = 3
		case sessCnt >= 2 && painCnt >= 1:
			tier = 2
		case sessCnt >= 2:
			tier = 1
		}
		out = append(out, rankedCluster{
			rec: RecurringTermRecord{
				SpellingSessions: spellings,
				SourceSessions:   sessionCounts(sessionSources, uSess),
				Term:             primary,
				Variants:         variants,
				Sessions:         sessCnt,
				PainSessions:     painCnt,
				FrictionSec:      round1(totalSec),
				Examples:         examples,
			},
			tier:           tier,
			explicitHunted: explicitHunted,
		})
	}

	slices.SortFunc(out, func(a, b rankedCluster) int {
		return cmp.Or(
			cmp.Compare(b.tier, a.tier),
			cmp.Compare(b.rec.PainSessions, a.rec.PainSessions),
			cmp.Compare(b.rec.FrictionSec, a.rec.FrictionSec),
			cmp.Compare(b.rec.Sessions, a.rec.Sessions),
			cmp.Compare(a.rec.Term, b.rec.Term),
		)
	})
	limit := len(out)
	if maxTerms > 0 && maxTerms < limit {
		limit = maxTerms
	}
	res := make([]RecurringTermRecord, limit)
	for i := range limit {
		res[i] = out[i].rec
	}
	return res
}

// FormatSessionDisplayID shortens a session ID for compact display tables, preserving
// unique trailing characters when the ID starts with a shared template prefix (e.g. rollout- or YYYY-MM-DD).
func FormatSessionDisplayID(sid string, redact bool) string {
	if redact {
		return TruncateRunes(sid, 14)
	}
	r := []rune(sid)
	if len(r) <= 12 {
		return sid
	}
	low := strings.ToLower(sid)
	hasDatePrefix := len(sid) >= 10 && sid[4] == '-' && sid[7] == '-' &&
		sid[0] >= '0' && sid[0] <= '9' && sid[1] >= '0' && sid[1] <= '9' &&
		sid[2] >= '0' && sid[2] <= '9' && sid[3] >= '0' && sid[3] <= '9' &&
		sid[5] >= '0' && sid[5] <= '9' && sid[6] >= '0' && sid[6] <= '9' &&
		sid[8] >= '0' && sid[8] <= '9' && sid[9] >= '0' && sid[9] <= '9'
	if strings.HasPrefix(low, "rollout-") || hasDatePrefix {
		return "…" + string(r[len(r)-11:])
	}
	return string(r[:12])
}

// TruncateRunes truncates s to maxLen runes, appending an ellipsis when clipped.
func TruncateRunes(s string, maxLen int) string {
	runes := []rune(s)
	if maxLen <= 0 || len(runes) <= maxLen {
		return s
	}
	if maxLen == 1 {
		return "…"
	}
	return strings.TrimRight(string(runes[:maxLen-1]), " ") + "…"
}

// FormatIntCommas formats an integer with thousands separators (e.g. 12345 -> "12,345").
func FormatIntCommas(n int) string {
	if n < 0 {
		return "-" + FormatIntCommas(-n)
	}
	s := strconv.Itoa(n)
	var b strings.Builder
	for i := range len(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// RenderTable renders a GitHub-flavored Markdown table; when pad is true, aligns columns for terminal output.
func RenderTable(headers []string, rows [][]string, align []string, minColWidths []int, pad bool) []string {
	ncols, widths := len(headers), make([]int, len(headers))
	if pad {
		for i, h := range headers {
			widths[i] = utf8.RuneCountInString(h)
			if i < len(minColWidths) {
				widths[i] = max(widths[i], minColWidths[i])
			}
		}
		for _, row := range rows {
			for i := range min(ncols, len(row)) {
				widths[i] = max(widths[i], utf8.RuneCountInString(row[i]))
			}
		}
	}
	isRight := func(i int) bool { return i < len(align) && align[i] == "r" }
	fmtRow := func(cells []string) string {
		parts := make([]string, ncols)
		for i := range parts {
			val := ""
			if i < len(cells) {
				val = cells[i]
			}
			if gap := widths[i] - utf8.RuneCountInString(val); pad && gap > 0 {
				if isRight(i) {
					val = strings.Repeat(" ", gap) + val
				} else {
					val += strings.Repeat(" ", gap)
				}
			}
			parts[i] = val
		}
		return "| " + strings.Join(parts, " | ") + " |"
	}
	sep := make([]string, ncols)
	for i := range sep {
		w := 3
		if pad {
			w = max(3, widths[i])
		}
		if isRight(i) && pad {
			sep[i] = strings.Repeat("-", w-1) + ":"
		} else if isRight(i) {
			sep[i] = "---:"
		} else {
			sep[i] = strings.Repeat("-", w)
		}
	}
	out := append(make([]string, 0, len(rows)+2), fmtRow(headers), "| "+strings.Join(sep, " | ")+" |")
	for _, row := range rows {
		out = append(out, fmtRow(row))
	}
	return out
}

func mdCell(val string) string {
	return strings.TrimSpace(strings.NewReplacer("|", `\|`, "\n", " ").Replace(val))
}

// FormatAuditMarkdown renders a crisp, shareable GitHub-flavored Markdown audit report.
func FormatAuditMarkdown(rep AuditReport, redact bool) string {
	srcStr := "none"
	if len(rep.Sources) > 0 {
		keys := sortedMapKeys(rep.Sources)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = fmt.Sprintf("%s: %d", k, rep.Sources[k])
		}
		srcStr = strings.Join(parts, ", ")
	}
	hookPart := ""
	if rep.HookAssistedSessions > 0 {
		hookPart = fmt.Sprintf(", hook_assisted=%d", rep.HookAssistedSessions)
	}
	lines := []string{
		"# englessias Term-Friction Audit", "",
		fmt.Sprintf("- **Generated:** `%s`", rep.GeneratedAt), fmt.Sprintf("- **Sources:** %s", srcStr), "", "## Summary", "",
	}
	sumRows := [][]string{
		{"Sessions scanned", fmt.Sprintf("%d (%d user messages)", rep.SessionsScanned, rep.UserMessages)},
	}
	if rep.SkippedAutomatedSessions > 0 {
		sumRows = append(sumRows, []string{"Skipped automated/subagent sessions", strconv.Itoa(rep.SkippedAutomatedSessions)})
	}
	sumRows = append(sumRows,
		[]string{"Sessions with term friction", fmt.Sprintf("%d (%.1f%%)", rep.ChatsWithTermFriction, rep.ChatsWithTermFrictionPct)},
		[]string{"Friction wall time (total)", fmt.Sprintf("%.2f min (%.1f s)", rep.FrictionWallTimeMin, rep.FrictionWallTimeSec)},
		[]string{"Friction wall time / session", fmt.Sprintf("median %.1f s · p90 %.1f s · max %.1f s", rep.FrictionSecMedian, rep.FrictionSecP90, rep.FrictionSecMax)},
		[]string{"Local search calls (targeted / total)", fmt.Sprintf("%d / %d", rep.TargetedSearchCalls, rep.TotalSearchToolCalls)},
		[]string{"Friction tokens", FormatIntCommas(rep.FrictionTokens)},
		[]string{"Signal breakdown", fmt.Sprintf("memory=%d, cross_script=%d, targeted=%d, clarification=%d, confusion=%d%s",
			rep.MemoryLookupSessions, rep.CrossScriptSearchSessions, rep.TargetedSearchSessions,
			rep.ClarificationSessions, rep.AgentConfusionSessions, hookPart)},
	)
	lines = append(lines, RenderTable([]string{"Metric", "Value"}, sumRows, []string{"l", "r"}, nil, false)...)
	for _, note := range rep.CoverageNotes() {
		lines = append(lines, "", "- "+mdCell(note))
	}
	lines = append(lines, "")

	if rep.CoverageStats != nil {
		cs := rep.CoverageStats
		covRows := [][]string{
			{"Lexicon entries", strconv.Itoa(cs.LexiconEntries)},
			{"Recurring terms (covered / uncovered)", fmt.Sprintf("%d / %d", cs.TermsCovered, cs.TermsUncovered)},
			{"Recurring acronyms (covered / uncovered)", fmt.Sprintf("%d / %d", cs.AcronymsCovered, cs.AcronymsUncovered)},
			{"Recurring phrases (covered / uncovered)", fmt.Sprintf("%d / %d", cs.PhrasesCovered, cs.PhrasesUncovered)},
			{"Short utterances (covered / uncovered)", fmt.Sprintf("%d / %d", cs.UtterancesCovered, cs.UtterancesUncovered)},
		}
		if cs.ControlCuesCovered+cs.ControlCuesUncovered > 0 {
			covRows = append(covRows, []string{"Control language cues (covered / uncovered)", fmt.Sprintf("%d / %d", cs.ControlCuesCovered, cs.ControlCuesUncovered)})
		}
		covRows = append(covRows, []string{"Search targets (with ref / needing ref)", fmt.Sprintf("%d / %d", cs.TargetsWithRef, cs.TargetsNeedingRef)})
		lines = append(lines, "## Lexicon Coverage", "")
		lines = append(lines, RenderTable([]string{"Stream", "Count"}, covRows, []string{"l", "r"}, nil, false)...)
		lines = append(lines, "")
	}

	if len(rep.TopFrictionSessions) > 0 {
		lines = append(lines, "## Top Friction Sessions", "")
		hdr := []string{"Date", "Source", "Session", "Time (s)", "Tokens", "Searches", "Signals", "Hunted Terms"}
		aln := []string{"l", "l", "l", "r", "r", "r", "l", "l"}
		if !redact {
			hdr, aln = append(hdr, "Prompt"), append(aln, "l")
		}
		var rows [][]string
		for _, s := range rep.TopFrictionSessions {
			sid := s.SessionID
			if redact {
				sid = anonSessionID(sid)
			} else {
				sid = FormatSessionDisplayID(sid, false)
			}
			row := []string{
				mdCell(s.Date), mdCell(s.Source), "`" + mdCell(sid) + "`", fmt.Sprintf("%.1f", s.FrictionSec),
				FormatIntCommas(s.FrictionTokens), strconv.Itoa(s.SearchCalls), mdCell(strings.Join(s.Reasons, ", ")), mdCell(cmp.Or(strings.Join(s.HuntedTerms, ", "), "—")),
			}
			if !redact {
				row = append(row, cmp.Or(mdCell(s.PromptPreview), "—"))
			}
			rows = append(rows, row)
		}
		lines = append(lines, RenderTable(hdr, rows, aln, nil, false)...)
		lines = append(lines, "")
	}

	if len(rep.TopRecurringTerms) > 0 {
		lines = append(lines, "## Top Hunted & Recurring Terms", "")
		for _, item := range rep.TopRecurringTerms {
			secPart := ""
			if item.FrictionSec > 0 {
				secPart = fmt.Sprintf(", %.1fs friction", item.FrictionSec)
			}
			varPart := ""
			if len(item.Variants) > 0 {
				varPart = fmt.Sprintf(" [variants: %s]", mdCell(strings.Join(item.Variants, ", ")))
			}
			exPart := ""
			if !redact && len(item.Examples) > 0 {
				exPart = fmt.Sprintf(" — *%q*", mdCell(item.Examples[0]))
			}
			lines = append(lines, fmt.Sprintf("- `%s`%s — %d sessions (friction in %d%s)%s", mdCell(item.Term), varPart, item.Sessions, item.PainSessions, secPart, exPart))
		}
		lines = append(lines, "")
	}

	if len(rep.TopRecurringAcronyms) > 0 {
		lines = append(lines, "## Top Recurring Acronyms", "")
		for _, item := range rep.TopRecurringAcronyms {
			exPart := ""
			if !redact && len(item.Examples) > 0 {
				exPart = fmt.Sprintf(" — *%q*", mdCell(item.Examples[0]))
			}
			lines = append(lines, fmt.Sprintf("- `%s` — %d sessions (friction in %d)%s", mdCell(item.Term), item.Sessions, item.PainSessions, exPart))
		}
		lines = append(lines, "")
	}

	if len(rep.TopRecurringPhrases) > 0 {
		lines = append(lines, "## Top Recurring Phrases", "")
		hdr, aln := []string{"Phrase", "Sessions"}, []string{"l", "r"}
		if !redact {
			hdr, aln = append(hdr, "Example"), append(aln, "l")
		}
		var rows [][]string
		for _, p := range rep.TopRecurringPhrases {
			row := []string{"`" + mdCell(p.Phrase) + "`", strconv.Itoa(p.Sessions)}
			if !redact {
				ex := "—"
				if len(p.Examples) > 0 {
					ex = mdCell(p.Examples[0])
				}
				row = append(row, ex)
			}
			rows = append(rows, row)
		}
		lines = append(lines, RenderTable(hdr, rows, aln, nil, false)...)
		lines = append(lines, "")
	}

	if len(rep.TopShortUtterances) > 0 {
		lines = append(lines, "## Top Short Utterances", "")
		hdr, aln := []string{"Utterance", "Sessions"}, []string{"l", "r"}
		if !redact {
			hdr, aln = append(hdr, "Example"), append(aln, "l")
		}
		var rows [][]string
		for _, u := range rep.TopShortUtterances {
			row := []string{"`" + mdCell(u.Phrase) + "`", strconv.Itoa(u.Sessions)}
			if !redact {
				ex := "—"
				if len(u.Examples) > 0 {
					ex = mdCell(u.Examples[0])
				}
				row = append(row, ex)
			}
			rows = append(rows, row)
		}
		lines = append(lines, RenderTable(hdr, rows, aln, nil, false)...)
		lines = append(lines, "")
	}

	if !redact && len(rep.ControlLanguageCues) > 0 {
		lines = append(lines, "## Control Language Cues", "")
		hdr, aln := []string{"Cue", "Sessions", "Example"}, []string{"l", "r", "l"}
		var rows [][]string
		for _, c := range rep.ControlLanguageCues {
			ex := "—"
			if len(c.Examples) > 0 {
				ex = mdCell(c.Examples[0])
			}
			rows = append(rows, []string{"`" + mdCell(c.Phrase) + "`", strconv.Itoa(c.Sessions), ex})
		}
		lines = append(lines, RenderTable(hdr, rows, aln, nil, false)...)
		lines = append(lines, "")
	}

	if len(rep.DetectedCorrections) > 0 {
		lines = append(lines, "## Detected User Corrections", "")
		hdr, aln := []string{"Date", "Source", "Session", "Pattern"}, []string{"l", "l", "l", "l"}
		if !redact {
			hdr, aln = append(hdr, "Snippet"), append(aln, "l")
		}
		var rows [][]string
		for _, c := range rep.DetectedCorrections {
			sid := c.SessionID
			if redact {
				sid = anonSessionID(sid)
			} else {
				sid = FormatSessionDisplayID(sid, false)
			}
			row := []string{mdCell(c.Date), mdCell(c.Source), "`" + mdCell(sid) + "`", mdCell(c.Pattern)}
			if !redact {
				row = append(row, cmp.Or(mdCell(c.Snippet), "—"))
			}
			rows = append(rows, row)
		}
		lines = append(lines, RenderTable(hdr, rows, aln, nil, false)...)
		lines = append(lines, "")
	}

	if len(rep.RecurringSearchTargets) > 0 {
		lines = append(lines, "## Recurring Search Targets", "")
		var rows [][]string
		for _, st := range rep.RecurringSearchTargets {
			tgtCell := "`" + mdCell(st.Target) + "`"
			if st.NeedsRef {
				tgtCell += " [needs --ref]"
			}
			rows = append(rows, []string{
				tgtCell,
				strconv.Itoa(st.Sessions),
				strconv.Itoa(st.SearchCalls),
				mdCell(st.ToolKind),
			})
		}
		lines = append(lines, RenderTable([]string{"Target", "Sessions", "Calls", "Tool"}, rows, []string{"l", "r", "r", "l"}, nil, false)...)
		lines = append(lines, "")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
}
