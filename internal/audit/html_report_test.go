package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunAuditDailyTrendAndToolBreakdown(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	day1 := now.Add(-48 * time.Hour)
	day2 := now.Add(-24 * time.Hour)

	f1 := filepath.Join(dir, "s1.jsonl")
	c1 := strings.Join([]string{
		`{"role":"user","timestamp":"` + day1.Format(time.RFC3339) + `","content":"подключи foxbot к локальному индексу"}`,
		`{"role":"assistant","timestamp":"` + day1.Add(12*time.Second).Format(time.RFC3339) + `","usage":{"input_tokens":500,"output_tokens":100},"content":[{"type":"tool_use","name":"grep","input":{"pattern":"foxbot"}}]}`,
	}, "\n") + "\n"
	if err := os.WriteFile(f1, []byte(c1), 0o600); err != nil {
		t.Fatal(err)
	}

	f2 := filepath.Join(dir, "s2.jsonl")
	c2 := strings.Join([]string{
		`{"role":"user","timestamp":"` + day2.Format(time.RFC3339) + `","content":"проверь локальный скрипт"}`,
		`{"role":"assistant","timestamp":"` + day2.Add(5*time.Second).Format(time.RFC3339) + `","content":[{"type":"text","text":"Готово."}]}`,
	}, "\n") + "\n"
	if err := os.WriteFile(f2, []byte(c2), 0o600); err != nil {
		t.Fatal(err)
	}

	rep := RunAudit(AuditOptions{
		Limit: 10,
		ChatFiles: []ChatFileRef{
			{App: "src", Path: f1},
			{App: "src", Path: f2},
		},
	})
	if len(rep.DailyTrend) != 2 {
		t.Fatalf("expected 2 daily trend points, got %d", len(rep.DailyTrend))
	}
	if rep.ToolBreakdown["grep_search"] < 1 {
		t.Fatalf("expected grep_search >= 1, got %+v", rep.ToolBreakdown)
	}
}

func TestFormatAuditHTMLMinimalPureStatsAndPrivacy(t *testing.T) {
	rep := AuditReport{
		GeneratedAt:              "2026-12-14T10:00:00Z",
		SessionsScanned:          40,
		ChatsWithTermFriction:    22,
		ChatsWithTermFrictionPct: 55.0,
		TargetedSearchCalls:      140,
		FrictionWallTimeSec:      7200.0,
		FrictionSecMedian:        28.0,
		FrictionSecP90:           95.0,
		FrictionTokens:           12_400_000,
		HookAssistedSessions:     6,
		ToolBreakdown: map[string]int{
			"grep_search":    80,
			"memory_history": 40,
			"find_ls":        20,
		},
		TopRecurringTerms: []RecurringTermRecord{
			{Term: "secret_project_word", Sessions: 5, PainSessions: 4, FrictionSec: 120},
		},
		ShortUtteranceSample: []RecurringPhraseRecord{
			{Phrase: "private_sample_directive", Sessions: 2},
		},
		ControlLanguageCues: []RecurringPhraseRecord{
			{Phrase: "private_control_cue_secret", Sessions: 4},
			{Phrase: "another_private_cue", Sessions: 3},
		},
		TopFrictionSessions: []FrictionSessionRecord{
			{
				Date:          "2026-12-14",
				Source:        "src",
				SessionID:     "raw-secret-session-uuid",
				FrictionSec:   45.0,
				HuntedTerms:   []string{"<script>alert(1)</script>"},
				PromptPreview: "private client prompt text",
			},
		},
	}

	for _, redact := range []bool{false, true} {
		out := FormatAuditHTML(rep, redact)
		// Pure stats only: NEVER leak personal words, raw prompts, session IDs, or external URLs!
		for _, forbidden := range []string{
			"secret_project_word",
			"private_sample_directive",
			"private_control_cue_secret",
			"another_private_cue",
			"raw-secret-session-uuid",
			"private client prompt text",
			"<script>alert(1)</script>",
			"http://",
			"https://",
			"Daily trend",
		} {
			if strings.Contains(out, forbidden) {
				t.Fatalf("HTML (redact=%v) must not contain %q", redact, forbidden)
			}
		}
		for _, want := range []string{"englessias", "55", "2.0", "140", "12.4", "grep / text", "28 s", "Control language cues"} {
			if !strings.Contains(out, want) {
				t.Fatalf("HTML (redact=%v) missing expected stat %q", redact, want)
			}
		}
	}

	// Empty report renders cleanly without crashing.
	emptyOut := FormatAuditHTML(AuditReport{}, true)
	if !strings.Contains(emptyOut, "No term-lookup friction detected") {
		t.Fatalf("expected clean empty state message")
	}
}

func TestFormatImpactHTMLAndMarkdownPrivacyAndPerChatMath(t *testing.T) {
	rep := ImpactReport{
		WindowDays: 14,
		Observed: ObservedMetrics{
			WindowDays:          14,
			UserPromptChecks:    420,
			HintsFired:          168,
			FireRatePct:         40.0,
			DeformedTermRescues: 94,
			HookTaxTokens:       5376,
			AvgTokensPerHint:    32,
			LatencyMS:           LatencySummary{P50All: 0.4, P95All: 1.1},
			MatchTypes:          map[string]int{"stem": 52, "translit": 41, "typo": 28, "exact": 47},
			TopHelpedTerms:      []TermHitCount{{Term: "secret_client_term", Count: 18}},
		},
		BeforeAfter: BeforeAfterReport{
			Status:                     "ready",
			BaselineDate:               "2026-12-01T10:00:00Z",
			BaselineSessions:           200,
			PostSessions:               45,
			BaselineFrictionPct:        52.0,
			PostFrictionPct:            18.0,
			DeltaFrictionPct:           -34.0,
			BaselineTargetedPct:        44.0,
			PostTargetedPct:            13.0,
			DeltaTargetedPct:           -31.0,
			BaselineFrictionSecMedian:  38.0,
			PostFrictionSecMedian:      9.0,
			DeltaFrictionSecMedian:     -29.0,
			BaselineFrictionSecPerChat: 24.5,
			PostFrictionSecPerChat:     5.2,
			DeltaFrictionSecPerChat:    -19.3,
			BaselineTokensPerChat:      18400,
			PostTokensPerChat:          4100,
			DeltaTokensPerChat:         -14300,
			NewCandidateTerms:          []RecurringTermRecord{{Term: "private_candidate_word", Sessions: 3, PainSessions: 2}},
		},
	}

	out := FormatImpactHTML(rep)
	for _, forbidden := range []string{"secret_client_term", "private_candidate_word", "http://", "https://"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("Impact HTML must not contain %q", forbidden)
		}
	}
	for _, want := range []string{"englessias", "Impact", "52", "18", "38", "9", "0.4", "200 → 45 chats", "github.com/rfc1180/englessias", "inflection / stem"} {
		if !strings.Contains(out, want) {
			t.Fatalf("Impact HTML missing %q", want)
		}
	}

	md := FormatImpactMarkdown(rep)
	for _, want := range []string{"Before / After (per-chat normalized)", "200 chats", "45 chats", "Median wait / affected chat", "Friction tokens / chat", "-34.0 pp"} {
		if !strings.Contains(md, want) {
			t.Fatalf("Impact Markdown missing %q", want)
		}
	}

	// Non-ready impact HTML falls back cleanly to observed telemetry.
	pending := FormatImpactHTML(ImpactReport{
		WindowDays:  7,
		Observed:    ObservedMetrics{WindowDays: 7, UserPromptChecks: 15, LatencyMS: LatencySummary{P50All: 0.4}},
		BeforeAfter: BeforeAfterReport{Status: "insufficient_data", BaselineSessions: 80, PostSessions: 3, MinSessionsRequired: 10, Message: "Only 3 post-baseline sessions found."},
	})
	if !strings.Contains(pending, "prompt checks") || !strings.Contains(pending, "80 baseline") {
		t.Fatalf("expected clean fallback in non-ready impact HTML")
	}
}
