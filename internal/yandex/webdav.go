package yandex

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"MyRreader/internal/sync/secrets"
	"MyRreader/internal/sync/transport"
	"golang.org/x/text/unicode/norm"
)

const (
	// WebDAVTransportID is the persistent identifier for the Yandex Disk WebDAV fallback transport.
	WebDAVTransportID = "yandex_webdav"
	// DefaultWebDAVBaseURL is the production Yandex Disk WebDAV endpoint.
	DefaultWebDAVBaseURL = "https://webdav.yandex.ru"
	// DefaultWebDAVRoot is the isolated folder prefix on Yandex Disk WebDAV.
	DefaultWebDAVRoot = "/MyReader"

	maxWebDAVXMLBytes = 8 * 1024 * 1024
)

// WebDAVCredentials holds login and app password for Yandex Disk WebDAV Basic Auth.
type WebDAVCredentials struct {
	Login       string `json:"login"`
	AppPassword string `json:"appPassword"`
	BaseURL     string `json:"baseUrl,omitempty"`
	RootPath    string `json:"rootPath,omitempty"`
}

// WebDAVStatus summarizes stored WebDAV credentials without exposing AppPassword.
type WebDAVStatus struct {
	Connected bool   `json:"connected"`
	Login     string `json:"login,omitempty"`
}

// WebDAVCredentialProvider supplies current credentials to WebDAVTransport.
type WebDAVCredentialProvider interface {
	Credentials(ctx context.Context) (WebDAVCredentials, error)
}

// WebDAVCredentialStore persists WebDAVCredentials in DPAPI-encrypted secrets.Store.
type WebDAVCredentialStore struct {
	secrets   *secrets.Store
	secretKey string
}

// NewWebDAVCredentialStore creates a DPAPI-backed store for yandex_webdav credentials.
func NewWebDAVCredentialStore(store *secrets.Store) *WebDAVCredentialStore {
	return &WebDAVCredentialStore{
		secrets:   store,
		secretKey: WebDAVTransportID,
	}
}

// SaveCredentials validates and encrypts login + appPassword into secrets.Store.
func (s *WebDAVCredentialStore) SaveCredentials(login, appPassword string) (WebDAVStatus, error) {
	if s == nil || s.secrets == nil {
		return WebDAVStatus{}, fmt.Errorf("yandex_webdav: secrets store is not configured")
	}
	cleanLogin := strings.TrimSpace(login)
	cleanPass := strings.TrimSpace(appPassword)
	if cleanLogin == "" || cleanPass == "" {
		return WebDAVStatus{}, fmt.Errorf("укажите логин и пароль приложения Яндекс Диска")
	}
	creds := WebDAVCredentials{
		Login:       cleanLogin,
		AppPassword: cleanPass,
	}
	if err := s.secrets.Set(s.secretKey, creds); err != nil {
		return WebDAVStatus{}, fmt.Errorf("yandex_webdav: save credentials: %w", err)
	}
	return WebDAVStatus{
		Connected: true,
		Login:     cleanLogin,
	}, nil
}

// Credentials implements WebDAVCredentialProvider.
func (s *WebDAVCredentialStore) Credentials(_ context.Context) (WebDAVCredentials, error) {
	if s == nil || s.secrets == nil {
		return WebDAVCredentials{}, transport.ErrUnauthorized
	}
	var creds WebDAVCredentials
	ok, err := s.secrets.Get(s.secretKey, &creds)
	if err != nil {
		if errors.Is(err, transport.ErrUnauthorized) {
			return WebDAVCredentials{}, err
		}
		return WebDAVCredentials{}, err
	}
	if !ok || strings.TrimSpace(creds.Login) == "" || strings.TrimSpace(creds.AppPassword) == "" {
		return WebDAVCredentials{}, transport.ErrUnauthorized
	}
	return creds, nil
}

// Status returns whether WebDAV credentials are stored without exposing the password.
func (s *WebDAVCredentialStore) Status() WebDAVStatus {
	if s == nil || s.secrets == nil {
		return WebDAVStatus{}
	}
	var creds WebDAVCredentials
	ok, err := s.secrets.Get(s.secretKey, &creds)
	if err != nil || !ok {
		return WebDAVStatus{}
	}
	login := strings.TrimSpace(creds.Login)
	if login == "" || strings.TrimSpace(creds.AppPassword) == "" {
		return WebDAVStatus{}
	}
	return WebDAVStatus{
		Connected: true,
		Login:     login,
	}
}

// Disconnect removes stored WebDAV credentials from DPAPI storage.
func (s *WebDAVCredentialStore) Disconnect() error {
	if s == nil || s.secrets == nil {
		return nil
	}
	return s.secrets.Delete(s.secretKey)
}

// StaticWebDAVCredentials supplies fixed credentials (used in tests or direct calls).
type StaticWebDAVCredentials struct {
	Creds WebDAVCredentials
}

// Credentials implements WebDAVCredentialProvider.
func (s StaticWebDAVCredentials) Credentials(_ context.Context) (WebDAVCredentials, error) {
	if strings.TrimSpace(s.Creds.Login) == "" || strings.TrimSpace(s.Creds.AppPassword) == "" {
		return WebDAVCredentials{}, transport.ErrUnauthorized
	}
	return s.Creds, nil
}

// WebDAVOptions configures WebDAVTransport.
type WebDAVOptions struct {
	BaseURL     string
	RootPath    string
	HTTPClient  *http.Client
	Credentials WebDAVCredentialProvider
}

type webdavHashKey struct {
	pathKey     string
	size        int64
	etag        string
	modTimeUnix int64
}

type webdavHashVal struct {
	md5    string
	sha256 string
}

// WebDAVTransport implements transport.Transport over Yandex Disk WebDAV (https://webdav.yandex.ru)
// using HTTP Basic Auth (login + app password), atomic PUT <path>.tmp -> MOVE Overwrite: T,
// PROPFIND metadata listing, and a local hash cache keyed by (path, size, ETag, modTime).
type WebDAVTransport struct {
	baseURL    string
	rootPrefix string // normalized "/MyReader" or ""
	httpClient *http.Client
	creds      WebDAVCredentialProvider

	ensuredMu   sync.RWMutex
	ensuredDirs map[string]struct{}

	hashMu        sync.RWMutex
	hashCache     map[webdavHashKey]webdavHashVal
	hashCacheHits atomic.Int64
}

// NewWebDAVTransport constructs a WebDAVTransport with the given options.
func NewWebDAVTransport(opts WebDAVOptions) *WebDAVTransport {
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = DefaultWebDAVBaseURL
	}
	root := strings.TrimSpace(opts.RootPath)
	if root == "" {
		root = DefaultWebDAVRoot
	}
	root = normalizeWebDAVPrefix(root)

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
	return &WebDAVTransport{
		baseURL:     base,
		rootPrefix:  root,
		httpClient:  httpClient,
		creds:       opts.Credentials,
		ensuredDirs: make(map[string]struct{}),
		hashCache:   make(map[webdavHashKey]webdavHashVal),
	}
}

func normalizeWebDAVPrefix(raw string) string {
	trimmed := strings.Trim(strings.TrimSpace(raw), "/")
	if trimmed == "" || trimmed == "." {
		return ""
	}
	return "/" + norm.NFC.String(trimmed)
}

// ID implements transport.Transport.
func (t *WebDAVTransport) ID() string {
	return WebDAVTransportID
}

// DisplayName implements transport.Transport.
func (t *WebDAVTransport) DisplayName() string {
	return "Яндекс Диск (пароль приложения)"
}

// Capabilities implements transport.Transport.
func (t *WebDAVTransport) Capabilities() transport.Capabilities {
	return transport.Capabilities{
		ContentMD5:       false,
		ContentSHA256:    false,
		Quota:            true,
		ConditionalWrite: false,
		NativeMove:       true,
	}
}

// HashCacheHits returns how many times Stat/List enriched metadata from the local hash cache.
func (t *WebDAVTransport) HashCacheHits() int64 {
	return t.hashCacheHits.Load()
}

// Ping validates credentials against the WebDAV root and reads quota if returned.
func (t *WebDAVTransport) Ping(ctx context.Context) (transport.Quota, error) {
	const propBody = `<?xml version="1.0" encoding="utf-8"?>
<D:propfind xmlns:D="DAV:">
  <D:prop>
    <D:quota-available-bytes/>
    <D:quota-used-bytes/>
    <D:resourcetype/>
  </D:prop>
</D:propfind>`

	resp, err := t.doWebDAV(ctx, "PROPFIND", "/", map[string]string{
		"Depth":        "0",
		"Content-Type": "application/xml; charset=utf-8",
	}, strings.NewReader(propBody), int64(len(propBody)))
	if err != nil {
		return transport.Quota{}, err
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxWebDAVXMLBytes))
	if readErr != nil {
		return transport.Quota{}, fmt.Errorf("%w: read webdav ping: %v", transport.ErrOffline, readErr)
	}
	if resp.StatusCode != http.StatusMultiStatus && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		return transport.Quota{}, mapWebDAVHTTPError(resp.StatusCode, resp.Header, body)
	}

	ms, decErr := parseMultiStatus(body)
	if decErr != nil {
		return transport.Quota{}, decErr
	}
	for _, r := range ms.Responses {
		for _, ps := range r.PropStats {
			if !isPropStatusOK(ps.Status) {
				continue
			}
			used, hasUsed := parseOptionalInt64(ps.Prop.QuotaUsedBytes)
			avail, hasAvail := parseOptionalInt64(ps.Prop.QuotaAvailableBytes)
			if hasUsed && hasAvail && used >= 0 && avail >= 0 {
				return transport.Quota{
					UsedBytes:  used,
					TotalBytes: used + avail,
					Known:      true,
				}, nil
			}
		}
	}
	return transport.Quota{Known: false}, nil
}

func (t *WebDAVTransport) isDirEnsured(davDir string) bool {
	t.ensuredMu.RLock()
	_, ok := t.ensuredDirs[davDir]
	t.ensuredMu.RUnlock()
	return ok
}

func (t *WebDAVTransport) markDirEnsured(davDir string) {
	t.ensuredMu.Lock()
	t.ensuredDirs[davDir] = struct{}{}
	t.ensuredMu.Unlock()
}

func (t *WebDAVTransport) invalidateEnsuredDirs() {
	t.ensuredMu.Lock()
	clear(t.ensuredDirs)
	t.ensuredMu.Unlock()
}

// EnsureDir creates rootPrefix and each segment of relDir via MKCOL idempotently.
func (t *WebDAVTransport) EnsureDir(ctx context.Context, relDir string) error {
	clean, err := transport.CleanRelDir(relDir)
	if err != nil {
		return err
	}

	var rawSegs []string
	if t.rootPrefix != "" {
		rawSegs = append(rawSegs, strings.Split(strings.Trim(t.rootPrefix, "/"), "/")...)
	}
	if clean != "" {
		rawSegs = append(rawSegs, strings.Split(clean, "/")...)
	}
	if len(rawSegs) == 0 {
		return nil
	}

	current := ""
	for _, seg := range rawSegs {
		current += "/" + seg
		if t.isDirEnsured(current) {
			continue
		}
		resp, err := t.doWebDAV(ctx, "MKCOL", current+"/", nil, nil, 0)
		if err != nil {
			return err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAPIErrorBodyBytes))
		resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("%w: read mkcol response: %v", transport.ErrOffline, readErr)
		}
		switch resp.StatusCode {
		case http.StatusCreated, http.StatusOK, http.StatusNoContent, http.StatusMethodNotAllowed:
			// 405 Method Not Allowed is standard WebDAV response when collection already exists.
			t.markDirEnsured(current)
			continue
		case http.StatusConflict:
			// Check whether it actually exists as a directory before failing.
			if rf, statErr := t.statWebDAVPath(ctx, current, ""); statErr == nil && rf.IsDir {
				t.markDirEnsured(current)
				continue
			}
			return mapWebDAVHTTPError(resp.StatusCode, resp.Header, body)
		default:
			return mapWebDAVHTTPError(resp.StatusCode, resp.Header, body)
		}
	}
	return nil
}

// List returns direct children of relDir using WebDAV PROPFIND (Depth: 1).
func (t *WebDAVTransport) List(ctx context.Context, relDir string) ([]transport.RemoteFile, error) {
	clean, err := transport.CleanRelDir(relDir)
	if err != nil {
		return nil, err
	}
	davPath := t.toWebDAVPath(clean)
	if davPath == "" {
		davPath = "/"
	}
	if !strings.HasSuffix(davPath, "/") {
		davPath += "/"
	}

	ms, err := t.propfind(ctx, davPath, "1")
	if err != nil {
		return nil, err
	}

	targetNorm := strings.TrimSuffix(t.fullDecodeHrefPath(davPath), "/")
	if targetNorm == "" {
		targetNorm = "/"
	}

	dedup := make(map[string]transport.RemoteFile)
	for _, r := range ms.Responses {
		rf, ok := t.responseToRemoteFile(r, targetNorm, clean)
		if !ok {
			continue
		}
		if isTempWebDAVName(rf.Name) {
			continue
		}
		rf = t.enrichFromHashCache(rf)
		key := transport.PathKey(rf.Path)
		prev, exists := dedup[key]
		if !exists || rf.ModTime.After(prev.ModTime) {
			dedup[key] = rf
		}
	}

	out := make([]transport.RemoteFile, 0, len(dedup))
	for _, rf := range dedup {
		out = append(out, rf)
	}
	sort.Slice(out, func(i, j int) bool {
		return transport.PathKey(out[i].Path) < transport.PathKey(out[j].Path)
	})
	return out, nil
}

// Stat returns metadata for a single file or directory via PROPFIND (Depth: 0).
func (t *WebDAVTransport) Stat(ctx context.Context, relPath string) (transport.RemoteFile, error) {
	clean, err := transport.CleanRelPath(relPath)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	if clean == "" {
		return transport.RemoteFile{}, transport.ErrInvalidPath
	}
	return t.statWebDAVPath(ctx, t.toWebDAVPath(clean), clean)
}

func (t *WebDAVTransport) statWebDAVPath(ctx context.Context, davPath, relPath string) (transport.RemoteFile, error) {
	ms, err := t.propfind(ctx, davPath, "0")
	if err != nil {
		return transport.RemoteFile{}, err
	}
	for _, r := range ms.Responses {
		rf, ok := t.responseToRemoteFileSingle(r, relPath)
		if ok {
			return t.enrichFromHashCache(rf), nil
		}
	}
	return transport.RemoteFile{}, transport.ErrNotFound
}

// Open streams relPath directly via WebDAV GET and populates the local hash cache upon full EOF read.
func (t *WebDAVTransport) Open(ctx context.Context, relPath string) (io.ReadCloser, transport.RemoteFile, error) {
	clean, err := transport.CleanRelPath(relPath)
	if err != nil {
		return nil, transport.RemoteFile{}, err
	}
	if clean == "" {
		return nil, transport.RemoteFile{}, transport.ErrInvalidPath
	}
	meta, err := t.Stat(ctx, clean)
	if err != nil {
		return nil, transport.RemoteFile{}, err
	}

	resp, err := t.doWebDAV(ctx, http.MethodGet, t.toWebDAVPath(clean), nil, nil, 0)
	if err != nil {
		return nil, transport.RemoteFile{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxAPIErrorBodyBytes))
		resp.Body.Close()
		return nil, transport.RemoteFile{}, mapWebDAVHTTPError(resp.StatusCode, resp.Header, body)
	}

	wrapped := &webdavHashReader{
		rc:        resp.Body,
		md5Hash:   md5.New(),
		sha256H:   sha256.New(),
		transport: t,
		meta:      meta,
	}
	return wrapped, meta, nil
}

// Put uploads atomically via PUT <path>.tmp -> MOVE <path> (Overwrite: T) and caches hashes.
func (t *WebDAVTransport) Put(ctx context.Context, relPath string, r io.ReadSeeker, size int64, _ transport.PutOptions) (transport.RemoteFile, error) {
	clean, err := transport.CleanRelPath(relPath)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	if clean == "" {
		return transport.RemoteFile{}, transport.ErrInvalidPath
	}
	if r == nil {
		return transport.RemoteFile{}, fmt.Errorf("yandex_webdav: nil reader for Put(%q)", relPath)
	}
	if size < 0 {
		return transport.RemoteFile{}, fmt.Errorf("yandex_webdav: invalid size %d for Put(%q)", size, relPath)
	}

	if parent := path.Dir(clean); parent != "." && parent != "/" && parent != "" {
		if err := t.EnsureDir(ctx, parent); err != nil {
			return transport.RemoteFile{}, err
		}
	} else if t.rootPrefix != "" {
		if err := t.EnsureDir(ctx, ""); err != nil {
			return transport.RemoteFile{}, err
		}
	}

	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return transport.RemoteFile{}, fmt.Errorf("yandex_webdav: seek start for %q: %w", relPath, err)
	}

	md5Hash := md5.New()
	shaHash := sha256.New()
	var bodyReader io.Reader
	if size == 0 {
		bodyReader = http.NoBody
	} else {
		bodyReader = io.TeeReader(r, io.MultiWriter(md5Hash, shaHash))
	}

	dstDavPath := t.toWebDAVPath(clean)
	tmpDavPath := dstDavPath + ".tmp"

	putHeaders := map[string]string{
		"Content-Type": "application/octet-stream",
	}
	putResp, err := t.doWebDAV(ctx, http.MethodPut, tmpDavPath, putHeaders, bodyReader, size)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	putBody, readErr := io.ReadAll(io.LimitReader(putResp.Body, maxAPIErrorBodyBytes))
	putResp.Body.Close()
	if readErr != nil {
		return transport.RemoteFile{}, fmt.Errorf("%w: read put response: %v", transport.ErrOffline, readErr)
	}
	if putResp.StatusCode < 200 || putResp.StatusCode >= 300 {
		if putResp.StatusCode == http.StatusNotFound || putResp.StatusCode == http.StatusConflict {
			t.invalidateEnsuredDirs()
		}
		return transport.RemoteFile{}, mapWebDAVHTTPError(putResp.StatusCode, putResp.Header, putBody)
	}

	if err := t.moveRaw(ctx, tmpDavPath, dstDavPath); err != nil {
		// Best-effort cleanup of dangling .tmp file on failed MOVE.
		_ = t.deleteRaw(ctx, tmpDavPath)
		return transport.RemoteFile{}, err
	}

	meta, err := t.Stat(ctx, clean)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	md5Hex := hex.EncodeToString(md5Hash.Sum(nil))
	shaHex := hex.EncodeToString(shaHash.Sum(nil))
	t.storeHashCache(meta, md5Hex, shaHex)
	meta.MD5 = md5Hex
	meta.SHA256 = shaHex
	return meta, nil
}

// Move moves srcPath to dstPath server-side with Overwrite: T.
func (t *WebDAVTransport) Move(ctx context.Context, srcPath, dstPath string) error {
	fromClean, err := transport.CleanRelPath(srcPath)
	if err != nil {
		return err
	}
	toClean, err := transport.CleanRelPath(dstPath)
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
	} else if t.rootPrefix != "" {
		if err := t.EnsureDir(ctx, ""); err != nil {
			return err
		}
	}

	return t.moveRaw(ctx, t.toWebDAVPath(fromClean), t.toWebDAVPath(toClean))
}

// Delete removes relPath idempotently (404 is treated as success).
func (t *WebDAVTransport) Delete(ctx context.Context, relPath string) error {
	clean, err := transport.CleanRelPath(relPath)
	if err != nil {
		return err
	}
	if clean == "" {
		return transport.ErrInvalidPath
	}
	return t.deleteRaw(ctx, t.toWebDAVPath(clean))
}

func (t *WebDAVTransport) moveRaw(ctx context.Context, srcDavPath, dstDavPath string) error {
	dstURL := t.buildURL(dstDavPath)
	resp, err := t.doWebDAV(ctx, "MOVE", srcDavPath, map[string]string{
		"Destination": dstURL,
		"Overwrite":   "T",
	}, nil, 0)
	if err != nil {
		return err
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAPIErrorBodyBytes))
	resp.Body.Close()
	if readErr != nil {
		return fmt.Errorf("%w: read move response: %v", transport.ErrOffline, readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return mapWebDAVHTTPError(resp.StatusCode, resp.Header, body)
	}
	return nil
}

func (t *WebDAVTransport) deleteRaw(ctx context.Context, davPath string) error {
	resp, err := t.doWebDAV(ctx, http.MethodDelete, davPath, nil, nil, 0)
	if err != nil {
		return err
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAPIErrorBodyBytes))
	resp.Body.Close()
	if readErr != nil {
		return fmt.Errorf("%w: read delete response: %v", transport.ErrOffline, readErr)
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNoContent ||
		(resp.StatusCode >= 200 && resp.StatusCode < 300) {
		return nil
	}
	return mapWebDAVHTTPError(resp.StatusCode, resp.Header, body)
}

func (t *WebDAVTransport) propfind(ctx context.Context, davPath, depth string) (*davMultiStatus, error) {
	const propBody = `<?xml version="1.0" encoding="utf-8"?>
<D:propfind xmlns:D="DAV:">
  <D:prop>
    <D:resourcetype/>
    <D:getcontentlength/>
    <D:getlastmodified/>
    <D:getetag/>
    <D:displayname/>
  </D:prop>
</D:propfind>`

	resp, err := t.doWebDAV(ctx, "PROPFIND", davPath, map[string]string{
		"Depth":        depth,
		"Content-Type": "application/xml; charset=utf-8",
	}, strings.NewReader(propBody), int64(len(propBody)))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxWebDAVXMLBytes))
	if readErr != nil {
		return nil, fmt.Errorf("%w: read propfind response: %v", transport.ErrOffline, readErr)
	}
	if resp.StatusCode != http.StatusMultiStatus && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		return nil, mapWebDAVHTTPError(resp.StatusCode, resp.Header, body)
	}
	return parseMultiStatus(body)
}

func (t *WebDAVTransport) resolveRuntimeConfig(ctx context.Context) (baseURL string, authHeader string, err error) {
	if t.creds == nil {
		return "", "", transport.ErrUnauthorized
	}
	creds, err := t.creds.Credentials(ctx)
	if err != nil {
		return "", "", err
	}
	login := strings.TrimSpace(creds.Login)
	pass := strings.TrimSpace(creds.AppPassword)
	if login == "" || pass == "" {
		return "", "", transport.ErrUnauthorized
	}
	base := strings.TrimRight(strings.TrimSpace(creds.BaseURL), "/")
	if base == "" {
		base = t.baseURL
	}
	rawAuth := base64.StdEncoding.EncodeToString([]byte(login + ":" + pass))
	return base, "Basic " + rawAuth, nil
}

func (t *WebDAVTransport) doWebDAV(
	ctx context.Context,
	method string,
	davPath string,
	headers map[string]string,
	body io.Reader,
	contentLength int64,
) (*http.Response, error) {
	base, authHeader, err := t.resolveRuntimeConfig(ctx)
	if err != nil {
		return nil, err
	}
	fullURL := joinWebDAVURL(base, davPath)
	req, err := http.NewRequestWithContext(ctx, method, fullURL, body)
	if err != nil {
		return nil, fmt.Errorf("yandex_webdav: build %s request: %w", method, err)
	}
	req.Header.Set("Authorization", authHeader)
	for k, v := range headers {
		if k == "Destination" && strings.HasPrefix(v, t.baseURL) && base != t.baseURL {
			v = base + strings.TrimPrefix(v, t.baseURL)
		}
		req.Header.Set(k, v)
	}
	if body != nil && contentLength >= 0 {
		req.ContentLength = contentLength
	}
	resp, err := t.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: yandex_webdav %s: %v", transport.ErrOffline, method, err)
	}
	return resp, nil
}

func (t *WebDAVTransport) toWebDAVPath(relPath string) string {
	cleaned := strings.Trim(strings.TrimSpace(relPath), "/")
	if t.rootPrefix == "" {
		if cleaned == "" {
			return "/"
		}
		return "/" + cleaned
	}
	if cleaned == "" {
		return t.rootPrefix
	}
	return t.rootPrefix + "/" + cleaned
}

func (t *WebDAVTransport) buildURL(davPath string) string {
	return joinWebDAVURL(t.baseURL, davPath)
}

func joinWebDAVURL(baseURL, davPath string) string {
	trailingSlash := strings.HasSuffix(davPath, "/") && davPath != "/"
	trimmed := strings.Trim(davPath, "/")
	if trimmed == "" {
		return baseURL + "/"
	}
	parts := strings.Split(trimmed, "/")
	encoded := make([]string, len(parts))
	for i, seg := range parts {
		encoded[i] = url.PathEscape(seg)
	}
	out := baseURL + "/" + strings.Join(encoded, "/")
	if trailingSlash {
		out += "/"
	}
	return out
}

func (t *WebDAVTransport) fullDecodeHrefPath(href string) string {
	rawPath := strings.TrimSpace(href)
	if strings.Contains(rawPath, "://") {
		if u, err := url.Parse(rawPath); err == nil {
			rawPath = u.EscapedPath()
			if rawPath == "" {
				rawPath = u.Path
			}
		}
	}
	if unesc, err := url.PathUnescape(rawPath); err == nil {
		rawPath = unesc
	}
	return norm.NFC.String(rawPath)
}

func (t *WebDAVTransport) stripRootPrefix(decodedPath string) (string, bool) {
	p := strings.TrimSuffix(decodedPath, "/")
	if p == "" {
		p = "/"
	}
	if t.rootPrefix == "" {
		if p == "/" {
			return "", true
		}
		return strings.TrimPrefix(p, "/"), true
	}
	if p == t.rootPrefix {
		return "", true
	}
	prefixSlash := t.rootPrefix + "/"
	if strings.HasPrefix(p, prefixSlash) {
		return strings.TrimPrefix(p, prefixSlash), true
	}
	return "", false
}

func (t *WebDAVTransport) responseToRemoteFile(r davResponse, targetNorm, baseDir string) (transport.RemoteFile, bool) {
	decoded := t.fullDecodeHrefPath(r.Href)
	cmp := strings.TrimSuffix(decoded, "/")
	if cmp == "" {
		cmp = "/"
	}
	if cmp == targetNorm {
		return transport.RemoteFile{}, false
	}

	prop, ok := firstOKProp(r.PropStats)
	if !ok {
		return transport.RemoteFile{}, false
	}

	rel, inRoot := t.stripRootPrefix(decoded)
	var name string
	if inRoot && rel != "" {
		name = path.Base(rel)
	} else {
		name = strings.TrimSpace(prop.DisplayName)
		if name == "" {
			name = path.Base(cmp)
		}
		name = norm.NFC.String(name)
		if name == "" || name == "." || name == "/" {
			return transport.RemoteFile{}, false
		}
		if baseDir == "" {
			rel = name
		} else {
			rel = baseDir + "/" + name
		}
	}
	relClean, err := transport.CleanRelPath(rel)
	if err != nil || relClean == "" {
		return transport.RemoteFile{}, false
	}
	return buildWebDAVRemoteFile(relClean, name, prop), true
}

func (t *WebDAVTransport) responseToRemoteFileSingle(r davResponse, relPath string) (transport.RemoteFile, bool) {
	prop, ok := firstOKProp(r.PropStats)
	if !ok {
		return transport.RemoteFile{}, false
	}
	clean := relPath
	if clean == "" {
		decoded := t.fullDecodeHrefPath(r.Href)
		if stripped, ok := t.stripRootPrefix(decoded); ok {
			clean = stripped
		}
	}
	name := path.Base(clean)
	if name == "." || name == "/" {
		name = ""
	}
	return buildWebDAVRemoteFile(clean, name, prop), true
}

func buildWebDAVRemoteFile(relPath, name string, prop davProp) transport.RemoteFile {
	isDir := prop.ResourceType != nil && prop.ResourceType.Collection != nil
	var size int64
	if !isDir && prop.GetContentLength != "" {
		if parsed, err := strconv.ParseInt(strings.TrimSpace(prop.GetContentLength), 10, 64); err == nil && parsed >= 0 {
			size = parsed
		}
	}
	var modTime time.Time
	if lm := strings.TrimSpace(prop.GetLastModified); lm != "" {
		if parsed, err := http.ParseTime(lm); err == nil {
			modTime = parsed.UTC()
		} else if parsed, err := time.Parse(time.RFC3339, lm); err == nil {
			modTime = parsed.UTC()
		}
	}
	etag := strings.TrimSpace(strings.Trim(prop.GetETag, `"`))
	return transport.RemoteFile{
		Path:    norm.NFC.String(relPath),
		Name:    norm.NFC.String(name),
		Size:    size,
		ModTime: modTime,
		ETag:    etag,
		IsDir:   isDir,
	}
}

func isTempWebDAVName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	return strings.HasSuffix(lower, ".tmp") || strings.HasPrefix(lower, ".tmp-")
}

func makeWebDAVHashKey(rf transport.RemoteFile) (webdavHashKey, bool) {
	if rf.IsDir || rf.Path == "" {
		return webdavHashKey{}, false
	}
	var modUnix int64
	if !rf.ModTime.IsZero() {
		modUnix = rf.ModTime.UTC().Unix()
	}
	if rf.ETag == "" && modUnix == 0 {
		return webdavHashKey{}, false
	}
	return webdavHashKey{
		pathKey:     transport.PathKey(rf.Path),
		size:        rf.Size,
		etag:        rf.ETag,
		modTimeUnix: modUnix,
	}, true
}

func (t *WebDAVTransport) storeHashCache(rf transport.RemoteFile, md5Hex, sha256Hex string) {
	key, ok := makeWebDAVHashKey(rf)
	if !ok {
		return
	}
	t.hashMu.Lock()
	t.hashCache[key] = webdavHashVal{md5: md5Hex, sha256: sha256Hex}
	t.hashMu.Unlock()
}

func (t *WebDAVTransport) enrichFromHashCache(rf transport.RemoteFile) transport.RemoteFile {
	key, ok := makeWebDAVHashKey(rf)
	if !ok {
		return rf
	}
	t.hashMu.RLock()
	val, hit := t.hashCache[key]
	t.hashMu.RUnlock()
	if !hit {
		return rf
	}
	t.hashCacheHits.Add(1)
	rf.MD5 = val.md5
	rf.SHA256 = val.sha256
	return rf
}

type webdavHashReader struct {
	rc        io.ReadCloser
	md5Hash   hash.Hash
	sha256H   hash.Hash
	transport *WebDAVTransport
	meta      transport.RemoteFile
	readBytes int64
	eofSeen   bool
}

func (r *webdavHashReader) Read(p []byte) (int, error) {
	n, err := r.rc.Read(p)
	if n > 0 {
		r.readBytes += int64(n)
		_, _ = r.md5Hash.Write(p[:n])
		_, _ = r.sha256H.Write(p[:n])
	}
	if errors.Is(err, io.EOF) && !r.eofSeen {
		r.eofSeen = true
		if r.meta.Size == 0 || r.readBytes == r.meta.Size {
			r.transport.storeHashCache(
				r.meta,
				hex.EncodeToString(r.md5Hash.Sum(nil)),
				hex.EncodeToString(r.sha256H.Sum(nil)),
			)
		}
	}
	return n, err
}

func (r *webdavHashReader) Close() error {
	return r.rc.Close()
}

type davMultiStatus struct {
	Responses []davResponse `xml:"response"`
}

type davResponse struct {
	Href      string        `xml:"href"`
	PropStats []davPropStat `xml:"propstat"`
}

type davPropStat struct {
	Prop   davProp `xml:"prop"`
	Status string  `xml:"status"`
}

type davProp struct {
	ResourceType        *davResourceType `xml:"resourcetype"`
	GetContentLength    string           `xml:"getcontentlength"`
	GetLastModified     string           `xml:"getlastmodified"`
	GetETag             string           `xml:"getetag"`
	DisplayName         string           `xml:"displayname"`
	QuotaAvailableBytes string           `xml:"quota-available-bytes"`
	QuotaUsedBytes      string           `xml:"quota-used-bytes"`
}

type davResourceType struct {
	Collection *struct{} `xml:"collection"`
}

func parseMultiStatus(body []byte) (*davMultiStatus, error) {
	var ms davMultiStatus
	if len(bytes.TrimSpace(body)) == 0 {
		return &ms, nil
	}
	if err := xml.Unmarshal(body, &ms); err != nil {
		return nil, fmt.Errorf("yandex_webdav: parse multistatus xml: %w", err)
	}
	return &ms, nil
}

func isPropStatusOK(status string) bool {
	s := strings.TrimSpace(status)
	return s == "" || strings.Contains(s, " 200 ")
}

func firstOKProp(stats []davPropStat) (davProp, bool) {
	for _, ps := range stats {
		if isPropStatusOK(ps.Status) {
			return ps.Prop, true
		}
	}
	return davProp{}, false
}

func parseOptionalInt64(raw string) (int64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	v, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func mapWebDAVHTTPError(statusCode int, headers http.Header, body []byte) error {
	snippet := strings.TrimSpace(string(body))
	if len(snippet) > 200 {
		snippet = snippet[:200]
	}
	detail := fmt.Sprintf("yandex_webdav HTTP %d", statusCode)
	if snippet != "" && !strings.HasPrefix(snippet, "<") {
		detail += ": " + snippet
	}

	switch statusCode {
	case http.StatusUnauthorized:
		return fmt.Errorf("%w: %s", transport.ErrUnauthorized, detail)
	case http.StatusForbidden:
		return fmt.Errorf("%w: %s", transport.ErrForbidden, detail)
	case http.StatusNotFound:
		return fmt.Errorf("%w: %s", transport.ErrNotFound, detail)
	case http.StatusConflict, http.StatusPreconditionFailed:
		return fmt.Errorf("%w: %s", transport.ErrConflict, detail)
	case http.StatusInsufficientStorage:
		return fmt.Errorf("%w: %s", transport.ErrQuotaExceeded, detail)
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
