package sync

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"MyRreader/internal/db"
	"MyRreader/internal/sync/secrets"
)

type stubTestProtector struct{}

func (stubTestProtector) Protect(b []byte) ([]byte, error) {
	out := append([]byte("ENC:"), b...)
	return out, nil
}

func (stubTestProtector) Unprotect(b []byte) ([]byte, error) {
	const prefix = "ENC:"
	if len(b) < len(prefix) || string(b[:len(prefix)]) != prefix {
		return nil, os.ErrInvalid
	}
	return b[len(prefix):], nil
}

func TestLoadOrMigrateProfile_AutoMigratesLegacyGDriveAndDPAPI(t *testing.T) {
	tmp := t.TempDir()
	profilePath := filepath.Join(tmp, DefaultProfileFileName)
	secretsPath := filepath.Join(tmp, secrets.DefaultFileName)
	cfgPath := filepath.Join(tmp, "gdrive_config.json")
	tokPath := filepath.Join(tmp, "gdrive_token.json")

	if err := os.WriteFile(cfgPath, []byte(`{
		"client_id": "cid-123",
		"books_folder_id": "folder-books-42",
		"books_folder_name": "Books",
		"books_folder_path": "/Books"
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokPath, []byte(`{
		"access_token": "ya29.test",
		"refresh_token": "1//refresh-test",
		"token_type": "Bearer",
		"expiry_unix_ms": 1800000000000
	}`), 0o600); err != nil {
		t.Fatal(err)
	}

	conn, err := db.Open(filepath.Join(tmp, "lib.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := db.NewRepository(conn)

	store := secrets.NewStoreWithProtector(secretsPath, stubTestProtector{})
	prof, err := LoadOrMigrateProfile(ProfileMigrateOptions{
		ProfilePath:      profilePath,
		SecretsStore:     store,
		GDriveConfigPath: cfgPath,
		GDriveTokenPath:  tokPath,
		Repo:             repo,
	})
	if err != nil {
		t.Fatalf("LoadOrMigrateProfile failed: %v", err)
	}
	if prof.ActiveTransport != TransportGDriveLegacy || prof.RootPath != "folder-books-42" {
		t.Fatalf("unexpected migrated profile: %+v", prof)
	}
	if !prof.SyncMetadata || !prof.SyncBookFiles || prof.DeviceID == "" {
		t.Fatalf("expected sync toggles true and non-empty DeviceID, got %+v", prof)
	}
	if _, err := os.Stat(profilePath); err != nil {
		t.Fatalf("expected %s to be persisted: %v", profilePath, err)
	}

	var storedTok map[string]any
	ok, err := store.Get(TransportGDriveLegacy, &storedTok)
	if err != nil || !ok || storedTok["refresh_token"] != "1//refresh-test" {
		t.Fatalf("expected token migrated into DPAPI store, ok=%v err=%v tok=%+v", ok, err, storedTok)
	}

	// Legacy token file must remain untouched for backward compatibility.
	if _, err := os.Stat(tokPath); err != nil {
		t.Fatalf("legacy gdrive_token.json should remain intact: %v", err)
	}

	// Subsequent load preserves custom edits to sync_profile.json.
	prof.SyncBookFiles = false
	if err := SaveProfile(profilePath, prof); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadOrMigrateProfile(ProfileMigrateOptions{
		ProfilePath:      profilePath,
		SecretsStore:     store,
		GDriveConfigPath: cfgPath,
		GDriveTokenPath:  tokPath,
		Repo:             repo,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.SyncBookFiles {
		t.Fatalf("expected persisted SyncBookFiles=false on reload")
	}
	raw, _ := json.Marshal(reloaded)
	if len(raw) == 0 {
		t.Fatal("empty profile json")
	}
}
