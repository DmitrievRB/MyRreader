package main

import (
	"fmt"
	"strings"

	"MyRreader/internal/langlayer"
	"MyRreader/internal/models"
	"MyRreader/internal/reflection"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// --- Stage 10B: English-in-Context sidecar layer backend methods ---

func (a *App) resolveBookLayer(bookID int64) (*models.BookLayer, error) {
	if a.repo == nil || bookID <= 0 {
		return nil, nil
	}
	if layer, err := a.repo.GetBookLayerByBookID(bookID); err != nil {
		return nil, err
	} else if layer != nil {
		return layer, nil
	}
	book, err := a.repo.GetBookByID(bookID)
	if err != nil || book == nil || strings.TrimSpace(book.FileHash) == "" {
		return nil, nil
	}
	return a.repo.GetBookLayerByFileHash(book.FileHash)
}

func (a *App) langLayerGenerateOpts() langlayer.GenerateOptions {
	cfg := models.DefaultReflectionLLMSettings()
	if a.repo != nil {
		if saved, err := a.repo.GetReflectionLLMSettings(); err == nil {
			cfg = saved
		}
	}
	timeoutSec := cfg.TimeoutSeconds
	if timeoutSec < langlayer.DefaultLangLayerTimeoutSeconds {
		timeoutSec = langlayer.DefaultLangLayerTimeoutSeconds
	}
	return langlayer.GenerateOptions{
		BaseURL:           cfg.BaseURL,
		Model:             cfg.Model,
		TimeoutSeconds:    timeoutSec,
		MaxRetries:        langlayer.DefaultMaxRetries,
		BatchSize:         langlayer.DefaultBatchSize,
		MaxDensity:        langlayer.DefaultMaxDensity,
		Concurrency:       langlayer.DefaultConcurrency,
		AutoStartLMStudio: true,
	}
}

// GenerateBookLayer builds or queues the sidecar English-in-Context layer (<file_hash>.layer.json)
// for a single local book without modifying the original book file.
func (a *App) GenerateBookLayer(bookID int64) (*langlayer.GenerateResult, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if a.paths == nil {
		return nil, fmt.Errorf("app paths not initialized")
	}
	if bookID <= 0 {
		return nil, fmt.Errorf("invalid book ID")
	}
	if !a.langMu.TryLock() {
		return nil, fmt.Errorf("генерация языкового слоя уже выполняется")
	}
	defer a.langMu.Unlock()

	book, err := a.repo.GetBookByID(bookID)
	if err != nil {
		return nil, err
	}
	if book == nil {
		return nil, fmt.Errorf("book %d not found", bookID)
	}
	cb, err := a.cache.GetOrLoad(bookID)
	if err != nil {
		return nil, err
	}

	opts := a.langLayerGenerateOpts()
	opts.OnProgress = func(doneBatches, totalBatches, accepted int) {
		if a.ctx == nil || totalBatches <= 0 {
			return
		}
		pct := (doneBatches * 100) / totalBatches
		if pct > 100 {
			pct = 100
		}
		wailsruntime.EventsEmit(a.ctx, "langlayer:progress", map[string]any{
			"bookId":       bookID,
			"doneBatches":  doneBatches,
			"totalBatches": totalBatches,
			"accepted":     accepted,
			"percent":      pct,
		})
	}
	return langlayer.Generate(a.opCtx(), *book, cb.Parsed, a.paths.LayersDir, a.repo, opts)
}

// GetBookLayerStatus returns the persisted book_layers lifecycle record for bookID, or nil if none exists.
func (a *App) GetBookLayerStatus(bookID int64) (*models.BookLayer, error) {
	return a.resolveBookLayer(bookID)
}

// GetChapterLanguageEntries loads the sidecar layer entries for a single chapter.
// When an update is queued after LM Studio went offline, any previously ready layer file is still served.
func (a *App) GetChapterLanguageEntries(bookID int64, chapterIdx int) ([]langlayer.LayerEntry, error) {
	if a.repo == nil || a.paths == nil || bookID <= 0 || chapterIdx < 0 {
		return []langlayer.LayerEntry{}, nil
	}
	layer, err := a.resolveBookLayer(bookID)
	if err != nil || layer == nil {
		return []langlayer.LayerEntry{}, err
	}
	layerPath := strings.TrimSpace(layer.LocalPath)
	if layerPath == "" && strings.TrimSpace(layer.FileHash) != "" {
		layerPath = langlayer.LayerFilePath(a.paths.LayersDir, layer.FileHash)
	}
	if layerPath == "" {
		return []langlayer.LayerEntry{}, nil
	}
	return langlayer.GetChapterEntries(layerPath, chapterIdx)
}

// RetryQueuedLayers retries all books currently in status=queued once LM Studio is available.
// If LM Studio is still unreachable, existing ready layers remain intact and items stay queued.
func (a *App) RetryQueuedLayers() ([]langlayer.GenerateResult, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if a.paths == nil {
		return nil, fmt.Errorf("app paths not initialized")
	}
	if !a.langMu.TryLock() {
		return nil, fmt.Errorf("генерация языкового слоя уже выполняется")
	}
	defer a.langMu.Unlock()

	queued, err := a.repo.ListBookLayersByStatus(models.BookLayerStatusQueued)
	if err != nil {
		return nil, err
	}
	if len(queued) == 0 {
		return []langlayer.GenerateResult{}, nil
	}

	opts := a.langLayerGenerateOpts()
	probe := reflection.EnsureLMStudioReady(a.opCtx(), opts.BaseURL, opts.Model)
	if !probe.Available || reflection.ChooseChatModel(probe.Models, opts.Model) == "" {
		results := make([]langlayer.GenerateResult, 0, len(queued))
		for i := range queued {
			l := queued[i]
			hasExisting := l.LocalPath != ""
			results = append(results, langlayer.GenerateResult{
				BookID:            l.BookID,
				Layer:             &l,
				Status:            models.BookLayerStatusQueued,
				Queued:            true,
				PreservedExisting: hasExisting,
				EntriesCount:      l.EntriesCount,
				Message:           "LM Studio по-прежнему недоступен — задача остаётся в очереди",
			})
		}
		return results, nil
	}

	_, _ = a.repo.RelinkOrphanBookLayers()
	queued, err = a.repo.ListBookLayersByStatus(models.BookLayerStatusQueued)
	if err != nil {
		return nil, err
	}

	results := make([]langlayer.GenerateResult, 0, len(queued))
	for _, layer := range queued {
		if layer.BookID <= 0 {
			l := layer
			results = append(results, langlayer.GenerateResult{
				BookID:            0,
				Layer:             &l,
				Status:            l.Status,
				Queued:            true,
				PreservedExisting: l.LocalPath != "",
				EntriesCount:      l.EntriesCount,
				Message:           "Книга для слоя ещё не найдена в локальной библиотеке",
			})
			continue
		}
		book, err := a.repo.GetBookByID(layer.BookID)
		if err != nil || book == nil {
			l := layer
			results = append(results, langlayer.GenerateResult{
				BookID:            layer.BookID,
				Layer:             &l,
				Status:            l.Status,
				Queued:            true,
				PreservedExisting: l.LocalPath != "",
				EntriesCount:      l.EntriesCount,
				Message:           "Книга не найдена в локальной библиотеке",
			})
			continue
		}
		cb, err := a.cache.GetOrLoad(book.ID)
		if err != nil {
			l := layer
			results = append(results, langlayer.GenerateResult{
				BookID:            book.ID,
				Layer:             &l,
				Status:            models.BookLayerStatusError,
				PreservedExisting: l.LocalPath != "",
				EntriesCount:      l.EntriesCount,
				Message:           err.Error(),
			})
			continue
		}
		res, genErr := langlayer.Generate(a.opCtx(), *book, cb.Parsed, a.paths.LayersDir, a.repo, opts)
		if res != nil {
			results = append(results, *res)
			if res.Queued {
				// Stop batch early if LM Studio dropped offline mid-queue.
				break
			}
		} else if genErr != nil {
			l := layer
			results = append(results, langlayer.GenerateResult{
				BookID:            book.ID,
				Layer:             &l,
				Status:            models.BookLayerStatusError,
				PreservedExisting: l.LocalPath != "",
				EntriesCount:      l.EntriesCount,
				Message:           genErr.Error(),
			})
		}
	}
	return results, nil
}

// --- Stage 10C: English-in-Context UI support, settings & vocab events ---

// ListBookLayers returns all persisted book_layers rows for library status badges.
func (a *App) ListBookLayers() ([]models.BookLayer, error) {
	if a.repo == nil {
		return []models.BookLayer{}, nil
	}
	return a.repo.ListAllBookLayers()
}

// GetLanguageSettings loads English-in-Context preferences (enabled, density, profile, check window).
func (a *App) GetLanguageSettings() (models.LanguageSettings, error) {
	if a.repo == nil {
		return models.DefaultLanguageSettings(), nil
	}
	return a.repo.GetLanguageSettings()
}

// SaveLanguageSettings persists English-in-Context preferences.
func (a *App) SaveLanguageSettings(cfg models.LanguageSettings) error {
	if a.repo == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.repo.SaveLanguageSettings(cfg)
}

// RecordVocabEvent appends a single vocabulary event (e.g. hint_used) to vocab_events
// and queues it for Google Drive sync (Stage 10E).
func (a *App) RecordVocabEvent(input models.RecordVocabEventInput) (*models.VocabWord, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if strings.TrimSpace(input.DeviceID) == "" {
		if devID, err := a.repo.GetOrCreateQuoteDeviceID("pc"); err == nil {
			input.DeviceID = devID
		}
	}
	_, word, _, err := a.repo.RecordVocabEvent(input, true)
	return word, err
}

// RecordVocabExposures records a batch of exposure events after dwellTime >= 1500 ms.
// Duplicate entries within the 24h cooldown are silently skipped by the repository.
func (a *App) RecordVocabExposures(inputs []models.RecordVocabEventInput) (int, error) {
	if a.repo == nil {
		return 0, fmt.Errorf("database not initialized")
	}
	if len(inputs) == 0 {
		return 0, nil
	}
	devID := ""
	if id, err := a.repo.GetOrCreateQuoteDeviceID("pc"); err == nil {
		devID = id
	}
	inserted := 0
	for _, input := range inputs {
		input.Type = models.VocabEventExposure
		if strings.TrimSpace(input.DeviceID) == "" {
			input.DeviceID = devID
		}
		_, _, wasInserted, err := a.repo.RecordVocabEvent(input, true)
		if err != nil {
			return inserted, err
		}
		if wasInserted {
			inserted++
		}
	}
	return inserted, nil
}
