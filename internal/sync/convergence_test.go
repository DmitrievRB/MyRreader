package sync

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"MyRreader/internal/db"
	"MyRreader/internal/langlayer"
	"MyRreader/internal/models"
	"MyRreader/internal/sync/transport"
)

type convergenceEventsFixture struct {
	QuoteCreate    models.QuoteSyncPacket `json:"quoteCreate"`
	QuoteEdit      models.QuoteSyncPacket `json:"quoteEdit"`
	QuoteTombstone models.QuoteSyncPacket `json:"quoteTombstone"`
	TagAnchor      models.QuoteSyncPacket `json:"tagAnchor"`
	VocabPacket    models.VocabSyncPacket `json:"vocabPacket"`
}

func loadConvergenceFixture(t *testing.T) convergenceEventsFixture {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "sync_convergence", "events_fixture.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read convergence fixture %s: %v", path, err)
	}
	var fx convergenceEventsFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("unmarshal convergence fixture %s: %v", path, err)
	}
	if fx.QuoteCreate.EntityUUID == "" || fx.QuoteEdit.EntityUUID == "" ||
		fx.QuoteTombstone.EntityUUID == "" || fx.TagAnchor.EntityUUID == "" ||
		fx.VocabPacket.PacketUUID == "" || len(fx.VocabPacket.Events) == 0 {
		t.Fatalf("incomplete convergence fixture: %+v", fx)
	}
	return fx
}

func setupDeviceForConvergence(t *testing.T, deviceID string, tr transport.Transport) (*db.Repository, *Engine, string, string) {
	t.Helper()
	root := t.TempDir()
	booksDir := filepath.Join(root, "books")
	layersDir := filepath.Join(root, "layers")
	backupsDir := filepath.Join(root, "po_backups")
	for _, d := range []string{booksDir, layersDir, backupsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	conn, err := db.Open(filepath.Join(root, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	repo := db.NewRepository(conn)

	prefs := models.DefaultSyncPreferences()
	prefs.AutoDownloadMode = "all"
	prefs.AutoUploadLocalBooks = true
	if err := repo.SaveSyncPreferences(prefs); err != nil {
		t.Fatal(err)
	}

	eng := NewEngine(Config{
		Transport:    tr,
		Repo:         repo,
		BooksDir:     booksDir,
		LayersDir:    layersDir,
		PoBackupsDir: backupsDir,
		DeviceID:     deviceID,
		ImportBook: func(srcPath string) (*models.Book, error) {
			raw, rErr := os.ReadFile(srcPath)
			if rErr != nil {
				return nil, rErr
			}
			sum := md5.Sum(raw)
			sha := sha256.Sum256(raw)
			name := filepath.Base(srcPath)
			dest := filepath.Join(booksDir, name)
			if wErr := os.WriteFile(dest, raw, 0o644); wErr != nil {
				return nil, wErr
			}
			b := &models.Book{
				Title:    "Путь сходимости",
				Author:   "Автор",
				Format:   "fb2",
				FilePath: dest,
				FileHash: hex.EncodeToString(sha[:]),
				FileMD5:  hex.EncodeToString(sum[:]),
				Filename: name,
			}
			if iErr := repo.InsertBook(b); iErr != nil {
				return nil, iErr
			}
			return b, nil
		},
		LoadChapters: func(_ int64) ([]models.ChapterSummary, int, error) {
			return []models.ChapterSummary{
				{Index: 0, StartChar: 0, CharLength: 5000},
				{Index: 1, StartChar: 5000, CharLength: 5000},
				{Index: 2, StartChar: 10000, CharLength: 5000},
			}, 15000, nil
		},
	})
	return repo, eng, booksDir, layersDir
}

func TestTwoDeviceConvergenceAndIdempotency(t *testing.T) {
	fx := loadConvergenceFixture(t)
	shared := transport.NewMemoryTransport()
	ctx := context.Background()

	repoA, engA, booksDirA, layersDirA := setupDeviceForConvergence(t, "device-a", shared)
	repoB, engB, _, layersDirB := setupDeviceForConvergence(t, "device-b", shared)

	// 1. Device A imports book, records initial reading progress, layer, quote, and vocab event.
	bookBytes := []byte("<FictionBook><body><p>Знание рождается в сверке и сходимости.</p></body></FictionBook>")
	md5Sum := md5.Sum(bookBytes)
	shaSum := sha256.Sum256(bookBytes)
	bookMD5 := hex.EncodeToString(md5Sum[:])
	bookHash := hex.EncodeToString(shaSum[:])

	bookAPath := filepath.Join(booksDirA, "convergence.fb2")
	if err := os.WriteFile(bookAPath, bookBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	bookA := &models.Book{
		Title:           "Путь сходимости",
		Author:          "Автор",
		Format:          "fb2",
		FilePath:        bookAPath,
		FileHash:        bookHash,
		FileMD5:         bookMD5,
		Filename:        "convergence.fb2",
		ChapterIdx:      1,
		CharOffset:      6200,
		ProgressPercent: 41.3,
		SyncTimestampMs: 1770000000500,
		AddedAt:         1770000000000,
		LastOpenedAt:    1770000000500,
	}
	if err := repoA.InsertBook(bookA); err != nil {
		t.Fatal(err)
	}

	lf := makeTestLayer(bookHash, bookMD5, bookA.Filename, "fb2", "layer-conv-1", 2)
	layerPathA, err := langlayer.WriteLayerAtomic(layersDirA, lf)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repoA.UpsertBookLayer(models.BookLayer{
		BookID:          bookA.ID,
		LayerID:         lf.LayerID,
		SchemaVersion:   lf.SchemaVersion,
		Status:          models.BookLayerStatusReady,
		FileHash:        bookHash,
		FileMD5:         bookMD5,
		Filename:        bookA.Filename,
		Format:          "fb2",
		LocalPath:       layerPathA,
		GeneratorEngine: lf.Generator.Engine,
		GeneratorModel:  lf.Generator.Model,
		EntriesCount:    len(lf.Entries),
	}); err != nil {
		t.Fatal(err)
	}

	if _, _, _, err := repoA.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID: "ev-a-1", Lemma: "window", BookFileHash: bookHash, BookFileMD5: bookMD5,
		EntryID: "ch0_10_window", Type: models.VocabEventExposure, TimestampMs: 1770000000600, DeviceID: "device-a",
	}, true); err != nil {
		t.Fatal(err)
	}

	// Sync A -> B brings book, .po, .layer.json, and vocab event onto B.
	sumA1, err := engA.SyncAll(ctx, "a-initial")
	if err != nil || len(sumA1.Errors) != 0 {
		t.Fatalf("engA initial sync failed: sum=%+v err=%v", sumA1, err)
	}
	sumB1, err := engB.SyncAll(ctx, "b-initial")
	if err != nil || len(sumB1.Errors) != 0 {
		t.Fatalf("engB initial sync failed: sum=%+v err=%v", sumB1, err)
	}
	if sumB1.Downloaded != 1 || sumB1.PositionsPulled != 1 || sumB1.LayersPulled != 1 || sumB1.VocabPulled != 1 {
		t.Fatalf("unexpected B initial pull summary: %+v", sumB1)
	}

	// 2. Seed LM Studio generated JSON fixtures (quote create + edit + tombstone + tag anchor + vocab batch)
	//    plus concurrent local edits on B (new bookmark + newer reading progress) and A (new quote).
	fx.QuoteCreate.Quote.BookFileMD5 = bookMD5
	fx.QuoteEdit.Quote.BookFileMD5 = bookMD5
	fx.QuoteTombstone.Quote.BookFileMD5 = bookMD5
	fx.TagAnchor.Tag.AnchorBookMD5 = bookMD5
	for i := range fx.VocabPacket.Events {
		fx.VocabPacket.Events[i].BookFileHash = bookHash
		fx.VocabPacket.Events[i].BookFileMD5 = bookMD5
	}

	// Seed initial create from device-a and tag anchor, plus an active quote that will be tombstoned by B.
	liveToDelete := fx.QuoteTombstone
	liveQuoteCopy := *fx.QuoteTombstone.Quote
	liveQuoteCopy.DeletedAt = 0
	liveQuoteCopy.UpdatedAt = fx.QuoteTombstone.TimestampMs - 4000
	liveQuoteCopy.Tags = []string{"тест"}
	liveToDelete.Action = "upsert"
	liveToDelete.DeviceID = "device-a"
	liveToDelete.TimestampMs = liveQuoteCopy.UpdatedAt
	liveToDelete.Quote = &liveQuoteCopy

	for name, pkt := range map[string]any{
		"Books/.myreader_quotes/quote_" + fx.QuoteCreate.EntityUUID + ".json": fx.QuoteCreate,
		"Books/.myreader_quotes/quote_" + liveToDelete.EntityUUID + ".json":   liveToDelete,
		"Books/.myreader_quotes/tag_" + fx.TagAnchor.EntityUUID + ".json":     fx.TagAnchor,
	} {
		raw, _ := json.Marshal(pkt)
		seedRemoteBytes(t, shared, name, raw)
	}
	// Apply device-a's own fixture packets locally on A (since self-echo guard skips own deviceId on pull).
	for _, pkt := range []models.QuoteSyncPacket{fx.QuoteCreate, liveToDelete, fx.TagAnchor} {
		if _, err := repoA.ApplyIncomingQuoteSyncPacket(pkt); err != nil {
			t.Fatalf("apply local A fixture %s: %v", pkt.EntityUUID, err)
		}
	}

	// Device B pulls device-a's initial quote/tag packets.
	if _, err := engB.SyncAll(ctx, "b-pre"); err != nil {
		t.Fatalf("b-pre: %v", err)
	}

	// Seed B's edit, tombstone, and vocab fixture packets on shared transport and reflect them in B's local DB.
	for name, pkt := range map[string]any{
		"Books/.myreader_quotes/quote_" + fx.QuoteEdit.EntityUUID + "_edit.json":     fx.QuoteEdit,
		"Books/.myreader_quotes/quote_" + fx.QuoteTombstone.EntityUUID + "_del.json": fx.QuoteTombstone,
		"Books/.myreader_vocab/vocab_" + fx.VocabPacket.PacketUUID + ".json":         fx.VocabPacket,
	} {
		raw, _ := json.Marshal(pkt)
		seedRemoteBytes(t, shared, name, raw)
	}
	if _, err := repoB.ApplyIncomingQuoteSyncPacket(fx.QuoteEdit); err != nil {
		t.Fatalf("apply local B edit: %v", err)
	}
	if _, err := repoB.ApplyIncomingQuoteSyncPacket(fx.QuoteTombstone); err != nil {
		t.Fatalf("apply local B tombstone: %v", err)
	}
	if _, err := repoB.ApplyIncomingVocabEvents(fx.VocabPacket.Events, fx.VocabPacket.DeviceID); err != nil {
		t.Fatalf("apply local B vocab: %v", err)
	}

	// Device B also advances reading position and adds a bookmark locally.
	bookB, err := repoB.GetBookByFilename("convergence.fb2")
	if err != nil {
		t.Fatalf("B missing book: %v", err)
	}
	if err := repoB.ApplySyncedProgress(bookB.ID, 2, 11200, 74.5, "", 1770000009000, "", 0, "reader"); err != nil {
		t.Fatal(err)
	}
	if err := repoB.AddBookmark(&models.Bookmark{
		BookID:          bookB.ID,
		ChapterIdx:      2,
		CharOffset:      11200,
		TextAnchor:      `{"anchor":"Финал"}`,
		Excerpt:         "Финал",
		Note:            "Закладка B",
		ProgressPercent: 74.5,
	}); err != nil {
		t.Fatal(err)
	}

	// Device A creates one more quote locally.
	if _, err := repoA.CreateQuote(models.CreateQuoteInput{
		BookID:       bookA.ID,
		BookFileMD5:  bookMD5,
		BookFilename: bookA.Filename,
		BookTitle:    bookA.Title,
		BookAuthor:   bookA.Author,
		Kind:         models.QuoteKindQuote,
		Role:         models.QuoteRoleRed,
		Text:         "Цитата от A",
		Tags:         []string{"итог"},
	}); err != nil {
		t.Fatal(err)
	}

	// Run 2-way convergence passes (B -> A -> B).
	for _, pass := range []struct {
		name string
		eng  *Engine
	}{
		{"b-2", engB},
		{"a-2", engA},
		{"b-3", engB},
		{"a-3", engA},
	} {
		s, sErr := pass.eng.SyncAll(ctx, pass.name)
		if sErr != nil || len(s.Errors) != 0 {
			t.Fatalf("%s failed: sum=%+v err=%v", pass.name, s, sErr)
		}
	}

	// Verify idempotency: next sync on both A and B produces ZERO changes.
	for _, check := range []struct {
		name string
		eng  *Engine
	}{
		{"a-idem", engA},
		{"b-idem", engB},
	} {
		s, sErr := check.eng.SyncAll(ctx, check.name)
		if sErr != nil || len(s.Errors) != 0 {
			t.Fatalf("%s failed: sum=%+v err=%v", check.name, s, sErr)
		}
		if s.Downloaded != 0 || s.Uploaded != 0 ||
			s.PositionsPulled != 0 || s.PositionsPushed != 0 ||
			s.QuotesPulled != 0 || s.QuotesPushed != 0 ||
			s.LayersPulled != 0 || s.LayersPushed != 0 ||
			s.VocabPulled != 0 || s.VocabPushed != 0 ||
			s.QueueFlushed != 0 || s.QueueRemaining != 0 {
			t.Fatalf("%s was not idempotent: %+v", check.name, s)
		}
	}

	// Compare final converged state between Device A and Device B.
	finalA, _ := repoA.GetBookByFilename("convergence.fb2")
	finalB, _ := repoB.GetBookByFilename("convergence.fb2")
	if finalA.ChapterIdx != 2 || finalA.ProgressPercent != 74.5 ||
		finalB.ChapterIdx != finalA.ChapterIdx || finalB.ProgressPercent != finalA.ProgressPercent {
		t.Fatalf("books did not converge: A=%+v B=%+v", finalA, finalB)
	}

	quotesA, _ := repoA.ListQuotes(models.QuoteFilter{BookID: finalA.ID})
	quotesB, _ := repoB.ListQuotes(models.QuoteFilter{BookID: finalB.ID})
	if len(quotesA) != 2 || len(quotesB) != 2 {
		t.Fatalf("expected 2 active quotes (1 edited + 1 from A, tombstone excluded) on both devices, got A=%d B=%d", len(quotesA), len(quotesB))
	}
	editedA, _ := repoA.GetQuoteByUUID(fx.QuoteEdit.EntityUUID)
	editedB, _ := repoB.GetQuoteByUUID(fx.QuoteEdit.EntityUUID)
	if editedA.Role != fx.QuoteEdit.Quote.Role || editedA.Comment != fx.QuoteEdit.Quote.Comment ||
		editedB.Role != editedA.Role || editedB.Comment != editedA.Comment {
		t.Fatalf("edited quote did not converge: A=%+v B=%+v", editedA, editedB)
	}
	tombA, _ := repoA.GetQuoteByUUID(fx.QuoteTombstone.EntityUUID)
	tombB, _ := repoB.GetQuoteByUUID(fx.QuoteTombstone.EntityUUID)
	if tombA == nil || tombA.DeletedAt <= 0 || tombB == nil || tombB.DeletedAt <= 0 {
		t.Fatalf("tombstone did not converge: A=%+v B=%+v", tombA, tombB)
	}

	bmsA, _ := repoA.ListBookmarks(finalA.ID)
	bmsB, _ := repoB.ListBookmarks(finalB.ID)
	if len(bmsA) != 1 || len(bmsB) != 1 || bmsA[0].Note != "Закладка B" || bmsB[0].Note != "Закладка B" {
		t.Fatalf("bookmarks did not converge: A=%+v B=%+v", bmsA, bmsB)
	}

	tagA, _ := repoA.GetQuoteTagByUUID(fx.TagAnchor.EntityUUID)
	tagB, _ := repoB.GetQuoteTagByUUID(fx.TagAnchor.EntityUUID)
	if tagA == nil || !tagA.IsAnchor || tagA.AnchorBookID != finalA.ID ||
		tagB == nil || !tagB.IsAnchor || tagB.AnchorBookID != finalB.ID {
		t.Fatalf("tag anchor did not converge: A=%+v B=%+v", tagA, tagB)
	}

	layerA, _ := repoA.GetBookLayerByFileHash(bookHash)
	layerB, _ := repoB.GetBookLayerByFileHash(bookHash)
	if layerA == nil || layerB == nil || layerA.BookID != finalA.ID || layerB.BookID != finalB.ID {
		t.Fatalf("language layers did not converge: A=%+v B=%+v", layerA, layerB)
	}
	if _, err := os.Stat(langlayer.LayerFilePath(layersDirB, bookHash)); err != nil {
		t.Fatalf("expected layer file on disk for device B: %v", err)
	}

	for _, lemma := range []string{"window", "lantern"} {
		wA, _ := repoA.GetVocabWord(lemma)
		wB, _ := repoB.GetVocabWord(lemma)
		if wA == nil || wB == nil ||
			wA.Status != wB.Status ||
			wA.ExposureCount != wB.ExposureCount ||
			wA.CheckPassCount != wB.CheckPassCount ||
			wA.LastEventUUID != wB.LastEventUUID ||
			wA.LastEventAt != wB.LastEventAt {
			t.Fatalf("vocab word %q diverged: A=%+v B=%+v", lemma, wA, wB)
		}
	}
}

func TestEngine_PolicySplit_MetadataOnlySkipsHeavyBookFilesAndLayers(t *testing.T) {
	tr := newTestTransport()
	repo, eng, booksDir, layersDir := setupDeviceForConvergence(t, "meta-only-pc", tr)
	eng.SetTransport(tr, "Books", &SyncPolicy{
		SyncMetadata:  true,
		SyncBookFiles: false,
	}, nil)

	// Local book + ready layer (should NOT be uploaded when SyncBookFiles=false).
	bookPath := filepath.Join(booksDir, "local_heavy.fb2")
	if err := os.WriteFile(bookPath, []byte("heavy"), 0o644); err != nil {
		t.Fatal(err)
	}
	b := &models.Book{
		Title:           "Heavy",
		Format:          "fb2",
		FilePath:        bookPath,
		FileHash:        strings.Repeat("a", 64),
		FileMD5:         strings.Repeat("b", 32),
		Filename:        "local_heavy.fb2",
		ChapterIdx:      1,
		CharOffset:      10,
		ProgressPercent: 25.0,
		SyncTimestampMs: time.Now().UnixMilli(),
	}
	if err := repo.InsertBook(b); err != nil {
		t.Fatal(err)
	}
	lf := makeTestLayer(b.FileHash, b.FileMD5, b.Filename, "fb2", "l-meta", 1)
	lp, _ := langlayer.WriteLayerAtomic(layersDir, lf)
	_, _ = repo.UpsertBookLayer(models.BookLayer{
		BookID: b.ID, LayerID: lf.LayerID, SchemaVersion: 1, Status: models.BookLayerStatusReady,
		FileHash: b.FileHash, FileMD5: b.FileMD5, Filename: b.Filename, Format: "fb2", LocalPath: lp, EntriesCount: 1,
	})

	// Remote has a cloud-only book + .layer.json (should NOT be downloaded when SyncBookFiles=false).
	seedRemoteBytes(t, tr, "Books/cloud_heavy.fb2", []byte("cloud-book"))
	remoteLayer, _ := langlayer.MarshalLayerPretty(makeTestLayer(strings.Repeat("c", 64), strings.Repeat("d", 32), "cloud_heavy.fb2", "fb2", "l-cloud", 1))
	seedRemoteBytes(t, tr, "Books/.myreader_layers/"+strings.Repeat("c", 64)+".layer.json", remoteLayer)

	sum, err := eng.SyncAll(context.Background(), "policy-split")
	if err != nil {
		t.Fatalf("SyncAll: %v", err)
	}
	if sum.Downloaded != 0 || sum.Uploaded != 0 || sum.LayersPulled != 0 || sum.LayersPushed != 0 {
		t.Fatalf("expected 0 heavy book/layer transfers when SyncBookFiles=false, got %+v", sum)
	}
	if sum.PositionsPushed != 1 {
		t.Fatalf("expected fast metadata (.po) still pushed when SyncMetadata=true, got %+v", sum)
	}
	if ok, _ := transport.Exists(context.Background(), tr, "Books/local_heavy.fb2"); ok {
		t.Fatalf("local_heavy.fb2 must not be uploaded when SyncBookFiles=false")
	}
	if ok, _ := transport.Exists(context.Background(), tr, "Books/.myreader_layers/"+b.FileHash+".layer.json"); ok {
		t.Fatalf("layer must not be uploaded when SyncBookFiles=false")
	}
}
