package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAssetHandler(t *testing.T) {
	tmp := t.TempDir()
	fontsDir := filepath.Join(tmp, "fonts")
	coversDir := filepath.Join(tmp, "covers")
	_ = os.MkdirAll(fontsDir, 0o755)
	_ = os.MkdirAll(coversDir, 0o755)

	_ = os.WriteFile(filepath.Join(fontsDir, "test.woff2"), []byte("fontdata"), 0o644)
	_ = os.WriteFile(filepath.Join(coversDir, "cover.png"), []byte("pngdata"), 0o644)

	lookup := func(bookID int64, assetID string) (string, []byte, bool) {
		if bookID == 5 && assetID == "asset_0001.jpg" {
			return "image/jpeg", []byte{0xFF, 0xD8, 0xFF}, true
		}
		return "", nil, false
	}

	h := NewAssetHandler(fontsDir, coversDir, lookup)

	req := httptest.NewRequest(http.MethodGet, "/fonts/test.woff2", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "font/woff2" {
		t.Errorf("unexpected font response: code=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
	}

	req2 := httptest.NewRequest(http.MethodGet, "/covers/cover.png", nil)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK || rec2.Header().Get("Content-Type") != "image/png" {
		t.Errorf("unexpected cover response: code=%d ct=%q", rec2.Code, rec2.Header().Get("Content-Type"))
	}

	req3 := httptest.NewRequest(http.MethodGet, "/fonts/..%2Fsecret.txt", nil)
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusForbidden {
		t.Errorf("expected 403 for path traversal, got %d", rec3.Code)
	}

	req4 := httptest.NewRequest(http.MethodGet, "/book-asset/5/asset_0001.jpg", nil)
	rec4 := httptest.NewRecorder()
	h.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusOK || rec4.Header().Get("Content-Type") != "image/jpeg" || rec4.Body.Len() != 3 {
		t.Errorf("unexpected book-asset response: code=%d ct=%q len=%d", rec4.Code, rec4.Header().Get("Content-Type"), rec4.Body.Len())
	}

	req5 := httptest.NewRequest(http.MethodGet, "/book-asset/5/..%2Fetc", nil)
	rec5 := httptest.NewRecorder()
	h.ServeHTTP(rec5, req5)
	if rec5.Code != http.StatusForbidden {
		t.Errorf("expected 403 for book-asset path traversal, got %d", rec5.Code)
	}

	req6 := httptest.NewRequest(http.MethodGet, "/book-asset/5/missing.png", nil)
	rec6 := httptest.NewRecorder()
	h.ServeHTTP(rec6, req6)
	if rec6.Code != http.StatusNotFound {
		t.Errorf("expected 404 for missing asset, got %d", rec6.Code)
	}

	opdsHandler := NewAssetHandlerWithOPDS(fontsDir, coversDir, lookup, func(ctx context.Context, catalogID int64, coverURL string) (string, []byte, bool) {
		if catalogID == 2 && coverURL == "https://example.org/c.jpg" {
			return "image/jpeg", []byte{0xFF, 0xD8, 0xFF}, true
		}
		return "", nil, false
	})
	req7 := httptest.NewRequest(http.MethodGet, "/opds-cover?catalogId=2&url=https%3A%2F%2Fexample.org%2Fc.jpg", nil)
	rec7 := httptest.NewRecorder()
	opdsHandler.ServeHTTP(rec7, req7)
	if rec7.Code != http.StatusOK || rec7.Header().Get("Content-Type") != "image/jpeg" || rec7.Body.Len() != 3 {
		t.Errorf("unexpected opds-cover response: code=%d ct=%q len=%d", rec7.Code, rec7.Header().Get("Content-Type"), rec7.Body.Len())
	}

	atHandler := NewAssetHandlerFull(fontsDir, coversDir, lookup, nil, func(ctx context.Context, coverPath string) (string, []byte, bool) {
		if coverPath == "2026/12/03/cover.jpg" {
			return "image/jpeg", []byte{0xFF, 0xD8, 0xFF}, true
		}
		return "", nil, false
	})
	req8 := httptest.NewRequest(http.MethodGet, "/at-cover?path=2026%2F12%2F03%2Fcover.jpg", nil)
	rec8 := httptest.NewRecorder()
	atHandler.ServeHTTP(rec8, req8)
	if rec8.Code != http.StatusOK || rec8.Header().Get("Content-Type") != "image/jpeg" || rec8.Body.Len() != 3 {
		t.Errorf("unexpected at-cover response: code=%d ct=%q len=%d", rec8.Code, rec8.Header().Get("Content-Type"), rec8.Body.Len())
	}

	req9 := httptest.NewRequest(http.MethodGet, "/at-cover", nil)
	rec9 := httptest.NewRecorder()
	atHandler.ServeHTTP(rec9, req9)
	if rec9.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for empty at-cover path, got %d", rec9.Code)
	}
}
