package langlayer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"MyRreader/internal/models"
	"MyRreader/internal/reflection"
)

type llmVerifyRequest struct {
	Items []llmVerifyPromptItem `json:"items"`
}

type llmVerifyPromptItem struct {
	ID       int    `json:"id"`
	Ru       string `json:"ru"`
	En       string `json:"en"`
	Sentence string `json:"sentence"`
}

type llmVerifyResponse struct {
	Items []llmVerifyResultItem `json:"items"`
}

type llmVerifyResultItem struct {
	ID     int    `json:"id"`
	BackRu string `json:"backRu"`
	OK     bool   `json:"ok"`
}

const langLayerVerifySystemPrompt = `You are a strict bilingual quality auditor for Russian-to-English i+1 code-switching.
For each numbered item, you receive:
- "ru": the exact Russian word or 2-word phrase taken from the book;
- "en": the proposed English substitution;
- "sentence": the full Russian sentence containing "ru".

Your job:
1. Back-translate "en" directly into its primary Russian dictionary meaning ("backRu") — DO NOT copy "ru" if "en" means something else!
   Examples of WRONG pairs:
   - ru="сила", en="soul" -> backRu="душа", ok=false
   - ru="городе", en="country" -> backRu="страна", ok=false
   - ru="времени", en="answer" -> backRu="ответ", ok=false
   - ru="конец", en="direction" -> backRu="направление", ok=false
2. Set "ok": true ONLY if ALL hold:
   - "en" accurately translates "ru" in this exact sentence context;
   - "en" has the same part of speech and grammatical role (e.g. verb cannot become noun like "начали" -> "beginning");
   - replacing "ru" with "en" does NOT break a Russian idiom or fixed expression (e.g. "Смутного времени", "языков пламени", "в любой конец", "под завязку").
3. Otherwise set "ok": false.
4. Reply ONLY with a valid JSON object matching the schema.`

var langLayerVerifyResponseFormat = map[string]any{
	"type": "json_schema",
	"json_schema": map[string]any{
		"name":   "lang_layer_verify",
		"strict": true,
		"schema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"items": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"id":     map[string]any{"type": "integer"},
							"backRu": map[string]any{"type": "string"},
							"ok":     map[string]any{"type": "boolean"},
						},
						"required": []string{"id", "backRu", "ok"},
					},
				},
			},
			"required": []string{"items"},
		},
	},
}

// russianRootAlternations groups common suppletive or vowel/consonant-alternating Russian bases
// so inflected source forms reliably match dictionary glosses and back-translations.
var russianRootAlternations = [][]string{
	{"врем", "времен"},
	{"челов", "люд"},
	{"ребен", "дет"},
	{"огон", "огн"},
	{"ден", "дн"},
	{"сон", "сн"},
	{"пут", "путе"},
	{"рук", "руч"},
	{"ног", "нож"},
	{"конец", "конц"},
	{"отец", "отц"},
	{"рот", "рта", "рту", "ртом"},
	{"лоб", "лба", "лбу", "лбом"},
	{"ветер", "ветр"},
	{"камен", "камн"},
	{"земл", "земел"},
	{"окн", "окон"},
	{"письм", "писем"},
	{"угол", "угл"},
	{"песн", "песен"},
	{"кресл", "кресел"},
	{"масл", "масел"},
	{"чуд", "чудес"},
	{"неб", "небес"},
	{"ухо", "уш"},
	{"друг", "друз"},
	{"лиц", "лич"},
	{"язык", "языч"},
	{"плам", "пламен"},
	{"сердц", "сердец", "сердеч"},
	{"имя", "имен"},
	{"плем", "племен"},
	{"знам", "знамен"},
	{"стрем", "стремен"},
	{"сем", "семен"},
	{"идт", "шел", "шл", "пош", "ход"},
	{"брат", "взя", "возьм"},
	{"говор", "сказ"},
	{"вид", "увид"},
	{"ста", "станов"},
	{"муж", "мужч"},
}

// isGlossAlignedWithSource reports whether glossRu shares a lexical base with sourceText.
// It rejects shifted-batch mismatches (e.g. "времени" vs "ответ") and wrong back-translations
// (e.g. "сила" vs "душа", "городе" vs "страна").
func isGlossAlignedWithSource(sourceText, glossRu string) bool {
	srcTokens := extractRussianTokens(sourceText)
	glossTokens := extractRussianTokens(glossRu)
	if len(srcTokens) == 0 || len(glossTokens) == 0 {
		return false
	}
	for _, st := range srcTokens {
		if utf8.RuneCountInString(st) < 2 {
			continue
		}
		for _, gt := range glossTokens {
			if utf8.RuneCountInString(gt) < 2 {
				continue
			}
			if russianTokensAligned(st, gt) {
				return true
			}
		}
	}
	return false
}

func extractRussianTokens(s string) []string {
	norm := NormalizeRU(s)
	if norm == "" {
		return nil
	}
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for _, r := range norm {
		if isCyrillicLetter(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

func russianTokensAligned(a, b string) bool {
	if a == b {
		return true
	}
	sa := reflection.StemWord(a)
	sb := reflection.StemWord(b)
	if sa != "" && sb != "" {
		if sa == sb && utf8.RuneCountInString(sa) >= 2 {
			return true
		}
		// Allow one stem to be a prefix of the other when length >= 4 runes (e.g. "город" / "городишко").
		if strings.HasPrefix(sa, sb) && utf8.RuneCountInString(sb) >= 4 {
			return true
		}
		if strings.HasPrefix(sb, sa) && utf8.RuneCountInString(sa) >= 4 {
			return true
		}
	}

	ar := []rune(a)
	br := []rune(b)
	lcp := 0
	for lcp < len(ar) && lcp < len(br) && ar[lcp] == br[lcp] {
		lcp++
	}
	if lcp >= 4 {
		return true
	}
	if lcp >= 3 && minInt(len(ar), len(br)) <= 5 && absInt(len(ar)-len(br)) <= 2 {
		return true
	}

	for _, grp := range russianRootAlternations {
		matchA := false
		matchB := false
		for _, root := range grp {
			if strings.HasPrefix(a, root) || (sa != "" && strings.HasPrefix(sa, root)) {
				matchA = true
			}
			if strings.HasPrefix(b, root) || (sb != "" && strings.HasPrefix(sb, root)) {
				matchB = true
			}
		}
		if matchA && matchB {
			return true
		}
	}
	return false
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func containsCyrillic(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Cyrillic) {
			return true
		}
	}
	return false
}

// sanitizeEnglishIPA validates IPA formatting and rejects obvious hallucinations from small LLMs
// (such as Cyrillic text, Russian transliterations like "/ˈɡəʊ.rəʊ.d/" for "country",
// or incompatible initial consonants / diphthongs like "/ˈsaɪl/" for "soul").
// Returns "" when the IPA cannot be trusted so the UI simply omits it.
func sanitizeEnglishIPA(rawIPA, targetText string) string {
	ipa := strings.TrimSpace(rawIPA)
	if ipa == "" || containsCyrillic(ipa) {
		return ""
	}
	if !((strings.HasPrefix(ipa, "/") && strings.HasSuffix(ipa, "/")) ||
		(strings.HasPrefix(ipa, "[") && strings.HasSuffix(ipa, "]"))) {
		return ""
	}
	inner := strings.TrimSpace(ipa[1 : len(ipa)-1])
	if inner == "" || utf8.RuneCountInString(inner) > 48 {
		return ""
	}
	// Strip stress, length, and syllable markers to inspect leading phone.
	cleanIPA := stripIPAMarkers(strings.ToLower(inner))
	if cleanIPA == "" {
		return ""
	}

	// Only apply strict phonetic checks for single English words (Stage 1).
	words := strings.Fields(strings.ToLower(strings.TrimSpace(targetText)))
	if len(words) != 1 {
		return ipa
	}
	word := strings.Trim(words[0], "'-’")
	if word == "" {
		return ipa
	}

	// Reject /aɪ/ diphthong when spelling cannot possibly represent /aɪ/ (e.g. "soul" -> "/ˈsaɪl/").
	if (strings.Contains(cleanIPA, "aɪ") || strings.Contains(cleanIPA, "ai")) && !wordCanHaveAIDiphthong(word) {
		return ""
	}

	expectedOnsets := expectedIPAOnsets(word)
	if len(expectedOnsets) > 0 {
		firstRune := []rune(cleanIPA)[0]
		matched := false
		for _, onset := range expectedOnsets {
			if strings.HasPrefix(cleanIPA, onset) || (utf8.RuneCountInString(onset) == 1 && firstRune == []rune(onset)[0]) {
				matched = true
				break
			}
		}
		if !matched {
			return ""
		}
	}
	return ipa
}

func stripIPAMarkers(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case 'ˈ', 'ˌ', '.', ' ', '-', 'ː', ':', '(', ')':
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func wordCanHaveAIDiphthong(word string) bool {
	if strings.ContainsAny(word, "iy") {
		return true
	}
	for _, sub := range []string{"ei", "ae", "uy", "eye", "ais"} {
		if strings.Contains(word, sub) {
			return true
		}
	}
	return false
}

func expectedIPAOnsets(word string) []string {
	if len(word) == 0 {
		return nil
	}
	// Silent initial clusters & digraphs
	switch {
	case strings.HasPrefix(word, "kn"), strings.HasPrefix(word, "gn"), strings.HasPrefix(word, "pn"):
		return []string{"n"}
	case strings.HasPrefix(word, "wr"):
		return []string{"r", "ɹ"}
	case strings.HasPrefix(word, "ps"):
		return []string{"s"}
	case strings.HasPrefix(word, "ph"):
		return []string{"f"}
	case strings.HasPrefix(word, "th"):
		return []string{"θ", "ð", "t"}
	case strings.HasPrefix(word, "sh"):
		return []string{"ʃ"}
	case strings.HasPrefix(word, "ch"):
		return []string{"tʃ", "k", "ʃ"}
	case strings.HasPrefix(word, "wh"):
		return []string{"w", "h", "ʍ"}
	case strings.HasPrefix(word, "qu"):
		return []string{"k"}
	case strings.HasPrefix(word, "h"):
		// "hour", "honest", "heir", "honor" drop initial /h/.
		return nil
	case strings.HasPrefix(word, "o"):
		// "one" /wʌn/
		return nil
	}
	c := word[0]
	// Vowels can map to many IPA symbols; skip strict onset check.
	if strings.ContainsRune("aeiouy", rune(c)) {
		return nil
	}
	switch c {
	case 'b':
		return []string{"b"}
	case 'c':
		return []string{"k", "s", "ʃ", "tʃ"}
	case 'd':
		return []string{"d", "dʒ"}
	case 'f':
		return []string{"f"}
	case 'g':
		return []string{"ɡ", "g", "dʒ", "ʒ"}
	case 'j':
		return []string{"dʒ", "h", "j"}
	case 'k':
		return []string{"k"}
	case 'l':
		return []string{"l"}
	case 'm':
		return []string{"m"}
	case 'n':
		return []string{"n"}
	case 'p':
		return []string{"p"}
	case 'r':
		return []string{"r", "ɹ"}
	case 's':
		return []string{"s", "ʃ", "z", "ʒ"}
	case 't':
		return []string{"t", "tʃ", "ʃ"}
	case 'v':
		return []string{"v"}
	case 'w':
		return []string{"w"}
	case 'x':
		return []string{"z", "k", "ɛ", "e", "ɪ"}
	case 'z':
		return []string{"z", "s", "ts"}
	}
	return nil
}

// sanitizeDistractorsForTarget filters out Cyrillic tokens, duplicates, exact matches to
// targetText/lemma, and simple morphological variants (e.g. "flame" vs "flames").
func sanitizeDistractorsForTarget(raw []string, targetText, lemma string) []string {
	if len(raw) == 0 {
		return []string{}
	}
	tNorm := strings.ToLower(strings.TrimSpace(targetText))
	lNorm := strings.ToLower(strings.TrimSpace(lemma))
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, minInt(4, len(raw)))
	for _, d := range raw {
		clean := strings.TrimSpace(d)
		if clean == "" || containsCyrillic(clean) {
			continue
		}
		low := strings.ToLower(clean)
		if isSameEnglishVariant(low, tNorm) || isSameEnglishVariant(low, lNorm) {
			continue
		}
		if _, dup := seen[low]; dup {
			continue
		}
		seen[low] = struct{}{}
		out = append(out, clean)
		if len(out) >= 4 {
			break
		}
	}
	return out
}

func isSameEnglishVariant(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	for _, suf := range []string{"s", "es", "ed", "ing"} {
		if a == b+suf || b == a+suf {
			return true
		}
	}
	return false
}

// VerifySelectionsWithLLM performs a fast second-pass back-translation and contextual check.
// An item survives ONLY when the model sets ok=true AND backRu lexically aligns with sourceText.
// If an isolated verification batch times out while LM Studio remains online, that batch falls
// back to the already-applied deterministic filters rather than aborting the entire book.
func VerifySelectionsWithLLM(
	ctx context.Context,
	cfg models.ReflectionLLMSettings,
	candidates []Candidate,
	selections map[int]llmSelectionItem,
	batchSize int,
	concurrency int,
	onProgress func(doneBatches, totalBatches, kept int),
) (map[int]llmSelectionItem, string, error) {
	if len(selections) == 0 {
		return selections, cfg.Model, nil
	}
	if batchSize <= 0 {
		batchSize = 8
	}
	if concurrency <= 0 {
		concurrency = DefaultConcurrency
	}

	candByID := make(map[int]Candidate, len(candidates))
	for _, c := range candidates {
		candByID[c.ID] = c
	}

	pairs := make([]llmVerifyPromptItem, 0, len(selections))
	for _, c := range candidates {
		sel, ok := selections[c.ID]
		if !ok {
			continue
		}
		pairs = append(pairs, llmVerifyPromptItem{
			ID:       c.ID,
			Ru:       c.SourceText,
			En:       sel.TargetText,
			Sentence: c.SentenceText,
		})
	}
	if len(pairs) == 0 {
		return map[int]llmSelectionItem{}, cfg.Model, nil
	}

	batches := make([][]llmVerifyPromptItem, 0, (len(pairs)+batchSize-1)/batchSize)
	for start := 0; start < len(pairs); start += batchSize {
		end := minInt(len(pairs), start+batchSize)
		batches = append(batches, pairs[start:end])
	}
	totalBatches := len(batches)
	workers := minInt(concurrency, totalBatches)

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan []llmVerifyPromptItem, totalBatches)
	for _, b := range batches {
		jobs <- b
	}
	close(jobs)

	var (
		mu          sync.Mutex
		verified    = make(map[int]llmSelectionItem, len(pairs))
		usedModel   string
		doneBatches int
		fatalErr    error
		wg          sync.WaitGroup
	)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for batch := range jobs {
				if runCtx.Err() != nil {
					return
				}
				approvedIDs, modelName, err := verifyBatch(runCtx, cfg, batch, candByID)

				mu.Lock()
				if modelName != "" {
					usedModel = modelName
				}
				if fatalErr != nil {
					mu.Unlock()
					return
				}
				doneBatches++

				if err != nil {
					if runCtx.Err() != nil {
						mu.Unlock()
						return
					}
					if errors.Is(err, reflection.ErrLMStudioUnavailable) {
						probe := reflection.ProbeLMStudio(runCtx, cfg.BaseURL)
						if !probe.Available {
							fatalErr = err
							cancel()
							mu.Unlock()
							return
						}
					}
					// Isolated verification failure/timeout: fall back to deterministic filters for this batch.
					for _, it := range batch {
						if sel, ok := selections[it.ID]; ok {
							verified[it.ID] = sel
						}
					}
				} else {
					for id := range approvedIDs {
						if sel, ok := selections[id]; ok {
							verified[id] = sel
						}
					}
				}

				if onProgress != nil {
					onProgress(doneBatches, totalBatches, len(verified))
				}
				mu.Unlock()
			}
		}()
	}

	wg.Wait()
	if fatalErr != nil {
		return nil, usedModel, fatalErr
	}
	if ctx.Err() != nil {
		return nil, usedModel, ctx.Err()
	}
	return verified, usedModel, nil
}

func verifyBatch(
	ctx context.Context,
	cfg models.ReflectionLLMSettings,
	batch []llmVerifyPromptItem,
	candByID map[int]Candidate,
) (map[int]struct{}, string, error) {
	reqBytes, err := json.Marshal(llmVerifyRequest{Items: batch})
	if err != nil {
		return nil, "", fmt.Errorf("marshal verify batch: %w", err)
	}
	messages := []reflection.ChatMessage{
		{Role: "system", Content: langLayerVerifySystemPrompt},
		{Role: "user", Content: "Verify these Russian-to-English substitutions strictly by id:\n" + string(reqBytes)},
	}
	raw, model, err := reflection.ChatCompletionStructured(ctx, cfg, messages, 0.0, 1200, langLayerVerifyResponseFormat)
	if err != nil {
		return nil, model, err
	}
	approved, parseErr := parseVerifyJSON(raw, candByID)
	if parseErr != nil {
		return nil, model, parseErr
	}
	return approved, model, nil
}

func parseVerifyJSON(raw string, candByID map[int]Candidate) (map[int]struct{}, error) {
	jsonSlice, ok := reflection.ExtractJSONObject(raw)
	if !ok {
		return nil, fmt.Errorf("no JSON object found in verification response")
	}
	dec := json.NewDecoder(strings.NewReader(jsonSlice))
	var resp llmVerifyResponse
	if err := dec.Decode(&resp); err != nil {
		return nil, fmt.Errorf("decode verification JSON: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("unexpected trailing data after verification JSON")
	}
	if resp.Items == nil {
		return nil, fmt.Errorf("missing required 'items' array in verification response")
	}

	approved := make(map[int]struct{}, len(resp.Items))
	for _, item := range resp.Items {
		cand, exists := candByID[item.ID]
		if !exists {
			continue
		}
		if !item.OK {
			continue
		}
		if !isGlossAlignedWithSource(cand.SourceText, item.BackRu) {
			continue
		}
		approved[item.ID] = struct{}{}
	}
	return approved, nil
}
