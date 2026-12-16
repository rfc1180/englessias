package linguistics

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRussianEndingOrder(t *testing.T) {
	for _, group := range []struct {
		index *endingBuckets
		all   []string
	}{
		{ruNounBuckets, ruNounEndings},
		{ruVerbBuckets, ruVerbEndings},
		{ruAdjBuckets, ruAdjCases},
		{ruDimShkaBuckets, ruDimShkaEndings},
		{ruDimIkBuckets, ruDimIkEndings},
	} {
		for _, root := range []string{"", "аб", "лес", "марка", "abcмост", "🦋окно"} {
			for _, suffix := range append(slices.Clone(group.all), "", "!", "zz") {
				w := root + suffix
				for _, size := range []int{2, 3, 4, 5} {
					var want, got [][2]string
					for _, end := range group.all {
						if base, ok := strings.CutSuffix(w, end); ok && utf8.RuneCountInString(base) >= size {
							want = append(want, [2]string{base, end})
						}
					}
					cutRuEndings(w, utf8.RuneCountInString(w), group.index, size, func(base, end string) { got = append(got, [2]string{base, end}) })
					if !slices.Equal(got, want) {
						t.Fatalf("%q min %d: got %v, want %v", w, size, got, want)
					}
				}
			}
		}
	}
}

func TestNormalizeMixedText(t *testing.T) {
	for in, want := range map[string]string{
		"а-я 123!": "а-я 123!", "ABCй": "abcй", "Ёж": "еж", "ёж": "еж", "Aе\u0308И\u0306": "aей",
		"abcЁX": "abcеx", "ÅÉπ": "åéπ", "web-код": "web-код", "": "", "йЬ": "йь",
	} {
		if got := NormalizeText(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
