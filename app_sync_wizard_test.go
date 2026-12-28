package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"MyRreader/internal/db"
	"MyRreader/internal/directsync"
	"MyRreader/internal/gdrive"
	"MyRreader/internal/models"
	"MyRreader/internal/paths"
	syncpkg "MyRreader/internal/sync"
)

func TestAppSyncWizardProfileAndFolderProbe(t *testing.T) {
	baseDir := t.TempDir()
	appPaths, err := paths.ResolveFromBase(baseDir)
	if err != nil {
		t.Fatalf("ResolveFromBase: %v", err)
	}
	conn, err := db.Open(appPaths.DBPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	app := NewApp(appPaths)
	app.initStore(conn)

	// Fresh profile has no active transport.
	view0, err := app.GetSyncProfile()
	if err != nil {
		t.Fatalf("GetSyncProfile: %v", err)
	}
	if view0.ActiveTransport != "" || view0.Connected {
		t.Fatalf("expected unconfigured profile, got %+v", view0)
	}

	// Select folder transport pointing to a temp directory.
	syncFolder := filepath.Join(baseDir, "SharedSync")
	if err := os.MkdirAll(syncFolder, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	view1, err := app.SelectSyncTransport(syncpkg.TransportFolder, syncFolder)
	if err != nil {
		t.Fatalf("SelectSyncTransport(folder): %v", err)
	}
	if view1.ActiveTransport != syncpkg.TransportFolder || !view1.Connected {
		t.Fatalf("expected connected folder profile, got %+v", view1)
	}

	// Run "Пробный шар".
	probe, err := app.RunSyncProbe()
	if err != nil {
		t.Fatalf("RunSyncProbe: %v", err)
	}
	if !probe.OK || probe.TransportID != syncpkg.TransportFolder {
		t.Fatalf("expected probe OK, got %+v", probe)
	}
	if _, statErr := os.Stat(filepath.Join(syncFolder, "Books", ".myreader_positions")); statErr != nil {
		t.Fatalf("expected Books/.myreader_positions created: %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(syncFolder, "Books", ".myreader_probe")); !os.IsNotExist(statErr) {
		t.Fatalf("expected .myreader_probe cleaned up, statErr=%v", statErr)
	}

	// Save contour toggles.
	view2, err := app.SaveSyncContourSettings(true, false)
	if err != nil {
		t.Fatalf("SaveSyncContourSettings: %v", err)
	}
	if !view2.SyncMetadata || view2.SyncBookFiles {
		t.Fatalf("unexpected contour flags: %+v", view2)
	}

	// Disconnect clears active transport without touching syncFolder Books.
	view3, err := app.DisconnectActiveTransport()
	if err != nil {
		t.Fatalf("DisconnectActiveTransport: %v", err)
	}
	if view3.ActiveTransport != "" || view3.Connected {
		t.Fatalf("expected disconnected profile, got %+v", view3)
	}
	if _, statErr := os.Stat(filepath.Join(syncFolder, "Books", ".myreader_positions")); statErr != nil {
		t.Fatalf("disconnect must preserve existing storage directory: %v", statErr)
	}
}

func TestAppDirectSyncLifecycleAndIsolation(t *testing.T) {
	baseDir := t.TempDir()
	appPaths, err := paths.ResolveFromBase(baseDir)
	if err != nil {
		t.Fatalf("ResolveFromBase: %v", err)
	}
	conn, err := db.Open(appPaths.DBPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	app := NewApp(appPaths)
	app.initStore(conn)
	defer app.shutdown(context.Background())

	// LAN server must stay OFF by default on fresh startup.
	view0, err := app.GetSyncProfile()
	if err != nil {
		t.Fatalf("GetSyncProfile: %v", err)
	}
	if view0.DirectServerRunning || view0.DirectLanEnabled {
		t.Fatalf("expected direct LAN server OFF by default, got %+v", view0)
	}
	if _, statErr := os.Stat(appPaths.SyncHubDir); !os.IsNotExist(statErr) {
		t.Fatalf("expected sync_hub not created until direct transport is used, statErr=%v", statErr)
	}

	// Select direct transport and run probe against isolated data/sync_hub/.
	if _, err := app.SelectSyncTransport(syncpkg.TransportDirect, ""); err != nil {
		t.Fatalf("SelectSyncTransport(direct): %v", err)
	}
	probe, err := app.RunSyncProbe()
	if err != nil {
		t.Fatalf("RunSyncProbe(direct): %v", err)
	}
	if !probe.OK || probe.TransportID != syncpkg.TransportDirect {
		t.Fatalf("expected direct probe OK, got %+v", probe)
	}
	if _, statErr := os.Stat(filepath.Join(appPaths.SyncHubDir, "Books", ".myreader_positions")); statErr != nil {
		t.Fatalf("expected sync_hub/Books/.myreader_positions created: %v", statErr)
	}

	// Simulate paired device registration & revocation + hub cache cleanup.
	app.onDirectClientPaired(directsync.PairedClient{
		DeviceID:   "phone-test-1",
		Name:       "Pixel Test",
		PairedAtMs: 123456789,
	})
	viewPaired, err := app.GetSyncProfile()
	if err != nil {
		t.Fatalf("GetSyncProfile after pair: %v", err)
	}
	if !viewPaired.Connected || len(viewPaired.PairedDevices) != 1 || !viewPaired.DirectHubHasData {
		t.Fatalf("expected paired device and hub data, got %+v", viewPaired)
	}

	dstAfterRevoke, err := app.RevokeDirectDevice("phone-test-1")
	if err != nil {
		t.Fatalf("RevokeDirectDevice: %v", err)
	}
	if len(dstAfterRevoke.PairedDevices) != 0 {
		t.Fatalf("expected 0 paired devices after revoke, got %+v", dstAfterRevoke.PairedDevices)
	}

	dstAfterClear, err := app.ClearDirectHubCache()
	if err != nil {
		t.Fatalf("ClearDirectHubCache: %v", err)
	}
	if dstAfterClear.HubHasData {
		t.Fatalf("expected sync_hub cleared")
	}
	if _, statErr := os.Stat(appPaths.DBPath); statErr != nil {
		t.Fatalf("ClearDirectHubCache must never touch library.db: %v", statErr)
	}
}

func TestAppMigrateGDriveLegacyToPublicPreservesLegacy(t *testing.T) {
	baseDir := t.TempDir()
	appPaths, err := paths.ResolveFromBase(baseDir)
	if err != nil {
		t.Fatalf("ResolveFromBase: %v", err)
	}
	conn, err := db.Open(appPaths.DBPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	// Seed legacy config/token files and an active gdrive_legacy profile + remote_state row.
	legacyCfg := `{"client_id":"legacy-client.apps.googleusercontent.com","books_folder_id":"legacy-folder-1","books_folder_name":"LegacyBooks","books_folder_path":"Мой Диск / LegacyBooks"}`
	legacyTok := `{"access_token":"legacy-acc","refresh_token":"legacy-ref","expiry_unix_ms":4102444800000}`
	if err := os.WriteFile(appPaths.GDriveConfigPath, []byte(legacyCfg), 0o600); err != nil {
		t.Fatalf("write legacy cfg: %v", err)
	}
	if err := os.WriteFile(appPaths.GDriveTokenPath, []byte(legacyTok), 0o600); err != nil {
		t.Fatalf("write legacy tok: %v", err)
	}

	app := NewApp(appPaths)
	app.initStore(conn)
	defer app.shutdown(context.Background())

	if err := app.repo.UpsertRemoteState(models.RemoteStateEntry{
		TransportID: syncpkg.TransportGDriveLegacy,
		Path:        "old.fb2",
		ProviderID:  "legacy-file-1",
		MD5:         "md5",
		Size:        10,
		ModTime:     100,
	}); err != nil {
		t.Fatalf("UpsertRemoteState: %v", err)
	}

	// Fake Drive v3 server for creating MyReader/Books.
	type fakeFolder struct {
		ID       string   `json:"id"`
		Name     string   `json:"name"`
		MimeType string   `json:"mimeType"`
		Parents  []string `json:"parents,omitempty"`
	}
	var mu sync.Mutex
	folders := map[string]fakeFolder{}
	seq := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/files"):
			q := r.URL.Query().Get("q")
			var out []fakeFolder
			for _, f := range folders {
				if len(f.Parents) > 0 && strings.Contains(q, "'"+f.Parents[0]+"' in parents") {
					out = append(out, f)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"files": out})
		case r.Method == http.MethodPost && r.URL.Path == "/files":
			var req struct {
				Name     string   `json:"name"`
				MimeType string   `json:"mimeType"`
				Parents  []string `json:"parents"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			seq++
			id := "pub-folder-" + string(rune('0'+seq))
			f := fakeFolder{ID: id, Name: req.Name, MimeType: req.MimeType, Parents: req.Parents}
			folders[id] = f
			_ = json.NewEncoder(w).Encode(f)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	pubTok := `{"access_token":"pub-acc","refresh_token":"pub-ref","expiry_unix_ms":` + jsonNumber(time.Now().Add(time.Hour).UnixMilli()) + `}`
	if err := os.WriteFile(filepath.Join(baseDir, "pub_tok.json"), []byte(pubTok), 0o600); err != nil {
		t.Fatalf("write pub tok: %v", err)
	}
	pubMgr, err := gdrive.NewManager(gdrive.Options{
		ConfigPath:               appPaths.GDrivePublicConfigPath,
		Scope:                    gdrive.DriveFileScope,
		DefaultClientID:          "pub-client.apps.googleusercontent.com",
		SkipEnvFallback:          true,
		DoNotPersistClientSecret: true,
		APIBaseURL:               srv.URL,
		TokenPath:                filepath.Join(baseDir, "pub_tok.json"),
	})
	if err != nil {
		t.Fatalf("NewManager public: %v", err)
	}
	app.gdrivePublic = pubMgr

	view, err := app.MigrateGDriveLegacyToPublic()
	if err != nil {
		t.Fatalf("MigrateGDriveLegacyToPublic: %v", err)
	}
	if view.ActiveTransport != syncpkg.TransportGDrive || !view.Connected || view.RootPath == "" {
		t.Fatalf("unexpected migrated view: %+v", view)
	}
	// Verify legacy config, token, and remote_state are untouched.
	if gotCfg, err := os.ReadFile(appPaths.GDriveConfigPath); err != nil || !strings.Contains(string(gotCfg), "legacy-folder-1") {
		t.Fatalf("legacy config was modified or deleted: err=%v content=%s", err, string(gotCfg))
	}
	if gotTok, err := os.ReadFile(appPaths.GDriveTokenPath); err != nil || !strings.Contains(string(gotTok), "legacy-ref") {
		t.Fatalf("legacy token was modified or deleted: err=%v content=%s", err, string(gotTok))
	}
	rs, err := app.repo.GetRemoteState(syncpkg.TransportGDriveLegacy, "old.fb2")
	if err != nil || rs == nil || rs.ProviderID != "legacy-file-1" {
		t.Fatalf("legacy remote_state must be preserved, got rs=%+v err=%v", rs, err)
	}
}

func jsonNumber(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
