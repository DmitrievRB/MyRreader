package profiles

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureMigrated_FreshDir(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")

	reg, migrated, err := EnsureMigrated(dataDir)
	if err != nil {
		t.Fatalf("EnsureMigrated failed: %v", err)
	}
	if migrated {
		t.Fatalf("expected migrated=false for fresh directory")
	}
	if reg.Version != RegistryVersion {
		t.Fatalf("expected version %d, got %d", RegistryVersion, reg.Version)
	}
	if reg.ActiveProfileID != DefaultProfileID {
		t.Fatalf("expected active=%q, got %q", DefaultProfileID, reg.ActiveProfileID)
	}
	if len(reg.Profiles) != 1 || reg.Profiles[0].ID != DefaultProfileID || reg.Profiles[0].Name != DefaultProfileName {
		t.Fatalf("unexpected profiles: %+v", reg.Profiles)
	}

	for _, dir := range []string{
		RegistryPath(dataDir),
		filepath.Join(SharedDir(dataDir), "fonts"),
		filepath.Join(SharedDir(dataDir), "layers"),
		filepath.Join(SharedDir(dataDir), "directsync"),
		filepath.Join(ProfileDir(dataDir, DefaultProfileID), "books"),
		filepath.Join(ProfileDir(dataDir, DefaultProfileID), "covers"),
		filepath.Join(ProfileDir(dataDir, DefaultProfileID), "po_backups"),
	} {
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("expected %s to exist: %v", dir, err)
		}
	}
	// sync_hub must remain lazy until direct LAN sync is actually enabled.
	if _, err := os.Stat(filepath.Join(ProfileDir(dataDir, DefaultProfileID), "sync_hub")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected sync_hub not created on fresh dir, stat err=%v", err)
	}
}

func TestEnsureMigrated_LegacyLayout(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")

	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dataDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	// Shared items.
	mustWrite("fonts/literata.ttf", "font")
	mustWrite("layers/abc.layer.json", "{}")
	mustWrite("directsync/server.crt", "cert")

	// Personal items.
	mustWrite("library.db", "db")
	mustWrite("library.db-wal", "wal")
	mustWrite("library.db-shm", "shm")
	mustWrite("books/a.fb2", "book")
	mustWrite("covers/1.jpg", "cover")
	mustWrite("po_backups/1.po", "po")
	mustWrite("sync_hub/library_catalog.json", "{}")
	mustWrite("sync_profile.json", "{}")
	mustWrite("sync_secrets.dpapi", "secret")
	mustWrite("gdrive_config.json", "{}")
	mustWrite("gdrive_token.json", "{}")
	mustWrite("gdrive_public_config.json", "{}")

	// Untouched directories.
	mustWrite("backups_2026/keep.txt", "backup")
	mustWrite("preview_tmp/keep.txt", "preview")

	reg, migrated, err := EnsureMigrated(dataDir)
	if err != nil {
		t.Fatalf("EnsureMigrated failed: %v", err)
	}
	if !migrated {
		t.Fatalf("expected migrated=true for legacy layout")
	}
	if reg.ActiveProfileID != DefaultProfileID {
		t.Fatalf("expected default active profile, got %q", reg.ActiveProfileID)
	}

	assertExists := func(path, wantContent string) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("expected %s to exist: %v", path, err)
			return
		}
		if string(got) != wantContent {
			t.Errorf("file %s content mismatch: got %q, want %q", path, string(got), wantContent)
		}
	}
	assertMissing := func(path string) {
		t.Helper()
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("expected %s to be moved away, stat err=%v", path, err)
		}
	}

	assertExists(filepath.Join(dataDir, "shared", "fonts", "literata.ttf"), "font")
	assertExists(filepath.Join(dataDir, "shared", "layers", "abc.layer.json"), "{}")
	assertExists(filepath.Join(dataDir, "shared", "directsync", "server.crt"), "cert")
	assertMissing(filepath.Join(dataDir, "fonts"))
	assertMissing(filepath.Join(dataDir, "layers"))
	assertMissing(filepath.Join(dataDir, "directsync"))

	defDir := filepath.Join(dataDir, "profiles", DefaultProfileID)
	assertExists(filepath.Join(defDir, "library.db"), "db")
	assertExists(filepath.Join(defDir, "library.db-wal"), "wal")
	assertExists(filepath.Join(defDir, "library.db-shm"), "shm")
	assertExists(filepath.Join(defDir, "books", "a.fb2"), "book")
	assertExists(filepath.Join(defDir, "covers", "1.jpg"), "cover")
	assertExists(filepath.Join(defDir, "po_backups", "1.po"), "po")
	assertExists(filepath.Join(defDir, "sync_hub", "library_catalog.json"), "{}")
	assertExists(filepath.Join(defDir, "sync_profile.json"), "{}")
	assertExists(filepath.Join(defDir, "sync_secrets.dpapi"), "secret")
	assertExists(filepath.Join(defDir, "gdrive_config.json"), "{}")
	assertExists(filepath.Join(defDir, "gdrive_token.json"), "{}")
	assertExists(filepath.Join(defDir, "gdrive_public_config.json"), "{}")
	assertMissing(filepath.Join(dataDir, "library.db"))
	assertMissing(filepath.Join(dataDir, "library.db-wal"))
	assertMissing(filepath.Join(dataDir, "library.db-shm"))
	assertMissing(filepath.Join(dataDir, "books"))

	// Excluded directories remain untouched.
	assertExists(filepath.Join(dataDir, "backups_2026", "keep.txt"), "backup")
	assertExists(filepath.Join(dataDir, "preview_tmp", "keep.txt"), "preview")

	// Second call must be idempotent.
	_, migratedAgain, err := EnsureMigrated(dataDir)
	if err != nil {
		t.Fatalf("second EnsureMigrated failed: %v", err)
	}
	if migratedAgain {
		t.Fatalf("expected migrated=false on second call")
	}
}

func TestEnsureMigrated_RepairsInvalidActiveID(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bad := `{
  "version": 1,
  "activeProfileId": "../evil",
  "profiles": [{"id": "mom", "name": "Мама", "createdAtMs": 1}]
}`
	if err := os.WriteFile(RegistryPath(dataDir), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	reg, migrated, err := EnsureMigrated(dataDir)
	if err != nil {
		t.Fatalf("EnsureMigrated failed: %v", err)
	}
	if migrated {
		t.Fatalf("expected migrated=false")
	}
	if reg.ActiveProfileID != "mom" {
		t.Fatalf("expected repaired active id 'mom', got %q", reg.ActiveProfileID)
	}
}

func TestCRUD_CreateRenameSetActiveDelete(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	if _, _, err := EnsureMigrated(dataDir); err != nil {
		t.Fatalf("EnsureMigrated: %v", err)
	}

	// Cannot delete last remaining profile.
	if err := Delete(dataDir, DefaultProfileID); !errors.Is(err, ErrCannotDeleteLast) {
		t.Fatalf("expected ErrCannotDeleteLast, got %v", err)
	}

	// Empty name rejected.
	if _, err := Create(dataDir, "   ", ""); !errors.Is(err, ErrEmptyProfileName) {
		t.Fatalf("expected ErrEmptyProfileName, got %v", err)
	}

	// Create two profiles with the same display name -> unique IDs.
	p1, err := Create(dataDir, "Мама", "#8B4513")
	if err != nil {
		t.Fatalf("Create p1: %v", err)
	}
	p2, err := Create(dataDir, "Мама", "#2F4F4F")
	if err != nil {
		t.Fatalf("Create p2: %v", err)
	}
	if p1.ID == p2.ID {
		t.Fatalf("expected unique IDs, both got %q", p1.ID)
	}
	if p1.ID != "mama" {
		t.Fatalf("expected transliterated ID 'mama', got %q", p1.ID)
	}
	if _, err := os.Stat(filepath.Join(ProfileDir(dataDir, p1.ID), "books")); err != nil {
		t.Fatalf("expected profile books dir: %v", err)
	}

	// Rename.
	renamed, err := Rename(dataDir, p2.ID, "Папа")
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if renamed.Name != "Папа" {
		t.Fatalf("expected renamed name 'Папа', got %q", renamed.Name)
	}

	// Cannot delete currently active profile.
	if err := SetActive(dataDir, p1.ID); err != nil {
		t.Fatalf("SetActive: %v", err)
	}
	if err := Delete(dataDir, p1.ID); !errors.Is(err, ErrCannotDeleteActive) {
		t.Fatalf("expected ErrCannotDeleteActive, got %v", err)
	}

	// Deleting unknown profile returns ErrProfileNotFound.
	if err := Delete(dataDir, "missing"); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("expected ErrProfileNotFound, got %v", err)
	}

	// Switch away and delete p1; its directory must be removed.
	if err := SetActive(dataDir, p2.ID); err != nil {
		t.Fatalf("SetActive p2: %v", err)
	}
	if err := Delete(dataDir, p1.ID); err != nil {
		t.Fatalf("Delete p1: %v", err)
	}
	if _, err := os.Stat(ProfileDir(dataDir, p1.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected deleted profile dir to be removed, err=%v", err)
	}

	reg, err := Load(dataDir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, ok := Find(reg, p1.ID); ok {
		t.Fatalf("deleted profile %q still present in registry", p1.ID)
	}
	if reg.ActiveProfileID != p2.ID {
		t.Fatalf("expected active=%q, got %q", p2.ID, reg.ActiveProfileID)
	}
}

func TestValidateProfileID(t *testing.T) {
	valid := []string{"default", "mama", "p_1a2b3c4d", "user-1", "a", strings.Repeat("a", maxProfileIDLen)}
	for _, id := range valid {
		if err := ValidateProfileID(id); err != nil {
			t.Errorf("expected valid id %q, got error: %v", id, err)
		}
	}

	invalid := []string{
		"",
		"../etc",
		"..",
		"a/b",
		`a\b`,
		"-bad",
		"_bad",
		"Upper",
		"привет",
		"has space",
		strings.Repeat("a", maxProfileIDLen+1),
	}
	for _, id := range invalid {
		if err := ValidateProfileID(id); !errors.Is(err, ErrInvalidProfileID) {
			t.Errorf("expected ErrInvalidProfileID for %q, got: %v", id, err)
		}
	}
}

func TestParseProfileFlag(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"--foo", "bar"}, ""},
		{[]string{"--profile=mama"}, "mama"},
		{[]string{"--foo", "--profile", "papa", "--bar"}, "papa"},
		{[]string{"--profile"}, ""},
		{[]string{"--profile=  kid  "}, "kid"},
	}
	for _, tc := range cases {
		if got := ParseProfileFlag(tc.args); got != tc.want {
			t.Errorf("ParseProfileFlag(%v) = %q, want %q", tc.args, got, tc.want)
		}
	}
}
