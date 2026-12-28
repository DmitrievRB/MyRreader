package opds

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"MyRreader/internal/models"
	"MyRreader/internal/parser"
	"golang.org/x/text/encoding/charmap"
)

func TestParseFeed_NavigationAndFacets(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "flibusta_root.xml"))
	if err != nil {
		t.Fatalf("read testdata: %v", err)
	}

	feed, err := ParseFeed(data, "https://flibusta.example/opds")
	if err != nil {
		t.Fatalf("ParseFeed failed: %v", err)
	}

	if feed.Title != "Флибуста (тест)" {
		t.Errorf("got title %q, want %q", feed.Title, "Флибуста (тест)")
	}
	if !feed.CanSearch || feed.OpenSearchDescURL != "https://flibusta.example/opds/opensearch.xml" {
		t.Errorf("unexpected OpenSearch info: canSearch=%v osdx=%q", feed.CanSearch, feed.OpenSearchDescURL)
	}
	if len(feed.Facets) != 1 || len(feed.Facets[0].Items) != 2 {
		t.Fatalf("unexpected facets: %+v", feed.Facets)
	}
	if !feed.Facets[0].Items[0].Active || feed.Facets[0].Items[0].Title != "Все форматы" {
		t.Errorf("unexpected active facet: %+v", feed.Facets[0].Items[0])
	}
	if len(feed.Sections) != 3 || len(feed.Books) != 0 {
		t.Fatalf("got %d sections, %d books; want 3 sections, 0 books", len(feed.Sections), len(feed.Books))
	}
	if feed.Sections[0].Title != "Новые поступления" ||
		feed.Sections[0].NavigateURL != "https://flibusta.example/opds/new" ||
		feed.Sections[0].Count != 120 {
		t.Errorf("unexpected first section: %+v", feed.Sections[0])
	}
}

func TestParseFeed_AcquisitionBooksAndHTMLSummary(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "flibusta_books.xml"))
	if err != nil {
		t.Fatalf("read testdata: %v", err)
	}

	feed, err := ParseFeed(data, "https://flibusta.example/opds/new?page=1")
	if err != nil {
		t.Fatalf("ParseFeed failed: %v", err)
	}

	if feed.TotalResults != 45 {
		t.Errorf("got totalResults=%d, want 45", feed.TotalResults)
	}
	if feed.NextURL != "https://flibusta.example/opds/new?page=2" {
		t.Errorf("got nextUrl=%q", feed.NextURL)
	}
	if feed.UpURL != "https://flibusta.example/opds" {
		t.Errorf("got upUrl=%q", feed.UpURL)
	}
	if len(feed.Books) != 2 || len(feed.Sections) != 0 {
		t.Fatalf("got %d books, %d sections; want 2 books, 0 sections", len(feed.Books), len(feed.Sections))
	}

	b1 := feed.Books[0]
	if b1.Title != "Хроники Архивариуса" || b1.AuthorText != "Иван Петров" {
		t.Errorf("unexpected book1 meta: %+v", b1)
	}
	if b1.Series != "Архивариус" || b1.SeriesIndex != 2 {
		t.Errorf("expected extracted series 'Архивариус' #2, got %q #%d", b1.Series, b1.SeriesIndex)
	}
	if strings.Contains(b1.Summary, "<p>") || !strings.Contains(b1.Summary, "Увлекательный роман") {
		t.Errorf("unexpected cleaned summary: %q", b1.Summary)
	}
	if b1.CoverURL != "https://flibusta.example/covers/1.jpg" || b1.ThumbnailURL != "https://flibusta.example/covers/1_thumb.jpg" {
		t.Errorf("unexpected covers: cover=%q thumb=%q", b1.CoverURL, b1.ThumbnailURL)
	}
	if len(b1.Downloads) != 3 {
		t.Fatalf("expected 3 download options, got %d: %+v", len(b1.Downloads), b1.Downloads)
	}
	if b1.Downloads[0].Format != "fb2.zip" || !b1.Downloads[0].Supported {
		t.Errorf("expected fb2.zip first, got %+v", b1.Downloads[0])
	}
	if b1.Downloads[1].Format != "epub" || !b1.Downloads[1].Supported {
		t.Errorf("expected epub second, got %+v", b1.Downloads[1])
	}
	if b1.Downloads[2].Format != "mobi" || b1.Downloads[2].Supported {
		t.Errorf("expected unsupported mobi third, got %+v", b1.Downloads[2])
	}
	if len(b1.Related) != 1 || b1.Related[0].URL != "https://flibusta.example/opds/author/5" {
		t.Errorf("unexpected related links: %+v", b1.Related)
	}
}

func TestParseFeed_Windows1251Encoding(t *testing.T) {
	utf8XML := `<?xml version="1.0" encoding="windows-1251"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Каталог 1251</title>
  <entry>
    <title>Война и мир</title>
    <author><name>Лев Толстой</name></author>
    <link rel="http://opds-spec.org/acquisition" type="application/fb2" href="/dl/war.fb2"/>
  </entry>
</feed>`
	cp1251Bytes, err := charmap.Windows1251.NewEncoder().Bytes([]byte(utf8XML))
	if err != nil {
		t.Fatalf("encode cp1251: %v", err)
	}

	feed, err := ParseFeed(cp1251Bytes, "http://legacy.example/opds")
	if err != nil {
		t.Fatalf("ParseFeed cp1251 failed: %v", err)
	}
	if feed.Title != "Каталог 1251" || len(feed.Books) != 1 || feed.Books[0].Title != "Война и мир" {
		t.Fatalf("unexpected decoded cp1251 feed: %+v", feed)
	}
}

func TestBuildSearchURLAndNormalizeCatalogURL(t *testing.T) {
	cases := []struct {
		tmpl  string
		query string
		want  string
	}{
		{
			tmpl:  "https://flibusta.is/opds/search?searchType=books&searchTerm={searchTerms}&page={startPage?}",
			query: "Мастер и Маргарита",
			want:  "https://flibusta.is/opds/search?searchType=books&searchTerm=%D0%9C%D0%B0%D1%81%D1%82%D0%B5%D1%80+%D0%B8+%D0%9C%D0%B0%D1%80%D0%B3%D0%B0%D1%80%D0%B8%D1%82%D0%B0",
		},
		{
			tmpl:  "http://localhost:8080/opds/search/{searchTerms}",
			query: "Дюна 2",
			want:  "http://localhost:8080/opds/search/%D0%94%D1%8E%D0%BD%D0%B0%202",
		},
	}
	for _, tc := range cases {
		got, err := BuildSearchURL(tc.tmpl, tc.query)
		if err != nil {
			t.Fatalf("BuildSearchURL(%q) error: %v", tc.tmpl, err)
		}
		if got != tc.want {
			t.Errorf("BuildSearchURL(%q, %q) = %q, want %q", tc.tmpl, tc.query, got, tc.want)
		}
	}

	normCases := []struct {
		in   string
		want string
	}{
		{"flibusta.is/opds", "https://flibusta.is/opds"},
		{"localhost:8080/opds", "http://localhost:8080/opds"},
		{"http://lib.rus.ec/opds", "http://lib.rus.ec/opds"},
	}
	for _, nc := range normCases {
		got, err := NormalizeCatalogURL(nc.in)
		if err != nil || got != nc.want {
			t.Errorf("NormalizeCatalogURL(%q) = %q (%v), want %q", nc.in, got, err, nc.want)
		}
	}
}

func TestParseFeed_LibrusecDirectSearchTemplateWithOSDXMime(t *testing.T) {
	xmlData := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Либрусек</title>
  <link href="http://lib.rus.ec/searchopds?ask={searchTerms}" rel="search" type="application/opensearchdescription+xml;profile=opds-catalog;kind=navigation" />
  <entry>
    <id>http://lib.rus.ec/a/opds</id>
    <title>Авторы</title>
    <link href="http://lib.rus.ec/a/opds" type="application/atom+xml;profile=opds-catalog;kind=navigation" />
  </entry>
</feed>`)

	feed, err := ParseFeed(xmlData, "http://lib.rus.ec/opds")
	if err != nil {
		t.Fatalf("ParseFeed failed: %v", err)
	}
	if feed.SearchURL != "http://lib.rus.ec/searchopds?ask={searchTerms}" {
		t.Errorf("SearchURL = %q, want direct template", feed.SearchURL)
	}
	if feed.OpenSearchDescURL != "" {
		t.Errorf("OpenSearchDescURL = %q, want empty", feed.OpenSearchDescURL)
	}
	if !feed.CanSearch {
		t.Errorf("CanSearch = false, want true")
	}

	built, err := BuildSearchURL(feed.SearchURL, "Панов")
	if err != nil {
		t.Fatalf("BuildSearchURL failed: %v", err)
	}
	want := "http://lib.rus.ec/searchopds?ask=%D0%9F%D0%B0%D0%BD%D0%BE%D0%B2"
	if built != want {
		t.Errorf("BuildSearchURL = %q, want %q", built, want)
	}
}

func TestResolveURL_SameHostHTTPUpgrade(t *testing.T) {
	cases := []struct {
		base string
		href string
		want string
	}{
		{"https://flibusta.is/opds", "http://flibusta.is/opds/new", "https://flibusta.is/opds/new"},
		{"https://flibusta.is/opds", "http://www.flibusta.is/b/1/fb2", "https://www.flibusta.is/b/1/fb2"},
		{"http://lib.rus.ec/opds", "http://lib.rus.ec/searchopds?ask={searchTerms}", "http://lib.rus.ec/searchopds?ask={searchTerms}"},
		{"https://lib.rus.ec/opds", "http://other.example.com/file.fb2", "http://other.example.com/file.fb2"},
	}
	for _, tc := range cases {
		if got := ResolveURL(tc.base, tc.href); got != tc.want {
			t.Errorf("ResolveURL(%q, %q) = %q, want %q", tc.base, tc.href, got, tc.want)
		}
	}
}

func TestClient_AuthSearchCoverAndBookDownload(t *testing.T) {
	rootBytes, _ := os.ReadFile(filepath.Join("testdata", "flibusta_root.xml"))
	booksBytes, _ := os.ReadFile(filepath.Join("testdata", "flibusta_books.xml"))
	osdxBytes, _ := os.ReadFile(filepath.Join("testdata", "opensearch.xml"))
	fb2ZipBytes := buildMinimalFB2Zip(t, "Тест OPDS Книга", "Иван Тестов")

	var coverHits atomic.Int32
	var osdxHits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "archivist" || pass != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/opds":
			w.Header().Set("Content-Type", "application/atom+xml")
			_, _ = w.Write(rootBytes)
		case "/opds/opensearch.xml":
			osdxHits.Add(1)
			w.Header().Set("Content-Type", "application/opensearchdescription+xml")
			_, _ = w.Write(osdxBytes)
		case "/opds/search":
			if r.URL.Query().Get("searchTerm") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/atom+xml")
			_, _ = w.Write(booksBytes)
		case "/covers/1_thumb.jpg":
			coverHits.Add(1)
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'})
		case "/b/101/fb2":
			w.Header().Set("Content-Type", "application/fb2+zip")
			w.Header().Set("Content-Disposition", `attachment; filename="101.fb2.zip"`)
			_, _ = w.Write(fb2ZipBytes)
		case "/b/blocked":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>Blocked</body></html>"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewClient()
	cat := models.OPDSCatalog{
		ID:       7,
		Name:     "TestOPDS",
		URL:      srv.URL + "/opds",
		Username: "archivist",
		Password: "secret",
	}

	// 1. Fetch root feed with auth
	feed, err := client.FetchFeed(context.Background(), cat, "")
	if err != nil {
		t.Fatalf("FetchFeed failed: %v", err)
	}
	if len(feed.Sections) != 3 {
		t.Fatalf("expected 3 sections, got %d", len(feed.Sections))
	}

	// 2. Search via OSDX + verify OSDX caching on second search
	searchFeed, err := client.Search(context.Background(), cat, feed.SearchURL, feed.OpenSearchDescURL, "Архивариус")
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(searchFeed.Books) != 2 {
		t.Fatalf("expected 2 books from search, got %d", len(searchFeed.Books))
	}
	_, err = client.Search(context.Background(), cat, feed.SearchURL, feed.OpenSearchDescURL, "Сибирь")
	if err != nil {
		t.Fatalf("second Search failed: %v", err)
	}
	if osdxHits.Load() != 1 {
		t.Errorf("expected OSDX to be fetched once (cached), got %d", osdxHits.Load())
	}
	if osdxHits.Load() != 1 {
		t.Errorf("expected OSDX to be cached (1 hit), got %d hits", osdxHits.Load())
	}

	// 3. Cover fetch + RAM caching
	ct, imgData, err := client.FetchCover(context.Background(), cat, searchFeed.Books[0].ThumbnailURL)
	if err != nil || ct != "image/jpeg" || len(imgData) == 0 {
		t.Fatalf("FetchCover failed: ct=%q len=%d err=%v", ct, len(imgData), err)
	}
	_, _, err = client.FetchCover(context.Background(), cat, searchFeed.Books[0].ThumbnailURL)
	if err != nil {
		t.Fatalf("second FetchCover failed: %v", err)
	}
	if coverHits.Load() != 1 {
		t.Errorf("expected cover to be cached (1 hit), got %d hits", coverHits.Load())
	}

	// 4. Download book & parse it with internal/parser
	dlDir := t.TempDir()
	dlPath, err := client.DownloadBookToDir(
		context.Background(),
		cat,
		searchFeed.Books[0].Downloads[0].URL,
		dlDir,
		searchFeed.Books[0].Title,
		searchFeed.Books[0].Downloads[0].Format,
	)
	if err != nil {
		t.Fatalf("DownloadBookToDir failed: %v", err)
	}
	// Numeric stem "101" should fall back to suggestedTitle for cleaner filenames
	if !strings.HasSuffix(dlPath, "Хроники Архивариуса.fb2.zip") {
		t.Errorf("unexpected downloaded path: %q", dlPath)
	}
	parsed, err := parser.ParseBook(dlPath)
	if err != nil {
		t.Fatalf("ParseBook on downloaded OPDS file failed: %v", err)
	}
	if parsed.Title != "Тест OPDS Книга" {
		t.Errorf("unexpected parsed title: %q", parsed.Title)
	}

	// 5. Reject HTML error page pretending to be a book download
	_, err = client.DownloadBookToDir(context.Background(), cat, srv.URL+"/b/blocked", dlDir, "Blocked", "fb2.zip")
	if err == nil {
		t.Fatalf("expected error when server returns HTML page instead of book file")
	}

	// 6. Verify 401 message when credentials missing
	badCat := cat
	badCat.Username = ""
	badCat.Password = ""
	if _, err := client.FetchFeed(context.Background(), badCat, ""); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 error for missing auth, got %v", err)
	}
}

func buildMinimalFB2Zip(t *testing.T, title, author string) []byte {
	t.Helper()
	fb2 := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0">
  <description>
    <title-info>
      <author><first-name>` + author + `</first-name></author>
      <book-title>` + title + `</book-title>
      <lang>ru</lang>
    </title-info>
  </description>
  <body>
    <section><title><p>Глава 1</p></title><p>Текст тестовой книги из OPDS каталога.</p></section>
  </body>
</FictionBook>`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fw, err := zw.Create("book.fb2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte(fb2)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAugmentFlibustaSeriesSearch(t *testing.T) {
	flibustaFeed := &Feed{
		Sections: []Entry{
			{
				ID:          "tag:search:author",
				Title:       "Поиск авторов",
				NavigateURL: "https://flibusta.site/opds/search?searchType=authors&searchTerm=%D0%A2%D0%B0%D0%B9%D0%BD%D1%8B%D0%B9%20%D0%B3%D0%BE%D1%80%D0%BE%D0%B4",
			},
			{
				ID:          "tag:search:title",
				Title:       "Поиск книг",
				NavigateURL: "https://flibusta.site/opds/search?searchType=books&searchTerm=%D0%A2%D0%B0%D0%B9%D0%BD%D1%8B%D0%B9%20%D0%B3%D0%BE%D1%80%D0%BE%D0%B4",
			},
		},
	}

	augmentFlibustaSeriesSearch(flibustaFeed, "Тайный город")
	if len(flibustaFeed.Sections) != 3 {
		t.Fatalf("expected 3 sections after augmentation, got %d", len(flibustaFeed.Sections))
	}
	seriesEntry := flibustaFeed.Sections[2]
	wantURL := "https://flibusta.site/opds/sequences/%D0%A2%D0%B0%D0%B9%D0%BD%D1%8B%D0%B9%20%D0%B3%D0%BE%D1%80%D0%BE%D0%B4"
	if seriesEntry.Title != "Поиск серий" || seriesEntry.NavigateURL != wantURL {
		t.Fatalf("unexpected series search entry: %+v (want url %q)", seriesEntry, wantURL)
	}

	// Idempotent: calling again must not duplicate
	augmentFlibustaSeriesSearch(flibustaFeed, "Тайный город")
	if len(flibustaFeed.Sections) != 3 {
		t.Fatalf("expected idempotent augmentation, got %d sections", len(flibustaFeed.Sections))
	}

	// Regular search results containing books must not be modified
	regularFeed := &Feed{
		Sections: []Entry{
			{Title: "Другие результаты", NavigateURL: "https://example.com/opds/search?searchType=books&searchTerm=test"},
		},
		Books: []Entry{{Title: "Book 1"}},
	}
	augmentFlibustaSeriesSearch(regularFeed, "test")
	if len(regularFeed.Sections) != 1 {
		t.Fatalf("expected regular book search feed untouched, got %d sections", len(regularFeed.Sections))
	}
}

func TestFetchFeedRetriesTransient502(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>OPDS OK</title>
  <entry>
    <title>Книга после 502</title>
    <link rel="subsection" href="/opds/sec/1" type="application/atom+xml;profile=opds-catalog"/>
  </entry>
</feed>`))
	}))
	defer srv.Close()

	client := NewClient()
	cat := models.OPDSCatalog{
		ID:   1,
		Name: "Retry Test",
		URL:  srv.URL + "/opds",
	}
	feed, err := client.FetchFeed(context.Background(), cat, "")
	if err != nil {
		t.Fatalf("expected FetchFeed to succeed after transient 502, got %v", err)
	}
	if hits.Load() != 2 {
		t.Errorf("expected 2 HTTP attempts, got %d", hits.Load())
	}
	if feed.Title != "OPDS OK" || len(feed.Sections) != 1 {
		t.Errorf("unexpected feed after retry: %+v", feed)
	}
}
