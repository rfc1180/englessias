package linguistics

import (
	_ "embed"
	"hash/fnv"
	"unicode/utf8"
)

// ruwords.bin is a ~1% false-positive Bloom filter of everyday inflected Russian word forms
// (>=4 lowercase Cyrillic letters, ё normalized to е). It stores no plaintext word list.
//
// Provenance & license: built from the intersection of two MIT-licensed public datasets:
//   - danakt/russian-words (russian.txt, MIT) — inflected Russian morphological word forms
//   - hermitdave/FrequencyWords (content/2018/ru/ru_full.txt, MIT, frequency >= 5)
//
// Rebuild reproducibly with:
//   go run ./internal/linguistics/ruwordsgen --dict russian.txt --freq ru_full.txt --min-freq 5
// or from a plain one-word-per-line list on stdin:
//   go run ./internal/linguistics/ruwordsgen < words.txt
//
//go:embed ruwords.bin
var ruWordsBloom []byte

const RuWordsHashes = 7

// RuWordBits calls yield with the filter bit positions of word for a filter of size bytes.
func RuWordBits(word string, size int, yield func(byteIdx int, mask byte)) {
	h := fnv.New64a()
	h.Write([]byte(word))
	sum := h.Sum64()
	a, b := uint32(sum), uint32(sum>>32)|1
	for i := uint32(0); i < RuWordsHashes; i++ {
		bit := uint64(a+i*b) % (uint64(size) * 8)
		yield(int(bit/8), 1<<(bit%8))
	}
}

// IsRussianWord reports whether word is an ordinary Russian word form and so cannot be a misspelt name.
func IsRussianWord(word string) bool {
	if len(ruWordsBloom) == 0 || utf8.RuneCountInString(word) < 4 || !isPureRuLetters(word) {
		return false
	}
	found := true
	RuWordBits(word, len(ruWordsBloom), func(i int, mask byte) { found = found && ruWordsBloom[i]&mask != 0 })
	return found
}
