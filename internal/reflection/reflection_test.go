package reflection

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"MyRreader/internal/models"
)

func TestStemmerAndTypoMatching(t *testing.T) {
	tests := []struct {
		name string
		ok   bool
	}{
		{
			name: "stem_proverka_inflections",
			ok:   StemWord("проверка") == StemWord("проверкой") && StemWord("проверкой") == StemWord("проверке"),
		},
		{
			name: "stem_vremya_inflections",
			ok:   StemWord("время") == StemWord("временем") && StemWord("времени") == StemWord("время"),
		},
		{
			name: "stem_uvazhenie_inflections",
			ok:   StemWord("уважение") == StemWord("уважения") && StemWord("уважением") == StemWord("уважение"),
		},
		{
			name: "stem_nadezhnost_inflections",
			ok:   StemWord("надёжность") == StemWord("надёжные") && StemWord("надёжных") == StemWord("надёжный"),
		},
		{
			name: "damerau_typo_substitution",
			ok:   DamerauLevenshteinAtMostOne("уважен", "увожен"),
		},
		{
			name: "damerau_typo_substitution_2",
			ok:   DamerauLevenshteinAtMostOne("авторитет", "авторетет"),
		},
		{
			name: "damerau_typo_deletion",
			ok:   DamerauLevenshteinAtMostOne("агорафоб", "агорфоб"),
		},
		{
			name: "damerau_unrelated",
			ok:   !DamerauLevenshteinAtMostOne("время", "успех"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !tt.ok {
				t.Errorf("%s failed", tt.name)
			}
		})
	}

	// Verify typo + inflection clustering directly via Analyze
	quotes := []models.Quote{
		{
			ID:     1,
			Kind:   models.QuoteKindQuote,
			Role:   models.QuoteRoleGreen,
			Text:   "Устойчивое уважение к мастеру всегда держится на проверке временем и честности.",
			Status: models.QuoteStatusInbox,
			Tags:   []models.QuoteTag{{ID: 1, Name: "уважение", NormalizedName: "уважение"}},
		},
		{
			ID:     2,
			Kind:   models.QuoteKindQuote,
			Role:   models.QuoteRoleYellow,
			Text:   "Настоящее увожение к мастеру строится через проверку времинем и чесности.",
			Status: models.QuoteStatusInbox,
			Tags:   []models.QuoteTag{{ID: 1, Name: "уважение", NormalizedName: "уважение"}},
		},
	}
	tags := []models.QuoteTag{{ID: 1, Name: "уважение", NormalizedName: "уважение"}}
	res := Analyze(quotes, tags, nil)
	if len(res.Clusters) != 1 || len(res.Clusters[0].QuoteIDs) != 2 {
		t.Fatalf("expected typo-variant quotes to form 1 cluster of 2 quotes, got clusters=%+v singletons=%+v", res.Clusters, res.Singletons)
	}
}

func TestComputeButtonState(t *testing.T) {
	nowMs := int64(1750000000000)
	dayMs := int64(24 * time.Hour / time.Millisecond)

	sampleQuotes := []models.Quote{
		{ID: 1, Kind: models.QuoteKindQuote, Role: models.QuoteRoleYellow, Text: "Первая цитата", CreatedAt: nowMs - 10*dayMs, UpdatedAt: nowMs - 10*dayMs},
		{ID: 2, Kind: models.QuoteKindQuote, Role: models.QuoteRoleGreen, Text: "Новая цитата", CreatedAt: nowMs - 1*dayMs, UpdatedAt: nowMs - 1*dayMs},
	}

	tests := []struct {
		name        string
		lastRunID   int64
		lastRunAtMs int64
		quotes      []models.Quote
		wantState   string
		wantNew     int
	}{
		{
			name:        "empty_collection_sleeps",
			lastRunID:   0,
			lastRunAtMs: 0,
			quotes:      nil,
			wantState:   models.ReflectionStateSleeping,
			wantNew:     0,
		},
		{
			name:        "first_run_with_quotes_calls",
			lastRunID:   0,
			lastRunAtMs: 0,
			quotes:      sampleQuotes,
			wantState:   models.ReflectionStateCalling,
			wantNew:     2,
		},
		{
			name:        "elapsed_3_days_sleeps_with_new_count",
			lastRunID:   5,
			lastRunAtMs: nowMs - 3*dayMs,
			quotes:      sampleQuotes,
			wantState:   models.ReflectionStateSleeping,
			wantNew:     1,
		},
		{
			name:        "elapsed_7_days_calls",
			lastRunID:   5,
			lastRunAtMs: nowMs - 7*dayMs,
			quotes:      sampleQuotes,
			wantState:   models.ReflectionStateCalling,
			wantNew:     1,
		},
		{
			name:        "elapsed_8_days_calls",
			lastRunID:   5,
			lastRunAtMs: nowMs - 8*dayMs,
			quotes:      sampleQuotes,
			wantState:   models.ReflectionStateCalling,
			wantNew:     1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ComputeButtonState(nowMs, tt.lastRunID, tt.lastRunAtMs, tt.quotes)
			if got.State != tt.wantState {
				t.Errorf("State = %q, want %q (hint=%q)", got.State, tt.wantState, got.Hint)
			}
			if got.NewQuotesCount != tt.wantNew {
				t.Errorf("NewQuotesCount = %d, want %d", got.NewQuotesCount, tt.wantNew)
			}
		})
	}
}

func loadFixtureForReflectionTest(t *testing.T) ([]models.Quote, []models.QuoteTag) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "quotes_fixture", "quotes_seed.json"))
	if err != nil {
		t.Fatalf("read quotes_seed.json: %v", err)
	}
	var seed models.QuoteFixtureSeed
	if err := json.Unmarshal(raw, &seed); err != nil {
		t.Fatalf("parse quotes_seed.json: %v", err)
	}

	tagMap := make(map[string]models.QuoteTag)
	var nextTagID int64 = 1
	ensureTag := func(rawName string) models.QuoteTag {
		disp := models.CleanTagDisplay(rawName)
		norm := models.NormalizeTagName(disp)
		if tObj, ok := tagMap[norm]; ok {
			return tObj
		}
		tObj := models.QuoteTag{
			ID:             nextTagID,
			Name:           disp,
			NormalizedName: norm,
		}
		nextTagID++
		tagMap[norm] = tObj
		return tObj
	}

	quotes := make([]models.Quote, 0, len(seed.Quotes))
	for i, sq := range seed.Quotes {
		qTags := make([]models.QuoteTag, 0, len(sq.Tags))
		for _, tn := range sq.Tags {
			qTags = append(qTags, ensureTag(tn))
		}
		quotes = append(quotes, models.Quote{
			ID:          int64(i + 1),
			UUID:        sq.UUID,
			Kind:        sq.Kind,
			Role:        sq.Role,
			Text:        sq.Text,
			Comment:     sq.Comment,
			ChapterIdx:  sq.ChapterIdx,
			CharOffset:  sq.CharOffset,
			ProgressPct: sq.ProgressPct,
			Status:      sq.Status,
			Tags:        qTags,
		})
	}

	for _, ta := range seed.TagAnchors {
		tObj := ensureTag(ta.Name)
		tObj.IsAnchor = true
		tagMap[tObj.NormalizedName] = tObj
	}

	tags := make([]models.QuoteTag, 0, len(tagMap))
	for _, tObj := range tagMap {
		tags = append(tags, tObj)
	}
	return quotes, tags
}

func TestAnalyzeOnQuotesFixtureSeed(t *testing.T) {
	quotes, tags := loadFixtureForReflectionTest(t)
	summary := Analyze(quotes, tags, nil)

	if summary.QuotesScanned != 26 {
		t.Fatalf("QuotesScanned = %d, want 26", summary.QuotesScanned)
	}
	if !summary.HasEnoughData {
		t.Fatalf("expected HasEnoughData == true")
	}
	if len(summary.Clusters) < 2 {
		t.Fatalf("expected >= 2 clusters, got %d (%+v)", len(summary.Clusters), summary.Clusters)
	}

	// 1. Proposal to merge #уважение + #авторитет
	foundMerge := false
	var уважениеID int64
	for _, tg := range tags {
		if tg.NormalizedName == "уважение" {
			уважениеID = tg.ID
			break
		}
	}
	for _, p := range summary.MetaTagProposals {
		hasResp, hasAuth := false, false
		for _, name := range p.MemberTagNames {
			norm := models.NormalizeTagName(name)
			if norm == "уважение" {
				hasResp = true
			}
			if norm == "авторитет" {
				hasAuth = true
			}
		}
		if hasResp && hasAuth && p.ActionType == "create" {
			foundMerge = true
			break
		}
	}
	if !foundMerge {
		t.Fatalf("expected MetaTagProposal merging #уважение + #авторитет, got %+v", summary.MetaTagProposals)
	}

	// Verify growing umbrella ("expand") proposal when a meta-tag currently only covers #уважение
	grown := Analyze(quotes, tags, []models.MetaTag{
		{ID: 77, Name: "Уважение", NormalizedName: "уважение", MemberTagIDs: []int64{уважениеID}},
	})
	foundExpand := false
	for _, p := range grown.MetaTagProposals {
		if p.ExistingMetaTagID == 77 && p.ActionType == "expand" && len(p.MemberTagIDs) >= 2 {
			foundExpand = true
			break
		}
	}
	if !foundExpand {
		t.Fatalf("expected growing umbrella proposal with ActionType=expand, got %+v", grown.MetaTagProposals)
	}

	// 2. Matrix diagnostics: #дружба empty red cell + #агорафобия honest low-data status
	var druzhbaRow, agoraRow *models.SemanticMatrixRow
	for i := range summary.MatrixRows {
		row := &summary.MatrixRows[i]
		if row.Kind != "tag" {
			continue
		}
		if row.Normalized == "дружба" {
			druzhbaRow = row
		}
		if row.Normalized == "агорафобия" {
			agoraRow = row
		}
	}
	if druzhbaRow == nil {
		t.Fatalf("missing matrix row for #дружба")
	}
	if druzhbaRow.RedCount != 0 || !druzhbaRow.HasSkew || druzhbaRow.LowData {
		t.Fatalf("unexpected #дружба matrix row: %+v", *druzhbaRow)
	}
	hasRedEmpty := false
	for _, r := range druzhbaRow.EmptyRoles {
		if r == models.QuoteRoleRed {
			hasRedEmpty = true
			break
		}
	}
	if !hasRedEmpty {
		t.Fatalf("expected 'red' in #дружба EmptyRoles, got %+v", druzhbaRow.EmptyRoles)
	}

	if agoraRow == nil {
		t.Fatalf("missing matrix row for #агорафобия")
	}
	if !agoraRow.LowData || !strings.Contains(strings.ToLower(agoraRow.LowDataNotice), "мало данных") {
		t.Fatalf("expected honest low-data status for #агорафобия, got %+v", *agoraRow)
	}

	// 3. Cross-cutting axis across buckets (e.g., проверка временем / надёжность across уважение/дружба/успех)
	if len(summary.CrossCuttingAxes) == 0 {
		t.Fatalf("expected at least 1 cross-cutting axis across buckets")
	}
	foundAxisAcrossBuckets := false
	for _, ax := range summary.CrossCuttingAxes {
		if len(ax.BucketLabels) >= 2 && len(ax.QuoteIDs) >= 2 {
			foundAxisAcrossBuckets = true
			break
		}
	}
	if !foundAxisAcrossBuckets {
		t.Fatalf("expected cross-cutting axis spanning >= 2 buckets, got %+v", summary.CrossCuttingAxes)
	}
	t.Logf("Overview: %s", summary.Overview)
	for i, c := range summary.Clusters {
		t.Logf("Cluster %d: title=%q cross=%v qids=%v keywords=%v", i, c.Title, c.IsCrossCutting, c.QuoteIDs, c.Keywords)
	}
	for i, ax := range summary.CrossCuttingAxes {
		t.Logf("Axis %d: title=%q buckets=%v qids=%v", i, ax.Title, ax.BucketLabels, ax.QuoteIDs)
	}
	for i, mp := range summary.MetaTagProposals {
		t.Logf("MetaTagProposal %d: name=%q members=%v co=%d", i, mp.SuggestedName, mp.MemberTagNames, mp.CoOccurrenceCount)
	}
}

func TestEnrichSummaryWithLLMAndFallback(t *testing.T) {
	var usedModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"text-embedding-nomic-embed-text-v1.5"},{"id":"qwen3.8-9b-distill"}]}`))
		case "/v1/chat/completions":
			var req openAIChatReq
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			usedModel = req.Model
			w.Header().Set("Content-Type", "application/json")
			resp := map[string]any{
				"choices": []map[string]any{
					{
						"message": map[string]any{
							"role": "assistant",
							"content": "<think>Внутреннее рассуждение</think>\n```json\n" +
								`{"overview":"LLM обзор картотеки","clusters":[{"index":0,"title":"Обогащённый кластер","insight":"Точная формулировка кластера"}],"metaTags":[{"index":0,"name":"Доверие и статус","rationale":"Тесно переплетены"}],"axes":[{"index":0,"title":"Испытание временем","description":"Связывает три корзины"}]}` +
								"\n```",
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	quotes, tags := loadFixtureForReflectionTest(t)
	summary := Analyze(quotes, tags, nil)
	goClustersCount := len(summary.Clusters)
	if goClustersCount == 0 {
		t.Fatalf("expected Go clusters before LLM enrichment")
	}

	cfg := models.ReflectionLLMSettings{
		Enabled:        true,
		BaseURL:        srv.URL, // NormalizeBaseURL should append /v1 automatically
		Model:          "",      // auto-select non-embedding model
		TimeoutSeconds: 10,
	}

	probe := ProbeLMStudio(context.Background(), cfg.BaseURL)
	if !probe.Available || probe.SelectedModel != "qwen3.8-9b-distill" {
		t.Fatalf("unexpected ProbeLMStudio result: %+v", probe)
	}

	EnrichSummaryWithLLM(context.Background(), cfg, &summary, quotes)
	if summary.LLMStatus != "used" {
		t.Fatalf("expected LLMStatus=used, got %q (%s)", summary.LLMStatus, summary.LLMMessage)
	}
	if usedModel != "qwen3.8-9b-distill" || summary.LLMModel != "qwen3.8-9b-distill" {
		t.Fatalf("expected auto-picked chat model (skipping embedding), got req=%q summary=%q", usedModel, summary.LLMModel)
	}
	if summary.Overview != "LLM обзор картотеки" || summary.Clusters[0].Title != "Обогащённый кластер" {
		t.Fatalf("expected enriched titles, got overview=%q cluster0=%+v", summary.Overview, summary.Clusters[0])
	}

	// Now verify graceful fallback when LM Studio is unavailable
	srv.Close()
	summaryFallback := Analyze(quotes, tags, nil)
	origOverview := summaryFallback.Overview
	EnrichSummaryWithLLM(context.Background(), cfg, &summaryFallback, quotes)
	if summaryFallback.LLMStatus != "fallback" {
		t.Fatalf("expected LLMStatus=fallback when server down, got %q", summaryFallback.LLMStatus)
	}
	if len(summaryFallback.Clusters) != goClustersCount || summaryFallback.Overview != origOverview {
		t.Fatalf("expected Go-engine results preserved intact on fallback")
	}

	// Verify disabled mode
	cfg.Enabled = false
	summaryDisabled := Analyze(quotes, tags, nil)
	EnrichSummaryWithLLM(context.Background(), cfg, &summaryDisabled, quotes)
	if summaryDisabled.LLMStatus != "disabled" {
		t.Fatalf("expected LLMStatus=disabled, got %q", summaryDisabled.LLMStatus)
	}
}
