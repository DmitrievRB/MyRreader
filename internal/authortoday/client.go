package authortoday

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultAPIBaseURL   = "https://api.author.today/v1/catalog/search"
	defaultCoverBaseURL = "https://cm.author.today/content"
	defaultWorkBaseURL  = "https://author.today/work"

	catalogCacheTTL = 5 * time.Minute
	coverCacheTTL   = 30 * time.Minute
	maxCoverEntries = 160
	maxCoverBytes   = 2 << 20 // 2 MB
	maxCatalogBytes = 4 << 20 // 4 MB
)

// Book represents a simplified Author.Today work item returned to the Wails frontend.
type Book struct {
	ID           int64    `json:"id"`
	Title        string   `json:"title"`
	Author       string   `json:"author"`
	SeriesTitle  string   `json:"seriesTitle"`
	Annotation   string   `json:"annotation"`
	CoverPath    string   `json:"coverPath"`
	CoverURL     string   `json:"coverUrl"`
	WorkURL      string   `json:"workUrl"`
	Price        *float64 `json:"price"`
	Discount     *float64 `json:"discount"`
	Status       string   `json:"status"`
	LikeCount    int      `json:"likeCount"`
	ViewCount    int      `json:"viewCount"`
	CommentCount int      `json:"commentCount"`
	TextLength   int      `json:"textLength"`
	IsExclusive  bool     `json:"isExclusive"`
	AdultOnly    bool     `json:"adultOnly"`
	Tags         []string `json:"tags"`
}

// CatalogResponse represents a paginated Author.Today catalog slice.
type CatalogResponse struct {
	Category   string `json:"category"`
	Page       int    `json:"page"`
	IsLastPage bool   `json:"isLastPage"`
	TotalCount int    `json:"totalCount"`
	Items      []Book `json:"items"`
	FetchedAt  int64  `json:"fetchedAt"`
}

type catalogCacheEntry struct {
	resp      *CatalogResponse
	expiresAt time.Time
}

type coverCacheEntry struct {
	contentType string
	data        []byte
	expiresAt   time.Time
}

// Client fetches Author.Today public catalog lists and cover images with in-memory caching.
type Client struct {
	httpClient   *http.Client
	apiBaseURL   string
	coverBaseURL string
	workBaseURL  string

	catalogMu    sync.RWMutex
	catalogCache map[string]catalogCacheEntry

	coverMu    sync.RWMutex
	coverCache map[string]coverCacheEntry
}

// NewClient constructs a production Author.Today API client.
func NewClient() *Client {
	return newClientWithBaseURLs(defaultAPIBaseURL, defaultCoverBaseURL, defaultWorkBaseURL)
}

func newClientWithBaseURLs(apiBaseURL, coverBaseURL, workBaseURL string) *Client {
	return &Client{
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
		apiBaseURL:   strings.TrimRight(apiBaseURL, "/"),
		coverBaseURL: strings.TrimRight(coverBaseURL, "/"),
		workBaseURL:  strings.TrimRight(workBaseURL, "/"),
		catalogCache: make(map[string]catalogCacheEntry),
		coverCache:   make(map[string]coverCacheEntry),
	}
}

type apiSearchResponse struct {
	IsLastPage     bool            `json:"isLastPage"`
	RealTotalCount int             `json:"realTotalCount"`
	ErrorMessage   string          `json:"errorMessage"`
	SearchResults  []apiSearchItem `json:"searchResults"`
}

type apiSearchItem struct {
	ID           int64    `json:"id"`
	Title        string   `json:"title"`
	Annotation   string   `json:"annotation"`
	AuthorFIO    string   `json:"authorFIO"`
	AuthorUser   string   `json:"authorUserName"`
	CoAuthorFIO  string   `json:"coAuthorFIO"`
	SeriesTitle  string   `json:"seriesTitle"`
	CoverURL     string   `json:"coverUrl"`
	ViewCount    int      `json:"viewCount"`
	CommentCount int      `json:"commentCount"`
	TextLength   int      `json:"textLength"`
	LikeCount    int      `json:"likeCount"`
	Price        *float64 `json:"price"`
	Discount     *float64 `json:"discount"`
	Status       string   `json:"status"`
	IsExclusive  bool     `json:"isExclusive"`
	AdultOnly    bool     `json:"adultOnly"`
	Tags         []string `json:"tags"`
}

// FetchCatalog returns either "popular" or "bestsellers" works from Author.Today.
func (c *Client) FetchCatalog(ctx context.Context, category string, page int, forceRefresh bool) (*CatalogResponse, error) {
	normCat := normalizeCategory(category)
	if page < 1 {
		page = 1
	}

	cacheKey := fmt.Sprintf("%s:%d", normCat, page)
	if !forceRefresh {
		c.catalogMu.RLock()
		entry, ok := c.catalogCache[cacheKey]
		c.catalogMu.RUnlock()
		if ok && time.Now().Before(entry.expiresAt) && entry.resp != nil {
			return entry.resp, nil
		}
	}

	u, err := url.Parse(c.apiBaseURL)
	if err != nil {
		return nil, fmt.Errorf("некорректный URL API Author.Today: %w", err)
	}
	q := u.Query()
	q.Set("sorting", "popular")
	q.Set("page", strconv.Itoa(page))
	if normCat == "bestsellers" {
		q.Set("access", "paid")
		q.Set("state", "finished")
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer guest")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MyRreader/1.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ошибка запроса к Author.Today: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Author.Today вернул статус HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes))
	if err != nil {
		return nil, fmt.Errorf("ошибка чтения ответа Author.Today: %w", err)
	}

	var parsed apiSearchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("ошибка разбора JSON Author.Today: %w", err)
	}
	if strings.TrimSpace(parsed.ErrorMessage) != "" {
		return nil, fmt.Errorf("Author.Today: %s", strings.TrimSpace(parsed.ErrorMessage))
	}

	items := make([]Book, 0, len(parsed.SearchResults))
	for _, raw := range parsed.SearchResults {
		author := strings.TrimSpace(raw.AuthorFIO)
		if author == "" {
			author = strings.TrimSpace(raw.AuthorUser)
		}
		if co := strings.TrimSpace(raw.CoAuthorFIO); co != "" {
			if author != "" {
				author = author + ", " + co
			} else {
				author = co
			}
		}
		if author == "" {
			author = "Неизвестный автор"
		}

		relCover := normalizeCoverPath(raw.CoverURL, c.coverBaseURL)
		coverURL := ""
		if relCover != "" {
			coverURL = "/at-cover?path=" + url.QueryEscape(relCover)
		}

		tags := make([]string, 0, len(raw.Tags))
		for _, t := range raw.Tags {
			if trimmed := strings.TrimSpace(t); trimmed != "" {
				tags = append(tags, trimmed)
			}
		}

		items = append(items, Book{
			ID:           raw.ID,
			Title:        strings.TrimSpace(raw.Title),
			Author:       author,
			SeriesTitle:  strings.TrimSpace(raw.SeriesTitle),
			Annotation:   cleanHTMLAnnotation(raw.Annotation),
			CoverPath:    relCover,
			CoverURL:     coverURL,
			WorkURL:      fmt.Sprintf("%s/%d", c.workBaseURL, raw.ID),
			Price:        raw.Price,
			Discount:     raw.Discount,
			Status:       strings.TrimSpace(raw.Status),
			LikeCount:    raw.LikeCount,
			ViewCount:    raw.ViewCount,
			CommentCount: raw.CommentCount,
			TextLength:   raw.TextLength,
			IsExclusive:  raw.IsExclusive,
			AdultOnly:    raw.AdultOnly,
			Tags:         tags,
		})
	}

	out := &CatalogResponse{
		Category:   normCat,
		Page:       page,
		IsLastPage: parsed.IsLastPage,
		TotalCount: parsed.RealTotalCount,
		Items:      items,
		FetchedAt:  time.Now().Unix(),
	}

	c.catalogMu.Lock()
	c.catalogCache[cacheKey] = catalogCacheEntry{
		resp:      out,
		expiresAt: time.Now().Add(catalogCacheTTL),
	}
	c.catalogMu.Unlock()

	return out, nil
}

// FetchCover downloads and caches a resized book cover from the Author.Today CDN.
func (c *Client) FetchCover(ctx context.Context, relPath string) (string, []byte, bool) {
	cleanPath, ok := validateCoverPath(relPath)
	if !ok {
		return "", nil, false
	}

	c.coverMu.RLock()
	cached, found := c.coverCache[cleanPath]
	c.coverMu.RUnlock()
	if found && time.Now().Before(cached.expiresAt) && len(cached.data) > 0 {
		return cached.contentType, cached.data, true
	}

	targetURL := fmt.Sprintf("%s/%s?width=180&height=270&rmode=max", c.coverBaseURL, cleanPath)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", nil, false
	}
	req.Header.Set("User-Agent", "MyRreader/1.0")

	resp, err := c.httpClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return "", nil, false
	}
	defer resp.Body.Close()

	ct := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if idx := strings.Index(ct, ";"); idx >= 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	if ct != "" && !strings.HasPrefix(strings.ToLower(ct), "image/") {
		return "", nil, false
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCoverBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxCoverBytes {
		return "", nil, false
	}
	if ct == "" {
		ct = "image/jpeg"
	}

	c.coverMu.Lock()
	if len(c.coverCache) >= maxCoverEntries {
		now := time.Now()
		for k, v := range c.coverCache {
			if now.After(v.expiresAt) {
				delete(c.coverCache, k)
			}
		}
		if len(c.coverCache) >= maxCoverEntries {
			for k := range c.coverCache {
				delete(c.coverCache, k)
				break
			}
		}
	}
	c.coverCache[cleanPath] = coverCacheEntry{
		contentType: ct,
		data:        data,
		expiresAt:   time.Now().Add(coverCacheTTL),
	}
	c.coverMu.Unlock()

	return ct, data, true
}

func normalizeCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "bestsellers", "bestseller":
		return "bestsellers"
	default:
		return "popular"
	}
}

func normalizeCoverPath(raw string, coverBaseURL string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if coverBaseURL != "" && strings.HasPrefix(s, coverBaseURL) {
		s = strings.TrimPrefix(s, coverBaseURL)
	}
	s = strings.TrimPrefix(s, defaultCoverBaseURL)
	if idx := strings.IndexAny(s, "?#"); idx >= 0 {
		s = s[:idx]
	}
	s = strings.TrimLeft(s, "/")
	clean, ok := validateCoverPath(s)
	if !ok {
		return ""
	}
	return clean
}

var validCoverPathRe = regexp.MustCompile(`^[a-zA-Z0-9/_.-]+$`)

func validateCoverPath(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 256 {
		return "", false
	}
	if strings.HasPrefix(s, "/") || strings.Contains(s, "..") || strings.Contains(s, `\`) || strings.Contains(s, "://") {
		return "", false
	}
	if strings.ContainsAny(s, "?#") {
		return "", false
	}
	if !validCoverPathRe.MatchString(s) {
		return "", false
	}
	return s, true
}

var (
	blockBreakRe = regexp.MustCompile(`(?i)<\s*(br\s*/?|/p|/div|/li)\s*>`)
	htmlTagRe    = regexp.MustCompile(`<[^>]+>`)
	multiSpaceRe = regexp.MustCompile(`[ \t\r]+`)
	multiNLRe    = regexp.MustCompile(`\n{3,}`)
)

func cleanHTMLAnnotation(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	s := blockBreakRe.ReplaceAllString(raw, "\n")
	s = htmlTagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	lines := strings.Split(s, "\n")
	cleaned := make([]string, 0, len(lines))
	for _, ln := range lines {
		ln = multiSpaceRe.ReplaceAllString(strings.TrimSpace(ln), " ")
		if ln != "" {
			cleaned = append(cleaned, ln)
		}
	}
	out := strings.Join(cleaned, "\n")
	out = multiNLRe.ReplaceAllString(out, "\n\n")
	return strings.TrimSpace(out)
}
