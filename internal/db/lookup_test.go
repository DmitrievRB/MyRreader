package db

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"MyRreader/internal/models"
)

func TestMigrateV9ToV10WordLookupCache(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "v9.db")

	connV9, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open v9 db: %v", err)
	}
	if _, err := connV9.Exec(`PRAGMA journal_mode=WAL;`); err != nil {
		_ = connV9.Close()
		t.Fatalf("set WAL: %v", err)
	}
	if err := migrateToV1(connV9); err != nil {
		_ = connV9.Close()
		t.Fatalf("migrate v1: %v", err)
	}
	if err := migrateToV2(connV9); err != nil {
		_ = connV9.Close()
		t.Fatalf("migrate v2: %v", err)
	}
	if err := migrateToV3(connV9); err != nil {
		_ = connV9.Close()
		t.Fatalf("migrate v3: %v", err)
	}
	if err := migrateToV4(connV9); err != nil {
		_ = connV9.Close()
		t.Fatalf("migrate v4: %v", err)
	}
	if err := migrateToV5(connV9); err != nil {
		_ = connV9.Close()
		t.Fatalf("migrate v5: %v", err)
	}
	if err := migrateToV6(connV9); err != nil {
		_ = connV9.Close()
		t.Fatalf("migrate v6: %v", err)
	}
	if err := migrateToV7(connV9); err != nil {
		_ = connV9.Close()
		t.Fatalf("migrate v7: %v", err)
	}
	if err := migrateToV8(connV9); err != nil {
		_ = connV9.Close()
		t.Fatalf("migrate v8: %v", err)
	}
	if err := migrateToV9(connV9); err != nil {
		_ = connV9.Close()
		t.Fatalf("migrate v9: %v", err)
	}
	if ver, err := SchemaVersion(connV9); err != nil || ver != 9 {
		_ = connV9.Close()
		t.Fatalf("seeded schema version = %d (err=%v), want 9", ver, err)
	}
	_ = connV9.Close()

	connV10, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(v9 db): %v", err)
	}
	defer connV10.Close()

	ver, err := SchemaVersion(connV10)
	if err != nil || ver != CurrentSchemaVersion {
		t.Fatalf("schema version = %d (err=%v), want %d", ver, err, CurrentSchemaVersion)
	}
	if CurrentSchemaVersion != 10 {
		t.Fatalf("CurrentSchemaVersion = %d, want 10", CurrentSchemaVersion)
	}
	ok, err := tableExists(connV10, "word_lookup_cache")
	if err != nil || !ok {
		t.Fatalf("word_lookup_cache exists = %v (err=%v), want true", ok, err)
	}
}

func TestWordLookupCacheRepoCRUD(t *testing.T) {
	conn, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()

	repo := NewRepository(conn)

	// Miss returns (nil, nil).
	got, err := repo.GetWordLookupCache("детерминизм")
	if err != nil || got != nil {
		t.Fatalf("miss: got=%+v err=%v, want nil, nil", got, err)
	}

	first := &models.WordLookupResult{
		Query:       "Детерминизм",
		Title:       "Детерминизм",
		Description: "философская концепция",
		Extract:     "Детерминизм — учение о всеобщей причинности.",
		Type:        "standard",
		URL:         "https://ru.wikipedia.org/wiki/Детерминизм",
		Source:      "ru.wikipedia.org",
		CachedAt:    "2026-12-31T10:00:00Z",
	}
	if err := repo.SaveWordLookupCache("детерминизм", first); err != nil {
		t.Fatalf("SaveWordLookupCache: %v", err)
	}

	got, err = repo.GetWordLookupCache("детерминизм")
	if err != nil || got == nil {
		t.Fatalf("hit: got=%+v err=%v", got, err)
	}
	if !got.FromCache || got.Query != "детерминизм" || got.Title != "Детерминизм" ||
		got.Description != first.Description || got.Extract != first.Extract ||
		got.Type != "standard" || got.URL != first.URL ||
		got.Source != "ru.wikipedia.org" || got.CachedAt != first.CachedAt {
		t.Fatalf("unexpected cached row: %+v", got)
	}

	// Overwrite via INSERT OR REPLACE.
	updated := &models.WordLookupResult{
		Title:       "Детерминизм (значения)",
		Description: "многозначный термин",
		Extract:     "Детерминизм — список значений.",
		Type:        "disambiguation",
		URL:         "https://ru.wikipedia.org/wiki/Детерминизм_(значения)",
		Source:      "ru.wikipedia.org",
		CachedAt:    "2026-12-31T11:00:00Z",
	}
	if err := repo.SaveWordLookupCache("детерминизм", updated); err != nil {
		t.Fatalf("SaveWordLookupCache overwrite: %v", err)
	}

	got, err = repo.GetWordLookupCache("детерминизм")
	if err != nil || got == nil {
		t.Fatalf("hit after overwrite: got=%+v err=%v", got, err)
	}
	if got.Title != updated.Title || got.Type != "disambiguation" || got.CachedAt != updated.CachedAt {
		t.Fatalf("unexpected overwritten row: %+v", got)
	}
}
