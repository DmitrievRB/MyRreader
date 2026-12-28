package main

import (
	"fmt"
	"strings"
	"time"

	"MyRreader/internal/fsutil"
	"MyRreader/internal/models"
	"MyRreader/internal/reflection"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// GetBookmarks returns all bookmarks for a book.
func (a *App) GetBookmarks(bookID int64) ([]models.Bookmark, error) {
	if a.repo == nil {
		return []models.Bookmark{}, nil
	}
	return a.repo.ListBookmarks(bookID)
}

// AddBookmark creates a new bookmark at the specified reading position.
func (a *App) AddBookmark(bookID int64, chapterIdx int, charOffset int, progressPercent float64, textAnchor string, excerpt string, note string) (*models.Bookmark, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if chapterIdx < 0 {
		chapterIdx = 0
	}
	if charOffset < 0 {
		charOffset = 0
	}
	if progressPercent < 0 {
		progressPercent = 0
	}
	if progressPercent > 100 {
		progressPercent = 100
	}
	b := &models.Bookmark{
		BookID:          bookID,
		ChapterIdx:      chapterIdx,
		CharOffset:      charOffset,
		TextAnchor:      textAnchor,
		Excerpt:         strings.TrimSpace(excerpt),
		Note:            strings.TrimSpace(note),
		ProgressPercent: progressPercent,
	}
	if err := a.repo.AddBookmark(b); err != nil {
		return nil, err
	}
	return b, nil
}

// DeleteBookmark removes a bookmark by ID.
func (a *App) DeleteBookmark(id int64) error {
	if a.repo == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.repo.DeleteBookmark(id)
}

// CreateQuote creates a new quote or bookmark with tag validation.
func (a *App) CreateQuote(input models.CreateQuoteInput) (*models.Quote, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if input.BookID > 0 {
		if b, err := a.repo.GetBookByID(input.BookID); err == nil && b != nil {
			if strings.TrimSpace(input.BookFileMD5) == "" {
				input.BookFileMD5 = b.FileMD5
			}
			if strings.TrimSpace(input.BookFilename) == "" {
				input.BookFilename = b.Filename
			}
			if strings.TrimSpace(input.BookTitle) == "" {
				input.BookTitle = b.Title
			}
			if strings.TrimSpace(input.BookAuthor) == "" {
				input.BookAuthor = b.Author
			}
		}
	}
	return a.repo.CreateQuote(input)
}

// UpdateQuote updates a quote's role, comment, status, and tags.
func (a *App) UpdateQuote(input models.UpdateQuoteInput) (*models.Quote, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return a.repo.UpdateQuote(input)
}

// DeleteQuote soft-deletes a quote by ID and queues a tombstone for sync.
func (a *App) DeleteQuote(id int64) error {
	if a.repo == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.repo.DeleteQuote(id)
}

// ListQuotes returns quotes matching the provided filter.
func (a *App) ListQuotes(filter models.QuoteFilter) ([]models.Quote, error) {
	if a.repo == nil {
		return []models.Quote{}, nil
	}
	return a.repo.ListQuotes(filter)
}

// GetBookQuotes returns active quotes for a book matched by BookID or FileMD5 without duplicates.
func (a *App) GetBookQuotes(bookID int64) ([]models.Quote, error) {
	if a.repo == nil || bookID <= 0 {
		return []models.Quote{}, nil
	}
	byID, err := a.repo.ListQuotes(models.QuoteFilter{BookID: bookID})
	if err != nil {
		return nil, err
	}
	b, err := a.repo.GetBookByID(bookID)
	if err != nil || b == nil || strings.TrimSpace(b.FileMD5) == "" {
		return byID, nil
	}
	byMD5, err := a.repo.ListQuotes(models.QuoteFilter{BookFileMD5: b.FileMD5})
	if err != nil || len(byMD5) == 0 {
		return byID, nil
	}
	seen := make(map[string]struct{}, len(byID)+len(byMD5))
	merged := make([]models.Quote, 0, len(byID)+len(byMD5))
	for _, q := range byID {
		seen[q.UUID] = struct{}{}
		merged = append(merged, q)
	}
	for _, q := range byMD5 {
		if _, ok := seen[q.UUID]; ok {
			continue
		}
		seen[q.UUID] = struct{}{}
		merged = append(merged, q)
	}
	return merged, nil
}

// ListQuoteTags returns active tags with active quote counts.
func (a *App) ListQuoteTags() ([]models.QuoteTag, error) {
	if a.repo == nil {
		return []models.QuoteTag{}, nil
	}
	return a.repo.ListQuoteTags(false)
}

// CreateTagAnchor creates or promotes a tag anchor at the specified book position.
func (a *App) CreateTagAnchor(input models.CreateTagAnchorInput) (*models.QuoteTag, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if input.AnchorBookID > 0 && strings.TrimSpace(input.AnchorBookMD5) == "" {
		if b, err := a.repo.GetBookByID(input.AnchorBookID); err == nil && b != nil {
			input.AnchorBookMD5 = b.FileMD5
		}
	}
	return a.repo.CreateTagAnchor(input)
}

// UpdateQuoteStatus changes a quote's workflow status (inbox | processed | repository | archive) and queues sync.
func (a *App) UpdateQuoteStatus(id int64, status string) error {
	if a.repo == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.repo.UpdateQuoteStatus(id, status)
}

// ListAllBookmarks returns all bookmarks across the library (including orphan synced bookmarks).
func (a *App) ListAllBookmarks() ([]models.BookmarkItem, error) {
	if a.repo == nil {
		return []models.BookmarkItem{}, nil
	}
	return a.repo.ListAllBookmarks()
}

// UpdateBookmarkNote updates a bookmark's note and enqueues it for Google Drive sync.
func (a *App) UpdateBookmarkNote(id int64, note string) (*models.BookmarkItem, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return a.repo.UpdateBookmarkNote(id, note)
}

// ClearTagAnchor removes the anchor position from a tag without deleting the tag or linked quotes.
func (a *App) ClearTagAnchor(tagID int64) error {
	if a.repo == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.repo.ClearTagAnchor(tagID)
}

// DeleteQuoteTag soft-deletes a tag and enqueues a sync tombstone.
func (a *App) DeleteQuoteTag(tagID int64) error {
	if a.repo == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.repo.DeleteQuoteTag(tagID)
}

// ListMetaTags returns Layer 2 umbrella meta-tags with their member quote tag IDs.
func (a *App) ListMetaTags() ([]models.MetaTag, error) {
	if a.repo == nil {
		return []models.MetaTag{}, nil
	}
	return a.repo.ListMetaTags()
}

// SaveMetaTag creates or updates a Layer 2 umbrella meta-tag.
func (a *App) SaveMetaTag(input models.SaveMetaTagInput) (*models.MetaTag, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return a.repo.SaveMetaTag(input)
}

// DeleteMetaTag removes a Layer 2 umbrella meta-tag by ID.
func (a *App) DeleteMetaTag(id int64) error {
	if a.repo == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.repo.DeleteMetaTag(id)
}

// ListReflectionNotes returns Layer 2 synthesis notes, optionally filtered by status.
func (a *App) ListReflectionNotes(status string) ([]models.ReflectionNote, error) {
	if a.repo == nil {
		return []models.ReflectionNote{}, nil
	}
	return a.repo.ListReflectionNotes(status)
}

// SaveReflectionNote creates or updates a Layer 2 synthesis note.
func (a *App) SaveReflectionNote(input models.SaveReflectionNoteInput) (*models.ReflectionNote, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return a.repo.SaveReflectionNote(input)
}

// UpdateReflectionNoteStatus switches a synthesis note between repository and archive.
func (a *App) UpdateReflectionNoteStatus(id int64, status string) error {
	if a.repo == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.repo.UpdateReflectionNoteStatus(id, status)
}

// DeleteReflectionNote deletes a synthesis note by ID.
func (a *App) DeleteReflectionNote(id int64) error {
	if a.repo == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.repo.DeleteReflectionNote(id)
}

func (a *App) emitReflectionProgress(visible bool, phase string, progress int, message string) {
	if a.ctx == nil {
		return
	}
	wailsruntime.EventsEmit(a.ctx, "reflection:progress", models.ReflectionProgressEvent{
		Visible:  visible,
		Phase:    phase,
		Progress: progress,
		Message:  message,
	})
}

// GetReflectionButtonState returns the current "Осмыслить" button state (sleeping < 7 days / calling >= 7 days).
func (a *App) GetReflectionButtonState() (models.ReflectionButtonState, error) {
	if a.repo == nil {
		return models.ReflectionButtonState{
			State:         models.ReflectionStateSleeping,
			ThresholdDays: models.ReflectionThresholdDays,
			Label:         "Спит",
		}, nil
	}
	return a.repo.GetReflectionButtonState(time.Now().UnixMilli())
}

// GetReflectionLLMSettings returns the saved optional LM Studio connection configuration.
func (a *App) GetReflectionLLMSettings() (models.ReflectionLLMSettings, error) {
	if a.repo == nil {
		return models.DefaultReflectionLLMSettings(), nil
	}
	return a.repo.GetReflectionLLMSettings()
}

// SaveReflectionLLMSettings validates and saves optional LM Studio connection settings.
func (a *App) SaveReflectionLLMSettings(cfg models.ReflectionLLMSettings) (models.ReflectionLLMSettings, error) {
	if a.repo == nil {
		return models.DefaultReflectionLLMSettings(), fmt.Errorf("database not initialized")
	}
	if err := a.repo.SaveReflectionLLMSettings(cfg); err != nil {
		return cfg, err
	}
	return a.repo.GetReflectionLLMSettings()
}

// ProbeLMStudio checks an OpenAI-compatible /v1/models endpoint and lists available models.
func (a *App) ProbeLMStudio(baseURL string) (*models.LLMProbeResult, error) {
	if strings.TrimSpace(baseURL) == "" && a.repo != nil {
		if cfg, err := a.repo.GetReflectionLLMSettings(); err == nil {
			baseURL = cfg.BaseURL
		}
	}
	res := reflection.ProbeLMStudio(a.opCtx(), baseURL)
	return &res, nil
}

// GetReflectionState loads the latest reflection run, button state, LLM settings, and run history.
func (a *App) GetReflectionState() (*models.ReflectionWorkspaceData, error) {
	if a.repo == nil {
		return &models.ReflectionWorkspaceData{
			ButtonState: models.ReflectionButtonState{
				State:         models.ReflectionStateSleeping,
				ThresholdDays: models.ReflectionThresholdDays,
				Label:         "Спит",
			},
			LLMSettings: models.DefaultReflectionLLMSettings(),
			History:     []models.ReflectionRun{},
		}, nil
	}
	btnState, err := a.repo.GetReflectionButtonState(time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	llmCfg, err := a.repo.GetReflectionLLMSettings()
	if err != nil {
		llmCfg = models.DefaultReflectionLLMSettings()
	}
	latest, err := a.repo.GetLatestReflectionResult()
	if err != nil {
		return nil, err
	}
	history, err := a.repo.ListReflectionRuns(10)
	if err != nil {
		history = []models.ReflectionRun{}
	}
	return &models.ReflectionWorkspaceData{
		ButtonState: btnState,
		LLMSettings: llmCfg,
		LatestRun:   latest,
		History:     history,
	}, nil
}

// RunReflection executes the Layer 2 reflection pipeline (pure Go engine + optional LM Studio enrichment)
// without blocking the UI and persists the resulting clusters, matrix, proposals, and cross-cutting axes.
func (a *App) RunReflection(triggerMode string) (*models.ReflectionWorkspaceData, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if !a.reflectMu.TryLock() {
		return nil, fmt.Errorf("осмысление уже выполняется")
	}
	defer a.reflectMu.Unlock()

	startedAt := time.Now().UnixMilli()
	a.emitReflectionProgress(true, "collecting", 15, "Собираем цитаты и теги картотеки…")

	quotes, err := a.repo.ListQuotes(models.QuoteFilter{Kind: models.QuoteKindQuote})
	if err != nil {
		a.emitReflectionProgress(false, "error", 0, err.Error())
		return nil, err
	}
	tags, err := a.repo.ListQuoteTags(false)
	if err != nil {
		a.emitReflectionProgress(false, "error", 0, err.Error())
		return nil, err
	}
	metaTags, err := a.repo.ListMetaTags()
	if err != nil {
		a.emitReflectionProgress(false, "error", 0, err.Error())
		return nil, err
	}

	a.emitReflectionProgress(true, "analyzing", 45, "Кластеризация, матрица ролей и поиск сквозных осей…")
	summary := reflection.Analyze(quotes, tags, metaTags)

	llmCfg, err := a.repo.GetReflectionLLMSettings()
	if err != nil {
		llmCfg = models.DefaultReflectionLLMSettings()
	}
	if llmCfg.Enabled && summary.QuotesScanned > 0 {
		a.emitReflectionProgress(true, "llm", 72, "Проверяем локальный сервер LM Studio для смыслового обогащения…")
	}
	reflection.EnrichSummaryWithLLM(a.opCtx(), llmCfg, &summary, quotes)

	a.emitReflectionProgress(true, "saving", 90, "Сохраняем результаты осмысления…")
	finishedAt := time.Now().UnixMilli()
	if _, err := a.repo.SaveReflectionRunResult(triggerMode, startedAt, finishedAt, summary); err != nil {
		a.emitReflectionProgress(false, "error", 0, err.Error())
		return nil, err
	}

	data, err := a.GetReflectionState()
	if err != nil {
		a.emitReflectionProgress(false, "error", 0, err.Error())
		return nil, err
	}
	a.emitReflectionProgress(false, "done", 100, "Осмысление завершено")
	return data, nil
}

// UpdateReflectionCluster renames a cluster or updates its member quote IDs.
func (a *App) UpdateReflectionCluster(clusterID int64, title string, quoteIDs []int64) (*models.ReflectionWorkspaceData, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if err := a.repo.UpdateReflectionCluster(clusterID, title, quoteIDs); err != nil {
		return nil, err
	}
	return a.GetReflectionState()
}

// MergeReflectionClusters merges two or more clusters from a reflection run into one.
func (a *App) MergeReflectionClusters(runID int64, clusterIDs []int64, mergedTitle string) (*models.ReflectionWorkspaceData, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if _, err := a.repo.MergeReflectionClusters(runID, clusterIDs, mergedTitle); err != nil {
		return nil, err
	}
	return a.GetReflectionState()
}

// SplitReflectionCluster detaches selected quote IDs from a cluster into a new cluster.
func (a *App) SplitReflectionCluster(clusterID int64, newTitle string, moveQuoteIDs []int64) (*models.ReflectionWorkspaceData, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if _, err := a.repo.SplitReflectionCluster(clusterID, newTitle, moveQuoteIDs); err != nil {
		return nil, err
	}
	return a.GetReflectionState()
}

// AcceptMetaTagProposal creates or expands a Layer 2 umbrella meta-tag while preserving original private tags.
func (a *App) AcceptMetaTagProposal(name string, memberTagIDs []int64, existingMetaTagID int64, source string) (*models.MetaTag, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return a.repo.AcceptMetaTagProposal(name, memberTagIDs, existingMetaTagID, source)
}

// PreviewQuotesMarkdown generates Markdown output for a tag, meta-tag, or filtered quote selection.
func (a *App) PreviewQuotesMarkdown(req models.MarkdownExportRequest) (*models.MarkdownExportResult, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	res, err := a.repo.BuildQuotesMarkdown(req)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// ExportQuotesMarkdownDialog exports selected quotes/notes to a user-chosen Markdown file.
func (a *App) ExportQuotesMarkdownDialog(req models.MarkdownExportRequest) (string, error) {
	if a.repo == nil {
		return "", fmt.Errorf("database not initialized")
	}
	res, err := a.repo.BuildQuotesMarkdown(req)
	if err != nil {
		return "", err
	}
	if a.ctx == nil {
		return "", fmt.Errorf("Wails runtime context is not initialized")
	}
	targetPath, err := wailsruntime.SaveFileDialog(a.ctx, wailsruntime.SaveDialogOptions{
		Title:           "Экспортировать подборку в Markdown",
		DefaultFilename: res.Filename,
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Markdown (*.md)", Pattern: "*.md"},
		},
	})
	if err != nil || strings.TrimSpace(targetPath) == "" {
		return "", err
	}
	if err := fsutil.WriteFileAtomic(targetPath, []byte(res.Markdown), 0o644); err != nil {
		return "", err
	}
	return targetPath, nil
}
