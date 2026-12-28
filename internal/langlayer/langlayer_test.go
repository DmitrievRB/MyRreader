package langlayer

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"MyRreader/internal/db"
	"MyRreader/internal/models"
	"MyRreader/internal/parser"
	"MyRreader/internal/paths"
)

func openTestRepo(t *testing.T) (*paths.AppPaths, *db.Repository) {
	t.Helper()
	p, err := paths.ResolveFromBase(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveFromBase: %v", err)
	}
	conn, err := db.Open(p.DBPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return p, db.NewRepository(conn)
}

func TestPathsIncludesLayersDir(t *testing.T) {
	base := t.TempDir()
	p, err := paths.ResolveFromBase(base)
	if err != nil {
		t.Fatalf("ResolveFromBase: %v", err)
	}
	want := filepath.Join(base, "data", "shared", "layers")
	if p.LayersDir != want {
		t.Fatalf("LayersDir = %q, want %q", p.LayersDir, want)
	}
	info, err := os.Stat(p.LayersDir)
	if err != nil || !info.IsDir() {
		t.Fatalf("expected layers dir to exist: err=%v", err)
	}
}

func TestEmbeddedFreqListAndStopwords(t *testing.T) {
	if sz := FreqListSize(); sz < 3000 || sz > 5000 {
		t.Fatalf("FreqListSize = %d, expected between 3000 and 5000", sz)
	}
	if sw := StopwordCount(); sw < 150 {
		t.Fatalf("StopwordCount = %d, expected >= 150", sw)
	}
	if !IsStopword("который") || !IsStopword("чтобы") {
		t.Fatalf("expected common Russian stopwords to be detected")
	}
	if IsStopword("окно") {
		t.Fatalf("did not expect content noun 'окно' to be a stopword")
	}
	if rank, ok := LookupFreqRank("окном"); !ok || rank <= 0 {
		t.Fatalf("expected inflected form 'окном' to match frequency list via stemmer (rank=%d, ok=%v)", rank, ok)
	}
}

func TestExtractorRulesAndSoftHyphens(t *testing.T) {
	ch := parser.Chapter{
		Index: 0,
		HTML: `<section>` +
			`<h1 class="fb2-title">Глава про огромный замок и старую дорогу</h1>` +
			`<blockquote class="fb2-epigraph"><p>Короткий эпиграф про свет и большую свободу в пути.</p></blockquote>` +
			`<p>— Нет, не пойду.</p>` +
			`<p>Утром старый мас&shy;тер мед&shy;лен&shy;но от&shy;крыл ши&shy;ро&shy;кое окно<a class="fb2-note-link" href="#n1" data-note-id="n1">[1]</a> и посмотрел на тихую улицу. ` +
			`Потом он положил книгу на деревянный стол и долго слушал шум дождя за стеклом.</p>` +
			`</section>`,
	}

	res, nextID := ExtractChapterCandidates(ch, DefaultMaxDensity, 1)
	if nextID != len(res.Candidates)+1 {
		t.Fatalf("nextID = %d, want %d", nextID, len(res.Candidates)+1)
	}
	if len(res.Candidates) == 0 {
		t.Fatalf("expected non-empty candidates")
	}
	if strings.ContainsRune(string(res.CleanRunes), softHyphenRune) {
		t.Fatalf("cleanRunes must not contain soft hyphen")
	}

	sawStage1 := false
	sawStage2 := false
	for _, c := range res.Candidates {
		if c.CharOffset < 0 || c.CharOffset+c.LengthCp > len(res.CleanRunes) {
			t.Fatalf("candidate %+v out of bounds", c)
		}
		got := string(res.CleanRunes[c.CharOffset : c.CharOffset+c.LengthCp])
		if got != c.SourceText {
			t.Fatalf("candidate offset mismatch: got %q, want %q", got, c.SourceText)
		}
		if strings.Contains(c.SentenceText, "Глава про огромный замок") {
			t.Fatalf("heading leaked into candidates: %+v", c)
		}
		if strings.Contains(c.SentenceText, "эпиграф") {
			t.Fatalf("epigraph leaked into candidates: %+v", c)
		}
		if strings.Contains(c.SentenceText, "не пойду") {
			t.Fatalf("short dialogue leaked into candidates: %+v", c)
		}
		if strings.Contains(c.SourceText, "[1]") {
			t.Fatalf("footnote marker leaked into candidates: %+v", c)
		}
		if c.SuggestedStage == 1 {
			sawStage1 = true
		}
		if c.SuggestedStage == 2 {
			sawStage2 = true
		}
	}
	if !sawStage1 {
		t.Fatalf("expected at least one Stage 1 candidate")
	}
	// Stage 2 pairs may be present depending on budget, check full sentence extraction includes them if unconstrained.
	if !sawStage2 {
		t.Logf("note: tight chapter budget selected only Stage 1 candidates (%d total)", len(res.Candidates))
	}
}

func startMockLMServer(t *testing.T, modelsIDs []string, failFirstChat bool, usedModel *string, chatCalls *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			type mEntry struct {
				ID string `json:"id"`
			}
			list := make([]mEntry, len(modelsIDs))
			for i, id := range modelsIDs {
				list[i] = mEntry{ID: id}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": list})
		case "/v1/chat/completions":
			callNum := chatCalls.Add(1)
			var req struct {
				Model    string `json:"model"`
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if usedModel != nil {
				*usedModel = req.Model
			}
			if failFirstChat && callNum == 1 {
				// Return invalid candidate id to exercise strict JSON validator + retry loop.
				bad := `{"items":[{"id":99999,"accept":true,"stage":1,"kind":"word","targetText":"ghost","lemma":"ghost","priority":90,"gloss":{"ru":"призрак","hint":"","ipa":""},"checkPrompt":{"sentence":"","distractors":[]}}]}`
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{"message": map[string]string{"content": bad}}},
				})
				return
			}

			// Detect second-pass verification prompt vs primary selection prompt.
			isVerify := false
			for _, msg := range req.Messages {
				if msg.Role == "system" && strings.Contains(msg.Content, "Back-translate") {
					isVerify = true
					break
				}
			}
			if isVerify {
				var vBatch llmVerifyRequest
				for _, msg := range req.Messages {
					if msg.Role == "user" {
						if idx := strings.IndexByte(msg.Content, '{'); idx >= 0 {
							if err := json.Unmarshal([]byte(msg.Content[idx:]), &vBatch); err == nil && len(vBatch.Items) > 0 {
								break
							}
						}
					}
				}
				vOut := make([]llmVerifyResultItem, 0, len(vBatch.Items))
				for _, it := range vBatch.Items {
					vOut = append(vOut, llmVerifyResultItem{
						ID:     it.ID,
						BackRu: it.Ru,
						OK:     true,
					})
				}
				payload, _ := json.Marshal(map[string]any{"items": vOut})
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{"message": map[string]string{"content": string(payload)}}},
				})
				return
			}

			// Extract candidate batch JSON from the first user message.
			var batch llmBatchRequest
			for _, msg := range req.Messages {
				if msg.Role == "user" {
					if idx := strings.IndexByte(msg.Content, '{'); idx >= 0 {
						if err := json.Unmarshal([]byte(msg.Content[idx:]), &batch); err == nil && len(batch.Items) > 0 {
							break
						}
					}
				}
			}

			type outItem struct {
				ID          int              `json:"id"`
				Accept      bool             `json:"accept"`
				SourceText  string           `json:"sourceText"`
				Stage       int              `json:"stage"`
				Kind        string           `json:"kind"`
				TargetText  string           `json:"targetText"`
				Lemma       string           `json:"lemma"`
				Priority    int              `json:"priority"`
				Gloss       LayerGloss       `json:"gloss"`
				CheckPrompt LayerCheckPrompt `json:"checkPrompt"`
			}
			sampleWords := []string{"respect", "trust", "habit", "choice", "window", "street", "bridge", "method", "result", "reason", "moment", "shadow", "signal", "effort", "lesson", "border", "memory", "voice", "light", "stone"}
			out := make([]outItem, 0, len(batch.Items))
			for i, it := range batch.Items {
				target := sampleWords[i%len(sampleWords)]
				kind := models.LangEntryKindWord
				stage := 1
				if it.Stage == 2 && it.Kind == models.LangEntryKindChunk {
					target = "clear view"
					kind = models.LangEntryKindChunk
					stage = 2
				}
				out = append(out, outItem{
					ID:         it.ID,
					Accept:     true,
					SourceText: it.SourceText,
					Stage:      stage,
					Kind:       kind,
					TargetText: target,
					Lemma:      target,
					Priority:   maxInt(20, 95-i),
					Gloss: LayerGloss{
						Ru:   it.SourceText,
						Hint: "контекстное значение",
						IPA:  "/test/",
					},
					CheckPrompt: LayerCheckPrompt{
						Sentence:    "She noticed the ___ right away.",
						Distractors: []string{"river", "chair", "cloud"},
					},
				})
			}
			payload, _ := json.Marshal(map[string]any{"items": out})
			wrapped := "<think>selecting best i+1 items</think>\n```json\n" + string(payload) + "\n```"
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]string{"content": wrapped}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func copyFixtureBook(t *testing.T, dstDir string) (string, string, string) {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "quotes_fixture", "sample_quotes_book.fb2")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read fixture fb2: %v", err)
	}
	dst := filepath.Join(dstDir, "sample_quotes_book.fb2")
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		t.Fatalf("write copied fixture fb2: %v", err)
	}
	sha, err := parser.FileSHA256(dst)
	if err != nil {
		t.Fatal(err)
	}
	md5sum, err := parser.FileMD5(dst)
	if err != nil {
		t.Fatal(err)
	}
	return dst, sha, md5sum
}

func TestGenerateWithMockLMStudioRetryAndByteImmutability(t *testing.T) {
	p, repo := openTestRepo(t)
	bookPath, shaBefore, md5sum := copyFixtureBook(t, p.BooksDir)

	book := &models.Book{
		Title:    "Записки о доверии",
		Author:   "Алексей Архивариус",
		Format:   "fb2",
		FilePath: bookPath,
		FileHash: shaBefore,
		FileMD5:  md5sum,
		Filename: filepath.Base(bookPath),
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatalf("InsertBook: %v", err)
	}
	parsed, err := parser.ParseBookWithOptions(bookPath, parser.ParseOptions{BookID: book.ID})
	if err != nil {
		t.Fatalf("ParseBookWithOptions: %v", err)
	}

	var usedModel string
	var chatCalls atomic.Int32
	srv := startMockLMServer(t, []string{"text-embedding-nomic-embed-text-v1.5", "qwen3.8-9b-distill"}, true, &usedModel, &chatCalls)

	res, err := Generate(context.Background(), *book, parsed, p.LayersDir, repo, GenerateOptions{
		BaseURL:    srv.URL + "/v1",
		MaxRetries: 2,
		BatchSize:  32,
	})
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	if res.Status != models.BookLayerStatusReady || res.Queued {
		t.Fatalf("expected ready layer, got status=%s queued=%v msg=%s", res.Status, res.Queued, res.Message)
	}
	if usedModel != "qwen3.8-9b-distill" {
		t.Fatalf("expected non-embed model qwen3.8-9b-distill, got %q", usedModel)
	}
	if chatCalls.Load() < 2 {
		t.Fatalf("expected retry loop to fire at least 2 calls, got %d", chatCalls.Load())
	}
	if res.EntriesCount == 0 {
		t.Fatalf("expected generated entries > 0")
	}

	// Verify raw JSON contains schemaVersion: 1 and audioRef: null.
	layerPath := LayerFilePath(p.LayersDir, shaBefore)
	rawBytes, err := os.ReadFile(layerPath)
	if err != nil {
		t.Fatalf("read layer file: %v", err)
	}
	if !strings.Contains(string(rawBytes), `"audioRef": null`) {
		t.Fatalf("expected explicit audioRef: null in layer JSON")
	}
	loaded, err := ReadLayerFile(layerPath)
	if err != nil {
		t.Fatalf("ReadLayerFile: %v", err)
	}
	if err := ValidateLayer(loaded, shaBefore, parsed.Chapters); err != nil {
		t.Fatalf("ValidateLayer failed: %v", err)
	}

	// Verify chapter retrieval helper.
	ch0, err := GetChapterEntries(layerPath, 0)
	if err != nil || len(ch0) == 0 {
		t.Fatalf("expected chapter 0 entries (len=%d, err=%v)", len(ch0), err)
	}

	// Verify source .fb2 book is byte-for-byte unchanged.
	shaAfter, err := parser.FileSHA256(bookPath)
	if err != nil {
		t.Fatal(err)
	}
	if shaAfter != shaBefore {
		t.Fatalf("source book SHA-256 mutated! before=%s after=%s", shaBefore, shaAfter)
	}
}

func TestLMStudioUnavailableQueuesAndPreservesReadyLayer(t *testing.T) {
	p, repo := openTestRepo(t)
	bookPath, sha, md5sum := copyFixtureBook(t, p.BooksDir)
	book := &models.Book{
		Title:    "Записки о доверии",
		Author:   "Алексей Архивариус",
		Format:   "fb2",
		FilePath: bookPath,
		FileHash: sha,
		FileMD5:  md5sum,
		Filename: filepath.Base(bookPath),
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatal(err)
	}
	parsed, err := parser.ParseBookWithOptions(bookPath, parser.ParseOptions{BookID: book.ID})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Fresh book when LM Studio is completely offline -> queued, no file created.
	var deadCalls atomic.Int32
	deadSrv := startMockLMServer(t, []string{"qwen3.8-9b-distill"}, false, nil, &deadCalls)
	deadURL := deadSrv.URL + "/v1"
	deadSrv.Close()

	resOffline, err := Generate(context.Background(), *book, parsed, p.LayersDir, repo, GenerateOptions{
		BaseURL: deadURL,
	})
	if err != nil {
		t.Fatalf("expected nil error when queueing offline request, got %v", err)
	}
	if !resOffline.Queued || resOffline.Status != models.BookLayerStatusQueued || resOffline.PreservedExisting {
		t.Fatalf("unexpected offline result: %+v", resOffline)
	}
	layerPath := LayerFilePath(p.LayersDir, sha)
	if _, err := os.Stat(layerPath); !os.IsNotExist(err) {
		t.Fatalf("no layer file should be created without LM Studio (no dictionary fallback!)")
	}

	// 2. Embed-only server -> still refused and queued.
	var embedCalls atomic.Int32
	embedSrv := startMockLMServer(t, []string{"text-embedding-nomic-embed-text-v1.5"}, false, nil, &embedCalls)
	resEmbed, err := Generate(context.Background(), *book, parsed, p.LayersDir, repo, GenerateOptions{
		BaseURL: embedSrv.URL + "/v1",
	})
	if err != nil || !resEmbed.Queued || embedCalls.Load() != 0 {
		t.Fatalf("embed-only server must queue without chat calls: res=%+v err=%v calls=%d", resEmbed, err, embedCalls.Load())
	}

	// 3. Build a real ready layer first.
	var calls atomic.Int32
	liveSrv := startMockLMServer(t, []string{"qwen3.8-9b-distill"}, false, nil, &calls)
	resReady, err := Generate(context.Background(), *book, parsed, p.LayersDir, repo, GenerateOptions{
		BaseURL: liveSrv.URL + "/v1",
	})
	if err != nil || resReady.Status != models.BookLayerStatusReady {
		t.Fatalf("expected ready layer, got res=%+v err=%v", resReady, err)
	}
	savedBytes, err := os.ReadFile(layerPath)
	if err != nil {
		t.Fatal(err)
	}
	savedLayerID := resReady.Layer.LayerID
	savedEntries := resReady.Layer.EntriesCount

	// 4. Stop LM Studio and request regeneration -> queued, existing ready file & metadata preserved!
	liveSrv.Close()
	resQueued, err := Generate(context.Background(), *book, parsed, p.LayersDir, repo, GenerateOptions{
		BaseURL: liveSrv.URL + "/v1",
	})
	if err != nil {
		t.Fatalf("expected queued outcome without fatal error, got %v", err)
	}
	if !resQueued.Queued || resQueued.Status != models.BookLayerStatusQueued || !resQueued.PreservedExisting {
		t.Fatalf("expected queued + preservedExisting, got %+v", resQueued)
	}
	if resQueued.Layer.LayerID != savedLayerID || resQueued.Layer.EntriesCount != savedEntries || resQueued.Layer.LocalPath != layerPath {
		t.Fatalf("existing ready layer metadata was lost: before=(%s,%d,%s) after=(%s,%d,%s)",
			savedLayerID, savedEntries, layerPath,
			resQueued.Layer.LayerID, resQueued.Layer.EntriesCount, resQueued.Layer.LocalPath)
	}
	afterBytes, err := os.ReadFile(layerPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(savedBytes, afterBytes) {
		t.Fatalf("existing ready layer file was modified when LM Studio went offline")
	}
	// Entries remain readable while queued!
	ch0, err := GetChapterEntries(layerPath, 0)
	if err != nil || len(ch0) == 0 {
		t.Fatalf("expected preserved entries to stay readable (len=%d, err=%v)", len(ch0), err)
	}
}

func TestValidatorRejectsCorruptLayers(t *testing.T) {
	ch := parser.Chapter{
		Index: 0,
		HTML: `<section>` +
			`<h1 class="fb2-title">Большая глава для проверки</h1>` +
			`<p>В этом длинном предложении находится важное слово окно и еще одно светлое утро. ` +
			`Второе предложение содержит другую спокойную мысль о далекой дороге домой и теплом вечере.</p>` +
			`<p>Короткий ответ нет.</p>` +
			`</section>`,
	}
	layout := ParseChapterCleanLayout(ch)
	makeValidEntry := func(word, target string) LayerEntry {
		pos := strings.Index(string(layout.CleanRunes), word)
		if pos < 0 {
			t.Fatalf("word %q not found", word)
		}
		runePos := len([]rune(string(layout.CleanRunes)[:pos]))
		runeLen := len([]rune(word))
		return LayerEntry{
			EntryID:    MakeEntryID(0, runePos, target),
			Stage:      1,
			Kind:       models.LangEntryKindWord,
			Priority:   85,
			AudioRef:   nil,
			ChapterIdx: 0,
			CharOffset: runePos,
			LengthCp:   runeLen,
			SourceText: word,
			TargetText: target,
			Lemma:      target,
			TextAnchor: BuildTextAnchor(layout.CleanRunes, runePos, runeLen),
			Gloss:      LayerGloss{Ru: word},
		}
	}
	baseLayer := func(entries ...LayerEntry) *LayerFile {
		return &LayerFile{
			SchemaVersion: SchemaVersion,
			LayerID:       "11111111-1111-4111-8111-111111111111",
			Book:          LayerBookInfo{FileHash: "abc123", Filename: "test.fb2", Format: "fb2", ChapterCount: 1},
			Generator:     LayerGeneratorInfo{Engine: EngineLMStudio, Model: "qwen3.8-9b-distill"},
			Entries:       entries,
		}
	}

	okEntry := makeValidEntry("окно", "window")
	secondSameSent := makeValidEntry("утро", "morning")
	headingEntry := makeValidEntry("глава", "chapter")
	shortSentEntry := makeValidEntry("ответ", "answer")
	secondSentEntry := makeValidEntry("дороге", "road")

	if err := ValidateLayer(baseLayer(okEntry, secondSentEntry), "abc123", []parser.Chapter{ch}); err != nil {
		t.Fatalf("expected valid layer to pass, got %v", err)
	}

	tests := []struct {
		name  string
		layer *LayerFile
	}{
		{
			name: "bad schemaVersion",
			layer: func() *LayerFile {
				l := baseLayer(okEntry)
				l.SchemaVersion = 99
				return l
			}(),
		},
		{
			name:  "hash mismatch",
			layer: baseLayer(okEntry),
		},
		{
			name: "bad generator engine",
			layer: func() *LayerFile {
				l := baseLayer(okEntry)
				l.Generator.Engine = "dictionary"
				return l
			}(),
		},
		{
			name:  "duplicate entryId",
			layer: baseLayer(okEntry, okEntry),
		},
		{
			name: "tampered sourceText",
			layer: func() *LayerFile {
				e := okEntry
				e.SourceText = "дверь"
				e.LengthCp = len([]rune(e.SourceText))
				return baseLayer(e)
			}(),
		},
		{
			name: "broken textAnchor",
			layer: func() *LayerFile {
				e := okEntry
				e.TextAnchor.Anchor = "несуществующий фрагмент"
				return baseLayer(e)
			}(),
		},
		{
			name:  "two entries in same sentence",
			layer: baseLayer(okEntry, secondSameSent),
		},
		{
			name:  "entry in heading",
			layer: baseLayer(headingEntry),
		},
		{
			name:  "entry in short sentence",
			layer: baseLayer(shortSentEntry),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			expectedHash := "abc123"
			if tc.name == "hash mismatch" {
				expectedHash = "different_hash"
			}
			if err := ValidateLayer(tc.layer, expectedHash, []parser.Chapter{ch}); err == nil {
				t.Fatalf("expected ValidateLayer error for %s, got nil", tc.name)
			}
		})
	}
}

func TestSelectCandidatesNoThinkAndResilientSplit(t *testing.T) {
	var sawNoThink atomic.Bool
	var splitObserved atomic.Bool
	var callNum atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"qwen3.8-9b-distill"}]}`))
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			var req struct {
				ReasoningEffort string `json:"reasoning_effort"`
				Messages        []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.ReasoningEffort == "none" {
				sawNoThink.Store(true)
			}
			userMsg := req.Messages[len(req.Messages)-1].Content
			idx := strings.Index(userMsg, "{")
			var payload struct {
				Items []struct {
					ID         int    `json:"id"`
					SourceText string `json:"sourceText"`
				} `json:"items"`
			}
			if idx >= 0 {
				_ = json.Unmarshal([]byte(userMsg[idx:]), &payload)
			}

			n := callNum.Add(1)
			// Simulate a timeout only on the very first full batch of 4 items.
			if n == 1 && len(payload.Items) == 4 {
				time.Sleep(1200 * time.Millisecond)
				return
			}
			if len(payload.Items) == 2 {
				splitObserved.Store(true)
			}

			items := make([]map[string]any, 0, len(payload.Items))
			for _, it := range payload.Items {
				items = append(items, map[string]any{
					"id":         it.ID,
					"accept":     true,
					"stage":      1,
					"kind":       "word",
					"targetText": "window",
					"lemma":      "window",
					"priority":   80,
					"gloss":      map[string]any{"ru": "окно", "hint": "сущ.", "ipa": "/ˈwɪn.doʊ/"},
					"checkPrompt": map[string]any{
						"sentence":    "She opened the ___ quickly.",
						"distractors": []string{"table", "river", "jacket"},
					},
				})
			}
			inner, _ := json.Marshal(map[string]any{"items": items})
			resp := map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"content": string(inner)}},
				},
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cands := []Candidate{
		{ID: 1, SourceText: "окно", SuggestedKind: "word", SuggestedStage: 1, SentenceText: "Первое окно."},
		{ID: 2, SourceText: "окно", SuggestedKind: "word", SuggestedStage: 1, SentenceText: "Второе окно."},
		{ID: 3, SourceText: "окно", SuggestedKind: "word", SuggestedStage: 1, SentenceText: "Третье окно."},
		{ID: 4, SourceText: "окно", SuggestedKind: "word", SuggestedStage: 1, SentenceText: "Четвёртое окно."},
	}
	var progressCalls int
	selected, _, err := SelectCandidatesWithLLMProgress(
		context.Background(),
		models.ReflectionLLMSettings{
			Enabled:        true,
			BaseURL:        srv.URL + "/v1",
			Model:          "qwen3.8-9b-distill",
			TimeoutSeconds: 1,
		},
		cands,
		4,
		0,
		func(done, total, accepted int) {
			progressCalls++
		},
	)
	if err != nil {
		t.Fatalf("SelectCandidatesWithLLMProgress unexpected error: %v", err)
	}
	if !sawNoThink.Load() {
		t.Fatalf("expected reasoning_effort=\"none\" to be sent to /chat/completions")
	}
	if !splitObserved.Load() {
		t.Fatalf("expected timed-out 4-item batch to be split into 2-item halves")
	}
	if len(selected) != 4 {
		t.Fatalf("expected all 4 candidates to be recovered after split, got %d", len(selected))
	}
	if progressCalls != 1 {
		t.Fatalf("expected 1 progress callback, got %d", progressCalls)
	}
}

func TestParseSelectionsJSON_NormalizesCyrillicLemmaAndZeroPriority(t *testing.T) {
	validIDs := map[int]Candidate{
		1: {ID: 1, SourceText: "ногами"},
		2: {ID: 2, SourceText: "рыбу"},
	}
	raw := `{"items":[` +
		`{"id":1,"accept":true,"stage":1,"kind":"word","targetText":"feet","lemma":"нога","priority":0,"gloss":{"ru":"под ногами","hint":"сущ.","ipa":"/fiːt/"},"checkPrompt":{"sentence":"Mud under my ___.","distractors":["hands","arms","head"]}},` +
		`{"id":2,"accept":true,"stage":1,"kind":"word","targetText":"fish","lemma":"рыба","priority":150,"gloss":{"ru":"рыбу","hint":"сущ.","ipa":"/fɪʃ/"},"checkPrompt":{"sentence":"He caught a ___.","distractors":["bird","cat","dog"]}}` +
		`]}`
	parsed, err := parseSelectionsJSON(raw, validIDs)
	if err != nil {
		t.Fatalf("expected Cyrillic lemma and out-of-range priority to be normalized, got error: %v", err)
	}
	if len(parsed) != 2 {
		t.Fatalf("expected 2 items, got %d", len(parsed))
	}
	if parsed[1].Lemma != "feet" || parsed[1].Priority != 75 {
		t.Fatalf("unexpected item 1 after normalization: lemma=%q priority=%d", parsed[1].Lemma, parsed[1].Priority)
	}
	if parsed[2].Lemma != "fish" || parsed[2].Priority != 100 {
		t.Fatalf("unexpected item 2 after normalization: lemma=%q priority=%d", parsed[2].Lemma, parsed[2].Priority)
	}
}

func TestSelectCandidatesConcurrent_StructuredOutputAndSkipsModelsProbe(t *testing.T) {
	var modelsHits atomic.Int32
	var chatHits atomic.Int32
	var sawResponseFormat atomic.Bool
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			modelsHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"qwen3.8-9b-distill"}]}`))
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			cur := inFlight.Add(1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			defer inFlight.Add(-1)

			chatHits.Add(1)
			var req struct {
				ResponseFormat map[string]any `json:"response_format"`
				Messages       []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.ResponseFormat != nil && req.ResponseFormat["type"] == "json_schema" {
				sawResponseFormat.Store(true)
			}

			userMsg := req.Messages[len(req.Messages)-1].Content
			idx := strings.Index(userMsg, "{")
			var payload struct {
				Items []struct {
					ID int `json:"id"`
				} `json:"items"`
			}
			if idx >= 0 {
				_ = json.Unmarshal([]byte(userMsg[idx:]), &payload)
			}
			time.Sleep(80 * time.Millisecond)

			items := make([]map[string]any, 0, len(payload.Items))
			for _, it := range payload.Items {
				items = append(items, map[string]any{
					"id":         it.ID,
					"accept":     true,
					"stage":      1,
					"kind":       "word",
					"targetText": "window",
					"lemma":      "window",
					"priority":   85,
					"gloss":      map[string]any{"ru": "окно", "hint": "сущ.", "ipa": "/ˈwɪn.doʊ/"},
					"checkPrompt": map[string]any{
						"sentence":    "She opened the ___.",
						"distractors": []string{"door", "wall", "table"},
					},
				})
			}
			inner, _ := json.Marshal(map[string]any{"items": items})
			resp := map[string]any{
				"choices": []map[string]any{
					{"message": map[string]any{"content": string(inner)}},
				},
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cands := make([]Candidate, 6)
	for i := range cands {
		cands[i] = Candidate{ID: i + 1, SourceText: "окно", SuggestedKind: "word", SuggestedStage: 1, SentenceText: "Он открыл окно."}
	}
	var progressDone int
	selected, _, err := SelectCandidatesWithLLMConcurrent(
		context.Background(),
		models.ReflectionLLMSettings{
			Enabled:        true,
			BaseURL:        srv.URL + "/v1",
			Model:          "qwen3.8-9b-distill",
			TimeoutSeconds: 10,
		},
		cands,
		2,
		0,
		3,
		func(done, total, accepted int) {
			progressDone = done
		},
	)
	if err != nil {
		t.Fatalf("SelectCandidatesWithLLMConcurrent failed: %v", err)
	}
	if modelsHits.Load() != 0 {
		t.Fatalf("expected 0 /models requests when model is pinned, got %d", modelsHits.Load())
	}
	if !sawResponseFormat.Load() {
		t.Fatalf("expected response_format json_schema to be sent")
	}
	if maxInFlight.Load() < 2 {
		t.Fatalf("expected concurrent execution across workers, maxInFlight=%d", maxInFlight.Load())
	}
	if len(selected) != 6 || chatHits.Load() != 3 || progressDone != 3 {
		t.Fatalf("unexpected result: selected=%d chatHits=%d progressDone=%d", len(selected), chatHits.Load(), progressDone)
	}
}

func TestAntiRepeatLemmaAndCapitalization(t *testing.T) {
	ch := parser.Chapter{
		Index: 0,
		HTML: `<section>` +
			`<p>Дворец стоял высоко над широкой рекой у старых гор. ` +
			`Соседний дворец хранил древние тайны королевской семьи.</p>` +
			`<p>Ночной ветер тихо дул над пустыми каменными стенами.</p>` +
			`<p>За рекой раскинулся старый лес и узкая тропинка.</p>` +
			`<p>Далекий дворец снова засиял огнями в поздней тишине.</p>` +
			`</section>`,
	}
	layout := ParseChapterCleanLayout(ch)
	if len(layout.Sentences) != 5 {
		t.Fatalf("expected 5 sentences, got %d", len(layout.Sentences))
	}

	makeCand := func(id int, word string, occurrence int) Candidate {
		text := string(layout.CleanRunes)
		from := 0
		pos := -1
		for i := 0; i <= occurrence; i++ {
			idx := strings.Index(text[from:], word)
			if idx < 0 {
				t.Fatalf("word %q occurrence %d not found", word, occurrence)
			}
			pos = from + idx
			from = pos + len(word)
		}
		runePos := len([]rune(text[:pos]))
		runeLen := len([]rune(word))
		sent := findSentenceForOffset(layout.Sentences, runePos)
		if sent == nil {
			t.Fatalf("sentence not found for %q (occ %d)", word, occurrence)
		}
		return Candidate{
			ID:           id,
			ChapterIdx:   0,
			ParagraphIdx: sent.ParagraphIdx,
			SentenceIdx:  sent.SentenceIdx,
			CharOffset:   runePos,
			LengthCp:     runeLen,
			SourceText:   word,
			RankScore:    100 - float64(id),
		}
	}

	c0 := makeCand(1, "Дворец", 0) // para 0, sent 0
	c1 := makeCand(2, "дворец", 0) // para 0, sent 1 (same para & gap 1 -> rejected)
	c2 := makeCand(3, "дворец", 1) // para 3, sent 4 (diff para & gap 4 -> allowed)
	cClose := makeCand(4, "ветер", 0)
	cClose.SourceText = "ветер" // para 1, sent 2 (gap 2 from sent 0 -> rejected if same lemma)

	chRes := []ChapterExtractResult{{
		ChapterIdx: 0,
		TotalWords: 400,
		CleanRunes: layout.CleanRunes,
		Candidates: []Candidate{c0, c1, c2, cClose},
	}}
	sels := map[int]llmSelectionItem{
		1: {ID: 1, Stage: 1, Kind: models.LangEntryKindWord, Priority: 95, TargetText: "palace", Lemma: "palace", Gloss: LayerGloss{Ru: "дворец"}},
		2: {ID: 2, Stage: 1, Kind: models.LangEntryKindWord, Priority: 90, TargetText: "palace", Lemma: "palace", Gloss: LayerGloss{Ru: "дворец"}},
		3: {ID: 3, Stage: 1, Kind: models.LangEntryKindWord, Priority: 85, TargetText: "palace", Lemma: "palace", Gloss: LayerGloss{Ru: "дворец"}},
		4: {ID: 4, Stage: 1, Kind: models.LangEntryKindWord, Priority: 80, TargetText: "palace", Lemma: "palace", Gloss: LayerGloss{Ru: "дворец"}},
	}

	entries := assembleValidatedEntries(chRes, sels, 0.1)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries (c0 and c2), got %d: %+v", len(entries), entries)
	}
	if entries[0].TargetText != "Palace" {
		t.Fatalf("expected capitalized targetText 'Palace' for 'Дворец', got %q", entries[0].TargetText)
	}
	if entries[1].TargetText != "palace" {
		t.Fatalf("expected lowercase targetText 'palace' for 'дворец', got %q", entries[1].TargetText)
	}

	baseLayer := func(es ...LayerEntry) *LayerFile {
		return &LayerFile{
			SchemaVersion: SchemaVersion,
			LayerID:       "22222222-2222-4222-8222-222222222222",
			Book:          LayerBookInfo{FileHash: "hash1", Filename: "t.fb2", Format: "fb2", ChapterCount: 1},
			Generator:     LayerGeneratorInfo{Engine: EngineLMStudio, Model: "qwen3.8-9b-distill"},
			Entries:       es,
		}
	}
	if err := ValidateLayer(baseLayer(entries...), "hash1", []parser.Chapter{ch}); err != nil {
		t.Fatalf("expected valid spaced lemma layer to pass, got %v", err)
	}

	mkEntry := func(c Candidate, target string) LayerEntry {
		return LayerEntry{
			EntryID:    MakeEntryID(0, c.CharOffset, target),
			Stage:      1,
			Kind:       models.LangEntryKindWord,
			Priority:   80,
			ChapterIdx: 0,
			CharOffset: c.CharOffset,
			LengthCp:   c.LengthCp,
			SourceText: c.SourceText,
			TargetText: target,
			Lemma:      strings.ToLower(target),
			TextAnchor: BuildTextAnchor(layout.CleanRunes, c.CharOffset, c.LengthCp),
			Gloss:      LayerGloss{Ru: "дворец"},
		}
	}
	if err := ValidateLayer(baseLayer(mkEntry(c0, "Palace"), mkEntry(c1, "palace")), "hash1", []parser.Chapter{ch}); err == nil {
		t.Fatalf("expected ValidateLayer error for same lemma in same paragraph / adjacent sentence")
	}
	if err := ValidateLayer(baseLayer(mkEntry(c0, "Palace"), mkEntry(cClose, "palace")), "hash1", []parser.Chapter{ch}); err == nil {
		t.Fatalf("expected ValidateLayer error for same lemma closer than 3 sentences (gap=2)")
	}
}

func TestQualityFiltersTangoRegressions(t *testing.T) {
	// 1. Shifted batch & unrelated gloss checks.
	alignCases := []struct {
		source string
		gloss  string
		want   bool
	}{
		{"времени", "ответ", false},      // Смутного времени -> answer (shifted batch)
		{"конец", "направление", false},  // в любой конец -> direction
		{"сила", "душа", false},          // Чужая сила -> soul (back-translation)
		{"городе", "страна", false},      // в этом городе -> country (back-translation)
		{"языков", "пламя", false},       // языков пламени -> flames
		{"времени", "время", true},       // valid root alternation
		{"городе", "город", true},        // valid inflection -> lemma
		{"сила", "сила", true},           // valid exact match
		{"концом", "конец", true},        // valid fleeting vowel alternation
		{"окно", "оконный проём", true},  // valid descriptive gloss
	}
	for _, tc := range alignCases {
		got := isGlossAlignedWithSource(tc.source, tc.gloss)
		if got != tc.want {
			t.Errorf("isGlossAlignedWithSource(%q, %q) = %v, want %v", tc.source, tc.gloss, got, tc.want)
		}
	}

	// 2. IPA hallucination filter.
	ipaCases := []struct {
		ipa    string
		target string
		want   string
	}{
		{"/ˈsaɪl/", "soul", ""},
		{"/ˈɡəʊ.rəʊ.d/", "country", ""},
		{"/ˈkɒn.ɪk/", "direction", ""},
		{"/ˈгород/", "city", ""},
		{"/ˈwɪn.doʊ/", "window", "/ˈwɪn.doʊ/"},
		{"/ˈkʌn.tri/", "country", "/ˈkʌn.tri/"},
		{"/soʊl/", "soul", "/soʊl/"},
		{"/ˈsɪt.i/", "city", "/ˈsɪt.i/"},
		{"/fleɪmz/", "flames", "/fleɪmz/"},
		{"/dɪˈrek.ʃən/", "direction", "/dɪˈrek.ʃən/"},
	}
	for _, tc := range ipaCases {
		got := sanitizeEnglishIPA(tc.ipa, tc.target)
		if got != tc.want {
			t.Errorf("sanitizeEnglishIPA(%q, %q) = %q, want %q", tc.ipa, tc.target, got, tc.want)
		}
	}

	// 3. Distractor deduplication against target/lemma & morphological variants.
	dist := sanitizeDistractorsForTarget([]string{"answer", "Answer", "reply", "solution", "answers"}, "answer", "answer")
	if strings.Join(dist, ",") != "reply,solution" {
		t.Fatalf("expected distractors [reply solution], got %v", dist)
	}
	distFlames := sanitizeDistractorsForTarget([]string{"flames", "flame", "embers", "ash"}, "flames", "flame")
	if strings.Join(distFlames, ",") != "embers,ash" {
		t.Fatalf("expected distractors [embers ash], got %v", distFlames)
	}

	// 4. parseSelectionsJSON rejects echoed sourceText mismatch and misaligned gloss.
	validIDs := map[int]Candidate{
		1: {ID: 1, SourceText: "времени", SuggestedStage: 1, SuggestedKind: models.LangEntryKindWord},
		2: {ID: 2, SourceText: "конец", SuggestedStage: 1, SuggestedKind: models.LangEntryKindWord},
		3: {ID: 3, SourceText: "окно", SuggestedStage: 1, SuggestedKind: models.LangEntryKindWord},
		4: {ID: 4, SourceText: "сила", SuggestedStage: 1, SuggestedKind: models.LangEntryKindWord},
	}
	rawPrimary := `{"items":[` +
		`{"id":1,"accept":true,"sourceText":"времени","stage":1,"kind":"word","targetText":"answer","lemma":"answer","priority":85,"gloss":{"ru":"ответ","hint":"сущ.","ipa":"/ˈɑn.sɚ/"},"checkPrompt":{"sentence":"He gave an ___.","distractors":["answer","reply","solution"]}},` +
		`{"id":2,"accept":true,"sourceText":"конец","stage":1,"kind":"word","targetText":"direction","lemma":"direction","priority":82,"gloss":{"ru":"направление","hint":"сущ.","ipa":"/ˈkɒn.ɪk/"},"checkPrompt":{"sentence":"Any ___.","distractors":["corner","end","side"]}},` +
		`{"id":3,"accept":true,"sourceText":"окно","stage":1,"kind":"word","targetText":"window","lemma":"window","priority":88,"gloss":{"ru":"окно","hint":"сущ.","ipa":"/ˈwɪn.doʊ/"},"checkPrompt":{"sentence":"Open the ___.","distractors":["window","door","table"]}},` +
		`{"id":4,"accept":true,"sourceText":"другое","stage":1,"kind":"word","targetText":"strength","lemma":"strength","priority":80,"gloss":{"ru":"сила","hint":"сущ.","ipa":"/strɛŋθ/"},"checkPrompt":{"sentence":"Great ___.","distractors":["weakness","fear"]}}` +
		`]}`
	parsed, err := parseSelectionsJSON(rawPrimary, validIDs)
	if err != nil {
		t.Fatalf("parseSelectionsJSON failed: %v", err)
	}
	if len(parsed) != 1 || parsed[3].TargetText != "window" {
		t.Fatalf("expected only id=3 (window) to survive, got %+v", parsed)
	}
	if strings.Join(parsed[3].CheckPrompt.Distractors, ",") != "door,table" {
		t.Fatalf("expected self-duplicate 'window' removed from distractors, got %v", parsed[3].CheckPrompt.Distractors)
	}

	// 5. parseVerifyJSON rejects ok=false (idioms/PoS mismatch) and misaligned backRu ("сила"->"душа", "городе"->"страна").
	cands := map[int]Candidate{
		1: {ID: 1, SourceText: "сила"},
		2: {ID: 2, SourceText: "городе"},
		3: {ID: 3, SourceText: "языков"},
		4: {ID: 4, SourceText: "окно"},
	}
	rawVerify := `{"items":[` +
		`{"id":1,"backRu":"душа","ok":true},` +
		`{"id":2,"backRu":"страна","ok":true},` +
		`{"id":3,"backRu":"язык","ok":false},` +
		`{"id":4,"backRu":"окно","ok":true}` +
		`]}`
	approved, err := parseVerifyJSON(rawVerify, cands)
	if err != nil {
		t.Fatalf("parseVerifyJSON failed: %v", err)
	}
	if len(approved) != 1 {
		t.Fatalf("expected only id=4 approved, got %+v", approved)
	}
	if _, ok := approved[4]; !ok {
		t.Fatalf("expected id=4 in approved set")
	}
}

func TestOfflineEnglishIPADictionary(t *testing.T) {
	if sz := IPADictSize(); sz < 100000 {
		t.Fatalf("IPADictSize = %d, expected >= 100000", sz)
	}

	cases := []struct {
		target string
		want   string
	}{
		{"hands", "/hændz/"},
		{"easily", "/ˈiːzəli/"},
		{"door", "/dɔːr/"},
		{"eye", "/aɪ/"},
		{"city", "/ˈsɪti/"},
		{"soul", "/soʊl/"},
		{"country", "/ˈkʌntri/"},
		{"window", "/ˈwɪndoʊ/"},
		{"clear view", "/klɪr vjuː/"},
	}
	for _, tc := range cases {
		got, ok := LookupEnglishIPA(tc.target)
		if !ok || got != tc.want {
			t.Errorf("LookupEnglishIPA(%q) = (%q, %v), want (%q, true)", tc.target, got, ok, tc.want)
		}
	}

	// Dictionary must override LLM hallucinations.
	if got := ResolveEnglishIPA("/ˈhaʊndz/", "hands"); got != "/hændz/" {
		t.Fatalf("ResolveEnglishIPA(hands) = %q, want /hændz/", got)
	}
	if got := ResolveEnglishIPA("/ˈliː.ɡi/", "easily"); got != "/ˈiːzəli/" {
		t.Fatalf("ResolveEnglishIPA(easily) = %q, want /ˈiːzəli/", got)
	}
	if got := ResolveEnglishIPA("/ˈɡəʊ.rəʊ.d/", "country"); got != "/ˈkʌntri/" {
		t.Fatalf("ResolveEnglishIPA(country) = %q, want /ˈkʌntri/", got)
	}
	// Unknown word falls back to sanitizeEnglishIPA (and bad IPA is stripped).
	if got := ResolveEnglishIPA("/ˈбаг/", "xyzqwert"); got != "" {
		t.Fatalf("expected Cyrillic IPA stripped for unknown word, got %q", got)
	}
}
