package main

import (
	"path/filepath"
	"strings"
	"testing"

	"MyRreader/internal/db"
	"MyRreader/internal/models"
	"MyRreader/internal/paths"
)

func TestAppQuotesAndTagAnchorsOnFixtureBook(t *testing.T) {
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

	fixtureFB2 := filepath.Join("testdata", "quotes_fixture", "sample_quotes_book.fb2")
	book, err := app.ImportBook(fixtureFB2)
	if err != nil {
		t.Fatalf("ImportBook fixture failed: %v", err)
	}

	// Create quote with only BookID supplied: App should enrich BookFileMD5/Title/Author/Filename
	created, err := app.CreateQuote(models.CreateQuoteInput{
		BookID:        book.ID,
		Kind:          models.QuoteKindQuote,
		Role:          models.QuoteRoleGreen,
		Text:          "Авторитет помогает задать ориентир, но не отменяет личной проверки фактов.",
		ContextBefore: "мы рискуем пропустить очевидную ошибку в расчётах.",
		ContextAfter:  "Устойчивое уважение к мастеру всегда держится на проверке временем.",
		Comment:       "Проверка фактов обязательна",
		ChapterIdx:    0,
		CharOffset:    575,
		ProgressPct:   17.0,
		Tags:          []string{"#Авторитет", "уважение"},
	})
	if err != nil {
		t.Fatalf("CreateQuote failed: %v", err)
	}
	if created.BookFileMD5 != book.FileMD5 || created.BookTitle != book.Title || created.BookAuthor != book.Author {
		t.Fatalf("expected book metadata enrichment, got md5=%q title=%q author=%q", created.BookFileMD5, created.BookTitle, created.BookAuthor)
	}
	if len(created.Tags) != 2 {
		t.Fatalf("expected 2 tags on quote, got %d", len(created.Tags))
	}

	// Reject quote without tags (ADR-009 invariant)
	if _, err := app.CreateQuote(models.CreateQuoteInput{
		BookID: book.ID,
		Kind:   models.QuoteKindQuote,
		Role:   models.QuoteRoleYellow,
		Text:   "Нельзя создать без тега",
		Tags:   []string{"   ", "###"},
	}); err == nil {
		t.Fatalf("expected error creating quote without valid tags")
	}

	// Create tag anchor with only AnchorBookID supplied: App should enrich AnchorBookMD5
	anchor, err := app.CreateTagAnchor(models.CreateTagAnchorInput{
		Name:             "  #Агорафобия  ",
		AnchorBookID:     book.ID,
		AnchorChapterIdx: 3,
		AnchorCharOffset: 232,
		AnchorExcerpt:    "агорафобия",
	})
	if err != nil {
		t.Fatalf("CreateTagAnchor failed: %v", err)
	}
	if !anchor.IsAnchor || anchor.AnchorBookMD5 != book.FileMD5 || anchor.NormalizedName != "агорафобия" {
		t.Fatalf("unexpected anchor result: %+v", anchor)
	}

	// Simulate synced quote matched only by BookFileMD5 (BookID = 0)
	syncedByMD5, err := app.CreateQuote(models.CreateQuoteInput{
		BookFileMD5: book.FileMD5,
		BookTitle:   book.Title,
		Kind:        models.QuoteKindQuote,
		Role:        models.QuoteRoleRed,
		Text:        "В коротких спорах побеждает тот, кто говорит быстрее",
		ChapterIdx:  0,
		CharOffset:  720,
		Tags:        []string{"авторитет"},
	})
	if err != nil {
		t.Fatalf("CreateQuote by MD5 failed: %v", err)
	}

	// GetBookQuotes merges BookID and BookFileMD5 matches without duplicates
	bookQuotes, err := app.GetBookQuotes(book.ID)
	if err != nil {
		t.Fatalf("GetBookQuotes failed: %v", err)
	}
	if len(bookQuotes) != 2 {
		t.Fatalf("expected 2 merged quotes for book, got %d", len(bookQuotes))
	}

	// Update & Delete
	updated, err := app.UpdateQuote(models.UpdateQuoteInput{
		ID:      created.ID,
		Role:    models.QuoteRoleYellow,
		Comment: "Обновлённый комментарий",
		Status:  models.QuoteStatusProcessed,
		Tags:    []string{"уважение"},
	})
	if err != nil {
		t.Fatalf("UpdateQuote failed: %v", err)
	}
	if updated.Role != models.QuoteRoleYellow || updated.Status != models.QuoteStatusProcessed || len(updated.Tags) != 1 {
		t.Fatalf("unexpected updated quote: %+v", updated)
	}

	if err := app.DeleteQuote(syncedByMD5.ID); err != nil {
		t.Fatalf("DeleteQuote failed: %v", err)
	}
	afterDel, err := app.GetBookQuotes(book.ID)
	if err != nil {
		t.Fatalf("GetBookQuotes after delete failed: %v", err)
	}
	if len(afterDel) != 1 || afterDel[0].ID != created.ID {
		t.Fatalf("expected only 1 active quote remaining, got %+v", afterDel)
	}
}

func TestAppCardfileWorkflows(t *testing.T) {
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

	fixtureFB2 := filepath.Join("testdata", "quotes_fixture", "sample_quotes_book.fb2")
	book, err := app.ImportBook(fixtureFB2)
	if err != nil {
		t.Fatalf("ImportBook failed: %v", err)
	}

	q, err := app.CreateQuote(models.CreateQuoteInput{
		BookID:        book.ID,
		Kind:          models.QuoteKindQuote,
		Role:          models.QuoteRoleYellow,
		Text:          "Устойчивое уважение к мастеру всегда держится на проверке временем.",
		ContextBefore: "Авторитет помогает задать ориентир, но не отменяет личной проверки фактов.",
		ContextAfter:  "В коротких спорах побеждает тот, кто говорит быстрее.",
		ChapterIdx:    0,
		CharOffset:    652,
		ProgressPct:   20.0,
		Tags:          []string{"уважение"},
	})
	if err != nil {
		t.Fatalf("CreateQuote failed: %v", err)
	}

	if err := app.UpdateQuoteStatus(q.ID, models.QuoteStatusProcessed); err != nil {
		t.Fatalf("UpdateQuoteStatus failed: %v", err)
	}
	processed, err := app.ListQuotes(models.QuoteFilter{Status: models.QuoteStatusProcessed})
	if err != nil || len(processed) != 1 {
		t.Fatalf("expected 1 processed quote, got %+v (err=%v)", processed, err)
	}

	bm, err := app.AddBookmark(book.ID, 0, 100, 5.0, "", "Отрывок", "Начало")
	if err != nil {
		t.Fatalf("AddBookmark failed: %v", err)
	}
	if _, err := app.UpdateBookmarkNote(bm.ID, "Обновлённая заметка"); err != nil {
		t.Fatalf("UpdateBookmarkNote failed: %v", err)
	}
	allBm, err := app.ListAllBookmarks()
	if err != nil || len(allBm) != 1 || allBm[0].Note != "Обновлённая заметка" {
		t.Fatalf("unexpected ListAllBookmarks: %+v (err=%v)", allBm, err)
	}

	anchor, err := app.CreateTagAnchor(models.CreateTagAnchorInput{
		Name:             "проверка",
		AnchorBookID:     book.ID,
		AnchorChapterIdx: 0,
		AnchorCharOffset: 50,
		AnchorExcerpt:    "проверка",
	})
	if err != nil {
		t.Fatalf("CreateTagAnchor failed: %v", err)
	}
	if err := app.ClearTagAnchor(anchor.ID); err != nil {
		t.Fatalf("ClearTagAnchor failed: %v", err)
	}

	tags, err := app.ListQuoteTags()
	if err != nil || len(tags) == 0 {
		t.Fatalf("ListQuoteTags failed: %v", err)
	}
	mt, err := app.SaveMetaTag(models.SaveMetaTagInput{
		Name:         "Доверие",
		MemberTagIDs: []int64{tags[0].ID},
	})
	if err != nil || mt.ID == 0 {
		t.Fatalf("SaveMetaTag failed: %+v (err=%v)", mt, err)
	}
	note, err := app.SaveReflectionNote(models.SaveReflectionNoteInput{
		Title:  "Вывод по проверке",
		Body:   "Ключевой критерий надёжности.",
		Status: models.QuoteStatusRepository,
		Tags:   []string{"уважение"},
	})
	if err != nil {
		t.Fatalf("SaveReflectionNote failed: %v", err)
	}
	if err := app.UpdateReflectionNoteStatus(note.ID, models.QuoteStatusArchive); err != nil {
		t.Fatalf("UpdateReflectionNoteStatus failed: %v", err)
	}

	mdRes, err := app.PreviewQuotesMarkdown(models.MarkdownExportRequest{
		Scope:          "tag",
		Tag:            "уважение",
		IncludeContext: true,
	})
	if err != nil {
		t.Fatalf("PreviewQuotesMarkdown failed: %v", err)
	}
	if mdRes.QuoteCount != 1 || !strings.Contains(mdRes.Markdown, "Вывод по проверке") || !strings.Contains(mdRes.Markdown, "*Контекст до:*") {
		t.Fatalf("unexpected markdown export: %+v", mdRes)
	}
}
