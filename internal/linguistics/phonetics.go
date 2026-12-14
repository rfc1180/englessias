package linguistics

import "strings"

var (
	ruToLatRepl = strings.NewReplacer(
		"щ", "shch", "ё", "e", "ж", "zh", "х", "kh", "ц", "ts", "ч", "ch", "ш", "sh", "ю", "yu", "я", "ya", "й", "y",
		"а", "a", "б", "b", "в", "v", "г", "g", "д", "d", "е", "e", "з", "z", "и", "i", "к", "k", "л", "l", "м", "m",
		"н", "n", "о", "o", "п", "p", "р", "r", "с", "s", "т", "t", "у", "u", "ф", "f", "ъ", "", "ы", "y", "ь", "", "э", "e",
	)
	diphRepl = strings.NewReplacer("ay", "ai", "ey", "ai", "ei", "ai", "ou", "au", "oo", "u", "yu", "u")
	diphI    = strings.NewReplacer("ee", "i", "ea", "i", "ie", "i", "y", "i")
)

// RuToLatin transliterates a Cyrillic word to standard lowercase ASCII Latin.
func RuToLatin(word string) string {
	norm := NormalizeText(word)
	if IsASCII(norm) {
		return norm
	}
	return ruToLatRepl.Replace(norm)
}

func replaceSeq(s string, kv ...string) string {
	for i := 0; i+1 < len(kv); i += 2 {
		s = strings.ReplaceAll(s, kv[i], kv[i+1])
	}
	return s
}

func replaceSuffix(s, suf, repl string) string {
	if base, ok := strings.CutSuffix(s, suf); ok {
		return base + repl
	}
	return s
}

// PhoneticSkeleton returns a normalized ASCII phonetic key for cross-script RU<->EN matching.
func PhoneticSkeleton(word string) string {
	lat := RuToLatin(word)
	var clean strings.Builder
	clean.Grow(len(lat))
	for i := range len(lat) {
		if c := lat[i]; (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			clean.WriteByte(c)
		}
	}
	w := clean.String()
	if w == "" {
		return ""
	}
	w = replaceSeq(w, "shch", "sh", "sch", "sh", "chr", "hr")
	w = replaceSuffix(w, "che", "sh")
	w = replaceSeq(w, "ph", "f", "wr", "r", "igh", "ai", "kh", "h", "gh", "h")
	if len(w) >= 3 && strings.HasSuffix(w, "th") && strings.IndexByte("aeiou", w[len(w)-3]) >= 0 {
		w = w[:len(w)-2] + "s"
	}
	if rest, ok := strings.CutPrefix(w, "th"); ok {
		w = "t" + rest
	}
	w = replaceSeq(w, "yth", "yt", "ck", "k", "qu", "k", "q", "k")
	for _, p := range [][2]string{{"type", "taip"}, {"pipe", "paip"}, {"fire", "fair"}, {"side", "said"}, {"base", "baiz"}} {
		if rest, ok := strings.CutPrefix(w, p[0]); ok && len(rest) > 0 && rest[0] >= 'a' && rest[0] <= 'z' {
			w = p[1] + rest
		}
	}
	w = replaceSuffix(w, "ase", "aiz")
	if strings.IndexByte(w, 'c') >= 0 {
		buf := []byte(w)
		for i := range buf {
			if buf[i] == 'c' {
				if i+1 < len(buf) && strings.IndexByte("eiy", buf[i+1]) >= 0 {
					buf[i] = 's'
				} else if i+1 >= len(buf) || buf[i+1] != 'h' {
					buf[i] = 'k'
				}
			}
		}
		w = string(buf)
	}
	w = replaceSeq(w, "w", "v", "x", "ks", "j", "dzh", "zh", "z")
	if base, ok := strings.CutSuffix(w, "dge"); ok {
		w = base + "dz"
	} else {
		w = replaceSuffix(w, "ge", "dz")
	}
	w = strings.ReplaceAll(w, "ts", "s")
	if len(w) >= 3 && w[len(w)-1] == 'e' && strings.IndexByte("bcdfghjklmnpqrstvwxz", w[len(w)-2]) >= 0 && (w[len(w)-3] == 'i' || w[len(w)-3] == 'y') {
		w = w[:len(w)-3] + "ai" + string(w[len(w)-2])
	}
	w = diphRepl.Replace(w)
	if strings.Contains(w, "ea") {
		var b strings.Builder
		b.Grow(len(w))
		for i := 0; i < len(w); {
			if i+2 < len(w) && w[i] == 'e' && w[i+1] == 'a' && strings.IndexByte("dtrc", w[i+2]) >= 0 {
				b.WriteByte('e')
				i += 2
				continue
			}
			b.WriteByte(w[i])
			i++
		}
		w = b.String()
	}
	w = replaceSuffix(replaceSuffix(strings.ReplaceAll(diphI.Replace(w), "ya", "a"), "ash", "esh"), "hub", "hab")
	var dedup strings.Builder
	dedup.Grow(len(w))
	for i := range len(w) {
		if i == 0 || w[i] != w[i-1] || w[i] < 'a' || w[i] > 'z' {
			dedup.WriteByte(w[i])
		}
	}
	w = dedup.String()
	if len(w) >= 5 && w[len(w)-1] == 'e' {
		w = w[:len(w)-1]
	}
	return w
}

// DamerauLevenshtein computes bounded rune-level Damerau-Levenshtein distance with early cutoff.
func DamerauLevenshtein(a, b string, maxDist int) int {
	if a == b {
		return 0
	}
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la-lb > maxDist || lb-la > maxDist {
		return maxDist + 1
	}
	if la == 0 || lb == 0 {
		return max(la, lb)
	}
	prev2, prev1, curr := make([]int, lb+1), make([]int, lb+1), make([]int, lb+1)
	for j := range prev1 {
		prev1[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		ai, rowMin := ra[i-1], i
		for j := 1; j <= lb; j++ {
			cost := 1
			if ai == rb[j-1] {
				cost = 0
			}
			val := min(prev1[j]+1, curr[j-1]+1, prev1[j-1]+cost)
			if i > 1 && j > 1 && ai == rb[j-2] && ra[i-2] == rb[j-1] {
				val = min(val, prev2[j-2]+1)
			}
			curr[j], rowMin = val, min(rowMin, val)
		}
		if rowMin > maxDist {
			return maxDist + 1
		}
		prev2, prev1, curr = prev1, curr, prev2
	}
	return prev1[lb]
}
