package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"MyRreader/internal/models"
)

var (
	ErrEmptyNoteTitle     = errors.New("reflection note title cannot be empty")
	ErrInvalidNoteStatus  = errors.New("invalid reflection note status")
	ErrEmptyMetaTagName   = errors.New("meta-tag name cannot be empty")
)

func isValidNoteStatus(status string) bool {
	return status == models.QuoteStatusRepository || status == models.QuoteStatusArchive
}

// ListAllBookmarks returns all bookmarks across all books plus any orphan synced bookmarks.
func (r *Repository) ListAllBookmarks() ([]models.BookmarkItem, error) {
	rows, err := r.db.Query(`
		SELECT b.id, b.sync_id, b.book_id,
		       COALESCE(bk.title, ''), COALESCE(bk.author, ''), COALESCE(bk.filename, ''), COALESCE(bk.file_md5, ''),
		       b.chapter_idx, b.char_offset, b.text_anchor, b.excerpt, b.note,
		       b.progress_percent, b.created_at, b.updated_at
		FROM bookmarks b
		LEFT JOIN books bk ON bk.id = b.book_id
		ORDER BY b.updated_at DESC, b.created_at DESC, b.id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]models.BookmarkItem, 0)
	seenSync := make(map[string]struct{})
	for rows.Next() {
		var it models.BookmarkItem
		var bookID sql.NullInt64
		if err := rows.Scan(
			&it.ID, &it.SyncID, &bookID,
			&it.BookTitle, &it.BookAuthor, &it.BookFilename, &it.BookFileMD5,
			&it.ChapterIdx, &it.CharOffset, &it.TextAnchor, &it.Excerpt, &it.Note,
			&it.ProgressPercent, &it.CreatedAt, &it.UpdatedAt,
		); err != nil {
			return nil, err
		}
		it.BookID = bookID.Int64
		if it.UpdatedAt == 0 {
			it.UpdatedAt = it.CreatedAt
		}
		if it.SyncID != "" {
			seenSync[it.SyncID] = struct{}{}
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	orphanRows, err := r.db.Query(`
		SELECT id, uuid, book_file_md5, book_filename, book_title, book_author,
		       chapter_idx, char_offset, text_anchor_json, text, comment,
		       progress_percent, created_at, updated_at
		FROM quotes
		WHERE kind = ? AND deleted_at = 0 AND book_id IS NULL
		ORDER BY updated_at DESC, id DESC
	`, models.QuoteKindBookmark)
	if err != nil {
		return nil, err
	}
	defer orphanRows.Close()

	for orphanRows.Next() {
		var it models.BookmarkItem
		if err := orphanRows.Scan(
			&it.OrphanQuoteID, &it.SyncID, &it.BookFileMD5, &it.BookFilename, &it.BookTitle, &it.BookAuthor,
			&it.ChapterIdx, &it.CharOffset, &it.TextAnchor, &it.Excerpt, &it.Note,
			&it.ProgressPercent, &it.CreatedAt, &it.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if it.SyncID != "" {
			if _, ok := seenSync[it.SyncID]; ok {
				continue
			}
			seenSync[it.SyncID] = struct{}{}
		}
		it.IsOrphan = true
		items = append(items, it)
	}
	if err := orphanRows.Err(); err != nil {
		return nil, err
	}

	sort.SliceStable(items, func(i, j int) bool {
		if items[i].UpdatedAt != items[j].UpdatedAt {
			return items[i].UpdatedAt > items[j].UpdatedAt
		}
		if items[i].CreatedAt != items[j].CreatedAt {
			return items[i].CreatedAt > items[j].CreatedAt
		}
		return items[i].ID > items[j].ID
	})
	return items, nil
}

// UpdateBookmarkNote updates a bookmark's note and enqueues it for Google Drive quote/bookmark sync.
func (r *Repository) UpdateBookmarkNote(id int64, note string) (*models.BookmarkItem, error) {
	now := time.Now().UnixMilli()
	cleanNote := strings.TrimSpace(note)

	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var it models.BookmarkItem
	var bookID sql.NullInt64
	if err := tx.QueryRow(`
		SELECT b.id, b.sync_id, b.book_id,
		       COALESCE(bk.title, ''), COALESCE(bk.author, ''), COALESCE(bk.filename, ''), COALESCE(bk.file_md5, ''),
		       b.chapter_idx, b.char_offset, b.text_anchor, b.excerpt, b.progress_percent, b.created_at
		FROM bookmarks b
		LEFT JOIN books bk ON bk.id = b.book_id
		WHERE b.id = ?
	`, id).Scan(
		&it.ID, &it.SyncID, &bookID,
		&it.BookTitle, &it.BookAuthor, &it.BookFilename, &it.BookFileMD5,
		&it.ChapterIdx, &it.CharOffset, &it.TextAnchor, &it.Excerpt, &it.ProgressPercent, &it.CreatedAt,
	); err != nil {
		return nil, err
	}
	it.BookID = bookID.Int64
	it.Note = cleanNote
	it.UpdatedAt = now

	if strings.TrimSpace(it.SyncID) == "" {
		uid, err := newQuoteUUID()
		if err != nil {
			return nil, err
		}
		it.SyncID = uid
	}

	if _, err := tx.Exec(`
		UPDATE bookmarks SET sync_id = ?, note = ?, updated_at = ? WHERE id = ?
	`, it.SyncID, cleanNote, now, id); err != nil {
		return nil, err
	}

	if err := enqueueQuoteSyncTx(tx, "quote", it.SyncID, "upsert", map[string]any{
		"uuid":            it.SyncID,
		"kind":            models.QuoteKindBookmark,
		"bookId":          it.BookID,
		"chapterIdx":      it.ChapterIdx,
		"charOffset":      it.CharOffset,
		"textAnchorJson":  it.TextAnchor,
		"text":            it.Excerpt,
		"comment":         cleanNote,
		"progressPercent": it.ProgressPercent,
		"createdAt":       it.CreatedAt,
		"updatedAt":       now,
	}); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &it, nil
}

// ListMetaTags returns all Layer 2 umbrella meta-tags with their member quote tag IDs.
func (r *Repository) ListMetaTags() ([]models.MetaTag, error) {
	rows, err := r.db.Query(`
		SELECT id, uuid, name, normalized_name, source, created_at, updated_at
		FROM meta_tags
		ORDER BY normalized_name ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]models.MetaTag, 0)
	byID := make(map[int64]int)
	for rows.Next() {
		var mt models.MetaTag
		if err := rows.Scan(&mt.ID, &mt.UUID, &mt.Name, &mt.NormalizedName, &mt.Source, &mt.CreatedAt, &mt.UpdatedAt); err != nil {
			return nil, err
		}
		mt.MemberTagIDs = []int64{}
		byID[mt.ID] = len(list)
		list = append(list, mt)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return list, nil
	}

	mRows, err := r.db.Query(`
		SELECT m.meta_tag_id, m.tag_id
		FROM meta_tag_members m
		JOIN quote_tags t ON t.id = m.tag_id
		WHERE t.deleted_at = 0
		ORDER BY m.meta_tag_id ASC, t.normalized_name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer mRows.Close()

	for mRows.Next() {
		var mtID, tagID int64
		if err := mRows.Scan(&mtID, &tagID); err != nil {
			return nil, err
		}
		if idx, ok := byID[mtID]; ok {
			list[idx].MemberTagIDs = append(list[idx].MemberTagIDs, tagID)
		}
	}
	return list, mRows.Err()
}

// SaveMetaTag creates or updates a Layer 2 umbrella meta-tag and its member tag links.
func (r *Repository) SaveMetaTag(input models.SaveMetaTagInput) (*models.MetaTag, error) {
	display := models.CleanTagDisplay(input.Name)
	norm := models.NormalizeTagName(display)
	if norm == "" {
		return nil, ErrEmptyMetaTagName
	}
	source := strings.TrimSpace(input.Source)
	if source == "" {
		source = "manual"
	}

	now := time.Now().UnixMilli()
	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var targetID int64
	var targetUUID string
	var createdAt int64

	if input.ID > 0 {
		err = tx.QueryRow(`SELECT id, uuid, created_at FROM meta_tags WHERE id = ?`, input.ID).Scan(&targetID, &targetUUID, &createdAt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	if targetID == 0 {
		err = tx.QueryRow(`SELECT id, uuid, created_at FROM meta_tags WHERE normalized_name = ? LIMIT 1`, norm).Scan(&targetID, &targetUUID, &createdAt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}

	if targetID > 0 {
		if _, err := tx.Exec(`
			UPDATE meta_tags
			SET name = ?, normalized_name = ?, source = ?, updated_at = ?
			WHERE id = ?
		`, display, norm, source, now, targetID); err != nil {
			return nil, err
		}
	} else {
		uid, err := newQuoteUUID()
		if err != nil {
			return nil, err
		}
		targetUUID = uid
		createdAt = now
		res, err := tx.Exec(`
			INSERT INTO meta_tags (uuid, name, normalized_name, source, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
		`, targetUUID, display, norm, source, createdAt, now)
		if err != nil {
			return nil, err
		}
		targetID, err = res.LastInsertId()
		if err != nil {
			return nil, err
		}
	}

	if _, err := tx.Exec(`DELETE FROM meta_tag_members WHERE meta_tag_id = ?`, targetID); err != nil {
		return nil, err
	}

	seenMembers := make(map[int64]struct{}, len(input.MemberTagIDs))
	cleanMembers := make([]int64, 0, len(input.MemberTagIDs))
	for _, tid := range input.MemberTagIDs {
		if tid <= 0 {
			continue
		}
		if _, ok := seenMembers[tid]; ok {
			continue
		}
		seenMembers[tid] = struct{}{}
		if _, err := tx.Exec(`
			INSERT OR IGNORE INTO meta_tag_members (meta_tag_id, tag_id, weight, created_at)
			VALUES (?, ?, 1.0, ?)
		`, targetID, tid, now); err != nil {
			return nil, err
		}
		cleanMembers = append(cleanMembers, tid)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &models.MetaTag{
		ID:             targetID,
		UUID:           targetUUID,
		Name:           display,
		NormalizedName: norm,
		Source:         source,
		MemberTagIDs:   cleanMembers,
		CreatedAt:      createdAt,
		UpdatedAt:      now,
	}, nil
}

// DeleteMetaTag removes a Layer 2 meta-tag by ID.
func (r *Repository) DeleteMetaTag(id int64) error {
	_, err := r.db.Exec(`DELETE FROM meta_tags WHERE id = ?`, id)
	return err
}

// ListReflectionNotes returns Layer 2 synthesis notes, optionally filtered by status ("repository" | "archive").
func (r *Repository) ListReflectionNotes(status string) ([]models.ReflectionNote, error) {
	status = strings.TrimSpace(status)
	var rows *sql.Rows
	var err error
	if status != "" {
		if !isValidNoteStatus(status) {
			return nil, ErrInvalidNoteStatus
		}
		rows, err = r.db.Query(`
			SELECT id, uuid, title, body, status, tags_json, created_at, updated_at
			FROM reflection_notes
			WHERE status = ?
			ORDER BY updated_at DESC, id DESC
		`, status)
	} else {
		rows, err = r.db.Query(`
			SELECT id, uuid, title, body, status, tags_json, created_at, updated_at
			FROM reflection_notes
			ORDER BY updated_at DESC, id DESC
		`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	notes := make([]models.ReflectionNote, 0)
	for rows.Next() {
		var n models.ReflectionNote
		if err := rows.Scan(&n.ID, &n.UUID, &n.Title, &n.Body, &n.Status, &n.TagsJSON, &n.CreatedAt, &n.UpdatedAt); err != nil {
			return nil, err
		}
		notes = append(notes, n)
	}
	return notes, rows.Err()
}

// SaveReflectionNote creates or updates a reflection synthesis note in Layer 2.
func (r *Repository) SaveReflectionNote(input models.SaveReflectionNoteInput) (*models.ReflectionNote, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, ErrEmptyNoteTitle
	}
	body := strings.TrimSpace(input.Body)
	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = models.QuoteStatusRepository
	}
	if !isValidNoteStatus(status) {
		return nil, ErrInvalidNoteStatus
	}

	cleanTags := sanitizeTags(input.Tags)
	tagsBytes, err := json.Marshal(cleanTags)
	if err != nil {
		return nil, err
	}
	tagsJSON := string(tagsBytes)
	now := time.Now().UnixMilli()

	if input.ID > 0 {
		var existing models.ReflectionNote
		err := r.db.QueryRow(`
			SELECT id, uuid, created_at FROM reflection_notes WHERE id = ?
		`, input.ID).Scan(&existing.ID, &existing.UUID, &existing.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("reflection note not found: %w", err)
		}
		if _, err := r.db.Exec(`
			UPDATE reflection_notes
			SET title = ?, body = ?, status = ?, tags_json = ?, updated_at = ?
			WHERE id = ?
		`, title, body, status, tagsJSON, now, input.ID); err != nil {
			return nil, err
		}
		existing.Title = title
		existing.Body = body
		existing.Status = status
		existing.TagsJSON = tagsJSON
		existing.UpdatedAt = now
		return &existing, nil
	}

	uid, err := newQuoteUUID()
	if err != nil {
		return nil, err
	}
	res, err := r.db.Exec(`
		INSERT INTO reflection_notes (uuid, title, body, status, tags_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, uid, title, body, status, tagsJSON, now, now)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return &models.ReflectionNote{
		ID:        id,
		UUID:      uid,
		Title:     title,
		Body:      body,
		Status:    status,
		TagsJSON:  tagsJSON,
		CreatedAt: now,
		UpdatedAt: now,
	}, nil
}

// UpdateReflectionNoteStatus switches a reflection note between repository and archive.
func (r *Repository) UpdateReflectionNoteStatus(id int64, status string) error {
	status = strings.TrimSpace(status)
	if !isValidNoteStatus(status) {
		return ErrInvalidNoteStatus
	}
	now := time.Now().UnixMilli()
	_, err := r.db.Exec(`UPDATE reflection_notes SET status = ?, updated_at = ? WHERE id = ?`, status, now, id)
	return err
}

// DeleteReflectionNote deletes a reflection synthesis note by ID.
func (r *Repository) DeleteReflectionNote(id int64) error {
	_, err := r.db.Exec(`DELETE FROM reflection_notes WHERE id = ?`, id)
	return err
}
