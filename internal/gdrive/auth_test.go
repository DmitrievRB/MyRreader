package gdrive

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"MyRreader/internal/sync/secrets"
)

func TestParseGoogleCredentialsJSON(t *testing.T) {
	id, secret, err := ParseGoogleCredentialsJSON([]byte(`{
		"installed": {
			"client_id": "123.apps.googleusercontent.com",
			"client_secret": "sec-abc"
		}
	}`))
	if err != nil || id != "123.apps.googleusercontent.com" || secret != "sec-abc" {
		t.Fatalf("unexpected installed parse: id=%q secret=%q err=%v", id, secret, err)
	}

	if _, _, err := ParseGoogleCredentialsJSON([]byte(`{"web":{"client_id":"w","client_secret":"s"}}`)); err == nil {
		t.Fatalf("expected error for web client credentials")
	}
	if _, _, err := ParseGoogleCredentialsJSON([]byte(`{"type":"service_account"}`)); err == nil {
		t.Fatalf("expected error for service_account credentials")
	}
}

func TestOAuthLoopbackFlowAutoRefreshAndReconnect(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "gdrive_config.json")
	tokPath := filepath.Join(tmp, "gdrive_token.json")

	var tokenRequests atomic.Int32
	var refreshCalls atomic.Int32
	var returnInvalidGrant atomic.Bool
	var expectedVerifier string
	var mu sync.Mutex

	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokenRequests.Add(1)
			body, _ := io.ReadAll(r.Body)
			vals, _ := url.ParseQuery(string(body))
			grantType := vals.Get("grant_type")

			w.Header().Set("Content-Type", "application/json")
			if grantType == "authorization_code" {
				mu.Lock()
				wantChallenge := pkceChallengeS256(vals.Get("code_verifier"))
				gotChallenge := expectedVerifier
				mu.Unlock()
				if vals.Get("code") != "auth-code-xyz" {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"bad code"}`))
					return
				}
				if gotChallenge != wantChallenge {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"pkce mismatch"}`))
					return
				}
				if vals.Get("client_secret") != "desktop-secret" {
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
					return
				}
				_, _ = w.Write([]byte(`{
					"access_token": "access-1",
					"refresh_token": "refresh-1",
					"token_type": "Bearer",
					"expires_in": 3600,
					"scope": "https://www.googleapis.com/auth/drive"
				}`))
				return
			}

			if grantType == "refresh_token" {
				refreshCalls.Add(1)
				if returnInvalidGrant.Load() {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`))
					return
				}
				if vals.Get("refresh_token") != "refresh-1" {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
					return
				}
				// Intentionally omit refresh_token like Google's real refresh response.
				_, _ = w.Write([]byte(`{
					"access_token": "access-2",
					"token_type": "Bearer",
					"expires_in": 3600
				}`))
				return
			}

		case "/drive/v3/about":
			if r.Header.Get("Authorization") != "Bearer access-1" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"user": {
					"displayName": "Иван Читатель",
					"emailAddress": "reader@example.com"
				}
			}`))
			return

		case "/revoke":
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockSrv.Close()

	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	currentTime := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advanceTime := func(d time.Duration) {
		clockMu.Lock()
		now = now.Add(d)
		clockMu.Unlock()
	}

	var capturedAuthURL string
	openBrowser := func(rawURL string) error {
		capturedAuthURL = rawURL
		parsed, err := url.Parse(rawURL)
		if err != nil {
			return err
		}
		q := parsed.Query()
		if !strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") {
			t.Errorf("expected 127.0.0.1 loopback redirect_uri, got %q", q.Get("redirect_uri"))
		}
		if q.Get("code_challenge_method") != "S256" || q.Get("access_type") != "offline" {
			t.Errorf("unexpected auth params: %v", q)
		}
		mu.Lock()
		expectedVerifier = q.Get("code_challenge")
		mu.Unlock()

		// Simulate Google redirecting user's browser back to 127.0.0.1:<port>/callback
		go func() {
			cbURL := q.Get("redirect_uri") + "?code=auth-code-xyz&state=" + url.QueryEscape(q.Get("state"))
			resp, err := http.Get(cbURL)
			if err != nil {
				t.Errorf("loopback callback GET failed: %v", err)
				return
			}
			defer resp.Body.Close()
			bodyBytes, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(bodyBytes), "Google Drive подключён") {
				t.Errorf("unexpected loopback HTML response (%d): %s", resp.StatusCode, string(bodyBytes))
			}
		}()
		return nil
	}

	mgr, err := NewManager(Options{
		ConfigPath:  cfgPath,
		TokenPath:   tokPath,
		AuthURL:     mockSrv.URL + "/auth",
		TokenURL:    mockSrv.URL + "/token",
		RevokeURL:   mockSrv.URL + "/revoke",
		APIBaseURL:  mockSrv.URL + "/drive/v3",
		OpenBrowser: openBrowser,
		AuthTimeout: 5 * time.Second,
		Now:         currentTime,
	})
	if err != nil {
		t.Fatalf("NewManager failed: %v", err)
	}

	if _, err := mgr.Connect(context.Background()); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured before saving client ID, got %v", err)
	}

	status, err := mgr.SaveCredentials("client-123.apps.googleusercontent.com", "desktop-secret")
	if err != nil || !status.HasCredentials || !status.HasClientSecret {
		t.Fatalf("SaveCredentials failed: %+v err=%v", status, err)
	}

	status, err = mgr.Connect(context.Background())
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	if !status.Connected || status.AccountEmail != "reader@example.com" || status.AccountName != "Иван Читатель" {
		t.Fatalf("unexpected connected status: %+v", status)
	}
	if !strings.Contains(capturedAuthURL, "prompt=consent") {
		t.Errorf("expected prompt=consent in auth URL, got %q", capturedAuthURL)
	}

	// Verify token file exists on disk and reloads in a fresh Manager instance.
	if _, err := os.Stat(tokPath); err != nil {
		t.Fatalf("expected token file on disk: %v", err)
	}
	mgr2, err := NewManager(Options{
		ConfigPath:  cfgPath,
		TokenPath:   tokPath,
		AuthURL:     mockSrv.URL + "/auth",
		TokenURL:    mockSrv.URL + "/token",
		RevokeURL:   mockSrv.URL + "/revoke",
		APIBaseURL:  mockSrv.URL + "/drive/v3",
		OpenBrowser: openBrowser,
		Now:         currentTime,
	})
	if err != nil {
		t.Fatalf("reload NewManager failed: %v", err)
	}
	tok, err := mgr2.EnsureValidToken(context.Background())
	if err != nil || tok != "access-1" {
		t.Fatalf("expected cached access-1, got %q (err=%v)", tok, err)
	}

	// Advance clock past expiry minus 60s skew -> triggers concurrent-safe auto-refresh!
	advanceTime(59*time.Minute + 5*time.Second)

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := mgr2.EnsureValidToken(context.Background())
			if err != nil || got != "access-2" {
				t.Errorf("expected refreshed access-2, got %q (err=%v)", got, err)
			}
		}()
	}
	wg.Wait()
	if refreshCalls.Load() != 1 {
		t.Errorf("expected exactly 1 refresh call across concurrent callers, got %d", refreshCalls.Load())
	}

	// Verify refresh_token was preserved on disk.
	tokRaw, err := os.ReadFile(tokPath)
	if err != nil {
		t.Fatal(err)
	}
	var savedTok Token
	if err := json.Unmarshal(tokRaw, &savedTok); err != nil {
		t.Fatal(err)
	}
	if savedTok.AccessToken != "access-2" || savedTok.RefreshToken != "refresh-1" {
		t.Errorf("unexpected persisted refreshed token: %+v", savedTok)
	}

	// Simulate 7-day Testing token expiration -> invalid_grant -> NeedsReconnect!
	advanceTime(2 * time.Hour)
	returnInvalidGrant.Store(true)
	if _, err := mgr2.EnsureValidToken(context.Background()); !errors.Is(err, ErrNeedsReconnect) {
		t.Fatalf("expected ErrNeedsReconnect on invalid_grant, got %v", err)
	}
	st := mgr2.Status()
	if st.Connected || !st.NeedsReconnect || !strings.Contains(st.LastError, "In Production") {
		t.Fatalf("unexpected NeedsReconnect status: %+v", st)
	}

	// Reconnect recovers cleanly!
	returnInvalidGrant.Store(false)
	st, err = mgr2.Reconnect(context.Background())
	if err != nil || !st.Connected || st.NeedsReconnect {
		t.Fatalf("Reconnect failed: %+v err=%v", st, err)
	}
	if !strings.Contains(capturedAuthURL, "select_account") {
		t.Errorf("expected select_account prompt on Reconnect, got %q", capturedAuthURL)
	}

	// Verify PKCE S256 math sanity
	sum := sha256.Sum256([]byte("test-verifier"))
	if pkceChallengeS256("test-verifier") != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Fatalf("PKCE S256 mismatch")
	}

	// Disconnect cleans token file and resets status.
	st, err = mgr2.Disconnect(context.Background())
	if err != nil || st.Connected || st.AccountEmail != "" {
		t.Fatalf("Disconnect failed: %+v err=%v", st, err)
	}
	if _, err := os.Stat(tokPath); !os.IsNotExist(err) {
		t.Errorf("expected token file removed on Disconnect")
	}
}

func TestAutoImportCredentialsFromDirs(t *testing.T) {
	tmp := t.TempDir()
	emptyDir := filepath.Join(tmp, "empty")
	downloadsDir := filepath.Join(tmp, "Downloads")
	desktopDir := filepath.Join(tmp, "Desktop")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(downloadsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		t.Fatal(err)
	}

	mgr, err := NewManager(Options{
		ConfigPath: filepath.Join(tmp, "gdrive_config.json"),
		TokenPath:  filepath.Join(tmp, "gdrive_token.json"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. No files -> Found=false
	res, err := mgr.AutoImportCredentialsFromDirs([]string{emptyDir, downloadsDir, filepath.Join(tmp, "missing")})
	if err != nil {
		t.Fatalf("AutoImportCredentialsFromDirs unexpected error: %v", err)
	}
	if res.Found {
		t.Fatalf("expected Found=false when no credentials exist, got %+v", res)
	}

	// 2. Invalid / web / service_account JSONs are skipped; newest client_secret_*.json wins
	if err := os.WriteFile(filepath.Join(downloadsDir, "package.json"), []byte(`{"name":"other"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(downloadsDir, "client_secret_web.json"), []byte(`{"web":{"client_id":"web-id","client_secret":"web-sec"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(downloadsDir, "service_account.json"), []byte(`{"type":"service_account"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	olderPath := filepath.Join(desktopDir, "client_secret_old.json")
	newerPath := filepath.Join(downloadsDir, "client_secret_new.apps.googleusercontent.com.json")
	if err := os.WriteFile(olderPath, []byte(`{"installed":{"client_id":"old-id.apps.googleusercontent.com","client_secret":"old-sec"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newerPath, []byte(`{"installed":{"client_id":"new-id.apps.googleusercontent.com","client_secret":"new-sec"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	_ = os.Chtimes(olderPath, now.Add(-2*time.Hour), now.Add(-2*time.Hour))
	_ = os.Chtimes(newerPath, now.Add(-1*time.Minute), now.Add(-1*time.Minute))

	res, err = mgr.AutoImportCredentialsFromDirs([]string{downloadsDir, desktopDir, downloadsDir})
	if err != nil {
		t.Fatalf("AutoImportCredentialsFromDirs failed: %v", err)
	}
	if !res.Found {
		t.Fatalf("expected Found=true")
	}
	if res.FileName != "client_secret_new.apps.googleusercontent.com.json" {
		t.Fatalf("expected newest client_secret file, got %q", res.FileName)
	}
	if !res.Status.HasCredentials || res.Status.ClientID != "new-id.apps.googleusercontent.com" || !res.Status.HasClientSecret {
		t.Fatalf("unexpected status after auto-import: %+v", res.Status)
	}
}

func TestResolvePublicCredentialsAndDriveFileScope(t *testing.T) {
	oldID, oldSecret := DefaultPublicClientID, DefaultPublicClientSecret
	t.Cleanup(func() {
		DefaultPublicClientID = oldID
		DefaultPublicClientSecret = oldSecret
	})

	DefaultPublicClientID = "ldflags-id.apps.googleusercontent.com"
	DefaultPublicClientSecret = "ldflags-secret"

	t.Setenv(envPublicClientID, "")
	t.Setenv(envPublicClientSecret, "")
	id, sec := ResolvePublicCredentials("", "")
	if id != "ldflags-id.apps.googleusercontent.com" || sec != "ldflags-secret" {
		t.Fatalf("expected ldflags defaults, got id=%q sec=%q", id, sec)
	}

	id, sec = ResolvePublicCredentials("override-id", "override-secret")
	if id != "override-id" || sec != "override-secret" {
		t.Fatalf("expected explicit override, got id=%q sec=%q", id, sec)
	}

	t.Setenv(envPublicClientID, "env-id.apps.googleusercontent.com")
	t.Setenv(envPublicClientSecret, "env-secret")
	id, sec = ResolvePublicCredentials("override-id", "override-secret")
	if id != "env-id.apps.googleusercontent.com" || sec != "env-secret" {
		t.Fatalf("expected env override, got id=%q sec=%q", id, sec)
	}

	rawURL, err := buildAuthURL(DefaultAuthURL, DriveFileScope, id, "http://127.0.0.1:12345/callback", "st", "ch", false)
	if err != nil {
		t.Fatalf("buildAuthURL: %v", err)
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	if got := parsed.Query().Get("scope"); got != DriveFileScope {
		t.Fatalf("expected scope=%q, got %q", DriveFileScope, got)
	}
}

type failingUnprotectProtector struct {
	fail bool
}

func (f *failingUnprotectProtector) Protect(p []byte) ([]byte, error) {
	return append([]byte("ENC:"), p...), nil
}

func (f *failingUnprotectProtector) Unprotect(c []byte) ([]byte, error) {
	if f.fail {
		return nil, errors.New("dpapi key mismatch")
	}
	return []byte(strings.TrimPrefix(string(c), "ENC:")), nil
}

func TestPublicManagerDPAPISecretAndSoftReset(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "gdrive_public_config.json")
	secPath := filepath.Join(tmp, "sync_secrets.dpapi")
	prot := &failingUnprotectProtector{}
	store := secrets.NewStoreWithProtector(secPath, prot)

	mgr, err := NewManager(Options{
		ConfigPath:               cfgPath,
		SecretsStore:             store,
		SecretKey:                PublicTransportID,
		Scope:                    DriveFileScope,
		DefaultClientID:          "pub-client.apps.googleusercontent.com",
		DefaultSecret:            "pub-secret-never-on-disk",
		SkipEnvFallback:          true,
		DoNotPersistClientSecret: true,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	mgr.stateMu.Lock()
	mgr.token = &Token{
		AccessToken:  "acc-pub",
		RefreshToken: "ref-pub",
		ExpiryUnixMs: time.Now().Add(time.Hour).UnixMilli(),
	}
	if err := mgr.saveTokenLocked(); err != nil {
		mgr.stateMu.Unlock()
		t.Fatalf("saveTokenLocked: %v", err)
	}
	if err := mgr.saveConfigLocked(); err != nil {
		mgr.stateMu.Unlock()
		t.Fatalf("saveConfigLocked: %v", err)
	}
	mgr.stateMu.Unlock()

	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("ReadFile cfg: %v", err)
	}
	if strings.Contains(string(rawCfg), "pub-secret-never-on-disk") {
		t.Fatalf("client_secret must not be persisted in public config JSON")
	}

	// Normal reload restores token from DPAPI store.
	mgr2, err := NewManager(Options{
		ConfigPath:               cfgPath,
		SecretsStore:             store,
		SecretKey:                PublicTransportID,
		Scope:                    DriveFileScope,
		DefaultClientID:          "pub-client.apps.googleusercontent.com",
		DefaultSecret:            "pub-secret-never-on-disk",
		SkipEnvFallback:          true,
		DoNotPersistClientSecret: true,
	})
	if err != nil {
		t.Fatalf("NewManager reload: %v", err)
	}
	if !mgr2.Status().Connected {
		t.Fatalf("expected connected after DPAPI reload, got %+v", mgr2.Status())
	}

	// Corrupt/unreadable DPAPI blob softly resets without crashing.
	prot.fail = true
	mgr3, err := NewManager(Options{
		ConfigPath:               cfgPath,
		SecretsStore:             store,
		SecretKey:                PublicTransportID,
		Scope:                    DriveFileScope,
		DefaultClientID:          "pub-client.apps.googleusercontent.com",
		SkipEnvFallback:          true,
		DoNotPersistClientSecret: true,
	})
	if err != nil {
		t.Fatalf("expected soft reset on unreadable DPAPI blob, got error: %v", err)
	}
	if mgr3.Status().Connected || !mgr3.Status().NeedsReconnect {
		t.Fatalf("expected disconnected+needsReconnect after soft reset, got %+v", mgr3.Status())
	}
}
