package sync

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"MyRreader/internal/db"
	"MyRreader/internal/fsutil"
	"MyRreader/internal/sync/secrets"
)

const (
	// DefaultProfileFileName is the JSON file storing the active sync profile in data/.
	DefaultProfileFileName = "sync_profile.json"
	// TransportGDrive is the public per-app Google Drive transport ID (drive.file scope).
	TransportGDrive = "gdrive"
	// TransportGDriveLegacy is the legacy full-scope Google Drive transport ID.
	TransportGDriveLegacy = "gdrive_legacy"
	// TransportFolder is the local folder transport ID.
	TransportFolder = "folder"
	// TransportYandex is the Yandex Disk REST API transport ID.
	TransportYandex = "yandex"
	// TransportYandexWebDAV is the fallback Yandex Disk WebDAV (app password) transport ID.
	TransportYandexWebDAV = "yandex_webdav"
	// TransportDirect is the direct LAN Wi-Fi hub transport ID.
	TransportDirect = "direct"
)

// PairedDevice represents a paired Android device for direct LAN synchronization.
type PairedDevice struct {
	DeviceID   string `json:"deviceId"`
	Name       string `json:"name"`
	PairedAtMs int64  `json:"pairedAtMs"`
}

// SyncProfile persists the active synchronization transport and contour settings in data/sync_profile.json.
type SyncProfile struct {
	ActiveTransport string            `json:"activeTransport"`
	RootPath        string            `json:"rootPath,omitempty"`
	SyncMetadata    bool              `json:"syncMetadata"`
	SyncBookFiles   bool              `json:"syncBookFiles"`
	LastSyncAt      int64             `json:"lastSyncAt,omitempty"`
	DeviceID        string            `json:"deviceId,omitempty"`
	PairedDevices   []PairedDevice    `json:"pairedDevices,omitempty"`
	TransportParams map[string]string `json:"transportParams,omitempty"`
}

// DefaultSyncProfile returns default profile settings with both contours enabled.
func DefaultSyncProfile() SyncProfile {
	return SyncProfile{
		SyncMetadata:  true,
		SyncBookFiles: true,
	}
}

// ProfileMigrateOptions configures loading or auto-migrating SyncProfile from legacy Google Drive files.
type ProfileMigrateOptions struct {
	ProfilePath      string
	SecretsStore     *secrets.Store
	GDriveConfigPath string
	GDriveTokenPath  string
	Repo             *db.Repository
}

type legacyGDriveConfig struct {
	ClientID        string `json:"client_id"`
	BooksFolderID   string `json:"books_folder_id"`
	BooksFolderName string `json:"books_folder_name"`
	BooksFolderPath string `json:"books_folder_path"`
}

type legacyGDriveToken struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	Scope        string `json:"scope,omitempty"`
	ExpiryUnixMs int64  `json:"expiry_unix_ms"`
}

// LoadProfile reads and decodes SyncProfile from path. Returns os.ErrNotExist if absent.
func LoadProfile(path string) (*SyncProfile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	p := DefaultSyncProfile()
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("decode sync profile: %w", err)
	}
	return &p, nil
}

// SaveProfile atomically writes p to path.
func SaveProfile(path string, p *SyncProfile) error {
	if strings.TrimSpace(path) == "" || p == nil {
		return nil
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("encode sync profile: %w", err)
	}
	return fsutil.WriteFileAtomic(path, raw, 0o644)
}

// LoadOrMigrateProfile loads data/sync_profile.json if present; otherwise it auto-migrates
// existing gdrive_config.json + gdrive_token.json into an active gdrive_legacy profile and DPAPI store.
func LoadOrMigrateProfile(opts ProfileMigrateOptions) (*SyncProfile, error) {
	var p *SyncProfile
	created := false

	if opts.ProfilePath != "" {
		loaded, err := LoadProfile(opts.ProfilePath)
		if err == nil {
			p = loaded
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}

	if p == nil {
		def := DefaultSyncProfile()
		p = &def
		created = true

		var legacyCfg legacyGDriveConfig
		hasLegacyCfg := false
		if opts.GDriveConfigPath != "" {
			if rawCfg, err := os.ReadFile(opts.GDriveConfigPath); err == nil {
				if json.Unmarshal(bytes.TrimPrefix(rawCfg, []byte{0xEF, 0xBB, 0xBF}), &legacyCfg) == nil {
					hasLegacyCfg = strings.TrimSpace(legacyCfg.BooksFolderID) != "" || strings.TrimSpace(legacyCfg.ClientID) != ""
				}
			}
		}

		hasLegacyToken := migrateLegacyGDriveToken(opts.GDriveTokenPath, opts.SecretsStore)

		if hasLegacyCfg || hasLegacyToken {
			p.ActiveTransport = TransportGDriveLegacy
			p.RootPath = strings.TrimSpace(legacyCfg.BooksFolderID)
			if p.TransportParams == nil && (legacyCfg.BooksFolderName != "" || legacyCfg.BooksFolderPath != "") {
				p.TransportParams = map[string]string{}
				if legacyCfg.BooksFolderName != "" {
					p.TransportParams["booksFolderName"] = legacyCfg.BooksFolderName
				}
				if legacyCfg.BooksFolderPath != "" {
					p.TransportParams["booksFolderPath"] = legacyCfg.BooksFolderPath
				}
			}
		}
	} else if opts.GDriveTokenPath != "" && opts.SecretsStore != nil {
		// Ensure legacy token is mirrored into DPAPI store if not stored yet.
		if has, err := opts.SecretsStore.Has(TransportGDriveLegacy); err == nil && !has {
			_ = migrateLegacyGDriveToken(opts.GDriveTokenPath, opts.SecretsStore)
		}
	}

	if strings.TrimSpace(p.DeviceID) == "" && opts.Repo != nil {
		if devID, err := opts.Repo.GetOrCreateQuoteDeviceID("pc"); err == nil && strings.TrimSpace(devID) != "" {
			p.DeviceID = strings.TrimSpace(devID)
			created = true
		}
	}

	if created && opts.ProfilePath != "" {
		if err := SaveProfile(opts.ProfilePath, p); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func migrateLegacyGDriveToken(tokenPath string, store *secrets.Store) bool {
	if strings.TrimSpace(tokenPath) == "" {
		return false
	}
	rawTok, err := os.ReadFile(tokenPath)
	if err != nil {
		return false
	}
	rawTok = bytes.TrimPrefix(rawTok, []byte{0xEF, 0xBB, 0xBF})
	var tok legacyGDriveToken
	if err := json.Unmarshal(rawTok, &tok); err != nil {
		return false
	}
	if strings.TrimSpace(tok.AccessToken) == "" && strings.TrimSpace(tok.RefreshToken) == "" {
		return false
	}
	if store != nil {
		if has, hErr := store.Has(TransportGDriveLegacy); hErr != nil || !has {
			_ = store.Set(TransportGDriveLegacy, json.RawMessage(rawTok))
		}
	}
	return true
}
