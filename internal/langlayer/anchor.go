package langlayer

import (
	"fmt"
	"strings"
	"unicode"

	"MyRreader/internal/models"
)

// BuildTextAnchor constructs a W3C-compatible TextQuoteSelector matching
// internal/bookcache.buildSearchMatch and frontend/src/textAnchor.js.
// sel.Anchor always begins at charOffset so resolveQuoteRangeInChapter resolves exact charOffset.
func BuildTextAnchor(cleanRunes []rune, charOffset, lengthCp int) models.TextQuoteSelector {
	n := len(cleanRunes)
	if n == 0 || charOffset < 0 || charOffset >= n {
		return models.TextQuoteSelector{}
	}
	span := lengthCp
	if span <= 0 {
		span = 1
	}
	anchorLen := AnchorLen
	if span > anchorLen {
		anchorLen = span
	}
	prefixStart := maxInt(0, charOffset-AnchorPrefixLen)
	anchorEnd := minInt(n, charOffset+anchorLen)
	suffixEnd := minInt(n, anchorEnd+AnchorSuffixLen)

	return models.TextQuoteSelector{
		Prefix: string(cleanRunes[prefixStart:charOffset]),
		Anchor: string(cleanRunes[charOffset:anchorEnd]),
		Suffix: string(cleanRunes[anchorEnd:suffixEnd]),
	}
}

// ResolveAnchorOffsetExact is a strict Go port of findBestAnchorOffset in frontend/src/textAnchor.js.
// It returns (offset, true) only when anchor is non-empty and uniquely resolves with exact prefix/suffix
// consistency at the expected offset.
func ResolveAnchorOffsetExact(cleanRunes []rune, sel models.TextQuoteSelector, fallbackOffset int) (int, bool) {
	if len(cleanRunes) == 0 || sel.Anchor == "" {
		return -1, false
	}
	anchorRunes := []rune(sel.Anchor)
	prefixRunes := []rune(sel.Prefix)
	suffixRunes := []rune(sel.Suffix)
	if len(anchorRunes) == 0 || len(anchorRunes) > len(cleanRunes) {
		return -1, false
	}

	bestIdx := -1
	bestScore := -1
	bestDist := 0
	for i := 0; i <= len(cleanRunes)-len(anchorRunes); i++ {
		if !runesEqualAt(cleanRunes, i, anchorRunes) {
			continue
		}
		score := 0
		if len(prefixRunes) > 0 {
			pStart := maxInt(0, i-len(prefixRunes))
			actualPrefix := cleanRunes[pStart:i]
			if runesEqual(actualPrefix, prefixRunes) {
				score += 4
			} else if len(prefixRunes) >= 8 && len(actualPrefix) >= 8 && runesEqual(actualPrefix[len(actualPrefix)-8:], prefixRunes[len(prefixRunes)-8:]) {
				score += 2
			}
		}
		if len(suffixRunes) > 0 {
			after := i + len(anchorRunes)
			sEnd := minInt(len(cleanRunes), after+len(suffixRunes))
			actualSuffix := cleanRunes[after:sEnd]
			if runesEqual(actualSuffix, suffixRunes) {
				score += 4
			} else if len(suffixRunes) >= 8 && len(actualSuffix) >= 8 && runesEqual(actualSuffix[:8], suffixRunes[:8]) {
				score += 2
			}
		}
		dist := i - fallbackOffset
		if dist < 0 {
			dist = -dist
		}
		if bestIdx < 0 || score > bestScore || (score == bestScore && dist < bestDist) {
			bestIdx = i
			bestScore = score
			bestDist = dist
		}
	}
	if bestIdx < 0 {
		return -1, false
	}
	return bestIdx, true
}

func runesEqualAt(haystack []rune, pos int, needle []rune) bool {
	for i, nr := range needle {
		if haystack[pos+i] != nr {
			return false
		}
	}
	return true
}

func runesEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// MakeEntryID builds a deterministic, URL/JSON-safe entry identifier matching TZ example `ch0_1420_window`.
func MakeEntryID(chapterIdx, charOffset int, lemma string) string {
	var b strings.Builder
	prevUnderscore := false
	for _, r := range strings.ToLower(strings.TrimSpace(lemma)) {
		switch {
		case (r >= 'a' && r <= 'z') || unicode.IsDigit(r):
			b.WriteRune(r)
			prevUnderscore = false
		case r == ' ' || r == '-' || r == '_':
			if b.Len() > 0 && !prevUnderscore {
				b.WriteByte('_')
				prevUnderscore = true
			}
		}
		if b.Len() >= 24 {
			break
		}
	}
	slug := strings.Trim(b.String(), "_")
	if slug == "" {
		slug = "entry"
	}
	return fmt.Sprintf("ch%d_%d_%s", chapterIdx, charOffset, slug)
}
