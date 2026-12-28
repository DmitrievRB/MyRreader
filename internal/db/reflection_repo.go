package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"MyRreader/internal/models"
	"MyRreader/internal/reflection"
)

const reflectionLLMSettingsKey = "reflection_llm_settings"

var (
	ErrClusterNotFound      = errors.New("reflection cluster not found")
	ErrEmptyClusterTitle    = errors.New("cluster title cannot be empty")
	ErrInsufficientClusters = errors.New("select at least two clusters to merge")
	ErrInvalidClusterSplit  = errors.New("select at least one quote to split into a new cluster")
)

// GetReflectionLLMSettings loads optional LM Studio endpoint settings from SQLite, returning defaults when unset.
func (r *Repository) GetReflectionLLMSettings() (models.ReflectionLLMSettings, error) {
	defaults := models.DefaultReflectionLLMSettings()
	var raw string
	err := r.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, reflectionLLMSettingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return defaults, nil
	}
	if err != nil {
		return defaults, err
	}
	if err := json.Unmarshal([]byte(raw), &defaults); err != nil {
		return models.DefaultReflectionLLMSettings(), nil
	}
	defaults.BaseURL = reflection.NormalizeBaseURL(defaults.BaseURL)
	if defaults.TimeoutSeconds <= 0 {
		defaults.TimeoutSeconds = 25
	}
	return defaults, nil
}

// SaveReflectionLLMSettings persists LM Studio configuration into the settings table.
func (r *Repository) SaveReflectionLLMSettings(cfg models.ReflectionLLMSettings) error {
	cfg.BaseURL = reflection.NormalizeBaseURL(cfg.BaseURL)
	cfg.Model = strings.TrimSpace(cfg.Model)
	if cfg.TimeoutSeconds <= 0 {
		cfg.TimeoutSeconds = 25
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, reflectionLLMSettingsKey, string(raw))
	return err
}

// GetReflectionButtonState computes whether the "Осмыслить" button is sleeping (< 7 days) or calling (>= 7 days).
func (r *Repository) GetReflectionButtonState(nowMs int64) (models.ReflectionButtonState, error) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	var lastRunID, lastRunAtMs int64
	err := r.db.QueryRow(`
		SELECT id, COALESCE(NULLIF(finished_at, 0), started_at)
		FROM reflection_runs
		WHERE status = 'completed'
		ORDER BY COALESCE(NULLIF(finished_at, 0), started_at) DESC, id DESC
		LIMIT 1
	`).Scan(&lastRunID, &lastRunAtMs)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return models.ReflectionButtonState{}, err
	}

	quotes, err := r.ListQuotes(models.QuoteFilter{Kind: models.QuoteKindQuote})
	if err != nil {
		return models.ReflectionButtonState{}, err
	}
	return reflection.ComputeButtonState(nowMs, lastRunID, lastRunAtMs, quotes), nil
}

// SaveReflectionRunResult persists a completed reflection run and its clusters inside one transaction.
func (r *Repository) SaveReflectionRunResult(
	triggerMode string,
	startedAtMs int64,
	finishedAtMs int64,
	summary models.ReflectionSummary,
) (*models.ReflectionRunDetail, error) {
	mode := strings.TrimSpace(triggerMode)
	if mode == "" {
		mode = "manual"
	}
	if startedAtMs <= 0 {
		startedAtMs = time.Now().UnixMilli()
	}
	if finishedAtMs < startedAtMs {
		finishedAtMs = startedAtMs
	}

	tx, err := r.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	usedLLMInt := 0
	if summary.LLMStatus == "used" {
		usedLLMInt = 1
	}

	summaryBytes, err := json.Marshal(summary)
	if err != nil {
		return nil, err
	}

	res, err := tx.Exec(`
		INSERT INTO reflection_runs (
			trigger_mode, status, quotes_scanned, clusters_found,
			used_llm, llm_model, summary_json, error_text, started_at, finished_at
		) VALUES (?, 'completed', ?, ?, ?, ?, ?, '', ?, ?)
	`, mode, summary.QuotesScanned, len(summary.Clusters), usedLLMInt, summary.LLMModel, string(summaryBytes), startedAtMs, finishedAtMs)
	if err != nil {
		return nil, err
	}
	runID, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}

	persistedClusters := make([]models.ReflectionClusterView, 0, len(summary.Clusters))
	for _, c := range summary.Clusters {
		kwJSON := marshalStringSliceJSON(c.Keywords)
		qidsJSON, err := json.Marshal(c.QuoteIDs)
		if err != nil {
			return nil, err
		}
		crossInt := boolToInt(c.IsCrossCutting)
		cRes, err := tx.Exec(`
			INSERT INTO reflection_clusters (
				run_id, title, representative, keywords_json, quote_ids_json,
				is_cross_cutting, low_data_notice, confidence_score
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`, runID, c.Title, c.Representative, kwJSON, string(qidsJSON), crossInt, c.LowDataNotice, c.ConfidenceScore)
		if err != nil {
			return nil, err
		}
		cid, err := cRes.LastInsertId()
		if err != nil {
			return nil, err
		}
		c.ID = cid
		c.RunID = runID
		persistedClusters = append(persistedClusters, c)
	}

	summary.Clusters = persistedClusters
	updatedSummaryBytes, err := json.Marshal(summary)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE reflection_runs SET summary_json = ? WHERE id = ?`, string(updatedSummaryBytes), runID); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &models.ReflectionRunDetail{
		Run: models.ReflectionRun{
			ID:            runID,
			TriggerMode:   mode,
			Status:        "completed",
			QuotesScanned: summary.QuotesScanned,
			ClustersFound: len(persistedClusters),
			UsedLLM:       usedLLMInt == 1,
			LLMModel:      summary.LLMModel,
			SummaryJSON:   string(updatedSummaryBytes),
			StartedAt:     startedAtMs,
			FinishedAt:    finishedAtMs,
		},
		Clusters: persistedClusters,
		Summary:  summary,
	}, nil
}

// ListReflectionRuns returns recent reflection runs ordered newest-first.
func (r *Repository) ListReflectionRuns(limit int) ([]models.ReflectionRun, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := r.db.Query(`
		SELECT id, trigger_mode, status, quotes_scanned, clusters_found,
		       used_llm, llm_model, summary_json, error_text, started_at, finished_at
		FROM reflection_runs
		ORDER BY COALESCE(NULLIF(finished_at, 0), started_at) DESC, id DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	runs := make([]models.ReflectionRun, 0)
	for rows.Next() {
		var item models.ReflectionRun
		var usedLLMInt int
		if err := rows.Scan(
			&item.ID, &item.TriggerMode, &item.Status, &item.QuotesScanned, &item.ClustersFound,
			&usedLLMInt, &item.LLMModel, &item.SummaryJSON, &item.ErrorText, &item.StartedAt, &item.FinishedAt,
		); err != nil {
			return nil, err
		}
		item.UsedLLM = usedLLMInt == 1
		runs = append(runs, item)
	}
	return runs, rows.Err()
}

// GetLatestReflectionResult returns the latest completed run with hydrated editable clusters and summary.
func (r *Repository) GetLatestReflectionResult() (*models.ReflectionRunDetail, error) {
	var run models.ReflectionRun
	var usedLLMInt int
	err := r.db.QueryRow(`
		SELECT id, trigger_mode, status, quotes_scanned, clusters_found,
		       used_llm, llm_model, summary_json, error_text, started_at, finished_at
		FROM reflection_runs
		WHERE status = 'completed'
		ORDER BY COALESCE(NULLIF(finished_at, 0), started_at) DESC, id DESC
		LIMIT 1
	`).Scan(
		&run.ID, &run.TriggerMode, &run.Status, &run.QuotesScanned, &run.ClustersFound,
		&usedLLMInt, &run.LLMModel, &run.SummaryJSON, &run.ErrorText, &run.StartedAt, &run.FinishedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	run.UsedLLM = usedLLMInt == 1

	var summary models.ReflectionSummary
	if strings.TrimSpace(run.SummaryJSON) != "" {
		_ = json.Unmarshal([]byte(run.SummaryJSON), &summary)
	}

	cRows, err := r.db.Query(`
		SELECT id, run_id, title, representative, keywords_json, quote_ids_json,
		       is_cross_cutting, low_data_notice, confidence_score
		FROM reflection_clusters
		WHERE run_id = ?
		ORDER BY is_cross_cutting DESC, id ASC
	`, run.ID)
	if err != nil {
		return nil, err
	}
	type rawClusterRow struct {
		rc       models.ReflectionCluster
		crossInt int
	}
	rawClusters := make([]rawClusterRow, 0)
	for cRows.Next() {
		var item rawClusterRow
		if err := cRows.Scan(
			&item.rc.ID, &item.rc.RunID, &item.rc.Title, &item.rc.Representative,
			&item.rc.KeywordsJSON, &item.rc.QuoteIDsJSON,
			&item.crossInt, &item.rc.LowDataNotice, &item.rc.ConfidenceScore,
		); err != nil {
			cRows.Close()
			return nil, err
		}
		rawClusters = append(rawClusters, item)
	}
	if err := cRows.Err(); err != nil {
		cRows.Close()
		return nil, err
	}
	cRows.Close()

	// Preserve supplemental metadata (insight, representativeId, tagNames) keyed by cluster ID when available
	metaByID := make(map[int64]models.ReflectionClusterView, len(summary.Clusters))
	for _, sc := range summary.Clusters {
		if sc.ID > 0 {
			metaByID[sc.ID] = sc
		}
	}

	allQuotes, err := r.ListQuotes(models.QuoteFilter{Kind: models.QuoteKindQuote})
	if err != nil {
		return nil, err
	}
	quoteByID := make(map[int64]models.Quote, len(allQuotes))
	for _, q := range allQuotes {
		quoteByID[q.ID] = q
	}

	clusters := make([]models.ReflectionClusterView, 0, len(rawClusters))
	for _, item := range rawClusters {
		rc := item.rc
		var qids []int64
		_ = json.Unmarshal([]byte(rc.QuoteIDsJSON), &qids)
		keywords := unmarshalStringSliceJSON(rc.KeywordsJSON)

		view := models.ReflectionClusterView{
			ID:              rc.ID,
			RunID:           rc.RunID,
			Title:           rc.Title,
			Representative:  rc.Representative,
			Keywords:        keywords,
			QuoteIDs:        qids,
			IsCrossCutting:  item.crossInt == 1,
			LowDataNotice:   rc.LowDataNotice,
			ConfidenceScore: rc.ConfidenceScore,
		}
		if prev, ok := metaByID[rc.ID]; ok {
			view.Insight = prev.Insight
			view.RepresentativeID = prev.RepresentativeID
		}
		view.TagNames = collectTagNamesForQuoteIDs(qids, quoteByID)
		if view.RepresentativeID == 0 && len(qids) > 0 {
			view.RepresentativeID = qids[0]
		}
		if view.QuoteIDs == nil {
			view.QuoteIDs = []int64{}
		}
		if view.Keywords == nil {
			view.Keywords = []string{}
		}
		clusters = append(clusters, view)
	}

	summary.Clusters = clusters
	if summary.Singletons == nil {
		summary.Singletons = []models.SingletonCandidate{}
	}
	if summary.MetaTagProposals == nil {
		summary.MetaTagProposals = []models.MetaTagProposal{}
	}
	if summary.MatrixRows == nil {
		summary.MatrixRows = []models.SemanticMatrixRow{}
	}
	if summary.CrossCuttingAxes == nil {
		summary.CrossCuttingAxes = []models.CrossCuttingAxis{}
	}

	return &models.ReflectionRunDetail{
		Run:      run,
		Clusters: clusters,
		Summary:  summary,
	}, nil
}

func collectTagNamesForQuoteIDs(qids []int64, quoteByID map[int64]models.Quote) []string {
	seen := make(map[string]string)
	for _, qid := range qids {
		q, ok := quoteByID[qid]
		if !ok {
			continue
		}
		for _, t := range q.Tags {
			if _, ok := seen[t.NormalizedName]; !ok {
				seen[t.NormalizedName] = t.Name
			}
		}
	}
	out := make([]string, 0, len(seen))
	for _, name := range seen {
		out = append(out, name)
	}
	return out
}

func uniquePositiveIDs(ids []int64) []int64 {
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// UpdateReflectionCluster renames a cluster and/or updates its member quote IDs.
// Removing all quotes deletes the cluster row cleanly.
func (r *Repository) UpdateReflectionCluster(clusterID int64, title string, quoteIDs []int64) error {
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		return ErrEmptyClusterTitle
	}
	cleanQIDs := uniquePositiveIDs(quoteIDs)

	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var runID int64
	var curRep string
	err = tx.QueryRow(`SELECT run_id, representative FROM reflection_clusters WHERE id = ?`, clusterID).Scan(&runID, &curRep)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrClusterNotFound
	}
	if err != nil {
		return err
	}

	if len(cleanQIDs) == 0 {
		if _, err := tx.Exec(`DELETE FROM reflection_clusters WHERE id = ?`, clusterID); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE reflection_runs SET clusters_found = (SELECT COUNT(*) FROM reflection_clusters WHERE run_id = ?) WHERE id = ?`, runID, runID); err != nil {
			return err
		}
		return tx.Commit()
	}

	rep := curRep
	// Ensure representative belongs to remaining quotes when possible
	repStillPresent := false
	for _, qid := range cleanQIDs {
		var txt string
		if qErr := tx.QueryRow(`SELECT text FROM quotes WHERE id = ?`, qid).Scan(&txt); qErr == nil {
			if txt == curRep {
				repStillPresent = true
				break
			}
			if rep == curRep && !repStillPresent {
				rep = txt
			}
		}
	}
	if repStillPresent {
		rep = curRep
	}

	qidsBytes, err := json.Marshal(cleanQIDs)
	if err != nil {
		return err
	}

	if _, err := tx.Exec(`
		UPDATE reflection_clusters
		SET title = ?, representative = ?, quote_ids_json = ?
		WHERE id = ?
	`, cleanTitle, rep, string(qidsBytes), clusterID); err != nil {
		return err
	}

	return tx.Commit()
}

// MergeReflectionClusters merges two or more clusters from the same run into one edited cluster.
func (r *Repository) MergeReflectionClusters(runID int64, clusterIDs []int64, mergedTitle string) (int64, error) {
	ids := uniquePositiveIDs(clusterIDs)
	if len(ids) < 2 {
		return 0, ErrInsufficientClusters
	}
	cleanTitle := strings.TrimSpace(mergedTitle)

	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var allQIDs []int64
	var allKeywords []string
	var firstRep string
	var firstTitle string
	var sumConf float64
	cross := 0

	for idx, cid := range ids {
		var cRunID int64
		var cTitle, cRep, cKwJSON, cQidsJSON string
		var cCross int
		var cConf float64
		err := tx.QueryRow(`
			SELECT run_id, title, representative, keywords_json, quote_ids_json, is_cross_cutting, confidence_score
			FROM reflection_clusters
			WHERE id = ?
		`, cid).Scan(&cRunID, &cTitle, &cRep, &cKwJSON, &cQidsJSON, &cCross, &cConf)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrClusterNotFound
		}
		if err != nil {
			return 0, err
		}
		if runID > 0 && cRunID != runID {
			return 0, fmt.Errorf("clusters belong to different reflection runs")
		}
		if runID == 0 {
			runID = cRunID
		}
		if idx == 0 {
			firstRep = cRep
			firstTitle = cTitle
		}
		if cCross == 1 {
			cross = 1
		}
		sumConf += cConf

		var qids []int64
		_ = json.Unmarshal([]byte(cQidsJSON), &qids)
		allQIDs = append(allQIDs, qids...)
		allKeywords = append(allKeywords, unmarshalStringSliceJSON(cKwJSON)...)
	}

	if cleanTitle == "" {
		cleanTitle = firstTitle
	}
	mergedQIDs := uniquePositiveIDs(allQIDs)
	mergedKw := sanitizeTags(allKeywords)
	if len(mergedKw) > 6 {
		mergedKw = mergedKw[:6]
	}
	qidsBytes, err := json.Marshal(mergedQIDs)
	if err != nil {
		return 0, err
	}
	kwJSON := marshalStringSliceJSON(mergedKw)
	avgConf := sumConf / float64(len(ids))

	targetID := ids[0]
	if _, err := tx.Exec(`
		UPDATE reflection_clusters
		SET title = ?, representative = ?, keywords_json = ?, quote_ids_json = ?,
		    is_cross_cutting = ?, confidence_score = ?
		WHERE id = ?
	`, cleanTitle, firstRep, kwJSON, string(qidsBytes), cross, avgConf, targetID); err != nil {
		return 0, err
	}

	for _, delID := range ids[1:] {
		if _, err := tx.Exec(`DELETE FROM reflection_clusters WHERE id = ?`, delID); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(`UPDATE reflection_runs SET clusters_found = (SELECT COUNT(*) FROM reflection_clusters WHERE run_id = ?) WHERE id = ?`, runID, runID); err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return targetID, nil
}

// SplitReflectionCluster detaches selected quote IDs from a cluster into a new standalone cluster.
func (r *Repository) SplitReflectionCluster(clusterID int64, newTitle string, moveQuoteIDs []int64) (int64, error) {
	moveIDs := uniquePositiveIDs(moveQuoteIDs)
	if len(moveIDs) == 0 {
		return 0, ErrInvalidClusterSplit
	}
	cleanTitle := strings.TrimSpace(newTitle)
	if cleanTitle == "" {
		cleanTitle = "Выделенный кластер"
	}

	tx, err := r.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var runID int64
	var curTitle, curRep, curKwJSON, curQidsJSON string
	var curConf float64
	err = tx.QueryRow(`
		SELECT run_id, title, representative, keywords_json, quote_ids_json, confidence_score
		FROM reflection_clusters
		WHERE id = ?
	`, clusterID).Scan(&runID, &curTitle, &curRep, &curKwJSON, &curQidsJSON, &curConf)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrClusterNotFound
	}
	if err != nil {
		return 0, err
	}

	var curQIDs []int64
	_ = json.Unmarshal([]byte(curQidsJSON), &curQIDs)

	moveSet := make(map[int64]struct{}, len(moveIDs))
	for _, id := range moveIDs {
		moveSet[id] = struct{}{}
	}
	remaining := make([]int64, 0, len(curQIDs))
	moved := make([]int64, 0, len(moveIDs))
	for _, id := range curQIDs {
		if _, ok := moveSet[id]; ok {
			moved = append(moved, id)
		} else {
			remaining = append(remaining, id)
		}
	}
	if len(moved) == 0 {
		return 0, ErrInvalidClusterSplit
	}

	var movedRep string
	_ = tx.QueryRow(`SELECT text FROM quotes WHERE id = ?`, moved[0]).Scan(&movedRep)
	movedBytes, err := json.Marshal(moved)
	if err != nil {
		return 0, err
	}

	res, err := tx.Exec(`
		INSERT INTO reflection_clusters (
			run_id, title, representative, keywords_json, quote_ids_json,
			is_cross_cutting, low_data_notice, confidence_score
		) VALUES (?, ?, ?, ?, ?, 0, '', ?)
	`, runID, cleanTitle, movedRep, curKwJSON, string(movedBytes), curConf)
	if err != nil {
		return 0, err
	}
	newClusterID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	if len(remaining) == 0 {
		if _, err := tx.Exec(`DELETE FROM reflection_clusters WHERE id = ?`, clusterID); err != nil {
			return 0, err
		}
	} else {
		var remRep string
		_ = tx.QueryRow(`SELECT text FROM quotes WHERE id = ?`, remaining[0]).Scan(&remRep)
		if remRep == "" {
			remRep = curRep
		}
		remBytes, err := json.Marshal(remaining)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`UPDATE reflection_clusters SET representative = ?, quote_ids_json = ? WHERE id = ?`, remRep, string(remBytes), clusterID); err != nil {
			return 0, err
		}
	}

	if _, err := tx.Exec(`UPDATE reflection_runs SET clusters_found = (SELECT COUNT(*) FROM reflection_clusters WHERE run_id = ?) WHERE id = ?`, runID, runID); err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return newClusterID, nil
}

// AcceptMetaTagProposal creates or expands an umbrella meta-tag while preserving all original private quote tags.
func (r *Repository) AcceptMetaTagProposal(
	name string,
	memberTagIDs []int64,
	existingMetaTagID int64,
	source string,
) (*models.MetaTag, error) {
	finalMembers := append([]int64{}, memberTagIDs...)
	finalName := strings.TrimSpace(name)

	if existingMetaTagID > 0 {
		metas, err := r.ListMetaTags()
		if err != nil {
			return nil, err
		}
		for _, mt := range metas {
			if mt.ID == existingMetaTagID {
				finalMembers = append(append([]int64{}, mt.MemberTagIDs...), finalMembers...)
				if finalName == "" {
					finalName = mt.Name
				}
				break
			}
		}
	}
	src := strings.TrimSpace(source)
	if src == "" {
		src = "auto"
	}
	return r.SaveMetaTag(models.SaveMetaTagInput{
		ID:           existingMetaTagID,
		Name:         finalName,
		Source:       src,
		MemberTagIDs: uniquePositiveIDs(finalMembers),
	})
}
