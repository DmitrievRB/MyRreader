package directsync

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHTTPPathTraversalRejected(t *testing.T) {
	srv, ts, id, secret := newTestServerFixture(t, 0)
	tr, err := NewDirectLanTransport(ClientConfig{
		BaseURL:      ts.URL,
		SharedSecret: secret,
		CertFp:       id.Fingerprint,
	})
	if err != nil {
		t.Fatalf("NewDirectLanTransport: %v", err)
	}

	// Create a secret file outside data/sync_hub/ to prove it can never be read via traversal.
	outsideFile := filepath.Join(filepath.Dir(srv.cfg.HubDir), "library.db")
	if err := os.WriteFile(outsideFile, []byte("SECRET_SQLITE_DATA"), 0o600); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	// Table-driven traversal & smuggling matrix (drafted with lm-studio-worker + verified).
	cases := []struct {
		name       string
		raw        string
		wantStatus int
	}{
		{"basic_path_traversal", "/api/sync/v1/file?path=../library.db", 400},
		{"encoded_dotdot", "/api/sync/v1/file?path=%2e%2e/library.db", 400},
		{"double_encoded_dotdot", "/api/sync/v1/file?path=%252e%252e/library.db", 400},
		{"triple_encoded_dotdot", "/api/sync/v1/file?path=%25252e%25252e/library.db", 400},
		{"backslash_traversal", "/api/sync/v1/file?path=..\\library.db", 400},
		{"encoded_backslash_traversal", "/api/sync/v1/file?path=..%5Clibrary.db", 400},
		{"windows_drive_letter", "/api/sync/v1/file?path=C:\\Windows\\System32\\config\\SAM", 400},
		{"windows_drive_forward_slash", "/api/sync/v1/file?path=C:/Windows/System32/drivers/etc/hosts", 400},
		{"unc_path", "/api/sync/v1/file?path=\\\\host\\share\\secret.txt", 400},
		{"double_slash_unc", "/api/sync/v1/file?path=//host/share/secret.txt", 400},
		{"nul_byte_injection", "/api/sync/v1/file?path=Books/book.fb2%00.jpg", 400},
		{"percent_encoded_nul", "/api/sync/v1/file?path=%2500/etc/passwd", 400},
		{"double_percent_nul", "/api/sync/v1/file?path=%252500/etc/passwd", 400},
		{"control_char_injection", "/api/sync/v1/file?path=Books/book%08.fb2", 400},
		{"absolute_unix_path", "/api/sync/v1/file?path=/etc/shadow", 400},
		{"mixed_slashes_traversal", "/api/sync/v1/file?path=../..\\..\\library.db", 400},
		{"trailing_slash_escape", "/api/sync/v1/file?path=../../library.db/", 400},
		{"leading_slash_absolute", "/api/sync/v1/file?path=/var/log/auth.log", 400},
		{"dot_segments_only", "/api/sync/v1/file?path=../../../..", 400},
		{"single_dot_segment", "/api/sync/v1/file?path=./Books/a.fb2", 400},
		{"encoded_slash_in_absolute_path", "/api/sync/v1/file?path=%2fetc%2fpasswd", 400},
		{"double_encoded_slash", "/api/sync/v1/file?path=Books%252fa.fb2", 400},
		{"unicode_fullwidth_dot", "/api/sync/v1/file?path=Books/%EF%BC%8E%EF%BC%8E/library.db", 400},
		{"unicode_fullwidth_slash", "/api/sync/v1/file?path=Books%EF%BC%8Fa.fb2", 400},
		{"unicode_fullwidth_backslash", "/api/sync/v1/file?path=Books%EF%BC%BCa.fb2", 400},
		{"empty_path_param", "/api/sync/v1/file?path=", 400},
		{"duplicate_path_param", "/api/sync/v1/file?path=Books/ok.fb2&path=../library.db", 400},
		{"semicolon_query_smuggling", "/api/sync/v1/file?path=Books/ok.fb2;path=../library.db", 400},
		{"encoded_ampersand_in_traversal", "/api/sync/v1/file?path=%2e%2e/library.db%26foo=bar", 400},
		{"stat_traversal", "/api/sync/v1/stat?path=../library.db", 400},
		{"list_traversal", "/api/sync/v1/list?dir=..", 400},
		{"dir_traversal", "/api/sync/v1/dir?path=../escape", 400},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			method := http.MethodGet
			if strings.HasPrefix(tc.raw, "/api/sync/v1/dir") {
				method = http.MethodPost
			}
			req, err := http.NewRequest(method, ts.URL+tc.raw, nil)
			if err != nil {
				t.Fatalf("NewRequest(%q): %v", tc.raw, err)
			}
			req.Header.Set("Authorization", "Bearer "+secret)
			resp, err := tr.client.Do(req)
			if err != nil {
				t.Fatalf("Do(%q): %v", tc.raw, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("%s (%s): status=%d, want %d", tc.name, tc.raw, resp.StatusCode, tc.wantStatus)
			}
		})
	}

	// Verify /move also rejects traversal in from/to.
	moveReq, err := http.NewRequest(http.MethodPost, ts.URL+"/api/sync/v1/move", bytes.NewBufferString(`{"from":"Books/a.fb2","to":"../library.db"}`))
	if err != nil {
		t.Fatal(err)
	}
	moveReq.Header.Set("Authorization", "Bearer "+secret)
	moveResp, err := tr.client.Do(moveReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = moveResp.Body.Close()
	if moveResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("move traversal: got status %d, want 400", moveResp.StatusCode)
	}

	// Verify symlink pointing outside data/sync_hub/ is blocked even if name looks clean.
	linkPath := filepath.Join(srv.cfg.HubDir, "escape.txt")
	if err := os.Symlink(outsideFile, linkPath); err == nil {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/sync/v1/file?path=escape.txt", nil)
		req.Header.Set("Authorization", "Bearer "+secret)
		resp, err := tr.client.Do(req)
		if err != nil {
			t.Fatalf("symlink GET: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Fatalf("symlink escape succeeded with 200 OK; must be rejected")
		}
	}
}
