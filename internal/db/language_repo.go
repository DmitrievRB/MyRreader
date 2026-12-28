package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"MyRreader/internal/models"
)

var (
	ErrInvalidBookLayerStatus = errors.New("invalid book layer status")
	ErrInvalidVocabEventType  = errors.New("invalid vocab event type")
	ErrEmptyVocabLemma        = errors.New("vocab lemma cannot be empty")
)

// UpsertBookLayer creates or updates a sidecar language layer record.
// Matching priority: file_hash -> layer_id -> book_id.
func (r *Repository) UpsertBookLayer(input models.BookLayer) (*models.BookLayer, error) {
	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = models.BookLayerStatusQueued
	}
	if !models.IsValidBookLayerStatus(status) {
		return nil, ErrInvalidBookLayerStatus
	}

	layerID := strings.TrimSpace(input.LayerID)
	fileHash := models.NormalizeFileHash(input.FileHash)
	fileMD5 := models.NormalizeFileHash(input.FileMD5)
	filename := strings.TrimSpace(input.Filename)
	format := strings.ToLower(strings.TrimSpace(input.Format))
	schemaVer := input.SchemaVersion
	if schemaVer <= 0 {
		schemaVer = models.BookLayerSchemaVersion
	}

	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	existingID := int64(0)
	var existingCreated int64
	if fileHash != "" {
		err = tx.QueryRow(`SELECT id, created_at FROM book_layers WHERE LOWER(file_hash) = LOWER(?) LIMIT 1`, fileHash).
			Scan(&existingID, &existingCreated)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	if existingID == 0 && layerID != "" {
		err = tx.QueryRow(`SELECT id, created_at FROM book_layers WHERE layer_id = ? LIMIT 1`, layerID).
			Scan(&existingID, &existingCreated)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	if existingID == 0 && input.BookID > 0 {
		err = tx.QueryRow(`SELECT id, created_at FROM book_layers WHERE book_id = ? LIMIT 1`, input.BookID).
			Scan(&existingID, &existingCreated)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}

	now := time.Now().UnixMilli()
	updatedAt := input.UpdatedAt
	if updatedAt <= 0 {
		updatedAt = now
	}

	if existingID > 0 {
		if _, err := tx.Exec(`
			UPDATE book_layers
			SET book_id = ?, layer_id = ?, schema_version = ?, status = ?,
			    file_hash = ?, file_md5 = ?, filename = ?, format = ?,
			    local_path = ?, drive_file_id = ?, generator_engine = ?, generator_model = ?,
			    entries_count = ?, error_message = ?, updated_at = ?
			WHERE id = ?
		`, nullableBookID(input.BookID), layerID, schemaVer, status,
			fileHash, fileMD5, filename, format,
			strings.TrimSpace(input.LocalPath), strings.TrimSpace(input.DriveFileID),
			strings.TrimSpace(input.GeneratorEngine), strings.TrimSpace(input.GeneratorModel),
			input.EntriesCount, input.ErrorMessage, updatedAt, existingID); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return r.GetBookLayerByID(existingID)
	}

	createdAt := input.CreatedAt
	if createdAt <= 0 {
		createdAt = now
	}
	res, err := tx.Exec(`
		INSERT INTO book_layers (
			book_id, layer_id, schema_version, status, file_hash, file_md5, filename, format,
			local_path, drive_file_id, generator_engine, generator_model,
			entries_count, error_message, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, nullableBookID(input.BookID), layerID, schemaVer, status, fileHash, fileMD5, filename, format,
		strings.TrimSpace(input.LocalPath), strings.TrimSpace(input.DriveFileID),
		strings.TrimSpace(input.GeneratorEngine), strings.TrimSpace(input.GeneratorModel),
		input.EntriesCount, input.ErrorMessage, createdAt, updatedAt)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetBookLayerByID(id)
}

func scanBookLayer(scanner interface{ Scan(...any) error }) (*models.BookLayer, error) {
	var l models.BookLayer
	var bookID sql.NullInt64
	if err := scanner.Scan(
		&l.ID, &bookID, &l.LayerID, &l.SchemaVersion, &l.Status,
		&l.FileHash, &l.FileMD5, &l.Filename, &l.Format,
		&l.LocalPath, &l.DriveFileID, &l.GeneratorEngine, &l.GeneratorModel,
		&l.EntriesCount, &l.ErrorMessage, &l.CreatedAt, &l.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if bookID.Valid {
		l.BookID = bookID.Int64
	}
	return &l, nil
}

const bookLayerSelectCols = `
	id, book_id, layer_id, schema_version, status,
	file_hash, file_md5, filename, format,
	local_path, drive_file_id, generator_engine, generator_model,
	entries_count, error_message, created_at, updated_at
`

// GetBookLayerByID fetches a book layer by its primary key.
func (r *Repository) GetBookLayerByID(id int64) (*models.BookLayer, error) {
	row := r.db.QueryRow(`SELECT `+bookLayerSelectCols+` FROM book_layers WHERE id = ? LIMIT 1`, id)
	l, err := scanBookLayer(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return l, err
}

// GetBookLayerByBookID fetches the book layer attached to bookID.
func (r *Repository) GetBookLayerByBookID(bookID int64) (*models.BookLayer, error) {
	row := r.db.QueryRow(`SELECT `+bookLayerSelectCols+` FROM book_layers WHERE book_id = ? ORDER BY updated_at DESC, id DESC LIMIT 1`, bookID)
	l, err := scanBookLayer(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return l, err
}

// GetBookLayerByFileHash fetches a book layer matching the given SHA-256 hash.
func (r *Repository) GetBookLayerByFileHash(fileHash string) (*models.BookLayer, error) {
	norm := models.NormalizeFileHash(fileHash)
	if norm == "" {
		return nil, nil
	}
	row := r.db.QueryRow(`SELECT `+bookLayerSelectCols+` FROM book_layers WHERE LOWER(file_hash) = LOWER(?) ORDER BY updated_at DESC, id DESC LIMIT 1`, norm)
	l, err := scanBookLayer(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return l, err
}

// ListBookLayersByStatus returns book layers filtered by status.
func (r *Repository) ListBookLayersByStatus(status string) ([]models.BookLayer, error) {
	rows, err := r.db.Query(`SELECT `+bookLayerSelectCols+` FROM book_layers WHERE status = ? ORDER BY updated_at ASC, id ASC`, strings.TrimSpace(status))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.BookLayer
	for rows.Next() {
		l, err := scanBookLayer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *l)
	}
	return out, rows.Err()
}

// ListAllBookLayers returns all book layers ordered by most recently updated first.
func (r *Repository) ListAllBookLayers() ([]models.BookLayer, error) {
	rows, err := r.db.Query(`SELECT ` + bookLayerSelectCols + ` FROM book_layers ORDER BY updated_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.BookLayer
	for rows.Next() {
		l, err := scanBookLayer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *l)
	}
	return out, rows.Err()
}

// UpdateBookLayerStatus updates the status and error_message of an existing book layer.
func (r *Repository) UpdateBookLayerStatus(id int64, status, errorMsg string) error {
	if !models.IsValidBookLayerStatus(status) {
		return ErrInvalidBookLayerStatus
	}
	_, err := r.db.Exec(`UPDATE book_layers SET status = ?, error_message = ?, updated_at = ? WHERE id = ?`,
		status, errorMsg, time.Now().UnixMilli(), id)
	return err
}

// RelinkOrphanBookLayers attaches unlinked book layers (book_id IS NULL) to local books
// strictly following the matching chain: file_hash -> file_md5 -> filename.
func (r *Repository) RelinkOrphanBookLayers() (int, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.Query(`SELECT id, file_hash, file_md5, filename FROM book_layers WHERE book_id IS NULL`)
	if err != nil {
		return 0, err
	}
	type orphanLayer struct {
		id       int64
		fileHash string
		fileMD5  string
		filename string
	}
	var orphans []orphanLayer
	for rows.Next() {
		var o orphanLayer
		if err := rows.Scan(&o.id, &o.fileHash, &o.fileMD5, &o.filename); err != nil {
			rows.Close()
			return 0, err
		}
		orphans = append(orphans, o)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()

	now := time.Now().UnixMilli()
	linked := 0
	for _, o := range orphans {
		bookID := findLocalBookByHashMD5FilenameTx(tx, o.fileHash, o.fileMD5, o.filename)
		if bookID <= 0 {
			continue
		}
		if _, err := tx.Exec(`UPDATE book_layers SET book_id = ?, updated_at = ? WHERE id = ?`, bookID, now, o.id); err != nil {
			return 0, err
		}
		linked++
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return linked, nil
}

func findLocalBookByHashMD5FilenameTx(tx *sql.Tx, fileHash, fileMD5, filename string) int64 {
	if h := models.NormalizeFileHash(fileHash); h != "" {
		var id int64
		err := tx.QueryRow(`SELECT id FROM books WHERE file_hash != '' AND LOWER(file_hash) = LOWER(?) LIMIT 1`, h).Scan(&id)
		if err == nil {
			return id
		}
	}
	if m := models.NormalizeFileHash(fileMD5); m != "" {
		var id int64
		err := tx.QueryRow(`SELECT id FROM books WHERE file_md5 != '' AND LOWER(file_md5) = LOWER(?) LIMIT 1`, m).Scan(&id)
		if err == nil {
			return id
		}
	}
	if fn := strings.TrimSpace(filename); fn != "" {
		var id int64
		err := tx.QueryRow(`SELECT id FROM books WHERE filename != '' AND LOWER(filename) = LOWER(?) LIMIT 1`, fn).Scan(&id)
		if err == nil {
			return id
		}
	}
	return 0
}

// RecordVocabEvent appends an immutable vocabulary event, enforces idempotency by event_uuid
// and 24-hour deduplication for exposure events by (book_file_hash, entry_id), optionally
// enqueues it for Google Drive sync, and rebuilds the deterministic vocab_words projection.
// Returns (event, word, inserted, err).
func (r *Repository) RecordVocabEvent(input models.RecordVocabEventInput, enqueueSync bool) (*models.VocabEvent, *models.VocabWord, bool, error) {
	lemma := models.NormalizeVocabLemma(input.Lemma)
	if lemma == "" {
		return nil, nil, false, ErrEmptyVocabLemma
	}
	eventType := strings.TrimSpace(input.Type)
	if !models.IsValidVocabEventType(eventType) {
		return nil, nil, false, ErrInvalidVocabEventType
	}

	now := time.Now().UnixMilli()
	ts := input.TimestampMs
	if ts <= 0 {
		ts = now
	}
	evUUID := strings.TrimSpace(input.EventUUID)
	if evUUID == "" {
		var err error
		evUUID, err = newQuoteUUID()
		if err != nil {
			return nil, nil, false, err
		}
	}
	bookFileHash := models.NormalizeFileHash(input.BookFileHash)
	bookFileMD5 := models.NormalizeFileHash(input.BookFileMD5)
	entryID := strings.TrimSpace(input.EntryID)
	deviceID := strings.TrimSpace(input.DeviceID)
	displayText := strings.TrimSpace(input.DisplayText)

	tx, err := r.db.Begin()
	if err != nil {
		return nil, nil, false, err
	}
	defer func() { _ = tx.Rollback() }()

	// 1. Idempotency check by UNIQUE(event_uuid).
	if existing, err := getVocabEventByUUIDTx(tx, evUUID); err != nil {
		return nil, nil, false, err
	} else if existing != nil {
		word, err := getVocabWordTx(tx, existing.Lemma)
		if err != nil {
			return nil, nil, false, err
		}
		if err := tx.Commit(); err != nil {
			return nil, nil, false, err
		}
		return existing, word, false, nil
	}

	// 2. 24-hour deduplication for exposure events on (book_file_hash, entry_id).
	if eventType == models.VocabEventExposure && bookFileHash != "" && entryID != "" {
		minTs := ts - models.VocabExposureCooldownMs
		maxTs := ts + models.VocabExposureCooldownMs
		var hit int
		err := tx.QueryRow(`
			SELECT 1 FROM vocab_events
			WHERE book_file_hash = ? AND entry_id = ? AND type = ?
			  AND timestamp_ms > ? AND timestamp_ms < ?
			LIMIT 1
		`, bookFileHash, entryID, models.VocabEventExposure, minTs, maxTs).Scan(&hit)
		if err == nil {
			word, err := getVocabWordTx(tx, lemma)
			if err != nil {
				return nil, nil, false, err
			}
			if err := tx.Commit(); err != nil {
				return nil, nil, false, err
			}
			return nil, word, false, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, nil, false, err
		}
	}

	// 3. Resolve entity_uuid.
	entityUUID := strings.TrimSpace(input.EntityUUID)
	if entityUUID == "" {
		existingWord, err := getVocabWordTx(tx, lemma)
		if err != nil {
			return nil, nil, false, err
		}
		if existingWord != nil && existingWord.EntityUUID != "" {
			entityUUID = existingWord.EntityUUID
		} else {
			entityUUID, err = newQuoteUUID()
			if err != nil {
				return nil, nil, false, err
			}
		}
	}

	// 4. Insert append-only event.
	res, err := tx.Exec(`
		INSERT INTO vocab_events (
			event_uuid, entity_uuid, lemma, book_file_hash, book_file_md5,
			entry_id, type, timestamp_ms, device_id, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, evUUID, entityUUID, lemma, bookFileHash, bookFileMD5, entryID, eventType, ts, deviceID, now)
	if err != nil {
		return nil, nil, false, err
	}
	evID, err := res.LastInsertId()
	if err != nil {
		return nil, nil, false, err
	}

	event := &models.VocabEvent{
		ID:           evID,
		EventUUID:    evUUID,
		EntityUUID:   entityUUID,
		Lemma:        lemma,
		BookFileHash: bookFileHash,
		BookFileMD5:  bookFileMD5,
		EntryID:      entryID,
		Type:         eventType,
		TimestampMs:  ts,
		DeviceID:     deviceID,
		CreatedAt:    now,
	}

	// 5. Optional sync queue enqueue.
	if enqueueSync {
		payloadBytes, err := json.Marshal(event)
		if err != nil {
			return nil, nil, false, err
		}
		if _, err := tx.Exec(`
			INSERT INTO vocab_sync_queue (event_uuid, payload_json, attempts, last_error, created_at, updated_at)
			VALUES (?, ?, 0, '', ?, ?)
			ON CONFLICT(event_uuid) DO NOTHING
		`, evUUID, string(payloadBytes), now, now); err != nil {
			return nil, nil, false, err
		}
	}

	// 6. Rebuild deterministic projection for this lemma.
	word, err := rebuildVocabWordProjectionTx(tx, lemma, displayText, entityUUID, now)
	if err != nil {
		return nil, nil, false, err
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, false, err
	}
	return event, word, true, nil
}

// RebuildVocabWordProjection recomputes and persists vocab_words for a single lemma.
func (r *Repository) RebuildVocabWordProjection(lemma string) (*models.VocabWord, error) {
	norm := models.NormalizeVocabLemma(lemma)
	if norm == "" {
		return nil, ErrEmptyVocabLemma
	}
	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	word, err := rebuildVocabWordProjectionTx(tx, norm, "", "", time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return word, nil
}

// RebuildAllVocabProjections recomputes vocab_words for all distinct lemmas in vocab_events.
func (r *Repository) RebuildAllVocabProjections() (int, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.Query(`SELECT DISTINCT lemma FROM vocab_events ORDER BY lemma ASC`)
	if err != nil {
		return 0, err
	}
	var lemmas []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			rows.Close()
			return 0, err
		}
		lemmas = append(lemmas, l)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()

	now := time.Now().UnixMilli()
	for _, lemma := range lemmas {
		if _, err := rebuildVocabWordProjectionTx(tx, lemma, "", "", now); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(lemmas), nil
}

func rebuildVocabWordProjectionTx(tx *sql.Tx, normLemma, displayText, fallbackEntityUUID string, now int64) (*models.VocabWord, error) {
	events, err := listVocabEventsForLemmaTx(tx, normLemma)
	if err != nil {
		return nil, err
	}
	if len(events) == 0 {
		return nil, nil
	}

	existing, err := getVocabWordTx(tx, normLemma)
	if err != nil {
		return nil, err
	}
	if fallbackEntityUUID == "" && existing != nil {
		fallbackEntityUUID = existing.EntityUUID
	}
	projected := models.ProjectVocabWord(normLemma, fallbackEntityUUID, events)
	if projected.EntityUUID == "" {
		projected.EntityUUID, err = newQuoteUUID()
		if err != nil {
			return nil, err
		}
	}
	finalDisplay := strings.TrimSpace(displayText)
	if finalDisplay == "" && existing != nil {
		finalDisplay = existing.DisplayText
	}
	projected.DisplayText = finalDisplay
	if projected.UpdatedAt <= 0 {
		projected.UpdatedAt = now
	}
	quietInt := 0
	if projected.QuietMode {
		quietInt = 1
	}

	if existing != nil {
		if _, err := tx.Exec(`
			UPDATE vocab_words
			SET entity_uuid = ?, display_text = ?, status = ?, quiet_mode = ?,
			    exposure_count = ?, cycle_exposures = ?, streak_without_hint = ?,
			    hint_count = ?, check_pass_count = ?, check_fail_count = ?, check_skip_count = ?,
			    last_seen_at = ?, last_event_at = ?, last_event_uuid = ?, updated_at = ?
			WHERE id = ?
		`, projected.EntityUUID, projected.DisplayText, projected.Status, quietInt,
			projected.ExposureCount, projected.CycleExposures, projected.StreakWithoutHint,
			projected.HintCount, projected.CheckPassCount, projected.CheckFailCount, projected.CheckSkipCount,
			projected.LastSeenAt, projected.LastEventAt, projected.LastEventUUID, projected.UpdatedAt, existing.ID); err != nil {
			return nil, err
		}
		projected.ID = existing.ID
		return &projected, nil
	}

	res, err := tx.Exec(`
		INSERT INTO vocab_words (
			entity_uuid, lemma, display_text, status, quiet_mode,
			exposure_count, cycle_exposures, streak_without_hint,
			hint_count, check_pass_count, check_fail_count, check_skip_count,
			last_seen_at, last_event_at, last_event_uuid, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, projected.EntityUUID, projected.Lemma, projected.DisplayText, projected.Status, quietInt,
		projected.ExposureCount, projected.CycleExposures, projected.StreakWithoutHint,
		projected.HintCount, projected.CheckPassCount, projected.CheckFailCount, projected.CheckSkipCount,
		projected.LastSeenAt, projected.LastEventAt, projected.LastEventUUID, projected.UpdatedAt)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	projected.ID = id
	return &projected, nil
}

const vocabWordSelectCols = `
	id, entity_uuid, lemma, display_text, status, quiet_mode,
	exposure_count, cycle_exposures, streak_without_hint,
	hint_count, check_pass_count, check_fail_count, check_skip_count,
	last_seen_at, last_event_at, last_event_uuid, updated_at
`

func scanVocabWord(scanner interface{ Scan(...any) error }) (*models.VocabWord, error) {
	var w models.VocabWord
	var quietInt int
	if err := scanner.Scan(
		&w.ID, &w.EntityUUID, &w.Lemma, &w.DisplayText, &w.Status, &quietInt,
		&w.ExposureCount, &w.CycleExposures, &w.StreakWithoutHint,
		&w.HintCount, &w.CheckPassCount, &w.CheckFailCount, &w.CheckSkipCount,
		&w.LastSeenAt, &w.LastEventAt, &w.LastEventUUID, &w.UpdatedAt,
	); err != nil {
		return nil, err
	}
	w.QuietMode = quietInt == 1
	return &w, nil
}

func getVocabWordTx(tx *sql.Tx, normLemma string) (*models.VocabWord, error) {
	row := tx.QueryRow(`SELECT `+vocabWordSelectCols+` FROM vocab_words WHERE lemma = ? LIMIT 1`, normLemma)
	w, err := scanVocabWord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return w, err
}

// GetVocabWord returns the projected state for lemma, or nil if unseen.
func (r *Repository) GetVocabWord(lemma string) (*models.VocabWord, error) {
	norm := models.NormalizeVocabLemma(lemma)
	if norm == "" {
		return nil, nil
	}
	row := r.db.QueryRow(`SELECT `+vocabWordSelectCols+` FROM vocab_words WHERE lemma = ? LIMIT 1`, norm)
	w, err := scanVocabWord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return w, err
}

// ListVocabWords returns all projected vocabulary words ordered by lemma.
func (r *Repository) ListVocabWords() ([]models.VocabWord, error) {
	rows, err := r.db.Query(`SELECT ` + vocabWordSelectCols + ` FROM vocab_words ORDER BY lemma ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.VocabWord
	for rows.Next() {
		w, err := scanVocabWord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *w)
	}
	return out, rows.Err()
}

const vocabEventSelectCols = `
	id, event_uuid, entity_uuid, lemma, book_file_hash, book_file_md5,
	entry_id, type, timestamp_ms, device_id, created_at
`

func scanVocabEvent(scanner interface{ Scan(...any) error }) (*models.VocabEvent, error) {
	var e models.VocabEvent
	if err := scanner.Scan(
		&e.ID, &e.EventUUID, &e.EntityUUID, &e.Lemma, &e.BookFileHash, &e.BookFileMD5,
		&e.EntryID, &e.Type, &e.TimestampMs, &e.DeviceID, &e.CreatedAt,
	); err != nil {
		return nil, err
	}
	return &e, nil
}

func getVocabEventByUUIDTx(tx *sql.Tx, evUUID string) (*models.VocabEvent, error) {
	row := tx.QueryRow(`SELECT `+vocabEventSelectCols+` FROM vocab_events WHERE event_uuid = ? LIMIT 1`, evUUID)
	e, err := scanVocabEvent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return e, err
}

func listVocabEventsForLemmaTx(tx *sql.Tx, normLemma string) ([]models.VocabEvent, error) {
	rows, err := tx.Query(`
		SELECT `+vocabEventSelectCols+`
		FROM vocab_events
		WHERE lemma = ?
		ORDER BY timestamp_ms ASC, event_uuid ASC
	`, normLemma)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.VocabEvent
	for rows.Next() {
		e, err := scanVocabEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

// ListVocabEventsForLemma returns all immutable events for lemma sorted by (timestamp_ms, event_uuid).
func (r *Repository) ListVocabEventsForLemma(lemma string) ([]models.VocabEvent, error) {
	norm := models.NormalizeVocabLemma(lemma)
	if norm == "" {
		return nil, nil
	}
	rows, err := r.db.Query(`
		SELECT `+vocabEventSelectCols+`
		FROM vocab_events
		WHERE lemma = ?
		ORDER BY timestamp_ms ASC, event_uuid ASC
	`, norm)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.VocabEvent
	for rows.Next() {
		e, err := scanVocabEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

// ListPendingVocabSyncQueue returns queued vocabulary events ordered oldest first.
func (r *Repository) ListPendingVocabSyncQueue() ([]models.VocabSyncQueueItem, error) {
	rows, err := r.db.Query(`
		SELECT id, event_uuid, payload_json, attempts, last_error, created_at, updated_at
		FROM vocab_sync_queue
		ORDER BY created_at ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.VocabSyncQueueItem
	for rows.Next() {
		var item models.VocabSyncQueueItem
		if err := rows.Scan(&item.ID, &item.EventUUID, &item.PayloadJSON, &item.Attempts, &item.LastError, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// DeleteVocabSyncQueueItem removes a successfully uploaded item from vocab_sync_queue.
func (r *Repository) DeleteVocabSyncQueueItem(id int64) error {
	_, err := r.db.Exec(`DELETE FROM vocab_sync_queue WHERE id = ?`, id)
	return err
}

// MarkVocabSyncFailure records an upload failure for a queued vocab event so it retries later.
func (r *Repository) MarkVocabSyncFailure(id int64, lastError string) error {
	_, err := r.db.Exec(`
		UPDATE vocab_sync_queue
		SET attempts = attempts + 1, last_error = ?, updated_at = ?
		WHERE id = ?
	`, lastError, time.Now().UnixMilli(), id)
	return err
}

// ApplyIncomingVocabEvents appends remote vocabulary events into vocab_events using strictly
// UNIQUE(event_uuid) idempotency (without dropping colliding 24h exposures, so Event-Sourced
// projection converges identically across devices), never re-enqueues them into vocab_sync_queue,
// and rebuilds vocab_words for every affected lemma inside a single transaction.
func (r *Repository) ApplyIncomingVocabEvents(events []models.VocabSyncEvent, defaultDeviceID string) (int, error) {
	if len(events) == 0 {
		return 0, nil
	}
	fallbackDevice := strings.TrimSpace(defaultDeviceID)
	now := time.Now().UnixMilli()

	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	affectedLemmas := make(map[string]string) // normLemma -> fallback entityUUID
	applied := 0
	for _, raw := range events {
		evUUID := strings.TrimSpace(raw.EventUUID)
		lemma := models.NormalizeVocabLemma(raw.Lemma)
		eventType := strings.TrimSpace(raw.Type)
		if evUUID == "" || lemma == "" || !models.IsValidVocabEventType(eventType) || raw.TimestampMs <= 0 {
			continue
		}
		entityUUID := strings.TrimSpace(raw.EntityUUID)
		if entityUUID == "" {
			if prev, ok := affectedLemmas[lemma]; ok && prev != "" {
				entityUUID = prev
			} else if existingWord, err := getVocabWordTx(tx, lemma); err == nil && existingWord != nil && existingWord.EntityUUID != "" {
				entityUUID = existingWord.EntityUUID
			} else {
				entityUUID, err = newQuoteUUID()
				if err != nil {
					return 0, err
				}
			}
		}
		deviceID := strings.TrimSpace(raw.DeviceID)
		if deviceID == "" {
			deviceID = fallbackDevice
		}
		res, err := tx.Exec(`
			INSERT OR IGNORE INTO vocab_events (
				event_uuid, entity_uuid, lemma, book_file_hash, book_file_md5,
				entry_id, type, timestamp_ms, device_id, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, evUUID, entityUUID, lemma,
			models.NormalizeFileHash(raw.BookFileHash),
			models.NormalizeFileHash(raw.BookFileMD5),
			strings.TrimSpace(raw.EntryID),
			eventType, raw.TimestampMs, deviceID, now)
		if err != nil {
			return 0, err
		}
		rows, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		if rows > 0 {
			applied++
			if _, seen := affectedLemmas[lemma]; !seen {
				affectedLemmas[lemma] = entityUUID
			}
		}
	}

	for lemma, fallbackEntity := range affectedLemmas {
		if _, err := rebuildVocabWordProjectionTx(tx, lemma, "", fallbackEntity, now); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return applied, nil
}

const languageSettingsKey = "language_layer_settings"

// GetLanguageSettings loads English-in-Context preferences from SQLite, returning defaults when unset.
func (r *Repository) GetLanguageSettings() (models.LanguageSettings, error) {
	defaults := models.DefaultLanguageSettings()
	var raw string
	err := r.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, languageSettingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	if err := json.Unmarshal([]byte(raw), &defaults); err != nil {
		return models.DefaultLanguageSettings(), nil
	}
	return models.NormalizeLanguageSettings(defaults), nil
}

// SaveLanguageSettings persists English-in-Context preferences into the settings table.
func (r *Repository) SaveLanguageSettings(cfg models.LanguageSettings) error {
	normalized := models.NormalizeLanguageSettings(cfg)
	raw, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, languageSettingsKey, string(raw))
	return err
}

// SelectSilentWordsForCheck selects 3..5 silent words with an open exposure cycle
// (cycle_exposures < VocabExposureCycleTarget) that were exposed in the given book
// and belong to the completed reading window (matched by windowEntryIDs or windowLemmas).
// Returns an empty slice when fewer than minCount eligible words exist.
func (r *Repository) SelectSilentWordsForCheck(
	bookFileHash string,
	windowEntryIDs []string,
	windowLemmas []string,
	minCount int,
	maxCount int,
) ([]models.VocabWord, error) {
	normHash := models.NormalizeFileHash(bookFileHash)
	if normHash == "" {
		return []models.VocabWord{}, nil
	}
	if maxCount <= 0 {
		maxCount = models.WordCheckMaxItems
	}
	if minCount < 0 {
		minCount = models.WordCheckMinItems
	}
	if minCount > maxCount {
		minCount = maxCount
	}

	cleanEntries := dedupeStringsTrim(windowEntryIDs, false)
	cleanLemmas := dedupeStringsTrim(windowLemmas, true)
	if len(cleanEntries) == 0 && len(cleanLemmas) == 0 {
		return []models.VocabWord{}, nil
	}

	var b strings.Builder
	args := make([]any, 0, len(cleanEntries)+len(cleanLemmas)+6)
	b.WriteString(`SELECT `)
	b.WriteString(vocabWordSelectCols)
	b.WriteString(` FROM vocab_words w WHERE w.status = ? AND w.cycle_exposures < ?`)
	args = append(args, models.VocabStatusSilent, models.VocabExposureCycleTarget)

	if len(cleanLemmas) > 0 {
		b.WriteString(` AND w.lemma IN (`)
		writePlaceholders(&b, len(cleanLemmas))
		b.WriteString(`)`)
		for _, lemma := range cleanLemmas {
			args = append(args, lemma)
		}
	}

	b.WriteString(` AND EXISTS (SELECT 1 FROM vocab_events e WHERE e.lemma = w.lemma AND e.book_file_hash = ? AND e.type = ?`)
	args = append(args, normHash, models.VocabEventExposure)
	if len(cleanEntries) > 0 {
		b.WriteString(` AND e.entry_id IN (`)
		writePlaceholders(&b, len(cleanEntries))
		b.WriteString(`)`)
		for _, id := range cleanEntries {
			args = append(args, id)
		}
	}
	b.WriteString(`)`)

	b.WriteString(` ORDER BY w.check_pass_count ASC, w.quiet_mode ASC, w.cycle_exposures DESC, w.last_seen_at DESC, w.lemma ASC LIMIT ?`)
	args = append(args, maxCount)

	rows, err := r.db.Query(b.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.VocabWord, 0, maxCount)
	for rows.Next() {
		w, err := scanVocabWord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) < minCount {
		return []models.VocabWord{}, nil
	}
	return out, nil
}

func dedupeStringsTrim(items []string, lowercase bool) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		val := strings.TrimSpace(raw)
		if lowercase {
			val = models.NormalizeVocabLemma(val)
		}
		if val == "" {
			continue
		}
		if _, ok := seen[val]; ok {
			continue
		}
		seen[val] = struct{}{}
		out = append(out, val)
	}
	return out
}

func writePlaceholders(b *strings.Builder, count int) {
	for i := 0; i < count; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('?')
	}
}
