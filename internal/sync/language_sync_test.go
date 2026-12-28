package sync

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"MyRreader/internal/db"
	"MyRreader/internal/langlayer"
	"MyRreader/internal/models"
	"MyRreader/internal/sync/transport"
)

func makeTestLayer(fileHash, fileMD5, filename, format, layerID string, entriesCount int) *langlayer.LayerFile {
	entries := make([]langlayer.LayerEntry, 0, entriesCount)
	for i := 0; i < entriesCount; i++ {
		entries = append(entries, langlayer.LayerEntry{
			EntryID:    "ch0_10_window",
			Stage:      1,
			Kind:       models.LangEntryKindWord,
			Priority:   90,
			ChapterIdx: 0,
			CharOffset: 10 + i*20,
			LengthCp:   4,
			SourceText: "окно",
			TargetText: "window",
			Lemma:      "window",
			TextAnchor: models.TextQuoteSelector{Prefix: "к ", Anchor: "окно и", Suffix: " в"},
			Gloss:      langlayer.LayerGloss{Ru: "окно", Hint: "сущ.", IPA: "/ˈwɪn.doʊ/"},
			CheckPrompt: langlayer.LayerCheckPrompt{
				Sentence:    "She opened the ___.",
				Distractors: []string{"table", "river", "jacket"},
			},
		})
	}
	return &langlayer.LayerFile{
		SchemaVersion: langlayer.SchemaVersion,
		LayerID:       layerID,
		Book: langlayer.LayerBookInfo{
			FileHash:     fileHash,
			FileMD5:      fileMD5,
			Filename:     filename,
			Format:       format,
			ChapterCount: 1,
		},
		Generator: langlayer.LayerGeneratorInfo{
			Engine:        langlayer.EngineLMStudio,
			Model:         "qwen3.8-9b-distill",
			GeneratedAtMs: 1766150000000,
		},
		Entries: entries,
	}
}

func openTestRepo(t *testing.T, name string) *db.Repository {
	t.Helper()
	conn, err := db.Open(filepath.Join(t.TempDir(), name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return db.NewRepository(conn)
}

func TestLanguageSync_PublishLayerAndIdempotentSkip(t *testing.T) {
	repo := openTestRepo(t, "pc_publish.db")
	layersDir := t.TempDir()

	hash := strings.Repeat("a", 64)
	md5Hex := strings.Repeat("b", 32)
	book := &models.Book{
		Title:    "Тестовая книга",
		Author:   "Автор",
		Format:   "fb2.zip",
		FilePath: filepath.Join(t.TempDir(), "test.fb2.zip"),
		FileHash: hash,
		FileMD5:  md5Hex,
		Filename: "test.fb2.zip",
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatal(err)
	}

	lf := makeTestLayer(hash, md5Hex, book.Filename, "fb2.zip", "layer-uuid-1", 1)
	localPath, err := langlayer.WriteLayerAtomic(layersDir, lf)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UpsertBookLayer(models.BookLayer{
		BookID:          book.ID,
		LayerID:         lf.LayerID,
		SchemaVersion:   lf.SchemaVersion,
		Status:          models.BookLayerStatusReady,
		FileHash:        hash,
		FileMD5:         md5Hex,
		Filename:        book.Filename,
		Format:          "fb2.zip",
		LocalPath:       localPath,
		GeneratorEngine: lf.Generator.Engine,
		GeneratorModel:  lf.Generator.Model,
		EntriesCount:    1,
	}); err != nil {
		t.Fatal(err)
	}

	tr := newTestTransport()
	eng := NewEngine(Config{
		Transport: tr,
		Repo:      repo,
		LayersDir: layersDir,
		DeviceID:  "pc-pub-1",
	})

	res := eng.SyncLanguage(context.Background())
	if len(res.Errors) != 0 {
		t.Fatalf("unexpected errors: %v", res.Errors)
	}
	if res.LayersPushed != 1 || res.LayersPulled != 0 {
		t.Fatalf("got %+v, want layersPushed=1 layersPulled=0", res)
	}

	files, err := tr.List(context.Background(), "Books/"+layersSubfolderName)
	if err != nil {
		t.Fatalf("expected %s folder created remotely: %v", layersSubfolderName, err)
	}
	if len(files) != 1 || files[0].Name != hash+".layer.json" {
		t.Fatalf("unexpected remote layers: %+v", files)
	}

	// Second sync must be a no-op (matching MD5).
	res2 := eng.SyncLanguage(context.Background())
	if len(res2.Errors) != 0 || res2.LayersPushed != 0 || res2.LayersPulled != 0 {
		t.Fatalf("expected idempotent second sync, got %+v", res2)
	}
}

func TestLanguageSync_DeferredLayerRelinkChain(t *testing.T) {
	repo := openTestRepo(t, "pc_relink.db")
	layersDir := t.TempDir()

	hashBySHA := strings.Repeat("1", 64)
	md5ByMD5 := strings.Repeat("2", 32)
	hashByMD5 := strings.Repeat("3", 64)
	hashByName := strings.Repeat("4", 64)
	md5ByName := strings.Repeat("5", 32)

	tr := newTestTransport()
	_ = tr.EnsureDir(context.Background(), "Books/"+layersSubfolderName)

	for _, tc := range []struct {
		hash, md5Sum, filename, id string
	}{
		{hashBySHA, strings.Repeat("9", 32), "other_a.fb2", "l-sha"},
		{hashByMD5, md5ByMD5, "other_b.fb2", "l-md5"},
		{hashByName, md5ByName, "matched_by_name.fb2", "l-name"},
	} {
		raw, err := langlayer.MarshalLayerPretty(makeTestLayer(tc.hash, tc.md5Sum, tc.filename, "fb2", tc.id, 1))
		if err != nil {
			t.Fatal(err)
		}
		seedRemoteBytes(t, tr, "Books/"+layersSubfolderName+"/"+tc.hash+".layer.json", raw)
	}

	eng := NewEngine(Config{
		Transport: tr,
		Repo:      repo,
		LayersDir: layersDir,
		DeviceID:  "pc-relink-1",
	})

	// Layer arrives BEFORE books exist locally -> saved as orphan (book_id = 0).
	res := eng.SyncLanguage(context.Background())
	if len(res.Errors) != 0 || res.LayersPulled != 3 || res.LayersPushed != 0 {
		t.Fatalf("got %+v, want layersPulled=3 layersPushed=0", res)
	}
	for _, h := range []string{hashBySHA, hashByMD5, hashByName} {
		l, err := repo.GetBookLayerByFileHash(h)
		if err != nil || l == nil {
			t.Fatalf("missing layer %s: %v", h, err)
		}
		if l.BookID != 0 {
			t.Fatalf("expected orphan layer %s, got book_id=%d", h, l.BookID)
		}
		if _, err := os.Stat(langlayer.LayerFilePath(layersDir, h)); err != nil {
			t.Fatalf("expected local file for %s: %v", h, err)
		}
	}

	// Books arrive later with matching hash, md5, and filename respectively.
	bSHA := &models.Book{Title: "A", Author: "X", Format: "fb2", FilePath: "a.fb2", FileHash: hashBySHA, FileMD5: "diff-a", Filename: "renamed_a.fb2"}
	bMD5 := &models.Book{Title: "B", Author: "X", Format: "fb2", FilePath: "b.fb2", FileHash: strings.Repeat("c", 64), FileMD5: md5ByMD5, Filename: "renamed_b.fb2"}
	bName := &models.Book{Title: "C", Author: "X", Format: "fb2", FilePath: "c.fb2", FileHash: strings.Repeat("d", 64), FileMD5: "diff-c", Filename: "matched_by_name.fb2"}
	for _, b := range []*models.Book{bSHA, bMD5, bName} {
		if err := repo.InsertBook(b); err != nil {
			t.Fatal(err)
		}
	}

	// Next sync triggers RelinkOrphanBookLayers without re-downloading.
	res2 := eng.SyncLanguage(context.Background())
	if len(res2.Errors) != 0 || res2.LayersPulled != 0 {
		t.Fatalf("unexpected second sync: %+v", res2)
	}
	if l, _ := repo.GetBookLayerByFileHash(hashBySHA); l == nil || l.BookID != bSHA.ID {
		t.Fatalf("expected SHA match to book %d, got %+v", bSHA.ID, l)
	}
	if l, _ := repo.GetBookLayerByFileHash(hashByMD5); l == nil || l.BookID != bMD5.ID {
		t.Fatalf("expected MD5 match to book %d, got %+v", bMD5.ID, l)
	}
	if l, _ := repo.GetBookLayerByFileHash(hashByName); l == nil || l.BookID != bName.ID {
		t.Fatalf("expected filename match to book %d, got %+v", bName.ID, l)
	}
}

func TestLanguageSync_OfflineConcurrentMergeSelfEchoAndArchive(t *testing.T) {
	pcRepo := openTestRepo(t, "pc_merge.db")
	peerRepo := openTestRepo(t, "peer_merge.db")
	tr := newTestTransport()

	pcEng := NewEngine(Config{
		Transport: tr,
		Repo:      pcRepo,
		LayersDir: t.TempDir(),
		DeviceID:  "pc-alpha",
	})
	peerEng := NewEngine(Config{
		Transport: tr,
		Repo:      peerRepo,
		LayersDir: t.TempDir(),
		DeviceID:  "android-beta",
	})

	bookHash := strings.Repeat("e", 64)
	// Offline events on PC and Android with a colliding 24h exposure on the SAME entry!
	if _, _, _, err := pcRepo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID: "ev-pc-1", Lemma: "window", BookFileHash: bookHash, EntryID: "ch0_10_window",
		Type: models.VocabEventExposure, TimestampMs: 1_000, DeviceID: "pc-alpha",
	}, true); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := pcRepo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID: "ev-pc-2", Lemma: "window", BookFileHash: bookHash, EntryID: "ch0_10_window",
		Type: models.VocabEventHintUsed, TimestampMs: 2_000, DeviceID: "pc-alpha",
	}, true); err != nil {
		t.Fatal(err)
	}

	if _, _, _, err := peerRepo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID: "ev-peer-1", Lemma: "window", BookFileHash: bookHash, EntryID: "ch0_10_window",
		Type: models.VocabEventExposure, TimestampMs: 1_500, DeviceID: "android-beta",
	}, true); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := peerRepo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID: "ev-peer-2", Lemma: "window", BookFileHash: bookHash, EntryID: "ch0_90_window",
		Type: models.VocabEventExposure, TimestampMs: 3_000, DeviceID: "android-beta",
	}, true); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := peerRepo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID: "ev-peer-3", Lemma: "window", BookFileHash: bookHash, EntryID: "ch0_90_window",
		Type: models.VocabEventCheckPass, TimestampMs: 4_000, DeviceID: "android-beta",
	}, true); err != nil {
		t.Fatal(err)
	}

	// 1. PC pushes its batch.
	r1 := pcEng.SyncLanguage(context.Background())
	if len(r1.Errors) != 0 || r1.VocabPushed != 2 || r1.VocabPulled != 0 {
		t.Fatalf("PC first sync: %+v", r1)
	}

	// 2. PC syncs again immediately -> self-echo protection must leave its batch untouched!
	rSelf := pcEng.SyncLanguage(context.Background())
	tr.mu.Lock()
	moves := tr.moveCalls
	tr.mu.Unlock()
	if len(rSelf.Errors) != 0 || rSelf.VocabPulled != 0 || rSelf.VocabPushed != 0 || moves != 0 {
		t.Fatalf("self-echo check failed: res=%+v moveCalls=%d", rSelf, moves)
	}

	// 3. Peer pulls PC batch, archives it into processed/, pushes its own batch.
	rPeer := peerEng.SyncLanguage(context.Background())
	if len(rPeer.Errors) != 0 || rPeer.VocabPulled != 2 || rPeer.VocabPushed != 3 {
		t.Fatalf("Peer sync: %+v", rPeer)
	}

	// 4. PC pulls peer batch and archives it into processed/.
	rPC2 := pcEng.SyncLanguage(context.Background())
	if len(rPC2.Errors) != 0 || rPC2.VocabPulled != 3 || rPC2.VocabPushed != 0 {
		t.Fatalf("PC second sync: %+v", rPC2)
	}

	// Verify both devices converged to IDENTICAL deterministic projection!
	pcWord, err := pcRepo.GetVocabWord("window")
	if err != nil || pcWord == nil {
		t.Fatalf("missing PC word: %v", err)
	}
	peerWord, err := peerRepo.GetVocabWord("window")
	if err != nil || peerWord == nil {
		t.Fatalf("missing peer word: %v", err)
	}

	if pcWord.Status != models.VocabStatusSilent || !pcWord.QuietMode ||
		pcWord.ExposureCount != 2 || pcWord.HintCount != 1 || pcWord.CheckPassCount != 1 ||
		pcWord.LastEventAt != 4_000 || pcWord.LastEventUUID != "ev-peer-3" {
		t.Fatalf("unexpected PC projection: %+v", pcWord)
	}
	if pcWord.EntityUUID != peerWord.EntityUUID ||
		pcWord.Status != peerWord.Status ||
		pcWord.QuietMode != peerWord.QuietMode ||
		pcWord.ExposureCount != peerWord.ExposureCount ||
		pcWord.CycleExposures != peerWord.CycleExposures ||
		pcWord.StreakWithoutHint != peerWord.StreakWithoutHint ||
		pcWord.HintCount != peerWord.HintCount ||
		pcWord.CheckPassCount != peerWord.CheckPassCount ||
		pcWord.CheckFailCount != peerWord.CheckFailCount ||
		pcWord.CheckSkipCount != peerWord.CheckSkipCount ||
		pcWord.LastSeenAt != peerWord.LastSeenAt ||
		pcWord.LastEventAt != peerWord.LastEventAt ||
		pcWord.LastEventUUID != peerWord.LastEventUUID {
		t.Fatalf("PC and peer diverged!\nPC:   %+v\nPeer: %+v", pcWord, peerWord)
	}

	// Verify both vocab packets moved to processed/ and none left active.
	activeFiles, err := tr.List(context.Background(), "Books/"+vocabSubfolderName)
	if err != nil {
		t.Fatalf("list vocab dir: %v", err)
	}
	for _, f := range activeFiles {
		if !f.IsDir && strings.HasSuffix(f.Name, ".json") {
			t.Fatalf("expected no active packets remaining in %s, found %s", vocabSubfolderName, f.Name)
		}
	}
	archived, err := tr.List(context.Background(), "Books/"+vocabSubfolderName+"/"+vocabProcessedSubfolderName)
	if err != nil || len(archived) != 2 {
		t.Fatalf("expected 2 archived packets in processed/, got %d (err=%v)", len(archived), err)
	}
	// Verify packet schema omits deviceId inside events and includes packet-level deviceId.
	rawArchived, _, err := transport.ReadAll(context.Background(), tr, archived[0].Path, maxVocabPacketBytes)
	if err != nil {
		t.Fatal(err)
	}
	var pkt models.VocabSyncPacket
	if err := json.Unmarshal(rawArchived, &pkt); err != nil {
		t.Fatal(err)
	}
	if pkt.SchemaVersion != models.VocabPacketSchemaVersion || pkt.PacketUUID == "" || pkt.DeviceID == "" {
		t.Fatalf("unexpected packet envelope: %+v", pkt)
	}
}

func TestLanguageSync_KeepsQueueOnUploadFailureAndRetries(t *testing.T) {
	repo := openTestRepo(t, "pc_retry.db")
	if _, _, _, err := repo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID: "ev-retry-1", Lemma: "door", BookFileHash: strings.Repeat("f", 64), EntryID: "ch0_5_door",
		Type: models.VocabEventExposure, TimestampMs: 10_000, DeviceID: "pc-retry",
	}, true); err != nil {
		t.Fatal(err)
	}

	tr := newTestTransport()
	tr.mu.Lock()
	tr.failAllPut = true
	tr.mu.Unlock()
	eng := NewEngine(Config{Transport: tr, Repo: repo, DeviceID: "pc-retry"})

	resFail := eng.SyncLanguage(context.Background())
	if len(resFail.Errors) == 0 || resFail.VocabPushed != 0 {
		t.Fatalf("expected upload failure, got %+v", resFail)
	}
	q, err := repo.ListPendingVocabSyncQueue()
	if err != nil || len(q) != 1 || q[0].Attempts != 1 || !strings.Contains(q[0].LastError, "temporary offline") {
		t.Fatalf("expected queued item with attempts=1, got %+v (err=%v)", q, err)
	}

	tr.mu.Lock()
	tr.failAllPut = false
	tr.mu.Unlock()
	resOK := eng.SyncLanguage(context.Background())
	if len(resOK.Errors) != 0 || resOK.VocabPushed != 1 {
		t.Fatalf("expected retry success, got %+v", resOK)
	}
	qAfter, _ := repo.ListPendingVocabSyncQueue()
	if len(qAfter) != 0 {
		t.Fatalf("expected empty queue after retry, got %+v", qAfter)
	}
}

type failMoveTransport struct {
	*testTransport
}

func (f *failMoveTransport) Move(_ context.Context, _, _ string) error {
	return os.ErrPermission
}

func TestLanguageSync_ArchiveVocabPacketFallbackWhenMoveFails(t *testing.T) {
	pcRepo := openTestRepo(t, "pc_fallback.db")
	peerRepo := openTestRepo(t, "peer_fallback.db")
	if _, _, _, err := peerRepo.RecordVocabEvent(models.RecordVocabEventInput{
		EventUUID: "ev-mv-1", Lemma: "bridge", BookFileHash: strings.Repeat("a", 64), EntryID: "ch0_1_bridge",
		Type: models.VocabEventExposure, TimestampMs: 5_000, DeviceID: "android-peer",
	}, true); err != nil {
		t.Fatal(err)
	}

	baseTr := newTestTransport()
	peerEng := NewEngine(Config{Transport: baseTr, Repo: peerRepo, DeviceID: "android-peer"})
	if res := peerEng.SyncLanguage(context.Background()); len(res.Errors) != 0 || res.VocabPushed != 1 {
		t.Fatalf("peer push failed: %+v", res)
	}

	pcEng := NewEngine(Config{Transport: &failMoveTransport{testTransport: baseTr}, Repo: pcRepo, DeviceID: "pc-local"})
	res := pcEng.SyncLanguage(context.Background())
	if len(res.Errors) != 0 || res.VocabPulled != 1 {
		t.Fatalf("expected fallback archive to succeed cleanly, got %+v", res)
	}

	active, err := baseTr.List(context.Background(), "Books/"+vocabSubfolderName)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range active {
		if !f.IsDir && strings.HasSuffix(f.Name, ".json") {
			t.Fatalf("expected active vocab packet removed after fallback archive, found %s", f.Name)
		}
	}
	archived, err := baseTr.List(context.Background(), "Books/"+vocabSubfolderName+"/"+vocabProcessedSubfolderName)
	if err != nil || len(archived) != 1 {
		t.Fatalf("expected 1 archived vocab packet in processed/, got %d (err=%v)", len(archived), err)
	}
}
