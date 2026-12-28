package sync

import (
	"strings"
	"time"

	"MyRreader/internal/db"
	"MyRreader/internal/models"
	"MyRreader/internal/sync/transport"
)

// RemoteStateStore adapts *db.Repository's remote_state table for both the sync Engine
// and provider-specific ID caches (such as gdrive.GoogleDriveTransport via structural interface).
type RemoteStateStore struct {
	repo *db.Repository
}

// NewRemoteStateStore wraps repo. Returns nil if repo is nil.
func NewRemoteStateStore(repo *db.Repository) *RemoteStateStore {
	if repo == nil {
		return nil
	}
	return &RemoteStateStore{repo: repo}
}

func normalizeStatePath(relPath string) (string, bool) {
	clean, err := transport.CleanRelPath(relPath)
	if err != nil {
		return "", false
	}
	return clean, true
}

// GetProviderID returns the stored provider_id for (transportID, relPath), if any.
// Satisfies gdrive.ProviderIDStore without importing internal/gdrive.
func (s *RemoteStateStore) GetProviderID(transportID, relPath string) (string, bool) {
	if s == nil || s.repo == nil {
		return "", false
	}
	clean, ok := normalizeStatePath(relPath)
	if !ok {
		return "", false
	}
	entry, err := s.repo.GetRemoteState(transportID, clean)
	if err != nil || entry == nil || strings.TrimSpace(entry.ProviderID) == "" {
		return "", false
	}
	return entry.ProviderID, true
}

// SetProviderID persists a path -> provider_id mapping in remote_state.
// Satisfies gdrive.ProviderIDStore without importing internal/gdrive.
func (s *RemoteStateStore) SetProviderID(transportID, relPath, providerID string) {
	if s == nil || s.repo == nil {
		return
	}
	clean, ok := normalizeStatePath(relPath)
	if !ok || strings.TrimSpace(providerID) == "" {
		return
	}
	_ = s.repo.UpsertRemoteState(models.RemoteStateEntry{
		TransportID: transportID,
		Path:        clean,
		ProviderID:  strings.TrimSpace(providerID),
		SyncedAt:    time.Now().UTC().Unix(),
	})
}

// DeleteProviderID removes the remote_state entry for (transportID, relPath).
// Satisfies gdrive.ProviderIDStore without importing internal/gdrive.
func (s *RemoteStateStore) DeleteProviderID(transportID, relPath string) {
	if s == nil || s.repo == nil {
		return
	}
	clean, ok := normalizeStatePath(relPath)
	if !ok {
		return
	}
	_ = s.repo.DeleteRemoteState(transportID, clean)
}

// RecordRemoteFile persists synced file metadata (without touching provider_id if already set).
func (s *RemoteStateStore) RecordRemoteFile(transportID string, rf transport.RemoteFile) {
	if s == nil || s.repo == nil {
		return
	}
	clean, ok := normalizeStatePath(rf.Path)
	if !ok {
		return
	}
	var modSec int64
	if !rf.ModTime.IsZero() {
		modSec = rf.ModTime.UTC().Unix()
	}
	_ = s.repo.UpsertRemoteState(models.RemoteStateEntry{
		TransportID: transportID,
		Path:        clean,
		ETag:        rf.ETag,
		MD5:         rf.MD5,
		SHA256:      rf.SHA256,
		Size:        rf.Size,
		ModTime:     modSec,
		SyncedAt:    time.Now().UTC().Unix(),
	})
}

// Has reports whether (transportID, relPath) exists in remote_state.
func (s *RemoteStateStore) Has(transportID, relPath string) bool {
	if s == nil || s.repo == nil {
		return false
	}
	clean, ok := normalizeStatePath(relPath)
	if !ok {
		return false
	}
	entry, err := s.repo.GetRemoteState(transportID, clean)
	return err == nil && entry != nil
}

// GetSyncedAtMs returns the recorded synced_at timestamp in unix milliseconds for (transportID, relPath).
func (s *RemoteStateStore) GetSyncedAtMs(transportID, relPath string) (int64, bool) {
	if s == nil || s.repo == nil {
		return 0, false
	}
	clean, ok := normalizeStatePath(relPath)
	if !ok {
		return 0, false
	}
	entry, err := s.repo.GetRemoteState(transportID, clean)
	if err != nil || entry == nil {
		return 0, false
	}
	return entry.SyncedAt * 1000, true
}

// Remove deletes (transportID, relPath) from remote_state.
func (s *RemoteStateStore) Remove(transportID, relPath string) {
	if s == nil || s.repo == nil {
		return
	}
	clean, ok := normalizeStatePath(relPath)
	if !ok {
		return
	}
	_ = s.repo.DeleteRemoteState(transportID, clean)
}

// ProviderIDMap returns a map[transport.PathKey(path)]providerID for transportID.
func (s *RemoteStateStore) ProviderIDMap(transportID string) map[string]string {
	if s == nil || s.repo == nil {
		return nil
	}
	rows, err := s.repo.ListRemoteState(transportID)
	if err != nil || len(rows) == 0 {
		return nil
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		if r.ProviderID != "" {
			out[transport.PathKey(r.Path)] = r.ProviderID
		}
	}
	return out
}

// ResolvePathByProviderID looks up the cached relative path for a legacy Drive fileId.
func (s *RemoteStateStore) ResolvePathByProviderID(transportID, providerID string) (string, bool) {
	if s == nil || s.repo == nil {
		return "", false
	}
	entry, err := s.repo.GetRemoteStateByProviderID(transportID, providerID)
	if err != nil || entry == nil || entry.Path == "" {
		return "", false
	}
	return entry.Path, true
}
