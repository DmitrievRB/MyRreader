package secrets

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"MyRreader/internal/sync/transport"
)

type sampleSecret struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
}

func TestStoreWindowsDPAPIRoundTrip(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("real DPAPI round-trip runs on Windows only")
	}
	path := filepath.Join(t.TempDir(), DefaultFileName)
	store := NewStore(path)

	found, err := store.Has("yandex")
	if err != nil || found {
		t.Fatalf("expected empty store, got found=%v err=%v", found, err)
	}

	want := sampleSecret{AccessToken: "tok-access-123", RefreshToken: "tok-refresh-456"}
	if err := store.Set("yandex", want); err != nil {
		t.Fatalf("Set: %v", err)
	}

	// Ensure plaintext is not stored directly on disk.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(raw) == "" || containsBytes(raw, []byte("tok-access-123")) {
		t.Fatalf("secret file must be encrypted by DPAPI, not plaintext")
	}

	var got sampleSecret
	found, err = store.Get("yandex", &got)
	if err != nil || !found {
		t.Fatalf("Get: found=%v err=%v", found, err)
	}
	if got != want {
		t.Fatalf("Get mismatch: got %+v, want %+v", got, want)
	}

	// Second transport entry coexists independently.
	if err := store.Set("gdrive_legacy", sampleSecret{AccessToken: "g-tok"}); err != nil {
		t.Fatalf("Set second: %v", err)
	}
	if err := store.Delete("yandex"); err != nil {
		t.Fatalf("Delete yandex: %v", err)
	}
	if found, err := store.Has("yandex"); err != nil || found {
		t.Fatalf("expected yandex deleted, got found=%v err=%v", found, err)
	}
	if found, err := store.Has("gdrive_legacy"); err != nil || !found {
		t.Fatalf("expected gdrive_legacy retained, got found=%v err=%v", found, err)
	}
}

func TestStoreCorruptedBlobSoftReset(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("real DPAPI corruption test runs on Windows only")
	}
	path := filepath.Join(t.TempDir(), DefaultFileName)
	if err := os.WriteFile(path, []byte("not-a-valid-dpapi-blob-from-another-pc"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	store := NewStore(path)
	var out sampleSecret
	found, err := store.Get("gdrive_legacy", &out)
	if found {
		t.Fatalf("expected found=false for corrupted blob")
	}
	if !errors.Is(err, transport.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on corrupt DPAPI blob, got %v", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected corrupted file to be softly removed, statErr=%v", statErr)
	}

	// Subsequent Set must recover cleanly and persist a valid encrypted secret.
	want := sampleSecret{AccessToken: "recovered-token"}
	if err := store.Set("gdrive_legacy", want); err != nil {
		t.Fatalf("Set after soft reset: %v", err)
	}
	var got sampleSecret
	if found, err := store.Get("gdrive_legacy", &got); err != nil || !found || got != want {
		t.Fatalf("Get after recovery: found=%v got=%+v err=%v", found, got, err)
	}
}

type failingProtector struct {
	failUnprotect bool
}

func (p *failingProtector) Protect(b []byte) ([]byte, error) {
	out := make([]byte, len(b))
	for i, c := range b {
		out[i] = c ^ 0x5a
	}
	return out, nil
}

func (p *failingProtector) Unprotect(b []byte) ([]byte, error) {
	if p.failUnprotect {
		return nil, errors.New("key from different machine")
	}
	return p.Protect(b)
}

func TestStoreForeignMachineSoftReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), DefaultFileName)
	prot := &failingProtector{}
	store := NewStoreWithProtector(path, prot)

	if err := store.Set("yandex", sampleSecret{AccessToken: "secret"}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	prot.failUnprotect = true
	if _, err := store.Has("yandex"); !errors.Is(err, transport.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on foreign-machine decrypt error, got %v", err)
	}
	prot.failUnprotect = false
	if err := store.Set("yandex", sampleSecret{AccessToken: "fresh"}); err != nil {
		t.Fatalf("Set after foreign-machine reset: %v", err)
	}
	var got sampleSecret
	if found, err := store.Get("yandex", &got); err != nil || !found || got.AccessToken != "fresh" {
		t.Fatalf("Get after reset: found=%v got=%+v err=%v", found, got, err)
	}
}

func containsBytes(haystack, needle []byte) bool {
	if len(needle) == 0 {
		return true
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
