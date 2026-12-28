package db

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"MyRreader/internal/models"
)

// GetRemoteState returns the cached remote_state entry for (transportID, relPath), or nil if absent.
func (r *Repository) GetRemoteState(transportID, relPath string) (*models.RemoteStateEntry, error) {
	var e models.RemoteStateEntry
	err := r.db.QueryRow(`
		SELECT transport_id, path, etag, md5, sha256, size, mod_time, provider_id, synced_at
		FROM remote_state
		WHERE transport_id = ? AND path = ?
	`, strings.TrimSpace(transportID), strings.TrimSpace(relPath)).Scan(
		&e.TransportID, &e.Path, &e.ETag, &e.MD5, &e.SHA256, &e.Size, &e.ModTime, &e.ProviderID, &e.SyncedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// GetRemoteStateByProviderID looks up a remote_state entry by (transportID, providerID).
func (r *Repository) GetRemoteStateByProviderID(transportID, providerID string) (*models.RemoteStateEntry, error) {
	pid := strings.TrimSpace(providerID)
	if pid == "" {
		return nil, nil
	}
	var e models.RemoteStateEntry
	err := r.db.QueryRow(`
		SELECT transport_id, path, etag, md5, sha256, size, mod_time, provider_id, synced_at
		FROM remote_state
		WHERE transport_id = ? AND provider_id = ?
		LIMIT 1
	`, strings.TrimSpace(transportID), pid).Scan(
		&e.TransportID, &e.Path, &e.ETag, &e.MD5, &e.SHA256, &e.Size, &e.ModTime, &e.ProviderID, &e.SyncedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// UpsertRemoteState inserts or updates a remote_state row.
// Empty optional metadata fields preserve previously stored values when updating only provider_id or vice versa.
func (r *Repository) UpsertRemoteState(entry models.RemoteStateEntry) error {
	tid := strings.TrimSpace(entry.TransportID)
	p := strings.TrimSpace(entry.Path)
	if tid == "" || p == "" {
		return nil
	}
	syncedAt := entry.SyncedAt
	if syncedAt <= 0 {
		syncedAt = time.Now().UTC().Unix()
	}
	_, err := r.db.Exec(`
		INSERT INTO remote_state (transport_id, path, etag, md5, sha256, size, mod_time, provider_id, synced_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(transport_id, path) DO UPDATE SET
			etag        = CASE WHEN excluded.etag != '' THEN excluded.etag ELSE remote_state.etag END,
			md5         = CASE WHEN excluded.md5 != '' THEN excluded.md5 ELSE remote_state.md5 END,
			sha256      = CASE WHEN excluded.sha256 != '' THEN excluded.sha256 ELSE remote_state.sha256 END,
			size        = CASE WHEN excluded.size > 0 THEN excluded.size ELSE remote_state.size END,
			mod_time    = CASE WHEN excluded.mod_time > 0 THEN excluded.mod_time ELSE remote_state.mod_time END,
			provider_id = CASE WHEN excluded.provider_id != '' THEN excluded.provider_id ELSE remote_state.provider_id END,
			synced_at   = excluded.synced_at
	`,
		tid, p,
		strings.TrimSpace(entry.ETag),
		strings.ToLower(strings.TrimSpace(entry.MD5)),
		strings.ToLower(strings.TrimSpace(entry.SHA256)),
		entry.Size,
		entry.ModTime,
		strings.TrimSpace(entry.ProviderID),
		syncedAt,
	)
	return err
}

// DeleteRemoteState removes a single (transportID, relPath) record from remote_state.
func (r *Repository) DeleteRemoteState(transportID, relPath string) error {
	_, err := r.db.Exec(`DELETE FROM remote_state WHERE transport_id = ? AND path = ?`,
		strings.TrimSpace(transportID), strings.TrimSpace(relPath))
	return err
}

// ListRemoteState returns all remote_state entries for transportID ordered by path.
func (r *Repository) ListRemoteState(transportID string) ([]models.RemoteStateEntry, error) {
	rows, err := r.db.Query(`
		SELECT transport_id, path, etag, md5, sha256, size, mod_time, provider_id, synced_at
		FROM remote_state
		WHERE transport_id = ?
		ORDER BY path ASC
	`, strings.TrimSpace(transportID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.RemoteStateEntry, 0)
	for rows.Next() {
		var e models.RemoteStateEntry
		if err := rows.Scan(
			&e.TransportID, &e.Path, &e.ETag, &e.MD5, &e.SHA256, &e.Size, &e.ModTime, &e.ProviderID, &e.SyncedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
