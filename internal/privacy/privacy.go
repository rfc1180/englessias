// Package privacy detects and redacts secrets/PII and handles per-turn opt-out phrases.
package privacy

import (
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

type secretRule struct {
	name  string
	re    *regexp.Regexp
	quick func(string) bool
}

func hasDigit(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			return true
		}
	}
	return false
}

func containsFoldASCII(s, sub string) bool {
	if len(sub) > len(s) {
		return false
	}
	// Fast lowercase check for short ASCII markers.
	return strings.Contains(strings.ToLower(s), sub)
}

var (
	// Recognize the Russian directive as a separate clause. A mention
	// inside a sentence, such as a question about parsing, is not a command.
	getDictionaryDirective = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)(?:^|[,:;.!?—–\n])[\s\p{Zs}]*(?:пожалуйста[,\s\p{Zs}]+)?(?:без[\s\p{Zs}]+словаря|не[\s\p{Zs}]+используй[\s\p{Zs}]+словарь)[\t\p{Zs}]*(?:$|[,:;.!—–\r\n-])`)
	})
	getOptOutRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)(?:(?:^|[^\p{L}\p{N}_])(?:не\s+запоминай|не\s+сохраняй|no\s+lexicon)(?:[^\p{L}\p{N}_]|$)|(?:^|[^\p{L}\p{N}_])(?:do\s+not\s+remember|don'?t\s+remember)\s+(?:this|that|it|term|lexicon)(?:[^\p{L}\p{N}_]|$)|^\s*(?:do\s+not\s+remember|don'?t\s+remember)(?:\s*[:!.,]|$))`)
	})
	getSecretRules = sync.OnceValue(func() []secretRule {
		specs := []struct {
			name, pat string
			quick     func(string) bool
		}{
			{"email", `\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`, func(s string) bool { return strings.IndexByte(s, '@') >= 0 }},
			{"stripe_key", `\b(?:sk|rk)_live_[0-9A-Za-z]{16,}\b`, func(s string) bool { return strings.Contains(s, "_live_") }},
			{"openai_or_sk_key", `\bsk-[A-Za-z0-9_-]{16,}\b`, func(s string) bool { return strings.Contains(s, "sk-") }},
			{"github_token", `\b(?:ghp|gho|ghu|ghs|ghr|github_pat)_[A-Za-z0-9_]{16,}\b`, func(s string) bool { return strings.Contains(s, "gh") || strings.Contains(s, "github_pat_") }},
			{"aws_key", `\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`, func(s string) bool { return strings.Contains(s, "AKIA") || strings.Contains(s, "ASIA") }},
			{"google_api_key", `\bAIza[0-9A-Za-z_-]{35}\b`, func(s string) bool { return strings.Contains(s, "AIza") }},
			{"slack_token", `\bxox[baprs]-[0-9A-Za-z-]{10,}\b`, func(s string) bool { return strings.Contains(s, "xox") }},
			{"telegram_bot_token", `\b\d{8,10}:[A-Za-z0-9_-]{35}\b`, func(s string) bool { return strings.IndexByte(s, ':') >= 0 && hasDigit(s) }},
			{"jwt", `\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`, func(s string) bool { return strings.Contains(s, "eyJ") }},
			{"bearer_token", `(?i)\bBearer\s+[A-Za-z0-9._-]{16,}\b`, func(s string) bool { return containsFoldASCII(s, "bearer") }},
			{"private_key_block", `(?s)-----BEGIN\s+[A-Z0-9 ]*PRIVATE KEY(?:\s+BLOCK)?-----(?:.*?-----END\s+[A-Z0-9 ]*PRIVATE KEY(?:\s+BLOCK)?-----)?`, func(s string) bool { return strings.Contains(s, "PRIVATE KEY") }},
			{"ssh_public_key", `\b(?:ssh-(?:rsa|ed25519|dss)|ecdsa-sha2-nistp\d+)\s+[A-Za-z0-9+/=]{20,}`, func(s string) bool { return strings.Contains(s, "ssh-") || strings.Contains(s, "ecdsa-sha2-") }},
			{"password_assignment", `(?i)(?:password|passwd|pwd|secret|token|api[_-]?key|пароль|токен)["']?\s*[:=]\s*["']?\S{4,}`, func(s string) bool { return strings.ContainsAny(s, ":=") }},
			{"phone_number", `(?:\+\d{1,3}[\s.-]?\(?\d{2,4}\)?[\s.-]?\d{3}[\s.-]?\d{2}[\s.-]?\d{2}\b|\(\d{3}\)[\s.-]?\d{3}[\s.-]?\d{2,4}(?:[\s.-]?\d{2})?\b|(?:\d{1,3}[\s.-])?\d{3}[\s.-]\d{3}[\s.-]\d{2}[\s.-]\d{2}\b|(?:\d{1,3}[\s.-])?\d{3}[\s.-]\d{3}[\s.-]\d{4}\b)`, hasDigit},
			{"card_or_long_id", `\b(?:\d{4}[\s-]){3}\d{4}\b|\b\d{16}\b`, hasDigit},
			{"tax_id_10_12", `(?i)(?:^|[^\p{L}\p{N}_])(?:инн|inn|ssn)\s*[:#]?\s*\d{9,12}\b`, hasDigit},
			{"url_with_creds", `[a-zA-Z][a-zA-Z0-9+.-]*://[^/\s:@]*:[^/\s@]+@`, func(s string) bool { return strings.IndexByte(s, '@') >= 0 && strings.Contains(s, "://") }},
		}
		out := make([]secretRule, len(specs))
		for i, sp := range specs {
			out[i] = secretRule{sp.name, regexp.MustCompile(sp.pat), sp.quick}
		}
		return out
	})
)

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

func phoneHasCleanBoundary(s string, start int) bool {
	r, _ := utf8.DecodeLastRuneInString(s[:start])
	return start == 0 || !isWordRune(r)
}

// IsOptOut returns true when the prompt explicitly opts out of lexicon/memory for this turn.
func IsOptOut(text string) bool {
	low := strings.ToLower(text)
	if strings.Contains(low, "словар") && getDictionaryDirective().MatchString(text) {
		return true
	}
	if !strings.Contains(low, "запомин") && !strings.Contains(low, "сохран") &&
		!strings.Contains(low, "remember") && !strings.Contains(low, "lexicon") {
		return false
	}
	return getOptOutRe().MatchString(text)
}

// DetectSensitiveReasons returns all sensitive data categories found in text.
func DetectSensitiveReasons(text string) []string {
	if text == "" {
		return nil
	}
	var reasons []string
	for _, rule := range getSecretRules() {
		if rule.quick != nil && !rule.quick(text) {
			continue
		}
		if rule.name == "phone_number" {
			for _, loc := range rule.re.FindAllStringIndex(text, -1) {
				if phoneHasCleanBoundary(text, loc[0]) {
					reasons = append(reasons, rule.name)
					break
				}
			}
		} else if rule.re.MatchString(text) {
			reasons = append(reasons, rule.name)
		}
	}
	return reasons
}

// ContainsSensitiveData returns true if text contains any secret or PII pattern.
func ContainsSensitiveData(text string) bool { return len(DetectSensitiveReasons(text)) > 0 }

func replaceMatchedLocs(s string, re *regexp.Regexp, repl string, adjust func(s string, start, end int) (int, bool)) string {
	locs := re.FindAllStringIndex(s, -1)
	if len(locs) == 0 {
		return s
	}
	var b strings.Builder
	last, changed := 0, false
	for _, loc := range locs {
		if start, ok := adjust(s, loc[0], loc[1]); ok {
			b.WriteString(s[last:start])
			b.WriteString(repl)
			last, changed = loc[1], true
		}
	}
	if !changed {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// RedactSensitive replaces detected secrets/PII with <REDACTED:category>.
func RedactSensitive(text string) string {
	out := text
	for _, rule := range getSecretRules() {
		if out == "" {
			break
		}
		if rule.quick != nil && !rule.quick(out) {
			continue
		}
		repl := "<REDACTED:" + rule.name + ">"
		switch rule.name {
		case "phone_number":
			out = replaceMatchedLocs(out, rule.re, repl, func(s string, start, _ int) (int, bool) {
				return start, phoneHasCleanBoundary(s, start)
			})
		case "tax_id_10_12":
			out = replaceMatchedLocs(out, rule.re, repl, func(s string, start, end int) (int, bool) {
				if r, size := utf8.DecodeRuneInString(s[start:end]); size > 0 && !isWordRune(r) {
					start += size
				}
				return start, true
			})
		default:
			out = rule.re.ReplaceAllString(out, repl)
		}
	}
	return out
}
