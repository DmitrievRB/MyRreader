package lookup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"MyRreader/internal/models"
)

const (
	DefaultRuBaseURL      = "https://ru.wikipedia.org"
	DefaultEnBaseURL      = "https://en.wikipedia.org"
	DefaultUserAgent      = "MyRreader/1.3 (https://github.com/local/myrreader)"
	DefaultRequestTimeout = 2 * time.Second
	DefaultTotalTimeout   = 4500 * time.Millisecond
	DefaultCacheTTL       = 30 * 24 * time.Hour
	MaxQueryRunes         = 120

	sourceRuWikipedia = "ru.wikipedia.org"
	maxResponseBytes  = 1 << 20 // 1 MiB
)

var (
	ErrEmptyQuery   = errors.New("lookup: empty query")
	ErrQueryTooLong = errors.New("lookup: query too long")
)

// CacheStore persists normalized word lookup results locally.
type CacheStore interface {
	GetWordLookupCache(queryNorm string) (*models.WordLookupResult, error)
	SaveWordLookupCache(queryNorm string, res *models.WordLookupResult) error
}

// Client queries Russian Wikipedia (with English langlinks and search fallbacks).
type Client struct {
	RuBaseURL    string
	EnBaseURL    string
	UserAgent    string
	HTTPClient   *http.Client
	CacheTTL     time.Duration
	TotalTimeout time.Duration
	Now          func() time.Time
}

// NewClient constructs a Client configured with safe production defaults.
func NewClient() *Client {
	return &Client{
		RuBaseURL:    DefaultRuBaseURL,
		EnBaseURL:    DefaultEnBaseURL,
		UserAgent:    DefaultUserAgent,
		HTTPClient:   &http.Client{Timeout: DefaultRequestTimeout},
		CacheTTL:     DefaultCacheTTL,
		TotalTimeout: DefaultTotalTimeout,
		Now:          time.Now,
	}
}

const trimCutset = " \t\r\n«»\"'„“”‚‘.,:;!?()[]{}—–-…"

// NormalizeQuery trims outer whitespace/punctuation, collapses internal whitespace,
// and validates query length.
func NormalizeQuery(raw string) (string, error) {
	trimmed := strings.Trim(raw, trimCutset)
	if trimmed == "" {
		return "", ErrEmptyQuery
	}
	parts := strings.Fields(trimmed)
	if len(parts) == 0 {
		return "", ErrEmptyQuery
	}
	norm := strings.Join(parts, " ")
	if utf8.RuneCountInString(norm) > MaxQueryRunes {
		return "", ErrQueryTooLong
	}
	return norm, nil
}

// CacheKey returns the lower-cased SQLite cache key for a normalized query.
func CacheKey(norm string) string {
	return strings.ToLower(norm)
}

func isLatinOnly(s string) bool {
	hasLatin := false
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return false
		}
		if unicode.Is(unicode.Latin, r) {
			hasLatin = true
		}
	}
	return hasLatin
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: DefaultRequestTimeout}
}

func (c *Client) userAgent() string {
	if strings.TrimSpace(c.UserAgent) != "" {
		return c.UserAgent
	}
	return DefaultUserAgent
}

func (c *Client) ruBaseURL() string {
	b := strings.TrimRight(strings.TrimSpace(c.RuBaseURL), "/")
	if b == "" {
		return DefaultRuBaseURL
	}
	return b
}

func (c *Client) enBaseURL() string {
	b := strings.TrimRight(strings.TrimSpace(c.EnBaseURL), "/")
	if b == "" {
		return DefaultEnBaseURL
	}
	return b
}

func (c *Client) cacheTTL() time.Duration {
	if c.CacheTTL > 0 {
		return c.CacheTTL
	}
	return DefaultCacheTTL
}

func (c *Client) totalTimeout() time.Duration {
	if c.TotalTimeout > 0 {
		return c.TotalTimeout
	}
	return DefaultTotalTimeout
}

// Lookup resolves a word/phrase using local cache and Russian Wikipedia.
func (c *Client) Lookup(ctx context.Context, rawQuery string, store CacheStore) (*models.WordLookupResult, error) {
	norm, err := NormalizeQuery(rawQuery)
	if err != nil {
		return nil, err
	}
	key := CacheKey(norm)
	now := c.now()

	var stale *models.WordLookupResult
	if store != nil {
		if cached, cacheErr := store.GetWordLookupCache(key); cacheErr == nil && cached != nil {
			if t, parseErr := time.Parse(time.RFC3339, cached.CachedAt); parseErr == nil && now.Sub(t) <= c.cacheTTL() {
				cached.Query = norm
				cached.FromCache = true
				return cached, nil
			}
			stale = cached
		}
	}

	if ctx == nil {
		ctx = context.Background()
	}
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		ctx, cancel = context.WithTimeout(ctx, c.totalTimeout())
		defer cancel()
	}

	var firstErr error
	recordErr := func(e error) {
		if e != nil && firstErr == nil {
			firstErr = e
		}
	}

	// Attempt A: direct RU Wikipedia REST summary.
	res, err := c.fetchRuSummary(ctx, norm)
	recordErr(err)

	// Attempt B: for Latin-only queries, resolve Russian article title via EN langlinks.
	if res == nil && isLatinOnly(norm) {
		ruTitle, llErr := c.fetchEnToRuLanglink(ctx, norm)
		recordErr(llErr)
		if ruTitle != "" {
			r2, sErr := c.fetchRuSummary(ctx, ruTitle)
			recordErr(sErr)
			res = r2
		}
	}

	// Attempt C: fallback to RU Wikipedia search (handles inflections/cases).
	if res == nil {
		searchTitle, srErr := c.fetchRuSearchTitle(ctx, norm)
		recordErr(srErr)
		if searchTitle != "" {
			r3, sErr := c.fetchRuSummary(ctx, searchTitle)
			recordErr(sErr)
			res = r3
		}
	}

	if res != nil {
		res.Query = norm
		res.Source = sourceRuWikipedia
		res.CachedAt = now.UTC().Format(time.RFC3339)
		res.FromCache = false
		if store != nil {
			_ = store.SaveWordLookupCache(key, res)
		}
		return res, nil
	}

	if firstErr != nil {
		if stale != nil {
			stale.Query = norm
			stale.FromCache = true
			return stale, nil
		}
		return nil, firstErr
	}

	return &models.WordLookupResult{
		Query:  norm,
		Type:   "not_found",
		Source: sourceRuWikipedia,
	}, nil
}

type wikiSummaryResponse struct {
	Type        string `json:"type"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Extract     string `json:"extract"`
	ContentURLs struct {
		Desktop struct {
			Page string `json:"page"`
		} `json:"desktop"`
	} `json:"content_urls"`
}

func (c *Client) doGet(ctx context.Context, rawURL string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", c.userAgent())
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}

func (c *Client) fetchRuSummary(ctx context.Context, title string) (*models.WordLookupResult, error) {
	endpoint := fmt.Sprintf("%s/api/rest_v1/page/summary/%s?redirect=true", c.ruBaseURL(), url.PathEscape(title))
	status, body, err := c.doGet(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("ru wikipedia summary HTTP %d", status)
	}

	var parsed wikiSummaryResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode ru wikipedia summary: %w", err)
	}
	if strings.TrimSpace(parsed.Extract) == "" || parsed.Type == "no-extract" {
		return nil, nil
	}

	pageType := "standard"
	if parsed.Type == "disambiguation" {
		pageType = "disambiguation"
	}

	pageTitle := strings.TrimSpace(parsed.Title)
	if pageTitle == "" {
		pageTitle = title
	}
	pageURL := strings.TrimSpace(parsed.ContentURLs.Desktop.Page)
	if pageURL == "" {
		pageURL = fmt.Sprintf("%s/wiki/%s", c.ruBaseURL(), url.PathEscape(strings.ReplaceAll(pageTitle, " ", "_")))
	}

	return &models.WordLookupResult{
		Title:       pageTitle,
		Description: strings.TrimSpace(parsed.Description),
		Extract:     strings.TrimSpace(parsed.Extract),
		Type:        pageType,
		URL:         pageURL,
	}, nil
}

type enLanglinksResponse struct {
	Query struct {
		Pages map[string]struct {
			Langlinks []struct {
				Lang  string `json:"lang"`
				Title string `json:"*"`
			} `json:"langlinks"`
		} `json:"pages"`
	} `json:"query"`
}

func (c *Client) fetchEnToRuLanglink(ctx context.Context, term string) (string, error) {
	endpoint := fmt.Sprintf(
		"%s/w/api.php?action=query&titles=%s&prop=langlinks&lllang=ru&redirects=1&format=json",
		c.enBaseURL(),
		url.QueryEscape(term),
	)
	status, body, err := c.doGet(ctx, endpoint)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("en wikipedia langlinks HTTP %d", status)
	}

	var parsed enLanglinksResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("decode en wikipedia langlinks: %w", err)
	}
	for _, page := range parsed.Query.Pages {
		for _, ll := range page.Langlinks {
			if ll.Title = strings.TrimSpace(ll.Title); ll.Title != "" {
				return ll.Title, nil
			}
		}
	}
	return "", nil
}

type ruSearchResponse struct {
	Query struct {
		Search []struct {
			Title string `json:"title"`
		} `json:"search"`
	} `json:"query"`
}

func (c *Client) fetchRuSearchTitle(ctx context.Context, term string) (string, error) {
	endpoint := fmt.Sprintf(
		"%s/w/api.php?action=query&list=search&srsearch=%s&srlimit=1&format=json&utf8=1",
		c.ruBaseURL(),
		url.QueryEscape(term),
	)
	status, body, err := c.doGet(ctx, endpoint)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("ru wikipedia search HTTP %d", status)
	}

	var parsed ruSearchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("decode ru wikipedia search: %w", err)
	}
	if len(parsed.Query.Search) == 0 {
		return "", nil
	}
	return strings.TrimSpace(parsed.Query.Search[0].Title), nil
}
