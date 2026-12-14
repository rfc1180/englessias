package linguistics

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

var ruToEnMap, enToRuMap = func() (map[rune]rune, map[rune]rune) {
	en := []rune("`qwertyuiop[]asdfghjkl;'zxcvbnm,.~QWERTYUIOP{}ASDFGHJKL:\"ZXCVBNM<>")
	ru := []rune("ёйцукенгшщзхъфывапролджэячсмитьбюЁЙЦУКЕНГШЩЗХЪФЫВАПРОЛДЖЭЯЧСМИТЬБЮ")
	r2e, e2r := make(map[rune]rune, len(ru)), make(map[rune]rune, len(en))
	for i := range en {
		e2r[en[i]], r2e[ru[i]] = ru[i], en[i]
	}
	return r2e, e2r
}()

func mapLayout(word string, m map[rune]rune, lower bool) string {
	return strings.Map(func(r rune) rune {
		if mapped, ok := m[r]; ok {
			r = mapped
		}
		if lower {
			return unicode.ToLower(r)
		}
		return r
	}, word)
}

// RuToEnLayout converts a word typed on Russian ЙЦУКЕН as if it were QWERTY (e.g. "пше" -> "git").
func RuToEnLayout(word string) string { return mapLayout(word, ruToEnMap, false) }

// EnToRuLayout converts a word typed on QWERTY as if it were Russian ЙЦУКЕН (e.g. "{hjv" -> "хром").
func EnToRuLayout(word string) string { return mapLayout(word, enToRuMap, true) }

// LayoutVariants returns plausible wrong-layout conversions for a single token (supports digits like k8s/к8с).
func LayoutVariants(word string) []string {
	w := strings.ToLower(word)
	hasCyr, hasLat := HasCyrillic(w), HasLatin(w)
	if utf8.RuneCountInString(w) < 3 || hasCyr == hasLat {
		return nil
	}
	conv := RuToEnLayout(w)
	if hasLat {
		conv = strings.ReplaceAll(EnToRuLayout(w), "ё", "е")
	}
	if conv == "" || conv == w || strings.ContainsFunc(conv, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' }) {
		return nil
	}
	return []string{conv}
}
