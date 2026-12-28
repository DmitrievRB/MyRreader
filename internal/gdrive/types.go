package gdrive

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"MyRreader/internal/sync/secrets"
)

const (
	// DefaultAuthURL is Google's OAuth 2.0 authorization endpoint.
	DefaultAuthURL = "https://accounts.google.com/o/oauth2/v2/auth"
	// DefaultTokenURL is Google's OAuth 2.0 token endpoint.
	DefaultTokenURL = "https://oauth2.googleapis.com/token"
	// DefaultRevokeURL is Google's OAuth 2.0 token revocation endpoint.
	DefaultRevokeURL = "https://oauth2.googleapis.com/revoke"
	// DefaultAPIBaseURL is the base URL for Google Drive REST API v3.
	DefaultAPIBaseURL = "https://www.googleapis.com/drive/v3"
	// DefaultUploadBaseURL is the base URL for Google Drive Upload API v3.
	DefaultUploadBaseURL = "https://www.googleapis.com/upload/drive/v3"
	// DriveScope grants full access to Google Drive so MyRreader can read/update
	// books and .po position files across devices (gdrive_legacy mode).
	DriveScope = "https://www.googleapis.com/auth/drive"
	// DriveFileScope grants per-file access limited to files/folders created by the app (public gdrive mode).
	DriveFileScope = "https://www.googleapis.com/auth/drive.file"
	// AppRootFolderName is the top-level folder created under Google Drive root in public gdrive mode.
	AppRootFolderName = "MyReader"
	// AppBooksFolderName is the library subfolder created under MyReader/ in public gdrive mode.
	AppBooksFolderName = "Books"
	// FolderMimeType is the Google Drive MIME type for folders.
	FolderMimeType = "application/vnd.google-apps.folder"
)

var (
	// ErrNotConfigured indicates OAuth Client ID has not been configured yet.
	ErrNotConfigured = errors.New("не настроен OAuth Client ID для Google Drive")
	// ErrNotConnected indicates no OAuth token is currently stored.
	ErrNotConnected = errors.New("аккаунт Google Drive не подключён")
	// ErrNeedsReconnect indicates the refresh token expired or was revoked (e.g. 7-day Testing mode).
	ErrNeedsReconnect = errors.New("требуется переподключение к Google Drive")
	// ErrAuthInProgress indicates another OAuth browser flow is already active.
	ErrAuthInProgress = errors.New("авторизация уже выполняется")
	// ErrAuthCancelled indicates the user cancelled the OAuth browser flow.
	ErrAuthCancelled = errors.New("авторизация отменена")
)

// Options configures a Google Drive Manager instance (primarily overridable for tests).
type Options struct {
	ConfigPath               string
	TokenPath                string
	SecretsStore             *secrets.Store
	SecretKey                string
	Scope                    string
	DefaultClientID          string
	DefaultSecret            string
	SkipEnvFallback          bool
	DoNotPersistClientSecret bool
	AuthURL                  string
	TokenURL                 string
	RevokeURL                string
	APIBaseURL               string
	UploadBaseURL            string
	HTTPClient               *http.Client
	OpenBrowser              func(url string) error
	AuthTimeout              time.Duration
	Now                      func() time.Time
}

// Token stores OAuth 2.0 access and refresh tokens persisted in data/gdrive_token.json.
type Token struct {
	AccessToken   string `json:"access_token"`
	RefreshToken  string `json:"refresh_token"`
	TokenType     string `json:"token_type"`
	Scope         string `json:"scope,omitempty"`
	ExpiryUnixMs  int64  `json:"expiry_unix_ms"`
	ObtainedAtMs  int64  `json:"obtained_at_ms"`
	LastRefreshMs int64  `json:"last_refresh_ms,omitempty"`
}

// NeedsRefresh reports whether the access token is missing or close to expiry.
func (t *Token) NeedsRefresh(now time.Time) bool {
	if t == nil || t.AccessToken == "" {
		return true
	}
	if t.ExpiryUnixMs <= 0 {
		return true
	}
	// Refresh proactively 60 seconds before expiration.
	return now.Add(60*time.Second).UnixMilli() >= t.ExpiryUnixMs
}

// Config stores non-token Google Drive OAuth credentials, account summary, and folder selection
// in data/gdrive_config.json.
type Config struct {
	ClientID        string `json:"client_id"`
	ClientSecret    string `json:"client_secret,omitempty"`
	AccountEmail    string `json:"account_email,omitempty"`
	AccountName     string `json:"account_name,omitempty"`
	NeedsReconnect  bool   `json:"needs_reconnect,omitempty"`
	LastError       string `json:"last_error,omitempty"`
	BooksFolderID   string `json:"books_folder_id,omitempty"`
	BooksFolderName string `json:"books_folder_name,omitempty"`
	BooksFolderPath string `json:"books_folder_path,omitempty"`
	UpdatedAtMs     int64  `json:"updated_at_ms,omitempty"`
}

// SyncStatus is a UI-safe summary returned to the Wails frontend (never includes secrets/tokens).
type SyncStatus struct {
	HasCredentials  bool   `json:"hasCredentials"`
	ClientID        string `json:"clientId"`
	HasClientSecret bool   `json:"hasClientSecret"`
	Connected       bool   `json:"connected"`
	NeedsReconnect  bool   `json:"needsReconnect"`
	LastError       string `json:"lastError"`
	AccountEmail    string `json:"accountEmail"`
	AccountName     string `json:"accountName"`
	TokenExpiryMs   int64  `json:"tokenExpiryMs"`
	HasRefreshToken bool   `json:"hasRefreshToken"`
	BooksFolderID   string `json:"booksFolderId"`
	BooksFolderName string `json:"booksFolderName"`
	BooksFolderPath string `json:"booksFolderPath"`
}

// DriveFile represents a file or folder item in Google Drive.
type DriveFile struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	MimeType     string   `json:"mimeType"`
	Size         int64    `json:"size"`
	MD5Checksum  string   `json:"md5Checksum"`
	ModifiedTime string   `json:"modifiedTime"`
	ModifiedMs   int64    `json:"modifiedMs"`
	Parents      []string `json:"parents,omitempty"`
	Trashed      bool     `json:"trashed"`
	IsFolder     bool     `json:"isFolder"`
}

// DriveBreadcrumb represents a single path segment when browsing folders.
type DriveBreadcrumb struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// FolderListing represents the contents and breadcrumb path of a Google Drive folder.
type FolderListing struct {
	Current     DriveFile         `json:"current"`
	Breadcrumbs []DriveBreadcrumb `json:"breadcrumbs"`
	Folders     []DriveFile       `json:"folders"`
	Files       []DriveFile       `json:"files"`
}

// FolderCandidate represents an auto-discovered Books folder on Drive.
type FolderCandidate struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
	Score  int    `json:"score"`
}

// DiscoveryResult contains candidate folders found on Google Drive.
type DiscoveryResult struct {
	BooksCandidates []FolderCandidate `json:"booksCandidates"`
}

// AutoImportResult describes the outcome of scanning local folders for a Google OAuth Desktop JSON.
type AutoImportResult struct {
	Found    bool       `json:"found"`
	FilePath string     `json:"filePath"`
	FileName string     `json:"fileName"`
	Status   SyncStatus `json:"status"`
}

// APIError represents an HTTP/API error returned by Google OAuth or Drive API.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("Google API (%d %s): %s", e.StatusCode, e.Code, e.Message)
	}
	return fmt.Sprintf("Google API (%d): %s", e.StatusCode, e.Message)
}
