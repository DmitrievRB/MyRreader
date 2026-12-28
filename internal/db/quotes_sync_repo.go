package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"MyRreader/internal/models"
)

const quoteSyncDeviceIDSettingKey = "quote_sync_device_id"

// GetOrCreateQuoteDeviceID returns a persistent device identifier for quote sync packets.
func (r *Repository) GetOrCreateQuoteDeviceID(prefix string) (string, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		prefix = "pc"
	}
	var existing string
	err := r.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, quoteSyncDeviceIDSettingKey).Scan(&existing)
	if err == nil && strings.TrimSpace(existing) != "" {
		return strings.TrimSpace(existing), nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	uid, err := newQuoteUUID()
	if err != nil {
		return "", err
	}
	deviceID := prefix + "-" + strings.ReplaceAll(uid, "-", "")[:8]
	_, err = r.db.Exec(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = COALESCE(NULLIF(settings.value, ''), excluded.value)
	`, quoteSyncDeviceIDSettingKey, deviceID)
	if err != nil {
		return "", err
	}
	if err := r.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, quoteSyncDeviceIDSettingKey).Scan(&existing); err == nil && strings.TrimSpace(existing) != "" {
		return strings.TrimSpace(existing), nil
	}
	return deviceID, nil
}

// BackfillBookmarkSyncIDs ensures legacy bookmarks created before Stage 8D have sync_id/updated_at and are queued once.
func (r *Repository) BackfillBookmarkSyncIDs() error {
	rows, err := r.db.Query(`
		SELECT id, book_id, chapter_idx, char_offset, text_anchor, excerpt, note, progress_percent, created_at, updated_at
		FROM bookmarks
		WHERE sync_id = ''
	`)
	if err != nil {
		return err
	}
	defer rows.Close()

	type rowData struct {
		b models.Bookmark
	}
	var pending []rowData
	for rows.Next() {
		var b models.Bookmark
		if err := rows.Scan(&b.ID, &b.BookID, &b.ChapterIdx, &b.CharOffset, &b.TextAnchor, &b.Excerpt, &b.Note, &b.ProgressPercent, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return err
		}
		pending = append(pending, rowData{b: b})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}

	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UnixMilli()
	for _, it := range pending {
		uid, err := newQuoteUUID()
		if err != nil {
			return err
		}
		upd := it.b.UpdatedAt
		if upd <= 0 {
			upd = it.b.CreatedAt
		}
		if upd <= 0 {
			upd = now
		}
		if _, err := tx.Exec(`UPDATE bookmarks SET sync_id = ?, updated_at = ? WHERE id = ? AND sync_id = ''`, uid, upd, it.b.ID); err != nil {
			return err
		}
		if err := enqueueQuoteSyncTx(tx, "quote", uid, "upsert", map[string]any{
			"uuid":            uid,
			"kind":            models.QuoteKindBookmark,
			"bookId":          it.b.BookID,
			"chapterIdx":      it.b.ChapterIdx,
			"charOffset":      it.b.CharOffset,
			"textAnchorJson":  it.b.TextAnchor,
			"text":            it.b.Excerpt,
			"comment":         it.b.Note,
			"progressPercent": it.b.ProgressPercent,
			"createdAt":       it.b.CreatedAt,
			"updatedAt":       upd,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// EnsureBookmarksSeededForTransport queues all existing bookmarks once per transport ID so
// switching transports (e.g. from gdrive_legacy to yandex) never leaves already-assigned
// bookmarks stranded on the old transport.
func (r *Repository) EnsureBookmarksSeededForTransport(transportID string) (int, error) {
	tid := strings.TrimSpace(transportID)
	if tid == "" {
		return 0, nil
	}
	settingKey := "bookmarks_seeded_v1_" + tid
	var flag string
	err := r.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, settingKey).Scan(&flag)
	if err == nil && strings.TrimSpace(flag) == "1" {
		return 0, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}

	queued, err := r.EnqueueAllBookmarksForSync()
	if err != nil {
		return 0, err
	}
	if _, err := r.db.Exec(`
		INSERT INTO settings (key, value) VALUES (?, '1')
		ON CONFLICT(key) DO UPDATE SET value = '1'
	`, settingKey); err != nil {
		return queued, err
	}
	return queued, nil
}

// EnqueueAllBookmarksForSync idempotently enqueues every bookmark in the bookmarks table
// into quote_sync_queue, assigning sync_id if empty.
func (r *Repository) EnqueueAllBookmarksForSync() (int, error) {
	rows, err := r.db.Query(`
		SELECT id, sync_id, book_id, chapter_idx, char_offset, text_anchor, excerpt, note, progress_percent, created_at, updated_at
		FROM bookmarks
	`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var items []models.Bookmark
	for rows.Next() {
		var b models.Bookmark
		if err := rows.Scan(&b.ID, &b.SyncID, &b.BookID, &b.ChapterIdx, &b.CharOffset, &b.TextAnchor, &b.Excerpt, &b.Note, &b.ProgressPercent, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return 0, err
		}
		items = append(items, b)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(items) == 0 {
		return 0, nil
	}

	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UnixMilli()
	count := 0
	for _, b := range items {
		uid := strings.TrimSpace(b.SyncID)
		upd := b.UpdatedAt
		if upd <= 0 {
			upd = b.CreatedAt
		}
		if upd <= 0 {
			upd = now
		}
		if uid == "" {
			uid, err = newQuoteUUID()
			if err != nil {
				return 0, err
			}
			if _, err := tx.Exec(`UPDATE bookmarks SET sync_id = ?, updated_at = ? WHERE id = ?`, uid, upd, b.ID); err != nil {
				return 0, err
			}
		} else if b.UpdatedAt <= 0 {
			if _, err := tx.Exec(`UPDATE bookmarks SET updated_at = ? WHERE id = ?`, upd, b.ID); err != nil {
				return 0, err
			}
		}
		if err := enqueueQuoteSyncTx(tx, "quote", uid, "upsert", map[string]any{
			"uuid":            uid,
			"kind":            models.QuoteKindBookmark,
			"bookId":          b.BookID,
			"chapterIdx":      b.ChapterIdx,
			"charOffset":      b.CharOffset,
			"textAnchorJson":  b.TextAnchor,
			"text":            b.Excerpt,
			"comment":         b.Note,
			"progressPercent": b.ProgressPercent,
			"createdAt":       b.CreatedAt,
			"updatedAt":       upd,
		}); err != nil {
			return 0, err
		}
		count++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return count, nil
}

// EnqueueAllQuotesAndBookmarksForSync idempotently enqueues all active quotes, tags, and
// bookmarks into quote_sync_queue (used when switching to a different sync transport).
func (r *Repository) EnqueueAllQuotesAndBookmarksForSync() (int, error) {
	bmCount, err := r.EnqueueAllBookmarksForSync()
	if err != nil {
		return 0, err
	}

	tx, err := r.db.Begin()
	if err != nil {
		return bmCount, err
	}
	defer func() { _ = tx.Rollback() }()

	total := bmCount

	tRows, err := tx.Query(`SELECT uuid, name, normalized_name, is_anchor, updated_at FROM quote_tags WHERE deleted_at = 0`)
	if err != nil {
		return total, err
	}
	type tagRow struct {
		uuid, name, norm string
		isAnchor         int
		updatedAt        int64
	}
	var tags []tagRow
	for tRows.Next() {
		var tr tagRow
		if err := tRows.Scan(&tr.uuid, &tr.name, &tr.norm, &tr.isAnchor, &tr.updatedAt); err != nil {
			tRows.Close()
			return total, err
		}
		tags = append(tags, tr)
	}
	if err := tRows.Err(); err != nil {
		tRows.Close()
		return total, err
	}
	tRows.Close()

	for _, tr := range tags {
		if strings.TrimSpace(tr.uuid) == "" {
			continue
		}
		if err := enqueueQuoteSyncTx(tx, "tag", tr.uuid, "upsert", map[string]any{
			"uuid":           tr.uuid,
			"name":           tr.name,
			"normalizedName": tr.norm,
			"isAnchor":       tr.isAnchor == 1,
			"updatedAt":      tr.updatedAt,
		}); err != nil {
			return total, err
		}
		total++
	}

	qRows, err := tx.Query(`SELECT uuid, kind, role, text, status, updated_at FROM quotes WHERE deleted_at = 0`)
	if err != nil {
		return total, err
	}
	type qRow struct {
		uuid, kind, role, text, status string
		updatedAt                      int64
	}
	var quotes []qRow
	for qRows.Next() {
		var qr qRow
		if err := qRows.Scan(&qr.uuid, &qr.kind, &qr.role, &qr.text, &qr.status, &qr.updatedAt); err != nil {
			qRows.Close()
			return total, err
		}
		quotes = append(quotes, qr)
	}
	if err := qRows.Err(); err != nil {
		qRows.Close()
		return total, err
	}
	qRows.Close()

	for _, qr := range quotes {
		if strings.TrimSpace(qr.uuid) == "" {
			continue
		}
		if err := enqueueQuoteSyncTx(tx, "quote", qr.uuid, "upsert", map[string]any{
			"uuid":      qr.uuid,
			"kind":      qr.kind,
			"role":      qr.role,
			"text":      qr.text,
			"status":    qr.status,
			"updatedAt": qr.updatedAt,
		}); err != nil {
			return total, err
		}
		total++
	}

	if err := tx.Commit(); err != nil {
		return total, err
	}
	return total, nil
}

// RelinkOrphanQuotesAndAnchors attaches unlinked quotes, tag anchors, and orphan bookmarks to matching local books.
func (r *Repository) RelinkOrphanQuotesAndAnchors() (int, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	linked := 0

	// 1. Relink orphan quotes (book_id IS NULL).
	qRows, err := tx.Query(`
		SELECT id, uuid, book_file_md5, book_filename, kind, text, comment, chapter_idx, char_offset,
		       text_anchor_json, progress_percent, created_at, updated_at, deleted_at
		FROM quotes
		WHERE book_id IS NULL
	`)
	if err != nil {
		return 0, err
	}
	type orphanQuote struct {
		id         int64
		uuid       string
		md5        string
		filename   string
		kind       string
		text       string
		comment    string
		chap       int
		off        int
		anchorJSON string
		pct        float64
		createdAt  int64
		updatedAt  int64
		deletedAt  int64
	}
	var orphans []orphanQuote
	for qRows.Next() {
		var o orphanQuote
		if err := qRows.Scan(&o.id, &o.uuid, &o.md5, &o.filename, &o.kind, &o.text, &o.comment, &o.chap, &o.off, &o.anchorJSON, &o.pct, &o.createdAt, &o.updatedAt, &o.deletedAt); err != nil {
			qRows.Close()
			return 0, err
		}
		orphans = append(orphans, o)
	}
	if err := qRows.Err(); err != nil {
		qRows.Close()
		return 0, err
	}
	qRows.Close()

	for _, o := range orphans {
		bookID, _, _, _, _ := findLocalBookTx(tx, o.md5, o.filename)
		if bookID <= 0 {
			continue
		}
		if o.kind == models.QuoteKindBookmark && o.deletedAt == 0 {
			if err := upsertBookmarkRowTx(tx, o.uuid, bookID, o.chap, o.off, o.anchorJSON, o.text, o.comment, o.pct, o.createdAt, o.updatedAt); err != nil {
				return 0, err
			}
			if _, err := tx.Exec(`DELETE FROM quotes WHERE id = ?`, o.id); err != nil {
				return 0, err
			}
			linked++
			continue
		}
		if _, err := tx.Exec(`UPDATE quotes SET book_id = ? WHERE id = ?`, bookID, o.id); err != nil {
			return 0, err
		}
		linked++
	}

	// 2. Relink orphan anchor tags.
	tRows, err := tx.Query(`SELECT id, anchor_book_md5 FROM quote_tags WHERE is_anchor = 1 AND anchor_book_id IS NULL AND anchor_book_md5 != ''`)
	if err != nil {
		return 0, err
	}
	type orphanTag struct {
		id  int64
		md5 string
	}
	var tagOrphans []orphanTag
	for tRows.Next() {
		var t orphanTag
		if err := tRows.Scan(&t.id, &t.md5); err != nil {
			tRows.Close()
			return 0, err
		}
		tagOrphans = append(tagOrphans, t)
	}
	if err := tRows.Err(); err != nil {
		tRows.Close()
		return 0, err
	}
	tRows.Close()

	for _, t := range tagOrphans {
		bookID, _, _, _, _ := findLocalBookTx(tx, t.md5, "")
		if bookID > 0 {
			if _, err := tx.Exec(`UPDATE quote_tags SET anchor_book_id = ? WHERE id = ?`, bookID, t.id); err != nil {
				return 0, err
			}
			linked++
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return linked, nil
}

// BuildQuoteSyncPacket builds an authoritative QuoteSyncPacket from current DB state for a queue item.
func (r *Repository) BuildQuoteSyncPacket(item models.QuoteSyncQueueItem, deviceID string) (*models.QuoteSyncPacket, error) {
	switch item.EntityType {
	case "quote":
		q, err := r.GetQuoteByUUID(item.EntityUUID)
		if err == nil && q != nil {
			if q.DeletedAt > 0 || (item.Action == "delete" && q.UpdatedAt <= item.UpdatedAt) {
				delAt := q.DeletedAt
				if delAt <= 0 {
					delAt = maxInt64(q.UpdatedAt, item.UpdatedAt)
				}
				updAt := maxInt64(q.UpdatedAt, delAt)
				return &models.QuoteSyncPacket{
					SchemaVersion: 1,
					EntityType:    "quote",
					EntityUUID:    q.UUID,
					Action:        "delete",
					DeviceID:      deviceID,
					TimestampMs:   delAt,
					Quote: &models.QuoteSyncBody{
						Kind:      q.Kind,
						UpdatedAt: updAt,
						DeletedAt: delAt,
					},
				}, nil
			}
			tagNames := make([]string, 0, len(q.Tags))
			for _, t := range q.Tags {
				if t.DeletedAt == 0 && strings.TrimSpace(t.Name) != "" {
					tagNames = append(tagNames, t.Name)
				}
			}
			bookMD5, bookFilename, bookTitle, bookAuthor := q.BookFileMD5, q.BookFilename, q.BookTitle, q.BookAuthor
			if q.BookID > 0 && (bookMD5 == "" || bookFilename == "") {
				if b, bErr := r.GetBookByID(q.BookID); bErr == nil && b != nil {
					if bookMD5 == "" {
						bookMD5 = b.FileMD5
					}
					if bookFilename == "" {
						bookFilename = b.Filename
					}
					if bookTitle == "" {
						bookTitle = b.Title
					}
					if bookAuthor == "" {
						bookAuthor = b.Author
					}
				}
			}
			return &models.QuoteSyncPacket{
				SchemaVersion: 1,
				EntityType:    "quote",
				EntityUUID:    q.UUID,
				Action:        "upsert",
				DeviceID:      deviceID,
				TimestampMs:   q.UpdatedAt,
				Quote: &models.QuoteSyncBody{
					BookFileMD5:    bookMD5,
					BookFilename:   bookFilename,
					BookTitle:      bookTitle,
					BookAuthor:     bookAuthor,
					Kind:           q.Kind,
					Role:           q.Role,
					Text:           q.Text,
					ContextBefore:  q.ContextBefore,
					ContextAfter:   q.ContextAfter,
					Comment:        q.Comment,
					ChapterIdx:     q.ChapterIdx,
					CharOffset:     q.CharOffset,
					TextAnchorJSON: q.TextAnchorJSON,
					ProgressPct:    q.ProgressPct,
					Status:         q.Status,
					Tags:           tagNames,
					CreatedAt:      q.CreatedAt,
					UpdatedAt:      q.UpdatedAt,
					DeletedAt:      0,
				},
			}, nil
		}

		// Check bookmarks table by sync_id
		if bm, bErr := r.getBookmarkBySyncID(item.EntityUUID); bErr == nil && bm != nil {
			var bookMD5, bookFilename, bookTitle, bookAuthor string
			if b, err := r.GetBookByID(bm.BookID); err == nil && b != nil {
				bookMD5 = b.FileMD5
				bookFilename = b.Filename
				bookTitle = b.Title
				bookAuthor = b.Author
			}
			upd := bm.UpdatedAt
			if upd <= 0 {
				upd = bm.CreatedAt
			}
			text := strings.TrimSpace(bm.Excerpt)
			if text == "" {
				text = "Закладка"
			}
			return &models.QuoteSyncPacket{
				SchemaVersion: 1,
				EntityType:    "quote",
				EntityUUID:    bm.SyncID,
				Action:        "upsert",
				DeviceID:      deviceID,
				TimestampMs:   upd,
				Quote: &models.QuoteSyncBody{
					BookFileMD5:    bookMD5,
					BookFilename:   bookFilename,
					BookTitle:      bookTitle,
					BookAuthor:     bookAuthor,
					Kind:           models.QuoteKindBookmark,
					Text:           text,
					Comment:        bm.Note,
					ChapterIdx:     bm.ChapterIdx,
					CharOffset:     bm.CharOffset,
					TextAnchorJSON: bm.TextAnchor,
					ProgressPct:    bm.ProgressPercent,
					Status:         models.QuoteStatusInbox,
					Tags:           []string{},
					CreatedAt:      bm.CreatedAt,
					UpdatedAt:      upd,
					DeletedAt:      0,
				},
			}, nil
		}

		// Deleted bookmark or missing row -> build delete tombstone from payload or item timestamp
		delAt := extractTimestampFromPayload(item.PayloadJSON, "deletedAt", item.UpdatedAt)
		updAt := extractTimestampFromPayload(item.PayloadJSON, "updatedAt", delAt)
		kind := extractStringFromPayload(item.PayloadJSON, "kind")
		return &models.QuoteSyncPacket{
			SchemaVersion: 1,
			EntityType:    "quote",
			EntityUUID:    item.EntityUUID,
			Action:        "delete",
			DeviceID:      deviceID,
			TimestampMs:   delAt,
			Quote: &models.QuoteSyncBody{
				Kind:      kind,
				UpdatedAt: updAt,
				DeletedAt: delAt,
			},
		}, nil

	case "tag":
		tag, err := r.GetQuoteTagByUUID(item.EntityUUID)
		if err == nil && tag != nil {
			if tag.DeletedAt > 0 || (item.Action == "delete" && tag.UpdatedAt <= item.UpdatedAt) {
				delAt := tag.DeletedAt
				if delAt <= 0 {
					delAt = maxInt64(tag.UpdatedAt, item.UpdatedAt)
				}
				updAt := maxInt64(tag.UpdatedAt, delAt)
				return &models.QuoteSyncPacket{
					SchemaVersion: 1,
					EntityType:    "tag",
					EntityUUID:    tag.UUID,
					Action:        "delete",
					DeviceID:      deviceID,
					TimestampMs:   delAt,
					Tag: &models.TagSyncBody{
						Name:           tag.Name,
						NormalizedName: tag.NormalizedName,
						UpdatedAt:      updAt,
						DeletedAt:      delAt,
					},
				}, nil
			}
			bookMD5 := tag.AnchorBookMD5
			if bookMD5 == "" && tag.AnchorBookID > 0 {
				if b, bErr := r.GetBookByID(tag.AnchorBookID); bErr == nil && b != nil {
					bookMD5 = b.FileMD5
				}
			}
			return &models.QuoteSyncPacket{
				SchemaVersion: 1,
				EntityType:    "tag",
				EntityUUID:    tag.UUID,
				Action:        "upsert",
				DeviceID:      deviceID,
				TimestampMs:   tag.UpdatedAt,
				Tag: &models.TagSyncBody{
					Name:                 tag.Name,
					NormalizedName:       tag.NormalizedName,
					IsAnchor:             tag.IsAnchor,
					AnchorBookMD5:        bookMD5,
					AnchorChapterIdx:     tag.AnchorChapterIdx,
					AnchorCharOffset:     tag.AnchorCharOffset,
					AnchorTextAnchorJSON: tag.AnchorTextAnchorJSON,
					AnchorExcerpt:        tag.AnchorExcerpt,
					CreatedAt:            tag.CreatedAt,
					UpdatedAt:            tag.UpdatedAt,
					DeletedAt:            0,
				},
			}, nil
		}

		delAt := extractTimestampFromPayload(item.PayloadJSON, "deletedAt", item.UpdatedAt)
		updAt := extractTimestampFromPayload(item.PayloadJSON, "updatedAt", delAt)
		return &models.QuoteSyncPacket{
			SchemaVersion: 1,
			EntityType:    "tag",
			EntityUUID:    item.EntityUUID,
			Action:        "delete",
			DeviceID:      deviceID,
			TimestampMs:   delAt,
			Tag: &models.TagSyncBody{
				UpdatedAt: updAt,
				DeletedAt: delAt,
			},
		}, nil

	default:
		return nil, fmt.Errorf("unsupported sync entity type: %q", item.EntityType)
	}
}

// MarkQuoteSyncProcessed marks an entity as synced if not modified more recently, and removes the queue item.
func (r *Repository) MarkQuoteSyncProcessed(item models.QuoteSyncQueueItem, syncedAtMs int64, isDelete bool) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM quote_sync_queue WHERE id = ? AND updated_at <= ?`, item.ID, maxInt64(syncedAtMs, item.UpdatedAt)); err != nil {
		return err
	}
	if !isDelete {
		switch item.EntityType {
		case "quote":
			if _, err := tx.Exec(`UPDATE quotes SET sync_status = ? WHERE uuid = ? AND updated_at <= ? AND deleted_at = 0`, models.QuoteSyncSynced, item.EntityUUID, syncedAtMs); err != nil {
				return err
			}
		case "tag":
			if _, err := tx.Exec(`UPDATE quote_tags SET sync_status = ? WHERE uuid = ? AND updated_at <= ? AND deleted_at = 0`, models.QuoteSyncSynced, item.EntityUUID, syncedAtMs); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// MarkQuoteSyncFailure records an upload failure without advancing queue updated_at.
func (r *Repository) MarkQuoteSyncFailure(id int64, lastError string) error {
	_, err := r.db.Exec(`
		UPDATE quote_sync_queue
		SET attempts = attempts + 1, last_error = ?
		WHERE id = ?
	`, strings.TrimSpace(lastError), id)
	return err
}

// ApplyIncomingQuoteSyncPacket applies an incoming quote, bookmark, or tag packet idempotently using LWW.
func (r *Repository) ApplyIncomingQuoteSyncPacket(pkt models.QuoteSyncPacket) (bool, error) {
	pkt.EntityType = strings.TrimSpace(pkt.EntityType)
	pkt.EntityUUID = strings.TrimSpace(pkt.EntityUUID)
	pkt.Action = strings.TrimSpace(pkt.Action)
	if pkt.EntityUUID == "" || (pkt.Action != "upsert" && pkt.Action != "delete") {
		return false, fmt.Errorf("invalid sync packet header: %+v", pkt)
	}

	switch pkt.EntityType {
	case "quote":
		return r.applyIncomingQuotePacket(pkt)
	case "tag":
		return r.applyIncomingTagPacket(pkt)
	default:
		return false, fmt.Errorf("unknown sync packet entityType: %q", pkt.EntityType)
	}
}

func (r *Repository) applyIncomingQuotePacket(pkt models.QuoteSyncPacket) (bool, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var bodyUpd, bodyDel int64
	var bodyKind string
	if pkt.Quote != nil {
		bodyUpd = pkt.Quote.UpdatedAt
		bodyDel = pkt.Quote.DeletedAt
		bodyKind = strings.TrimSpace(pkt.Quote.Kind)
	}
	effTs := maxInt64(pkt.TimestampMs, bodyUpd, bodyDel)
	if effTs <= 0 {
		effTs = time.Now().UnixMilli()
	}
	isDelete := pkt.Action == "delete" || bodyDel > 0

	// Detect bookmark entity either by explicit kind or by existing sync_id in bookmarks table.
	var bmID int64
	var bmUpdatedAt int64
	bmErr := tx.QueryRow(`SELECT id, updated_at FROM bookmarks WHERE sync_id = ? LIMIT 1`, pkt.EntityUUID).Scan(&bmID, &bmUpdatedAt)
	bmExists := bmErr == nil
	if bmErr != nil && !errors.Is(bmErr, sql.ErrNoRows) {
		return false, bmErr
	}

	var qID int64
	var qKind string
	var qUpdatedAt, qDeletedAt int64
	qErr := tx.QueryRow(`SELECT id, kind, updated_at, deleted_at FROM quotes WHERE uuid = ? LIMIT 1`, pkt.EntityUUID).Scan(&qID, &qKind, &qUpdatedAt, &qDeletedAt)
	qExists := qErr == nil
	if qErr != nil && !errors.Is(qErr, sql.ErrNoRows) {
		return false, qErr
	}

	isBookmark := bodyKind == models.QuoteKindBookmark || (isDelete && (bmExists || qKind == models.QuoteKindBookmark))

	if isBookmark {
		localEffTs := maxInt64(bmUpdatedAt, qUpdatedAt, qDeletedAt)
		if bmExists || qExists {
			if effTs < localEffTs {
				return false, nil
			}
			if effTs == localEffTs && (!isDelete || (!bmExists && qDeletedAt > 0)) {
				return false, nil
			}
		}

		if isDelete {
			if _, err := tx.Exec(`DELETE FROM bookmarks WHERE sync_id = ?`, pkt.EntityUUID); err != nil {
				return false, err
			}
			if qExists {
				if _, err := tx.Exec(`
					UPDATE quotes SET kind = ?, deleted_at = ?, updated_at = ?, sync_status = ?
					WHERE id = ?
				`, models.QuoteKindBookmark, effTs, effTs, models.QuoteSyncDeleted, qID); err != nil {
					return false, err
				}
			} else {
				if _, err := tx.Exec(`
					INSERT INTO quotes (
						uuid, book_id, kind, role, text, status, sync_status, device_id, created_at, updated_at, deleted_at
					) VALUES (?, NULL, ?, '', '', 'inbox', ?, ?, ?, ?, ?)
				`, pkt.EntityUUID, models.QuoteKindBookmark, models.QuoteSyncDeleted, strings.TrimSpace(pkt.DeviceID), effTs, effTs, effTs); err != nil {
					return false, err
				}
			}
			if _, err := tx.Exec(`DELETE FROM quote_sync_queue WHERE entity_type = 'quote' AND entity_uuid = ? AND updated_at <= ?`, pkt.EntityUUID, effTs); err != nil {
				return false, err
			}
			if err := tx.Commit(); err != nil {
				return false, err
			}
			return true, nil
		}

		if pkt.Quote == nil {
			return false, errors.New("upsert bookmark packet missing quote body")
		}
		createdAt := pkt.Quote.CreatedAt
		if createdAt <= 0 {
			createdAt = effTs
		}
		excerpt := strings.TrimSpace(pkt.Quote.Text)
		if excerpt == "" {
			excerpt = "Закладка"
		}
		note := strings.TrimSpace(pkt.Quote.Comment)

		bookID, _, _, _, _ := findLocalBookTx(tx, pkt.Quote.BookFileMD5, pkt.Quote.BookFilename)
		if bookID > 0 {
			if qExists {
				if _, err := tx.Exec(`DELETE FROM quotes WHERE id = ?`, qID); err != nil {
					return false, err
				}
			}
			if err := upsertBookmarkRowTx(
				tx,
				pkt.EntityUUID,
				bookID,
				pkt.Quote.ChapterIdx,
				pkt.Quote.CharOffset,
				pkt.Quote.TextAnchorJSON,
				excerpt,
				note,
				pkt.Quote.ProgressPct,
				createdAt,
				effTs,
			); err != nil {
				return false, err
			}
		} else {
			if err := upsertOrphanQuoteRowTx(tx, pkt, effTs, createdAt, models.QuoteKindBookmark, "", excerpt, models.QuoteStatusInbox); err != nil {
				return false, err
			}
		}
		if _, err := tx.Exec(`DELETE FROM quote_sync_queue WHERE entity_type = 'quote' AND entity_uuid = ? AND updated_at <= ?`, pkt.EntityUUID, effTs); err != nil {
			return false, err
		}
		if err := tx.Commit(); err != nil {
			return false, err
		}
		return true, nil
	}

	// Standard quote / tag_anchor row in quotes table.
	if qExists {
		localEffTs := maxInt64(qUpdatedAt, qDeletedAt)
		if effTs < localEffTs {
			return false, nil
		}
		if effTs == localEffTs && (!isDelete || qDeletedAt > 0) {
			return false, nil
		}
	}

	if isDelete {
		if qExists {
			if _, err := tx.Exec(`
				UPDATE quotes SET deleted_at = ?, updated_at = ?, sync_status = ?
				WHERE id = ?
			`, effTs, effTs, models.QuoteSyncDeleted, qID); err != nil {
				return false, err
			}
		} else {
			if _, err := tx.Exec(`
				INSERT INTO quotes (
					uuid, book_id, kind, role, text, status, sync_status, device_id, created_at, updated_at, deleted_at
				) VALUES (?, NULL, ?, '', '', 'inbox', ?, ?, ?, ?, ?)
			`, pkt.EntityUUID, models.QuoteKindQuote, models.QuoteSyncDeleted, strings.TrimSpace(pkt.DeviceID), effTs, effTs, effTs); err != nil {
				return false, err
			}
		}
		if _, err := tx.Exec(`DELETE FROM quote_sync_queue WHERE entity_type = 'quote' AND entity_uuid = ? AND updated_at <= ?`, pkt.EntityUUID, effTs); err != nil {
			return false, err
		}
		if err := tx.Commit(); err != nil {
			return false, err
		}
		return true, nil
	}

	if pkt.Quote == nil {
		return false, errors.New("upsert quote packet missing quote body")
	}

	kind := bodyKind
	if kind == "" {
		kind = models.QuoteKindQuote
	}
	if !models.IsValidQuoteKind(kind) {
		return false, ErrInvalidQuoteKind
	}
	text := strings.TrimSpace(pkt.Quote.Text)
	if text == "" {
		return false, ErrEmptyQuoteText
	}
	role := strings.TrimSpace(pkt.Quote.Role)
	if kind == models.QuoteKindQuote {
		if role == "" {
			role = models.QuoteRoleYellow
		}
		if !models.IsValidQuoteRole(role) {
			return false, ErrInvalidQuoteRole
		}
	} else if role != "" && !models.IsValidQuoteRole(role) {
		return false, ErrInvalidQuoteRole
	}

	status := strings.TrimSpace(pkt.Quote.Status)
	if status == "" {
		status = models.QuoteStatusInbox
	}
	if !models.IsValidQuoteStatus(status) {
		status = models.QuoteStatusInbox
	}

	cleanTags := sanitizeTags(pkt.Quote.Tags)
	if kind == models.QuoteKindQuote && len(cleanTags) == 0 {
		return false, ErrQuoteTagRequired
	}

	createdAt := pkt.Quote.CreatedAt
	if createdAt <= 0 {
		createdAt = effTs
	}

	if err := upsertOrphanQuoteRowTx(tx, pkt, effTs, createdAt, kind, role, text, status); err != nil {
		return false, err
	}

	var persistedID int64
	if err := tx.QueryRow(`SELECT id FROM quotes WHERE uuid = ? LIMIT 1`, pkt.EntityUUID).Scan(&persistedID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(`DELETE FROM quote_tag_links WHERE quote_id = ?`, persistedID); err != nil {
		return false, err
	}
	for _, display := range cleanTags {
		tagID, err := ensureSyncedTagByNameTx(tx, display, effTs)
		if err != nil {
			return false, err
		}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO quote_tag_links (quote_id, tag_id, created_at)
			VALUES (?, ?, ?)
		`, persistedID, tagID, createdAt); err != nil {
			return false, err
		}
	}

	if _, err := tx.Exec(`DELETE FROM quote_sync_queue WHERE entity_type = 'quote' AND entity_uuid = ? AND updated_at <= ?`, pkt.EntityUUID, effTs); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (r *Repository) applyIncomingTagPacket(pkt models.QuoteSyncPacket) (bool, error) {
	tx, err := r.db.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var bodyUpd, bodyDel int64
	var rawName string
	if pkt.Tag != nil {
		bodyUpd = pkt.Tag.UpdatedAt
		bodyDel = pkt.Tag.DeletedAt
		rawName = pkt.Tag.Name
		if strings.TrimSpace(rawName) == "" {
			rawName = pkt.Tag.NormalizedName
		}
	}
	effTs := maxInt64(pkt.TimestampMs, bodyUpd, bodyDel)
	if effTs <= 0 {
		effTs = time.Now().UnixMilli()
	}
	isDelete := pkt.Action == "delete" || bodyDel > 0

	display := models.CleanTagDisplay(rawName)
	norm := models.NormalizeTagName(display)
	if norm == "" && pkt.Tag != nil {
		norm = models.NormalizeTagName(pkt.Tag.NormalizedName)
		if display == "" {
			display = norm
		}
	}

	var existingID int64
	var existingUUID string
	var existingIsAnchor int
	var existingUpdatedAt, existingDeletedAt int64
	var existingSyncStatus string
	err = tx.QueryRow(`
		SELECT id, uuid, is_anchor, updated_at, deleted_at, sync_status
		FROM quote_tags WHERE uuid = ? LIMIT 1
	`, pkt.EntityUUID).Scan(&existingID, &existingUUID, &existingIsAnchor, &existingUpdatedAt, &existingDeletedAt, &existingSyncStatus)
	if errors.Is(err, sql.ErrNoRows) && norm != "" {
		err = tx.QueryRow(`
			SELECT id, uuid, is_anchor, updated_at, deleted_at, sync_status
			FROM quote_tags WHERE normalized_name = ? LIMIT 1
		`, norm).Scan(&existingID, &existingUUID, &existingIsAnchor, &existingUpdatedAt, &existingDeletedAt, &existingSyncStatus)
	}
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}

	if exists {
		localEffTs := maxInt64(existingUpdatedAt, existingDeletedAt)
		if effTs < localEffTs {
			return false, nil
		}
		if effTs == localEffTs {
			anchorUpgrade := !isDelete && existingDeletedAt == 0 && existingIsAnchor == 0 && pkt.Tag != nil && pkt.Tag.IsAnchor
			if (!isDelete || existingDeletedAt > 0) && !anchorUpgrade {
				return false, nil
			}
		}
	}

	if isDelete {
		if exists {
			if _, err := tx.Exec(`
				UPDATE quote_tags SET deleted_at = ?, updated_at = ?, sync_status = ?
				WHERE id = ?
			`, effTs, effTs, models.QuoteSyncDeleted, existingID); err != nil {
				return false, err
			}
			if _, err := tx.Exec(`DELETE FROM quote_sync_queue WHERE entity_type = 'tag' AND entity_uuid IN (?, ?) AND updated_at <= ?`, pkt.EntityUUID, existingUUID, effTs); err != nil {
				return false, err
			}
		} else if norm != "" {
			if _, err := tx.Exec(`
				INSERT INTO quote_tags (
					uuid, name, normalized_name, is_anchor, sync_status, created_at, updated_at, deleted_at
				) VALUES (?, ?, ?, 0, ?, ?, ?, ?)
			`, pkt.EntityUUID, display, norm, models.QuoteSyncDeleted, effTs, effTs, effTs); err != nil {
				return false, err
			}
		}
		if err := tx.Commit(); err != nil {
			return false, err
		}
		return true, nil
	}

	if pkt.Tag == nil || norm == "" {
		return false, ErrEmptyTagName
	}

	anchorBookID, _, _, _, _ := findLocalBookTx(tx, pkt.Tag.AnchorBookMD5, "")
	anchorInt := 0
	if pkt.Tag.IsAnchor {
		anchorInt = 1
	}
	createdAt := pkt.Tag.CreatedAt
	if createdAt <= 0 {
		createdAt = effTs
	}

	if exists {
		targetUUID := existingUUID
		if existingSyncStatus != models.QuoteSyncPending && pkt.EntityUUID != "" {
			targetUUID = pkt.EntityUUID
		}
		if _, err := tx.Exec(`
			UPDATE quote_tags
			SET uuid = ?, name = ?, normalized_name = ?, is_anchor = ?, anchor_book_id = ?,
			    anchor_book_md5 = ?, anchor_chapter_idx = ?, anchor_char_offset = ?,
			    anchor_text_anchor_json = ?, anchor_excerpt = ?, sync_status = ?,
			    updated_at = ?, deleted_at = 0
			WHERE id = ?
		`, targetUUID, display, norm, anchorInt, nullableBookID(anchorBookID),
			strings.TrimSpace(pkt.Tag.AnchorBookMD5), pkt.Tag.AnchorChapterIdx, pkt.Tag.AnchorCharOffset,
			pkt.Tag.AnchorTextAnchorJSON, strings.TrimSpace(pkt.Tag.AnchorExcerpt), models.QuoteSyncSynced,
			effTs, existingID); err != nil {
			return false, err
		}
		if _, err := tx.Exec(`DELETE FROM quote_sync_queue WHERE entity_type = 'tag' AND entity_uuid IN (?, ?) AND updated_at <= ?`, pkt.EntityUUID, existingUUID, effTs); err != nil {
			return false, err
		}
	} else {
		if _, err := tx.Exec(`
			INSERT INTO quote_tags (
				uuid, name, normalized_name, is_anchor, anchor_book_id, anchor_book_md5,
				anchor_chapter_idx, anchor_char_offset, anchor_text_anchor_json, anchor_excerpt,
				sync_status, created_at, updated_at, deleted_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
		`, pkt.EntityUUID, display, norm, anchorInt, nullableBookID(anchorBookID),
			strings.TrimSpace(pkt.Tag.AnchorBookMD5), pkt.Tag.AnchorChapterIdx, pkt.Tag.AnchorCharOffset,
			pkt.Tag.AnchorTextAnchorJSON, strings.TrimSpace(pkt.Tag.AnchorExcerpt), models.QuoteSyncSynced,
			createdAt, effTs); err != nil {
			return false, err
		}
	}

	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func upsertOrphanQuoteRowTx(
	tx *sql.Tx,
	pkt models.QuoteSyncPacket,
	effTs int64,
	createdAt int64,
	kind string,
	role string,
	text string,
	status string,
) error {
	body := pkt.Quote
	bookID, bMD5, bFilename, bTitle, bAuthor := findLocalBookTx(tx, body.BookFileMD5, body.BookFilename)
	if strings.TrimSpace(body.BookFileMD5) != "" {
		bMD5 = strings.TrimSpace(body.BookFileMD5)
	}
	if strings.TrimSpace(body.BookFilename) != "" {
		bFilename = strings.TrimSpace(body.BookFilename)
	}
	if strings.TrimSpace(body.BookTitle) != "" {
		bTitle = strings.TrimSpace(body.BookTitle)
	}
	if strings.TrimSpace(body.BookAuthor) != "" {
		bAuthor = strings.TrimSpace(body.BookAuthor)
	}

	var existingID int64
	err := tx.QueryRow(`SELECT id FROM quotes WHERE uuid = ? LIMIT 1`, pkt.EntityUUID).Scan(&existingID)
	if err == nil {
		_, err = tx.Exec(`
			UPDATE quotes
			SET book_id = ?, book_file_md5 = ?, book_filename = ?, book_title = ?, book_author = ?,
			    kind = ?, role = ?, text = ?, context_before = ?, context_after = ?, comment = ?,
			    chapter_idx = ?, char_offset = ?, text_anchor_json = ?, progress_percent = ?,
			    status = ?, sync_status = ?, device_id = ?, updated_at = ?, deleted_at = 0
			WHERE id = ?
		`, nullableBookID(bookID), bMD5, bFilename, bTitle, bAuthor,
			kind, role, text, strings.TrimSpace(body.ContextBefore), strings.TrimSpace(body.ContextAfter),
			strings.TrimSpace(body.Comment), body.ChapterIdx, body.CharOffset, body.TextAnchorJSON,
			body.ProgressPct, status, models.QuoteSyncSynced, strings.TrimSpace(pkt.DeviceID), effTs, existingID)
		return err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	_, err = tx.Exec(`
		INSERT INTO quotes (
			uuid, book_id, book_file_md5, book_filename, book_title, book_author,
			kind, role, text, context_before, context_after, comment,
			chapter_idx, char_offset, text_anchor_json, progress_percent,
			status, sync_status, device_id, created_at, updated_at, deleted_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
	`, pkt.EntityUUID, nullableBookID(bookID), bMD5, bFilename, bTitle, bAuthor,
		kind, role, text, strings.TrimSpace(body.ContextBefore), strings.TrimSpace(body.ContextAfter),
		strings.TrimSpace(body.Comment), body.ChapterIdx, body.CharOffset, body.TextAnchorJSON,
		body.ProgressPct, status, models.QuoteSyncSynced, strings.TrimSpace(pkt.DeviceID), createdAt, effTs)
	return err
}

func upsertBookmarkRowTx(
	tx *sql.Tx,
	syncID string,
	bookID int64,
	chapterIdx int,
	charOffset int,
	textAnchor string,
	excerpt string,
	note string,
	progressPct float64,
	createdAt int64,
	updatedAt int64,
) error {
	var existingID int64
	err := tx.QueryRow(`SELECT id FROM bookmarks WHERE sync_id = ? LIMIT 1`, syncID).Scan(&existingID)
	if err == nil {
		_, err = tx.Exec(`
			UPDATE bookmarks
			SET book_id = ?, chapter_idx = ?, char_offset = ?, text_anchor = ?,
			    excerpt = ?, note = ?, progress_percent = ?, updated_at = ?
			WHERE id = ?
		`, bookID, chapterIdx, charOffset, textAnchor, excerpt, note, progressPct, updatedAt, existingID)
		return err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = tx.Exec(`
		INSERT INTO bookmarks (sync_id, book_id, chapter_idx, char_offset, text_anchor, excerpt, note, progress_percent, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, syncID, bookID, chapterIdx, charOffset, textAnchor, excerpt, note, progressPct, createdAt, updatedAt)
	return err
}

func ensureSyncedTagByNameTx(tx *sql.Tx, display string, effTs int64) (int64, error) {
	norm := models.NormalizeTagName(display)
	if norm == "" {
		return 0, ErrEmptyTagName
	}
	var id int64
	var deletedAt int64
	err := tx.QueryRow(`SELECT id, deleted_at FROM quote_tags WHERE normalized_name = ? LIMIT 1`, norm).Scan(&id, &deletedAt)
	if err == nil {
		if deletedAt > 0 && deletedAt < effTs {
			if _, uErr := tx.Exec(`UPDATE quote_tags SET deleted_at = 0, updated_at = ?, name = ? WHERE id = ?`, effTs, display, id); uErr != nil {
				return 0, uErr
			}
		}
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	uid, err := newQuoteUUID()
	if err != nil {
		return 0, err
	}
	res, err := tx.Exec(`
		INSERT INTO quote_tags (
			uuid, name, normalized_name, is_anchor, sync_status, created_at, updated_at, deleted_at
		) VALUES (?, ?, ?, 0, ?, ?, ?, 0)
	`, uid, display, norm, models.QuoteSyncSynced, effTs, effTs)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func findLocalBookTx(tx *sql.Tx, bookMD5, bookFilename string) (int64, string, string, string, string) {
	md5Clean := strings.TrimSpace(bookMD5)
	if md5Clean != "" {
		var id int64
		var fMD5, fName, title, author string
		err := tx.QueryRow(`
			SELECT id, file_md5, filename, title, author
			FROM books WHERE LOWER(file_md5) = LOWER(?) LIMIT 1
		`, md5Clean).Scan(&id, &fMD5, &fName, &title, &author)
		if err == nil {
			return id, fMD5, fName, title, author
		}
	}
	fnClean := strings.TrimSpace(bookFilename)
	if fnClean != "" {
		var id int64
		var fMD5, fName, title, author string
		err := tx.QueryRow(`
			SELECT id, file_md5, filename, title, author
			FROM books WHERE LOWER(filename) = LOWER(?) LIMIT 1
		`, fnClean).Scan(&id, &fMD5, &fName, &title, &author)
		if err == nil {
			return id, fMD5, fName, title, author
		}
	}
	return 0, "", "", "", ""
}

func (r *Repository) getBookmarkBySyncID(syncID string) (*models.Bookmark, error) {
	var b models.Bookmark
	err := r.db.QueryRow(`
		SELECT id, sync_id, book_id, chapter_idx, char_offset, text_anchor, excerpt, note, progress_percent, created_at, updated_at
		FROM bookmarks WHERE sync_id = ? LIMIT 1
	`, syncID).Scan(&b.ID, &b.SyncID, &b.BookID, &b.ChapterIdx, &b.CharOffset, &b.TextAnchor, &b.Excerpt, &b.Note, &b.ProgressPercent, &b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func maxInt64(vals ...int64) int64 {
	var m int64
	for _, v := range vals {
		if v > m {
			m = v
		}
	}
	return m
}

func extractTimestampFromPayload(rawJSON, key string, fallback int64) int64 {
	if strings.TrimSpace(rawJSON) == "" {
		return fallback
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &m); err != nil {
		return fallback
	}
	if v, ok := m[key]; ok {
		switch n := v.(type) {
		case float64:
			if int64(n) > 0 {
				return int64(n)
			}
		case int64:
			if n > 0 {
				return n
			}
		}
	}
	return fallback
}

func extractStringFromPayload(rawJSON, key string) string {
	if strings.TrimSpace(rawJSON) == "" {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &m); err != nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}
