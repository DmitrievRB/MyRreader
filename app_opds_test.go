package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"MyRreader/internal/db"
	"MyRreader/internal/models"
	"MyRreader/internal/paths"
	"MyRreader/internal/server"
)

func TestAppStage7OPDSEndToEnd(t *testing.T) {
	baseDir := t.TempDir()
	appPaths, err := paths.ResolveFromBase(baseDir)
	if err != nil {
		t.Fatalf("ResolveFromBase failed: %v", err)
	}
	conn, err := db.Open(appPaths.DBPath)
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	defer conn.Close()

	app := NewApp(appPaths)
	app.initStore(conn)

	coverPNG := makeTestPNG(120, 180)
	coverB64 := base64.StdEncoding.EncodeToString(coverPNG)
	fb2 := `<?xml version="1.0" encoding="utf-8"?>
<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0" xmlns:l="http://www.w3.org/1999/xlink">
  <description>
    <title-info>
      <author><first-name>Елена</first-name><last-name>Волкова</last-name></author>
      <book-title>Лабиринт снов</book-title>
      <sequence name="Сновидцы" number="1"/>
      <coverpage><image l:href="#cover.png"/></coverpage>
    </title-info>
  </description>
  <body>
    <section><title><p>Глава 1</p></title><p>Начало истории из OPDS-каталога.</p></section>
  </body>
  <binary id="cover.png" content-type="image/png">` + coverB64 + `</binary>
</FictionBook>`

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fw, err := zw.Create("labirint.fb2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte(fb2)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	fb2ZipBytes := zipBuf.Bytes()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/opds":
			w.Header().Set("Content-Type", "application/atom+xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Тестовый OPDS</title>
  <link rel="search" href="/opds/search?q={searchTerms}" type="application/atom+xml"/>
  <entry>
    <title>Фантастика</title>
    <link rel="subsection" href="/opds/sci-fi" type="application/atom+xml;profile=opds-catalog"/>
  </entry>
</feed>`))
		case "/opds/sci-fi", "/opds/search":
			w.Header().Set("Content-Type", "application/atom+xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Книги</title>
  <entry>
    <title>Лабиринт снов</title>
    <author><name>Елена Волкова</name></author>
    <summary>Магический лабиринт.</summary>
    <link rel="http://opds-spec.org/image/thumbnail" href="/covers/lab.png"/>
    <link rel="http://opds-spec.org/acquisition/open-access" type="application/fb2+zip" href="/dl/labirint"/>
  </entry>
</feed>`))
		case "/covers/lab.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(coverPNG)
		case "/dl/labirint":
			w.Header().Set("Content-Type", "application/fb2+zip")
			_, _ = w.Write(fb2ZipBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Seeded built-ins + save custom catalog
	initialCats, err := app.GetOPDSCatalogs()
	if err != nil || len(initialCats) != 2 {
		t.Fatalf("expected 2 built-in catalogs, got %d (err=%v)", len(initialCats), err)
	}

	cat, err := app.SaveOPDSCatalog(models.OPDSCatalog{
		Name: "Локальный стенд",
		URL:  srv.URL + "/opds",
	})
	if err != nil || cat.ID == 0 {
		t.Fatalf("SaveOPDSCatalog failed: %v", err)
	}

	// Browse root -> subsection -> search
	rootFeed, err := app.BrowseOPDS(cat.ID, "")
	if err != nil || len(rootFeed.Sections) != 1 || !rootFeed.CanSearch {
		t.Fatalf("BrowseOPDS root unexpected: %+v (err=%v)", rootFeed, err)
	}
	subFeed, err := app.BrowseOPDS(cat.ID, rootFeed.Sections[0].NavigateURL)
	if err != nil || len(subFeed.Books) != 1 {
		t.Fatalf("BrowseOPDS subsection unexpected: %+v (err=%v)", subFeed, err)
	}
	searchFeed, err := app.SearchOPDS(cat.ID, rootFeed.SearchURL, rootFeed.OpenSearchDescURL, "лабиринт")
	if err != nil || len(searchFeed.Books) != 1 {
		t.Fatalf("SearchOPDS unexpected: %+v (err=%v)", searchFeed, err)
	}

	// Cover proxy endpoint via AssetHandler
	handler := server.NewAssetHandlerWithOPDS(appPaths.FontsDir, appPaths.CoversDir, app.lookupBookAsset, app.lookupOPDSCover)
	coverReq := httptest.NewRequest(
		http.MethodGet,
		"/opds-cover?catalogId="+strconv.FormatInt(cat.ID, 10)+"&url="+url.QueryEscape(subFeed.Books[0].ThumbnailURL),
		nil,
	)
	coverRec := httptest.NewRecorder()
	handler.ServeHTTP(coverRec, coverReq)
	if coverRec.Code != http.StatusOK || coverRec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("OPDS cover proxy failed: code=%d ct=%q", coverRec.Code, coverRec.Header().Get("Content-Type"))
	}

	// Download & import into local library
	book, err := app.DownloadOPDSBook(
		cat.ID,
		subFeed.Books[0].Downloads[0].URL,
		subFeed.Books[0].Title,
		subFeed.Books[0].Downloads[0].Format,
	)
	if err != nil {
		t.Fatalf("DownloadOPDSBook failed: %v", err)
	}
	if book.Title != "Лабиринт снов" || book.Author != "Елена Волкова" || book.Series != "Сновидцы" || book.SeriesIndex != 1 {
		t.Fatalf("unexpected imported OPDS book metadata: %+v", book)
	}
	if book.CoverURL == "" {
		t.Errorf("expected resized local cover to be generated for imported OPDS book")
	}

	books, err := app.GetBooks()
	if err != nil || len(books) != 1 {
		t.Fatalf("expected 1 book in library, got %d (err=%v)", len(books), err)
	}
}
