package paths

import (
	"path/filepath"
	"testing"

	"MyRreader/internal/profiles"
)

func TestResolveFromBaseForProfile_SharedAndIsolated(t *testing.T) {
	base := t.TempDir()

	def, err := ResolveFromBase(base)
	if err != nil {
		t.Fatalf("ResolveFromBase default: %v", err)
	}
	if def.ProfileID != profiles.DefaultProfileID {
		t.Fatalf("expected default profile, got %q", def.ProfileID)
	}

	mom, err := profiles.Create(def.DataDir, "Мама", "")
	if err != nil {
		t.Fatalf("Create profile: %v", err)
	}
	momPaths, err := ResolveFromBaseForProfile(base, mom.ID)
	if err != nil {
		t.Fatalf("ResolveFromBaseForProfile mom: %v", err)
	}

	// Shared directories must be identical across profiles.
	if def.FontsDir != momPaths.FontsDir {
		t.Errorf("FontsDir mismatch: %q vs %q", def.FontsDir, momPaths.FontsDir)
	}
	if def.LayersDir != momPaths.LayersDir {
		t.Errorf("LayersDir mismatch: %q vs %q", def.LayersDir, momPaths.LayersDir)
	}
	if def.DirectSyncDir != momPaths.DirectSyncDir {
		t.Errorf("DirectSyncDir mismatch: %q vs %q", def.DirectSyncDir, momPaths.DirectSyncDir)
	}
	if def.DirectSyncSecretsPath != momPaths.DirectSyncSecretsPath {
		t.Errorf("DirectSyncSecretsPath mismatch: %q vs %q", def.DirectSyncSecretsPath, momPaths.DirectSyncSecretsPath)
	}
	wantShared := filepath.Join(base, "data", "shared", "directsync_secrets.dpapi")
	if def.DirectSyncSecretsPath != wantShared {
		t.Errorf("unexpected DirectSyncSecretsPath: got %q, want %q", def.DirectSyncSecretsPath, wantShared)
	}

	// Personal paths must be isolated per profile.
	if def.DBPath == momPaths.DBPath {
		t.Errorf("DBPath must differ between profiles: %q", def.DBPath)
	}
	if def.BooksDir == momPaths.BooksDir {
		t.Errorf("BooksDir must differ between profiles: %q", def.BooksDir)
	}
	if def.CoversDir == momPaths.CoversDir {
		t.Errorf("CoversDir must differ between profiles: %q", def.CoversDir)
	}
	if def.SyncHubDir == momPaths.SyncHubDir {
		t.Errorf("SyncHubDir must differ between profiles: %q", def.SyncHubDir)
	}
	if def.SyncSecretsPath == momPaths.SyncSecretsPath {
		t.Errorf("SyncSecretsPath must differ between profiles: %q", def.SyncSecretsPath)
	}

	// Unknown requested profile falls back cleanly to ActiveProfileID.
	fallback, err := ResolveFromBaseForProfile(base, "nonexistent")
	if err != nil {
		t.Fatalf("ResolveFromBaseForProfile fallback: %v", err)
	}
	if fallback.ProfileID != profiles.DefaultProfileID {
		t.Errorf("expected fallback to default, got %q", fallback.ProfileID)
	}
}
