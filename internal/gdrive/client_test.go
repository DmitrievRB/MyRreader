package gdrive

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientBrowseDiscoverUploadUpdateDownloadAnd401Retry(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "gdrive_config.json")
	tokPath := filepath.Join(tmp, "gdrive_token.json")

	var activeToken atomic.Value
	activeToken.Store("fresh-token")
	var failFirstCallWith401 atomic.Bool
	failFirstCallWith401.Store(true)

	uploadedFiles := map[string][]byte{
		"file-po-1": []byte("chapter=3\npercent=42.5\n"),
	}
	var updatedFileBody []byte
	var createdFolderName string

	filesByID := map[string]map[string]any{
		"root-id": {
			"id":       "root-id",
			"name":     "My Drive",
			"mimeType": FolderMimeType,
		},
		"books-id": {
			"id":       "books-id",
			"name":     "Books",
			"mimeType": FolderMimeType,
			"parents":  []string{"root-id"},
		},
		"moon-id": {
			"id":       "moon-id",
			"name":     ".Moon+",
			"mimeType": FolderMimeType,
			"parents":  []string{"books-id"},
		},
		"book-1": {
			"id":           "book-1",
			"name":         "Dune.fb2.zip",
			"mimeType":     "application/zip",
			"size":         "1024",
			"md5Checksum":  "0123456789abcdef0123456789abcdef",
			"modifiedTime": "2026-12-07T10:00:00Z",
			"parents":      []string{"books-id"},
		},
		"file-po-1": {
			"id":           "file-po-1",
			"name":         "Dune.fb2.zip.po",
			"mimeType":     "text/plain",
			"size":         "24",
			"modifiedTime": "2026-12-07T10:05:00Z",
			"parents":      []string{"moon-id"},
		},
	}

	var mockSrv *httptest.Server
	mockSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			w.Header().Set("Content-Type", "application/json")
			activeToken.Store("refreshed-token")
			_, _ = w.Write([]byte(`{"access_token":"refreshed-token","expires_in":3600,"token_type":"Bearer"}`))
			return

		case strings.HasPrefix(r.URL.Path, "/drive/v3/") || strings.HasPrefix(r.URL.Path, "/upload/drive/v3/"):
			if r.Method != http.MethodPut {
				auth := r.Header.Get("Authorization")
				if failFirstCallWith401.Swap(false) {
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = w.Write([]byte(`{"error":{"code":401,"message":"Invalid Credentials"}}`))
					return
				}
				wantAuth := "Bearer " + activeToken.Load().(string)
				if auth != wantAuth {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
			}
		}

		switch {
		case r.URL.Path == "/drive/v3/files/root":
			_ = json.NewEncoder(w).Encode(filesByID["root-id"])

		case strings.HasPrefix(r.URL.Path, "/drive/v3/files/") && r.Method == http.MethodGet:
			id := strings.TrimPrefix(r.URL.Path, "/drive/v3/files/")
			if r.URL.Query().Get("alt") == "media" {
				data, ok := uploadedFiles[id]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_, _ = w.Write(data)
				return
			}
			f, ok := filesByID[id]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(f)

		case r.URL.Path == "/drive/v3/files" && r.Method == http.MethodGet:
			q := r.URL.Query().Get("q")
			pageToken := r.URL.Query().Get("pageToken")
			w.Header().Set("Content-Type", "application/json")

			switch {
			case strings.Contains(q, "'root' in parents") || strings.Contains(q, "'root-id' in parents"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"files": []any{filesByID["books-id"]},
				})
			case strings.Contains(q, "'books-id' in parents"):
				// Test pagination across 2 pages!
				if pageToken == "" {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"nextPageToken": "page-2",
						"files":         []any{filesByID["moon-id"]},
					})
				} else {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"files": []any{filesByID["book-1"]},
					})
				}
			case strings.Contains(q, "name = '.Moon+'"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"files": []any{filesByID["moon-id"]},
				})
			case strings.Contains(q, "name contains '.po'"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"files": []any{filesByID["file-po-1"]},
				})
			case strings.Contains(q, "name = 'Books'"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"files": []any{filesByID["books-id"]},
				})
			case strings.Contains(q, "name contains '.fb2'"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"files": []any{filesByID["book-1"]},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"files": []any{}})
			}

		case r.URL.Path == "/drive/v3/files" && r.Method == http.MethodPost:
			var body struct {
				Name     string   `json:"name"`
				MimeType string   `json:"mimeType"`
				Parents  []string `json:"parents"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			createdFolderName = body.Name
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "new-folder-id",
				"name":     body.Name,
				"mimeType": body.MimeType,
				"parents":  body.Parents,
			})

		case r.URL.Path == "/upload/drive/v3/files" && r.Method == http.MethodPost:
			w.Header().Set("Location", "/upload/drive/v3/session/new")
			w.WriteHeader(http.StatusOK)

		case r.URL.Path == "/upload/drive/v3/session/new" && r.Method == http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			uploadedFiles["uploaded-1"] = data
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":          "uploaded-1",
				"name":        "newbook.epub",
				"mimeType":    "application/epub+zip",
				"size":        "13",
				"md5Checksum": "abcdef",
			})

		case r.URL.Path == "/upload/drive/v3/files/file-po-1" && r.Method == http.MethodPatch:
			w.Header().Set("Location", mockSrv.URL+"/upload/drive/v3/session/update")
			w.WriteHeader(http.StatusOK)

		case r.URL.Path == "/upload/drive/v3/session/update" && r.Method == http.MethodPut:
			updatedFileBody, _ = io.ReadAll(r.Body)
			uploadedFiles["file-po-1"] = updatedFileBody
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "file-po-1",
				"name":     "Dune.fb2.zip.po",
				"mimeType": "text/plain",
				"size":     "26",
			})

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockSrv.Close()

	mgr, err := NewManager(Options{
		ConfigPath:    cfgPath,
		TokenPath:     tokPath,
		TokenURL:      mockSrv.URL + "/token",
		APIBaseURL:    mockSrv.URL + "/drive/v3",
		UploadBaseURL: mockSrv.URL + "/upload/drive/v3",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.SaveCredentials("cid", "csec"); err != nil {
		t.Fatal(err)
	}
	mgr.stateMu.Lock()
	mgr.token = &Token{
		AccessToken:  "fresh-token",
		RefreshToken: "ref-tok",
		ExpiryUnixMs: time.Now().Add(30 * time.Minute).UnixMilli(),
	}
	mgr.stateMu.Unlock()

	ctx := context.Background()

	// 1. BrowseFolder("books-id") -> triggers 401 retry + token refresh + pagination + breadcrumbs!
	listing, err := mgr.BrowseFolder(ctx, "books-id")
	if err != nil {
		t.Fatalf("BrowseFolder failed: %v", err)
	}
	if len(listing.Breadcrumbs) != 2 || listing.Breadcrumbs[0].Name != "Мой Диск" || listing.Breadcrumbs[1].Name != "Books" {
		t.Errorf("unexpected breadcrumbs: %+v", listing.Breadcrumbs)
	}
	if len(listing.Folders) != 1 || listing.Folders[0].Name != ".Moon+" {
		t.Errorf("unexpected folders: %+v", listing.Folders)
	}
	if len(listing.Files) != 1 || listing.Files[0].Name != "Dune.fb2.zip" || listing.Files[0].Size != 1024 {
		t.Errorf("unexpected files: %+v", listing.Files)
	}

	// 2. DiscoverFolders finds Books folders with full paths.
	disc, err := mgr.DiscoverFolders(ctx)
	if err != nil {
		t.Fatalf("DiscoverFolders failed: %v", err)
	}
	if len(disc.BooksCandidates) == 0 || disc.BooksCandidates[0].ID != "books-id" {
		t.Errorf("unexpected books candidates: %+v", disc.BooksCandidates)
	}

	// 3. CreateFolder
	folder, err := mgr.CreateFolder(ctx, "root-id", "MyRreader")
	if err != nil || folder.ID != "new-folder-id" || createdFolderName != "MyRreader" {
		t.Fatalf("CreateFolder failed: %+v (err=%v)", folder, err)
	}

	// 4. UploadNewFile (relative Location) & UpdateFileContent (absolute Location)
	content := []byte("epub-bytes-13")
	up, err := mgr.UploadNewFile(ctx, "books-id", "newbook.epub", "application/epub+zip", bytes.NewReader(content), int64(len(content)))
	if err != nil || up.ID != "uploaded-1" {
		t.Fatalf("UploadNewFile failed: %+v (err=%v)", up, err)
	}
	if !bytes.Equal(uploadedFiles["uploaded-1"], content) {
		t.Errorf("uploaded content mismatch: %q", uploadedFiles["uploaded-1"])
	}

	poNew := []byte("chapter=4\npercent=55.0\n")
	upd, err := mgr.UpdateFileContent(ctx, "file-po-1", "", "text/plain", bytes.NewReader(poNew), int64(len(poNew)))
	if err != nil || upd.ID != "file-po-1" {
		t.Fatalf("UpdateFileContent failed: %+v (err=%v)", upd, err)
	}
	if !bytes.Equal(updatedFileBody, poNew) {
		t.Errorf("updated content mismatch: %q", updatedFileBody)
	}

	// 5. DownloadFile atomically & DownloadBytes
	dlPath := filepath.Join(tmp, "dl", "Dune.fb2.zip.po")
	dlMeta, err := mgr.DownloadFile(ctx, "file-po-1", dlPath)
	if err != nil || dlMeta.ID != "file-po-1" {
		t.Fatalf("DownloadFile failed: %+v (err=%v)", dlMeta, err)
	}
	diskBytes, err := os.ReadFile(dlPath)
	if err != nil || !bytes.Equal(diskBytes, poNew) {
		t.Fatalf("downloaded file mismatch: %q (err=%v)", diskBytes, err)
	}
	memBytes, err := mgr.DownloadBytes(ctx, "file-po-1", 1024)
	if err != nil || !bytes.Equal(memBytes, poNew) {
		t.Fatalf("DownloadBytes mismatch: %q (err=%v)", memBytes, err)
	}
}

func TestClientTransientRetryAndDirectDownload(t *testing.T) {
	tmp := t.TempDir()
	var getMetaCalls atomic.Int32
	var mediaCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/drive/v3/files/book-99" && r.URL.Query().Get("alt") == "media" {
			n := mediaCalls.Add(1)
			if n <= 2 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":{"code":503,"message":"Backend Error"}}`))
				return
			}
			_, _ = w.Write([]byte("recovered-book-payload"))
			return
		}
		if r.URL.Path == "/drive/v3/files/book-99" {
			getMetaCalls.Add(1)
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	mgr, err := NewManager(Options{
		ConfigPath: filepath.Join(tmp, "cfg.json"),
		TokenPath:  filepath.Join(tmp, "tok.json"),
		APIBaseURL: srv.URL + "/drive/v3",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.SaveCredentials("cid", "csec"); err != nil {
		t.Fatal(err)
	}
	mgr.stateMu.Lock()
	mgr.token = &Token{
		AccessToken:  "valid-tok",
		RefreshToken: "ref-tok",
		ExpiryUnixMs: time.Now().Add(time.Hour).UnixMilli(),
	}
	mgr.stateMu.Unlock()

	dest := filepath.Join(tmp, "dl", "book-99.fb2.zip")
	if err := mgr.DownloadFileToPath(context.Background(), "book-99", dest); err != nil {
		t.Fatalf("DownloadFileToPath failed after retries: %v", err)
	}
	if getMetaCalls.Load() != 0 {
		t.Fatalf("expected 0 GetFile metadata calls for DownloadFileToPath, got %d", getMetaCalls.Load())
	}
	if mediaCalls.Load() != 3 {
		t.Fatalf("expected 3 attempts (2 retries on 503), got %d", mediaCalls.Load())
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "recovered-book-payload" {
		t.Fatalf("unexpected downloaded file content: %q (err=%v)", got, err)
	}
}

func TestClientDeleteFile(t *testing.T) {
	tmp := t.TempDir()
	var deleted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/drive/v3/files/") {
			id := strings.TrimPrefix(r.URL.Path, "/drive/v3/files/")
			deleted = append(deleted, id)
			if id == "missing-id" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	mgr, err := NewManager(Options{
		ConfigPath: filepath.Join(tmp, "cfg.json"),
		TokenPath:  filepath.Join(tmp, "tok.json"),
		APIBaseURL: srv.URL + "/drive/v3",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.SaveCredentials("cid", "csec"); err != nil {
		t.Fatal(err)
	}
	mgr.stateMu.Lock()
	mgr.token = &Token{
		AccessToken:  "valid-tok",
		RefreshToken: "ref-tok",
		ExpiryUnixMs: time.Now().Add(time.Hour).UnixMilli(),
	}
	mgr.stateMu.Unlock()

	if err := mgr.DeleteFile(context.Background(), "old-po-1"); err != nil {
		t.Fatalf("DeleteFile 204 failed: %v", err)
	}
	if err := mgr.DeleteFile(context.Background(), "missing-id"); err != nil {
		t.Fatalf("DeleteFile 404 failed: %v", err)
	}
	if len(deleted) != 2 || deleted[0] != "old-po-1" || deleted[1] != "missing-id" {
		t.Fatalf("unexpected delete calls: %+v", deleted)
	}
}
