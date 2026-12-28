package main

import (
	"path/filepath"
	"strings"
	"testing"

	"MyRreader/internal/db"
	"MyRreader/internal/langlayer"
	"MyRreader/internal/models"
	"MyRreader/internal/paths"
)

func TestBuildWordCheckSentences_Fallbacks(t *testing.T) {
	_, filled, masked := buildWordCheckSentences(langlayer.LayerEntry{
		TargetText: "window",
		Lemma:      "window",
		SourceText: "окно",
		TextAnchor: models.TextQuoteSelector{
			Prefix: "Она открыла ",
			Anchor: "окно и впустила свежий воздух в тихую светлую ко",
			Suffix: "мнату у сада.",
		},
		CheckPrompt: langlayer.LayerCheckPrompt{
			Sentence: "She opened the ___ to let fresh air in.",
		},
	})
	if filled != "She opened the window to let fresh air in." {
		t.Fatalf("unexpected filled sentence: %q", filled)
	}
	if masked != "Она открыла ... и впустила свежий воздух в тихую светлую комнату у сада." {
		t.Fatalf("unexpected Russian anchor masked sentence: %q", masked)
	}
	if strings.Contains(masked, "She opened") {
		t.Fatalf("maskedSentence must ignore English checkPrompt.sentence, got %q", masked)
	}

	_, filled2, masked2 := buildWordCheckSentences(langlayer.LayerEntry{
		TargetText: "lantern",
		Lemma:      "lantern",
		SourceText: "фонарь",
		CheckPrompt: langlayer.LayerCheckPrompt{
			Sentence: "He carried a bright lantern through the fog.",
		},
	})
	if filled2 != "He carried a bright lantern through the fog." {
		t.Fatalf("unexpected filled2: %q", filled2)
	}
	if masked2 != "..." {
		t.Fatalf("expected '...' when textAnchor is empty (ignoring English sentence), got %q", masked2)
	}

	_, filled3, masked3 := buildWordCheckSentences(langlayer.LayerEntry{
		TargetText: "bridge",
		Lemma:      "bridge",
		SourceText: "мост",
		TextAnchor: models.TextQuoteSelector{
			Prefix: "Они перешли старый ",
			Anchor: "мост, ведущий к дому.",
			Suffix: "",
		},
	})
	if masked3 != "Они перешли старый ..., ведущий к дому." {
		t.Fatalf("unexpected masked3 punctuation join: %q", masked3)
	}
	if !strings.Contains(filled3, "bridge") {
		t.Fatalf("expected target word in anchor fallback filled sentence, got %q", filled3)
	}
}

func TestApp_GetWordCheckBatchAndRecordResult(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "library.db")
	layersDir := filepath.Join(tmp, "layers")
	conn, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := db.NewRepository(conn)

	const bookHash = "abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890"
	const bookMD5 = "0123456789abcdef0123456789abcdef"
	book := models.Book{
		Title:    "Test Book",
		Author:   "Author",
		Format:   "fb2",
		FilePath: filepath.Join(tmp, "book.fb2"),
		FileHash: bookHash,
		FileMD5:  bookMD5,
		Filename: "book.fb2",
	}
	if err := repo.InsertBook(&book); err != nil {
		t.Fatal(err)
	}

	layer := &langlayer.LayerFile{
		SchemaVersion: models.BookLayerSchemaVersion,
		LayerID:       "layer-test-10d",
		Book: langlayer.LayerBookInfo{
			FileHash:     bookHash,
			FileMD5:      bookMD5,
			Filename:     "book.fb2",
			Format:       "fb2",
			ChapterCount: 4,
		},
		Generator: langlayer.LayerGeneratorInfo{
			Engine:        langlayer.EngineLMStudio,
			Model:         "mock-model",
			GeneratedAtMs: 1_766_000_000_000,
		},
		Entries: []langlayer.LayerEntry{
			{
				EntryID: "ch0_window", Stage: 1, Kind: "word", Priority: 90, ChapterIdx: 0,
				SourceText: "окно", TargetText: "window", Lemma: "window",
				TextAnchor:  models.TextQuoteSelector{Prefix: "Она открыла ", Anchor: "окно быстро.", Suffix: ""},
				Gloss:       langlayer.LayerGloss{Ru: "окно", Hint: "проём", IPA: "/ˈwɪn.doʊ/"},
				CheckPrompt: langlayer.LayerCheckPrompt{Sentence: "She opened the ___ quickly.", Distractors: []string{"river", "table", "coat"}},
			},
			{
				EntryID: "ch0_bridge", Stage: 1, Kind: "word", Priority: 85, ChapterIdx: 0,
				SourceText: "мост", TargetText: "bridge", Lemma: "bridge",
				TextAnchor:  models.TextQuoteSelector{Prefix: "Мы прошли ", Anchor: "мост вместе.", Suffix: ""},
				Gloss:       langlayer.LayerGloss{Ru: "мост", Hint: "переправа", IPA: "/brɪdʒ/"},
				CheckPrompt: langlayer.LayerCheckPrompt{Sentence: "We walked across the ___.", Distractors: []string{"lamp", "bread", "cloud"}},
			},
			{
				EntryID: "ch1_lantern", Stage: 1, Kind: "word", Priority: 88, ChapterIdx: 1,
				SourceText: "фонарь", TargetText: "lantern", Lemma: "lantern",
				TextAnchor:  models.TextQuoteSelector{Prefix: "Старый ", Anchor: "фонарь светил ярко.", Suffix: ""},
				Gloss:       langlayer.LayerGloss{Ru: "фонарь", Hint: "источник света", IPA: "/ˈlæn.tərn/"},
				CheckPrompt: langlayer.LayerCheckPrompt{Sentence: "The old ___ glowed in the dark.", Distractors: []string{"apple", "chair", "storm"}},
			},
			{
				EntryID: "ch1_shadow", Stage: 3, Kind: "chunk", Priority: 99, ChapterIdx: 1,
				SourceText: "тень", TargetText: "shadow", Lemma: "shadow",
				Gloss:       langlayer.LayerGloss{Ru: "тень"},
				CheckPrompt: langlayer.LayerCheckPrompt{Sentence: "A long ___ fell on the wall."},
			},
		},
	}
	layerPath, err := langlayer.WriteLayerAtomic(layersDir, layer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UpsertBookLayer(models.BookLayer{
		BookID:        book.ID,
		LayerID:       layer.LayerID,
		SchemaVersion: layer.SchemaVersion,
		Status:        models.BookLayerStatusReady,
		FileHash:      bookHash,
		FileMD5:       bookMD5,
		Filename:      "book.fb2",
		Format:        "fb2",
		LocalPath:     layerPath,
		EntriesCount:  len(layer.Entries),
	}); err != nil {
		t.Fatal(err)
	}

	app := &App{
		repo:  repo,
		paths: &paths.AppPaths{LayersDir: layersDir},
	}

	// Seed exposures in chapters 0 and 1 (including stage-3 shadow which must be ignored)
	const ts0 = int64(1_766_000_000_000)
	for i, e := range layer.Entries {
		if _, _, _, err := repo.RecordVocabEvent(models.RecordVocabEventInput{
			Lemma:        e.Lemma,
			DisplayText:  e.TargetText,
			BookFileHash: bookHash,
			BookFileMD5:  bookMD5,
			EntryID:      e.EntryID,
			Type:         models.VocabEventExposure,
			TimestampMs:  ts0 + int64(i)*1000,
		}, false); err != nil {
			t.Fatal(err)
		}
	}

	batch, err := app.GetWordCheckBatch(book.ID, []int{1, 0, 1})
	if err != nil {
		t.Fatalf("GetWordCheckBatch failed: %v", err)
	}
	if len(batch.Items) != 3 {
		t.Fatalf("expected 3 items (stage<=2), got %d", len(batch.Items))
	}
	for _, item := range batch.Items {
		if item.Lemma == "shadow" {
			t.Fatalf("stage-3 item must not appear in MVP word check batch")
		}
		if !strings.Contains(item.MaskedSentence, "...") {
			t.Errorf("item %q maskedSentence missing '...': %q", item.Lemma, item.MaskedSentence)
		}
		if strings.Contains(item.MaskedSentence, "She opened") || strings.Contains(item.MaskedSentence, "We walked") || strings.Contains(item.MaskedSentence, "The old") {
			t.Errorf("item %q maskedSentence must use Russian textAnchor instead of English sentence: %q", item.Lemma, item.MaskedSentence)
		}
		if strings.Contains(item.FilledSentence, "___") || !strings.Contains(strings.ToLower(item.FilledSentence), item.Lemma) {
			t.Errorf("item %q invalid filledSentence: %q", item.Lemma, item.FilledSentence)
		}
		if len(item.WordOptions) < 4 {
			t.Errorf("item %q expected 4 wordOptions, got %v", item.Lemma, item.WordOptions)
		}
		if len(item.MeaningOptions) < 2 {
			t.Errorf("item %q expected >=2 meaningOptions, got %v", item.Lemma, item.MeaningOptions)
		}
	}

	// Reject non-check event types
	if _, err := app.RecordWordCheckResult(models.RecordVocabEventInput{
		Lemma: "window",
		Type:  models.VocabEventExposure,
	}); err == nil {
		t.Fatalf("expected error for non-check event type")
	}

	// Record check_fail and confirm rollback + sync queue entry
	updated, err := app.RecordWordCheckResult(models.RecordVocabEventInput{
		Lemma:        "window",
		DisplayText:  "window",
		BookFileHash: bookHash,
		BookFileMD5:  bookMD5,
		EntryID:      "ch0_window",
		Type:         models.VocabEventCheckFail,
		TimestampMs:  ts0 + 50_000,
	})
	if err != nil {
		t.Fatalf("RecordWordCheckResult(check_fail) failed: %v", err)
	}
	if updated.Status != models.VocabStatusHintUsed || updated.QuietMode || updated.CycleExposures != 0 || updated.CheckFailCount != 1 {
		t.Fatalf("unexpected rollback projection: %+v", updated)
	}

	// Now only 2 eligible silent words remain -> batch is empty
	afterBatch, err := app.GetWordCheckBatch(book.ID, []int{0, 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(afterBatch.Items) != 0 {
		t.Fatalf("expected empty batch when < 3 silent words remain, got %d", len(afterBatch.Items))
	}
}

func TestBuildWordCheckItems_CanonicalLemmaAndWordFamilyDistractors(t *testing.T) {
	layer := &langlayer.LayerFile{
		Entries: []langlayer.LayerEntry{
			{
				EntryID:    "ch0_windows",
				Stage:      1,
				Kind:       "word",
				Priority:   90,
				ChapterIdx: 0,
				SourceText: "окна",
				TargetText: "windows",
				Lemma:      "window",
				Gloss:      langlayer.LayerGloss{Ru: "окно", Hint: "сущ.; оконный проём"},
				CheckPrompt: langlayer.LayerCheckPrompt{
					Distractors: []string{"window", "windows", "jacket", "river"},
				},
			},
			{
				EntryID:    "ch0_palaces",
				Stage:      1,
				Kind:       "word",
				Priority:   80,
				ChapterIdx: 0,
				SourceText: "Дворцы",
				TargetText: "Palaces",
				Lemma:      "palace",
				Gloss:      langlayer.LayerGloss{Ru: "дворец"},
			},
			{
				EntryID:    "ch0_walked",
				Stage:      1,
				Kind:       "word",
				Priority:   75,
				ChapterIdx: 0,
				SourceText: "шёл",
				TargetText: "walked",
				Lemma:      "walk",
				Gloss:      langlayer.LayerGloss{Ru: "идти"},
			},
		},
	}
	_, _, entryByLemma, targetPool, meaningPool := collectWindowLayerCandidates(layer, []int{0})
	items := buildWordCheckItems(
		[]models.VocabWord{{Lemma: "window", EntityUUID: "u-win"}},
		entryByLemma,
		append(targetPool, "windows"),
		meaningPool,
		"hash",
		"md5",
	)
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	item := items[0]
	if item.CorrectWord != "window" || item.TargetText != "window" || item.DisplayText != "window" {
		t.Fatalf("expected canonical lemma 'window', got correct=%q target=%q display=%q", item.CorrectWord, item.TargetText, item.DisplayText)
	}
	for _, opt := range item.WordOptions {
		if strings.EqualFold(opt, "windows") {
			t.Fatalf("inflected duplicate 'windows' must not appear in wordOptions: %v", item.WordOptions)
		}
	}
	if len(item.WordOptions) != 4 {
		t.Fatalf("expected 4 wordOptions, got %v", item.WordOptions)
	}

	got := collectDistractors("walk", []string{"walked", "walking", "walks", "river"}, []string{"palaces", "Palace", "garden"}, 3, "walked")
	if len(got) != 3 {
		t.Fatalf("expected 3 filtered distractors, got %v", got)
	}
	for _, d := range got {
		low := strings.ToLower(d)
		if low == "walked" || low == "walking" || low == "walks" {
			t.Fatalf("same-family form %q leaked into distractors: %v", d, got)
		}
	}
	if strings.EqualFold(got[0], "river") && strings.EqualFold(got[1], "palaces") && strings.EqualFold(got[2], "Palace") {
		t.Fatalf("duplicate family 'palaces'/'Palace' leaked into distractors: %v", got)
	}
}
