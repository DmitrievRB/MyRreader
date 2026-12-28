package langlayer

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"MyRreader/internal/db"
	"MyRreader/internal/fsutil"
	"MyRreader/internal/models"
	"MyRreader/internal/parser"
	"MyRreader/internal/reflection"
)

// LayerFilePath returns the canonical sidecar file path: <layersDir>/<file_hash>.layer.json.
func LayerFilePath(layersDir, fileHash string) string {
	return filepath.Join(layersDir, models.NormalizeFileHash(fileHash)+".layer.json")
}

// WriteLayerAtomic serializes layer and atomically writes it to <layersDir>/<file_hash>.layer.json.
func WriteLayerAtomic(layersDir string, layer *LayerFile) (string, error) {
	if layer == nil {
		return "", fmt.Errorf("layer is nil")
	}
	hash := models.NormalizeFileHash(layer.Book.FileHash)
	if hash == "" {
		return "", fmt.Errorf("layer book.fileHash is empty")
	}
	data, err := MarshalLayerPretty(layer)
	if err != nil {
		return "", err
	}
	dst := LayerFilePath(layersDir, hash)
	if err := fsutil.WriteFileAtomic(dst, data, 0o644); err != nil {
		return "", err
	}
	return dst, nil
}

// ReadLayerFile loads and decodes a sidecar .layer.json file.
func ReadLayerFile(path string) (*LayerFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var lf LayerFile
	if err := json.Unmarshal(data, &lf); err != nil {
		return nil, fmt.Errorf("decode layer %s: %w", path, err)
	}
	if lf.SchemaVersion != SchemaVersion {
		return nil, fmt.Errorf("unsupported layer schemaVersion %d", lf.SchemaVersion)
	}
	return &lf, nil
}

// GetChapterEntries reads entries for a single chapter from a sidecar .layer.json file.
func GetChapterEntries(path string, chapterIdx int) ([]LayerEntry, error) {
	if strings.TrimSpace(path) == "" {
		return []LayerEntry{}, nil
	}
	lf, err := ReadLayerFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []LayerEntry{}, nil
		}
		return nil, err
	}
	out := make([]LayerEntry, 0)
	for _, e := range lf.Entries {
		if e.ChapterIdx == chapterIdx {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CharOffset != out[j].CharOffset {
			return out[i].CharOffset < out[j].CharOffset
		}
		return out[i].Priority > out[j].Priority
	})
	return out, nil
}

// Generate runs the full Stage 10B pipeline for a single book without ever modifying the source file:
//  1. Checks LM Studio availability first (when unavailable, queues request & preserves any existing ready layer).
//  2. Deterministically extracts ranked, anti-clustered candidates from parsed chapters.
//  3. Calls LM Studio /v1 with numbered candidates and strict JSON parsing + retries.
//  4. Computes exact charOffset, lengthCp, TextQuoteSelector, validates schema/hash/anchors/anti-clustering.
//  5. Atomically writes data/layers/<file_hash>.layer.json and updates book_layers.
func Generate(
	ctx context.Context,
	book models.Book,
	parsed *parser.ParsedBook,
	layersDir string,
	repo *db.Repository,
	opts GenerateOptions,
) (*GenerateResult, error) {
	if parsed == nil {
		return nil, fmt.Errorf("parsed book is nil")
	}
	if strings.TrimSpace(layersDir) == "" {
		return nil, fmt.Errorf("layers directory is empty")
	}
	nowFn := opts.NowMs
	if nowFn == nil {
		nowFn = func() int64 { return time.Now().UnixMilli() }
	}
	maxDensity := opts.MaxDensity
	if maxDensity <= 0 {
		maxDensity = DefaultMaxDensity
	}
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = DefaultBatchSize
	}
	maxRetries := opts.MaxRetries
	if maxRetries < 0 {
		maxRetries = DefaultMaxRetries
	}

	// Ensure double hash (read-only on book file, single pass when both are missing).
	fileHash := models.NormalizeFileHash(book.FileHash)
	fileMD5 := models.NormalizeFileHash(book.FileMD5)
	if book.FilePath != "" {
		switch {
		case fileHash == "" && fileMD5 == "":
			h, m, err := parser.FileHashes(book.FilePath)
			if err != nil {
				return nil, fmt.Errorf("compute SHA-256 for %s: %w", book.FilePath, err)
			}
			fileHash = models.NormalizeFileHash(h)
			fileMD5 = models.NormalizeFileHash(m)
		case fileHash == "":
			h, err := parser.FileSHA256(book.FilePath)
			if err != nil {
				return nil, fmt.Errorf("compute SHA-256 for %s: %w", book.FilePath, err)
			}
			fileHash = models.NormalizeFileHash(h)
		case fileMD5 == "":
			if m, err := parser.FileMD5(book.FilePath); err == nil {
				fileMD5 = models.NormalizeFileHash(m)
			}
		}
	}
	if fileHash == "" {
		return nil, fmt.Errorf("book fileHash is empty")
	}
	filename := strings.TrimSpace(book.Filename)
	if filename == "" && book.FilePath != "" {
		filename = filepath.Base(book.FilePath)
	}
	format := strings.ToLower(strings.TrimSpace(book.Format))
	if format == "" {
		format = strings.ToLower(strings.TrimSpace(parsed.Format))
	}

	existing, err := lookupExistingLayer(repo, book.ID, fileHash)
	if err != nil {
		return nil, err
	}
	hasPreservedFile := hasReadableLayerFile(existing, layersDir, fileHash)

	queueWithPreserved := func(reason string) (*GenerateResult, error) {
		rec := buildPreservedLayerRecord(existing, book.ID, fileHash, fileMD5, filename, format, models.BookLayerStatusQueued, reason, nowFn())
		if repo != nil {
			saved, err := repo.UpsertBookLayer(rec)
			if err != nil {
				return nil, err
			}
			rec = *saved
		}
		msg := "LM Studio недоступен — задача поставлена в очередь (queued)"
		if hasPreservedFile {
			msg = "LM Studio недоступен — существующий слой сохранён, обновление поставлено в очередь (queued)"
		}
		if reason != "" {
			msg = fmt.Sprintf("%s: %s", msg, reason)
		}
		return &GenerateResult{
			BookID:            book.ID,
			Layer:             &rec,
			Status:            models.BookLayerStatusQueued,
			Queued:            true,
			PreservedExisting: hasPreservedFile,
			EntriesCount:      rec.EntriesCount,
			Message:           msg,
		}, nil
	}

	// Probe LM Studio before touching status or any existing file.
	llmCfg := models.ReflectionLLMSettings{
		Enabled:        true,
		BaseURL:        reflection.NormalizeBaseURL(opts.BaseURL),
		Model:          strings.TrimSpace(opts.Model),
		TimeoutSeconds: opts.TimeoutSeconds,
	}
	var probe models.LLMProbeResult
	if opts.AutoStartLMStudio {
		probe = reflection.EnsureLMStudioReady(ctx, llmCfg.BaseURL, llmCfg.Model)
	} else {
		probe = reflection.ProbeLMStudio(ctx, llmCfg.BaseURL)
	}
	if !probe.Available || len(probe.Models) == 0 {
		reason := probe.Error
		if reason == "" {
			reason = "сервер не отвечает или модель не загружена"
		}
		return queueWithPreserved(reason)
	}
	chosenModel := ""
	if probe.SelectedModel != "" && !reflection.IsEmbeddingModelID(probe.SelectedModel) {
		if llmCfg.Model == "" || strings.EqualFold(probe.SelectedModel, llmCfg.Model) || strings.Contains(strings.ToLower(probe.SelectedModel), strings.ToLower(llmCfg.Model)) {
			chosenModel = probe.SelectedModel
		}
	}
	if chosenModel == "" {
		chosenModel = reflection.ChooseChatModel(probe.Models, llmCfg.Model)
	}
	if chosenModel == "" {
		return queueWithPreserved("не найдена чат-модель (embed-модели запрещены)")
	}
	llmCfg.Model = chosenModel

	// Mark generating while keeping existing ready-layer metadata intact.
	if repo != nil {
		genRec := buildPreservedLayerRecord(existing, book.ID, fileHash, fileMD5, filename, format, models.BookLayerStatusGenerating, "", nowFn())
		_, _ = repo.UpsertBookLayer(genRec)
	}

	// Step 1: Deterministic candidate extraction per chapter.
	chapterResults := make([]ChapterExtractResult, len(parsed.Chapters))
	allCandidates := make([]Candidate, 0, len(parsed.Chapters)*12)
	nextID := 1
	for i, ch := range parsed.Chapters {
		chRes, updatedID := ExtractChapterCandidates(ch, maxDensity, nextID)
		chapterResults[i] = chRes
		allCandidates = append(allCandidates, chRes.Candidates...)
		nextID = updatedID
	}

	// Step 2: Semantic selection via LM Studio /v1 (structured JSON schema, non-thinking mode, parallel pool).
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = DefaultConcurrency
	}
	selections, usedModel, err := SelectCandidatesWithLLMConcurrent(ctx, llmCfg, allCandidates, batchSize, maxRetries, concurrency, opts.OnProgress)
	if err != nil {
		if errors.Is(err, reflection.ErrLMStudioUnavailable) {
			return queueWithPreserved(err.Error())
		}
		errRec := buildPreservedLayerRecord(existing, book.ID, fileHash, fileMD5, filename, format, models.BookLayerStatusError, err.Error(), nowFn())
		if repo != nil {
			if saved, saveErr := repo.UpsertBookLayer(errRec); saveErr == nil {
				errRec = *saved
			}
		}
		return &GenerateResult{
			BookID:            book.ID,
			Layer:             &errRec,
			Status:            models.BookLayerStatusError,
			Queued:            false,
			PreservedExisting: hasPreservedFile,
			EntriesCount:      errRec.EntriesCount,
			Message:           err.Error(),
		}, err
	}
	if usedModel == "" {
		usedModel = chosenModel
	}

	// Step 2b: Second-pass back-translation & contextual verification (rejects "сила->soul", "город->country", idioms).
	if !opts.SkipVerificationPass && len(selections) > 0 {
		verifyBatchSize := maxInt(batchSize, 12)
		verified, vModel, vErr := VerifySelectionsWithLLM(ctx, llmCfg, allCandidates, selections, verifyBatchSize, concurrency, opts.OnProgress)
		if vErr != nil {
			if errors.Is(vErr, reflection.ErrLMStudioUnavailable) {
				return queueWithPreserved(vErr.Error())
			}
			errRec := buildPreservedLayerRecord(existing, book.ID, fileHash, fileMD5, filename, format, models.BookLayerStatusError, vErr.Error(), nowFn())
			if repo != nil {
				if saved, saveErr := repo.UpsertBookLayer(errRec); saveErr == nil {
					errRec = *saved
				}
			}
			return &GenerateResult{
				BookID:            book.ID,
				Layer:             &errRec,
				Status:            models.BookLayerStatusError,
				Queued:            false,
				PreservedExisting: hasPreservedFile,
				EntriesCount:      errRec.EntriesCount,
				Message:           vErr.Error(),
			}, vErr
		}
		selections = verified
		if vModel != "" {
			usedModel = vModel
		}
	}

	// Step 3: Deterministic alignment, anti-clustering, and anchor calculation.
	entries := assembleValidatedEntries(chapterResults, selections, maxDensity)

	layerID, err := newLayerUUID()
	if err != nil {
		return nil, err
	}
	genAt := nowFn()
	layerFile := &LayerFile{
		SchemaVersion: SchemaVersion,
		LayerID:       layerID,
		Book: LayerBookInfo{
			FileHash:     fileHash,
			FileMD5:      fileMD5,
			Filename:     filename,
			Format:       format,
			ChapterCount: len(parsed.Chapters),
		},
		Generator: LayerGeneratorInfo{
			Engine:        EngineLMStudio,
			Model:         usedModel,
			GeneratedAtMs: genAt,
		},
		Entries: entries,
	}

	// Step 4: Validate schema, hash, exact spans, TextQuoteSelector, and anti-clustering.
	if err := ValidateLayer(layerFile, fileHash, parsed.Chapters); err != nil {
		errRec := buildPreservedLayerRecord(existing, book.ID, fileHash, fileMD5, filename, format, models.BookLayerStatusError, err.Error(), nowFn())
		if repo != nil {
			if saved, saveErr := repo.UpsertBookLayer(errRec); saveErr == nil {
				errRec = *saved
			}
		}
		return &GenerateResult{
			BookID:            book.ID,
			Layer:             &errRec,
			Status:            models.BookLayerStatusError,
			PreservedExisting: hasPreservedFile,
			EntriesCount:      errRec.EntriesCount,
			Message:           err.Error(),
		}, fmt.Errorf("validate generated layer: %w", err)
	}

	// Step 5: Atomic write to data/layers/<file_hash>.layer.json.
	localPath, err := WriteLayerAtomic(layersDir, layerFile)
	if err != nil {
		return nil, err
	}

	rec := models.BookLayer{
		BookID:          book.ID,
		LayerID:         layerID,
		SchemaVersion:   SchemaVersion,
		Status:          models.BookLayerStatusReady,
		FileHash:        fileHash,
		FileMD5:         fileMD5,
		Filename:        filename,
		Format:          format,
		LocalPath:       localPath,
		GeneratorEngine: EngineLMStudio,
		GeneratorModel:  usedModel,
		EntriesCount:    len(entries),
		ErrorMessage:    "",
		UpdatedAt:       genAt,
	}
	if existing != nil {
		rec.DriveFileID = existing.DriveFileID
		rec.CreatedAt = existing.CreatedAt
	}
	if repo != nil {
		saved, err := repo.UpsertBookLayer(rec)
		if err != nil {
			return nil, err
		}
		rec = *saved
	}

	return &GenerateResult{
		BookID:            book.ID,
		Layer:             &rec,
		Status:            models.BookLayerStatusReady,
		Queued:            false,
		PreservedExisting: false,
		EntriesCount:      len(entries),
		Message:           fmt.Sprintf("Слой готов: %d вкраплений (модель %s)", len(entries), usedModel),
	}, nil
}

func assembleValidatedEntries(
	chapterResults []ChapterExtractResult,
	selections map[int]llmSelectionItem,
	maxDensity float64,
) []LayerEntry {
	entries := make([]LayerEntry, 0)
	seenEntryIDs := make(map[string]int)

	for _, chRes := range chapterResults {
		type acceptedPair struct {
			cand Candidate
			sel  llmSelectionItem
		}
		pairs := make([]acceptedPair, 0)
		for _, c := range chRes.Candidates {
			if sel, ok := selections[c.ID]; ok {
				pairs = append(pairs, acceptedPair{cand: c, sel: sel})
			}
		}
		// Pick highest-priority LLM selections first while enforcing strict anti-clustering & density cap.
		sort.SliceStable(pairs, func(i, j int) bool {
			if pairs[i].sel.Priority != pairs[j].sel.Priority {
				return pairs[i].sel.Priority > pairs[j].sel.Priority
			}
			if pairs[i].cand.RankScore != pairs[j].cand.RankScore {
				return pairs[i].cand.RankScore > pairs[j].cand.RankScore
			}
			return pairs[i].cand.CharOffset < pairs[j].cand.CharOffset
		})

		chapterCap := MaxEntriesForChapter(chRes.TotalWords, maxDensity)
		sentUsed := make(map[int]int)
		paraUsed := make(map[int]int)
		lemmaPositions := make(map[string][]lemmaPos)
		usedRanges := make([][2]int, 0, chapterCap)
		chEntries := make([]LayerEntry, 0, chapterCap)

		for _, p := range pairs {
			if len(chEntries) >= chapterCap {
				break
			}
			if sentUsed[p.cand.SentenceIdx] >= MaxEntriesPerSentence {
				continue
			}
			if paraUsed[p.cand.ParagraphIdx] >= MaxEntriesPerParagraph {
				continue
			}
			normLemma := normalizeLayerLemma(p.sel.Lemma, p.sel.TargetText)
			if normLemma != "" && hasCloseLemma(lemmaPositions[normLemma], p.cand.ParagraphIdx, p.cand.SentenceIdx) {
				continue
			}
			start := p.cand.CharOffset
			end := start + p.cand.LengthCp
			overlaps := false
			for _, r := range usedRanges {
				if start < r[1] && end > r[0] {
					overlaps = true
					break
				}
			}
			if overlaps {
				continue
			}

			srcLen := utf8.RuneCountInString(p.cand.SourceText)
			anchor := BuildTextAnchor(chRes.CleanRunes, start, srcLen)
			entryID := MakeEntryID(p.cand.ChapterIdx, start, p.sel.Lemma)
			if count, dup := seenEntryIDs[entryID]; dup {
				seenEntryIDs[entryID] = count + 1
				entryID = fmt.Sprintf("%s_%d", entryID, count+1)
			} else {
				seenEntryIDs[entryID] = 1
			}

			sentUsed[p.cand.SentenceIdx]++
			paraUsed[p.cand.ParagraphIdx]++
			if normLemma != "" {
				lemmaPositions[normLemma] = append(lemmaPositions[normLemma], lemmaPos{
					paraIdx: p.cand.ParagraphIdx,
					sentIdx: p.cand.SentenceIdx,
				})
			}
			usedRanges = append(usedRanges, [2]int{start, end})

			distractors := p.sel.CheckPrompt.Distractors
			if distractors == nil {
				distractors = []string{}
			}
			targetText := matchSourceCapitalization(p.cand.SourceText, p.sel.TargetText)
			chEntries = append(chEntries, LayerEntry{
				EntryID:    entryID,
				Stage:      p.sel.Stage,
				Kind:       p.sel.Kind,
				Priority:   p.sel.Priority,
				AudioRef:   nil,
				ChapterIdx: p.cand.ChapterIdx,
				CharOffset: start,
				LengthCp:   srcLen,
				SourceText: p.cand.SourceText,
				TargetText: targetText,
				Lemma:      p.sel.Lemma,
				TextAnchor: anchor,
				Gloss:      p.sel.Gloss,
				CheckPrompt: LayerCheckPrompt{
					Sentence:    p.sel.CheckPrompt.Sentence,
					Distractors: distractors,
				},
			})
		}

		sort.SliceStable(chEntries, func(i, j int) bool {
			return chEntries[i].CharOffset < chEntries[j].CharOffset
		})
		entries = append(entries, chEntries...)
	}
	return entries
}

type lemmaPos struct {
	paraIdx int
	sentIdx int
}

func normalizeLayerLemma(lemma, target string) string {
	val := strings.ToLower(strings.TrimSpace(lemma))
	if val == "" {
		val = strings.ToLower(strings.TrimSpace(target))
	}
	return val
}

func hasCloseLemma(prev []lemmaPos, paraIdx, sentIdx int) bool {
	for _, pos := range prev {
		if pos.paraIdx == paraIdx {
			return true
		}
		diff := sentIdx - pos.sentIdx
		if diff < 0 {
			diff = -diff
		}
		if diff < MinLemmaSentenceGap {
			return true
		}
	}
	return false
}

func matchSourceCapitalization(sourceText, targetText string) string {
	src := strings.TrimSpace(sourceText)
	dst := strings.TrimSpace(targetText)
	if src == "" || dst == "" {
		return dst
	}
	srcRunes := []rune(src)
	if unicode.IsUpper(srcRunes[0]) {
		dstRunes := []rune(dst)
		dstRunes[0] = unicode.ToUpper(dstRunes[0])
		return string(dstRunes)
	}
	return dst
}

func lookupExistingLayer(repo *db.Repository, bookID int64, fileHash string) (*models.BookLayer, error) {
	if repo == nil {
		return nil, nil
	}
	if fileHash != "" {
		l, err := repo.GetBookLayerByFileHash(fileHash)
		if err != nil {
			return nil, err
		}
		if l != nil {
			return l, nil
		}
	}
	if bookID > 0 {
		return repo.GetBookLayerByBookID(bookID)
	}
	return nil, nil
}

func hasReadableLayerFile(existing *models.BookLayer, layersDir, fileHash string) bool {
	if existing != nil && existing.LocalPath != "" {
		if st, err := os.Stat(existing.LocalPath); err == nil && !st.IsDir() && st.Size() > 0 {
			return true
		}
	}
	if fileHash != "" && layersDir != "" {
		p := LayerFilePath(layersDir, fileHash)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
			return true
		}
	}
	return false
}

func buildPreservedLayerRecord(
	existing *models.BookLayer,
	bookID int64,
	fileHash, fileMD5, filename, format, status, errMsg string,
	nowMs int64,
) models.BookLayer {
	rec := models.BookLayer{
		BookID:        bookID,
		SchemaVersion: SchemaVersion,
		Status:        status,
		FileHash:      fileHash,
		FileMD5:       fileMD5,
		Filename:      filename,
		Format:        format,
		ErrorMessage:  errMsg,
		UpdatedAt:     nowMs,
	}
	if existing != nil {
		rec.ID = existing.ID
		if rec.BookID <= 0 {
			rec.BookID = existing.BookID
		}
		rec.LayerID = existing.LayerID
		if existing.SchemaVersion > 0 {
			rec.SchemaVersion = existing.SchemaVersion
		}
		rec.LocalPath = existing.LocalPath
		rec.DriveFileID = existing.DriveFileID
		rec.GeneratorEngine = existing.GeneratorEngine
		rec.GeneratorModel = existing.GeneratorModel
		rec.EntriesCount = existing.EntriesCount
		rec.CreatedAt = existing.CreatedAt
	}
	return rec
}

func newLayerUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
