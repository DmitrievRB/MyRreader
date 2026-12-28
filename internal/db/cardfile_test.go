package db

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"MyRreader/internal/models"
	"MyRreader/internal/parser"
)

func TestCardfileBookmarksAndClearTagAnchor(t *testing.T) {
	conn, err := Open(filepath.Join(t.TempDir(), "bm.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	repo := NewRepository(conn)

	book := &models.Book{
		Title:    "Книга 1",
		Author:   "Автор 1",
		Format:   "fb2",
		FilePath: "data/books/b1.fb2",
		FileMD5:  "md5-1",
		Filename: "b1.fb2",
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatal(err)
	}

	bm := &models.Bookmark{
		BookID:          book.ID,
		ChapterIdx:      1,
		CharOffset:      50,
		Excerpt:         "Фрагмент закладки",
		Note:            "Первая заметка",
		ProgressPercent: 12.3,
	}
	if err := repo.AddBookmark(bm); err != nil {
		t.Fatal(err)
	}

	if _, err := conn.Exec(`
		INSERT INTO quotes (
			uuid, book_id, book_file_md5, book_filename, book_title, book_author,
			kind, role, text, comment, chapter_idx, char_offset, text_anchor_json,
			progress_percent, status, sync_status, device_id, created_at, updated_at, deleted_at
		) VALUES (?, NULL, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, '', ?, 'inbox', ?, 'android-1', 1700000001000, 1700000001000, 0)
	`, "bm-orphan-1", "md5-missing", "missing.fb2", "Облачная книга", "Облачный автор",
		models.QuoteKindBookmark, "Орфанная закладка", "Из телефона", 2, 10, 30.5, models.QuoteSyncSynced); err != nil {
		t.Fatal(err)
	}

	bms, err := repo.ListAllBookmarks()
	if err != nil {
		t.Fatal(err)
	}
	if len(bms) != 2 {
		t.Fatalf("expected 2 bookmarks, got %d", len(bms))
	}

	foundLocal := false
	foundOrphan := false
	for _, it := range bms {
		if !it.IsOrphan && it.BookID == book.ID {
			foundLocal = true
			if it.BookTitle != "Книга 1" {
				t.Errorf("expected BookTitle='Книга 1', got %q", it.BookTitle)
			}
		} else if it.IsOrphan {
			foundOrphan = true
			if it.OrphanQuoteID <= 0 {
				t.Errorf("expected OrphanQuoteID > 0, got %d", it.OrphanQuoteID)
			}
			if it.BookTitle != "Облачная книга" {
				t.Errorf("expected BookTitle='Облачная книга', got %q", it.BookTitle)
			}
		}
	}
	if !foundLocal || !foundOrphan {
		t.Fatalf("expected both local and orphan bookmarks, got %+v", bms)
	}

	updatedBm, err := repo.UpdateBookmarkNote(bm.ID, "Обновлённая заметка")
	if err != nil {
		t.Fatal(err)
	}
	if updatedBm.Note != "Обновлённая заметка" {
		t.Errorf("expected updated note, got %q", updatedBm.Note)
	}

	queue, err := repo.ListQuoteSyncQueue()
	if err != nil {
		t.Fatal(err)
	}
	foundUpsert := false
	for _, q := range queue {
		if q.EntityType == "quote" && q.Action == "upsert" && q.EntityUUID == bm.SyncID {
			foundUpsert = true
			break
		}
	}
	if !foundUpsert {
		t.Errorf("expected upsert for bookmark %q in sync queue", bm.SyncID)
	}

	if _, err := repo.CreateQuote(models.CreateQuoteInput{
		BookID:      book.ID,
		Kind:        models.QuoteKindQuote,
		Role:        models.QuoteRoleYellow,
		Text:        "Фрагмент с агорафобией",
		ChapterIdx:  0,
		CharOffset:  5,
		ProgressPct: 1.5,
		Tags:        []string{"#Агорафобия"},
	}); err != nil {
		t.Fatal(err)
	}

	anchor, err := repo.CreateTagAnchor(models.CreateTagAnchorInput{
		Name:             "агорафобия",
		AnchorBookID:     book.ID,
		AnchorChapterIdx: 0,
		AnchorCharOffset: 5,
		AnchorExcerpt:    "агорафобия",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !anchor.IsAnchor {
		t.Fatal("expected IsAnchor == true")
	}

	if err := repo.ClearTagAnchor(anchor.ID); err != nil {
		t.Fatal(err)
	}
	tagAfter, err := repo.GetQuoteTagByID(anchor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if tagAfter.IsAnchor {
		t.Fatal("expected IsAnchor == false after ClearTagAnchor")
	}

	quotes, err := repo.ListQuotes(models.QuoteFilter{Tag: "агорафобия"})
	if err != nil {
		t.Fatal(err)
	}
	if len(quotes) != 1 {
		t.Fatalf("expected linked quote to remain after ClearTagAnchor, got %d", len(quotes))
	}
}

func TestCardfileMetaTagsNotesAndMarkdownExportOnFixture(t *testing.T) {
	conn, err := Open(filepath.Join(t.TempDir(), "export.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := NewRepository(conn)

	fixtureDir := filepath.Join("..", "..", "testdata", "quotes_fixture")
	fb2Path := filepath.Join(fixtureDir, "sample_quotes_book.fb2")
	parsed, err := parser.ParseBook(fb2Path)
	if err != nil {
		t.Fatal(err)
	}

	book := &models.Book{
		Title:    parsed.Title,
		Author:   parsed.Author,
		Format:   parsed.Format,
		FilePath: fb2Path,
		FileMD5:  "fixture-md5-001",
		Filename: "sample_quotes_book.fb2",
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatal(err)
	}

	seedRaw, err := os.ReadFile(filepath.Join(fixtureDir, "quotes_seed.json"))
	if err != nil {
		t.Fatal(err)
	}
	var seed models.QuoteFixtureSeed
	if err := json.Unmarshal(seedRaw, &seed); err != nil {
		t.Fatal(err)
	}

	for _, q := range seed.Quotes {
		if _, err := repo.CreateQuote(models.CreateQuoteInput{
			UUID:          q.UUID,
			BookID:        book.ID,
			BookFileMD5:   book.FileMD5,
			BookFilename:  book.Filename,
			BookTitle:     book.Title,
			BookAuthor:    book.Author,
			Kind:          q.Kind,
			Role:          q.Role,
			Text:          q.Text,
			ContextBefore: q.ContextBefore,
			ContextAfter:  q.ContextAfter,
			Comment:       q.Comment,
			ChapterIdx:    q.ChapterIdx,
			CharOffset:    q.CharOffset,
			ProgressPct:   q.ProgressPct,
			Status:        q.Status,
			Tags:          q.Tags,
		}); err != nil {
			t.Fatalf("CreateQuote %s: %v", q.UUID, err)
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
	for _, bm := range seed.Bookmarks {
		if err := repo.AddBookmark(&models.Bookmark{
			SyncID:          bm.UUID,
			BookID:          book.ID,
			ChapterIdx:      bm.ChapterIdx,
			CharOffset:      bm.CharOffset,
			Excerpt:         bm.Excerpt,
			Note:            bm.Note,
			ProgressPercent: bm.ProgressPct,
		}); err != nil {
			t.Fatalf("AddBookmark %s: %v", bm.UUID, err)
		}
	}

	// Verify fresh book title via ListQuotes after book metadata edit
	if _, err := repo.UpdateBookMetadata(book.ID, "Записки о доверии (ред.)", book.Author, "", 0); err != nil {
		t.Fatal(err)
	}
	allSeeded, err := repo.ListQuotes(models.QuoteFilter{BookID: book.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(allSeeded) != len(seed.Quotes) || allSeeded[0].BookTitle != "Записки о доверии (ред.)" {
		t.Fatalf("expected updated BookTitle via JOIN, got len=%d title=%q", len(allSeeded), allSeeded[0].BookTitle)
	}

	note, err := repo.SaveReflectionNote(models.SaveReflectionNoteInput{
		Title:  "Сила проверки временем",
		Body:   "Уважение и успех строятся на регулярной проверке.",
		Status: models.QuoteStatusRepository,
		Tags:   []string{"#уважение", "успех"},
	})
	if err != nil {
		t.Fatal(err)
	}
	repoNotes, err := repo.ListReflectionNotes(models.QuoteStatusRepository)
	if err != nil || len(repoNotes) != 1 || repoNotes[0].Title != "Сила проверки временем" {
		t.Fatalf("expected 1 repository note, got %+v (err=%v)", repoNotes, err)
	}
	if err := repo.UpdateReflectionNoteStatus(note.ID, models.QuoteStatusArchive); err != nil {
		t.Fatal(err)
	}
	archNotes, err := repo.ListReflectionNotes(models.QuoteStatusArchive)
	if err != nil || len(archNotes) != 1 {
		t.Fatalf("expected 1 archived note, got %+v (err=%v)", archNotes, err)
	}

	t1, err := repo.GetQuoteTagByNormalizedName("уважение")
	if err != nil {
		t.Fatal(err)
	}
	t2, err := repo.GetQuoteTagByNormalizedName("авторитет")
	if err != nil {
		t.Fatal(err)
	}
	mt, err := repo.SaveMetaTag(models.SaveMetaTagInput{
		Name:         "Авторитет и уважение",
		MemberTagIDs: []int64{t1.ID, t2.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	metas, err := repo.ListMetaTags()
	if err != nil || len(metas) != 1 || len(metas[0].MemberTagIDs) != 2 {
		t.Fatalf("unexpected ListMetaTags: %+v (err=%v)", metas, err)
	}

	tests := []struct {
		name             string
		req              models.MarkdownExportRequest
		minCount         int
		exactCount       int
		expectContains   []string
		expectNotContain []string
	}{
		{
			name: "tag-уважение-with-context",
			req: models.MarkdownExportRequest{
				Scope:          "tag",
				Tag:            "уважение",
				IncludeContext: true,
			},
			minCount:       8,
			expectContains: []string{"# Подборка по тегу #уважение", "🟡 Цитаты", "🟢 Факты", "🔴 Спорные", "*Контекст", "Сила проверки временем"},
		},
		{
			name: "tag-дружба-without-context",
			req: models.MarkdownExportRequest{
				Scope:          "tag",
				Tag:            "дружба",
				IncludeContext: false,
			},
			exactCount:       7,
			expectContains:   []string{"🟡 Цитаты", "🟢 Факты"},
			expectNotContain: []string{"🔴 Спорные", "*Контекст"},
		},
		{
			name: "tag-агорафобия-anchor",
			req: models.MarkdownExportRequest{
				Scope:          "tag",
				Tag:            "агорафобия",
				IncludeContext: false,
			},
			exactCount:     1,
			expectContains: []string{"## 🏷️ Тег-якорь в книге", "#агорафобия"},
		},
		{
			name: "metatag-union-without-duplicates",
			req: models.MarkdownExportRequest{
				Scope:          "metatag",
				MetaTagID:      mt.ID,
				IncludeContext: false,
			},
			exactCount:     11,
			expectContains: []string{"Подборка по метатегу", "Включённые теги:", "#уважение", "#авторитет", "Сила проверки временем"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := repo.BuildQuotesMarkdown(tt.req)
			if err != nil {
				t.Fatal(err)
			}
			if tt.exactCount > 0 && res.QuoteCount != tt.exactCount {
				t.Errorf("QuoteCount = %d, want %d", res.QuoteCount, tt.exactCount)
			}
			if tt.minCount > 0 && res.QuoteCount < tt.minCount {
				t.Errorf("QuoteCount = %d, want >= %d", res.QuoteCount, tt.minCount)
			}
			for _, sub := range tt.expectContains {
				if !strings.Contains(res.Markdown, sub) {
					t.Errorf("markdown missing %q\n--- markdown ---\n%s", sub, res.Markdown)
				}
			}
			for _, sub := range tt.expectNotContain {
				if strings.Contains(res.Markdown, sub) {
					t.Errorf("markdown unexpectedly contains %q", sub)
				}
			}
		})
	}

	if err := repo.DeleteMetaTag(mt.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteReflectionNote(note.ID); err != nil {
		t.Fatal(err)
	}
}
