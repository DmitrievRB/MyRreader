package db

import (
	"database/sql"
	"errors"

	"MyRreader/internal/models"
)

// GetWordLookupCache returns a cached lookup result by normalized query key, or (nil, nil) on miss.
func (r *Repository) GetWordLookupCache(queryNorm string) (*models.WordLookupResult, error) {
	var res models.WordLookupResult
	err := r.db.QueryRow(`
		SELECT title, description, extract, page_type, url, source, cached_at
		FROM word_lookup_cache
		WHERE query_norm = ?
	`, queryNorm).Scan(
		&res.Title,
		&res.Description,
		&res.Extract,
		&res.Type,
		&res.URL,
		&res.Source,
		&res.CachedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	res.Query = queryNorm
	res.FromCache = true
	return &res, nil
}

// SaveWordLookupCache stores or replaces a cached lookup result by normalized query key.
func (r *Repository) SaveWordLookupCache(queryNorm string, res *models.WordLookupResult) error {
	if res == nil {
		return nil
	}
	pageType := res.Type
	if pageType == "" {
		pageType = "standard"
	}
	source := res.Source
	if source == "" {
		source = "ru.wikipedia.org"
	}
	_, err := r.db.Exec(`
		INSERT OR REPLACE INTO word_lookup_cache
			(query_norm, title, description, extract, page_type, url, source, cached_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`,
		queryNorm,
		res.Title,
		res.Description,
		res.Extract,
		pageType,
		res.URL,
		source,
		res.CachedAt,
	)
	return err
}
