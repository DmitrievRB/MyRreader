package main

import (
	"archive/zip"
	"context"
	"encoding/base64"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"MyRreader/internal/db"
	"MyRreader/internal/directsync"
	"MyRreader/internal/models"
	"MyRreader/internal/paths"
	"MyRreader/internal/profiles"
	syncpkg "MyRreader/internal/sync"
	"MyRreader/internal/sync/transport"
)

func createTestFB2Zip(t *testing.T, dir, zipName, title, authorFirst, authorLast, bodyText string) string {
	t.Helper()
	coverB64 := base64.StdEncoding.EncodeToString(makeTestPNG(600, 900))
	fb2 := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0" xmlns:l="http://www.w3.org/1999/xlink">
  <description>
    <title-info>
      <genre>sf</genre>
      <author><first-name>` + authorFirst + `</first-name><last-name>` + authorLast + `</last-name></author>
      <book-title>` + title + `</book-title>
      <coverpage><image l:href="#cover.png"/></coverpage>
    </title-info>
  </description>
  <body>
    <section>
      <title><p>Глава 1</p></title>
      <p>` + bodyText + `</p>
    </section>
  </body>
  <binary id="cover.png" content-type="image/png">` + coverB64 + `</binary>
</FictionBook>`

	dst := filepath.Join(dir, zipName)
	f, err := os.Create(dst)
	if err != nil {
		t.Fatalf("create test zip: %v", err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("book.fb2")
	if err != nil {
		_ = zw.Close()
		_ = f.Close()
		t.Fatalf("create zip entry: %v", err)
	}
	if _, err := w.Write([]byte(fb2)); err != nil {
		_ = zw.Close()
		_ = f.Close()
		t.Fatalf("write zip entry: %v", err)
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		t.Fatalf("close zip writer: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close zip file: %v", err)
	}
	return dst
}

type blockingSyncTransport struct {
	*transport.MemoryTransport
	enteredOnce sync.Once
	entered     chan struct{}
}

func newBlockingSyncTransport() *blockingSyncTransport {
	return &blockingSyncTransport{
		MemoryTransport: transport.NewMemoryTransport(),
		entered:         make(chan struct{}),
	}
}

func (b *blockingSyncTransport) List(ctx context.Context, remoteDir string) ([]transport.RemoteFile, error) {
	b.enteredOnce.Do(func() { close(b.entered) })
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestAppProfilesCRUD(t *testing.T) {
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
	defer app.shutdown(context.Background())

	var events []string
	app.eventEmitter = func(name string, _ ...interface{}) {
		events = append(events, name)
	}

	// Initial state: only default profile.
	list, err := app.GetProfiles()
	if err != nil || len(list) != 1 || list[0].ID != profiles.DefaultProfileID {
		t.Fatalf("unexpected initial GetProfiles: %+v (err=%v)", list, err)
	}
	active, err := app.GetActiveProfile()
	if err != nil || active.ID != profiles.DefaultProfileID {
		t.Fatalf("unexpected GetActiveProfile: %+v (err=%v)", active, err)
	}

	// Cannot delete last remaining profile.
	if err := app.DeleteProfile(profiles.DefaultProfileID); !errors.Is(err, profiles.ErrCannotDeleteLast) {
		t.Fatalf("expected ErrCannotDeleteLast, got %v", err)
	}

	// Validation on CreateProfile.
	if _, err := app.CreateProfile("   ", ""); !errors.Is(err, profiles.ErrEmptyProfileName) {
		t.Fatalf("expected ErrEmptyProfileName, got %v", err)
	}
	if _, err := app.CreateProfile("Мама", "bad\ncolor"); err == nil {
		t.Fatalf("expected invalid color error")
	}

	mama, err := app.CreateProfile("Мама", "#8B4513")
	if err != nil {
		t.Fatalf("CreateProfile(mama): %v", err)
	}
	papa, err := app.CreateProfile("Папа", "#2E5A88")
	if err != nil {
		t.Fatalf("CreateProfile(papa): %v", err)
	}
	if mama.ID != "mama" || papa.ID != "papa" {
		t.Fatalf("unexpected created IDs: mama=%q papa=%q", mama.ID, papa.ID)
	}

	// Rename validation and active profile name propagation.
	if _, err := app.RenameProfile(mama.ID, "  "); !errors.Is(err, profiles.ErrEmptyProfileName) {
		t.Fatalf("expected ErrEmptyProfileName on rename, got %v", err)
	}
	if _, err := app.RenameProfile("../bad", "X"); !errors.Is(err, profiles.ErrInvalidProfileID) {
		t.Fatalf("expected ErrInvalidProfileID on rename, got %v", err)
	}
	if _, err := app.RenameProfile("missing", "X"); !errors.Is(err, profiles.ErrProfileNotFound) {
		t.Fatalf("expected ErrProfileNotFound on rename, got %v", err)
	}

	renamedDef, err := app.RenameProfile(profiles.DefaultProfileID, "Семейный")
	if err != nil {
		t.Fatalf("RenameProfile(default): %v", err)
	}
	if renamedDef.Name != "Семейный" || app.paths.ProfileName != "Семейный" {
		t.Fatalf("expected active profile name propagated, got %+v paths=%q", renamedDef, app.paths.ProfileName)
	}

	renamedMama, err := app.RenameProfile(mama.ID, "Мария")
	if err != nil {
		t.Fatalf("RenameProfile(mama): %v", err)
	}
	if renamedMama.Name != "Мария" {
		t.Fatalf("expected renamed name Мария, got %q", renamedMama.Name)
	}

	// Cannot delete active profile.
	if err := app.DeleteProfile(profiles.DefaultProfileID); !errors.Is(err, profiles.ErrCannotDeleteActive) {
		t.Fatalf("expected ErrCannotDeleteActive, got %v", err)
	}
	if err := app.DeleteProfile("../bad"); !errors.Is(err, profiles.ErrInvalidProfileID) {
		t.Fatalf("expected ErrInvalidProfileID on delete, got %v", err)
	}
	if err := app.DeleteProfile("missing"); !errors.Is(err, profiles.ErrProfileNotFound) {
		t.Fatalf("expected ErrProfileNotFound on delete, got %v", err)
	}

	// Seed a directsync paired client and profile hub for papa, then delete papa.
	if err := app.directSecrets.Set("direct_clients", map[string]directsync.PairedClient{
		"papa-phone": {
			DeviceID:   "papa-phone",
			ProfileID:  papa.ID,
			Name:       "Papa Phone",
			SecretHash: sha256Hex("papa-secret-123"),
			PairedAtMs: 1700000000000,
		},
		"mama-phone": {
			DeviceID:   "mama-phone",
			ProfileID:  mama.ID,
			Name:       "Mama Phone",
			SecretHash: sha256Hex("mama-secret-123"),
			PairedAtMs: 1700000000001,
		},
	}); err != nil {
		t.Fatalf("seed direct_clients: %v", err)
	}
	app.directPairing = directsync.NewPairingManager(app.directSecrets, nil)
	if _, err := app.resolveDirectProfileHub(papa.ID); err != nil {
		t.Fatalf("resolveDirectProfileHub(papa): %v", err)
	}

	if err := app.DeleteProfile(papa.ID); err != nil {
		t.Fatalf("DeleteProfile(papa): %v", err)
	}
	if _, err := os.Stat(profiles.ProfileDir(appPaths.DataDir, papa.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected papa dir removed, stat err=%v", err)
	}
	if got := len(app.directPairing.ListClientsForProfile(papa.ID)); got != 0 {
		t.Fatalf("expected papa paired clients revoked, got %d", got)
	}
	if got := len(app.directPairing.ListClientsForProfile(mama.ID)); got != 1 {
		t.Fatalf("expected mama paired client preserved, got %d", got)
	}

	list, err = app.GetProfiles()
	if err != nil || len(list) != 2 {
		t.Fatalf("expected 2 remaining profiles, got %+v (err=%v)", list, err)
	}
	if len(events) < 4 {
		t.Fatalf("expected profiles:updated events emitted, got %v", events)
	}

	// Verify running under --profile=mama also forbids deleting mama even if registry activeProfileId is default.
	mamaPaths, err := paths.ResolveFromBaseForProfile(baseDir, mama.ID)
	if err != nil {
		t.Fatalf("ResolveFromBaseForProfile(mama): %v", err)
	}
	appMama := NewApp(mamaPaths)
	activeMama, err := appMama.GetActiveProfile()
	if err != nil || activeMama.ID != mama.ID {
		t.Fatalf("expected GetActiveProfile=mama under --profile=mama, got %+v (err=%v)", activeMama, err)
	}
	if err := appMama.DeleteProfile(mama.ID); !errors.Is(err, profiles.ErrCannotDeleteActive) {
		t.Fatalf("expected ErrCannotDeleteActive when deleting running --profile, got %v", err)
	}
}

func TestAppSwitchProfile_PreparesClosesAndRelaunches(t *testing.T) {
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
	defer app.shutdown(context.Background())

	kids, err := app.CreateProfile("Дети", "#2F855A")
	if err != nil {
		t.Fatalf("CreateProfile(kids): %v", err)
	}

	// Validation and same-profile checks before starting services.
	if err := app.SwitchProfile("../evil"); !errors.Is(err, profiles.ErrInvalidProfileID) {
		t.Fatalf("expected ErrInvalidProfileID, got %v", err)
	}
	if err := app.SwitchProfile("missing"); !errors.Is(err, profiles.ErrProfileNotFound) {
		t.Fatalf("expected ErrProfileNotFound, got %v", err)
	}

	// Start background quotes loop, blocking SyncNow, and local directsync LAN server.
	app.startQuotesSyncLoop(context.Background())

	bt := newBlockingSyncTransport()
	app.sync = syncpkg.NewEngine(syncpkg.Config{
		Transport:    bt,
		BooksRoot:    "Books",
		Repo:         app.repo,
		PoBackupsDir: app.paths.PoBackupsDir,
		BooksDir:     app.paths.BooksDir,
		LayersDir:    app.paths.LayersDir,
		Policy:       &syncpkg.SyncPolicy{SyncMetadata: true, SyncBookFiles: true},
		IsConnected:  func() bool { return true },
		DeviceID:     "pc-switch-test",
	})
	syncDone := make(chan error, 1)
	go func() {
		_, sErr := app.SyncNow()
		syncDone <- sErr
	}()
	select {
	case <-bt.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("SyncNow did not enter transport.List")
	}

	// Start LAN server on ephemeral port (PreferredPort: 0 via directServer helper).
	identity, err := directsync.LoadOrCreateIdentity(appPaths.DirectSyncDir, app.directSecrets, []net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("LoadOrCreateIdentity: %v", err)
	}
	srv, err := directsync.NewServer(directsync.ServerConfig{
		DeviceID:      "pc-switch-test",
		DeviceName:    "TestPC",
		Identity:      identity,
		Pairing:       app.directPairing,
		Hub:           app.directHub,
		ResolveHub:    app.resolveDirectProfileHub,
		PreferredPort: 0,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(); err != nil {
		t.Fatalf("srv.Start: %v", err)
	}
	app.directMu.Lock()
	app.directServer = srv
	app.directMu.Unlock()
	if !app.isDirectServerRunning() {
		t.Fatal("expected LAN server to be running before SwitchProfile")
	}

	var order []string
	var gotExe string
	var gotArgs []string
	var winStateSaved bool
	var serverStoppedBeforeRelaunch bool
	var dbClosedBeforeRelaunch bool
	var registryActiveBeforeRelaunch string

	app.executablePathFunc = func() (string, error) {
		return filepath.Join(baseDir, "MyRreader.exe"), nil
	}
	app.saveWinStateFunc = func() {
		order = append(order, "save_winstate")
		if app.repo != nil {
			ws := models.WindowState{Width: 1280, Height: 840, X: 50, Y: 60, HasPosition: true, Maximised: false}
			if sErr := app.repo.SaveWindowState(ws); sErr == nil {
				winStateSaved = true
			}
		}
	}
	app.relaunchFunc = func(exePath string, args []string) error {
		order = append(order, "relaunch")
		gotExe = exePath
		gotArgs = append([]string(nil), args...)
		serverStoppedBeforeRelaunch = !app.isDirectServerRunning()
		dbClosedBeforeRelaunch = (app.conn == nil && app.repo == nil)
		if reg, lErr := profiles.Load(appPaths.DataDir); lErr == nil {
			registryActiveBeforeRelaunch = reg.ActiveProfileID
		}
		return nil
	}
	app.quitFunc = func() {
		order = append(order, "quit")
	}

	// Same profile switch is a safe no-op without relaunching.
	if err := app.SwitchProfile(profiles.DefaultProfileID); err != nil {
		t.Fatalf("SwitchProfile(same): %v", err)
	}
	if len(order) != 0 {
		t.Fatalf("expected no relaunch for same profile, got %v", order)
	}

	// Switch to kids profile.
	if err := app.SwitchProfile(kids.ID); err != nil {
		t.Fatalf("SwitchProfile(kids): %v", err)
	}

	if len(order) != 3 || order[0] != "save_winstate" || order[1] != "relaunch" || order[2] != "quit" {
		t.Fatalf("unexpected SwitchProfile lifecycle order: %v", order)
	}
	if !winStateSaved {
		t.Fatalf("expected window state saved to SQLite before closing DB")
	}
	if !serverStoppedBeforeRelaunch {
		t.Fatalf("expected direct LAN server stopped before relaunch")
	}
	if !dbClosedBeforeRelaunch {
		t.Fatalf("expected SQLite conn/repo closed before relaunch")
	}
	if registryActiveBeforeRelaunch != kids.ID {
		t.Fatalf("expected profiles.json activeProfileId=%q before relaunch, got %q", kids.ID, registryActiveBeforeRelaunch)
	}
	if gotExe != filepath.Join(baseDir, "MyRreader.exe") {
		t.Fatalf("unexpected relaunch exe: %q", gotExe)
	}
	if len(gotArgs) != 1 || gotArgs[0] != "--profile="+kids.ID {
		t.Fatalf("expected relaunch args [--profile=%s], got %v", kids.ID, gotArgs)
	}

	select {
	case <-syncDone:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight SyncNow did not terminate during SwitchProfile")
	}

	// Verify old profile DB persisted window state cleanly and WAL is flushed.
	reopenedDef, err := db.Open(appPaths.DBPath)
	if err != nil {
		t.Fatalf("reopen default DB: %v", err)
	}
	defer reopenedDef.Close()
	savedWS, err := db.NewRepository(reopenedDef).GetWindowState()
	if err != nil || savedWS.Width != 1280 || savedWS.Height != 840 {
		t.Fatalf("expected persisted window state 1280x840, got %+v (err=%v)", savedWS, err)
	}

	// Simulate fresh process startup using parsed --profile flag.
	parsedFlag := profiles.ParseProfileFlag(gotArgs)
	nextPaths, err := paths.ResolveFromBaseForProfile(baseDir, parsedFlag)
	if err != nil {
		t.Fatalf("ResolveFromBaseForProfile(next): %v", err)
	}
	if nextPaths.ProfileID != kids.ID {
		t.Fatalf("expected next process ProfileID=%q, got %q", kids.ID, nextPaths.ProfileID)
	}
	nextConn, err := db.Open(nextPaths.DBPath)
	if err != nil {
		t.Fatalf("db.Open(kids): %v", err)
	}
	defer nextConn.Close()
	nextApp := NewApp(nextPaths)
	nextApp.initStore(nextConn)
	defer nextApp.shutdown(context.Background())

	nextActive, err := nextApp.GetActiveProfile()
	if err != nil || nextActive.ID != kids.ID {
		t.Fatalf("expected nextApp active profile %q, got %+v (err=%v)", kids.ID, nextActive, err)
	}
}

func TestAppShareBookToProfile(t *testing.T) {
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
	defer app.shutdown(context.Background())

	mama, err := app.CreateProfile("Мама", "#8B4513")
	if err != nil {
		t.Fatalf("CreateProfile(mama): %v", err)
	}
	papa, err := app.CreateProfile("Папа", "#2E5A88")
	if err != nil {
		t.Fatalf("CreateProfile(papa): %v", err)
	}

	srcZip := createTestFB2Zip(t, baseDir, "solaris.fb2.zip", "Солярис", "Станислав", "Лем", "Океан мыслит.")
	imported, err := app.ImportBook(srcZip)
	if err != nil {
		t.Fatalf("ImportBook: %v", err)
	}
	if err := app.SaveProgress(imported.ID, 1, 42, 37.5, `{"anchor":"мыслит"}`); err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}
	if err := app.repo.UpdateBookDriveFileID(imported.ID, "drive-file-123"); err != nil {
		t.Fatalf("UpdateBookDriveFileID: %v", err)
	}

	// Validation errors.
	if _, err := app.ShareBookToProfile(imported.ID, profiles.DefaultProfileID); err == nil {
		t.Fatalf("expected error sharing to active profile")
	}
	if _, err := app.ShareBookToProfile(imported.ID, "../bad"); !errors.Is(err, profiles.ErrInvalidProfileID) {
		t.Fatalf("expected ErrInvalidProfileID, got %v", err)
	}
	if _, err := app.ShareBookToProfile(imported.ID, "missing"); !errors.Is(err, profiles.ErrProfileNotFound) {
		t.Fatalf("expected ErrProfileNotFound, got %v", err)
	}
	if _, err := app.ShareBookToProfile(99999, mama.ID); err == nil {
		t.Fatalf("expected error for missing source book")
	}

	// First share into mama: copies book + cover and inserts clean unread record.
	res1, err := app.ShareBookToProfile(imported.ID, mama.ID)
	if err != nil {
		t.Fatalf("ShareBookToProfile(mama) #1: %v", err)
	}
	if res1.AlreadyExists || res1.TargetProfileID != mama.ID {
		t.Fatalf("unexpected share result #1: %+v", res1)
	}
	if res1.Book.Title != "Солярис" || res1.Book.FileHash != imported.FileHash || res1.Book.FileMD5 != imported.FileMD5 {
		t.Fatalf("shared book metadata mismatch: %+v", res1.Book)
	}
	if res1.Book.ChapterIdx != 0 || res1.Book.CharOffset != 0 || res1.Book.ProgressPercent != 0 || res1.Book.TextAnchor != "" || res1.Book.DriveFileID != "" {
		t.Fatalf("expected personal reading/cloud state reset in target profile, got %+v", res1.Book)
	}
	mamaProfileDir := profiles.ProfileDir(appPaths.DataDir, mama.ID)
	if !strings.HasPrefix(res1.Book.FilePath, filepath.Join(mamaProfileDir, "books")) {
		t.Fatalf("expected target FilePath inside mama/books, got %q", res1.Book.FilePath)
	}
	srcBytes, err := os.ReadFile(imported.FilePath)
	if err != nil {
		t.Fatalf("read src book: %v", err)
	}
	dstBytes, err := os.ReadFile(res1.Book.FilePath)
	if err != nil {
		t.Fatalf("read shared book: %v", err)
	}
	if string(srcBytes) != string(dstBytes) {
		t.Fatalf("copied book bytes differ from source")
	}
	if !strings.HasPrefix(res1.Book.CoverURL, "/covers/") {
		t.Fatalf("expected CoverURL /covers/..., got %q", res1.Book.CoverURL)
	}
	dstCoverPath := filepath.Join(mamaProfileDir, "covers", filepath.Base(strings.TrimPrefix(res1.Book.CoverURL, "/covers/")))
	if _, err := os.Stat(dstCoverPath); err != nil {
		t.Fatalf("expected copied cover at %s: %v", dstCoverPath, err)
	}

	// Second share into mama: deduplicates by file_hash without creating extra files or DB rows.
	res2, err := app.ShareBookToProfile(imported.ID, mama.ID)
	if err != nil {
		t.Fatalf("ShareBookToProfile(mama) #2: %v", err)
	}
	if !res2.AlreadyExists || res2.Book.ID != res1.Book.ID {
		t.Fatalf("expected deduplicated share result, got %+v (want ID %d)", res2, res1.Book.ID)
	}
	mamaBooksEntries, err := os.ReadDir(filepath.Join(mamaProfileDir, "books"))
	if err != nil {
		t.Fatalf("readdir mama/books: %v", err)
	}
	fb2Count := 0
	for _, e := range mamaBooksEntries {
		if strings.HasSuffix(e.Name(), ".fb2.zip") {
			fb2Count++
		}
	}
	if fb2Count != 1 {
		t.Fatalf("expected 1 book file in mama/books after duplicate share, got %d", fb2Count)
	}

	// Deduplication by file_md5 even if file_hash in target DB differs/is legacy.
	papaDBPath := filepath.Join(profiles.ProfileDir(appPaths.DataDir, papa.ID), "library.db")
	papaConn, err := db.Open(papaDBPath)
	if err != nil {
		t.Fatalf("db.Open(papa): %v", err)
	}
	papaRepo := db.NewRepository(papaConn)
	legacyBook := &models.Book{
		Title:    "Солярис (legacy)",
		Author:   "Станислав Лем",
		Format:   "fb2.zip",
		FilePath: filepath.Join(profiles.ProfileDir(appPaths.DataDir, papa.ID), "books", "existing.fb2.zip"),
		FileHash: "different-or-empty-hash",
		FileMD5:  imported.FileMD5,
		Filename: "existing.fb2.zip",
	}
	if err := papaRepo.InsertBook(legacyBook); err != nil {
		_ = papaConn.Close()
		t.Fatalf("insert legacy book into papa: %v", err)
	}
	_ = papaConn.Close()

	resPapa, err := app.ShareBookToProfile(imported.ID, papa.ID)
	if err != nil {
		t.Fatalf("ShareBookToProfile(papa md5 dup): %v", err)
	}
	if !resPapa.AlreadyExists || resPapa.Book.ID != legacyBook.ID {
		t.Fatalf("expected MD5 deduplication in papa, got %+v (want ID %d)", resPapa, legacyBook.ID)
	}

	// Active profile DB remains intact and unmodified.
	activeBooks, err := app.GetBooks()
	if err != nil || len(activeBooks) != 1 {
		t.Fatalf("active DB corrupted: %+v (err=%v)", activeBooks, err)
	}
	if activeBooks[0].ID != imported.ID || activeBooks[0].ChapterIdx != 1 || activeBooks[0].DriveFileID != "drive-file-123" {
		t.Fatalf("active book modified unexpectedly: %+v", activeBooks[0])
	}
}
