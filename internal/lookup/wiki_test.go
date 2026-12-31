package lookup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"MyRreader/internal/models"
)

type memoryCache struct {
	mu   sync.Mutex
	data map[string]*models.WordLookupResult
}

func newMemoryCache() *memoryCache {
	return &memoryCache{data: make(map[string]*models.WordLookupResult)}
}

func (m *memoryCache) GetWordLookupCache(queryNorm string) (*models.WordLookupResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[queryNorm]
	if !ok {
		return nil, nil
	}
	cp := *v
	cp.Query = queryNorm
	cp.FromCache = true
	return &cp, nil
}

func (m *memoryCache) SaveWordLookupCache(queryNorm string, res *models.WordLookupResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *res
	m.data[queryNorm] = &cp
	return nil
}

func newTestClient(ruURL, enURL string, now time.Time) *Client {
	return &Client{
		RuBaseURL:    ruURL,
		EnBaseURL:    enURL,
		UserAgent:    "MyRreader-Test/1.0",
		HTTPClient:   &http.Client{Timeout: 2 * time.Second},
		CacheTTL:     30 * 24 * time.Hour,
		TotalTimeout: 4 * time.Second,
		Now:          func() time.Time { return now },
	}
}

func TestNormalizeQuery(t *testing.T) {
	got, err := NormalizeQuery("  «Детерминизм,\n  научный!»  ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "Детерминизм, научный" {
		t.Fatalf("got %q, want %q", got, "Детерминизм, научный")
	}

	if _, err := NormalizeQuery("   «...»  "); err != ErrEmptyQuery {
		t.Fatalf("empty query err = %v, want %v", err, ErrEmptyQuery)
	}

	tooLong := strings.Repeat("а", MaxQueryRunes+1)
	if _, err := NormalizeQuery(tooLong); err != ErrQueryTooLong {
		t.Fatalf("long query err = %v, want %v", err, ErrQueryTooLong)
	}
}

func TestLookupDirectHitAndCache(t *testing.T) {
	var hits int
	ru := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("missing User-Agent header")
		}
		if r.URL.Path != "/api/rest_v1/page/summary/Детерминизм" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type":        "standard",
			"title":       "Детерминизм",
			"description": "доктрина о всеобщей причинности",
			"extract":     "Детерминизм — философская концепция о взаимосвязи явлений.",
			"content_urls": map[string]any{
				"desktop": map[string]any{
					"page": "https://ru.wikipedia.org/wiki/%D0%94%D0%B5%D1%82%D0%B5%D1%80%D0%BC%D0%B8%D0%BD%D0%B8%D0%B7%D0%BC",
				},
			},
		})
	}))
	defer ru.Close()

	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	cache := newMemoryCache()
	c := newTestClient(ru.URL, ru.URL, now)

	res, err := c.Lookup(context.Background(), "«Детерминизм»", cache)
	if err != nil {
		t.Fatalf("first Lookup: %v", err)
	}
	if res.FromCache || res.Type != "standard" || res.Title != "Детерминизм" || res.Source != "ru.wikipedia.org" {
		t.Fatalf("unexpected first result: %+v", res)
	}
	if hits != 1 {
		t.Fatalf("hits = %d, want 1", hits)
	}

	// Second call hits cache without HTTP.
	res2, err := c.Lookup(context.Background(), "детерминизм", cache)
	if err != nil {
		t.Fatalf("second Lookup: %v", err)
	}
	if !res2.FromCache || res2.Query != "детерминизм" || res2.Title != "Детерминизм" {
		t.Fatalf("unexpected cached result: %+v", res2)
	}
	if hits != 1 {
		t.Fatalf("expected cache hit (no HTTP), got hits = %d", hits)
	}
}

func TestLookupInflectionViaRuSearch(t *testing.T) {
	ru := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/rest_v1/page/summary/детерминизма":
			http.NotFound(w, r)
		case "/w/api.php":
			if r.URL.Query().Get("list") == "search" && r.URL.Query().Get("srsearch") == "детерминизма" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"query": map[string]any{
						"search": []map[string]any{
							{"title": "Детерминизм"},
						},
					},
				})
				return
			}
			http.NotFound(w, r)
		case "/api/rest_v1/page/summary/Детерминизм":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"type":    "standard",
				"title":   "Детерминизм",
				"extract": "Детерминизм — учение о причинности.",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ru.Close()

	c := newTestClient(ru.URL, ru.URL, time.Now().UTC())
	res, err := c.Lookup(context.Background(), "детерминизма", nil)
	if err != nil {
		t.Fatalf("Lookup inflection: %v", err)
	}
	if res.Title != "Детерминизм" || res.Type != "standard" || res.URL == "" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestLookupEnglishViaLanglinks(t *testing.T) {
	en := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/w/api.php" && r.URL.Query().Get("prop") == "langlinks" && r.URL.Query().Get("titles") == "determinism" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"query": map[string]any{
					"pages": map[string]any{
						"123": map[string]any{
							"langlinks": []map[string]any{
								{"lang": "ru", "*": "Детерминизм"},
							},
						},
					},
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer en.Close()

	ru := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/rest_v1/page/summary/Детерминизм" {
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
	defer ru.Close()

	c := newTestClient(ru.URL, en.URL, time.Now().UTC())
	res, err := c.Lookup(context.Background(), "determinism", nil)
	if err != nil {
		t.Fatalf("Lookup english: %v", err)
	}
	if res.Title != "Детерминизм" || res.Query != "determinism" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestLookupDisambiguation(t *testing.T) {
	ru := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type":        "disambiguation",
			"title":       "Ключ",
			"description": "страница значений в проекте Викимедиа",
			"extract":     "Ключ может означать:",
		})
	}))
	defer ru.Close()

	c := newTestClient(ru.URL, ru.URL, time.Now().UTC())
	res, err := c.Lookup(context.Background(), "Ключ", nil)
	if err != nil {
		t.Fatalf("Lookup disambiguation: %v", err)
	}
	if res.Type != "disambiguation" || res.Title != "Ключ" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestLookupNotFound(t *testing.T) {
	ru := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/w/api.php" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"query": map[string]any{
					"search": []any{},
				},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer ru.Close()

	cache := newMemoryCache()
	c := newTestClient(ru.URL, ru.URL, time.Now().UTC())
	res, err := c.Lookup(context.Background(), "несуществующееслово12345", cache)
	if err != nil {
		t.Fatalf("Lookup not_found should not error, got: %v", err)
	}
	if res.Type != "not_found" || res.Source != "ru.wikipedia.org" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if cached, _ := cache.GetWordLookupCache("несуществующееслово12345"); cached != nil {
		t.Fatalf("not_found result must not be cached, got %+v", cached)
	}
}

func TestLookupNetworkErrorAndStaleCache(t *testing.T) {
	ru := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream down", http.StatusBadGateway)
	}))
	defer ru.Close()

	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	c := newTestClient(ru.URL, ru.URL, now)

	// Without cache -> returns error.
	if _, err := c.Lookup(context.Background(), "детерминизм", nil); err == nil {
		t.Fatalf("expected error on upstream 502 without cache")
	}

	// With stale cache (> 30 days) -> returns stale with FromCache=true.
	cache := newMemoryCache()
	_ = cache.SaveWordLookupCache("детерминизм", &models.WordLookupResult{
		Title:    "Детерминизм",
		Extract:  "Старое определение из кэша.",
		Type:     "standard",
		Source:   "ru.wikipedia.org",
		CachedAt: now.Add(-60 * 24 * time.Hour).Format(time.RFC3339),
	})

	res, err := c.Lookup(context.Background(), "Детерминизм", cache)
	if err != nil {
		t.Fatalf("expected stale cache fallback, got error: %v", err)
	}
	if !res.FromCache || res.Extract != "Старое определение из кэша." || res.Query != "Детерминизм" {
		t.Fatalf("unexpected stale fallback result: %+v", res)
	}
}
