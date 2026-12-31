package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"MyRreader/internal/authortoday"
	"MyRreader/internal/bookcache"
	"MyRreader/internal/db"
	"MyRreader/internal/directsync"
	"MyRreader/internal/gdrive"
	"MyRreader/internal/lookup"
	"MyRreader/internal/models"
	"MyRreader/internal/opds"
	"MyRreader/internal/parser"
	"MyRreader/internal/paths"
	syncpkg "MyRreader/internal/sync"
	"MyRreader/internal/sync/secrets"
	"MyRreader/internal/sync/transport"
	"MyRreader/internal/winstate"
	"MyRreader/internal/yandex"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// App struct exposes backend methods to the Wails frontend.
type App struct {
	ctx    context.Context
	paths  *paths.AppPaths
	conn   *sql.DB
	repo   *db.Repository
	cache        *bookcache.BookCache
	gdrive        *gdrive.Manager
	gdrivePublic  *gdrive.Manager
	secretsStore      *secrets.Store
	directSecrets     *secrets.Store
	yandexAuth        *yandex.AuthManager
	yandexWebDAV      *yandex.WebDAVCredentialStore
	directHub         *directsync.HubCoordinator
	directProfileHubs map[string]*directsync.ProfileHubTarget
	directPairing     *directsync.PairingManager
	directServer      *directsync.Server
	directMu          sync.Mutex
	sync          *syncpkg.Engine
	opds   *opds.Client
	at     *authortoday.Client
	lookup *lookup.Client

	importMu  sync.Mutex
	catalogMu sync.Mutex
	reflectMu sync.Mutex
	langMu    sync.Mutex
	shareMu   sync.Mutex
	switchMu  sync.Mutex

	winMu         sync.Mutex
	initialWin    *models.WindowState
	lastNormalWin models.WindowState

	syncMu           sync.Mutex
	syncCancel       context.CancelFunc
	syncWG           sync.WaitGroup
	bgMu             sync.Mutex
	bgCancel         context.CancelFunc
	bgWG             sync.WaitGroup
	openSyncMu       sync.Mutex
	openSyncSeq      uint64
	openSyncBookID   int64
	openSyncCancel   context.CancelFunc
	openSyncWG       sync.WaitGroup
	progressEpoch    map[int64]uint64
	eventEmitter     func(name string, data ...interface{})
	yandexAuthMu     sync.Mutex
	yandexAuthCancel context.CancelFunc

	// Lifecycle hooks for SwitchProfile (nil uses production Wails/OS defaults).
	saveWinStateFunc   func()
	relaunchFunc       func(exePath string, args []string) error
	quitFunc           func()
	executablePathFunc func() (string, error)
}

// NewApp creates a new App instance with resolved data paths and RAM book cache.
func NewApp(p *paths.AppPaths) *App {
	a := &App{
		paths:         p,
		lastNormalWin: models.DefaultWindowState(),
		opds:          opds.NewClient(),
		at:            authortoday.NewClient(),
		lookup:        lookup.NewClient(),
	}
	a.cache = bookcache.New(bookcache.DefaultCapacity, a.loadParsedBook)
	a.initGDrive()
	return a
}

func (a *App) initGDrive() {
	if a.paths == nil || a.gdrive != nil {
		return
	}
	mgr, err := gdrive.NewManager(gdrive.Options{
		ConfigPath: a.paths.GDriveConfigPath,
		TokenPath:  a.paths.GDriveTokenPath,
		OpenBrowser: func(rawURL string) error {
			if a.ctx != nil {
				wailsruntime.BrowserOpenURL(a.ctx, rawURL)
				return nil
			}
			return fmt.Errorf("Wails runtime context is not initialized")
		},
	})
	if err == nil {
		a.gdrive = mgr
	}
}

func (a *App) initGDrivePublic() {
	if a.paths == nil || a.gdrivePublic != nil {
		return
	}
	if a.secretsStore == nil {
		a.secretsStore = secrets.NewStore(a.paths.SyncSecretsPath)
	}
	clientID, clientSecret := gdrive.ResolvePublicCredentials("", "")
	mgr, err := gdrive.NewManager(gdrive.Options{
		ConfigPath:               a.paths.GDrivePublicConfigPath,
		SecretsStore:             a.secretsStore,
		SecretKey:                gdrive.PublicTransportID,
		Scope:                    gdrive.DriveFileScope,
		DefaultClientID:          clientID,
		DefaultSecret:            clientSecret,
		SkipEnvFallback:          true,
		DoNotPersistClientSecret: true,
		OpenBrowser: func(rawURL string) error {
			if a.ctx != nil {
				wailsruntime.BrowserOpenURL(a.ctx, rawURL)
				return nil
			}
			return fmt.Errorf("Wails runtime context is not initialized")
		},
	})
	if err == nil {
		a.gdrivePublic = mgr
	}
}

func (a *App) initYandex() {
	if a.paths == nil {
		return
	}
	if a.secretsStore == nil {
		a.secretsStore = secrets.NewStore(a.paths.SyncSecretsPath)
	}
	if a.yandexAuth == nil {
		a.yandexAuth = yandex.NewAuthManager(yandex.AuthOptions{
			Secrets: a.secretsStore,
		})
	}
	if a.yandexWebDAV == nil {
		a.yandexWebDAV = yandex.NewWebDAVCredentialStore(a.secretsStore)
	}
}

func (a *App) initSync() {
	if a.repo == nil || a.paths == nil {
		return
	}
	a.initGDrive()
	a.initYandex()
	a.initGDrivePublic()

	profile, err := syncpkg.LoadOrMigrateProfile(syncpkg.ProfileMigrateOptions{
		ProfilePath:      a.paths.SyncProfilePath,
		SecretsStore:     a.secretsStore,
		GDriveConfigPath: a.paths.GDriveConfigPath,
		GDriveTokenPath:  a.paths.GDriveTokenPath,
		Repo:             a.repo,
	})
	if err != nil {
		def := syncpkg.DefaultSyncProfile()
		profile = &def
	}
	a.initDirectSync(profile)

	activeTransport, booksRoot, isConnected := a.buildActiveTransport(profile)
	policy := &syncpkg.SyncPolicy{
		SyncMetadata:  profile.SyncMetadata,
		SyncBookFiles: profile.SyncBookFiles,
	}

	a.sync = syncpkg.NewEngine(syncpkg.Config{
		Transport:        activeTransport,
		BooksRoot:        booksRoot,
		Repo:             a.repo,
		PoBackupsDir:     a.paths.PoBackupsDir,
		BooksDir:         a.paths.BooksDir,
		LayersDir:        a.paths.LayersDir,
		Policy:           policy,
		IsConnected:      isConnected,
		DeviceID:         profile.DeviceID,
		ImportBook:       a.ImportBook,
		OnCatalogUpdated: a.SyncLibraryCatalog,
		LoadChapters: func(bookID int64) ([]models.ChapterSummary, int, error) {
			cb, err := a.cache.GetOrLoad(bookID)
			if err != nil {
				return nil, 0, err
			}
			total := 0
			if cb.Parsed != nil {
				total = cb.Parsed.TotalChars
			}
			return cb.Summaries, total, nil
		},
		EmitProgress: func(ev models.SyncProgressEvent) {
			if a.ctx != nil {
				wailsruntime.EventsEmit(a.ctx, "sync:progress", ev)
			}
		},
		EmitUpdated: func() {
			if a.ctx != nil {
				wailsruntime.EventsEmit(a.ctx, "sync:updated")
			}
		},
		EmitQuotesUpdated: func() {
			if a.ctx != nil {
				wailsruntime.EventsEmit(a.ctx, "quotes:updated")
			}
		},
	})
}

func (a *App) buildActiveTransport(profile *syncpkg.SyncProfile) (transport.Transport, string, func() bool) {
	if profile == nil {
		return nil, "", func() bool { return false }
	}
	switch profile.ActiveTransport {
	case syncpkg.TransportFolder:
		if strings.TrimSpace(profile.RootPath) == "" {
			return nil, "Books", func() bool { return false }
		}
		ft, err := transport.NewLocalFolderTransport(profile.RootPath)
		if err != nil {
			return nil, "Books", func() bool { return false }
		}
		return ft, "Books", func() bool { return true }

	case syncpkg.TransportYandex:
		a.initYandex()
		if a.yandexAuth == nil {
			return nil, "Books", func() bool { return false }
		}
		yc := yandex.NewClient(yandex.ClientOptions{
			Tokens: a.yandexAuth,
		})
		return transport.WithRetry(yandex.NewTransport(yc), transport.DefaultRetryPolicy()), "Books", func() bool {
			return a.yandexAuth != nil && a.yandexAuth.Status().Connected
		}

	case syncpkg.TransportYandexWebDAV:
		a.initYandex()
		if a.yandexWebDAV == nil {
			return nil, "Books", func() bool { return false }
		}
		wt := yandex.NewWebDAVTransport(yandex.WebDAVOptions{
			Credentials: a.yandexWebDAV,
		})
		return transport.WithRetry(wt, transport.DefaultRetryPolicy()), "Books", func() bool {
			return a.yandexWebDAV != nil && a.yandexWebDAV.Status().Connected
		}

	case syncpkg.TransportGDrive:
		a.initGDrivePublic()
		if a.gdrivePublic == nil || a.repo == nil {
			return nil, "", func() bool { return false }
		}
		rs := syncpkg.NewRemoteStateStore(a.repo)
		gt := gdrive.NewGoogleDriveTransport(a.gdrivePublic, "").
			WithID(gdrive.PublicTransportID).
			WithProviderIDStore(rs)
		return transport.WithRetry(gt, transport.DefaultRetryPolicy()), "", func() bool {
			if a.gdrivePublic == nil {
				return false
			}
			st := a.gdrivePublic.Status()
			return st.Connected && st.BooksFolderID != ""
		}

	case syncpkg.TransportGDriveLegacy:
		if a.gdrive == nil || a.repo == nil {
			return nil, "", func() bool { return false }
		}
		rs := syncpkg.NewRemoteStateStore(a.repo)
		gt := gdrive.NewGoogleDriveTransport(a.gdrive, "").WithProviderIDStore(rs)
		return transport.WithRetry(gt, transport.DefaultRetryPolicy()), "", func() bool {
			if a.gdrive == nil {
				return false
			}
			st := a.gdrive.Status()
			return st.Connected && st.BooksFolderID != ""
		}

	case syncpkg.TransportDirect:
		if a.paths == nil || a.paths.SyncHubDir == "" {
			return nil, "Books", func() bool { return false }
		}
		ft, err := transport.NewLocalFolderTransport(a.paths.SyncHubDir)
		if err != nil {
			return nil, "Books", func() bool { return false }
		}
		var tr transport.Transport = ft
		if a.directHub != nil {
			tr = a.directHub.WrapTransport(ft)
		}
		return tr, "Books", func() bool {
			if a.directPairing != nil && len(a.directPairing.ListClientsForProfile(a.activeProfileID())) > 0 {
				return true
			}
			p, pErr := a.loadOrMigrateSyncProfile()
			return pErr == nil && p != nil && len(p.PairedDevices) > 0
		}

	default:
		return nil, "", func() bool { return false }
	}
}

func (a *App) emitEvent(name string, data ...interface{}) {
	if a.eventEmitter != nil {
		a.eventEmitter(name, data...)
		return
	}
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, name, data...)
	}
}

func (a *App) opCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) initStore(conn *sql.DB) {
	a.conn = conn
	a.repo = db.NewRepository(conn)
	if a.cache == nil {
		a.cache = bookcache.New(bookcache.DefaultCapacity, a.loadParsedBook)
	} else {
		a.cache.SetLoader(a.loadParsedBook)
	}
	a.relocateMovedBookFiles()
	a.backfillMissingMD5()
	_, _ = a.SyncLibraryCatalog()
	a.initSync()
}

func (a *App) ensureStore() error {
	if a.conn != nil && a.repo != nil {
		return nil
	}
	if a.paths == nil {
		p, err := paths.Resolve()
		if err != nil {
			return fmt.Errorf("resolve paths: %w", err)
		}
		a.paths = p
	}
	conn, err := db.Open(a.paths.DBPath)
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	a.initStore(conn)
	return nil
}

// PrepareWindowState loads persisted window geometry/state and clamps it against active monitors
// before Wails creates the native desktop window.
func (a *App) PrepareWindowState() models.WindowState {
	ws := models.DefaultWindowState()
	if err := a.ensureStore(); err == nil && a.repo != nil {
		if saved, rErr := a.repo.GetWindowState(); rErr == nil {
			ws = saved
		}
	}
	sanitized := winstate.Sanitize(
		ws,
		winstate.GetMonitorAreas(),
		models.MinWindowWidth,
		models.MinWindowHeight,
		models.DefaultWindowWidth,
		models.DefaultWindowHeight,
	)

	a.winMu.Lock()
	copyVal := sanitized
	a.initialWin = &copyVal
	a.lastNormalWin = sanitized
	a.lastNormalWin.Maximised = false
	a.winMu.Unlock()
	return sanitized
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	if err := a.ensureStore(); err != nil {
		wailsruntime.LogError(ctx, err.Error())
		return
	}
	a.initGDrive()
	a.initSync()
	a.restoreWindowGeometry(ctx)

	wailsruntime.OnFileDrop(ctx, func(x, y int, dropped []string) {
		a.handleFileDrop(dropped)
	})
	a.startQuotesSyncLoop(ctx)
}

func (a *App) restoreWindowGeometry(ctx context.Context) {
	a.winMu.Lock()
	var ws models.WindowState
	hasInit := a.initialWin != nil
	if hasInit {
		ws = *a.initialWin
	}
	a.winMu.Unlock()
	if !hasInit || !ws.HasPosition {
		return
	}

	monitors := winstate.GetMonitorAreas()
	curX, curY := wailsruntime.WindowGetPosition(ctx)
	argX, argY := winstate.WailsSetPositionOffset(ws.X, ws.Y, curX, curY, monitors)
	wailsruntime.WindowSetPosition(ctx, argX, argY)

	if !ws.Maximised && !wailsruntime.WindowIsMaximised(ctx) && !wailsruntime.WindowIsFullscreen(ctx) {
		wailsruntime.WindowSetSize(ctx, ws.Width, ws.Height)
	}
}

// RecordWindowBounds captures the current window geometry/state (ignoring minimised bounds)
// and persists it to SQLite.
func (a *App) RecordWindowBounds() {
	if a.ctx == nil {
		return
	}
	a.captureAndSaveWindowState(a.ctx)
}

func (a *App) captureAndSaveWindowState(ctx context.Context) {
	if ctx == nil || a.repo == nil {
		return
	}
	if wailsruntime.WindowIsMinimised(ctx) {
		return
	}

	isMax := wailsruntime.WindowIsMaximised(ctx)
	isFull := wailsruntime.WindowIsFullscreen(ctx)
	monitors := winstate.GetMonitorAreas()

	a.winMu.Lock()
	ws := a.lastNormalWin
	if !isMax && !isFull {
		w, h := wailsruntime.WindowGetSize(ctx)
		x, y := wailsruntime.WindowGetPosition(ctx)
		if w >= 320 && h >= 240 {
			ws.Width = w
			ws.Height = h
			ws.X = x
			ws.Y = y
			ws.HasPosition = true
			ws = winstate.Sanitize(
				ws,
				monitors,
				models.MinWindowWidth,
				models.MinWindowHeight,
				models.DefaultWindowWidth,
				models.DefaultWindowHeight,
			)
			a.lastNormalWin = ws
		}
	}
	ws.Maximised = isMax
	a.winMu.Unlock()

	_ = a.repo.SaveWindowState(ws)
}

func (a *App) beforeClose(ctx context.Context) bool {
	a.captureAndSaveWindowState(ctx)
	a.CancelSyncNow()
	return false
}

func (a *App) shutdown(ctx context.Context) {
	a.shutdownResources()
}

// shutdownResources cleanly stops background loops, syncs, LAN server, caches, and SQLite WAL.
// Safe to invoke multiple times (e.g. from SwitchProfile followed by Wails OnShutdown).
func (a *App) shutdownResources() {
	a.bgMu.Lock()
	bgCancel := a.bgCancel
	a.bgCancel = nil
	a.bgMu.Unlock()
	if bgCancel != nil {
		bgCancel()
	}

	a.cancelOpenBookSync()
	a.CancelSyncNow()
	a.CancelYandexAuth()
	if a.gdrive != nil {
		a.gdrive.CancelAuth()
	}
	if a.gdrivePublic != nil {
		a.gdrivePublic.CancelAuth()
	}

	a.openSyncWG.Wait()
	a.syncWG.Wait()
	a.bgWG.Wait()

	a.stopDirectServer()
	a.directMu.Lock()
	dh := a.directHub
	a.directHub = nil
	a.directMu.Unlock()
	if dh != nil {
		dh.Close()
	}
	a.closeDirectProfileHubs()

	if a.cache != nil {
		a.cache.Clear()
	}
	if a.conn != nil {
		_, _ = a.conn.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
		_ = a.conn.Close()
		a.conn = nil
		a.repo = nil
	}
}

func (a *App) loadParsedBook(bookID int64) (*parser.ParsedBook, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	book, err := a.repo.GetBookByID(bookID)
	if err != nil {
		return nil, err
	}
	filePath := book.FilePath
	if fixed, ok := a.resolveMovedBookPath(filePath); ok {
		filePath = fixed
		_ = a.repo.UpdateBookFilePath(bookID, fixed)
	}
	return parser.ParseBookWithOptions(filePath, parser.ParseOptions{BookID: bookID})
}

// resolveMovedBookPath returns a corrected path inside the active profile's BooksDir when the
// stored absolute path no longer exists (legacy data/books moved into data/profiles/<id>/books,
// or the app folder was relocated). ok=false means no correction is needed or possible.
func (a *App) resolveMovedBookPath(stored string) (string, bool) {
	if stored == "" || a.paths == nil || a.paths.BooksDir == "" {
		return "", false
	}
	if _, err := os.Stat(stored); err == nil {
		return "", false
	}
	candidate := filepath.Join(a.paths.BooksDir, filepath.Base(stored))
	if filepath.Clean(candidate) == filepath.Clean(stored) {
		return "", false
	}
	if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
		return candidate, true
	}
	return "", false
}

// relocateMovedBookFiles repairs stale absolute file_path values in the DB at startup.
func (a *App) relocateMovedBookFiles() {
	if a.repo == nil {
		return
	}
	books, err := a.repo.ListBooks()
	if err != nil {
		return
	}
	for _, b := range books {
		if fixed, ok := a.resolveMovedBookPath(b.FilePath); ok {
			_ = a.repo.UpdateBookFilePath(b.ID, fixed)
		}
	}
}

// lookupBookAsset resolves an internal illustration from the RAM book cache for AssetServer.
func (a *App) lookupBookAsset(bookID int64, assetID string) (string, []byte, bool) {
	if a.cache == nil {
		return "", nil, false
	}
	asset, ok := a.cache.GetAsset(bookID, assetID)
	if !ok {
		return "", nil, false
	}
	return asset.ContentType, asset.Data, true
}

func (a *App) backfillMissingMD5() {
	if a.repo == nil {
		return
	}
	books, err := a.repo.ListBooks()
	if err != nil {
		return
	}
	for _, b := range books {
		if b.FileMD5 != "" || b.FilePath == "" {
			continue
		}
		if md5sum, err := parser.FileMD5(b.FilePath); err == nil && md5sum != "" {
			_ = a.repo.UpdateBookMD5(b.ID, md5sum)
		}
	}
}

func (a *App) handleFileDrop(dropped []string) {
	if len(dropped) == 0 {
		return
	}
	imported := 0
	var errs []string
	for _, p := range dropped {
		if _, err := a.ImportBook(p); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", filepath.Base(p), err))
		} else {
			imported++
		}
	}
	if imported > 0 {
		wailsruntime.EventsEmit(a.ctx, "library:updated", imported)
	}
	if len(errs) > 0 {
		wailsruntime.EventsEmit(a.ctx, "library:import-error", strings.Join(errs, "\n"))
	}
}

func uniqueDestPath(dir, filename string) string {
	candidate := filepath.Join(dir, filename)
	if _, err := os.Stat(candidate); os.IsNotExist(err) {
		return candidate
	}
	ext := filepath.Ext(filename)
	base := strings.TrimSuffix(filename, ext)
	if strings.HasSuffix(strings.ToLower(filename), ".fb2.zip") {
		ext = ".fb2.zip"
		base = strings.TrimSuffix(filename, filename[len(filename)-len(ext):])
	}
	ts := time.Now().UnixMilli()
	for i := 0; i < 1000; i++ {
		var name string
		if i == 0 {
			name = fmt.Sprintf("%s_%d%s", base, ts, ext)
		} else {
			name = fmt.Sprintf("%s_%d_%d%s", base, ts, i, ext)
		}
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s_%d%s", base, time.Now().UnixNano(), ext))
}
