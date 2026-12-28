package hyphen

import (
	"strings"
	"sync"
	"unicode"
)

const (
	// SoftHyphenRune is Unicode U+00AD SOFT HYPHEN.
	SoftHyphenRune = '\u00AD'
	// SoftHyphenEntity is the HTML character entity for soft hyphen.
	SoftHyphenEntity = "&shy;"
)

const (
	defaultLeftMin  = 2
	defaultRightMin = 2
	trieAlphaSize   = 33 // 0 = '.', 1..32 = 'а'..'я'
)

type trieNode struct {
	children [trieAlphaSize]*trieNode
	weights  []int
}

// Hyphenator implements Knuth-Liang hyphenation for Russian Cyrillic text.
type Hyphenator struct {
	root     *trieNode
	leftMin  int
	rightMin int
}

var (
	ruOnce sync.Once
	ruInst *Hyphenator
)

// Russian returns the shared default Russian Knuth-Liang hyphenator.
func Russian() *Hyphenator {
	ruOnce.Do(func() {
		ruInst = NewRussianHyphenator()
	})
	return ruInst
}

// NewRussianHyphenator builds a Knuth-Liang hyphenator preloaded with Russian patterns.
func NewRussianHyphenator() *Hyphenator {
	h := &Hyphenator{
		root:     &trieNode{},
		leftMin:  defaultLeftMin,
		rightMin: defaultRightMin,
	}
	for _, p := range buildRussianPatterns() {
		h.addPattern(p)
	}
	return h
}

func charToIndex(r rune) int {
	if r == '.' {
		return 0
	}
	if r == 'ё' {
		r = 'е'
	}
	if r >= 'а' && r <= 'я' {
		return int(r-'а') + 1
	}
	return -1
}

func (h *Hyphenator) addPattern(pat string) {
	var chars []rune
	var weights []int
	expectDigit := true

	for _, r := range pat {
		if r >= '0' && r <= '9' {
			w := int(r - '0')
			if expectDigit {
				weights = append(weights, w)
				expectDigit = false
			} else if len(weights) > 0 {
				weights[len(weights)-1] = w
			}
			continue
		}
		if expectDigit {
			weights = append(weights, 0)
		}
		chars = append(chars, r)
		expectDigit = true
	}
	if expectDigit {
		weights = append(weights, 0)
	}
	if len(chars) == 0 {
		return
	}

	cur := h.root
	for _, ch := range chars {
		idx := charToIndex(ch)
		if idx < 0 {
			return
		}
		if cur.children[idx] == nil {
			cur.children[idx] = &trieNode{}
		}
		cur = cur.children[idx]
	}
	cur.weights = weights
}

// BreakPositions returns valid 1-based rune indices inside a Cyrillic word where a hyphen may be placed.
func (h *Hyphenator) BreakPositions(word []rune) []int {
	return h.breakPositions(word, nil)
}

func (h *Hyphenator) breakPositions(word []rune, dst []int) []int {
	n := len(word)
	if n < h.leftMin+h.rightMin {
		return dst[:0]
	}

	var wrappedStack [66]int
	var pointsStack [65]int
	var wrapped []int
	var points []int
	if n+2 <= len(wrappedStack) {
		wrapped = wrappedStack[:n+2]
		points = pointsStack[:n+1]
	} else {
		wrapped = make([]int, n+2)
		points = make([]int, n+1)
	}

	// Build wrapped normalized runes: "." + lower(word) + "."
	wrapped[0] = 0 // '.'
	for i, r := range word {
		idx := charToIndex(unicode.ToLower(r))
		if idx <= 0 {
			return dst[:0]
		}
		wrapped[i+1] = idx
	}
	wrapped[n+1] = 0 // '.'

	wLen := len(wrapped)
	for i := 0; i < wLen; i++ {
		cur := h.root
		for j := i; j < wLen; j++ {
			cur = cur.children[wrapped[j]]
			if cur == nil {
				break
			}
			if cur.weights != nil {
				// Pattern matched wrapped[i : j+1], weights has len (j-i+1)+1
				for k, w := range cur.weights {
					posInWord := i + k - 1
					if posInWord >= 1 && posInWord <= n-1 && w > points[posInWord] {
						points[posInWord] = w
					}
				}
			}
		}
	}

	// Collect candidate odd break points respecting leftMin, rightMin,
	// and Russian orthography invariant: every syllable segment must contain a vowel.
	breaks := dst[:0]
	maxPos := n - h.rightMin
	lastBreak := 0
	for pos := h.leftMin; pos <= maxPos; pos++ {
		if points[pos]%2 == 1 {
			if hasRussianVowel(word[lastBreak:pos]) && hasRussianVowel(word[pos:]) {
				breaks = append(breaks, pos)
				lastBreak = pos
			}
		}
	}
	if len(breaks) == 0 {
		return nil
	}
	return breaks
}

// HyphenateWord inserts marker between valid hyphenation positions of a single Cyrillic word.
func (h *Hyphenator) HyphenateWord(word string, marker string) string {
	var runesStack [64]rune
	var byteEndsStack [65]int
	runes := runesStack[:0]
	byteEnds := byteEndsStack[:0]

	for i, r := range word {
		runes = append(runes, r)
		byteEnds = append(byteEnds, i)
	}
	byteEnds = append(byteEnds, len(word))

	var breaksStack [32]int
	breaks := h.breakPositions(runes, breaksStack[:0])
	if len(breaks) == 0 {
		return word
	}

	var sb strings.Builder
	sb.Grow(len(word) + len(breaks)*len(marker))
	prev := 0
	for _, b := range breaks {
		sb.WriteString(word[byteEnds[prev]:byteEnds[b]])
		sb.WriteString(marker)
		prev = b
	}
	sb.WriteString(word[byteEnds[prev]:])
	return sb.String()
}

// HyphenateText scans plain text, finds contiguous Russian Cyrillic letter sequences,
// and inserts marker at valid Knuth-Liang break points while leaving punctuation, spaces,
// digits, and Latin text untouched.
func (h *Hyphenator) HyphenateText(text string, marker string) string {
	if text == "" {
		return text
	}
	// Strip any pre-existing soft hyphens before re-hyphenating cleanly.
	if strings.ContainsRune(text, SoftHyphenRune) {
		text = strings.ReplaceAll(text, string(SoftHyphenRune), "")
	}

	var sb strings.Builder
	wroteAny := false
	copiedUntil := 0
	wordStart := -1
	for i, r := range text {
		if isRussianLetter(r) {
			if wordStart == -1 {
				wordStart = i
			}
		} else if wordStart != -1 {
			origWord := text[wordStart:i]
			hyphWord := h.HyphenateWord(origWord, marker)
			if hyphWord != origWord {
				if !wroteAny {
					sb.Grow(len(text) + len(text)/8)
					wroteAny = true
				}
				sb.WriteString(text[copiedUntil:wordStart])
				sb.WriteString(hyphWord)
				copiedUntil = i
			}
			wordStart = -1
		}
	}
	if wordStart != -1 {
		origWord := text[wordStart:]
		hyphWord := h.HyphenateWord(origWord, marker)
		if hyphWord != origWord {
			if !wroteAny {
				sb.Grow(len(text) + len(text)/8)
				wroteAny = true
			}
			sb.WriteString(text[copiedUntil:wordStart])
			sb.WriteString(hyphWord)
			copiedUntil = len(text)
		}
	}
	if !wroteAny {
		return text
	}
	if copiedUntil < len(text) {
		sb.WriteString(text[copiedUntil:])
	}
	return sb.String()
}

// HyphenateSoft inserts U+00AD soft hyphen runes into Russian words in plain text.
func HyphenateSoft(text string) string {
	return Russian().HyphenateText(text, string(SoftHyphenRune))
}

func isRussianLetter(r rune) bool {
	return (r >= 'а' && r <= 'я') || (r >= 'А' && r <= 'Я') || r == 'ё' || r == 'Ё'
}

func hasRussianVowel(runes []rune) bool {
	for _, r := range runes {
		switch unicode.ToLower(r) {
		case 'а', 'е', 'ё', 'и', 'о', 'у', 'ы', 'э', 'ю', 'я':
			return true
		}
	}
	return false
}
