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
	clarification, agentConfusion, xmlTag, redactedTag, nonAlnumASCII *regexp.Regexp
	toolMemory, toolGrep, toolFind, toolPatternVal, homePathPrefix    *regexp.Regexp
}

var (
	routineTechWords = linguistics.WordSet(`api json jsonl yaml yml toml xml html http https css sql git file files dir test tests main init diff log logs path port host url uri ssh ssl tls dns tcp udp cpu ram gpu ssd env src bin tmp app web dev cli sdk utf ascii regex grep find bash zsh npm pip node python script config status error debug info warn true false null none build check code line text data list name type value key item user func class import export return async await const index query token tokens server client branch commit bytes truncated com org net www run_command read_file write_file edit_file stdout stderr stdin exit output current existing exists required completes cover evidence documents scope context runtime worktree browser exec`)

	getAuditRe = sync.OnceValue(func() auditRegexSet {
		return auditRegexSet{
			clarification:  regexp.MustCompile(`(?i)(?:я\s+имел(?:а)?\s+в\s+виду|имелось\s+в\s+виду|имею\s+в\s+виду\s+не\s+|я\s+сказал(?:а)?\s+\S+\s*,?\s*а\s+(?:написал[ао]?|распознал[ао]?|вышло)|вместо\s+\S+\s+(?:написал[ао]?|распознал[ао]?|вышло|получилось)|диктовк\p{L}*\s+(?:криво|неправильно|переврал\p{L}*|испортил\p{L}*|написал\p{L}*)|не\s+то\s*,?\s*я\s+(?:про|имел)|это\s+не\s+про\s+\S+\s*,?\s*а\s+про\s+|i\s+meant\s+|not\s+\S+\s*,\s*i\s+mean|what\s+i\s+meant\s+(?:was|is)|dictation\s+(?:wrote|typed|mangled)|me\s+refiero\s+a|quise\s+decir|no\s+me\s+refiero|quer[ií]a\s+decir|ich\s+meinte|statt\s+\S+\s+schrieb|damit\s+meinte\s+ich|je\s+voulais\s+dire|je\s+parlais\s+de|je\s+ne\s+parle\s+pas\s+de|eu\s+quis\s+dizer|mia[łl](?:em|am)\s+na\s+my[śs]li|chodzi[łl]o\s+mi\s+o|я\s+мав\s+на\s+увазі|я\s+мала\s+на\s+увазі|малося\s+на\s+увазі)`),
			agentConfusion: regexp.MustCompile(`(?i)(?:что\s+вы\s+имеете\s+в\s+виду|не\s+наш[её]л\s+упоминаний|непонятн\p{L}+\s+термин|уточните\s*,?\s*что\s+такое|не\s+уверен\s*,?\s*что\s+такое|what\s+do\s+you\s+mean\s+by|couldn'?t\s+find\s+any\s+reference\s+to|not\s+sure\s+what\s+you\s+mean\s+by|a\s+qu[eé]\s+te\s+refieres\s+con|no\s+encontr[eé]\s+ninguna\s+referencia\s+a|was\s+meinst\s+du\s+mit|was\s+meinen\s+sie\s+mit|konnte\s+keinen\s+hinweis\s+auf|que\s+veux[- ]tu\s+dire\s+par|que\s+voulez[- ]vous\s+dire\s+par|je\s+n'ai\s+trouv[eé]\s+aucune\s+r[eé]f[eé]rence|o\s+que\s+voc[eê]\s+quer\s+dizer\s+com|co\s+masz\s+na\s+my[śs]li\s+przez|що\s+ви\s+маєте\s+на\s+увазі|не\s+знайшов\s+згадок)`),
			xmlTag:         regexp.MustCompile(`<[^>]{1,200}>`),
			redactedTag:    regexp.MustCompile(`<REDACTED:[^>]+>`),
			nonAlnumASCII:  regexp.MustCompile(`[^a-z0-9]`),
			toolMemory:     regexp.MustCompile(`(?i)(?:\benglessias\b|\btranscript\.jsonl\b|\bmemories\b|\blexicon\b|\bsession[-_.\s]*search\b|\bhistory[-_.\s]*search\b|\bmemory[-_.\s]*(?:search|lookup|find)\b)`),
			toolGrep:       regexp.MustCompile(`(?i)(?:^|[;&|"'` + "`" + `({\[,:/\s])(?:rg|ripgrep|grep|egrep|fgrep|ag|ack)\b|"(?:query|regex|search_term|fixedstrings|matchperline|grep)"\s*:`),
			toolFind:       regexp.MustCompile(`(?i)(?:^|[;&|"'` + "`" + `({\[,:/\s])(?:find|fd|ls|tree|locate|glob)\b|"(?:glob|glob_pattern|file_pattern|searchdirectory|includes|extensions|maxdepth)"\s*:`),
			toolPatternVal: regexp.MustCompile(`(?i)"pattern"\s*:\s*"([^"]+)"`),
			homePathPrefix: regexp.MustCompile(`/(?:Users|home)/[^/\s"'` + "`" + `,;)}\]]+(?:/|\b)|[A-Za-z]:\\+[Uu]sers\\+[^\\\s"'` + "`" + `,;)}\]]+(?:\\+|\b)`),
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

// MatchClarification reports whether text contains a multilingual user clarification cue.
func MatchClarification(text string) bool { return getAuditRe().clarification.MatchString(text) }

// MatchAgentConfusion reports whether text contains a multilingual agent confusion cue.
func MatchAgentConfusion(text string) bool { return getAuditRe().agentConfusion.MatchString(text) }

func isRoutineOrCommon(w string, langs []string) bool {
	return routineTechWords[w] || linguistics.IsCommonWord(w, langs)
}

func extractRareUserTokens(text string, langs []string) map[string]bool {
	if text == "" {
		return nil
	}
	re := getAuditRe()
	cleaned := matcher.StripURLsAndPaths(re.xmlTag.ReplaceAllString(
		re.redactedTag.ReplaceAllString(privacy.RedactSensitive(matcher.StripFencedCode(text)), " "), " "))
	out := make(map[string]bool)
	for _, tok := range linguistics.Tokenize(linguistics.NormalizeText(cleaned)) {
		rl := utf8.RuneCountInString(tok)
		if rl >= 3 && rl <= 26 && strings.ContainsFunc(tok, func(r rune) bool { return r < '0' || r > '9' }) &&
			!routineTechWords[tok] && !linguistics.IsCommonVerbOrWord(tok, langs) &&
			!slices.ContainsFunc(linguistics.StemVariants(tok, langs), func(st string) bool { return isRoutineOrCommon(st, langs) }) {
			out[tok] = true
		}
	}
	return out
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
	for tok := range tokens {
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
	Limit, Days, TopSessions       int
	SaveBaseline, Redact, AllTurns bool
	Base                           string
	ChatFiles                      []ChatFileRef
	Sources                        []config.SourceSpec
	SinceTS                        float64
	Languages                      []string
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

// RecurringTermRecord tracks a recurring or hunted candidate term.
type RecurringTermRecord struct {
	Term         string  `json:"term"`
	Sessions     int     `json:"sessions"`
	PainSessions int     `json:"pain_sessions"`
	FrictionSec  float64 `json:"friction_sec"`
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
	GeneratedAt               string                  `json:"generated_at"`
	BaselineTS                float64                 `json:"baseline_ts"`
	SessionsScanned           int                     `json:"sessions_scanned"`
	Sources                   map[string]int          `json:"sources"`
	Models                    map[string]int          `json:"models,omitempty"`
	SourcesUsed               []config.SourceSpec     `json:"sources_used"`
	UserMessages              int                     `json:"user_messages"`
	ChatsWithTermFriction     int                     `json:"chats_with_term_friction"`
	ChatsWithTermFrictionPct  float64                 `json:"chats_with_term_friction_pct"`
	ClarificationSessions     int                     `json:"clarification_sessions"`
	AgentConfusionSessions    int                     `json:"agent_confusion_sessions"`
	MemoryLookupSessions      int                     `json:"memory_lookup_sessions"`
	CrossScriptSearchSessions int                     `json:"cross_script_search_sessions"`
	TargetedSearchSessions    int                     `json:"targeted_search_sessions"`
	HookAssistedSessions      int                     `json:"hook_assisted_sessions"`
	TargetedSearchCalls       int                     `json:"targeted_search_calls"`
	TotalSearchToolCalls      int                     `json:"total_search_tool_calls"`
	FrictionWallTimeSec       float64                 `json:"friction_wall_time_sec"`
	FrictionWallTimeMin       float64                 `json:"friction_wall_time_min"`
	FrictionSecMedian         float64                 `json:"friction_sec_median"`
	FrictionSecMean           float64                 `json:"friction_sec_mean"`
	FrictionSecP90            float64                 `json:"friction_sec_p90"`
	FrictionSecMax            float64                 `json:"friction_sec_max"`
	FrictionTokens            int                     `json:"friction_tokens"`
	ToolBreakdown             map[string]int          `json:"tool_breakdown,omitempty"`
	DailyTrend                []DailyPoint            `json:"daily_trend,omitempty"`
	TopFrictionSessions       []FrictionSessionRecord `json:"top_friction_sessions"`
	TopRecurringTerms         []RecurringTermRecord   `json:"top_recurring_terms"`
	BaselineSavedTo           string                  `json:"baseline_saved_to,omitempty"`
	BaselineWarning           string                  `json:"baseline_warning,omitempty"`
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
	for _, v := range stepSec {
		sec += v
	}
	return sec, tok
}

// RunAudit scans local JSONL sessions read-only and quantifies term-lookup friction.
func RunAudit(opts AuditOptions) AuditReport {
	re := getAuditRe()
	opts.Limit, opts.TopSessions = cmp.Or(opts.Limit, 80), max(0, opts.TopSessions)
	sinceTS := opts.SinceTS
	if sinceTS <= 0 && opts.Days > 0 {
		sinceTS = float64(time.Now().Unix()) - float64(opts.Days)*86400.0
	}
	cfg, _ := config.Load(opts.Base, false)
	langs, sourcesUsed, files := effectiveLangs(opts.Languages, cfg.Languages), opts.Sources, opts.ChatFiles
	if sourcesUsed == nil {
		sourcesUsed = cfg.HistorySources
	}
	if sourcesUsed == nil {
		sourcesUsed = []config.SourceSpec{}
	}
	if files == nil {
		files = DiscoverChatFiles(opts.Sources, max(40, opts.Limit*2), opts.Base)
	}

	type datedFile struct {
		mtime float64
		ref   ChatFileRef
	}
	var dated []datedFile
	for _, ref := range files {
		if info, err := os.Stat(ref.Path); err == nil && !info.IsDir() {
			if mt := float64(info.ModTime().UnixNano()) / 1e9; sinceTS <= 0 || mt >= sinceTS {
				dated = append(dated, datedFile{mt, ref})
			}
		}
	}
	slices.SortFunc(dated, func(a, b datedFile) int { return cmp.Compare(b.mtime, a.mtime) })

	now := time.Now().UTC()
	rep := AuditReport{
		GeneratedAt: now.Format("2006-01-02T15:04:05Z"), BaselineTS: math.Round(float64(now.UnixNano())/1e6) / 1000.0,
		Sources: make(map[string]int), SourcesUsed: sourcesUsed,
		ToolBreakdown: map[string]int{"grep_search": 0, "find_ls": 0, "memory_history": 0, "other_search": 0},
	}

	var frictionSessSecs []float64
	var frictionRecords []FrictionSessionRecord
	termDocFreq, painTermFreq, termFrictionSec := make(map[string]int), make(map[string]int), make(map[string]float64)
	type dailyBucket struct {
		sessions, frictionSessions int
		frictionSec                float64
	}
	dailyBuckets := make(map[string]*dailyBucket)

	for _, df := range dated {
		if rep.SessionsScanned >= opts.Limit {
			break
		}
		chat := ParseChatFile(df.ref.App, df.ref.Path, DefaultMaxBytes, DefaultMaxLineBytes)
		if chat == nil {
			continue
		}
		rep.SessionsScanned++
		rep.Sources[df.ref.App]++
		if chat.Model != "" {
			if rep.Models == nil {
				rep.Models = make(map[string]int)
			}
			rep.Models[chat.Model]++
		}
		rep.UserMessages += len(chat.UserMessages)
		rep.TotalSearchToolCalls += chat.SearchToolCalls

		turns := chat.Turns
		if len(turns) == 0 {
			for _, m := range chat.UserMessages {
				turns = append(turns, ParsedTurn{UserText: m})
			}
		}

		sessTokens, sessHuntedSeen := make(map[string]bool), make(map[string]bool)
		var sessHunted, sessReasons, sessHookParts []string
		var sessClarif, sessConfuse, sessMem, sessCross, sessTargeted bool
		sessHasHookCtx := len(chat.HookInjectedTerms) > 0
		var sessTargetedCalls, sessFrictionSearchCalls, sessFrictionTokens int
		var sessFrictionSec float64
		var firstFrictionPrompt string
		singleMassive := len(turns) == 1 && utf8.RuneCountInString(turns[0].UserText) > 2500

		for _, t := range turns {
			tTokens := extractRareUserTokens(t.UserText, langs)
			maps.Copy(sessTokens, tTokens)
			if hc := strings.TrimSpace(t.HookContext); hc != "" {
				sessHasHookCtx, sessHookParts = true, append(sessHookParts, hc)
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
			if re.clarification.MatchString(t.UserText) {
				sessClarif, turnHasFriction = true, true
				if minStep > 0 {
					frictionSteps[minStep] = true
				}
			}
			for idx, atxt := range t.AssistantTexts {
				if re.agentConfusion.MatchString(atxt) {
					sessConfuse, turnHasFriction = true, true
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
					sessMem, turnHasFriction, evTriggered, frictionSteps[ev.ModelStep] = true, true, true, true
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
						sessCross, hitSet = true, ch
					}
					if len(hitSet) > 0 {
						sessTargeted, turnHasFriction, evTriggered, frictionSteps[ev.ModelStep] = true, true, true, true
						sessTargetedCalls++
						maps.Copy(turnHunted, hitSet)
					}
				}
				if evTriggered {
					sessFrictionSearchCalls++
					rep.ToolBreakdown[classifySearchTool(ev.Query, ev.IsMemory)]++
				}
			}

			if turnHasFriction {
				turnSec, turnTok := sumFrictionSteps(t, frictionSteps)
				firstFrictionPrompt = cmp.Or(firstFrictionPrompt, t.UserText)
				sessFrictionSec, sessFrictionTokens = sessFrictionSec+turnSec, sessFrictionTokens+turnTok
				for _, ht := range sortedMapKeys(turnHunted) {
					if !sessHuntedSeen[ht] {
						sessHuntedSeen[ht], sessHunted = true, append(sessHunted, ht)
					}
					if turnSec > 0 {
						termFrictionSec[ht] += turnSec
					}
				}
			}
		}

		for tok := range sessTokens {
			termDocFreq[tok]++
		}
		if sessHasHookCtx {
			rep.HookAssistedSessions++
		}
		addSig := func(on bool, ctr *int, name string) {
			if on {
				*ctr++
				sessReasons = append(sessReasons, name)
			}
		}
		addSig(sessClarif, &rep.ClarificationSessions, "clarification")
		addSig(sessConfuse, &rep.AgentConfusionSessions, "agent_confusion")
		addSig(sessMem, &rep.MemoryLookupSessions, "memory_lookup")
		addSig(sessCross, &rep.CrossScriptSearchSessions, "cross_script_search")
		if sessTargeted {
			rep.TargetedSearchSessions++
			rep.TargetedSearchCalls += sessTargetedCalls
			if !sessCross {
				sessReasons = append(sessReasons, "targeted_search")
			}
		}

		dateStr := ""
		if ts := cmp.Or(chat.FirstTS, chat.Mtime); ts > 0 {
			dateStr = time.Unix(int64(ts), 0).UTC().Format("2006-01-02")
			b := dailyBuckets[dateStr]
			if b == nil {
				b = &dailyBucket{}
				dailyBuckets[dateStr] = b
			}
			b.sessions++
			if len(sessReasons) > 0 {
				b.frictionSessions++
				b.frictionSec += sessFrictionSec
			}
		}
		if len(sessReasons) == 0 {
			continue
		}
		rep.ChatsWithTermFriction++
		rep.FrictionTokens += sessFrictionTokens
		if sessFrictionSec > 0 {
			frictionSessSecs = append(frictionSessSecs, sessFrictionSec)
		}
		if len(sessHunted) > 0 {
			for _, ht := range sessHunted {
				painTermFreq[ht]++
			}
		} else {
			for tok := range sessTokens {
				painTermFreq[tok]++
			}
		}
		sid, huntedClip := chat.SessionID, sessHunted[:min(len(sessHunted), 6)]
		if opts.Redact {
			sid = anonSessionID(sid)
		}
		if huntedClip == nil {
			huntedClip = []string{}
		}
		rec := FrictionSessionRecord{
			Date: dateStr, Source: df.ref.App, SessionID: sid, FrictionSec: round1(sessFrictionSec),
			FrictionTokens: sessFrictionTokens, SearchCalls: sessFrictionSearchCalls, Reasons: sessReasons, HuntedTerms: huntedClip,
		}
		if !opts.Redact {
			rec.PromptPreview = TruncateRunes(privacy.RedactSensitive(strings.Join(strings.Fields(firstFrictionPrompt), " ")), 140)
		}
		frictionRecords = append(frictionRecords, rec)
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
		return cmp.Or(cmp.Compare(b.FrictionSec, a.FrictionSec), cmp.Compare(b.SearchCalls, a.SearchCalls), cmp.Compare(b.FrictionTokens, a.FrictionTokens))
	})
	if frictionRecords == nil {
		frictionRecords = []FrictionSessionRecord{}
	}
	rep.TopFrictionSessions = frictionRecords[:min(len(frictionRecords), opts.TopSessions)]

	var topTerms []RecurringTermRecord
	for t, c := range termDocFreq {
		if !routineTechWords[t] && (c >= 2 || painTermFreq[t] >= 2 || termFrictionSec[t] > 0) {
			topTerms = append(topTerms, RecurringTermRecord{t, c, painTermFreq[t], round1(termFrictionSec[t])})
		}
	}
	slices.SortFunc(topTerms, func(a, b RecurringTermRecord) int {
		return cmp.Or(cmp.Compare(b.FrictionSec, a.FrictionSec), cmp.Compare(b.PainSessions, a.PainSessions), cmp.Compare(b.Sessions, a.Sessions), cmp.Compare(b.Term, a.Term))
	})
	rep.TopRecurringTerms = topTerms[:min(len(topTerms), 20)]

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
	return rep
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
	lines = append(lines, RenderTable([]string{"Metric", "Value"}, [][]string{
		{"Sessions scanned", fmt.Sprintf("%d (%d user messages)", rep.SessionsScanned, rep.UserMessages)},
		{"Sessions with term friction", fmt.Sprintf("%d (%.1f%%)", rep.ChatsWithTermFriction, rep.ChatsWithTermFrictionPct)},
		{"Friction wall time (total)", fmt.Sprintf("%.2f min (%.1f s)", rep.FrictionWallTimeMin, rep.FrictionWallTimeSec)},
		{"Friction wall time / session", fmt.Sprintf("median %.1f s · p90 %.1f s · max %.1f s", rep.FrictionSecMedian, rep.FrictionSecP90, rep.FrictionSecMax)},
		{"Local search calls (targeted / total)", fmt.Sprintf("%d / %d", rep.TargetedSearchCalls, rep.TotalSearchToolCalls)},
		{"Friction tokens", FormatIntCommas(rep.FrictionTokens)},
		{"Signal breakdown", fmt.Sprintf("memory=%d, cross_script=%d, targeted=%d, clarification=%d, confusion=%d%s",
			rep.MemoryLookupSessions, rep.CrossScriptSearchSessions, rep.TargetedSearchSessions,
			rep.ClarificationSessions, rep.AgentConfusionSessions, hookPart)},
	}, []string{"l", "r"}, nil, false)...)
	lines = append(lines, "")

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
			} else if len(sid) > 12 {
				sid = sid[:12]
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
		for _, item := range rep.TopRecurringTerms[:min(15, len(rep.TopRecurringTerms))] {
			secPart := ""
			if item.FrictionSec > 0 {
				secPart = fmt.Sprintf(", %.1fs friction", item.FrictionSec)
			}
			lines = append(lines, fmt.Sprintf("- `%s` — %d sessions (friction in %d%s)", mdCell(item.Term), item.Sessions, item.PainSessions, secPart))
		}
		lines = append(lines, "")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
}
