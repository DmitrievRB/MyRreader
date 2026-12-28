package paths

import (
	"os"
	"path/filepath"

	"MyRreader/internal/profiles"
)

// AppPaths holds all resolved data directories and database path for the active profile
// and the shared family storage.
type AppPaths struct {
	BaseDir                string
	DataDir                string
	SharedDir              string
	ProfilesDir            string
	ProfileDir             string
	ProfilesRegistryPath   string
	ProfileID              string
	ProfileName            string
	BooksDir               string
	FontsDir               string
	CoversDir              string
	LayersDir              string
	DBPath                 string
	PoBackupsDir           string
	SyncHubDir             string
	DirectSyncDir          string
	DirectSyncSecretsPath  string
	SyncProfilePath        string
	SyncSecretsPath        string
	GDriveConfigPath       string
	GDriveTokenPath        string
	GDrivePublicConfigPath string
}

// Resolve determines the data/ directory next to the running executable
// (or current working directory as fallback) for the active profile in profiles.json.
func Resolve() (*AppPaths, error) {
	return ResolveForProfile("")
}

// ResolveForProfile resolves paths relative to the executable directory for requestedProfileID
// (or the registry's active profile when empty or not found).
func ResolveForProfile(requestedProfileID string) (*AppPaths, error) {
	baseDir := ""
	if exe, err := os.Executable(); err == nil {
		baseDir = filepath.Dir(exe)
	}
	if baseDir == "" {
		if cwd, err := os.Getwd(); err == nil {
			baseDir = cwd
		}
	}
	return ResolveFromBaseForProfile(baseDir, requestedProfileID)
}

// ResolveFromBase initializes AppPaths rooted at baseDir using the active profile in profiles.json.
func ResolveFromBase(baseDir string) (*AppPaths, error) {
	return ResolveFromBaseForProfile(baseDir, "")
}

// ResolveFromBaseForProfile migrates legacy data/ if needed, selects requestedProfileID
// (falling back to the registry's ActiveProfileID), and ensures all required directories exist.
func ResolveFromBaseForProfile(baseDir, requestedProfileID string) (*AppPaths, error) {
	dataDir := filepath.Join(baseDir, "data")
	reg, _, err := profiles.EnsureMigrated(dataDir)
	if err != nil {
		return nil, err
	}

	active, ok := profiles.Find(reg, requestedProfileID)
	if !ok {
		active, ok = profiles.Find(reg, reg.ActiveProfileID)
	}
	if !ok {
		active = reg.Profiles[0]
	}

	sharedDir := profiles.SharedDir(dataDir)
	profilesDir := profiles.ProfilesDir(dataDir)
	profileDir := profiles.ProfileDir(dataDir, active.ID)

	p := &AppPaths{
		BaseDir:                baseDir,
		DataDir:                dataDir,
		SharedDir:              sharedDir,
		ProfilesDir:            profilesDir,
		ProfileDir:             profileDir,
		ProfilesRegistryPath:   profiles.RegistryPath(dataDir),
		ProfileID:              active.ID,
		ProfileName:            active.Name,
		BooksDir:               filepath.Join(profileDir, "books"),
		FontsDir:               filepath.Join(sharedDir, "fonts"),
		CoversDir:              filepath.Join(profileDir, "covers"),
		LayersDir:              filepath.Join(sharedDir, "layers"),
		DBPath:                 filepath.Join(profileDir, "library.db"),
		PoBackupsDir:           filepath.Join(profileDir, "po_backups"),
		SyncHubDir:             filepath.Join(profileDir, "sync_hub"),
		DirectSyncDir:          filepath.Join(sharedDir, "directsync"),
		DirectSyncSecretsPath:  filepath.Join(sharedDir, "directsync_secrets.dpapi"),
		SyncProfilePath:        filepath.Join(profileDir, "sync_profile.json"),
		SyncSecretsPath:        filepath.Join(profileDir, "sync_secrets.dpapi"),
		GDriveConfigPath:       filepath.Join(profileDir, "gdrive_config.json"),
		GDriveTokenPath:        filepath.Join(profileDir, "gdrive_token.json"),
		GDrivePublicConfigPath: filepath.Join(profileDir, "gdrive_public_config.json"),
	}

	for _, dir := range []string{
		p.DataDir,
		p.SharedDir,
		p.FontsDir,
		p.LayersDir,
		p.DirectSyncDir,
		p.ProfileDir,
		p.BooksDir,
		p.CoversDir,
		p.PoBackupsDir,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	return p, nil
}
