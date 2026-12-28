package secrets

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"MyRreader/internal/sync/transport"
)

// DefaultFileName is the encrypted secrets file stored inside data/.
const DefaultFileName = "sync_secrets.dpapi"

// Protector encrypts and decrypts secret blobs (Windows DPAPI in production).
type Protector interface {
	Protect(plaintext []byte) ([]byte, error)
	Unprotect(ciphertext []byte) ([]byte, error)
}

// Store persists a transport_id -> JSON secret map inside an encrypted DPAPI file.
type Store struct {
	mu        sync.Mutex
	path      string
	protector Protector
}

// NewStore opens a secrets store backed by Windows DPAPI at filePath (e.g. data/sync_secrets.dpapi).
func NewStore(filePath string) *Store {
	return NewStoreWithProtector(filePath, defaultProtector())
}

// NewStoreWithProtector creates a Store with a custom Protector (useful for tests).
func NewStoreWithProtector(filePath string, protector Protector) *Store {
	if protector == nil {
		protector = defaultProtector()
	}
	return &Store{
		path:      filePath,
		protector: protector,
	}
}

// Path returns the backing file path.
func (s *Store) Path() string {
	return s.path
}

// Get decodes the stored secret for transportID into out.
// If the file is corrupted or cannot be decrypted (e.g. data/ copied to another PC),
// the unreadable file is softly reset and transport.ErrUnauthorized is returned.
func (s *Store) Get(transportID string, out any) (bool, error) {
	id := strings.TrimSpace(transportID)
	if id == "" {
		return false, fmt.Errorf("secrets: empty transportID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := s.loadLocked()
	if err != nil {
		return false, err
	}
	raw, ok := entries[id]
	if !ok || len(raw) == 0 {
		return false, nil
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return false, fmt.Errorf("secrets: decode %s: %w", id, err)
		}
	}
	return true, nil
}

// Has reports whether a secret entry exists for transportID.
func (s *Store) Has(transportID string) (bool, error) {
	return s.Get(transportID, nil)
}

// Set encrypts and saves val under transportID atomically.
func (s *Store) Set(transportID string, val any) error {
	id := strings.TrimSpace(transportID)
	if id == "" {
		return fmt.Errorf("secrets: empty transportID")
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return fmt.Errorf("secrets: encode %s: %w", id, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := s.loadLocked()
	if err != nil {
		// Soft reset already removed an unreadable file; start from a clean map.
		if errors.Is(err, transport.ErrUnauthorized) {
			entries = make(map[string]json.RawMessage)
		} else {
			return err
		}
	}
	entries[id] = raw
	return s.saveLocked(entries)
}

// Delete removes the secret entry for transportID. Deleting a missing entry is a no-op.
func (s *Store) Delete(transportID string) error {
	id := strings.TrimSpace(transportID)
	if id == "" {
		return fmt.Errorf("secrets: empty transportID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := s.loadLocked()
	if err != nil {
		if errors.Is(err, transport.ErrUnauthorized) {
			return nil
		}
		return err
	}
	if _, ok := entries[id]; !ok {
		return nil
	}
	delete(entries, id)
	if len(entries) == 0 {
		return s.removeFileLocked()
	}
	return s.saveLocked(entries)
}

// Clear removes the entire encrypted secrets file.
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.removeFileLocked()
}

func (s *Store) loadLocked() (map[string]json.RawMessage, error) {
	cipherBytes, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return make(map[string]json.RawMessage), nil
		}
		return nil, err
	}
	plainBytes, err := s.protector.Unprotect(cipherBytes)
	if err != nil {
		// Soft fallback: drop unreadable blob (e.g. different Windows user/PC) without crashing.
		_ = s.removeFileLocked()
		return nil, fmt.Errorf("%w: cannot decrypt %s, re-login required: %v", transport.ErrUnauthorized, filepath.Base(s.path), err)
	}
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(plainBytes, &entries); err != nil {
		_ = s.removeFileLocked()
		return nil, fmt.Errorf("%w: corrupted secrets store %s, re-login required: %v", transport.ErrUnauthorized, filepath.Base(s.path), err)
	}
	if entries == nil {
		entries = make(map[string]json.RawMessage)
	}
	return entries, nil
}

func (s *Store) saveLocked(entries map[string]json.RawMessage) error {
	plainBytes, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	cipherBytes, err := s.protector.Protect(plainBytes)
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	tmpPath := filepath.Join(dir, ".tmp-"+hex.EncodeToString(rnd[:])+".dpapi")
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := f.Write(cipherBytes); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func (s *Store) removeFileLocked() error {
	err := os.Remove(s.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
