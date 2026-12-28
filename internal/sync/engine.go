package sync

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"MyRreader/internal/catalog"
	"MyRreader/internal/db"
	"MyRreader/internal/fsutil"
	"MyRreader/internal/models"
	"MyRreader/internal/sync/transport"
)

const (
	maxPoBytes             int64 = 128 * 1024
	maxCatalogBytes        int64 = 16 * 1024 * 1024
	maxPoBackupsPerBook          = 10
	defaultDownloadWorkers       = 4
	defaultPoWorkers             = 6
	apiOpTimeout                 = 45 * time.Second
	fileTransferTimeout          = 5 * time.Minute
	positionsSubfolderName       = ".myreader_positions"
)

// SyncPolicy controls which synchronization contours are active on the engine.
// When nil in Config, both contours default to enabled.
type SyncPolicy struct {
	SyncMetadata  bool
	SyncBookFiles bool
}

// Config configures a transport-agnostic sync Engine instance.
type Config struct {
	Transport         transport.Transport
	BooksRoot         string // logical root for Books/; defaults to "Books" ("" for gdrive_legacy)
	Repo              *db.Repository
	PoBackupsDir      string
	BooksDir          string
	LayersDir         string
	DownloadWorkers   int
	Policy            *SyncPolicy
	IsConnected       func() bool
	ImportBook        func(srcPath string) (*models.Book, error)
	LoadChapters      func(bookID int64) ([]models.ChapterSummary, int, error)
	OnCatalogUpdated  func() (int, error)
	EmitProgress      func(ev models.SyncProgressEvent)
	EmitUpdated       func()
	EmitQuotesUpdated func()
	DeviceID          string
}

// Engine orchestrates multi-contour library, position (.po), quote, and language synchronization
// over an abstract transport.Transport without depending on any specific provider package.
type Engine struct {
	cfg         Config
	remoteState *RemoteStateStore
	mu          sync.Mutex
}

// NewEngine creates a new sync Engine.
func NewEngine(cfg Config) *Engine {
	return &Engine{
		cfg:         cfg,
		remoteState: NewRemoteStateStore(cfg.Repo),
	}
}

// IsReady reports whether the underlying transport is configured and connected.
func (e *Engine) IsReady() bool {
	return e != nil && e.cfg.Transport != nil && e.isConnected()
}

// SetTransport replaces the active transport, logical BooksRoot, and policy safely between runs.
func (e *Engine) SetTransport(t transport.Transport, booksRoot string, policy *SyncPolicy, isConnected func() bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cfg.Transport = t
	e.cfg.BooksRoot = booksRoot
	e.cfg.Policy = policy
	e.cfg.IsConnected = isConnected
}

func (e *Engine) isConnected() bool {
	if e.cfg.Transport == nil {
		return false
	}
	if e.cfg.IsConnected != nil {
		return e.cfg.IsConnected()
	}
	return true
}

func (e *Engine) syncMetadataEnabled() bool {
	if e.cfg.Policy == nil {
		return true
	}
	return e.cfg.Policy.SyncMetadata
}

func (e *Engine) syncBookFilesEnabled() bool {
	if e.cfg.Policy == nil {
		return true
	}
	return e.cfg.Policy.SyncBookFiles
}

func (e *Engine) effectiveBooksRoot() string {
	raw := strings.TrimSpace(e.cfg.BooksRoot)
	if raw != "" {
		if raw == "." || raw == "/" {
			return ""
		}
		if clean, err := transport.CleanRelDir(raw); err == nil {
			return clean
		}
	}
	if e.cfg.Transport != nil && e.cfg.Transport.ID() == TransportGDriveLegacy {
		return ""
	}
	return "Books"
}

func (e *Engine) booksRelPath(parts ...string) string {
	segs := make([]string, 0, len(parts)+1)
	if root := e.effectiveBooksRoot(); root != "" {
		segs = append(segs, root)
	}
	for _, p := range parts {
		trimmed := strings.Trim(strings.TrimSpace(p), "/")
		if trimmed != "" {
			segs = append(segs, trimmed)
		}
	}
	return strings.Join(segs, "/")
}

func (e *Engine) effectiveDeviceID() string {
	if id := strings.TrimSpace(e.cfg.DeviceID); id != "" {
		return id
	}
	if e.cfg.Repo != nil {
		if id, err := e.cfg.Repo.GetOrCreateQuoteDeviceID("pc"); err == nil && strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id)
		}
	}
	return "windows-desktop"
}

func (e *Engine) emitProgress(ev models.SyncProgressEvent) {
	if e.cfg.EmitProgress != nil {
		e.cfg.EmitProgress(ev)
	}
}

func (e *Engine) emitUpdated() {
	if e.cfg.EmitUpdated != nil {
		e.cfg.EmitUpdated()
	}
}

func (e *Engine) logEvent(level, kind, bookTitle, message string) {
	if e.cfg.Repo == nil {
		return
	}
	_ = e.cfg.Repo.AddSyncEvent(level, kind, bookTitle, message)
}

// SyncAll runs the full multi-phase synchronization pipeline:
// 0) Flush pending offline queue
// 1) Phase 1 (library): reconcile books, download/upload per preferences & SyncBookFiles policy, cache remote_books
// 2) Phase 2 (positions): sync .po reading positions using sync_timestamp_ms & >3% fallback
// 3) Phase 3 (quotes): event-driven quotes, bookmarks & tags
// 4) Phase 4 (language): sidecar layers & event-sourced vocabulary
func (e *Engine) SyncAll(ctx context.Context, trigger string) (*models.SyncSummary, error) {
	if e.cfg.Transport == nil || e.cfg.Repo == nil {
		return nil, errors.New("движок синхронизации не инициализирован")
	}
	if !e.isConnected() {
		return nil, fmt.Errorf("%w: транспорт синхронизации не подключён", transport.ErrUnauthorized)
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	tID := e.cfg.Transport.ID()
	summary := &models.SyncSummary{}
	prefs, err := e.cfg.Repo.GetSyncPreferences()
	if err != nil {
		prefs = models.DefaultSyncPreferences()
	}

	e.emitProgress(models.SyncProgressEvent{
		Visible:  true,
		Phase:    "library",
		Title:    "Фаза 1 · Архивариус сверяет книжную полку и Библиотеку…",
		Detail:   fmt.Sprintf("Проверка очереди и списка книг (%s)", e.cfg.Transport.DisplayName()),
		Progress: 12,
	})

	// Step 0: Flush offline queue first so local changes reach remote storage before reconciliation.
	flushed, qErrs := e.flushQueueLocked(ctx)
	summary.QueueFlushed = flushed
	summary.Errors = append(summary.Errors, qErrs...)

	// Resolve effective .po folder: <BooksRoot>/.myreader_positions.
	var poFiles []transport.RemoteFile
	if e.syncMetadataEnabled() {
		poDir := e.booksRelPath(positionsSubfolderName)
		listCtx, listCancel := withOpTimeout(ctx, apiOpTimeout)
		files, err := e.listPositionsFolder(listCtx, poDir, false)
		listCancel()
		if err != nil {
			summary.Errors = append(summary.Errors, fmt.Sprintf("папка позиций (.po): %v", err))
			e.logEvent("warn", "library", "", fmt.Sprintf("Не удалось прочитать папку позиций (.po): %v", err))
		} else {
			poFiles = files
		}
	}

	poByBookLower, poByID := indexPoFiles(poFiles, e.remoteState, tID)

	// Phase 1: Library synchronization.
	booksRoot := e.effectiveBooksRoot()
	listCtx, listCancel := withOpTimeout(ctx, apiOpTimeout)
	remoteFiles, booksDirExists, err := e.listOrCreateDir(listCtx, booksRoot, e.syncBookFilesEnabled() && prefs.AutoUploadLocalBooks)
	listCancel()
	if err != nil {
		e.emitProgress(models.SyncProgressEvent{
			Visible:  true,
			Phase:    "error",
			Title:    "Ошибка сверки Библиотеки",
			Detail:   err.Error(),
			Progress: 100,
		})
		e.logEvent("error", "library", "", fmt.Sprintf("Ошибка чтения папки книг (%s): %v", e.cfg.Transport.DisplayName(), err))
		e.emitUpdated()
		return summary, err
	}

	var localBooks []models.Book
	if booksDirExists || e.syncBookFilesEnabled() {
		localBooks, err = e.cfg.Repo.ListBooks()
		if err != nil {
			return summary, err
		}

		var providerIDByPath map[string]string
		if tID == TransportGDriveLegacy && e.remoteState != nil {
			providerIDByPath = e.remoteState.ProviderIDMap(tID)
		}

		matches := ReconcileTransportBooks(localBooks, remoteFiles, providerIDByPath)
		type downloadItem struct {
			rf     transport.RemoteFile
			poFile transport.RemoteFile
			hasPo  bool
		}
		type remotePreview struct {
			idx    int
			poPath string
		}
		var remoteOnly []models.RemoteBook
		var remoteWithPo []remotePreview
		var toDownload []downloadItem
		var toUploadIDs []int64

		for _, m := range matches {
			switch m.MatchedBy {
			case MatchByDriveID, MatchByMD5, MatchByFilename:
				if m.RemoteFile != nil {
					e.remoteState.RecordRemoteFile(tID, *m.RemoteFile)
				}
				if m.NeedsLink && m.LocalBookID > 0 && m.RemoteFile != nil {
					if tID == TransportGDriveLegacy {
						ref := m.RemoteProviderID
						if ref == "" {
							ref = m.RemoteFile.Path
						}
						if err := e.cfg.Repo.UpdateBookDriveFileID(m.LocalBookID, ref); err == nil {
							summary.Linked++
						}
					} else {
						summary.Linked++
					}
				}
			case MatchByFilenameConflict:
				e.logEvent("warn", "library", m.LocalTitle, fmt.Sprintf("Конфликт версий по имени файла %q (разный MD5)", m.LocalFilename))
			case MatchLocalOnly:
				if e.syncBookFilesEnabled() && prefs.AutoUploadLocalBooks && m.LocalBookID > 0 {
					toUploadIDs = append(toUploadIDs, m.LocalBookID)
				}
			case MatchRemoteOnly:
				if m.RemoteFile == nil {
					continue
				}
				rf := *m.RemoteFile
				poFile, hasPo := poByBookLower[strings.ToLower(rf.Name)]
				shouldAutoDL := e.syncBookFilesEnabled() && e.cfg.ImportBook != nil && (prefs.AutoDownloadMode == "all" || (prefs.AutoDownloadMode == "po_only" && hasPo))
				if shouldAutoDL {
					toDownload = append(toDownload, downloadItem{rf: rf, poFile: poFile, hasPo: hasPo})
				} else {
					rb := models.RemoteBook{
						DriveFileID: e.remoteBookKey(tID, rf.Path),
						Name:        rf.Name,
						Size:        rf.Size,
						MD5Checksum: rf.MD5,
						ModifiedMs:  rf.ModTime.UnixMilli(),
					}
					if hasPo {
						rb.PoFileID = e.poRemoteRef(tID, poFile.Path)
						remoteWithPo = append(remoteWithPo, remotePreview{idx: len(remoteOnly), poPath: poFile.Path})
					}
					remoteOnly = append(remoteOnly, rb)
				}
			}
		}

		remoteBookCount := 0
		for _, rf := range remoteFiles {
			if !rf.IsDir && IsSupportedBookFile(rf.Name) {
				remoteBookCount++
			}
		}

		// Parallel upload of new local books when auto-upload is enabled.
		if len(toUploadIDs) > 0 && ctx.Err() == nil {
			totalUp := len(toUploadIDs)
			var upDone atomic.Int64
			var upMu sync.Mutex
			e.emitProgress(models.SyncProgressEvent{
				Visible:  true,
				Phase:    "library",
				Title:    "Фаза 1 · Выгрузка книг в Библиотеку…",
				Detail:   fmt.Sprintf("На диске: %d · Выгрузка 0 / %d…", remoteBookCount, totalUp),
				Progress: 20,
			})
			runWorkerPool(ctx, e.effectiveUploadWorkers(), totalUp, func(i int) {
				if ctx.Err() != nil {
					return
				}
				b, err := e.cfg.Repo.GetBookByID(toUploadIDs[i])
				if err != nil || b == nil || b.FilePath == "" {
					return
				}
				upCtx, upCancel := withOpTimeout(ctx, fileTransferTimeout)
				upErr := e.uploadLocalBookFile(upCtx, b)
				upCancel()

				done := int(upDone.Add(1))
				e.emitProgress(models.SyncProgressEvent{
					Visible:  true,
					Phase:    "library",
					Title:    "Фаза 1 · Выгрузка книг в Библиотеку…",
					Detail:   fmt.Sprintf("%d / %d · %s", done, totalUp, b.Title),
					Progress: 20 + done*15/maxInt(1, totalUp),
				})
				if upErr != nil {
					upMu.Lock()
					summary.Errors = append(summary.Errors, fmt.Sprintf("выгрузка %s: %v", b.Filename, upErr))
					upMu.Unlock()
					_ = e.cfg.Repo.EnqueueSyncTask("upload_book", b.ID, "", upErr.Error())
					e.logEvent("warn", "queue", b.Title, fmt.Sprintf("Книга поставлена в оффлайн-очередь на выгрузку: %v", upErr))
				} else {
					upMu.Lock()
					summary.Uploaded++
					upMu.Unlock()
					e.logEvent("upload", "upload", b.Title, fmt.Sprintf("Книга «%s» выгружена в Библиотеку", b.Filename))
				}
			})
		}

		// Fetch .po progress previews for cloud-only cards concurrently.
		if len(remoteWithPo) > 0 && ctx.Err() == nil {
			runWorkerPool(ctx, defaultPoWorkers, len(remoteWithPo), func(k int) {
				item := remoteWithPo[k]
				rb := &remoteOnly[item.idx]
				poCtx, poCancel := withOpTimeout(ctx, apiOpTimeout)
				rawPo, _, dlErr := transport.ReadAll(poCtx, e.cfg.Transport, item.poPath, maxPoBytes)
				poCancel()
				if dlErr == nil {
					if parsed, pErr := ParsePo(rawPo); pErr == nil {
						rb.PoTimestampMs = parsed.TimestampMs
						rb.PoPercent = parsed.Percent
					}
				}
			})
		}

		// Parallel download & import of missing books with incremental progress.
		if len(toDownload) > 0 {
			workers := e.effectiveDownloadWorkers()
			total := len(toDownload)
			var doneCount atomic.Int64
			var dlMu sync.Mutex
			e.emitProgress(models.SyncProgressEvent{
				Visible:  true,
				Phase:    "library",
				Title:    "Фаза 1 · Параллельная загрузка книг на полку…",
				Detail:   fmt.Sprintf("На диске: %d · Загрузка 0 / %d…", remoteBookCount, total),
				Progress: 35,
			})

			runWorkerPool(ctx, workers, total, func(idx int) {
				item := toDownload[idx]
				rf := item.rf
				if ctx.Err() != nil {
					dlMu.Lock()
					rb := models.RemoteBook{
						DriveFileID: e.remoteBookKey(tID, rf.Path),
						Name:        rf.Name,
						Size:        rf.Size,
						MD5Checksum: rf.MD5,
						ModifiedMs:  rf.ModTime.UnixMilli(),
					}
					if item.hasPo {
						rb.PoFileID = e.poRemoteRef(tID, item.poFile.Path)
					}
					remoteOnly = append(remoteOnly, rb)
					dlMu.Unlock()
					return
				}

				dlCtx, dlCancel := withOpTimeout(ctx, fileTransferTimeout)
				_, dlErr := e.downloadAndImportRemoteFile(dlCtx, rf)
				dlCancel()

				done := int(doneCount.Add(1))
				pct := 35 + done*37/maxInt(1, total)
				e.emitProgress(models.SyncProgressEvent{
					Visible:  true,
					Phase:    "library",
					Title:    "Фаза 1 · Параллельная загрузка книг на полку…",
					Detail:   fmt.Sprintf("%d / %d · %s", done, total, rf.Name),
					Progress: pct,
				})

				dlMu.Lock()
				if dlErr != nil {
					summary.Errors = append(summary.Errors, fmt.Sprintf("скачивание %s: %v", rf.Name, dlErr))
					e.logEvent("warn", "download", rf.Name, fmt.Sprintf("Не удалось скачать книгу: %v", dlErr))
					rb := models.RemoteBook{
						DriveFileID: e.remoteBookKey(tID, rf.Path),
						Name:        rf.Name,
						Size:        rf.Size,
						MD5Checksum: rf.MD5,
						ModifiedMs:  rf.ModTime.UnixMilli(),
					}
					if item.hasPo {
						rb.PoFileID = e.poRemoteRef(tID, item.poFile.Path)
					}
					remoteOnly = append(remoteOnly, rb)
				} else {
					summary.Downloaded++
				}
				dlMu.Unlock()

				if dlErr == nil && done%10 == 0 {
					e.emitUpdated()
				}
			})
		}

		if err := e.cfg.Repo.ReplaceRemoteBooks(remoteOnly); err != nil {
			summary.Errors = append(summary.Errors, fmt.Sprintf("кэш remote_books: %v", err))
		}
		summary.RemoteOnlyCount = len(remoteOnly)

		if e.cfg.BooksDir != "" && (e.syncMetadataEnabled() || e.syncBookFilesEnabled()) && ctx.Err() == nil {
			e.syncLibraryCatalog(ctx, remoteFiles, summary)
		}
	}

	// Phase 2: Position synchronization (.po) — strictly keep only the single latest active book's .po remotely.
	if e.syncMetadataEnabled() && ctx.Err() == nil {
		e.emitProgress(models.SyncProgressEvent{
			Visible:  true,
			Phase:    "positions",
			Title:    "Фаза 2 · Перенос закладок и позиций (.po)…",
			Detail:   "Поиск последней активной книги и сверка .po",
			Progress: 74,
		})

		localBooks, err := e.cfg.Repo.ListBooks()
		if err != nil {
			return summary, err
		}

		poRaw := make(map[string][]byte, len(poFiles))
		poParsed := make(map[string]PoPosition, len(poFiles))
		var poMu sync.Mutex

		if len(poFiles) > 0 {
			runWorkerPool(ctx, defaultPoWorkers, len(poFiles), func(idx int) {
				if ctx.Err() != nil {
					return
				}
				pf := poFiles[idx]
				opCtx, opCancel := withOpTimeout(ctx, apiOpTimeout)
				raw, _, dlErr := transport.ReadAll(opCtx, e.cfg.Transport, pf.Path, maxPoBytes)
				opCancel()
				if dlErr != nil {
					return
				}
				parsed, pErr := ParsePo(raw)
				if pErr != nil {
					return
				}
				poMu.Lock()
				poRaw[pf.Path] = raw
				poParsed[pf.Path] = parsed
				poMu.Unlock()
			})
		}

		var winnerTs int64
		var winnerPoFile *transport.RemoteFile
		var winnerBook *models.Book

		for i := range poFiles {
			pf := poFiles[i]
			parsed, ok := poParsed[pf.Path]
			if !ok {
				continue
			}
			if winnerPoFile == nil || parsed.TimestampMs > winnerTs {
				winnerTs = parsed.TimestampMs
				pfCopy := pf
				winnerPoFile = &pfCopy
				winnerBook = findBookForPoFile(pf, localBooks, e.remoteState, tID)
			}
		}

		for i := range localBooks {
			b := localBooks[i]
			pf, hasPo := findMatchingPoFile(b, poByID, poByBookLower)
			if !hasPo {
				if wasSynced, syncedAtMs, legacyOnly := e.wasPoSyncedRemotelyState(tID, b); wasSynced {
					if legacyOnly {
						if winnerPoFile == nil || b.SyncTimestampMs <= winnerTs {
							continue
						}
					} else if syncedAtMs == 0 || b.SyncTimestampMs <= syncedAtMs+2000 {
						// Previously synced .po was deleted remotely and book was not re-read since — do not resurrect it.
						continue
					}
				}
			}
			if hasReadingProgress(b) && b.SyncTimestampMs > winnerTs {
				winnerTs = b.SyncTimestampMs
				winnerBook = &localBooks[i]
				if hasPo {
					pfCopy := pf
					winnerPoFile = &pfCopy
				} else {
					winnerPoFile = nil
				}
			}
		}

		keepPoPath := ""
		var winnerBookID int64

		if winnerBook != nil {
			winnerBookID = winnerBook.ID
			if winnerPoFile != nil {
				keepPoPath = winnerPoFile.Path
				opCtx, opCancel := withOpTimeout(ctx, apiOpTimeout)
				pulled, pushed, rErr := e.reconcileBookPo(opCtx, winnerBook, *winnerPoFile)
				opCancel()
				if rErr != nil {
					if winnerBook.SyncTimestampMs > 0 && hasReadingProgress(*winnerBook) && isLikelyPushError(rErr) {
						_ = e.cfg.Repo.EnqueueSyncTask("push_po", winnerBook.ID, "", rErr.Error())
					}
					summary.Errors = append(summary.Errors, fmt.Sprintf("%s: %v", winnerBook.Title, rErr))
					e.logEvent("warn", "position", winnerBook.Title, fmt.Sprintf("Ошибка сверки .po: %v", rErr))
				} else {
					if pulled {
						summary.PositionsPulled++
					}
					if pushed {
						summary.PositionsPushed++
					}
				}
			} else if winnerBook.SyncTimestampMs > 0 && hasReadingProgress(*winnerBook) {
				opCtx, opCancel := withOpTimeout(ctx, apiOpTimeout)
				created, cErr := e.createRemotePoResult(opCtx, winnerBook)
				opCancel()
				if cErr != nil {
					summary.Errors = append(summary.Errors, fmt.Sprintf("создание .po %s: %v", winnerBook.Title, cErr))
					_ = e.cfg.Repo.EnqueueSyncTask("push_po", winnerBook.ID, "", cErr.Error())
					e.logEvent("warn", "queue", winnerBook.Title, fmt.Sprintf("Закладка поставлена в оффлайн-очередь: %v", cErr))
				} else if created != nil {
					keepPoPath = created.Path
					summary.PositionsPushed++
				}
			}
		} else if winnerPoFile != nil {
			keepPoPath = winnerPoFile.Path
		}

		if keepPoPath != "" {
			e.pruneOtherRemotePoFiles(ctx, poFiles, keepPoPath, poRaw)
		}
		e.clearOtherBooksSyncState(tID, winnerBookID, localBooks)

		e.emitProgress(models.SyncProgressEvent{
			Visible:  true,
			Phase:    "positions",
			Title:    "Фаза 2 · Перенос закладок и позиций (.po)…",
			Detail:   fmt.Sprintf("Проверено книг: %d / %d", len(localBooks), len(localBooks)),
			Progress: 94,
		})
	}

	// Phase 3: Event-driven quotes, bookmarks, and tags sync via Books/.myreader_quotes/
	if e.syncMetadataEnabled() && ctx.Err() == nil {
		qPulled, qPushed, qErrs := e.syncQuotesLocked(ctx)
		summary.QuotesPulled = qPulled
		summary.QuotesPushed = qPushed
		summary.Errors = append(summary.Errors, qErrs...)
		if qPulled > 0 {
			e.emitQuotesUpdated()
		}
	}

	// Phase 4: English-in-Context layers & vocabulary sync via Books/.myreader_layers/ & Books/.myreader_vocab/
	if (e.syncMetadataEnabled() || e.syncBookFilesEnabled()) && ctx.Err() == nil {
		langRes := e.syncLanguageLocked(ctx)
		summary.LayersPulled = langRes.LayersPulled
		summary.LayersPushed = langRes.LayersPushed
		summary.VocabPulled = langRes.VocabPulled
		summary.VocabPushed = langRes.VocabPushed
		summary.Errors = append(summary.Errors, langRes.Errors...)
	}

	if q, err := e.cfg.Repo.ListSyncQueue(); err == nil {
		summary.QueueRemaining = len(q)
	}
	if qq, err := e.cfg.Repo.ListQuoteSyncQueue(); err == nil {
		summary.QueueRemaining += len(qq)
	}
	if vq, err := e.cfg.Repo.ListPendingVocabSyncQueue(); err == nil {
		summary.QueueRemaining += len(vq)
	}
	summary.FinishedAtMs = time.Now().UnixMilli()

	if trigger != "" && (summary.Downloaded > 0 || summary.Uploaded > 0 || summary.PositionsPulled > 0 || summary.PositionsPushed > 0 || summary.QuotesPulled > 0 || summary.QuotesPushed > 0 || summary.LayersPulled > 0 || summary.LayersPushed > 0 || summary.VocabPulled > 0 || summary.VocabPushed > 0 || summary.QueueFlushed > 0) {
		e.logEvent("info", "sync", "", fmt.Sprintf(
			"Синхронизация (%s): ↓%d книг, ↑%d книг, ↙%d поз., ↗%d поз., ❝↙%d ↗%d, EN ↙%d/%d ↗%d/%d",
			trigger, summary.Downloaded, summary.Uploaded, summary.PositionsPulled, summary.PositionsPushed, summary.QuotesPulled, summary.QuotesPushed,
			summary.LayersPulled, summary.VocabPulled, summary.LayersPushed, summary.VocabPushed,
		))
	}

	doneTitle := "Архив сверен · Книжная полка и Библиотека совпадают"
	if summary.QueueRemaining > 0 || len(summary.Errors) > 0 {
		doneTitle = "Архив сверен с замечаниями"
	}
	e.emitProgress(models.SyncProgressEvent{
		Visible:  true,
		Phase:    "done",
		Title:    doneTitle,
		Detail:   formatSummaryDetail(summary),
		Progress: 100,
	})
	e.emitUpdated()
	return summary, nil
}

// SyncBookOnOpen performs a fast .po check for a single book before opening it in the reader.
func (e *Engine) SyncBookOnOpen(ctx context.Context, bookID int64) (bool, *models.Book, error) {
	if e.cfg.Transport == nil || e.cfg.Repo == nil {
		return false, nil, nil
	}
	if !e.isConnected() || !e.syncMetadataEnabled() {
		return false, nil, nil
	}

	book, err := e.cfg.Repo.GetBookByID(bookID)
	if err != nil {
		return false, nil, err
	}

	poDir := e.booksRelPath(positionsSubfolderName)
	poFiles, err := e.listPositionsFolder(ctx, poDir, false)
	if err != nil || len(poFiles) == 0 {
		return false, book, err
	}
	poByBookLower, poByID := indexPoFiles(poFiles, e.remoteState, e.cfg.Transport.ID())
	poFile, ok := findMatchingPoFile(*book, poByID, poByBookLower)
	if !ok {
		return false, book, nil
	}

	pulled, _, err := e.reconcileBookPo(ctx, book, poFile)
	if err != nil {
		return false, book, err
	}
	if pulled {
		updated, gErr := e.cfg.Repo.GetBookByID(bookID)
		if gErr == nil {
			e.emitUpdated()
			return true, updated, nil
		}
	}
	return pulled, book, nil
}

// SyncBookOnClose pushes the book's latest reading position (.po) on close,
// falling back to the offline sync_queue if the transport is unreachable.
func (e *Engine) SyncBookOnClose(ctx context.Context, bookID int64) error {
	if e.cfg.Transport == nil || e.cfg.Repo == nil {
		return nil
	}
	if !e.isConnected() {
		return nil
	}

	book, err := e.cfg.Repo.GetBookByID(bookID)
	if err != nil {
		return err
	}
	prefs, err := e.cfg.Repo.GetSyncPreferences()
	if err != nil {
		prefs = models.DefaultSyncPreferences()
	}
	tID := e.cfg.Transport.ID()

	if !e.mu.TryLock() {
		// Mass sync is currently running: queue local changes immediately without blocking UI.
		if e.syncBookFilesEnabled() && !e.isBookLinkedOnTransport(tID, *book) && prefs.AutoUploadLocalBooks && book.FilePath != "" {
			_ = e.cfg.Repo.EnqueueSyncTask("upload_book", book.ID, "", "отложено до завершения активной синхронизации")
		}
		if e.syncMetadataEnabled() && hasReadingProgress(*book) {
			_ = e.cfg.Repo.EnqueueSyncTask("push_po", book.ID, "", "отложено до завершения активной синхронизации")
		}
		e.emitUpdated()
		return nil
	}
	defer e.mu.Unlock()

	// Ensure book exists remotely if auto-upload is enabled and not linked yet.
	if e.syncBookFilesEnabled() && !e.isBookLinkedOnTransport(tID, *book) && prefs.AutoUploadLocalBooks && book.FilePath != "" {
		if upErr := e.uploadLocalBookWithDedup(ctx, book); upErr != nil {
			_ = e.cfg.Repo.EnqueueSyncTask("upload_book", book.ID, "", upErr.Error())
			e.logEvent("warn", "queue", book.Title, fmt.Sprintf("Выгрузка книги отложена в очередь: %v", upErr))
		}
	}

	var pushErr error
	if e.syncMetadataEnabled() && hasReadingProgress(*book) {
		if err := e.pushBookPosition(ctx, book); err != nil {
			_ = e.cfg.Repo.EnqueueSyncTask("push_po", book.ID, "", err.Error())
			e.logEvent("warn", "queue", book.Title, fmt.Sprintf("Позиция сохранена в оффлайн-очередь: %v", err))
			pushErr = err
		}
	}

	if e.syncMetadataEnabled() && ctx.Err() == nil {
		qPulled, _, qErrs := e.syncQuotesLocked(ctx)
		if qPulled > 0 {
			e.emitQuotesUpdated()
		}
		if pushErr == nil && len(qErrs) > 0 {
			pushErr = errors.New(strings.Join(qErrs, "; "))
		}
		langRes := e.syncLanguageLocked(ctx)
		if pushErr == nil && len(langRes.Errors) > 0 {
			pushErr = errors.New(strings.Join(langRes.Errors, "; "))
		}
	}

	e.emitUpdated()
	return pushErr
}

// DownloadRemoteBook downloads a cloud-only book into data/books/, imports it into SQLite,
// removes it from remote_books, and immediately pulls its .po reading position if present.
func (e *Engine) DownloadRemoteBook(ctx context.Context, remoteKey string) (*models.Book, error) {
	if e.cfg.Transport == nil || e.cfg.Repo == nil || e.cfg.ImportBook == nil {
		return nil, errors.New("сервис загрузки не инициализирован")
	}
	if !e.isConnected() {
		return nil, fmt.Errorf("%w: транспорт синхронизации не подключён", transport.ErrUnauthorized)
	}

	e.emitProgress(models.SyncProgressEvent{
		Visible:  true,
		Phase:    "library",
		Title:    "Загрузка книги из Библиотеки…",
		Detail:   "Перенос тома на книжную полку",
		Progress: 45,
	})

	tID := e.cfg.Transport.ID()
	target, err := e.resolveRemoteBookFile(ctx, tID, remoteKey)
	if err != nil {
		e.emitProgress(models.SyncProgressEvent{
			Visible:  true,
			Phase:    "error",
			Title:    "Ошибка загрузки книги",
			Detail:   err.Error(),
			Progress: 100,
		})
		return nil, err
	}

	book, err := e.downloadAndImportRemoteFile(ctx, *target)
	if err != nil {
		e.emitProgress(models.SyncProgressEvent{
			Visible:  true,
			Phase:    "error",
			Title:    "Ошибка загрузки книги",
			Detail:   err.Error(),
			Progress: 100,
		})
		return nil, err
	}
	_ = e.cfg.Repo.DeleteRemoteBook(remoteKey)

	if e.syncMetadataEnabled() {
		e.emitProgress(models.SyncProgressEvent{
			Visible:  true,
			Phase:    "positions",
			Title:    "Проверка закладки (.po)…",
			Detail:   book.Title,
			Progress: 85,
		})
		if _, updated, sErr := e.SyncBookOnOpen(ctx, book.ID); sErr == nil && updated != nil {
			book = updated
		}
	}

	e.emitProgress(models.SyncProgressEvent{
		Visible:  true,
		Phase:    "done",
		Title:    "Том добавлен на книжную полку",
		Detail:   book.Title,
		Progress: 100,
	})
	e.emitUpdated()
	return book, nil
}

func (e *Engine) resolveRemoteBookFile(ctx context.Context, tID, remoteKey string) (*transport.RemoteFile, error) {
	key := strings.TrimSpace(remoteKey)
	if key == "" {
		return nil, fmt.Errorf("%w: пустой идентификатор удалённой книги", transport.ErrNotFound)
	}

	// If key is a legacy provider_id stored in remote_state, resolve its relative path first.
	if resolvedPath, ok := e.remoteState.ResolvePathByProviderID(tID, key); ok {
		if info, err := e.cfg.Transport.Stat(ctx, resolvedPath); err == nil && !info.IsDir {
			return &info, nil
		}
	}

	// Try direct Stat as a transport relative path.
	if info, err := e.cfg.Transport.Stat(ctx, key); err == nil && !info.IsDir {
		return &info, nil
	}

	// Fallback: check cached remote_books name inside BooksRoot.
	if rbs, rErr := e.cfg.Repo.ListRemoteBooks(); rErr == nil {
		for _, rb := range rbs {
			if rb.DriveFileID == key && strings.TrimSpace(rb.Name) != "" {
				candPath := e.booksRelPath(rb.Name)
				if info, sErr := e.cfg.Transport.Stat(ctx, candPath); sErr == nil && !info.IsDir {
					return &info, nil
				}
			}
		}
	}

	// Final scan over BooksRoot.
	items, err := e.cfg.Transport.List(ctx, e.effectiveBooksRoot())
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].IsDir {
			continue
		}
		if items[i].Path == key || strings.EqualFold(items[i].Name, key) {
			cp := items[i]
			return &cp, nil
		}
		if pid, ok := e.remoteState.GetProviderID(tID, items[i].Path); ok && pid == key {
			cp := items[i]
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("%w: книга %s не найдена на удалённом хранилище", transport.ErrNotFound, key)
}

// UploadLocalBook uploads a single local book to the configured remote Books root
// with MD5/filename deduplication.
func (e *Engine) UploadLocalBook(ctx context.Context, bookID int64) error {
	if e.cfg.Transport == nil || e.cfg.Repo == nil {
		return errors.New("сервис выгрузки не инициализирован")
	}
	if !e.isConnected() {
		return fmt.Errorf("%w: транспорт синхронизации не подключён", transport.ErrUnauthorized)
	}
	if !e.syncBookFilesEnabled() {
		return errors.New("синхронизация файлов книг отключена в настройках")
	}
	book, err := e.cfg.Repo.GetBookByID(bookID)
	if err != nil {
		return err
	}
	if err := e.uploadLocalBookWithDedup(ctx, book); err != nil {
		return err
	}
	e.emitUpdated()
	return nil
}

func (e *Engine) flushQueueLocked(ctx context.Context) (int, []string) {
	items, err := e.cfg.Repo.ListSyncQueue()
	if err != nil || len(items) == 0 {
		return 0, nil
	}

	var cachedBooksFiles []transport.RemoteFile
	booksListed := false
	var cachedPoFiles []transport.RemoteFile
	poListed := false

	flushed := 0
	var errs []string
	total := len(items)
	for idx, item := range items {
		if ctx.Err() != nil {
			break
		}
		book, bErr := e.cfg.Repo.GetBookByID(item.BookID)
		if bErr != nil {
			_ = e.cfg.Repo.DeleteSyncQueueItem(item.ID)
			continue
		}
		e.emitProgress(models.SyncProgressEvent{
			Visible:  true,
			Phase:    "library",
			Title:    "Фаза 1 · Разбор оффлайн-очереди…",
			Detail:   fmt.Sprintf("%d / %d · %s", idx+1, total, book.Title),
			Progress: 13 + idx*7/maxInt(1, total),
		})

		var runErr error
		switch item.Action {
		case "upload_book":
			if !e.syncBookFilesEnabled() {
				continue
			}
			if !booksListed {
				listCtx, cancel := withOpTimeout(ctx, apiOpTimeout)
				files, _, lErr := e.listOrCreateDir(listCtx, e.effectiveBooksRoot(), true)
				cancel()
				if lErr != nil {
					runErr = lErr
					break
				}
				cachedBooksFiles = files
				booksListed = true
			}
			opCtx, cancel := withOpTimeout(ctx, fileTransferTimeout)
			uploadedNew, upErr := e.uploadLocalBookWithListedDedup(opCtx, book, cachedBooksFiles)
			cancel()
			runErr = upErr
			if upErr == nil && uploadedNew != nil {
				cachedBooksFiles = append(cachedBooksFiles, *uploadedNew)
			}
		case "push_po":
			if !e.syncMetadataEnabled() {
				continue
			}
			if !poListed {
				listCtx, cancel := withOpTimeout(ctx, apiOpTimeout)
				poFiles, pErr := e.listPositionsFolder(listCtx, e.booksRelPath(positionsSubfolderName), true)
				cancel()
				if pErr != nil {
					runErr = pErr
					break
				}
				cachedPoFiles = poFiles
				poListed = true
			}
			opCtx, cancel := withOpTimeout(ctx, apiOpTimeout)
			createdPo, pErr := e.pushBookPositionWithListed(opCtx, cachedPoFiles, book)
			cancel()
			runErr = pErr
			if pErr == nil && createdPo != nil {
				cachedPoFiles = append(cachedPoFiles, *createdPo)
			}
		default:
			_ = e.cfg.Repo.DeleteSyncQueueItem(item.ID)
			continue
		}

		if runErr != nil {
			_ = e.cfg.Repo.UpdateSyncQueueFailure(item.ID, runErr.Error())
			errs = append(errs, fmt.Sprintf("очередь (%s %s): %v", item.Action, book.Title, runErr))
		} else {
			_ = e.cfg.Repo.DeleteSyncQueueItem(item.ID)
			flushed++
			e.logEvent("info", "queue", book.Title, fmt.Sprintf("Выполнена отложенная задача (%s)", item.Action))
		}
	}
	return flushed, errs
}

func (e *Engine) listPositionsFolder(ctx context.Context, poDir string, createIfMissing bool) ([]transport.RemoteFile, error) {
	children, dirExists, err := e.listOrCreateDir(ctx, poDir, createIfMissing)
	if err != nil || !dirExists {
		return nil, err
	}
	var poFiles []transport.RemoteFile
	for _, ch := range children {
		if !ch.IsDir && IsMoonPoFile(ch.Name) {
			poFiles = append(poFiles, ch)
		}
	}
	return poFiles, nil
}

func (e *Engine) reconcileBookPo(ctx context.Context, book *models.Book, poFile transport.RemoteFile) (pulled bool, pushed bool, err error) {
	rawPo, _, err := transport.ReadAll(ctx, e.cfg.Transport, poFile.Path, maxPoBytes)
	if err != nil {
		return false, false, err
	}
	po, err := ParsePo(rawPo)
	if err != nil {
		return false, false, err
	}

	tID := e.cfg.Transport.ID()
	poRef := e.poRemoteRef(tID, poFile.Path)

	if po.TimestampMs > book.SyncTimestampMs {
		if err := ctx.Err(); err != nil {
			return false, false, err
		}
		if latest, gErr := e.cfg.Repo.GetBookByID(book.ID); gErr == nil && latest != nil {
			if latest.SyncTimestampMs > book.SyncTimestampMs || latest.ChapterIdx != book.ChapterIdx || latest.CharOffset != book.CharOffset {
				return false, false, nil
			}
		}
		e.backupPoLocally(book.Filename, rawPo, "pull")

		var chapters []models.ChapterSummary
		var totalChars int
		if e.cfg.LoadChapters != nil {
			chapters, totalChars, _ = e.cfg.LoadChapters(book.ID)
		}
		resolved := ResolvePoPosition(po, chapters, totalChars)

		if err := e.cfg.Repo.ApplySyncedProgress(
			book.ID,
			resolved.ChapterIdx,
			resolved.CharOffset,
			resolved.ProgressPercent,
			"",
			po.TimestampMs,
			poRef,
			po.SplitIndex,
			"moon_sync",
		); err != nil {
			return false, false, err
		}
		e.remoteState.RecordRemoteFile(tID, poFile)

		msg := fmt.Sprintf("Позиция из облака (.po): гл. %d, %.1f%%", resolved.ChapterIdx+1, resolved.ProgressPercent)
		if resolved.UsedPercentFallback {
			msg += fmt.Sprintf(" (сверка по %%, расхождение %.1f%% > 3%%)", resolved.DivergencePercent)
		}
		e.logEvent("info", "position", book.Title, msg)
		return true, false, nil
	}

	if book.SyncTimestampMs > po.TimestampMs && hasReadingProgress(*book) {
		e.backupPoLocally(book.Filename, rawPo, "before_push")
		payload := FormatPo(PoPosition{
			TimestampMs: book.SyncTimestampMs,
			Chapter:     book.ChapterIdx,
			SplitIndex:  po.SplitIndex,
			CharOffset:  book.CharOffset,
			Percent:     book.ProgressPercent,
		})
		upFile, err := transport.PutBytes(ctx, e.cfg.Transport, poFile.Path, payload, transport.PutOptions{})
		if err != nil {
			return false, false, err
		}
		e.remoteState.RecordRemoteFile(tID, upFile)
		poRef = e.poRemoteRef(tID, upFile.Path)
		_ = e.cfg.Repo.UpdateBookPoMeta(book.ID, poRef, po.SplitIndex)
		e.logEvent("info", "position", book.Title, fmt.Sprintf("Обновлён .po (%s): гл. %d, %.1f%%", e.cfg.Transport.DisplayName(), book.ChapterIdx+1, book.ProgressPercent))
		return false, true, nil
	}

	e.remoteState.RecordRemoteFile(tID, poFile)
	if book.PoFileID != poRef || book.PoSplitIdx != po.SplitIndex {
		_ = e.cfg.Repo.UpdateBookPoMeta(book.ID, poRef, po.SplitIndex)
	}
	if po.TimestampMs > 0 && po.TimestampMs > book.LastOpenedAt {
		_ = e.cfg.Repo.ApplySyncedProgress(
			book.ID,
			book.ChapterIdx,
			book.CharOffset,
			book.ProgressPercent,
			book.TextAnchor,
			po.TimestampMs,
			poRef,
			po.SplitIndex,
			"moon_sync",
		)
	}
	return false, false, nil
}

func (e *Engine) pushBookPosition(ctx context.Context, book *models.Book) error {
	poDir := e.booksRelPath(positionsSubfolderName)
	poFiles, err := e.listPositionsFolder(ctx, poDir, true)
	if err != nil {
		return err
	}
	_, err = e.pushBookPositionWithListed(ctx, poFiles, book)
	return err
}

func (e *Engine) pushBookPositionWithListed(ctx context.Context, poFiles []transport.RemoteFile, book *models.Book) (*transport.RemoteFile, error) {
	tID := e.cfg.Transport.ID()
	poByBookLower, poByID := indexPoFiles(poFiles, e.remoteState, tID)
	if poFile, ok := findMatchingPoFile(*book, poByID, poByBookLower); ok {
		if rawPo, _, dlErr := transport.ReadAll(ctx, e.cfg.Transport, poFile.Path, maxPoBytes); dlErr == nil {
			e.backupPoLocally(book.Filename, rawPo, "before_push")
			if parsed, pErr := ParsePo(rawPo); pErr == nil && book.PoSplitIdx == 0 {
				book.PoSplitIdx = parsed.SplitIndex
			}
		}
		ts := book.SyncTimestampMs
		if ts <= 0 {
			ts = time.Now().UnixMilli()
		}
		payload := FormatPo(PoPosition{
			TimestampMs: ts,
			Chapter:     book.ChapterIdx,
			SplitIndex:  book.PoSplitIdx,
			CharOffset:  book.CharOffset,
			Percent:     book.ProgressPercent,
		})
		upFile, err := transport.PutBytes(ctx, e.cfg.Transport, poFile.Path, payload, transport.PutOptions{})
		if err != nil {
			return nil, err
		}
		e.remoteState.RecordRemoteFile(tID, upFile)
		poRef := e.poRemoteRef(tID, upFile.Path)
		_ = e.cfg.Repo.UpdateBookPoMeta(book.ID, poRef, book.PoSplitIdx)
		e.logEvent("info", "position", book.Title, fmt.Sprintf("Позиция отправлена в .po: гл. %d, %.1f%%", book.ChapterIdx+1, book.ProgressPercent))
		e.pruneOtherRemotePoFiles(ctx, poFiles, upFile.Path, nil)
		e.clearOtherBooksSyncState(tID, book.ID, nil)
		return nil, nil
	}
	created, err := e.createRemotePoResult(ctx, book)
	if err == nil && created != nil {
		e.pruneOtherRemotePoFiles(ctx, poFiles, created.Path, nil)
		e.clearOtherBooksSyncState(tID, book.ID, nil)
	}
	return created, err
}

func (e *Engine) pruneOtherRemotePoFiles(ctx context.Context, poFiles []transport.RemoteFile, keepPoPath string, rawCache map[string][]byte) {
	if len(poFiles) == 0 || keepPoPath == "" {
		return
	}
	tID := e.cfg.Transport.ID()
	keepKey := transport.PathKey(keepPoPath)
	for _, pf := range poFiles {
		if ctx.Err() != nil {
			break
		}
		if pf.Path == "" || transport.PathKey(pf.Path) == keepKey {
			continue
		}
		bookName := strings.TrimSuffix(pf.Name, ".po")
		if rawCache != nil {
			if raw, exists := rawCache[pf.Path]; exists && len(raw) > 0 {
				e.backupPoLocally(bookName, raw, "prune")
			}
		} else {
			dlCtx, dlCancel := withOpTimeout(ctx, 15*time.Second)
			if raw, _, dlErr := transport.ReadAll(dlCtx, e.cfg.Transport, pf.Path, maxPoBytes); dlErr == nil && len(raw) > 0 {
				e.backupPoLocally(bookName, raw, "prune")
			}
			dlCancel()
		}
		delCtx, delCancel := withOpTimeout(ctx, apiOpTimeout)
		delErr := e.cfg.Transport.Delete(delCtx, pf.Path)
		delCancel()
		if delErr == nil {
			e.remoteState.Remove(tID, pf.Path)
			e.logEvent("info", "position", pf.Name, "Удалён устаревший .po (оставлена только последняя читаемая книга)")
		} else {
			e.logEvent("warn", "position", pf.Name, fmt.Sprintf("Не удалось удалить устаревший .po: %v", delErr))
		}
	}
}

func (e *Engine) clearOtherBooksSyncState(tID string, keepBookID int64, books []models.Book) {
	if e.cfg.Repo == nil {
		return
	}
	if books == nil {
		var err error
		books, err = e.cfg.Repo.ListBooks()
		if err != nil {
			return
		}
	}
	for _, b := range books {
		if b.ID == keepBookID {
			continue
		}
		if poName := PoFilenameForBook(b.Filename); poName != "" {
			e.remoteState.Remove(tID, e.booksRelPath(positionsSubfolderName, poName))
		}
		if b.PoFileID != "" || b.SyncTimestampMs > 0 {
			_ = e.cfg.Repo.ClearBookSyncPoState(b.ID)
		}
	}
}

func (e *Engine) wasPoSyncedRemotelyState(tID string, b models.Book) (wasSynced bool, syncedAtMs int64, legacyOnly bool) {
	if poName := PoFilenameForBook(b.Filename); poName != "" {
		if tsMs, ok := e.remoteState.GetSyncedAtMs(tID, e.booksRelPath(positionsSubfolderName, poName)); ok {
			return true, tsMs, false
		}
	}
	if tID == TransportGDriveLegacy && strings.TrimSpace(b.PoFileID) != "" {
		return true, 0, true
	}
	return false, 0, false
}

func findBookForPoFile(pf transport.RemoteFile, books []models.Book, rs *RemoteStateStore, tID string) *models.Book {
	pfKey := transport.PathKey(pf.Path)
	pid := ""
	if rs != nil {
		pid, _ = rs.GetProviderID(tID, pf.Path)
	}
	for i := range books {
		if books[i].PoFileID == "" {
			continue
		}
		if transport.PathKey(books[i].PoFileID) == pfKey || (pid != "" && books[i].PoFileID == pid) {
			return &books[i]
		}
	}
	targetLower := strings.ToLower(strings.TrimSpace(pf.Name))
	if targetLower == "" {
		return nil
	}
	for i := range books {
		if books[i].Filename != "" && strings.ToLower(PoFilenameForBook(books[i].Filename)) == targetLower {
			return &books[i]
		}
	}
	return nil
}

func (e *Engine) createRemotePoResult(ctx context.Context, book *models.Book) (*transport.RemoteFile, error) {
	poName := PoFilenameForBook(book.Filename)
	if poName == "" {
		return nil, errors.New("пустое имя файла книги для .po")
	}
	poDir := e.booksRelPath(positionsSubfolderName)
	if err := e.cfg.Transport.EnsureDir(ctx, poDir); err != nil {
		return nil, err
	}
	ts := book.SyncTimestampMs
	if ts <= 0 {
		ts = time.Now().UnixMilli()
	}
	payload := FormatPo(PoPosition{
		TimestampMs: ts,
		Chapter:     book.ChapterIdx,
		SplitIndex:  book.PoSplitIdx,
		CharOffset:  book.CharOffset,
		Percent:     book.ProgressPercent,
	})
	poPath := e.booksRelPath(positionsSubfolderName, poName)
	created, err := transport.PutBytes(ctx, e.cfg.Transport, poPath, payload, transport.PutOptions{})
	if err != nil {
		return nil, err
	}
	tID := e.cfg.Transport.ID()
	e.remoteState.RecordRemoteFile(tID, created)
	poRef := e.poRemoteRef(tID, created.Path)
	_ = e.cfg.Repo.UpdateBookPoMeta(book.ID, poRef, book.PoSplitIdx)
	e.logEvent("info", "position", book.Title, fmt.Sprintf("Создан .po (%s): гл. %d, %.1f%%", e.cfg.Transport.DisplayName(), book.ChapterIdx+1, book.ProgressPercent))
	return &created, nil
}

func (e *Engine) downloadAndImportRemoteFile(ctx context.Context, rf transport.RemoteFile) (*models.Book, error) {
	if e.cfg.ImportBook == nil {
		return nil, errors.New("ImportBook callback is not configured")
	}
	dlDir := filepath.Join(e.cfg.BooksDir, ".sync_tmp")
	if err := os.MkdirAll(dlDir, 0o755); err != nil {
		return nil, err
	}
	safeName := filepath.Base(strings.TrimSpace(rf.Name))
	if safeName == "" || safeName == "." {
		safeName = filepath.Base(strings.TrimSpace(rf.Path))
	}
	if safeName == "" || safeName == "." {
		safeName = "book.fb2.zip"
	}
	workerDir := filepath.Join(dlDir, sanitizeFilename(rf.Path))
	if err := os.MkdirAll(workerDir, 0o755); err != nil {
		return nil, err
	}
	defer os.RemoveAll(workerDir)
	tmpPath := filepath.Join(workerDir, safeName)

	rc, info, err := e.cfg.Transport.Open(ctx, rf.Path)
	if err != nil {
		return nil, err
	}
	outFile, err := os.Create(tmpPath)
	if err != nil {
		_ = rc.Close()
		return nil, err
	}
	_, copyErr := io.Copy(outFile, rc)
	closeOutErr := outFile.Close()
	_ = rc.Close()
	if copyErr != nil {
		return nil, copyErr
	}
	if closeOutErr != nil {
		return nil, closeOutErr
	}

	book, err := e.cfg.ImportBook(tmpPath)
	if err != nil {
		return nil, err
	}

	tID := e.cfg.Transport.ID()
	if info.Path == "" {
		info = rf
	}
	e.remoteState.RecordRemoteFile(tID, info)

	if tID == TransportGDriveLegacy {
		ref := e.remoteBookKey(tID, info.Path)
		if ref != "" && book.DriveFileID != ref {
			_ = e.cfg.Repo.UpdateBookDriveFileID(book.ID, ref)
			book.DriveFileID = ref
		}
	}
	_, _ = e.cfg.Repo.RelinkOrphanBookLayers()
	e.logEvent("info", "download", book.Title, fmt.Sprintf("Скачана (%s): %s", e.cfg.Transport.DisplayName(), safeName))
	return book, nil
}

func (e *Engine) uploadLocalBookFile(ctx context.Context, book *models.Book) error {
	_, err := e.uploadLocalBookFileResult(ctx, book)
	return err
}

func (e *Engine) uploadLocalBookFileResult(ctx context.Context, book *models.Book) (*transport.RemoteFile, error) {
	remoteName := strings.TrimSpace(book.Filename)
	if remoteName == "" {
		remoteName = filepath.Base(book.FilePath)
	}
	if booksRoot := e.effectiveBooksRoot(); booksRoot != "" {
		if err := e.cfg.Transport.EnsureDir(ctx, booksRoot); err != nil {
			return nil, err
		}
	}
	targetPath := e.booksRelPath(remoteName)
	uploaded, err := transport.PutFile(ctx, e.cfg.Transport, targetPath, book.FilePath, transport.PutOptions{})
	if err != nil {
		return nil, err
	}
	tID := e.cfg.Transport.ID()
	e.remoteState.RecordRemoteFile(tID, uploaded)
	if tID == TransportGDriveLegacy {
		ref := e.remoteBookKey(tID, uploaded.Path)
		if ref != "" {
			_ = e.cfg.Repo.UpdateBookDriveFileID(book.ID, ref)
			book.DriveFileID = ref
		}
	}
	return &uploaded, nil
}

func (e *Engine) uploadLocalBookWithDedup(ctx context.Context, book *models.Book) error {
	remoteFiles, _, err := e.listOrCreateDir(ctx, e.effectiveBooksRoot(), true)
	if err != nil {
		remoteFiles = nil
	}
	_, err = e.uploadLocalBookWithListedDedup(ctx, book, remoteFiles)
	return err
}

func (e *Engine) uploadLocalBookWithListedDedup(ctx context.Context, book *models.Book, remoteFiles []transport.RemoteFile) (*transport.RemoteFile, error) {
	tID := e.cfg.Transport.ID()
	for _, rf := range remoteFiles {
		if rf.IsDir {
			continue
		}
		if tID == TransportGDriveLegacy && book.DriveFileID != "" {
			if pid, ok := e.remoteState.GetProviderID(tID, rf.Path); ok && pid == book.DriveFileID {
				e.remoteState.RecordRemoteFile(tID, rf)
				return nil, nil
			}
		}
		if book.FileMD5 != "" && rf.MD5 != "" && strings.EqualFold(book.FileMD5, rf.MD5) {
			e.remoteState.RecordRemoteFile(tID, rf)
			if tID == TransportGDriveLegacy {
				ref := e.remoteBookKey(tID, rf.Path)
				_ = e.cfg.Repo.UpdateBookDriveFileID(book.ID, ref)
				book.DriveFileID = ref
			}
			return nil, nil
		}
		if strings.EqualFold(rf.Name, book.Filename) {
			e.remoteState.RecordRemoteFile(tID, rf)
			if tID == TransportGDriveLegacy {
				ref := e.remoteBookKey(tID, rf.Path)
				_ = e.cfg.Repo.UpdateBookDriveFileID(book.ID, ref)
				book.DriveFileID = ref
			}
			return nil, nil
		}
	}
	uploaded, err := e.uploadLocalBookFileResult(ctx, book)
	if err != nil {
		return nil, err
	}
	e.logEvent("info", "upload", book.Title, fmt.Sprintf("Выгружена (%s): %s", e.cfg.Transport.DisplayName(), book.Filename))
	return uploaded, nil
}

func (e *Engine) isBookLinkedOnTransport(tID string, b models.Book) bool {
	if tID == TransportGDriveLegacy && strings.TrimSpace(b.DriveFileID) != "" {
		return true
	}
	name := strings.TrimSpace(b.Filename)
	if name == "" && strings.TrimSpace(b.FilePath) != "" {
		name = filepath.Base(b.FilePath)
	}
	if name == "" {
		return false
	}
	return e.remoteState.Has(tID, e.booksRelPath(name))
}

func (e *Engine) remoteBookKey(tID, relPath string) string {
	if tID == TransportGDriveLegacy {
		if pid, ok := e.remoteState.GetProviderID(tID, relPath); ok && pid != "" {
			return pid
		}
	}
	return relPath
}

func (e *Engine) poRemoteRef(tID, relPath string) string {
	if tID == TransportGDriveLegacy {
		if pid, ok := e.remoteState.GetProviderID(tID, relPath); ok && pid != "" {
			return pid
		}
	}
	return relPath
}

func (e *Engine) backupPoLocally(bookFilename string, raw []byte, label string) {
	if e.cfg.PoBackupsDir == "" || len(raw) == 0 {
		return
	}
	if err := os.MkdirAll(e.cfg.PoBackupsDir, 0o755); err != nil {
		return
	}
	safe := sanitizeFilename(bookFilename)
	if safe == "" {
		safe = "book"
	}
	name := fmt.Sprintf("%s_%d_%s.po", safe, time.Now().UnixMilli(), label)
	_ = fsutil.WriteFileAtomic(filepath.Join(e.cfg.PoBackupsDir, name), raw, 0o644)

	// Retain at most maxPoBackupsPerBook backups for this book.
	entries, err := os.ReadDir(e.cfg.PoBackupsDir)
	if err != nil {
		return
	}
	prefix := safe + "_"
	var matches []string
	for _, ent := range entries {
		if !ent.IsDir() && strings.HasPrefix(ent.Name(), prefix) && strings.HasSuffix(ent.Name(), ".po") {
			matches = append(matches, ent.Name())
		}
	}
	if len(matches) <= maxPoBackupsPerBook {
		return
	}
	sort.Strings(matches)
	for i := 0; i < len(matches)-maxPoBackupsPerBook; i++ {
		_ = os.Remove(filepath.Join(e.cfg.PoBackupsDir, matches[i]))
	}
}

func indexPoFiles(files []transport.RemoteFile, rs *RemoteStateStore, tID string) (byBookLower map[string]transport.RemoteFile, byID map[string]transport.RemoteFile) {
	byBookLower = make(map[string]transport.RemoteFile, len(files))
	byID = make(map[string]transport.RemoteFile, len(files))
	for _, f := range files {
		if f.IsDir || !IsMoonPoFile(f.Name) {
			continue
		}
		if f.Path != "" {
			byID[transport.PathKey(f.Path)] = f
			if rs != nil {
				if pid, ok := rs.GetProviderID(tID, f.Path); ok && pid != "" {
					byID[pid] = f
				}
			}
		}
		if bookName := BookFilenameFromPo(f.Name); bookName != "" {
			key := strings.ToLower(bookName)
			if existing, exists := byBookLower[key]; !exists || f.ModTime.After(existing.ModTime) {
				byBookLower[key] = f
			}
		}
	}
	return byBookLower, byID
}

func findMatchingPoFile(book models.Book, byID map[string]transport.RemoteFile, byBookLower map[string]transport.RemoteFile) (transport.RemoteFile, bool) {
	if book.PoFileID != "" {
		if f, ok := byID[book.PoFileID]; ok {
			return f, true
		}
		if f, ok := byID[transport.PathKey(book.PoFileID)]; ok {
			return f, true
		}
	}
	key := strings.ToLower(strings.TrimSpace(book.Filename))
	if key != "" {
		if f, ok := byBookLower[key]; ok {
			return f, true
		}
	}
	if book.FilePath != "" {
		baseKey := strings.ToLower(filepath.Base(book.FilePath))
		if f, ok := byBookLower[baseKey]; ok {
			return f, true
		}
	}
	return transport.RemoteFile{}, false
}

func hasReadingProgress(b models.Book) bool {
	return b.ProgressPercent > 0 || b.ChapterIdx > 0 || b.CharOffset > 0
}

func sanitizeFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	return replacer.Replace(base)
}

func formatSummaryDetail(s *models.SyncSummary) string {
	base := fmt.Sprintf(
		"Скачано: %d · Выгружено: %d · Позиции: ↙%d ↗%d",
		s.Downloaded, s.Uploaded, s.PositionsPulled, s.PositionsPushed,
	)
	if s.QuotesPulled > 0 || s.QuotesPushed > 0 {
		base += fmt.Sprintf(" · Цитаты: ↙%d ↗%d", s.QuotesPulled, s.QuotesPushed)
	}
	if s.LayersPulled > 0 || s.LayersPushed > 0 || s.VocabPulled > 0 || s.VocabPushed > 0 {
		base += fmt.Sprintf(" · Слои: ↙%d ↗%d · Словарь: ↙%d ↗%d", s.LayersPulled, s.LayersPushed, s.VocabPulled, s.VocabPushed)
	}
	if s.QueueRemaining > 0 {
		base += fmt.Sprintf(" · В очереди: %d", s.QueueRemaining)
	}
	if len(s.Errors) > 0 {
		base += fmt.Sprintf(" · Ошибок: %d", len(s.Errors))
	}
	return base
}

func (e *Engine) effectiveDownloadWorkers() int {
	if e.cfg.DownloadWorkers > 0 {
		return e.cfg.DownloadWorkers
	}
	return defaultDownloadWorkers
}

func (e *Engine) effectiveUploadWorkers() int {
	if e.cfg.Transport != nil && e.cfg.Transport.ID() == TransportYandexWebDAV {
		return 1
	}
	return e.effectiveDownloadWorkers()
}

func withOpTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(parent, d)
}

func runWorkerPool(ctx context.Context, workers, total int, fn func(idx int)) {
	if total <= 0 {
		return
	}
	if workers <= 1 || total == 1 {
		for i := 0; i < total; i++ {
			if ctx.Err() != nil {
				return
			}
			fn(i)
		}
		return
	}
	if workers > total {
		workers = total
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				idx := int(next.Add(1) - 1)
				if idx >= total {
					return
				}
				fn(idx)
			}
		}()
	}
	wg.Wait()
}

func isLikelyPushError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return !strings.Contains(msg, "пустой .po") && !strings.Contains(msg, "некорректный")
}

func (e *Engine) syncLibraryCatalog(ctx context.Context, remoteFiles []transport.RemoteFile, summary *models.SyncSummary) {
	if e.cfg.BooksDir == "" {
		return
	}

	var remoteCatalog *transport.RemoteFile
	for i := range remoteFiles {
		rf := &remoteFiles[i]
		if !rf.IsDir && strings.EqualFold(rf.Name, catalog.CatalogFileName) {
			remoteCatalog = rf
			break
		}
	}

	localPath := filepath.Join(e.cfg.BooksDir, catalog.CatalogFileName)
	localRaw, localErr := os.ReadFile(localPath)
	hasLocal := localErr == nil && len(bytes.TrimSpace(localRaw)) > 0

	var localMD5 string
	var localModMs int64
	if hasLocal {
		sum := md5.Sum(localRaw)
		localMD5 = hex.EncodeToString(sum[:])
		if info, err := os.Stat(localPath); err == nil {
			localModMs = info.ModTime().UnixMilli()
		}
	}

	catalogPath := e.booksRelPath(catalog.CatalogFileName)

	if remoteCatalog == nil {
		if !hasLocal {
			return
		}
		if booksRoot := e.effectiveBooksRoot(); booksRoot != "" {
			_ = e.cfg.Transport.EnsureDir(ctx, booksRoot)
		}
		opCtx, opCancel := withOpTimeout(ctx, fileTransferTimeout)
		_, upErr := transport.PutBytes(opCtx, e.cfg.Transport, catalogPath, localRaw, transport.PutOptions{})
		opCancel()
		if upErr != nil {
			summary.Errors = append(summary.Errors, fmt.Sprintf("выгрузка %s: %v", catalog.CatalogFileName, upErr))
			e.logEvent("warn", "catalog", "", fmt.Sprintf("Не удалось выгрузить базу тегов %s: %v", catalog.CatalogFileName, upErr))
			return
		}
		e.logEvent("info", "catalog", "", "База тегов library_catalog.json выгружена")
		return
	}

	if hasLocal && remoteCatalog.MD5 != "" && strings.EqualFold(localMD5, remoteCatalog.MD5) {
		return
	}

	remoteModMs := remoteCatalog.ModTime.UnixMilli()
	if hasLocal && localModMs > 0 && remoteModMs > 0 && localModMs >= remoteModMs {
		opCtx, opCancel := withOpTimeout(ctx, fileTransferTimeout)
		_, upErr := transport.PutBytes(opCtx, e.cfg.Transport, remoteCatalog.Path, localRaw, transport.PutOptions{})
		opCancel()
		if upErr != nil {
			summary.Errors = append(summary.Errors, fmt.Sprintf("обновление %s: %v", catalog.CatalogFileName, upErr))
			e.logEvent("warn", "catalog", "", fmt.Sprintf("Не удалось обновить базу тегов %s: %v", catalog.CatalogFileName, upErr))
			return
		}
		e.logEvent("info", "catalog", "", "База тегов library_catalog.json обновлена")
		return
	}

	// Remote catalog is newer or local is absent: download, validate, merge with local if needed, and apply.
	opCtx, opCancel := withOpTimeout(ctx, fileTransferTimeout)
	remoteRaw, _, dlErr := transport.ReadAll(opCtx, e.cfg.Transport, remoteCatalog.Path, maxCatalogBytes)
	opCancel()
	if dlErr != nil {
		summary.Errors = append(summary.Errors, fmt.Sprintf("скачивание %s: %v", catalog.CatalogFileName, dlErr))
		e.logEvent("warn", "catalog", "", fmt.Sprintf("Не удалось скачать базу тегов %s: %v", catalog.CatalogFileName, dlErr))
		return
	}

	remoteCF, parseErr := parseCatalogBytes(remoteRaw)
	if parseErr != nil {
		summary.Errors = append(summary.Errors, fmt.Sprintf("разбор %s: %v", catalog.CatalogFileName, parseErr))
		return
	}

	finalRaw := remoteRaw
	mergedLocalExtras := false
	if hasLocal {
		if localCF, err := parseCatalogBytes(localRaw); err == nil {
			var added bool
			remoteCF, added = mergeCatalogFiles(remoteCF, localCF)
			if added {
				if encoded, mErr := json.MarshalIndent(remoteCF, "", "  "); mErr == nil {
					finalRaw = encoded
					mergedLocalExtras = true
				}
			}
		}
	}

	if wErr := fsutil.WriteFileAtomic(localPath, finalRaw, 0o644); wErr != nil {
		summary.Errors = append(summary.Errors, fmt.Sprintf("сохранение %s: %v", catalog.CatalogFileName, wErr))
		return
	}

	if e.cfg.OnCatalogUpdated != nil {
		if _, err := e.cfg.OnCatalogUpdated(); err != nil {
			summary.Errors = append(summary.Errors, fmt.Sprintf("применение %s: %v", catalog.CatalogFileName, err))
		}
	}

	if mergedLocalExtras {
		opCtx, opCancel := withOpTimeout(ctx, fileTransferTimeout)
		_, _ = transport.PutBytes(opCtx, e.cfg.Transport, remoteCatalog.Path, finalRaw, transport.PutOptions{})
		opCancel()
	}

	e.logEvent("info", "catalog", "", "База тегов library_catalog.json синхронизирована")
}

func parseCatalogBytes(raw []byte) (*catalog.CatalogFile, error) {
	trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	var cf catalog.CatalogFile
	if err := json.Unmarshal(trimmed, &cf); err != nil {
		return nil, err
	}
	if cf.Books == nil {
		cf.Books = []catalog.CatalogBook{}
	}
	return &cf, nil
}

func mergeCatalogFiles(base, extra *catalog.CatalogFile) (*catalog.CatalogFile, bool) {
	if base == nil {
		return extra, false
	}
	if extra == nil || len(extra.Books) == 0 {
		return base, false
	}

	indexByName := make(map[string]int, len(base.Books))
	for i := range base.Books {
		key := catalogBookKey(base.Books[i])
		if key != "" {
			indexByName[key] = i
		}
	}

	changed := false
	for _, eb := range extra.Books {
		key := catalogBookKey(eb)
		if key == "" {
			continue
		}
		idx, exists := indexByName[key]
		if !exists {
			base.Books = append(base.Books, eb)
			indexByName[key] = len(base.Books) - 1
			changed = true
			continue
		}
		dst := &base.Books[idx]
		if len(dst.TagsRu) == 0 && len(eb.TagsRu) > 0 {
			dst.TagsRu = append([]string{}, eb.TagsRu...)
			changed = true
		}
		if strings.TrimSpace(dst.DescriptionRu) == "" && strings.TrimSpace(eb.DescriptionRu) != "" {
			dst.DescriptionRu = eb.DescriptionRu
			changed = true
		}
		if len(dst.SettingToneRu) == 0 && len(eb.SettingToneRu) > 0 {
			dst.SettingToneRu = append([]string{}, eb.SettingToneRu...)
			changed = true
		}
		if len(dst.CatalogGenres) == 0 && len(eb.CatalogGenres) > 0 {
			dst.CatalogGenres = append([]string{}, eb.CatalogGenres...)
			changed = true
		}
		dst.IsCatalogEnriched = strings.TrimSpace(dst.DescriptionRu) != "" || len(dst.TagsRu) > 0 || len(dst.SettingToneRu) > 0
	}
	return base, changed
}

func catalogBookKey(b catalog.CatalogBook) string {
	name := strings.ToLower(strings.TrimSpace(b.FileName))
	if name == "" && b.FilePath != "" {
		name = strings.ToLower(filepath.Base(b.FilePath))
	}
	return name
}
