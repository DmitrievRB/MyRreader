package gdrive

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"MyRreader/internal/fsutil"
	"MyRreader/internal/sync/transport"
)

const (
	defaultAuthTimeout = 3 * time.Minute
	refreshSkew        = 60 * time.Second

	envPublicClientID     = "MYRREADER_GDRIVE_PUBLIC_CLIENT_ID"
	envPublicClientSecret = "MYRREADER_GDRIVE_PUBLIC_CLIENT_SECRET"
)

// Build-time defaults for the public drive.file OAuth Desktop client.
// Injected via -ldflags "-X MyRreader/internal/gdrive.DefaultPublicClientID=..." and never committed.
var (
	DefaultPublicClientID     = ""
	DefaultPublicClientSecret = ""
)

// ResolvePublicCredentials resolves public drive.file OAuth credentials in priority order:
// environment variables -> explicit overrides -> build-time ldflags defaults.
func ResolvePublicCredentials(overrideID, overrideSecret string) (clientID, clientSecret string) {
	if v := strings.TrimSpace(os.Getenv(envPublicClientID)); v != "" {
		clientID = v
	} else if v := strings.TrimSpace(overrideID); v != "" {
		clientID = v
	} else {
		clientID = strings.TrimSpace(DefaultPublicClientID)
	}

	if v := strings.TrimSpace(os.Getenv(envPublicClientSecret)); v != "" {
		clientSecret = v
	} else if v := strings.TrimSpace(overrideSecret); v != "" {
		clientSecret = v
	} else {
		clientSecret = strings.TrimSpace(DefaultPublicClientSecret)
	}
	return clientID, clientSecret
}

// Manager handles Google Drive OAuth 2.0 authentication, atomic token persistence,
// automatic token refresh, and Google Drive REST API v3 calls.
type Manager struct {
	opts Options

	refreshMu sync.Mutex

	stateMu sync.Mutex
	cfg     Config
	token   *Token

	authFlowMu sync.Mutex
	cancelAuth context.CancelFunc
}

// NewManager creates a Manager and loads any persisted config and OAuth tokens from disk.
func NewManager(opts Options) (*Manager, error) {
	if opts.AuthURL == "" {
		opts.AuthURL = DefaultAuthURL
	}
	if opts.TokenURL == "" {
		opts.TokenURL = DefaultTokenURL
	}
	if opts.RevokeURL == "" {
		opts.RevokeURL = DefaultRevokeURL
	}
	if opts.APIBaseURL == "" {
		opts.APIBaseURL = DefaultAPIBaseURL
	}
	if opts.UploadBaseURL == "" {
		opts.UploadBaseURL = DefaultUploadBaseURL
	}
	if opts.Scope == "" {
		opts.Scope = DriveScope
	}
	if opts.SecretsStore != nil && strings.TrimSpace(opts.SecretKey) == "" {
		opts.SecretKey = PublicTransportID
	}
	if opts.HTTPClient == nil {
		transport := &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          32,
			MaxIdleConnsPerHost:   16,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 45 * time.Second,
		}
		opts.HTTPClient = &http.Client{
			Transport: transport,
			Timeout:   5 * time.Minute,
		}
	}
	if opts.OpenBrowser == nil {
		opts.OpenBrowser = openSystemBrowser
	}
	if opts.AuthTimeout <= 0 {
		opts.AuthTimeout = defaultAuthTimeout
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}

	m := &Manager{opts: opts}
	if err := m.loadFromDisk(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) loadFromDisk() error {
	if m.opts.ConfigPath != "" {
		data, err := os.ReadFile(m.opts.ConfigPath)
		if err == nil {
			var cfg Config
			if jsonErr := json.Unmarshal(data, &cfg); jsonErr == nil {
				m.cfg = cfg
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read gdrive config: %w", err)
		}
	}

	if m.cfg.ClientID == "" {
		if !m.opts.SkipEnvFallback {
			envID := strings.TrimSpace(os.Getenv("MYRREADER_GDRIVE_CLIENT_ID"))
			envSecret := strings.TrimSpace(os.Getenv("MYRREADER_GDRIVE_CLIENT_SECRET"))
			if envID != "" {
				m.cfg.ClientID = envID
				m.cfg.ClientSecret = envSecret
			}
		}
		if m.cfg.ClientID == "" && m.opts.DefaultClientID != "" {
			m.cfg.ClientID = strings.TrimSpace(m.opts.DefaultClientID)
			m.cfg.ClientSecret = strings.TrimSpace(m.opts.DefaultSecret)
		}
	}

	if m.opts.SecretsStore != nil {
		var tok Token
		ok, err := m.opts.SecretsStore.Get(m.opts.SecretKey, &tok)
		if err != nil {
			if errors.Is(err, transport.ErrUnauthorized) {
				// Soft fallback (ADR-011): DPAPI blob unreadable (e.g. data/ moved to another PC).
				m.token = nil
				m.cfg.NeedsReconnect = true
				m.cfg.LastError = "Вход устарел, нужно авторизоваться заново"
				return nil
			}
			return fmt.Errorf("read gdrive token secret: %w", err)
		}
		if ok && (tok.AccessToken != "" || tok.RefreshToken != "") {
			m.token = &tok
		}
	} else if m.opts.TokenPath != "" {
		data, err := os.ReadFile(m.opts.TokenPath)
		if err == nil {
			var tok Token
			if jsonErr := json.Unmarshal(data, &tok); jsonErr == nil && (tok.AccessToken != "" || tok.RefreshToken != "") {
				m.token = &tok
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read gdrive token: %w", err)
		}
	}
	return nil
}

func (m *Manager) saveConfigLocked() error {
	if m.opts.ConfigPath == "" {
		return nil
	}
	m.cfg.UpdatedAtMs = m.opts.Now().UnixMilli()
	toSave := m.cfg
	if m.opts.DoNotPersistClientSecret {
		toSave.ClientSecret = ""
	}
	raw, err := json.MarshalIndent(toSave, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(m.opts.ConfigPath, raw, 0o600)
}

func (m *Manager) saveTokenLocked() error {
	if m.token == nil {
		return nil
	}
	if m.opts.SecretsStore != nil {
		return m.opts.SecretsStore.Set(m.opts.SecretKey, m.token)
	}
	if m.opts.TokenPath == "" {
		return nil
	}
	raw, err := json.MarshalIndent(m.token, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(m.opts.TokenPath, raw, 0o600)
}

// ParseGoogleCredentialsJSON parses a Google Cloud OAuth 2.0 Desktop credentials JSON file.
func ParseGoogleCredentialsJSON(raw []byte) (clientID, clientSecret string, err error) {
	var envelope struct {
		Type      string `json:"type"`
		Installed *struct {
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
		} `json:"installed"`
		Web *struct {
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
		} `json:"web"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return "", "", fmt.Errorf("некорректный JSON-файл учётных данных: %w", err)
	}
	if envelope.Type == "service_account" {
		return "", "", errors.New("выбран ключ сервисного аккаунта (service_account); создайте OAuth 2.0 Client ID типа «Desktop app» (Классическое приложение)")
	}
	if envelope.Installed != nil && strings.TrimSpace(envelope.Installed.ClientID) != "" {
		return strings.TrimSpace(envelope.Installed.ClientID), strings.TrimSpace(envelope.Installed.ClientSecret), nil
	}
	if envelope.Web != nil && strings.TrimSpace(envelope.Web.ClientID) != "" {
		return "", "", errors.New("выбран OAuth-клиент типа «Web application»; для loopback 127.0.0.1 создайте клиент типа «Desktop app» (Классическое приложение)")
	}
	if strings.TrimSpace(envelope.ClientID) != "" {
		return strings.TrimSpace(envelope.ClientID), strings.TrimSpace(envelope.ClientSecret), nil
	}
	return "", "", errors.New("в файле не найден client_id для Desktop OAuth-клиента")
}

// ImportCredentialsFile reads a Google Cloud OAuth JSON file and saves Client ID / Secret atomically.
func (m *Manager) ImportCredentialsFile(path string) (SyncStatus, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return m.Status(), fmt.Errorf("прочитать файл учётных данных: %w", err)
	}
	clientID, clientSecret, err := ParseGoogleCredentialsJSON(data)
	if err != nil {
		return m.Status(), err
	}
	return m.SaveCredentials(clientID, clientSecret)
}

// AutoImportCredentialsFromDirs scans the provided directories (non-recursively) for a valid
// Google OAuth 2.0 Desktop credentials JSON file (such as client_secret_*.json) and saves it.
func (m *Manager) AutoImportCredentialsFromDirs(dirs []string) (*AutoImportResult, error) {
	const maxCredFileSize = 64 * 1024

	type candidate struct {
		path          string
		isClientSec   bool
		modTimeUnixNs int64
	}

	seenDirs := make(map[string]struct{}, len(dirs))
	var candidates []candidate

	for _, rawDir := range dirs {
		dir := strings.TrimSpace(rawDir)
		if dir == "" {
			continue
		}
		cleanDir := filepath.Clean(dir)
		key := strings.ToLower(cleanDir)
		if _, seen := seenDirs[key]; seen {
			continue
		}
		seenDirs[key] = struct{}{}

		entries, err := os.ReadDir(cleanDir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !strings.EqualFold(filepath.Ext(name), ".json") {
				continue
			}
			info, err := entry.Info()
			if err != nil || info.Size() <= 0 || info.Size() > maxCredFileSize {
				continue
			}
			candidates = append(candidates, candidate{
				path:          filepath.Join(cleanDir, name),
				isClientSec:   strings.HasPrefix(strings.ToLower(name), "client_secret"),
				modTimeUnixNs: info.ModTime().UnixNano(),
			})
		}
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].isClientSec != candidates[j].isClientSec {
			return candidates[i].isClientSec
		}
		return candidates[i].modTimeUnixNs > candidates[j].modTimeUnixNs
	})

	for _, c := range candidates {
		data, err := os.ReadFile(c.path)
		if err != nil {
			continue
		}
		clientID, clientSecret, err := ParseGoogleCredentialsJSON(data)
		if err != nil {
			continue
		}
		status, err := m.SaveCredentials(clientID, clientSecret)
		if err != nil {
			return &AutoImportResult{Found: false, Status: m.Status()}, err
		}
		return &AutoImportResult{
			Found:    true,
			FilePath: c.path,
			FileName: filepath.Base(c.path),
			Status:   status,
		}, nil
	}

	return &AutoImportResult{
		Found:  false,
		Status: m.Status(),
	}, nil
}

// SaveCredentials stores OAuth Client ID and Client Secret atomically in data/gdrive_config.json.
// If clientSecret is empty and clientID has not changed, the existing secret is preserved.
func (m *Manager) SaveCredentials(clientID, clientSecret string) (SyncStatus, error) {
	cleanID := strings.TrimSpace(clientID)
	cleanSecret := strings.TrimSpace(clientSecret)

	m.stateMu.Lock()
	defer m.stateMu.Unlock()

	if cleanID == "" {
		return m.statusLocked(), errors.New("Client ID не может быть пустым")
	}

	if cleanID != m.cfg.ClientID {
		m.cfg.ClientID = cleanID
		m.cfg.ClientSecret = cleanSecret
	} else if cleanSecret != "" {
		m.cfg.ClientSecret = cleanSecret
	}
	m.cfg.LastError = ""

	if err := m.saveConfigLocked(); err != nil {
		return m.statusLocked(), err
	}
	return m.statusLocked(), nil
}

// SetFolders saves the selected Books library folder atomically.
func (m *Manager) SetFolders(booksID, booksName, booksPath string) (SyncStatus, error) {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()

	m.cfg.BooksFolderID = strings.TrimSpace(booksID)
	m.cfg.BooksFolderName = strings.TrimSpace(booksName)
	m.cfg.BooksFolderPath = strings.TrimSpace(booksPath)

	if err := m.saveConfigLocked(); err != nil {
		return m.statusLocked(), err
	}
	return m.statusLocked(), nil
}

// Status returns a UI-safe snapshot of the current Google Drive connection and settings.
func (m *Manager) Status() SyncStatus {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()
	return m.statusLocked()
}

func (m *Manager) statusLocked() SyncStatus {
	hasCreds := strings.TrimSpace(m.cfg.ClientID) != ""
	hasToken := m.token != nil && (m.token.RefreshToken != "" || m.token.AccessToken != "")
	connected := hasCreds && hasToken && !m.cfg.NeedsReconnect

	var expiryMs int64
	var hasRefresh bool
	if m.token != nil {
		expiryMs = m.token.ExpiryUnixMs
		hasRefresh = m.token.RefreshToken != ""
	}

	return SyncStatus{
		HasCredentials:  hasCreds,
		ClientID:        m.cfg.ClientID,
		HasClientSecret: m.cfg.ClientSecret != "",
		Connected:       connected,
		NeedsReconnect:  m.cfg.NeedsReconnect,
		LastError:       m.cfg.LastError,
		AccountEmail:    m.cfg.AccountEmail,
		AccountName:     m.cfg.AccountName,
		TokenExpiryMs:   expiryMs,
		HasRefreshToken: hasRefresh,
		BooksFolderID:   m.cfg.BooksFolderID,
		BooksFolderName: m.cfg.BooksFolderName,
		BooksFolderPath: m.cfg.BooksFolderPath,
	}
}

// CancelAuth cancels an in-progress loopback OAuth browser flow, if any.
func (m *Manager) CancelAuth() {
	m.authFlowMu.Lock()
	cancel := m.cancelAuth
	m.authFlowMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Connect starts the loopback 127.0.0.1 OAuth 2.0 flow in the user's browser.
func (m *Manager) Connect(ctx context.Context) (SyncStatus, error) {
	return m.authenticate(ctx, false)
}

// Reconnect forces Google's consent & account chooser screen to issue a fresh refresh token.
func (m *Manager) Reconnect(ctx context.Context) (SyncStatus, error) {
	return m.authenticate(ctx, true)
}

func (m *Manager) authenticate(ctx context.Context, forceAccountSelect bool) (SyncStatus, error) {
	m.stateMu.Lock()
	clientID := strings.TrimSpace(m.cfg.ClientID)
	clientSecret := strings.TrimSpace(m.cfg.ClientSecret)
	m.stateMu.Unlock()

	if clientID == "" {
		return m.Status(), ErrNotConfigured
	}

	// Cancel any stale pending auth attempt so a fresh click works immediately.
	m.authFlowMu.Lock()
	if m.cancelAuth != nil {
		m.cancelAuth()
	}
	flowCtx, cancel := context.WithTimeout(ctx, m.opts.AuthTimeout)
	m.cancelAuth = cancel
	m.authFlowMu.Unlock()

	defer func() {
		cancel()
		m.authFlowMu.Lock()
		m.cancelAuth = nil
		m.authFlowMu.Unlock()
	}()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return m.Status(), fmt.Errorf("запуск локального OAuth-сервера 127.0.0.1: %w", err)
	}
	defer listener.Close()

	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return m.Status(), errors.New("не удалось определить порт loopback-сервера")
	}
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/callback", tcpAddr.Port)

	stateStr, err := randomBase64URL(24)
	if err != nil {
		return m.Status(), err
	}
	codeVerifier, err := randomBase64URL(48)
	if err != nil {
		return m.Status(), err
	}
	codeChallenge := pkceChallengeS256(codeVerifier)

	type callbackResult struct {
		code string
		err  error
	}
	resultCh := make(chan callbackResult, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		q := r.URL.Query()
		gotState := q.Get("state")
		if len(gotState) != len(stateStr) || subtle.ConstantTimeCompare([]byte(gotState), []byte(stateStr)) != 1 {
			writeLoopbackHTML(w, http.StatusBadRequest, false, "Ошибка проверки параметра state. Закройте вкладку и повторите попытку в MyRreader.")
			select {
			case resultCh <- callbackResult{err: errors.New("несовпадение OAuth state")}:
			default:
			}
			return
		}
		if errCode := q.Get("error"); errCode != "" {
			errDesc := q.Get("error_description")
			msg := fmt.Sprintf("Доступ отклонён (%s).", errCode)
			if errDesc != "" {
				msg += " " + errDesc
			}
			writeLoopbackHTML(w, http.StatusOK, false, msg)
			select {
			case resultCh <- callbackResult{err: fmt.Errorf("OAuth ошибка %s: %s", errCode, errDesc)}:
			default:
			}
			return
		}
		code := q.Get("code")
		if code == "" {
			writeLoopbackHTML(w, http.StatusBadRequest, false, "Отсутствует код авторизации. Повторите попытку в MyRreader.")
			select {
			case resultCh <- callbackResult{err: errors.New("Google не вернул authorization code")}:
			default:
			}
			return
		}

		writeLoopbackHTML(w, http.StatusOK, true, "Авторизация Google Drive завершена! Можете закрыть эту вкладку и вернуться в MyRreader.")
		select {
		case resultCh <- callbackResult{code: code}:
		default:
		}
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = srv.Serve(listener)
	}()
	defer func() {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer shutCancel()
		_ = srv.Shutdown(shutCtx)
	}()

	authURL, err := buildAuthURL(m.opts.AuthURL, m.opts.Scope, clientID, redirectURI, stateStr, codeChallenge, forceAccountSelect)
	if err != nil {
		return m.Status(), err
	}

	if err := m.opts.OpenBrowser(authURL); err != nil {
		return m.Status(), fmt.Errorf("не удалось открыть системный браузер: %w", err)
	}

	var authCode string
	select {
	case res := <-resultCh:
		if res.err != nil {
			return m.Status(), res.err
		}
		authCode = res.code
	case <-flowCtx.Done():
		if errors.Is(flowCtx.Err(), context.Canceled) {
			return m.Status(), ErrAuthCancelled
		}
		return m.Status(), errors.New("истекло время ожидания авторизации в браузере")
	}

	tok, err := m.exchangeCode(flowCtx, clientID, clientSecret, authCode, redirectURI, codeVerifier)
	if err != nil {
		return m.Status(), err
	}

	m.stateMu.Lock()
	// Preserve previous refresh token only if Google didn't return a new one (rare with prompt=consent).
	if tok.RefreshToken == "" && m.token != nil && m.token.RefreshToken != "" {
		tok.RefreshToken = m.token.RefreshToken
	}
	m.token = tok
	m.cfg.NeedsReconnect = false
	m.cfg.LastError = ""
	if saveErr := m.saveTokenLocked(); saveErr != nil {
		m.stateMu.Unlock()
		return m.Status(), fmt.Errorf("сохранение токена: %w", saveErr)
	}
	if saveErr := m.saveConfigLocked(); saveErr != nil {
		m.stateMu.Unlock()
		return m.Status(), fmt.Errorf("сохранение настроек: %w", saveErr)
	}
	m.stateMu.Unlock()

	// Fetch account email & name (best effort, non-fatal if profile endpoint fails).
	profileCtx, profileCancel := context.WithTimeout(ctx, 15*time.Second)
	defer profileCancel()
	if _, _, err := m.RefreshAccountInfo(profileCtx); err != nil {
		// Keep connected status; account info will populate on next API call.
		_ = err
	}

	return m.Status(), nil
}

// Disconnect revokes the token (best effort) and removes the local token file.
func (m *Manager) Disconnect(ctx context.Context) (SyncStatus, error) {
	m.stateMu.Lock()
	var tokenToRevoke string
	if m.token != nil {
		if m.token.RefreshToken != "" {
			tokenToRevoke = m.token.RefreshToken
		} else {
			tokenToRevoke = m.token.AccessToken
		}
	}
	m.token = nil
	m.cfg.AccountEmail = ""
	m.cfg.AccountName = ""
	m.cfg.NeedsReconnect = false
	m.cfg.LastError = ""
	tokenPath := m.opts.TokenPath
	secretsStore := m.opts.SecretsStore
	secretKey := m.opts.SecretKey
	err := m.saveConfigLocked()
	m.stateMu.Unlock()

	if secretsStore != nil {
		if rmErr := secretsStore.Delete(secretKey); rmErr != nil && err == nil {
			err = rmErr
		}
	} else if tokenPath != "" {
		if rmErr := os.Remove(tokenPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) && err == nil {
			err = rmErr
		}
	}

	if tokenToRevoke != "" && m.opts.RevokeURL != "" {
		revCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		form := url.Values{"token": {tokenToRevoke}}
		req, reqErr := http.NewRequestWithContext(revCtx, http.MethodPost, m.opts.RevokeURL, strings.NewReader(form.Encode()))
		if reqErr == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if resp, respErr := m.opts.HTTPClient.Do(req); respErr == nil {
				_ = resp.Body.Close()
			}
		}
	}

	return m.Status(), err
}

// EnsureValidToken returns a fresh access token, transparently refreshing and atomically
// persisting it when expired or within 60 seconds of expiry.
func (m *Manager) EnsureValidToken(ctx context.Context) (string, error) {
	m.stateMu.Lock()
	tok := m.token
	needsReconnect := m.cfg.NeedsReconnect
	now := m.opts.Now()
	m.stateMu.Unlock()

	if tok == nil {
		return "", ErrNotConnected
	}
	if needsReconnect {
		return "", ErrNeedsReconnect
	}
	if !tok.NeedsRefresh(now) {
		return tok.AccessToken, nil
	}
	return m.refreshToken(ctx, "")
}

// ForceRefreshToken refreshes the access token unconditionally unless another goroutine
// has already replaced failedAccessToken with a newer valid token.
func (m *Manager) ForceRefreshToken(ctx context.Context, failedAccessToken string) (string, error) {
	return m.refreshToken(ctx, failedAccessToken)
}

func (m *Manager) refreshToken(ctx context.Context, failedAccessToken string) (string, error) {
	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()

	m.stateMu.Lock()
	tok := m.token
	clientID := strings.TrimSpace(m.cfg.ClientID)
	clientSecret := strings.TrimSpace(m.cfg.ClientSecret)
	now := m.opts.Now()
	if tok == nil {
		m.stateMu.Unlock()
		return "", ErrNotConnected
	}
	if failedAccessToken != "" && tok.AccessToken != "" && tok.AccessToken != failedAccessToken && !tok.NeedsRefresh(now) {
		tokenStr := tok.AccessToken
		m.stateMu.Unlock()
		return tokenStr, nil
	}
	if failedAccessToken == "" && !tok.NeedsRefresh(now) && !m.cfg.NeedsReconnect {
		tokenStr := tok.AccessToken
		m.stateMu.Unlock()
		return tokenStr, nil
	}
	refreshTok := tok.RefreshToken
	m.stateMu.Unlock()

	if clientID == "" {
		return "", ErrNotConfigured
	}
	if refreshTok == "" {
		m.markNeedsReconnect("Отсутствует refresh_token. Нажмите «Переподключить».")
		return "", ErrNeedsReconnect
	}

	form := url.Values{
		"client_id":     {clientID},
		"refresh_token": {refreshTok},
		"grant_type":    {"refresh_token"},
	}
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}

	newTok, oauthErrCode, err := m.postTokenForm(ctx, form)
	if err != nil {
		if isPermanentOAuthError(oauthErrCode) {
			msg := fmt.Sprintf("Токен Google Drive истёк или был отозван (%s). Нажмите «Переподключить». Чтобы токен не сгорал каждые 7 дней, переведите приложение в статус In Production.", oauthErrCode)
			m.markNeedsReconnect(msg)
			return "", fmt.Errorf("%w: %v", ErrNeedsReconnect, err)
		}
		return "", err
	}

	m.stateMu.Lock()
	defer m.stateMu.Unlock()
	if newTok.RefreshToken == "" {
		newTok.RefreshToken = refreshTok
	}
	if m.token != nil && m.token.ObtainedAtMs > 0 {
		newTok.ObtainedAtMs = m.token.ObtainedAtMs
	}
	newTok.LastRefreshMs = m.opts.Now().UnixMilli()
	m.token = newTok
	m.cfg.NeedsReconnect = false
	m.cfg.LastError = ""
	if err := m.saveTokenLocked(); err != nil {
		return "", fmt.Errorf("сохранение обновлённого токена: %w", err)
	}
	_ = m.saveConfigLocked()
	return newTok.AccessToken, nil
}

func (m *Manager) markNeedsReconnect(msg string) {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()
	m.cfg.NeedsReconnect = true
	m.cfg.LastError = msg
	_ = m.saveConfigLocked()
}

func (m *Manager) exchangeCode(ctx context.Context, clientID, clientSecret, code, redirectURI, codeVerifier string) (*Token, error) {
	form := url.Values{
		"code":          {code},
		"client_id":     {clientID},
		"redirect_uri":  {redirectURI},
		"grant_type":    {"authorization_code"},
		"code_verifier": {codeVerifier},
	}
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}
	tok, _, err := m.postTokenForm(ctx, form)
	return tok, err
}

func (m *Manager) postTokenForm(ctx context.Context, form url.Values) (*Token, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.opts.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := m.opts.HTTPClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("запрос OAuth токена: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, "", fmt.Errorf("чтение ответа OAuth: %w", err)
	}

	var payload struct {
		AccessToken      string `json:"access_token"`
		RefreshToken     string `json:"refresh_token"`
		TokenType        string `json:"token_type"`
		Scope            string `json:"scope"`
		ExpiresIn        int64  `json:"expires_in"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, "", fmt.Errorf("разбор ответа OAuth (HTTP %d): %w", resp.StatusCode, err)
	}

	if resp.StatusCode >= 400 || payload.Error != "" {
		errCode := payload.Error
		if errCode == "" {
			errCode = fmt.Sprintf("http_%d", resp.StatusCode)
		}
		msg := payload.ErrorDescription
		if msg == "" {
			msg = payload.Error
		}
		if msg == "" {
			msg = string(body)
		}
		return nil, errCode, &APIError{
			StatusCode: resp.StatusCode,
			Code:       errCode,
			Message:    msg,
		}
	}

	if payload.AccessToken == "" {
		return nil, "", errors.New("сервер OAuth не вернул access_token")
	}

	now := m.opts.Now()
	expiresIn := payload.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 3600
	}
	tokenType := payload.TokenType
	if tokenType == "" {
		tokenType = "Bearer"
	}

	return &Token{
		AccessToken:  payload.AccessToken,
		RefreshToken: payload.RefreshToken,
		TokenType:    tokenType,
		Scope:        payload.Scope,
		ExpiryUnixMs: now.Add(time.Duration(expiresIn) * time.Second).UnixMilli(),
		ObtainedAtMs: now.UnixMilli(),
	}, "", nil
}

func isPermanentOAuthError(code string) bool {
	switch code {
	case "invalid_grant", "unauthorized_client", "invalid_client", "deleted_client":
		return true
	default:
		return false
	}
}

func buildAuthURL(baseAuthURL, scope, clientID, redirectURI, stateStr, codeChallenge string, forceAccountSelect bool) (string, error) {
	u, err := url.Parse(baseAuthURL)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(scope) == "" {
		scope = DriveScope
	}
	q := u.Query()
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("scope", scope)
	q.Set("state", stateStr)
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")
	q.Set("access_type", "offline")
	if forceAccountSelect {
		q.Set("prompt", "consent select_account")
	} else {
		q.Set("prompt", "consent")
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func randomBase64URL(byteLen int) (string, error) {
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func pkceChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func writeLoopbackHTML(w http.ResponseWriter, statusCode int, ok bool, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(statusCode)

	title := "MyRreader — Ошибка авторизации"
	badgeBg := "#FEECEC"
	badgeFg := "#B42318"
	badgeText := "Ошибка"
	if ok {
		title = "MyRreader — Google Drive подключён"
		badgeBg = "#E9F6EE"
		badgeFg = "#1A6B3C"
		badgeText = "Успешно"
	}

	page := fmt.Sprintf(`<!DOCTYPE html>
<html lang="ru">
<head>
  <meta charset="utf-8">
  <title>%s</title>
  <style>
    body { font-family: "Segoe UI", system-ui, sans-serif; background: #F5F6F8; color: #1B1E23; margin: 0; display: grid; place-items: center; min-height: 100vh; }
    .card { background: #FFFFFF; border: 1px solid #E2E5EA; border-radius: 12px; padding: 28px 32px; max-width: 440px; box-shadow: 0 12px 32px rgba(0,0,0,0.08); text-align: center; }
    .badge { display: inline-block; padding: 4px 12px; border-radius: 999px; background: %s; color: %s; font-size: 13px; font-weight: 600; margin-bottom: 12px; }
    h1 { margin: 0 0 10px; font-size: 20px; }
    p { margin: 0; color: #4A515C; font-size: 14px; line-height: 1.5; }
  </style>
</head>
<body>
  <div class="card">
    <div class="badge">%s</div>
    <h1>MyRreader</h1>
    <p>%s</p>
  </div>
</body>
</html>`, html.EscapeString(title), badgeBg, badgeFg, badgeText, html.EscapeString(message))

	_, _ = io.WriteString(w, page)
}

func openSystemBrowser(rawURL string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL).Start()
	case "darwin":
		return exec.Command("open", rawURL).Start()
	default:
		return exec.Command("xdg-open", rawURL).Start()
	}
}
