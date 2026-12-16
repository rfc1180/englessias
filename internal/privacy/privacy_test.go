package privacy

import (
	"strings"
	"testing"
)

func TestQuotedPasswordAndDBURL(t *testing.T) {
	cases := []string{
		`{"password": "example_value_1234"}`,
		`{"api_key": "example_value_1234"}`,
		`postgres://appuser:examplepass@db.internal:5432/prod`,
		`redis://:examplepass@127.0.0.1:6379/0`,
	}
	for _, tc := range cases {
		if !ContainsSensitiveData(tc) {
			t.Errorf("expected sensitive detection for %q", tc)
		}
		if red := RedactSensitive(tc); strings.Contains(red, "examplepass") || strings.Contains(red, "example_value_1234") {
			t.Errorf("expected secret redacted in %q, got %q", tc, red)
		}
	}
}

func TestPrivateKeyBlockRedactsBody(t *testing.T) {
	pem := "prefix\n-----BEGIN " + "RSA PRIVATE KEY-----\nMIIE_SYNTHETIC_BODY_LINE\n-----END " + "RSA PRIVATE KEY-----\nsuffix"
	red := RedactSensitive(pem)
	if strings.Contains(red, "MIIE_SYNTHETIC_BODY_LINE") {
		t.Fatalf("expected PEM body to be redacted, got %q", red)
	}
	if !strings.Contains(red, "<REDACTED:private_key_block>") || !strings.Contains(red, "prefix") || !strings.Contains(red, "suffix") {
		t.Fatalf("unexpected redaction output: %q", red)
	}
}

func TestExplicitDictionaryDirective(t *testing.T) {
	for _, s := range []string{
		"Без словаря, проверь каталог", "без словаря", "проверь каталог, без словаря.",
		"Не используй словарь: проверь пример", "без словаря — найди папку",
		"Пожалуйста, без словаря! Сравни записи", "без\tсловаря\nсверь записи",
		"БЕЗ\u00a0СЛОВАРЯ, проверь", "No  lexicon: check the notes", "NO\tLEXICON",
	} {
		if !IsOptOut(s) {
			t.Errorf("missed directive %q", s)
		}
	}
	for _, s := range []string{
		"как распарсить текст без словаря?", "покажи цитату «без словаря»",
		"разбери, без словаря ли это сделано", "не используй словарь Python для списка",
		"без словаря? Объясни выражение", "исправь опечатку в словаре", "lexicon notes",
	} {
		if IsOptOut(s) {
			t.Errorf("unexpected opt-out %q", s)
		}
	}
}
