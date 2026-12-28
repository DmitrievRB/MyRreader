package bookcache

import (
	"fmt"
	"strings"
	"testing"

	"MyRreader/internal/models"
	"MyRreader/internal/parser"
)

func TestBookCache_LRUEvictionAndChapters(t *testing.T) {
	loads := 0
	cache := New(2, func(bookID int64) (*parser.ParsedBook, error) {
		loads++
		return &parser.ParsedBook{
			Title:      fmt.Sprintf("Book %d", bookID),
			TotalChars: 30,
			Chapters: []parser.Chapter{
				{Index: 0, ID: "ch-0", Title: "Ch1", HTML: "<p>AAA</p>", PlainText: "AAA", CharLength: 10},
				{Index: 1, ID: "ch-1", Title: "Ch2", HTML: "<p>BBB</p>", PlainText: "BBB", CharLength: 20},
			},
			Assets: map[string]parser.Asset{
				"img.png": {ID: "img.png", ContentType: "image/png", Data: []byte{1, 2, 3}},
			},
		}, nil
	})

	// Load book 1 & 2
	if _, err := cache.GetOrLoad(1); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.GetOrLoad(2); err != nil {
		t.Fatal(err)
	}
	if loads != 2 || cache.Len() != 2 {
		t.Fatalf("expected 2 loads & len 2, got loads=%d len=%d", loads, cache.Len())
	}

	// Touch book 1 -> book 2 becomes LRU
	ch, err := cache.GetChapter(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if ch.StartChar != 10 || ch.CharLength != 20 || ch.TotalChars != 30 {
		t.Errorf("unexpected chapter bounds: %+v", ch)
	}
	if loads != 2 {
		t.Errorf("expected cache hit for book 1, got loads=%d", loads)
	}

	// Load book 3 -> evicts book 2 (book 1 stays)
	if _, err := cache.GetOrLoad(3); err != nil {
		t.Fatal(err)
	}
	if cache.Len() != 2 {
		t.Fatalf("expected len 2 after eviction, got %d", cache.Len())
	}
	if _, ok := cache.Get(1); !ok {
		t.Errorf("expected book 1 to remain in cache")
	}
	if _, ok := cache.Get(2); ok {
		t.Errorf("expected book 2 to be evicted")
	}

	// Asset lookup triggers reload for evicted book 2
	asset, ok := cache.GetAsset(2, "img.png")
	if !ok || asset.ContentType != "image/png" || len(asset.Data) != 3 {
		t.Errorf("expected lazy reload for GetAsset(2): ok=%v asset=%+v", ok, asset)
	}

	cache.Evict(2)
	if _, ok := cache.Get(2); ok {
		t.Errorf("expected book 2 evicted after Evict(2)")
	}
}

func TestBookCache_SearchAndFootnote(t *testing.T) {
	cache := New(2, func(bookID int64) (*parser.ParsedBook, error) {
		return &parser.ParsedBook{
			Title: "Поиск",
			Chapters: []parser.Chapter{
				{Index: 0, ID: "ch-0", Title: "Глава 1", PlainText: "Белый парус в тумане. Парус одинокий.", CharLength: 37},
				{Index: 1, ID: "ch-1", Title: "Глава 2", PlainText: "На горизонте показался ПАРУС.", CharLength: 29},
			},
			Notes: map[string]models.FootnoteContent{
				"n1": {ID: "n1", Title: "1", HTML: "<p>Пояснение</p>", Text: "Пояснение"},
			},
		}, nil
	})

	matches, err := cache.SearchBook(1, "парус", 50)
	if err != nil {
		t.Fatalf("SearchBook failed: %v", err)
	}
	if len(matches) != 3 {
		t.Fatalf("got %d matches, want 3: %+v", len(matches), matches)
	}
	if matches[0].ChapterIdx != 0 || matches[0].CharOffset != 6 || !strings.Contains(matches[0].TextAnchor, "парус") {
		t.Errorf("unexpected match[0]: %+v", matches[0])
	}
	if matches[2].ChapterIdx != 1 || matches[2].MatchText != "ПАРУС" {
		t.Errorf("unexpected match[2]: %+v", matches[2])
	}

	// Short query returns empty
	short, err := cache.SearchBook(1, "п", 50)
	if err != nil || len(short) != 0 {
		t.Errorf("expected 0 matches for 1-char query, got %d (err=%v)", len(short), err)
	}

	note, err := cache.GetFootnote(1, "#n1")
	if err != nil || note.Text != "Пояснение" {
		t.Errorf("GetFootnote failed: %+v (err=%v)", note, err)
	}
}
