package langlayer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode"

	"MyRreader/internal/models"
	"MyRreader/internal/reflection"
)

type llmBatchRequest struct {
	Items []llmCandidatePromptItem `json:"items"`
}

type llmCandidatePromptItem struct {
	ID         int    `json:"id"`
	SourceText string `json:"sourceText"`
	Kind       string `json:"kind"`
	Stage      int    `json:"stage"`
	Sentence   string `json:"sentence"`
}

type llmBatchResponse struct {
	Items []llmSelectionItem `json:"items"`
}

type llmSelectionItem struct {
	ID          int              `json:"id"`
	Accept      *bool            `json:"accept,omitempty"`
	SourceText  string           `json:"sourceText,omitempty"`
	Stage       int              `json:"stage"`
	Kind        string           `json:"kind"`
	TargetText  string           `json:"targetText"`
	Lemma       string           `json:"lemma"`
	Priority    int              `json:"priority"`
	Gloss       LayerGloss       `json:"gloss"`
	CheckPrompt LayerCheckPrompt `json:"checkPrompt"`
}

const langLayerSystemPrompt = `You are a bilingual English-in-Context (i+1 code-switching) selector for Russian books.
Rules:
1. You receive numbered Russian candidates with their sentence context.
2. NEVER rewrite source sentences, NEVER output character offsets, NEVER invent new IDs.
3. For EVERY item, echo the exact input "sourceText" matching its "id" so IDs never shift.
4. For each suitable candidate, return an English substitution matching its EXACT part of speech, grammatical role, and meaning in the sentence (e.g. a verb cannot become a noun like "начали" -> "beginning").
5. STRICTLY set "accept": false if ANY holds:
   - the word is part of an idiom, fixed expression, or metaphor that breaks when partially translated (e.g. "Смутного времени", "языков пламени", "в любой конец", "под завязку");
   - proper name, historical title, slang, awkward phrasing, or ambiguous context;
   - you are not 100% confident of the exact English translation (NEVER guess a similar-sounding word like "сила" -> "soul" or "город" -> "country").
6. Stage 1 = single English word (kind "word"); Stage 2 = simple 2-word collocation (kind "chunk").
7. Language rules for EVERY accepted item:
   - "sourceText": exact Russian candidate text copied from input.
   - "targetText": English word or 2-word chunk matching sentence context.
   - "lemma": lowercase English dictionary base form (Latin ASCII letters only, NEVER Russian).
   - "priority": integer 1..100 rating learning value (typically 70..95).
   - "gloss.ru": Russian dictionary base form (lemma, e.g. "город" NOT "городе", "сила" NOT "силы") of the candidate in context.
   - "gloss.hint": concise Russian grammar/meaning hint (e.g. "сущ.; оконный проём").
   - "gloss.ipa": REAL English IPA transcription of "targetText" (e.g. "/ˈwɪn.doʊ/"). NEVER transliterate the Russian word!
   - "checkPrompt.sentence": a NEW short English sentence containing "___" in place of targetText (NEVER copy the Russian source sentence).
   - "checkPrompt.distractors": 3 English distractor words of the same part of speech. NEVER include targetText, lemma, or any correct translation/synonym of sourceText in distractors.
8. Reply ONLY with a valid JSON object matching the schema. Example:
{"items":[{"id":1,"accept":true,"sourceText":"окно","stage":1,"kind":"word","targetText":"window","lemma":"window","priority":88,"gloss":{"ru":"окно","hint":"сущ.; оконный проём","ipa":"/ˈwɪn.doʊ/"},"checkPrompt":{"sentence":"She opened the ___ to let fresh air in.","distractors":["table","river","jacket"]}}]}`

var langLayerResponseFormat = map[string]any{
	"type": "json_schema",
	"json_schema": map[string]any{
		"name":   "lang_layer_batch",
		"strict": true,
		"schema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"items": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"id":         map[string]any{"type": "integer"},
							"accept":     map[string]any{"type": "boolean"},
							"sourceText": map[string]any{"type": "string"},
							"stage":      map[string]any{"type": "integer"},
							"kind":       map[string]any{"type": "string", "enum": []string{"word", "chunk"}},
							"targetText": map[string]any{"type": "string"},
							"lemma":      map[string]any{"type": "string"},
							"priority":   map[string]any{"type": "integer"},
							"gloss": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"ru":   map[string]any{"type": "string"},
									"hint": map[string]any{"type": "string"},
									"ipa":  map[string]any{"type": "string"},
								},
								"required": []string{"ru", "hint", "ipa"},
							},
							"checkPrompt": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"sentence": map[string]any{"type": "string"},
									"distractors": map[string]any{
										"type":  "array",
										"items": map[string]any{"type": "string"},
									},
								},
								"required": []string{"sentence", "distractors"},
							},
						},
						"required": []string{"id", "accept", "sourceText", "stage", "kind", "targetText", "lemma", "priority", "gloss", "checkPrompt"},
					},
				},
			},
			"required": []string{"items"},
		},
	},
}

const maxConsecutiveBatchErrors = 3

// SelectCandidatesWithLLM submits numbered candidates in batches to LM Studio /v1
// (via internal/reflection/llm.go) with strict JSON validation by candidate ID and a retry loop.
// Returns (acceptedByID, selectedModel, err). Unavailability wraps reflection.ErrLMStudioUnavailable.
func SelectCandidatesWithLLM(
	ctx context.Context,
	cfg models.ReflectionLLMSettings,
	candidates []Candidate,
	batchSize int,
	maxRetries int,
) (map[int]llmSelectionItem, string, error) {
	return SelectCandidatesWithLLMProgress(ctx, cfg, candidates, batchSize, maxRetries, nil)
}

// SelectCandidatesWithLLMProgress behaves like SelectCandidatesWithLLM, uses non-thinking mode
// for reasoning models, splits timed-out batches while LM Studio remains reachable, skips isolated
// failing batches (aborting only after 3 consecutive failures or server outage), and reports progress.
func SelectCandidatesWithLLMProgress(
	ctx context.Context,
	cfg models.ReflectionLLMSettings,
	candidates []Candidate,
	batchSize int,
	maxRetries int,
	onProgress func(doneBatches, totalBatches, accepted int),
) (map[int]llmSelectionItem, string, error) {
	return SelectCandidatesWithLLMConcurrent(ctx, cfg, candidates, batchSize, maxRetries, 1, onProgress)
}

// SelectCandidatesWithLLMConcurrent processes batches in parallel using up to concurrency worker goroutines,
// enforcing structured JSON output, non-thinking mode, resilient splitting on isolated timeouts, and progress callbacks.
func SelectCandidatesWithLLMConcurrent(
	ctx context.Context,
	cfg models.ReflectionLLMSettings,
	candidates []Candidate,
	batchSize int,
	maxRetries int,
	concurrency int,
	onProgress func(doneBatches, totalBatches, accepted int),
) (map[int]llmSelectionItem, string, error) {
	if len(candidates) == 0 {
		return map[int]llmSelectionItem{}, cfg.Model, nil
	}
	if batchSize <= 0 {
		batchSize = DefaultBatchSize
	}
	if maxRetries < 0 {
		maxRetries = DefaultMaxRetries
	}
	if concurrency <= 0 {
		concurrency = DefaultConcurrency
	}

	batches := make([][]Candidate, 0, (len(candidates)+batchSize-1)/batchSize)
	for start := 0; start < len(candidates); start += batchSize {
		end := minInt(len(candidates), start+batchSize)
		batches = append(batches, candidates[start:end])
	}
	totalBatches := len(batches)
	workers := minInt(concurrency, totalBatches)

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan []Candidate, totalBatches)
	for _, b := range batches {
		jobs <- b
	}
	close(jobs)

	var (
		mu                sync.Mutex
		accepted          = make(map[int]llmSelectionItem, len(candidates))
		usedModel         string
		doneBatches       int
		consecutiveErrors int
		fatalErr          error
		wg                sync.WaitGroup
	)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for batch := range jobs {
				if runCtx.Err() != nil {
					return
				}

				batchMap, modelName, err := selectBatchResilient(runCtx, cfg, batch, maxRetries)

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
						if !isDeadlineExceededErr(err) {
							fatalErr = err
							cancel()
							mu.Unlock()
							return
						}
						probe := reflection.ProbeLMStudio(runCtx, cfg.BaseURL)
						if !probe.Available {
							fatalErr = err
							cancel()
							mu.Unlock()
							return
						}
					}
					consecutiveErrors++
					if consecutiveErrors >= maxConsecutiveBatchErrors {
						fatalErr = err
						cancel()
						mu.Unlock()
						return
					}
				} else {
					consecutiveErrors = 0
					for id, item := range batchMap {
						accepted[id] = item
					}
				}

				if onProgress != nil {
					onProgress(doneBatches, totalBatches, len(accepted))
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
	return accepted, usedModel, nil
}

func isDeadlineExceededErr(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, context.DeadlineExceeded) || strings.Contains(strings.ToLower(err.Error()), "context deadline exceeded")
}

func selectBatchResilient(
	ctx context.Context,
	cfg models.ReflectionLLMSettings,
	batch []Candidate,
	maxRetries int,
) (map[int]llmSelectionItem, string, error) {
	batchMap, modelName, err := selectBatchWithRetry(ctx, cfg, batch, maxRetries)
	if err == nil {
		return batchMap, modelName, nil
	}
	if ctx.Err() != nil || !isDeadlineExceededErr(err) || len(batch) <= 2 {
		return nil, modelName, err
	}
	// Server may still be alive and simply choked on this batch size: probe before splitting.
	probe := reflection.ProbeLMStudio(ctx, cfg.BaseURL)
	if !probe.Available {
		return nil, modelName, err
	}

	mid := len(batch) / 2
	merged := make(map[int]llmSelectionItem, len(batch))
	lastModel := modelName
	var lastErr error
	anySucceeded := false

	for _, half := range [][]Candidate{batch[:mid], batch[mid:]} {
		hMap, hModel, hErr := selectBatchResilient(ctx, cfg, half, maxRetries)
		if hModel != "" {
			lastModel = hModel
		}
		if hErr != nil {
			if ctx.Err() != nil {
				return nil, lastModel, hErr
			}
			if errors.Is(hErr, reflection.ErrLMStudioUnavailable) && !isDeadlineExceededErr(hErr) {
				return nil, lastModel, hErr
			}
			lastErr = hErr
			continue
		}
		anySucceeded = true
		for id, item := range hMap {
			merged[id] = item
		}
	}
	if anySucceeded {
		return merged, lastModel, nil
	}
	if lastErr != nil {
		return nil, lastModel, lastErr
	}
	return nil, lastModel, err
}

func selectBatchWithRetry(
	ctx context.Context,
	cfg models.ReflectionLLMSettings,
	batch []Candidate,
	maxRetries int,
) (map[int]llmSelectionItem, string, error) {
	promptItems := make([]llmCandidatePromptItem, len(batch))
	validIDs := make(map[int]Candidate, len(batch))
	for i, c := range batch {
		promptItems[i] = llmCandidatePromptItem{
			ID:         c.ID,
			SourceText: c.SourceText,
			Kind:       c.SuggestedKind,
			Stage:      c.SuggestedStage,
			Sentence:   c.SentenceText,
		}
		validIDs[c.ID] = c
	}
	reqBytes, err := json.Marshal(llmBatchRequest{Items: promptItems})
	if err != nil {
		return nil, "", fmt.Errorf("marshal candidate batch: %w", err)
	}

	messages := []reflection.ChatMessage{
		{Role: "system", Content: langLayerSystemPrompt},
		{Role: "user", Content: "Select English i+1 substitutions strictly by candidate id:\n" + string(reqBytes)},
	}

	var lastErr error
	var lastModel string
	for attempt := 0; attempt <= maxRetries; attempt++ {
		raw, model, err := reflection.ChatCompletionStructured(ctx, cfg, messages, 0.15, 2800, langLayerResponseFormat)
		if model != "" {
			lastModel = model
		}
		if err != nil {
			if errors.Is(err, reflection.ErrLMStudioUnavailable) {
				return nil, lastModel, err
			}
			lastErr = err
		} else {
			parsed, parseErr := parseSelectionsJSON(raw, validIDs)
			if parseErr == nil {
				return parsed, lastModel, nil
			}
			lastErr = parseErr
		}

		if attempt < maxRetries {
			messages = append(messages,
				reflection.ChatMessage{
					Role:    "user",
					Content: fmt.Sprintf("Previous output failed strict JSON validation (%s). Return ONLY valid JSON {\"items\":[...]} using only provided ids.", lastErr.Error()),
				},
			)
		}
	}
	return nil, lastModel, fmt.Errorf("LM Studio returned invalid JSON after %d attempts: %w", maxRetries+1, lastErr)
}

func parseSelectionsJSON(raw string, validIDs map[int]Candidate) (map[int]llmSelectionItem, error) {
	jsonSlice, ok := reflection.ExtractJSONObject(raw)
	if !ok {
		return nil, fmt.Errorf("no JSON object found in response")
	}

	dec := json.NewDecoder(strings.NewReader(jsonSlice))
	var resp llmBatchResponse
	if err := dec.Decode(&resp); err != nil {
		return nil, fmt.Errorf("decode JSON: %w", err)
	}
	// Reject trailing garbage tokens after the JSON object.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("unexpected trailing data after JSON object")
	}
	if resp.Items == nil {
		return nil, fmt.Errorf("missing required 'items' array")
	}

	seen := make(map[int]struct{}, len(resp.Items))
	result := make(map[int]llmSelectionItem, len(resp.Items))
	for idx, item := range resp.Items {
		if _, ok := validIDs[item.ID]; !ok {
			return nil, fmt.Errorf("items[%d]: unknown candidate id %d", idx, item.ID)
		}
		if _, dup := seen[item.ID]; dup {
			return nil, fmt.Errorf("items[%d]: duplicate candidate id %d", idx, item.ID)
		}
		seen[item.ID] = struct{}{}

		if item.Accept != nil && !*item.Accept {
			continue
		}

		cand := validIDs[item.ID]
		// Echo check: reject items where the model shifted id <-> sourceText in the batch.
		if strings.TrimSpace(item.SourceText) != "" && NormalizeRU(item.SourceText) != NormalizeRU(cand.SourceText) {
			continue
		}

		item.TargetText = strings.Join(strings.Fields(item.TargetText), " ")
		item.Lemma = strings.ToLower(strings.Join(strings.Fields(item.Lemma), " "))
		item.Kind = strings.ToLower(strings.TrimSpace(item.Kind))
		item.Gloss.Ru = strings.TrimSpace(item.Gloss.Ru)
		item.Gloss.Hint = strings.TrimSpace(item.Gloss.Hint)
		item.Gloss.IPA = strings.TrimSpace(item.Gloss.IPA)
		item.CheckPrompt.Sentence = strings.TrimSpace(item.CheckPrompt.Sentence)

		if item.Stage != 1 && item.Stage != 2 {
			return nil, fmt.Errorf("items[%d] (id=%d): invalid stage %d", idx, item.ID, item.Stage)
		}
		if item.Kind != models.LangEntryKindWord && item.Kind != models.LangEntryKindChunk {
			return nil, fmt.Errorf("items[%d] (id=%d): invalid kind %q", idx, item.ID, item.Kind)
		}
		if item.Priority == 0 {
			item.Priority = 75
		} else if item.Priority < 1 {
			item.Priority = 1
		} else if item.Priority > 100 {
			item.Priority = 100
		}
		if !isValidEnglishTarget(item.TargetText, item.Kind) {
			return nil, fmt.Errorf("items[%d] (id=%d): invalid English targetText %q", idx, item.ID, item.TargetText)
		}
		if !isValidEnglishLemma(item.Lemma) {
			// Models occasionally put the Russian word into lemma even when targetText is valid English;
			// normalize from targetText instead of rejecting and retrying the entire batch.
			item.Lemma = strings.ToLower(item.TargetText)
			if !isValidEnglishLemma(item.Lemma) {
				return nil, fmt.Errorf("items[%d] (id=%d): invalid lemma %q", idx, item.ID, item.Lemma)
			}
		}
		if item.Gloss.Ru == "" {
			return nil, fmt.Errorf("items[%d] (id=%d): empty gloss.ru", idx, item.ID)
		}
		// Reject shifted/hallucinated glosses whose Russian meaning is unrelated to sourceText.
		if !isGlossAlignedWithSource(cand.SourceText, item.Gloss.Ru) {
			continue
		}

		// Prefer offline CMUdict IPA dictionary; strip broken/hallucinated fallback IPA and filter distractors.
		item.Gloss.IPA = ResolveEnglishIPA(item.Gloss.IPA, item.TargetText)
		item.CheckPrompt.Distractors = sanitizeDistractorsForTarget(item.CheckPrompt.Distractors, item.TargetText, item.Lemma)
		result[item.ID] = item
	}
	return result, nil
}

func isValidEnglishTarget(s, kind string) bool {
	if s == "" || len(s) > 40 {
		return false
	}
	hasLatin := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasLatin = true
			continue
		}
		if r == ' ' || r == '-' || r == '\'' || r == '’' {
			continue
		}
		if unicode.In(r, unicode.Cyrillic) {
			return false
		}
		return false
	}
	if !hasLatin {
		return false
	}
	words := strings.Fields(s)
	if kind == models.LangEntryKindWord && len(words) != 1 {
		return false
	}
	if kind == models.LangEntryKindChunk && (len(words) < 1 || len(words) > 2) {
		return false
	}
	return true
}

func isValidEnglishLemma(s string) bool {
	if s == "" || len(s) > 40 {
		return false
	}
	hasLatin := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasLatin = true
			continue
		}
		if r == ' ' || r == '-' || r == '\'' || r == '’' {
			continue
		}
		return false
	}
	return hasLatin
}

// MarshalLayerPretty formats LayerFile deterministically with readable indentation.
func MarshalLayerPretty(layer *LayerFile) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(layer); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
