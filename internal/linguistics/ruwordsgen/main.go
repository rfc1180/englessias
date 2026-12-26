// ruwordsgen packs everyday Russian word forms into internal/linguistics/ruwords.bin.
//
// Reproducible MIT build from public datasets:
//
//	curl -fsSL https://raw.githubusercontent.com/danakt/russian-words/master/russian.txt | iconv -f windows-1251 -t utf-8 > russian.txt
//	curl -fsSL https://raw.githubusercontent.com/hermitdave/FrequencyWords/master/content/2018/ru/ru_full.txt > ru_full.txt
//	go run ./internal/linguistics/ruwordsgen --dict russian.txt --freq ru_full.txt --min-freq 5
//
// Or from any UTF-8 one-word-per-line list on stdin:
//
//	go run ./internal/linguistics/ruwordsgen < words.txt
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rfc1180/englessias/internal/linguistics"
)

func isPureRuWord(w string) bool {
	rl := utf8.RuneCountInString(w)
	if rl < 4 || rl > 24 {
		return false
	}
	for _, r := range w {
		if r < 'а' || r > 'я' {
			return false
		}
	}
	return true
}

func readLines(path string, fn func(line string)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		fn(sc.Text())
	}
	return sc.Err()
}

func main() {
	dictPath := flag.String("dict", "", "Path to UTF-8 Russian morphological word list (one word per line)")
	freqPath := flag.String("freq", "", "Optional frequency list ('word count' per line) to intersect with --dict")
	minFreq := flag.Int("min-freq", 5, "Minimum frequency when --freq is supplied")
	outPath := flag.String("out", "internal/linguistics/ruwords.bin", "Output Bloom filter path")
	flag.Parse()

	words := map[string]bool{}
	if *dictPath != "" {
		dictSet := map[string]bool{}
		if err := readLines(*dictPath, func(line string) {
			if w := linguistics.NormalizeText(strings.TrimSpace(line)); isPureRuWord(w) {
				dictSet[w] = true
			}
		}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if *freqPath != "" {
			if err := readLines(*freqPath, func(line string) {
				fields := strings.Fields(line)
				if len(fields) < 2 {
					return
				}
				w := linguistics.NormalizeText(fields[0])
				if !dictSet[w] {
					return
				}
				if c, err := strconv.Atoi(fields[1]); err == nil && c >= *minFreq {
					words[w] = true
				}
			}); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
		} else {
			words = dictSet
		}
	} else {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			if w := linguistics.NormalizeText(strings.TrimSpace(sc.Text())); isPureRuWord(w) {
				words[w] = true
			}
		}
	}

	if flag.NArg() > 0 && flag.Arg(0) == "expand" {
		for w := range words {
			fmt.Println(w)
			for _, f := range linguistics.RuNameForms(w) {
				if !words[f] && isPureRuWord(f) {
					fmt.Println(f)
				}
			}
		}
		return
	}
	if len(words) == 0 {
		fmt.Fprintln(os.Stderr, "ruwordsgen: no words supplied")
		os.Exit(1)
	}
	buf := make([]byte, len(words)*10/8+1)
	for w := range words {
		linguistics.RuWordBits(w, len(buf), func(i int, mask byte) { buf[i] |= mask })
	}
	if err := os.WriteFile(*outPath, buf, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(len(words), "words,", len(buf), "bytes")
}
