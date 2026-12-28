package yandex

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"MyRreader/internal/sync/secrets"
	"MyRreader/internal/sync/transport"
	"MyRreader/internal/sync/transport/transporttest"
	"golang.org/x/text/unicode/norm"
)

type fakeDavEntry struct {
	isDir   bool
	data    []byte
	etag    string
	modTime time.Time
}

type fakeDavMove struct {
	src       string
	dst       string
	overwrite string
}

type fakeYandexWebDAV struct {
	mu          sync.Mutex
	server      *httptest.Server
	entries     map[string]*fakeDavEntry // normalized path (e.g. "/", "/MyReader", "/MyReader/Books/a.fb2")
	displayPath map[string]string        // lower-key -> canonical path
	etagSeq     int64
	validAuth   string
	faultKind   *transporttest.FaultKind
	faultRetry  time.Duration
	putPaths    []string
	mkcolPaths  []string
	moves       []fakeDavMove
}

func newFakeYandexWebDAV(t *testing.T, login, appPassword string) *fakeYandexWebDAV {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	f := &fakeYandexWebDAV{
		entries: map[string]*fakeDavEntry{
			"/": {isDir: true, modTime: now},
		},
		displayPath: map[string]string{"/": "/"},
		validAuth:   "Basic " + base64.StdEncoding.EncodeToString([]byte(login+":"+appPassword)),
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeYandexWebDAV) SetNextFault(kind transporttest.FaultKind, retryAfter time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := kind
	f.faultKind = &k
	f.faultRetry = retryAfter
}

func (f *fakeYandexWebDAV) ClearFault() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.faultKind = nil
	f.faultRetry = 0
}

func (f *fakeYandexWebDAV) checkFault(w http.ResponseWriter) bool {
	f.mu.Lock()
	if f.faultKind == nil {
		f.mu.Unlock()
		return false
	}
	kind := *f.faultKind
	retry := f.faultRetry
	f.faultKind = nil
	f.faultRetry = 0
	f.mu.Unlock()

	switch kind {
	case transporttest.FaultUnauthorized:
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	case transporttest.FaultForbidden:
		http.Error(w, "Forbidden", http.StatusForbidden)
	case transporttest.FaultRateLimited:
		if retry > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())))
		}
		http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
	case transporttest.FaultQuotaExceeded:
		http.Error(w, "Insufficient Storage", http.StatusInsufficientStorage)
	case transporttest.FaultOffline:
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				conn.Close()
				return true
			}
		}
		http.Error(w, "Bad Gateway", http.StatusBadGateway)
	}
	return true
}

func normDavPath(raw string) (key string, canonical string) {
	p := norm.NFC.String(strings.TrimSpace(raw))
	if p == "" || p == "/" {
		return "/", "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = strings.TrimRight(p, "/")
	if p == "" {
		return "/", "/"
	}
	return strings.ToLower(p), p
}

func (f *fakeYandexWebDAV) handle(w http.ResponseWriter, r *http.Request) {
	if f.checkFault(w) {
		return
	}
	if f.validAuth != "" && r.Header.Get("Authorization") != f.validAuth {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	reqPath := r.URL.Path
	if r.URL.RawPath != "" {
		if unesc, err := url.PathUnescape(r.URL.RawPath); err == nil {
			reqPath = unesc
		}
	}

	switch r.Method {
	case "PROPFIND":
		f.handlePropfind(w, r, reqPath)
	case "MKCOL":
		f.handleMkcol(w, reqPath)
	case http.MethodPut:
		f.handlePut(w, r, reqPath)
	case http.MethodGet:
		f.handleGet(w, reqPath)
	case "MOVE":
		f.handleMove(w, r, reqPath)
	case http.MethodDelete:
		f.handleDelete(w, reqPath)
	default:
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
	}
}

func (f *fakeYandexWebDAV) handlePropfind(w http.ResponseWriter, r *http.Request, reqPath string) {
	depth := strings.TrimSpace(r.Header.Get("Depth"))
	if depth == "" {
		depth = "1"
	}
	key, canon := normDavPath(reqPath)

	f.mu.Lock()
	defer f.mu.Unlock()

	entry, ok := f.entries[key]
	if !ok {
		http.Error(w, "Not Found", http.StatusNotFound)
		return
	}

	var items []string
	items = append(items, f.formatPropResponse(canon, entry, key == "/"))
	if depth == "1" && entry.isDir {
		prefix := canon
		if prefix != "/" {
			prefix += "/"
		}
		var childKeys []string
		for k, cCanon := range f.displayPath {
			if k == key || !strings.HasPrefix(cCanon, prefix) {
				continue
			}
			rest := strings.TrimPrefix(cCanon, prefix)
			if rest != "" && !strings.Contains(rest, "/") {
				childKeys = append(childKeys, k)
			}
		}
		sort.Strings(childKeys)
		for _, ck := range childKeys {
			items = append(items, f.formatPropResponse(f.displayPath[ck], f.entries[ck], false))
		}
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">`+strings.Join(items, "")+`</D:multistatus>`)
}

func (f *fakeYandexWebDAV) formatPropResponse(canonPath string, e *fakeDavEntry, includeQuota bool) string {
	href := joinWebDAVURL("", canonPath)
	if e.isDir && !strings.HasSuffix(href, "/") {
		href += "/"
	}
	name := path.Base(canonPath)
	if canonPath == "/" {
		name = ""
	}
	var props strings.Builder
	if e.isDir {
		props.WriteString("<D:resourcetype><D:collection/></D:resourcetype>")
	} else {
		props.WriteString("<D:resourcetype/>")
		props.WriteString(fmt.Sprintf("<D:getcontentlength>%d</D:getcontentlength>", len(e.data)))
		if e.etag != "" {
			props.WriteString(fmt.Sprintf(`<D:getetag>"%s"</D:getetag>`, xmlEscape(e.etag)))
		}
	}
	if !e.modTime.IsZero() {
		props.WriteString(fmt.Sprintf("<D:getlastmodified>%s</D:getlastmodified>", e.modTime.UTC().Format(http.TimeFormat)))
	}
	if name != "" {
		props.WriteString(fmt.Sprintf("<D:displayname>%s</D:displayname>", xmlEscape(name)))
	}
	if includeQuota {
		props.WriteString("<D:quota-used-bytes>1048576</D:quota-used-bytes><D:quota-available-bytes>5368709120</D:quota-available-bytes>")
	}
	return fmt.Sprintf("<D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>",
		xmlEscape(href), props.String())
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

func (f *fakeYandexWebDAV) handleMkcol(w http.ResponseWriter, reqPath string) {
	key, canon := normDavPath(reqPath)
	f.mu.Lock()
	defer f.mu.Unlock()

	f.mkcolPaths = append(f.mkcolPaths, canon)

	if existing, ok := f.entries[key]; ok {
		if existing.isDir {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		http.Error(w, "Conflict", http.StatusConflict)
		return
	}
	parent := path.Dir(canon)
	pKey, _ := normDavPath(parent)
	if pEntry, ok := f.entries[pKey]; !ok || !pEntry.isDir {
		http.Error(w, "Conflict", http.StatusConflict)
		return
	}
	f.entries[key] = &fakeDavEntry{isDir: true, modTime: time.Now().UTC().Truncate(time.Second)}
	f.displayPath[key] = canon
	w.WriteHeader(http.StatusCreated)
}

func (f *fakeYandexWebDAV) handlePut(w http.ResponseWriter, r *http.Request, reqPath string) {
	key, canon := normDavPath(reqPath)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.putPaths = append(f.putPaths, canon)
	parent := path.Dir(canon)
	pKey, _ := normDavPath(parent)
	if pEntry, ok := f.entries[pKey]; !ok || !pEntry.isDir {
		http.Error(w, "Conflict", http.StatusConflict)
		return
	}
	f.etagSeq++
	sum := md5.Sum(data)
	f.entries[key] = &fakeDavEntry{
		isDir:   false,
		data:    data,
		etag:    fmt.Sprintf("%s-%d", hex.EncodeToString(sum[:]), f.etagSeq),
		modTime: time.Now().UTC().Truncate(time.Second),
	}
	f.displayPath[key] = canon
	w.WriteHeader(http.StatusCreated)
}

func (f *fakeYandexWebDAV) handleGet(w http.ResponseWriter, reqPath string) {
	key, _ := normDavPath(reqPath)
	f.mu.Lock()
	entry, ok := f.entries[key]
	if !ok || entry.isDir {
		f.mu.Unlock()
		http.Error(w, "Not Found", http.StatusNotFound)
		return
	}
	data := append([]byte(nil), entry.data...)
	etag := entry.etag
	f.mu.Unlock()

	if etag != "" {
		w.Header().Set("ETag", `"`+etag+`"`)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (f *fakeYandexWebDAV) handleMove(w http.ResponseWriter, r *http.Request, reqPath string) {
	srcKey, srcCanon := normDavPath(reqPath)
	destRaw := strings.TrimSpace(r.Header.Get("Destination"))
	if destRaw == "" {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	u, err := url.Parse(destRaw)
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	destPath := u.Path
	if u.RawPath != "" {
		if unesc, err := url.PathUnescape(u.RawPath); err == nil {
			destPath = unesc
		}
	}
	dstKey, dstCanon := normDavPath(destPath)
	overwrite := strings.TrimSpace(r.Header.Get("Overwrite"))
	if overwrite == "" {
		overwrite = "T"
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.moves = append(f.moves, fakeDavMove{
		src:       srcCanon,
		dst:       dstCanon,
		overwrite: overwrite,
	})

	srcEntry, ok := f.entries[srcKey]
	if !ok {
		http.Error(w, "Not Found", http.StatusNotFound)
		return
	}
	dstParentKey, _ := normDavPath(path.Dir(dstCanon))
	if p, ok := f.entries[dstParentKey]; !ok || !p.isDir {
		http.Error(w, "Conflict", http.StatusConflict)
		return
	}
	_, dstExists := f.entries[dstKey]
	if dstExists && !strings.EqualFold(overwrite, "T") {
		http.Error(w, "Precondition Failed", http.StatusPreconditionFailed)
		return
	}

	delete(f.entries, srcKey)
	delete(f.displayPath, srcKey)
	f.entries[dstKey] = srcEntry
	f.displayPath[dstKey] = dstCanon

	if dstExists {
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
}

func (f *fakeYandexWebDAV) handleDelete(w http.ResponseWriter, reqPath string) {
	key, _ := normDavPath(reqPath)
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.entries[key]; !ok {
		http.Error(w, "Not Found", http.StatusNotFound)
		return
	}
	delete(f.entries, key)
	delete(f.displayPath, key)
	w.WriteHeader(http.StatusNoContent)
}

func TestWebDAVTransportContract(t *testing.T) {
	transporttest.Run(t, func(t *testing.T) transporttest.Fixture {
		fake := newFakeYandexWebDAV(t, "reader@yandex.ru", "app-pass-123")
		wt := NewWebDAVTransport(WebDAVOptions{
			BaseURL: fake.server.URL,
			Credentials: StaticWebDAVCredentials{
				Creds: WebDAVCredentials{
					Login:       "reader@yandex.ru",
					AppPassword: "app-pass-123",
				},
			},
		})
		return transporttest.Fixture{
			Transport: wt,
			Faults:    fake,
		}
	})
}

func TestWebDAVPutUsesTmpAndMoveOverwriteTAndHashCache(t *testing.T) {
	fake := newFakeYandexWebDAV(t, "user@yandex.ru", "secret-app-pw")
	wt := NewWebDAVTransport(WebDAVOptions{
		BaseURL: fake.server.URL,
		Credentials: StaticWebDAVCredentials{
			Creds: WebDAVCredentials{
				Login:       "user@yandex.ru",
				AppPassword: "secret-app-pw",
			},
		},
	})
	ctx := context.Background()

	payload := []byte("hello-webdav-atomic-upload-payload")
	meta, err := wt.Put(ctx, "Books/test book.fb2", bytes.NewReader(payload), int64(len(payload)), transport.PutOptions{})
	if err != nil {
		t.Fatalf("Put failed: %v", err)
	}

	// Verify atomic PUT <path>.tmp -> MOVE <path> with Overwrite: T
	fake.mu.Lock()
	putPaths := append([]string(nil), fake.putPaths...)
	moves := append([]fakeDavMove(nil), fake.moves...)
	fake.mu.Unlock()

	if len(putPaths) != 1 || putPaths[0] != "/MyReader/Books/test book.fb2.tmp" {
		t.Fatalf("expected PUT to .tmp path, got %v", putPaths)
	}
	if len(moves) != 1 || moves[0].src != "/MyReader/Books/test book.fb2.tmp" ||
		moves[0].dst != "/MyReader/Books/test book.fb2" || moves[0].overwrite != "T" {
		t.Fatalf("expected MOVE .tmp -> target with Overwrite: T, got %+v", moves)
	}

	wantMD5 := md5.Sum(payload)
	wantSHA := sha256.Sum256(payload)
	if meta.MD5 != hex.EncodeToString(wantMD5[:]) {
		t.Fatalf("Put MD5 = %q, want %q", meta.MD5, hex.EncodeToString(wantMD5[:]))
	}
	if meta.SHA256 != hex.EncodeToString(wantSHA[:]) {
		t.Fatalf("Put SHA256 = %q, want %q", meta.SHA256, hex.EncodeToString(wantSHA[:]))
	}

	// Stat & List must hit local hash cache.
	beforeHits := wt.HashCacheHits()
	st, err := wt.Stat(ctx, "Books/test book.fb2")
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if st.MD5 != meta.MD5 || st.SHA256 != meta.SHA256 {
		t.Fatalf("Stat hashes mismatch: got (%q, %q), want (%q, %q)", st.MD5, st.SHA256, meta.MD5, meta.SHA256)
	}
	listed, err := wt.List(ctx, "Books")
	if err != nil || len(listed) != 1 {
		t.Fatalf("List: len=%d err=%v", len(listed), err)
	}
	if listed[0].MD5 != meta.MD5 {
		t.Fatalf("List MD5 mismatch: %q vs %q", listed[0].MD5, meta.MD5)
	}
	if wt.HashCacheHits() < beforeHits+2 {
		t.Fatalf("expected >= 2 hash cache hits, got %d -> %d", beforeHits, wt.HashCacheHits())
	}

	// Remote modification (new ETag/data) must invalidate cache key cleanly, then Open re-populates it.
	newPayload := []byte("changed-remotely-by-phone")
	fake.mu.Lock()
	entry := fake.entries["/myreader/books/test book.fb2"]
	entry.data = newPayload
	entry.etag = "new-etag-999"
	fake.mu.Unlock()

	stChanged, err := wt.Stat(ctx, "Books/test book.fb2")
	if err != nil {
		t.Fatalf("Stat after remote change: %v", err)
	}
	if stChanged.MD5 != "" {
		t.Fatalf("expected empty MD5 on cache miss after remote change, got %q", stChanged.MD5)
	}

	rc, _, err := wt.Open(ctx, "Books/test book.fb2")
	if err != nil {
		t.Fatalf("Open after remote change: %v", err)
	}
	gotBytes, err := io.ReadAll(rc)
	rc.Close()
	if err != nil || !bytes.Equal(gotBytes, newPayload) {
		t.Fatalf("Open content mismatch: err=%v", err)
	}

	stAfterOpen, err := wt.Stat(ctx, "Books/test book.fb2")
	if err != nil {
		t.Fatalf("Stat after Open: %v", err)
	}
	wantNewMD5 := md5.Sum(newPayload)
	if stAfterOpen.MD5 != hex.EncodeToString(wantNewMD5[:]) {
		t.Fatalf("expected Open to warm hash cache: got %q, want %q", stAfterOpen.MD5, hex.EncodeToString(wantNewMD5[:]))
	}
}

func TestWebDAVCredentialStoreDPAPI(t *testing.T) {
	dir := t.TempDir()
	secPath := filepath.Join(dir, secrets.DefaultFileName)
	store := secrets.NewStoreWithProtector(secPath, fakeProtector{})
	credStore := NewWebDAVCredentialStore(store)

	if credStore.Status().Connected {
		t.Fatalf("expected disconnected initial status")
	}
	if _, err := credStore.SaveCredentials("", "pass"); err == nil {
		t.Fatalf("expected validation error for empty login")
	}

	st, err := credStore.SaveCredentials("archivist@yandex.ru", "my-app-password")
	if err != nil {
		t.Fatalf("SaveCredentials: %v", err)
	}
	if !st.Connected || st.Login != "archivist@yandex.ru" {
		t.Fatalf("unexpected status: %+v", st)
	}

	// Re-open store from disk and verify encrypted persistence.
	reopened := NewWebDAVCredentialStore(secrets.NewStoreWithProtector(secPath, fakeProtector{}))
	creds, err := reopened.Credentials(context.Background())
	if err != nil {
		t.Fatalf("Credentials after reopen: %v", err)
	}
	if creds.Login != "archivist@yandex.ru" || creds.AppPassword != "my-app-password" {
		t.Fatalf("unexpected loaded credentials: %+v", creds)
	}

	if err := reopened.Disconnect(); err != nil {
		t.Fatalf("Disconnect: %v", err)
	}
	if _, err := reopened.Credentials(context.Background()); !errors.Is(err, transport.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized after disconnect, got %v", err)
	}
}

func TestWebDAVHTTP423IsRateLimitedAndRetried(t *testing.T) {
	fake := newFakeYandexWebDAV(t, "user@yandex.ru", "secret-pw")
	var attempts int
	var mu sync.Mutex
	baseHandler := fake.server.Config.Handler
	fake.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			mu.Lock()
			attempts++
			cur := attempts
			mu.Unlock()
			if cur == 1 {
				http.Error(w, "Locked", http.StatusLocked)
				return
			}
		}
		baseHandler.ServeHTTP(w, r)
	})

	wt := NewWebDAVTransport(WebDAVOptions{
		BaseURL: fake.server.URL,
		Credentials: StaticWebDAVCredentials{
			Creds: WebDAVCredentials{Login: "user@yandex.ru", AppPassword: "secret-pw"},
		},
	})
	rawErr := mapWebDAVHTTPError(http.StatusLocked, http.Header{}, []byte("Locked"))
	if !errors.Is(rawErr, transport.ErrRateLimited) {
		t.Fatalf("expected HTTP 423 to map to ErrRateLimited, got %v", rawErr)
	}

	retrying := transport.WithRetry(wt, transport.RetryPolicy{
		MaxAttempts: 3,
		BaseDelay:   time.Millisecond,
		MaxDelay:    5 * time.Millisecond,
		Sleep:       func(context.Context, time.Duration) error { return nil },
	})
	payload := []byte("locked-then-ok")
	if _, err := retrying.Put(context.Background(), "Books/locked.fb2", bytes.NewReader(payload), int64(len(payload)), transport.PutOptions{}); err != nil {
		t.Fatalf("Put with retry after HTTP 423 failed: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("expected 2 PUT attempts (423 then 201), got %d", attempts)
	}
}

func TestWebDAVEnsureDirCacheAvoidsDuplicateMKCOL(t *testing.T) {
	fake := newFakeYandexWebDAV(t, "user@yandex.ru", "secret-pw")
	wt := NewWebDAVTransport(WebDAVOptions{
		BaseURL: fake.server.URL,
		Credentials: StaticWebDAVCredentials{
			Creds: WebDAVCredentials{Login: "user@yandex.ru", AppPassword: "secret-pw"},
		},
	})
	ctx := context.Background()

	payload1 := []byte("first-book")
	payload2 := []byte("second-book")
	if _, err := wt.Put(ctx, "Books/a.fb2", bytes.NewReader(payload1), int64(len(payload1)), transport.PutOptions{}); err != nil {
		t.Fatalf("first Put: %v", err)
	}
	if _, err := wt.Put(ctx, "Books/b.fb2", bytes.NewReader(payload2), int64(len(payload2)), transport.PutOptions{}); err != nil {
		t.Fatalf("second Put: %v", err)
	}

	fake.mu.Lock()
	mkcols := append([]string(nil), fake.mkcolPaths...)
	fake.mu.Unlock()

	if len(mkcols) != 2 || mkcols[0] != "/MyReader" || mkcols[1] != "/MyReader/Books" {
		t.Fatalf("expected exactly 2 MKCOL calls (/MyReader, /MyReader/Books), got %v", mkcols)
	}
}
