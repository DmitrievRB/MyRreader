package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"MyRreader/internal/bookcache"
	"MyRreader/internal/catalog"
	"MyRreader/internal/fonts"
	"MyRreader/internal/fsutil"
	"MyRreader/internal/media"
	"MyRreader/internal/models"
	"MyRreader/internal/parser"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// GetBooks returns all books in the library.
func (a *App) GetBooks() ([]models.Book, error) {
	if a.repo == nil {
		return []models.Book{}, nil
	}
	return a.repo.ListBooks()
}

// AddBooksDialog opens a native file picker for .fb2.zip, .fb2, and .epub files and imports them.
func (a *App) AddBooksDialog() ([]models.Book, error) {
	selected, err := wailsruntime.OpenMultipleFilesDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Добавить книги",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Электронные книги (*.fb2.zip, *.fb2, *.epub)", Pattern: "*.fb2.zip;*.fb2;*.epub;*.zip"},
		},
	})
	if err != nil {
		return nil, err
	}
	if len(selected) == 0 {
		return a.GetBooks()
	}

	for _, p := range selected {
		if _, impErr := a.ImportBook(p); impErr != nil {
			wailsruntime.LogWarning(a.ctx, fmt.Sprintf("import %s: %v", p, impErr))
		}
	}
	return a.GetBooks()
}

// ImportBook parses a book file, copies it atomically into data/books/, resizes its cover
// to ~360px JPEG in data/covers/, and saves metadata (including SHA-256 + MD5) to SQLite.
func (a *App) ImportBook(srcPath string) (*models.Book, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}

	hash, md5sum, err := parser.FileHashes(srcPath)
	if err != nil {
		return nil, err
	}
	if existing, err := a.repo.GetBookByHash(hash); err == nil && existing != nil {
		return existing, nil
	}
	if existing, err := a.repo.GetBookByMD5(md5sum); err == nil && existing != nil {
		return existing, nil
	}

	parsed, err := parser.ParseBook(srcPath)
	if err != nil {
		return nil, err
	}

	var coverBytes []byte
	var coverExt string
	if len(parsed.CoverBytes) > 0 {
		coverBytes, coverExt = media.ResizeCoverJPEG(parsed.CoverBytes, parsed.CoverExt, media.DefaultCoverMaxWidth)
	}

	origName := filepath.Base(srcPath)

	a.importMu.Lock()
	defer a.importMu.Unlock()

	if existing, err := a.repo.GetBookByHash(hash); err == nil && existing != nil {
		return existing, nil
	}
	if existing, err := a.repo.GetBookByMD5(md5sum); err == nil && existing != nil {
		return existing, nil
	}

	destPath := uniqueDestPath(a.paths.BooksDir, origName)
	if err := fsutil.CopyFileAtomic(srcPath, destPath); err != nil {
		return nil, fmt.Errorf("copy book: %w", err)
	}

	var coverURL string
	if len(coverBytes) > 0 {
		coverFileName := fmt.Sprintf("%s_%d%s", hash[:12], time.Now().UnixMilli(), coverExt)
		coverPath := filepath.Join(a.paths.CoversDir, coverFileName)
		if err := fsutil.WriteFileAtomic(coverPath, coverBytes, 0o644); err == nil {
			coverURL = "/covers/" + coverFileName
		}
	}

	book := &models.Book{
		Title:       parsed.Title,
		Author:      parsed.Author,
		Series:      parsed.Series,
		SeriesIndex: parsed.SeriesIndex,
		Format:      parsed.Format,
		FilePath:    destPath,
		FileHash:    hash,
		FileMD5:     md5sum,
		CoverURL:    coverURL,
		Filename:    origName,
	}

	catEntry := a.prepareBookCatalogEntry(book, parsed)
	applyCatalogEntryToBook(book, catEntry)

	if err := a.repo.InsertBook(book); err != nil {
		_ = os.Remove(destPath)
		if strings.HasPrefix(coverURL, "/covers/") {
			_ = os.Remove(filepath.Join(a.paths.CoversDir, filepath.Base(strings.TrimPrefix(coverURL, "/covers/"))))
		}
		return nil, err
	}

	if a.paths != nil && a.paths.BooksDir != "" {
		a.catalogMu.Lock()
		_, _ = catalog.UpsertBook(a.paths.BooksDir, catEntry)
		a.catalogMu.Unlock()
	}
	_, _ = a.repo.RelinkOrphanQuotesAndAnchors()
	_, _ = a.repo.RelinkOrphanBookLayers()
	return book, nil
}

// OpenBook loads the book into the RAM cache, updates last_opened_at, triggers
// non-blocking background position sync, and returns its lightweight BookManifest immediately.
func (a *App) OpenBook(id int64) (*models.BookManifest, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	book, err := a.repo.GetBookByID(id)
	if err != nil {
		return nil, err
	}
	if book.FileMD5 == "" && book.FilePath != "" {
		if md5sum, mErr := parser.FileMD5(book.FilePath); mErr == nil && md5sum != "" {
			_ = a.repo.UpdateBookMD5(book.ID, md5sum)
			book.FileMD5 = md5sum
		}
	}

	cb, err := a.cache.GetOrLoad(id)
	if err != nil {
		return nil, err
	}
	_ = a.repo.UpdateLastOpened(id)

	a.startBookOpenSync(id)

	return bookcache.BuildManifest(*book, cb), nil
}

func (a *App) cancelOpenBookSync() {
	a.openSyncMu.Lock()
	cancel := a.openSyncCancel
	a.openSyncCancel = nil
	a.openSyncBookID = 0
	a.openSyncMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) bumpProgressEpochAndCancelOpenSync(bookID int64) {
	a.openSyncMu.Lock()
	if a.progressEpoch == nil {
		a.progressEpoch = make(map[int64]uint64)
	}
	a.progressEpoch[bookID]++
	var cancel context.CancelFunc
	if a.openSyncCancel != nil && a.openSyncBookID == bookID {
		cancel = a.openSyncCancel
		a.openSyncCancel = nil
		a.openSyncBookID = 0
	}
	a.openSyncMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) startBookOpenSync(bookID int64) {
	if a.sync == nil || !a.sync.IsReady() || a.repo == nil {
		return
	}
	prefs, pErr := a.repo.GetSyncPreferences()
	if pErr != nil || !prefs.AutoSyncOnBookOpen {
		return
	}

	a.openSyncMu.Lock()
	prevCancel := a.openSyncCancel
	if a.progressEpoch == nil {
		a.progressEpoch = make(map[int64]uint64)
	}
	a.openSyncSeq++
	seq := a.openSyncSeq
	epoch := a.progressEpoch[bookID]
	syncCtx, cancel := context.WithTimeout(a.opCtx(), 12*time.Second)
	a.openSyncBookID = bookID
	a.openSyncCancel = cancel
	a.openSyncWG.Add(1)
	a.openSyncMu.Unlock()

	if prevCancel != nil {
		prevCancel()
	}

	go func() {
		defer a.openSyncWG.Done()
		defer cancel()
		defer func() {
			a.openSyncMu.Lock()
			if a.openSyncSeq == seq {
				a.openSyncCancel = nil
				a.openSyncBookID = 0
			}
			a.openSyncMu.Unlock()
		}()

		updated, updatedBook, err := a.sync.SyncBookOnOpen(syncCtx, bookID)
		if err != nil || !updated || updatedBook == nil || syncCtx.Err() != nil {
			return
		}

		a.openSyncMu.Lock()
		stale := a.progressEpoch[bookID] != epoch || a.openSyncSeq != seq
		a.openSyncMu.Unlock()
		if stale {
			return
		}

		a.emitEvent("book:position-updated", models.BookPositionUpdatedEvent{
			BookID:          updatedBook.ID,
			ChapterIdx:      updatedBook.ChapterIdx,
			CharOffset:      updatedBook.CharOffset,
			ProgressPercent: updatedBook.ProgressPercent,
			TextAnchor:      updatedBook.TextAnchor,
			SyncTimestampMs: updatedBook.SyncTimestampMs,
		})
	}()
}

// GetChapter returns a single chapter's sanitized HTML and bounds from the RAM cache.
func (a *App) GetChapter(bookID int64, chapterIdx int) (*models.ChapterContent, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return a.cache.GetChapter(bookID, chapterIdx)
}

// SaveProgress persists reading position, hybrid text anchor, and sync timestamp to SQLite.
func (a *App) SaveProgress(id int64, chapterIdx int, charOffset int, progressPercent float64, textAnchor string) error {
	if a.repo == nil {
		return fmt.Errorf("database not initialized")
	}
	if chapterIdx < 0 {
		chapterIdx = 0
	}
	if charOffset < 0 {
		charOffset = 0
	}
	if progressPercent < 0 {
		progressPercent = 0
	}
	if progressPercent > 100 {
		progressPercent = 100
	}
	a.bumpProgressEpochAndCancelOpenSync(id)
	return a.repo.UpdateProgress(id, chapterIdx, charOffset, progressPercent, textAnchor)
}

// GetReadingHistory returns the recent reading position checkpoints for a book.
func (a *App) GetReadingHistory(bookID int64) ([]models.ReadingHistoryEntry, error) {
	if a.repo == nil {
		return []models.ReadingHistoryEntry{}, nil
	}
	return a.repo.ListReadingHistory(bookID, 10)
}

// DeleteBook removes a book from cache, SQLite, local storage, and cached cover.
func (a *App) DeleteBook(id int64) error {
	if a.repo == nil {
		return fmt.Errorf("database not initialized")
	}
	book, err := a.repo.GetBookByID(id)
	if err != nil {
		return err
	}
	if a.cache != nil {
		a.cache.Evict(id)
	}
	if err := a.repo.DeleteBook(id); err != nil {
		return err
	}
	if book.FilePath != "" {
		_ = os.Remove(book.FilePath)
	}
	if strings.HasPrefix(book.CoverURL, "/covers/") {
		coverName := strings.TrimPrefix(book.CoverURL, "/covers/")
		_ = os.Remove(filepath.Join(a.paths.CoversDir, filepath.Base(coverName)))
	}
	return nil
}

// UpdateBookMetadata updates a book's title, author, series, and seriesIndex in SQLite
// without modifying the underlying file, hashes, or sync state.
func (a *App) UpdateBookMetadata(id int64, title, author, series string, seriesIndex int) (*models.Book, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("название книги не может быть пустым")
	}
	author = strings.TrimSpace(author)
	series = strings.TrimSpace(series)
	if series == "" || seriesIndex < 0 {
		seriesIndex = 0
	}
	return a.repo.UpdateBookMetadata(id, title, author, series, seriesIndex)
}

// ResetBookProgress resets reading position and sync state for a book in SQLite.
func (a *App) ResetBookProgress(id int64) (*models.Book, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return a.repo.ResetBookProgress(id)
}

// GetSettings returns the saved appearance settings.
func (a *App) GetSettings() (models.AppearanceSettings, error) {
	if a.repo == nil {
		return models.DefaultAppearanceSettings(), nil
	}
	return a.repo.GetSettings()
}

// SaveSettings persists appearance settings to SQLite.
func (a *App) SaveSettings(s models.AppearanceSettings) error {
	if a.repo == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.repo.SaveSettings(s)
}

// GetPresets returns all saved user appearance presets.
func (a *App) GetPresets() ([]models.Preset, error) {
	if a.repo == nil {
		return []models.Preset{}, nil
	}
	return a.repo.ListPresets()
}

// SavePreset saves or updates an appearance preset in slot 1..5 and returns the updated list.
func (a *App) SavePreset(slot int, name string, settings models.AppearanceSettings) ([]models.Preset, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if slot < 1 || slot > 5 {
		return nil, fmt.Errorf("preset slot must be between 1 and 5")
	}
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		trimmedName = fmt.Sprintf("Стиль %d", slot)
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	if err := a.repo.SavePreset(models.Preset{
		Slot:         slot,
		Name:         trimmedName,
		SettingsJSON: string(raw),
	}); err != nil {
		return nil, err
	}
	return a.repo.ListPresets()
}

// DeletePreset deletes an appearance preset slot and returns the updated list.
func (a *App) DeletePreset(slot int) ([]models.Preset, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if err := a.repo.DeletePreset(slot); err != nil {
		return nil, err
	}
	return a.repo.ListPresets()
}

// SearchBook performs a case-insensitive full-text search across the cached book.
func (a *App) SearchBook(bookID int64, query string) ([]models.SearchMatch, error) {
	if a.repo == nil {
		return []models.SearchMatch{}, fmt.Errorf("database not initialized")
	}
	return a.cache.SearchBook(bookID, query, 100)
}

// GetFootnote retrieves an FB2 footnote/endnote by ID for inline popup display.
func (a *App) GetFootnote(bookID int64, noteID string) (*models.FootnoteContent, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return a.cache.GetFootnote(bookID, noteID)
}

// ToggleFullscreen toggles native window fullscreen mode and returns the new state.
func (a *App) ToggleFullscreen() (bool, error) {
	if a.ctx == nil {
		return false, nil
	}
	isFull := wailsruntime.WindowIsFullscreen(a.ctx)
	if isFull {
		wailsruntime.WindowUnfullscreen(a.ctx)
		return false, nil
	}
	wailsruntime.WindowFullscreen(a.ctx)
	return true, nil
}

// ListFonts scans data/fonts/ for custom .ttf, .otf, .woff2 fonts.
func (a *App) ListFonts() ([]models.FontInfo, error) {
	if a.paths == nil {
		return []models.FontInfo{}, nil
	}
	return fonts.ListFonts(a.paths.FontsDir)
}

// UploadFontDialog opens a file picker for .ttf/.otf/.woff2, copies the font to data/fonts/, and returns its FontInfo.
func (a *App) UploadFontDialog() (*models.FontInfo, error) {
	selected, err := wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Загрузить шрифт",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Шрифты (*.ttf, *.otf, *.woff2)", Pattern: "*.ttf;*.otf;*.woff2"},
		},
	})
	if err != nil || selected == "" {
		return nil, err
	}
	return fonts.ImportFont(selected, a.paths.FontsDir)
}

// SyncLibraryCatalog loads library_catalog.json from data/books/ and applies
// normalized and enriched metadata to matching books in SQLite.
func (a *App) SyncLibraryCatalog() (int, error) {
	if a.repo == nil || a.paths == nil || a.paths.BooksDir == "" {
		return 0, nil
	}
	a.catalogMu.Lock()
	cf, err := catalog.LoadCatalog(a.paths.BooksDir)
	a.catalogMu.Unlock()
	if err != nil {
		return 0, err
	}

	books, err := a.repo.ListBooks()
	if err != nil {
		return 0, err
	}

	updated := 0
	for i := range books {
		b := books[i]
		entry, found := catalog.FindEntry(cf, b.Filename, b.FilePath)
		if found {
			if bookNeedsCatalogUpdate(b, *entry) {
				applyCatalogEntryToBook(&b, *entry)
				if err := a.repo.UpdateBookCatalogEnrichment(&b); err == nil {
					updated++
				}
			}
			continue
		}

		// Lightweight deterministic fallback for books not yet present in library_catalog.json
		if b.CatalogTitle == "" {
			seqNum := ""
			if b.SeriesIndex > 0 {
				seqNum = strconv.Itoa(b.SeriesIndex)
			}
			fallback := catalog.BuildEnrichedEntry(catalog.BookMetadataInput{
				FilePath:     b.FilePath,
				FileName:     b.Filename,
				Authors:      b.Author,
				Title:        b.Title,
				SequenceName: b.Series,
				SequenceNum:  seqNum,
			}, nil)
			applyCatalogEntryToBook(&b, fallback)
			if err := a.repo.UpdateBookCatalogEnrichment(&b); err == nil {
				updated++
			}
		}
	}
	return updated, nil
}

func (a *App) prepareBookCatalogEntry(book *models.Book, parsed *parser.ParsedBook) catalog.CatalogBook {
	var existing *catalog.CatalogBook
	if a.paths != nil && a.paths.BooksDir != "" {
		a.catalogMu.Lock()
		if cf, err := catalog.LoadCatalog(a.paths.BooksDir); err == nil {
			if found, ok := catalog.FindEntry(cf, book.Filename, book.FilePath); ok {
				copyFound := *found
				existing = &copyFound
			}
		}
		a.catalogMu.Unlock()
	}

	seqNum := ""
	if parsed != nil && parsed.SeriesIndex > 0 {
		seqNum = strconv.Itoa(parsed.SeriesIndex)
	} else if book.SeriesIndex > 0 {
		seqNum = strconv.Itoa(book.SeriesIndex)
	}

	in := catalog.BookMetadataInput{
		FilePath:     book.FilePath,
		FileName:     book.Filename,
		Authors:      book.Author,
		Title:        book.Title,
		SequenceName: book.Series,
		SequenceNum:  seqNum,
	}
	if parsed != nil {
		in.Genres = parsed.Genres
		in.Lang = parsed.Lang
		in.Annotation = parsed.Annotation
		in.TextChars = parsed.TotalChars
		in.SectionsCount = parsed.SectionsCount
	}
	return catalog.BuildEnrichedEntry(in, existing)
}

func applyCatalogEntryToBook(b *models.Book, entry catalog.CatalogBook) {
	if b == nil {
		return
	}
	b.CatalogTitle = entry.CatalogTitle
	b.CatalogGenres = catalog.DeduplicateGenres(entry.CatalogGenres)
	b.SequenceName = entry.SequenceName
	b.SequenceNum = entry.SequenceNum
	b.CatalogSequence = entry.CatalogSequence
	b.DescriptionRu = entry.DescriptionRu
	b.TagsRu = append([]string{}, entry.TagsRu...)
	b.SettingToneRu = append([]string{}, entry.SettingToneRu...)
	b.CodeCheck = entry.CodeCheck
	b.Sverka = entry.Sverka
	b.IsMetaNormalized = entry.IsMetaNormalized
	b.IsCatalogEnriched = entry.IsCatalogEnriched
}

func bookNeedsCatalogUpdate(b models.Book, entry catalog.CatalogBook) bool {
	if b.CatalogTitle != entry.CatalogTitle ||
		b.SequenceName != entry.SequenceName ||
		b.SequenceNum != entry.SequenceNum ||
		b.CatalogSequence != entry.CatalogSequence ||
		b.DescriptionRu != entry.DescriptionRu ||
		b.CodeCheck != entry.CodeCheck ||
		b.Sverka != entry.Sverka ||
		b.IsMetaNormalized != entry.IsMetaNormalized ||
		b.IsCatalogEnriched != entry.IsCatalogEnriched {
		return true
	}
	if !stringSlicesEqual(b.CatalogGenres, entry.CatalogGenres) ||
		!stringSlicesEqual(b.TagsRu, entry.TagsRu) ||
		!stringSlicesEqual(b.SettingToneRu, entry.SettingToneRu) {
		return true
	}
	return false
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
