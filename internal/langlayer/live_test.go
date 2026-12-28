package langlayer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"MyRreader/internal/models"
	"MyRreader/internal/parser"
)

func TestLiveEnsureAndGenerate(t *testing.T) {
	if os.Getenv("MYREADER_LIVE_LMSTUDIO") != "1" {
		t.Skip("set MYREADER_LIVE_LMSTUDIO=1 to run live LM Studio end-to-end test")
	}

	p, repo := openTestRepo(t)
	bookPath := filepath.Join(t.TempDir(), "live_sample.fb2")
	if err := os.WriteFile(bookPath, []byte("<FictionBook/>"), 0o644); err != nil {
		t.Fatalf("write sample book: %v", err)
	}
	bookHash, err := parser.FileSHA256(bookPath)
	if err != nil {
		t.Fatalf("FileSHA256: %v", err)
	}
	bookMD5, err := parser.FileMD5(bookPath)
	if err != nil {
		t.Fatalf("FileMD5: %v", err)
	}
	book := &models.Book{
		Title:    "Live Test Book",
		Author:   "Author",
		Filename: "live_sample.fb2",
		FilePath: bookPath,
		FileHash: bookHash,
		FileMD5:  bookMD5,
		Format:   "fb2",
	}
	if err := repo.InsertBook(book); err != nil {
		t.Fatalf("InsertBook: %v", err)
	}

	parsed := &parser.ParsedBook{
		Title:  "Live Test Book",
		Format: "fb2",
		Chapters: []parser.Chapter{
			{
				Index: 0,
				Title: "Глава 1",
				HTML: `<section>` +
					`<p>Утром старый мастер медленно открыл широкое окно и посмотрел на тихую улицу, где уже горели редкие фонари.</p>` +
					`<p>Потом он положил тяжёлую книгу на деревянный стол и долго слушал ровный шум дождя за холодным стеклом.</p>` +
					`<p>В соседней комнате тихо закипел медный чайник, наполняя маленький дом тёплым ароматом сушёных трав.</p>` +
					`<p>Мастер достал из старого ящика чистый лист бумаги, заточил карандаш и аккуратно нарисовал план новой двери.</p>` +
					`<p>За окном по мокрому камню проехала первая телега, и утро наконец вступило в свои права над сонным городом.</p>` +
					`<p>Он надел тёплое пальто, взял ключ от сарая и спустился по скрипучей лестнице в прохладный двор.</p>` +
					`</section>`,
			},
		},
	}

	res, err := Generate(context.Background(), *book, parsed, p.LayersDir, repo, GenerateOptions{
		BaseURL:           models.DefaultLMStudioURL,
		Model:             "",
		TimeoutSeconds:    DefaultLangLayerTimeoutSeconds,
		MaxRetries:        DefaultMaxRetries,
		BatchSize:         DefaultBatchSize,
		MaxDensity:        DefaultMaxDensity,
		AutoStartLMStudio: true,
	})
	if err != nil {
		t.Fatalf("Generate failed: %v (res=%+v)", err, res)
	}
	if res == nil || res.Status != models.BookLayerStatusReady {
		t.Fatalf("expected status ready, got res=%+v", res)
	}
	if res.EntriesCount <= 0 {
		t.Fatalf("expected EntriesCount > 0, got %+v", res)
	}
	layerPath := LayerFilePath(p.LayersDir, bookHash)
	lf, err := ReadLayerFile(layerPath)
	if err != nil {
		t.Fatalf("ReadLayerFile(%s): %v", layerPath, err)
	}
	t.Logf("SUCCESS: status=%s entries=%d model=%s file=%s", res.Status, res.EntriesCount, lf.Generator.Model, layerPath)
	for i, e := range lf.Entries {
		t.Logf("  entry[%d]: ch=%d %q -> %q (lemma=%q, prio=%d, ru=%q, hint=%q, ipa=%q, check=%q, dist=%v)",
			i, e.ChapterIdx, e.SourceText, e.TargetText, e.Lemma, e.Priority, e.Gloss.Ru, e.Gloss.Hint, e.Gloss.IPA, e.CheckPrompt.Sentence, e.CheckPrompt.Distractors)
	}
}
