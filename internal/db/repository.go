package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"MyRreader/internal/models"
)

const (
	appearanceSettingsKey    = "appearance"
	syncPreferencesKey       = "sync_preferences"
	windowStateKey           = "window_state"
	maxReadingHistoryPerBook = 10
	maxSyncEvents            = 50
	historyMinProgressDelta  = 1.0
	historyMinIntervalMs     = 5 * 60 * 1000
	bookSelectColumns        = `id, title, author, series, series_index, format, file_path, file_hash, file_md5,
               cover_url, drive_file_id, po_file_id, po_split_idx, filename, sync_timestamp_ms,
               chapter_idx, char_offset, text_anchor, progress_percent, added_at, last_opened_at,
               catalog_title, catalog_genres_json, sequence_name, sequence_num, catalog_sequence,
               description_ru, tags_ru_json, setting_tone_ru_json, code_check, sverka,
               is_meta_normalized, is_catalog_enriched`
)

// Repository provides CRUD operations for books, reading history, presets, and settings.
type Repository struct {
	db *sql.DB
}

// NewRepository creates a new Repository backed by conn.
func NewRepository(conn *sql.DB) *Repository {
	return &Repository{db: conn}
}

// ListBooks returns all books ordered by most recently opened, then most recently added.
func (r *Repository) ListBooks() ([]models.Book, error) {
	rows, err := r.db.Query(`
		SELECT ` + bookSelectColumns + `
		FROM books
		ORDER BY last_opened_at DESC, added_at DESC, id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	books := make([]models.Book, 0)
	for rows.Next() {
		b, err := scanBook(rows)
		if err != nil {
			return nil, err
		}
		books = append(books, b)
	}
	return books, rows.Err()
}

// GetBookByID returns a single book by its primary key.
func (r *Repository) GetBookByID(id int64) (*models.Book, error) {
	return r.getBookWhere(`id = ?`, id)
}

// GetBookByHash returns an existing book matching the given SHA-256 file hash (case-insensitive), if any.
func (r *Repository) GetBookByHash(hash string) (*models.Book, error) {
	if hash == "" {
		return nil, sql.ErrNoRows
	}
	return r.getBookWhere(`LOWER(file_hash) = LOWER(?)`, hash)
}

// GetBookByMD5 returns an existing book matching the given MD5 checksum (case-insensitive), if any.
func (r *Repository) GetBookByMD5(md5sum string) (*models.Book, error) {
	if md5sum == "" {
		return nil, sql.ErrNoRows
	}
	return r.getBookWhere(`LOWER(file_md5) = LOWER(?)`, md5sum)
}

// GetBookByDriveFileID returns an existing book linked to the given Google Drive file ID, if any.
func (r *Repository) GetBookByDriveFileID(driveFileID string) (*models.Book, error) {
	if driveFileID == "" {
		return nil, sql.ErrNoRows
	}
	return r.getBookWhere(`drive_file_id = ?`, driveFileID)
}

// GetBookByFilename returns an existing book matching the filename case-insensitively, if any.
func (r *Repository) GetBookByFilename(filename string) (*models.Book, error) {
	if filename == "" {
		return nil, sql.ErrNoRows
	}
	return r.getBookWhere(`LOWER(filename) = LOWER(?)`, filename)
}

func (r *Repository) getBookWhere(whereClause string, arg any) (*models.Book, error) {
	row := r.db.QueryRow(`
		SELECT `+bookSelectColumns+`
		FROM books
		WHERE `+whereClause+`
		LIMIT 1
	`, arg)
	b, err := scanBook(row)
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// InsertBook inserts a new book and populates its generated ID.
func (r *Repository) InsertBook(b *models.Book) error {
	now := time.Now().UnixMilli()
	if b.AddedAt == 0 {
		b.AddedAt = now
	}
	genresJSON := marshalStringSliceJSON(b.CatalogGenres)
	tagsJSON := marshalStringSliceJSON(b.TagsRu)
	settingJSON := marshalStringSliceJSON(b.SettingToneRu)
	normFlag := boolToInt(b.IsMetaNormalized)
	enrichFlag := boolToInt(b.IsCatalogEnriched)

	res, err := r.db.Exec(`
        INSERT INTO books (
            title, author, series, series_index, format, file_path, file_hash, file_md5,
            cover_url, drive_file_id, po_file_id, po_split_idx, filename, sync_timestamp_ms,
            chapter_idx, char_offset, text_anchor, progress_percent, added_at, last_opened_at,
            catalog_title, catalog_genres_json, sequence_name, sequence_num, catalog_sequence,
            description_ru, tags_ru_json, setting_tone_ru_json, code_check, sverka,
            is_meta_normalized, is_catalog_enriched
        ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
    `,
		b.Title, b.Author, b.Series, b.SeriesIndex, b.Format, b.FilePath, b.FileHash, b.FileMD5,
		b.CoverURL, b.DriveFileID, b.PoFileID, b.PoSplitIdx, b.Filename, b.SyncTimestampMs,
		b.ChapterIdx, b.CharOffset, b.TextAnchor, b.ProgressPercent, b.AddedAt, b.LastOpenedAt,
		b.CatalogTitle, genresJSON, b.SequenceName, b.SequenceNum, b.CatalogSequence,
		b.DescriptionRu, tagsJSON, settingJSON, b.CodeCheck, b.Sverka,
		normFlag, enrichFlag,
	)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	b.ID = id
	return nil
}

// UpdateBookCatalogEnrichment updates normalized metadata, enrichment fields, and audit flags for a book.
func (r *Repository) UpdateBookCatalogEnrichment(b *models.Book) error {
	if b == nil || b.ID <= 0 {
		return nil
	}
	genresJSON := marshalStringSliceJSON(b.CatalogGenres)
	tagsJSON := marshalStringSliceJSON(b.TagsRu)
	settingJSON := marshalStringSliceJSON(b.SettingToneRu)
	normFlag := boolToInt(b.IsMetaNormalized)
	enrichFlag := boolToInt(b.IsCatalogEnriched)

	_, err := r.db.Exec(`
        UPDATE books
        SET catalog_title = ?,
            catalog_genres_json = ?,
            sequence_name = ?,
            sequence_num = ?,
            catalog_sequence = ?,
            description_ru = ?,
            tags_ru_json = ?,
            setting_tone_ru_json = ?,
            code_check = ?,
            sverka = ?,
            is_meta_normalized = ?,
            is_catalog_enriched = ?
        WHERE id = ?
    `,
		b.CatalogTitle, genresJSON, b.SequenceName, b.SequenceNum, b.CatalogSequence,
		b.DescriptionRu, tagsJSON, settingJSON, b.CodeCheck, b.Sverka,
		normFlag, enrichFlag, b.ID,
	)
	return err
}

func marshalStringSliceJSON(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func unmarshalStringSliceJSON(raw string) []string {
	if raw == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// UpdateBookMD5 updates the MD5 checksum of a book (e.g. when backfilling migrated records).
func (r *Repository) UpdateBookMD5(id int64, md5sum string) error {
	_, err := r.db.Exec(`UPDATE books SET file_md5 = ? WHERE id = ?`, md5sum, id)
	return err
}

// UpdateBookDriveFileID links or updates the Google Drive file ID for a local book.
func (r *Repository) UpdateBookDriveFileID(id int64, driveFileID string) error {
	_, err := r.db.Exec(`UPDATE books SET drive_file_id = ? WHERE id = ?`, driveFileID, id)
	return err
}

// UpdateBookPoMeta updates the linked Google Drive .po file ID and split index for a book.
func (r *Repository) UpdateBookPoMeta(id int64, poFileID string, poSplitIdx int) error {
	_, err := r.db.Exec(`UPDATE books SET po_file_id = ?, po_split_idx = ? WHERE id = ?`, poFileID, poSplitIdx, id)
	return err
}

// ClearBookSyncPoState clears the remote .po binding and sync timestamp when a remote .po file was deleted.
func (r *Repository) ClearBookSyncPoState(id int64) error {
	_, err := r.db.Exec(
		`UPDATE books SET po_file_id = '', po_split_idx = 0, sync_timestamp_ms = 0 WHERE id = ?`,
		id,
	)
	return err
}

// ResetBookProgress resets reading progress, last_opened_at, and remote .po sync metadata for a book.
func (r *Repository) ResetBookProgress(id int64) (*models.Book, error) {
	res, err := r.db.Exec(`
		UPDATE books
		SET chapter_idx = 0,
		    char_offset = 0,
		    text_anchor = '',
		    progress_percent = 0,
		    sync_timestamp_ms = 0,
		    po_file_id = '',
		    po_split_idx = 0,
		    last_opened_at = 0
		WHERE id = ?
	`, id)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, sql.ErrNoRows
	}
	return r.GetBookByID(id)
}

// UpdateBookMetadata updates user-editable catalog metadata without altering file hashes or sync state.
func (r *Repository) UpdateBookMetadata(id int64, title, author, series string, seriesIndex int) (*models.Book, error) {
	res, err := r.db.Exec(
		`UPDATE books SET title = ?, author = ?, series = ?, series_index = ? WHERE id = ?`,
		title, author, series, seriesIndex, id,
	)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, sql.ErrNoRows
	}
	return r.GetBookByID(id)
}

// ApplySyncedProgress snapshots the previous local position into reading_history (if non-empty),
// updates the book's reading position from remote sync, and appends a sync history entry.
func (r *Repository) ApplySyncedProgress(
	id int64,
	chapterIdx, charOffset int,
	progressPercent float64,
	textAnchor string,
	syncTimestampMs int64,
	poFileID string,
	poSplitIdx int,
	historySource string,
) error {
	if syncTimestampMs <= 0 {
		syncTimestampMs = time.Now().UnixMilli()
	}
	if historySource == "" {
		historySource = "moon_sync"
	}

	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var prevChap, prevOff int
	var prevAnchor string
	var prevPct float64
	var prevTs, prevOpened int64
	err = tx.QueryRow(`
		SELECT chapter_idx, char_offset, text_anchor, progress_percent, sync_timestamp_ms, last_opened_at
		FROM books WHERE id = ?
	`, id).Scan(&prevChap, &prevOff, &prevAnchor, &prevPct, &prevTs, &prevOpened)
	if err != nil {
		return err
	}

	now := time.Now().UnixMilli()
	if prevTs > 0 || prevPct > 0 || prevChap > 0 || prevOff > 0 {
		if err := insertReadingHistoryTx(tx, models.ReadingHistoryEntry{
			BookID:          id,
			ChapterIdx:      prevChap,
			CharOffset:      prevOff,
			TextAnchor:      prevAnchor,
			ProgressPercent: prevPct,
			Source:          "before_sync",
			RecordedAt:      now,
		}); err != nil {
			return err
		}
	}

	newLastOpened := prevOpened
	if syncTimestampMs > newLastOpened {
		newLastOpened = syncTimestampMs
	}

	if _, err := tx.Exec(`
		UPDATE books
		SET chapter_idx = ?,
		    char_offset = ?,
		    text_anchor = ?,
		    progress_percent = ?,
		    sync_timestamp_ms = ?,
		    po_file_id = COALESCE(NULLIF(?, ''), po_file_id),
		    po_split_idx = ?,
		    last_opened_at = ?
		WHERE id = ?
	`, chapterIdx, charOffset, textAnchor, progressPercent, syncTimestampMs, poFileID, poSplitIdx, newLastOpened, id); err != nil {
		return err
	}

	if err := insertReadingHistoryTx(tx, models.ReadingHistoryEntry{
		BookID:          id,
		ChapterIdx:      chapterIdx,
		CharOffset:      charOffset,
		TextAnchor:      textAnchor,
		ProgressPercent: progressPercent,
		Source:          historySource,
		RecordedAt:      now + 1,
	}); err != nil {
		return err
	}

	return tx.Commit()
}

// RestoreReadingHistory rolls back a book's current position to a chosen reading_history checkpoint.
func (r *Repository) RestoreReadingHistory(bookID, historyID int64) (*models.Book, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var target models.ReadingHistoryEntry
	err = tx.QueryRow(`
		SELECT id, book_id, chapter_idx, char_offset, text_anchor, progress_percent, source, recorded_at
		FROM reading_history
		WHERE id = ? AND book_id = ?
	`, historyID, bookID).Scan(
		&target.ID, &target.BookID, &target.ChapterIdx, &target.CharOffset,
		&target.TextAnchor, &target.ProgressPercent, &target.Source, &target.RecordedAt,
	)
	if err != nil {
		return nil, err
	}

	var prevChap, prevOff int
	var prevAnchor string
	var prevPct float64
	if err := tx.QueryRow(`
		SELECT chapter_idx, char_offset, text_anchor, progress_percent
		FROM books WHERE id = ?
	`, bookID).Scan(&prevChap, &prevOff, &prevAnchor, &prevPct); err != nil {
		return nil, err
	}

	now := time.Now().UnixMilli()
	if err := insertReadingHistoryTx(tx, models.ReadingHistoryEntry{
		BookID:          bookID,
		ChapterIdx:      prevChap,
		CharOffset:      prevOff,
		TextAnchor:      prevAnchor,
		ProgressPercent: prevPct,
		Source:          "before_rollback",
		RecordedAt:      now,
	}); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(`
		UPDATE books
		SET chapter_idx = ?,
		    char_offset = ?,
		    text_anchor = ?,
		    progress_percent = ?,
		    sync_timestamp_ms = ?,
		    last_opened_at = ?
		WHERE id = ?
	`, target.ChapterIdx, target.CharOffset, target.TextAnchor, target.ProgressPercent, now, now, bookID); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetBookByID(bookID)
}

// UpdateProgress updates reading position, text anchor, and sync_timestamp_ms for a book,
// and records significant reading checkpoints into reading_history (retaining the latest 10).
func (r *Repository) UpdateProgress(id int64, chapterIdx int, charOffset int, progressPercent float64, textAnchor string) error {
	now := time.Now().UnixMilli()
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`
		UPDATE books
		SET chapter_idx = ?,
		    char_offset = ?,
		    text_anchor = ?,
		    progress_percent = ?,
		    sync_timestamp_ms = ?,
		    last_opened_at = ?
		WHERE id = ?
	`, chapterIdx, charOffset, textAnchor, progressPercent, now, now, id); err != nil {
		return err
	}

	shouldRecord, err := shouldRecordHistoryTx(tx, id, chapterIdx, progressPercent, now)
	if err != nil {
		return err
	}
	if shouldRecord {
		if err := insertReadingHistoryTx(tx, models.ReadingHistoryEntry{
			BookID:          id,
			ChapterIdx:      chapterIdx,
			CharOffset:      charOffset,
			TextAnchor:      textAnchor,
			ProgressPercent: progressPercent,
			Source:          "local",
			RecordedAt:      now,
		}); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// AddReadingHistory appends an explicit reading history checkpoint (e.g. before sync or jump)
// and prunes old entries beyond maxReadingHistoryPerBook.
func (r *Repository) AddReadingHistory(entry models.ReadingHistoryEntry) error {
	if entry.RecordedAt == 0 {
		entry.RecordedAt = time.Now().UnixMilli()
	}
	if entry.Source == "" {
		entry.Source = "local"
	}
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := insertReadingHistoryTx(tx, entry); err != nil {
		return err
	}
	return tx.Commit()
}

// ListReadingHistory returns up to limit most recent reading checkpoints for a book.
func (r *Repository) ListReadingHistory(bookID int64, limit int) ([]models.ReadingHistoryEntry, error) {
	if limit <= 0 {
		limit = maxReadingHistoryPerBook
	}
	rows, err := r.db.Query(`
		SELECT id, book_id, chapter_idx, char_offset, text_anchor, progress_percent, source, recorded_at
		FROM reading_history
		WHERE book_id = ?
		ORDER BY recorded_at DESC, id DESC
		LIMIT ?
	`, bookID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.ReadingHistoryEntry, 0)
	for rows.Next() {
		var e models.ReadingHistoryEntry
		if err := rows.Scan(&e.ID, &e.BookID, &e.ChapterIdx, &e.CharOffset, &e.TextAnchor, &e.ProgressPercent, &e.Source, &e.RecordedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func shouldRecordHistoryTx(tx *sql.Tx, bookID int64, chapterIdx int, progressPercent float64, now int64) (bool, error) {
	var lastChap int
	var lastPct float64
	var lastTs int64
	err := tx.QueryRow(`
		SELECT chapter_idx, progress_percent, recorded_at
		FROM reading_history
		WHERE book_id = ?
		ORDER BY recorded_at DESC, id DESC
		LIMIT 1
	`, bookID).Scan(&lastChap, &lastPct, &lastTs)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if lastChap != chapterIdx {
		return true, nil
	}
	if math.Abs(progressPercent-lastPct) >= historyMinProgressDelta {
		return true, nil
	}
	if now-lastTs >= historyMinIntervalMs {
		return true, nil
	}
	return false, nil
}

func insertReadingHistoryTx(tx *sql.Tx, e models.ReadingHistoryEntry) error {
	if _, err := tx.Exec(`
		INSERT INTO reading_history (book_id, chapter_idx, char_offset, text_anchor, progress_percent, source, recorded_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, e.BookID, e.ChapterIdx, e.CharOffset, e.TextAnchor, e.ProgressPercent, e.Source, e.RecordedAt); err != nil {
		return err
	}
	_, err := tx.Exec(`
		DELETE FROM reading_history
		WHERE book_id = ?
		  AND id NOT IN (
			SELECT id FROM reading_history
			WHERE book_id = ?
			ORDER BY recorded_at DESC, id DESC
			LIMIT ?
		  )
	`, e.BookID, e.BookID, maxReadingHistoryPerBook)
	return err
}

// UpdateLastOpened marks the book as recently opened.
func (r *Repository) UpdateLastOpened(id int64) error {
	now := time.Now().UnixMilli()
	_, err := r.db.Exec(`UPDATE books SET last_opened_at = ? WHERE id = ?`, now, id)
	return err
}

// DeleteBook removes a book record by ID (cascading to reading_history).
func (r *Repository) DeleteBook(id int64) error {
	_, err := r.db.Exec(`DELETE FROM books WHERE id = ?`, id)
	return err
}

// ListPresets returns all saved user appearance presets ordered by slot.
func (r *Repository) ListPresets() ([]models.Preset, error) {
	rows, err := r.db.Query(`
		SELECT id, slot, name, settings_json, updated_at
		FROM presets
		ORDER BY slot ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	presets := make([]models.Preset, 0)
	for rows.Next() {
		var p models.Preset
		if err := rows.Scan(&p.ID, &p.Slot, &p.Name, &p.SettingsJSON, &p.UpdatedAt); err != nil {
			return nil, err
		}
		presets = append(presets, p)
	}
	return presets, rows.Err()
}

// SavePreset inserts or updates a preset by its slot number.
func (r *Repository) SavePreset(p models.Preset) error {
	now := time.Now().UnixMilli()
	if p.UpdatedAt == 0 {
		p.UpdatedAt = now
	}
	_, err := r.db.Exec(`
		INSERT INTO presets (slot, name, settings_json, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(slot) DO UPDATE SET
			name = excluded.name,
			settings_json = excluded.settings_json,
			updated_at = excluded.updated_at
	`, p.Slot, p.Name, p.SettingsJSON, p.UpdatedAt)
	return err
}

// DeletePreset deletes a preset by slot number.
func (r *Repository) DeletePreset(slot int) error {
	_, err := r.db.Exec(`DELETE FROM presets WHERE slot = ?`, slot)
	return err
}

// ListBookmarks returns all bookmarks for a book ordered from newest to oldest.
func (r *Repository) ListBookmarks(bookID int64) ([]models.Bookmark, error) {
	rows, err := r.db.Query(`
		SELECT id, sync_id, book_id, chapter_idx, char_offset, text_anchor, excerpt, note, progress_percent, created_at, updated_at
		FROM bookmarks
		WHERE book_id = ?
		ORDER BY created_at DESC, id DESC
	`, bookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.Bookmark, 0)
	for rows.Next() {
		var b models.Bookmark
		if err := rows.Scan(&b.ID, &b.SyncID, &b.BookID, &b.ChapterIdx, &b.CharOffset, &b.TextAnchor, &b.Excerpt, &b.Note, &b.ProgressPercent, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// AddBookmark inserts a new bookmark, assigns sync_id, and enqueues it for quote/bookmark sync.
func (r *Repository) AddBookmark(b *models.Bookmark) error {
	now := time.Now().UnixMilli()
	if b.CreatedAt == 0 {
		b.CreatedAt = now
	}
	if b.UpdatedAt == 0 {
		b.UpdatedAt = b.CreatedAt
	}
	if strings.TrimSpace(b.SyncID) == "" {
		uid, err := newQuoteUUID()
		if err != nil {
			return err
		}
		b.SyncID = uid
	}

	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec(`
		INSERT INTO bookmarks (sync_id, book_id, chapter_idx, char_offset, text_anchor, excerpt, note, progress_percent, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, b.SyncID, b.BookID, b.ChapterIdx, b.CharOffset, b.TextAnchor, b.Excerpt, b.Note, b.ProgressPercent, b.CreatedAt, b.UpdatedAt)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	b.ID = id

	if err := enqueueQuoteSyncTx(tx, "quote", b.SyncID, "upsert", map[string]any{
		"uuid":            b.SyncID,
		"kind":            models.QuoteKindBookmark,
		"bookId":          b.BookID,
		"chapterIdx":      b.ChapterIdx,
		"charOffset":      b.CharOffset,
		"textAnchorJson":  b.TextAnchor,
		"text":            b.Excerpt,
		"comment":         b.Note,
		"progressPercent": b.ProgressPercent,
		"createdAt":       b.CreatedAt,
		"updatedAt":       b.UpdatedAt,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteBookmark deletes a bookmark by its ID and enqueues a tombstone for sync.
func (r *Repository) DeleteBookmark(id int64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var syncID string
	_ = tx.QueryRow(`SELECT sync_id FROM bookmarks WHERE id = ?`, id).Scan(&syncID)

	if _, err := tx.Exec(`DELETE FROM bookmarks WHERE id = ?`, id); err != nil {
		return err
	}
	if strings.TrimSpace(syncID) != "" {
		now := time.Now().UnixMilli()
		if err := enqueueQuoteSyncTx(tx, "quote", syncID, "delete", map[string]any{
			"uuid":      syncID,
			"kind":      models.QuoteKindBookmark,
			"deletedAt": now,
			"updatedAt": now,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetSettings loads AppearanceSettings from the settings table, returning defaults if not set.
func (r *Repository) GetSettings() (models.AppearanceSettings, error) {
	defaults := models.DefaultAppearanceSettings()
	var raw string
	err := r.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, appearanceSettingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	if err := json.Unmarshal([]byte(raw), &defaults); err != nil {
		return models.DefaultAppearanceSettings(), nil
	}
	return defaults, nil
}

// SaveSettings persists AppearanceSettings as JSON in the settings table.
func (r *Repository) SaveSettings(s models.AppearanceSettings) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, appearanceSettingsKey, string(data))
	return err
}

// GetSyncPreferences loads SyncPreferences from settings, returning defaults if not configured.
func (r *Repository) GetSyncPreferences() (models.SyncPreferences, error) {
	defaults := models.DefaultSyncPreferences()
	var raw string
	err := r.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, syncPreferencesKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	if err := json.Unmarshal([]byte(raw), &defaults); err != nil {
		return models.DefaultSyncPreferences(), nil
	}
	switch defaults.AutoDownloadMode {
	case "po_only", "all", "manual":
	default:
		defaults.AutoDownloadMode = "po_only"
	}
	return defaults, nil
}

// SaveSyncPreferences persists SyncPreferences as JSON in the settings table.
func (r *Repository) SaveSyncPreferences(p models.SyncPreferences) error {
	switch p.AutoDownloadMode {
	case "po_only", "all", "manual":
	default:
		p.AutoDownloadMode = "po_only"
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, syncPreferencesKey, string(data))
	return err
}

// GetWindowState loads persisted WindowState from settings, returning defaults if not set.
func (r *Repository) GetWindowState() (models.WindowState, error) {
	defaults := models.DefaultWindowState()
	var raw string
	err := r.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, windowStateKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	if err := json.Unmarshal([]byte(raw), &defaults); err != nil {
		return models.DefaultWindowState(), nil
	}
	if defaults.Width <= 0 {
		defaults.Width = models.DefaultWindowWidth
	}
	if defaults.Height <= 0 {
		defaults.Height = models.DefaultWindowHeight
	}
	return defaults, nil
}

// SaveWindowState persists WindowState as JSON in the settings table.
func (r *Repository) SaveWindowState(ws models.WindowState) error {
	if ws.Width <= 0 {
		ws.Width = models.DefaultWindowWidth
	}
	if ws.Height <= 0 {
		ws.Height = models.DefaultWindowHeight
	}
	data, err := json.Marshal(ws)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, windowStateKey, string(data))
	return err
}

// EnqueueSyncTask inserts or updates a deduplicated offline sync task by (action, book_id).
func (r *Repository) EnqueueSyncTask(action string, bookID int64, payloadJSON, lastErr string) error {
	now := time.Now().UnixMilli()
	_, err := r.db.Exec(`
		INSERT INTO sync_queue (action, book_id, payload_json, attempts, last_error, created_at, updated_at)
		VALUES (?, ?, ?, 1, ?, ?, ?)
		ON CONFLICT(action, book_id) DO UPDATE SET
			payload_json = excluded.payload_json,
			attempts = sync_queue.attempts + 1,
			last_error = excluded.last_error,
			updated_at = excluded.updated_at
	`, action, bookID, payloadJSON, lastErr, now, now)
	return err
}

// ListSyncQueue returns pending offline sync tasks ordered oldest-first.
func (r *Repository) ListSyncQueue() ([]models.SyncQueueItem, error) {
	rows, err := r.db.Query(`
		SELECT id, action, book_id, payload_json, attempts, last_error, created_at, updated_at
		FROM sync_queue
		ORDER BY created_at ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.SyncQueueItem, 0)
	for rows.Next() {
		var item models.SyncQueueItem
		if err := rows.Scan(&item.ID, &item.Action, &item.BookID, &item.PayloadJSON, &item.Attempts, &item.LastError, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// DeleteSyncQueueItem removes a completed or obsolete sync queue item.
func (r *Repository) DeleteSyncQueueItem(id int64) error {
	_, err := r.db.Exec(`DELETE FROM sync_queue WHERE id = ?`, id)
	return err
}

// UpdateSyncQueueFailure increments retry attempts and records the latest error.
func (r *Repository) UpdateSyncQueueFailure(id int64, errMsg string) error {
	now := time.Now().UnixMilli()
	_, err := r.db.Exec(`
		UPDATE sync_queue
		SET attempts = attempts + 1, last_error = ?, updated_at = ?
		WHERE id = ?
	`, errMsg, now, id)
	return err
}

// AddSyncEvent appends a sync log entry and retains only the latest maxSyncEvents rows.
func (r *Repository) AddSyncEvent(level, kind, bookTitle, message string) error {
	if level == "" {
		level = "info"
	}
	if kind == "" {
		kind = "sync"
	}
	now := time.Now().UnixMilli()
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`
		INSERT INTO sync_events (level, kind, book_title, message, created_at)
		VALUES (?, ?, ?, ?, ?)
	`, level, kind, bookTitle, message, now); err != nil {
		return err
	}

	if _, err := tx.Exec(`
		DELETE FROM sync_events
		WHERE id NOT IN (
			SELECT id FROM sync_events
			ORDER BY created_at DESC, id DESC
			LIMIT ?
		)
	`, maxSyncEvents); err != nil {
		return err
	}
	return tx.Commit()
}

// ListSyncEvents returns up to limit most recent sync events (defaults to 20).
func (r *Repository) ListSyncEvents(limit int) ([]models.SyncEvent, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.db.Query(`
		SELECT id, level, kind, book_title, message, created_at
		FROM sync_events
		ORDER BY created_at DESC, id DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.SyncEvent, 0)
	for rows.Next() {
		var ev models.SyncEvent
		if err := rows.Scan(&ev.ID, &ev.Level, &ev.Kind, &ev.BookTitle, &ev.Message, &ev.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// ReplaceRemoteBooks atomically replaces the cached list of cloud-only books.
func (r *Repository) ReplaceRemoteBooks(items []models.RemoteBook) error {
	now := time.Now().UnixMilli()
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM remote_books`); err != nil {
		return err
	}

	stmt, err := tx.Prepare(`
		INSERT INTO remote_books (
			drive_file_id, name, size, md5_checksum, modified_ms,
			po_file_id, po_timestamp_ms, po_percent, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, it := range items {
		ts := it.UpdatedAt
		if ts == 0 {
			ts = now
		}
		if _, err := stmt.Exec(
			it.DriveFileID, it.Name, it.Size, it.MD5Checksum, it.ModifiedMs,
			it.PoFileID, it.PoTimestampMs, it.PoPercent, ts,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListRemoteBooks returns cached cloud-only books ordered by .po timestamp (if any) then name.
func (r *Repository) ListRemoteBooks() ([]models.RemoteBook, error) {
	rows, err := r.db.Query(`
		SELECT drive_file_id, name, size, md5_checksum, modified_ms, po_file_id, po_timestamp_ms, po_percent, updated_at
		FROM remote_books
		ORDER BY CASE WHEN po_timestamp_ms > 0 THEN 0 ELSE 1 END, po_timestamp_ms DESC, LOWER(name) ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.RemoteBook, 0)
	for rows.Next() {
		var rb models.RemoteBook
		if err := rows.Scan(
			&rb.DriveFileID, &rb.Name, &rb.Size, &rb.MD5Checksum, &rb.ModifiedMs,
			&rb.PoFileID, &rb.PoTimestampMs, &rb.PoPercent, &rb.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, rb)
	}
	return out, rows.Err()
}

// DeleteRemoteBook removes a book from the remote_books cache (e.g. after downloading locally).
func (r *Repository) DeleteRemoteBook(driveFileID string) error {
	_, err := r.db.Exec(`DELETE FROM remote_books WHERE drive_file_id = ?`, driveFileID)
	return err
}

const opdsCatalogSelectColumns = `id, name, url, username, password, is_builtin, builtin_key, sort_order, last_used_at, created_at, updated_at`

// ListOPDSCatalogs returns all configured OPDS catalogs in display order.
func (r *Repository) ListOPDSCatalogs() ([]models.OPDSCatalog, error) {
	rows, err := r.db.Query(`
		SELECT ` + opdsCatalogSelectColumns + `
		FROM opds_catalogs
		ORDER BY sort_order ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.OPDSCatalog, 0)
	for rows.Next() {
		c, err := scanOPDSCatalog(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetOPDSCatalog returns a single OPDS catalog by ID.
func (r *Repository) GetOPDSCatalog(id int64) (*models.OPDSCatalog, error) {
	row := r.db.QueryRow(`
		SELECT `+opdsCatalogSelectColumns+`
		FROM opds_catalogs
		WHERE id = ?
		LIMIT 1
	`, id)
	c, err := scanOPDSCatalog(row)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// SaveOPDSCatalog inserts a new OPDS catalog or updates an existing one by ID.
func (r *Repository) SaveOPDSCatalog(cat models.OPDSCatalog) (*models.OPDSCatalog, error) {
	now := time.Now().UnixMilli()
	if cat.ID <= 0 {
		var maxOrder int
		_ = r.db.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) FROM opds_catalogs`).Scan(&maxOrder)
		order := cat.SortOrder
		if order <= 0 {
			order = maxOrder + 1
		}
		builtin := 0
		if cat.IsBuiltin {
			builtin = 1
		}
		res, err := r.db.Exec(`
			INSERT INTO opds_catalogs (
				name, url, username, password, is_builtin, builtin_key, sort_order, last_used_at, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?)
		`, cat.Name, cat.URL, cat.Username, cat.Password, builtin, cat.BuiltinKey, order, now, now)
		if err != nil {
			return nil, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return nil, err
		}
		return r.GetOPDSCatalog(id)
	}

	res, err := r.db.Exec(`
		UPDATE opds_catalogs
		SET name = ?, url = ?, username = ?, password = ?, updated_at = ?
		WHERE id = ?
	`, cat.Name, cat.URL, cat.Username, cat.Password, now, cat.ID)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, sql.ErrNoRows
	}
	return r.GetOPDSCatalog(cat.ID)
}

// DeleteOPDSCatalog deletes an OPDS catalog entry by ID.
func (r *Repository) DeleteOPDSCatalog(id int64) error {
	_, err := r.db.Exec(`DELETE FROM opds_catalogs WHERE id = ?`, id)
	return err
}

// TouchOPDSCatalogUsed updates last_used_at timestamp for an OPDS catalog.
func (r *Repository) TouchOPDSCatalogUsed(id int64) error {
	now := time.Now().UnixMilli()
	_, err := r.db.Exec(`UPDATE opds_catalogs SET last_used_at = ? WHERE id = ?`, now, id)
	return err
}

// RestoreDefaultOPDSCatalogs restores missing built-in catalogs without disturbing user catalogs.
func (r *Repository) RestoreDefaultOPDSCatalogs() ([]models.OPDSCatalog, error) {
	now := time.Now().UnixMilli()
	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var maxOrder int
	_ = tx.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) FROM opds_catalogs`).Scan(&maxOrder)

	for _, def := range models.DefaultOPDSCatalogs() {
		var existingID int64
		err := tx.QueryRow(`SELECT id FROM opds_catalogs WHERE builtin_key = ? LIMIT 1`, def.BuiltinKey).Scan(&existingID)
		if errors.Is(err, sql.ErrNoRows) {
			maxOrder++
			if _, insErr := tx.Exec(`
				INSERT INTO opds_catalogs (
					name, url, username, password, is_builtin, builtin_key, sort_order, last_used_at, created_at, updated_at
				) VALUES (?, ?, ?, ?, 1, ?, ?, 0, ?, ?)
			`, def.Name, def.URL, def.Username, def.Password, def.BuiltinKey, maxOrder, now, now); insErr != nil {
				return nil, insErr
			}
		} else if err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.ListOPDSCatalogs()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanOPDSCatalog(s scanner) (models.OPDSCatalog, error) {
	var c models.OPDSCatalog
	var isBuiltin int
	err := s.Scan(
		&c.ID, &c.Name, &c.URL, &c.Username, &c.Password,
		&isBuiltin, &c.BuiltinKey, &c.SortOrder, &c.LastUsedAt, &c.CreatedAt, &c.UpdatedAt,
	)
	c.IsBuiltin = isBuiltin != 0
	return c, err
}

func scanBook(s scanner) (models.Book, error) {
	var b models.Book
	var genresRaw, tagsRaw, settingRaw string
	var normInt, enrichInt int
	err := s.Scan(
		&b.ID, &b.Title, &b.Author, &b.Series, &b.SeriesIndex, &b.Format,
		&b.FilePath, &b.FileHash, &b.FileMD5, &b.CoverURL, &b.DriveFileID, &b.PoFileID, &b.PoSplitIdx, &b.Filename,
		&b.SyncTimestampMs, &b.ChapterIdx, &b.CharOffset, &b.TextAnchor, &b.ProgressPercent,
		&b.AddedAt, &b.LastOpenedAt,
		&b.CatalogTitle, &genresRaw, &b.SequenceName, &b.SequenceNum, &b.CatalogSequence,
		&b.DescriptionRu, &tagsRaw, &settingRaw, &b.CodeCheck, &b.Sverka,
		&normInt, &enrichInt,
	)
	if err != nil {
		return b, err
	}
	b.CatalogGenres = unmarshalStringSliceJSON(genresRaw)
	b.TagsRu = unmarshalStringSliceJSON(tagsRaw)
	b.SettingToneRu = unmarshalStringSliceJSON(settingRaw)
	b.IsMetaNormalized = normInt != 0
	b.IsCatalogEnriched = enrichInt != 0
	return b, nil
}
