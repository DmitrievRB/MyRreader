package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"MyRreader/internal/authortoday"
	"MyRreader/internal/models"
	"MyRreader/internal/opds"
)

func (a *App) ensureOPDS() *opds.Client {
	if a.opds == nil {
		a.opds = opds.NewClient()
	}
	return a.opds
}

func (a *App) lookupOPDSCover(ctx context.Context, catalogID int64, coverURL string) (string, []byte, bool) {
	if a.repo == nil || catalogID <= 0 || strings.TrimSpace(coverURL) == "" {
		return "", nil, false
	}
	cat, err := a.repo.GetOPDSCatalog(catalogID)
	if err != nil || cat == nil {
		return "", nil, false
	}
	ct, data, err := a.ensureOPDS().FetchCover(ctx, *cat, coverURL)
	if err != nil || len(data) == 0 {
		return "", nil, false
	}
	return ct, data, true
}

// GetOPDSCatalogs returns all configured OPDS 1.2 catalog sources.
func (a *App) GetOPDSCatalogs() ([]models.OPDSCatalog, error) {
	if a.repo == nil {
		return []models.OPDSCatalog{}, nil
	}
	return a.repo.ListOPDSCatalogs()
}

// SaveOPDSCatalog validates and creates or updates an OPDS catalog entry.
func (a *App) SaveOPDSCatalog(cat models.OPDSCatalog) (*models.OPDSCatalog, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	cat.Name = strings.TrimSpace(cat.Name)
	if cat.Name == "" {
		return nil, fmt.Errorf("укажите название OPDS-каталога")
	}
	normURL, err := opds.NormalizeCatalogURL(cat.URL)
	if err != nil {
		return nil, err
	}
	cat.URL = normURL
	cat.Username = strings.TrimSpace(cat.Username)
	return a.repo.SaveOPDSCatalog(cat)
}

// DeleteOPDSCatalog removes an OPDS catalog source by ID.
func (a *App) DeleteOPDSCatalog(id int64) error {
	if a.repo == nil {
		return fmt.Errorf("database not initialized")
	}
	return a.repo.DeleteOPDSCatalog(id)
}

// RestoreDefaultOPDSCatalogs restores missing built-in OPDS sources (Flibusta, Librusec).
func (a *App) RestoreDefaultOPDSCatalogs() ([]models.OPDSCatalog, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return a.repo.RestoreDefaultOPDSCatalogs()
}

// BrowseOPDS loads and parses an OPDS feed page (or catalog root when targetURL is empty).
func (a *App) BrowseOPDS(catalogID int64, targetURL string) (*opds.Feed, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	cat, err := a.repo.GetOPDSCatalog(catalogID)
	if err != nil {
		return nil, fmt.Errorf("каталог не найден: %w", err)
	}
	if strings.TrimSpace(targetURL) == "" {
		_ = a.repo.TouchOPDSCatalogUsed(catalogID)
	}
	return a.ensureOPDS().FetchFeed(a.opCtx(), *cat, targetURL)
}

// SearchOPDS runs an OpenSearch query against an OPDS catalog.
func (a *App) SearchOPDS(catalogID int64, searchURL string, openSearchDescURL string, query string) (*opds.Feed, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	cat, err := a.repo.GetOPDSCatalog(catalogID)
	if err != nil {
		return nil, fmt.Errorf("каталог не найден: %w", err)
	}
	_ = a.repo.TouchOPDSCatalogUsed(catalogID)
	return a.ensureOPDS().Search(a.opCtx(), *cat, searchURL, openSearchDescURL, query)
}

// DownloadOPDSBook downloads a book file from an OPDS catalog and imports it into the local library.
func (a *App) DownloadOPDSBook(catalogID int64, downloadURL string, suggestedTitle string, formatHint string) (*models.Book, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	cat, err := a.repo.GetOPDSCatalog(catalogID)
	if err != nil {
		return nil, fmt.Errorf("каталог не найден: %w", err)
	}
	tmpDir, err := os.MkdirTemp("", "myrreader-opds-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	dlPath, err := a.ensureOPDS().DownloadBookToDir(a.opCtx(), *cat, downloadURL, tmpDir, suggestedTitle, formatHint)
	if err != nil {
		return nil, err
	}
	book, err := a.ImportBook(dlPath)
	if err != nil {
		return nil, err
	}
	return book, nil
}

func (a *App) ensureAuthorToday() *authortoday.Client {
	if a.at == nil {
		a.at = authortoday.NewClient()
	}
	return a.at
}

func (a *App) lookupATCover(ctx context.Context, coverPath string) (string, []byte, bool) {
	if strings.TrimSpace(coverPath) == "" {
		return "", nil, false
	}
	return a.ensureAuthorToday().FetchCover(ctx, coverPath)
}

// GetAuthorTodayCatalog fetches popular or bestseller works from Author.Today public API.
func (a *App) GetAuthorTodayCatalog(category string, page int, forceRefresh bool) (*authortoday.CatalogResponse, error) {
	return a.ensureAuthorToday().FetchCatalog(a.opCtx(), category, page, forceRefresh)
}
