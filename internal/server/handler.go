package server

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// AssetLookupFunc resolves an internal book media asset by book ID and asset ID.
type AssetLookupFunc func(bookID int64, assetID string) (contentType string, data []byte, ok bool)

// OPDSCoverLookupFunc fetches/proxies an external OPDS cover image using the stored catalog config.
type OPDSCoverLookupFunc func(ctx context.Context, catalogID int64, coverURL string) (contentType string, data []byte, ok bool)

// ATCoverLookupFunc fetches/proxies an Author.Today cover image by its relative CDN path.
type ATCoverLookupFunc func(ctx context.Context, coverPath string) (contentType string, data []byte, ok bool)

// NewAssetHandler serves custom fonts from /fonts/, cached book covers from /covers/,
// and internal book illustrations from /book-asset/{bookId}/{assetId}.
func NewAssetHandler(fontsDir, coversDir string, assetLookup AssetLookupFunc) http.Handler {
	return NewAssetHandlerFull(fontsDir, coversDir, assetLookup, nil, nil)
}

// NewAssetHandlerWithOPDS extends NewAssetHandler with an authenticated /opds-cover proxy route.
func NewAssetHandlerWithOPDS(fontsDir, coversDir string, assetLookup AssetLookupFunc, opdsLookup OPDSCoverLookupFunc) http.Handler {
	return NewAssetHandlerFull(fontsDir, coversDir, assetLookup, opdsLookup, nil)
}

// NewAssetHandlerFull serves fonts, covers, book assets, OPDS covers, and Author.Today covers.
func NewAssetHandlerFull(fontsDir, coversDir string, assetLookup AssetLookupFunc, opdsLookup OPDSCoverLookupFunc, atLookup ATCoverLookupFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/fonts/"):
			serveFromDir(w, r, fontsDir, strings.TrimPrefix(r.URL.Path, "/fonts/"))
		case strings.HasPrefix(r.URL.Path, "/covers/"):
			serveFromDir(w, r, coversDir, strings.TrimPrefix(r.URL.Path, "/covers/"))
		case strings.HasPrefix(r.URL.Path, "/book-asset/"):
			serveBookAsset(w, r, strings.TrimPrefix(r.URL.Path, "/book-asset/"), assetLookup)
		case r.URL.Path == "/opds-cover":
			serveOPDSCover(w, r, opdsLookup)
		case r.URL.Path == "/at-cover":
			serveATCover(w, r, atLookup)
		default:
			http.NotFound(w, r)
		}
	})
}

func serveBookAsset(w http.ResponseWriter, r *http.Request, rawPath string, assetLookup AssetLookupFunc) {
	if assetLookup == nil {
		http.NotFound(w, r)
		return
	}
	decoded, err := url.PathUnescape(rawPath)
	if err != nil {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	if strings.Contains(decoded, "..") || strings.Contains(decoded, `\`) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	parts := strings.Split(decoded, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		http.NotFound(w, r)
		return
	}
	bookID, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || bookID <= 0 {
		http.NotFound(w, r)
		return
	}
	assetID := filepath.Base(parts[1])
	if assetID == "." || assetID == "" || assetID != parts[1] {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	ct, data, ok := assetLookup(bookID, assetID)
	if !ok || len(data) == 0 {
		http.NotFound(w, r)
		return
	}
	if ct == "" {
		ct = contentTypeByExt(assetID)
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, assetID, time.Time{}, bytes.NewReader(data))
}

func serveOPDSCover(w http.ResponseWriter, r *http.Request, opdsLookup OPDSCoverLookupFunc) {
	if opdsLookup == nil {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	catalogID, err := strconv.ParseInt(strings.TrimSpace(q.Get("catalogId")), 10, 64)
	coverURL := strings.TrimSpace(q.Get("url"))
	if err != nil || catalogID <= 0 || coverURL == "" {
		http.Error(w, "invalid opds cover query", http.StatusBadRequest)
		return
	}

	ct, data, ok := opdsLookup(r.Context(), catalogID, coverURL)
	if !ok || len(data) == 0 {
		http.NotFound(w, r)
		return
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "private, max-age=1800")
	http.ServeContent(w, r, "opds-cover", time.Time{}, bytes.NewReader(data))
}

func serveATCover(w http.ResponseWriter, r *http.Request, atLookup ATCoverLookupFunc) {
	if atLookup == nil {
		http.NotFound(w, r)
		return
	}
	coverPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if coverPath == "" {
		http.Error(w, "invalid author.today cover query", http.StatusBadRequest)
		return
	}
	ct, data, ok := atLookup(r.Context(), coverPath)
	if !ok || len(data) == 0 {
		http.NotFound(w, r)
		return
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "private, max-age=1800")
	http.ServeContent(w, r, "at-cover", time.Time{}, bytes.NewReader(data))
}

func serveFromDir(w http.ResponseWriter, r *http.Request, dir, rawName string) {
	decoded, err := url.PathUnescape(rawName)
	if err != nil {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	if strings.Contains(decoded, "..") || strings.ContainsAny(decoded, `/\`) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	safeName := filepath.Base(decoded)
	if safeName == "." || safeName == "" {
		http.NotFound(w, r)
		return
	}

	fullPath := filepath.Join(dir, safeName)
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}

	if ct := contentTypeByExt(safeName); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, fullPath)
}

func contentTypeByExt(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	case ".woff2":
		return "font/woff2"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".svg":
		return "image/svg+xml"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	default:
		return ""
	}
}
