package db

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"MyRreader/internal/models"
	"MyRreader/internal/reflection"
)

func seedFixtureIntoDB(t *testing.T, repo *Repository) *models.Book {
	t.Helper()
	book := &models.Book{
		Title:    "Записки о доверии, стойкости и путях",
		Author:   "Алексей Архивариус",
		Format:   "fb2",
		FilePath: "data/books/sample_quotes_book.fb2",
		FileMD5:  "fixture-md5-001",
		Filename: "sample_quotes_book.fb2",
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "quotes_fixture", "quotes_seed.json"))
	if err != nil {
		t.Fatal(err)
	}
	var seed models.QuoteFixtureSeed
	if err := json.Unmarshal(raw, &seed); err != nil {
		t.Fatal(err)
	}
	for _, sq := range seed.Quotes {
		if _, err := repo.CreateQuote(models.CreateQuoteInput{
			UUID:          sq.UUID,
			BookID:        book.ID,
			BookFileMD5:   book.FileMD5,
			BookFilename:  book.Filename,
			BookTitle:     book.Title,
			BookAuthor:    book.Author,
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
		if _, err := repo.CreateTagAnchor(models.CreateTagAnchorInput{
			UUID:             ta.UUID,
			Name:             ta.Name,
			AnchorBookID:     book.ID,
			AnchorBookMD5:    book.FileMD5,
			AnchorChapterIdx: ta.ChapterIdx,
			AnchorCharOffset: ta.CharOffset,
			AnchorExcerpt:    ta.AnchorExcerpt,
		}); err != nil {
			t.Fatalf("CreateTagAnchor %s: %v", ta.Name, err)
		}
	}
	return book
}

func TestReflectionRepoRunClusterEditsAndButtonLifecycle(t *testing.T) {
	conn, err := Open(filepath.Join(t.TempDir(), "reflection.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := NewRepository(conn)

	seedFixtureIntoDB(t, repo)

	// 1. Before any run, button should be calling with 26 new quotes
	now := time.Now().UnixMilli()
	btnBefore, err := repo.GetReflectionButtonState(now)
	if err != nil {
		t.Fatal(err)
	}
	if btnBefore.State != models.ReflectionStateCalling || btnBefore.TotalQuotes != 26 || btnBefore.NewQuotesCount != 26 {
		t.Fatalf("unexpected initial button state: %+v", btnBefore)
	}

	// 2. Save LLM settings round-trip
	if err := repo.SaveReflectionLLMSettings(models.ReflectionLLMSettings{
		Enabled:        true,
		BaseURL:        "http://127.0.0.1:1234",
		Model:          "custom-model",
		TimeoutSeconds: 30,
	}); err != nil {
		t.Fatal(err)
	}
	cfg, err := repo.GetReflectionLLMSettings()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL != "http://127.0.0.1:1234/v1" || cfg.Model != "custom-model" || cfg.TimeoutSeconds != 30 {
		t.Fatalf("unexpected saved LLM settings: %+v", cfg)
	}

	// 3. Analyze & persist reflection run
	quotes, err := repo.ListQuotes(models.QuoteFilter{Kind: models.QuoteKindQuote})
	if err != nil {
		t.Fatal(err)
	}
	tags, err := repo.ListQuoteTags(false)
	if err != nil {
		t.Fatal(err)
	}
	summary := reflection.Analyze(quotes, tags, nil)
	detail, err := repo.SaveReflectionRunResult("manual", now-200, now, summary)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Clusters) < 2 {
		t.Fatalf("expected persisted clusters >= 2, got %d", len(detail.Clusters))
	}

	// 4. Immediately after run (< 7 days) -> button sleeps; after 7+ days -> calling
	btnAfter, err := repo.GetReflectionButtonState(now + 1000)
	if err != nil {
		t.Fatal(err)
	}
	if btnAfter.State != models.ReflectionStateSleeping || btnAfter.NewQuotesCount != 0 {
		t.Fatalf("expected sleeping button right after run, got %+v", btnAfter)
	}
	btnEightDays, err := repo.GetReflectionButtonState(now + 8*24*int64(time.Hour/time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if btnEightDays.State != models.ReflectionStateCalling {
		t.Fatalf("expected calling button after 8 days, got %+v", btnEightDays)
	}

	// 5. Rename / edit cluster
	c0 := detail.Clusters[0]
	if err := repo.UpdateReflectionCluster(c0.ID, "Обновлённый кластер", c0.QuoteIDs); err != nil {
		t.Fatal(err)
	}
	loaded, err := repo.GetLatestReflectionResult()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Clusters[0].Title != "Обновлённый кластер" {
		t.Fatalf("expected renamed cluster title, got %q", loaded.Clusters[0].Title)
	}

	// 6. Split and Merge clusters
	if len(loaded.Clusters[0].QuoteIDs) >= 2 {
		moveID := loaded.Clusters[0].QuoteIDs[len(loaded.Clusters[0].QuoteIDs)-1]
		newCID, err := repo.SplitReflectionCluster(loaded.Clusters[0].ID, "Выделенный тезис", []int64{moveID})
		if err != nil {
			t.Fatal(err)
		}
		afterSplit, err := repo.GetLatestReflectionResult()
		if err != nil {
			t.Fatal(err)
		}
		if len(afterSplit.Clusters) != len(loaded.Clusters)+1 {
			t.Fatalf("expected +1 cluster after split, got %d vs %d", len(afterSplit.Clusters), len(loaded.Clusters))
		}
		if _, err := repo.MergeReflectionClusters(afterSplit.Run.ID, []int64{afterSplit.Clusters[0].ID, newCID}, "Слитый кластер"); err != nil {
			t.Fatal(err)
		}
		afterMerge, err := repo.GetLatestReflectionResult()
		if err != nil {
			t.Fatal(err)
		}
		if len(afterMerge.Clusters) != len(loaded.Clusters) {
			t.Fatalf("expected cluster count restored after merge, got %d", len(afterMerge.Clusters))
		}
	}

	// 7. Accept meta-tag proposal without erasing private tags
	if len(summary.MetaTagProposals) == 0 {
		t.Fatalf("expected at least 1 meta-tag proposal")
	}
	prop := summary.MetaTagProposals[0]
	mt, err := repo.AcceptMetaTagProposal("Доверие и власть", prop.MemberTagIDs, prop.ExistingMetaTagID, "auto")
	if err != nil {
		t.Fatal(err)
	}
	if mt.Name != "Доверие и власть" || len(mt.MemberTagIDs) != len(prop.MemberTagIDs) {
		t.Fatalf("unexpected accepted meta-tag: %+v", mt)
	}
	// Original tags still intact on quotes
	afterTags, err := repo.ListQuoteTags(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterTags) != len(tags) {
		t.Fatalf("expected private quote tags preserved (%d vs %d)", len(afterTags), len(tags))
	}
}
