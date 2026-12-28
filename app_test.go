package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"MyRreader/internal/db"
	"MyRreader/internal/fsutil"
	"MyRreader/internal/gdrive"
	"MyRreader/internal/models"
	"MyRreader/internal/paths"
	"MyRreader/internal/server"
	syncpkg "MyRreader/internal/sync"
	"MyRreader/internal/sync/transport"
	"golang.org/x/text/encoding/charmap"
)

func makeTestPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 120, G: 180, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestAppStage2AEndToEnd(t *testing.T) {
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

	// Create a sample .fb2.zip (Windows-1251 encoded) with large PNG cover + inline illustration
	coverBytes := makeTestPNG(800, 1200)
	coverB64 := base64.StdEncoding.EncodeToString(coverBytes)
	illBytes := makeTestPNG(100, 60)
	illB64 := base64.StdEncoding.EncodeToString(illBytes)

	fb2UTF8 := `<?xml version="1.0" encoding="windows-1251"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0" xmlns:l="http://www.w3.org/1999/xlink">
  <description>
    <title-info>
      <author><first-name>Александр</first-name><last-name>Пушкин</last-name></author>
      <book-title>Капитанская дочка</book-title>
      <coverpage><image l:href="#cover.png"/></coverpage>
    </title-info>
  </description>
  <body>
    <section>
      <title><p>Глава I</p></title>
      <p>Береги честь смолоду и проверяй программирование<a l:href="#n1" type="note">[1]</a>.</p>
      <image l:href="#pic.png"/>
    </section>
    <section>
      <title><p>Глава II</p></title>
      <p>Вожатый остановил кибитку на постоялом дворе.</p>
    </section>
  </body>
  <body name="notes">
    <section id="n1">
      <title><p>1</p></title>
      <p>Пословица из эпиграфа.</p>
    </section>
  </body>
  <binary id="cover.png" content-type="image/png">` + coverB64 + `</binary>
  <binary id="pic.png" content-type="image/png">` + illB64 + `</binary>
</FictionBook>`

	encodedFB2, err := charmap.Windows1251.NewEncoder().Bytes([]byte(fb2UTF8))
	if err != nil {
		t.Fatalf("encode windows-1251 failed: %v", err)
	}

	srcZip := filepath.Join(baseDir, "kapitanskaya.fb2.zip")
	zf, err := os.Create(srcZip)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, err := zw.Create("kapitanskaya.fb2")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(encodedFB2)
	_ = zw.Close()
	_ = zf.Close()

	// 1. ImportBook: MD5 + resized 360px JPEG cover
	imported, err := app.ImportBook(srcZip)
	if err != nil {
		t.Fatalf("ImportBook failed: %v", err)
	}
	if imported.Title != "Капитанская дочка" || imported.Author != "Александр Пушкин" {
		t.Errorf("unexpected metadata: %+v", imported)
	}
	if len(imported.FileMD5) != 32 || len(imported.FileHash) != 64 {
		t.Errorf("expected both SHA-256 and MD5, got hash=%q md5=%q", imported.FileHash, imported.FileMD5)
	}
	if !strings.HasPrefix(imported.CoverURL, "/covers/") || !strings.HasSuffix(imported.CoverURL, ".jpg") {
		t.Errorf("expected resized /covers/*.jpg URL, got %q", imported.CoverURL)
	}
	coverFile := filepath.Join(appPaths.CoversDir, filepath.Base(strings.TrimPrefix(imported.CoverURL, "/covers/")))
	coverData, err := os.ReadFile(coverFile)
	if err != nil {
		t.Fatalf("read cover file failed: %v", err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(coverData))
	if err != nil || cfg.Width != 360 {
		t.Errorf("expected resized cover width 360, got %+v (err=%v)", cfg, err)
	}

	// 2. Deduplication by hash / md5
	dup, err := app.ImportBook(srcZip)
	if err != nil {
		t.Fatalf("duplicate ImportBook failed: %v", err)
	}
	if dup.ID != imported.ID {
		t.Errorf("expected duplicate import to return ID %d, got %d", imported.ID, dup.ID)
	}

	// 3. OpenBook -> lightweight BookManifest + RAM cache
	manifest, err := app.OpenBook(imported.ID)
	if err != nil {
		t.Fatalf("OpenBook failed: %v", err)
	}
	if len(manifest.TOC) != 3 || manifest.TOC[0].Title != "Глава I" {
		t.Errorf("unexpected TOC: %+v", manifest.TOC)
	}
	if len(manifest.Chapters) != 3 || manifest.TotalChars <= 0 {
		t.Fatalf("unexpected manifest chapters: %+v total=%d", manifest.Chapters, manifest.TotalChars)
	}

	// 4. GetChapter + /book-asset/ serving via AssetHandler
	ch0, err := app.GetChapter(imported.ID, 0)
	if err != nil {
		t.Fatalf("GetChapter(0) failed: %v", err)
	}
	if !strings.Contains(ch0.HTML, "&shy;") || !strings.Contains(ch0.HTML, "/book-asset/") {
		t.Errorf("expected soft hyphens and /book-asset/ URL in chapter HTML: %s", ch0.HTML)
	}
	if strings.Contains(ch0.HTML, "data:image/") {
		t.Errorf("unexpected inline base64 image in chapter HTML")
	}

	assetHandler := server.NewAssetHandler(appPaths.FontsDir, appPaths.CoversDir, app.lookupBookAsset)
	assetReq := httptest.NewRequest(http.MethodGet, "/book-asset/1/asset_0001.png", nil)
	assetRec := httptest.NewRecorder()
	assetHandler.ServeHTTP(assetRec, assetReq)
	if assetRec.Code != http.StatusOK || assetRec.Header().Get("Content-Type") != "image/png" {
		t.Errorf("unexpected /book-asset/ response: code=%d ct=%q", assetRec.Code, assetRec.Header().Get("Content-Type"))
	}

	// 5. SaveProgress with hybrid anchor + GetReadingHistory + GetBooks
	anchor := `{"prefix":"Береги ","anchor":"честь смолоду","suffix":" и проверяй"}`
	if err := app.SaveProgress(imported.ID, 1, 12, 65.5, anchor); err != nil {
		t.Fatalf("SaveProgress failed: %v", err)
	}
	books, err := app.GetBooks()
	if err != nil || len(books) != 1 {
		t.Fatalf("GetBooks failed: %v (len=%d)", err, len(books))
	}
	if books[0].ChapterIdx != 1 || books[0].CharOffset != 12 || books[0].ProgressPercent != 65.5 || books[0].TextAnchor != anchor {
		t.Errorf("unexpected progress: %+v", books[0])
	}
	hist, err := app.GetReadingHistory(imported.ID)
	if err != nil || len(hist) != 1 || hist[0].TextAnchor != anchor {
		t.Errorf("unexpected reading history: %+v (err=%v)", hist, err)
	}

	// 6. Settings roundtrip + Presets + Bookmarks + Search + Footnotes
	custom := models.AppearanceSettings{
		BackgroundColor: "#101820",
		TextColor:       "#F2AA4C",
		FontFamily:      "Georgia, serif",
		FontSize:        20,
		LineHeight:      1.75,
		ColumnWidth:     760,
		ReadingMode:     "spread",
	}
	if err := app.SaveSettings(custom); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	gotSettings, err := app.GetSettings()
	if err != nil || gotSettings != custom {
		t.Errorf("got settings %+v, want %+v (err=%v)", gotSettings, custom, err)
	}

	presets, err := app.SavePreset(1, "Тёмный янтарь", custom)
	if err != nil || len(presets) != 1 || presets[0].Name != "Тёмный янтарь" {
		t.Fatalf("SavePreset failed: %+v (err=%v)", presets, err)
	}
	presets, err = app.DeletePreset(1)
	if err != nil || len(presets) != 0 {
		t.Fatalf("DeletePreset failed: %+v (err=%v)", presets, err)
	}

	bm, err := app.AddBookmark(imported.ID, 1, 12, 65.5, anchor, "Вожатый остановил кибитку", "Глава 2")
	if err != nil || bm.ID == 0 {
		t.Fatalf("AddBookmark failed: %+v (err=%v)", bm, err)
	}
	bms, err := app.GetBookmarks(imported.ID)
	if err != nil || len(bms) != 1 || bms[0].Note != "Глава 2" {
		t.Fatalf("GetBookmarks failed: %+v (err=%v)", bms, err)
	}
	if err := app.DeleteBookmark(bm.ID); err != nil {
		t.Fatalf("DeleteBookmark failed: %v", err)
	}

	matches, err := app.SearchBook(imported.ID, "кибитку")
	if err != nil || len(matches) != 1 || matches[0].ChapterIdx != 1 {
		t.Fatalf("SearchBook failed: %+v (err=%v)", matches, err)
	}

	fn, err := app.GetFootnote(imported.ID, "n1")
	if err != nil || !strings.Contains(fn.Text, "Пословица из эпиграфа") {
		t.Fatalf("GetFootnote failed: %+v (err=%v)", fn, err)
	}

	// 7. DeleteBook cleans cache, DB, book file, and cover file
	if err := app.DeleteBook(imported.ID); err != nil {
		t.Fatalf("DeleteBook failed: %v", err)
	}
	if app.cache.Len() != 0 {
		t.Errorf("expected cache evicted after DeleteBook")
	}
	if _, err := os.Stat(imported.FilePath); !os.IsNotExist(err) {
		t.Errorf("expected copied book file to be deleted")
	}
	if _, err := os.Stat(coverFile); !os.IsNotExist(err) {
		t.Errorf("expected cover file to be deleted")
	}

	// 8. Verify initStore backfills missing file_md5 for migrated records
	legacyBook := &models.Book{
		Title:    "Legacy",
		Author:   "Author",
		Format:   "fb2.zip",
		FilePath: srcZip,
		FileHash: "legacyhash",
		Filename: "kapitanskaya.fb2.zip",
	}
	if err := app.repo.InsertBook(legacyBook); err != nil {
		t.Fatalf("InsertBook(legacy) failed: %v", err)
	}
	app.backfillMissingMD5()
	gotLegacy, err := app.repo.GetBookByID(legacyBook.ID)
	if err != nil || gotLegacy.FileMD5 != imported.FileMD5 {
		t.Errorf("expected backfilled FileMD5 %q, got %q (err=%v)", imported.FileMD5, gotLegacy.FileMD5, err)
	}
}

func TestAppStage3GDriveIntegration(t *testing.T) {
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

	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"tok-1","refresh_token":"ref-1","expires_in":3600,"token_type":"Bearer"}`))
		case "/drive/v3/about":
			_, _ = w.Write([]byte(`{"user":{"displayName":"Test User","emailAddress":"test@example.com"}}`))
		case "/drive/v3/files":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"files": []any{
					map[string]any{
						"id":          "drv-book-1",
						"name":        "renamed_in_cloud.fb2.zip",
						"mimeType":    "application/zip",
						"size":        "1234",
						"md5Checksum": "abcdef1234567890abcdef1234567890",
						"parents":     []string{"books-folder"},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockSrv.Close()

	app := NewApp(appPaths)
	app.initStore(conn)

	// Configure test gdrive Manager with loopback browser simulator
	mgr, err := gdrive.NewManager(gdrive.Options{
		ConfigPath: appPaths.GDriveConfigPath,
		TokenPath:  appPaths.GDriveTokenPath,
		AuthURL:    mockSrv.URL + "/auth",
		TokenURL:   mockSrv.URL + "/token",
		APIBaseURL: mockSrv.URL + "/drive/v3",
		OpenBrowser: func(rawURL string) error {
			u, _ := url.Parse(rawURL)
			q := u.Query()
			go func() {
				_, _ = http.Get(q.Get("redirect_uri") + "?code=ok&state=" + url.QueryEscape(q.Get("state")))
			}()
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	app.gdrive = mgr

	// Import credentials JSON
	credsFile := filepath.Join(baseDir, "client_secret.json")
	if err := fsutil.WriteFileAtomic(credsFile, []byte(`{"installed":{"client_id":"cid-1","client_secret":"sec-1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.ImportCredentialsFile(credsFile); err != nil {
		t.Fatalf("ImportCredentialsFile failed: %v", err)
	}

	st, err := app.ConnectGoogleDrive()
	if err != nil || !st.Connected || st.AccountEmail != "test@example.com" {
		t.Fatalf("ConnectGoogleDrive failed: %+v err=%v", st, err)
	}

	st, err = app.SetGDriveFolders("books-folder", "Books", "Мой Диск / Books")
	if err != nil || st.BooksFolderID != "books-folder" {
		t.Fatalf("SetGDriveFolders failed: %+v err=%v", st, err)
	}

	// Insert a local book with matching MD5 and empty DriveFileID
	localBook := &models.Book{
		Title:    "Cloud Matched Book",
		Author:   "Author",
		Format:   "fb2.zip",
		FilePath: filepath.Join(appPaths.BooksDir, "local.fb2.zip"),
		FileHash: "sha-1",
		FileMD5:  "abcdef1234567890abcdef1234567890",
		Filename: "local.fb2.zip",
	}
	if err := app.repo.InsertBook(localBook); err != nil {
		t.Fatal(err)
	}

	matches, err := app.PreviewGDriveFolderMatches("")
	if err != nil || len(matches) != 1 || matches[0].MatchedBy != gdrive.MatchByMD5 || !matches[0].NeedsLink {
		t.Fatalf("PreviewGDriveFolderMatches unexpected: %+v err=%v", matches, err)
	}

	linked, err := app.LinkGDriveFolderMatches("")
	if err != nil || len(linked) != 1 || linked[0].MatchedBy != gdrive.MatchByDriveID || linked[0].NeedsLink {
		t.Fatalf("LinkGDriveFolderMatches unexpected: %+v err=%v", linked, err)
	}
}

func TestAppStage4SyncFlow(t *testing.T) {
	baseDir := t.TempDir()
	appPaths, err := paths.ResolveFromBase(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Open(appPaths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	app := NewApp(appPaths)
	app.initStore(conn)

	// Preferences roundtrip
	prefs, err := app.GetSyncPreferences()
	if err != nil || !prefs.AutoSyncOnStartup || prefs.AutoDownloadMode != "po_only" {
		t.Fatalf("unexpected default sync prefs: %+v err=%v", prefs, err)
	}
	prefs.AutoDownloadMode = "manual"
	savedPrefs, err := app.SaveSyncPreferences(prefs)
	if err != nil || savedPrefs.AutoDownloadMode != "manual" {
		t.Fatalf("SaveSyncPreferences failed: %+v err=%v", savedPrefs, err)
	}

	// Import a book, save progress, then restore from reading_history
	fb2Path := filepath.Join(baseDir, "sample_stage4.fb2")
	fb2 := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description><title-info><book-title>Этап 4 Тест</book-title><author><first-name>Иван</first-name><last-name>Тестов</last-name></author></title-info></description>
  <body><section><title><p>Глава 1</p></title><p>Первый абзац текста для проверки истории чтения.</p></section><section><title><p>Глава 2</p></title><p>Второй абзац текста для проверки отката.</p></section></body>
</FictionBook>`
	if err := os.WriteFile(fb2Path, []byte(fb2), 0o644); err != nil {
		t.Fatal(err)
	}
	book, err := app.ImportBook(fb2Path)
	if err != nil {
		t.Fatalf("ImportBook failed: %v", err)
	}
	if err := app.SaveProgress(book.ID, 0, 5, 10.0, ""); err != nil {
		t.Fatal(err)
	}
	if err := app.SaveProgress(book.ID, 1, 15, 75.0, ""); err != nil {
		t.Fatal(err)
	}
	hist, err := app.GetReadingHistory(book.ID)
	if err != nil || len(hist) < 2 {
		t.Fatalf("expected >=2 history entries, got %+v err=%v", hist, err)
	}
	restored, err := app.RestoreReadingHistory(book.ID, hist[len(hist)-1].ID)
	if err != nil {
		t.Fatalf("RestoreReadingHistory failed: %v", err)
	}
	if restored.ChapterIdx != 0 || restored.ProgressPercent != 10.0 {
		t.Fatalf("unexpected restored book position: %+v", restored)
	}

	// Empty queue/events/remote_books queries should succeed cleanly
	if evs, err := app.GetSyncEvents(20); err != nil || len(evs) != 0 {
		t.Fatalf("GetSyncEvents failed: %+v err=%v", evs, err)
	}
	if q, err := app.GetSyncQueue(); err != nil || len(q) != 0 {
		t.Fatalf("GetSyncQueue failed: %+v err=%v", q, err)
	}
	if rb, err := app.GetRemoteBooks(); err != nil || len(rb) != 0 {
		t.Fatalf("GetRemoteBooks failed: %+v err=%v", rb, err)
	}
}

func TestAppStage5_WindowStateAndConcurrentImport(t *testing.T) {
	baseDir := t.TempDir()
	appPaths, err := paths.ResolveFromBase(baseDir)
	if err != nil {
		t.Fatal(err)
	}

	// Pre-seed corrupt/off-screen window state in SQLite, then verify PrepareWindowState clamps it cleanly.
	conn, err := db.Open(appPaths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	repo := db.NewRepository(conn)
	if err := repo.SaveWindowState(models.WindowState{
		Width:       1350,
		Height:      860,
		X:           -32000,
		Y:           -32000,
		HasPosition: true,
		Maximised:   true,
	}); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()

	app := NewApp(appPaths)
	ws := app.PrepareWindowState()
	defer app.shutdown(t.Context())

	if ws.HasPosition {
		t.Errorf("expected invalid -32000 position cleared, got %+v", ws)
	}
	if !ws.Maximised || ws.Width < models.MinWindowWidth || ws.Height < models.MinWindowHeight {
		t.Errorf("unexpected prepared window state: %+v", ws)
	}

	// Concurrent ImportBook stress (8 jobs across 4 unique books, 2x duplicates each)
	srcDir := t.TempDir()
	var pathsToImport []string
	for i := 0; i < 4; i++ {
		p := filepath.Join(srcDir, fmt.Sprintf("same_name_%d.fb2", i%2))
		if i >= 2 {
			p = filepath.Join(srcDir, fmt.Sprintf("copy_%d_same_name_%d.fb2", i, i%2))
		}
		fb2 := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description><title-info><book-title>Параллельная книга %d</book-title><author><first-name>Иван</first-name><last-name>Тест</last-name></author></title-info></description>
  <body><section><title><p>Глава 1</p></title><p>Текст книги номер %d для параллельного импорта.</p></section></body>
</FictionBook>`, i, i)
		if err := os.WriteFile(p, []byte(fb2), 0o644); err != nil {
			t.Fatal(err)
		}
		pathsToImport = append(pathsToImport, p, p) // duplicate same path concurrently
	}

	var wg sync.WaitGroup
	errs := make(chan error, len(pathsToImport))
	for _, p := range pathsToImport {
		p := p
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := app.ImportBook(p); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent ImportBook failed: %v", err)
	}

	books, err := app.GetBooks()
	if err != nil {
		t.Fatal(err)
	}
	if len(books) != 4 {
		t.Fatalf("expected exactly 4 deduplicated books, got %d", len(books))
	}
}

type hangingOpenTransport struct {
	*transport.MemoryTransport
	mu        sync.Mutex
	blockOpen bool
	entered   chan struct{}
	release   chan struct{}
	once      sync.Once
}

func newHangingOpenTransport() *hangingOpenTransport {
	return &hangingOpenTransport{
		MemoryTransport: transport.NewMemoryTransport(),
		blockOpen:       true,
		entered:         make(chan struct{}),
		release:         make(chan struct{}),
	}
}

func (h *hangingOpenTransport) resetGate() {
	h.mu.Lock()
	h.blockOpen = true
	h.entered = make(chan struct{})
	h.release = make(chan struct{})
	h.once = sync.Once{}
	h.mu.Unlock()
}

func (h *hangingOpenTransport) Open(ctx context.Context, relPath string) (io.ReadCloser, transport.RemoteFile, error) {
	if strings.HasSuffix(strings.ToLower(relPath), ".po") {
		h.mu.Lock()
		block := h.blockOpen
		entered := h.entered
		release := h.release
		h.mu.Unlock()
		if block {
			h.once.Do(func() { close(entered) })
			// Deliberately wait on release (even after ctx cancellation) to verify
			// double-guard race protection when a stale network call returns late.
			select {
			case <-release:
			case <-time.After(2 * time.Second):
			}
		}
	}
	return h.MemoryTransport.Open(ctx, relPath)
}

func TestOpenBookNonBlockingAndRaceProtection(t *testing.T) {
	baseDir := t.TempDir()
	appPaths, err := paths.ResolveFromBase(baseDir)
	if err != nil {
		t.Fatalf("ResolveFromBase: %v", err)
	}
	conn, err := db.Open(appPaths.DBPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	app := NewApp(appPaths)
	app.initStore(conn)
	defer app.shutdown(t.Context())

	fb2 := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description><title-info><book-title>Синхронная книга</book-title><author><first-name>Анна</first-name><last-name>Тест</last-name></author></title-info></description>
  <body>
    <section><title><p>Глава 1</p></title><p>Первый абзац первой главы для проверки неблокирующего открытия.</p></section>
    <section><title><p>Глава 2</p></title><p>Вторая глава для проверки перехода.</p></section>
    <section><title><p>Глава 3</p></title><p>Третья глава с новой позицией с другого устройства.</p></section>
    <section><title><p>Глава 4</p></title><p>Четвёртая глава для проверки гонки.</p></section>
  </body>
</FictionBook>`
	bookSrc := filepath.Join(baseDir, "sync_book.fb2")
	if err := os.WriteFile(bookSrc, []byte(fb2), 0o644); err != nil {
		t.Fatal(err)
	}
	imported, err := app.ImportBook(bookSrc)
	if err != nil {
		t.Fatalf("ImportBook: %v", err)
	}
	if err := app.repo.SaveSyncPreferences(models.SyncPreferences{
		AutoSyncOnBookOpen: true,
	}); err != nil {
		t.Fatal(err)
	}

	ht := newHangingOpenTransport()
	poPath := "Books/.myreader_positions/" + imported.Filename + ".po"
	remoteTs := time.Now().Add(60 * time.Second).UnixMilli()
	poPayload := syncpkg.FormatPo(syncpkg.PoPosition{
		TimestampMs: remoteTs,
		Chapter:     2,
		CharOffset:  12,
		Percent:     60.0,
	})
	if _, err := transport.PutBytes(t.Context(), ht.MemoryTransport, poPath, poPayload, transport.PutOptions{}); err != nil {
		t.Fatal(err)
	}

	var evMu sync.Mutex
	var posEvents []models.BookPositionUpdatedEvent
	app.eventEmitter = func(name string, data ...interface{}) {
		if name == "book:position-updated" && len(data) > 0 {
			if ev, ok := data[0].(models.BookPositionUpdatedEvent); ok {
				evMu.Lock()
				posEvents = append(posEvents, ev)
				evMu.Unlock()
			}
		}
	}

	app.sync = syncpkg.NewEngine(syncpkg.Config{
		Repo:         app.repo,
		PoBackupsDir: app.paths.PoBackupsDir,
		BooksDir:     app.paths.BooksDir,
		LayersDir:    app.paths.LayersDir,
		Transport:    ht,
		BooksRoot:    "Books",
		Policy:       &syncpkg.SyncPolicy{SyncMetadata: true, SyncBookFiles: true},
		IsConnected:  func() bool { return true },
		LoadChapters: func(bookID int64) ([]models.ChapterSummary, int, error) {
			cb, lErr := app.cache.GetOrLoad(bookID)
			if lErr != nil {
				return nil, 0, lErr
			}
			total := 0
			if cb.Parsed != nil {
				total = cb.Parsed.TotalChars
			}
			return cb.Summaries, total, nil
		},
	})

	// 1. OpenBook must return immediately even while remote .po fetch hangs.
	startMiss := time.Now()
	manifest, err := app.OpenBook(imported.ID)
	missDur := time.Since(startMiss)
	if err != nil {
		t.Fatalf("OpenBook failed: %v", err)
	}
	if missDur > 500*time.Millisecond {
		t.Fatalf("OpenBook blocked on hanging transport: took %v", missDur)
	}
	if manifest.Book.ChapterIdx != 0 {
		t.Fatalf("expected immediate local chapter 0, got %d", manifest.Book.ChapterIdx)
	}

	select {
	case <-ht.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("background SyncBookOnOpen did not start")
	}

	// Unblock transport: user has NOT turned pages, so DB updates and event fires.
	close(ht.release)
	app.openSyncWG.Wait()

	updatedBook, err := app.repo.GetBookByID(imported.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updatedBook.ChapterIdx != 2 || updatedBook.CharOffset != 12 {
		t.Fatalf("expected DB updated from remote .po to ch=2 off=12, got ch=%d off=%d", updatedBook.ChapterIdx, updatedBook.CharOffset)
	}
	evMu.Lock()
	if len(posEvents) != 1 || posEvents[0].ChapterIdx != 2 || posEvents[0].BookID != imported.ID {
		evMu.Unlock()
		t.Fatalf("expected 1 book:position-updated event for ch=2, got %+v", posEvents)
	}
	posEvents = nil
	evMu.Unlock()

	// 2. Race protection: user turns a page (SaveProgress) while SyncBookOnOpen is hanging.
	// Even when the remote .po has a newer timestamp and later unblocks, it must NOT overwrite
	// the user's local progress or emit book:position-updated.
	ht.resetGate()
	newerPayload := syncpkg.FormatPo(syncpkg.PoPosition{
		TimestampMs: time.Now().Add(120 * time.Second).UnixMilli(),
		Chapter:     3,
		CharOffset:  20,
		Percent:     90.0,
	})
	if _, err := transport.PutBytes(t.Context(), ht.MemoryTransport, poPath, newerPayload, transport.PutOptions{}); err != nil {
		t.Fatal(err)
	}

	startHit := time.Now()
	if _, err := app.OpenBook(imported.ID); err != nil {
		t.Fatalf("second OpenBook failed: %v", err)
	}
	hitDur := time.Since(startHit)
	t.Logf("OpenBook timings: cache_miss=%v cache_hit=%v", missDur, hitDur)

	select {
	case <-ht.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("second background SyncBookOnOpen did not start")
	}

	// Simulate user flipping to chapter 1, offset 35 before remote .po arrives.
	if err := app.SaveProgress(imported.ID, 1, 35, 33.3, "user-anchor"); err != nil {
		t.Fatalf("SaveProgress failed: %v", err)
	}

	close(ht.release)
	app.openSyncWG.Wait()

	afterRace, err := app.repo.GetBookByID(imported.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterRace.ChapterIdx != 1 || afterRace.CharOffset != 35 || afterRace.TextAnchor != "user-anchor" {
		t.Fatalf("race protection failed: user progress overwritten by %+v", afterRace)
	}
	evMu.Lock()
	evCount := len(posEvents)
	evMu.Unlock()
	if evCount != 0 {
		t.Fatalf("expected no book:position-updated event after user turned page, got %d", evCount)
	}
}
