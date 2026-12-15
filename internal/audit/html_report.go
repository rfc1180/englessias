package audit

import (
	"cmp"
	"fmt"
	"html"
	"math"
	"slices"
	"strings"
)

const (
	// Matches assets/logo.svg and assets/benchmark.svg brand mark.
	inlineLogoSVG = `<svg viewBox="0 0 512 512" width="24" height="24" aria-hidden="true"><defs><linearGradient id="elg" gradientUnits="userSpaceOnUse" x1="12" y1="50" x2="88" y2="50"><stop offset="0%" stop-color="#00C48C"/><stop offset="52%" stop-color="#2CE39B"/><stop offset="100%" stop-color="#9BE855"/></linearGradient></defs><rect x="24" y="24" width="464" height="464" rx="108" fill="#13161E" stroke="#282F3D" stroke-width="12"/><g transform="translate(52,58) scale(4.08)"><path d="M 15 53 C 28 53, 49.5 46.5, 52.5 32.5 C 55 21.5, 46.5 16, 37.5 19 C 26 22.8, 22 38.5, 24.8 53 C 27.6 67.5, 39 74, 50.5 69.5 C 58.2 66.5, 62.5 60, 70 60 L 83 60" fill="none" stroke="url(#elg)" stroke-width="8.4" stroke-linecap="round" stroke-linejoin="round"/><path d="M 73 50 L 84 60 L 73 70" fill="none" stroke="url(#elg)" stroke-width="8.4" stroke-linecap="round" stroke-linejoin="round"/></g></svg>`

	auditHTMLCSS = `*{box-sizing:border-box;margin:0;padding:0}
html,body{min-height:100%;width:100%;overflow-x:hidden;color-scheme:dark;background:#090B0F;font-family:-apple-system,BlinkMacSystemFont,"SF Pro Display","Helvetica Neue",Arial,sans-serif;-webkit-font-smoothing:antialiased;font-feature-settings:"tnum" 1;color:#EEF2F7;display:flex;align-items:center;justify-content:center;padding:28px}
.frame{position:relative;flex:0 1 1160px;width:min(100%,1160px);border-radius:22px;overflow:hidden;padding:48px 64px 40px;border:1px solid #222834;background:radial-gradient(60% 58% at 50% 0%,rgba(184,199,224,.09) 0%,rgba(143,162,194,.02) 55%,transparent 100%),radial-gradient(42% 52% at 84% 88%,rgba(0,217,155,.11) 0%,rgba(0,196,140,.025) 55%,transparent 100%),radial-gradient(78% 85% at 52% 45%,#161B23 0%,#0E1117 56%,#090B0F 100%);box-shadow:0 28px 80px rgba(0,0,0,.55)}
.head{display:flex;align-items:center;justify-content:space-between;gap:16px;padding-bottom:28px;border-bottom:1px solid #202632}
.brand{display:flex;align-items:center;gap:12px;font-size:17px;font-weight:500;letter-spacing:-.015em;color:#F6F8FC}
.pill{font-size:11px;font-weight:500;letter-spacing:.08em;text-transform:uppercase;color:#55E6A5;background:rgba(46,235,160,.08);border:1px solid rgba(46,235,160,.22);border-radius:999px;padding:3px 10px}
.meta{font-size:13.5px;color:#6B7587;text-align:right}.empty{font-size:14px;color:#6B7587;line-height:1.5}
.kpis{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));padding:42px 0 44px;border-bottom:1px solid #202632}
.kpi{padding-right:24px}.kpi+.kpi{padding-left:28px;border-left:1px solid #1C222D}
.val{font-size:48px;font-weight:400;letter-spacing:-.035em;line-height:1.06;color:#F6F8FC;font-variant-numeric:tabular-nums;margin-bottom:11px;white-space:nowrap}
.val.pair{font-size:clamp(30px,3vw,39px);letter-spacing:-.03em}
.val .u{font-size:60%;font-weight:300;color:#828C9E;margin-left:3px}
.val .arr{font-size:62%;font-weight:300;color:#55E6A5;margin:0 4px}
.val .arr.flat{color:#828C9E}
.lbl{font-size:14.5px;color:#828C9E;display:flex;align-items:center;gap:8px;flex-wrap:wrap}
.delta{font-size:12px;font-weight:500;padding:2px 7px;border-radius:999px;font-variant-numeric:tabular-nums}
.delta.good{color:#55E6A5;background:rgba(46,235,160,.10)}
.delta.neutral{color:#9AA5B8;background:rgba(154,165,184,.10)}
.delta.warn{color:#F3B76B;background:rgba(243,183,107,.10)}
.lower{display:grid;grid-template-columns:1.35fr 1fr;padding:38px 0 34px;align-items:start}
.left{padding-right:52px}.right{padding-left:48px;border-left:1px solid #202632}
.sec-lbl{font-size:11.5px;font-weight:500;letter-spacing:.08em;text-transform:uppercase;color:#667082;margin-bottom:18px}
.tracks,.stats{display:flex;flex-direction:column;gap:20px}.stats{gap:17px}
.trow{display:grid;grid-template-columns:156px 1fr 64px;align-items:center;gap:16px}
.tname{font-size:14px;color:#9DA7B8}.tbar{position:relative;display:flex;align-items:center;height:12px}
.tbar::before{content:"";position:absolute;left:0;right:0;top:50%;height:2px;transform:translateY(-50%);border-radius:2px;background:rgba(255,255,255,.08)}
.tline{position:relative;z-index:1;height:2.6px;border-radius:2px;background:linear-gradient(90deg,#6E788A,#EEF2F7)}
.tline.lead{background:linear-gradient(90deg,#00C892,#2EEBA0 55%,#A2EF5A)}
.tdot{position:relative;z-index:1;width:7px;height:7px;border-radius:50%;margin-left:-1px;background:#EEF2F7}
.tdot.lead{background:#55E6A5;box-shadow:0 0 12px rgba(46,235,160,.55)}
.tval{text-align:right;font-size:14px;color:#C9D2E1;font-variant-numeric:tabular-nums;white-space:nowrap}
.srow{display:flex;justify-content:space-between;align-items:baseline;gap:14px;font-size:14px}
.sk{color:#7C8698}.sv{color:#EEF2F7;font-weight:500;font-variant-numeric:tabular-nums;text-align:right}.sv.em{color:#55E6A5}
.foot{display:flex;align-items:center;justify-content:space-between;gap:16px;padding-top:22px;border-top:1px solid rgba(255,255,255,.06);font-size:12.5px;color:#626C7E}
.foot-brand{display:flex;align-items:center;gap:8px}
.foot-dot{width:6px;height:6px;border-radius:50%;background:linear-gradient(135deg,#00C892,#A2EF5A);display:inline-block}
.foot-repo{color:#8E9AB0;font-weight:500;letter-spacing:-.005em}
@media(max-width:860px){.frame{padding:32px 24px}.kpis{grid-template-columns:repeat(2,1fr);gap:28px 0}.kpi+.kpi{border-left:none;padding-left:0}.val{font-size:40px}.lower{grid-template-columns:1fr;gap:34px}.left{padding-right:0}.right{padding-left:0;border-left:none;padding-top:26px;border-top:1px solid #202632}.foot{flex-direction:column;align-items:flex-start}}`
)

type htmlTrackItem struct {
	Label   string
	Value   int
	MaxVal  int // optional fixed scale (e.g. 100 for percentages); 0 = relative to max item
	Display string
	Accent  bool // explicit emerald highlight (if none set, first item gets accent)
}

func htmlValUnit(val, unit string) string {
	if unit == "" {
		return html.EscapeString(val)
	}
	return html.EscapeString(val) + `<span class="u">` + html.EscapeString(unit) + `</span>`
}

func htmlArrowPair(before, after, unit string, improved bool) string {
	arrCls := "arr"
	if !improved {
		arrCls = "arr flat"
	}
	out := html.EscapeString(before) + `<span class="` + arrCls + `">→</span>` + html.EscapeString(after)
	if unit != "" {
		out += `<span class="u">` + html.EscapeString(unit) + `</span>`
	}
	return out
}

func htmlDeltaPill(delta float64, text string, lowerIsBetter bool) string {
	cls := "neutral"
	if math.Abs(delta) >= 0.05 {
		if (lowerIsBetter && delta < 0) || (!lowerIsBetter && delta > 0) {
			cls = "good"
		} else {
			cls = "warn"
		}
	}
	return `<span class="delta ` + cls + `">` + html.EscapeString(text) + `</span>`
}

func fmtShortSec(sec float64) string {
	if sec > 0 && sec < 10 {
		return fmt.Sprintf("%.1f s", sec)
	}
	return fmt.Sprintf("%.0f s", sec)
}

func formatEditorialDuration(sec float64) (string, string) {
	if sec >= 3600 {
		return fmt.Sprintf("%.1f", sec/3600.0), "h"
	}
	if sec >= 60 {
		return fmt.Sprintf("%.1f", sec/60.0), "m"
	}
	return fmt.Sprintf("%.0f", sec), "s"
}

func formatEditorialCompact(n int) (string, string) {
	if n >= 1_000_000 {
		return fmt.Sprintf("%.1f", float64(n)/1_000_000.0), "M"
	}
	if n >= 1_000 {
		return fmt.Sprintf("%.0f", float64(n)/1_000.0), "k"
	}
	return fmt.Sprintf("%d", n), ""
}

func renderTracksHTML(tracks []htmlTrackItem, emptyMsg string) string {
	if len(tracks) == 0 {
		return `<div class="empty">` + html.EscapeString(emptyMsg) + `</div>`
	}
	maxTrack, hasExplicitAccent := 0, false
	for _, t := range tracks {
		maxTrack = max(maxTrack, t.Value)
		hasExplicitAccent = hasExplicitAccent || t.Accent
	}
	var b strings.Builder
	b.WriteString(`<div class="tracks">`)
	for i, tr := range tracks {
		scale := maxTrack
		if tr.MaxVal > 0 {
			scale = tr.MaxVal
		}
		pct, lead := 12.0, ""
		if scale > 0 {
			pct = min(96.0, max(6.0, float64(tr.Value)/float64(scale)*96.0))
		}
		if (hasExplicitAccent && tr.Accent) || (!hasExplicitAccent && i == 0) {
			lead = " lead"
		}
		disp := tr.Display
		if disp == "" {
			disp = FormatIntCommas(tr.Value)
		}
		fmt.Fprintf(&b, `<div class="trow"><div class="tname">%s</div><div class="tbar"><div class="tline%s" style="width:%.1f%%"></div><div class="tdot%s"></div></div><div class="tval">%s</div></div>`,
			html.EscapeString(tr.Label), lead, pct, lead, html.EscapeString(disp))
	}
	b.WriteString(`</div>`)
	return b.String()
}

func renderEditorialCard(title, badge, meta, kpisHTML, leftTitle, leftHTML, rightTitle, rightHTML string) string {
	return fmt.Sprintf(`<!doctype html><html lang="en"><head><meta charset="utf-8" /><meta name="viewport" content="width=device-width, initial-scale=1" /><title>%s</title><style>
%s
</style></head><body><main class="frame">
<header class="head"><div class="brand">%s<span>englessias</span><span class="pill">%s</span></div><div class="meta">%s</div></header>
<section class="kpis">%s</section>
<section class="lower"><div class="left"><div class="sec-lbl">%s</div>%s</div><div class="right"><div class="sec-lbl">%s</div><div class="stats">%s</div></div></section>
<footer class="foot"><div class="foot-brand"><span class="foot-dot"></span><span>Local vocabulary layer for AI agents · 100%% offline · 0 cloud calls</span></div><div class="foot-repo">github.com/rfc1180/englessias</div></footer>
</main></body></html>
`,
		html.EscapeString(title), auditHTMLCSS, inlineLogoSVG, html.EscapeString(badge), meta,
		kpisHTML, html.EscapeString(leftTitle), leftHTML, html.EscapeString(rightTitle), rightHTML,
	)
}

// FormatAuditHTML renders a calm, minimalist, 100% offline, single-screen editorial HTML summary
// with pure statistics only (no personal words, no raw prompts, no external URLs).
func FormatAuditHTML(rep AuditReport, redact bool) string {
	timeVal, timeUnit := formatEditorialDuration(rep.FrictionWallTimeSec)
	tokVal, tokUnit := formatEditorialCompact(rep.FrictionTokens)
	tracks := buildMinimalTracks(rep)

	metaParts := []string{fmt.Sprintf("%s chats", FormatIntCommas(rep.SessionsScanned))}
	if rep.UserMessages > 0 {
		metaParts = append(metaParts, fmt.Sprintf("%s turns", FormatIntCommas(rep.UserMessages)))
	}
	if d := strings.TrimSpace(rep.GeneratedAt); d != "" {
		metaParts = append(metaParts, html.EscapeString(d[:min(len(d), 10)]))
	}
	if redact {
		metaParts = append(metaParts, "redacted")
	}

	kpisHTML := fmt.Sprintf(
		`<div class="kpi"><div class="val">%s</div><div class="lbl">chats affected</div></div>`+
			`<div class="kpi"><div class="val">%s</div><div class="lbl">lost waiting</div></div>`+
			`<div class="kpi"><div class="val">%s</div><div class="lbl">extra searches</div></div>`+
			`<div class="kpi"><div class="val">%s</div><div class="lbl">friction tokens</div></div>`,
		htmlValUnit(fmt.Sprintf("%.0f", rep.ChatsWithTermFrictionPct), "%"),
		htmlValUnit(timeVal, timeUnit),
		html.EscapeString(FormatIntCommas(rep.TargetedSearchCalls)),
		htmlValUnit(tokVal, tokUnit),
	)
	hookCls := "sv"
	if rep.HookAssistedSessions > 0 {
		hookCls = "sv em"
	}
	rightHTML := fmt.Sprintf(
		`<div class="srow"><span class="sk">Affected chats</span><span class="sv">%s / %s</span></div>`+
			`<div class="srow"><span class="sk">Median wait</span><span class="sv">%s</span></div>`+
			`<div class="srow"><span class="sk">p90 wait</span><span class="sv">%s</span></div>`+
			`<div class="srow"><span class="sk">Hook-assisted</span><span class="%s">%s</span></div>`,
		html.EscapeString(FormatIntCommas(rep.ChatsWithTermFriction)),
		html.EscapeString(FormatIntCommas(rep.SessionsScanned)),
		html.EscapeString(fmtShortSec(rep.FrictionSecMedian)),
		html.EscapeString(fmtShortSec(rep.FrictionSecP90)),
		hookCls,
		html.EscapeString(FormatIntCommas(rep.HookAssistedSessions)),
	)
	if len(rep.TopRecurringAcronyms) > 0 {
		rightHTML += fmt.Sprintf(`<div class="srow"><span class="sk">Recurring acronyms</span><span class="sv">%s</span></div>`,
			html.EscapeString(FormatIntCommas(len(rep.TopRecurringAcronyms))))
	}
	if len(rep.TopRecurringPhrases) > 0 {
		rightHTML += fmt.Sprintf(`<div class="srow"><span class="sk">Recurring phrases</span><span class="sv">%s</span></div>`,
			html.EscapeString(FormatIntCommas(len(rep.TopRecurringPhrases))))
	}
	if len(rep.TopShortUtterances) > 0 {
		rightHTML += fmt.Sprintf(`<div class="srow"><span class="sk">Short utterances</span><span class="sv">%s</span></div>`,
			html.EscapeString(FormatIntCommas(len(rep.TopShortUtterances))))
	}
	if len(rep.ControlLanguageCues) > 0 {
		rightHTML += fmt.Sprintf(`<div class="srow"><span class="sk">Control language cues</span><span class="sv">%s</span></div>`,
			html.EscapeString(FormatIntCommas(len(rep.ControlLanguageCues))))
	}
	if len(rep.DetectedCorrections) > 0 {
		rightHTML += fmt.Sprintf(`<div class="srow"><span class="sk">Detected corrections</span><span class="sv">%s</span></div>`,
			html.EscapeString(FormatIntCommas(len(rep.DetectedCorrections))))
	}
	if len(rep.RecurringSearchTargets) > 0 {
		rightHTML += fmt.Sprintf(`<div class="srow"><span class="sk">Recurring search targets</span><span class="sv">%s</span></div>`,
			html.EscapeString(FormatIntCommas(len(rep.RecurringSearchTargets))))
	}
	if rep.CoverageStats != nil {
		cs := rep.CoverageStats
		rightHTML += fmt.Sprintf(`<div class="srow"><span class="sk">Lexicon terms covered</span><span class="sv">%s / %s</span></div>`,
			html.EscapeString(FormatIntCommas(cs.TermsCovered)),
			html.EscapeString(FormatIntCommas(cs.TermsCovered+cs.TermsUncovered)))
	}

	return renderEditorialCard(
		"englessias · Audit",
		"Audit",
		strings.Join(metaParts, " · "),
		kpisHTML,
		"Where agents stumbled",
		renderTracksHTML(tracks, "No term-lookup friction detected in this sample."),
		"Session breakdown",
		rightHTML,
	)
}

// FormatImpactHTML renders a calm, share-ready, 100% offline editorial HTML impact card
// with apples-to-apples per-chat Before/After metrics and strictly zero personal words.
func FormatImpactHTML(rep ImpactReport) string {
	obs, ba := rep.Observed, rep.BeforeAfter

	metaParts := []string{fmt.Sprintf("last %d days", cmp.Or(obs.WindowDays, rep.WindowDays, 7))}
	if ba.Status == "ready" {
		metaParts = append(metaParts, fmt.Sprintf("%s → %s chats", FormatIntCommas(ba.BaselineSessions), FormatIntCommas(ba.PostSessions)))
	} else if obs.UserPromptChecks > 0 {
		metaParts = append(metaParts, fmt.Sprintf("%s checks", FormatIntCommas(obs.UserPromptChecks)))
	}
	if d := strings.TrimSpace(ba.BaselineDate); d != "" {
		metaParts = append(metaParts, "baseline "+html.EscapeString(d[:min(len(d), 10)]))
	}

	var kpisHTML string
	if ba.Status == "ready" {
		bTokVal, bTokUnit := formatEditorialCompact(ba.BaselineTokensPerChat)
		pTokVal, pTokUnit := formatEditorialCompact(ba.PostTokensPerChat)
		tokDisplay := htmlArrowPair(bTokVal+bTokUnit, pTokVal+pTokUnit, "", ba.DeltaTokensPerChat < 0)
		if bTokUnit == pTokUnit && bTokUnit != "" {
			tokDisplay = htmlArrowPair(bTokVal, pTokVal, bTokUnit, ba.DeltaTokensPerChat < 0)
		}
		tokDeltaStr := fmt.Sprintf("%+d", ba.DeltaTokensPerChat)
		if math.Abs(float64(ba.DeltaTokensPerChat)) >= 1000 {
			tokDeltaStr = fmt.Sprintf("%+.1fk", float64(ba.DeltaTokensPerChat)/1000.0)
		}

		kpisHTML = fmt.Sprintf(
			`<div class="kpi"><div class="val pair">%s</div><div class="lbl">chats affected %s</div></div>`+
				`<div class="kpi"><div class="val pair">%s</div><div class="lbl">median wait / chat %s</div></div>`+
				`<div class="kpi"><div class="val pair">%s</div><div class="lbl">tokens / chat %s</div></div>`+
				`<div class="kpi"><div class="val pair">%s</div><div class="lbl">hook latency</div></div>`,
			htmlArrowPair(fmt.Sprintf("%.0f", ba.BaselineFrictionPct), fmt.Sprintf("%.0f", ba.PostFrictionPct), "%", ba.DeltaFrictionPct < 0),
			htmlDeltaPill(ba.DeltaFrictionPct, fmt.Sprintf("%+.0f pp", ba.DeltaFrictionPct), true),
			htmlArrowPair(fmt.Sprintf("%.0f", ba.BaselineFrictionSecMedian), fmt.Sprintf("%.0f", ba.PostFrictionSecMedian), "s", ba.DeltaFrictionSecMedian < 0),
			htmlDeltaPill(ba.DeltaFrictionSecMedian, fmt.Sprintf("%+.0fs", ba.DeltaFrictionSecMedian), true),
			tokDisplay,
			htmlDeltaPill(float64(ba.DeltaTokensPerChat), tokDeltaStr, true),
			htmlValUnit(fmt.Sprintf("%.1f", obs.LatencyMS.P50All), "ms"),
		)
	} else {
		kpisHTML = fmt.Sprintf(
			`<div class="kpi"><div class="val">%s</div><div class="lbl">prompt checks</div></div>`+
				`<div class="kpi"><div class="val">%s</div><div class="lbl">hints fired</div></div>`+
				`<div class="kpi"><div class="val">%s</div><div class="lbl">median latency</div></div>`+
				`<div class="kpi"><div class="val">%s</div><div class="lbl">avg hint size</div></div>`,
			html.EscapeString(FormatIntCommas(obs.UserPromptChecks)),
			htmlValUnit(fmt.Sprintf("%.0f", obs.FireRatePct), "%"),
			htmlValUnit(fmt.Sprintf("%.1f", obs.LatencyMS.P50All), "ms"),
			htmlValUnit(fmt.Sprintf("~%.0f", obs.AvgTokensPerHint), "tok"),
		)
	}

	leftTitle := "How englessias matched"
	tracks := buildImpactTracks(obs, ba)
	emptyLeft := "No local hook matches recorded in this window yet."
	if ba.Status != "ready" && ba.Message != "" && len(tracks) == 0 {
		emptyLeft = ba.Message
	}
	if len(obs.MatchTypes) == 0 && ba.Status == "ready" {
		leftTitle = "Per-chat signal snapshot"
	}

	var rightRows []string
	if ba.Status == "ready" {
		rightRows = append(rightRows,
			fmt.Sprintf(`<div class="srow"><span class="sk">Sample size</span><span class="sv">%s → %s chats</span></div>`,
				html.EscapeString(FormatIntCommas(ba.BaselineSessions)), html.EscapeString(FormatIntCommas(ba.PostSessions))),
			fmt.Sprintf(`<div class="srow"><span class="sk">Targeted search</span><span class="sv">%s</span></div>`,
				html.EscapeString(fmt.Sprintf("%.0f%% → %.0f%% (%+.0f pp)", ba.BaselineTargetedPct, ba.PostTargetedPct, ba.DeltaTargetedPct))),
			fmt.Sprintf(`<div class="srow"><span class="sk">Avg wait / chat</span><span class="sv">%s</span></div>`,
				html.EscapeString(fmt.Sprintf("%.1fs → %.1fs (%+.1fs)", ba.BaselineFrictionSecPerChat, ba.PostFrictionSecPerChat, ba.DeltaFrictionSecPerChat))),
		)
	} else {
		statusText := cmp.Or(ba.Status, "no_baseline")
		if ba.BaselineSessions > 0 {
			statusText = fmt.Sprintf("%d baseline · %d/%d post", ba.BaselineSessions, ba.PostSessions, cmp.Or(ba.MinSessionsRequired, minPostSessions))
		}
		rightRows = append(rightRows, fmt.Sprintf(`<div class="srow"><span class="sk">Before / After</span><span class="sv">%s</span></div>`, html.EscapeString(statusText)))
	}
	hintsCls := "sv"
	if obs.HintsFired > 0 {
		hintsCls = "sv em"
	}
	rightRows = append(rightRows,
		fmt.Sprintf(`<div class="srow"><span class="sk">Hints fired</span><span class="%s">%s (%.0f%%)</span></div>`,
			hintsCls, html.EscapeString(FormatIntCommas(obs.HintsFired)), obs.FireRatePct),
		fmt.Sprintf(`<div class="srow"><span class="sk">Deformed rescues</span><span class="sv">%s</span></div>`,
			html.EscapeString(FormatIntCommas(obs.DeformedTermRescues))),
		fmt.Sprintf(`<div class="srow"><span class="sk">Hook token tax</span><span class="sv">%s tok</span></div>`,
			html.EscapeString(FormatIntCommas(obs.HookTaxTokens))),
	)
	if len(rep.NoisyTerms) > 0 {
		rightRows = append(rightRows, fmt.Sprintf(`<div class="srow"><span class="sk">Noisy terms flagged</span><span class="sv">%s</span></div>`,
			html.EscapeString(FormatIntCommas(len(rep.NoisyTerms)))))
	}
	if rep.StaleTermsCount > 0 {
		rightRows = append(rightRows, fmt.Sprintf(`<div class="srow"><span class="sk">Stale terms (0 hits)</span><span class="sv">%s</span></div>`,
			html.EscapeString(FormatIntCommas(rep.StaleTermsCount))))
	}

	return renderEditorialCard(
		"englessias · Impact",
		"Impact",
		strings.Join(metaParts, " · "),
		kpisHTML,
		leftTitle,
		renderTracksHTML(tracks, emptyLeft),
		"Verified telemetry",
		strings.Join(rightRows, ""),
	)
}

func buildImpactTracks(obs ObservedMetrics, ba BeforeAfterReport) []htmlTrackItem {
	labels := map[string]string{
		"exact":           "exact alias",
		"stem":            "inflection / stem",
		"translit":        "cross-script",
		"typo":            "typo / ASR",
		"dictation_glue":  "dictation glue",
		"dictation_split": "dictation split",
		"layout":          "keyboard layout",
		"correction":      "inline correction",
	}
	var items []htmlTrackItem
	for k, v := range obs.MatchTypes {
		if v <= 0 {
			continue
		}
		lbl := cmp.Or(labels[k], k)
		items = append(items, htmlTrackItem{Label: lbl, Value: v})
	}
	if len(items) == 0 && ba.Status == "ready" {
		if ba.BaselineFrictionPct > 0 || ba.PostFrictionPct > 0 {
			items = append(items,
				htmlTrackItem{Label: "before · affected", Value: int(math.Round(ba.BaselineFrictionPct)), MaxVal: 100, Display: fmt.Sprintf("%.0f%%", ba.BaselineFrictionPct)},
				htmlTrackItem{Label: "after · affected", Value: int(math.Round(ba.PostFrictionPct)), MaxVal: 100, Display: fmt.Sprintf("%.0f%%", ba.PostFrictionPct), Accent: true},
			)
		}
		if ba.BaselineTargetedPct > 0 || ba.PostTargetedPct > 0 {
			items = append(items,
				htmlTrackItem{Label: "before · search", Value: int(math.Round(ba.BaselineTargetedPct)), MaxVal: 100, Display: fmt.Sprintf("%.0f%%", ba.BaselineTargetedPct)},
				htmlTrackItem{Label: "after · search", Value: int(math.Round(ba.PostTargetedPct)), MaxVal: 100, Display: fmt.Sprintf("%.0f%%", ba.PostTargetedPct), Accent: true},
			)
		}
		return items[:min(len(items), 4)]
	}
	slices.SortFunc(items, func(a, b htmlTrackItem) int {
		return cmp.Or(cmp.Compare(b.Value, a.Value), cmp.Compare(a.Label, b.Label))
	})
	return items[:min(len(items), 4)]
}

func buildMinimalTracks(rep AuditReport) []htmlTrackItem {
	var items []htmlTrackItem
	for _, tl := range [][2]string{
		{"grep_search", "grep / text"}, {"memory_history", "memory / history"},
		{"find_ls", "find / files"}, {"other_search", "other lookups"},
	} {
		if v := rep.ToolBreakdown[tl[0]]; v > 0 {
			items = append(items, htmlTrackItem{Label: tl[1], Value: v})
		}
	}
	if len(items) == 0 {
		for _, s := range []htmlTrackItem{
			{Label: "targeted search", Value: rep.TargetedSearchSessions},
			{Label: "memory lookups", Value: rep.MemoryLookupSessions},
			{Label: "cross-script", Value: rep.CrossScriptSearchSessions},
			{Label: "clarifications", Value: rep.ClarificationSessions},
			{Label: "agent confusion", Value: rep.AgentConfusionSessions},
		} {
			if s.Value > 0 {
				items = append(items, s)
			}
		}
	}
	slices.SortFunc(items, func(a, b htmlTrackItem) int {
		return cmp.Or(cmp.Compare(b.Value, a.Value), cmp.Compare(a.Label, b.Label))
	})
	return items[:min(len(items), 4)]
}
