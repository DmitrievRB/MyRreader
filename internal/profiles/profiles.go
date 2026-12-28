package profiles

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"MyRreader/internal/fsutil"
)

const (
	// DefaultProfileID is the identifier of the initial/migrated profile.
	DefaultProfileID = "default"
	// DefaultProfileName is the display name of the initial/migrated profile.
	DefaultProfileName = "Основной"
	// RegistryVersion is the current schema version of profiles.json.
	RegistryVersion = 1
	// RegistryFileName is the filename of the profile registry inside data/.
	RegistryFileName = "profiles.json"

	maxProfileIDLen = 48
)

var (
	// ErrInvalidProfileID indicates a malformed or unsafe profile identifier.
	ErrInvalidProfileID = errors.New("profiles: invalid profile id")
	// ErrEmptyProfileName indicates an empty display name after trimming.
	ErrEmptyProfileName = errors.New("profiles: profile name cannot be empty")
	// ErrProfileNotFound indicates the requested profile does not exist in the registry.
	ErrProfileNotFound = errors.New("profiles: profile not found")
	// ErrCannotDeleteLast indicates an attempt to delete the only remaining profile.
	ErrCannotDeleteLast = errors.New("profiles: cannot delete the last profile")
	// ErrCannotDeleteActive indicates an attempt to delete the currently active profile.
	ErrCannotDeleteActive = errors.New("profiles: cannot delete the active profile")

	profileIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

	sharedLegacyEntries = []string{
		"fonts",
		"layers",
		"directsync",
	}

	personalLegacyEntries = []string{
		"library.db",
		"library.db-wal",
		"library.db-shm",
		"books",
		"covers",
		"po_backups",
		"sync_hub",
		"sync_profile.json",
		"sync_secrets.dpapi",
		"gdrive_config.json",
		"gdrive_token.json",
		"gdrive_public_config.json",
	}

	profileSubdirs = []string{
		"books",
		"covers",
		"po_backups",
	}
)

// Profile describes a single family/user library profile.
type Profile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color,omitempty"`
	CreatedAtMs int64  `json:"createdAtMs"`
}

// Registry is persisted as data/profiles.json.
type Registry struct {
	Version         int       `json:"version"`
	ActiveProfileID string    `json:"activeProfileId"`
	Profiles        []Profile `json:"profiles"`
}

// RegistryPath returns the path to profiles.json inside dataDir.
func RegistryPath(dataDir string) string {
	return filepath.Join(dataDir, RegistryFileName)
}

// SharedDir returns the path to data/shared/.
func SharedDir(dataDir string) string {
	return filepath.Join(dataDir, "shared")
}

// ProfilesDir returns the path to data/profiles/.
func ProfilesDir(dataDir string) string {
	return filepath.Join(dataDir, "profiles")
}

// ProfileDir returns the path to data/profiles/<profileID>/.
func ProfileDir(dataDir, profileID string) string {
	return filepath.Join(dataDir, "profiles", profileID)
}

// ValidateProfileID verifies that id matches ^[a-z0-9][a-z0-9_-]{0,47}$ and cannot traverse paths.
func ValidateProfileID(id string) error {
	if id == "" || len(id) > maxProfileIDLen {
		return fmt.Errorf("%w: %q", ErrInvalidProfileID, id)
	}
	if strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) {
		return fmt.Errorf("%w: %q", ErrInvalidProfileID, id)
	}
	if !profileIDRe.MatchString(id) {
		return fmt.Errorf("%w: %q", ErrInvalidProfileID, id)
	}
	return nil
}

// ParseProfileFlag extracts --profile=<id> or --profile <id> from CLI arguments.
// Unknown arguments are ignored.
func ParseProfileFlag(args []string) string {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "--profile=") {
			return strings.TrimSpace(strings.TrimPrefix(arg, "--profile="))
		}
		if arg == "--profile" && i+1 < len(args) {
			return strings.TrimSpace(args[i+1])
		}
	}
	return ""
}

// GenerateProfileID builds a unique, valid profile ID derived from name (with Cyrillic transliteration)
// or falls back to a random p_<hex> ID.
func GenerateProfileID(name string, existing []Profile) string {
	used := make(map[string]struct{}, len(existing))
	for _, p := range existing {
		used[p.ID] = struct{}{}
	}

	base := slugify(name)
	if base == "" {
		base = randomFallbackID()
	}
	if len(base) > maxProfileIDLen-4 {
		base = strings.TrimRight(base[:maxProfileIDLen-4], "-_")
	}
	if base == "" || ValidateProfileID(base) != nil {
		base = randomFallbackID()
	}

	if _, exists := used[base]; !exists {
		return base
	}
	for i := 2; i < 1000; i++ {
		candidate := fmt.Sprintf("%s_%d", base, i)
		if _, exists := used[candidate]; !exists && ValidateProfileID(candidate) == nil {
			return candidate
		}
	}
	return randomFallbackID()
}

// EnsureMigrated guarantees that data/profiles.json, data/shared/, and data/profiles/default/ exist.
// If profiles.json is missing and legacy flat files exist inside dataDir, they are moved into
// data/shared/ and data/profiles/default/. Unknown entries (e.g. backups_*, preview_*) are never touched.
// Returns (registry, migrated, error).
func EnsureMigrated(dataDir string) (*Registry, bool, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, false, fmt.Errorf("profiles: mkdir data dir: %w", err)
	}

	regPath := RegistryPath(dataDir)
	if _, err := os.Stat(regPath); err == nil {
		reg, err := Load(dataDir)
		if err != nil {
			return nil, false, err
		}
		if repaired := repairRegistry(reg); repaired {
			if err := Save(dataDir, reg); err != nil {
				return nil, false, err
			}
		}
		if err := ensureBaseDirs(dataDir, reg.ActiveProfileID); err != nil {
			return nil, false, err
		}
		return reg, false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, false, fmt.Errorf("profiles: stat registry: %w", err)
	}

	sharedDir := SharedDir(dataDir)
	defaultDir := ProfileDir(dataDir, DefaultProfileID)
	if err := os.MkdirAll(sharedDir, 0o755); err != nil {
		return nil, false, fmt.Errorf("profiles: mkdir shared dir: %w", err)
	}
	if err := os.MkdirAll(defaultDir, 0o755); err != nil {
		return nil, false, fmt.Errorf("profiles: mkdir default profile dir: %w", err)
	}

	migrated := false
	for _, entry := range sharedLegacyEntries {
		moved, err := moveIfPresent(filepath.Join(dataDir, entry), filepath.Join(sharedDir, entry))
		if err != nil {
			return nil, migrated, fmt.Errorf("profiles: migrate shared %s: %w", entry, err)
		}
		if moved {
			migrated = true
		}
	}
	for _, entry := range personalLegacyEntries {
		moved, err := moveIfPresent(filepath.Join(dataDir, entry), filepath.Join(defaultDir, entry))
		if err != nil {
			return nil, migrated, fmt.Errorf("profiles: migrate personal %s: %w", entry, err)
		}
		if moved {
			migrated = true
		}
	}

	if err := ensureBaseDirs(dataDir, DefaultProfileID); err != nil {
		return nil, migrated, err
	}

	reg := &Registry{
		Version:         RegistryVersion,
		ActiveProfileID: DefaultProfileID,
		Profiles: []Profile{
			{
				ID:          DefaultProfileID,
				Name:        DefaultProfileName,
				CreatedAtMs: time.Now().UnixMilli(),
			},
		},
	}
	if err := Save(dataDir, reg); err != nil {
		return nil, migrated, err
	}
	return reg, migrated, nil
}

// Load reads and parses data/profiles.json.
func Load(dataDir string) (*Registry, error) {
	raw, err := os.ReadFile(RegistryPath(dataDir))
	if err != nil {
		return nil, fmt.Errorf("profiles: read registry: %w", err)
	}
	var reg Registry
	if err := json.Unmarshal(raw, &reg); err != nil {
		return nil, fmt.Errorf("profiles: parse registry: %w", err)
	}
	return &reg, nil
}

// Save atomically writes data/profiles.json.
func Save(dataDir string, reg *Registry) error {
	if reg == nil {
		return errors.New("profiles: nil registry")
	}
	reg.Version = RegistryVersion
	data, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return fmt.Errorf("profiles: marshal registry: %w", err)
	}
	data = append(data, '\n')
	if err := fsutil.WriteFileAtomic(RegistryPath(dataDir), data, 0o644); err != nil {
		return fmt.Errorf("profiles: write registry: %w", err)
	}
	return nil
}

// Find returns the profile with the given ID if present in reg.
func Find(reg *Registry, id string) (Profile, bool) {
	if reg == nil {
		return Profile{}, false
	}
	for _, p := range reg.Profiles {
		if p.ID == id {
			return p, true
		}
	}
	return Profile{}, false
}

// Create adds a new profile to the registry and creates its subdirectories.
func Create(dataDir, name, color string) (Profile, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return Profile{}, ErrEmptyProfileName
	}
	reg, _, err := EnsureMigrated(dataDir)
	if err != nil {
		return Profile{}, err
	}
	p := Profile{
		ID:          GenerateProfileID(trimmed, reg.Profiles),
		Name:        trimmed,
		Color:       strings.TrimSpace(color),
		CreatedAtMs: time.Now().UnixMilli(),
	}
	if err := ensureBaseDirs(dataDir, p.ID); err != nil {
		return Profile{}, err
	}
	reg.Profiles = append(reg.Profiles, p)
	if err := Save(dataDir, reg); err != nil {
		return Profile{}, err
	}
	return p, nil
}

// Rename updates the display name of an existing profile.
func Rename(dataDir, id, newName string) (Profile, error) {
	if err := ValidateProfileID(id); err != nil {
		return Profile{}, err
	}
	trimmed := strings.TrimSpace(newName)
	if trimmed == "" {
		return Profile{}, ErrEmptyProfileName
	}
	reg, _, err := EnsureMigrated(dataDir)
	if err != nil {
		return Profile{}, err
	}
	for i := range reg.Profiles {
		if reg.Profiles[i].ID == id {
			reg.Profiles[i].Name = trimmed
			if err := Save(dataDir, reg); err != nil {
				return Profile{}, err
			}
			return reg.Profiles[i], nil
		}
	}
	return Profile{}, fmt.Errorf("%w: %q", ErrProfileNotFound, id)
}

// SetActive updates ActiveProfileID in profiles.json to an existing profile.
func SetActive(dataDir, id string) error {
	if err := ValidateProfileID(id); err != nil {
		return err
	}
	reg, _, err := EnsureMigrated(dataDir)
	if err != nil {
		return err
	}
	if _, ok := Find(reg, id); !ok {
		return fmt.Errorf("%w: %q", ErrProfileNotFound, id)
	}
	reg.ActiveProfileID = id
	return Save(dataDir, reg)
}

// Delete removes a non-active profile from the registry and deletes its directory.
func Delete(dataDir, id string) error {
	if err := ValidateProfileID(id); err != nil {
		return err
	}
	reg, _, err := EnsureMigrated(dataDir)
	if err != nil {
		return err
	}
	if len(reg.Profiles) <= 1 {
		return ErrCannotDeleteLast
	}
	if reg.ActiveProfileID == id {
		return ErrCannotDeleteActive
	}
	idx := -1
	for i, p := range reg.Profiles {
		if p.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("%w: %q", ErrProfileNotFound, id)
	}

	reg.Profiles = append(reg.Profiles[:idx], reg.Profiles[idx+1:]...)
	if err := Save(dataDir, reg); err != nil {
		return err
	}
	if err := os.RemoveAll(ProfileDir(dataDir, id)); err != nil {
		return fmt.Errorf("profiles: remove profile dir %s: %w", id, err)
	}
	return nil
}

func repairRegistry(reg *Registry) bool {
	changed := false
	if len(reg.Profiles) == 0 {
		reg.Profiles = []Profile{
			{
				ID:          DefaultProfileID,
				Name:        DefaultProfileName,
				CreatedAtMs: time.Now().UnixMilli(),
			},
		}
		changed = true
	}
	if _, ok := Find(reg, reg.ActiveProfileID); !ok || ValidateProfileID(reg.ActiveProfileID) != nil {
		reg.ActiveProfileID = reg.Profiles[0].ID
		changed = true
	}
	return changed
}

func ensureBaseDirs(dataDir, profileID string) error {
	if err := ValidateProfileID(profileID); err != nil {
		return err
	}
	dirs := []string{
		SharedDir(dataDir),
		filepath.Join(SharedDir(dataDir), "fonts"),
		filepath.Join(SharedDir(dataDir), "layers"),
		filepath.Join(SharedDir(dataDir), "directsync"),
		ProfileDir(dataDir, profileID),
	}
	for _, sub := range profileSubdirs {
		dirs = append(dirs, filepath.Join(ProfileDir(dataDir, profileID), sub))
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("profiles: mkdir %s: %w", d, err)
		}
	}
	return nil
}

func moveIfPresent(src, dst string) (bool, error) {
	if _, err := os.Stat(src); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if _, err := os.Stat(dst); err == nil {
		// Destination already exists; do not overwrite.
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false, err
	}
	if err := os.Rename(src, dst); err != nil {
		return false, err
	}
	return true, nil
}

func randomFallbackID() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("p_%d", time.Now().UnixNano()%1000000)
	}
	return "p_" + hex.EncodeToString(b[:])
}

var cyrillicMap = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "yo",
	'ж': "zh", 'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m",
	'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u",
	'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch",
	'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
}

func slugify(name string) string {
	var b strings.Builder
	prevSep := true
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if tr, ok := cyrillicMap[r]; ok {
			b.WriteString(tr)
			if tr != "" {
				prevSep = false
			}
			continue
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevSep = false
			continue
		}
		if unicode.IsSpace(r) || r == '-' || r == '_' {
			if !prevSep && b.Len() > 0 {
				b.WriteByte('_')
				prevSep = true
			}
		}
	}
	return strings.Trim(b.String(), "-_")
}
