package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // ADR-001: Pure-Go SQLite only (no CGO).

	"MyRreader/internal/models"
)

// CurrentSchemaVersion is the latest SQLite schema version managed by migrations.
const CurrentSchemaVersion = 10

// Open opens (or creates) the SQLite database at dbPath using pure-Go modernc.org/sqlite,
// configures WAL + synchronous=NORMAL pragmas, and applies versioned schema migrations.
func Open(dbPath string) (*sql.DB, error) {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// ADR-006: WAL mode, synchronous=NORMAL, and single writer connection prevent SQLITE_BUSY.
	conn.SetMaxOpenConns(1)

	if _, err := conn.Exec(`PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL; PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON;`); err != nil {
		conn.Close()
		return nil, fmt.Errorf("configure pragmas: %w", err)
	}

	if err := migrate(conn, dbPath); err != nil {
		conn.Close()
		return nil, fmt.Errorf("migrate schema: %w", err)
	}

	return conn, nil
}

// SchemaVersion returns the current PRAGMA user_version of the database.
func SchemaVersion(conn *sql.DB) (int, error) {
	var v int
	if err := conn.QueryRow(`PRAGMA user_version;`).Scan(&v); err != nil {
		return 0, err
	}
	return v, nil
}

func migrate(conn *sql.DB, dbPath string) error {
	version, err := SchemaVersion(conn)
	if err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}
	if version > CurrentSchemaVersion {
		return fmt.Errorf("database schema version %d is newer than supported version %d", version, CurrentSchemaVersion)
	}
	if version == CurrentSchemaVersion {
		return nil
	}

	// ADR-006: Versioned PRAGMA user_version migrations with on-disk backup before schema upgrade.
	hasBooks, err := tableExists(conn, "books")
	if err != nil {
		return fmt.Errorf("check existing schema: %w", err)
	}
	if hasBooks && isFileBackedDB(dbPath) {
		if err := backupDatabase(conn, dbPath, version); err != nil {
			return fmt.Errorf("backup database before migration: %w", err)
		}
	}

	if version < 1 {
		if err := migrateToV1(conn); err != nil {
			return fmt.Errorf("migrate v1: %w", err)
		}
	}
	if version < 2 {
		if err := migrateToV2(conn); err != nil {
			return fmt.Errorf("migrate v2: %w", err)
		}
	}
	if version < 3 {
		if err := migrateToV3(conn); err != nil {
			return fmt.Errorf("migrate v3: %w", err)
		}
	}
	if version < 4 {
		if err := migrateToV4(conn); err != nil {
			return fmt.Errorf("migrate v4: %w", err)
		}
	}
	if version < 5 {
		if err := migrateToV5(conn); err != nil {
			return fmt.Errorf("migrate v5: %w", err)
		}
	}
	if version < 6 {
		if err := migrateToV6(conn); err != nil {
			return fmt.Errorf("migrate v6: %w", err)
		}
	}
	if version < 7 {
		if err := migrateToV7(conn); err != nil {
			return fmt.Errorf("migrate v7: %w", err)
		}
	}
	if version < 8 {
		if err := migrateToV8(conn); err != nil {
			return fmt.Errorf("migrate v8: %w", err)
		}
	}
	if version < 9 {
		if err := migrateToV9(conn); err != nil {
			return fmt.Errorf("migrate v9: %w", err)
		}
	}
	if version < 10 {
		if err := migrateToV10(conn); err != nil {
			return fmt.Errorf("migrate v10: %w", err)
		}
	}
	return nil
}

func migrateToV10(conn *sql.DB) error {
	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	const ddlV10 = `
CREATE TABLE IF NOT EXISTS word_lookup_cache (
	query_norm  TEXT PRIMARY KEY,
	title       TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	extract     TEXT NOT NULL DEFAULT '',
	page_type   TEXT NOT NULL DEFAULT 'standard',
	url         TEXT NOT NULL DEFAULT '',
	source      TEXT NOT NULL DEFAULT 'ru.wikipedia.org',
	cached_at   TEXT NOT NULL DEFAULT ''
);
PRAGMA user_version = 10;
`
	if _, err := tx.Exec(ddlV10); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateToV9(conn *sql.DB) error {
	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	const ddlV9 = `
CREATE TABLE IF NOT EXISTS remote_state (
	transport_id TEXT NOT NULL,
	path         TEXT NOT NULL,
	etag         TEXT NOT NULL DEFAULT '',
	md5          TEXT NOT NULL DEFAULT '',
	sha256       TEXT NOT NULL DEFAULT '',
	size         INTEGER NOT NULL DEFAULT 0,
	mod_time     INTEGER NOT NULL DEFAULT 0, -- Unix seconds UTC
	provider_id  TEXT NOT NULL DEFAULT '',   -- deprecated drive_file_id/po_file_id or provider-specific ID
	synced_at    INTEGER NOT NULL DEFAULT 0, -- Unix seconds UTC
	PRIMARY KEY (transport_id, path)
);

CREATE INDEX IF NOT EXISTS idx_remote_state_transport_provider
	ON remote_state(transport_id, provider_id);
`
	if _, err := tx.Exec(ddlV9); err != nil {
		return err
	}

	nowSec := time.Now().UTC().Unix()
	insertRow := func(relPath, md5Hex string, size, modSec int64, providerID string) error {
		p := strings.TrimLeft(strings.TrimSpace(relPath), "/")
		pid := strings.TrimSpace(providerID)
		if p == "" || pid == "" {
			return nil
		}
		_, err := tx.Exec(`
			INSERT OR IGNORE INTO remote_state (transport_id, path, etag, md5, sha256, size, mod_time, provider_id, synced_at)
			VALUES ('gdrive_legacy', ?, '', ?, '', ?, ?, ?, ?)
		`, p, strings.ToLower(strings.TrimSpace(md5Hex)), size, modSec, pid, nowSec)
		return err
	}

	// One-time migration of existing non-empty Drive IDs into remote_state (transport_id = 'gdrive_legacy').
	bookRows, err := tx.Query(`SELECT filename, file_path, file_md5, drive_file_id, po_file_id, sync_timestamp_ms FROM books WHERE drive_file_id != '' OR po_file_id != ''`)
	if err != nil {
		return fmt.Errorf("query books for v9 backfill: %w", err)
	}
	type bookBackfill struct {
		filename   string
		filePath   string
		fileMD5    string
		driveID    string
		poID       string
		syncTsMs   int64
	}
	var bookItems []bookBackfill
	for bookRows.Next() {
		var b bookBackfill
		if sErr := bookRows.Scan(&b.filename, &b.filePath, &b.fileMD5, &b.driveID, &b.poID, &b.syncTsMs); sErr != nil {
			_ = bookRows.Close()
			return sErr
		}
		bookItems = append(bookItems, b)
	}
	if err := bookRows.Err(); err != nil {
		_ = bookRows.Close()
		return err
	}
	_ = bookRows.Close()

	for _, b := range bookItems {
		name := strings.TrimSpace(b.filename)
		if name == "" && strings.TrimSpace(b.filePath) != "" {
			name = filepath.Base(b.filePath)
		}
		if name == "" {
			continue
		}
		if b.driveID != "" {
			if err := insertRow(name, b.fileMD5, 0, 0, b.driveID); err != nil {
				return err
			}
		}
		if b.poID != "" {
			if err := insertRow(".myreader_positions/"+name+".po", "", 0, b.syncTsMs/1000, b.poID); err != nil {
				return err
			}
		}
	}

	if hasLayers, _ := tableExistsTx(tx, "book_layers"); hasLayers {
		layerRows, err := tx.Query(`SELECT file_hash, file_md5, drive_file_id, updated_at FROM book_layers WHERE drive_file_id != '' AND file_hash != ''`)
		if err != nil {
			return fmt.Errorf("query book_layers for v9 backfill: %w", err)
		}
		type layerBackfill struct {
			fileHash  string
			fileMD5   string
			driveID   string
			updatedAt int64
		}
		var layerItems []layerBackfill
		for layerRows.Next() {
			var l layerBackfill
			if sErr := layerRows.Scan(&l.fileHash, &l.fileMD5, &l.driveID, &l.updatedAt); sErr != nil {
				_ = layerRows.Close()
				return sErr
			}
			layerItems = append(layerItems, l)
		}
		if err := layerRows.Err(); err != nil {
			_ = layerRows.Close()
			return err
		}
		_ = layerRows.Close()

		for _, l := range layerItems {
			h := strings.ToLower(strings.TrimSpace(l.fileHash))
			if h == "" {
				continue
			}
			if err := insertRow(".myreader_layers/"+h+".layer.json", "", 0, l.updatedAt/1000, l.driveID); err != nil {
				return err
			}
		}
	}

	if hasRemoteBooks, _ := tableExistsTx(tx, "remote_books"); hasRemoteBooks {
		rbRows, err := tx.Query(`SELECT drive_file_id, name, size, md5_checksum, modified_ms, po_file_id, po_timestamp_ms FROM remote_books WHERE drive_file_id != '' OR po_file_id != ''`)
		if err != nil {
			return fmt.Errorf("query remote_books for v9 backfill: %w", err)
		}
		type rbBackfill struct {
			driveID   string
			name      string
			size      int64
			md5       string
			modMs     int64
			poID      string
			poTsMs    int64
		}
		var rbItems []rbBackfill
		for rbRows.Next() {
			var rb rbBackfill
			if sErr := rbRows.Scan(&rb.driveID, &rb.name, &rb.size, &rb.md5, &rb.modMs, &rb.poID, &rb.poTsMs); sErr != nil {
				_ = rbRows.Close()
				return sErr
			}
			rbItems = append(rbItems, rb)
		}
		if err := rbRows.Err(); err != nil {
			_ = rbRows.Close()
			return err
		}
		_ = rbRows.Close()

		for _, rb := range rbItems {
			name := strings.TrimSpace(rb.name)
			if name == "" {
				continue
			}
			if rb.driveID != "" {
				if err := insertRow(name, rb.md5, rb.size, rb.modMs/1000, rb.driveID); err != nil {
					return err
				}
			}
			if rb.poID != "" {
				if err := insertRow(".myreader_positions/"+name+".po", "", 0, rb.poTsMs/1000, rb.poID); err != nil {
					return err
				}
			}
		}
	}

	if _, err := tx.Exec(`PRAGMA user_version = 9;`); err != nil {
		return err
	}
	return tx.Commit()
}

func tableExistsTx(tx *sql.Tx, name string) (bool, error) {
	var cnt int
	err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name = ?`, name).Scan(&cnt)
	return cnt > 0, err
}

func migrateToV8(conn *sql.DB) error {
	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	const ddlV8 = `
CREATE TABLE IF NOT EXISTS book_layers (
	id               INTEGER PRIMARY KEY AUTOINCREMENT,
	book_id          INTEGER REFERENCES books(id) ON DELETE SET NULL,
	layer_id         TEXT NOT NULL DEFAULT '',
	schema_version   INTEGER NOT NULL DEFAULT 1,
	status           TEXT NOT NULL DEFAULT 'queued',
	file_hash        TEXT NOT NULL DEFAULT '',
	file_md5         TEXT NOT NULL DEFAULT '',
	filename         TEXT NOT NULL DEFAULT '',
	format           TEXT NOT NULL DEFAULT '',
	local_path       TEXT NOT NULL DEFAULT '',
	drive_file_id    TEXT NOT NULL DEFAULT '', -- deprecated (migrated to remote_state on v9)
	generator_engine TEXT NOT NULL DEFAULT '',
	generator_model  TEXT NOT NULL DEFAULT '',
	entries_count    INTEGER NOT NULL DEFAULT 0,
	error_message    TEXT NOT NULL DEFAULT '',
	created_at       INTEGER NOT NULL,
	updated_at       INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_book_layers_book_id ON book_layers(book_id);
CREATE INDEX IF NOT EXISTS idx_book_layers_file_hash ON book_layers(file_hash);
CREATE INDEX IF NOT EXISTS idx_book_layers_file_md5 ON book_layers(file_md5);
CREATE INDEX IF NOT EXISTS idx_book_layers_filename ON book_layers(filename);
CREATE INDEX IF NOT EXISTS idx_book_layers_status ON book_layers(status);

CREATE TABLE IF NOT EXISTS vocab_words (
	id                  INTEGER PRIMARY KEY AUTOINCREMENT,
	entity_uuid         TEXT NOT NULL UNIQUE,
	lemma               TEXT NOT NULL UNIQUE,
	display_text        TEXT NOT NULL DEFAULT '',
	status              TEXT NOT NULL DEFAULT 'untested',
	quiet_mode          INTEGER NOT NULL DEFAULT 0,
	exposure_count      INTEGER NOT NULL DEFAULT 0,
	cycle_exposures     INTEGER NOT NULL DEFAULT 0,
	streak_without_hint INTEGER NOT NULL DEFAULT 0,
	hint_count          INTEGER NOT NULL DEFAULT 0,
	check_pass_count    INTEGER NOT NULL DEFAULT 0,
	check_fail_count    INTEGER NOT NULL DEFAULT 0,
	check_skip_count    INTEGER NOT NULL DEFAULT 0,
	last_seen_at        INTEGER NOT NULL DEFAULT 0,
	last_event_at       INTEGER NOT NULL DEFAULT 0,
	last_event_uuid     TEXT NOT NULL DEFAULT '',
	updated_at          INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_vocab_words_status_quiet ON vocab_words(status, quiet_mode);

CREATE TABLE IF NOT EXISTS vocab_events (
	id             INTEGER PRIMARY KEY AUTOINCREMENT,
	event_uuid     TEXT NOT NULL UNIQUE,
	entity_uuid    TEXT NOT NULL,
	lemma          TEXT NOT NULL,
	book_file_hash TEXT NOT NULL DEFAULT '',
	book_file_md5  TEXT NOT NULL DEFAULT '',
	entry_id       TEXT NOT NULL DEFAULT '',
	type           TEXT NOT NULL,
	timestamp_ms   INTEGER NOT NULL,
	device_id      TEXT NOT NULL DEFAULT '',
	created_at     INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_vocab_events_book_entry_ts ON vocab_events(book_file_hash, entry_id, timestamp_ms);
CREATE INDEX IF NOT EXISTS idx_vocab_events_lemma_ts ON vocab_events(lemma, timestamp_ms, event_uuid);
CREATE INDEX IF NOT EXISTS idx_vocab_events_entity_uuid ON vocab_events(entity_uuid);

CREATE TABLE IF NOT EXISTS vocab_sync_queue (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	event_uuid   TEXT NOT NULL UNIQUE,
	payload_json TEXT NOT NULL DEFAULT '',
	attempts     INTEGER NOT NULL DEFAULT 0,
	last_error   TEXT NOT NULL DEFAULT '',
	created_at   INTEGER NOT NULL,
	updated_at   INTEGER NOT NULL
);

PRAGMA user_version = 8;
`
	if _, err := tx.Exec(ddlV8); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateToV7(conn *sql.DB) error {
	bmCols, err := tableColumns(conn, "bookmarks")
	if err != nil {
		return fmt.Errorf("inspect bookmarks columns: %w", err)
	}

	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if !bmCols["sync_id"] {
		if _, err := tx.Exec(`ALTER TABLE bookmarks ADD COLUMN sync_id TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("add bookmarks.sync_id: %w", err)
		}
	}
	if !bmCols["updated_at"] {
		if _, err := tx.Exec(`ALTER TABLE bookmarks ADD COLUMN updated_at INTEGER NOT NULL DEFAULT 0;`); err != nil {
			return fmt.Errorf("add bookmarks.updated_at: %w", err)
		}
	}

	const ddlV7 = `
CREATE TABLE IF NOT EXISTS quotes (
	id               INTEGER PRIMARY KEY AUTOINCREMENT,
	uuid             TEXT NOT NULL UNIQUE,
	book_id          INTEGER REFERENCES books(id) ON DELETE SET NULL,
	book_file_md5    TEXT NOT NULL DEFAULT '',
	book_filename    TEXT NOT NULL DEFAULT '',
	book_title       TEXT NOT NULL DEFAULT '',
	book_author      TEXT NOT NULL DEFAULT '',
	kind             TEXT NOT NULL DEFAULT 'quote',
	role             TEXT NOT NULL DEFAULT '',
	text             TEXT NOT NULL,
	context_before   TEXT NOT NULL DEFAULT '',
	context_after    TEXT NOT NULL DEFAULT '',
	comment          TEXT NOT NULL DEFAULT '',
	chapter_idx      INTEGER NOT NULL DEFAULT 0,
	char_offset      INTEGER NOT NULL DEFAULT 0,
	text_anchor_json TEXT NOT NULL DEFAULT '',
	progress_percent REAL NOT NULL DEFAULT 0.0,
	status           TEXT NOT NULL DEFAULT 'inbox',
	sync_status      TEXT NOT NULL DEFAULT 'pending',
	device_id        TEXT NOT NULL DEFAULT '',
	created_at       INTEGER NOT NULL,
	updated_at       INTEGER NOT NULL,
	deleted_at       INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_quotes_book_id ON quotes(book_id);
CREATE INDEX IF NOT EXISTS idx_quotes_status_updated ON quotes(status, updated_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_quotes_sync_status ON quotes(sync_status);
CREATE INDEX IF NOT EXISTS idx_quotes_book_md5 ON quotes(book_file_md5);

CREATE TABLE IF NOT EXISTS quote_tags (
	id                      INTEGER PRIMARY KEY AUTOINCREMENT,
	uuid                    TEXT NOT NULL UNIQUE,
	name                    TEXT NOT NULL,
	normalized_name         TEXT NOT NULL UNIQUE,
	is_anchor               INTEGER NOT NULL DEFAULT 0,
	anchor_book_id          INTEGER REFERENCES books(id) ON DELETE SET NULL,
	anchor_book_md5         TEXT NOT NULL DEFAULT '',
	anchor_chapter_idx      INTEGER NOT NULL DEFAULT 0,
	anchor_char_offset      INTEGER NOT NULL DEFAULT 0,
	anchor_text_anchor_json TEXT NOT NULL DEFAULT '',
	anchor_excerpt          TEXT NOT NULL DEFAULT '',
	sync_status             TEXT NOT NULL DEFAULT 'pending',
	created_at              INTEGER NOT NULL,
	updated_at              INTEGER NOT NULL,
	deleted_at              INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_quote_tags_sync_status ON quote_tags(sync_status);

CREATE TABLE IF NOT EXISTS quote_tag_links (
	quote_id   INTEGER NOT NULL REFERENCES quotes(id) ON DELETE CASCADE,
	tag_id     INTEGER NOT NULL REFERENCES quote_tags(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	PRIMARY KEY (quote_id, tag_id)
);

CREATE INDEX IF NOT EXISTS idx_quote_tag_links_tag ON quote_tag_links(tag_id, quote_id);

CREATE TABLE IF NOT EXISTS quote_sync_queue (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	entity_type  TEXT NOT NULL,
	entity_uuid  TEXT NOT NULL,
	action       TEXT NOT NULL,
	payload_json TEXT NOT NULL DEFAULT '',
	attempts     INTEGER NOT NULL DEFAULT 0,
	last_error   TEXT NOT NULL DEFAULT '',
	created_at   INTEGER NOT NULL,
	updated_at   INTEGER NOT NULL,
	UNIQUE(entity_type, entity_uuid)
);

CREATE TABLE IF NOT EXISTS meta_tags (
	id              INTEGER PRIMARY KEY AUTOINCREMENT,
	uuid            TEXT NOT NULL UNIQUE,
	name            TEXT NOT NULL,
	normalized_name TEXT NOT NULL UNIQUE,
	source          TEXT NOT NULL DEFAULT 'auto',
	created_at      INTEGER NOT NULL,
	updated_at      INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS meta_tag_members (
	meta_tag_id INTEGER NOT NULL REFERENCES meta_tags(id) ON DELETE CASCADE,
	tag_id      INTEGER NOT NULL REFERENCES quote_tags(id) ON DELETE CASCADE,
	weight      REAL NOT NULL DEFAULT 1.0,
	created_at  INTEGER NOT NULL,
	PRIMARY KEY (meta_tag_id, tag_id)
);

CREATE TABLE IF NOT EXISTS reflection_runs (
	id             INTEGER PRIMARY KEY AUTOINCREMENT,
	trigger_mode   TEXT NOT NULL DEFAULT 'manual',
	status         TEXT NOT NULL DEFAULT 'completed',
	quotes_scanned INTEGER NOT NULL DEFAULT 0,
	clusters_found INTEGER NOT NULL DEFAULT 0,
	used_llm       INTEGER NOT NULL DEFAULT 0,
	llm_model      TEXT NOT NULL DEFAULT '',
	summary_json   TEXT NOT NULL DEFAULT '',
	error_text     TEXT NOT NULL DEFAULT '',
	started_at     INTEGER NOT NULL,
	finished_at    INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS reflection_clusters (
	id               INTEGER PRIMARY KEY AUTOINCREMENT,
	run_id           INTEGER NOT NULL REFERENCES reflection_runs(id) ON DELETE CASCADE,
	title            TEXT NOT NULL,
	representative   TEXT NOT NULL DEFAULT '',
	keywords_json    TEXT NOT NULL DEFAULT '[]',
	quote_ids_json   TEXT NOT NULL DEFAULT '[]',
	is_cross_cutting INTEGER NOT NULL DEFAULT 0,
	low_data_notice  TEXT NOT NULL DEFAULT '',
	confidence_score REAL NOT NULL DEFAULT 0.0
);

CREATE INDEX IF NOT EXISTS idx_reflection_clusters_run ON reflection_clusters(run_id);

CREATE TABLE IF NOT EXISTS reflection_notes (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	uuid       TEXT NOT NULL UNIQUE,
	title      TEXT NOT NULL,
	body       TEXT NOT NULL DEFAULT '',
	status     TEXT NOT NULL DEFAULT 'repository',
	tags_json  TEXT NOT NULL DEFAULT '[]',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

PRAGMA user_version = 7;
`
	if _, err := tx.Exec(ddlV7); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateToV6(conn *sql.DB) error {
	cols, err := tableColumns(conn, "books")
	if err != nil {
		return fmt.Errorf("inspect books columns: %w", err)
	}

	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	addCols := []struct {
		name string
		def  string
	}{
		{"catalog_title", "TEXT NOT NULL DEFAULT ''"},
		{"catalog_genres_json", "TEXT NOT NULL DEFAULT '[]'"},
		{"sequence_name", "TEXT NOT NULL DEFAULT ''"},
		{"sequence_num", "TEXT NOT NULL DEFAULT ''"},
		{"catalog_sequence", "TEXT NOT NULL DEFAULT ''"},
		{"description_ru", "TEXT NOT NULL DEFAULT ''"},
		{"tags_ru_json", "TEXT NOT NULL DEFAULT '[]'"},
		{"setting_tone_ru_json", "TEXT NOT NULL DEFAULT '[]'"},
		{"code_check", "TEXT NOT NULL DEFAULT ''"},
		{"sverka", "TEXT NOT NULL DEFAULT ''"},
		{"is_meta_normalized", "INTEGER NOT NULL DEFAULT 0"},
		{"is_catalog_enriched", "INTEGER NOT NULL DEFAULT 0"},
	}

	for _, c := range addCols {
		if !cols[c.name] {
			if _, err := tx.Exec(fmt.Sprintf(`ALTER TABLE books ADD COLUMN %s %s;`, c.name, c.def)); err != nil {
				return fmt.Errorf("add %s column: %w", c.name, err)
			}
		}
	}

	if _, err := tx.Exec(`PRAGMA user_version = 6;`); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateToV1(conn *sql.DB) error {
	const schemaV1 = `
CREATE TABLE IF NOT EXISTS books (
	id                INTEGER PRIMARY KEY AUTOINCREMENT,
	title             TEXT NOT NULL,
	author            TEXT NOT NULL DEFAULT '',
	series            TEXT NOT NULL DEFAULT '',
	series_index      INTEGER NOT NULL DEFAULT 0,
	format            TEXT NOT NULL,
	file_path         TEXT NOT NULL,
	file_hash         TEXT NOT NULL DEFAULT '', -- ADR-006: SHA-256 deduplication key
	cover_url         TEXT NOT NULL DEFAULT '',
	drive_file_id     TEXT NOT NULL DEFAULT '', -- deprecated (migrated to remote_state on v9)
	filename          TEXT NOT NULL,
	sync_timestamp_ms INTEGER NOT NULL DEFAULT 0,
	chapter_idx       INTEGER NOT NULL DEFAULT 0,
	char_offset       INTEGER NOT NULL DEFAULT 0,
	progress_percent  REAL NOT NULL DEFAULT 0.0,
	added_at          INTEGER NOT NULL,
	last_opened_at    INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_books_filename ON books(filename);
CREATE INDEX IF NOT EXISTS idx_books_drive_file_id ON books(drive_file_id);
CREATE INDEX IF NOT EXISTS idx_books_file_hash ON books(file_hash);

CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

PRAGMA user_version = 1;
`
	_, err := conn.Exec(schemaV1)
	return err
}

func migrateToV2(conn *sql.DB) error {
	cols, err := tableColumns(conn, "books")
	if err != nil {
		return fmt.Errorf("inspect books columns: %w", err)
	}

	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if !cols["file_md5"] {
		// ADR-006: MD5 key matches Google Drive md5Checksum for download-free deduplication.
		if _, err := tx.Exec(`ALTER TABLE books ADD COLUMN file_md5 TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("add file_md5 column: %w", err)
		}
	}
	if !cols["text_anchor"] {
		if _, err := tx.Exec(`ALTER TABLE books ADD COLUMN text_anchor TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("add text_anchor column: %w", err)
		}
	}

	const ddlV2 = `
CREATE INDEX IF NOT EXISTS idx_books_file_md5 ON books(file_md5);

CREATE TABLE IF NOT EXISTS reading_history (
	id               INTEGER PRIMARY KEY AUTOINCREMENT,
	book_id          INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
	chapter_idx      INTEGER NOT NULL DEFAULT 0,
	char_offset      INTEGER NOT NULL DEFAULT 0,
	text_anchor      TEXT NOT NULL DEFAULT '',
	progress_percent REAL NOT NULL DEFAULT 0.0,
	source           TEXT NOT NULL DEFAULT 'local',
	recorded_at      INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_reading_history_book_time
	ON reading_history(book_id, recorded_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS presets (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	slot          INTEGER NOT NULL UNIQUE,
	name          TEXT NOT NULL,
	settings_json TEXT NOT NULL,
	updated_at    INTEGER NOT NULL
);

PRAGMA user_version = 2;
`
	if _, err := tx.Exec(ddlV2); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateToV3(conn *sql.DB) error {
	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	const ddlV3 = `
CREATE TABLE IF NOT EXISTS bookmarks (
	id               INTEGER PRIMARY KEY AUTOINCREMENT,
	book_id          INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
	chapter_idx      INTEGER NOT NULL DEFAULT 0,
	char_offset      INTEGER NOT NULL DEFAULT 0,
	text_anchor      TEXT NOT NULL DEFAULT '',
	excerpt          TEXT NOT NULL DEFAULT '',
	note             TEXT NOT NULL DEFAULT '',
	progress_percent REAL NOT NULL DEFAULT 0.0,
	created_at       INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_bookmarks_book_created
	ON bookmarks(book_id, created_at DESC, id DESC);

PRAGMA user_version = 3;
`
	if _, err := tx.Exec(ddlV3); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateToV4(conn *sql.DB) error {
	cols, err := tableColumns(conn, "books")
	if err != nil {
		return fmt.Errorf("inspect books columns: %w", err)
	}

	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if !cols["po_file_id"] {
		// deprecated (migrated to remote_state on v9)
		if _, err := tx.Exec(`ALTER TABLE books ADD COLUMN po_file_id TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("add po_file_id column: %w", err)
		}
	}
	if !cols["po_split_idx"] {
		if _, err := tx.Exec(`ALTER TABLE books ADD COLUMN po_split_idx INTEGER NOT NULL DEFAULT 0;`); err != nil {
			return fmt.Errorf("add po_split_idx column: %w", err)
		}
	}

	const ddlV4 = `
CREATE TABLE IF NOT EXISTS sync_queue (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	action       TEXT NOT NULL,
	book_id      INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
	payload_json TEXT NOT NULL DEFAULT '',
	attempts     INTEGER NOT NULL DEFAULT 0,
	last_error   TEXT NOT NULL DEFAULT '',
	created_at   INTEGER NOT NULL,
	updated_at   INTEGER NOT NULL,
	UNIQUE(action, book_id)
);

CREATE TABLE IF NOT EXISTS sync_events (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	level      TEXT NOT NULL DEFAULT 'info',
	kind       TEXT NOT NULL DEFAULT 'sync',
	book_title TEXT NOT NULL DEFAULT '',
	message    TEXT NOT NULL,
	created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_sync_events_time
	ON sync_events(created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS remote_books (
	drive_file_id   TEXT PRIMARY KEY, -- deprecated ID key; new remote cache uses transport path/ID
	name            TEXT NOT NULL,
	size            INTEGER NOT NULL DEFAULT 0,
	md5_checksum    TEXT NOT NULL DEFAULT '',
	modified_ms     INTEGER NOT NULL DEFAULT 0,
	po_file_id      TEXT NOT NULL DEFAULT '', -- deprecated (migrated to remote_state on v9)
	po_timestamp_ms INTEGER NOT NULL DEFAULT 0,
	po_percent      REAL NOT NULL DEFAULT 0.0,
	updated_at      INTEGER NOT NULL
);

PRAGMA user_version = 4;
`
	if _, err := tx.Exec(ddlV4); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateToV5(conn *sql.DB) error {
	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	const ddlV5 = `
CREATE TABLE IF NOT EXISTS opds_catalogs (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	name         TEXT NOT NULL,
	url          TEXT NOT NULL,
	username     TEXT NOT NULL DEFAULT '',
	password     TEXT NOT NULL DEFAULT '',
	is_builtin   INTEGER NOT NULL DEFAULT 0,
	builtin_key  TEXT NOT NULL DEFAULT '',
	sort_order   INTEGER NOT NULL DEFAULT 0,
	last_used_at INTEGER NOT NULL DEFAULT 0,
	created_at   INTEGER NOT NULL,
	updated_at   INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_opds_catalogs_order
	ON opds_catalogs(sort_order ASC, id ASC);
`
	if _, err := tx.Exec(ddlV5); err != nil {
		return err
	}

	var cnt int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM opds_catalogs`).Scan(&cnt); err != nil {
		return err
	}
	if cnt == 0 {
		now := time.Now().UnixMilli()
		for _, def := range models.DefaultOPDSCatalogs() {
			builtin := 0
			if def.IsBuiltin {
				builtin = 1
			}
			if _, err := tx.Exec(`
				INSERT INTO opds_catalogs (
					name, url, username, password, is_builtin, builtin_key, sort_order, last_used_at, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?)
			`, def.Name, def.URL, def.Username, def.Password, builtin, def.BuiltinKey, def.SortOrder, now, now); err != nil {
				return err
			}
		}
	}

	if _, err := tx.Exec(`PRAGMA user_version = 5;`); err != nil {
		return err
	}
	return tx.Commit()
}

func tableExists(conn *sql.DB, name string) (bool, error) {
	var cnt int
	err := conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name = ?`, name).Scan(&cnt)
	return cnt > 0, err
}

func tableColumns(conn *sql.DB, table string) (map[string]bool, error) {
	rows, err := conn.Query(fmt.Sprintf(`PRAGMA table_info(%s);`, table))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols[strings.ToLower(name)] = true
	}
	return cols, rows.Err()
}

func isFileBackedDB(dbPath string) bool {
	trimmed := strings.TrimSpace(dbPath)
	if trimmed == "" || trimmed == ":memory:" || strings.Contains(trimmed, "mode=memory") {
		return false
	}
	_, err := os.Stat(trimmed)
	return err == nil
}

func backupDatabase(conn *sql.DB, dbPath string, fromVersion int) error {
	_, _ = conn.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)

	dir := filepath.Dir(dbPath)
	base := filepath.Base(dbPath)
	backupPath := filepath.Join(dir, fmt.Sprintf("%s.bak-v%d-%d", base, fromVersion, time.Now().UnixMilli()))
	tmpPath := backupPath + ".tmp"
	_ = os.Remove(tmpPath)

	escaped := strings.ReplaceAll(tmpPath, "'", "''")
	if _, err := conn.Exec(fmt.Sprintf(`VACUUM INTO '%s';`, escaped)); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, backupPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
