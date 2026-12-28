package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"MyRreader/internal/catalog"
	"MyRreader/internal/db"
	"MyRreader/internal/directsync"
	"MyRreader/internal/fsutil"
	"MyRreader/internal/media"
	"MyRreader/internal/models"
	"MyRreader/internal/parser"
	"MyRreader/internal/paths"
	"MyRreader/internal/profiles"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// ShareBookResult describes the outcome of sharing a book to another local profile.
type ShareBookResult struct {
	Book            models.Book `json:"book"`
	AlreadyExists   bool        `json:"alreadyExists"`
	TargetProfileID string      `json:"targetProfileId"`
}

func (a *App) ensureDataDir() (string, error) {
	if a.paths != nil && strings.TrimSpace(a.paths.DataDir) != "" {
		return a.paths.DataDir, nil
	}
	p, err := paths.Resolve()
	if err != nil {
		return "", fmt.Errorf("resolve paths: %w", err)
	}
	a.paths = p
	return p.DataDir, nil
}

// GetProfiles returns all configured user profiles from data/profiles.json.
func (a *App) GetProfiles() ([]profiles.Profile, error) {
	dataDir, err := a.ensureDataDir()
	if err != nil {
		return nil, err
	}
	reg, _, err := profiles.EnsureMigrated(dataDir)
	if err != nil {
		return nil, err
	}
	out := make([]profiles.Profile, len(reg.Profiles))
	copy(out, reg.Profiles)
	return out, nil
}

// GetActiveProfile returns the currently running profile (or the registry active profile).
func (a *App) GetActiveProfile() (profiles.Profile, error) {
	dataDir, err := a.ensureDataDir()
	if err != nil {
		return profiles.Profile{}, err
	}
	reg, _, err := profiles.EnsureMigrated(dataDir)
	if err != nil {
		return profiles.Profile{}, err
	}
	if p, ok := profiles.Find(reg, a.activeProfileID()); ok {
		return p, nil
	}
	if p, ok := profiles.Find(reg, reg.ActiveProfileID); ok {
		return p, nil
	}
	if len(reg.Profiles) == 0 {
		return profiles.Profile{}, profiles.ErrProfileNotFound
	}
	return reg.Profiles[0], nil
}

// CreateProfile validates the name/color, creates a new profile and its directory structure.
func (a *App) CreateProfile(name string, color string) (profiles.Profile, error) {
	dataDir, err := a.ensureDataDir()
	if err != nil {
		return profiles.Profile{}, err
	}
	trimmedColor := strings.TrimSpace(color)
	if containsControlRune(trimmedColor) {
		return profiles.Profile{}, fmt.Errorf("profiles: invalid color")
	}
	created, err := profiles.Create(dataDir, name, trimmedColor)
	if err != nil {
		return profiles.Profile{}, err
	}
	a.emitEvent("profiles:updated")
	return created, nil
}

// RenameProfile validates the ID and new display name and persists the update in data/profiles.json.
func (a *App) RenameProfile(id string, newName string) (profiles.Profile, error) {
	dataDir, err := a.ensureDataDir()
	if err != nil {
		return profiles.Profile{}, err
	}
	id = strings.TrimSpace(id)
	updated, err := profiles.Rename(dataDir, id, newName)
	if err != nil {
		return profiles.Profile{}, err
	}
	if id == a.activeProfileID() && a.paths != nil {
		a.paths.ProfileName = updated.Name
	}
	a.emitEvent("profiles:updated")
	return updated, nil
}

// DeleteProfile deletes an inactive profile and its directory, guarding against removing
// the active or last remaining profile.
func (a *App) DeleteProfile(id string) error {
	dataDir, err := a.ensureDataDir()
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if err := profiles.ValidateProfileID(id); err != nil {
		return err
	}
	reg, _, err := profiles.EnsureMigrated(dataDir)
	if err != nil {
		return err
	}
	if len(reg.Profiles) <= 1 {
		return profiles.ErrCannotDeleteLast
	}
	if id == a.activeProfileID() {
		return profiles.ErrCannotDeleteActive
	}

	a.shareMu.Lock()
	defer a.shareMu.Unlock()

	a.closeDirectProfileHubByID(id)
	if err := profiles.Delete(dataDir, id); err != nil {
		return err
	}
	a.revokeDirectClientsForProfile(id)
	a.emitEvent("profiles:updated")
	return nil
}

// SwitchProfile persists window state, stops background syncs and the LAN server, closes SQLite WAL,
// updates activeProfileId in data/profiles.json, and cleanly relaunches the process with --profile=<id>.
func (a *App) SwitchProfile(id string) error {
	a.switchMu.Lock()
	defer a.switchMu.Unlock()

	dataDir, err := a.ensureDataDir()
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if err := profiles.ValidateProfileID(id); err != nil {
		return err
	}
	reg, _, err := profiles.EnsureMigrated(dataDir)
	if err != nil {
		return err
	}
	if _, ok := profiles.Find(reg, id); !ok {
		return fmt.Errorf("%w: %q", profiles.ErrProfileNotFound, id)
	}

	if id == a.activeProfileID() {
		if reg.ActiveProfileID != id {
			return profiles.SetActive(dataDir, id)
		}
		return nil
	}

	exePath, err := a.resolveExecutablePath()
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	if a.relaunchFunc == nil {
		if _, statErr := os.Stat(exePath); statErr != nil {
			return fmt.Errorf("executable not found %s: %w", exePath, statErr)
		}
	}

	a.saveWindowStateBeforeSwitch()
	a.shutdownResources()

	if err := profiles.SetActive(dataDir, id); err != nil {
		return err
	}

	args := []string{"--profile=" + id}
	if err := a.launchRelaunch(exePath, args); err != nil {
		return fmt.Errorf("relaunch profile %s: %w", id, err)
	}

	a.triggerQuit()
	return nil
}

// ShareBookToProfile safely copies a book file and its cover from the active profile into
// data/profiles/<targetProfileID>/ and imports it into the target profile's SQLite database
// without creating duplicates (by file_hash or file_md5) or modifying the active profile.
func (a *App) ShareBookToProfile(bookID int64, targetProfileID string) (ShareBookResult, error) {
	if a.repo == nil {
		return ShareBookResult{}, fmt.Errorf("database not initialized")
	}
	dataDir, err := a.ensureDataDir()
	if err != nil {
		return ShareBookResult{}, err
	}

	targetProfileID = strings.TrimSpace(targetProfileID)
	if err := profiles.ValidateProfileID(targetProfileID); err != nil {
		return ShareBookResult{}, err
	}
	if targetProfileID == a.activeProfileID() {
		return ShareBookResult{}, fmt.Errorf("cannot share book to the active profile %q", targetProfileID)
	}

	reg, _, err := profiles.EnsureMigrated(dataDir)
	if err != nil {
		return ShareBookResult{}, err
	}
	if _, ok := profiles.Find(reg, targetProfileID); !ok {
		return ShareBookResult{}, fmt.Errorf("%w: %q", profiles.ErrProfileNotFound, targetProfileID)
	}

	srcBook, err := a.repo.GetBookByID(bookID)
	if err != nil {
		return ShareBookResult{}, fmt.Errorf("source book %d: %w", bookID, err)
	}
	if strings.TrimSpace(srcBook.FilePath) == "" {
		return ShareBookResult{}, fmt.Errorf("source book %d has empty file path", bookID)
	}
	if info, statErr := os.Stat(srcBook.FilePath); statErr != nil || info.IsDir() {
		return ShareBookResult{}, fmt.Errorf("source book file missing: %s", srcBook.FilePath)
	}

	hash := strings.TrimSpace(srcBook.FileHash)
	md5sum := strings.TrimSpace(srcBook.FileMD5)
	if hash == "" || md5sum == "" {
		h, m, hErr := parser.FileHashes(srcBook.FilePath)
		if hErr != nil {
			return ShareBookResult{}, fmt.Errorf("hash source book: %w", hErr)
		}
		if hash == "" {
			hash = h
		}
		if md5sum == "" {
			md5sum = m
		}
	}

	a.shareMu.Lock()
	defer a.shareMu.Unlock()

	targetProfileDir := profiles.ProfileDir(dataDir, targetProfileID)
	targetBooksDir := filepath.Join(targetProfileDir, "books")
	targetCoversDir := filepath.Join(targetProfileDir, "covers")
	targetDBPath := filepath.Join(targetProfileDir, "library.db")
	for _, dir := range []string{targetProfileDir, targetBooksDir, targetCoversDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return ShareBookResult{}, fmt.Errorf("mkdir %s: %w", dir, err)
		}
	}

	targetConn, err := db.Open(targetDBPath)
	if err != nil {
		return ShareBookResult{}, fmt.Errorf("open target profile db: %w", err)
	}
	defer func() {
		_, _ = targetConn.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
		_ = targetConn.Close()
	}()
	targetRepo := db.NewRepository(targetConn)

	if existing, err := targetRepo.GetBookByHash(hash); err == nil && existing != nil {
		return ShareBookResult{
			Book:            *existing,
			AlreadyExists:   true,
			TargetProfileID: targetProfileID,
		}, nil
	}
	if existing, err := targetRepo.GetBookByMD5(md5sum); err == nil && existing != nil {
		return ShareBookResult{
			Book:            *existing,
			AlreadyExists:   true,
			TargetProfileID: targetProfileID,
		}, nil
	}

	origName := strings.TrimSpace(srcBook.Filename)
	if origName == "" {
		origName = filepath.Base(srcBook.FilePath)
	}
	destBookPath := uniqueDestPath(targetBooksDir, origName)
	if err := fsutil.CopyFileAtomic(srcBook.FilePath, destBookPath); err != nil {
		return ShareBookResult{}, fmt.Errorf("copy book to target profile: %w", err)
	}
	cleanupFiles := true
	var destCoverPath string
	defer func() {
		if cleanupFiles {
			_ = os.Remove(destBookPath)
			if destCoverPath != "" {
				_ = os.Remove(destCoverPath)
			}
		}
	}()

	targetCoverURL, copiedCoverPath := a.copyBookCoverToProfile(srcBook.CoverURL, destBookPath, hash, targetCoversDir)
	destCoverPath = copiedCoverPath

	targetBook := &models.Book{
		Title:             srcBook.Title,
		Author:            srcBook.Author,
		Series:            srcBook.Series,
		SeriesIndex:       srcBook.SeriesIndex,
		Format:            srcBook.Format,
		FilePath:          destBookPath,
		FileHash:          hash,
		FileMD5:           md5sum,
		CoverURL:          targetCoverURL,
		Filename:          origName,
		CatalogTitle:      srcBook.CatalogTitle,
		CatalogGenres:     append([]string{}, srcBook.CatalogGenres...),
		SequenceName:      srcBook.SequenceName,
		SequenceNum:       srcBook.SequenceNum,
		CatalogSequence:   srcBook.CatalogSequence,
		DescriptionRu:     srcBook.DescriptionRu,
		TagsRu:            append([]string{}, srcBook.TagsRu...),
		SettingToneRu:     append([]string{}, srcBook.SettingToneRu...),
		CodeCheck:         srcBook.CodeCheck,
		Sverka:            srcBook.Sverka,
		IsMetaNormalized:  srcBook.IsMetaNormalized,
		IsCatalogEnriched: srcBook.IsCatalogEnriched,
	}

	if err := targetRepo.InsertBook(targetBook); err != nil {
		return ShareBookResult{}, fmt.Errorf("insert book into target profile: %w", err)
	}
	cleanupFiles = false

	_, _ = catalog.UpsertBook(targetBooksDir, catalog.CatalogBook{
		FilePath:          destBookPath,
		FileName:          origName,
		Authors:           targetBook.Author,
		OriginalTitle:     targetBook.Title,
		CatalogTitle:      targetBook.CatalogTitle,
		CatalogGenres:     append([]string{}, targetBook.CatalogGenres...),
		SequenceName:      targetBook.SequenceName,
		SequenceNum:       targetBook.SequenceNum,
		CatalogSequence:   targetBook.CatalogSequence,
		DescriptionRu:     targetBook.DescriptionRu,
		TagsRu:            append([]string{}, targetBook.TagsRu...),
		SettingToneRu:     append([]string{}, targetBook.SettingToneRu...),
		CodeCheck:         targetBook.CodeCheck,
		Sverka:            targetBook.Sverka,
		IsMetaNormalized:  targetBook.IsMetaNormalized,
		IsCatalogEnriched: targetBook.IsCatalogEnriched,
	})
	_, _ = targetRepo.RelinkOrphanQuotesAndAnchors()
	_, _ = targetRepo.RelinkOrphanBookLayers()

	return ShareBookResult{
		Book:            *targetBook,
		AlreadyExists:   false,
		TargetProfileID: targetProfileID,
	}, nil
}

func (a *App) copyBookCoverToProfile(srcCoverURL, destBookPath, hash, targetCoversDir string) (string, string) {
	hashPrefix := hash
	if len(hashPrefix) > 12 {
		hashPrefix = hashPrefix[:12]
	}

	if strings.HasPrefix(srcCoverURL, "/covers/") && a.paths != nil && a.paths.CoversDir != "" {
		coverBase := filepath.Base(strings.TrimPrefix(srcCoverURL, "/covers/"))
		if coverBase != "" && coverBase != "." && coverBase != ".." {
			srcCoverPath := filepath.Join(a.paths.CoversDir, coverBase)
			if info, err := os.Stat(srcCoverPath); err == nil && !info.IsDir() {
				ext := filepath.Ext(coverBase)
				if ext == "" {
					ext = ".jpg"
				}
				targetCoverName := fmt.Sprintf("%s_%d%s", hashPrefix, time.Now().UnixMilli(), ext)
				destCoverPath := filepath.Join(targetCoversDir, targetCoverName)
				if err := fsutil.CopyFileAtomic(srcCoverPath, destCoverPath); err == nil {
					return "/covers/" + targetCoverName, destCoverPath
				}
			}
		}
	}

	if strings.TrimSpace(srcCoverURL) == "" {
		return "", ""
	}
	parsed, err := parser.ParseBook(destBookPath)
	if err != nil || len(parsed.CoverBytes) == 0 {
		return "", ""
	}
	coverBytes, coverExt := media.ResizeCoverJPEG(parsed.CoverBytes, parsed.CoverExt, media.DefaultCoverMaxWidth)
	if len(coverBytes) == 0 {
		return "", ""
	}
	targetCoverName := fmt.Sprintf("%s_%d%s", hashPrefix, time.Now().UnixMilli(), coverExt)
	destCoverPath := filepath.Join(targetCoversDir, targetCoverName)
	if err := fsutil.WriteFileAtomic(destCoverPath, coverBytes, 0o644); err != nil {
		return "", ""
	}
	return "/covers/" + targetCoverName, destCoverPath
}

func (a *App) closeDirectProfileHubByID(profileID string) {
	a.directMu.Lock()
	var targetHub *directsync.HubCoordinator
	activeHub := a.directHub
	if a.directProfileHubs != nil {
		if target, ok := a.directProfileHubs[profileID]; ok && target != nil {
			targetHub = target.Hub
			delete(a.directProfileHubs, profileID)
		}
	}
	a.directMu.Unlock()

	if targetHub != nil && targetHub != activeHub {
		targetHub.Close()
	}
}

func (a *App) revokeDirectClientsForProfile(profileID string) {
	if a.directPairing == nil {
		return
	}
	for _, client := range a.directPairing.ListClientsForProfile(profileID) {
		_ = a.directPairing.RevokeForProfile(profileID, client.DeviceID)
	}
}

func (a *App) resolveExecutablePath() (string, error) {
	if a.executablePathFunc != nil {
		return a.executablePathFunc()
	}
	return os.Executable()
}

func (a *App) saveWindowStateBeforeSwitch() {
	if a.saveWinStateFunc != nil {
		a.saveWinStateFunc()
		return
	}
	if a.ctx != nil {
		a.captureAndSaveWindowState(a.ctx)
	}
}

func (a *App) launchRelaunch(exePath string, args []string) error {
	if a.relaunchFunc != nil {
		return a.relaunchFunc(exePath, args)
	}
	cmd := exec.Command(exePath, args...)
	cmd.Dir = filepath.Dir(exePath)
	return cmd.Start()
}

func (a *App) triggerQuit() {
	if a.quitFunc != nil {
		a.quitFunc()
		return
	}
	if a.ctx != nil {
		wailsruntime.Quit(a.ctx)
	}
}

func containsControlRune(s string) bool {
	for _, r := range s {
		if r < 0x20 {
			return true
		}
	}
	return false
}
