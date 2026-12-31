package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"MyRreader/internal/db"
	"MyRreader/internal/lookup"
)

func TestAppLookupWordCachesInSQLite(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/api/rest_v1/page/summary/детерминизм" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"type":        "standard",
				"title":       "Детерминизм",
				"description": "доктрина о всеобщей причинности",
				"extract":     "Детерминизм — философская концепция.",
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	conn, err := db.Open(filepath.Join(t.TempDir(), "lookup.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	a := &App{
		conn: conn,
		repo: db.NewRepository(conn),
		lookup: &lookup.Client{
			RuBaseURL:    srv.URL,
			EnBaseURL:    srv.URL,
			UserAgent:    "MyRreader-AppTest/1.0",
			HTTPClient:   &http.Client{Timeout: 2 * time.Second},
			CacheTTL:     30 * 24 * time.Hour,
			TotalTimeout: 4 * time.Second,
			Now:          time.Now,
		},
	}

	first, err := a.LookupWord("детерминизм")
	if err != nil {
		t.Fatalf("first LookupWord: %v", err)
	}
	if first.FromCache || first.Title != "Детерминизм" || hits != 1 {
		t.Fatalf("unexpected first result: %+v (hits=%d)", first, hits)
	}

	second, err := a.LookupWord("Детерминизм")
	if err != nil {
		t.Fatalf("second LookupWord: %v", err)
	}
	if !second.FromCache || second.Title != "Детерминизм" || hits != 1 {
		t.Fatalf("expected SQLite cache hit: %+v (hits=%d)", second, hits)
	}
}
