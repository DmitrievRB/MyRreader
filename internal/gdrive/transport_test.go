package gdrive

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"MyRreader/internal/sync/transport"
	"MyRreader/internal/sync/transport/transporttest"
)

type fakeDriveNode struct {
	id         string
	name       string
	mimeType   string
	parents    []string
	data       []byte
	modTime    time.Time
	trashed    bool
}

type fakeDriveServer struct {
	mu       sync.Mutex
	server   *httptest.Server
	nodes    map[string]*fakeDriveNode
	sessions map[string]fakeUploadSession
	nextID   int
	pageSize int

	faultStatus int
	faultReason string
	faultMsg    string
	retryAfter  string
	faultNet    bool

	createCalls int
	updateCalls int
}

type fakeUploadSession struct {
	fileID   string // empty for create
	parentID string
	name     string
	mimeType string
}

func newFakeDriveServer(t *testing.T) *fakeDriveServer {
	t.Helper()
	f := &fakeDriveServer{
		nodes: map[string]*fakeDriveNode{
			"root": {
				id:       "root",
				name:     "My Drive",
				mimeType: FolderMimeType,
				modTime:  time.Now().UTC(),
			},
		},
		sessions: make(map[string]fakeUploadSession),
		pageSize: 10, // force pagination in transporttest.ListEmptyNonRecursiveAndPagination
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeDriveServer) SetNextFault(kind transporttest.FaultKind, retryAfter time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.faultNet = false
	f.retryAfter = ""
	switch kind {
	case transporttest.FaultUnauthorized:
		f.faultStatus = http.StatusUnauthorized
		f.faultReason = "authError"
		f.faultMsg = "invalid credentials"
	case transporttest.FaultForbidden:
		f.faultStatus = http.StatusForbidden
		f.faultReason = "forbidden"
		f.faultMsg = "access denied"
	case transporttest.FaultRateLimited:
		f.faultStatus = http.StatusTooManyRequests
		f.faultReason = "rateLimitExceeded"
		f.faultMsg = "too many requests"
		if retryAfter > 0 {
			secs := int(retryAfter.Seconds())
			if secs < 1 {
				secs = 1
			}
			f.retryAfter = strconv.Itoa(secs)
		}
	case transporttest.FaultQuotaExceeded:
		f.faultStatus = http.StatusForbidden
		f.faultReason = "storageQuotaExceeded"
		f.faultMsg = "storage quota exceeded"
	case transporttest.FaultOffline:
		f.faultStatus = 0
		f.faultNet = true
	}
}

func (f *fakeDriveServer) ClearFault() {
	f.mu.Lock()
	f.faultStatus = 0
	f.faultReason = ""
	f.faultMsg = ""
	f.retryAfter = ""
	f.faultNet = false
	f.mu.Unlock()
}

func (f *fakeDriveServer) checkFault(w http.ResponseWriter) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.faultNet {
		// Force a transport-level connection close (simulates offline/reset).
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
				return true
			}
		}
		http.Error(w, "offline", http.StatusServiceUnavailable)
		return true
	}
	if f.faultStatus > 0 {
		if f.retryAfter != "" {
			w.Header().Set("Retry-After", f.retryAfter)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(f.faultStatus)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"code":    f.faultStatus,
				"message": f.faultMsg,
				"errors": []map[string]any{
					{"reason": f.faultReason, "message": f.faultMsg},
				},
			},
		})
		return true
	}
	return false
}

func (f *fakeDriveServer) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/token" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"revoked"}`))
		return
	}
	if f.checkFault(w) {
		return
	}

	switch {
	case r.URL.Path == "/drive/v3/about" && r.Method == http.MethodGet:
		f.mu.Lock()
		var used int64
		for _, n := range f.nodes {
			if !n.trashed && n.mimeType != FolderMimeType {
				used += int64(len(n.data))
			}
		}
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"storageQuota": map[string]any{
				"usage": strconv.FormatInt(used, 10),
				"limit": "16106127360",
			},
		})

	case r.URL.Path == "/drive/v3/files" && r.Method == http.MethodGet:
		f.handleList(w, r)

	case r.URL.Path == "/drive/v3/files" && r.Method == http.MethodPost:
		f.handleCreateFolder(w, r)

	case strings.HasPrefix(r.URL.Path, "/drive/v3/files/") && r.Method == http.MethodGet:
		id := strings.TrimPrefix(r.URL.Path, "/drive/v3/files/")
		if r.URL.Query().Get("alt") == "media" {
			f.handleDownload(w, id)
			return
		}
		f.handleGetMeta(w, id)

	case strings.HasPrefix(r.URL.Path, "/drive/v3/files/") && r.Method == http.MethodPatch:
		id := strings.TrimPrefix(r.URL.Path, "/drive/v3/files/")
		f.handleMoveOrRename(w, r, id)

	case strings.HasPrefix(r.URL.Path, "/drive/v3/files/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(r.URL.Path, "/drive/v3/files/")
		f.handleDelete(w, id)

	case r.URL.Path == "/upload/drive/v3/files" && r.Method == http.MethodPost:
		f.handleUploadInit(w, r, "")

	case strings.HasPrefix(r.URL.Path, "/upload/drive/v3/files/") && r.Method == http.MethodPatch:
		id := strings.TrimPrefix(r.URL.Path, "/upload/drive/v3/files/")
		f.handleUploadInit(w, r, id)

	case strings.HasPrefix(r.URL.Path, "/upload-session/") && r.Method == http.MethodPut:
		sessID := strings.TrimPrefix(r.URL.Path, "/upload-session/")
		f.handleUploadFinish(w, r, sessID)

	default:
		http.Error(w, "unexpected path: "+r.Method+" "+r.URL.Path, http.StatusNotFound)
	}
}

func (f *fakeDriveServer) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	parentID := ""
	if idx := strings.Index(q, "'"); idx >= 0 {
		rest := q[idx+1:]
		if end := strings.Index(rest, "'"); end >= 0 {
			parentID = rest[:end]
		}
	}
	f.mu.Lock()
	var list []*fakeDriveNode
	for _, n := range f.nodes {
		if n.trashed {
			continue
		}
		if parentID != "" && !containsString(n.parents, parentID) {
			continue
		}
		list = append(list, n)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].id < list[j].id })
	offset := 0
	if tok := r.URL.Query().Get("pageToken"); tok != "" {
		if parsed, err := strconv.Atoi(tok); err == nil && parsed >= 0 {
			offset = parsed
		}
	}
	end := offset + f.pageSize
	nextToken := ""
	if end < len(list) {
		nextToken = strconv.Itoa(end)
	} else {
		end = len(list)
	}
	if offset > len(list) {
		offset = len(list)
	}
	page := make([]map[string]any, 0, end-offset)
	for _, n := range list[offset:end] {
		page = append(page, nodeToWire(n))
	}
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"nextPageToken": nextToken,
		"files":         page,
	})
}

func (f *fakeDriveServer) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string   `json:"name"`
		MimeType string   `json:"mimeType"`
		Parents  []string `json:"parents"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.nextID++
	id := fmt.Sprintf("node-%d", f.nextID)
	node := &fakeDriveNode{
		id:       id,
		name:     body.Name,
		mimeType: body.MimeType,
		parents:  body.Parents,
		modTime:  time.Now().UTC(),
	}
	f.nodes[id] = node
	wire := nodeToWire(node)
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(wire)
}

func (f *fakeDriveServer) handleGetMeta(w http.ResponseWriter, id string) {
	f.mu.Lock()
	n, ok := f.nodes[id]
	if !ok || n.trashed {
		f.mu.Unlock()
		writeDriveError(w, http.StatusNotFound, "notFound", "file not found")
		return
	}
	wire := nodeToWire(n)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(wire)
}

func (f *fakeDriveServer) handleDownload(w http.ResponseWriter, id string) {
	f.mu.Lock()
	n, ok := f.nodes[id]
	if !ok || n.trashed {
		f.mu.Unlock()
		writeDriveError(w, http.StatusNotFound, "notFound", "file not found")
		return
	}
	data := make([]byte, len(n.data))
	copy(data, n.data)
	f.mu.Unlock()
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (f *fakeDriveServer) handleMoveOrRename(w http.ResponseWriter, r *http.Request, id string) {
	var body struct {
		Name string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	addParent := r.URL.Query().Get("addParents")
	removeParent := r.URL.Query().Get("removeParents")

	f.mu.Lock()
	n, ok := f.nodes[id]
	if !ok || n.trashed {
		f.mu.Unlock()
		writeDriveError(w, http.StatusNotFound, "notFound", "file not found")
		return
	}
	if body.Name != "" {
		n.name = body.Name
	}
	if removeParent != "" {
		filtered := n.parents[:0]
		for _, p := range n.parents {
			if p != removeParent {
				filtered = append(filtered, p)
			}
		}
		n.parents = filtered
	}
	if addParent != "" && !containsString(n.parents, addParent) {
		n.parents = append(n.parents, addParent)
	}
	n.modTime = time.Now().UTC()
	wire := nodeToWire(n)
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(wire)
}

func (f *fakeDriveServer) handleDelete(w http.ResponseWriter, id string) {
	f.mu.Lock()
	n, ok := f.nodes[id]
	if !ok || n.trashed {
		f.mu.Unlock()
		writeDriveError(w, http.StatusNotFound, "notFound", "file not found")
		return
	}
	n.trashed = true
	f.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeDriveServer) handleUploadInit(w http.ResponseWriter, r *http.Request, fileID string) {
	var body struct {
		Name    string   `json:"name"`
		Parents []string `json:"parents"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	parentID := "root"
	if len(body.Parents) > 0 {
		parentID = body.Parents[0]
	}
	f.mu.Lock()
	f.nextID++
	sessID := fmt.Sprintf("sess-%d", f.nextID)
	f.sessions[sessID] = fakeUploadSession{
		fileID:   fileID,
		parentID: parentID,
		name:     body.Name,
		mimeType: r.Header.Get("X-Upload-Content-Type"),
	}
	f.mu.Unlock()

	w.Header().Set("Location", f.server.URL+"/upload-session/"+sessID)
	w.WriteHeader(http.StatusOK)
}

func (f *fakeDriveServer) handleUploadFinish(w http.ResponseWriter, r *http.Request, sessID string) {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	sess, ok := f.sessions[sessID]
	if !ok {
		f.mu.Unlock()
		http.Error(w, "unknown session", http.StatusNotFound)
		return
	}
	delete(f.sessions, sessID)
	var node *fakeDriveNode
	if sess.fileID != "" {
		existing, exists := f.nodes[sess.fileID]
		if !exists || existing.trashed {
			f.mu.Unlock()
			writeDriveError(w, http.StatusNotFound, "notFound", "file not found")
			return
		}
		f.updateCalls++
		existing.data = data
		if sess.name != "" {
			existing.name = sess.name
		}
		existing.modTime = time.Now().UTC()
		node = existing
	} else {
		f.createCalls++
		f.nextID++
		id := fmt.Sprintf("node-%d", f.nextID)
		node = &fakeDriveNode{
			id:       id,
			name:     sess.name,
			mimeType: sess.mimeType,
			parents:  []string{sess.parentID},
			data:     data,
			modTime:  time.Now().UTC(),
		}
		f.nodes[id] = node
	}
	wire := nodeToWire(node)
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(wire)
}

func nodeToWire(n *fakeDriveNode) map[string]any {
	sum := md5.Sum(n.data)
	return map[string]any{
		"id":           n.id,
		"name":         n.name,
		"mimeType":     n.mimeType,
		"size":         strconv.Itoa(len(n.data)),
		"md5Checksum":  hex.EncodeToString(sum[:]),
		"modifiedTime": n.modTime.UTC().Format(time.RFC3339Nano),
		"parents":      n.parents,
		"trashed":      n.trashed,
	}
}

func writeDriveError(w http.ResponseWriter, status int, reason, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":    status,
			"message": msg,
			"errors":  []map[string]any{{"reason": reason, "message": msg}},
		},
	})
}

func newTestDriveManager(t *testing.T, baseURL string) *Manager {
	t.Helper()
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "gdrive_config.json")
	tokPath := filepath.Join(tmp, "gdrive_token.json")
	cfg := Config{ClientID: "test-client", BooksFolderID: "root"}
	cfgRaw, _ := json.Marshal(cfg)
	if err := os.WriteFile(cfgPath, cfgRaw, 0o600); err != nil {
		t.Fatalf("write cfg: %v", err)
	}
	tok := Token{
		AccessToken:  "valid-tok",
		RefreshToken: "valid-ref",
		TokenType:    "Bearer",
		ExpiryUnixMs: time.Now().Add(time.Hour).UnixMilli(),
	}
	tokRaw, _ := json.Marshal(tok)
	if err := os.WriteFile(tokPath, tokRaw, 0o600); err != nil {
		t.Fatalf("write tok: %v", err)
	}
	mgr, err := NewManager(Options{
		ConfigPath:    cfgPath,
		TokenPath:     tokPath,
		TokenURL:      baseURL + "/token",
		APIBaseURL:    baseURL + "/drive/v3",
		UploadBaseURL: baseURL + "/upload/drive/v3",
		HTTPClient:    &http.Client{Timeout: 5 * time.Second},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return mgr
}

func TestGoogleDriveTransportContract(t *testing.T) {
	transporttest.Run(t, func(t *testing.T) transporttest.Fixture {
		fake := newFakeDriveServer(t)
		mgr := newTestDriveManager(t, fake.server.URL)
		gt := NewGoogleDriveTransport(mgr, "root")
		return transporttest.Fixture{
			Transport: gt,
			Faults:    fake,
		}
	})
}

func TestGoogleDriveTransportDuplicateResolutionAndUpdateInPlace(t *testing.T) {
	fake := newFakeDriveServer(t)
	mgr := newTestDriveManager(t, fake.server.URL)
	gt := NewGoogleDriveTransport(mgr, "root")
	ctx := context.Background()

	// Seed two duplicate files with the same name (case-insensitive) and different ModTime.
	older := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	fake.mu.Lock()
	fake.nodes["dup-a"] = &fakeDriveNode{
		id: "dup-a", name: "Library.json", mimeType: "application/json",
		parents: []string{"root"}, data: []byte("older"), modTime: older,
	}
	fake.nodes["dup-b"] = &fakeDriveNode{
		id: "dup-b", name: "library.json", mimeType: "application/json",
		parents: []string{"root"}, data: []byte("newer"), modTime: newer,
	}
	// Tie-breaker test: same ModTime -> higher provider ID wins.
	fake.nodes["tie-1"] = &fakeDriveNode{
		id: "tie-1", name: "tie.po", mimeType: "text/plain",
		parents: []string{"root"}, data: []byte("one"), modTime: newer,
	}
	fake.nodes["tie-2"] = &fakeDriveNode{
		id: "tie-2", name: "tie.po", mimeType: "text/plain",
		parents: []string{"root"}, data: []byte("two"), modTime: newer,
	}
	fake.mu.Unlock()

	got, _, err := transport.ReadAll(ctx, gt, "library.json", 128)
	if err != nil || string(got) != "newer" {
		t.Fatalf("expected newest duplicate, got %q err=%v", got, err)
	}
	gotTie, _, err := transport.ReadAll(ctx, gt, "tie.po", 128)
	if err != nil || string(gotTie) != "two" {
		t.Fatalf("expected tie-break winner tie-2, got %q err=%v", gotTie, err)
	}

	// Ensure duplicates were NOT deleted automatically.
	fake.mu.Lock()
	if fake.nodes["dup-a"].trashed || fake.nodes["tie-1"].trashed {
		fake.mu.Unlock()
		t.Fatalf("duplicate nodes must not be deleted automatically")
	}
	fake.mu.Unlock()

	// Updating existing file must use files.update (PATCH), not files.create (POST).
	if _, err := transport.PutBytes(ctx, gt, "library.json", []byte("updated"), transport.PutOptions{}); err != nil {
		t.Fatalf("PutBytes update: %v", err)
	}
	fake.mu.Lock()
	creates, updates := fake.createCalls, fake.updateCalls
	fake.mu.Unlock()
	if creates != 0 || updates != 1 {
		t.Fatalf("expected 0 creates and 1 update, got creates=%d updates=%d", creates, updates)
	}
}

type memProviderIDStore struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memProviderIDStore) GetProviderID(tid, relPath string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[tid+"|"+transport.PathKey(relPath)]
	return v, ok
}

func (s *memProviderIDStore) SetProviderID(tid, relPath, pid string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = make(map[string]string)
	}
	s.m[tid+"|"+transport.PathKey(relPath)] = pid
}

func (s *memProviderIDStore) DeleteProviderID(tid, relPath string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, tid+"|"+transport.PathKey(relPath))
}

func TestGoogleDriveTransport_ProviderIDStorePersistence(t *testing.T) {
	fake := newFakeDriveServer(t)
	mgr := newTestDriveManager(t, fake.server.URL)
	store := &memProviderIDStore{}
	ctx := context.Background()

	gt1 := NewGoogleDriveTransport(mgr, "root").WithProviderIDStore(store)
	if _, err := transport.PutBytes(ctx, gt1, ".myreader_positions/book.fb2.po", []byte("100*1@0#10:5.0%"), transport.PutOptions{}); err != nil {
		t.Fatalf("PutBytes initial: %v", err)
	}
	if _, ok := store.GetProviderID(LegacyTransportID, ".myreader_positions/book.fb2.po"); !ok {
		t.Fatalf("expected provider_id cached in store")
	}

	// Simulate fresh transport after restart with empty in-memory cache but persisted store.
	gt2 := NewGoogleDriveTransport(mgr, "root").WithProviderIDStore(store)
	info, err := gt2.Stat(ctx, ".myreader_positions/book.fb2.po")
	if err != nil || info.Size == 0 {
		t.Fatalf("Stat via persisted provider_id failed: info=%+v err=%v", info, err)
	}
	if err := gt2.Delete(ctx, ".myreader_positions/book.fb2.po"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, ok := store.GetProviderID(LegacyTransportID, ".myreader_positions/book.fb2.po"); ok {
		t.Fatalf("expected provider_id evicted from store after Delete")
	}
}

func TestPublicGoogleDriveTransport_AppRootBooksFolderIdempotent(t *testing.T) {
	fake := newFakeDriveServer(t)
	mgr := newTestDriveManager(t, fake.server.URL)
	store := &memProviderIDStore{}
	ctx := context.Background()

	books1, err := mgr.EnsureAppRootBooksFolder(ctx)
	if err != nil {
		t.Fatalf("EnsureAppRootBooksFolder first: %v", err)
	}
	books2, err := mgr.EnsureAppRootBooksFolder(ctx)
	if err != nil {
		t.Fatalf("EnsureAppRootBooksFolder second: %v", err)
	}
	if books1.ID != books2.ID {
		t.Fatalf("expected idempotent MyReader/Books folder ID, got %q vs %q", books1.ID, books2.ID)
	}
	if st := mgr.Status(); st.BooksFolderID != books1.ID || !strings.Contains(st.BooksFolderPath, "MyReader") {
		t.Fatalf("unexpected BooksFolder status: %+v", st)
	}

	gt := NewGoogleDriveTransport(mgr, "").WithID(PublicTransportID).WithProviderIDStore(store)
	if gt.ID() != PublicTransportID {
		t.Fatalf("expected transport ID %q, got %q", PublicTransportID, gt.ID())
	}
	if _, err := transport.PutBytes(ctx, gt, ".myreader_positions/test.po", []byte("pos"), transport.PutOptions{}); err != nil {
		t.Fatalf("PutBytes public: %v", err)
	}
	if _, ok := store.GetProviderID(PublicTransportID, ".myreader_positions/test.po"); !ok {
		t.Fatalf("expected provider_id stored under %q", PublicTransportID)
	}
	if _, ok := store.GetProviderID(LegacyTransportID, ".myreader_positions/test.po"); ok {
		t.Fatalf("public provider_id must not leak into %q", LegacyTransportID)
	}
}
