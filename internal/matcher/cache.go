package matcher

import (
	"encoding/binary"
	"os"
	"slices"
	"strings"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/lexicon"
)

const (
	matcherCacheMagic   = "ENGM"
	matcherCacheVersion = 5
)

// LoadOrBuild loads a pre-indexed Matcher from cachePath when lexPath's
// size, mtime, and languages match; otherwise it loads entries, builds the
// index, and best-effort persists the cache atomically with 0600 permissions.
func LoadOrBuild(
	lexPath string,
	cachePath string,
	languages []string,
	loadEntries func() ([]lexicon.TermEntry, error),
) *Matcher {
	if len(languages) == 0 {
		languages = []string{"ru", "en"}
	}
	info, statErr := os.Stat(lexPath)
	if statErr == nil && cachePath != "" {
		if m, ok := loadCachedMatcher(cachePath, info.Size(), info.ModTime().UnixNano(), languages); ok {
			return m
		}
	}
	entries, _ := loadEntries()
	m := New(entries, languages)
	if statErr == nil && cachePath != "" && len(entries) > 0 {
		_ = saveCachedMatcher(cachePath, m, info.Size(), info.ModTime().UnixNano())
	}
	return m
}

// ---- Zero-reflection binary codec (stdlib only) ----

type binWriter struct{ buf []byte }

func (w *binWriter) u8(v byte)          { w.buf = append(w.buf, v) }
func (w *binWriter) bool(v bool)        { if v { w.u8(1) } else { w.u8(0) } }
func (w *binWriter) u32(v uint32)       { w.buf = binary.LittleEndian.AppendUint32(w.buf, v) }
func (w *binWriter) i32(v int32)        { w.u32(uint32(v)) }
func (w *binWriter) i64(v int64)        { w.buf = binary.LittleEndian.AppendUint64(w.buf, uint64(v)) }
func (w *binWriter) str(s string)       { w.u32(uint32(len(s))); w.buf = append(w.buf, s...) }
func (w *binWriter) strSlice(ss []string) {
	w.u32(uint32(len(ss)))
	for _, s := range ss {
		w.str(s)
	}
}
func (w *binWriter) strSet(m map[string]bool) {
	w.u32(uint32(len(m)))
	for k := range m {
		w.str(k)
	}
}

type binReader struct {
	b   []byte
	pos int
	ok  bool
}

func newBinReader(b []byte) *binReader { return &binReader{b: b, ok: true} }

func (r *binReader) need(n int) bool {
	if !r.ok || n < 0 || r.pos+n > len(r.b) {
		r.ok = false
		return false
	}
	return true
}
func (r *binReader) u8() byte {
	if !r.need(1) {
		return 0
	}
	v := r.b[r.pos]
	r.pos++
	return v
}
func (r *binReader) bool() bool { return r.u8() != 0 }
func (r *binReader) u32() uint32 {
	if !r.need(4) {
		return 0
	}
	v := binary.LittleEndian.Uint32(r.b[r.pos:])
	r.pos += 4
	return v
}
func (r *binReader) i32() int32 { return int32(r.u32()) }
func (r *binReader) i64() int64 {
	if !r.need(8) {
		return 0
	}
	v := int64(binary.LittleEndian.Uint64(r.b[r.pos:]))
	r.pos += 8
	return v
}
func (r *binReader) str() string {
	n := int(r.u32())
	if !r.need(n) {
		return ""
	}
	s := string(r.b[r.pos : r.pos+n])
	r.pos += n
	return s
}
func (r *binReader) strSlice() []string {
	n := int(r.u32())
	if !r.ok || n < 0 || n > 1_000_000 {
		r.ok = false
		return nil
	}
	if n == 0 {
		return nil
	}
	out := make([]string, n)
	for i := range out {
		out[i] = r.str()
	}
	return out
}
func (r *binReader) strSet() map[string]bool {
	n := int(r.u32())
	if !r.ok || n < 0 || n > 1_000_000 {
		r.ok = false
		return nil
	}
	out := make(map[string]bool, n)
	for i := 0; i < n; i++ {
		out[r.str()] = true
	}
	return out
}

func saveCachedMatcher(cachePath string, m *Matcher, lexSize, lexMtimeNano int64) error {
	idxByTerm := make(map[string]int32, len(m.entries))
	for i, e := range m.entries {
		idxByTerm[strings.ToLower(e.Term)] = int32(i)
	}
	lookup := func(e lexicon.TermEntry) int32 {
		if idx, ok := idxByTerm[strings.ToLower(e.Term)]; ok {
			return idx
		}
		return -1
	}

	w := &binWriter{buf: make([]byte, 0, 256*1024)}
	w.buf = append(w.buf, matcherCacheMagic...)
	w.u32(matcherCacheVersion)
	w.i64(lexSize)
	w.i64(lexMtimeNano)
	w.strSlice(m.languages)
	w.i32(int32(m.maxFormLen))

	// Entries
	w.u32(uint32(len(m.entries)))
	for _, e := range m.entries {
		w.str(e.Term)
		w.str(e.Meaning)
		w.strSlice(e.Aliases)
		w.strSlice(e.When)
		w.strSlice(e.NotWhen)
		w.str(e.Ref)
		w.str(e.Kind)
		w.str(e.Lang)
		w.str(e.Notes)
		w.str(e.Source)
	}

	writeEntryMap := func(src map[string][]lexicon.TermEntry) {
		w.u32(uint32(len(src)))
		for k, list := range src {
			w.str(k)
			w.u32(uint32(len(list)))
			for _, e := range list {
				w.i32(lookup(e))
			}
		}
	}
	writeFormMap := func(src map[string][]formEntry) {
		w.u32(uint32(len(src)))
		for k, list := range src {
			w.str(k)
			w.u32(uint32(len(list)))
			for _, fe := range list {
				w.str(fe.origForm)
				w.i32(lookup(fe.entry))
			}
		}
	}

	writeEntryMap(m.exactSingle)
	writeEntryMap(m.exactPhrase)
	writeFormMap(m.stemIndex)
	writeFormMap(m.shortRuStemIndex)
	writeFormMap(m.stemmedPhrase)
	writeFormMap(m.joinedPhrase)

	// Phonetic
	w.u32(uint32(len(m.phonetic)))
	for k, list := range m.phonetic {
		w.str(k)
		w.u32(uint32(len(list)))
		for _, pe := range list {
			w.str(pe.origForm)
			var flags byte
			if pe.hasLat {
				flags |= 1
			}
			if pe.hasCyr {
				flags |= 2
			}
			w.u8(flags)
			w.i32(lookup(pe.entry))
		}
	}

	// Single forms
	w.u32(uint32(len(m.allSingleForms)))
	for _, sf := range m.allSingleForms {
		w.str(sf.form)
		w.str(sf.skel)
		w.i32(int32(sf.runeLen))
		w.i32(int32(sf.firstR))
		var flags byte
		if sf.hasLat {
			flags |= 1
		}
		if sf.hasCyr {
			flags |= 2
		}
		if sf.isCommon {
			flags |= 4
		}
		w.u8(flags)
		w.i32(lookup(sf.entry))
	}

	w.strSet(m.ambiguousForms)
	w.strSet(m.entryHasAmbiguous)
	w.strSet(m.phraseFirstWords)

	return config.AtomicWriteFile(cachePath, w.buf, 0o600)
}

func loadCachedMatcher(cachePath string, lexSize, lexMtimeNano int64, languages []string) (*Matcher, bool) {
	raw, err := os.ReadFile(cachePath)
	if err != nil || len(raw) < 24 || string(raw[:4]) != matcherCacheMagic {
		return nil, false
	}
	r := newBinReader(raw[4:])
	if r.u32() != matcherCacheVersion || r.i64() != lexSize || r.i64() != lexMtimeNano {
		return nil, false
	}
	langs := r.strSlice()
	if !r.ok || !slices.Equal(langs, languages) {
		return nil, false
	}
	maxFormLen := int(r.i32())

	nEntries := int(r.u32())
	if !r.ok || nEntries < 0 || nEntries > 1_000_000 {
		return nil, false
	}
	entries := make([]lexicon.TermEntry, nEntries)
	for i := range entries {
		entries[i] = lexicon.TermEntry{
			Term:    r.str(),
			Meaning: r.str(),
			Aliases: r.strSlice(),
			When:    r.strSlice(),
			NotWhen: r.strSlice(),
			Ref:     r.str(),
			Kind:    r.str(),
			Lang:    r.str(),
			Notes:   r.str(),
			Source:  r.str(),
		}
	}
	if !r.ok {
		return nil, false
	}
	validIdx := func(idx int32) bool { return idx >= 0 && int(idx) < nEntries }

	readEntryMap := func() map[string][]lexicon.TermEntry {
		n := int(r.u32())
		if !r.ok || n < 0 || n > 1_000_000 {
			r.ok = false
			return nil
		}
		dst := make(map[string][]lexicon.TermEntry, n)
		for i := 0; i < n; i++ {
			k := r.str()
			c := int(r.u32())
			if !r.ok || c < 0 || c > 10_000 {
				r.ok = false
				return nil
			}
			out := make([]lexicon.TermEntry, 0, c)
			for j := 0; j < c; j++ {
				if idx := r.i32(); validIdx(idx) {
					out = append(out, entries[idx])
				} else {
					r.ok = false
					return nil
				}
			}
			dst[k] = out
		}
		return dst
	}
	readFormMap := func() map[string][]formEntry {
		n := int(r.u32())
		if !r.ok || n < 0 || n > 1_000_000 {
			r.ok = false
			return nil
		}
		dst := make(map[string][]formEntry, n)
		for i := 0; i < n; i++ {
			k := r.str()
			c := int(r.u32())
			if !r.ok || c < 0 || c > 10_000 {
				r.ok = false
				return nil
			}
			out := make([]formEntry, 0, c)
			for j := 0; j < c; j++ {
				f := r.str()
				if idx := r.i32(); validIdx(idx) {
					out = append(out, formEntry{origForm: f, entry: entries[idx]})
				} else {
					r.ok = false
					return nil
				}
			}
			dst[k] = out
		}
		return dst
	}

	m := &Matcher{
		hasEntries:       nEntries > 0,
		languages:        langs,
		entries:          entries,
		maxFormLen:       maxFormLen,
		exactSingle:      readEntryMap(),
		exactPhrase:      readEntryMap(),
		stemIndex:        readFormMap(),
		shortRuStemIndex: readFormMap(),
		stemmedPhrase:    readFormMap(),
		joinedPhrase:     readFormMap(),
	}
	if !r.ok {
		return nil, false
	}

	// Phonetic
	nPhon := int(r.u32())
	if !r.ok || nPhon < 0 || nPhon > 1_000_000 {
		return nil, false
	}
	m.phonetic = make(map[string][]phoneticEntry, nPhon)
	for i := 0; i < nPhon; i++ {
		k := r.str()
		c := int(r.u32())
		if !r.ok || c < 0 || c > 10_000 {
			return nil, false
		}
		out := make([]phoneticEntry, 0, c)
		for j := 0; j < c; j++ {
			f := r.str()
			flags := r.u8()
			idx := r.i32()
			if !validIdx(idx) {
				return nil, false
			}
			out = append(out, phoneticEntry{origForm: f, hasLat: flags&1 != 0, hasCyr: flags&2 != 0, entry: entries[idx]})
		}
		m.phonetic[k] = out
	}

	// Single forms
	nSF := int(r.u32())
	if !r.ok || nSF < 0 || nSF > 1_000_000 {
		return nil, false
	}
	m.allSingleForms = make([]singleFormInfo, nSF)
	for i := 0; i < nSF; i++ {
		form := r.str()
		skel := r.str()
		rlen := int(r.i32())
		firstR := rune(r.i32())
		flags := r.u8()
		idx := r.i32()
		if !validIdx(idx) {
			return nil, false
		}
		cset, _, _ := runeProfile(form)
		m.allSingleForms[i] = singleFormInfo{
			form: form, skel: skel, runeLen: rlen, firstR: firstR,
			hasLat: flags&1 != 0, hasCyr: flags&2 != 0, isCommon: flags&4 != 0,
			charSet: cset, entry: entries[idx],
		}
	}

	m.ambiguousForms = r.strSet()
	m.entryHasAmbiguous = r.strSet()
	m.phraseFirstWords = r.strSet()
	if !r.ok || r.pos != len(r.b) {
		return nil, false
	}
	return m, true
}
