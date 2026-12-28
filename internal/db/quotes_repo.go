package db

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"MyRreader/internal/models"
)

var (
	ErrQuoteTagRequired   = errors.New("quote requires at least one tag")
	ErrInvalidQuoteRole   = errors.New("invalid quote role")
	ErrInvalidQuoteKind   = errors.New("invalid quote kind")
	ErrInvalidQuoteStatus = errors.New("invalid quote status")
	ErrEmptyQuoteText     = errors.New("quote text cannot be empty")
	ErrEmptyTagName       = errors.New("tag name cannot be empty")
)

func newQuoteUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

func nullableBookID(id int64) sql.NullInt64 {
	if id <= 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: id, Valid: true}
}

func sanitizeTags(rawTags []string) []string {
	seen := make(map[string]struct{}, len(rawTags))
	out := make([]string, 0, len(rawTags))
	for _, raw := range rawTags {
		display := models.CleanTagDisplay(raw)
		norm := models.NormalizeTagName(display)
		if norm == "" {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, display)
	}
	return out
}

// UpsertQuoteTag creates or revives a tag by normalized_name and returns the persisted record.
func (r *Repository) UpsertQuoteTag(rawName string) (*models.QuoteTag, error) {
	display := models.CleanTagDisplay(rawName)
	norm := models.NormalizeTagName(display)
	if norm == "" {
		return nil, ErrEmptyTagName
	}

	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	tag, err := upsertQuoteTagTx(tx, display, norm, false, 0, "", 0, 0, "", "", "")
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return tag, nil
}

// CreateTagAnchor creates or promotes a tag anchor at a specific book location and enqueues it for sync.
func (r *Repository) CreateTagAnchor(input models.CreateTagAnchorInput) (*models.QuoteTag, error) {
	display := models.CleanTagDisplay(input.Name)
	norm := models.NormalizeTagName(display)
	if norm == "" {
		return nil, ErrEmptyTagName
	}

	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	tag, err := upsertQuoteTagTx(
		tx,
		display,
		norm,
		true,
		input.AnchorBookID,
		strings.TrimSpace(input.AnchorBookMD5),
		input.AnchorChapterIdx,
		input.AnchorCharOffset,
		input.AnchorTextAnchorJSON,
		strings.TrimSpace(input.AnchorExcerpt),
		strings.TrimSpace(input.UUID),
	)
	if err != nil {
		return nil, err
	}

	if err := enqueueQuoteSyncTx(tx, "tag", tag.UUID, "upsert", tag); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return tag, nil
}

func upsertQuoteTagTx(
	tx *sql.Tx,
	display string,
	norm string,
	isAnchor bool,
	anchorBookID int64,
	anchorBookMD5 string,
	anchorChapterIdx int,
	anchorCharOffset int,
	anchorTextAnchorJSON string,
	anchorExcerpt string,
	providedUUID string,
) (*models.QuoteTag, error) {
	now := time.Now().UnixMilli()
	var existingID int64
	var existingUUID string
	var existingIsAnchor int
	var existingBookID sql.NullInt64
	var existingBookMD5, existingAnchorJSON, existingExcerpt string
	var existingChap, existingOff int
	var existingCreated int64

	err := tx.QueryRow(`
		SELECT id, uuid, is_anchor, anchor_book_id, anchor_book_md5, anchor_chapter_idx,
		       anchor_char_offset, anchor_text_anchor_json, anchor_excerpt, created_at
		FROM quote_tags
		WHERE normalized_name = ?
		LIMIT 1
	`, norm).Scan(
		&existingID, &existingUUID, &existingIsAnchor, &existingBookID, &existingBookMD5,
		&existingChap, &existingOff, &existingAnchorJSON, &existingExcerpt, &existingCreated,
	)

	if err == nil {
		mergedAnchor := existingIsAnchor == 1 || isAnchor
		anchorInt := 0
		if mergedAnchor {
			anchorInt = 1
		}
		if isAnchor {
			if anchorBookID > 0 {
				existingBookID = sql.NullInt64{Int64: anchorBookID, Valid: true}
			}
			if anchorBookMD5 != "" {
				existingBookMD5 = anchorBookMD5
			}
			existingChap = anchorChapterIdx
			existingOff = anchorCharOffset
			if anchorTextAnchorJSON != "" {
				existingAnchorJSON = anchorTextAnchorJSON
			}
			if anchorExcerpt != "" {
				existingExcerpt = anchorExcerpt
			}
		}

		if _, err := tx.Exec(`
			UPDATE quote_tags
			SET name = ?, is_anchor = ?, anchor_book_id = ?, anchor_book_md5 = ?,
			    anchor_chapter_idx = ?, anchor_char_offset = ?, anchor_text_anchor_json = ?,
			    anchor_excerpt = ?, sync_status = ?, updated_at = ?, deleted_at = 0
			WHERE id = ?
		`, display, anchorInt, existingBookID, existingBookMD5, existingChap, existingOff,
			existingAnchorJSON, existingExcerpt, models.QuoteSyncPending, now, existingID); err != nil {
			return nil, err
		}

		return &models.QuoteTag{
			ID:                   existingID,
			UUID:                 existingUUID,
			Name:                 display,
			NormalizedName:       norm,
			IsAnchor:             mergedAnchor,
			AnchorBookID:         existingBookID.Int64,
			AnchorBookMD5:        existingBookMD5,
			AnchorChapterIdx:     existingChap,
			AnchorCharOffset:     existingOff,
			AnchorTextAnchorJSON: existingAnchorJSON,
			AnchorExcerpt:        existingExcerpt,
			SyncStatus:           models.QuoteSyncPending,
			CreatedAt:            existingCreated,
			UpdatedAt:            now,
		}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	tagUUID := providedUUID
	if tagUUID == "" {
		tagUUID, err = newQuoteUUID()
		if err != nil {
			return nil, err
		}
	}
	anchorInt := 0
	if isAnchor {
		anchorInt = 1
	}
	res, err := tx.Exec(`
		INSERT INTO quote_tags (
			uuid, name, normalized_name, is_anchor, anchor_book_id, anchor_book_md5,
			anchor_chapter_idx, anchor_char_offset, anchor_text_anchor_json, anchor_excerpt,
			sync_status, created_at, updated_at, deleted_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
	`, tagUUID, display, norm, anchorInt, nullableBookID(anchorBookID), anchorBookMD5,
		anchorChapterIdx, anchorCharOffset, anchorTextAnchorJSON, anchorExcerpt,
		models.QuoteSyncPending, now, now)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return &models.QuoteTag{
		ID:                   id,
		UUID:                 tagUUID,
		Name:                 display,
		NormalizedName:       norm,
		IsAnchor:             isAnchor,
		AnchorBookID:         anchorBookID,
		AnchorBookMD5:        anchorBookMD5,
		AnchorChapterIdx:     anchorChapterIdx,
		AnchorCharOffset:     anchorCharOffset,
		AnchorTextAnchorJSON: anchorTextAnchorJSON,
		AnchorExcerpt:        anchorExcerpt,
		SyncStatus:           models.QuoteSyncPending,
		CreatedAt:            now,
		UpdatedAt:            now,
	}, nil
}

// GetQuoteTagByID returns a tag by numeric ID.
func (r *Repository) GetQuoteTagByID(id int64) (*models.QuoteTag, error) {
	return r.scanSingleTag(`SELECT id, uuid, name, normalized_name, is_anchor, anchor_book_id, anchor_book_md5,
		anchor_chapter_idx, anchor_char_offset, anchor_text_anchor_json, anchor_excerpt,
		sync_status, created_at, updated_at, deleted_at FROM quote_tags WHERE id = ?`, id)
}

// GetQuoteTagByUUID returns a tag by UUID.
func (r *Repository) GetQuoteTagByUUID(uuid string) (*models.QuoteTag, error) {
	return r.scanSingleTag(`SELECT id, uuid, name, normalized_name, is_anchor, anchor_book_id, anchor_book_md5,
		anchor_chapter_idx, anchor_char_offset, anchor_text_anchor_json, anchor_excerpt,
		sync_status, created_at, updated_at, deleted_at FROM quote_tags WHERE uuid = ?`, uuid)
}

// GetQuoteTagByNormalizedName returns a tag by its normalized lowercase name.
func (r *Repository) GetQuoteTagByNormalizedName(raw string) (*models.QuoteTag, error) {
	norm := models.NormalizeTagName(raw)
	if norm == "" {
		return nil, ErrEmptyTagName
	}
	return r.scanSingleTag(`SELECT id, uuid, name, normalized_name, is_anchor, anchor_book_id, anchor_book_md5,
		anchor_chapter_idx, anchor_char_offset, anchor_text_anchor_json, anchor_excerpt,
		sync_status, created_at, updated_at, deleted_at FROM quote_tags WHERE normalized_name = ?`, norm)
}

func (r *Repository) scanSingleTag(query string, arg any) (*models.QuoteTag, error) {
	var t models.QuoteTag
	var isAnchor int
	var bookID sql.NullInt64
	err := r.db.QueryRow(query, arg).Scan(
		&t.ID, &t.UUID, &t.Name, &t.NormalizedName, &isAnchor, &bookID, &t.AnchorBookMD5,
		&t.AnchorChapterIdx, &t.AnchorCharOffset, &t.AnchorTextAnchorJSON, &t.AnchorExcerpt,
		&t.SyncStatus, &t.CreatedAt, &t.UpdatedAt, &t.DeletedAt,
	)
	if err != nil {
		return nil, err
	}
	t.IsAnchor = isAnchor == 1
	t.AnchorBookID = bookID.Int64
	return &t, nil
}

// ListQuoteTags returns tags with counts of active (non-deleted) linked quotes.
func (r *Repository) ListQuoteTags(includeDeleted bool) ([]models.QuoteTag, error) {
	where := "WHERE t.deleted_at = 0"
	if includeDeleted {
		where = ""
	}
	rows, err := r.db.Query(fmt.Sprintf(`
		SELECT t.id, t.uuid, t.name, t.normalized_name, t.is_anchor, t.anchor_book_id,
		       t.anchor_book_md5, t.anchor_chapter_idx, t.anchor_char_offset,
		       t.anchor_text_anchor_json, t.anchor_excerpt, t.sync_status,
		       t.created_at, t.updated_at, t.deleted_at,
		       COUNT(CASE WHEN q.id IS NOT NULL AND q.deleted_at = 0 THEN 1 END) AS quote_count
		FROM quote_tags t
		LEFT JOIN quote_tag_links l ON l.tag_id = t.id
		LEFT JOIN quotes q ON q.id = l.quote_id
		%s
		GROUP BY t.id
		ORDER BY t.normalized_name ASC
	`, where))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tags := make([]models.QuoteTag, 0)
	for rows.Next() {
		var t models.QuoteTag
		var isAnchor int
		var bookID sql.NullInt64
		if err := rows.Scan(
			&t.ID, &t.UUID, &t.Name, &t.NormalizedName, &isAnchor, &bookID,
			&t.AnchorBookMD5, &t.AnchorChapterIdx, &t.AnchorCharOffset,
			&t.AnchorTextAnchorJSON, &t.AnchorExcerpt, &t.SyncStatus,
			&t.CreatedAt, &t.UpdatedAt, &t.DeletedAt, &t.QuoteCount,
		); err != nil {
			return nil, err
		}
		t.IsAnchor = isAnchor == 1
		t.AnchorBookID = bookID.Int64
		tags = append(tags, t)
	}
	return tags, rows.Err()
}

// ClearTagAnchor removes the anchor position from a tag without deleting the tag or its linked quotes.
func (r *Repository) ClearTagAnchor(id int64) error {
	now := time.Now().UnixMilli()
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`
		UPDATE quote_tags
		SET is_anchor = 0, anchor_book_id = NULL, anchor_book_md5 = '',
		    anchor_chapter_idx = 0, anchor_char_offset = 0, anchor_text_anchor_json = '',
		    anchor_excerpt = '', sync_status = ?, updated_at = ?
		WHERE id = ? AND deleted_at = 0
	`, models.QuoteSyncPending, now, id); err != nil {
		return err
	}

	var t models.QuoteTag
	var isAnchor int
	var bookID sql.NullInt64
	if err := tx.QueryRow(`
		SELECT id, uuid, name, normalized_name, is_anchor, anchor_book_id, anchor_book_md5,
		       anchor_chapter_idx, anchor_char_offset, anchor_text_anchor_json, anchor_excerpt,
		       sync_status, created_at, updated_at, deleted_at
		FROM quote_tags WHERE id = ?
	`, id).Scan(
		&t.ID, &t.UUID, &t.Name, &t.NormalizedName, &isAnchor, &bookID,
		&t.AnchorBookMD5, &t.AnchorChapterIdx, &t.AnchorCharOffset,
		&t.AnchorTextAnchorJSON, &t.AnchorExcerpt, &t.SyncStatus,
		&t.CreatedAt, &t.UpdatedAt, &t.DeletedAt,
	); err != nil {
		return err
	}
	t.IsAnchor = isAnchor == 1
	t.AnchorBookID = bookID.Int64

	if err := enqueueQuoteSyncTx(tx, "tag", t.UUID, "upsert", &t); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteQuoteTag marks a tag as deleted and enqueues a tombstone for sync.
func (r *Repository) DeleteQuoteTag(id int64) error {
	now := time.Now().UnixMilli()
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var tagUUID string
	if err := tx.QueryRow(`SELECT uuid FROM quote_tags WHERE id = ?`, id).Scan(&tagUUID); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		UPDATE quote_tags
		SET deleted_at = ?, updated_at = ?, sync_status = ?
		WHERE id = ?
	`, now, now, models.QuoteSyncDeleted, id); err != nil {
		return err
	}
	if err := enqueueQuoteSyncTx(tx, "tag", tagUUID, "delete", map[string]any{
		"uuid":      tagUUID,
		"deletedAt": now,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateQuote validates and persists a quote or bookmark along with its tags and sync queue entry.
func (r *Repository) CreateQuote(input models.CreateQuoteInput) (*models.Quote, error) {
	kind := strings.TrimSpace(input.Kind)
	if kind == "" {
		kind = models.QuoteKindQuote
	}
	if !models.IsValidQuoteKind(kind) {
		return nil, ErrInvalidQuoteKind
	}

	text := strings.TrimSpace(input.Text)
	if text == "" {
		return nil, ErrEmptyQuoteText
	}

	role := strings.TrimSpace(input.Role)
	if kind == models.QuoteKindQuote {
		if !models.IsValidQuoteRole(role) {
			return nil, ErrInvalidQuoteRole
		}
	} else if role != "" && !models.IsValidQuoteRole(role) {
		return nil, ErrInvalidQuoteRole
	}

	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = models.QuoteStatusInbox
	}
	if !models.IsValidQuoteStatus(status) {
		return nil, ErrInvalidQuoteStatus
	}

	cleanTags := sanitizeTags(input.Tags)
	if kind == models.QuoteKindQuote && len(cleanTags) == 0 {
		return nil, ErrQuoteTagRequired
	}

	quoteUUID := strings.TrimSpace(input.UUID)
	if quoteUUID == "" {
		var err error
		quoteUUID, err = newQuoteUUID()
		if err != nil {
			return nil, err
		}
	}

	now := time.Now().UnixMilli()
	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.Exec(`
		INSERT INTO quotes (
			uuid, book_id, book_file_md5, book_filename, book_title, book_author,
			kind, role, text, context_before, context_after, comment,
			chapter_idx, char_offset, text_anchor_json, progress_percent,
			status, sync_status, device_id, created_at, updated_at, deleted_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
	`,
		quoteUUID, nullableBookID(input.BookID), strings.TrimSpace(input.BookFileMD5),
		strings.TrimSpace(input.BookFilename), strings.TrimSpace(input.BookTitle), strings.TrimSpace(input.BookAuthor),
		kind, role, text, strings.TrimSpace(input.ContextBefore), strings.TrimSpace(input.ContextAfter),
		strings.TrimSpace(input.Comment), input.ChapterIdx, input.CharOffset, input.TextAnchorJSON,
		input.ProgressPct, status, models.QuoteSyncPending, strings.TrimSpace(input.DeviceID), now, now,
	)
	if err != nil {
		return nil, err
	}
	quoteID, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}

	persistedTags := make([]models.QuoteTag, 0, len(cleanTags))
	for _, display := range cleanTags {
		norm := models.NormalizeTagName(display)
		tag, err := upsertQuoteTagTx(tx, display, norm, false, 0, "", 0, 0, "", "", "")
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO quote_tag_links (quote_id, tag_id, created_at)
			VALUES (?, ?, ?)
		`, quoteID, tag.ID, now); err != nil {
			return nil, err
		}
		persistedTags = append(persistedTags, *tag)
	}

	quote := &models.Quote{
		ID:             quoteID,
		UUID:           quoteUUID,
		BookID:         input.BookID,
		BookFileMD5:    strings.TrimSpace(input.BookFileMD5),
		BookFilename:   strings.TrimSpace(input.BookFilename),
		BookTitle:      strings.TrimSpace(input.BookTitle),
		BookAuthor:     strings.TrimSpace(input.BookAuthor),
		Kind:           kind,
		Role:           role,
		Text:           text,
		ContextBefore:  strings.TrimSpace(input.ContextBefore),
		ContextAfter:   strings.TrimSpace(input.ContextAfter),
		Comment:        strings.TrimSpace(input.Comment),
		ChapterIdx:     input.ChapterIdx,
		CharOffset:     input.CharOffset,
		TextAnchorJSON: input.TextAnchorJSON,
		ProgressPct:    input.ProgressPct,
		Status:         status,
		SyncStatus:     models.QuoteSyncPending,
		DeviceID:       strings.TrimSpace(input.DeviceID),
		CreatedAt:      now,
		UpdatedAt:      now,
		Tags:           persistedTags,
	}

	if err := enqueueQuoteSyncTx(tx, "quote", quote.UUID, "upsert", quote); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return quote, nil
}

// GetQuoteByID returns a quote with its attached tags by ID.
func (r *Repository) GetQuoteByID(id int64) (*models.Quote, error) {
	return r.getSingleQuote(`WHERE q.id = ?`, id)
}

// GetQuoteByUUID returns a quote with its attached tags by UUID.
func (r *Repository) GetQuoteByUUID(uuid string) (*models.Quote, error) {
	return r.getSingleQuote(`WHERE q.uuid = ?`, uuid)
}

func (r *Repository) getSingleQuote(whereClause string, arg any) (*models.Quote, error) {
	var q models.Quote
	var bookID sql.NullInt64
	err := r.db.QueryRow(fmt.Sprintf(`
		SELECT q.id, q.uuid, q.book_id,
		       COALESCE(NULLIF(b.file_md5, ''), q.book_file_md5),
		       COALESCE(NULLIF(b.filename, ''), q.book_filename),
		       COALESCE(NULLIF(b.title, ''), q.book_title),
		       COALESCE(NULLIF(b.author, ''), q.book_author),
		       q.kind, q.role, q.text, q.context_before, q.context_after, q.comment,
		       q.chapter_idx, q.char_offset, q.text_anchor_json, q.progress_percent,
		       q.status, q.sync_status, q.device_id, q.created_at, q.updated_at, q.deleted_at
		FROM quotes q
		LEFT JOIN books b ON b.id = q.book_id
		%s
		LIMIT 1
	`, whereClause), arg).Scan(
		&q.ID, &q.UUID, &bookID, &q.BookFileMD5, &q.BookFilename, &q.BookTitle, &q.BookAuthor,
		&q.Kind, &q.Role, &q.Text, &q.ContextBefore, &q.ContextAfter, &q.Comment,
		&q.ChapterIdx, &q.CharOffset, &q.TextAnchorJSON, &q.ProgressPct,
		&q.Status, &q.SyncStatus, &q.DeviceID, &q.CreatedAt, &q.UpdatedAt, &q.DeletedAt,
	)
	if err != nil {
		return nil, err
	}
	q.BookID = bookID.Int64
	tags, err := r.getTagsForQuote(q.ID)
	if err != nil {
		return nil, err
	}
	q.Tags = tags
	return &q, nil
}

// ListQuotes returns quotes matching filter ordered by updated_at DESC, id DESC.
func (r *Repository) ListQuotes(filter models.QuoteFilter) ([]models.Quote, error) {
	clauses := make([]string, 0, 6)
	args := make([]any, 0, 6)

	if !filter.IncludeDeleted {
		clauses = append(clauses, "q.deleted_at = 0")
	}
	if filter.BookID > 0 {
		clauses = append(clauses, "q.book_id = ?")
		args = append(args, filter.BookID)
	}
	if md5 := strings.TrimSpace(filter.BookFileMD5); md5 != "" {
		clauses = append(clauses, "q.book_file_md5 = ?")
		args = append(args, md5)
	}
	if kind := strings.TrimSpace(filter.Kind); kind != "" {
		clauses = append(clauses, "q.kind = ?")
		args = append(args, kind)
	}
	if role := strings.TrimSpace(filter.Role); role != "" {
		clauses = append(clauses, "q.role = ?")
		args = append(args, role)
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		clauses = append(clauses, "q.status = ?")
		args = append(args, status)
	}
	if normTag := models.NormalizeTagName(filter.Tag); normTag != "" {
		clauses = append(clauses, `EXISTS (
			SELECT 1 FROM quote_tag_links l
			JOIN quote_tags t ON t.id = l.tag_id
			WHERE l.quote_id = q.id AND t.normalized_name = ? AND t.deleted_at = 0
		)`)
		args = append(args, normTag)
	}

	where := ""
	if len(clauses) > 0 {
		where = "WHERE " + strings.Join(clauses, " AND ")
	}

	rows, err := r.db.Query(fmt.Sprintf(`
		SELECT q.id, q.uuid, q.book_id,
		       COALESCE(NULLIF(b.file_md5, ''), q.book_file_md5),
		       COALESCE(NULLIF(b.filename, ''), q.book_filename),
		       COALESCE(NULLIF(b.title, ''), q.book_title),
		       COALESCE(NULLIF(b.author, ''), q.book_author),
		       q.kind, q.role, q.text, q.context_before, q.context_after, q.comment,
		       q.chapter_idx, q.char_offset, q.text_anchor_json, q.progress_percent,
		       q.status, q.sync_status, q.device_id, q.created_at, q.updated_at, q.deleted_at
		FROM quotes q
		LEFT JOIN books b ON b.id = q.book_id
		%s
		ORDER BY q.updated_at DESC, q.id DESC
	`, where), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	quotes := make([]models.Quote, 0)
	for rows.Next() {
		var q models.Quote
		var bookID sql.NullInt64
		if err := rows.Scan(
			&q.ID, &q.UUID, &bookID, &q.BookFileMD5, &q.BookFilename, &q.BookTitle, &q.BookAuthor,
			&q.Kind, &q.Role, &q.Text, &q.ContextBefore, &q.ContextAfter, &q.Comment,
			&q.ChapterIdx, &q.CharOffset, &q.TextAnchorJSON, &q.ProgressPct,
			&q.Status, &q.SyncStatus, &q.DeviceID, &q.CreatedAt, &q.UpdatedAt, &q.DeletedAt,
		); err != nil {
			return nil, err
		}
		q.BookID = bookID.Int64
		quotes = append(quotes, q)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range quotes {
		tags, err := r.getTagsForQuote(quotes[i].ID)
		if err != nil {
			return nil, err
		}
		quotes[i].Tags = tags
	}
	return quotes, nil
}

func (r *Repository) getTagsForQuote(quoteID int64) ([]models.QuoteTag, error) {
	rows, err := r.db.Query(`
		SELECT t.id, t.uuid, t.name, t.normalized_name, t.is_anchor, t.anchor_book_id,
		       t.anchor_book_md5, t.anchor_chapter_idx, t.anchor_char_offset,
		       t.anchor_text_anchor_json, t.anchor_excerpt, t.sync_status,
		       t.created_at, t.updated_at, t.deleted_at
		FROM quote_tags t
		JOIN quote_tag_links l ON l.tag_id = t.id
		WHERE l.quote_id = ? AND t.deleted_at = 0
		ORDER BY t.normalized_name ASC
	`, quoteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tags := make([]models.QuoteTag, 0)
	for rows.Next() {
		var t models.QuoteTag
		var isAnchor int
		var bookID sql.NullInt64
		if err := rows.Scan(
			&t.ID, &t.UUID, &t.Name, &t.NormalizedName, &isAnchor, &bookID,
			&t.AnchorBookMD5, &t.AnchorChapterIdx, &t.AnchorCharOffset,
			&t.AnchorTextAnchorJSON, &t.AnchorExcerpt, &t.SyncStatus,
			&t.CreatedAt, &t.UpdatedAt, &t.DeletedAt,
		); err != nil {
			return nil, err
		}
		t.IsAnchor = isAnchor == 1
		t.AnchorBookID = bookID.Int64
		tags = append(tags, t)
	}
	return tags, rows.Err()
}

// UpdateQuote updates a quote's role, comment, status, and tag links while enforcing invariants.
func (r *Repository) UpdateQuote(input models.UpdateQuoteInput) (*models.Quote, error) {
	existing, err := r.GetQuoteByID(input.ID)
	if err != nil {
		return nil, err
	}

	role := strings.TrimSpace(input.Role)
	if role == "" {
		role = existing.Role
	}
	if existing.Kind == models.QuoteKindQuote && !models.IsValidQuoteRole(role) {
		return nil, ErrInvalidQuoteRole
	}
	if existing.Kind != models.QuoteKindQuote && role != "" && !models.IsValidQuoteRole(role) {
		return nil, ErrInvalidQuoteRole
	}

	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = existing.Status
	}
	if !models.IsValidQuoteStatus(status) {
		return nil, ErrInvalidQuoteStatus
	}

	cleanTags := sanitizeTags(input.Tags)
	if existing.Kind == models.QuoteKindQuote && len(cleanTags) == 0 {
		return nil, ErrQuoteTagRequired
	}

	now := time.Now().UnixMilli()
	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`
		UPDATE quotes
		SET role = ?, comment = ?, status = ?, sync_status = ?, updated_at = ?
		WHERE id = ?
	`, role, strings.TrimSpace(input.Comment), status, models.QuoteSyncPending, now, input.ID); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(`DELETE FROM quote_tag_links WHERE quote_id = ?`, input.ID); err != nil {
		return nil, err
	}
	for _, display := range cleanTags {
		norm := models.NormalizeTagName(display)
		tag, err := upsertQuoteTagTx(tx, display, norm, false, 0, "", 0, 0, "", "", "")
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO quote_tag_links (quote_id, tag_id, created_at)
			VALUES (?, ?, ?)
		`, input.ID, tag.ID, now); err != nil {
			return nil, err
		}
	}

	if err := enqueueQuoteSyncTx(tx, "quote", existing.UUID, "upsert", map[string]any{
		"uuid":      existing.UUID,
		"role":      role,
		"comment":   strings.TrimSpace(input.Comment),
		"status":    status,
		"tags":      cleanTags,
		"updatedAt": now,
	}); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetQuoteByID(input.ID)
}

// UpdateQuoteStatus changes the workflow status of a quote and queues it for sync.
func (r *Repository) UpdateQuoteStatus(id int64, status string) error {
	status = strings.TrimSpace(status)
	if !models.IsValidQuoteStatus(status) {
		return ErrInvalidQuoteStatus
	}
	now := time.Now().UnixMilli()
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var quoteUUID string
	if err := tx.QueryRow(`SELECT uuid FROM quotes WHERE id = ?`, id).Scan(&quoteUUID); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		UPDATE quotes SET status = ?, sync_status = ?, updated_at = ? WHERE id = ?
	`, status, models.QuoteSyncPending, now, id); err != nil {
		return err
	}
	if err := enqueueQuoteSyncTx(tx, "quote", quoteUUID, "upsert", map[string]any{
		"uuid":      quoteUUID,
		"status":    status,
		"updatedAt": now,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteQuote performs a soft delete and enqueues a tombstone packet.
func (r *Repository) DeleteQuote(id int64) error {
	now := time.Now().UnixMilli()
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var quoteUUID string
	if err := tx.QueryRow(`SELECT uuid FROM quotes WHERE id = ?`, id).Scan(&quoteUUID); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		UPDATE quotes SET deleted_at = ?, updated_at = ?, sync_status = ? WHERE id = ?
	`, now, now, models.QuoteSyncDeleted, id); err != nil {
		return err
	}
	if err := enqueueQuoteSyncTx(tx, "quote", quoteUUID, "delete", map[string]any{
		"uuid":      quoteUUID,
		"deletedAt": now,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func enqueueQuoteSyncTx(tx *sql.Tx, entityType, entityUUID, action string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	_, err = tx.Exec(`
		INSERT INTO quote_sync_queue (entity_type, entity_uuid, action, payload_json, attempts, last_error, created_at, updated_at)
		VALUES (?, ?, ?, ?, 0, '', ?, ?)
		ON CONFLICT(entity_type, entity_uuid) DO UPDATE SET
			action = excluded.action,
			payload_json = excluded.payload_json,
			updated_at = excluded.updated_at
	`, entityType, entityUUID, action, string(raw), now, now)
	return err
}

// ListQuoteSyncQueue returns all pending quote/tag sync queue items.
func (r *Repository) ListQuoteSyncQueue() ([]models.QuoteSyncQueueItem, error) {
	rows, err := r.db.Query(`
		SELECT id, entity_type, entity_uuid, action, payload_json, attempts, last_error, created_at, updated_at
		FROM quote_sync_queue
		ORDER BY created_at ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]models.QuoteSyncQueueItem, 0)
	for rows.Next() {
		var it models.QuoteSyncQueueItem
		if err := rows.Scan(
			&it.ID, &it.EntityType, &it.EntityUUID, &it.Action,
			&it.PayloadJSON, &it.Attempts, &it.LastError, &it.CreatedAt, &it.UpdatedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// DeleteQuoteSyncQueueItem removes a processed item from quote_sync_queue.
func (r *Repository) DeleteQuoteSyncQueueItem(id int64) error {
	_, err := r.db.Exec(`DELETE FROM quote_sync_queue WHERE id = ?`, id)
	return err
}
