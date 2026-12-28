package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"MyRreader/internal/db"
	"MyRreader/internal/models"
	"MyRreader/internal/paths"
)

func TestAppReflectionWorkflowWithFixtureAndLMStudioFallback(t *testing.T) {
	baseDir := t.TempDir()
	appPaths, err := paths.ResolveFromBase(baseDir)
	if err != nil {
		t.Fatalf("ResolveFromBase failed: %v", err)
	}
	conn, err := db.Open(appPaths.DBPath)
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	defer conn.Close()

	app := NewApp(appPaths)
	app.initStore(conn)

	book, err := app.ImportBook(filepath.Join("testdata", "quotes_fixture", "sample_quotes_book.fb2"))
	if err != nil {
		t.Fatalf("ImportBook failed: %v", err)
	}

	seedRaw, err := os.ReadFile(filepath.Join("testdata", "quotes_fixture", "quotes_seed.json"))
	if err != nil {
		t.Fatalf("read quotes_seed.json: %v", err)
	}
	var seed models.QuoteFixtureSeed
	if err := json.Unmarshal(seedRaw, &seed); err != nil {
		t.Fatalf("unmarshal quotes_seed.json: %v", err)
	}
	for _, sq := range seed.Quotes {
		if _, err := app.CreateQuote(models.CreateQuoteInput{
			UUID:          sq.UUID,
			BookID:        book.ID,
			Kind:          sq.Kind,
			Role:          sq.Role,
			Text:          sq.Text,
			ContextBefore: sq.ContextBefore,
			ContextAfter:  sq.ContextAfter,
			Comment:       sq.Comment,
			ChapterIdx:    sq.ChapterIdx,
			CharOffset:    sq.CharOffset,
			ProgressPct:   sq.ProgressPct,
			Status:        sq.Status,
			Tags:          sq.Tags,
		}); err != nil {
			t.Fatalf("CreateQuote %s: %v", sq.UUID, err)
		}
	}
	for _, ta := range seed.TagAnchors {
		if _, err := app.CreateTagAnchor(models.CreateTagAnchorInput{
			UUID:             ta.UUID,
			Name:             ta.Name,
			AnchorBookID:     book.ID,
			AnchorChapterIdx: ta.ChapterIdx,
			AnchorCharOffset: ta.CharOffset,
			AnchorExcerpt:    ta.AnchorExcerpt,
		}); err != nil {
			t.Fatalf("CreateTagAnchor %s: %v", ta.Name, err)
		}
	}

	// Mock LM Studio server for run #1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"mock-qwen-model"}]}`))
		case "/v1/chat/completions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{
						"message": map[string]any{
							"role":    "assistant",
							"content": `{"overview":"Сводка от локальной модели","clusters":[{"index":0,"title":"Проверка временем и мастерство","insight":"Ключевая связка"}],"metaTags":[{"index":0,"name":"Авторитет и уважение","rationale":"Часто идут парой"}],"axes":[{"index":0,"title":"Проверка временем","description":"Связывает уважение, дружбу и успех"}]}`,
						},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	if _, err := app.SaveReflectionLLMSettings(models.ReflectionLLMSettings{
		Enabled:        true,
		BaseURL:        srv.URL + "/v1",
		TimeoutSeconds: 10,
	}); err != nil {
		t.Fatalf("SaveReflectionLLMSettings: %v", err)
	}

	probe, err := app.ProbeLMStudio("")
	if err != nil || !probe.Available || probe.SelectedModel != "mock-qwen-model" {
		t.Fatalf("unexpected ProbeLMStudio: %+v (err=%v)", probe, err)
	}

	initialState, err := app.GetReflectionState()
	if err != nil {
		t.Fatalf("GetReflectionState: %v", err)
	}
	if initialState.ButtonState.State != models.ReflectionStateCalling {
		t.Fatalf("expected initial calling state, got %+v", initialState.ButtonState)
	}

	// Run #1 with LM Studio enrichment
	data1, err := app.RunReflection("manual")
	if err != nil {
		t.Fatalf("RunReflection #1 failed: %v", err)
	}
	if data1.ButtonState.State != models.ReflectionStateSleeping {
		t.Fatalf("expected sleeping state right after RunReflection, got %+v", data1.ButtonState)
	}
	if data1.LatestRun == nil || !data1.LatestRun.Run.UsedLLM || data1.LatestRun.Run.LLMModel != "mock-qwen-model" {
		t.Fatalf("expected UsedLLM with mock-qwen-model, got %+v", data1.LatestRun)
	}
	if data1.LatestRun.Summary.Overview != "Сводка от локальной модели" {
		t.Fatalf("expected LLM-enriched overview, got %q", data1.LatestRun.Summary.Overview)
	}

	// Verify #дружба skew + #агорафобия low-data + #уважение+#авторитет proposal + cross-cutting axis
	var hasDruzhbaRedEmpty, hasAgoraLowData bool
	for _, row := range data1.LatestRun.Summary.MatrixRows {
		if row.Kind == "tag" && row.Normalized == "дружба" && row.RedCount == 0 && row.HasSkew {
			hasDruzhbaRedEmpty = true
		}
		if row.Kind == "tag" && row.Normalized == "агорафобия" && row.LowData && strings.Contains(strings.ToLower(row.LowDataNotice), "мало данных") {
			hasAgoraLowData = true
		}
	}
	if !hasDruzhbaRedEmpty || !hasAgoraLowData {
		t.Fatalf("matrix diagnostics missing expected findings: druzhba=%v agora=%v", hasDruzhbaRedEmpty, hasAgoraLowData)
	}
	if len(data1.LatestRun.Summary.MetaTagProposals) == 0 || len(data1.LatestRun.Summary.CrossCuttingAxes) == 0 {
		t.Fatalf("expected proposals and cross-cutting axes, got proposals=%d axes=%d",
			len(data1.LatestRun.Summary.MetaTagProposals), len(data1.LatestRun.Summary.CrossCuttingAxes))
	}

	// Accept meta-tag proposal & verify private tags preserved + matrix updates after re-run
	prop := data1.LatestRun.Summary.MetaTagProposals[0]
	mt, err := app.AcceptMetaTagProposal(prop.SuggestedName, prop.MemberTagIDs, prop.ExistingMetaTagID, "llm")
	if err != nil || mt.ID == 0 {
		t.Fatalf("AcceptMetaTagProposal failed: %+v (err=%v)", mt, err)
	}

	// Simulate >= 7 days elapsed in DB -> button transitions back to calling
	eightDaysAgo := time.Now().Add(-8 * 24 * time.Hour).UnixMilli()
	if _, err := conn.Exec(`UPDATE reflection_runs SET started_at = ?, finished_at = ? WHERE id = ?`,
		eightDaysAgo, eightDaysAgo, data1.LatestRun.Run.ID); err != nil {
		t.Fatalf("age reflection_runs timestamp: %v", err)
	}
	btnAged, err := app.GetReflectionButtonState()
	if err != nil {
		t.Fatalf("GetReflectionButtonState aged: %v", err)
	}
	if btnAged.State != models.ReflectionStateCalling {
		t.Fatalf("expected button state calling after >= 7 days, got %+v", btnAged)
	}

	// Close mock LM Studio -> Run #2 must fall back cleanly to autonomous Go engine
	srv.Close()
	data2, err := app.RunReflection("manual")
	if err != nil {
		t.Fatalf("RunReflection #2 fallback failed: %v", err)
	}
	if data2.LatestRun == nil || data2.LatestRun.Run.UsedLLM || data2.LatestRun.Summary.LLMStatus != "fallback" {
		t.Fatalf("expected fallback to Go engine when LM Studio closed, got %+v", data2.LatestRun)
	}
	if len(data2.LatestRun.Clusters) == 0 {
		t.Fatalf("expected pure Go clusters on fallback")
	}
	// Umbrella meta-tag should now appear as a row in SemanticMatrixRows too
	hasMetaRow := false
	for _, row := range data2.LatestRun.Summary.MatrixRows {
		if row.Kind == "metatag" && row.MetaTagID == mt.ID && row.Total == 11 {
			hasMetaRow = true
			break
		}
	}
	if !hasMetaRow {
		t.Fatalf("expected accepted meta-tag row with 11 distinct quotes in matrix, got %+v", data2.LatestRun.Summary.MatrixRows)
	}
}
