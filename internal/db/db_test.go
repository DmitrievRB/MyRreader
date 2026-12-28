package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"MyRreader/internal/models"
)

func TestRepository_BooksHistoryPresetsAndSettings(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "library.db")
	conn, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer conn.Close()

	ver, err := SchemaVersion(conn)
	if err != nil || ver != CurrentSchemaVersion {
		t.Fatalf("got schema version %d (err=%v), want %d", ver, err, CurrentSchemaVersion)
	}

	var syncMode int
	if err := conn.QueryRow(`PRAGMA synchronous;`).Scan(&syncMode); err != nil || syncMode != 1 {
		t.Errorf("got PRAGMA synchronous=%d (err=%v), want 1 (NORMAL)", syncMode, err)
	}

	repo := NewRepository(conn)

	book := &models.Book{
		Title:    "Мастер и Маргарита",
		Author:   "Михаил Булгаков",
		Format:   "fb2.zip",
		FilePath: "data/books/master.fb2.zip",
		FileHash: "abc123",
		FileMD5:  "d41d8cd98f00b204e9800998ecf8427e",
		Filename: "master.fb2.zip",
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatalf("InsertBook failed: %v", err)
	}
	if book.ID == 0 {
		t.Fatalf("expected non-zero ID")
	}

	byMD5, err := repo.GetBookByMD5(book.FileMD5)
	if err != nil || byMD5.ID != book.ID {
		t.Fatalf("GetBookByMD5 failed: %+v (err=%v)", byMD5, err)
	}

	if err := repo.UpdateBookDriveFileID(book.ID, "drv-file-123"); err != nil {
		t.Fatalf("UpdateBookDriveFileID failed: %v", err)
	}
	byDrive, err := repo.GetBookByDriveFileID("drv-file-123")
	if err != nil || byDrive.ID != book.ID {
		t.Fatalf("GetBookByDriveFileID failed: %+v (err=%v)", byDrive, err)
	}
	byName, err := repo.GetBookByFilename("MASTER.FB2.ZIP")
	if err != nil || byName.ID != book.ID {
		t.Fatalf("GetBookByFilename failed: %+v (err=%v)", byName, err)
	}

	anchor := `{"prefix":"рукописи не ","anchor":"горят","suffix":" никогда"}`
	if err := repo.UpdateProgress(book.ID, 4, 1250, 42.5, anchor); err != nil {
		t.Fatalf("UpdateProgress failed: %v", err)
	}

	got, err := repo.GetBookByID(book.ID)
	if err != nil {
		t.Fatalf("GetBookByID failed: %v", err)
	}
	if got.ChapterIdx != 4 || got.CharOffset != 1250 || got.ProgressPercent != 42.5 || got.TextAnchor != anchor {
		t.Errorf("unexpected progress: %+v", got)
	}
	if got.SyncTimestampMs == 0 {
		t.Errorf("expected SyncTimestampMs to be updated")
	}

	// Verify reading_history retains at most 10 entries
	for i := 1; i <= 15; i++ {
		pct := float64(45 + i*3)
		if pct > 100 {
			pct = 100
		}
		if err := repo.UpdateProgress(book.ID, 4+i, i*100, pct, fmt.Sprintf(`{"anchor":"step-%d"}`, i)); err != nil {
			t.Fatalf("UpdateProgress[%d] failed: %v", i, err)
		}
	}
	hist, err := repo.ListReadingHistory(book.ID, 20)
	if err != nil {
		t.Fatalf("ListReadingHistory failed: %v", err)
	}
	if len(hist) != maxReadingHistoryPerBook {
		t.Fatalf("got %d reading_history entries, want %d", len(hist), maxReadingHistoryPerBook)
	}
	if hist[0].ChapterIdx != 19 {
		t.Errorf("expected most recent history chapter 19, got %d", hist[0].ChapterIdx)
	}

	// Presets CRUD
	if err := repo.SavePreset(models.Preset{Slot: 1, Name: "Ночь", SettingsJSON: `{"backgroundColor":"#111111"}`}); err != nil {
		t.Fatalf("SavePreset failed: %v", err)
	}
	if err := repo.SavePreset(models.Preset{Slot: 1, Name: "Тёплый", SettingsJSON: `{"backgroundColor":"#222222"}`}); err != nil {
		t.Fatalf("SavePreset upsert failed: %v", err)
	}
	presets, err := repo.ListPresets()
	if err != nil || len(presets) != 1 || presets[0].Name != "Тёплый" {
		t.Fatalf("unexpected presets: %+v (err=%v)", presets, err)
	}
	if err := repo.DeletePreset(1); err != nil {
		t.Fatalf("DeletePreset failed: %v", err)
	}

	// Bookmarks CRUD
	bm := &models.Bookmark{
		BookID:          book.ID,
		ChapterIdx:      4,
		CharOffset:      1250,
		TextAnchor:      anchor,
		Excerpt:         "Рукописи не горят",
		Note:            "Любимая цитата",
		ProgressPercent: 42.5,
	}
	if err := repo.AddBookmark(bm); err != nil || bm.ID == 0 {
		t.Fatalf("AddBookmark failed: %v (id=%d)", err, bm.ID)
	}
	bms, err := repo.ListBookmarks(book.ID)
	if err != nil || len(bms) != 1 || bms[0].Note != "Любимая цитата" {
		t.Fatalf("ListBookmarks unexpected: %+v (err=%v)", bms, err)
	}
	if err := repo.DeleteBookmark(bm.ID); err != nil {
		t.Fatalf("DeleteBookmark failed: %v", err)
	}
	// Re-add one bookmark to test cascade delete on DeleteBook
	if err := repo.AddBookmark(&models.Bookmark{BookID: book.ID, ChapterIdx: 1, Excerpt: "test"}); err != nil {
		t.Fatal(err)
	}

	// Settings roundtrip
	custom := models.AppearanceSettings{
		BackgroundColor: "#112233",
		TextColor:       "#EEEEEE",
		FontFamily:      "Custom_MyFont",
		FontSize:        22,
		LineHeight:      1.8,
		ColumnWidth:     800,
	}
	if err := repo.SaveSettings(custom); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	gotSettings, err := repo.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings failed: %v", err)
	}
	if gotSettings != custom {
		t.Errorf("got settings %+v, want %+v", gotSettings, custom)
	}

	// DeleteBook cascades reading_history
	if err := repo.DeleteBook(book.ID); err != nil {
		t.Fatalf("DeleteBook failed: %v", err)
	}
	books, err := repo.ListBooks()
	if err != nil {
		t.Fatalf("ListBooks failed: %v", err)
	}
	if len(books) != 0 {
		t.Errorf("expected 0 books after delete, got %d", len(books))
	}
	histAfter, err := repo.ListReadingHistory(book.ID, 10)
	if err != nil || len(histAfter) != 0 {
		t.Errorf("expected reading_history cascade delete, got %d (err=%v)", len(histAfter), err)
	}
	bmsAfter, err := repo.ListBookmarks(book.ID)
	if err != nil || len(bmsAfter) != 0 {
		t.Errorf("expected bookmarks cascade delete, got %d (err=%v)", len(bmsAfter), err)
	}
}

func TestMigrateFromStage1WithAutoBackup(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")

	// Create an authentic Stage 1 database (user_version=0, without file_md5/text_anchor/reading_history/presets)
	rawConn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = rawConn.Exec(`
CREATE TABLE books (
	id                INTEGER PRIMARY KEY AUTOINCREMENT,
	title             TEXT NOT NULL,
	author            TEXT NOT NULL DEFAULT '',
	series            TEXT NOT NULL DEFAULT '',
	series_index      INTEGER NOT NULL DEFAULT 0,
	format            TEXT NOT NULL,
	file_path         TEXT NOT NULL,
	file_hash         TEXT NOT NULL DEFAULT '',
	cover_url         TEXT NOT NULL DEFAULT '',
	drive_file_id     TEXT NOT NULL DEFAULT '',
	filename          TEXT NOT NULL,
	sync_timestamp_ms INTEGER NOT NULL DEFAULT 0,
	chapter_idx       INTEGER NOT NULL DEFAULT 0,
	char_offset       INTEGER NOT NULL DEFAULT 0,
	progress_percent  REAL NOT NULL DEFAULT 0.0,
	added_at          INTEGER NOT NULL,
	last_opened_at    INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO books (title, author, format, file_path, file_hash, filename, chapter_idx, char_offset, progress_percent, added_at, last_opened_at)
VALUES ('Старая книга', 'Автор', 'fb2', 'data/books/old.fb2', 'sha256old', 'old.fb2', 5, 12345, 51.2, 1000, 2000);
INSERT INTO settings (key, value) VALUES ('appearance', '{"backgroundColor":"#121212","textColor":"#EAEAEA","fontFamily":"Georgia, serif","fontSize":20,"lineHeight":1.7,"columnWidth":700}');
`)
	if err != nil {
		t.Fatal(err)
	}
	_ = rawConn.Close()

	// Now open with Stage 2A Open()
	conn, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(stage1 db) failed: %v", err)
	}
	defer conn.Close()

	ver, err := SchemaVersion(conn)
	if err != nil || ver != CurrentSchemaVersion {
		t.Fatalf("got schema version %d (err=%v), want %d", ver, err, CurrentSchemaVersion)
	}

	// Verify backup file exists
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	backupFound := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "library.db.bak-v0-") && !strings.HasSuffix(e.Name(), ".tmp") {
			backupFound = true
			break
		}
	}
	if !backupFound {
		t.Errorf("expected automatic backup library.db.bak-v0-* to be created in %s", dir)
	}

	// Verify existing book & settings preserved
	repo := NewRepository(conn)
	books, err := repo.ListBooks()
	if err != nil || len(books) != 1 {
		t.Fatalf("expected 1 preserved book, got %d (err=%v)", len(books), err)
	}
	if books[0].Title != "Старая книга" || books[0].ChapterIdx != 5 || books[0].ProgressPercent != 51.2 {
		t.Errorf("migrated book data altered: %+v", books[0])
	}
	settings, err := repo.GetSettings()
	if err != nil || settings.BackgroundColor != "#121212" || settings.FontSize != 20 {
		t.Errorf("migrated settings altered: %+v (err=%v)", settings, err)
	}

	// Verify new tables exist and work
	if err := repo.UpdateProgress(books[0].ID, 6, 300, 55.0, `{"anchor":"текст"}`); err != nil {
		t.Fatalf("UpdateProgress after migration failed: %v", err)
	}
}

func TestRepository_Stage4SyncTablesAndRollback(t *testing.T) {
	conn, err := Open(filepath.Join(t.TempDir(), "stage4.db"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer conn.Close()

	repo := NewRepository(conn)
	book := &models.Book{
		Title:    "Книга 9",
		Author:   "Автор",
		Format:   "fb2.zip",
		FilePath: "data/books/book9.fb2.zip",
		FileHash: "sha256-9",
		FileMD5:  "md5-9",
		Filename: "book9.fb2.zip",
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatalf("InsertBook failed: %v", err)
	}

	if err := repo.UpdateProgress(book.ID, 2, 100, 12.5, `{"anchor":"начало"}`); err != nil {
		t.Fatalf("UpdateProgress failed: %v", err)
	}

	// Apply remote synced progress
	if err := repo.ApplySyncedProgress(book.ID, 8, 15099, 42.7, "", 1789829259906, "po-id-1", 0, "moon_sync"); err != nil {
		t.Fatalf("ApplySyncedProgress failed: %v", err)
	}
	updated, err := repo.GetBookByID(book.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ChapterIdx != 8 || updated.CharOffset != 15099 || updated.ProgressPercent != 42.7 || updated.PoFileID != "po-id-1" {
		t.Fatalf("unexpected book after ApplySyncedProgress: %+v", updated)
	}

	hist, err := repo.ListReadingHistory(book.ID, 10)
	if err != nil || len(hist) < 2 {
		t.Fatalf("expected >=2 history entries, got %d (err=%v)", len(hist), err)
	}

	// Find the "before_sync" entry and roll back to it
	var rollbackID int64
	for _, h := range hist {
		if h.Source == "before_sync" {
			rollbackID = h.ID
			break
		}
	}
	if rollbackID == 0 {
		t.Fatalf("expected before_sync checkpoint in history: %+v", hist)
	}
	rolled, err := repo.RestoreReadingHistory(book.ID, rollbackID)
	if err != nil {
		t.Fatalf("RestoreReadingHistory failed: %v", err)
	}
	if rolled.ChapterIdx != 2 || rolled.CharOffset != 100 || rolled.ProgressPercent != 12.5 {
		t.Fatalf("unexpected position after rollback: %+v", rolled)
	}

	// Offline queue deduplication
	if err := repo.EnqueueSyncTask("push_po", book.ID, `{"pct":12.5}`, "offline 1"); err != nil {
		t.Fatalf("EnqueueSyncTask 1 failed: %v", err)
	}
	if err := repo.EnqueueSyncTask("push_po", book.ID, `{"pct":15.0}`, "offline 2"); err != nil {
		t.Fatalf("EnqueueSyncTask 2 failed: %v", err)
	}
	q, err := repo.ListSyncQueue()
	if err != nil || len(q) != 1 || q[0].Attempts != 2 || q[0].PayloadJSON != `{"pct":15.0}` {
		t.Fatalf("unexpected deduplicated queue: %+v (err=%v)", q, err)
	}
	if err := repo.DeleteSyncQueueItem(q[0].ID); err != nil {
		t.Fatal(err)
	}

	// Sync events & remote_books & preferences
	for i := 0; i < 5; i++ {
		if err := repo.AddSyncEvent("info", "position", book.Title, "msg"); err != nil {
			t.Fatal(err)
		}
	}
	evs, err := repo.ListSyncEvents(3)
	if err != nil || len(evs) != 3 {
		t.Fatalf("expected 3 limited sync events, got %d (err=%v)", len(evs), err)
	}

	if err := repo.ReplaceRemoteBooks([]models.RemoteBook{
		{DriveFileID: "d1", Name: "remote.fb2.zip", Size: 1024, MD5Checksum: "abc", PoFileID: "p1", PoTimestampMs: 999, PoPercent: 55.5},
	}); err != nil {
		t.Fatal(err)
	}
	rbs, err := repo.ListRemoteBooks()
	if err != nil || len(rbs) != 1 || rbs[0].PoPercent != 55.5 {
		t.Fatalf("unexpected remote_books: %+v (err=%v)", rbs, err)
	}
	if err := repo.DeleteRemoteBook("d1"); err != nil {
		t.Fatal(err)
	}

	prefs, err := repo.GetSyncPreferences()
	if err != nil || !prefs.AutoSyncOnStartup || prefs.AutoDownloadMode != "po_only" {
		t.Fatalf("unexpected default sync prefs: %+v (err=%v)", prefs, err)
	}
	prefs.AutoDownloadMode = "all"
	prefs.AutoSyncOnBookOpen = false
	if err := repo.SaveSyncPreferences(prefs); err != nil {
		t.Fatal(err)
	}

	// WindowState persistence
	ws, err := repo.GetWindowState()
	if err != nil || ws.Width != models.DefaultWindowWidth || ws.Height != models.DefaultWindowHeight {
		t.Fatalf("unexpected default window state: %+v (err=%v)", ws, err)
	}
	wantWS := models.WindowState{
		Width:       1440,
		Height:      900,
		X:           120,
		Y:           60,
		HasPosition: true,
		Maximised:   true,
	}
	if err := repo.SaveWindowState(wantWS); err != nil {
		t.Fatalf("SaveWindowState failed: %v", err)
	}
	gotWS, err := repo.GetWindowState()
	if err != nil || gotWS != wantWS {
		t.Fatalf("got window state %+v, want %+v (err=%v)", gotWS, wantWS, err)
	}
	prefs2, err := repo.GetSyncPreferences()
	if err != nil || prefs2.AutoDownloadMode != "all" || prefs2.AutoSyncOnBookOpen {
		t.Fatalf("unexpected saved sync prefs: %+v (err=%v)", prefs2, err)
	}
}

func TestUpdateBookMetadata(t *testing.T) {
	conn, err := Open(filepath.Join(t.TempDir(), "meta.db"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer conn.Close()

	repo := NewRepository(conn)
	book := &models.Book{
		Title:           "Архитектор душ XII",
		Author:          "Александр Вольт, Сергей Витальевич Карелин",
		Series:          "Архитектор душ",
		SeriesIndex:     12,
		Format:          "fb2.zip",
		FilePath:        "data/books/arch12.fb2.zip",
		FileHash:        "sha256-arch12",
		FileMD5:         "md5-arch12",
		DriveFileID:     "drv-arch12",
		Filename:        "arch12.fb2.zip",
		ProgressPercent: 37.5,
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatalf("InsertBook failed: %v", err)
	}

	updated, err := repo.UpdateBookMetadata(book.ID, "Архитектор Душ XII", "Александр Вольт, Сергей Карелин", "Архитектор Душ", 12)
	if err != nil {
		t.Fatalf("UpdateBookMetadata failed: %v", err)
	}
	if updated.Title != "Архитектор Душ XII" || updated.Author != "Александр Вольт, Сергей Карелин" || updated.Series != "Архитектор Душ" || updated.SeriesIndex != 12 {
		t.Fatalf("unexpected updated metadata: %+v", updated)
	}
	if updated.FileMD5 != "md5-arch12" || updated.DriveFileID != "drv-arch12" || updated.ProgressPercent != 37.5 {
		t.Fatalf("sync/progress fields altered unexpectedly: %+v", updated)
	}

	if _, err := repo.UpdateBookMetadata(999999, "X", "Y", "", 0); err != sql.ErrNoRows {
		t.Fatalf("expected sql.ErrNoRows for missing ID, got %v", err)
	}
}

func TestRepository_Stage7OPDSCatalogsAndV5Migration(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "opds.db")
	conn, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer conn.Close()

	ver, err := SchemaVersion(conn)
	if err != nil || ver != CurrentSchemaVersion {
		t.Fatalf("got schema version %d (err=%v), want %d", ver, err, CurrentSchemaVersion)
	}

	repo := NewRepository(conn)

	// Built-in defaults seeded on v5
	catalogs, err := repo.ListOPDSCatalogs()
	if err != nil {
		t.Fatalf("ListOPDSCatalogs failed: %v", err)
	}
	if len(catalogs) != 2 {
		t.Fatalf("expected 2 built-in OPDS catalogs, got %d: %+v", len(catalogs), catalogs)
	}
	if catalogs[0].BuiltinKey != "flibusta" || catalogs[1].BuiltinKey != "librusec" {
		t.Errorf("unexpected seeded catalog keys: %+v", catalogs)
	}

	// Create custom catalog
	created, err := repo.SaveOPDSCatalog(models.OPDSCatalog{
		Name:     "My Calibre",
		URL:      "http://localhost:8080/opds",
		Username: "reader",
		Password: "secret",
	})
	if err != nil || created.ID == 0 || created.IsBuiltin {
		t.Fatalf("SaveOPDSCatalog create failed: %+v (err=%v)", created, err)
	}
	if created.SortOrder != 3 {
		t.Errorf("expected sortOrder=3, got %d", created.SortOrder)
	}

	// Update catalog
	created.URL = "http://192.168.1.10:8080/opds"
	created.Name = "Home Calibre"
	updated, err := repo.SaveOPDSCatalog(*created)
	if err != nil || updated.URL != "http://192.168.1.10:8080/opds" || updated.Name != "Home Calibre" {
		t.Fatalf("SaveOPDSCatalog update failed: %+v (err=%v)", updated, err)
	}

	// Touch last_used_at
	if err := repo.TouchOPDSCatalogUsed(updated.ID); err != nil {
		t.Fatalf("TouchOPDSCatalogUsed failed: %v", err)
	}
	fetched, err := repo.GetOPDSCatalog(updated.ID)
	if err != nil || fetched.LastUsedAt == 0 {
		t.Fatalf("expected non-zero LastUsedAt, got %+v (err=%v)", fetched, err)
	}

	// Delete built-in and restore
	if err := repo.DeleteOPDSCatalog(catalogs[0].ID); err != nil {
		t.Fatalf("DeleteOPDSCatalog failed: %v", err)
	}
	restored, err := repo.RestoreDefaultOPDSCatalogs()
	if err != nil || len(restored) != 3 {
		t.Fatalf("RestoreDefaultOPDSCatalogs failed: len=%d err=%v", len(restored), err)
	}
}

func TestMigrateFromV8ToV9WithRemoteStateAndBackup(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "v8.db")

	// Build a minimal valid v8 database with existing Drive IDs across books, book_layers, and remote_books.
	connV8, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateToV1(connV8); err != nil {
		t.Fatal(err)
	}
	if err := migrateToV2(connV8); err != nil {
		t.Fatal(err)
	}
	if err := migrateToV3(connV8); err != nil {
		t.Fatal(err)
	}
	if err := migrateToV4(connV8); err != nil {
		t.Fatal(err)
	}
	if err := migrateToV5(connV8); err != nil {
		t.Fatal(err)
	}
	if err := migrateToV6(connV8); err != nil {
		t.Fatal(err)
	}
	if err := migrateToV7(connV8); err != nil {
		t.Fatal(err)
	}
	if err := migrateToV8(connV8); err != nil {
		t.Fatal(err)
	}

	if _, err := connV8.Exec(`
		INSERT INTO books (title, author, format, file_path, file_hash, file_md5, drive_file_id, po_file_id, filename, sync_timestamp_ms, added_at)
		VALUES ('Война и мир', 'Толстой', 'fb2.zip', 'data/books/war.fb2.zip', 'sha-war', 'MD5WAR', 'drv-book-war', 'drv-po-war', 'war.fb2.zip', 1700000000000, 1000);
		INSERT INTO books (title, author, format, file_path, file_hash, file_md5, drive_file_id, po_file_id, filename, sync_timestamp_ms, added_at)
		VALUES ('Локальная', 'Автор', 'fb2', 'data/books/local.fb2', 'sha-local', 'md5local', '', '', 'local.fb2', 0, 1000);
		INSERT INTO book_layers (book_id, layer_id, schema_version, status, file_hash, file_md5, filename, format, local_path, drive_file_id, created_at, updated_at)
		VALUES (1, 'layer-1', 1, 'ready', 'AABBCC', 'md5war', 'war.fb2.zip', 'fb2.zip', 'data/layers/aabbcc.layer.json', 'drv-layer-war', 1000, 1700000005000);
		INSERT INTO remote_books (drive_file_id, name, size, md5_checksum, modified_ms, po_file_id, po_timestamp_ms, po_percent, updated_at)
		VALUES ('drv-cloud-1', 'cloud.fb2', 2048, 'MD5CLOUD', 1700000010000, 'drv-cloud-po', 1700000020000, 15.0, 1700000030000);
	`); err != nil {
		t.Fatalf("seed v8 data: %v", err)
	}
	_ = connV8.Close()

	connV9, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(v8 db) failed: %v", err)
	}
	defer connV9.Close()

	ver, err := SchemaVersion(connV9)
	if err != nil || ver != CurrentSchemaVersion {
		t.Fatalf("schema version = %d (err=%v), want %d", ver, err, CurrentSchemaVersion)
	}

	// Verify automatic backup library/v8.db.bak-v8-* was created.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	backupFound := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "v8.db.bak-v8-") && !strings.HasSuffix(e.Name(), ".tmp") {
			backupFound = true
			break
		}
	}
	if !backupFound {
		t.Errorf("expected automatic backup v8.db.bak-v8-* in %s", dir)
	}

	repo := NewRepository(connV9)

	// Old Drive columns must remain intact (not dropped).
	bookWar, err := repo.GetBookByFilename("war.fb2.zip")
	if err != nil || bookWar.DriveFileID != "drv-book-war" || bookWar.PoFileID != "drv-po-war" {
		t.Fatalf("deprecated columns altered: %+v (err=%v)", bookWar, err)
	}

	// Verify backfilled remote_state entries for gdrive_legacy.
	checkRS := func(relPath, wantPID, wantMD5 string, wantSize int64) {
		t.Helper()
		rs, err := repo.GetRemoteState("gdrive_legacy", relPath)
		if err != nil || rs == nil {
			t.Fatalf("GetRemoteState(%q) missing: rs=%+v err=%v", relPath, rs, err)
		}
		if rs.ProviderID != wantPID || rs.MD5 != wantMD5 || rs.Size != wantSize {
			t.Fatalf("remote_state[%q] = %+v, want pid=%q md5=%q size=%d", relPath, rs, wantPID, wantMD5, wantSize)
		}
	}

	checkRS("war.fb2.zip", "drv-book-war", "md5war", 0)
	checkRS(".myreader_positions/war.fb2.zip.po", "drv-po-war", "", 0)
	checkRS(".myreader_layers/aabbcc.layer.json", "drv-layer-war", "", 0)
	checkRS("cloud.fb2", "drv-cloud-1", "md5cloud", 2048)
	checkRS(".myreader_positions/cloud.fb2.po", "drv-cloud-po", "", 0)

	// Lookup via idx_remote_state_transport_provider.
	byPID, err := repo.GetRemoteStateByProviderID("gdrive_legacy", "drv-layer-war")
	if err != nil || byPID == nil || byPID.Path != ".myreader_layers/aabbcc.layer.json" {
		t.Fatalf("GetRemoteStateByProviderID failed: %+v (err=%v)", byPID, err)
	}
}

func TestQA1_BookHashAndMD5CaseInsensitive(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "library.db")
	conn, err := Open(dbPath)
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
		FileHash: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		FileMD5:  "0123456789abcdef0123456789abcdef",
		Filename: "test.fb2",
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatal(err)
	}
	byHash, err := repo.GetBookByHash(strings.ToUpper(book.FileHash))
	if err != nil || byHash == nil || byHash.ID != book.ID {
		t.Fatalf("GetBookByHash uppercase failed: book=%+v err=%v", byHash, err)
	}
	byMD5, err := repo.GetBookByMD5(strings.ToUpper(book.FileMD5))
	if err != nil || byMD5 == nil || byMD5.ID != book.ID {
		t.Fatalf("GetBookByMD5 uppercase failed: book=%+v err=%v", byMD5, err)
	}
}
