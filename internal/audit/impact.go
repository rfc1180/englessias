package audit

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/lexicon"
	"github.com/rfc1180/englessias/internal/linguistics"
)

const (
	minBaselineSessions    = 10
	minPostSessions        = 10
	minInvocationsForStale = 20
	maxStaleTermsSample    = 25
)

var deformedMatchTypes = linguistics.WordSet("stem translit layout typo dictation_glue dictation_split correction")

// ImpactOptions configures ComputeImpact.
type ImpactOptions struct {
	Days          int
	Limit         int
	Base          string
	MetricsOnly   bool
	PostChatFiles []ChatFileRef
	Sources       []config.SourceSpec
}

// TriggerHitCount pairs a matched surface token and match type with its hit count.
type TriggerHitCount struct {
	Token     string `json:"token"`
	MatchType string `json:"match_type"`
	Count     int    `json:"count"`
}

// TermHitCount pairs a helped term with its hit count and top observed triggers.
type TermHitCount struct {
	Term     string            `json:"term"`
	Count    int               `json:"count"`
	Triggers []TriggerHitCount `json:"triggers,omitempty"`
}

// LatencySummary summarizes observed hook latency percentiles in ms.
type LatencySummary struct {
	P50All    float64 `json:"p50_all"`
	P95All    float64 `json:"p95_all"`
	P50Stage1 float64 `json:"p50_stage1"`
}

// ObservedMetrics summarizes factual telemetry from metrics.jsonl.
type ObservedMetrics struct {
	WindowDays          int            `json:"window_days"`
	HookInvocations     int            `json:"hook_invocations"`
	UserPromptChecks    int            `json:"user_prompt_checks"`
	HintsFired          int            `json:"hints_fired"`
	SoftHits            int            `json:"soft_hits"`
	FireRatePct         float64        `json:"fire_rate_pct"`
	DeformedTermRescues int            `json:"deformed_term_rescues"`
	ExactOnlyHits       int            `json:"exact_only_hits"`
	HookTaxTokens       int            `json:"hook_tax_tokens"`
	AvgTokensPerHint    float64        `json:"avg_tokens_per_hint"`
	LatencyMS           LatencySummary `json:"latency_ms"`
	Agents              map[string]int `json:"agents,omitempty"`
	Stages              map[string]int `json:"stages"`
	MatchTypes          map[string]int `json:"match_types"`
	TopHelpedTerms      []TermHitCount `json:"top_helped_terms"`
}

// BeforeAfterReport summarizes non-overlapping pre/post baseline audit comparison.
type BeforeAfterReport struct {
	Status                      string                `json:"status"` // no_baseline | insufficient_baseline | insufficient_data | ready
	Message                     string                `json:"message,omitempty"`
	SourcesHint                 string                `json:"sources_hint,omitempty"`
	MinBaselineSessionsRequired int                   `json:"min_baseline_sessions_required,omitempty"`
	MinSessionsRequired         int                   `json:"min_sessions_required,omitempty"`
	BaselineDate                string                `json:"baseline_date,omitempty"`
	BaselineSessions            int                   `json:"baseline_sessions,omitempty"`
	PostSessions                int                   `json:"post_sessions,omitempty"`
	BaselineSources             map[string]int        `json:"baseline_sources,omitempty"`
	PostSources                 map[string]int        `json:"post_sources,omitempty"`
	BaselineMsgsPerChat         float64               `json:"baseline_msgs_per_chat,omitempty"`
	PostMsgsPerChat             float64               `json:"post_msgs_per_chat,omitempty"`
	ComparabilityWarning        string                `json:"comparability_warning,omitempty"`
	BaselineFrictionPct         float64               `json:"baseline_friction_pct,omitempty"`
	PostFrictionPct             float64               `json:"post_friction_pct,omitempty"`
	DeltaFrictionPct            float64               `json:"delta_friction_pct,omitempty"`
	BaselineTargetedSessions    int                   `json:"baseline_targeted_search_sessions,omitempty"`
	PostTargetedSessions        int                   `json:"post_targeted_search_sessions,omitempty"`
	BaselineTargetedPct         float64               `json:"baseline_targeted_search_pct,omitempty"`
	PostTargetedPct             float64               `json:"post_targeted_search_pct,omitempty"`
	DeltaTargetedPct            float64               `json:"delta_targeted_search_pct,omitempty"`
	BaselineFrictionWallTimeMin float64               `json:"baseline_friction_wall_time_min,omitempty"`
	PostFrictionWallTimeMin     float64               `json:"post_friction_wall_time_min,omitempty"`
	BaselineFrictionSecMedian   float64               `json:"baseline_friction_sec_median,omitempty"`
	PostFrictionSecMedian       float64               `json:"post_friction_sec_median,omitempty"`
	DeltaFrictionSecMedian      float64               `json:"delta_friction_sec_median,omitempty"`
	BaselineFrictionSecPerChat  float64               `json:"baseline_friction_sec_per_chat,omitempty"`
	PostFrictionSecPerChat      float64               `json:"post_friction_sec_per_chat,omitempty"`
	DeltaFrictionSecPerChat     float64               `json:"delta_friction_sec_per_chat,omitempty"`
	BaselineFrictionTokens      int                   `json:"baseline_friction_tokens,omitempty"`
	PostFrictionTokens          int                   `json:"post_friction_tokens,omitempty"`
	BaselineTokensPerChat       int                   `json:"baseline_tokens_per_chat,omitempty"`
	PostTokensPerChat           int                   `json:"post_tokens_per_chat,omitempty"`
	DeltaTokensPerChat          int                   `json:"delta_tokens_per_chat,omitempty"`
	NewCandidateTerms           []RecurringTermRecord `json:"new_candidate_terms,omitempty"`
}

// TermHygieneRecord flags a high-frequency or unguarded lexicon term that may benefit from when/not guards.
type TermHygieneRecord struct {
	Term     string  `json:"term"`
	Hits     int     `json:"hits"`
	SharePct float64 `json:"share_pct"`
	Guarded  bool    `json:"guarded"`
	Reason   string  `json:"reason"`
}

// ImpactReport is the top-level output of `englessias impact`.
type ImpactReport struct {
	WindowDays       int                 `json:"window_days"`
	Observed         ObservedMetrics     `json:"observed"`
	BeforeAfter      BeforeAfterReport   `json:"before_after"`
	NoisyTerms       []TermHygieneRecord `json:"noisy_terms,omitempty"`
	StaleTermsCount  int                 `json:"stale_terms_count,omitempty"`
	StaleTermsSample []string            `json:"stale_terms_sample,omitempty"`
}

// ParseUTC parses an ISO-8601 UTC timestamp ("YYYY-MM-DDTHH:MM:SSZ") without DST drift.
func ParseUTC(ts string) float64 {
	if t, err := time.Parse("2006-01-02T15:04:05Z", strings.TrimSpace(ts)); err == nil {
		return float64(t.UTC().Unix())
	}
	return 0.0
}

func findNewCandidateTerms(postAudit AuditReport, root string, langs []string, limit int) []RecurringTermRecord {
	entries, _ := lexicon.Load(root, false)
	known := make(map[string]bool, len(entries)*4)
	for _, e := range entries {
		for _, f := range append([]string{e.Term}, e.Aliases...) {
			if nf := strings.TrimSpace(linguistics.NormalizeText(f)); nf != "" {
				known[nf] = true
				for _, st := range linguistics.StemVariants(nf, langs) {
					known[st] = true
				}
			}
		}
	}
	var out []RecurringTermRecord
	for _, item := range postAudit.TopRecurringTerms {
		nt := strings.TrimSpace(linguistics.NormalizeText(item.Term))
		if nt == "" || known[nt] || slices.ContainsFunc(linguistics.StemVariants(nt, langs), func(st string) bool { return known[st] }) {
			continue
		}
		if out = append(out, item); len(out) >= limit {
			break
		}
	}
	return out
}

func parseMatchPair(raw string) (tok, term, mtype string, ok bool) {
	if !strings.HasSuffix(raw, ")") {
		return "", "", "", false
	}
	open := strings.LastIndexByte(raw, '(')
	if open <= 0 || open >= len(raw)-1 {
		return "", "", "", false
	}
	mtype = strings.TrimSpace(raw[open+1 : len(raw)-1])
	left := raw[:open]
	tok, term, ok = strings.Cut(left, "->")
	tok, term = strings.TrimSpace(tok), strings.TrimSpace(term)
	if !ok || tok == "" || term == "" || mtype == "" {
		return "", "", "", false
	}
	return tok, term, mtype, true
}

// FormatTermTriggers formats observed triggers as "tok[type]×N, ...".
func FormatTermTriggers(triggers []TriggerHitCount, maxItems int) string {
	if len(triggers) == 0 {
		return ""
	}
	n := len(triggers)
	if maxItems > 0 && n > maxItems {
		n = maxItems
	}
	parts := make([]string, n)
	for i := range n {
		tr := triggers[i]
		parts[i] = fmt.Sprintf("%s[%s]×%d", tr.Token, tr.MatchType, tr.Count)
	}
	return strings.Join(parts, ", ")
}

// FormatAgentCounts renders sorted agent check counts (e.g. "antigravity=42, codex=12").
func FormatAgentCounts(agents map[string]int) string {
	if len(agents) == 0 {
		return ""
	}
	type kv struct {
		k string
		v int
	}
	kvs := make([]kv, 0, len(agents))
	for k, v := range agents {
		kvs = append(kvs, kv{k, v})
	}
	slices.SortFunc(kvs, func(a, b kv) int { return cmp.Or(cmp.Compare(b.v, a.v), cmp.Compare(a.k, b.k)) })
	parts := make([]string, len(kvs))
	for i, p := range kvs {
		parts[i] = fmt.Sprintf("%s=%d", p.k, p.v)
	}
	return strings.Join(parts, ", ")
}

func computeObserved(mpath string, days int) (ObservedMetrics, map[string]int, map[string][]TriggerHitCount) {
	cutoffTS := float64(time.Now().Unix()) - float64(days)*86400.0
	stages, matchTypes, topTerms := make(map[string]int), make(map[string]int), make(map[string]int)
	agents := make(map[string]int)
	type trigKey struct{ tok, mtype string }
	termTriggers := make(map[string]map[trigKey]int)
	var latAll, latS1 []float64
	var rowsN, totalHintTokens, totalHintsFired, totalSoftHits, deformedRescues, exactOnlyHits int
	if raw, err := os.ReadFile(mpath); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			var r struct {
				TS, Stage  string
				Agent      string   `json:"agent"`
				MS         float64
				HintsN     int      `json:"hints_n"`
				SoftHits   int      `json:"soft_hits"`
				HintTokens int      `json:"hint_tokens"`
				MatchTypes []string `json:"match_types"`
				Terms      []string `json:"terms"`
				Matches    []string `json:"matches"`
			}
			if line = strings.TrimSpace(line); line == "" || json.Unmarshal([]byte(line), &r) != nil {
				continue
			}
			if ep := ParseUTC(r.TS); ep > 0 && ep < cutoffTS {
				continue
			}
			rowsN++
			st := cmp.Or(r.Stage, "unknown")
			stages[st]++
			if st != "fast_inv" {
				latAll = append(latAll, r.MS)
				if ag := strings.TrimSpace(r.Agent); ag != "" {
					agents[ag]++
				}
			}
			if st == "stage1_hit" {
				latS1 = append(latS1, r.MS)
			}
			totalSoftHits += r.SoftHits
			if r.HintsN <= 0 {
				continue
			}
			totalHintsFired++
			totalHintTokens += r.HintTokens
			isDeformed := false
			for _, mt := range r.MatchTypes {
				matchTypes[mt]++
				isDeformed = isDeformed || deformedMatchTypes[mt]
			}
			if isDeformed {
				deformedRescues++
			} else {
				exactOnlyHits++
			}
			for _, t := range r.Terms {
				topTerms[t]++
			}
			for _, mp := range r.Matches {
				if tok, term, mtype, ok := parseMatchPair(mp); ok {
					if termTriggers[term] == nil {
						termTriggers[term] = make(map[trigKey]int, 4)
					}
					termTriggers[term][trigKey{tok, mtype}]++
				}
			}
		}
	}
	avgTok := 0.0
	if totalHintsFired > 0 {
		avgTok = round1(float64(totalHintTokens) / float64(totalHintsFired))
	}
	helped := make([]TermHitCount, 0, len(topTerms))
	allTermTriggers := make(map[string][]TriggerHitCount, len(termTriggers))
	for term, cnt := range topTerms {
		var trigs []TriggerHitCount
		if tm := termTriggers[term]; len(tm) > 0 {
			trigs = make([]TriggerHitCount, 0, len(tm))
			for k, c := range tm {
				trigs = append(trigs, TriggerHitCount{Token: k.tok, MatchType: k.mtype, Count: c})
			}
			slices.SortFunc(trigs, func(a, b TriggerHitCount) int {
				return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Token, b.Token), cmp.Compare(a.MatchType, b.MatchType))
			})
			allTermTriggers[term] = trigs
			trigs = trigs[:min(len(trigs), 5)]
		}
		helped = append(helped, TermHitCount{Term: term, Count: cnt, Triggers: trigs})
	}
	slices.SortFunc(helped, func(a, b TermHitCount) int { return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Term, b.Term)) })
	if len(agents) == 0 {
		agents = nil
	}
	return ObservedMetrics{
		WindowDays: days, HookInvocations: rowsN, UserPromptChecks: len(latAll),
		HintsFired: totalHintsFired, SoftHits: totalSoftHits, FireRatePct: pctOf(totalHintsFired, len(latAll)),
		DeformedTermRescues: deformedRescues, ExactOnlyHits: exactOnlyHits,
		HookTaxTokens: totalHintTokens, AvgTokensPerHint: avgTok,
		LatencyMS: LatencySummary{percentile(latAll, 50), percentile(latAll, 95), percentile(latS1, 50)},
		Agents:    agents, Stages: stages, MatchTypes: matchTypes, TopHelpedTerms: helped[:min(len(helped), 15)],
	}, topTerms, allTermTriggers
}

func isShortOrHomonymEntry(e lexicon.TermEntry, langs []string) bool {
	forms := make([]string, 0, 1+len(e.Aliases))
	forms = append(forms, e.Term)
	forms = append(forms, e.Aliases...)
	for _, f := range forms {
		nf := strings.TrimSpace(linguistics.NormalizeText(f))
		if nf == "" || strings.ContainsRune(nf, ' ') {
			continue
		}
		if utf8.RuneCountInString(nf) <= 4 || linguistics.IsCommonVerbOrWord(nf, langs) {
			return true
		}
	}
	return false
}

// triggeredByShortOrHomonym checks whether observed triggers for term actually came from short (<=4 rune)
// or common single-word forms rather than multi-word phrases or long distinct tokens.
func triggeredByShortOrHomonym(trigs []TriggerHitCount, langs []string) bool {
	total, risky := 0, 0
	for _, tr := range trigs {
		total += tr.Count
		if tr.MatchType == "phrase" {
			continue
		}
		nt := strings.TrimSpace(linguistics.NormalizeText(tr.Token))
		if nt == "" || strings.ContainsRune(nt, ' ') {
			continue
		}
		if utf8.RuneCountInString(nt) <= 4 || linguistics.IsCommonVerbOrWord(nt, langs) {
			risky += tr.Count
		}
	}
	return total > 0 && risky >= 10 && float64(risky)/float64(total) >= 0.25
}

func computeLexiconHygiene(obs ObservedMetrics, termHits map[string]int, termTriggers map[string][]TriggerHitCount, root string, langs []string) ([]TermHygieneRecord, int, []string) {
	entries, _ := lexicon.Load(root, false)
	entryByNorm := make(map[string]lexicon.TermEntry, len(entries))
	for _, e := range entries {
		if nt := strings.TrimSpace(linguistics.NormalizeText(e.Term)); nt != "" {
			entryByNorm[nt] = e
		}
	}

	var noisy []TermHygieneRecord
	for term, hits := range termHits {
		if hits <= 0 {
			continue
		}
		sharePct := pctOf(hits, obs.HookInvocations)
		entry, hasEntry := entryByNorm[strings.TrimSpace(linguistics.NormalizeText(term))]
		guarded := hasEntry && (len(entry.When) > 0 || len(entry.NotWhen) > 0)
		highShare := hits >= 5 && sharePct >= 20.0
		var unguardedRisk bool
		if hits >= 10 && hasEntry && !guarded {
			if trigs := termTriggers[term]; len(trigs) > 0 {
				unguardedRisk = triggeredByShortOrHomonym(trigs, langs)
			} else {
				unguardedRisk = isShortOrHomonymEntry(entry, langs)
			}
		}
		if highShare || unguardedRisk {
			reason := "high_trigger_share"
			if !highShare {
				reason = "unguarded_short_or_homonym"
			}
			noisy = append(noisy, TermHygieneRecord{
				Term:     term,
				Hits:     hits,
				SharePct: sharePct,
				Guarded:  guarded,
				Reason:   reason,
			})
		}
	}
	slices.SortFunc(noisy, func(a, b TermHygieneRecord) int {
		return cmp.Or(
			cmp.Compare(b.Hits, a.Hits),
			cmp.Compare(b.SharePct, a.SharePct),
			cmp.Compare(a.Term, b.Term),
		)
	})

	var staleCount int
	var staleSample []string
	if obs.HookInvocations >= minInvocationsForStale && len(entries) > 0 {
		hitNorm := make(map[string]bool, len(termHits))
		for term, hits := range termHits {
			if hits > 0 {
				hitNorm[strings.TrimSpace(linguistics.NormalizeText(term))] = true
			}
		}
		var stale []string
		for _, e := range entries {
			nt := strings.TrimSpace(linguistics.NormalizeText(e.Term))
			if nt != "" && !hitNorm[nt] {
				stale = append(stale, e.Term)
			}
		}
		slices.Sort(stale)
		staleCount = len(stale)
		if len(stale) > 0 {
			staleSample = stale[:min(len(stale), maxStaleTermsSample)]
		}
	}
	return noisy, staleCount, staleSample
}

type impactPostCache struct {
	Key     string      `json:"key"`
	SavedAt int64       `json:"saved_at"`
	Post    AuditReport `json:"post"`
}

const impactCacheTTLSec = 300

func impactCacheKey(bTS float64, limit int, sources []config.SourceSpec, skipPrefixes []string) string {
	h := sha256.New()
	fmt.Fprintf(h, "v2|%.3f|%d|", bTS, limit)
	for _, s := range sources {
		fmt.Fprintf(h, "%s=%s;", s.Name, s.EffectivePattern())
	}
	for _, p := range skipPrefixes {
		fmt.Fprintf(h, "sp:%s;", strings.ToLower(strings.TrimSpace(p)))
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

func buildComparabilityWarning(bSources, pSources map[string]int, bSessions, pSessions int, bMsgs, pMsgs float64) string {
	var reasons []string
	if pSessions > 0 && len(bSources) > 0 && len(pSources) > 0 {
		for src, cnt := range pSources {
			share := float64(cnt) / float64(pSessions)
			if share >= 0.25 && bSources[src] == 0 {
				reasons = append(reasons, fmt.Sprintf("source %q is %.0f%% of post chats (%d/%d) but absent in baseline", src, share*100, cnt, pSessions))
			}
		}
	}
	if bMsgs >= 3.0 && pMsgs > 0 && pMsgs < bMsgs*0.5 {
		reasons = append(reasons, fmt.Sprintf("avg messages/chat dropped from %.1f to %.1f (possible short/delegated session dilution)", bMsgs, pMsgs))
	}
	if len(reasons) == 0 {
		return ""
	}
	return "Samples not directly comparable: " + strings.Join(reasons, "; ") + ". Re-run `englessias audit --save-baseline` on matching sources for a clean apples-to-apples delta."
}

func computeBeforeAfter(opts ImpactOptions, root string, cfg config.Config, langs []string) BeforeAfterReport {
	if opts.MetricsOnly {
		return BeforeAfterReport{Status: "skipped", Message: "Transcript before/after scan skipped (--metrics-only)."}
	}
	raw, err := os.ReadFile(filepath.Join(root, "baseline.json"))
	var baseline AuditReport
	if err != nil || json.Unmarshal(raw, &baseline) != nil || (baseline.GeneratedAt == "" && baseline.BaselineTS <= 0) {
		return BeforeAfterReport{Status: "no_baseline", Message: "No baseline.json found. Run `englessias audit --save-baseline` first."}
	}
	bTS, bSessions, bPct := cmp.Or(baseline.BaselineTS, ParseUTC(baseline.GeneratedAt)), baseline.SessionsScanned, baseline.ChatsWithTermFrictionPct
	if bTS <= 0 || bSessions < minBaselineSessions {
		return BeforeAfterReport{
			Status: "insufficient_baseline", MinBaselineSessionsRequired: minBaselineSessions,
			BaselineDate: baseline.GeneratedAt, BaselineSessions: bSessions, BaselineFrictionPct: bPct,
			Message: fmt.Sprintf("Baseline only has %d sessions (or invalid timestamp); need >= %d baseline sessions before claiming a delta. Re-run `englessias audit --source <glob> --save-baseline`.", bSessions, minBaselineSessions),
		}
	}
	effSources, sourcesHint := opts.Sources, ""
	if opts.PostChatFiles == nil && effSources == nil && len(cfg.HistorySources) == 0 && len(baseline.SourcesUsed) > 0 {
		effSources = baseline.SourcesUsed
		sourcesHint = "Reused sources_used from baseline.json because history_sources is empty in config.json. Add them to config.json under history_sources for automatic impact checks."
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = max(80, min(500, bSessions))
	}
	var post AuditReport
	cachePath := filepath.Join(root, "impact_cache.json")
	cacheKey := ""
	cacheHit := false
	if opts.PostChatFiles == nil {
		cacheSources := effSources
		if cacheSources == nil {
			cacheSources = cfg.HistorySources
		}
		if len(cacheSources) > 0 {
			cacheKey = impactCacheKey(bTS, limit, cacheSources, cfg.SkipPrefixes)
			if cb, cerr := os.ReadFile(cachePath); cerr == nil {
				var cached impactPostCache
				if json.Unmarshal(cb, &cached) == nil && cached.Key == cacheKey && time.Now().Unix()-cached.SavedAt <= impactCacheTTLSec {
					post, cacheHit = cached.Post, true
				}
			}
		}
	}
	if !cacheHit {
		post = RunAudit(AuditOptions{Limit: limit, Base: root, ChatFiles: opts.PostChatFiles, Sources: effSources, SinceTS: bTS, TopSessions: 10})
		if cacheKey != "" {
			if rawCache, merr := json.Marshal(impactPostCache{Key: cacheKey, SavedAt: time.Now().Unix(), Post: post}); merr == nil {
				_ = config.AtomicWriteFile(cachePath, rawCache, 0o600)
			}
		}
	}
	newCands := findNewCandidateTerms(post, root, langs, 10)
	if post.SessionsScanned < minPostSessions {
		return BeforeAfterReport{
			Status: "insufficient_data", MinSessionsRequired: minPostSessions,
			BaselineDate: baseline.GeneratedAt, BaselineSessions: bSessions, BaselineFrictionPct: bPct,
			PostSessions: post.SessionsScanned, NewCandidateTerms: newCands, SourcesHint: sourcesHint,
			Message: fmt.Sprintf("Only %d post-baseline sessions found (need >= %d before claiming a delta).", post.SessionsScanned, minPostSessions),
		}
	}
	bTargPct, pTargPct := pctOf(baseline.TargetedSearchSessions, bSessions), pctOf(post.TargetedSearchSessions, post.SessionsScanned)
	bWallSec := cmp.Or(baseline.FrictionWallTimeSec, baseline.FrictionWallTimeMin*60.0)
	pWallSec := cmp.Or(post.FrictionWallTimeSec, post.FrictionWallTimeMin*60.0)
	bSecPerChat := round1(bWallSec / float64(bSessions))
	pSecPerChat := round1(pWallSec / float64(post.SessionsScanned))
	bTokPerChat := int(math.Round(float64(baseline.FrictionTokens) / float64(bSessions)))
	pTokPerChat := int(math.Round(float64(post.FrictionTokens) / float64(post.SessionsScanned)))
	bMsgsPerChat := round1(float64(baseline.UserMessages) / float64(bSessions))
	pMsgsPerChat := round1(float64(post.UserMessages) / float64(post.SessionsScanned))
	compWarn := buildComparabilityWarning(baseline.Sources, post.Sources, bSessions, post.SessionsScanned, bMsgsPerChat, pMsgsPerChat)
	return BeforeAfterReport{
		Status: "ready", BaselineDate: baseline.GeneratedAt, BaselineSessions: bSessions, PostSessions: post.SessionsScanned,
		BaselineSources: baseline.Sources, PostSources: post.Sources,
		BaselineMsgsPerChat: bMsgsPerChat, PostMsgsPerChat: pMsgsPerChat,
		ComparabilityWarning: compWarn,
		BaselineFrictionPct: bPct, PostFrictionPct: post.ChatsWithTermFrictionPct, DeltaFrictionPct: round1(post.ChatsWithTermFrictionPct - bPct),
		BaselineTargetedSessions: baseline.TargetedSearchSessions, PostTargetedSessions: post.TargetedSearchSessions,
		BaselineTargetedPct: bTargPct, PostTargetedPct: pTargPct, DeltaTargetedPct: round1(pTargPct - bTargPct),
		BaselineFrictionWallTimeMin: baseline.FrictionWallTimeMin, PostFrictionWallTimeMin: post.FrictionWallTimeMin,
		BaselineFrictionSecMedian: baseline.FrictionSecMedian, PostFrictionSecMedian: post.FrictionSecMedian,
		DeltaFrictionSecMedian: round1(post.FrictionSecMedian - baseline.FrictionSecMedian),
		BaselineFrictionSecPerChat: bSecPerChat, PostFrictionSecPerChat: pSecPerChat,
		DeltaFrictionSecPerChat: round1(pSecPerChat - bSecPerChat),
		BaselineFrictionTokens: baseline.FrictionTokens, PostFrictionTokens: post.FrictionTokens,
		BaselineTokensPerChat: bTokPerChat, PostTokensPerChat: pTokPerChat,
		DeltaTokensPerChat: pTokPerChat - bTokPerChat,
		NewCandidateTerms: newCands, SourcesHint: sourcesHint,
	}
}

// ComputeImpact reports factual observed metrics separately from non-overlapping before/after deltas.
func ComputeImpact(opts ImpactOptions) ImpactReport {
	days, root := cmp.Or(opts.Days, 7), config.ResolveBase(opts.Base)
	cfg, _ := config.Load(root, false)
	langs := effectiveLangs(nil, cfg.Languages)
	obs, termHits, termTriggers := computeObserved(filepath.Join(root, "metrics.jsonl"), days)
	noisy, staleCount, staleSample := computeLexiconHygiene(obs, termHits, termTriggers, root, langs)
	return ImpactReport{
		WindowDays:       days,
		Observed:         obs,
		BeforeAfter:      computeBeforeAfter(opts, root, cfg, langs),
		NoisyTerms:       noisy,
		StaleTermsCount:  staleCount,
		StaleTermsSample: staleSample,
	}
}

// FormatSignedIntCommas formats a signed integer with leading +/- and thousands commas.
func FormatSignedIntCommas(n int) string {
	if n > 0 {
		return "+" + FormatIntCommas(n)
	}
	return FormatIntCommas(n)
}

// FormatImpactMarkdown renders a shareable GitHub-flavored Markdown impact report with apples-to-apples per-chat deltas.
func FormatImpactMarkdown(rep ImpactReport) string {
	obs, ba := rep.Observed, rep.BeforeAfter
	lines := []string{
		fmt.Sprintf("# englessias Impact Report (last %d days)", obs.WindowDays), "",
		"## Observed Local Hook Telemetry", "",
	}
	obsRows := [][]string{
		{"Prompt checks", FormatIntCommas(obs.UserPromptChecks)},
		{"Hints fired", fmt.Sprintf("%s (%.1f%%)", FormatIntCommas(obs.HintsFired), obs.FireRatePct)},
		{"Deformed-term rescues", FormatIntCommas(obs.DeformedTermRescues)},
		{"Median latency (p50 / p95)", fmt.Sprintf("%.1f ms / %.1f ms", obs.LatencyMS.P50All, obs.LatencyMS.P95All)},
		{"Avg hint size", fmt.Sprintf("~%.0f tok", obs.AvgTokensPerHint)},
		{"Total hook token tax", FormatIntCommas(obs.HookTaxTokens) + " tok"},
	}
	if len(obs.Agents) > 0 {
		obsRows = append(obsRows, []string{"Agents", FormatAgentCounts(obs.Agents)})
	}
	lines = append(lines, RenderTable([]string{"Metric", "Value"}, obsRows, []string{"l", "r"}, nil, false)...)
	lines = append(lines, "", "## Before / After (per-chat normalized)", "")
	if ba.Status == "ready" {
		if ba.BaselineDate != "" {
			lines = append(lines, fmt.Sprintf("- **Baseline:** `%s` (%d chats) vs **Post-baseline:** %d chats", ba.BaselineDate[:min(len(ba.BaselineDate), 10)], ba.BaselineSessions, ba.PostSessions), "")
		} else {
			lines = append(lines, fmt.Sprintf("- **Sample:** %d baseline chats vs %d post-baseline chats", ba.BaselineSessions, ba.PostSessions), "")
		}
		baRows := [][]string{
			{"Chats with word stumbles", fmt.Sprintf("%.1f%%", ba.BaselineFrictionPct), fmt.Sprintf("%.1f%%", ba.PostFrictionPct), fmt.Sprintf("%+.1f pp", ba.DeltaFrictionPct)},
			{"Targeted search chats", fmt.Sprintf("%.1f%%", ba.BaselineTargetedPct), fmt.Sprintf("%.1f%%", ba.PostTargetedPct), fmt.Sprintf("%+.1f pp", ba.DeltaTargetedPct)},
			{"Median wait / affected chat", fmt.Sprintf("%.1f s", ba.BaselineFrictionSecMedian), fmt.Sprintf("%.1f s", ba.PostFrictionSecMedian), fmt.Sprintf("%+.1f s", ba.DeltaFrictionSecMedian)},
			{"Avg wait / chat", fmt.Sprintf("%.1f s", ba.BaselineFrictionSecPerChat), fmt.Sprintf("%.1f s", ba.PostFrictionSecPerChat), fmt.Sprintf("%+.1f s", ba.DeltaFrictionSecPerChat)},
		}
		if ba.BaselineTokensPerChat > 0 || ba.PostTokensPerChat > 0 {
			baRows = append(baRows, []string{
				"Friction tokens / chat",
				FormatIntCommas(ba.BaselineTokensPerChat),
				FormatIntCommas(ba.PostTokensPerChat),
				FormatSignedIntCommas(ba.DeltaTokensPerChat),
			})
		}
		lines = append(lines, RenderTable([]string{"Metric", "Before", "After", "Change"}, baRows, []string{"l", "r", "r", "r"}, nil, false)...)
		if ba.ComparabilityWarning != "" {
			lines = append(lines, "", "> **Note:** "+ba.ComparabilityWarning)
		}
	} else {
		lines = append(lines, fmt.Sprintf("- **Status:** %s", cmp.Or(ba.Message, ba.Status)))
	}
	if len(obs.TopHelpedTerms) > 0 {
		lines = append(lines, "", "## Top Helped Terms", "")
		for _, it := range obs.TopHelpedTerms[:min(10, len(obs.TopHelpedTerms))] {
			trigPart := ""
			if len(it.Triggers) > 0 {
				trigPart = fmt.Sprintf(" (%s)", mdCell(FormatTermTriggers(it.Triggers, 4)))
			}
			lines = append(lines, fmt.Sprintf("- `%s` — %d hits%s", mdCell(it.Term), it.Count, trigPart))
		}
	}
	if len(ba.NewCandidateTerms) > 0 {
		lines = append(lines, "", "## New Candidate Terms (not in lexicon)", "")
		for _, it := range ba.NewCandidateTerms[:min(10, len(ba.NewCandidateTerms))] {
			lines = append(lines, fmt.Sprintf("- `%s` — %d chats (%d stumbles)", mdCell(it.Term), it.Sessions, it.PainSessions))
		}
	}
	if len(rep.NoisyTerms) > 0 || rep.StaleTermsCount > 0 {
		lines = append(lines, "", "## Lexicon Hygiene", "")
		if len(rep.NoisyTerms) > 0 {
			lines = append(lines, fmt.Sprintf("- **High-frequency / noisy terms flagged:** %d (review `when:`/`not:` guards if false positives occur)", len(rep.NoisyTerms)))
			for _, nt := range rep.NoisyTerms[:min(10, len(rep.NoisyTerms))] {
				guardLabel := "unguarded"
				if nt.Guarded {
					guardLabel = "guarded"
				}
				lines = append(lines, fmt.Sprintf("  - `%s` — %d hits (%.1f%% of hook calls, %s, %s)", mdCell(nt.Term), nt.Hits, nt.SharePct, guardLabel, nt.Reason))
			}
		}
		if rep.StaleTermsCount > 0 {
			samplePart := ""
			if len(rep.StaleTermsSample) > 0 {
				shown := make([]string, 0, min(10, len(rep.StaleTermsSample)))
				for _, t := range rep.StaleTermsSample[:min(10, len(rep.StaleTermsSample))] {
					shown = append(shown, "`"+mdCell(t)+"`")
				}
				samplePart = " (sample: " + strings.Join(shown, ", ") + ")"
			}
			lines = append(lines, fmt.Sprintf("- **Stale lexicon entries (0 hits in last %d days):** %d%s", obs.WindowDays, rep.StaleTermsCount, samplePart))
		}
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
}

// ---- Doctor diagnostics ----

// SourceMatchStatus reports matched files for a single configured history_sources pattern.
type SourceMatchStatus struct {
	Pattern string `json:"pattern"`
	Matches int    `json:"matches"`
}

// BrokenRefRecord describes a lexicon --ref path that failed local on-disk verification.
type BrokenRefRecord struct {
	Term   string `json:"term"`
	Ref    string `json:"ref"`
	Reason string `json:"reason"`
}

// RefCheckReport summarizes offline on-disk verification of lexicon --ref entries.
type RefCheckReport struct {
	Checked       int               `json:"checked"`
	LocalValid    int               `json:"local_valid"`
	RemoteSkipped int               `json:"remote_skipped"`
	BrokenCount   int               `json:"broken_count"`
	Broken        []BrokenRefRecord `json:"broken"`
}

// GuardIssueRecord describes a single when/not_when guard or short-alias footgun in a lexicon entry.
type GuardIssueRecord struct {
	Term      string `json:"term"`
	Alias     string `json:"alias"`
	GuardWord string `json:"guard_word,omitempty"`
	Kind      string `json:"kind"`
	Message   string `json:"message"`
}

// GuardCheckReport summarizes offline linting of lexicon when/not_when guards and short aliases.
type GuardCheckReport struct {
	EntriesChecked int                `json:"entries_checked"`
	IssuesCount    int                `json:"issues_count"`
	Issues         []GuardIssueRecord `json:"issues"`
}

// DoctorOptions configures RunDoctorWithOptions.
type DoctorOptions struct {
	Base        string
	CheckRefs   bool
	CheckGuards bool
	LexiconPath string
}

// DoctorReport summarizes local setup health strictly read-only.
type DoctorReport struct {
	GoVersion         string   `json:"go_version"`
	DataDir           string   `json:"data_dir"`
	DataDirExists     bool     `json:"data_dir_exists"`
	ConfigExists      bool     `json:"config_exists"`
	ConfigValid       bool     `json:"config_valid"`
	AllowInlineMemory bool     `json:"allow_inline_memory"`
	Languages         []string `json:"languages"`
	ZstdAvailable     bool     `json:"zstd_available"`
	Lexicon           struct {
		Exists  bool `json:"exists"`
		Valid   bool `json:"valid"`
		Terms   int  `json:"terms"`
		Aliases int  `json:"aliases"`
	} `json:"lexicon"`
	HistorySources struct {
		Configured        int                 `json:"configured"`
		TotalMatchedFiles int                 `json:"total_matched_files"`
		Items             []SourceMatchStatus `json:"items"`
	} `json:"history_sources"`
	RefCheck   *RefCheckReport   `json:"ref_check,omitempty"`
	GuardCheck *GuardCheckReport `json:"guard_check,omitempty"`
	Warnings   []string          `json:"warnings"`
}

func pathExists(p string) bool { _, err := os.Stat(p); return err == nil }

func checkLexiconRefs(entries []lexicon.TermEntry) *RefCheckReport {
	rc := &RefCheckReport{Broken: []BrokenRefRecord{}}
	for _, e := range entries {
		ref := strings.TrimSpace(e.Ref)
		if ref == "" {
			continue
		}
		rc.Checked++
		if lexicon.IsRemoteRef(ref) {
			rc.RemoteSkipped++
			continue
		}
		expanded := strings.TrimSpace(config.ExpandHome(ref))
		if expanded == "" {
			rc.Broken = append(rc.Broken, BrokenRefRecord{Term: e.Term, Ref: ref, Reason: "not_found"})
			continue
		}
		linfo, lerr := os.Lstat(expanded)
		_, serr := os.Stat(expanded)
		if serr == nil {
			rc.LocalValid++
			continue
		}
		reason := "stat_error"
		if lerr == nil && linfo.Mode()&os.ModeSymlink != 0 {
			reason = "dangling_symlink"
		} else if errors.Is(serr, os.ErrNotExist) {
			reason = "not_found"
		}
		rc.Broken = append(rc.Broken, BrokenRefRecord{Term: e.Term, Ref: ref, Reason: reason})
	}
	slices.SortFunc(rc.Broken, func(a, b BrokenRefRecord) int {
		return cmp.Or(cmp.Compare(a.Term, b.Term), cmp.Compare(a.Ref, b.Ref))
	})
	rc.BrokenCount = len(rc.Broken)
	return rc
}

func guardWordStems(word string, langs []string) map[string]bool {
	out := map[string]bool{word: true}
	for _, st := range linguistics.StemVariants(word, langs) {
		if utf8.RuneCountInString(st) >= 3 {
			out[st] = true
		}
	}
	return out
}

func sameScriptWord(a, b string) bool {
	aLat, aCyr := linguistics.HasLatin(a), linguistics.HasCyrillic(a)
	bLat, bCyr := linguistics.HasLatin(b), linguistics.HasCyrillic(b)
	return (aLat && bLat && !aCyr && !bCyr) || (aCyr && bCyr && !aLat && !bLat)
}

func sharesGuardStem(tok, kwNorm string, tokStems, kwStems map[string]bool) bool {
	if tok == kwNorm {
		return true
	}
	sameScr := sameScriptWord(tok, kwNorm)
	for s := range tokStems {
		if kwStems[s] && utf8.RuneCountInString(s) >= 3 && (sameScr || s == tok || s == kwNorm) {
			return true
		}
	}
	tokLat, tokCyr := linguistics.HasLatin(tok), linguistics.HasCyrillic(tok)
	kwLat, kwCyr := linguistics.HasLatin(kwNorm), linguistics.HasCyrillic(kwNorm)
	if linguistics.IsCrossScript(tokLat, tokCyr, kwLat, kwCyr) &&
		utf8.RuneCountInString(tok) >= 4 && utf8.RuneCountInString(kwNorm) >= 4 {
		tokSkels := make(map[string]bool, len(tokStems))
		for tf := range tokStems {
			if utf8.RuneCountInString(tf) >= 4 {
				if sk := linguistics.PhoneticSkeleton(tf); len(sk) >= 4 {
					tokSkels[sk] = true
				}
			}
		}
		for kf := range kwStems {
			if utf8.RuneCountInString(kf) >= 4 {
				if sk := linguistics.PhoneticSkeleton(kf); len(sk) >= 4 && tokSkels[sk] {
					return true
				}
			}
		}
	}
	return false
}

func aliasHasShorterBaseWithout(e lexicon.TermEntry, aliasToks []string, kwNorm string) bool {
	if len(aliasToks) <= 1 {
		return false
	}
	aliasSet := make(map[string]bool, len(aliasToks))
	for _, t := range aliasToks {
		aliasSet[t] = true
	}
	candidates := make([]string, 0, len(e.Aliases)+1)
	if t := strings.TrimSpace(linguistics.NormalizeText(e.Term)); t != "" {
		candidates = append(candidates, t)
	}
	for _, a := range e.Aliases {
		if an := strings.TrimSpace(linguistics.NormalizeText(a)); an != "" {
			candidates = append(candidates, an)
		}
	}
	for _, cand := range candidates {
		cToks := linguistics.Tokenize(cand)
		if len(cToks) == 0 || len(cToks) >= len(aliasToks) {
			continue
		}
		if slices.Contains(cToks, kwNorm) {
			continue
		}
		allIn := true
		for _, ct := range cToks {
			if !aliasSet[ct] {
				allIn = false
				break
			}
		}
		if allIn {
			return true
		}
	}
	return false
}

func checkLexiconGuards(entries []lexicon.TermEntry, langs []string) *GuardCheckReport {
	langs = effectiveLangs(langs, nil)
	gc := &GuardCheckReport{
		EntriesChecked: len(entries),
		Issues:         []GuardIssueRecord{},
	}
	type issueKey struct{ term, alias, guard, kind string }
	seen := make(map[issueKey]bool)
	addIssue := func(term, alias, guard, kind, msg string) {
		k := issueKey{term, alias, guard, kind}
		if seen[k] {
			return
		}
		seen[k] = true
		gc.Issues = append(gc.Issues, GuardIssueRecord{
			Term:      term,
			Alias:     alias,
			GuardWord: guard,
			Kind:      kind,
			Message:   msg,
		})
	}
	for _, e := range entries {
		// 1. self_word_in_when: alias (single-word, full phrase, or exact token of a short non-compound alias)
		// appears verbatim in its own When list — making when: a silent no-op for that alias.
		// Compound "shorter_alias + guard_word" forms (e.g. "docker container" when "docker" is also an alias/term
		// and "container" is in When) are intentional pre-disambiguated aliases and are skipped.
		if len(e.When) > 0 {
			for _, alias := range e.Aliases {
				aNorm := strings.TrimSpace(linguistics.NormalizeText(alias))
				if aNorm == "" {
					continue
				}
				aToks := linguistics.Tokenize(aNorm)
				for _, kw := range e.When {
					kwNorm := strings.TrimSpace(linguistics.NormalizeText(kw))
					if kwNorm == "" {
						continue
					}
					if aNorm == kwNorm || (len(aToks) == 1 && aToks[0] == kwNorm) {
						addIssue(e.Term, alias, kw, "self_word_in_when",
							fmt.Sprintf("alias %q matches its own when:%q guard verbatim (silent no-op)", alias, kw))
						continue
					}
					if !strings.Contains(kwNorm, " ") && len(aToks) > 1 && len(aToks) <= 4 &&
						slices.Contains(aToks, kwNorm) && !aliasHasShorterBaseWithout(e, aToks, kwNorm) {
						addIssue(e.Term, alias, kw, "self_word_in_when",
							fmt.Sprintf("alias %q contains its own when:%q guard (silent no-op)", alias, kw))
					}
				}
			}
		}
		// 2. same_stem_in_not_when: alias shares a normalized stem with its own NotWhen word (self-blocks).
		if len(e.NotWhen) > 0 {
			for _, alias := range e.Aliases {
				aNorm := strings.TrimSpace(linguistics.NormalizeText(alias))
				if aNorm == "" {
					continue
				}
				aToks := linguistics.Tokenize(aNorm)
				for _, kw := range e.NotWhen {
					kwNorm := strings.TrimSpace(linguistics.NormalizeText(kw))
					if kwNorm == "" {
						continue
					}
					if strings.Contains(kwNorm, " ") {
						if aNorm == kwNorm || containsPhraseBoundary(aNorm, kwNorm) {
							addIssue(e.Term, alias, kw, "same_stem_in_not_when",
								fmt.Sprintf("alias %q contains its own not_when:%q phrase and will self-block", alias, kw))
						}
						continue
					}
					kwStems := guardWordStems(kwNorm, langs)
					for _, tok := range aToks {
						if sharesGuardStem(tok, kwNorm, guardWordStems(tok, langs), kwStems) {
							addIssue(e.Term, alias, kw, "same_stem_in_not_when",
								fmt.Sprintf("alias %q shares stem with not_when:%q and will self-block", alias, kw))
							break
						}
					}
				}
			}
		}
		// 3. unguarded_short_alias: <=3-rune alias with both When and NotWhen empty.
		// Explicit all-uppercase acronyms (VPS, DNS, MX, ИП), alphanumeric codes (2fa, PO1), and non-letter symbols are exempt.
		if len(e.When) == 0 && len(e.NotWhen) == 0 {
			for _, alias := range e.Aliases {
				trimmed := strings.TrimSpace(alias)
				aNorm := strings.TrimSpace(linguistics.NormalizeText(trimmed))
				if aNorm == "" || strings.Contains(aNorm, " ") {
					continue
				}
				if utf8.RuneCountInString(aNorm) <= 3 && !isExplicitShortAcronymOrSymbol(trimmed) {
					addIssue(e.Term, alias, "", "unguarded_short_alias",
						fmt.Sprintf("short alias %q (<=3 runes) has neither when: nor not_when: guard", alias))
				}
			}
		}
	}
	slices.SortFunc(gc.Issues, func(a, b GuardIssueRecord) int {
		return cmp.Or(
			cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(a.Term, b.Term),
			cmp.Compare(a.Alias, b.Alias),
			cmp.Compare(a.GuardWord, b.GuardWord),
		)
	})
	gc.IssuesCount = len(gc.Issues)
	return gc
}

// isExplicitShortAcronymOrSymbol reports whether a <=3-rune alias is written as an explicit
// all-uppercase acronym ("VPS", "DNS", "MX", "ИП"), an alphanumeric code ("2fa", "b2c"), or a non-letter symbol ("※").
func isExplicitShortAcronymOrSymbol(raw string) bool {
	letters, uppers, digits := 0, 0, 0
	for _, r := range raw {
		if unicode.IsLetter(r) {
			letters++
			if unicode.IsUpper(r) {
				uppers++
			}
		} else if unicode.IsDigit(r) {
			digits++
		}
	}
	if letters == 0 {
		return true
	}
	if digits > 0 {
		return true
	}
	return letters >= 2 && uppers == letters
}

// RunDoctor inspects ~/.englessias read-only without touching external configs.
func RunDoctor(base string) DoctorReport {
	return RunDoctorWithOptions(DoctorOptions{Base: base})
}

// RunDoctorWithOptions inspects ~/.englessias read-only with optional offline --ref and guard lint verification.
func RunDoctorWithOptions(opts DoctorOptions) DoctorReport {
	root := config.ResolveBase(opts.Base)
	rep := DoctorReport{
		GoVersion: runtime.Version(), DataDir: root, DataDirExists: pathExists(root),
		ConfigExists: pathExists(filepath.Join(root, "config.json")), ZstdAvailable: ZstdAvailable(), Warnings: []string{},
	}
	rep.HistorySources.Items = []SourceMatchStatus{}
	cfg, err := config.Load(root, true)
	if err != nil {
		rep.Warnings = append(rep.Warnings, err.Error())
		cfg, _ = config.Load(root, false)
	} else {
		rep.ConfigValid = true
	}
	rep.AllowInlineMemory, rep.Languages, rep.Lexicon.Exists = cfg.AllowInlineMemory, cfg.Languages, pathExists(lexicon.Path(root))
	var loadedEntries []lexicon.TermEntry
	if entries, err := lexicon.Load(root, true); err != nil {
		rep.Warnings = append(rep.Warnings, err.Error())
	} else {
		loadedEntries = entries
		rep.Lexicon.Valid, rep.Lexicon.Terms = true, len(entries)
		for _, e := range entries {
			rep.Lexicon.Aliases += len(e.Aliases)
		}
		if len(entries) == 0 {
			rep.Warnings = append(rep.Warnings, "Lexicon is empty. Run `englessias init --with-demo` or `englessias remember ...`.")
		}
	}
	if opts.CheckRefs || opts.CheckGuards {
		targetEntries := loadedEntries
		if lp := strings.TrimSpace(opts.LexiconPath); lp != "" {
			if parsed, err := lexicon.ParseFile(config.ExpandHome(lp)); err != nil {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("failed reading lexicon %s: %v", lp, err))
				targetEntries = nil
			} else {
				targetEntries = parsed
			}
		}
		if opts.CheckRefs {
			rep.RefCheck = checkLexiconRefs(targetEntries)
			if rep.RefCheck.BrokenCount > 0 {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%d broken local --ref path(s) in lexicon", rep.RefCheck.BrokenCount))
			}
		}
		if opts.CheckGuards {
			rep.GuardCheck = checkLexiconGuards(targetEntries, effectiveLangs(nil, cfg.Languages))
			if rep.GuardCheck.IssuesCount > 0 {
				rep.Warnings = append(rep.Warnings, fmt.Sprintf("%d guard lint issue(s) in lexicon", rep.GuardCheck.IssuesCount))
			}
		}
	}
	if cfg.HistorySourcesInvalid {
		rep.Warnings = append(rep.Warnings, "config.json: `history_sources` must be a JSON list of glob strings, not a scalar value.")
	} else {
		for _, src := range cfg.HistorySources {
			if pat := src.EffectivePattern(); pat != "" {
				n := len(GlobFiles(pat))
				rep.HistorySources.Items = append(rep.HistorySources.Items, SourceMatchStatus{pat, n})
				rep.HistorySources.TotalMatchedFiles += n
				if n == 0 {
					rep.Warnings = append(rep.Warnings, fmt.Sprintf("history_sources glob matched 0 files: %s", pat))
				}
			}
		}
		rep.HistorySources.Configured = len(rep.HistorySources.Items)
	}
	return rep
}
