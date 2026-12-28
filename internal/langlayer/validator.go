package langlayer

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"MyRreader/internal/models"
	"MyRreader/internal/parser"
)

// ValidateLayer verifies schemaVersion, book fileHash, entry uniqueness, exact code-point spans,
// strict TextQuoteSelector resolution, non-overlapping spans, and anti-clustering limits.
func ValidateLayer(layer *LayerFile, expectedFileHash string, chapters []parser.Chapter) error {
	if layer == nil {
		return fmt.Errorf("layer is nil")
	}
	if layer.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported schemaVersion %d (want %d)", layer.SchemaVersion, SchemaVersion)
	}
	if strings.TrimSpace(layer.LayerID) == "" {
		return fmt.Errorf("layerId is empty")
	}
	wantHash := models.NormalizeFileHash(expectedFileHash)
	gotHash := models.NormalizeFileHash(layer.Book.FileHash)
	if gotHash == "" {
		return fmt.Errorf("book.fileHash is empty")
	}
	if wantHash != "" && gotHash != wantHash {
		return fmt.Errorf("book.fileHash mismatch: got %s, want %s", gotHash, wantHash)
	}
	if layer.Generator.Engine != EngineLMStudio {
		return fmt.Errorf("invalid generator.engine %q (want %q)", layer.Generator.Engine, EngineLMStudio)
	}
	if strings.TrimSpace(layer.Generator.Model) == "" {
		return fmt.Errorf("generator.model is empty")
	}

	layouts := make([]ChapterLayout, len(chapters))
	for i, ch := range chapters {
		layouts[i] = ParseChapterCleanLayout(ch)
	}

	seenIDs := make(map[string]struct{}, len(layer.Entries))
	sentCounts := make(map[[2]int]int)
	paraCounts := make(map[[2]int]int)
	type chapterLemmaKey struct {
		chapterIdx int
		lemma      string
	}
	lemmaPositions := make(map[chapterLemmaKey][]lemmaPos)
	chapterRanges := make(map[int][][2]int)

	for i, e := range layer.Entries {
		if strings.TrimSpace(e.EntryID) == "" {
			return fmt.Errorf("entry[%d]: empty entryId", i)
		}
		if _, dup := seenIDs[e.EntryID]; dup {
			return fmt.Errorf("entry[%d]: duplicate entryId %q", i, e.EntryID)
		}
		seenIDs[e.EntryID] = struct{}{}

		if e.Stage < 1 || e.Stage > 4 {
			return fmt.Errorf("entry %q: invalid stage %d", e.EntryID, e.Stage)
		}
		if e.Kind != models.LangEntryKindWord && e.Kind != models.LangEntryKindChunk {
			return fmt.Errorf("entry %q: invalid kind %q", e.EntryID, e.Kind)
		}
		if e.Priority < 1 || e.Priority > 100 {
			return fmt.Errorf("entry %q: invalid priority %d (must be 1..100)", e.EntryID, e.Priority)
		}
		if strings.TrimSpace(e.SourceText) == "" {
			return fmt.Errorf("entry %q: empty sourceText", e.EntryID)
		}
		if strings.TrimSpace(e.TargetText) == "" {
			return fmt.Errorf("entry %q: empty targetText", e.EntryID)
		}
		if strings.TrimSpace(e.Lemma) == "" {
			return fmt.Errorf("entry %q: empty lemma", e.EntryID)
		}
		if strings.TrimSpace(e.Gloss.Ru) == "" {
			return fmt.Errorf("entry %q: empty gloss.ru", e.EntryID)
		}
		if containsCyrillic(e.TargetText) {
			return fmt.Errorf("entry %q: targetText %q contains Cyrillic", e.EntryID, e.TargetText)
		}
		if containsCyrillic(e.Lemma) {
			return fmt.Errorf("entry %q: lemma %q contains Cyrillic", e.EntryID, e.Lemma)
		}
		if containsCyrillic(e.Gloss.IPA) {
			return fmt.Errorf("entry %q: gloss.ipa %q contains Cyrillic", e.EntryID, e.Gloss.IPA)
		}
		tLow := strings.ToLower(strings.TrimSpace(e.TargetText))
		lLow := strings.ToLower(strings.TrimSpace(e.Lemma))
		for _, d := range e.CheckPrompt.Distractors {
			dLow := strings.ToLower(strings.TrimSpace(d))
			if dLow == "" {
				continue
			}
			if dLow == tLow || (lLow != "" && dLow == lLow) {
				return fmt.Errorf("entry %q: distractor %q duplicates target/lemma", e.EntryID, d)
			}
		}
		if e.ChapterIdx < 0 || e.ChapterIdx >= len(layouts) {
			return fmt.Errorf("entry %q: chapterIdx %d out of range [0,%d)", e.EntryID, e.ChapterIdx, len(layouts))
		}

		layout := layouts[e.ChapterIdx]
		srcCpLen := utf8.RuneCountInString(e.SourceText)
		if e.LengthCp != srcCpLen {
			return fmt.Errorf("entry %q: lengthCp %d != rune count of sourceText %d", e.EntryID, e.LengthCp, srcCpLen)
		}
		if e.CharOffset < 0 || e.CharOffset+e.LengthCp > len(layout.CleanRunes) {
			return fmt.Errorf("entry %q: span [%d,%d) out of chapter bounds [0,%d)", e.EntryID, e.CharOffset, e.CharOffset+e.LengthCp, len(layout.CleanRunes))
		}

		actualSource := string(layout.CleanRunes[e.CharOffset : e.CharOffset+e.LengthCp])
		if actualSource != e.SourceText {
			return fmt.Errorf("entry %q: sourceText mismatch at offset %d (got %q, text has %q)", e.EntryID, e.CharOffset, e.SourceText, actualSource)
		}

		if strings.TrimSpace(e.TextAnchor.Anchor) == "" {
			return fmt.Errorf("entry %q: empty textAnchor.anchor", e.EntryID)
		}
		resolved, ok := ResolveAnchorOffsetExact(layout.CleanRunes, e.TextAnchor, e.CharOffset)
		if !ok || resolved != e.CharOffset {
			return fmt.Errorf("entry %q: textAnchor resolved to %d (ok=%v), want %d", e.EntryID, resolved, ok, e.CharOffset)
		}

		// Non-overlap check within chapter
		end := e.CharOffset + e.LengthCp
		for _, r := range chapterRanges[e.ChapterIdx] {
			if e.CharOffset < r[1] && end > r[0] {
				return fmt.Errorf("entry %q: overlapping range [%d,%d) with [%d,%d)", e.EntryID, e.CharOffset, end, r[0], r[1])
			}
		}
		chapterRanges[e.ChapterIdx] = append(chapterRanges[e.ChapterIdx], [2]int{e.CharOffset, end})

		// Anti-clustering checks against deterministic chapter sentence/paragraph segmentation
		sent := findSentenceForOffset(layout.Sentences, e.CharOffset)
		if sent == nil {
			return fmt.Errorf("entry %q: placed outside eligible body sentence (heading/footnote/epigraph)", e.EntryID)
		}
		if sent.WordCount < MinDialogueWords {
			return fmt.Errorf("entry %q: placed in short sentence (%d words < %d)", e.EntryID, sent.WordCount, MinDialogueWords)
		}
		sKey := [2]int{e.ChapterIdx, sent.SentenceIdx}
		sentCounts[sKey]++
		if sentCounts[sKey] > MaxEntriesPerSentence {
			return fmt.Errorf("entry %q: violates anti-clustering (>%d entry in sentence %d)", e.EntryID, MaxEntriesPerSentence, sent.SentenceIdx)
		}
		pKey := [2]int{e.ChapterIdx, sent.ParagraphIdx}
		paraCounts[pKey]++
		if paraCounts[pKey] > MaxEntriesPerParagraph {
			return fmt.Errorf("entry %q: violates anti-clustering (>%d entries in paragraph %d)", e.EntryID, MaxEntriesPerParagraph, sent.ParagraphIdx)
		}
		normLemma := normalizeLayerLemma(e.Lemma, e.TargetText)
		if normLemma != "" {
			lKey := chapterLemmaKey{chapterIdx: e.ChapterIdx, lemma: normLemma}
			if hasCloseLemma(lemmaPositions[lKey], sent.ParagraphIdx, sent.SentenceIdx) {
				return fmt.Errorf("entry %q: violates anti-repeat for lemma %q (same paragraph or sentence gap < %d)", e.EntryID, normLemma, MinLemmaSentenceGap)
			}
			lemmaPositions[lKey] = append(lemmaPositions[lKey], lemmaPos{
				paraIdx: sent.ParagraphIdx,
				sentIdx: sent.SentenceIdx,
			})
		}
	}
	return nil
}

func findSentenceForOffset(sentences []sentenceSpan, charOffset int) *sentenceSpan {
	for i := range sentences {
		if charOffset >= sentences[i].Start && charOffset < sentences[i].End {
			return &sentences[i]
		}
	}
	return nil
}
