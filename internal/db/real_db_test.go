package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRealLibraryDBIfPresent(t *testing.T) {
	dataDir := filepath.Join("..", "..", "build", "bin", "data")
	dbPath := filepath.Join(dataDir, "library.db")
	if _, err := os.Stat(dbPath); err != nil {
		t.Skipf("real library.db not found (%s): %v", dbPath, err)
	}

	conn, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(%s) failed: %v", dbPath, err)
	}
	defer conn.Close()

	ver, err := SchemaVersion(conn)
	if err != nil || ver != CurrentSchemaVersion {
		t.Fatalf("got schema version %d (err=%v), want %d", ver, err, CurrentSchemaVersion)
	}

	for _, tbl := range []string{"books", "settings", "reading_history", "presets", "bookmarks", "sync_queue", "sync_events", "remote_books"} {
		ok, err := tableExists(conn, tbl)
		if err != nil || !ok {
			t.Errorf("expected table %q to exist (ok=%v, err=%v)", tbl, ok, err)
		}
	}

	repo := NewRepository(conn)
	books, err := repo.ListBooks()
	if err != nil {
		t.Fatalf("ListBooks failed: %v", err)
	}
	t.Logf("Total books in library.db: %d (schema v%d)", len(books), ver)

	for _, b := range books {
		t.Logf("Book[%d]: Title=%q Author=%q Series=%q Format=%s Filename=%q CoverURL=%q ChapterIdx=%d CharOffset=%d Progress=%.2f%% MD5=%q SyncTs=%d",
			b.ID, b.Title, b.Author, b.Series, b.Format, b.Filename, b.CoverURL, b.ChapterIdx, b.CharOffset, b.ProgressPercent, b.FileMD5, b.SyncTimestampMs)

		if _, err := os.Stat(b.FilePath); err != nil {
			t.Errorf("Book[%d] FilePath missing (%s): %v", b.ID, b.FilePath, err)
		}
		if strings.HasPrefix(b.CoverURL, "/covers/") {
			coverFile := filepath.Join(dataDir, "covers", filepath.Base(strings.TrimPrefix(b.CoverURL, "/covers/")))
			if _, err := os.Stat(coverFile); err != nil {
				t.Errorf("Book[%d] cover file missing (%s): %v", b.ID, coverFile, err)
			}
		}
	}

	settings, err := repo.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings failed: %v", err)
	}
	t.Logf("Settings: %+v", settings)
}
