package yandex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"MyRreader/internal/sync/transport"
)

const (
	// DefaultAPIBaseURL is the production Yandex Disk REST API base URL.
	DefaultAPIBaseURL = "https://cloud-api.yandex.net/v1/disk"
	// AppRootPrefix is the isolated application folder root prefix on Yandex Disk.
	AppRootPrefix = "app:/"

	defaultOperationPollInterval = 250 * time.Millisecond
	maxOperationPollInterval     = 2 * time.Second
	maxAPIErrorBodyBytes         = 64 * 1024
)

// TokenSource supplies access tokens and handles single-shot refresh on HTTP 401.
type TokenSource interface {
	AccessToken(ctx context.Context) (string, error)
	Refresh(ctx context.Context) (Token, error)
}

// ClientOptions configures the Yandex Disk REST API Client.
type ClientOptions struct {
	BaseURL               string
	HTTPClient            *http.Client
	Tokens                TokenSource
	OperationPollInterval time.Duration
	PageSize              int
}

// Client wraps HTTP access, token refresh, error mapping, and async operation polling
// for https://cloud-api.yandex.net/v1/disk.
type Client struct {
	baseURL               string
	httpClient            *http.Client
	tokens                TokenSource
	operationPollInterval time.Duration
	pageSize              int
}

// NewClient creates a Yandex Disk REST API client.
func NewClient(opts ClientOptions) *Client {
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = DefaultAPIBaseURL
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.TLSHandshakeTimeout = 15 * time.Second
		tr.IdleConnTimeout = 90 * time.Second
		httpClient = &http.Client{
			Transport: tr,
			Timeout:   0,
		}
	}
	poll := opts.OperationPollInterval
	if poll <= 0 {
		poll = defaultOperationPollInterval
	}
	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = 100
	}
	return &Client{
		baseURL:               base,
		httpClient:            httpClient,
		tokens:                opts.Tokens,
		operationPollInterval: poll,
		pageSize:              pageSize,
	}
}

type apiErrorBody struct {
	Error       string `json:"error"`
	Description string `json:"description"`
	Message     string `json:"message"`
}

type diskInfoResponse struct {
	TotalSpace int64 `json:"total_space"`
	UsedSpace  int64 `json:"used_space"`
}

type linkResponse struct {
	Href      string `json:"href"`
	Method    string `json:"method"`
	Templated bool   `json:"templated"`
}

type operationResponse struct {
	Status string `json:"status"`
}

type resourceItem struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Type     string `json:"type"`
	Size     int64  `json:"size"`
	MD5      string `json:"md5"`
	SHA256   string `json:"sha256"`
	Modified string `json:"modified"`
	Revision int64  `json:"revision"`
	Embedded *struct {
		Items  []resourceItem `json:"items"`
		Limit  int            `json:"limit"`
		Offset int            `json:"offset"`
		Total  int            `json:"total"`
	} `json:"_embedded"`
}

func (c *Client) toDiskPath(relPath string) (string, string, error) {
	if relPath == "" {
		return AppRootPrefix, "", nil
	}
	cleaned, err := transport.CleanRelPath(relPath)
	if err != nil {
		return "", "", err
	}
	return AppRootPrefix + cleaned, cleaned, nil
}

func (c *Client) buildAPIURL(endpoint string, q url.Values) string {
	u := c.baseURL + endpoint
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

func (c *Client) doAuthorized(ctx context.Context, method, fullURL string) (*http.Response, error) {
	if c.tokens == nil {
		return nil, transport.ErrUnauthorized
	}
	tok, err := c.tokens.AccessToken(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := c.doOnce(ctx, method, fullURL, tok)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}
	// Drain and close first 401 response before single-shot refresh retry.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxAPIErrorBodyBytes))
	resp.Body.Close()

	nextTok, refErr := c.tokens.Refresh(ctx)
	if refErr != nil {
		if errors.Is(refErr, transport.ErrOffline) {
			return nil, refErr
		}
		return nil, fmt.Errorf("%w: %v", transport.ErrUnauthorized, refErr)
	}
	if strings.TrimSpace(nextTok.AccessToken) == "" {
		return nil, transport.ErrUnauthorized
	}
	return c.doOnce(ctx, method, fullURL, nextTok.AccessToken)
}

func (c *Client) doOnce(ctx context.Context, method, fullURL, accessToken string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, fullURL, nil)
	if err != nil {
		return nil, fmt.Errorf("yandex: build %s request: %w", method, err)
	}
	if accessToken != "" {
		req.Header.Set("Authorization", "OAuth "+accessToken)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: yandex %s: %v", transport.ErrOffline, method, err)
	}
	return resp, nil
}

func (c *Client) waitOperation(ctx context.Context, href string) error {
	target := strings.TrimSpace(href)
	if target == "" {
		return fmt.Errorf("yandex: 202 response missing operation href")
	}
	if strings.HasPrefix(target, "/") {
		if baseParsed, err := url.Parse(c.baseURL); err == nil {
			target = baseParsed.Scheme + "://" + baseParsed.Host + target
		}
	}

	delay := c.operationPollInterval
	for {
		resp, err := c.doAuthorized(ctx, http.MethodGet, target)
		if err != nil {
			return err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAPIErrorBodyBytes))
		resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("%w: read operation status: %v", transport.ErrOffline, readErr)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return mapHTTPError(resp.StatusCode, resp.Header, body)
		}

		var op operationResponse
		if err := json.Unmarshal(body, &op); err != nil {
			return fmt.Errorf("yandex: decode operation status: %w", err)
		}
		switch op.Status {
		case "success":
			return nil
		case "failed":
			return fmt.Errorf("yandex: async operation failed")
		case "in-progress":
			// continue polling
		default:
			return fmt.Errorf("yandex: unknown async operation status %q", op.Status)
		}

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		delay = delay * 2
		if delay > maxOperationPollInterval {
			delay = maxOperationPollInterval
		}
	}
}

func readAndDecodeJSON(resp *http.Response, out any) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("%w: read yandex response: %v", transport.ErrOffline, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mapHTTPError(resp.StatusCode, resp.Header, body)
	}
	if out != nil && len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("yandex: decode response: %w", err)
		}
	}
	return nil
}

func parseJSONBody(body []byte, out any) error {
	if out == nil || len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	return json.Unmarshal(body, out)
}

func parseAPIError(body []byte) apiErrorBody {
	var parsed apiErrorBody
	if len(bytes.TrimSpace(body)) > 0 {
		_ = json.Unmarshal(body, &parsed)
	}
	return parsed
}

func mapHTTPError(statusCode int, headers http.Header, body []byte) error {
	apiErr := parseAPIError(body)
	detail := fmt.Sprintf("yandex HTTP %d", statusCode)
	if apiErr.Error != "" {
		detail += " (" + apiErr.Error + ")"
	}
	if apiErr.Message != "" {
		detail += ": " + apiErr.Message
	} else if apiErr.Description != "" {
		detail += ": " + apiErr.Description
	}

	if statusCode == http.StatusInsufficientStorage || apiErr.Error == "DiskStorageQuotaExhaustedError" {
		return fmt.Errorf("%w: %s", transport.ErrQuotaExceeded, detail)
	}

	switch statusCode {
	case http.StatusUnauthorized:
		return fmt.Errorf("%w: %s", transport.ErrUnauthorized, detail)
	case http.StatusForbidden:
		return fmt.Errorf("%w: %s", transport.ErrForbidden, detail)
	case http.StatusNotFound:
		return fmt.Errorf("%w: %s", transport.ErrNotFound, detail)
	case http.StatusConflict:
		return fmt.Errorf("%w: %s", transport.ErrConflict, detail)
	case http.StatusTooManyRequests, http.StatusLocked:
		return &transport.RateLimitError{
			RetryAfter: parseRetryAfter(headers.Get("Retry-After")),
			Err:        errors.New(detail),
		}
	default:
		if statusCode >= 500 {
			return fmt.Errorf("%w: %s", transport.ErrOffline, detail)
		}
		return errors.New(detail)
	}
}

func parseRetryAfter(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if when, err := http.ParseTime(raw); err == nil {
		if d := time.Until(when); d > 0 {
			return d
		}
	}
	return 0
}

func itemToRemoteFile(baseDir string, it resourceItem) transport.RemoteFile {
	name := it.Name
	if name == "" {
		name = path.Base(strings.TrimPrefix(it.Path, AppRootPrefix))
		if name == "." || name == "/" {
			name = ""
		}
	}
	relPath := ""
	if strings.HasPrefix(it.Path, AppRootPrefix) {
		relPath = strings.TrimPrefix(it.Path, AppRootPrefix)
	} else if baseDir == "" {
		relPath = name
	} else if name != "" {
		relPath = baseDir + "/" + name
	}
	relPath = strings.Trim(relPath, "/")

	var modTime time.Time
	if it.Modified != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, it.Modified); err == nil {
			modTime = parsed
		} else if parsed, err := time.Parse(time.RFC3339, it.Modified); err == nil {
			modTime = parsed
		}
	}
	etag := ""
	if it.Revision != 0 {
		etag = strconv.FormatInt(it.Revision, 10)
	}
	return transport.RemoteFile{
		Path:    relPath,
		Name:    name,
		Size:    it.Size,
		MD5:     strings.ToLower(strings.TrimSpace(it.MD5)),
		SHA256:  strings.ToLower(strings.TrimSpace(it.SHA256)),
		ModTime: modTime,
		ETag:    etag,
		IsDir:   it.Type == "dir",
	}
}
