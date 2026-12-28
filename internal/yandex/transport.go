package yandex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"MyRreader/internal/sync/transport"
)

// Transport implements transport.Transport backed by Yandex Disk REST API (app:/).
type Transport struct {
	client *Client
}

// NewTransport constructs a Yandex Disk Transport over c.
func NewTransport(client *Client) *Transport {
	return &Transport{client: client}
}

// ID implements transport.Transport.
func (t *Transport) ID() string {
	return TransportID
}

// DisplayName implements transport.Transport.
func (t *Transport) DisplayName() string {
	return "Яндекс Диск"
}

// Capabilities implements transport.Transport.
func (t *Transport) Capabilities() transport.Capabilities {
	return transport.Capabilities{
		ContentMD5:       true,
		ContentSHA256:    true,
		Quota:            true,
		ConditionalWrite: false,
		NativeMove:       true,
	}
}

// Ping checks connectivity and returns quota info if cloud_api:disk.info is granted.
// When /v1/disk returns 403, it falls back to checking app:/ metadata with Quota{Known: false}.
func (t *Transport) Ping(ctx context.Context) (transport.Quota, error) {
	resp, err := t.client.doAuthorized(ctx, http.MethodGet, t.client.buildAPIURL("", nil))
	if err != nil {
		return transport.Quota{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxAPIErrorBodyBytes))
		if _, statErr := t.statDiskPath(ctx, ""); statErr != nil {
			return transport.Quota{}, statErr
		}
		return transport.Quota{Known: false}, nil
	}

	var info diskInfoResponse
	if err := readAndDecodeJSON(resp, &info); err != nil {
		return transport.Quota{}, err
	}
	if info.TotalSpace <= 0 && info.UsedSpace < 0 {
		return transport.Quota{Known: false}, nil
	}
	return transport.Quota{
		UsedBytes:  info.UsedSpace,
		TotalBytes: info.TotalSpace,
		Known:      true,
	}, nil
}

// EnsureDir creates relDir and any missing parent segments inside app:/.
// 409 DiskPathPointsToExistentDirectoryError is treated as success.
func (t *Transport) EnsureDir(ctx context.Context, relDir string) error {
	if relDir == "" {
		return nil
	}
	cleaned, err := transport.CleanRelPath(relDir)
	if err != nil {
		return err
	}

	segments := strings.Split(cleaned, "/")
	current := ""
	for _, seg := range segments {
		if current == "" {
			current = seg
		} else {
			current += "/" + seg
		}
		q := url.Values{}
		q.Set("path", AppRootPrefix+current)
		resp, err := t.client.doAuthorized(ctx, http.MethodPut, t.client.buildAPIURL("/resources", q))
		if err != nil {
			return err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAPIErrorBodyBytes))
		resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("%w: read mkdir response: %v", transport.ErrOffline, readErr)
		}
		if resp.StatusCode == http.StatusCreated || resp.StatusCode == http.StatusOK {
			continue
		}
		if resp.StatusCode == http.StatusConflict {
			apiErr := parseAPIError(body)
			if apiErr.Error == "DiskPathPointsToExistentDirectoryError" {
				continue
			}
			// Double-check via Stat in case server returned generic 409 for an existing directory.
			if info, statErr := t.Stat(ctx, current); statErr == nil && info.IsDir {
				continue
			}
		}
		return mapHTTPError(resp.StatusCode, resp.Header, body)
	}
	return nil
}

// List returns the direct (non-recursive) children of relDir using offset pagination.
func (t *Transport) List(ctx context.Context, relDir string) ([]transport.RemoteFile, error) {
	diskPath, cleaned, err := t.client.toDiskPath(relDir)
	if err != nil {
		return nil, err
	}

	var out []transport.RemoteFile
	limit := t.client.pageSize
	offset := 0
	for {
		q := url.Values{}
		q.Set("path", diskPath)
		q.Set("limit", strconv.Itoa(limit))
		q.Set("offset", strconv.Itoa(offset))

		resp, err := t.client.doAuthorized(ctx, http.MethodGet, t.client.buildAPIURL("/resources", q))
		if err != nil {
			return nil, err
		}
		var item resourceItem
		decErr := readAndDecodeJSON(resp, &item)
		resp.Body.Close()
		if decErr != nil {
			return nil, decErr
		}
		if item.Embedded == nil || len(item.Embedded.Items) == 0 {
			break
		}
		for _, child := range item.Embedded.Items {
			out = append(out, itemToRemoteFile(cleaned, child))
		}
		offset += len(item.Embedded.Items)
		if item.Embedded.Total > 0 && offset >= item.Embedded.Total {
			break
		}
		if len(item.Embedded.Items) < limit && item.Embedded.Total == 0 {
			break
		}
	}
	return out, nil
}

// Stat returns metadata for a single file or directory inside app:/.
func (t *Transport) Stat(ctx context.Context, relPath string) (transport.RemoteFile, error) {
	cleaned, err := transport.CleanRelPath(relPath)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	if cleaned == "" {
		return transport.RemoteFile{}, transport.ErrInvalidPath
	}
	return t.statDiskPath(ctx, cleaned)
}

func (t *Transport) statDiskPath(ctx context.Context, relPath string) (transport.RemoteFile, error) {
	diskPath, cleaned, err := t.client.toDiskPath(relPath)
	if err != nil {
		return transport.RemoteFile{}, err
	}

	q := url.Values{}
	q.Set("path", diskPath)
	q.Set("limit", "0")

	resp, err := t.client.doAuthorized(ctx, http.MethodGet, t.client.buildAPIURL("/resources", q))
	if err != nil {
		return transport.RemoteFile{}, err
	}
	defer resp.Body.Close()

	var item resourceItem
	if err := readAndDecodeJSON(resp, &item); err != nil {
		return transport.RemoteFile{}, err
	}
	parent := path.Dir(cleaned)
	if parent == "." || parent == "/" {
		parent = ""
	}
	return itemToRemoteFile(parent, item), nil
}

// Open resolves a temporary download href and streams the file body without buffering in RAM.
func (t *Transport) Open(ctx context.Context, relPath string) (io.ReadCloser, transport.RemoteFile, error) {
	diskPath, _, err := t.client.toDiskPath(relPath)
	if err != nil {
		return nil, transport.RemoteFile{}, err
	}

	meta, err := t.Stat(ctx, relPath)
	if err != nil {
		return nil, transport.RemoteFile{}, err
	}

	q := url.Values{}
	q.Set("path", diskPath)
	resp, err := t.client.doAuthorized(ctx, http.MethodGet, t.client.buildAPIURL("/resources/download", q))
	if err != nil {
		return nil, transport.RemoteFile{}, err
	}
	var link linkResponse
	decErr := readAndDecodeJSON(resp, &link)
	resp.Body.Close()
	if decErr != nil {
		return nil, transport.RemoteFile{}, decErr
	}
	if strings.TrimSpace(link.Href) == "" {
		return nil, transport.RemoteFile{}, fmt.Errorf("yandex: empty download href for %q", relPath)
	}

	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, link.Href, nil)
	if err != nil {
		return nil, transport.RemoteFile{}, fmt.Errorf("yandex: build download request: %w", err)
	}
	// Do not forward OAuth Authorization header to storage href hosts.
	dlResp, err := t.client.httpClient.Do(dlReq)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, transport.RemoteFile{}, err
		}
		return nil, transport.RemoteFile{}, fmt.Errorf("%w: yandex download stream: %v", transport.ErrOffline, err)
	}
	if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(dlResp.Body, maxAPIErrorBodyBytes))
		dlResp.Body.Close()
		return nil, transport.RemoteFile{}, mapHTTPError(dlResp.StatusCode, dlResp.Header, body)
	}
	return dlResp.Body, meta, nil
}

// Put obtains a fresh upload href, rewinds r to offset 0, and streams size bytes directly via PUT.
func (t *Transport) Put(ctx context.Context, relPath string, r io.ReadSeeker, size int64, _ transport.PutOptions) (transport.RemoteFile, error) {
	diskPath, cleaned, err := t.client.toDiskPath(relPath)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	if cleaned == "" {
		return transport.RemoteFile{}, transport.ErrInvalidPath
	}
	if r == nil {
		return transport.RemoteFile{}, fmt.Errorf("yandex: nil reader for Put(%q)", relPath)
	}
	if size < 0 {
		return transport.RemoteFile{}, fmt.Errorf("yandex: invalid size %d for Put(%q)", size, relPath)
	}

	if parent := path.Dir(cleaned); parent != "." && parent != "/" && parent != "" {
		if err := t.EnsureDir(ctx, parent); err != nil {
			return transport.RemoteFile{}, err
		}
	}

	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return transport.RemoteFile{}, fmt.Errorf("yandex: seek start for %q: %w", relPath, err)
	}

	q := url.Values{}
	q.Set("path", diskPath)
	q.Set("overwrite", "true")
	resp, err := t.client.doAuthorized(ctx, http.MethodGet, t.client.buildAPIURL("/resources/upload", q))
	if err != nil {
		return transport.RemoteFile{}, err
	}
	var link linkResponse
	decErr := readAndDecodeJSON(resp, &link)
	resp.Body.Close()
	if decErr != nil {
		return transport.RemoteFile{}, decErr
	}
	if strings.TrimSpace(link.Href) == "" {
		return transport.RemoteFile{}, fmt.Errorf("yandex: empty upload href for %q", relPath)
	}

	var body io.Reader = http.NoBody
	if size > 0 {
		body = io.NopCloser(r)
	}
	upReq, err := http.NewRequestWithContext(ctx, http.MethodPut, link.Href, body)
	if err != nil {
		return transport.RemoteFile{}, fmt.Errorf("yandex: build upload request: %w", err)
	}
	upReq.ContentLength = size

	upResp, err := t.client.httpClient.Do(upReq)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return transport.RemoteFile{}, err
		}
		return transport.RemoteFile{}, fmt.Errorf("%w: yandex upload stream: %v", transport.ErrOffline, err)
	}
	upBody, readErr := io.ReadAll(io.LimitReader(upResp.Body, maxAPIErrorBodyBytes))
	upResp.Body.Close()
	if readErr != nil {
		return transport.RemoteFile{}, fmt.Errorf("%w: read upload response: %v", transport.ErrOffline, readErr)
	}
	if upResp.StatusCode < 200 || upResp.StatusCode >= 300 {
		return transport.RemoteFile{}, mapHTTPError(upResp.StatusCode, upResp.Header, upBody)
	}

	meta, err := t.Stat(ctx, cleaned)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	return meta, nil
}

// Move relocates srcPath to dstPath server-side (overwriting dstPath if present).
// Awaits asynchronous 202 Accepted operations until completion or ctx cancellation.
func (t *Transport) Move(ctx context.Context, srcPath, dstPath string) error {
	fromDisk, fromClean, err := t.client.toDiskPath(srcPath)
	if err != nil {
		return err
	}
	toDisk, toClean, err := t.client.toDiskPath(dstPath)
	if err != nil {
		return err
	}
	if fromClean == "" || toClean == "" {
		return transport.ErrInvalidPath
	}
	if transport.PathKey(fromClean) == transport.PathKey(toClean) {
		_, err := t.Stat(ctx, fromClean)
		return err
	}

	if parent := path.Dir(toClean); parent != "." && parent != "/" && parent != "" {
		if err := t.EnsureDir(ctx, parent); err != nil {
			return err
		}
	}

	q := url.Values{}
	q.Set("from", fromDisk)
	q.Set("path", toDisk)
	q.Set("overwrite", "true")

	resp, err := t.client.doAuthorized(ctx, http.MethodPost, t.client.buildAPIURL("/resources/move", q))
	if err != nil {
		return err
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAPIErrorBodyBytes))
	resp.Body.Close()
	if readErr != nil {
		return fmt.Errorf("%w: read move response: %v", transport.ErrOffline, readErr)
	}
	if resp.StatusCode == http.StatusAccepted {
		var link linkResponse
		if err := jsonUnmarshalLink(body, &link); err != nil {
			return err
		}
		return t.client.waitOperation(ctx, link.Href)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mapHTTPError(resp.StatusCode, resp.Header, body)
	}
	return nil
}

// Delete permanently removes relPath. Missing paths (404) are ignored.
// Awaits asynchronous 202 Accepted operations until completion or ctx cancellation.
func (t *Transport) Delete(ctx context.Context, relPath string) error {
	diskPath, cleaned, err := t.client.toDiskPath(relPath)
	if err != nil {
		return err
	}
	if cleaned == "" {
		return transport.ErrInvalidPath
	}

	q := url.Values{}
	q.Set("path", diskPath)
	q.Set("permanently", "true")

	resp, err := t.client.doAuthorized(ctx, http.MethodDelete, t.client.buildAPIURL("/resources", q))
	if err != nil {
		return err
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAPIErrorBodyBytes))
	resp.Body.Close()
	if readErr != nil {
		return fmt.Errorf("%w: read delete response: %v", transport.ErrOffline, readErr)
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if resp.StatusCode == http.StatusAccepted {
		var link linkResponse
		if err := jsonUnmarshalLink(body, &link); err != nil {
			return err
		}
		return t.client.waitOperation(ctx, link.Href)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mapHTTPError(resp.StatusCode, resp.Header, body)
	}
	return nil
}

func jsonUnmarshalLink(body []byte, out *linkResponse) error {
	var resp linkResponse
	if err := parseJSONBody(body, &resp); err != nil {
		return fmt.Errorf("yandex: decode 202 operation link: %w", err)
	}
	*out = resp
	return nil
}
