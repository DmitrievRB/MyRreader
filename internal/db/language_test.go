package db

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"MyRreader/internal/models"
)

func TestMigrateFromV7ToV8WithAutoBackup(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")

	rawConn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range []func(*sql.DB) error{
		migrateToV1, migrateToV2, migrateToV3, migrateToV4, migrateToV5, migrateToV6, migrateToV7,
	} {
		if err := fn(rawConn); err != nil {
			rawConn.Close()
			t.Fatal(err)
		}
	}

	if _, err := rawConn.Exec(`
		INSERT INTO books (title, author, format, file_path, file_hash, file_md5, filename, added_at)
		VALUES ('Преступление и наказание', 'Фёдор Достоевский', 'fb2', 'data/books/crime.fb2', 'sha-crime', 'md5-crime', 'crime.fb2', 1700000000000);
		INSERT INTO quotes (uuid, book_id, kind, role, text, created_at, updated_at)
		VALUES ('q-v7-1', 1, 'quote', 'yellow', 'Тварь ли я дрожащая', 1700000001000, 1700000001000);
	`); err != nil {
		rawConn.Close()
		t.Fatal(err)
	}
	_ = rawConn.Close()

	conn, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open v7->v8 failed: %v", err)
	}
	defer conn.Close()

	ver, err := SchemaVersion(conn)
	if err != nil || ver != CurrentSchemaVersion {
		t.Fatalf("got schema version %d (err=%v), want %d", ver, err, CurrentSchemaVersion)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	foundBackup := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "library.db.bak-v7-") {
			foundBackup = true
			break
		}
	}
	if !foundBackup {
		t.Fatalf("expected .bak-v7-* auto-backup file in %s", dir)
	}

	var bookCount, quoteCount int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM books`).Scan(&bookCount); err != nil || bookCount != 1 {
		t.Fatalf("expected 1 preserved book, got %d (err=%v)", bookCount, err)
	}
	if err := conn.QueryRow(`SELECT COUNT(*) FROM quotes`).Scan(&quoteCount); err != nil || quoteCount != 1 {
		t.Fatalf("expected 1 preserved quote, got %d (err=%v)", quoteCount, err)
	}

	for _, tbl := range []string{"book_layers", "vocab_words", "vocab_events", "vocab_sync_queue"} {
		ok, err := tableExists(conn, tbl)
		if err != nil || !ok {
			t.Fatalf("expected table %q after v8 migration (ok=%v, err=%v)", tbl, ok, err)
		}
	}

	var idxName string
	if err := conn.QueryRow(`SELECT name FROM sqlite_master WHERE type='index' AND name='idx_vocab_events_book_entry_ts'`).Scan(&idxName); err != nil {
		t.Fatalf("expected index idx_vocab_events_book_entry_ts: %v", err)
	}
}

func TestProjectVocabWordParityVectors(t *testing.T) {
	const baseTs = int64(1_766_000_000_000)
	const dayMs = models.VocabExposureCooldownMs

	makeExp := func(uuid string, entry string, book string, ts int64) models.VocabEvent {
		return models.VocabEvent{
			EventUUID:    uuid,
			EntityUUID:   "word-window",
			Lemma:        "Window",
			BookFileHash: book,
			EntryID:      entry,
			Type:         models.VocabEventExposure,
			TimestampMs:  ts,
		}
	}

	cases := []struct {
		name              string
		events            []models.VocabEvent
		wantStatus        string
		wantQuiet         bool
		wantExposure      int
		wantCycle         int
		wantStreak        int
		wantHint          int
		wantPass          int
		wantFail          int
		wantSkip          int
		wantCycleComplete bool
		wantEntityUUID    string
	}{
		{
			name:           "empty",
			events:         nil,
			wantStatus:     models.VocabStatusUntested,
			wantEntityUUID: "fallback-uuid",
		},
		{
			name: "silent_1_to_3",
			events: []models.VocabEvent{
				makeExp("e1", "c0_1", "b1", baseTs+1),
				makeExp("e2", "c0_2", "b1", baseTs+2),
				makeExp("e3", "c0_3", "b1", baseTs+3),
			},
			wantStatus:     models.VocabStatusSilent,
			wantQuiet:      false,
			wantExposure:   3,
			wantCycle:      3,
			wantStreak:     3,
			wantEntityUUID: "word-window",
		},
		{
			name: "quiet_at_4",
			events: []models.VocabEvent{
				makeExp("e1", "c0_1", "b1", baseTs+1),
				makeExp("e2", "c0_2", "b1", baseTs+2),
				makeExp("e3", "c0_3", "b1", baseTs+3),
				makeExp("e4", "c0_4", "b1", baseTs+4),
			},
			wantStatus:     models.VocabStatusSilent,
			wantQuiet:      true,
			wantExposure:   4,
			wantCycle:      4,
			wantStreak:     4,
			wantEntityUUID: "word-window",
		},
		{
			name: "cycle_complete_at_8",
			events: []models.VocabEvent{
				makeExp("e1", "c1", "b1", baseTs+1),
				makeExp("e2", "c2", "b1", baseTs+2),
				makeExp("e3", "c3", "b1", baseTs+3),
				makeExp("e4", "c4", "b1", baseTs+4),
				makeExp("e5", "c5", "b1", baseTs+5),
				makeExp("e6", "c6", "b1", baseTs+6),
				makeExp("e7", "c7", "b1", baseTs+7),
				makeExp("e8", "c8", "b1", baseTs+8),
			},
			wantStatus:        models.VocabStatusSilent,
			wantQuiet:         true,
			wantExposure:      8,
			wantCycle:         8,
			wantStreak:        8,
			wantCycleComplete: true,
			wantEntityUUID:    "word-window",
		},
		{
			name: "hint_rollback_and_recover",
			events: []models.VocabEvent{
				makeExp("e1", "c1", "b1", baseTs+1),
				makeExp("e2", "c2", "b1", baseTs+2),
				makeExp("e3", "c3", "b1", baseTs+3),
				makeExp("e4", "c4", "b1", baseTs+4),
				makeExp("e5", "c5", "b1", baseTs+5),
				{EventUUID: "h1", EntityUUID: "word-window", Lemma: "window", Type: models.VocabEventHintUsed, TimestampMs: baseTs + 6},
				makeExp("e6", "c6", "b1", baseTs+7),
				makeExp("e7", "c7", "b1", baseTs+8),
				makeExp("e8", "c8", "b1", baseTs+9),
				makeExp("e9", "c9", "b1", baseTs+10),
			},
			wantStatus:     models.VocabStatusSilent,
			wantQuiet:      true,
			wantExposure:   9,
			wantCycle:      4,
			wantStreak:     4,
			wantHint:       1,
			wantEntityUUID: "word-window",
		},
		{
			name: "hint_rollback_not_yet_recovered",
			events: []models.VocabEvent{
				makeExp("e1", "c1", "b1", baseTs+1),
				makeExp("e2", "c2", "b1", baseTs+2),
				makeExp("e3", "c3", "b1", baseTs+3),
				makeExp("e4", "c4", "b1", baseTs+4),
				{EventUUID: "h1", EntityUUID: "word-window", Lemma: "window", Type: models.VocabEventHintUsed, TimestampMs: baseTs + 5},
				makeExp("e5", "c5", "b1", baseTs+6),
				makeExp("e6", "c6", "b1", baseTs+7),
				makeExp("e7", "c7", "b1", baseTs+8),
			},
			wantStatus:     models.VocabStatusHintUsed,
			wantQuiet:      false,
			wantExposure:   7,
			wantCycle:      3,
			wantStreak:     3,
			wantHint:       1,
			wantEntityUUID: "word-window",
		},
		{
			name: "check_skip_fail_pass",
			events: []models.VocabEvent{
				makeExp("e1", "c1", "b1", baseTs+1),
				makeExp("e2", "c2", "b1", baseTs+2),
				makeExp("e3", "c3", "b1", baseTs+3),
				makeExp("e4", "c4", "b1", baseTs+4),
				{EventUUID: "s1", EntityUUID: "word-window", Lemma: "window", Type: models.VocabEventCheckSkip, TimestampMs: baseTs + 5},
				{EventUUID: "f1", EntityUUID: "word-window", Lemma: "window", Type: models.VocabEventCheckFail, TimestampMs: baseTs + 6},
				{EventUUID: "p1", EntityUUID: "word-window", Lemma: "window", Type: models.VocabEventCheckPass, TimestampMs: baseTs + 7},
			},
			wantStatus:     models.VocabStatusSilent,
			wantQuiet:      true,
			wantExposure:   4,
			wantCycle:      0,
			wantStreak:     0,
			wantPass:       1,
			wantFail:       1,
			wantSkip:       1,
			wantEntityUUID: "word-window",
		},
		{
			name: "out_of_order_tiebreak_duplicate_uuid",
			events: []models.VocabEvent{
				// Same timestamp tie-break: "a-exp" runs before "b-hint" -> final hint_used
				{EventUUID: "b-hint", EntityUUID: "word-window", Lemma: "window", Type: models.VocabEventHintUsed, TimestampMs: baseTs + 100},
				makeExp("a-exp", "c1", "b1", baseTs+100),
				makeExp("a-exp", "c1", "b1", baseTs+100), // duplicate UUID ignored
			},
			wantStatus:     models.VocabStatusHintUsed,
			wantQuiet:      false,
			wantExposure:   1,
			wantCycle:      0,
			wantStreak:     0,
			wantHint:       1,
			wantEntityUUID: "word-window",
		},
		{
			name: "exposure_24h_dedup_in_projection",
			events: []models.VocabEvent{
				makeExp("d1", "ch0_10", "BOOK1", baseTs),
				makeExp("d2", "ch0_10", "book1", baseTs+dayMs-1), // deduped (<24h)
				makeExp("d3", "ch0_10", "book1", baseTs+dayMs),   // allowed (==24h)
				makeExp("d4", "ch0_11", "book1", baseTs+1000),    // different entryId
				makeExp("d5", "ch0_10", "book2", baseTs+1000),    // different bookFileHash
			},
			wantStatus:     models.VocabStatusSilent,
			wantQuiet:      true,
			wantExposure:   4,
			wantCycle:      4,
			wantStreak:     4,
			wantEntityUUID: "word-window",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := models.ProjectVocabWord("  Window ", "fallback-uuid", tc.events)
			if got.Lemma != "window" {
				t.Errorf("lemma = %q, want window", got.Lemma)
			}
			if got.EntityUUID != tc.wantEntityUUID {
				t.Errorf("entityUuid = %q, want %q", got.EntityUUID, tc.wantEntityUUID)
			}
			if got.Status != tc.wantStatus {
				t.Errorf("status = %q, want %q", got.Status, tc.wantStatus)
			}
			if got.QuietMode != tc.wantQuiet {
				t.Errorf("quietMode = %v, want %v", got.QuietMode, tc.wantQuiet)
			}
			if got.ExposureCount != tc.wantExposure {
				t.Errorf("exposureCount = %d, want %d", got.ExposureCount, tc.wantExposure)
			}
			if got.CycleExposures != tc.wantCycle {
				t.Errorf("cycleExposures = %d, want %d", got.CycleExposures, tc.wantCycle)
			}
			if got.StreakWithoutHint != tc.wantStreak {
				t.Errorf("streakWithoutHint = %d, want %d", got.StreakWithoutHint, tc.wantStreak)
			}
			if got.HintCount != tc.wantHint {
				t.Errorf("hintCount = %d, want %d", got.HintCount, tc.wantHint)
			}
			if got.CheckPassCount != tc.wantPass {
				t.Errorf("checkPassCount = %d, want %d", got.CheckPassCount, tc.wantPass)
			}
			if got.CheckFailCount != tc.wantFail {
				t.Errorf("checkFailCount = %d, want %d", got.CheckFailCount, tc.wantFail)
			}
			if got.CheckSkipCount != tc.wantSkip {
				t.Errorf("checkSkipCount = %d, want %d", got.CheckSkipCount, tc.wantSkip)
			}
			if got.IsCycleComplete() != tc.wantCycleComplete {
				t.Errorf("isCycleComplete = %v, want %v", got.IsCycleComplete(), tc.wantCycleComplete)
			}
		})
	}
}

func TestLanguageRepo_Exposure24hDedupAndSyncQueue(t *testing.T) {
	conn, err := Open(filepath.Join(t.TempDir(), "lang.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := NewRepository(conn)

	const t0 = int64(1_766_100_000_000)
	const dayMs = models.VocabExposureCooldownMs

	// First exposure inserted + queued.
	_, w, inserted, err := repo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID:    "ev-1",
		Lemma:        " Window ",
		DisplayText:  "window",
		BookFileHash: "HASH_A",
		EntryID:      "ch0_10_window",
		Type:         models.VocabEventExposure,
		TimestampMs:  t0,
		DeviceID:     "pc-1",
	}, true)
	if err != nil || !inserted || w == nil || w.ExposureCount != 1 || w.Status != models.VocabStatusSilent {
		t.Fatalf("unexpected first insert: inserted=%v word=%+v err=%v", inserted, w, err)
	}

	// Duplicate event_uuid ignored.
	_, w, inserted, err = repo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID:    "ev-1",
		Lemma:        "window",
		BookFileHash: "hash_a",
		EntryID:      "ch0_10_window",
		Type:         models.VocabEventExposure,
		TimestampMs:  t0 + dayMs*2,
	}, true)
	if err != nil || inserted || w.ExposureCount != 1 {
		t.Fatalf("expected duplicate UUID skip: inserted=%v word=%+v err=%v", inserted, w, err)
	}

	// Same (bookFileHash, entryId) within 24h (both +23h59m59.999s and -1s) deduped.
	_, w, inserted, err = repo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID:    "ev-2",
		Lemma:        "window",
		BookFileHash: "hash_a",
		EntryID:      "ch0_10_window",
		Type:         models.VocabEventExposure,
		TimestampMs:  t0 + dayMs - 1,
	}, true)
	if err != nil || inserted || w.ExposureCount != 1 {
		t.Fatalf("expected <24h exposure dedup (+): inserted=%v word=%+v err=%v", inserted, w, err)
	}

	_, w, inserted, err = repo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID:    "ev-2b",
		Lemma:        "window",
		BookFileHash: "hash_a",
		EntryID:      "ch0_10_window",
		Type:         models.VocabEventExposure,
		TimestampMs:  t0 - 1000,
	}, true)
	if err != nil || inserted || w.ExposureCount != 1 {
		t.Fatalf("expected <24h exposure dedup (-): inserted=%v word=%+v err=%v", inserted, w, err)
	}

	// Exactly 24h later -> allowed.
	_, w, inserted, err = repo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID:    "ev-3",
		Lemma:        "window",
		BookFileHash: "hash_a",
		EntryID:      "ch0_10_window",
		Type:         models.VocabEventExposure,
		TimestampMs:  t0 + dayMs,
	}, true)
	if err != nil || !inserted || w.ExposureCount != 2 {
		t.Fatalf("expected ==24h exposure allowed: inserted=%v word=%+v err=%v", inserted, w, err)
	}

	// Different entryId within 24h -> allowed.
	_, w, inserted, err = repo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID:    "ev-4",
		Lemma:        "window",
		BookFileHash: "hash_a",
		EntryID:      "ch0_99_window",
		Type:         models.VocabEventExposure,
		TimestampMs:  t0 + 1000,
	}, true)
	if err != nil || !inserted || w.ExposureCount != 3 {
		t.Fatalf("expected different entryId allowed: inserted=%v word=%+v err=%v", inserted, w, err)
	}

	// Different book within 24h -> allowed -> hits quietMode at 4!
	_, w, inserted, err = repo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID:    "ev-5",
		Lemma:        "window",
		BookFileHash: "hash_b",
		EntryID:      "ch0_10_window",
		Type:         models.VocabEventExposure,
		TimestampMs:  t0 + 1000,
	}, true)
	if err != nil || !inserted || w.ExposureCount != 4 || !w.QuietMode {
		t.Fatalf("expected quietMode=true at 4th exposure: inserted=%v word=%+v err=%v", inserted, w, err)
	}

	// Check sync queue has exactly the 4 inserted events.
	queue, err := repo.ListPendingVocabSyncQueue()
	if err != nil || len(queue) != 4 {
		t.Fatalf("expected 4 queued sync events, got %d (err=%v)", len(queue), err)
	}

	// Remote hint_used (not enqueued) triggers rollback.
	_, w, inserted, err = repo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID:   "ev-6",
		Lemma:       "window",
		Type:        models.VocabEventHintUsed,
		TimestampMs: t0 + dayMs + 5000,
	}, false)
	if err != nil || !inserted || w.Status != models.VocabStatusHintUsed || w.QuietMode || w.CycleExposures != 0 {
		t.Fatalf("expected hint rollback: inserted=%v word=%+v err=%v", inserted, w, err)
	}
	queue, err = repo.ListPendingVocabSyncQueue()
	if err != nil || len(queue) != 4 {
		t.Fatalf("expected enqueueSync=false to keep queue at 4, got %d (err=%v)", len(queue), err)
	}

	// RebuildAllVocabProjections reproduces identical state.
	count, err := repo.RebuildAllVocabProjections()
	if err != nil || count != 1 {
		t.Fatalf("RebuildAllVocabProjections: count=%d err=%v", count, err)
	}
	rebuilt, err := repo.GetVocabWord("window")
	if err != nil || rebuilt.Status != w.Status || rebuilt.ExposureCount != w.ExposureCount || rebuilt.HintCount != w.HintCount {
		t.Fatalf("rebuilt mismatch: %+v vs %+v (err=%v)", rebuilt, w, err)
	}
}

func TestLanguageRepo_RelinkOrphanBookLayersChain(t *testing.T) {
	conn, err := Open(filepath.Join(t.TempDir(), "relink.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := NewRepository(conn)

	b1 := &models.Book{Title: "B1", Format: "fb2", FilePath: "b1.fb2", FileHash: "sha-1", FileMD5: "md5-1", Filename: "same.fb2"}
	b2 := &models.Book{Title: "B2", Format: "fb2", FilePath: "b2.fb2", FileHash: "sha-2", FileMD5: "md5-2", Filename: "same.fb2"}
	b3 := &models.Book{Title: "B3", Format: "fb2", FilePath: "b3.fb2", FileHash: "sha-3", FileMD5: "md5-3", Filename: "only-name.fb2"}
	for _, b := range []*models.Book{b1, b2, b3} {
		if err := repo.InsertBook(b); err != nil {
			t.Fatal(err)
		}
	}

	// Precedence: file_hash beats file_md5 and filename.
	l1, err := repo.UpsertBookLayer(models.BookLayer{
		LayerID: "l-1", Status: models.BookLayerStatusReady,
		FileHash: "SHA-1", FileMD5: "md5-2", Filename: "only-name.fb2", Format: "fb2",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Fallback 2: file_md5 beats filename.
	l2, err := repo.UpsertBookLayer(models.BookLayer{
		LayerID: "l-2", Status: models.BookLayerStatusReady,
		FileHash: "missing-sha", FileMD5: "MD5-2", Filename: "only-name.fb2", Format: "fb2",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Fallback 3: filename match (case-insensitive).
	l3, err := repo.UpsertBookLayer(models.BookLayer{
		LayerID: "l-3", Status: models.BookLayerStatusReady,
		FileHash: "missing-sha-2", FileMD5: "missing-md5", Filename: "ONLY-NAME.FB2", Format: "fb2",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Unmatched remains orphan.
	l4, err := repo.UpsertBookLayer(models.BookLayer{
		LayerID: "l-4", Status: models.BookLayerStatusQueued,
		FileHash: "ghost-sha", FileMD5: "ghost-md5", Filename: "ghost.fb2", Format: "fb2",
	})
	if err != nil {
		t.Fatal(err)
	}

	linked, err := repo.RelinkOrphanBookLayers()
	if err != nil || linked != 3 {
		t.Fatalf("expected 3 linked orphan layers, got %d (err=%v)", linked, err)
	}

	got1, _ := repo.GetBookLayerByID(l1.ID)
	got2, _ := repo.GetBookLayerByID(l2.ID)
	got3, _ := repo.GetBookLayerByID(l3.ID)
	got4, _ := repo.GetBookLayerByID(l4.ID)

	if got1.BookID != b1.ID {
		t.Errorf("l1 bookId = %d, want %d (file_hash priority)", got1.BookID, b1.ID)
	}
	if got2.BookID != b2.ID {
		t.Errorf("l2 bookId = %d, want %d (file_md5 priority)", got2.BookID, b2.ID)
	}
	if got3.BookID != b3.ID {
		t.Errorf("l3 bookId = %d, want %d (filename priority)", got3.BookID, b3.ID)
	}
	if got4.BookID != 0 {
		t.Errorf("l4 bookId = %d, want 0 (unmatched orphan)", got4.BookID)
	}
}

func TestLanguageRepo_SettingsRoundTripAndNormalize(t *testing.T) {
	conn, err := Open(filepath.Join(t.TempDir(), "lang_settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := NewRepository(conn)

	def, err := repo.GetLanguageSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !def.Enabled || def.DensityPreset != models.LangDensityBase || def.Profile != models.LangProfileHearing || def.CheckWindowChapters != 2 {
		t.Fatalf("unexpected defaults: %+v", def)
	}

	if err := repo.SaveLanguageSettings(models.LanguageSettings{
		Enabled:             false,
		DensityPreset:       "DENSE",
		Profile:             "deaf",
		CheckWindowChapters: 9,
		TtsVoiceURI:         "  Microsoft Zira - English (United States)  ",
	}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetLanguageSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.Enabled || got.DensityPreset != models.LangDensityDense || got.Profile != models.LangProfileDeaf || got.CheckWindowChapters != 3 {
		t.Fatalf("unexpected normalized settings: %+v", got)
	}
	if got.TtsVoiceURI != "Microsoft Zira - English (United States)" {
		t.Fatalf("expected trimmed ttsVoiceUri, got %q", got.TtsVoiceURI)
	}
}

func TestLanguageRepo_SelectSilentWordsForCheckAndTransitions(t *testing.T) {
	conn, err := Open(filepath.Join(t.TempDir(), "lang_check.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := NewRepository(conn)

	const (
		bookHash  = "sha-book-main"
		otherHash = "sha-book-other"
		baseTs    = int64(1_766_000_000_000)
		dayMs     = models.VocabExposureCooldownMs
	)

	record := func(lemma, hash, entryID, evType string, ts int64) *models.VocabWord {
		t.Helper()
		_, w, inserted, err := repo.RecordVocabEvent(models.RecordVocabEventInput{
			Lemma:        lemma,
			DisplayText:  lemma,
			BookFileHash: hash,
			EntryID:      entryID,
			Type:         evType,
			TimestampMs:  ts,
		}, true)
		if err != nil {
			t.Fatalf("RecordVocabEvent(%s, %s) failed: %v", lemma, evType, err)
		}
		if !inserted {
			t.Fatalf("expected event (%s, %s) to be inserted", lemma, evType)
		}
		return w
	}

	// Eligible silent words in window (6 words -> capped at 5)
	for i := 0; i < 6; i++ {
		lemma := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot"}[i]
		entry := "ch0_" + lemma
		record(lemma, bookHash, entry, models.VocabEventExposure, baseTs+int64(i)*1000)
	}
	// Give "bravo" 2 more exposures so it ranks ahead on cycle_exposures DESC
	record("bravo", bookHash, "ch0_bravo_2", models.VocabEventExposure, baseTs+10_000)
	record("bravo", bookHash, "ch0_bravo_3", models.VocabEventExposure, baseTs+20_000)
	// Give "alpha" a check_pass -> quiet_mode=true, check_pass_count=1 (ranks after unconfirmed words)
	wAlpha := record("alpha", bookHash, "ch0_alpha", models.VocabEventCheckPass, baseTs+30_000)
	if !wAlpha.QuietMode || wAlpha.CheckPassCount != 1 || wAlpha.Status != models.VocabStatusSilent {
		t.Fatalf("unexpected check_pass state: %+v", wAlpha)
	}
	// Closed cycle (8 exposures) -> excluded
	for i := 0; i < models.VocabExposureCycleTarget; i++ {
		record("closed", bookHash, "ch0_closed", models.VocabEventExposure, baseTs+int64(i)*dayMs)
	}
	// hint_used -> excluded
	record("hinted", bookHash, "ch0_hinted", models.VocabEventExposure, baseTs+1000)
	record("hinted", bookHash, "ch0_hinted", models.VocabEventHintUsed, baseTs+2000)
	// Different book -> excluded
	record("foreign", otherHash, "ch0_foreign", models.VocabEventExposure, baseTs+1000)
	// Same book but outside window entry IDs -> excluded
	record("outside", bookHash, "ch9_outside", models.VocabEventExposure, baseTs+1000)

	windowEntries := []string{"ch0_alpha", "ch0_bravo", "ch0_charlie", "ch0_delta", "ch0_echo", "ch0_foxtrot", "ch0_closed", "ch0_hinted", "ch0_foreign"}
	windowLemmas := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "closed", "hinted", "foreign", "outside"}

	got, err := repo.SelectSilentWordsForCheck(bookHash, windowEntries, windowLemmas, 3, 5)
	if err != nil {
		t.Fatalf("SelectSilentWordsForCheck failed: %v", err)
	}
	if len(got) != 5 {
		t.Fatalf("expected 5 words, got %d: %+v", len(got), got)
	}
	if got[0].Lemma != "bravo" {
		t.Errorf("expected highest cycle_exposures unconfirmed word 'bravo' first, got %q", got[0].Lemma)
	}
	for _, w := range got {
		if w.Lemma == "closed" || w.Lemma == "hinted" || w.Lemma == "foreign" || w.Lemma == "outside" || w.Lemma == "alpha" {
			t.Errorf("did not expect %q in top-5 unconfirmed selection", w.Lemma)
		}
	}

	// Fewer than minCount (3) -> returns empty slice
	tooFew, err := repo.SelectSilentWordsForCheck(bookHash, []string{"ch0_bravo", "ch0_charlie"}, []string{"bravo", "charlie"}, 3, 5)
	if err != nil {
		t.Fatalf("SelectSilentWordsForCheck (tooFew) failed: %v", err)
	}
	if len(tooFew) != 0 {
		t.Fatalf("expected empty batch when < minCount eligible words, got %d", len(tooFew))
	}

	// check_skip keeps status, quiet_mode, streak, and cycle intact
	beforeSkip := got[1]
	afterSkip := record(beforeSkip.Lemma, bookHash, "ch0_"+beforeSkip.Lemma, models.VocabEventCheckSkip, baseTs+50_000)
	if afterSkip.CheckSkipCount != 1 || afterSkip.Status != beforeSkip.Status ||
		afterSkip.QuietMode != beforeSkip.QuietMode || afterSkip.CycleExposures != beforeSkip.CycleExposures ||
		afterSkip.StreakWithoutHint != beforeSkip.StreakWithoutHint {
		t.Fatalf("check_skip mutated word state unexpectedly: before=%+v after=%+v", beforeSkip, afterSkip)
	}

	// check_fail performs local rollback -> status=hint_used, quiet_mode=false, cycle=0, excluded from silent checks
	afterFail := record("bravo", bookHash, "ch0_bravo", models.VocabEventCheckFail, baseTs+60_000)
	if afterFail.Status != models.VocabStatusHintUsed || afterFail.QuietMode ||
		afterFail.CycleExposures != 0 || afterFail.StreakWithoutHint != 0 || afterFail.CheckFailCount != 1 {
		t.Fatalf("check_fail did not roll back word state: %+v", afterFail)
	}

	// Confirm sync queue received the check events
	queued, err := repo.ListPendingVocabSyncQueue()
	if err != nil {
		t.Fatal(err)
	}
	hasPass, hasFail, hasSkip := false, false, false
	for _, q := range queued {
		if strings.Contains(q.PayloadJSON, `"type":"check_pass"`) {
			hasPass = true
		}
		if strings.Contains(q.PayloadJSON, `"type":"check_fail"`) {
			hasFail = true
		}
		if strings.Contains(q.PayloadJSON, `"type":"check_skip"`) {
			hasSkip = true
		}
	}
	if !hasPass || !hasFail || !hasSkip {
		t.Fatalf("expected check_pass/check_fail/check_skip in vocab_sync_queue (pass=%v fail=%v skip=%v)", hasPass, hasFail, hasSkip)
	}

	// After bravo failed, selecting with alpha included should now return alpha instead of bravo
	afterBatch, err := repo.SelectSilentWordsForCheck(bookHash, windowEntries, windowLemmas, 3, 5)
	if err != nil {
		t.Fatal(err)
	}
	foundAlpha := false
	for _, w := range afterBatch {
		if w.Lemma == "bravo" {
			t.Fatalf("rolled-back word 'bravo' must not be selected as silent")
		}
		if w.Lemma == "alpha" {
			foundAlpha = true
		}
	}
	if !foundAlpha {
		t.Fatalf("expected 'alpha' to fill slot after 'bravo' rolled back")
	}
}
