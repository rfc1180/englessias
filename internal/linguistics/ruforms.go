package linguistics

import (
	"strings"
	"unicode/utf8"
)

const (
	ruHushing   = "жшщч"
	ruConsonant = "бвгджзклмнпрстфхцчшщ"
)

// IsLiteralCommonWord reports whether word itself (not merely its stem) is listed as an everyday Russian word.
func IsLiteralCommonWord(word string) bool { return ruCommonWords[word] }

// RuNameForms declines a Russian noun or adjective given in its dictionary form and returns every
// other case form in both numbers. The stemmer guesses a base from an ending and gives up on names
// that end in "й", have a fleeting vowel or resemble an everyday verb; declining forward does not guess.
func RuNameForms(word string) []string {
	r := []rune(word)
	n := len(r)
	if n < 3 || !isPureRuLetters(word) {
		return nil
	}
	var out []string
	add := func(base, ends string) {
		for _, e := range strings.Fields(ends) {
			out = append(out, base+e)
		}
	}
	is := func(c rune, set string) bool { return strings.ContainsRune(set, c) }
	last, prev := r[n-1], r[n-2]
	cut1 := string(r[:n-1])
	softSpelling := is(prev, "кгх"+ruHushing)
	switch {
	case n >= 5 && last == 'й' && (prev == 'ы' || prev == 'и'):
		base := string(r[:n-2])
		if prev == 'ы' || is(r[n-3], "кгх") {
			add(base, "ого ому ом ая ую ое ой")
		} else {
			add(base, "его ему ем яя юю ее ей")
			// "сценарий" is a noun with the same ending as "нижний".
			add(cut1, "я ю ем и й ев ям ями ях")
		}
		add(cut1, "м е х ми")
	case last == 'й':
		// Real Russian imperative verbs ("делай", "читай", "думай") must not decline as masculine nouns.
		if IsRuImperativeVerb(word) {
			return nil
		}
		add(cut1, "я ю ем е и ев ям ями ях")
	case last == 'ь':
		add(cut1, "я ю и е ем ью ей ям ями ях")
	case last == 'я':
		add(cut1, "и е ю ей ям ями ях")
		if prev == 'и' {
			out = append(out, cut1+"й")
		}
	case last == 'а':
		if softSpelling {
			add(cut1, "и")
		} else {
			add(cut1, "ы")
		}
		add(cut1, "е у ой ам ами ах")
		// Genitive plural: "кнопка" -> "кнопок", "крошка" -> "крошек", "сосна" -> "сосн".
		if p2 := r[n-3]; prev == 'к' && is(p2, ruConsonant) {
			v := "ок"
			if is(p2, ruHushing) {
				v = "ек"
			}
			out = append(out, string(r[:n-2])+v)
		} else if prev == 'к' && p2 == 'ь' {
			out = append(out, string(r[:n-3])+"ек")
		} else if n >= 5 {
			out = append(out, cut1)
		}
	case n >= 5 && last == 'е' && prev == 'ы':
		add(cut1, "х м ми")
	case n >= 5 && last == 'е' && prev == 'и':
		// Either a plural adjective ("текущие") or a neuter noun ("уведомление").
		add(cut1, "х м ми я ю ем и й ям ями ях")
	case last == 'ы':
		add(cut1, "ов ам ами ах")
	case last == 'и' && is(prev, "кгх"):
		add(cut1, "ов ам ами ах")
	case last == 'и' && is(prev, ruHushing):
		add(cut1, "ей ам ами ах")
	case last == 'и' && is(prev, ruConsonant):
		add(cut1, "ей ям ями ях")
	case is(last, ruConsonant):
		base := word
		decline := func(base string) {
			switch {
			case is(last, ruHushing):
				add(base, "а у ем е и ей ам ами ах")
			case last == 'ц':
				add(base, "а у ем ом е ы ев ов ам ами ах")
			case is(last, "кгх"):
				add(base, "а у ом е и ов ам ами ах")
			default:
				add(base, "а у ом е ы ов ам ами ах")
			}
		}
		decline(base)
		// Fleeting vowel: "ярлычок" -> "ярлычка", "палец" -> "пальца".
		if n >= 5 && is(r[n-3], ruConsonant) && ((last == 'к' && (prev == 'о' || prev == 'е')) || (last == 'ц' && prev == 'е')) {
			decline(string(r[:n-2]) + string(last))
		}
	}
	return out
}

// NeedsRuNameForms reports whether suffix stripping alone cannot be trusted to find word from its case forms.
func NeedsRuNameForms(word string) bool {
	rl := utf8.RuneCountInString(word)
	if rl < 3 || !isPureRuLetters(word) {
		return false
	}
	return rl <= 4 || strings.HasSuffix(word, "й") || strings.HasSuffix(word, "ь") ||
		strings.HasSuffix(word, "ые") || strings.HasSuffix(word, "ие") || strings.HasSuffix(word, "ы") || strings.HasSuffix(word, "и") || strings.HasSuffix(word, "ка") ||
		strings.HasSuffix(word, "ок") || strings.HasSuffix(word, "ек") || strings.HasSuffix(word, "ец") ||
		IsCommonVerbOrWord(word, []string{"ru"})
}
