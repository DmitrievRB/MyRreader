package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"MyRreader/internal/models"
	"MyRreader/internal/parser"
)

func TestMigrateFromV6ToV7WithAutoBackup(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")

	rawConn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateToV1(rawConn); err != nil {
		t.Fatal(err)
	}
	if err := migrateToV2(rawConn); err != nil {
		t.Fatal(err)
	}
	if err := migrateToV3(rawConn); err != nil {
		t.Fatal(err)
	}
	if err := migrateToV4(rawConn); err != nil {
		t.Fatal(err)
	}
	if err := migrateToV5(rawConn); err != nil {
		t.Fatal(err)
	}
	if err := migrateToV6(rawConn); err != nil {
		t.Fatal(err)
	}

	if _, err := rawConn.Exec(`
		INSERT INTO books (title, author, format, file_path, filename, added_at)
		VALUES ('Война и мир', 'Лев Толстой', 'fb2', 'data/books/war.fb2', 'war.fb2', 1700000000000);
		INSERT INTO bookmarks (book_id, chapter_idx, char_offset, excerpt, note, progress_percent, created_at)
		VALUES (1, 2, 100, 'Небо Аустерлица', 'Важная сцена', 12.5, 1700000001000);
	`); err != nil {
		t.Fatal(err)
	}
	_ = rawConn.Close()

	conn, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open v6->v7 failed: %v", err)
	}
	defer conn.Close()

	ver, err := SchemaVersion(conn)
	if err != nil || ver != CurrentSchemaVersion {
		t.Fatalf("got schema version %d (err=%v), want %d", ver, err, CurrentSchemaVersion)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	foundBackup := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "library.db.bak-v6-") {
			foundBackup = true
			break
		}
	}
	if !foundBackup {
		t.Fatalf("expected .bak-v6-* auto-backup file in %s", dir)
	}

	var bookCount, bmCount int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM books`).Scan(&bookCount); err != nil || bookCount != 1 {
		t.Fatalf("expected 1 preserved book, got %d (err=%v)", bookCount, err)
	}
	if err := conn.QueryRow(`SELECT COUNT(*) FROM bookmarks`).Scan(&bmCount); err != nil || bmCount != 1 {
		t.Fatalf("expected 1 preserved bookmark, got %d (err=%v)", bmCount, err)
	}

	bmCols, err := tableColumns(conn, "bookmarks")
	if err != nil {
		t.Fatal(err)
	}
	if !bmCols["sync_id"] || !bmCols["updated_at"] {
		t.Fatalf("expected bookmarks.sync_id and bookmarks.updated_at columns, got %+v", bmCols)
	}

	requiredTables := []string{
		"quotes", "quote_tags", "quote_tag_links", "quote_sync_queue",
		"meta_tags", "meta_tag_members", "reflection_runs", "reflection_clusters", "reflection_notes",
	}
	for _, tbl := range requiredTables {
		ok, err := tableExists(conn, tbl)
		if err != nil || !ok {
			t.Fatalf("expected table %q to exist after v7 migration (ok=%v, err=%v)", tbl, ok, err)
		}
	}
}

func TestTagNormalizationTableDriven(t *testing.T) {
	cases := []struct {
		raw      string
		display  string
		norm     string
	}{
		{"  #Уважение  ", "Уважение", "уважение"},
		{"##Авторитет   власти", "Авторитет власти", "авторитет власти"},
		{"\t#  Дружба\nи\tДоверие ", "Дружба и Доверие", "дружба и доверие"},
		{"###", "", ""},
		{"   ", "", ""},
	}
	for _, tc := range cases {
		if got := models.CleanTagDisplay(tc.raw); got != tc.display {
			t.Errorf("CleanTagDisplay(%q) = %q, want %q", tc.raw, got, tc.display)
		}
		if got := models.NormalizeTagName(tc.raw); got != tc.norm {
			t.Errorf("NormalizeTagName(%q) = %q, want %q", tc.raw, got, tc.norm)
		}
	}
}

func TestQuotesRepository_CRUDInvariantsAndSyncQueue(t *testing.T) {
	conn, err := Open(filepath.Join(t.TempDir(), "quotes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := NewRepository(conn)

	book := &models.Book{
		Title:    "Тестовая книга",
		Author:   "Автор",
		Format:   "fb2",
		FilePath: "data/books/test.fb2",
		FileMD5:  "md5-test",
		Filename: "test.fb2",
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatal(err)
	}

	// Invariant: colored quote without tags must fail.
	_, err = repo.CreateQuote(models.CreateQuoteInput{
		BookID: book.ID,
		Kind:   models.QuoteKindQuote,
		Role:   models.QuoteRoleYellow,
		Text:   "Цитата без тега",
		Tags:   []string{"   ", "###"},
	})
	if !errors.Is(err, ErrQuoteTagRequired) {
		t.Fatalf("expected ErrQuoteTagRequired, got %v", err)
	}

	// Invariant: invalid role must fail.
	_, err = repo.CreateQuote(models.CreateQuoteInput{
		BookID: book.ID,
		Kind:   models.QuoteKindQuote,
		Role:   "blue",
		Text:   "Неверный цвет",
		Tags:   []string{"уважение"},
	})
	if !errors.Is(err, ErrInvalidQuoteRole) {
		t.Fatalf("expected ErrInvalidQuoteRole, got %v", err)
	}

	// Create valid quote with duplicate/dirty tags.
	created, err := repo.CreateQuote(models.CreateQuoteInput{
		BookID:        book.ID,
		BookFileMD5:   book.FileMD5,
		BookFilename:  book.Filename,
		BookTitle:     book.Title,
		BookAuthor:    book.Author,
		Kind:          models.QuoteKindQuote,
		Role:          models.QuoteRoleGreen,
		Text:          "Проверка временем важнее шума",
		ContextBefore: "До.",
		ContextAfter:  "После.",
		Comment:       "Сильный довод",
		ChapterIdx:    1,
		CharOffset:    42,
		ProgressPct:   15.5,
		Tags:          []string{"#Уважение", "  уважение ", "Авторитет"},
	})
	if err != nil {
		t.Fatalf("CreateQuote failed: %v", err)
	}
	if len(created.Tags) != 2 {
		t.Fatalf("expected 2 deduplicated tags, got %d", len(created.Tags))
	}

	// Update quote comment, role, status, tags.
	updated, err := repo.UpdateQuote(models.UpdateQuoteInput{
		ID:      created.ID,
		Role:    models.QuoteRoleRed,
		Comment: "Пересмотрено",
		Status:  models.QuoteStatusProcessed,
		Tags:    []string{"Уважение"},
	})
	if err != nil {
		t.Fatalf("UpdateQuote failed: %v", err)
	}
	if updated.Role != models.QuoteRoleRed || updated.Status != models.QuoteStatusProcessed || len(updated.Tags) != 1 {
		t.Fatalf("unexpected updated quote: %+v", updated)
	}

	// Create tag anchor.
	anchor, err := repo.CreateTagAnchor(models.CreateTagAnchorInput{
		Name:             "#Агорафобия",
		AnchorBookID:     book.ID,
		AnchorBookMD5:    book.FileMD5,
		AnchorChapterIdx: 3,
		AnchorCharOffset: 100,
		AnchorExcerpt:    "агорафобия",
	})
	if err != nil {
		t.Fatalf("CreateTagAnchor failed: %v", err)
	}
	if !anchor.IsAnchor || anchor.NormalizedName != "агорафобия" {
		t.Fatalf("unexpected tag anchor: %+v", anchor)
	}

	// Filter by tag and role.
	filtered, err := repo.ListQuotes(models.QuoteFilter{
		BookID: book.ID,
		Role:   models.QuoteRoleRed,
		Tag:    "#УВАЖЕНИЕ",
	})
	if err != nil || len(filtered) != 1 || filtered[0].ID != created.ID {
		t.Fatalf("ListQuotes filter failed: %+v (err=%v)", filtered, err)
	}

	// Soft delete quote -> tombstone in sync queue.
	if err := repo.DeleteQuote(created.ID); err != nil {
		t.Fatalf("DeleteQuote failed: %v", err)
	}
	active, err := repo.ListQuotes(models.QuoteFilter{BookID: book.ID})
	if err != nil || len(active) != 0 {
		t.Fatalf("expected 0 active quotes after soft delete, got %d (err=%v)", len(active), err)
	}
	queue, err := repo.ListQuoteSyncQueue()
	if err != nil || len(queue) < 2 {
		t.Fatalf("expected quote & tag items in quote_sync_queue, got %d (err=%v)", len(queue), err)
	}
}

func TestQuotesFixtureCollection_ValidAndLoadable(t *testing.T) {
	fixtureDir := filepath.Join("..", "..", "testdata", "quotes_fixture")
	fb2Path := filepath.Join(fixtureDir, "sample_quotes_book.fb2")
	parsed, err := parser.ParseBook(fb2Path)
	if err != nil {
		t.Fatalf("ParseBook(%s) failed: %v", fb2Path, err)
	}
	if len(parsed.Chapters) < 4 {
		t.Fatalf("expected >= 4 chapters in fixture FB2, got %d", len(parsed.Chapters))
	}

	seedRaw, err := os.ReadFile(filepath.Join(fixtureDir, "quotes_seed.json"))
	if err != nil {
		t.Fatal(err)
	}
	var seed models.QuoteFixtureSeed
	if err := json.Unmarshal(seedRaw, &seed); err != nil {
		t.Fatalf("unmarshal quotes_seed.json: %v", err)
	}
	if len(seed.Quotes) < 25 || len(seed.Quotes) > 30 {
		t.Fatalf("expected 25..30 quotes in seed, got %d", len(seed.Quotes))
	}
	if len(seed.Bookmarks) != 3 {
		t.Fatalf("expected 3 bookmarks in seed, got %d", len(seed.Bookmarks))
	}
	if len(seed.TagAnchors) < 1 {
		t.Fatalf("expected at least 1 tagAnchor in seed")
	}

	conn, err := Open(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := NewRepository(conn)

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
			t.Fatalf("load seed quote %s failed: %v", q.UUID, err)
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
			t.Fatalf("load seed tag anchor %s failed: %v", ta.Name, err)
		}
	}

	// Verify fixture properties required for Stage 8F:
	// 1. Overlap between #уважение and #авторитет
	respectQuotes, err := repo.ListQuotes(models.QuoteFilter{Tag: "уважение"})
	if err != nil {
		t.Fatal(err)
	}
	overlap := 0
	for _, q := range respectQuotes {
		for _, tg := range q.Tags {
			if tg.NormalizedName == "авторитет" {
				overlap++
			}
		}
	}
	if overlap < 5 {
		t.Fatalf("expected >= 5 quotes overlapping #уважение and #авторитет, got %d", overlap)
	}

	// 2. #дружба must have 0 red quotes
	friendshipRed, err := repo.ListQuotes(models.QuoteFilter{Tag: "дружба", Role: models.QuoteRoleRed})
	if err != nil {
		t.Fatal(err)
	}
	if len(friendshipRed) != 0 {
		t.Fatalf("expected 0 red quotes in #дружба, got %d", len(friendshipRed))
	}

	// 3. #агорафобия must have <= 1 quote
	agoraQuotes, err := repo.ListQuotes(models.QuoteFilter{Tag: "агорафобия"})
	if err != nil {
		t.Fatal(err)
	}
	if len(agoraQuotes) > 1 {
		t.Fatalf("expected <= 1 quote in #агорафобия, got %d", len(agoraQuotes))
	}

	// 4. Validate sync_packets/*.json parse cleanly
	packetFiles, err := filepath.Glob(filepath.Join(fixtureDir, "sync_packets", "*.json"))
	if err != nil || len(packetFiles) < 4 {
		t.Fatalf("expected >= 4 sync packet JSON files, got %d (err=%v)", len(packetFiles), err)
	}
	for _, pf := range packetFiles {
		raw, err := os.ReadFile(pf)
		if err != nil {
			t.Fatal(err)
		}
		var pkt models.QuoteSyncPacket
		if err := json.Unmarshal(raw, &pkt); err != nil {
			t.Fatalf("unmarshal sync packet %s: %v", pf, err)
		}
		if pkt.EntityUUID == "" || pkt.EntityType == "" || pkt.Action == "" {
			t.Fatalf("invalid sync packet %s: %+v", pf, pkt)
		}
	}
}
