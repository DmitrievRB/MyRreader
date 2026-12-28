package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"MyRreader/internal/gdrive"
	"MyRreader/internal/models"
	syncpkg "MyRreader/internal/sync"
	"MyRreader/internal/yandex"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// SyncProfileView is the UI-safe projection of data/sync_profile.json and active transport state.
type SyncProfileView struct {
	ActiveTransport      string                 `json:"activeTransport"`
	DisplayName          string                 `json:"displayName"`
	Connected            bool                   `json:"connected"`
	NeedsReconnect       bool                   `json:"needsReconnect"`
	AccountLabel         string                 `json:"accountLabel"`
	RootPath             string                 `json:"rootPath"`
	SyncMetadata         bool                   `json:"syncMetadata"`
	SyncBookFiles        bool                   `json:"syncBookFiles"`
	LastSyncAt           int64                  `json:"lastSyncAt"`
	DeviceID             string                 `json:"deviceId"`
	HasYandexClientID          bool                   `json:"hasYandexClientId"`
	HasGDriveCredentials       bool                   `json:"hasGDriveCredentials"`
	GDriveReady                bool                   `json:"gdriveReady"`
	HasGDrivePublicCredentials bool                   `json:"hasGDrivePublicCredentials"`
	GDrivePublicReady          bool                   `json:"gdrivePublicReady"`
	GDriveLegacyConnected      bool                   `json:"gdriveLegacyConnected"`
	PairedDevices              []syncpkg.PairedDevice `json:"pairedDevices,omitempty"`
	DirectLanEnabled     bool                   `json:"directLanEnabled"`
	DirectServerRunning  bool                   `json:"directServerRunning"`
	DirectHubHasData     bool                   `json:"directHubHasData"`
	LastError            string                 `json:"lastError,omitempty"`
}

// DirectSyncStatusView exposes direct LAN pairing & hub status to the Wails UI (without secrets).
type DirectSyncStatusView struct {
	Running       bool                   `json:"running"`
	LanEnabled    bool                   `json:"lanEnabled"`
	IP            string                 `json:"ip"`
	Port          int                    `json:"port"`
	DeviceID      string                 `json:"deviceId"`
	DeviceName    string                 `json:"deviceName"`
	Code          string                 `json:"code,omitempty"`
	SAS           string                 `json:"sas,omitempty"`
	QRDataURL     string                 `json:"qrDataUrl,omitempty"`
	ExpiresAtMs   int64                  `json:"expiresAtMs,omitempty"`
	PairedDevices []syncpkg.PairedDevice `json:"pairedDevices"`
	HubHasData    bool                   `json:"hubHasData"`
	Error         string                 `json:"error,omitempty"`
}

// YandexAuthorizeInfo holds a generated PKCE pair and Yandex authorization URL for manual code entry.
type YandexAuthorizeInfo struct {
	AuthorizeURL string `json:"authorizeUrl"`
	Verifier     string `json:"verifier"`
}

func (a *App) requireGDrive() (*gdrive.Manager, error) {
	a.initGDrive()
	if a.gdrive == nil {
		return nil, fmt.Errorf("менеджер Google Drive не инициализирован")
	}
	return a.gdrive, nil
}

// GetGDriveStatus returns the current Google Drive connection status and saved folder configuration.
func (a *App) GetGDriveStatus() (gdrive.SyncStatus, error) {
	mgr, err := a.requireGDrive()
	if err != nil {
		return gdrive.SyncStatus{}, err
	}
	return mgr.Status(), nil
}

// VerifyGDriveConnection refreshes account info and validates the stored OAuth token.
func (a *App) VerifyGDriveConnection() (gdrive.SyncStatus, error) {
	mgr, err := a.requireGDrive()
	if err != nil {
		return gdrive.SyncStatus{}, err
	}
	ctx, cancel := context.WithTimeout(a.opCtx(), 20*time.Second)
	defer cancel()
	_, _, verifyErr := mgr.RefreshAccountInfo(ctx)
	status := mgr.Status()
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "gdrive:status-changed", status)
	}
	return status, verifyErr
}

// SaveGDriveCredentials saves Google OAuth Desktop Client ID and Client Secret in data/.
func (a *App) SaveGDriveCredentials(clientID string, clientSecret string) (gdrive.SyncStatus, error) {
	mgr, err := a.requireGDrive()
	if err != nil {
		return gdrive.SyncStatus{}, err
	}
	status, err := mgr.SaveCredentials(clientID, clientSecret)
	if a.ctx != nil && err == nil {
		wailsruntime.EventsEmit(a.ctx, "gdrive:status-changed", status)
	}
	return status, err
}

// ImportGDriveCredentialsDialog opens a file picker for Google Cloud client_secret_*.json.
func (a *App) ImportGDriveCredentialsDialog() (gdrive.SyncStatus, error) {
	mgr, err := a.requireGDrive()
	if err != nil {
		return gdrive.SyncStatus{}, err
	}
	selected, err := wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Выберите JSON-файл OAuth-клиента (Desktop app)",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Google OAuth JSON (*.json)", Pattern: "*.json"},
		},
	})
	if err != nil || selected == "" {
		return mgr.Status(), err
	}
	status, impErr := mgr.ImportCredentialsFile(selected)
	if a.ctx != nil && impErr == nil {
		wailsruntime.EventsEmit(a.ctx, "gdrive:status-changed", status)
	}
	return status, impErr
}

// AutoImportGDriveCredentials scans Downloads, Desktop, and data/ for a Google OAuth Desktop JSON.
func (a *App) AutoImportGDriveCredentials() (*gdrive.AutoImportResult, error) {
	mgr, err := a.requireGDrive()
	if err != nil {
		return nil, err
	}
	var dirs []string
	if home, hErr := os.UserHomeDir(); hErr == nil && home != "" {
		dirs = append(dirs,
			filepath.Join(home, "Downloads"),
			filepath.Join(home, "Desktop"),
		)
	}
	if a.paths != nil {
		if a.paths.ProfileDir != "" {
			dirs = append(dirs, a.paths.ProfileDir)
		}
		if a.paths.DataDir != "" {
			dirs = append(dirs, a.paths.DataDir)
		}
	}
	res, scanErr := mgr.AutoImportCredentialsFromDirs(dirs)
	if scanErr == nil && res != nil && res.Found && a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "gdrive:status-changed", res.Status)
	}
	return res, scanErr
}

// ConnectGoogleDrive starts loopback 127.0.0.1 OAuth 2.0 login in the default browser.
func (a *App) ConnectGoogleDrive() (gdrive.SyncStatus, error) {
	mgr, err := a.requireGDrive()
	if err != nil {
		return gdrive.SyncStatus{}, err
	}
	status, authErr := mgr.Connect(a.opCtx())
	if authErr == nil {
		_ = a.syncProfileAfterGDriveChange()
	}
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "gdrive:status-changed", status)
	}
	return status, authErr
}

// ReconnectGoogleDrive forces consent & account chooser to obtain a fresh refresh token.
func (a *App) ReconnectGoogleDrive() (gdrive.SyncStatus, error) {
	mgr, err := a.requireGDrive()
	if err != nil {
		return gdrive.SyncStatus{}, err
	}
	status, authErr := mgr.Reconnect(a.opCtx())
	if authErr == nil {
		_ = a.syncProfileAfterGDriveChange()
	}
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "gdrive:status-changed", status)
	}
	return status, authErr
}

// CancelGoogleDriveAuth cancels any pending OAuth browser login flow.
func (a *App) CancelGoogleDriveAuth() {
	if a.gdrive != nil {
		a.gdrive.CancelAuth()
	}
}

func (a *App) requireGDrivePublic() (*gdrive.Manager, error) {
	a.initGDrivePublic()
	if a.gdrivePublic == nil {
		return nil, fmt.Errorf("менеджер Google Drive (drive.file) не инициализирован")
	}
	return a.gdrivePublic, nil
}

// GetGDrivePublicStatus returns status of the public drive.file Google Drive connection.
func (a *App) GetGDrivePublicStatus() (gdrive.SyncStatus, error) {
	mgr, err := a.requireGDrivePublic()
	if err != nil {
		return gdrive.SyncStatus{}, err
	}
	return mgr.Status(), nil
}

// ConnectGoogleDrivePublic starts loopback OAuth 2.0 login with the non-sensitive drive.file scope.
func (a *App) ConnectGoogleDrivePublic() (gdrive.SyncStatus, error) {
	mgr, err := a.requireGDrivePublic()
	if err != nil {
		return gdrive.SyncStatus{}, err
	}
	status, authErr := mgr.Connect(a.opCtx())
	if authErr == nil {
		ctx, cancel := context.WithTimeout(a.opCtx(), 25*time.Second)
		_, _ = mgr.EnsureAppRootBooksFolder(ctx)
		cancel()
		status = mgr.Status()
		_ = a.syncProfileAfterGDrivePublicChange()
	}
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "gdrive-public:status-changed", status)
	}
	return status, authErr
}

// ReconnectGoogleDrivePublic forces account chooser/consent for the public drive.file client.
func (a *App) ReconnectGoogleDrivePublic() (gdrive.SyncStatus, error) {
	mgr, err := a.requireGDrivePublic()
	if err != nil {
		return gdrive.SyncStatus{}, err
	}
	status, authErr := mgr.Reconnect(a.opCtx())
	if authErr == nil {
		ctx, cancel := context.WithTimeout(a.opCtx(), 25*time.Second)
		_, _ = mgr.EnsureAppRootBooksFolder(ctx)
		cancel()
		status = mgr.Status()
		_ = a.syncProfileAfterGDrivePublicChange()
	}
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "gdrive-public:status-changed", status)
	}
	return status, authErr
}

// CancelGoogleDrivePublicAuth cancels any pending public Google Drive OAuth login flow.
func (a *App) CancelGoogleDrivePublicAuth() {
	if a.gdrivePublic != nil {
		a.gdrivePublic.CancelAuth()
	}
}

// DisconnectGoogleDrivePublic revokes and clears the public drive.file token (without touching gdrive_legacy).
func (a *App) DisconnectGoogleDrivePublic() (gdrive.SyncStatus, error) {
	mgr, err := a.requireGDrivePublic()
	if err != nil {
		return gdrive.SyncStatus{}, err
	}
	status, discErr := mgr.Disconnect(a.opCtx())
	a.emitSyncProfileChanged()
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "gdrive-public:status-changed", status)
	}
	return status, discErr
}

// MigrateGDriveLegacyToPublic explicitly switches the active transport from gdrive_legacy to public gdrive.
// It creates MyReader/Books in the app's drive.file space and NEVER deletes or modifies the legacy folder,
// legacy config/token files, or remote_state entries for gdrive_legacy.
func (a *App) MigrateGDriveLegacyToPublic() (SyncProfileView, error) {
	mgr, err := a.requireGDrivePublic()
	if err != nil {
		return SyncProfileView{}, err
	}
	if !mgr.Status().Connected {
		return SyncProfileView{}, gdrive.ErrNotConnected
	}
	ctx, cancel := context.WithTimeout(a.opCtx(), 30*time.Second)
	defer cancel()
	books, err := mgr.EnsureAppRootBooksFolder(ctx)
	if err != nil {
		return SyncProfileView{}, err
	}
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil {
		return SyncProfileView{}, err
	}
	p.ActiveTransport = syncpkg.TransportGDrive
	p.RootPath = strings.TrimSpace(books.ID)
	if err := a.saveAndApplySyncProfile(p); err != nil {
		return SyncProfileView{}, err
	}
	return a.buildSyncProfileView(p), nil
}

// DisconnectGoogleDrive revokes and deletes the locally stored Google Drive token.
func (a *App) DisconnectGoogleDrive() (gdrive.SyncStatus, error) {
	mgr, err := a.requireGDrive()
	if err != nil {
		return gdrive.SyncStatus{}, err
	}
	status, discErr := mgr.Disconnect(a.opCtx())
	a.emitSyncProfileChanged()
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "gdrive:status-changed", status)
	}
	return status, discErr
}

// BrowseGDriveFolder lists subfolders and files in folderID (or "root" when empty).
func (a *App) BrowseGDriveFolder(folderID string) (*gdrive.FolderListing, error) {
	mgr, err := a.requireGDrive()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.opCtx(), 30*time.Second)
	defer cancel()
	return mgr.BrowseFolder(ctx, folderID)
}

// CreateGDriveFolder creates a subfolder inside parentID (or "root" when empty).
func (a *App) CreateGDriveFolder(parentID string, name string) (*gdrive.DriveFile, error) {
	mgr, err := a.requireGDrive()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.opCtx(), 30*time.Second)
	defer cancel()
	return mgr.CreateFolder(ctx, parentID, name)
}

// DiscoverGDriveFolders searches Google Drive for Books folders.
func (a *App) DiscoverGDriveFolders() (*gdrive.DiscoveryResult, error) {
	mgr, err := a.requireGDrive()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.opCtx(), 45*time.Second)
	defer cancel()
	return mgr.DiscoverFolders(ctx)
}

// SetGDriveFolders persists the selected Books Google Drive folder.
func (a *App) SetGDriveFolders(booksID, booksName, booksPath string) (gdrive.SyncStatus, error) {
	mgr, err := a.requireGDrive()
	if err != nil {
		return gdrive.SyncStatus{}, err
	}
	status, err := mgr.SetFolders(booksID, booksName, booksPath)
	if err == nil {
		_ = a.syncProfileAfterGDriveChange()
	}
	if a.ctx != nil && err == nil {
		wailsruntime.EventsEmit(a.ctx, "gdrive:status-changed", status)
	}
	return status, err
}

// PreviewGDriveFolderMatches lists files in folderID and matches them against local SQLite books
// using drive_file_id, file_md5, and filename.
func (a *App) PreviewGDriveFolderMatches(folderID string) ([]gdrive.BookMatch, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	mgr, err := a.requireGDrive()
	if err != nil {
		return nil, err
	}
	targetFolder := strings.TrimSpace(folderID)
	if targetFolder == "" {
		targetFolder = mgr.Status().BooksFolderID
	}
	if targetFolder == "" {
		return nil, fmt.Errorf("не выбрана папка с книгами на Google Диске")
	}

	ctx, cancel := context.WithTimeout(a.opCtx(), 30*time.Second)
	defer cancel()

	remoteFiles, err := mgr.ListChildren(ctx, targetFolder, false)
	if err != nil {
		return nil, err
	}
	localBooks, err := a.repo.ListBooks()
	if err != nil {
		return nil, err
	}
	return gdrive.ReconcileBooks(localBooks, remoteFiles), nil
}

// LinkGDriveFolderMatches persists drive_file_id links for unambiguous MD5/filename matches.
func (a *App) LinkGDriveFolderMatches(folderID string) ([]gdrive.BookMatch, error) {
	matches, err := a.PreviewGDriveFolderMatches(folderID)
	if err != nil {
		return nil, err
	}
	for _, m := range matches {
		if m.LocalBookID == 0 || m.RemoteFile == nil || !m.NeedsLink {
			continue
		}
		if m.MatchedBy == gdrive.MatchByMD5 || m.MatchedBy == gdrive.MatchByFilename {
			if err := a.repo.UpdateBookDriveFileID(m.LocalBookID, m.RemoteFile.ID); err != nil {
				return nil, err
			}
		}
	}
	return a.PreviewGDriveFolderMatches(folderID)
}

func (a *App) requireSync() (*syncpkg.Engine, error) {
	if a.sync == nil {
		a.initSync()
	}
	if a.sync == nil {
		return nil, fmt.Errorf("движок синхронизации не инициализирован")
	}
	return a.sync, nil
}

// SyncNow executes the full two-phase synchronization (books first, then .po positions)
// without a global 3-minute timeout; individual network operations enforce per-request deadlines.
func (a *App) SyncNow() (*models.SyncSummary, error) {
	eng, err := a.requireSync()
	if err != nil {
		return nil, err
	}
	a.syncMu.Lock()
	if a.syncCancel != nil {
		a.syncMu.Unlock()
		return nil, fmt.Errorf("синхронизация уже выполняется")
	}
	ctx, cancel := context.WithCancel(a.opCtx())
	a.syncCancel = cancel
	a.syncWG.Add(1)
	a.syncMu.Unlock()

	defer func() {
		cancel()
		a.syncMu.Lock()
		a.syncCancel = nil
		a.syncMu.Unlock()
		a.syncWG.Done()
	}()

	sum, sErr := eng.SyncAll(ctx, "manual")
	if sErr == nil && sum != nil && sum.FinishedAtMs > 0 {
		a.touchProfileLastSync(sum.FinishedAtMs)
	}
	return sum, sErr
}

// CancelSyncNow cancels an in-progress full synchronization (preserving already downloaded books).
func (a *App) CancelSyncNow() {
	a.syncMu.Lock()
	cancel := a.syncCancel
	a.syncMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// SyncBookPosition checks Google Drive for a newer .po position for a single book.
func (a *App) SyncBookPosition(bookID int64) (*models.Book, error) {
	eng, err := a.requireSync()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.opCtx(), 10*time.Second)
	defer cancel()
	_, book, sErr := eng.SyncBookOnOpen(ctx, bookID)
	return book, sErr
}

// NotifyBookClosed pushes the closed book's position to .po (or queues it offline).
func (a *App) NotifyBookClosed(bookID int64) error {
	a.cancelOpenBookSync()
	eng, err := a.requireSync()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.opCtx(), 20*time.Second)
	defer cancel()
	return eng.SyncBookOnClose(ctx, bookID)
}

// SyncQuotesNow performs a silent event-driven sync of quotes, bookmarks, and tags via Books/.myreader_quotes/.
func (a *App) SyncQuotesNow() (*models.SyncSummary, error) {
	eng, err := a.requireSync()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.opCtx(), 45*time.Second)
	defer cancel()
	pulled, pushed, errs := eng.SyncQuotes(ctx)
	rem := 0
	if a.repo != nil {
		if qq, qErr := a.repo.ListQuoteSyncQueue(); qErr == nil {
			rem = len(qq)
		}
	}
	return &models.SyncSummary{
		QuotesPulled:   pulled,
		QuotesPushed:   pushed,
		QueueRemaining: rem,
		Errors:         errs,
		FinishedAtMs:   time.Now().UnixMilli(),
	}, nil
}

func (a *App) startQuotesSyncLoop(parent context.Context) {
	a.bgMu.Lock()
	if a.bgCancel != nil {
		a.bgCancel()
	}
	bgCtx, cancel := context.WithCancel(parent)
	a.bgCancel = cancel
	a.bgWG.Add(1)
	a.bgMu.Unlock()

	go func() {
		defer a.bgWG.Done()
		ticker := time.NewTicker(3 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-bgCtx.Done():
				return
			case <-ticker.C:
				if a.repo == nil {
					continue
				}
				eng, err := a.requireSync()
				if err != nil || eng == nil || !eng.IsReady() {
					continue
				}
				opCtx, opCancel := context.WithTimeout(bgCtx, 30*time.Second)
				_, _, _, _ = eng.TrySyncQuotes(opCtx)
				opCancel()
			}
		}
	}()
}

// DownloadCloudBook downloads a cloud-only book into data/books/, imports it, and applies its .po position.
func (a *App) DownloadCloudBook(driveFileID string) (*models.Book, error) {
	eng, err := a.requireSync()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(a.opCtx(), 2*time.Minute)
	defer cancel()
	return eng.DownloadRemoteBook(ctx, driveFileID)
}

// UploadBookToCloud uploads a local book to the configured Google Drive Books folder.
func (a *App) UploadBookToCloud(bookID int64) error {
	eng, err := a.requireSync()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(a.opCtx(), 2*time.Minute)
	defer cancel()
	return eng.UploadLocalBook(ctx, bookID)
}

// GetRemoteBooks returns cloud-only books cached from the last library sync.
func (a *App) GetRemoteBooks() ([]models.RemoteBook, error) {
	if a.repo == nil {
		return []models.RemoteBook{}, nil
	}
	return a.repo.ListRemoteBooks()
}

// GetSyncEvents returns the latest limit sync log entries (defaults to 20).
func (a *App) GetSyncEvents(limit int) ([]models.SyncEvent, error) {
	if a.repo == nil {
		return []models.SyncEvent{}, nil
	}
	return a.repo.ListSyncEvents(limit)
}

// GetSyncQueue returns pending offline sync tasks.
func (a *App) GetSyncQueue() ([]models.SyncQueueItem, error) {
	if a.repo == nil {
		return []models.SyncQueueItem{}, nil
	}
	return a.repo.ListSyncQueue()
}

// GetSyncPreferences loads automatic sync and download preferences.
func (a *App) GetSyncPreferences() (models.SyncPreferences, error) {
	if a.repo == nil {
		return models.DefaultSyncPreferences(), nil
	}
	return a.repo.GetSyncPreferences()
}

// SaveSyncPreferences persists automatic sync and download preferences.
func (a *App) SaveSyncPreferences(prefs models.SyncPreferences) (models.SyncPreferences, error) {
	if a.repo == nil {
		return models.DefaultSyncPreferences(), fmt.Errorf("database not initialized")
	}
	if err := a.repo.SaveSyncPreferences(prefs); err != nil {
		return prefs, err
	}
	return a.repo.GetSyncPreferences()
}

// RestoreReadingHistory rolls back a book's reading position to a saved checkpoint.
func (a *App) RestoreReadingHistory(bookID int64, historyID int64) (*models.Book, error) {
	if a.repo == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	return a.repo.RestoreReadingHistory(bookID, historyID)
}

func (a *App) requireYandexAuth() (*yandex.AuthManager, error) {
	a.initYandex()
	if a.yandexAuth == nil {
		return nil, fmt.Errorf("менеджер Яндекс Диска не инициализирован")
	}
	return a.yandexAuth, nil
}

// GetYandexStatus returns the current Yandex Disk OAuth status without leaking secrets.
func (a *App) GetYandexStatus() (yandex.AuthStatus, error) {
	mgr, err := a.requireYandexAuth()
	if err != nil {
		return yandex.AuthStatus{}, err
	}
	return mgr.Status(), nil
}

// StartYandexDeviceAuth begins Yandex OAuth Device Code Flow and opens verification_url in the browser.
func (a *App) StartYandexDeviceAuth() (*yandex.DeviceCodeResponse, error) {
	mgr, err := a.requireYandexAuth()
	if err != nil {
		return nil, err
	}
	resp, err := mgr.StartDeviceAuth(a.opCtx(), "", "MyReader Desktop")
	if err != nil {
		return nil, err
	}
	if a.ctx != nil && strings.TrimSpace(resp.VerificationURL) != "" {
		wailsruntime.BrowserOpenURL(a.ctx, resp.VerificationURL)
	}
	return resp, nil
}

// CompleteYandexCodeAuth exchanges a manual verification_code (with optional PKCE verifier) for tokens.
func (a *App) CompleteYandexCodeAuth(code string, verifier string) (yandex.AuthStatus, error) {
	mgr, err := a.requireYandexAuth()
	if err != nil {
		return yandex.AuthStatus{}, err
	}
	if _, err := mgr.ExchangeCode(a.opCtx(), code, verifier); err != nil {
		return mgr.Status(), err
	}
	return mgr.Status(), nil
}

// DisconnectYandex removes stored Yandex Disk OAuth credentials from DPAPI storage.
func (a *App) DisconnectYandex() (yandex.AuthStatus, error) {
	a.CancelYandexAuth()
	mgr, err := a.requireYandexAuth()
	if err != nil {
		return yandex.AuthStatus{}, err
	}
	if err := mgr.Disconnect(); err != nil {
		return mgr.Status(), err
	}
	a.emitSyncProfileChanged()
	return mgr.Status(), nil
}

// PollYandexDeviceAuth polls Yandex OAuth until authorization succeeds, fails, or is cancelled.
func (a *App) PollYandexDeviceAuth(deviceCode string, intervalSec int) (yandex.AuthStatus, error) {
	mgr, err := a.requireYandexAuth()
	if err != nil {
		return yandex.AuthStatus{}, err
	}
	a.CancelYandexAuth()
	ctx, cancel := context.WithTimeout(a.opCtx(), 10*time.Minute)
	a.yandexAuthMu.Lock()
	a.yandexAuthCancel = cancel
	a.yandexAuthMu.Unlock()
	defer func() {
		cancel()
		a.yandexAuthMu.Lock()
		a.yandexAuthCancel = nil
		a.yandexAuthMu.Unlock()
	}()

	interval := time.Duration(intervalSec) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if _, err := mgr.PollDeviceToken(ctx, deviceCode, interval); err != nil {
		return mgr.Status(), err
	}
	a.emitSyncProfileChanged()
	return mgr.Status(), nil
}

// CancelYandexAuth aborts any pending Yandex Device Code polling loop.
func (a *App) CancelYandexAuth() {
	a.yandexAuthMu.Lock()
	cancel := a.yandexAuthCancel
	a.yandexAuthCancel = nil
	a.yandexAuthMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) requireYandexWebDAV() (*yandex.WebDAVCredentialStore, error) {
	a.initYandex()
	if a.yandexWebDAV == nil {
		return nil, fmt.Errorf("хранилище учётных данных Яндекс Диска не инициализировано")
	}
	return a.yandexWebDAV, nil
}

// ConnectYandexWebDAV encrypts login + app password via DPAPI and activates yandex_webdav transport.
func (a *App) ConnectYandexWebDAV(login string, appPassword string) (SyncProfileView, error) {
	store, err := a.requireYandexWebDAV()
	if err != nil {
		return SyncProfileView{}, err
	}
	a.CancelYandexAuth()
	a.CancelSyncNow()
	if _, err := store.SaveCredentials(login, appPassword); err != nil {
		return SyncProfileView{}, err
	}
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil {
		return SyncProfileView{}, err
	}
	p.ActiveTransport = syncpkg.TransportYandexWebDAV
	p.RootPath = ""
	if err := a.saveAndApplySyncProfile(p); err != nil {
		return SyncProfileView{}, err
	}
	return a.buildSyncProfileView(p), nil
}

// GetYandexAuthorizeURL opens and returns the fallback Yandex verification_code authorization URL with PKCE.
func (a *App) GetYandexAuthorizeURL() (YandexAuthorizeInfo, error) {
	mgr, err := a.requireYandexAuth()
	if err != nil {
		return YandexAuthorizeInfo{}, err
	}
	pkce, err := yandex.GeneratePKCE()
	if err != nil {
		return YandexAuthorizeInfo{}, err
	}
	authURL, err := mgr.AuthorizeURL(pkce.Challenge, "")
	if err != nil {
		return YandexAuthorizeInfo{}, err
	}
	if a.ctx != nil && strings.TrimSpace(authURL) != "" {
		wailsruntime.BrowserOpenURL(a.ctx, authURL)
	}
	return YandexAuthorizeInfo{
		AuthorizeURL: authURL,
		Verifier:     pkce.Verifier,
	}, nil
}

// GetSyncProfile returns the current synchronization profile and active transport connection status.
func (a *App) GetSyncProfile() (SyncProfileView, error) {
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil {
		return SyncProfileView{}, err
	}
	return a.buildSyncProfileView(p), nil
}

// SelectSyncTransport switches the active sync transport without touching local books or previous remote files.
func (a *App) SelectSyncTransport(transportID string, rootPath string) (SyncProfileView, error) {
	tid := strings.TrimSpace(transportID)
	switch tid {
	case "", syncpkg.TransportYandex, syncpkg.TransportYandexWebDAV, syncpkg.TransportGDrive, syncpkg.TransportGDriveLegacy, syncpkg.TransportFolder, syncpkg.TransportDirect:
	default:
		return SyncProfileView{}, fmt.Errorf("неподдерживаемый способ синхронизации: %s", tid)
	}

	p, err := a.loadOrMigrateSyncProfile()
	if err != nil {
		return SyncProfileView{}, err
	}
	if p.ActiveTransport == syncpkg.TransportDirect && tid != syncpkg.TransportDirect {
		if p.TransportParams != nil {
			p.TransportParams["lanEnabled"] = "false"
		}
		if !a.otherProfileNeedsDirectServer(a.activeProfileID()) {
			a.stopDirectServer()
		}
	}
	p.ActiveTransport = tid
	switch tid {
	case syncpkg.TransportFolder:
		cleaned := strings.TrimSpace(rootPath)
		if cleaned != "" {
			if abs, absErr := filepath.Abs(cleaned); absErr == nil {
				cleaned = abs
			}
			if _, statErr := os.Stat(cleaned); statErr != nil {
				return SyncProfileView{}, fmt.Errorf("выбранная папка недоступна: %w", statErr)
			}
		}
		p.RootPath = cleaned
	case syncpkg.TransportGDrive:
		a.initGDrivePublic()
		if a.gdrivePublic != nil {
			p.RootPath = strings.TrimSpace(a.gdrivePublic.Status().BooksFolderID)
		}
	case syncpkg.TransportGDriveLegacy:
		a.initGDrive()
		if a.gdrive != nil {
			p.RootPath = strings.TrimSpace(a.gdrive.Status().BooksFolderID)
		}
	default:
		p.RootPath = ""
	}

	a.CancelSyncNow()
	if err := a.saveAndApplySyncProfile(p); err != nil {
		return SyncProfileView{}, err
	}
	return a.buildSyncProfileView(p), nil
}

// SaveSyncContourSettings persists syncMetadata and syncBookFiles toggles in sync_profile.json.
func (a *App) SaveSyncContourSettings(syncMetadata bool, syncBookFiles bool) (SyncProfileView, error) {
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil {
		return SyncProfileView{}, err
	}
	p.SyncMetadata = syncMetadata
	p.SyncBookFiles = syncBookFiles
	if err := a.saveAndApplySyncProfile(p); err != nil {
		return SyncProfileView{}, err
	}
	return a.buildSyncProfileView(p), nil
}

// SelectSyncFolderDialog opens a native directory picker for the local folder transport.
func (a *App) SelectSyncFolderDialog() (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("контекст окна не инициализирован")
	}
	selected, err := wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Выберите папку для хранения книг и заметок",
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(selected), nil
}

// RunSyncProbe executes the "Пробный шар" check (Ping -> EnsureDir -> Put/Open/Move/Delete) on the active transport.
func (a *App) RunSyncProbe() (syncpkg.ProbeResult, error) {
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil {
		return syncpkg.ProbeResult{OK: false, ErrorCode: "unknown", ErrorMessage: err.Error()}, nil
	}
	t, booksRoot, isConnected := a.buildActiveTransport(p)
	if t == nil {
		return syncpkg.ProbeResult{
			OK:           false,
			TransportID:  p.ActiveTransport,
			ErrorCode:    "unauthorized",
			ErrorMessage: "Сначала выберите и подключите хранилище",
		}, nil
	}
	if p.ActiveTransport == syncpkg.TransportYandex && !isConnected() {
		return syncpkg.ProbeResult{
			OK:           false,
			TransportID:  p.ActiveTransport,
			ErrorCode:    "unauthorized",
			ErrorMessage: "Вход в Яндекс Диск не выполнен",
		}, nil
	}
	if p.ActiveTransport == syncpkg.TransportYandexWebDAV && !isConnected() {
		return syncpkg.ProbeResult{
			OK:           false,
			TransportID:  p.ActiveTransport,
			ErrorCode:    "unauthorized",
			ErrorMessage: "Не указаны логин и пароль приложения Яндекс Диска",
		}, nil
	}
	if p.ActiveTransport == syncpkg.TransportGDrive {
		a.initGDrivePublic()
		if a.gdrivePublic == nil || !a.gdrivePublic.Status().Connected {
			return syncpkg.ProbeResult{
				OK:           false,
				TransportID:  p.ActiveTransport,
				ErrorCode:    "unauthorized",
				ErrorMessage: "Аккаунт Google Drive не подключён",
			}, nil
		}
		if strings.TrimSpace(a.gdrivePublic.Status().BooksFolderID) == "" {
			if _, ensureErr := a.gdrivePublic.EnsureAppRootBooksFolder(a.opCtx()); ensureErr != nil {
				return syncpkg.ProbeResult{
					OK:           false,
					TransportID:  p.ActiveTransport,
					ErrorCode:    syncpkg.ClassifyTransportError(ensureErr),
					ErrorMessage: ensureErr.Error(),
				}, nil
			}
			p.RootPath = strings.TrimSpace(a.gdrivePublic.Status().BooksFolderID)
			_ = a.saveAndApplySyncProfile(p)
		}
	}
	if p.ActiveTransport == syncpkg.TransportGDriveLegacy {
		a.initGDrive()
		if a.gdrive == nil || !a.gdrive.Status().Connected {
			return syncpkg.ProbeResult{
				OK:           false,
				TransportID:  p.ActiveTransport,
				ErrorCode:    "unauthorized",
				ErrorMessage: "Аккаунт Google Drive не подключён",
			}, nil
		}
		if strings.TrimSpace(a.gdrive.Status().BooksFolderID) == "" {
			if ensureErr := a.ensureDefaultGDriveBooksFolder(a.opCtx()); ensureErr != nil {
				return syncpkg.ProbeResult{
					OK:           false,
					TransportID:  p.ActiveTransport,
					ErrorCode:    syncpkg.ClassifyTransportError(ensureErr),
					ErrorMessage: ensureErr.Error(),
				}, nil
			}
			p.RootPath = strings.TrimSpace(a.gdrive.Status().BooksFolderID)
			_ = a.saveAndApplySyncProfile(p)
		}
	}

	ctx, cancel := context.WithTimeout(a.opCtx(), 45*time.Second)
	defer cancel()
	res := syncpkg.ProbeTransport(ctx, t, booksRoot)
	if p.ActiveTransport != "" {
		res.TransportID = p.ActiveTransport
	}
	if res.OK && (p.ActiveTransport == syncpkg.TransportYandex || p.ActiveTransport == syncpkg.TransportYandexWebDAV) {
		// Re-sync engine transport with latest credentials after probe.
		_ = a.saveAndApplySyncProfile(p)
	}
	return res, nil
}

// DisconnectActiveTransport disconnects the active transport and clears activeTransport without deleting books.
func (a *App) DisconnectActiveTransport() (SyncProfileView, error) {
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil {
		return SyncProfileView{}, err
	}
	switch p.ActiveTransport {
	case syncpkg.TransportYandex:
		a.CancelYandexAuth()
		if mgr, mErr := a.requireYandexAuth(); mErr == nil {
			_ = mgr.Disconnect()
		}
	case syncpkg.TransportYandexWebDAV:
		a.CancelYandexAuth()
		if store, sErr := a.requireYandexWebDAV(); sErr == nil {
			_ = store.Disconnect()
		}
	case syncpkg.TransportGDrive:
		if mgr, mErr := a.requireGDrivePublic(); mErr == nil {
			_, _ = mgr.Disconnect(a.opCtx())
			if a.ctx != nil {
				wailsruntime.EventsEmit(a.ctx, "gdrive-public:status-changed", mgr.Status())
			}
		}
	case syncpkg.TransportGDriveLegacy:
		if mgr, mErr := a.requireGDrive(); mErr == nil {
			_, _ = mgr.Disconnect(a.opCtx())
			if a.ctx != nil {
				wailsruntime.EventsEmit(a.ctx, "gdrive:status-changed", mgr.Status())
			}
		}
	case syncpkg.TransportFolder:
		p.RootPath = ""
	case syncpkg.TransportDirect:
		if p.TransportParams != nil {
			p.TransportParams["lanEnabled"] = "false"
		}
		if !a.otherProfileNeedsDirectServer(a.activeProfileID()) {
			a.stopDirectServer()
		}
		p.RootPath = ""
	}
	p.ActiveTransport = ""
	a.CancelSyncNow()
	if err := a.saveAndApplySyncProfile(p); err != nil {
		return SyncProfileView{}, err
	}
	return a.buildSyncProfileView(p), nil
}

// OpenDiskInBrowser opens the web UI (or local folder) of the specified or active transport.
func (a *App) OpenDiskInBrowser(transportID string) error {
	tid := strings.TrimSpace(transportID)
	if tid == "" {
		if p, err := a.loadOrMigrateSyncProfile(); err == nil {
			tid = p.ActiveTransport
		}
	}
	var target string
	switch tid {
	case syncpkg.TransportYandex, syncpkg.TransportYandexWebDAV:
		target = "https://disk.yandex.ru"
	case syncpkg.TransportGDrive, syncpkg.TransportGDriveLegacy:
		target = "https://drive.google.com"
	case syncpkg.TransportFolder:
		if p, err := a.loadOrMigrateSyncProfile(); err == nil && strings.TrimSpace(p.RootPath) != "" {
			target = p.RootPath
		}
	}
	if target == "" {
		return fmt.Errorf("не удалось определить адрес хранилища")
	}
	if a.ctx != nil {
		wailsruntime.BrowserOpenURL(a.ctx, target)
	}
	return nil
}

func (a *App) loadOrMigrateSyncProfile() (*syncpkg.SyncProfile, error) {
	if a.paths == nil {
		def := syncpkg.DefaultSyncProfile()
		return &def, nil
	}
	a.initGDrive()
	a.initYandex()
	a.initGDrivePublic()
	return syncpkg.LoadOrMigrateProfile(syncpkg.ProfileMigrateOptions{
		ProfilePath:      a.paths.SyncProfilePath,
		SecretsStore:     a.secretsStore,
		GDriveConfigPath: a.paths.GDriveConfigPath,
		GDriveTokenPath:  a.paths.GDriveTokenPath,
		Repo:             a.repo,
	})
}

func (a *App) saveAndApplySyncProfile(p *syncpkg.SyncProfile) error {
	if p == nil {
		return nil
	}
	prevTransport := ""
	if a.paths != nil && a.paths.SyncProfilePath != "" {
		if prev, err := syncpkg.LoadProfile(a.paths.SyncProfilePath); err == nil && prev != nil {
			prevTransport = strings.TrimSpace(prev.ActiveTransport)
		}
		if err := syncpkg.SaveProfile(a.paths.SyncProfilePath, p); err != nil {
			return err
		}
	}
	nextTransport := strings.TrimSpace(p.ActiveTransport)
	if a.repo != nil && nextTransport != "" && nextTransport != prevTransport {
		_, _ = a.repo.EnqueueAllQuotesAndBookmarksForSync()
	}
	if a.sync == nil {
		a.initSync()
	} else {
		t, booksRoot, isConnected := a.buildActiveTransport(p)
		policy := &syncpkg.SyncPolicy{
			SyncMetadata:  p.SyncMetadata,
			SyncBookFiles: p.SyncBookFiles,
		}
		a.sync.SetTransport(t, booksRoot, policy, isConnected)
	}
	a.emitSyncProfileChanged()
	return nil
}

func (a *App) touchProfileLastSync(finishedAtMs int64) {
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil || p == nil {
		return
	}
	p.LastSyncAt = finishedAtMs
	if a.paths != nil && a.paths.SyncProfilePath != "" {
		_ = syncpkg.SaveProfile(a.paths.SyncProfilePath, p)
	}
	a.emitSyncProfileChanged()
}

func (a *App) emitSyncProfileChanged() {
	if a.ctx == nil {
		return
	}
	if view, err := a.GetSyncProfile(); err == nil {
		wailsruntime.EventsEmit(a.ctx, "sync:profile-changed", view)
	}
}

func (a *App) buildSyncProfileView(p *syncpkg.SyncProfile) SyncProfileView {
	if p == nil {
		def := syncpkg.DefaultSyncProfile()
		p = &def
	}
	a.initGDrive()
	a.initYandex()
	a.initGDrivePublic()

	view := SyncProfileView{
		ActiveTransport:     p.ActiveTransport,
		RootPath:            p.RootPath,
		SyncMetadata:        p.SyncMetadata,
		SyncBookFiles:       p.SyncBookFiles,
		LastSyncAt:          p.LastSyncAt,
		DeviceID:            p.DeviceID,
		PairedDevices:       append([]syncpkg.PairedDevice(nil), p.PairedDevices...),
		DirectLanEnabled:    p.TransportParams != nil && p.TransportParams["lanEnabled"] == "true",
		DirectServerRunning: a.isDirectServerRunning(),
		DirectHubHasData:    a.directHubHasData(),
	}
	if a.yandexAuth != nil {
		view.HasYandexClientID = a.yandexAuth.Status().HasClientID
	}
	if a.gdrive != nil {
		gst := a.gdrive.Status()
		view.HasGDriveCredentials = gst.HasCredentials
		view.GDriveReady = gst.Connected && gst.BooksFolderID != ""
		view.GDriveLegacyConnected = gst.Connected
	}
	if a.gdrivePublic != nil {
		pst := a.gdrivePublic.Status()
		view.HasGDrivePublicCredentials = pst.HasCredentials
		view.GDrivePublicReady = pst.Connected && pst.BooksFolderID != ""
	}

	switch p.ActiveTransport {
	case syncpkg.TransportYandex:
		view.DisplayName = "Яндекс Диск"
		if a.yandexAuth != nil {
			yst := a.yandexAuth.Status()
			view.Connected = yst.Connected
			if yst.Connected {
				view.AccountLabel = "Папка приложения «Источник»"
			}
		}
	case syncpkg.TransportYandexWebDAV:
		view.DisplayName = "Яндекс Диск"
		if a.yandexWebDAV != nil {
			wst := a.yandexWebDAV.Status()
			view.Connected = wst.Connected
			if wst.Connected {
				view.AccountLabel = "Пароль приложения • " + wst.Login
			}
		}
	case syncpkg.TransportGDrive:
		view.DisplayName = "Google Drive"
		if a.gdrivePublic != nil {
			pst := a.gdrivePublic.Status()
			view.Connected = pst.Connected && pst.BooksFolderID != ""
			view.NeedsReconnect = pst.NeedsReconnect
			view.LastError = pst.LastError
			if pst.AccountEmail != "" {
				view.AccountLabel = pst.AccountEmail
			} else if pst.AccountName != "" {
				view.AccountLabel = pst.AccountName
			} else if view.Connected {
				view.AccountLabel = "Папка MyReader"
			}
		}
	case syncpkg.TransportGDriveLegacy:
		view.DisplayName = "Google Drive"
		if a.gdrive != nil {
			gst := a.gdrive.Status()
			view.Connected = gst.Connected && gst.BooksFolderID != ""
			view.NeedsReconnect = gst.NeedsReconnect
			view.LastError = gst.LastError
			if gst.AccountEmail != "" {
				view.AccountLabel = gst.AccountEmail
			} else if gst.AccountName != "" {
				view.AccountLabel = gst.AccountName
			}
		}
	case syncpkg.TransportFolder:
		view.DisplayName = "Своя папка"
		if strings.TrimSpace(p.RootPath) != "" {
			if st, err := os.Stat(p.RootPath); err == nil && st.IsDir() {
				view.Connected = true
			} else {
				view.LastError = "Выбранная папка недоступна"
			}
			view.AccountLabel = p.RootPath
		}
	case syncpkg.TransportDirect:
		view.DisplayName = "Прямая связь по Wi-Fi"
		pairedCount := len(view.PairedDevices)
		if pairedCount == 0 && a.directPairing != nil {
			pairedCount = len(a.directPairing.ListClientsForProfile(a.activeProfileID()))
		}
		view.Connected = pairedCount > 0
		if view.DirectServerRunning {
			_, ip, port := a.directServer.AddrInfo()
			view.AccountLabel = fmt.Sprintf("Локальная сеть (%s:%d)", ip, port)
		} else if pairedCount > 0 {
			view.AccountLabel = fmt.Sprintf("Сопряжено устройств: %d", pairedCount)
		}
	default:
		view.DisplayName = "Не подключено"
	}
	return view
}

func (a *App) syncProfileAfterGDrivePublicChange() error {
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil || p == nil {
		return err
	}
	if p.ActiveTransport == "" || p.ActiveTransport == syncpkg.TransportGDrive {
		if a.gdrivePublic != nil {
			p.ActiveTransport = syncpkg.TransportGDrive
			p.RootPath = strings.TrimSpace(a.gdrivePublic.Status().BooksFolderID)
		}
		return a.saveAndApplySyncProfile(p)
	}
	a.emitSyncProfileChanged()
	return nil
}

func (a *App) syncProfileAfterGDriveChange() error {
	p, err := a.loadOrMigrateSyncProfile()
	if err != nil || p == nil {
		return err
	}
	if p.ActiveTransport == "" || p.ActiveTransport == syncpkg.TransportGDriveLegacy {
		if a.gdrive != nil {
			p.ActiveTransport = syncpkg.TransportGDriveLegacy
			p.RootPath = strings.TrimSpace(a.gdrive.Status().BooksFolderID)
		}
		return a.saveAndApplySyncProfile(p)
	}
	a.emitSyncProfileChanged()
	return nil
}

func (a *App) ensureDefaultGDriveBooksFolder(ctx context.Context) error {
	mgr, err := a.requireGDrive()
	if err != nil {
		return err
	}
	if strings.TrimSpace(mgr.Status().BooksFolderID) != "" {
		return nil
	}
	res, err := mgr.DiscoverFolders(ctx)
	if err == nil && res != nil && len(res.BooksCandidates) > 0 {
		best := res.BooksCandidates[0]
		_, setErr := mgr.SetFolders(best.ID, best.Name, best.Path)
		return setErr
	}
	// Create Books folder at Drive root if none discovered.
	created, err := mgr.CreateFolder(ctx, "root", "Books")
	if err != nil {
		return err
	}
	_, setErr := mgr.SetFolders(created.ID, created.Name, "Мой Диск / "+created.Name)
	return setErr
}
