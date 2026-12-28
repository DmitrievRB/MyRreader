package reflection

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"MyRreader/internal/models"
)

const (
	llmProbeTimeout       = 2500 * time.Millisecond
	llmDefaultChatTimeout = 25 * time.Second
	llmHelperChatTimeout  = 60 * time.Second
	llmMaxResponseBytes   = 2 << 20 // 2 MiB
)

// ErrLMStudioUnavailable signals that the local LM Studio server or a non-embedding chat model
// could not be reached or selected.
var ErrLMStudioUnavailable = errors.New("LM Studio unavailable")

// ChatMessage represents a single OpenAI-compatible chat message.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// NormalizeBaseURL ensures an OpenAI-compatible base URL defaults to http://127.0.0.1:1234/v1
// and appends /v1 when only a host:port root URL is provided.
func NormalizeBaseURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return models.DefaultLMStudioURL
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return strings.TrimRight(s, "/")
	}
	p := strings.TrimRight(u.Path, "/")
	if p == "" {
		u.Path = "/v1"
	} else {
		u.Path = p
	}
	return strings.TrimRight(u.String(), "/")
}

type openAIModelsResp struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

type openAIChatReq struct {
	Model           string        `json:"model"`
	Messages        []ChatMessage `json:"messages"`
	Temperature     float64       `json:"temperature"`
	MaxTokens       int           `json:"max_tokens,omitempty"`
	ReasoningEffort string        `json:"reasoning_effort,omitempty"`
	ResponseFormat  any           `json:"response_format,omitempty"`
}

type openAIChatResp struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type llmEnrichmentPayload struct {
	Overview string `json:"overview"`
	Clusters []struct {
		Index   int    `json:"index"`
		Title   string `json:"title"`
		Insight string `json:"insight"`
	} `json:"clusters"`
	MetaTags []struct {
		Index     int    `json:"index"`
		Name      string `json:"name"`
		Rationale string `json:"rationale"`
	} `json:"metaTags"`
	Axes []struct {
		Index       int    `json:"index"`
		Title       string `json:"title"`
		Description string `json:"description"`
	} `json:"axes"`
}

// ProbeLMStudio checks an OpenAI-compatible /v1/models endpoint and auto-selects a chat model.
func ProbeLMStudio(ctx context.Context, baseURL string) models.LLMProbeResult {
	normURL := NormalizeBaseURL(baseURL)
	res := models.LLMProbeResult{
		BaseURL: normURL,
		Models:  []string{},
	}

	probeCtx, cancel := context.WithTimeout(ctx, llmProbeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, normURL+"/models", nil)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: llmProbeTimeout}
	resp, err := client.Do(req)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, llmMaxResponseBytes))
	if err != nil {
		res.Error = err.Error()
		return res
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		res.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return res
	}

	var parsed openAIModelsResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		res.Error = fmt.Sprintf("invalid /models JSON: %v", err)
		return res
	}

	all := make([]string, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		id := strings.TrimSpace(m.ID)
		if id != "" {
			all = append(all, id)
		}
	}
	res.Models = all
	if len(all) == 0 {
		res.Error = "в LM Studio не загружена ни одна модель"
		return res
	}

	res.Available = true
	res.SelectedModel = ChooseBestModel(all, "")
	return res
}

// ChooseBestModel selects preferred if available, otherwise the first non-embedding model
// (falling back to the first reported model for backwards compatibility with reflection probes).
func ChooseBestModel(modelsList []string, preferred string) string {
	pref := strings.TrimSpace(preferred)
	if pref != "" {
		for _, m := range modelsList {
			if m == pref {
				return m
			}
		}
	}
	for _, m := range modelsList {
		if !IsEmbeddingModelID(m) {
			return m
		}
	}
	if len(modelsList) > 0 {
		return modelsList[0]
	}
	return ""
}

// ChooseChatModel selects a non-embedding chat model, returning "" if none are available.
func ChooseChatModel(modelsList []string, preferred string) string {
	pref := strings.TrimSpace(preferred)
	if pref != "" && !IsEmbeddingModelID(pref) {
		for _, m := range modelsList {
			if m == pref {
				return m
			}
		}
	}
	for _, m := range modelsList {
		if !IsEmbeddingModelID(m) {
			return m
		}
	}
	return ""
}

// IsEmbeddingModelID reports whether model ID looks like an embedding or rerank model.
func IsEmbeddingModelID(id string) bool {
	low := strings.ToLower(id)
	return strings.Contains(low, "embed") ||
		strings.Contains(low, "bge-") ||
		strings.Contains(low, "e5-") ||
		strings.Contains(low, "rerank")
}

// ChatCompletion probes LM Studio, picks a non-embedding chat model, and invokes /v1/chat/completions.
// Connection/probe/HTTP failures wrap ErrLMStudioUnavailable so callers can queue work cleanly.
func ChatCompletion(
	ctx context.Context,
	cfg models.ReflectionLLMSettings,
	messages []ChatMessage,
	temperature float64,
	maxTokens int,
) (string, string, error) {
	return chatCompletionWithOptions(ctx, cfg, messages, temperature, maxTokens, "", nil)
}

// ChatCompletionNoThink behaves like ChatCompletion but sends reasoning_effort: "none"
// so reasoning models (e.g. Qwen3/3.5/3.8) return structured JSON immediately without wasting time/tokens on thinking.
func ChatCompletionNoThink(
	ctx context.Context,
	cfg models.ReflectionLLMSettings,
	messages []ChatMessage,
	temperature float64,
	maxTokens int,
) (string, string, error) {
	return chatCompletionWithOptions(ctx, cfg, messages, temperature, maxTokens, "none", nil)
}

// ChatCompletionStructured behaves like ChatCompletionNoThink and passes response_format
// for grammar-constrained JSON output. If the server rejects response_format with HTTP 400,
// it transparently retries once without response_format.
func ChatCompletionStructured(
	ctx context.Context,
	cfg models.ReflectionLLMSettings,
	messages []ChatMessage,
	temperature float64,
	maxTokens int,
	responseFormat any,
) (string, string, error) {
	return chatCompletionWithOptions(ctx, cfg, messages, temperature, maxTokens, "none", responseFormat)
}

func chatCompletionWithOptions(
	ctx context.Context,
	cfg models.ReflectionLLMSettings,
	messages []ChatMessage,
	temperature float64,
	maxTokens int,
	reasoningEffort string,
	responseFormat any,
) (string, string, error) {
	normURL := NormalizeBaseURL(cfg.BaseURL)
	chosenModel := strings.TrimSpace(cfg.Model)
	if chosenModel == "" || IsEmbeddingModelID(chosenModel) {
		probe := ProbeLMStudio(ctx, normURL)
		if !probe.Available || len(probe.Models) == 0 {
			if probe.Error != "" {
				return "", "", fmt.Errorf("%w: %s", ErrLMStudioUnavailable, probe.Error)
			}
			return "", "", fmt.Errorf("%w: no models loaded", ErrLMStudioUnavailable)
		}
		normURL = probe.BaseURL
		chosenModel = ChooseChatModel(probe.Models, cfg.Model)
		if chosenModel == "" {
			return "", "", fmt.Errorf("%w: no non-embedding chat model loaded", ErrLMStudioUnavailable)
		}
	}

	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = llmHelperChatTimeout
	}
	chatCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	reqBody := openAIChatReq{
		Model:           chosenModel,
		Messages:        messages,
		Temperature:     temperature,
		MaxTokens:       maxTokens,
		ReasoningEffort: reasoningEffort,
		ResponseFormat:  responseFormat,
	}
	payloadBytes, err := json.Marshal(reqBody)
	if err != nil {
		return "", chosenModel, fmt.Errorf("marshal chat request: %w", err)
	}

	req, err := http.NewRequestWithContext(chatCtx, http.MethodPost, normURL+"/chat/completions", bytes.NewReader(payloadBytes))
	if err != nil {
		return "", chosenModel, fmt.Errorf("build chat request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", chosenModel, fmt.Errorf("%w: %v", ErrLMStudioUnavailable, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, llmMaxResponseBytes))
	if err != nil {
		return "", chosenModel, fmt.Errorf("%w: read response: %v", ErrLMStudioUnavailable, err)
	}
	if resp.StatusCode == http.StatusBadRequest && responseFormat != nil {
		return chatCompletionWithOptions(ctx, cfg, messages, temperature, maxTokens, reasoningEffort, nil)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", chosenModel, fmt.Errorf("%w: HTTP %d", ErrLMStudioUnavailable, resp.StatusCode)
	}

	var chatResp openAIChatResp
	if err := json.Unmarshal(respBytes, &chatResp); err != nil {
		return "", chosenModel, fmt.Errorf("invalid chat response JSON: %w", err)
	}
	if chatResp.Error != nil && strings.TrimSpace(chatResp.Error.Message) != "" {
		return "", chosenModel, fmt.Errorf("%w: %s", ErrLMStudioUnavailable, strings.TrimSpace(chatResp.Error.Message))
	}
	if len(chatResp.Choices) == 0 {
		return "", chosenModel, fmt.Errorf("empty choices in chat response")
	}
	return chatResp.Choices[0].Message.Content, chosenModel, nil
}

// EnrichSummaryWithLLM optionally enhances titles, meta-tag names, and cross-cutting axis descriptions
// using any loaded model in a local OpenAI-compatible LM Studio server, automatically falling back
// to the pure Go summary when unavailable.
func EnrichSummaryWithLLM(
	ctx context.Context,
	cfg models.ReflectionLLMSettings,
	summary *models.ReflectionSummary,
	quotes []models.Quote,
) {
	if summary == nil {
		return
	}
	if !cfg.Enabled {
		summary.LLMStatus = "disabled"
		summary.LLMMessage = "Локальное LLM-обогащение отключено — использован автономный Go-движок"
		return
	}
	if summary.QuotesScanned == 0 {
		summary.LLMStatus = "disabled"
		summary.LLMMessage = "Нет записей для LLM-обогащения"
		return
	}

	probe := ProbeLMStudio(ctx, cfg.BaseURL)
	if !probe.Available || len(probe.Models) == 0 {
		summary.LLMStatus = "fallback"
		summary.LLMMessage = "LM Studio недоступен — применён автономный Go-движок"
		if probe.Error != "" {
			summary.LLMMessage = fmt.Sprintf("LM Studio недоступен (%s) — применён автономный Go-движок", probe.Error)
		}
		return
	}

	chosenModel := ChooseBestModel(probe.Models, cfg.Model)
	if chosenModel == "" {
		summary.LLMStatus = "fallback"
		summary.LLMMessage = "Не выбрана чат-модель в LM Studio — применён автономный Go-движок"
		return
	}

	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = llmDefaultChatTimeout
	}
	chatCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	prompt := buildLLMEnrichmentPrompt(*summary, quotes)
	reqBody := openAIChatReq{
		Model: chosenModel,
		Messages: []ChatMessage{
			{
				Role: "system",
				Content: "Ты аналитик личной библиотеки. Отвечай ТОЛЬКО валидным JSON без пояснений и без markdown-разметки. " +
					"Сформулируй лаконичные, точные русские названия для уже найденных кластеров, зонтичных метатегов и сквозных осей. " +
					"Не придумывай новые цитаты и не меняй смысл исходных данных.",
			},
			{
				Role:    "user",
				Content: prompt,
			},
		},
		Temperature: 0.2,
		MaxTokens:   900,
	}

	payloadBytes, err := json.Marshal(reqBody)
	if err != nil {
		summary.LLMStatus = "fallback"
		summary.LLMMessage = "Ошибка подготовки запроса к LM Studio — применён Go-движок"
		return
	}

	req, err := http.NewRequestWithContext(chatCtx, http.MethodPost, probe.BaseURL+"/chat/completions", bytes.NewReader(payloadBytes))
	if err != nil {
		summary.LLMStatus = "fallback"
		summary.LLMMessage = "Ошибка запроса к LM Studio — применён Go-движок"
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		summary.LLMStatus = "fallback"
		summary.LLMMessage = fmt.Sprintf("LM Studio не ответил (%v) — применён Go-движок", err)
		return
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, llmMaxResponseBytes))
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		summary.LLMStatus = "fallback"
		summary.LLMMessage = fmt.Sprintf("LM Studio вернул ошибку (HTTP %d) — применён Go-движок", resp.StatusCode)
		return
	}

	var chatResp openAIChatResp
	if err := json.Unmarshal(respBytes, &chatResp); err != nil || len(chatResp.Choices) == 0 {
		summary.LLMStatus = "fallback"
		summary.LLMMessage = "Некорректный ответ LM Studio — применён Go-движок"
		return
	}

	rawContent := chatResp.Choices[0].Message.Content
	parsed, ok := parseLLMEnrichmentJSON(rawContent)
	if !ok {
		summary.LLMStatus = "fallback"
		summary.LLMMessage = fmt.Sprintf("Модель %s вернула неструктурированный ответ — применён Go-движок", chosenModel)
		return
	}

	applyLLMEnrichment(summary, parsed)
	summary.LLMStatus = "used"
	summary.LLMModel = chosenModel
	summary.LLMMessage = fmt.Sprintf("Смысловое обогащение выполнено моделью %s", chosenModel)
}

func buildLLMEnrichmentPrompt(summary models.ReflectionSummary, quotes []models.Quote) string {
	quoteMap := make(map[int64]models.Quote, len(quotes))
	for _, q := range quotes {
		quoteMap[q.ID] = q
	}

	type clusterIn struct {
		Index          int      `json:"index"`
		CurrentTitle   string   `json:"currentTitle"`
		Keywords       []string `json:"keywords"`
		Representative string   `json:"representative"`
		Tags           []string `json:"tags"`
	}
	type metaIn struct {
		Index       int      `json:"index"`
		CurrentName string   `json:"currentName"`
		MemberTags  []string `json:"memberTags"`
		ActionType  string   `json:"actionType"`
	}
	type axisIn struct {
		Index          int      `json:"index"`
		CurrentTitle   string   `json:"currentTitle"`
		Buckets        []string `json:"buckets"`
		Representative string   `json:"representative"`
	}

	cList := make([]clusterIn, 0, minInt(len(summary.Clusters), 8))
	for i := 0; i < len(summary.Clusters) && i < 8; i++ {
		c := summary.Clusters[i]
		cList = append(cList, clusterIn{
			Index:          i,
			CurrentTitle:   c.Title,
			Keywords:       c.Keywords,
			Representative: trimRunes(c.Representative, 160),
			Tags:           c.TagNames,
		})
	}

	mList := make([]metaIn, 0, minInt(len(summary.MetaTagProposals), 6))
	for i := 0; i < len(summary.MetaTagProposals) && i < 6; i++ {
		m := summary.MetaTagProposals[i]
		if m.ActionType != "create" {
			continue
		}
		mList = append(mList, metaIn{
			Index:       i,
			CurrentName: m.SuggestedName,
			MemberTags:  m.MemberTagNames,
			ActionType:  m.ActionType,
		})
	}

	aList := make([]axisIn, 0, minInt(len(summary.CrossCuttingAxes), 5))
	for i := 0; i < len(summary.CrossCuttingAxes) && i < 5; i++ {
		a := summary.CrossCuttingAxes[i]
		aList = append(aList, axisIn{
			Index:          i,
			CurrentTitle:   a.Title,
			Buckets:        a.BucketLabels,
			Representative: trimRunes(a.Representative, 160),
		})
	}

	inputObj := map[string]any{
		"quotesScanned": summary.QuotesScanned,
		"clusters":      cList,
		"metaTags":      mList,
		"axes":          aList,
		"outputSchema": map[string]any{
			"overview": "1-2 предложения об общей картине подборки",
			"clusters": []map[string]any{{"index": 0, "title": "Короткий заголовок", "insight": "1 предложение смысла"}},
			"metaTags": []map[string]any{{"index": 0, "name": "Название зонтика", "rationale": "Почему объединяются"}},
			"axes":     []map[string]any{{"index": 0, "title": "Название сквозной оси", "description": "1 предложение связи корзин"}},
		},
	}
	raw, _ := json.Marshal(inputObj)
	return "Уточни формулировки на русском и верни JSON строго по outputSchema:\n" + string(raw)
}

// StripReasoningAndFences removes <think>...</think> blocks and outer markdown code fences.
func StripReasoningAndFences(raw string) string {
	cleaned := strings.TrimSpace(raw)
	// Strip <think>...</think> blocks emitted by reasoning models (e.g., Qwen3 / DeepSeek)
	for {
		start := strings.Index(strings.ToLower(cleaned), "<think>")
		if start < 0 {
			break
		}
		end := strings.Index(strings.ToLower(cleaned[start:]), "</think>")
		if end < 0 {
			cleaned = strings.TrimSpace(cleaned[:start])
			break
		}
		cleaned = strings.TrimSpace(cleaned[:start] + cleaned[start+end+len("</think>"):])
	}

	// Strip ```json ... ``` fences if present
	if idx := strings.Index(cleaned, "```"); idx >= 0 {
		rest := cleaned[idx+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			rest = rest[nl+1:]
		}
		if end := strings.Index(rest, "```"); end >= 0 {
			cleaned = strings.TrimSpace(rest[:end])
		}
	}
	return cleaned
}

// ExtractJSONObject strips reasoning/markdown wrappers and extracts the outer {...} JSON slice.
func ExtractJSONObject(raw string) (string, bool) {
	cleaned := StripReasoningAndFences(raw)
	firstBrace := strings.IndexByte(cleaned, '{')
	lastBrace := strings.LastIndexByte(cleaned, '}')
	if firstBrace < 0 || lastBrace <= firstBrace {
		return "", false
	}
	return cleaned[firstBrace : lastBrace+1], true
}

func parseLLMEnrichmentJSON(raw string) (llmEnrichmentPayload, bool) {
	jsonSlice, ok := ExtractJSONObject(raw)
	if !ok {
		return llmEnrichmentPayload{}, false
	}

	var out llmEnrichmentPayload
	if err := json.Unmarshal([]byte(jsonSlice), &out); err != nil {
		return llmEnrichmentPayload{}, false
	}
	return out, true
}

func applyLLMEnrichment(summary *models.ReflectionSummary, enriched llmEnrichmentPayload) {
	if ov := strings.TrimSpace(enriched.Overview); ov != "" {
		summary.Overview = trimRunes(ov, 420)
	}
	for _, c := range enriched.Clusters {
		if c.Index < 0 || c.Index >= len(summary.Clusters) {
			continue
		}
		if t := strings.TrimSpace(c.Title); t != "" {
			summary.Clusters[c.Index].Title = trimRunes(t, 96)
		}
		if ins := strings.TrimSpace(c.Insight); ins != "" {
			summary.Clusters[c.Index].Insight = trimRunes(ins, 280)
		}
	}
	for _, m := range enriched.MetaTags {
		if m.Index < 0 || m.Index >= len(summary.MetaTagProposals) {
			continue
		}
		if summary.MetaTagProposals[m.Index].ActionType != "create" {
			continue
		}
		if name := models.CleanTagDisplay(m.Name); name != "" {
			summary.MetaTagProposals[m.Index].SuggestedName = trimRunes(name, 72)
		}
		if rat := strings.TrimSpace(m.Rationale); rat != "" {
			summary.MetaTagProposals[m.Index].Rationale = trimRunes(rat, 260)
		}
	}
	for _, a := range enriched.Axes {
		if a.Index < 0 || a.Index >= len(summary.CrossCuttingAxes) {
			continue
		}
		if t := strings.TrimSpace(a.Title); t != "" {
			summary.CrossCuttingAxes[a.Index].Title = trimRunes(t, 96)
		}
		if desc := strings.TrimSpace(a.Description); desc != "" {
			summary.CrossCuttingAxes[a.Index].Description = trimRunes(desc, 280)
		}
	}
}

func trimRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return strings.TrimSpace(string(r[:max-1])) + "…"
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
