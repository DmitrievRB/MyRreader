package authortoday

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestFetchCatalogPopularAndBestsellers(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if got := r.Header.Get("Authorization"); got != "Bearer guest" {
			t.Fatalf("unexpected Authorization header: %q", got)
		}
		q := r.URL.Query()
		if q.Get("sorting") != "popular" {
			t.Fatalf("expected sorting=popular, got %q", q.Get("sorting"))
		}

		var title string
		var price *float64
		if q.Get("access") == "paid" && q.Get("state") == "finished" {
			title = "Бестселлер дня"
			p := 189.0
			price = &p
		} else {
			title = "Популярная книга"
		}

		resp := apiSearchResponse{
			IsLastPage:     false,
			RealTotalCount: 250,
			SearchResults: []apiSearchItem{
				{
					ID:          101,
					Title:       title,
					Annotation:  "<p>Первый абзац &laquo;теста&raquo;.</p><p>Второй абзац.</p>",
					AuthorFIO:   "Иван Петров",
					CoAuthorFIO: "Анна Сидорова",
					SeriesTitle: "Хроники",
					CoverURL:    "2026/12/03/cover.jpg",
					LikeCount:   420,
					ViewCount:   12000,
					Price:       price,
					Tags:        []string{"фэнтези", "  "},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := newClientWithBaseURLs(srv.URL, srv.URL+"/content", "https://author.today/work")
	ctx := context.Background()

	pop, err := client.FetchCatalog(ctx, "popular", 1, false)
	if err != nil {
		t.Fatalf("FetchCatalog popular error: %v", err)
	}
	if pop.Category != "popular" || pop.Page != 1 || len(pop.Items) != 1 {
		t.Fatalf("unexpected popular response: %+v", pop)
	}
	item := pop.Items[0]
	if item.Author != "Иван Петров, Анна Сидорова" {
		t.Errorf("unexpected author: %q", item.Author)
	}
	if item.Annotation != "Первый абзац «теста».\nВторой абзац." {
		t.Errorf("unexpected cleaned annotation: %q", item.Annotation)
	}
	if item.CoverURL != "/at-cover?path=2026%2F12%2F03%2Fcover.jpg" {
		t.Errorf("unexpected coverUrl: %q", item.CoverURL)
	}
	if item.WorkURL != "https://author.today/work/101" {
		t.Errorf("unexpected workUrl: %q", item.WorkURL)
	}
	if len(item.Tags) != 1 || item.Tags[0] != "фэнтези" {
		t.Errorf("unexpected tags: %+v", item.Tags)
	}

	// Second call without forceRefresh should hit RAM cache
	if _, err := client.FetchCatalog(ctx, "popular", 1, false); err != nil {
		t.Fatalf("cached FetchCatalog error: %v", err)
	}
	if hits.Load() != 1 {
		t.Errorf("expected cache hit (1 request), got %d", hits.Load())
	}

	// forceRefresh bypasses cache
	if _, err := client.FetchCatalog(ctx, "popular", 1, true); err != nil {
		t.Fatalf("forceRefresh FetchCatalog error: %v", err)
	}
	if hits.Load() != 2 {
		t.Errorf("expected 2 requests after forceRefresh, got %d", hits.Load())
	}

	// Bestsellers query
	best, err := client.FetchCatalog(ctx, "bestsellers", 2, false)
	if err != nil {
		t.Fatalf("FetchCatalog bestsellers error: %v", err)
	}
	if best.Category != "bestsellers" || best.Page != 2 || best.Items[0].Title != "Бестселлер дня" {
		t.Errorf("unexpected bestsellers response: %+v", best)
	}
	if best.Items[0].Price == nil || *best.Items[0].Price != 189.0 {
		t.Errorf("expected price 189.0, got %v", best.Items[0].Price)
	}
}

func TestFetchCoverAndPathValidation(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/2026/12/03/cover.jpg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0})
	}))
	defer srv.Close()

	client := newClientWithBaseURLs(srv.URL, srv.URL, "https://author.today/work")
	ctx := context.Background()

	// Reject traversal & invalid paths
	for _, bad := range []string{"", "../secret.jpg", "/abs/path.jpg", "https://evil.com/a.jpg", "a\\b.jpg", "a.jpg?x=1"} {
		if _, _, ok := client.FetchCover(ctx, bad); ok {
			t.Errorf("expected FetchCover to reject %q", bad)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP requests for invalid paths, got %d", hits.Load())
	}

	ct, data, ok := client.FetchCover(ctx, "2026/12/03/cover.jpg")
	if !ok || ct != "image/jpeg" || len(data) != 4 {
		t.Fatalf("unexpected cover fetch result: ok=%v ct=%q len=%d", ok, ct, len(data))
	}

	// Second call hits cover cache
	if _, _, ok := client.FetchCover(ctx, "2026/12/03/cover.jpg"); !ok || hits.Load() != 1 {
		t.Errorf("expected cached cover hit, hits=%d", hits.Load())
	}
}
