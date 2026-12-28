package langlayer

import (
	"math"
	"sort"
	"strings"
	"unicode"

	"MyRreader/internal/models"
	"MyRreader/internal/parser"
	xhtml "golang.org/x/net/html"
)

const softHyphenRune = '\u00AD'

type layoutBlock struct {
	ParagraphIdx int
	Start        int
	End          int
	Eligible     bool
}

type sentenceSpan struct {
	ParagraphIdx int
	SentenceIdx  int
	Start        int
	End          int
	WordCount    int
}

// ChapterLayout captures exact clean-text code points and paragraph/sentence structure of a chapter.
type ChapterLayout struct {
	CleanRunes []rune
	Blocks     []layoutBlock
	Sentences  []sentenceSpan
	TotalWords int
}

// ParseChapterCleanLayout mirrors frontend/src/textAnchor.js buildChapterTextIndex:
// it walks DOM text nodes in chapter HTML excluding \u00AD and .chapter-nav-footer,
// while flagging headings, footnotes, epigraphs, authors, annotations, and code blocks as ineligible.
func ParseChapterCleanLayout(ch parser.Chapter) ChapterLayout {
	if strings.TrimSpace(ch.HTML) == "" {
		return layoutFromPlainText(ch.PlainText)
	}

	doc, err := xhtml.Parse(strings.NewReader(ch.HTML))
	if err != nil {
		return layoutFromPlainText(ch.PlainText)
	}

	var cleanRunes []rune
	var blocks []layoutBlock
	paraIdx := 0

	var walk func(n *xhtml.Node, skipAll bool, skipCand bool, curBlock *layoutBlock)
	walk = func(n *xhtml.Node, skipAll bool, skipCand bool, curBlock *layoutBlock) {
		if n == nil {
			return
		}
		if n.Type == xhtml.DocumentNode {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, skipAll, skipCand, curBlock)
			}
			return
		}
		if n.Type == xhtml.ElementNode {
			tag := strings.ToLower(n.Data)
			if hasCSSClass(n, "chapter-nav-footer") || tag == "script" || tag == "style" {
				return
			}
			nextSkipCand := skipCand || isIneligibleElement(n, tag)
			if isLeafContainer(n, tag) {
				blk := layoutBlock{
					ParagraphIdx: paraIdx,
					Start:        len(cleanRunes),
					Eligible:     !nextSkipCand,
				}
				paraIdx++
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c, skipAll, nextSkipCand, &blk)
				}
				blk.End = len(cleanRunes)
				if blk.End > blk.Start {
					blocks = append(blocks, blk)
				}
				return
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, skipAll, nextSkipCand, curBlock)
			}
			return
		}
		if n.Type == xhtml.TextNode && !skipAll {
			start := len(cleanRunes)
			for _, r := range n.Data {
				if r != softHyphenRune {
					cleanRunes = append(cleanRunes, r)
				}
			}
			if curBlock != nil && skipCand && len(cleanRunes) > start {
				// Inline ineligible node (e.g. a footnote link) inside an eligible paragraph:
				// mark its rune span separately by splitting around it.
				prevEnd := start
				if prevEnd > curBlock.Start && curBlock.Eligible {
					blocks = append(blocks, layoutBlock{
						ParagraphIdx: curBlock.ParagraphIdx,
						Start:        curBlock.Start,
						End:          prevEnd,
						Eligible:     true,
					})
				}
				blocks = append(blocks, layoutBlock{
					ParagraphIdx: curBlock.ParagraphIdx,
					Start:        start,
					End:          len(cleanRunes),
					Eligible:     false,
				})
				curBlock.Start = len(cleanRunes)
			}
		}
	}
	walk(doc, false, false, nil)

	// Merge consecutive eligible text segments of the same paragraph only when calculating sentences;
	// keep exact ineligible sub-spans so footnotes/sup/sub are never picked as candidates.
	sentences, totalWords := buildSentencesFromBlocks(cleanRunes, blocks)
	return ChapterLayout{
		CleanRunes: cleanRunes,
		Blocks:     blocks,
		Sentences:  sentences,
		TotalWords: totalWords,
	}
}

func layoutFromPlainText(plain string) ChapterLayout {
	cleanRunes := make([]rune, 0, len(plain))
	for _, r := range plain {
		if r != softHyphenRune {
			cleanRunes = append(cleanRunes, r)
		}
	}
	blocks := []layoutBlock{}
	if len(cleanRunes) > 0 {
		blocks = append(blocks, layoutBlock{
			ParagraphIdx: 0,
			Start:        0,
			End:          len(cleanRunes),
			Eligible:     true,
		})
	}
	sentences, totalWords := buildSentencesFromBlocks(cleanRunes, blocks)
	return ChapterLayout{
		CleanRunes: cleanRunes,
		Blocks:     blocks,
		Sentences:  sentences,
		TotalWords: totalWords,
	}
}

func hasCSSClass(n *xhtml.Node, target string) bool {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, "class") {
			for _, cls := range strings.Fields(a.Val) {
				if cls == target {
					return true
				}
			}
		}
	}
	return false
}

func hasAttr(n *xhtml.Node, key string) bool {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) && strings.TrimSpace(a.Val) != "" {
			return true
		}
	}
	return false
}

func isIneligibleElement(n *xhtml.Node, tag string) bool {
	switch tag {
	case "h1", "h2", "h3", "h4", "h5", "h6", "code", "pre", "sup", "sub", "blockquote":
		return true
	case "a":
		if hasCSSClass(n, "fb2-note-link") || hasAttr(n, "data-note-id") {
			return true
		}
	}
	if hasCSSClass(n, "fb2-title") ||
		hasCSSClass(n, "fb2-subtitle") ||
		hasCSSClass(n, "fb2-note-link") ||
		hasCSSClass(n, "fb2-text-author") ||
		hasCSSClass(n, "fb2-epigraph") ||
		hasCSSClass(n, "fb2-annotation") {
		return true
	}
	return false
}

func isLeafContainer(n *xhtml.Node, tag string) bool {
	switch tag {
	case "p", "li", "pre", "h1", "h2", "h3", "h4", "h5", "h6":
		return true
	}
	return hasCSSClass(n, "fb2-verse") || hasCSSClass(n, "fb2-text-author")
}

// buildSentencesFromBlocks groups contiguous spans of the same paragraphIdx into sentence spans,
// counting words per sentence and total eligible words in the chapter.
func buildSentencesFromBlocks(cleanRunes []rune, blocks []layoutBlock) ([]sentenceSpan, int) {
	if len(blocks) == 0 {
		return nil, 0
	}

	type paraSpan struct {
		paraIdx  int
		start    int
		end      int
		eligible bool
	}
	var paras []paraSpan
	for _, b := range blocks {
		if len(paras) > 0 && paras[len(paras)-1].paraIdx == b.ParagraphIdx && b.Start == paras[len(paras)-1].end {
			paras[len(paras)-1].end = b.End
			if b.Eligible {
				paras[len(paras)-1].eligible = true
			}
		} else {
			paras = append(paras, paraSpan{
				paraIdx:  b.ParagraphIdx,
				start:    b.Start,
				end:      b.End,
				eligible: b.Eligible,
			})
		}
	}

	var sentences []sentenceSpan
	totalWords := 0
	nextSentIdx := 0

	for _, p := range paras {
		if !p.eligible {
			continue
		}
		spans := splitSentenceRanges(cleanRunes, p.start, p.end)
		for _, sp := range spans {
			wc := countWords(cleanRunes[sp[0]:sp[1]])
			if wc == 0 {
				continue
			}
			totalWords += wc
			sentences = append(sentences, sentenceSpan{
				ParagraphIdx: p.paraIdx,
				SentenceIdx:  nextSentIdx,
				Start:        sp[0],
				End:          sp[1],
				WordCount:    wc,
			})
			nextSentIdx++
		}
	}
	return sentences, totalWords
}

func splitSentenceRanges(runes []rune, start, end int) [][2]int {
	var out [][2]int
	cur := start
	for i := start; i < end; i++ {
		r := runes[i]
		isEnd := r == '.' || r == '!' || r == '?' || r == '…' || r == '\n'
		if !isEnd {
			continue
		}
		// Avoid splitting decimal numbers like 3.14 or single-letter initials like А.
		if r == '.' {
			if i > start && i+1 < end && unicode.IsDigit(runes[i-1]) && unicode.IsDigit(runes[i+1]) {
				continue
			}
			if i-cur <= 2 && i > start && unicode.IsUpper(runes[i-1]) {
				continue
			}
		}
		segEnd := i + 1
		for segEnd < end && isClosingQuoteOrParen(runes[segEnd]) {
			segEnd++
		}
		out = append(out, [2]int{cur, segEnd})
		i = segEnd - 1
		cur = segEnd
	}
	if cur < end {
		out = append(out, [2]int{cur, end})
	}
	return out
}

func isClosingQuoteOrParen(r rune) bool {
	return r == '»' || r == '"' || r == '\'' || r == ')' || r == ']' || r == '”'
}

func countWords(runes []rune) int {
	count := 0
	inWord := false
	for _, r := range runes {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !inWord {
				count++
				inWord = true
			}
		} else {
			inWord = false
		}
	}
	return count
}

type wordToken struct {
	start int
	end   int
	raw   string
	norm  string
}

// MaxEntriesForChapter returns the maximum allowed layer entries for a chapter under maxDensity.
func MaxEntriesForChapter(totalWords int, maxDensity float64) int {
	if maxDensity <= 0 {
		maxDensity = DefaultMaxDensity
	}
	if totalWords < MinDialogueWords {
		return 0
	}
	limit := int(math.Ceil(float64(totalWords) * maxDensity))
	if limit < 1 {
		limit = 1
	}
	return limit
}

// ExtractChapterCandidates deterministically selects ranked, anti-clustered Stage 1/2 candidates
// from a parsed chapter without modifying the text or performing any translation.
func ExtractChapterCandidates(ch parser.Chapter, maxDensity float64, startID int) (ChapterExtractResult, int) {
	if maxDensity <= 0 {
		maxDensity = DefaultMaxDensity
	}
	layout := ParseChapterCleanLayout(ch)
	res := ChapterExtractResult{
		ChapterIdx: ch.Index,
		TotalWords: layout.TotalWords,
		CleanRunes: layout.CleanRunes,
	}
	if layout.TotalWords < MinDialogueWords || len(layout.Sentences) == 0 {
		return res, startID
	}

	ineligible := func(pos, endPos int) bool {
		for _, b := range layout.Blocks {
			if !b.Eligible && pos < b.End && endPos > b.Start {
				return true
			}
		}
		return false
	}

	var pool []Candidate
	for _, sent := range layout.Sentences {
		// Skip short dialogue replies and fragments (< 6 words).
		if sent.WordCount < MinDialogueWords {
			continue
		}
		sentText := strings.Join(strings.Fields(string(layout.CleanRunes[sent.Start:sent.End])), " ")
		if sentText == "" {
			continue
		}

		tokens := tokenizeCyrillicTokens(layout.CleanRunes, sent.Start, sent.End)
		if len(tokens) == 0 {
			continue
		}

		// Stage 1: single words
		for idx, tok := range tokens {
			if ineligible(tok.start, tok.end) {
				continue
			}
			if len([]rune(tok.norm)) < 4 || len([]rune(tok.norm)) > 18 {
				continue
			}
			if IsStopword(tok.norm) {
				continue
			}
			if isLikelyProperNounOrAcronym(tok.raw, idx == 0) {
				continue
			}
			rank, score := RankCandidate(tok.norm, 1)
			if score <= 0 {
				continue
			}
			pool = append(pool, Candidate{
				ChapterIdx:     ch.Index,
				ParagraphIdx:   sent.ParagraphIdx,
				SentenceIdx:    sent.SentenceIdx,
				CharOffset:     tok.start,
				LengthCp:       tok.end - tok.start,
				WordCount:      1,
				SourceText:     tok.raw,
				NormalizedText: tok.norm,
				SuggestedStage: 1,
				SuggestedKind:  models.LangEntryKindWord,
				FreqRank:       rank,
				RankScore:      score,
				SentenceText:   sentText,
			})
		}

		// Stage 2: simple adjacent 2-word pairs inside the same sentence
		for idx := 0; idx+1 < len(tokens); idx++ {
			a, b := tokens[idx], tokens[idx+1]
			if ineligible(a.start, b.end) {
				continue
			}
			gap := string(layout.CleanRunes[a.end:b.start])
			if gap != " " {
				continue
			}
			if IsStopword(a.norm) || IsStopword(b.norm) {
				continue
			}
			if len([]rune(a.norm)) < 3 || len([]rune(b.norm)) < 3 {
				continue
			}
			if isLikelyProperNounOrAcronym(a.raw, idx == 0) || isLikelyProperNounOrAcronym(b.raw, false) {
				continue
			}
			pairRaw := string(layout.CleanRunes[a.start:b.end])
			pairNorm := a.norm + " " + b.norm
			rank, score := RankCandidate(pairNorm, 2)
			if score <= 0 {
				continue
			}
			pool = append(pool, Candidate{
				ChapterIdx:     ch.Index,
				ParagraphIdx:   sent.ParagraphIdx,
				SentenceIdx:    sent.SentenceIdx,
				CharOffset:     a.start,
				LengthCp:       b.end - a.start,
				WordCount:      2,
				SourceText:     pairRaw,
				NormalizedText: pairNorm,
				SuggestedStage: 2,
				SuggestedKind:  models.LangEntryKindChunk,
				FreqRank:       rank,
				RankScore:      score,
				SentenceText:   sentText,
			})
		}
	}

	// Deterministic sort: highest score first, Stage 1 before Stage 2 on ties, then earlier offset.
	sort.SliceStable(pool, func(i, j int) bool {
		if pool[i].RankScore != pool[j].RankScore {
			return pool[i].RankScore > pool[j].RankScore
		}
		if pool[i].SuggestedStage != pool[j].SuggestedStage {
			return pool[i].SuggestedStage < pool[j].SuggestedStage
		}
		return pool[i].CharOffset < pool[j].CharOffset
	})

	// Give the LLM up to ~2x the final density ceiling (capped per sentence/paragraph) so it can
	// skip poor contextual fits while preserving anti-clustering and diversity across the chapter.
	finalBudget := MaxEntriesForChapter(layout.TotalWords, maxDensity)
	poolBudget := maxInt(finalBudget*2, minInt(len(pool), finalBudget+4))
	if poolBudget > 160 {
		poolBudget = 160
	}

	perSent := make(map[int]int)
	perPara := make(map[int]int)
	seenLemma := make(map[string]int)

	selected := make([]Candidate, 0, poolBudget)
	for _, c := range pool {
		if len(selected) >= poolBudget {
			break
		}
		if perSent[c.SentenceIdx] >= 2 {
			continue
		}
		if perPara[c.ParagraphIdx] >= 4 {
			continue
		}
		if seenLemma[c.NormalizedText] >= 2 {
			continue
		}
		perSent[c.SentenceIdx]++
		perPara[c.ParagraphIdx]++
		seenLemma[c.NormalizedText]++
		selected = append(selected, c)
	}

	// Sort by reading order and assign sequential 1-based IDs for the LLM prompt.
	sort.SliceStable(selected, func(i, j int) bool {
		if selected[i].CharOffset != selected[j].CharOffset {
			return selected[i].CharOffset < selected[j].CharOffset
		}
		return selected[i].SuggestedStage < selected[j].SuggestedStage
	})
	id := startID
	if id <= 0 {
		id = 1
	}
	for i := range selected {
		selected[i].ID = id
		id++
	}
	res.Candidates = selected
	return res, id
}

func tokenizeCyrillicTokens(runes []rune, start, end int) []wordToken {
	var out []wordToken
	for i := start; i < end; {
		if !isCyrillicLetter(runes[i]) {
			i++
			continue
		}
		wStart := i
		for i < end && isCyrillicLetter(runes[i]) {
			i++
		}
		raw := string(runes[wStart:i])
		out = append(out, wordToken{
			start: wStart,
			end:   i,
			raw:   raw,
			norm:  NormalizeRU(raw),
		})
	}
	return out
}

func isLikelyProperNounOrAcronym(raw string, atSentenceStart bool) bool {
	runes := []rune(raw)
	if len(runes) == 0 {
		return true
	}
	allUpper := true
	for _, r := range runes {
		if !unicode.IsUpper(r) {
			allUpper = false
			break
		}
	}
	if allUpper && len(runes) >= 2 {
		return true
	}
	if !atSentenceStart && unicode.IsUpper(runes[0]) {
		return true
	}
	return false
}
