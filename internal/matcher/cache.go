package matcher

import (
	"encoding/binary"
	"os"
	"slices"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/lexicon"
)

const (
	matcherCacheMagic = "ENGM"
	// Bump on any change to declension, stemming, or cache layout.
	matcherCacheVersion = 12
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

// ---- Compact deduplicated string-pool binary codec (stdlib only) ----

type strPoolBuilder struct {
	ids  map[string]uint32
	list []string
	size int
}

func newStrPoolBuilder() *strPoolBuilder {
	return &strPoolBuilder{
		ids:  map[string]uint32{"": 0},
		list: []string{""},
	}
}

func (p *strPoolBuilder) intern(s string) uint32 {
	if id, ok := p.ids[s]; ok {
		return id
	}
	id := uint32(len(p.list))
	p.ids[s] = id
	p.list = append(p.list, s)
	p.size += len(s)
	return id
}

type binWriter struct{ buf []byte }

func (w *binWriter) u8(v byte)    { w.buf = append(w.buf, v) }
func (w *binWriter) u32(v uint32) { w.buf = binary.LittleEndian.AppendUint32(w.buf, v) }
func (w *binWriter) i32(v int32)  { w.u32(uint32(v)) }
func (w *binWriter) i64(v int64)  { w.buf = binary.LittleEndian.AppendUint64(w.buf, uint64(v)) }

func (w *binWriter) strIDs(ss []string, p *strPoolBuilder) {
	w.u32(uint32(len(ss)))
	for _, s := range ss {
		w.u32(p.intern(s))
	}
}

type binReader struct {
	b    []byte
	pos  int
	ok   bool
	strs []string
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

func (r *binReader) strRef() string {
	id := int(r.u32())
	if !r.ok || id < 0 || id >= len(r.strs) {
		r.ok = false
		return ""
	}
	return r.strs[id]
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
		out[i] = r.strRef()
	}
	return out
}

func saveCachedMatcher(cachePath string, m *Matcher, lexSize, lexMtimeNano int64) error {
	pool := newStrPoolBuilder()
	body := &binWriter{buf: make([]byte, 0, 256*1024)}

	body.strIDs(m.languages, pool)
	body.i32(int32(m.maxFormLen))

	// Entries
	body.u32(uint32(len(m.entries)))
	for _, e := range m.entries {
		body.u32(pool.intern(e.Term))
		body.u32(pool.intern(e.Meaning))
		body.strIDs(e.Aliases, pool)
		body.strIDs(e.When, pool)
		body.strIDs(e.NotWhen, pool)
		body.u32(pool.intern(e.Ref))
		body.u32(pool.intern(e.Kind))
		body.u32(pool.intern(e.Lang))
		body.u32(pool.intern(e.Notes))
		body.u32(pool.intern(e.Source))
	}

	writeEntryTable := func(t entryTable) {
		body.u32(uint32(len(t.keys)))
		body.u32(uint32(len(t.vals)))
		for _, k := range t.keys {
			body.u32(pool.intern(k))
		}
		if len(t.keys) > 0 {
			for _, off := range t.offsets {
				body.u32(off)
			}
		}
		for _, idx := range t.vals {
			body.i32(idx)
		}
	}

	writeFormTable := func(t formTable) {
		body.u32(uint32(len(t.keys)))
		body.u32(uint32(len(t.vals)))
		for _, k := range t.keys {
			body.u32(pool.intern(k))
		}
		if len(t.keys) > 0 {
			for _, off := range t.offsets {
				body.u32(off)
			}
		}
		for _, fe := range t.vals {
			body.u32(pool.intern(fe.origForm))
			body.i32(fe.entryIdx)
		}
	}

	writeEntryTable(m.exactSingle)
	writeEntryTable(m.exactPhrase)
	writeFormTable(m.stemIndex)
	writeFormTable(m.shortRuStemIndex)
	writeFormTable(m.stemmedPhrase)
	writeFormTable(m.joinedPhrase)
	writeFormTable(m.ruNameForms)

	// Phonetic table
	body.u32(uint32(len(m.phonetic.keys)))
	body.u32(uint32(len(m.phonetic.vals)))
	for _, k := range m.phonetic.keys {
		body.u32(pool.intern(k))
	}
	if len(m.phonetic.keys) > 0 {
		for _, off := range m.phonetic.offsets {
			body.u32(off)
		}
	}
	for _, pe := range m.phonetic.vals {
		body.u32(pool.intern(pe.origForm))
		var flags byte
		if pe.hasLat {
			flags |= 1
		}
		if pe.hasCyr {
			flags |= 2
		}
		body.u8(flags)
		body.i32(pe.entryIdx)
	}

	// Single forms
	body.u32(uint32(len(m.allSingleForms)))
	for _, sf := range m.allSingleForms {
		body.u32(pool.intern(sf.form))
		body.u32(pool.intern(sf.skel))
		body.i32(int32(sf.runeLen))
		body.i32(int32(sf.firstR))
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
		body.u8(flags)
		body.i64(int64(sf.charMask))
		body.i32(sf.entryIdx)
	}

	body.strIDs(m.ambiguousForms.keys, pool)
	body.strIDs(m.entryHasAmbiguous.keys, pool)
	body.strIDs(m.phraseFirstWords.keys, pool)

	// Assemble final file: header + string pool + body.
	headerCap := 32 + len(pool.list)*4 + pool.size + len(body.buf)
	out := &binWriter{buf: make([]byte, 0, headerCap)}
	out.buf = append(out.buf, matcherCacheMagic...)
	out.u32(matcherCacheVersion)
	out.i64(lexSize)
	out.i64(lexMtimeNano)
	out.u32(uint32(len(pool.list)))
	out.u32(uint32(pool.size))
	for _, s := range pool.list {
		out.u32(uint32(len(s)))
	}
	for _, s := range pool.list {
		out.buf = append(out.buf, s...)
	}
	out.buf = append(out.buf, body.buf...)

	return config.AtomicWriteFile(cachePath, out.buf, 0o600)
}

func loadCachedMatcher(cachePath string, lexSize, lexMtimeNano int64, languages []string) (*Matcher, bool) {
	raw, err := os.ReadFile(cachePath)
	if err != nil || len(raw) < 32 || string(raw[:4]) != matcherCacheMagic {
		return nil, false
	}
	r := newBinReader(raw[4:])
	if r.u32() != matcherCacheVersion || r.i64() != lexSize || r.i64() != lexMtimeNano {
		return nil, false
	}

	// Read deduplicated string pool in one contiguous string allocation (zero per-string heap allocs).
	nStrs := int(r.u32())
	poolBytes := int(r.u32())
	if !r.ok || nStrs < 1 || nStrs > 2_000_000 || poolBytes < 0 || !r.need(nStrs*4+poolBytes) {
		return nil, false
	}
	lensStart := r.pos
	r.pos += nStrs * 4
	poolStr := string(r.b[r.pos : r.pos+poolBytes])
	r.pos += poolBytes

	strs := make([]string, nStrs)
	off := 0
	for i := 0; i < nStrs; i++ {
		ln := int(binary.LittleEndian.Uint32(r.b[lensStart+i*4:]))
		if ln < 0 || off+ln > poolBytes {
			return nil, false
		}
		strs[i] = poolStr[off : off+ln]
		off += ln
	}
	if off != poolBytes {
		return nil, false
	}
	r.strs = strs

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
			Term:    r.strRef(),
			Meaning: r.strRef(),
			Aliases: r.strSlice(),
			When:    r.strSlice(),
			NotWhen: r.strSlice(),
			Ref:     r.strRef(),
			Kind:    r.strRef(),
			Lang:    r.strRef(),
			Notes:   r.strRef(),
			Source:  r.strRef(),
		}
	}
	if !r.ok {
		return nil, false
	}
	validIdx := func(idx int32) bool { return idx >= 0 && int(idx) < nEntries }

	readOffsets := func(nKeys, nVals int) []uint32 {
		if nKeys == 0 {
			return nil
		}
		if !r.need((nKeys + 1) * 4) {
			return nil
		}
		offs := make([]uint32, nKeys+1)
		var prev uint32
		for i := range offs {
			v := binary.LittleEndian.Uint32(r.b[r.pos:])
			r.pos += 4
			if v < prev || int(v) > nVals {
				r.ok = false
				return nil
			}
			offs[i] = v
			prev = v
		}
		if int(offs[nKeys]) != nVals {
			r.ok = false
			return nil
		}
		return offs
	}

	readEntryTable := func() entryTable {
		nKeys := int(r.u32())
		nVals := int(r.u32())
		if !r.ok || nKeys < 0 || nKeys > 1_000_000 || nVals < 0 || nVals > 4_000_000 {
			r.ok = false
			return entryTable{}
		}
		if nKeys == 0 && nVals == 0 {
			return entryTable{}
		}
		keys := make([]string, nKeys)
		for i := range keys {
			keys[i] = r.strRef()
		}
		offs := readOffsets(nKeys, nVals)
		if !r.ok || !r.need(nVals*4) {
			r.ok = false
			return entryTable{}
		}
		vals := make([]int32, nVals)
		for i := range vals {
			idx := int32(binary.LittleEndian.Uint32(r.b[r.pos:]))
			r.pos += 4
			if !validIdx(idx) {
				r.ok = false
				return entryTable{}
			}
			vals[i] = idx
		}
		return entryTable{keys: keys, offsets: offs, vals: vals}
	}

	readFormTable := func() formTable {
		nKeys := int(r.u32())
		nVals := int(r.u32())
		if !r.ok || nKeys < 0 || nKeys > 1_000_000 || nVals < 0 || nVals > 4_000_000 {
			r.ok = false
			return formTable{}
		}
		if nKeys == 0 && nVals == 0 {
			return formTable{}
		}
		keys := make([]string, nKeys)
		for i := range keys {
			keys[i] = r.strRef()
		}
		offs := readOffsets(nKeys, nVals)
		if !r.ok || !r.need(nVals*8) {
			r.ok = false
			return formTable{}
		}
		vals := make([]formRef, nVals)
		for i := range vals {
			f := r.strRef()
			idx := r.i32()
			if !r.ok || !validIdx(idx) {
				r.ok = false
				return formTable{}
			}
			vals[i] = formRef{origForm: f, entryIdx: idx}
		}
		return formTable{keys: keys, offsets: offs, vals: vals}
	}

	m := &Matcher{
		hasEntries:       nEntries > 0,
		languages:        langs,
		entries:          entries,
		maxFormLen:       maxFormLen,
		exactSingle:      readEntryTable(),
		exactPhrase:      readEntryTable(),
		stemIndex:        readFormTable(),
		shortRuStemIndex: readFormTable(),
		stemmedPhrase:    readFormTable(),
		joinedPhrase:     readFormTable(),
		ruNameForms:      readFormTable(),
	}
	if !r.ok {
		return nil, false
	}

	// Phonetic table
	nPhonKeys := int(r.u32())
	nPhonVals := int(r.u32())
	if !r.ok || nPhonKeys < 0 || nPhonKeys > 1_000_000 || nPhonVals < 0 || nPhonVals > 4_000_000 {
		return nil, false
	}
	if nPhonKeys > 0 {
		pKeys := make([]string, nPhonKeys)
		for i := range pKeys {
			pKeys[i] = r.strRef()
		}
		pOffs := readOffsets(nPhonKeys, nPhonVals)
		if !r.ok || !r.need(nPhonVals*9) {
			return nil, false
		}
		pVals := make([]phoneticRef, nPhonVals)
		for i := range pVals {
			f := r.strRef()
			flags := r.u8()
			idx := r.i32()
			if !r.ok || !validIdx(idx) {
				return nil, false
			}
			pVals[i] = phoneticRef{origForm: f, hasLat: flags&1 != 0, hasCyr: flags&2 != 0, entryIdx: idx}
		}
		m.phonetic = phoneticTable{keys: pKeys, offsets: pOffs, vals: pVals}
	}

	// Single forms
	nSF := int(r.u32())
	if !r.ok || nSF < 0 || nSF > 1_000_000 {
		return nil, false
	}
	m.allSingleForms = make([]singleFormInfo, nSF)
	for i := 0; i < nSF; i++ {
		form := r.strRef()
		skel := r.strRef()
		rlen := int(r.i32())
		firstR := rune(r.i32())
		flags := r.u8()
		cmask := uint64(r.i64())
		idx := r.i32()
		if !r.ok || !validIdx(idx) {
			return nil, false
		}
		m.allSingleForms[i] = singleFormInfo{
			form: form, skel: skel, runeLen: rlen, firstR: firstR,
			hasLat: flags&1 != 0, hasCyr: flags&2 != 0, isCommon: flags&4 != 0,
			charMask: cmask, entryIdx: idx,
		}
	}

	m.ambiguousForms = sortedSet{keys: r.strSlice()}
	m.entryHasAmbiguous = sortedSet{keys: r.strSlice()}
	m.phraseFirstWords = sortedSet{keys: r.strSlice()}
	if !r.ok || r.pos != len(r.b) {
		return nil, false
	}
	return m, true
}
