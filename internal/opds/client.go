package opds

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"MyRreader/internal/models"
)

const (
	defaultUserAgent  = "MyRreader/1.0 (OPDS 1.2)"
	maxFeedBytes      = 16 * 1024 * 1024
	maxOSDXBytes      = 512 * 1024
	maxCoverBytes     = 2 * 1024 * 1024
	maxBookBytes      = 250 * 1024 * 1024
	maxCoverCacheSize = 128
	coverCacheTTL     = 15 * time.Minute
)

// Client handles HTTP requests, OpenSearch resolution, cover proxying, and book downloads for OPDS 1.2 catalogs.
type Client struct {
	httpClient *http.Client
	coverSem   chan struct{}

	osdxMu    sync.RWMutex
	osdxCache map[string]string

	coverMu    sync.Mutex
	coverCache map[string]cachedCover
	coverOrder []string
}

type cachedCover struct {
	contentType string
	data        []byte
	expiresAt   time.Time
}

type catalogURLContextKey struct{}

// NewClient constructs a configured OPDS HTTP client with timeouts, redirect policy, cover cache, and concurrency limits.
func NewClient() *Client {
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 120 * time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
	}
	return &Client{
		httpClient: &http.Client{
			Transport: transport,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return fmt.Errorf("слишком много редиректов OPDS")
				}
				scheme := strings.ToLower(req.URL.Scheme)
				if scheme != "http" && scheme != "https" {
					return fmt.Errorf("недопустимая схема редиректа: %s", req.URL.Scheme)
				}
				if catURL, ok := req.Context().Value(catalogURLContextKey{}).(string); ok {
					if !credentialsAllowedFor(catURL, req.URL) {
						req.Header.Del("Authorization")
					}
				}
				return nil
			},
		},
		coverSem:   make(chan struct{}, 6),
		osdxCache:  make(map[string]string),
		coverCache: make(map[string]cachedCover),
	}
}

// NormalizeCatalogURL validates an OPDS catalog URL and prepends a scheme when omitted.
func NormalizeCatalogURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("URL каталога не может быть пустым")
	}
	if !strings.Contains(trimmed, "://") {
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "localhost") || strings.HasPrefix(lower, "127.0.0.1") || strings.HasPrefix(lower, "[::1]") {
			trimmed = "http://" + trimmed
		} else {
			trimmed = "https://" + trimmed
		}
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("некорректный URL каталога: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("поддерживаются только протоколы http:// и https://")
	}
	if u.Host == "" {
		return "", fmt.Errorf("не указан адрес сервера в URL каталога")
	}
	return u.String(), nil
}

// FetchFeed downloads and parses an OPDS catalog page.
func (c *Client) FetchFeed(ctx context.Context, catalog models.OPDSCatalog, targetURL string) (*Feed, error) {
	rawURL := strings.TrimSpace(targetURL)
	if rawURL == "" {
		rawURL = catalog.URL
	}
	normURL, err := validateHTTPURL(rawURL)
	if err != nil {
		return nil, err
	}

	reqCtx, cancel := withDefaultTimeout(ctx, 120*time.Second)
	defer cancel()

	body, finalURL, _, err := c.doGet(reqCtx, catalog, normURL, "application/atom+xml, application/xml, text/xml;q=0.9, */*;q=0.8", maxFeedBytes)
	if err != nil {
		return nil, err
	}
	return ParseFeed(body, finalURL)
}

// Search executes an OpenSearch query against the catalog using known links or falling back to the catalog root.
func (c *Client) Search(ctx context.Context, catalog models.OPDSCatalog, searchURL, osdxURL, query string) (*Feed, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, fmt.Errorf("введите поисковый запрос")
	}

	tmpl := strings.TrimSpace(searchURL)
	if tmpl == "" && strings.TrimSpace(osdxURL) != "" {
		resolved, err := c.resolveOpenSearchTemplate(ctx, catalog, osdxURL)
		if err != nil {
			return nil, err
		}
		tmpl = resolved
	}

	if tmpl == "" {
		rootFeed, err := c.FetchFeed(ctx, catalog, catalog.URL)
		if err != nil {
			return nil, fmt.Errorf("не удалось загрузить корень каталога для поиска: %w", err)
		}
		if rootFeed.SearchURL != "" {
			tmpl = rootFeed.SearchURL
		} else if rootFeed.OpenSearchDescURL != "" {
			resolved, err := c.resolveOpenSearchTemplate(ctx, catalog, rootFeed.OpenSearchDescURL)
			if err != nil {
				return nil, err
			}
			tmpl = resolved
		}
	}

	if tmpl == "" {
		return nil, fmt.Errorf("этот OPDS-каталог не поддерживает поиск (OpenSearch не найден)")
	}

	builtURL, err := BuildSearchURL(tmpl, q)
	if err != nil {
		return nil, err
	}
	feed, err := c.FetchFeed(ctx, catalog, builtURL)
	if err != nil {
		return nil, err
	}
	augmentFlibustaSeriesSearch(feed, q)
	return feed, nil
}

// augmentFlibustaSeriesSearch adds a "Поиск серий" subsection to Flibusta's OPDS search menu,
// because Flibusta's /opds/search only lists authors & books while /opds/sequences/<prefix> serves series search.
func augmentFlibustaSeriesSearch(feed *Feed, query string) {
	if feed == nil || len(feed.Books) > 0 || len(feed.Sections) == 0 {
		return
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return
	}

	var sampleURL string
	for _, sec := range feed.Sections {
		nav := strings.ToLower(sec.NavigateURL)
		if strings.Contains(nav, "/sequences/") || strings.EqualFold(strings.TrimSpace(sec.Title), "Поиск серий") {
			return
		}
		if sampleURL == "" && (strings.Contains(nav, "searchtype=authors") || strings.Contains(nav, "searchtype=books")) {
			sampleURL = sec.NavigateURL
		}
	}
	if sampleURL == "" {
		return
	}

	u, err := url.Parse(sampleURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return
	}
	basePrefix := strings.TrimSuffix(u.Path, "/search")
	if basePrefix == u.Path {
		return
	}
	seqURL := fmt.Sprintf("%s://%s%s/sequences/%s", u.Scheme, u.Host, basePrefix, url.PathEscape(q))

	feed.Sections = append(feed.Sections, Entry{
		ID:          "tag:search:sequences",
		Title:       "Поиск серий",
		Summary:     "Поиск книжных серий по началу названия",
		NavigateURL: seqURL,
	})
}

func (c *Client) resolveOpenSearchTemplate(ctx context.Context, catalog models.OPDSCatalog, osdxURL string) (string, error) {
	normURL, err := validateHTTPURL(osdxURL)
	if err != nil {
		return "", err
	}

	cacheKey := fmt.Sprintf("%d|%s", catalog.ID, normURL)
	c.osdxMu.RLock()
	cached, ok := c.osdxCache[cacheKey]
	c.osdxMu.RUnlock()
	if ok && cached != "" {
		return cached, nil
	}

	reqCtx, cancel := withDefaultTimeout(ctx, 30*time.Second)
	defer cancel()

	body, finalURL, _, err := c.doGet(reqCtx, catalog, normURL, "application/opensearchdescription+xml, application/xml, text/xml;q=0.9, */*;q=0.8", maxOSDXBytes)
	if err != nil {
		return "", fmt.Errorf("ошибка загрузки описания поиска: %w", err)
	}
	tmpl, err := ParseOpenSearch(body, finalURL)
	if err != nil {
		return "", err
	}

	c.osdxMu.Lock()
	c.osdxCache[cacheKey] = tmpl
	c.osdxMu.Unlock()
	return tmpl, nil
}

// FetchCover downloads and caches an OPDS cover image with Basic Auth and size/MIME validation.
func (c *Client) FetchCover(ctx context.Context, catalog models.OPDSCatalog, imageURL string) (string, []byte, error) {
	normURL, err := validateHTTPURL(imageURL)
	if err != nil {
		return "", nil, err
	}

	cacheKey := fmt.Sprintf("%d|%s", catalog.ID, normURL)
	if ct, data, ok := c.getCachedCover(cacheKey); ok {
		return ct, data, nil
	}

	select {
	case c.coverSem <- struct{}{}:
		defer func() { <-c.coverSem }()
	case <-ctx.Done():
		return "", nil, ctx.Err()
	}

	// Re-check cache after acquiring semaphore
	if ct, data, ok := c.getCachedCover(cacheKey); ok {
		return ct, data, nil
	}

	reqCtx, cancel := withDefaultTimeout(ctx, 15*time.Second)
	defer cancel()

	data, _, ct, err := c.doGet(reqCtx, catalog, normURL, "image/*,*/*;q=0.8", maxCoverBytes)
	if err != nil {
		return "", nil, err
	}
	if len(data) == 0 {
		return "", nil, fmt.Errorf("пустая обложка")
	}

	if idx := strings.IndexByte(ct, ';'); idx >= 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	ct = strings.ToLower(strings.TrimSpace(ct))
	if !strings.HasPrefix(ct, "image/") {
		detected := http.DetectContentType(data)
		if strings.HasPrefix(detected, "image/") {
			ct = detected
		} else {
			return "", nil, fmt.Errorf("некорректный MIME-тип обложки: %s", ct)
		}
	}

	c.putCachedCover(cacheKey, ct, data)
	return ct, data, nil
}

// DownloadBookToDir streams an OPDS book file into destDir, verifies it is a supported ebook
// (.fb2.zip, .fb2, or .epub), and returns the final local file path ready for ImportBook.
func (c *Client) DownloadBookToDir(
	ctx context.Context,
	catalog models.OPDSCatalog,
	downloadURL string,
	destDir string,
	suggestedTitle string,
	formatHint string,
) (string, error) {
	normURL, err := validateHTTPURL(downloadURL)
	if err != nil {
		return "", err
	}

	reqCtx, cancel := withDefaultTimeout(ctx, 5*time.Minute)
	defer cancel()
	reqCtx = context.WithValue(reqCtx, catalogURLContextKey{}, catalog.URL)

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, normURL, nil)
	if err != nil {
		return "", err
	}
	applyCatalogHeaders(req, catalog, "application/fb2+zip, application/epub+zip, application/fb2, application/octet-stream, */*;q=0.8")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", translateNetworkError(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return "", translateHTTPError(resp.StatusCode)
	}

	tmpFile, err := os.CreateTemp(destDir, ".opds-dl-*")
	if err != nil {
		return "", fmt.Errorf("не удалось создать временный файл: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		_ = tmpFile.Close()
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	limited := io.LimitReader(resp.Body, maxBookBytes+1)
	written, err := io.Copy(tmpFile, limited)
	if err != nil {
		return "", fmt.Errorf("ошибка загрузки книги: %w", err)
	}
	if written == 0 {
		return "", fmt.Errorf("каталог вернул пустой файл книги")
	}
	if written > maxBookBytes {
		return "", fmt.Errorf("размер файла книги превышает лимит 250 МБ")
	}
	if err := tmpFile.Close(); err != nil {
		return "", err
	}

	header := make([]byte, 4096)
	f, err := os.Open(tmpPath)
	if err != nil {
		return "", err
	}
	n, _ := io.ReadFull(f, header)
	_ = f.Close()
	head := header[:n]

	if looksLikeHTML(head, resp.Header.Get("Content-Type")) {
		return "", fmt.Errorf("каталог вернул веб-страницу вместо файла книги (возможно, требуется авторизация или подтверждение в браузере)")
	}

	cdName := parseContentDispositionFilename(resp.Header.Get("Content-Disposition"))
	ext, err := detectBookExtension(tmpPath, head, cdName, resp.Header.Get("Content-Type"), normURL, formatHint)
	if err != nil {
		return "", err
	}

	finalName := chooseDownloadFilename(cdName, suggestedTitle, normURL, ext)
	finalPath := uniqueLocalPath(destDir, finalName)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return "", err
	}
	cleanupTmp = false
	return finalPath, nil
}

func isTransientStatus(code int) bool {
	return code == http.StatusTooManyRequests ||
		code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable ||
		code == http.StatusGatewayTimeout
}

func isTransientNetErr(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

func (c *Client) doGet(ctx context.Context, catalog models.OPDSCatalog, targetURL, acceptHeader string, maxBytes int64) ([]byte, string, string, error) {
	retryDelays := []time.Duration{0, 600 * time.Millisecond, 1200 * time.Millisecond}
	var lastErr error

	for attempt, delay := range retryDelays {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return nil, "", "", translateNetworkError(ctx.Err())
			case <-time.After(delay):
			}
		}

		reqCtx := context.WithValue(ctx, catalogURLContextKey{}, catalog.URL)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, "", "", err
		}
		applyCatalogHeaders(req, catalog, acceptHeader)

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = translateNetworkError(err)
			if attempt < len(retryDelays)-1 && isTransientNetErr(err) {
				continue
			}
			return nil, "", "", lastErr
		}

		if resp.StatusCode >= 400 {
			_ = resp.Body.Close()
			lastErr = translateHTTPError(resp.StatusCode)
			if attempt < len(retryDelays)-1 && isTransientStatus(resp.StatusCode) {
				continue
			}
			return nil, "", "", lastErr
		}

		data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		_ = resp.Body.Close()
		if err != nil {
			lastErr = fmt.Errorf("ошибка чтения ответа каталога: %w", err)
			if attempt < len(retryDelays)-1 && isTransientNetErr(err) {
				continue
			}
			return nil, "", "", lastErr
		}
		if int64(len(data)) > maxBytes {
			return nil, "", "", fmt.Errorf("ответ каталога превышает допустимый размер")
		}

		finalURL := targetURL
		if resp.Request != nil && resp.Request.URL != nil {
			finalURL = resp.Request.URL.String()
		}
		return data, finalURL, resp.Header.Get("Content-Type"), nil
	}

	return nil, "", "", lastErr
}

func applyCatalogHeaders(req *http.Request, catalog models.OPDSCatalog, accept string) {
	req.Header.Set("User-Agent", defaultUserAgent)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if (catalog.Username != "" || catalog.Password != "") && credentialsAllowedFor(catalog.URL, req.URL) {
		req.SetBasicAuth(catalog.Username, catalog.Password)
	}
}

// credentialsAllowedFor reports whether catalog Basic Auth credentials may be sent to target.
// Credentials are only attached when target's host equals the catalog host or is its subdomain,
// and never when an https catalog would downgrade to plain http. This prevents a hostile or
// compromised feed from harvesting credentials via third-party cover/download URLs.
func credentialsAllowedFor(catalogURL string, target *url.URL) bool {
	if target == nil {
		return false
	}
	base, err := url.Parse(strings.TrimSpace(catalogURL))
	if err != nil {
		return false
	}
	baseHost := normalizeCredentialHost(base.Hostname())
	targetHost := normalizeCredentialHost(target.Hostname())
	if baseHost == "" || targetHost == "" {
		return false
	}
	if strings.EqualFold(base.Scheme, "https") && !strings.EqualFold(target.Scheme, "https") {
		return false
	}
	return targetHost == baseHost || strings.HasSuffix(targetHost, "."+baseHost)
}

// normalizeCredentialHost lowercases a host and drops a trailing dot and a leading "www."
// (mirrors OpdsClient.normalizeHost on Android).
func normalizeCredentialHost(host string) string {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	return strings.TrimPrefix(h, "www.")
}

func (c *Client) getCachedCover(key string) (string, []byte, bool) {
	c.coverMu.Lock()
	defer c.coverMu.Unlock()
	entry, ok := c.coverCache[key]
	if !ok {
		return "", nil, false
	}
	if time.Now().After(entry.expiresAt) {
		delete(c.coverCache, key)
		return "", nil, false
	}
	return entry.contentType, entry.data, true
}

func (c *Client) putCachedCover(key, contentType string, data []byte) {
	c.coverMu.Lock()
	defer c.coverMu.Unlock()

	if _, exists := c.coverCache[key]; !exists {
		if len(c.coverOrder) >= maxCoverCacheSize {
			oldest := c.coverOrder[0]
			c.coverOrder = c.coverOrder[1:]
			delete(c.coverCache, oldest)
		}
		c.coverOrder = append(c.coverOrder, key)
	}
	c.coverCache[key] = cachedCover{
		contentType: contentType,
		data:        data,
		expiresAt:   time.Now().Add(coverCacheTTL),
	}
}

func validateHTTPURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("пустой URL")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("некорректный URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("недопустимая схема URL: %s", u.Scheme)
	}
	if u.Host == "" {
		return "", fmt.Errorf("в URL отсутствует адрес сервера")
	}
	return u.String(), nil
}

func withDefaultTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, d)
}

func translateHTTPError(code int) error {
	switch code {
	case http.StatusUnauthorized:
		return fmt.Errorf("каталог требует вход (HTTP 401): укажите логин и пароль в настройках источника")
	case http.StatusForbidden:
		return fmt.Errorf("доступ запрещён сервером каталога (HTTP 403)")
	case http.StatusNotFound:
		return fmt.Errorf("раздел или книга не найдены (HTTP 404)")
	case http.StatusTooManyRequests:
		return fmt.Errorf("слишком много запросов к каталогу (HTTP 429), попробуйте чуть позже")
	default:
		if code >= 500 {
			return fmt.Errorf("сервер каталога временно недоступен (HTTP %d)", code)
		}
		return fmt.Errorf("ошибка HTTP %d при обращении к каталогу", code)
	}
}

func translateNetworkError(err error) error {
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return fmt.Errorf("превышено время ожидания ответа от каталога (возможно, раздел слишком большой, адрес заблокирован или требуется зеркало)")
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	return fmt.Errorf("не удалось подключиться к каталогу: %w", err)
}

func looksLikeHTML(head []byte, contentType string) bool {
	ct := strings.ToLower(contentType)
	trimmed := strings.ToLower(strings.TrimSpace(string(head)))
	if strings.HasPrefix(trimmed, "<!doctype html") || strings.HasPrefix(trimmed, "<html") {
		return true
	}
	if strings.Contains(ct, "text/html") && !strings.Contains(trimmed, "<fictionbook") && !strings.HasPrefix(trimmed, "pk") {
		return true
	}
	return false
}

func detectBookExtension(filePath string, head []byte, cdName, contentType, rawURL, formatHint string) (string, error) {
	// 1. Inspect ZIP archive directly if PK signature is present
	if len(head) >= 4 && head[0] == 'P' && head[1] == 'K' && (head[2] == 3 || head[2] == 5 || head[2] == 7) {
		zr, err := zip.OpenReader(filePath)
		if err != nil {
			return "", fmt.Errorf("скачанный архив повреждён: %w", err)
		}
		defer zr.Close()

		hasContainer := false
		hasFB2 := false
		for _, zf := range zr.File {
			lower := strings.ToLower(zf.Name)
			if lower == "meta-inf/container.xml" || lower == "mimetype" {
				hasContainer = true
			}
			if strings.HasSuffix(lower, ".fb2") {
				hasFB2 = true
			}
		}
		if hasContainer {
			return ".epub", nil
		}
		if hasFB2 || strings.Contains(strings.ToLower(formatHint), "fb2") || strings.Contains(strings.ToLower(contentType), "fb2") {
			return ".fb2.zip", nil
		}
		if strings.Contains(strings.ToLower(formatHint), "epub") || strings.Contains(strings.ToLower(contentType), "epub") {
			return ".epub", nil
		}
		return "", fmt.Errorf("архив не содержит поддерживаемых книг (.fb2 или .epub)")
	}

	// 2. Inspect XML / FictionBook signature
	headStr := strings.ToLower(string(bytes.TrimPrefix(head, []byte{0xEF, 0xBB, 0xBF})))
	if strings.Contains(headStr, "<fictionbook") {
		return ".fb2", nil
	}

	// 3. Fallback to explicit hint/metadata for plain XML/FB2
	hint := strings.ToLower(strings.TrimSpace(formatHint + " " + contentType + " " + cdName + " " + rawURL))
	if strings.Contains(hint, "fb2") && strings.Contains(headStr, "<?xml") {
		return ".fb2", nil
	}

	return "", fmt.Errorf("формат скачанного файла не поддерживается (поддерживаются .fb2.zip, .fb2, .epub)")
}

func parseContentDispositionFilename(cd string) string {
	if cd == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(cd)
	if err == nil {
		if fn := strings.TrimSpace(params["filename"]); fn != "" {
			return filepath.Base(fn)
		}
	}
	// Fallback simple scan for filename=
	lower := strings.ToLower(cd)
	if idx := strings.Index(lower, "filename="); idx >= 0 {
		val := strings.TrimSpace(cd[idx+len("filename="):])
		if semi := strings.IndexByte(val, ';'); semi >= 0 {
			val = val[:semi]
		}
		val = strings.Trim(val, `"' `)
		if val != "" {
			return filepath.Base(val)
		}
	}
	return ""
}

func chooseDownloadFilename(cdName, suggestedTitle, rawURL, ext string) string {
	cleanCD := sanitizeFileStem(stripKnownBookExt(cdName))
	if cleanCD != "" && !isGenericDownloadStem(cleanCD) {
		return cleanCD + ext
	}

	cleanTitle := sanitizeFileStem(suggestedTitle)
	if cleanTitle != "" {
		return cleanTitle + ext
	}

	if u, err := url.Parse(rawURL); err == nil {
		base := filepath.Base(u.Path)
		cleanBase := sanitizeFileStem(stripKnownBookExt(base))
		if cleanBase != "" && !isGenericDownloadStem(cleanBase) {
			return cleanBase + ext
		}
	}

	return fmt.Sprintf("opds_book_%d%s", time.Now().UnixMilli(), ext)
}

func stripKnownBookExt(name string) string {
	lower := strings.ToLower(name)
	for _, suf := range []string{".fb2.zip", ".fb2", ".epub", ".zip"} {
		if strings.HasSuffix(lower, suf) {
			return name[:len(name)-len(suf)]
		}
	}
	return name
}

func isGenericDownloadStem(stem string) bool {
	lower := strings.ToLower(strings.TrimSpace(stem))
	switch lower {
	case "", "fb2", "epub", "download", "get", "book", "file":
		return true
	}
	// Purely numeric IDs like "123456" from /b/123456/fb2 are less readable than title
	allDigits := true
	for _, r := range lower {
		if r < '0' || r > '9' {
			allDigits = false
			break
		}
	}
	return allDigits
}

func sanitizeFileStem(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('_')
		default:
			if r >= 0x20 {
				b.WriteRune(r)
			}
		}
	}
	out := strings.Trim(strings.TrimSpace(b.String()), ".")
	runes := []rune(out)
	if len(runes) > 96 {
		out = strings.TrimSpace(string(runes[:96]))
	}
	return out
}

func uniqueLocalPath(dir, filename string) string {
	candidate := filepath.Join(dir, filename)
	if _, err := os.Stat(candidate); os.IsNotExist(err) {
		return candidate
	}
	ext := filepath.Ext(filename)
	if strings.HasSuffix(strings.ToLower(filename), ".fb2.zip") {
		ext = ".fb2.zip"
	}
	stem := strings.TrimSuffix(filename, ext)
	for i := 1; i <= 1000; i++ {
		p := filepath.Join(dir, fmt.Sprintf("%s_%d%s", stem, i, ext))
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s_%d%s", stem, time.Now().UnixNano(), ext))
}
