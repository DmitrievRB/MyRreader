package main

import (
	"fmt"
	"hash/fnv"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"MyRreader/internal/langlayer"
	"MyRreader/internal/models"
)

var wordCheckBlankRe = regexp.MustCompile(`_{2,}|\[\.\.\.\]|\.{3,}|…`)

func buildWordCheckSentences(entry langlayer.LayerEntry) (rawSentence, filledSentence, maskedSentence string) {
	target := strings.TrimSpace(entry.TargetText)
	if target == "" {
		target = strings.TrimSpace(entry.Lemma)
	}
	maskedSentence = buildMaskedAnchorSentence(entry)

	rawSentence = strings.TrimSpace(entry.CheckPrompt.Sentence)
	if rawSentence != "" {
		if loc := wordCheckBlankRe.FindStringIndex(rawSentence); loc != nil {
			filledSentence = rawSentence[:loc[0]] + target + rawSentence[loc[1]:]
			return rawSentence, filledSentence, maskedSentence
		}
		return rawSentence, rawSentence, maskedSentence
	}

	filledSentence = buildFilledAnchorSentence(entry, target)
	return "", filledSentence, maskedSentence
}

func findSubsliceFold(haystack, needle string) (startByte, endByte int, ok bool) {
	hRunes := []rune(haystack)
	nRunes := []rune(needle)
	if len(nRunes) == 0 || len(nRunes) > len(hRunes) {
		return 0, 0, false
	}
	for i := 0; i <= len(hRunes)-len(nRunes); i++ {
		matched := true
		for j := 0; j < len(nRunes); j++ {
			if unicode.ToLower(hRunes[i+j]) != unicode.ToLower(nRunes[j]) {
				matched = false
				break
			}
		}
		if matched {
			return len(string(hRunes[:i])), len(string(hRunes[:i+len(nRunes)])), true
		}
	}
	return 0, 0, false
}

func joinMaskedAnchor(left, right string) string {
	var b strings.Builder
	if left != "" {
		b.WriteString(left)
		lr := []rune(left)
		switch lr[len(lr)-1] {
		case '«', '(', '[', '"', '„':
		default:
			b.WriteByte(' ')
		}
	}
	b.WriteString("...")
	if right != "" {
		rr := []rune(right)
		switch rr[0] {
		case ',', '.', '!', '?', ';', ':', '»', ')', ']', '…', '"', '“':
		default:
			b.WriteByte(' ')
		}
		b.WriteString(right)
	}
	return strings.TrimSpace(b.String())
}

// buildMaskedAnchorSentence always builds the Russian book context from textAnchor,
// ignoring entry.CheckPrompt.Sentence.
func buildMaskedAnchorSentence(entry langlayer.LayerEntry) string {
	rawPrefix := entry.TextAnchor.Prefix
	rawAnchor := entry.TextAnchor.Anchor
	rawSuffix := entry.TextAnchor.Suffix
	source := strings.TrimSpace(entry.SourceText)

	if strings.TrimSpace(rawAnchor) != "" && source != "" {
		if start, end, ok := findSubsliceFold(rawAnchor, source); ok {
			left := strings.TrimSpace(rawPrefix + rawAnchor[:start])
			right := strings.TrimSpace(rawAnchor[end:] + rawSuffix)
			if left != "" || right != "" {
				return joinMaskedAnchor(left, right)
			}
		}
	}
	left := strings.TrimSpace(rawPrefix)
	right := strings.TrimSpace(rawSuffix)
	if left != "" || right != "" {
		return joinMaskedAnchor(left, right)
	}
	return "..."
}

func buildFilledAnchorSentence(entry langlayer.LayerEntry, target string) string {
	rawPrefix := entry.TextAnchor.Prefix
	rawAnchor := entry.TextAnchor.Anchor
	rawSuffix := entry.TextAnchor.Suffix
	source := strings.TrimSpace(entry.SourceText)

	if strings.TrimSpace(rawAnchor) != "" && source != "" {
		if start, end, ok := findSubsliceFold(rawAnchor, source); ok {
			left := strings.TrimSpace(rawPrefix + rawAnchor[:start])
			right := strings.TrimSpace(rawAnchor[end:] + rawSuffix)
			if left != "" || right != "" {
				return strings.TrimSpace(strings.Join(nonEmptyStrings(left, target, right), " "))
			}
		}
	}
	left := strings.TrimSpace(rawPrefix)
	right := strings.TrimSpace(rawSuffix)
	if left != "" || right != "" {
		return strings.TrimSpace(strings.Join(nonEmptyStrings(left, target, right), " "))
	}
	return target
}

func nonEmptyStrings(parts ...string) []string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func deterministicShuffle(items []string, seed string) []string {
	out := make([]string, len(items))
	copy(out, items)
	if len(out) <= 1 {
		return out
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed))
	state := h.Sum32()
	if state == 0 {
		state = 0x9e3779b9
	}
	for i := len(out) - 1; i > 0; i-- {
		// xorshift32
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		j := int(state % uint32(i+1))
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func englishInflectionStem(word string) string {
	w := strings.ToLower(strings.TrimSpace(word))
	if w == "" || strings.ContainsAny(w, " \t-") {
		return w
	}
	if len(w) < 4 {
		return w
	}
	for _, r := range w {
		if r < 'a' || r > 'z' {
			return w
		}
	}
	switch {
	case len(w) > 4 && strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case len(w) > 5 && strings.HasSuffix(w, "ied"):
		return w[:len(w)-3] + "y"
	case len(w) > 5 && (strings.HasSuffix(w, "shes") || strings.HasSuffix(w, "ches") || strings.HasSuffix(w, "xes") || strings.HasSuffix(w, "zes") || strings.HasSuffix(w, "sses")):
		return w[:len(w)-2]
	case len(w) >= 6 && strings.HasSuffix(w, "ing"):
		return w[:len(w)-3]
	case len(w) >= 5 && strings.HasSuffix(w, "ed"):
		return w[:len(w)-2]
	case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us") && !strings.HasSuffix(w, "is"):
		return w[:len(w)-1]
	default:
		return w
	}
}

func isSimpleInflectionPair(shorter, longer string) bool {
	if !strings.HasPrefix(longer, shorter) {
		return false
	}
	suffix := longer[len(shorter):]
	switch suffix {
	case "s", "es", "d", "ed", "ing", "e":
		return true
	default:
		return false
	}
}

func isSameWordFamily(a, b string) bool {
	na := strings.ToLower(strings.TrimSpace(a))
	nb := strings.ToLower(strings.TrimSpace(b))
	if na == "" || nb == "" {
		return false
	}
	if na == nb {
		return true
	}
	if englishInflectionStem(na) == englishInflectionStem(nb) {
		return true
	}
	if len(na) < len(nb) {
		return isSimpleInflectionPair(na, nb)
	}
	if len(nb) < len(na) {
		return isSimpleInflectionPair(nb, na)
	}
	return false
}

func collectDistractors(correct string, primary []string, fallback []string, maxDistractors int, extraExcluded ...string) []string {
	excluded := make([]string, 0, 1+len(extraExcluded)+maxDistractors)
	if c := strings.TrimSpace(correct); c != "" {
		excluded = append(excluded, c)
	}
	for _, ex := range extraExcluded {
		if v := strings.TrimSpace(ex); v != "" {
			excluded = append(excluded, v)
		}
	}
	out := make([]string, 0, maxDistractors)
	addFrom := func(list []string) {
		for _, raw := range list {
			if len(out) >= maxDistractors {
				return
			}
			val := strings.TrimSpace(raw)
			if val == "" {
				continue
			}
			dup := false
			for _, ex := range excluded {
				if isSameWordFamily(ex, val) {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			excluded = append(excluded, val)
			out = append(out, val)
		}
	}
	addFrom(primary)
	addFrom(fallback)
	return out
}

func normalizeWindowChapters(chapters []int) []int {
	if len(chapters) == 0 {
		return nil
	}
	seen := make(map[int]struct{}, len(chapters))
	out := make([]int, 0, len(chapters))
	for _, ch := range chapters {
		if ch < 0 {
			continue
		}
		if _, ok := seen[ch]; ok {
			continue
		}
		seen[ch] = struct{}{}
		out = append(out, ch)
	}
	sort.Ints(out)
	return out
}

func preferEntryForCheck(candidate, current langlayer.LayerEntry) bool {
	cHasAnchor := strings.TrimSpace(candidate.TextAnchor.Prefix) != "" || strings.TrimSpace(candidate.TextAnchor.Suffix) != ""
	curHasAnchor := strings.TrimSpace(current.TextAnchor.Prefix) != "" || strings.TrimSpace(current.TextAnchor.Suffix) != ""
	if cHasAnchor != curHasAnchor {
		return cHasAnchor
	}
	if len(candidate.CheckPrompt.Distractors) != len(current.CheckPrompt.Distractors) {
		return len(candidate.CheckPrompt.Distractors) > len(current.CheckPrompt.Distractors)
	}
	return candidate.Priority > current.Priority
}

func collectWindowLayerCandidates(layer *langlayer.LayerFile, chapters []int) (entryIDs []string, lemmas []string, entryByLemma map[string]langlayer.LayerEntry, targetPool []string, meaningPool []string) {
	chSet := make(map[int]struct{}, len(chapters))
	for _, ch := range chapters {
		chSet[ch] = struct{}{}
	}
	entryByLemma = make(map[string]langlayer.LayerEntry)
	lemmaSeen := make(map[string]struct{})
	windowTargets := make([]string, 0)
	otherTargets := make([]string, 0)
	windowMeanings := make([]string, 0)
	otherMeanings := make([]string, 0)

	for _, e := range layer.Entries {
		if e.Stage > models.LanguageMVPMaxStage {
			continue
		}
		_, inWindow := chSet[e.ChapterIdx]
		targetKey := models.NormalizeVocabLemma(e.Lemma)
		if targetKey == "" {
			targetKey = strings.ToLower(strings.TrimSpace(e.TargetText))
		}
		if targetKey != "" {
			if inWindow {
				windowTargets = append(windowTargets, targetKey)
			} else {
				otherTargets = append(otherTargets, targetKey)
			}
		}
		if ru := strings.TrimSpace(e.Gloss.Ru); ru != "" {
			if inWindow {
				windowMeanings = append(windowMeanings, ru)
			} else {
				otherMeanings = append(otherMeanings, ru)
			}
		}
		if !inWindow {
			continue
		}
		if id := strings.TrimSpace(e.EntryID); id != "" {
			entryIDs = append(entryIDs, id)
		}
		lemma := models.NormalizeVocabLemma(e.Lemma)
		if lemma == "" {
			lemma = models.NormalizeVocabLemma(e.TargetText)
		}
		if lemma == "" {
			continue
		}
		if _, ok := lemmaSeen[lemma]; !ok {
			lemmaSeen[lemma] = struct{}{}
			lemmas = append(lemmas, lemma)
			entryByLemma[lemma] = e
		} else if preferEntryForCheck(e, entryByLemma[lemma]) {
			entryByLemma[lemma] = e
		}
	}
	targetPool = append(windowTargets, otherTargets...)
	meaningPool = append(windowMeanings, otherMeanings...)
	return entryIDs, lemmas, entryByLemma, targetPool, meaningPool
}

func buildWordCheckItems(
	selected []models.VocabWord,
	entryByLemma map[string]langlayer.LayerEntry,
	targetPool []string,
	meaningPool []string,
	bookFileHash string,
	bookFileMD5 string,
) []models.WordCheckItem {
	items := make([]models.WordCheckItem, 0, len(selected))
	for _, w := range selected {
		entry, ok := entryByLemma[models.NormalizeVocabLemma(w.Lemma)]
		if !ok {
			continue
		}
		correctWord := models.NormalizeVocabLemma(entry.Lemma)
		if correctWord == "" {
			correctWord = models.NormalizeVocabLemma(w.Lemma)
		}
		if correctWord == "" {
			correctWord = strings.TrimSpace(entry.TargetText)
		}
		correctMeaning := strings.TrimSpace(entry.Gloss.Ru)
		rawSent, filledSent, maskedSent := buildWordCheckSentences(entry)
		seed := entry.EntryID + ":" + w.Lemma

		distractors := collectDistractors(correctWord, entry.CheckPrompt.Distractors, targetPool, 3, entry.TargetText)
		wordOptions := deterministicShuffle(append([]string{correctWord}, distractors...), seed+":en")

		var meaningOptions []string
		if correctMeaning != "" {
			ruDistractors := collectDistractors(correctMeaning, nil, meaningPool, 3)
			if len(ruDistractors) >= 1 {
				meaningOptions = deterministicShuffle(append([]string{correctMeaning}, ruDistractors...), seed+":ru")
			}
		}

		items = append(items, models.WordCheckItem{
			EntryID:        entry.EntryID,
			Lemma:          w.Lemma,
			EntityUUID:     w.EntityUUID,
			DisplayText:    correctWord,
			TargetText:     correctWord,
			SourceText:     strings.TrimSpace(entry.SourceText),
			BookFileHash:   bookFileHash,
			BookFileMD5:    bookFileMD5,
			Ru:             correctMeaning,
			Hint:           strings.TrimSpace(entry.Gloss.Hint),
			IPA:            strings.TrimSpace(entry.Gloss.IPA),
			Sentence:       rawSent,
			FilledSentence: filledSent,
			MaskedSentence: maskedSent,
			Distractors:    distractors,
			WordOptions:    wordOptions,
			MeaningOptions: meaningOptions,
			CorrectWord:    correctWord,
			CorrectMeaning: correctMeaning,
			Word:           w,
		})
	}
	return items
}

// GetWordCheckBatch selects 3..5 silent words with an open exposure cycle from windowChapters
// and hydrates each prompt from the book's sidecar .layer.json file.
func (a *App) GetWordCheckBatch(bookID int64, windowChapters []int) (*models.WordCheckBatch, error) {
	chapters := normalizeWindowChapters(windowChapters)
	empty := &models.WordCheckBatch{
		BookID:   bookID,
		Chapters: chapters,
		Items:    []models.WordCheckItem{},
	}
	if a.repo == nil || bookID <= 0 || len(chapters) == 0 {
		return empty, nil
	}
	book, err := a.repo.GetBookByID(bookID)
	if err != nil || book == nil {
		return empty, err
	}
	bookHash := models.NormalizeFileHash(book.FileHash)
	bookMD5 := models.NormalizeFileHash(book.FileMD5)
	empty.BookFileHash = bookHash
	empty.BookFileMD5 = bookMD5

	layer, err := a.resolveBookLayer(bookID)
	if err != nil || layer == nil {
		return empty, err
	}
	layerPath := strings.TrimSpace(layer.LocalPath)
	if layerPath == "" && a.paths != nil && strings.TrimSpace(layer.FileHash) != "" {
		layerPath = langlayer.LayerFilePath(a.paths.LayersDir, layer.FileHash)
	}
	if layerPath == "" {
		return empty, nil
	}
	lf, err := langlayer.ReadLayerFile(layerPath)
	if err != nil {
		return empty, err
	}

	entryIDs, lemmas, entryByLemma, targetPool, meaningPool := collectWindowLayerCandidates(lf, chapters)
	if len(lemmas) == 0 {
		return empty, nil
	}
	if bookHash == "" {
		bookHash = models.NormalizeFileHash(layer.FileHash)
		empty.BookFileHash = bookHash
	}
	selected, err := a.repo.SelectSilentWordsForCheck(
		bookHash,
		entryIDs,
		lemmas,
		models.WordCheckMinItems,
		models.WordCheckMaxItems,
	)
	if err != nil {
		return nil, err
	}
	if len(selected) == 0 {
		return empty, nil
	}
	items := buildWordCheckItems(selected, entryByLemma, targetPool, meaningPool, bookHash, bookMD5)
	if len(items) < models.WordCheckMinItems {
		return empty, nil
	}
	empty.Items = items
	return empty, nil
}

// RecordWordCheckResult validates and persists check_pass, check_fail, or check_skip
// into vocab_events + vocab_sync_queue with immediate deterministic projection rebuild.
func (a *App) RecordWordCheckResult(input models.RecordVocabEventInput) (*models.VocabWord, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	evType := strings.TrimSpace(input.Type)
	if !models.IsWordCheckEventType(evType) {
		return nil, fmt.Errorf("unsupported word check event type: %q", evType)
	}
	input.Type = evType
	if strings.TrimSpace(input.DeviceID) == "" {
		if devID, err := a.repo.GetOrCreateQuoteDeviceID("pc"); err == nil {
			input.DeviceID = devID
		}
	}
	_, word, _, err := a.repo.RecordVocabEvent(input, true)
	return word, err
}
