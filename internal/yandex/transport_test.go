package yandex

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"MyRreader/internal/sync/secrets"
	"MyRreader/internal/sync/transport"
	"MyRreader/internal/sync/transport/transporttest"
)

type fakeProtector struct{}

func (fakeProtector) Protect(b []byte) ([]byte, error)   { return append([]byte("ENC:"), b...), nil }
func (fakeProtector) Unprotect(b []byte) ([]byte, error) { return bytes.TrimPrefix(b, []byte("ENC:")), nil }

type fakeDiskEntry struct {
	isDir    bool
	data     []byte
	md5Hex   string
	shaHex   string
	modTime  time.Time
	revision int64
}

type fakeYandexDisk struct {
	mu          sync.Mutex
	server      *httptest.Server
	entries     map[string]*fakeDiskEntry // key: transport.PathKey(relPath), value: entry; "" = root
	pathsByKey  map[string]string         // canonical display relPath (NFC)
	revSeq      int64
	opSeq       int64
	ops         map[string][]string // opID -> remaining status queue
	uploads     map[string]string   // uploadID -> relPath
	downloads   map[string]string   // downloadID -> relPath
	uploadHits  atomic.Int32
	listCalls   atomic.Int32
	asyncMoves  bool
	asyncDels   bool
	failOp      bool
	forbidQuota bool
	validToken  string
	faultKind   *transporttest.FaultKind
	faultRetry  time.Duration
	authSeenOn  []string
}

func newFakeYandexDisk(t *testing.T, validToken string) *fakeYandexDisk {
	t.Helper()
	f := &fakeYandexDisk{
		entries:    map[string]*fakeDiskEntry{"": {isDir: true, modTime: time.Now().UTC(), revision: 1}},
		pathsByKey: map[string]string{"": ""},
		revSeq:     1,
		ops:        map[string][]string{},
		uploads:    map[string]string{},
		downloads:  map[string]string{},
		validToken: validToken,
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeYandexDisk) SetNextFault(kind transporttest.FaultKind, retryAfter time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := kind
	f.faultKind = &k
	f.faultRetry = retryAfter
}

func (f *fakeYandexDisk) ClearFault() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.faultKind = nil
	f.faultRetry = 0
}

func (f *fakeYandexDisk) checkFault(w http.ResponseWriter) bool {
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
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "UnauthorizedError", "message": "Unauthorized"})
	case transporttest.FaultForbidden:
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "ForbiddenError", "message": "Forbidden"})
	case transporttest.FaultRateLimited:
		if retry > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())))
		}
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "TooManyRequestsError", "message": "Too many requests"})
	case transporttest.FaultQuotaExceeded:
		writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "DiskStorageQuotaExhaustedError", "message": "Disk full"})
	case transporttest.FaultOffline:
		hj, ok := w.(http.Hijacker)
		if ok {
			if conn, _, err := hj.Hijack(); err == nil {
				conn.Close()
				return true
			}
		}
		w.WriteHeader(http.StatusBadGateway)
	}
	return true
}

func (f *fakeYandexDisk) handle(w http.ResponseWriter, r *http.Request) {
	// Storage upload/download endpoints must NOT receive Authorization header.
	if strings.HasPrefix(r.URL.Path, "/storage/") {
		if r.Header.Get("Authorization") != "" {
			f.mu.Lock()
			f.authSeenOn = append(f.authSeenOn, r.URL.Path)
			f.mu.Unlock()
		}
		f.handleStorage(w, r)
		return
	}

	if f.checkFault(w) {
		return
	}

	if f.validToken != "" {
		want := "OAuth " + f.validToken
		if r.Header.Get("Authorization") != want {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "UnauthorizedError", "message": "bad token"})
			return
		}
	}

	switch {
	case r.URL.Path == "/v1/disk" && r.Method == http.MethodGet:
		f.mu.Lock()
		forbid := f.forbidQuota
		f.mu.Unlock()
		if forbid {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "ForbiddenError", "message": "no disk.info"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"total_space": 10737418240,
			"used_space":  2147483648,
		})

	case r.URL.Path == "/v1/disk/resources" && r.Method == http.MethodPut:
		f.handleMkdir(w, r)
	case r.URL.Path == "/v1/disk/resources" && r.Method == http.MethodGet:
		f.handleGetResource(w, r)
	case r.URL.Path == "/v1/disk/resources" && r.Method == http.MethodDelete:
		f.handleDelete(w, r)
	case r.URL.Path == "/v1/disk/resources/upload" && r.Method == http.MethodGet:
		f.handleUploadLink(w, r)
	case r.URL.Path == "/v1/disk/resources/download" && r.Method == http.MethodGet:
		f.handleDownloadLink(w, r)
	case r.URL.Path == "/v1/disk/resources/move" && r.Method == http.MethodPost:
		f.handleMove(w, r)
	case strings.HasPrefix(r.URL.Path, "/v1/disk/operations/") && r.Method == http.MethodGet:
		f.handleOperation(w, r)
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "DiskNotFoundError", "message": "unknown endpoint"})
	}
}

func stripAppPrefix(raw string) (string, error) {
	if !strings.HasPrefix(raw, AppRootPrefix) {
		return "", transport.ErrInvalidPath
	}
	rel := strings.TrimPrefix(raw, AppRootPrefix)
	if rel == "" {
		return "", nil
	}
	return transport.CleanRelPath(rel)
}

func (f *fakeYandexDisk) handleMkdir(w http.ResponseWriter, r *http.Request) {
	rel, err := stripAppPrefix(r.URL.Query().Get("path"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "FieldValidationError"})
		return
	}
	key := transport.PathKey(rel)
	f.mu.Lock()
	defer f.mu.Unlock()
	if existing, ok := f.entries[key]; ok {
		if existing.isDir {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error":   "DiskPathPointsToExistentDirectoryError",
				"message": "Directory already exists",
			})
			return
		}
		writeJSON(w, http.StatusConflict, map[string]string{"error": "DiskResourceAlreadyExistsError"})
		return
	}
	parent := parentRel(rel)
	if _, ok := f.entries[transport.PathKey(parent)]; !ok {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "DiskPathDoesntExistsError"})
		return
	}
	f.revSeq++
	f.entries[key] = &fakeDiskEntry{isDir: true, modTime: time.Now().UTC(), revision: f.revSeq}
	f.pathsByKey[key] = rel
	writeJSON(w, http.StatusCreated, map[string]any{"href": f.server.URL + "/v1/disk/resources?path=" + url.QueryEscape(AppRootPrefix+rel)})
}

func (f *fakeYandexDisk) handleGetResource(w http.ResponseWriter, r *http.Request) {
	rel, err := stripAppPrefix(r.URL.Query().Get("path"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "FieldValidationError"})
		return
	}
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if v, convErr := strconv.Atoi(raw); convErr == nil {
			limit = v
		}
	}
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		if v, convErr := strconv.Atoi(raw); convErr == nil {
			offset = v
		}
	}

	key := transport.PathKey(rel)
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.entries[key]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "DiskNotFoundError", "message": "not found"})
		return
	}
	resp := f.buildItemJSON(f.pathsByKey[key], entry)
	if entry.isDir && limit > 0 {
		f.listCalls.Add(1)
		children := make([]string, 0)
		for k, p := range f.pathsByKey {
			if k == "" || k == key {
				continue
			}
			if transport.PathKey(parentRel(p)) == key {
				children = append(children, k)
			}
		}
		sort.Strings(children)
		total := len(children)
		if offset > total {
			offset = total
		}
		end := offset + limit
		if end > total {
			end = total
		}
		items := make([]map[string]any, 0, end-offset)
		for _, ck := range children[offset:end] {
			items = append(items, f.buildItemJSON(f.pathsByKey[ck], f.entries[ck]))
		}
		resp["_embedded"] = map[string]any{
			"items":  items,
			"limit":  limit,
			"offset": offset,
			"total":  total,
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (f *fakeYandexDisk) buildItemJSON(rel string, e *fakeDiskEntry) map[string]any {
	name := ""
	if rel != "" {
		name = path.Base(rel)
	}
	typ := "file"
	if e.isDir {
		typ = "dir"
	}
	m := map[string]any{
		"name":     name,
		"path":     AppRootPrefix + rel,
		"type":     typ,
		"modified": e.modTime.Format(time.RFC3339Nano),
		"revision": e.revision,
	}
	if !e.isDir {
		m["size"] = len(e.data)
		m["md5"] = e.md5Hex
		m["sha256"] = e.shaHex
	}
	return m
}

func (f *fakeYandexDisk) handleUploadLink(w http.ResponseWriter, r *http.Request) {
	rel, err := stripAppPrefix(r.URL.Query().Get("path"))
	if err != nil || rel == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "FieldValidationError"})
		return
	}
	f.uploadHits.Add(1)
	id := strconv.Itoa(int(f.uploadHits.Load()))
	f.mu.Lock()
	f.uploads[id] = rel
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"href":      f.server.URL + "/storage/upload/" + id,
		"method":    "PUT",
		"templated": false,
	})
}

func (f *fakeYandexDisk) handleDownloadLink(w http.ResponseWriter, r *http.Request) {
	rel, err := stripAppPrefix(r.URL.Query().Get("path"))
	if err != nil || rel == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "FieldValidationError"})
		return
	}
	key := transport.PathKey(rel)
	f.mu.Lock()
	_, ok := f.entries[key]
	if !ok {
		f.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "DiskNotFoundError"})
		return
	}
	id := strconv.FormatInt(f.revSeq+int64(len(f.downloads)+1), 10)
	f.downloads[id] = rel
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"href":      f.server.URL + "/storage/download/" + id,
		"method":    "GET",
		"templated": false,
	})
}

func (f *fakeYandexDisk) handleStorage(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/storage/upload/") && r.Method == http.MethodPut {
		id := strings.TrimPrefix(r.URL.Path, "/storage/upload/")
		f.mu.Lock()
		rel, ok := f.uploads[id]
		delete(f.uploads, id)
		f.mu.Unlock()
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "UploadExpired"})
			return
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		md5Sum := md5.Sum(data)
		shaSum := sha256.Sum256(data)
		key := transport.PathKey(rel)
		f.mu.Lock()
		f.revSeq++
		f.entries[key] = &fakeDiskEntry{
			isDir:    false,
			data:     data,
			md5Hex:   hex.EncodeToString(md5Sum[:]),
			shaHex:   hex.EncodeToString(shaSum[:]),
			modTime:  time.Now().UTC(),
			revision: f.revSeq,
		}
		f.pathsByKey[key] = rel
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		return
	}

	if strings.HasPrefix(r.URL.Path, "/storage/download/") && r.Method == http.MethodGet {
		id := strings.TrimPrefix(r.URL.Path, "/storage/download/")
		f.mu.Lock()
		rel, ok := f.downloads[id]
		var data []byte
		if ok {
			if e, exists := f.entries[transport.PathKey(rel)]; exists && !e.isDir {
				data = append([]byte(nil), e.data...)
			} else {
				ok = false
			}
		}
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}

	w.WriteHeader(http.StatusNotFound)
}

func (f *fakeYandexDisk) handleMove(w http.ResponseWriter, r *http.Request) {
	src, err := stripAppPrefix(r.URL.Query().Get("from"))
	if err != nil || src == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "FieldValidationError"})
		return
	}
	dst, err := stripAppPrefix(r.URL.Query().Get("path"))
	if err != nil || dst == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "FieldValidationError"})
		return
	}
	srcKey := transport.PathKey(src)
	dstKey := transport.PathKey(dst)

	f.mu.Lock()
	entry, ok := f.entries[srcKey]
	if !ok {
		f.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "DiskNotFoundError"})
		return
	}
	if f.asyncMoves {
		f.opSeq++
		opID := fmt.Sprintf("mv-%d", f.opSeq)
		if f.failOp {
			f.ops[opID] = []string{"in-progress", "failed"}
		} else {
			f.ops[opID] = []string{"in-progress", "success"}
			delete(f.entries, srcKey)
			delete(f.pathsByKey, srcKey)
			f.revSeq++
			entry.revision = f.revSeq
			f.entries[dstKey] = entry
			f.pathsByKey[dstKey] = dst
		}
		f.mu.Unlock()
		writeJSON(w, http.StatusAccepted, map[string]any{
			"href":      f.server.URL + "/v1/disk/operations/" + opID,
			"method":    "GET",
			"templated": false,
		})
		return
	}
	delete(f.entries, srcKey)
	delete(f.pathsByKey, srcKey)
	f.revSeq++
	entry.revision = f.revSeq
	f.entries[dstKey] = entry
	f.pathsByKey[dstKey] = dst
	f.mu.Unlock()
	writeJSON(w, http.StatusCreated, map[string]any{"href": f.server.URL + "/v1/disk/resources?path=" + url.QueryEscape(AppRootPrefix+dst)})
}

func (f *fakeYandexDisk) handleDelete(w http.ResponseWriter, r *http.Request) {
	rel, err := stripAppPrefix(r.URL.Query().Get("path"))
	if err != nil || rel == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "FieldValidationError"})
		return
	}
	key := transport.PathKey(rel)
	f.mu.Lock()
	if _, ok := f.entries[key]; !ok {
		f.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "DiskNotFoundError"})
		return
	}
	if f.asyncDels {
		f.opSeq++
		opID := fmt.Sprintf("del-%d", f.opSeq)
		f.ops[opID] = []string{"in-progress", "success"}
		delete(f.entries, key)
		delete(f.pathsByKey, key)
		f.mu.Unlock()
		writeJSON(w, http.StatusAccepted, map[string]any{
			"href":      f.server.URL + "/v1/disk/operations/" + opID,
			"method":    "GET",
			"templated": false,
		})
		return
	}
	delete(f.entries, key)
	delete(f.pathsByKey, key)
	f.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeYandexDisk) handleOperation(w http.ResponseWriter, r *http.Request) {
	opID := strings.TrimPrefix(r.URL.Path, "/v1/disk/operations/")
	f.mu.Lock()
	seq := f.ops[opID]
	status := "success"
	if len(seq) > 0 {
		status = seq[0]
		f.ops[opID] = seq[1:]
	}
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"status": status})
}

func parentRel(rel string) string {
	p := path.Dir(rel)
	if p == "." || p == "/" {
		return ""
	}
	return p
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

type staticTokenSource struct {
	mu      sync.Mutex
	token   string
	refTok  string
	refresh func(ctx context.Context) (Token, error)
}

func (s *staticTokenSource) AccessToken(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token, nil
}

func (s *staticTokenSource) Refresh(ctx context.Context) (Token, error) {
	if s.refresh == nil {
		return Token{}, transport.ErrUnauthorized
	}
	next, err := s.refresh(ctx)
	if err != nil {
		return Token{}, err
	}
	s.mu.Lock()
	s.token = next.AccessToken
	if next.RefreshToken != "" {
		s.refTok = next.RefreshToken
	}
	s.mu.Unlock()
	return next, nil
}

func TestFixturesParseCleanly(t *testing.T) {
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatalf("read fixture %s: %v", name, err)
		}
		return b
	}

	var info diskInfoResponse
	if err := json.Unmarshal(read("disk_info.json"), &info); err != nil {
		t.Fatalf("disk_info.json: %v", err)
	}
	if info.TotalSpace <= 0 || info.UsedSpace <= 0 {
		t.Fatalf("unexpected disk_info values: %+v", info)
	}

	for _, name := range []string{"list_page1.json", "list_page2.json"} {
		var item resourceItem
		if err := json.Unmarshal(read(name), &item); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if item.Embedded == nil || len(item.Embedded.Items) == 0 {
			t.Fatalf("%s: missing _embedded.items", name)
		}
	}

	for _, name := range []string{"upload_href.json", "download_href.json"} {
		var lnk linkResponse
		if err := json.Unmarshal(read(name), &lnk); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if lnk.Href == "" {
			t.Fatalf("%s: empty href", name)
		}
	}

	for name, want := range map[string]string{
		"operation_in_progress.json": "in-progress",
		"operation_success.json":     "success",
		"operation_failed.json":      "failed",
	} {
		var op operationResponse
		if err := json.Unmarshal(read(name), &op); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if op.Status != want {
			t.Fatalf("%s: got %q, want %q", name, op.Status, want)
		}
	}

	if err := mapHTTPError(http.StatusUnauthorized, nil, read("error_401.json")); !errors.Is(err, transport.ErrUnauthorized) {
		t.Fatalf("401 fixture mapping: %v", err)
	}
	if apiErr := parseAPIError(read("error_409_dir_exists.json")); apiErr.Error != "DiskPathPointsToExistentDirectoryError" {
		t.Fatalf("409 fixture error code: %q", apiErr.Error)
	}
	rlHeaders := http.Header{}
	rlHeaders.Set("Retry-After", "3")
	rlErr := mapHTTPError(http.StatusTooManyRequests, rlHeaders, read("error_429.json"))
	if !errors.Is(rlErr, transport.ErrRateLimited) {
		t.Fatalf("429 fixture mapping: %v", rlErr)
	}
	if d, ok := transport.RetryAfterOf(rlErr); !ok || d != 3*time.Second {
		t.Fatalf("429 Retry-After: got (%v, %v), want (3s, true)", d, ok)
	}
	if err := mapHTTPError(http.StatusInsufficientStorage, nil, read("error_507.json")); !errors.Is(err, transport.ErrQuotaExceeded) {
		t.Fatalf("507 fixture mapping: %v", err)
	}
}

func TestYandexTransportContract(t *testing.T) {
	transporttest.Run(t, func(t *testing.T) transporttest.Fixture {
		fake := newFakeYandexDisk(t, "tok-ok")
		fake.asyncMoves = true
		fake.asyncDels = true
		client := NewClient(ClientOptions{
			BaseURL:               fake.server.URL + "/v1/disk",
			HTTPClient:            fake.server.Client(),
			Tokens:                &staticTokenSource{token: "tok-ok"},
			OperationPollInterval: time.Millisecond,
			PageSize:              10,
		})
		return transporttest.Fixture{
			Transport: NewTransport(client),
			Faults:    fake,
		}
	})
}

func TestYandexListPaginationAndNoAuthOnStorage(t *testing.T) {
	fake := newFakeYandexDisk(t, "tok-ok")
	client := NewClient(ClientOptions{
		BaseURL:               fake.server.URL + "/v1/disk",
		HTTPClient:            fake.server.Client(),
		Tokens:                &staticTokenSource{token: "tok-ok"},
		OperationPollInterval: time.Millisecond,
		PageSize:              25,
	})
	tr := NewTransport(client)
	ctx := context.Background()

	const total = 62
	for i := 0; i < total; i++ {
		p := fmt.Sprintf("Books/p_%03d.fb2", i)
		if _, err := transport.PutBytes(ctx, tr, p, []byte("book"), transport.PutOptions{}); err != nil {
			t.Fatalf("Put %s: %v", p, err)
		}
	}
	items, err := tr.List(ctx, "Books")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(items) != total {
		t.Fatalf("List got %d items, want %d", len(items), total)
	}
	if fake.listCalls.Load() < 3 {
		t.Fatalf("expected >=3 paginated list calls, got %d", fake.listCalls.Load())
	}
	if _, _, err := transport.ReadAll(ctx, tr, "Books/p_001.fb2", 1024); err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	fake.mu.Lock()
	leaked := append([]string(nil), fake.authSeenOn...)
	fake.mu.Unlock()
	if len(leaked) != 0 {
		t.Fatalf("Authorization header leaked to storage URLs: %v", leaked)
	}
}

func TestYandexPutRetryRequestsFreshUploadHrefAndRewinds(t *testing.T) {
	fake := newFakeYandexDisk(t, "tok-ok")
	var attempts atomic.Int32
	baseClient := fake.server.Client()
	flakyTransport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if strings.HasPrefix(req.URL.Path, "/storage/upload/") && attempts.Add(1) == 1 {
			return &http.Response{
				StatusCode: http.StatusTooManyRequests,
				Header:     http.Header{"Retry-After": {"0"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":"TooManyRequestsError"}`)),
				Request:    req,
			}, nil
		}
		return baseClient.Transport.RoundTrip(req)
	})
	httpClient := &http.Client{Transport: flakyTransport}
	client := NewClient(ClientOptions{
		BaseURL:               fake.server.URL + "/v1/disk",
		HTTPClient:            httpClient,
		Tokens:                &staticTokenSource{token: "tok-ok"},
		OperationPollInterval: time.Millisecond,
	})
	retrying := transport.WithRetry(NewTransport(client), transport.RetryPolicy{
		MaxAttempts: 3,
		BaseDelay:   time.Millisecond,
		MaxDelay:    5 * time.Millisecond,
		Sleep:       func(context.Context, time.Duration) error { return nil },
	})

	payload := []byte("fresh-href-retry-payload-987654321")
	if _, err := retrying.Put(context.Background(), "Books/retry.fb2", bytes.NewReader(payload), int64(len(payload)), transport.PutOptions{}); err != nil {
		t.Fatalf("Put with retry: %v", err)
	}
	if fake.uploadHits.Load() != 2 {
		t.Fatalf("expected 2 upload href requests, got %d", fake.uploadHits.Load())
	}
	got, _, err := transport.ReadAll(context.Background(), retrying, "Books/retry.fb2", 1024)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("payload mismatch: got %q, want %q", got, payload)
	}
}

func TestYandexAsyncOperationFailureAndPingFallback(t *testing.T) {
	fake := newFakeYandexDisk(t, "tok-ok")
	fake.asyncMoves = true
	fake.failOp = true
	fake.forbidQuota = true

	client := NewClient(ClientOptions{
		BaseURL:               fake.server.URL + "/v1/disk",
		HTTPClient:            fake.server.Client(),
		Tokens:                &staticTokenSource{token: "tok-ok"},
		OperationPollInterval: time.Millisecond,
	})
	tr := NewTransport(client)
	ctx := context.Background()

	q, err := tr.Ping(ctx)
	if err != nil {
		t.Fatalf("Ping fallback on 403 failed: %v", err)
	}
	if q.Known {
		t.Fatalf("expected Quota.Known=false on 403 fallback, got %+v", q)
	}

	if _, err := transport.PutBytes(ctx, tr, "Books/a.txt", []byte("hi"), transport.PutOptions{}); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := tr.Move(ctx, "Books/a.txt", "Books/b.txt"); err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("expected async move failure, got: %v", err)
	}
}

func TestYandexOAuthFlowsAndSingleShotRefresh(t *testing.T) {
	t.Setenv("MYRREADER_YANDEX_CLIENT_ID", "")
	t.Setenv("MYRREADER_YANDEX_CLIENT_SECRET", "")

	var pollCalls atomic.Int32
	var refreshCalls atomic.Int32

	oauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
			return
		}
		switch r.URL.Path {
		case "/device/code":
			if r.FormValue("client_id") != "cid-test" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_client"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"device_code":      "dev-123",
				"user_code":        "ABCD-EFGH",
				"verification_url": "https://oauth.yandex.ru/device",
				"interval":         1,
				"expires_in":       300,
			})
		case "/token":
			switch r.FormValue("grant_type") {
			case "device_code":
				if pollCalls.Add(1) == 1 {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "authorization_pending"})
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{
					"access_token":  "expired-tok",
					"refresh_token": "ref-1",
					"token_type":    "bearer",
					"expires_in":    3600,
				})
			case "authorization_code":
				if r.FormValue("code") != "manual-code" || r.FormValue("code_verifier") == "" {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{
					"access_token":  "pkce-tok",
					"refresh_token": "ref-pkce",
					"token_type":    "bearer",
					"expires_in":    3600,
				})
			case "refresh_token":
				if r.FormValue("client_secret") != "csec-test" {
					writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
					return
				}
				refreshCalls.Add(1)
				writeJSON(w, http.StatusOK, map[string]any{
					"access_token":  "fresh-tok",
					"refresh_token": "ref-2",
					"token_type":    "bearer",
					"expires_in":    3600,
				})
			default:
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
			}
		}
	}))
	defer oauthSrv.Close()

	store := secrets.NewStoreWithProtector(filepath.Join(t.TempDir(), "secrets.dpapi"), fakeProtector{})
	auth := NewAuthManager(AuthOptions{
		Secrets:      store,
		ClientID:     "cid-test",
		ClientSecret: "csec-test",
		OAuthBaseURL: oauthSrv.URL,
		HTTPClient:   oauthSrv.Client(),
	})

	ctx := context.Background()
	dc, err := auth.StartDeviceAuth(ctx, "pc-1", "MyPC")
	if err != nil {
		t.Fatalf("StartDeviceAuth: %v", err)
	}
	if dc.UserCode != "ABCD-EFGH" {
		t.Fatalf("unexpected user_code: %q", dc.UserCode)
	}
	tok, err := auth.PollDeviceToken(ctx, dc.DeviceCode, time.Millisecond)
	if err != nil {
		t.Fatalf("PollDeviceToken: %v", err)
	}
	if tok.AccessToken != "expired-tok" {
		t.Fatalf("unexpected device token: %+v", tok)
	}

	// Disk rejects expired-tok -> single-shot refresh -> succeeds with fresh-tok.
	fakeDisk := newFakeYandexDisk(t, "fresh-tok")
	client := NewClient(ClientOptions{
		BaseURL:               fakeDisk.server.URL + "/v1/disk",
		HTTPClient:            fakeDisk.server.Client(),
		Tokens:                auth,
		OperationPollInterval: time.Millisecond,
	})
	tr := NewTransport(client)
	q, err := tr.Ping(ctx)
	if err != nil || !q.Known {
		t.Fatalf("Ping after 401 refresh: got (%+v, %v)", q, err)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("expected 1 refresh call, got %d", refreshCalls.Load())
	}

	var saved Token
	ok, err := store.Get(TransportID, &saved)
	if err != nil || !ok || saved.AccessToken != "fresh-tok" || saved.RefreshToken != "ref-2" {
		t.Fatalf("expected refreshed token persisted, got (ok=%v, err=%v, tok=%+v)", ok, err, saved)
	}

	// Verify PKCE + verification_code fallback flow.
	pair, err := GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE: %v", err)
	}
	authURL, err := auth.AuthorizeURL(pair.Challenge, "st-1")
	if err != nil || !strings.Contains(authURL, url.QueryEscape(VerificationCodeRedirectURI)) {
		t.Fatalf("AuthorizeURL unexpected: %q (%v)", authURL, err)
	}
	pkceTok, err := auth.ExchangeCode(ctx, "manual-code", pair.Verifier)
	if err != nil || pkceTok.AccessToken != "pkce-tok" {
		t.Fatalf("ExchangeCode: got (%+v, %v)", pkceTok, err)
	}

	// Ensure secrets are masked.
	if got := maskSecret("1234567890"); got != "123***890" {
		t.Fatalf("maskSecret mismatch: %q", got)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
