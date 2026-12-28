package sync

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"MyRreader/internal/db"
	"MyRreader/internal/models"
	"MyRreader/internal/sync/transport"
)

// testTransport wraps transport.MemoryTransport with deterministic fault-injection
// and concurrency/operation counters for sync Engine unit tests.
type testTransport struct {
	*transport.MemoryTransport
	mu             sync.Mutex
	putCalls       int
	moveCalls      int
	failNextPut    bool
	failAllPut     bool
	failAllNetwork atomic.Bool
	failAfterDL    int32
	downloadCount  atomic.Int32
	activeDL       atomic.Int32
	maxConcurrent  atomic.Int32
	activePut      atomic.Int32
	maxPutConc     atomic.Int32
	openDelay      time.Duration
	putDelay       time.Duration
	idOverride     string
}

func (t *testTransport) ID() string {
	if t.idOverride != "" {
		return t.idOverride
	}
	return t.MemoryTransport.ID()
}

func newTestTransport() *testTransport {
	return &testTransport{
		MemoryTransport: transport.NewMemoryTransport(),
	}
}

func (t *testTransport) Ping(ctx context.Context) (transport.Quota, error) {
	if t.failAllNetwork.Load() {
		return transport.Quota{}, fmt.Errorf("%w: network unreachable", transport.ErrOffline)
	}
	return t.MemoryTransport.Ping(ctx)
}

func (t *testTransport) EnsureDir(ctx context.Context, relDir string) error {
	if t.failAllNetwork.Load() {
		return fmt.Errorf("%w: network unreachable", transport.ErrOffline)
	}
	return t.MemoryTransport.EnsureDir(ctx, relDir)
}

func (t *testTransport) List(ctx context.Context, relDir string) ([]transport.RemoteFile, error) {
	if t.failAllNetwork.Load() {
		return nil, fmt.Errorf("%w: network unreachable", transport.ErrOffline)
	}
	return t.MemoryTransport.List(ctx, relDir)
}

func (t *testTransport) Stat(ctx context.Context, relPath string) (transport.RemoteFile, error) {
	if t.failAllNetwork.Load() {
		return transport.RemoteFile{}, fmt.Errorf("%w: network unreachable", transport.ErrOffline)
	}
	return t.MemoryTransport.Stat(ctx, relPath)
}

func (t *testTransport) Open(ctx context.Context, relPath string) (io.ReadCloser, transport.RemoteFile, error) {
	if t.failAllNetwork.Load() {
		return nil, transport.RemoteFile{}, fmt.Errorf("%w: network unreachable", transport.ErrOffline)
	}
	isBook := IsSupportedBookFile(relPath)
	if isBook && t.openDelay > 0 {
		cur := t.activeDL.Add(1)
		defer t.activeDL.Add(-1)
		for {
			prev := t.maxConcurrent.Load()
			if cur <= prev || t.maxConcurrent.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(t.openDelay)
		t.mu.Lock()
		limit := t.failAfterDL
		t.mu.Unlock()
		dlN := t.downloadCount.Add(1)
		if limit > 0 && dlN > limit {
			return nil, transport.RemoteFile{}, fmt.Errorf("%w: connection reset by peer", transport.ErrOffline)
		}
	}
	return t.MemoryTransport.Open(ctx, relPath)
}

func (t *testTransport) Put(ctx context.Context, relPath string, r io.ReadSeeker, size int64, opt transport.PutOptions) (transport.RemoteFile, error) {
	if t.failAllNetwork.Load() {
		return transport.RemoteFile{}, fmt.Errorf("%w: network unreachable", transport.ErrOffline)
	}
	if IsSupportedBookFile(relPath) && t.putDelay > 0 {
		cur := t.activePut.Add(1)
		defer t.activePut.Add(-1)
		for {
			prev := t.maxPutConc.Load()
			if cur <= prev || t.maxPutConc.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(t.putDelay)
	}
	t.mu.Lock()
	if t.failAllPut {
		t.mu.Unlock()
		return transport.RemoteFile{}, errors.New("temporary offline")
	}
	if t.failNextPut {
		t.failNextPut = false
		t.mu.Unlock()
		return transport.RemoteFile{}, fmt.Errorf("%w: network offline", transport.ErrOffline)
	}
	t.putCalls++
	t.mu.Unlock()
	return t.MemoryTransport.Put(ctx, relPath, r, size, opt)
}

func (t *testTransport) Move(ctx context.Context, srcPath, dstPath string) error {
	if t.failAllNetwork.Load() {
		return fmt.Errorf("%w: network unreachable", transport.ErrOffline)
	}
	t.mu.Lock()
	t.moveCalls++
	t.mu.Unlock()
	return t.MemoryTransport.Move(ctx, srcPath, dstPath)
}

func (t *testTransport) Delete(ctx context.Context, relPath string) error {
	if t.failAllNetwork.Load() {
		return fmt.Errorf("%w: network unreachable", transport.ErrOffline)
	}
	return t.MemoryTransport.Delete(ctx, relPath)
}

func seedRemoteBytes(t *testing.T, tr transport.Transport, relPath string, data []byte) transport.RemoteFile {
	t.Helper()
	rf, err := transport.PutBytes(context.Background(), tr, relPath, data, transport.PutOptions{})
	if err != nil {
		t.Fatalf("seed %s: %v", relPath, err)
	}
	return rf
}

func TestEngine_TwoPhaseSync_CacheFolder_PoBackup_And_OfflineQueue(t *testing.T) {
	tmp := t.TempDir()
	booksDir := filepath.Join(tmp, "books")
	backupsDir := filepath.Join(tmp, "po_backups")
	if err := os.MkdirAll(booksDir, 0o755); err != nil {
		t.Fatal(err)
	}

	conn, err := db.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := db.NewRepository(conn)

	// Local book A (already read locally up to 60%, newer than remote .po)
	localBookPath := filepath.Join(booksDir, "local_book.fb2")
	localBytes := []byte("local book content")
	if err := os.WriteFile(localBookPath, localBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	md5A := md5.Sum(localBytes)
	shaA := sha256.Sum256(localBytes)
	bookA := &models.Book{
		Title:           "Локальная книга",
		Format:          "fb2",
		FilePath:        localBookPath,
		FileHash:        hex.EncodeToString(shaA[:]),
		FileMD5:         hex.EncodeToString(md5A[:]),
		Filename:        "local_book.fb2",
		ChapterIdx:      3,
		CharOffset:      500,
		ProgressPercent: 60.0,
		SyncTimestampMs: 2000000,
	}
	if err := repo.InsertBook(bookA); err != nil {
		t.Fatal(err)
	}

	// Remote setup:
	// - Books/.myreader_positions contains .po files for local_book.fb2 (older) and remote_read.fb2 (newer!)
	// - Books/ contains remote_read.fb2 (should auto-download in po_only mode) and remote_unread.fb2 (stays in remote_books)
	tr := newTestTransport()
	seedRemoteBytes(t, tr, "Books/.myreader_positions/local_book.fb2.po", []byte("1000000*1@0#100:20.0%"))
	seedRemoteBytes(t, tr, "Books/.myreader_positions/remote_read.fb2.po", []byte("1789829259906*8@0#15099:42.7%"))
	seedRemoteBytes(t, tr, "Books/remote_read.fb2", []byte("remote read book"))
	seedRemoteBytes(t, tr, "Books/remote_unread.fb2", []byte("unread"))

	var phases []string
	engine := NewEngine(Config{
		Transport:    tr,
		Repo:         repo,
		PoBackupsDir: backupsDir,
		BooksDir:     booksDir,
		ImportBook: func(srcPath string) (*models.Book, error) {
			raw, _ := os.ReadFile(srcPath)
			sum := md5.Sum(raw)
			sha := sha256.Sum256(raw)
			dest := filepath.Join(booksDir, filepath.Base(srcPath))
			_ = os.WriteFile(dest, raw, 0o644)
			b := &models.Book{
				Title:    strings.TrimSuffix(filepath.Base(srcPath), ".fb2"),
				Format:   "fb2",
				FilePath: dest,
				FileHash: hex.EncodeToString(sha[:]),
				FileMD5:  hex.EncodeToString(sum[:]),
				Filename: filepath.Base(srcPath),
			}
			if err := repo.InsertBook(b); err != nil {
				return nil, err
			}
			return b, nil
		},
		LoadChapters: func(_ int64) ([]models.ChapterSummary, int, error) {
			return []models.ChapterSummary{
				{Index: 0, StartChar: 0, CharLength: 50000},
				{Index: 8, StartChar: 50000, CharLength: 50000},
			}, 120000, nil
		},
		EmitProgress: func(ev models.SyncProgressEvent) {
			phases = append(phases, ev.Phase)
		},
	})

	summary, err := engine.SyncAll(context.Background(), "startup")
	if err != nil {
		t.Fatalf("SyncAll failed: %v", err)
	}

	if summary.Downloaded != 1 || summary.Uploaded != 1 || summary.PositionsPulled != 1 || summary.PositionsPushed != 0 || summary.RemoteOnlyCount != 1 {
		t.Fatalf("unexpected SyncSummary: %+v", summary)
	}
	poFiles, _ := tr.List(context.Background(), "Books/.myreader_positions")
	if len(poFiles) != 1 || poFiles[0].Name != "remote_read.fb2.po" {
		t.Fatalf("expected strictly 1 latest .po (remote_read.fb2.po) remaining, got %+v", poFiles)
	}

	// Verify local .po backups were created for both pull and prune
	bks, err := os.ReadDir(backupsDir)
	if err != nil || len(bks) < 2 {
		t.Fatalf("expected >=2 .po backups in %s, got %d (err=%v)", backupsDir, len(bks), err)
	}

	// Verify remote_read.fb2 was downloaded in Phase 1 and synced to 42.7% in Phase 2
	dlBook, err := repo.GetBookByFilename("remote_read.fb2")
	if err != nil {
		t.Fatalf("expected remote_read.fb2 imported locally: %v", err)
	}
	if dlBook.ProgressPercent != 42.7 || dlBook.SyncTimestampMs != 1789829259906 {
		t.Fatalf("expected remote_read.fb2 synced to 42.7%%, got %+v", dlBook)
	}

	// Verify remote_unread.fb2 remains in remote_books
	rbs, err := repo.ListRemoteBooks()
	if err != nil || len(rbs) != 1 || rbs[0].Name != "remote_unread.fb2" {
		t.Fatalf("unexpected remote_books: %+v (err=%v)", rbs, err)
	}

	// Verify offline queue on close -> flushed on next sync
	_ = repo.UpdateProgress(dlBook.ID, 8, 16000, 48.0, "")
	tr.mu.Lock()
	tr.failNextPut = true
	tr.mu.Unlock()
	if err := engine.SyncBookOnClose(context.Background(), dlBook.ID); err == nil {
		t.Fatalf("expected SyncBookOnClose to fail while offline")
	}
	q, _ := repo.ListSyncQueue()
	if len(q) != 1 || q[0].Action != "push_po" {
		t.Fatalf("expected 1 queued push_po task, got %+v", q)
	}

	// Reconnect -> SyncAll flushes queue
	summary2, err := engine.SyncAll(context.Background(), "manual")
	if err != nil {
		t.Fatalf("second SyncAll failed: %v", err)
	}
	if summary2.QueueFlushed != 1 || summary2.QueueRemaining != 0 {
		t.Fatalf("expected offline queue flushed, got %+v", summary2)
	}
	if len(phases) == 0 || phases[len(phases)-1] != "done" {
		t.Fatalf("expected archivist progress ending in done, got %v", phases)
	}
}

func TestEngine_MassLibraryParallelDownloadResumeAndOfflineQueue(t *testing.T) {
	tmp := t.TempDir()
	booksDir := filepath.Join(tmp, "books")
	backupsDir := filepath.Join(tmp, "po_backups")
	if err := os.MkdirAll(booksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	conn, err := db.Open(filepath.Join(tmp, "stress.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := db.NewRepository(conn)

	// Enable auto-download of all 390 cloud books
	prefs := models.DefaultSyncPreferences()
	prefs.AutoDownloadMode = "all"
	prefs.AutoUploadLocalBooks = false
	if err := repo.SaveSyncPreferences(prefs); err != nil {
		t.Fatal(err)
	}

	const totalBooks = 390
	tr := newTestTransport()
	tr.openDelay = 4 * time.Millisecond
	tr.failAfterDL = 120 // Simulate drop after 120 downloads

	for i := 1; i <= totalBooks; i++ {
		name := fmt.Sprintf("book_%03d.fb2.zip", i)
		payload := []byte(fmt.Sprintf("book-bytes-%03d", i))
		seedRemoteBytes(t, tr, "Books/"+name, payload)
		if i <= 20 {
			seedRemoteBytes(t, tr, "Books/.myreader_positions/"+name+".po",
				[]byte(fmt.Sprintf("1789829259906*%d@0#100:25.0%%", i%5)))
		}
	}

	var importMu sync.Mutex
	eng := NewEngine(Config{
		Transport:       tr,
		Repo:            repo,
		PoBackupsDir:    backupsDir,
		BooksDir:        booksDir,
		DownloadWorkers: 4,
		ImportBook: func(srcPath string) (*models.Book, error) {
			raw, err := os.ReadFile(srcPath)
			if err != nil {
				return nil, err
			}
			sum := md5.Sum(raw)
			sha := sha256.Sum256(raw)
			importMu.Lock()
			defer importMu.Unlock()
			dest := filepath.Join(booksDir, filepath.Base(srcPath))
			if err := os.WriteFile(dest, raw, 0o644); err != nil {
				return nil, err
			}
			b := &models.Book{
				Title:    strings.TrimSuffix(filepath.Base(srcPath), ".fb2.zip"),
				Format:   "fb2.zip",
				FilePath: dest,
				FileHash: hex.EncodeToString(sha[:]),
				FileMD5:  hex.EncodeToString(sum[:]),
				Filename: filepath.Base(srcPath),
			}
			if err := repo.InsertBook(b); err != nil {
				return nil, err
			}
			return b, nil
		},
		LoadChapters: func(_ int64) ([]models.ChapterSummary, int, error) {
			return []models.ChapterSummary{
				{Index: 0, StartChar: 0, CharLength: 5000},
				{Index: 1, StartChar: 5000, CharLength: 5000},
				{Index: 2, StartChar: 10000, CharLength: 5000},
				{Index: 3, StartChar: 15000, CharLength: 5000},
				{Index: 4, StartChar: 20000, CharLength: 5000},
			}, 25000, nil
		},
	})

	// Pass 1: 120 books download in parallel, remaining 270 fail and remain in remote_books.
	sum1, err := eng.SyncAll(context.Background(), "manual")
	if err != nil {
		t.Fatalf("Pass 1 SyncAll returned fatal error: %v", err)
	}
	if tr.maxConcurrent.Load() < 2 {
		t.Errorf("expected parallel downloads (maxConcurrent >= 2), got %d", tr.maxConcurrent.Load())
	}
	if sum1.Downloaded != 120 || sum1.RemoteOnlyCount != 270 {
		t.Fatalf("unexpected Pass 1 summary: %+v", sum1)
	}
	localAfterPass1, _ := repo.ListBooks()
	if len(localAfterPass1) != 120 {
		t.Fatalf("expected 120 persisted books after Pass 1, got %d", len(localAfterPass1))
	}

	// Pass 2: Network recovers -> only the remaining 270 books are downloaded ("докачка").
	tr.mu.Lock()
	tr.failAfterDL = 0
	tr.mu.Unlock()
	tr.downloadCount.Store(0)

	sum2, err := eng.SyncAll(context.Background(), "manual")
	if err != nil {
		t.Fatalf("Pass 2 SyncAll failed: %v", err)
	}
	if sum2.Downloaded != 270 || sum2.RemoteOnlyCount != 0 {
		t.Fatalf("unexpected Pass 2 resume summary: %+v", sum2)
	}
	if tr.downloadCount.Load() != 270 {
		t.Fatalf("expected exactly 270 resumed downloads (not re-downloading first 120), got %d", tr.downloadCount.Load())
	}
	localAll, _ := repo.ListBooks()
	if len(localAll) != totalBooks {
		t.Fatalf("expected %d books locally after resume, got %d", totalBooks, len(localAll))
	}

	// Simulate complete network outage while closing 3 books -> queued offline.
	tr.failAllNetwork.Store(true)
	for idx := 0; idx < 3; idx++ {
		b := localAll[idx]
		_ = repo.UpdateProgress(b.ID, 2, 300, 52.5, "")
		if err := eng.SyncBookOnClose(context.Background(), b.ID); err == nil {
			t.Fatalf("expected SyncBookOnClose to fail offline for book %d", b.ID)
		}
	}
	q, _ := repo.ListSyncQueue()
	if len(q) != 3 {
		t.Fatalf("expected 3 offline queue items, got %d", len(q))
	}

	// Sync attempt while still offline fails gracefully and keeps queue intact.
	if _, err := eng.SyncAll(context.Background(), "manual"); err == nil {
		t.Fatalf("expected SyncAll to fail while network is offline")
	}
	qStill, _ := repo.ListSyncQueue()
	if len(qStill) != 3 {
		t.Fatalf("expected queue preserved while offline, got %d", len(qStill))
	}

	// Network recovers -> SyncAll flushes all 3 queued tasks cleanly.
	tr.failAllNetwork.Store(false)
	sum3, err := eng.SyncAll(context.Background(), "manual")
	if err != nil {
		t.Fatalf("Pass 3 SyncAll failed: %v", err)
	}
	if sum3.QueueFlushed != 3 || sum3.QueueRemaining != 0 {
		t.Fatalf("expected all 3 queued tasks flushed, got %+v", sum3)
	}
}

func TestSyncAll_DoesNotResurrectDeletedRemotePo(t *testing.T) {
	tmp := t.TempDir()
	conn, err := db.Open(filepath.Join(tmp, "library.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()
	repo := db.NewRepository(conn)

	book := &models.Book{
		Title:           "Deleted Po Book",
		Author:          "Author",
		Format:          "fb2.zip",
		FilePath:        filepath.Join(tmp, "deleted_po.fb2.zip"),
		FileHash:        "hash-del-po",
		FileMD5:         "md5-del-po",
		Filename:        "deleted_po.fb2.zip",
		ChapterIdx:      2,
		CharOffset:      1500,
		ProgressPercent: 35.0,
		SyncTimestampMs: 1700000005000,
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatalf("InsertBook: %v", err)
	}

	tr := newTestTransport()
	seedRemoteBytes(t, tr, "Books/deleted_po.fb2.zip", []byte("book-bytes"))
	_ = tr.EnsureDir(context.Background(), "Books/.myreader_positions")
	// Record in remote_state that .po was previously synced on this transport, then deleted remotely.
	rs := NewRemoteStateStore(repo)
	rs.RecordRemoteFile(tr.ID(), transport.RemoteFile{
		Path: "Books/.myreader_positions/deleted_po.fb2.zip.po",
		Name: "deleted_po.fb2.zip.po",
	})

	eng := NewEngine(Config{
		Transport:    tr,
		Repo:         repo,
		PoBackupsDir: filepath.Join(tmp, "po_backups"),
		BooksDir:     filepath.Join(tmp, "books"),
	})

	sum1, err := eng.SyncAll(context.Background(), "manual")
	if err != nil {
		t.Fatalf("SyncAll #1: %v", err)
	}
	if sum1.PositionsPushed != 0 {
		t.Fatalf("expected 0 positions pushed when .po was deleted remotely, got %d", sum1.PositionsPushed)
	}
	poFiles, _ := tr.List(context.Background(), "Books/.myreader_positions")
	if len(poFiles) != 0 {
		t.Fatalf("expected no .po file recreated remotely, got %+v", poFiles)
	}

	updated, err := repo.GetBookByID(book.ID)
	if err != nil {
		t.Fatalf("GetBookByID: %v", err)
	}
	if updated.PoFileID != "" || updated.SyncTimestampMs != 0 {
		t.Fatalf("expected cleared PoFileID and SyncTimestampMs, got po=%q ts=%d", updated.PoFileID, updated.SyncTimestampMs)
	}

	// Second sync without reading must also stay silent.
	sum2, err := eng.SyncAll(context.Background(), "manual")
	if err != nil {
		t.Fatalf("SyncAll #2: %v", err)
	}
	poFiles2, _ := tr.List(context.Background(), "Books/.myreader_positions")
	if sum2.PositionsPushed != 0 || len(poFiles2) != 0 {
		t.Fatalf("expected no .po recreated on second sync, got pushed=%d files=%d", sum2.PositionsPushed, len(poFiles2))
	}

	// After user actively reads the book again, a fresh .po SHOULD be created.
	if err := repo.UpdateProgress(book.ID, 3, 2100, 48.0, ""); err != nil {
		t.Fatalf("UpdateProgress: %v", err)
	}
	sum3, err := eng.SyncAll(context.Background(), "manual")
	if err != nil {
		t.Fatalf("SyncAll #3: %v", err)
	}
	poFiles3, _ := tr.List(context.Background(), "Books/.myreader_positions")
	if sum3.PositionsPushed != 1 || len(poFiles3) != 1 {
		t.Fatalf("expected fresh .po created after new reading progress, got pushed=%d files=%d", sum3.PositionsPushed, len(poFiles3))
	}
}

func TestSyncAll_SingleActivePo_PhoneToPCToPhone(t *testing.T) {
	tmp := t.TempDir()
	conn, err := db.Open(filepath.Join(tmp, "library.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()
	repo := db.NewRepository(conn)

	books := []*models.Book{
		{Title: "Book 1", Format: "fb2.zip", FilePath: filepath.Join(tmp, "b1.fb2.zip"), FileHash: "h1", FileMD5: "m1", Filename: "b1.fb2.zip", ChapterIdx: 1, CharOffset: 100, ProgressPercent: 10.0, SyncTimestampMs: 1000},
		{Title: "Book 2", Format: "fb2.zip", FilePath: filepath.Join(tmp, "b2.fb2.zip"), FileHash: "h2", FileMD5: "m2", Filename: "b2.fb2.zip", ChapterIdx: 2, CharOffset: 200, ProgressPercent: 20.0, SyncTimestampMs: 2000},
		{Title: "Book 3", Format: "fb2.zip", FilePath: filepath.Join(tmp, "b3.fb2.zip"), FileHash: "h3", FileMD5: "m3", Filename: "b3.fb2.zip", ChapterIdx: 3, CharOffset: 300, ProgressPercent: 30.0, SyncTimestampMs: 3000},
		{Title: "Phone Active Book", Format: "fb2.zip", FilePath: filepath.Join(tmp, "phone.fb2.zip"), FileHash: "h4", FileMD5: "m4", Filename: "phone.fb2.zip"},
	}
	for _, b := range books {
		if err := repo.InsertBook(b); err != nil {
			t.Fatalf("InsertBook %s: %v", b.Title, err)
		}
	}

	tr := newTestTransport()
	for _, name := range []string{"b1.fb2.zip", "b2.fb2.zip", "b3.fb2.zip", "phone.fb2.zip"} {
		seedRemoteBytes(t, tr, "Books/"+name, []byte("content-"+name))
	}
	// 4 .po files remotely: 3 stale + 1 latest from phone (ts=9000)
	seedRemoteBytes(t, tr, "Books/.myreader_positions/b1.fb2.zip.po", []byte("1000*1@0#100:10.0%"))
	seedRemoteBytes(t, tr, "Books/.myreader_positions/b2.fb2.zip.po", []byte("2000*2@0#200:20.0%"))
	seedRemoteBytes(t, tr, "Books/.myreader_positions/b3.fb2.zip.po", []byte("3000*3@0#300:30.0%"))
	seedRemoteBytes(t, tr, "Books/.myreader_positions/phone.fb2.zip.po", []byte("9000*4@0#450:55.5%"))

	eng := NewEngine(Config{
		Transport:    tr,
		Repo:         repo,
		PoBackupsDir: filepath.Join(tmp, "po_backups"),
		BooksDir:     filepath.Join(tmp, "books"),
		LoadChapters: func(_ int64) ([]models.ChapterSummary, int, error) {
			return []models.ChapterSummary{
				{Index: 0, StartChar: 0, CharLength: 200},
				{Index: 4, StartChar: 200, CharLength: 800},
			}, 1000, nil
		},
	})

	sum, err := eng.SyncAll(context.Background(), "startup")
	if err != nil {
		t.Fatalf("SyncAll: %v", err)
	}
	if sum.PositionsPulled != 1 || sum.PositionsPushed != 0 {
		t.Fatalf("expected 1 pulled and 0 pushed, got %+v", sum)
	}
	poFiles, _ := tr.List(context.Background(), "Books/.myreader_positions")
	if len(poFiles) != 1 || poFiles[0].Name != "phone.fb2.zip.po" {
		t.Fatalf("expected strictly 1 .po (phone.fb2.zip.po) remaining, got %+v", poFiles)
	}

	phoneBook, err := repo.GetBookByID(books[3].ID)
	if err != nil {
		t.Fatalf("GetBookByID: %v", err)
	}
	if phoneBook.ProgressPercent != 55.5 || phoneBook.LastOpenedAt != 9000 {
		t.Fatalf("expected phone book synced to 55.5%% and LastOpenedAt=9000, got %+v", phoneBook)
	}

	// User switches to Book 2 on PC, reads it, and closes -> only Book 2's .po remains remotely.
	if err := repo.UpdateProgress(books[1].ID, 5, 600, 62.0, ""); err != nil {
		t.Fatalf("UpdateProgress: %v", err)
	}
	if err := eng.SyncBookOnClose(context.Background(), books[1].ID); err != nil {
		t.Fatalf("SyncBookOnClose: %v", err)
	}
	poFilesAfter, _ := tr.List(context.Background(), "Books/.myreader_positions")
	if len(poFilesAfter) != 1 || poFilesAfter[0].Name != "b2.fb2.zip.po" {
		t.Fatalf("expected strictly 1 .po (b2.fb2.zip.po) after closing Book 2, got %+v", poFilesAfter)
	}
}

func TestSyncLibraryCatalogUploadAndDownload(t *testing.T) {
	tmp := t.TempDir()
	database, err := db.Open(filepath.Join(tmp, "library.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()
	repo := db.NewRepository(database)

	booksDir := filepath.Join(tmp, "books")
	if err := os.MkdirAll(booksDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	localCatalogJSON := []byte(`{"Books":[{"FileName":"book1.fb2.zip","CatalogGenres":["sf_fantasy"],"TagsRu":["магия"],"DescriptionRu":"Описание 1"}]}`)
	catalogPath := filepath.Join(booksDir, "library_catalog.json")
	if err := os.WriteFile(catalogPath, localCatalogJSON, 0o644); err != nil {
		t.Fatalf("WriteFile catalog: %v", err)
	}

	tr := newTestTransport()
	_ = tr.EnsureDir(context.Background(), "Books")

	onCatalogCalls := 0
	eng := NewEngine(Config{
		Transport:    tr,
		Repo:         repo,
		PoBackupsDir: filepath.Join(tmp, "po_backups"),
		BooksDir:     booksDir,
		OnCatalogUpdated: func() (int, error) {
			onCatalogCalls++
			return 1, nil
		},
	})

	// 1. Local catalog exists, missing remotely -> should upload.
	sum1, err := eng.SyncAll(context.Background(), "upload-catalog")
	if err != nil {
		t.Fatalf("SyncAll upload: %v", err)
	}
	if len(sum1.Errors) > 0 {
		t.Fatalf("unexpected sync errors: %+v", sum1.Errors)
	}
	if ok, _ := transport.Exists(context.Background(), tr, "Books/library_catalog.json"); !ok {
		t.Fatalf("expected library_catalog.json uploaded")
	}

	// 2. Newer catalog appears remotely -> should download, merge, and trigger OnCatalogUpdated.
	remoteCatalogJSON := []byte(`{"Books":[{"FileName":"book2.fb2.zip","CatalogGenres":["popadancy"],"TagsRu":["академия"],"DescriptionRu":"Описание 2"}]}`)
	// Ensure remote ModTime is strictly newer than local file ModTime.
	past := time.Now().Add(-time.Hour)
	_ = os.Chtimes(catalogPath, past, past)
	seedRemoteBytes(t, tr, "Books/library_catalog.json", remoteCatalogJSON)

	sum2, err := eng.SyncAll(context.Background(), "download-catalog")
	if err != nil {
		t.Fatalf("SyncAll download: %v", err)
	}
	if len(sum2.Errors) > 0 {
		t.Fatalf("unexpected sync errors on download: %+v", sum2.Errors)
	}
	if onCatalogCalls != 1 {
		t.Fatalf("expected OnCatalogUpdated called once, got %d", onCatalogCalls)
	}

	mergedRaw, err := os.ReadFile(catalogPath)
	if err != nil {
		t.Fatalf("ReadFile merged catalog: %v", err)
	}
	mergedText := string(mergedRaw)
	if !strings.Contains(mergedText, "book1.fb2.zip") || !strings.Contains(mergedText, "book2.fb2.zip") {
		t.Fatalf("expected merged catalog to retain both book1 and book2, got: %s", mergedText)
	}
}

func TestSyncUsesBooksPositionsSubfolderWithoutMoonFolder(t *testing.T) {
	tmp := t.TempDir()
	database, err := db.Open(filepath.Join(tmp, "library.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()
	repo := db.NewRepository(database)

	bookPath := filepath.Join(tmp, "stroitel2.fb2.zip")
	if err := os.WriteFile(bookPath, []byte("zip-data"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	b := &models.Book{
		Title:           "Путь Строителя 2",
		Author:          "Автор",
		Format:          "fb2.zip",
		FilePath:        bookPath,
		FileHash:        "h-str2",
		FileMD5:         "md5-str2",
		Filename:        "Путь Строителя 2.fb2.zip",
		ChapterIdx:      2,
		CharOffset:      500,
		ProgressPercent: 16.0,
		SyncTimestampMs: 100_000,
		AddedAt:         1000,
		LastOpenedAt:    100_000,
	}
	if err := repo.InsertBook(b); err != nil {
		t.Fatalf("InsertBook: %v", err)
	}

	tr := newTestTransport()
	_ = tr.EnsureDir(context.Background(), "Books")

	eng := NewEngine(Config{
		Transport:    tr,
		Repo:         repo,
		PoBackupsDir: filepath.Join(tmp, "po_backups"),
		BooksDir:     tmp,
	})

	if err := eng.SyncBookOnClose(context.Background(), b.ID); err != nil {
		t.Fatalf("SyncBookOnClose: %v", err)
	}

	posFiles, err := tr.List(context.Background(), "Books/.myreader_positions")
	if err != nil || len(posFiles) != 1 || posFiles[0].Name != "Путь Строителя 2.fb2.zip.po" {
		t.Fatalf("expected .po in Books/.myreader_positions, got %+v (err=%v)", posFiles, err)
	}

	// Simulate Android advancing position in Books/.myreader_positions and PC pulling it via SyncAll
	seedRemoteBytes(t, tr, posFiles[0].Path, []byte("200000*3@0#900:24.5%"))
	sum, err := eng.SyncAll(context.Background(), "pull-from-positions-subfolder")
	if err != nil {
		t.Fatalf("SyncAll: %v", err)
	}
	if sum.PositionsPulled != 1 {
		t.Fatalf("expected 1 position pulled from .myreader_positions, got %+v", sum)
	}
	updated, err := repo.GetBookByID(b.ID)
	if err != nil {
		t.Fatalf("GetBookByID: %v", err)
	}
	if updated.ProgressPercent != 24.5 {
		t.Fatalf("expected 24.5%% after pull, got %v", updated.ProgressPercent)
	}
}

// Keep unused bytes import satisfied if future tests use it directly.
var _ = bytes.NewReader

func TestSyncFlushQueueEmitsProgressAndWebDAVUsesSingleUploadWorker(t *testing.T) {
	tmp := t.TempDir()
	database, err := db.Open(filepath.Join(tmp, "library.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()
	repo := db.NewRepository(database)

	prefs := models.DefaultSyncPreferences()
	prefs.AutoUploadLocalBooks = true
	if err := repo.SaveSyncPreferences(prefs); err != nil {
		t.Fatalf("SaveSyncPreferences: %v", err)
	}

	var bookIDs []int64
	for i := 1; i <= 3; i++ {
		p := filepath.Join(tmp, fmt.Sprintf("book_%d.fb2.zip", i))
		if err := os.WriteFile(p, []byte(fmt.Sprintf("book-data-%d", i)), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		b := &models.Book{
			Title:    fmt.Sprintf("Книга %d", i),
			Author:   "Автор",
			Format:   "fb2.zip",
			FilePath: p,
			FileHash: fmt.Sprintf("h-%d", i),
			FileMD5:  fmt.Sprintf("md5-%d", i),
			Filename: fmt.Sprintf("book_%d.fb2.zip", i),
			AddedAt:  int64(1000 + i),
		}
		if err := repo.InsertBook(b); err != nil {
			t.Fatalf("InsertBook: %v", err)
		}
		bookIDs = append(bookIDs, b.ID)
	}
	if err := repo.EnqueueSyncTask("upload_book", bookIDs[0], "", "prev timeout"); err != nil {
		t.Fatalf("EnqueueSyncTask: %v", err)
	}

	tr := newTestTransport()
	tr.idOverride = TransportYandexWebDAV
	tr.putDelay = 15 * time.Millisecond
	_ = tr.EnsureDir(context.Background(), "Books")

	var events []models.SyncProgressEvent
	var evMu sync.Mutex
	eng := NewEngine(Config{
		Transport:       tr,
		Repo:            repo,
		PoBackupsDir:    filepath.Join(tmp, "po_backups"),
		DownloadWorkers: 4,
		EmitProgress: func(ev models.SyncProgressEvent) {
			evMu.Lock()
			events = append(events, ev)
			evMu.Unlock()
		},
	})

	sum, err := eng.SyncAll(context.Background(), "queue-progress-test")
	if err != nil {
		t.Fatalf("SyncAll: %v", err)
	}
	if sum.QueueFlushed != 1 {
		t.Fatalf("expected 1 queue item flushed, got %+v", sum)
	}
	if got := tr.maxPutConc.Load(); got > 1 {
		t.Fatalf("expected yandex_webdav upload concurrency == 1, got %d", got)
	}

	foundQueueProgress := false
	foundUploadPrep := false
	for _, ev := range events {
		if strings.Contains(ev.Title, "Разбор оффлайн-очереди") && ev.Progress > 12 {
			foundQueueProgress = true
		}
		if strings.Contains(ev.Title, "Выгрузка книг") && ev.Progress == 20 {
			foundUploadPrep = true
		}
	}
	if !foundQueueProgress {
		t.Fatalf("expected queue progress event with Progress > 12, got events: %+v", events)
	}
	if !foundUploadPrep {
		t.Fatalf("expected initial upload prep event at 20%%, got events: %+v", events)
	}
}

func TestSyncDoneEventReportsRemarksWhenQueueRemains(t *testing.T) {
	tmp := t.TempDir()
	database, err := db.Open(filepath.Join(tmp, "library.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer database.Close()
	repo := db.NewRepository(database)

	p := filepath.Join(tmp, "stuck.fb2.zip")
	if err := os.WriteFile(p, []byte("stuck-data"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	b := &models.Book{
		Title:    "Застрявшая книга",
		Author:   "Автор",
		Format:   "fb2.zip",
		FilePath: p,
		FileHash: "h-stuck",
		FileMD5:  "md5-stuck",
		Filename: "stuck.fb2.zip",
		AddedAt:  1000,
	}
	if err := repo.InsertBook(b); err != nil {
		t.Fatalf("InsertBook: %v", err)
	}
	if err := repo.EnqueueSyncTask("upload_book", b.ID, "", "prev 423"); err != nil {
		t.Fatalf("EnqueueSyncTask: %v", err)
	}

	tr := newTestTransport()
	tr.failAllPut = true
	_ = tr.EnsureDir(context.Background(), "Books")

	var events []models.SyncProgressEvent
	eng := NewEngine(Config{
		Transport:    tr,
		Repo:         repo,
		PoBackupsDir: filepath.Join(tmp, "po_backups"),
		EmitProgress: func(ev models.SyncProgressEvent) {
			events = append(events, ev)
		},
	})

	sum, err := eng.SyncAll(context.Background(), "remarks-test")
	if err != nil {
		t.Fatalf("SyncAll: %v", err)
	}
	if sum.QueueRemaining == 0 || len(sum.Errors) == 0 {
		t.Fatalf("expected remaining queue and errors, got %+v", sum)
	}
	last := events[len(events)-1]
	if last.Phase != "done" || !strings.Contains(last.Title, "с замечаниями") {
		t.Fatalf("expected done title with remarks, got %+v", last)
	}
	if !strings.Contains(last.Detail, "В очереди:") || !strings.Contains(last.Detail, "Ошибок:") {
		t.Fatalf("expected queue and error counts in detail, got %q", last.Detail)
	}
}

func TestIsSupportedBookFile_IgnoresHiddenAndTrashed(t *testing.T) {
	if IsSupportedBookFile(".trashed-1800523348-Book.fb2.zip") {
		t.Fatalf("expected .trashed-* file to be ignored")
	}
	if IsSupportedBookFile(".hidden.fb2") {
		t.Fatalf("expected dot-file to be ignored")
	}
	if IsSupportedBookFile("   ") {
		t.Fatalf("expected blank name to be ignored")
	}
	if !IsSupportedBookFile("Book.fb2.zip") || !IsSupportedBookFile("Book.epub") || !IsSupportedBookFile("Book.fb2") {
		t.Fatalf("expected regular book files to be supported")
	}
}

func TestSyncAll_ReReadAfterDeletedRemotePo_WinsAndUploads(t *testing.T) {
	tmp := t.TempDir()
	conn, err := db.Open(filepath.Join(tmp, "library.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()
	repo := db.NewRepository(conn)

	// Book A: its .po was synced earlier at T1, then deleted remotely,
	// and later the user read Book A again at T2 > T1 + 2000.
	t1Ms := int64(1700000000000)
	t2Ms := t1Ms + 10000
	bookA := &models.Book{
		Title:           "Re-read Book",
		Author:          "Author A",
		Format:          "fb2.zip",
		FilePath:        filepath.Join(tmp, "reread.fb2.zip"),
		FileHash:        "hash-reread",
		FileMD5:         "md5-reread",
		Filename:        "reread.fb2.zip",
		ChapterIdx:      2,
		CharOffset:      500,
		ProgressPercent: 12.5,
		SyncTimestampMs: t2Ms,
	}
	if err := repo.InsertBook(bookA); err != nil {
		t.Fatalf("InsertBook A: %v", err)
	}

	// Book B: has an older remote .po at T1 + 3000.
	bookB := &models.Book{
		Title:           "Older Book",
		Author:          "Author B",
		Format:          "fb2.zip",
		FilePath:        filepath.Join(tmp, "older.fb2.zip"),
		FileHash:        "hash-older",
		FileMD5:         "md5-older",
		Filename:        "older.fb2.zip",
		ChapterIdx:      1,
		CharOffset:      100,
		ProgressPercent: 5.0,
	}
	if err := repo.InsertBook(bookB); err != nil {
		t.Fatalf("InsertBook B: %v", err)
	}

	tr := newTestTransport()
	seedRemoteBytes(t, tr, "Books/reread.fb2.zip", []byte("book-a"))
	seedRemoteBytes(t, tr, "Books/older.fb2.zip", []byte("book-b"))
	seedRemoteBytes(t, tr, "Books/.myreader_positions/older.fb2.zip.po", FormatPo(PoPosition{
		TimestampMs: t1Ms + 3000,
		Chapter:     1,
		SplitIndex:  0,
		CharOffset:  100,
		Percent:     5.0,
	}))

	// Record Book A's old .po in remote_state at synced_at = T1.
	if err := repo.UpsertRemoteState(models.RemoteStateEntry{
		TransportID: tr.ID(),
		Path:        "Books/.myreader_positions/reread.fb2.zip.po",
		SyncedAt:    t1Ms / 1000,
	}); err != nil {
		t.Fatalf("UpsertRemoteState: %v", err)
	}

	eng := NewEngine(Config{
		Transport:    tr,
		Repo:         repo,
		PoBackupsDir: filepath.Join(tmp, "po_backups"),
		BooksDir:     filepath.Join(tmp, "books"),
	})

	sum, err := eng.SyncAll(context.Background(), "manual")
	if err != nil {
		t.Fatalf("SyncAll: %v", err)
	}
	if sum.PositionsPushed != 1 {
		t.Fatalf("expected re-read book to push fresh .po, got pushed=%d", sum.PositionsPushed)
	}
	poFiles, _ := tr.List(context.Background(), "Books/.myreader_positions")
	if len(poFiles) != 1 || poFiles[0].Name != "reread.fb2.zip.po" {
		t.Fatalf("expected only reread.fb2.zip.po remotely, got %+v", poFiles)
	}
}
