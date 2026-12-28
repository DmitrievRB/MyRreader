package bookcache

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"unicode"

	"MyRreader/internal/models"
	"MyRreader/internal/parser"
)

// DefaultCapacity keeps the 2 most recently opened books in RAM per ADR-004.
const DefaultCapacity = 2

// BookLoader loads and parses a book by its database ID on cache miss.
type BookLoader func(bookID int64) (*parser.ParsedBook, error)

// CachedBook stores a parsed book and precomputed chapter offsets in RAM.
type CachedBook struct {
	BookID    int64
	Parsed    *parser.ParsedBook
	Summaries []models.ChapterSummary
}

// BookCache is a thread-safe bounded LRU cache of parsed books.
type BookCache struct {
	mu       sync.Mutex
	capacity int
	loader   BookLoader
	entries  []*CachedBook // index 0 is most-recently-used
}

// New creates a BookCache holding up to capacity books (defaults to DefaultCapacity if <= 0).
func New(capacity int, loader BookLoader) *BookCache {
	if capacity <= 0 {
		capacity = DefaultCapacity
	}
	return &BookCache{
		capacity: capacity,
		loader:   loader,
	}
}

// SetLoader attaches or replaces the lazy loader used on cache misses.
func (c *BookCache) SetLoader(loader BookLoader) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loader = loader
}

// Len returns the number of books currently cached in RAM.
func (c *BookCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Get returns a cached book and marks it as most-recently-used.
func (c *BookCache) Get(bookID int64) (*CachedBook, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.getLocked(bookID)
}

// Put stores parsed book in cache (evicting LRU entry if over capacity).
func (c *BookCache) Put(bookID int64, parsed *parser.ParsedBook) *CachedBook {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.putLocked(bookID, parsed)
}

// GetOrLoad returns the cached book or loads it via the configured loader.
func (c *BookCache) GetOrLoad(bookID int64) (*CachedBook, error) {
	c.mu.Lock()
	if cb, ok := c.getLocked(bookID); ok {
		c.mu.Unlock()
		return cb, nil
	}
	loader := c.loader
	c.mu.Unlock()

	if loader == nil {
		return nil, fmt.Errorf("book %d not cached and no loader configured", bookID)
	}
	parsed, err := loader(bookID)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if cb, ok := c.getLocked(bookID); ok {
		return cb, nil
	}
	return c.putLocked(bookID, parsed), nil
}

// Evict removes bookID from the RAM cache.
func (c *BookCache) Evict(bookID int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, e := range c.entries {
		if e.BookID == bookID {
			c.entries = append(c.entries[:i], c.entries[i+1:]...)
			return
		}
	}
}

// Clear removes all cached books.
func (c *BookCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = nil
}

// GetChapter returns a single ChapterContent from the RAM cache (loading if needed).
func (c *BookCache) GetChapter(bookID int64, chapterIdx int) (*models.ChapterContent, error) {
	cb, err := c.GetOrLoad(bookID)
	if err != nil {
		return nil, err
	}
	if len(cb.Parsed.Chapters) == 0 {
		return &models.ChapterContent{
			BookID: bookID,
			Index:  0,
			ID:     "ch-0",
			Title:  cb.Parsed.Title,
			HTML:   `<section class="fb2-section" id="ch-0" data-chapter-idx="0"><p>Книга пуста.</p></section>`,
		}, nil
	}
	if chapterIdx < 0 {
		chapterIdx = 0
	}
	if chapterIdx >= len(cb.Parsed.Chapters) {
		chapterIdx = len(cb.Parsed.Chapters) - 1
	}

	ch := cb.Parsed.Chapters[chapterIdx]
	sum := cb.Summaries[chapterIdx]
	return &models.ChapterContent{
		BookID:     bookID,
		Index:      ch.Index,
		ID:         ch.ID,
		Title:      ch.Title,
		HTML:       ch.HTML,
		CharLength: ch.CharLength,
		StartChar:  sum.StartChar,
		TotalChars: cb.Parsed.TotalChars,
		StartPct:   sum.StartPct,
		EndPct:     sum.EndPct,
	}, nil
}

// GetAsset returns an extracted media asset for bookID (loading the book into RAM if evicted).
func (c *BookCache) GetAsset(bookID int64, assetID string) (parser.Asset, bool) {
	cb, err := c.GetOrLoad(bookID)
	if err != nil || cb == nil || cb.Parsed == nil {
		return parser.Asset{}, false
	}
	asset, ok := cb.Parsed.Assets[assetID]
	return asset, ok
}

// GetFootnote returns a parsed FB2 footnote/endnote by ID (with or without leading '#').
func (c *BookCache) GetFootnote(bookID int64, noteID string) (*models.FootnoteContent, error) {
	cb, err := c.GetOrLoad(bookID)
	if err != nil {
		return nil, err
	}
	cleanID := strings.TrimPrefix(strings.TrimSpace(noteID), "#")
	if cleanID == "" || cb.Parsed == nil || cb.Parsed.Notes == nil {
		return nil, fmt.Errorf("footnote %q not found", noteID)
	}
	note, ok := cb.Parsed.Notes[cleanID]
	if !ok {
		return nil, fmt.Errorf("footnote %q not found", noteID)
	}
	return &note, nil
}

// SearchBook performs a case-insensitive full-text search across all chapters of bookID.
func (c *BookCache) SearchBook(bookID int64, query string, maxResults int) ([]models.SearchMatch, error) {
	qRunes := []rune(strings.ToLower(strings.TrimSpace(query)))
	if len(qRunes) < 2 {
		return []models.SearchMatch{}, nil
	}
	if maxResults <= 0 {
		maxResults = 100
	}
	const maxPerChapter = 20

	cb, err := c.GetOrLoad(bookID)
	if err != nil {
		return nil, err
	}

	var results []models.SearchMatch
	for _, ch := range cb.Parsed.Chapters {
		if len(results) >= maxResults {
			break
		}
		plainRunes := []rune(ch.PlainText)
		if len(plainRunes) < len(qRunes) {
			continue
		}
		lowerRunes := make([]rune, len(plainRunes))
		for i, r := range plainRunes {
			lowerRunes[i] = unicode.ToLower(r)
		}

		chHits := 0
		for pos := 0; pos <= len(lowerRunes)-len(qRunes); {
			if runesMatchAt(lowerRunes, pos, qRunes) {
				results = append(results, buildSearchMatch(ch, plainRunes, pos, len(qRunes)))
				chHits++
				if len(results) >= maxResults || chHits >= maxPerChapter {
					break
				}
				pos += len(qRunes)
			} else {
				pos++
			}
		}
	}
	if results == nil {
		return []models.SearchMatch{}, nil
	}
	return results, nil
}

func runesMatchAt(haystack []rune, pos int, needle []rune) bool {
	for i, nr := range needle {
		if haystack[pos+i] != nr {
			return false
		}
	}
	return true
}

func buildSearchMatch(ch parser.Chapter, plainRunes []rune, pos, matchLen int) models.SearchMatch {
	n := len(plainRunes)
	// TextQuoteSelector: prefix (24) + anchor (48) + suffix (24)
	prefixStart := max(0, pos-24)
	anchorEnd := min(n, pos+48)
	suffixEnd := min(n, anchorEnd+24)
	sel := models.TextQuoteSelector{
		Prefix: string(plainRunes[prefixStart:pos]),
		Anchor: string(plainRunes[pos:anchorEnd]),
		Suffix: string(plainRunes[anchorEnd:suffixEnd]),
	}
	anchorJSON, _ := json.Marshal(sel)

	snipStart := max(0, pos-40)
	snipEnd := min(n, pos+matchLen+60)
	snippet := collapseSpaces(string(plainRunes[snipStart:snipEnd]))
	if snipStart > 0 {
		snippet = "…" + snippet
	}
	if snipEnd < n {
		snippet = snippet + "…"
	}

	return models.SearchMatch{
		ChapterIdx:   ch.Index,
		ChapterTitle: ch.Title,
		CharOffset:   pos,
		TextAnchor:   string(anchorJSON),
		Snippet:      snippet,
		MatchText:    string(plainRunes[pos : pos+matchLen]),
	}
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// BuildManifest constructs a lightweight BookManifest without chapter HTML bodies.
func BuildManifest(book models.Book, cb *CachedBook) *models.BookManifest {
	summaries := make([]models.ChapterSummary, len(cb.Summaries))
	copy(summaries, cb.Summaries)
	return &models.BookManifest{
		Book:       book,
		TOC:        cb.Parsed.TOC,
		Chapters:   summaries,
		TotalChars: cb.Parsed.TotalChars,
	}
}

func (c *BookCache) getLocked(bookID int64) (*CachedBook, bool) {
	for i, e := range c.entries {
		if e.BookID == bookID {
			if i > 0 {
				copy(c.entries[1:i+1], c.entries[0:i])
				c.entries[0] = e
			}
			return e, true
		}
	}
	return nil, false
}

func (c *BookCache) putLocked(bookID int64, parsed *parser.ParsedBook) *CachedBook {
	cb := &CachedBook{
		BookID:    bookID,
		Parsed:    parsed,
		Summaries: buildSummaries(parsed),
	}
	// Replace if already present
	for i, e := range c.entries {
		if e.BookID == bookID {
			c.entries = append(c.entries[:i], c.entries[i+1:]...)
			break
		}
	}
	c.entries = append([]*CachedBook{cb}, c.entries...)
	if len(c.entries) > c.capacity {
		c.entries = c.entries[:c.capacity]
	}
	return cb
}

func buildSummaries(parsed *parser.ParsedBook) []models.ChapterSummary {
	total := parsed.TotalChars
	out := make([]models.ChapterSummary, len(parsed.Chapters))
	offset := 0
	for i, ch := range parsed.Chapters {
		startPct := 0.0
		endPct := 0.0
		if total > 0 {
			startPct = float64(offset) / float64(total) * 100.0
			endPct = float64(offset+ch.CharLength) / float64(total) * 100.0
		}
		out[i] = models.ChapterSummary{
			Index:      ch.Index,
			ID:         ch.ID,
			Title:      ch.Title,
			CharLength: ch.CharLength,
			StartChar:  offset,
			StartPct:   startPct,
			EndPct:     endPct,
		}
		offset += ch.CharLength
	}
	return out
}
