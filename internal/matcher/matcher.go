// Package matcher implements the Stage-1 offline linguistic engine covering all 10
// multilingual & voice-dictation classes with zero external dependencies.
package matcher

import (
	"cmp"
	"math/bits"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/rfc1180/englessias/internal/lexicon"
	"github.com/rfc1180/englessias/internal/linguistics"
)

const (
	maxScanHead    = 4000
	maxScanTail    = 1000
	maxFuzzyTokens = 250
	maxFlatWords   = 400
)

// MatchHit represents a single matched lexicon entry with match metadata.
type MatchHit struct {
	Entry        lexicon.TermEntry
	MatchedToken string
	MatchType    string // exact | phrase | stem | translit | layout | typo | dictation_glue | dictation_split
	Confidence   float64
	Soft         bool
}

// MatchTrace records why a candidate token matched or was rejected (only populated when explain is enabled).
type MatchTrace struct {
	Accepted    bool    `json:"accepted"`
	Token       string  `json:"token"`
	MatchedForm string  `json:"matched_form,omitempty"`
	Term        string  `json:"term"`
	MatchType   string  `json:"match_type,omitempty"`
	Confidence  float64 `json:"confidence,omitempty"`
	Soft        bool    `json:"soft,omitempty"`
	Reason      string  `json:"reason,omitempty"` // not_when:<kw> | missing_when
}

type formRef struct {
	origForm string
	entryIdx int32
}

type phoneticRef struct {
	origForm       string
	hasLat, hasCyr bool
	entryIdx       int32
}

type singleFormInfo struct {
	form, skel               string
	runeLen                  int
	firstR                   rune
	hasLat, hasCyr, isCommon bool
	charMask                 uint64
	entryIdx                 int32
}

type entryTable struct {
	keys    []string
	offsets []uint32
	vals    []int32
}

func (t entryTable) get(key string) []int32 {
	if len(t.keys) == 0 {
		return nil
	}
	if i, ok := slices.BinarySearch(t.keys, key); ok {
		return t.vals[t.offsets[i]:t.offsets[i+1]]
	}
	return nil
}

func (t entryTable) has(key string) bool { return len(t.get(key)) > 0 }

func (t entryTable) forEachPrefix(prefix string, fn func(key string, vals []int32)) {
	if len(t.keys) == 0 || prefix == "" {
		return
	}
	start, _ := slices.BinarySearch(t.keys, prefix)
	for i := start; i < len(t.keys) && strings.HasPrefix(t.keys[i], prefix); i++ {
		fn(t.keys[i], t.vals[t.offsets[i]:t.offsets[i+1]])
	}
}

type formTable struct {
	keys    []string
	offsets []uint32
	vals    []formRef
}

func (t formTable) get(key string) []formRef {
	if len(t.keys) == 0 {
		return nil
	}
	if i, ok := slices.BinarySearch(t.keys, key); ok {
		return t.vals[t.offsets[i]:t.offsets[i+1]]
	}
	return nil
}

func (t formTable) has(key string) bool { return len(t.get(key)) > 0 }

type phoneticTable struct {
	keys    []string
	offsets []uint32
	vals    []phoneticRef
}

func (t phoneticTable) get(key string) []phoneticRef {
	if len(t.keys) == 0 {
		return nil
	}
	if i, ok := slices.BinarySearch(t.keys, key); ok {
		return t.vals[t.offsets[i]:t.offsets[i+1]]
	}
	return nil
}

type sortedSet struct {
	keys []string
}

func (s sortedSet) has(key string) bool {
	if len(s.keys) == 0 {
		return false
	}
	_, ok := slices.BinarySearch(s.keys, key)
	return ok
}

func buildEntryTable(src map[string][]int32) entryTable {
	if len(src) == 0 {
		return entryTable{}
	}
	keys := make([]string, 0, len(src))
	total := 0
	for k, v := range src {
		keys = append(keys, k)
		total += len(v)
	}
	slices.Sort(keys)
	offsets := make([]uint32, len(keys)+1)
	vals := make([]int32, 0, total)
	for i, k := range keys {
		offsets[i] = uint32(len(vals))
		vals = append(vals, src[k]...)
	}
	offsets[len(keys)] = uint32(len(vals))
	return entryTable{keys: keys, offsets: offsets, vals: vals}
}

func buildFormTable(src map[string][]formRef) formTable {
	if len(src) == 0 {
		return formTable{}
	}
	keys := make([]string, 0, len(src))
	total := 0
	for k, v := range src {
		keys = append(keys, k)
		total += len(v)
	}
	slices.Sort(keys)
	offsets := make([]uint32, len(keys)+1)
	vals := make([]formRef, 0, total)
	for i, k := range keys {
		offsets[i] = uint32(len(vals))
		vals = append(vals, src[k]...)
	}
	offsets[len(keys)] = uint32(len(vals))
	return formTable{keys: keys, offsets: offsets, vals: vals}
}

func buildPhoneticTable(src map[string][]phoneticRef) phoneticTable {
	if len(src) == 0 {
		return phoneticTable{}
	}
	keys := make([]string, 0, len(src))
	total := 0
	for k, v := range src {
		keys = append(keys, k)
		total += len(v)
	}
	slices.Sort(keys)
	offsets := make([]uint32, len(keys)+1)
	vals := make([]phoneticRef, 0, total)
	for i, k := range keys {
		offsets[i] = uint32(len(vals))
		vals = append(vals, src[k]...)
	}
	offsets[len(keys)] = uint32(len(vals))
	return phoneticTable{keys: keys, offsets: offsets, vals: vals}
}

func buildSortedSet(src map[string]bool) sortedSet {
	if len(src) == 0 {
		return sortedSet{}
	}
	keys := make([]string, 0, len(src))
	for k := range src {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return sortedSet{keys: keys}
}

type skelKey struct {
	skel   string
	hasLat bool
}

// Matcher is a pre-indexed in-memory linguistic matcher for a lexicon.
type Matcher struct {
	hasEntries        bool
	languages         []string
	entries           []lexicon.TermEntry
	exactSingle       entryTable
	stemIndex         formTable
	shortRuStemIndex  formTable
	ruNameForms       formTable
	exactPhrase       entryTable
	stemmedPhrase     formTable
	joinedPhrase      formTable
	phonetic          phoneticTable
	allSingleForms    []singleFormInfo
	ambiguousForms    sortedSet
	entryHasAmbiguous sortedSet
	maxFormLen        int
	phraseFirstWords  sortedSet
}

var (
	sepToSpace       = strings.NewReplacer("-", " ", "_", " ")
	fileExtensions   = linguistics.WordSet("py js ts tsx jsx md json jsonl yaml yml toml ini cfg conf go rs sh bash zsh rb php java kt swift c cpp h hpp css scss html xml sql sqlite db tsv csv txt log env lock plist png jpg jpeg svg pdf")
	ruShortFuncWords = linguistics.WordSet("в во на по за от до из со ко об не ни но да то же ли бы")
	getEmbeddedURLRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)(?:https?|file)://[^\s"'` + "`" + `()\[\]{}<>,;]+|/(?:Users|home)/[^\s"'` + "`" + `()\[\]{}<>,;]+|[A-Za-z]:\\+[^\s"'` + "`" + `()\[\]{}<>,;]+`)
	})
	spokenLetterRU = map[string]byte{
		"эй": 'a', "би": 'b', "си": 'c', "ди": 'd', "эф": 'f', "джи": 'g', "эйч": 'h', "ай": 'i', "джей": 'j',
		"кей": 'k', "эл": 'l', "эль": 'l', "эм": 'm', "эн": 'n', "оу": 'o', "пи": 'p', "кью": 'q', "ар": 'r',
		"эр": 'r', "эс": 's', "ти": 't', "ю": 'u', "ви": 'v', "икс": 'x', "вай": 'y', "уай": 'y', "зет": 'z', "зед": 'z', "зи": 'z',
	}
)

func splitWords(s string) []string { return linguistics.Tokenize(sepToSpace.Replace(s)) }
func anyInSet(words []string, s sortedSet) bool {
	return slices.ContainsFunc(words, func(w string) bool { return s.has(w) })
}

func runeProfile(s string) (uint64, rune, int) {
	var mask uint64
	var firstR rune
	n := 0
	for _, r := range s {
		if n == 0 {
			firstR = r
		}
		mask |= 1 << (uint(r) & 63)
		n++
	}
	return mask, firstR, n
}

func addWithStems(dst map[string]bool, w string, langs []string, skip map[string]bool) {
	if skip[w] {
		return
	}
	dst[w] = true
	for _, st := range linguistics.StemVariants(w, langs) {
		if !skip[st] {
			dst[st] = true
		}
	}
}

// New builds lookup indexes for entries (~0.5ms for typical lexicons).
func New(entries []lexicon.TermEntry, languages []string) *Matcher {
	if len(languages) == 0 {
		languages = []string{"ru", "en"}
	}
	n := len(entries)
	hasRu := slices.Contains(languages, "ru")
	m := &Matcher{
		hasEntries: n > 0,
		languages:  languages,
		entries:    entries,
	}
	exactSingle := make(map[string][]int32, n*3)
	stemIndex := make(map[string][]formRef)
	shortRuStemIndex := make(map[string][]formRef)
	ruNameForms := make(map[string][]formRef)
	exactPhrase := make(map[string][]int32)
	stemmedPhrase := make(map[string][]formRef)
	joinedPhrase := make(map[string][]formRef)
	phonetic := make(map[string][]phoneticRef, n*3)
	ambiguousForms := make(map[string]bool)
	entryHasAmbiguous := make(map[string]bool, n)
	phraseFirstWords := make(map[string]bool)

	formEntriesMap := make(map[string]map[string]bool, n*3)
	addForm := func(form, ekey string) {
		if formEntriesMap[form] == nil {
			formEntriesMap[form] = make(map[string]bool, 2)
		}
		formEntriesMap[form][ekey] = true
		m.maxFormLen = max(m.maxFormLen, utf8.RuneCountInString(form))
	}
	addFirst := func(ph string) {
		if first, _, ok := strings.Cut(ph, " "); ok && first != "" {
			phraseFirstWords[first] = true
		}
	}

	for idx, e := range entries {
		eidx := int32(idx)
		ekey, seen := strings.ToLower(e.Term), make(map[string]bool, 1+len(e.Aliases))
		for _, rawForm := range append([]string{e.Term}, e.Aliases...) {
			norm := strings.TrimSpace(linguistics.NormalizeText(rawForm))
			if norm == "" || seen[norm] {
				continue
			}
			seen[norm] = true
			words := splitWords(norm)
			if len(words) == 0 {
				continue
			}
			if len(words) > 1 {
				pk := strings.Join(words, " ")
				addForm(pk, ekey)
				addFirst(pk)
				exactPhrase[pk] = append(exactPhrase[pk], eidx)
				if joined := strings.Join(words, ""); utf8.RuneCountInString(joined) >= 4 {
					joinedPhrase[joined] = append(joinedPhrase[joined], formRef{pk, eidx})
					addForm(joined, ekey)
				}
				if len(words) <= 3 {
					if last := words[len(words)-1]; hasRu && linguistics.NeedsRuNameForms(last) {
						for _, head := range phraseHeads(words, languages) {
							for _, f := range linguistics.RuNameForms(last) {
								ruNameForms[head+" "+f] = append(ruNameForms[head+" "+f], formRef{pk, eidx})
							}
						}
					}
					for _, sig := range phraseStemSignatures(words, languages) {
						stemmedPhrase[sig] = append(stemmedPhrase[sig], formRef{pk, eidx})
						addFirst(sig)
					}
				}
				continue
			}
			w := words[0]
			addForm(w, ekey)
			exactSingle[w] = append(exactSingle[w], eidx)
			if hasRu {
				// A longer everyday noun chosen as a name declines in full ("разбор", unlike "рука"); otherwise a form that merely
				// coincides with an everyday word or common Russian verb ("кино" -> "кина", "делай" -> "делаю") stays silent.
				all := linguistics.NeedsRuNameForms(w)
				own := utf8.RuneCountInString(w) >= 5 && linguistics.IsLiteralCommonWord(w) && !linguistics.IsRuImperativeVerb(w)
				for _, f := range linguistics.RuNameForms(w) {
					if (all || linguistics.IsCommonVerbOrWord(f, languages)) && (own || !linguistics.IsLiteralCommonWord(f)) {
						ruNameForms[f] = append(ruNameForms[f], formRef{w, eidx})
					}
				}
			}
			wLat, wCyr, skel := linguistics.HasLatin(w), linguistics.HasCyrillic(w), linguistics.PhoneticSkeleton(w)
			wCommon := linguistics.IsCommonVerbOrWord(w, languages)
			cset, firstR, rCount := runeProfile(w)
			m.allSingleForms = append(m.allSingleForms, singleFormInfo{w, skel, rCount, firstR, wLat, wCyr, wCommon, cset, eidx})
			if hasRu && !wCommon {
				if stem3, ok := linguistics.RuShortVowelStem(w); ok {
					dup := slices.ContainsFunc(shortRuStemIndex[stem3], func(fe formRef) bool {
						return strings.ToLower(entries[fe.entryIdx].Term) == ekey
					})
					if !dup {
						shortRuStemIndex[stem3] = append(shortRuStemIndex[stem3], formRef{w, eidx})
					}
				}
			}
			for _, st := range linguistics.StemVariants(w, languages) {
				if utf8.RuneCountInString(st) >= 4 && st != w && !linguistics.IsCommonVerbOrWord(st, languages) {
					stemIndex[st] = append(stemIndex[st], formRef{w, eidx})
				}
			}
			if len(skel) >= 3 {
				phonetic[skel] = append(phonetic[skel], phoneticRef{w, wLat, wCyr, eidx})
			}
		}
	}
	for form, owners := range formEntriesMap {
		if len(owners) > 1 {
			ambiguousForms[form] = true
		}
		if utf8.RuneCountInString(form) <= 4 || len(owners) > 1 {
			for ekey := range owners {
				entryHasAmbiguous[ekey] = true
			}
		}
	}
	m.exactSingle = buildEntryTable(exactSingle)
	m.stemIndex = buildFormTable(stemIndex)
	m.shortRuStemIndex = buildFormTable(shortRuStemIndex)
	m.ruNameForms = buildFormTable(ruNameForms)
	m.exactPhrase = buildEntryTable(exactPhrase)
	m.stemmedPhrase = buildFormTable(stemmedPhrase)
	m.joinedPhrase = buildFormTable(joinedPhrase)
	m.phonetic = buildPhoneticTable(phonetic)
	m.ambiguousForms = buildSortedSet(ambiguousForms)
	m.entryHasAmbiguous = buildSortedSet(entryHasAmbiguous)
	m.phraseFirstWords = buildSortedSet(phraseFirstWords)
	return m
}

func wordWithStems(w string, langs []string) []string {
	out := []string{w}
	for _, st := range linguistics.StemVariants(w, langs) {
		if len(out) >= 4 {
			break
		}
		if utf8.RuneCountInString(st) >= 3 {
			out = append(out, st)
		}
	}
	return out
}

// phraseHeads returns the words before the last one as written and, for two-word names, with the first word stemmed.
func phraseHeads(words, langs []string) []string {
	if len(words) == 2 {
		return wordWithStems(words[0], langs)
	}
	return []string{strings.Join(words[:len(words)-1], " ")}
}

func phraseStemSignatures(words, langs []string) []string {
	cands := make([][]string, len(words))
	for i, w := range words {
		cands[i] = wordWithStems(w, langs)
	}
	seen := map[string]bool{strings.Join(words, " "): true}
	var out []string
	add := func(sig string) {
		if !seen[sig] {
			seen[sig], out = true, append(out, sig)
		}
	}
	if len(words) == 2 {
		for _, c0 := range cands[0] {
			for _, c1 := range cands[1] {
				add(c0 + " " + c1)
			}
		}
		return out
	}
	for _, lastSt := range cands[len(words)-1][1:] {
		parts := slices.Clone(words)
		parts[len(words)-1] = lastSt
		add(strings.Join(parts, " "))
	}
	p := make([]string, len(words))
	for i, c := range cands {
		if p[i] = c[0]; len(c) > 1 {
			p[i] = c[1]
		}
	}
	add(strings.Join(p, " "))
	return out
}

// StripFencedCode replaces triple-backtick code blocks with spaces without regex overhead.
func StripFencedCode(text string) string {
	if !strings.Contains(text, "```") {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	for rest := text; ; {
		before, after, ok := strings.Cut(rest, "```")
		if !ok {
			b.WriteString(rest)
			return b.String()
		}
		b.WriteString(before)
		_, tail, ok := strings.Cut(after, "```")
		if !ok {
			b.WriteString("```" + after)
			return b.String()
		}
		b.WriteByte(' ')
		rest = tail
	}
}

func isPhraseBoundaryRune(r rune) bool {
	return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || (r >= 'а' && r <= 'я'))
}

func containsPhraseWithBoundary(haystack, phrase string) bool {
	if phrase == "" || haystack == "" {
		return false
	}
	for pos := 0; ; {
		idx := strings.Index(haystack[pos:], phrase)
		if idx < 0 {
			return false
		}
		start, end := pos+idx, pos+idx+len(phrase)
		rBefore, _ := utf8.DecodeLastRuneInString(haystack[:start])
		rAfter, _ := utf8.DecodeRuneInString(haystack[end:])
		if (start == 0 || isPhraseBoundaryRune(rBefore)) && (end == len(haystack) || isPhraseBoundaryRune(rAfter)) {
			return true
		}
		pos = start + 1
	}
}

type matchCtx struct {
	m                   *Matcher
	normText            string
	ctxWords            map[string]bool
	ctxSkels            map[skelKey]bool
	skelsReady, explain bool
	hits                map[string]MatchHit
	hitForms            map[string]string
	rejected            []MatchTrace
	rejSeen             map[string]bool
}

func (c *matchCtx) getContextSkels() map[skelKey]bool {
	if c.skelsReady {
		return c.ctxSkels
	}
	c.skelsReady, c.ctxSkels = true, make(map[skelKey]bool)
	for w := range c.ctxWords {
		if utf8.RuneCountInString(w) < 4 {
			continue
		}
		if wLat, wCyr := linguistics.HasLatin(w), linguistics.HasCyrillic(w); wLat != wCyr {
			if sk := linguistics.PhoneticSkeleton(w); len(sk) >= 4 {
				c.ctxSkels[skelKey{sk, wLat}] = true
			}
		}
	}
	return c.ctxSkels
}

func (c *matchCtx) kwInContext(kw string) bool {
	kwNorm := strings.TrimSpace(linguistics.NormalizeText(kw))
	if kwNorm == "" {
		return false
	}
	if strings.Contains(kwNorm, " ") {
		return containsPhraseWithBoundary(c.normText, kwNorm)
	}
	if c.ctxWords[kwNorm] {
		return true
	}
	kwForms := []string{kwNorm}
	for _, st := range linguistics.StemVariants(kwNorm, c.m.languages) {
		if utf8.RuneCountInString(st) >= 3 {
			if c.ctxWords[st] {
				return true
			}
			kwForms = append(kwForms, st)
		}
	}
	kwLat, kwCyr := linguistics.HasLatin(kwNorm), linguistics.HasCyrillic(kwNorm)
	if utf8.RuneCountInString(kwNorm) < 4 || kwLat == kwCyr {
		return false
	}
	cSkels := c.getContextSkels()
	for _, kf := range kwForms {
		if utf8.RuneCountInString(kf) >= 4 {
			if sk := linguistics.PhoneticSkeleton(kf); len(sk) >= 4 && cSkels[skelKey{sk, !kwLat}] {
				return true
			}
		}
	}
	return false
}

func (c *matchCtx) passesContextReason(entry lexicon.TermEntry, matchedForm, matchedToken, matchType string) (bool, string) {
	for _, kw := range entry.NotWhen {
		if c.kwInContext(kw) {
			return false, "not_when:" + kw
		}
	}
	if len(entry.When) == 0 {
		return true, ""
	}
	req := true
	if c.m.entryHasAmbiguous.has(strings.ToLower(entry.Term)) {
		mf, mt := strings.TrimSpace(linguistics.NormalizeText(matchedForm)), strings.TrimSpace(linguistics.NormalizeText(matchedToken))
		req = c.m.formIsAmbiguous(mf) || (matchType != "layout" && mt != "" && c.m.formIsAmbiguous(mt))
	}
	if req && !slices.ContainsFunc(entry.When, c.kwInContext) {
		return false, "missing_when"
	}
	return true, ""
}

func (c *matchCtx) recordRejected(hit MatchHit, matchedForm, reason string) {
	if !c.explain {
		return
	}
	k := strings.ToLower(hit.Entry.Term) + "\x00" + hit.MatchedToken + "\x00" + reason
	if !c.rejSeen[k] {
		c.rejSeen[k] = true
		c.rejected = append(c.rejected, MatchTrace{
			Token: hit.MatchedToken, MatchedForm: matchedForm, Term: hit.Entry.Term, MatchType: hit.MatchType, Reason: reason,
		})
	}
}

func (c *matchCtx) canAccept(hit MatchHit, matchedForm string) bool {
	effForm := cmp.Or(matchedForm, hit.MatchedToken)
	if ok, reason := c.passesContextReason(hit.Entry, effForm, hit.MatchedToken, hit.MatchType); !ok {
		c.recordRejected(hit, effForm, reason)
		return false
	}
	return true
}

func (c *matchCtx) consider(hit MatchHit, matchedForm string) bool {
	if !c.canAccept(hit, matchedForm) {
		return false
	}
	effForm := cmp.Or(matchedForm, hit.MatchedToken)
	key := strings.ToLower(hit.Entry.Term)
	if prev, exists := c.hits[key]; !exists || hit.Confidence > prev.Confidence {
		c.hits[key] = hit
		if c.explain {
			c.hitForms[key] = effForm
		}
	}
	return true
}

func (c *matchCtx) tryEntries(idxs []int32, tok, mtype string, conf float64, form string) (ok bool) {
	for _, idx := range idxs {
		ok = c.consider(MatchHit{c.m.entries[idx], tok, mtype, conf, false}, form) || ok
	}
	return ok
}

func (c *matchCtx) tryForms(fes []formRef, tok, mtype string, conf float64) (ok bool) {
	for _, fe := range fes {
		ok = c.consider(MatchHit{c.m.entries[fe.entryIdx], tok, mtype, conf, false}, fe.origForm) || ok
	}
	return ok
}

func (c *matchCtx) tryKey(key, tok, mtype string, conf, joinedConf float64) bool {
	ok := c.tryEntries(c.m.exactSingle.get(key), tok, mtype, conf, key)
	return c.tryForms(c.m.joinedPhrase.get(key), tok, mtype, joinedConf) || ok
}

func (c *matchCtx) tryStems(word, tok, mtype string, exactConf, stemConf float64, minStem int, skipCommon, tryPhonetic, lat, cyr bool) (ok bool) {
	for _, st := range linguistics.StemVariants(word, c.m.languages) {
		if skipCommon && linguistics.IsCommonVerbOrWord(st, c.m.languages) {
			continue
		}
		ok = c.tryEntries(c.m.exactSingle.get(st), tok, mtype, exactConf, st) || ok
		if utf8.RuneCountInString(st) >= minStem {
			ok = c.tryForms(c.m.stemIndex.get(st), tok, mtype, stemConf) || ok
		}
		if tryPhonetic && !ok {
			if sk := linguistics.PhoneticSkeleton(st); len(sk) >= 3 {
				ok = c.tryCrossPhonetic(sk, lat, cyr, tok, "translit", 0.88, false)
			}
		}
	}
	return ok
}

func (c *matchCtx) tryCrossPhonetic(skel string, lat, cyr bool, tok, mtype string, conf float64, soft bool) (ok bool) {
	for _, pe := range c.m.phonetic.get(skel) {
		if linguistics.IsCrossScript(lat, cyr, pe.hasLat, pe.hasCyr) {
			ok = c.consider(MatchHit{c.m.entries[pe.entryIdx], tok, mtype, conf, soft}, pe.origForm) || ok
		}
	}
	return ok
}

func (c *matchCtx) tryLayout(cand string, skipDigitsStem bool) (ok bool) {
	for _, lv := range linguistics.LayoutVariants(cand) {
		ok = c.tryKey(lv, cand, "layout", 0.93, 0.93) || ok
		if !ok && (!skipDigitsStem || !strings.ContainsAny(lv, "0123456789")) {
			ok = c.tryStems(lv, cand, "layout", 0.91, 0.90, 4, false, false, false, false) || ok
		}
	}
	return ok
}

func (c *matchCtx) tryDictationGlue(tok string, tokRL int, tokLat, tokCyr bool) (ok bool) {
	if linguistics.IsCommonVerbOrWord(tok, c.m.languages) {
		return false
	}
	if tokCyr && !tokLat && linguistics.IsRussianWord(tok) {
		return false
	}
	var cands []string
	for _, pref := range linguistics.RuGluePrefixes {
		if rest, cut := strings.CutPrefix(tok, pref); cut && tokRL-utf8.RuneCountInString(pref) >= 3 {
			restRL := utf8.RuneCountInString(rest)
			cands = append(append(cands, rest), linguistics.StemVariants(rest, c.m.languages)...)
			for _, tail := range []string{"чик", "ка", "ку", "ки"} {
				if trimmed, cut2 := strings.CutSuffix(rest, tail); cut2 && restRL-utf8.RuneCountInString(tail) >= 3 {
					cands = append(append(cands, trimmed), linguistics.StemVariants(trimmed, c.m.languages)...)
				}
			}
		}
	}
	if tokRL >= 5 && strings.IndexByte("svkc", tok[0]) >= 0 {
		cands = append(cands, tok[1:])
	}
	for _, cand := range cands {
		if utf8.RuneCountInString(cand) < 3 || linguistics.IsCommonVerbOrWord(cand, c.m.languages) {
			continue
		}
		for _, idx := range c.m.exactSingle.get(cand) {
			e := c.m.entries[idx]
			if lexicon.EffectiveKind(e.Kind) == "phrase" {
				continue
			}
			ok = c.consider(MatchHit{e, tok, "dictation_glue", 0.82, true}, cand) || ok
		}
		if skel := linguistics.PhoneticSkeleton(cand); len(skel) >= 4 {
			ok = c.tryCrossPhonetic(skel, tokLat, tokCyr, tok, "dictation_glue", 0.80, true) || ok
		}
	}
	return ok
}

func withinExtraChars(a, b uint64, maxD int) bool {
	return bits.OnesCount64(a&^b) <= maxD
}

func closeCyrillicFirst(a, b rune) bool {
	if a == b {
		return true
	}
	switch a {
	case 'е', 'э', 'и':
		return b == 'е' || b == 'э' || b == 'и'
	case 'о', 'а':
		return b == 'о' || b == 'а'
	case 'г', 'х':
		return b == 'г' || b == 'х'
	case 'ф', 'в':
		return b == 'ф' || b == 'в'
	}
	return false
}

func consonantSkeleton(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !strings.ContainsRune("аеёиоуыэюяьъaeiouy", r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (c *matchCtx) tryTypo(tok string, tokRL int, tokSkel string, tokLat, tokCyr bool) bool {
	// A real Russian word is not a misspelt name: "кабанов" is not "канбанов".
	if tokCyr && !tokLat && (linguistics.IsRussianWord(tok) || linguistics.IsNearCommonWord(tok)) {
		return false
	}
	if tokRL < 5 || linguistics.IsCommonVerbOrWord(tok, c.m.languages) || linguistics.IsTranspositionOfCommonWord(tok, c.m.languages) {
		return false
	}
	for _, st := range linguistics.StemVariants(tok, c.m.languages) {
		if linguistics.IsCommonVerbOrWord(st, c.m.languages) {
			return false
		}
	}
	maxD := 1
	if tokRL >= 9 {
		maxD = 2
	}
	tokMask, tokFirst, _ := runeProfile(tok)
	type typoCand struct {
		entry lexicon.TermEntry
		form  string
		conf  float64
	}
	var byTerm map[string]typoCand
	bestConf := 0.0
	for _, sf := range c.m.allSingleForms {
		entry := c.m.entries[sf.entryIdx]
		if sf.runeLen < 5 || sf.isCommon || lexicon.EffectiveKind(entry.Kind) == "phrase" {
			continue
		}
		conf := 0.0
		cross := linguistics.IsCrossScript(tokLat, tokCyr, sf.hasLat, sf.hasCyr)
		effMaxD := maxD
		if sf.runeLen < 8 {
			effMaxD = 1
		}
		if !cross && tokRL-sf.runeLen <= effMaxD && sf.runeLen-tokRL <= effMaxD &&
			!(tokRL <= 5 && tokFirst != sf.firstR) &&
			!(tokCyr && sf.hasCyr && !closeCyrillicFirst(tokFirst, sf.firstR)) &&
			withinExtraChars(tokMask, sf.charMask, effMaxD) {
			if d := linguistics.DamerauLevenshtein(tok, sf.form, effMaxD); d <= effMaxD && !(d >= 2 && tokFirst != sf.firstR) {
				if d == 1 {
					conf = 0.86
				} else if d == 2 && len(tokSkel) >= 4 && len(sf.skel) >= 4 &&
					(linguistics.DamerauLevenshtein(tokSkel, sf.skel, 1) <= 1 || consonantSkeleton(tok) == consonantSkeleton(sf.form)) {
					conf = 0.78
				}
			}
		} else if cross && len(tokSkel) >= 5 && len(sf.skel) >= 5 && len(tokSkel)-len(sf.skel) <= 1 && len(sf.skel)-len(tokSkel) <= 1 &&
			tokSkel[0] == sf.skel[0] && linguistics.DamerauLevenshtein(tokSkel, sf.skel, 1) == 1 {
			conf = 0.81
		}
		if conf == 0 || conf < bestConf {
			continue
		}
		if !c.canAccept(MatchHit{entry, tok, "typo", conf, true}, sf.form) {
			continue
		}
		if byTerm == nil {
			byTerm = make(map[string]typoCand, 2)
		}
		tkey := strings.ToLower(entry.Term)
		if prev, exists := byTerm[tkey]; !exists || conf > prev.conf {
			byTerm[tkey] = typoCand{entry, sf.form, conf}
		}
		if conf > bestConf {
			bestConf = conf
		}
	}
	var winner typoCand
	winners := 0
	for _, cand := range byTerm {
		if cand.conf == bestConf {
			winner = cand
			winners++
		}
	}
	if winners == 0 {
		return c.tryDeclinedTypo(tok, tokRL, tokCyr, tokLat)
	}
	if winners != 1 {
		return false
	}
	return c.consider(MatchHit{winner.entry, tok, "typo", winner.conf, true}, winner.form)
}

// tryDeclinedTypo repairs one slip in a case form ("шопифаеим" -> "шопифаем"). Forms are declined on
// demand and only for names that share the token's first letter and nearly all of its letters.
func (c *matchCtx) tryDeclinedTypo(tok string, tokRL int, tokCyr, tokLat bool) bool {
	if !tokCyr || tokLat || !slices.Contains(c.m.languages, "ru") {
		return false
	}
	tokMask, tokFirst, _ := runeProfile(tok)
	var winner singleFormInfo
	winners := map[string]bool{}
	for _, sf := range c.m.allSingleForms {
		entry := c.m.entries[sf.entryIdx]
		if !sf.hasCyr || sf.hasLat || sf.runeLen < 4 || sf.isCommon || sf.firstR != tokFirst ||
			tokRL-sf.runeLen > 4 || sf.runeLen-tokRL > 2 || lexicon.EffectiveKind(entry.Kind) == "phrase" ||
			winners[strings.ToLower(entry.Term)] {
			continue
		}
		if stem := string([]rune(sf.form)[:sf.runeLen-1]); !stemNearlyIn(stem, tokMask) {
			continue
		}
		for _, f := range linguistics.RuNameForms(sf.form) {
			if frl := utf8.RuneCountInString(f); frl < 5 || frl-tokRL > 1 || tokRL-frl > 1 || linguistics.IsCommonVerbOrWord(f, c.m.languages) {
				continue
			}
			if linguistics.DamerauLevenshtein(tok, f, 1) <= 1 && (sf.runeLen > 4 && len(f) > 10 || sameLetters(tok, f)) && c.canAccept(MatchHit{entry, tok, "typo", 0.82, true}, sf.form) {
				winner = sf
				winners[strings.ToLower(entry.Term)] = true
				break
			}
		}
	}
	return len(winners) == 1 && c.consider(MatchHit{c.m.entries[winner.entryIdx], tok, "typo", 0.82, true}, winner.form)
}

// sameLetters reports whether a and b differ only by letter order or a repeated letter, the one slip
// that is safe to repair in a very short name.
func sameLetters(a, b string) bool {
	ma, _, _ := runeProfile(a)
	mb, _, _ := runeProfile(b)
	return ma == mb
}

// stemNearlyIn reports whether at most one distinct letter of stem is absent from the token's letter set.
func stemNearlyIn(stem string, tokMask uint64) bool {
	mask, _, _ := runeProfile(stem)
	return bits.OnesCount64(mask&^tokMask) <= 1
}

var (
	ruEmbeddedDerivTails = []string{"но", "ично", "ально", "овато", "ский", "ская", "ское", "ские", "овый", "овая", "овое", "овые"}
	enEmbeddedDerivTails = []string{"er", "ers", "ed", "ing", "ly", "out", "ut", "in", "up", "off", "able", "ible", "tion", "ment", "ness"}
)

func (c *matchCtx) tryEmbeddedSubstring(tok string, tokRL int, tokLat, tokCyr bool) bool {
	if tokRL < 7 || linguistics.IsCommonVerbOrWord(tok, c.m.languages) {
		return false
	}
	if tokCyr && !tokLat && linguistics.IsRussianWord(tok) {
		return false
	}
	type embCand struct {
		entry   lexicon.TermEntry
		form    string
		formLen int
	}
	var byTerm map[string]embCand
	for _, sf := range c.m.allSingleForms {
		entry := c.m.entries[sf.entryIdx]
		if sf.runeLen < 6 || sf.isCommon || lexicon.EffectiveKind(entry.Kind) == "phrase" {
			continue
		}
		diff := tokRL - sf.runeLen
		if diff < 1 || diff > 4 || !strings.Contains(tok, sf.form) {
			continue
		}
		if sf.hasCyr {
			if rest, cut := strings.CutPrefix(tok, sf.form); cut && slices.Contains(ruEmbeddedDerivTails, rest) {
				continue
			}
		} else if sf.hasLat {
			if rest, cut := strings.CutPrefix(tok, sf.form); cut && slices.Contains(enEmbeddedDerivTails, rest) {
				continue
			}
		}
		if !c.canAccept(MatchHit{entry, tok, "dictation_glue", 0.76, true}, sf.form) {
			continue
		}
		if byTerm == nil {
			byTerm = make(map[string]embCand, 2)
		}
		tkey := strings.ToLower(entry.Term)
		if prev, exists := byTerm[tkey]; !exists || sf.runeLen > prev.formLen {
			byTerm[tkey] = embCand{entry, sf.form, sf.runeLen}
		}
	}
	if len(byTerm) != 1 {
		return false
	}
	for _, cand := range byTerm {
		return c.consider(MatchHit{cand.entry, tok, "dictation_glue", 0.76, true}, cand.form)
	}
	return false
}

// spokenAcronymFromWords assembles an ASCII acronym from 2..5 spoken Cyrillic letter names.
func spokenAcronymFromWords(words []string) (string, bool) {
	if len(words) < 2 || len(words) > 5 {
		return "", false
	}
	var buf [5]byte
	multiChar, hasI := 0, false
	for i, w := range words {
		if w == "и" {
			if i > 0 && words[i-1] == "и" {
				return "", false
			}
			buf[i], hasI = 'e', true
			continue
		}
		ch, ok := spokenLetterRU[w]
		if !ok {
			return "", false
		}
		if utf8.RuneCountInString(w) >= 2 {
			multiChar++
		}
		buf[i] = ch
	}
	return string(buf[:len(words)]), !hasI || multiChar >= 2
}

// splitMixedScript splits mixed-script ^([a-z][a-z0-9]{1,20})([а-я]{1,8})$ tokens (Latin root + Cyrillic suffix).
func splitMixedScript(tok string) (latRoot, cyrTail string, ok bool) {
	if len(tok) < 3 || tok[0] < 'a' || tok[0] > 'z' {
		return "", "", false
	}
	i := 1
	for i < len(tok) && ((tok[i] >= 'a' && tok[i] <= 'z') || (tok[i] >= '0' && tok[i] <= '9')) {
		i++
	}
	if i < 2 || i > 21 || i >= len(tok) {
		return "", "", false
	}
	tail := tok[i:]
	if n := utf8.RuneCountInString(tail); n == 0 || n > 8 || strings.ContainsFunc(tail, func(r rune) bool { return r < 'а' || r > 'я' }) {
		return "", "", false
	}
	return tok[:i], tail, true
}

// MatchPrompt runs all linguistic matching classes, context filters, and ranking.
func (m *Matcher) MatchPrompt(text string, maxHits int) []MatchHit {
	hits, _ := m.matchPrompt(text, maxHits, false)
	return hits
}

// MatchPromptExplain runs MatchPrompt and additionally returns acceptance/rejection trace details.
func (m *Matcher) MatchPromptExplain(text string, maxHits int) ([]MatchHit, []MatchTrace) {
	return m.matchPrompt(text, maxHits, true)
}

func (m *Matcher) matchPrompt(text string, maxHits int, explain bool) ([]MatchHit, []MatchTrace) {
	if text == "" || !m.hasEntries || maxHits <= 0 {
		return nil, nil
	}
	cleaned := StripFencedCode(text)
	if runes := []rune(cleaned); len(runes) > maxScanHead+maxScanTail {
		cleaned = string(runes[:maxScanHead]) + "\n" + string(runes[len(runes)-maxScanTail:])
	}
	cleanNoPaths := stripURLsAndFSPaths(cleaned)
	normText := linguistics.NormalizeText(cleanNoPaths)

	rawTokens := linguistics.Tokenize(normText)
	var tokens, flatWords []string
	tokSeen := make(map[string]bool, len(rawTokens))
	for _, tok := range rawTokens {
		parts := strings.FieldsFunc(tok, func(r rune) bool { return r == '-' || r == '_' })
		for _, w := range parts {
			if w != "" && len(flatWords) < maxFlatWords {
				flatWords = append(flatWords, w)
			}
		}
		for _, p := range append([]string{tok}, parts...) {
			if p != "" && !tokSeen[p] {
				tokSeen[p], tokens = true, append(tokens, p)
			}
		}
	}

	proseTokens := tokSeen
	if strings.ContainsAny(cleanNoPaths, "/\\") {
		proseNorm := linguistics.NormalizeText(StripURLsAndPaths(cleanNoPaths))
		proseTokens = make(map[string]bool, len(tokens))
		for _, pt := range linguistics.Tokenize(proseNorm) {
			proseTokens[pt] = true
			for _, part := range strings.FieldsFunc(pt, func(r rune) bool { return r == '-' || r == '_' }) {
				if part != "" {
					proseTokens[part] = true
				}
			}
		}
	}

	ctxWords := make(map[string]bool, len(tokens)*2)
	for _, t := range tokens {
		addWithStems(ctxWords, t, m.languages, nil)
	}

	mc := &matchCtx{m: m, normText: normText, ctxWords: ctxWords, hits: make(map[string]MatchHit), explain: explain}
	if explain {
		mc.hitForms, mc.rejSeen = make(map[string]string), make(map[string]bool)
	}

	// 0. Pre-tokenization whitespace layout pass for punctuation keys (,'r, {hjv, :bhf, dt,.)
	wsSeen := make(map[string]bool)
	for _, wsTok := range strings.Fields(normText) {
		if wsSeen[wsTok] || len(wsSeen) >= maxFlatWords || !strings.ContainsAny(wsTok, ",.;:'\"{}[]<>`~") {
			continue
		}
		wsSeen[wsTok] = true
		// A normal word followed/wrapped by ordinary punctuation ("keys.", "code,", "(test):") is not wrong-layout Cyrillic.
		bare := strings.Trim(wsTok, "()\"'«».,;:!?")
		if bare != "" && bare != wsTok && !strings.ContainsAny(bare, ",.;:'\"{}[]<>`~") {
			if m.exactSingle.has(bare) || m.joinedPhrase.has(bare) ||
				linguistics.IsCommonVerbOrWord(bare, m.languages) || linguistics.IsRussianWord(bare) ||
				slices.ContainsFunc(linguistics.StemVariants(bare, m.languages), func(st string) bool {
					return linguistics.IsCommonWord(st, m.languages)
				}) {
				continue
			}
		}
		for _, cand := range layoutPunctCandidates(wsTok) {
			if utf8.RuneCountInString(cand) >= 3 && !m.exactSingle.has(cand) &&
				!m.joinedPhrase.has(cand) && !linguistics.IsCommonWord(cand, m.languages) && mc.tryLayout(cand, false) {
				break
			}
		}
	}

	// 1. Multi-word phrases (exact & inflected) + spoken acronyms + STT split bigrams/trigrams
	joinedSpace := strings.Join(flatWords, " ")
	if len(m.exactPhrase.keys) > 0 && len(flatWords) >= 2 {
		seenFirst := make(map[string]bool, len(flatWords))
		for _, w := range flatWords[:len(flatWords)-1] {
			if seenFirst[w] {
				continue
			}
			seenFirst[w] = true
			if !m.phraseFirstWords.has(w) {
				continue
			}
			m.exactPhrase.forEachPrefix(w+" ", func(phrase string, idxs []int32) {
				if containsPhraseWithBoundary(joinedSpace, phrase) {
					mc.tryEntries(idxs, phrase, "phrase", 0.99, phrase)
				}
			})
		}
	}
	spokenUsed := make([]bool, len(flatWords))
	for n := 5; n >= 2; n-- {
		for i := 0; i <= len(flatWords)-n; i++ {
			chunk := flatWords[i : i+n]
			if slices.Contains(spokenUsed[i:i+n], true) {
				continue
			}
			acr, ok := spokenAcronymFromWords(chunk)
			if !ok {
				continue
			}
			src := strings.Join(chunk, " ")
			if mc.tryKey(acr, src, "dictation_split", 0.94, 0.94) {
				for k := i; k < i+n; k++ {
					spokenUsed[k] = true
				}
			}
		}
	}
	maxSplitLen := max(24, m.maxFormLen+6)
	seenChunk := make(map[string]bool, len(flatWords)*2)
	for _, n := range []int{2, 3} {
		for i := 0; i <= len(flatWords)-n; i++ {
			chunk := flatWords[i : i+n]
			src := strings.Join(chunk, " ")
			// Identical windows share the exact same text and prompt context, so scanning them once suffices.
			if seenChunk[src] {
				continue
			}
			seenChunk[src] = true
			if !slices.ContainsFunc(chunk, func(w string) bool { return !ruShortFuncWords[w] && !linguistics.IsCommonWord(w, m.languages) }) {
				continue
			}
			if len(m.phraseFirstWords.keys) > 0 && anyInSet(wordWithStems(chunk[0], m.languages), m.phraseFirstWords) {
				for _, head := range phraseHeads(chunk, m.languages) {
					mc.tryForms(m.ruNameForms.get(head+" "+chunk[len(chunk)-1]), src, "phrase", 0.94)
				}
				for _, sig := range phraseStemSignatures(chunk, m.languages) {
					mc.tryEntries(m.exactPhrase.get(sig), src, "phrase", 0.95, sig)
					mc.tryForms(m.stemmedPhrase.get(sig), src, "phrase", 0.94)
				}
			}
			lastWord := chunk[len(chunk)-1]
			if utf8.RuneCountInString(lastWord) == 1 && strings.ContainsRune("иаоуям", rune([]rune(lastWord)[0])) && utf8.RuneCountInString(chunk[0]) >= 4 {
				continue
			}
			glued := strings.Join(chunk, "")
			gluedRL := utf8.RuneCountInString(glued)
			if gluedRL < 4 || gluedRL > maxSplitLen {
				continue
			}
			ok := mc.tryEntries(m.exactSingle.get(glued), src, "dictation_split", 0.94, glued) ||
				mc.tryForms(m.joinedPhrase.get(glued), src, "dictation_split", 0.94)
			blockStemGlue := (ruShortFuncWords[chunk[0]] &&
				!slices.ContainsFunc(chunk[1:], func(w string) bool {
					return utf8.RuneCountInString(w) > 4 && !linguistics.IsCommonVerbOrWord(w, m.languages)
				})) || ruShortFuncWords[lastWord]
			if !ok && !blockStemGlue {
				for _, st := range linguistics.StemVariants(glued, m.languages) {
					if utf8.RuneCountInString(st) >= 4 && !linguistics.IsCommonWord(st, m.languages) {
						ok = mc.tryKey(st, src, "dictation_split", 0.92, 0.92) || ok
					}
				}
			}
			if !ok && !blockStemGlue {
				if sk := linguistics.PhoneticSkeleton(glued); len(sk) >= 5 {
					mc.tryCrossPhonetic(sk, linguistics.HasLatin(glued), linguistics.HasCyrillic(glued), src, "dictation_split", 0.89, false)
				}
			}
		}
	}

	// 2. Single-token passes (highest precision -> fuzzy)
	fuzzyScanned := 0
	for _, tok := range tokens {
		tokRL := utf8.RuneCountInString(tok)
		if tokRL < 2 {
			continue
		}
		if mc.tryEntries(m.exactSingle.get(tok), tok, "exact", 0.98, tok) || mc.tryForms(m.joinedPhrase.get(tok), tok, "exact", 0.96) {
			continue
		}
		// Declined forms of a known name win over chance likeness to an everyday verb ("лететом" vs "лет" + "ет").
		if mc.tryForms(m.ruNameForms.get(tok), tok, "stem", 0.92) {
			continue
		}
		if linguistics.IsCommonVerbOrWord(tok, m.languages) || (tokRL <= m.maxFormLen+6 && mc.tryLayout(tok, true)) {
			continue
		}
		tokLat, tokCyr := linguistics.HasLatin(tok), linguistics.HasCyrillic(tok)
		if tokLat && tokCyr {
			if latRoot, cyrTail, ok := splitMixedScript(tok); ok && linguistics.IsRuSuffix(cyrTail) && mc.tryKey(latRoot, tok, "stem", 0.93, 0.93) {
				continue
			}
		}
		stemOK := tokRL >= 4 && mc.tryForms(m.stemIndex.get(tok), tok, "stem", 0.92)
		if !stemOK && tokCyr && !tokLat && len(m.shortRuStemIndex.keys) > 0 && !linguistics.IsCommonVerbOrWord(tok, m.languages) {
			if stem3, ok := linguistics.RuSplitShortNounInflection(tok); ok {
				stemOK = mc.tryForms(m.shortRuStemIndex.get(stem3), tok, "stem", 0.92)
			}
		}
		if mc.tryStems(tok, tok, "stem", 0.92, 0.92, 4, true, !stemOK, tokLat, tokCyr) || stemOK {
			continue
		}
		if tokCyr && !tokLat && tokRL >= 5 && slices.Contains(m.languages, "ru") && !linguistics.IsRussianWord(tok) {
			aspOK := false
			for _, st := range linguistics.RuAspectVerbStems(tok) {
				if !linguistics.IsCommonWord(st, m.languages) {
					aspOK = mc.tryEntries(m.exactSingle.get(st), tok, "stem", 0.91, st) || aspOK
				}
			}
			if aspOK {
				continue
			}
		}
		tokSkel := linguistics.PhoneticSkeleton(tok)
		if len(tokSkel) >= 3 && mc.tryCrossPhonetic(tokSkel, tokLat, tokCyr, tok, "translit", 0.90, false) {
			continue
		}
		if fuzzyScanned >= maxFuzzyTokens {
			continue
		}
		fuzzyScanned++
		if tokRL >= 5 && mc.tryDictationGlue(tok, tokRL, tokLat, tokCyr) {
			continue
		}
		if proseTokens[tok] && tokRL >= 5 && mc.tryTypo(tok, tokRL, tokSkel, tokLat, tokCyr) {
			continue
		}
		if proseTokens[tok] && tokRL >= 7 {
			mc.tryEmbeddedSubstring(tok, tokRL, tokLat, tokCyr)
		}
	}

	ranked := make([]MatchHit, 0, len(mc.hits))
	for _, h := range mc.hits {
		ranked = append(ranked, h)
	}
	slices.SortFunc(ranked, func(a, b MatchHit) int {
		return cmp.Or(
			cmp.Compare(entryPriorityTier(a.Entry), entryPriorityTier(b.Entry)),
			cmp.Compare(b.Confidence, a.Confidence),
			cmp.Compare(strings.ToLower(a.Entry.Term), strings.ToLower(b.Entry.Term)),
		)
	})
	ranked = ranked[:min(len(ranked), maxHits)]
	if !explain {
		return ranked, nil
	}
	traces, acceptedTerms := make([]MatchTrace, 0, len(ranked)+len(mc.rejected)), make(map[string]bool, len(ranked))
	for _, h := range ranked {
		key := strings.ToLower(h.Entry.Term)
		acceptedTerms[key] = true
		traces = append(traces, MatchTrace{
			Accepted: true, Token: h.MatchedToken, MatchedForm: mc.hitForms[key],
			Term: h.Entry.Term, MatchType: h.MatchType, Confidence: h.Confidence, Soft: h.Soft,
		})
	}
	for _, rej := range mc.rejected {
		if !acceptedTerms[strings.ToLower(rej.Term)] {
			traces = append(traces, rej)
		}
	}
	return ranked, traces
}

func layoutPunctCandidates(wsTok string) []string {
	if linguistics.HasLatin(wsTok) && !linguistics.HasCyrillic(wsTok) {
		base := strings.Trim(wsTok, "()«»!?")
		if base == "" {
			return nil
		}
		cands := []string{base}
		if len(base) >= 5 && base[0] == base[len(base)-1] && (base[0] == '"' || base[0] == '\'') {
			cands = append(cands, base[1:len(base)-1])
		}
		for cur, step := base, 0; step < 2 && len(cur) > 3 && strings.ContainsRune(".,;:!?", rune(cur[len(cur)-1])); step++ {
			cur = cur[:len(cur)-1]
			if !slices.Contains(cands, cur) {
				cands = append(cands, cur)
			}
		}
		return cands
	}
	c1 := strings.Trim(wsTok, "()\"«»!?:")
	if c2 := strings.TrimRight(c1, ".,;:"); c2 != c1 {
		return []string{c1, c2}
	}
	return []string{c1}
}

func entryPriorityTier(e lexicon.TermEntry) int {
	k := lexicon.EffectiveKind(e.Kind)
	if k == "phrase" {
		return 2
	}
	if e.Ref != "" || k == "ref" {
		return 0
	}
	return 1
}

func (m *Matcher) formIsAmbiguous(f string) bool {
	return f == "" || m.ambiguousForms.has(f) || utf8.RuneCountInString(f) <= 4
}

// FormatHintsWithEmitted formats compact advisory hints respecting maxChars (in runes).
func FormatHintsWithEmitted(hits []MatchHit, maxChars int) (string, []MatchHit) {
	if len(hits) == 0 {
		return "", nil
	}
	header := "englessias lexicon (advisory; current user prompt takes priority):"
	lines, total := []string{header}, utf8.RuneCountInString(header)
	var emitted []MatchHit
	for _, h := range hits {
		tag := ""
		if h.Soft {
			tag = " (check context)"
		}
		line := "- " + h.Entry.Term + tag + " — " + h.Entry.Meaning
		lineLen := utf8.RuneCountInString(line)
		if total+lineLen+1 > maxChars {
			break
		}
		if h.Entry.Ref != "" {
			withRef := line + " [" + h.Entry.Ref + "]"
			if refLen := utf8.RuneCountInString(withRef); total+refLen+1 <= maxChars {
				line, lineLen = withRef, refLen
			}
		}
		lines, total, emitted = append(lines, line), total+lineLen+1, append(emitted, h)
	}
	if len(emitted) == 0 {
		return "", nil
	}
	return strings.Join(lines, "\n"), emitted
}

// FormatHints returns formatted advisory hints respecting maxChars.
func FormatHints(hits []MatchHit, maxChars int) string {
	txt, _ := FormatHintsWithEmitted(hits, maxChars)
	return txt
}

// HasExactSingle exposes exact single-token membership (useful for regression tests).
func (m *Matcher) HasExactSingle(key string) bool { return m.exactSingle.has(key) }

// StripURLsAndPaths removes URLs, file paths, and common source-file names from text (used by audit).
func StripURLsAndPaths(text string) string {
	if strings.ContainsAny(text, "/\\:") {
		text = getEmbeddedURLRe().ReplaceAllString(text, " ")
	}
	var out []string
	for _, w := range strings.Fields(text) {
		low := strings.ToLower(strings.Trim(w, "()\"'`«»[]{}.,;:!?"))
		if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") && !strings.HasPrefix(low, "file://") && !strings.HasPrefix(low, "www.") && !isFilePathOrExt(low) {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

// stripURLsAndFSPaths strips URLs, unambiguous filesystem paths (including /Users/<name>/...),
// and source-file names while preserving short slash pairs like "ci/cd" or "docker/k8s".
func stripURLsAndFSPaths(text string) string {
	if !strings.ContainsAny(text, "/\\:.") {
		return text
	}
	if strings.ContainsAny(text, "/\\:") {
		text = getEmbeddedURLRe().ReplaceAllString(text, " ")
	}
	var out []string
	for _, w := range strings.Fields(text) {
		low := strings.ToLower(strings.Trim(w, "()\"'`«»[]{}.,;:!?"))
		if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "file://") || strings.HasPrefix(low, "www.") || isExplicitFSPath(low) {
			continue
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

func isExplicitFSPath(tok string) bool {
	if tok == "" {
		return false
	}
	if len(tok) >= 3 && ((tok[0] >= 'a' && tok[0] <= 'z') || (tok[0] >= 'A' && tok[0] <= 'Z')) && tok[1] == ':' && (tok[2] == '\\' || tok[2] == '/') {
		return true
	}
	if strings.ContainsAny(tok, "/\\") {
		norm := strings.ReplaceAll(tok, "\\", "/")
		if !strings.ContainsFunc(norm, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("/._-~:", r)
		}) {
			if strings.HasPrefix(norm, "/") || strings.HasPrefix(norm, "~/") || strings.HasPrefix(norm, "./") || strings.HasPrefix(norm, "../") {
				return len(norm) >= 2
			}
			parts := strings.Split(norm, "/")
			if len(parts) >= 3 && parts[len(parts)-1] != "" {
				return true
			}
			if len(parts) == 2 && parts[1] != "" {
				if dot := strings.LastIndexByte(parts[1], '.'); dot > 0 && dot < len(parts[1])-1 && fileExtensions[parts[1][dot+1:]] {
					return true
				}
			}
		}
	}
	if dot := strings.LastIndexByte(tok, '.'); dot > 0 && dot < len(tok)-1 {
		return fileExtensions[tok[dot+1:]]
	}
	return false
}

func isFilePathOrExt(tok string) bool {
	if tok == "" {
		return false
	}
	if len(tok) >= 3 && ((tok[0] >= 'a' && tok[0] <= 'z') || (tok[0] >= 'A' && tok[0] <= 'Z')) && tok[1] == ':' && (tok[2] == '\\' || tok[2] == '/') {
		return true
	}
	if strings.ContainsAny(tok, "/\\") {
		norm := strings.ReplaceAll(tok, "\\", "/")
		if parts := strings.Split(norm, "/"); len(parts) >= 2 && parts[len(parts)-1] != "" &&
			!strings.ContainsFunc(norm, func(r rune) bool {
				return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("/._-~:", r)
			}) {
			return true
		}
	}
	if dot := strings.LastIndexByte(tok, '.'); dot > 0 && dot < len(tok)-1 {
		return fileExtensions[tok[dot+1:]]
	}
	return false
}
