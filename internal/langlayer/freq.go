package langlayer

import (
	_ "embed"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"MyRreader/internal/reflection"
)

// Embedded Russian lemma frequency list and stopword list.
// Strictly used as a deterministic prefilter/ranker — contains zero translations.
//
//go:embed ru_freq.txt
var rawRuFreq string

//go:embed ru_stopwords.txt
var rawRuStopwords string

type freqTables struct {
	stopwords map[string]struct{}
	exactRank map[string]int
	stemRank  map[string]int
	total     int
}

var (
	freqOnce sync.Once
	tables   freqTables
)

func loadFreqTables() *freqTables {
	freqOnce.Do(func() {
		sw := make(map[string]struct{}, 512)
		for _, line := range strings.Split(rawRuStopwords, "\n") {
			w := NormalizeRU(line)
			if w != "" {
				sw[w] = struct{}{}
			}
		}

		exact := make(map[string]int, 4096)
		stems := make(map[string]int, 4096)
		rank := 0
		for _, line := range strings.Split(rawRuFreq, "\n") {
			w := NormalizeRU(line)
			if w == "" || strings.HasPrefix(w, "#") {
				continue
			}
			if _, exists := exact[w]; exists {
				continue
			}
			rank++
			exact[w] = rank
			stem := reflection.StemWord(w)
			if stem != "" {
				if prev, ok := stems[stem]; !ok || rank < prev {
					stems[stem] = rank
				}
			}
		}

		tables = freqTables{
			stopwords: sw,
			exactRank: exact,
			stemRank:  stems,
			total:     rank,
		}
	})
	return &tables
}

// NormalizeRU lowercases text, trims whitespace, and replaces 'ё' with 'е'.
func NormalizeRU(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		r = unicode.ToLower(r)
		if r == 'ё' {
			r = 'е'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// FreqListSize returns the number of unique embedded Russian frequency lemmas.
func FreqListSize() int {
	return loadFreqTables().total
}

// StopwordCount returns the number of embedded Russian stopwords.
func StopwordCount() int {
	return len(loadFreqTables().stopwords)
}

// IsStopword reports whether word is a Russian stopword/function word.
func IsStopword(word string) bool {
	norm := NormalizeRU(word)
	if norm == "" {
		return true
	}
	_, ok := loadFreqTables().stopwords[norm]
	return ok
}

// LookupFreqRank returns the 1-based frequency rank for a Russian word (exact or stemmed).
func LookupFreqRank(word string) (int, bool) {
	t := loadFreqTables()
	norm := NormalizeRU(word)
	if norm == "" {
		return 0, false
	}
	if rank, ok := t.exactRank[norm]; ok {
		return rank, true
	}
	stem := reflection.StemWord(norm)
	if stem != "" {
		if rank, ok := t.stemRank[stem]; ok {
			return rank, true
		}
	}
	return 0, false
}

// RankCandidate scores a candidate for i+1 selection (higher = better).
// Uses only frequency rank, word length, and word count — never any dictionary mapping.
func RankCandidate(normText string, wordCount int) (int, float64) {
	t := loadFreqTables()
	total := float64(maxInt(1, t.total))

	if wordCount <= 1 {
		rank, ok := LookupFreqRank(normText)
		if !ok {
			// Still allow uncommon concrete words at a lower priority than ranked lemmas.
			rLen := utf8.RuneCountInString(normText)
			if rLen >= 5 && rLen <= 12 {
				return 0, 22.0
			}
			return 0, 10.0
		}
		// Sweet spot for i+1 code-switching: common concrete vocabulary (rank 1..total).
		base := 100.0 * (1.0 - float64(rank-1)/(total*1.25))
		if base < 30.0 {
			base = 30.0
		}
		rLen := utf8.RuneCountInString(normText)
		if rLen >= 5 && rLen <= 11 {
			base += 8.0
		} else if rLen == 4 {
			base += 3.0
		}
		return rank, base
	}

	// Stage 2: 2-word pair score slightly below top single words so Stage 1 leads cleanly.
	parts := strings.Fields(normText)
	bestRank := 0
	rankedCount := 0
	scoreSum := 0.0
	for _, p := range parts {
		if r, ok := LookupFreqRank(p); ok {
			rankedCount++
			if bestRank == 0 || r < bestRank {
				bestRank = r
			}
			s := 80.0 * (1.0 - float64(r-1)/(total*1.25))
			if s < 24.0 {
				s = 24.0
			}
			scoreSum += s
		}
	}
	if rankedCount == 0 {
		return 0, 0
	}
	avg := scoreSum / float64(rankedCount)
	if rankedCount == 2 {
		avg += 6.0
	}
	// Keep 2-word chunks competitive yet below highest-value single words.
	if avg > 88.0 {
		avg = 88.0
	}
	return bestRank, avg
}

func isCyrillicLetter(r rune) bool {
	return (r >= 'а' && r <= 'я') || (r >= 'А' && r <= 'Я') || r == 'ё' || r == 'Ё'
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
