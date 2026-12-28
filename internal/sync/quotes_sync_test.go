package sync

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"MyRreader/internal/db"
	"MyRreader/internal/models"
)

func TestQuotesSync_FixturePackets_IdempotentAndTombstone(t *testing.T) {
	conn, err := db.Open(filepath.Join(t.TempDir(), "quotes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := db.NewRepository(conn)

	book := &models.Book{
		Title:    "Записки о доверии, стойкости и путях",
		Author:   "Алексей Архивариус",
		Format:   "fb2",
		FilePath: filepath.Join("..", "..", "testdata", "quotes_fixture", "sample_quotes_book.fb2"),
		FileMD5:  "fixture-md5-001",
		Filename: "sample_quotes_book.fb2",
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatal(err)
	}

	tr := newTestTransport()
	_ = tr.EnsureDir(context.Background(), "Books/.myreader_quotes")

	packetPaths, err := filepath.Glob(filepath.Join("..", "..", "testdata", "quotes_fixture", "sync_packets", "*.json"))
	if err != nil || len(packetPaths) < 4 {
		t.Fatalf("expected >= 4 fixture sync_packets, got %d (err=%v)", len(packetPaths), err)
	}
	for _, p := range packetPaths {
		raw, rErr := os.ReadFile(p)
		if rErr != nil {
			t.Fatal(rErr)
		}
		seedRemoteBytes(t, tr, "Books/.myreader_quotes/"+filepath.Base(p), raw)
	}

	var emittedQuotesUpdated int
	eng := NewEngine(Config{
		Transport:         tr,
		Repo:              repo,
		DeviceID:          "pc-test-01",
		EmitQuotesUpdated: func() { emittedQuotesUpdated++ },
	})

	pulled, pushed, errs := eng.SyncQuotes(context.Background())
	if len(errs) != 0 {
		t.Fatalf("unexpected sync errors: %v", errs)
	}
	if pulled < 3 || pushed != 0 {
		t.Fatalf("got pulled=%d pushed=%d, want pulled>=3 pushed=0", pulled, pushed)
	}
	if emittedQuotesUpdated != 1 {
		t.Fatalf("expected EmitQuotesUpdated once, got %d", emittedQuotesUpdated)
	}

	active, err := repo.ListQuotes(models.QuoteFilter{BookID: book.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].UUID != "22222222-2222-4222-8222-222222222202" {
		t.Fatalf("expected only quote 2222...02 active after tombstone, got %+v", active)
	}
	if active[0].Status != models.QuoteStatusInbox || len(active[0].Tags) != 1 || active[0].Tags[0].NormalizedName != "дружба" {
		t.Fatalf("unexpected imported quote payload: %+v", active[0])
	}

	deletedQ, err := repo.GetQuoteByUUID("11111111-1111-4111-8111-111111111101")
	if err != nil || deletedQ.DeletedAt <= 0 {
		t.Fatalf("expected quote 1111...01 to be soft-deleted, got %+v (err=%v)", deletedQ, err)
	}

	tagAnchor, err := repo.GetQuoteTagByUUID("33333333-3333-4333-8333-333333333303")
	if err != nil || !tagAnchor.IsAnchor || tagAnchor.NormalizedName != "агорафобия" || tagAnchor.AnchorBookID != book.ID {
		t.Fatalf("unexpected tag anchor: %+v (err=%v)", tagAnchor, err)
	}

	// All 4 fixture files must be moved to processed/ and none left active in .myreader_quotes/.
	activeRemote, _ := tr.List(context.Background(), "Books/.myreader_quotes")
	var remainingJSON int
	var hasProcessedDir bool
	for _, f := range activeRemote {
		if f.IsDir && f.Name == quotesProcessedSubfolderName {
			hasProcessedDir = true
		} else if !f.IsDir && strings.HasSuffix(f.Name, ".json") {
			remainingJSON++
		}
	}
	if remainingJSON != 0 || !hasProcessedDir {
		t.Fatalf("expected 0 remaining json files and processed/ dir, got rem=%d hasDir=%v", remainingJSON, hasProcessedDir)
	}
	archivedFiles, _ := tr.List(context.Background(), "Books/.myreader_quotes/processed")
	if len(archivedFiles) != len(packetPaths) {
		t.Fatalf("expected %d archived files in processed/, got %d", len(packetPaths), len(archivedFiles))
	}

	// Idempotency: re-running SyncQuotes does nothing, and an older out-of-order packet cannot resurrect tombstone.
	rawStale, _ := os.ReadFile(filepath.Join("..", "..", "testdata", "quotes_fixture", "sync_packets", "quote_11111111-1111-4111-8111-111111111101.json"))
	seedRemoteBytes(t, tr, "Books/.myreader_quotes/quote_11111111-1111-4111-8111-111111111101_stale.json", rawStale)
	pulled2, pushed2, errs2 := eng.SyncQuotes(context.Background())
	if len(errs2) != 0 || pulled2 != 0 || pushed2 != 0 {
		t.Fatalf("expected no-op on stale/idempotent re-sync, got pulled=%d pushed=%d errs=%v", pulled2, pushed2, errs2)
	}
	stillActive, _ := repo.ListQuotes(models.QuoteFilter{BookID: book.ID})
	if len(stillActive) != 1 {
		t.Fatalf("tombstone must not be resurrected by stale upsert, got %d active", len(stillActive))
	}
}

func TestQuotesSync_TwoDevicesOfflineMerge_BookmarksAndRetry(t *testing.T) {
	connPC, err := db.Open(filepath.Join(t.TempDir(), "pc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connPC.Close()
	repoPC := db.NewRepository(connPC)

	connAnd, err := db.Open(filepath.Join(t.TempDir(), "android.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connAnd.Close()
	repoAnd := db.NewRepository(connAnd)

	bookPC := &models.Book{
		Title:    "Общая книга",
		Author:   "Автор",
		Format:   "fb2",
		FilePath: "shared.fb2",
		FileMD5:  "md5-shared-001",
		Filename: "shared.fb2",
	}
	if err := repoPC.InsertBook(bookPC); err != nil {
		t.Fatal(err)
	}
	bookAnd := *bookPC
	bookAnd.ID = 0
	if err := repoAnd.InsertBook(&bookAnd); err != nil {
		t.Fatal(err)
	}

	tr := newTestTransport()
	engPC := NewEngine(Config{Transport: tr, Repo: repoPC, DeviceID: "pc-dev-1"})
	engAnd := NewEngine(Config{Transport: tr, Repo: repoAnd, DeviceID: "android-dev-2"})

	// PC creates a quote and a bookmark offline.
	qPC, err := repoPC.CreateQuote(models.CreateQuoteInput{
		BookID:        bookPC.ID,
		BookFileMD5:   bookPC.FileMD5,
		BookFilename:  bookPC.Filename,
		BookTitle:     bookPC.Title,
		BookAuthor:    bookPC.Author,
		Kind:          models.QuoteKindQuote,
		Role:          models.QuoteRoleYellow,
		Text:          "Первичная мысль с ПК",
		ContextBefore: "До.",
		ContextAfter:  "После.",
		Comment:       "Создано на ПК",
		ChapterIdx:    0,
		CharOffset:    120,
		ProgressPct:   15.0,
		Tags:          []string{"Философия"},
	})
	if err != nil {
		t.Fatal(err)
	}
	bmPC := &models.Bookmark{
		BookID:          bookPC.ID,
		ChapterIdx:      0,
		CharOffset:      80,
		TextAnchor:      `{"anchor":"Начало главы"}`,
		Excerpt:         "Начало главы",
		Note:            "Закладка с ПК",
		ProgressPercent: 10.0,
	}
	if err := repoPC.AddBookmark(bmPC); err != nil {
		t.Fatal(err)
	}

	// Simulate transient upload failure on first item -> failed item stays in queue (attempts=1), second succeeds.
	tr.mu.Lock()
	tr.failNextPut = true
	tr.mu.Unlock()
	_, pushedFail, errsFail := engPC.SyncQuotes(context.Background())
	if len(errsFail) == 0 || pushedFail != 1 {
		t.Fatalf("expected 1 upload error and 1 succeeded push, got pushed=%d errs=%v", pushedFail, errsFail)
	}
	if qItems, _ := repoPC.ListQuoteSyncQueue(); len(qItems) != 1 || qItems[0].Attempts != 1 {
		t.Fatalf("expected 1 item retained with attempts=1 in quote_sync_queue after partial failure, got %+v", qItems)
	}

	// Reconnect: PC pushes remaining item; subsequent PC sync must NOT consume its own packets (self-echo guard).
	pulledPC, pushedPC, errsPC := engPC.SyncQuotes(context.Background())
	if len(errsPC) != 0 || pulledPC != 0 || pushedPC != 1 {
		t.Fatalf("got pulled=%d pushed=%d errs=%v", pulledPC, pushedPC, errsPC)
	}
	if qItems, _ := repoPC.ListQuoteSyncQueue(); len(qItems) != 0 {
		t.Fatalf("expected empty quote_sync_queue after push, got %d", len(qItems))
	}

	pulledEcho, pushedEcho, errsEcho := engPC.SyncQuotes(context.Background())
	if len(errsEcho) != 0 || pulledEcho != 0 || pushedEcho != 0 {
		t.Fatalf("expected self-echo skip on PC, got pulled=%d pushed=%d errs=%v", pulledEcho, pushedEcho, errsEcho)
	}

	// Android syncs -> pulls quote + bookmark and archives both to processed/.
	pulledAnd, pushedAnd, errsAnd := engAnd.SyncQuotes(context.Background())
	if len(errsAnd) != 0 || pulledAnd != 2 || pushedAnd != 0 {
		t.Fatalf("Android sync: got pulled=%d pushed=%d errs=%v", pulledAnd, pushedAnd, errsAnd)
	}
	andQuotes, _ := repoAnd.ListQuotes(models.QuoteFilter{BookID: bookAnd.ID})
	if len(andQuotes) != 1 || andQuotes[0].UUID != qPC.UUID || andQuotes[0].Comment != "Создано на ПК" {
		t.Fatalf("unexpected Android quotes: %+v", andQuotes)
	}
	andBookmarks, _ := repoAnd.ListBookmarks(bookAnd.ID)
	if len(andBookmarks) != 1 || andBookmarks[0].SyncID != bmPC.SyncID || andBookmarks[0].Note != "Закладка с ПК" {
		t.Fatalf("unexpected Android bookmarks: %+v", andBookmarks)
	}

	// Concurrent offline edits:
	// - Android updates the quote's role/comment/tags + deletes the bookmark.
	// - PC creates a new tag anchor on the same tag name ("философия") + creates a new quote.
	if _, err := repoAnd.UpdateQuote(models.UpdateQuoteInput{
		ID:      andQuotes[0].ID,
		Role:    models.QuoteRoleGreen,
		Comment: "Дополнено на Android",
		Status:  models.QuoteStatusProcessed,
		Tags:    []string{"философия", "практика"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repoAnd.DeleteBookmark(andBookmarks[0].ID); err != nil {
		t.Fatal(err)
	}

	if _, err := repoPC.CreateTagAnchor(models.CreateTagAnchorInput{
		Name:             "Философия",
		AnchorBookID:     bookPC.ID,
		AnchorBookMD5:    bookPC.FileMD5,
		AnchorChapterIdx: 1,
		AnchorCharOffset: 50,
		AnchorExcerpt:    "философия",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repoPC.CreateQuote(models.CreateQuoteInput{
		BookID:       bookPC.ID,
		BookFileMD5:  bookPC.FileMD5,
		BookFilename: bookPC.Filename,
		BookTitle:    bookPC.Title,
		BookAuthor:   bookPC.Author,
		Kind:         models.QuoteKindQuote,
		Role:         models.QuoteRoleRed,
		Text:         "Вторая мысль с ПК",
		Tags:         []string{"практика"},
	}); err != nil {
		t.Fatal(err)
	}

	// Android pushes its edits -> PC syncs -> Android syncs. Both must converge identically!
	if _, pushed, errs := engAnd.SyncQuotes(context.Background()); len(errs) != 0 || pushed != 2 {
		t.Fatalf("Android push: pushed=%d errs=%v", pushed, errs)
	}
	if pulled, pushed, errs := engPC.SyncQuotes(context.Background()); len(errs) != 0 || pulled != 2 || pushed != 2 {
		t.Fatalf("PC sync: pulled=%d pushed=%d errs=%v", pulled, pushed, errs)
	}
	if pulled, pushed, errs := engAnd.SyncQuotes(context.Background()); len(errs) != 0 || pulled != 2 || pushed != 0 {
		t.Fatalf("Android final sync: pulled=%d pushed=%d errs=%v", pulled, pushed, errs)
	}

	finalPCQuotes, _ := repoPC.ListQuotes(models.QuoteFilter{BookID: bookPC.ID})
	finalAndQuotes, _ := repoAnd.ListQuotes(models.QuoteFilter{BookID: bookAnd.ID})
	if len(finalPCQuotes) != 2 || len(finalAndQuotes) != 2 {
		t.Fatalf("expected 2 quotes on both devices, got PC=%d Android=%d", len(finalPCQuotes), len(finalAndQuotes))
	}
	pcUpdated, _ := repoPC.GetQuoteByUUID(qPC.UUID)
	if pcUpdated.Role != models.QuoteRoleGreen || pcUpdated.Comment != "Дополнено на Android" || len(pcUpdated.Tags) != 2 {
		t.Fatalf("expected Android's update merged on PC, got %+v", pcUpdated)
	}
	pcBookmarks, _ := repoPC.ListBookmarks(bookPC.ID)
	if len(pcBookmarks) != 0 {
		t.Fatalf("expected PC bookmark deleted by Android tombstone, got %+v", pcBookmarks)
	}
	andTags, _ := repoAnd.ListQuoteTags(false)
	var foundAnchor bool
	for _, tg := range andTags {
		if tg.NormalizedName == "философия" && tg.IsAnchor && tg.AnchorBookID == bookAnd.ID {
			foundAnchor = true
		}
	}
	if !foundAnchor {
		t.Fatalf("expected tag anchor 'философия' synced & linked on Android, got %+v", andTags)
	}
}

func TestQuotesSync_OrphanRelinkAndSyncAllIntegration(t *testing.T) {
	conn, err := db.Open(filepath.Join(t.TempDir(), "orphan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := db.NewRepository(conn)

	tr := newTestTransport()
	_ = tr.EnsureDir(context.Background(), "Books/.myreader_quotes")
	rawQuote, err := os.ReadFile(filepath.Join("..", "..", "testdata", "quotes_fixture", "sync_packets", "quote_22222222-2222-4222-8222-222222222202.json"))
	if err != nil {
		t.Fatal(err)
	}
	seedRemoteBytes(t, tr, "Books/.myreader_quotes/quote_22222222-2222-4222-8222-222222222202.json", rawQuote)

	// Also seed a remote bookmark packet for a book not yet imported locally.
	bmPkt, _ := json.Marshal(models.QuoteSyncPacket{
		SchemaVersion: 1,
		EntityType:    "quote",
		EntityUUID:    "c0000001-0000-4000-8000-000000000099",
		Action:        "upsert",
		DeviceID:      "android-phone",
		TimestampMs:   1765780005000,
		Quote: &models.QuoteSyncBody{
			BookFileMD5:  "fixture-md5-001",
			BookFilename: "sample_quotes_book.fb2",
			BookTitle:    "Записки о доверии, стойкости и путях",
			Kind:         models.QuoteKindBookmark,
			Text:         "Закладка до скачивания книги",
			Comment:      "Синхронизирована заранее",
			ChapterIdx:   1,
			CharOffset:   100,
			ProgressPct:  40.0,
			CreatedAt:    1765780005000,
			UpdatedAt:    1765780005000,
		},
	})
	seedRemoteBytes(t, tr, "Books/.myreader_quotes/quote_c0000001-0000-4000-8000-000000000099.json", bmPkt)

	eng := NewEngine(Config{Transport: tr, Repo: repo, DeviceID: "pc-orphan-test"})
	summary, err := eng.SyncAll(context.Background(), "test")
	if err != nil {
		t.Fatalf("SyncAll failed: %v", err)
	}
	if summary.QuotesPulled != 2 {
		t.Fatalf("expected 2 pulled items (quote + orphan bookmark), got %d (errs=%v)", summary.QuotesPulled, summary.Errors)
	}

	// Now import/insert the book locally and relink orphans.
	book := &models.Book{
		Title:    "Записки о доверии, стойкости и путях",
		Format:   "fb2",
		FilePath: "sample_quotes_book.fb2",
		FileMD5:  "fixture-md5-001",
		Filename: "sample_quotes_book.fb2",
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatal(err)
	}
	linked, err := repo.RelinkOrphanQuotesAndAnchors()
	if err != nil {
		t.Fatal(err)
	}
	if linked != 2 {
		t.Fatalf("expected 2 relinked items, got %d", linked)
	}

	bookQuotes, _ := repo.ListQuotes(models.QuoteFilter{BookID: book.ID})
	if len(bookQuotes) != 1 || bookQuotes[0].UUID != "22222222-2222-4222-8222-222222222202" {
		t.Fatalf("expected relinked quote for book, got %+v", bookQuotes)
	}
	bookBms, _ := repo.ListBookmarks(book.ID)
	if len(bookBms) != 1 || bookBms[0].SyncID != "c0000001-0000-4000-8000-000000000099" {
		t.Fatalf("expected materialized bookmark after book import, got %+v", bookBms)
	}
}

func TestQuotesSync_EnsureBookmarksSeededForTransport_AndTrySyncQuotes(t *testing.T) {
	conn, err := db.Open(filepath.Join(t.TempDir(), "seed.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := db.NewRepository(conn)

	book := &models.Book{
		Title:    "Путь Строителя 5",
		Author:   "Алексей Ковтунов",
		Format:   "fb2.zip",
		FilePath: "builder5.fb2.zip",
		FileMD5:  "c06333b02a4379eda66656df940f3dea",
		Filename: "Путь Строителя 5.fb2.zip",
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatal(err)
	}
	bm := &models.Bookmark{
		BookID:          book.ID,
		ChapterIdx:      0,
		CharOffset:      17562,
		Excerpt:         "обрёл обратно в дом",
		ProgressPercent: 4.34,
	}
	if err := repo.AddBookmark(bm); err != nil {
		t.Fatal(err)
	}
	// Simulate switching to a new transport after the bookmark was already flushed on an older one.
	qItems, err := repo.ListQuoteSyncQueue()
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range qItems {
		if err := repo.DeleteQuoteSyncQueueItem(it.ID); err != nil {
			t.Fatal(err)
		}
	}

	tr := newTestTransport()
	eng := NewEngine(Config{Transport: tr, Repo: repo, DeviceID: "pc-seed-test"})

	// While engine mutex is held, TrySyncQuotes must skip immediately without blocking or erroring.
	eng.mu.Lock()
	pulledBusy, pushedBusy, errsBusy, ranBusy := eng.TrySyncQuotes(context.Background())
	eng.mu.Unlock()
	if ranBusy || pulledBusy != 0 || pushedBusy != 0 || len(errsBusy) != 0 {
		t.Fatalf("expected TrySyncQuotes skip while locked, got ran=%v pulled=%d pushed=%d errs=%v", ranBusy, pulledBusy, pushedBusy, errsBusy)
	}

	// First sync on transport seeds existing bookmark once and uploads it.
	_, pushed, errs, ran := eng.TrySyncQuotes(context.Background())
	if !ran || len(errs) != 0 || pushed != 1 {
		t.Fatalf("expected seeded bookmark pushed once, got ran=%v pushed=%d errs=%v", ran, pushed, errs)
	}

	// Second sync on the same transport does not re-seed or re-upload.
	_, pushed2, errs2, ran2 := eng.TrySyncQuotes(context.Background())
	if !ran2 || len(errs2) != 0 || pushed2 != 0 {
		t.Fatalf("expected no re-seed on repeat sync, got ran=%v pushed=%d errs=%v", ran2, pushed2, errs2)
	}

	// Full re-enqueue helper queues active quote + tag + bookmark together.
	if _, err := repo.CreateQuote(models.CreateQuoteInput{
		BookID:   book.ID,
		Kind:     models.QuoteKindQuote,
		Role:     models.QuoteRoleYellow,
		Text:     "Тестовая цитата",
		Tags:     []string{"тест"},
		DeviceID: "pc-seed-test",
	}); err != nil {
		t.Fatal(err)
	}
	// Clear queue to verify EnqueueAllQuotesAndBookmarksForSync puts all 3 entities back.
	qItems2, _ := repo.ListQuoteSyncQueue()
	for _, it := range qItems2 {
		_ = repo.DeleteQuoteSyncQueueItem(it.ID)
	}
	n, err := repo.EnqueueAllQuotesAndBookmarksForSync()
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("expected 3 entities re-enqueued (bookmark + tag + quote), got %d", n)
	}
	rem, err := repo.ListQuoteSyncQueue()
	if err != nil || len(rem) != 3 {
		t.Fatalf("expected 3 items in quote_sync_queue, got %d (err=%v)", len(rem), err)
	}
}
