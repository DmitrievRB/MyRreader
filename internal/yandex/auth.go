package yandex

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"MyRreader/internal/sync/secrets"
	"MyRreader/internal/sync/transport"
)

const (
	// TransportID is the persistent identifier for the Yandex Disk transport.
	TransportID = "yandex"
	// DefaultOAuthBaseURL is the production Yandex OAuth host.
	DefaultOAuthBaseURL = "https://oauth.yandex.ru"
	// VerificationCodeRedirectURI is the fixed redirect URI for API/debug apps on Yandex OAuth.
	VerificationCodeRedirectURI = "https://oauth.yandex.ru/verification_code"
	// DefaultScope grants isolated app-folder access plus disk quota info.
	DefaultScope = "cloud_api:disk.app_folder cloud_api:disk.info"

	envClientID     = "MYRREADER_YANDEX_CLIENT_ID"
	envClientSecret = "MYRREADER_YANDEX_CLIENT_SECRET"

	tokenExpiryLeeway = 60 * time.Second
)

// Build-time defaults injected via -ldflags "-X MyRreader/internal/yandex.DefaultClientID=...".
// Never commit real credentials into source control.
var (
	DefaultClientID     = ""
	DefaultClientSecret = ""
)

// Credentials holds the OAuth client identifier and optional secret.
type Credentials struct {
	ClientID     string
	ClientSecret string
}

// ResolveCredentials resolves Yandex OAuth credentials in priority order:
// environment variables -> explicit overrides -> build-time ldflags defaults.
func ResolveCredentials(overrideClientID, overrideClientSecret string) Credentials {
	clientID := strings.TrimSpace(os.Getenv(envClientID))
	if clientID == "" {
		clientID = strings.TrimSpace(overrideClientID)
	}
	if clientID == "" {
		clientID = strings.TrimSpace(DefaultClientID)
	}

	clientSecret := strings.TrimSpace(os.Getenv(envClientSecret))
	if clientSecret == "" {
		clientSecret = strings.TrimSpace(overrideClientSecret)
	}
	if clientSecret == "" {
		clientSecret = strings.TrimSpace(DefaultClientSecret)
	}

	return Credentials{
		ClientID:     clientID,
		ClientSecret: clientSecret,
	}
}

// Token persists OAuth tokens for Yandex Disk inside secrets.Store.
type Token struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	TokenType    string `json:"token_type,omitempty"`
	ExpiresAt    int64  `json:"expires_at,omitempty"` // Unix ms; 0 means unknown/non-expiring
}

// IsExpired reports whether the access token is missing or within leeway of expiring.
func (t Token) IsExpired(now time.Time) bool {
	if strings.TrimSpace(t.AccessToken) == "" {
		return true
	}
	if t.ExpiresAt <= 0 {
		return false
	}
	return !now.Add(tokenExpiryLeeway).Before(time.UnixMilli(t.ExpiresAt))
}

// DeviceCodeResponse mirrors the JSON payload returned by POST /device/code.
type DeviceCodeResponse struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURL string `json:"verification_url"`
	Interval        int    `json:"interval"`
	ExpiresIn       int    `json:"expires_in"`
}

// AuthStatus summarizes the desktop Yandex OAuth state without exposing secret values.
type AuthStatus struct {
	Connected        bool   `json:"connected"`
	HasClientID      bool   `json:"hasClientId"`
	HasClientSecret  bool   `json:"hasClientSecret"`
	ExpiresAt        int64  `json:"expiresAt,omitempty"`
	PendingUserCode  string `json:"pendingUserCode,omitempty"`
	PendingVerifyURL string `json:"pendingVerifyUrl,omitempty"`
}

// PKCEPair holds a generated S256 code verifier and challenge pair.
type PKCEPair struct {
	Verifier  string `json:"verifier"`
	Challenge string `json:"challenge"`
}

// AuthOptions configures AuthManager.
type AuthOptions struct {
	Secrets      *secrets.Store
	ClientID     string
	ClientSecret string
	OAuthBaseURL string
	HTTPClient   *http.Client
	Now          func() time.Time
	SecretKey    string
}

type oauthTokenResponse struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	TokenType        string `json:"token_type"`
	ExpiresIn        int64  `json:"expires_in"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

// AuthManager handles Yandex OAuth Device Code Flow, PKCE verification_code flow,
// token refresh, and DPAPI-backed persistence via secrets.Store.
type AuthManager struct {
	mu           sync.Mutex
	secrets      *secrets.Store
	secretKey    string
	clientID     string
	clientSecret string
	oauthBaseURL string
	httpClient   *http.Client
	now          func() time.Time

	pendingUserCode  string
	pendingVerifyURL string
}

// NewAuthManager constructs an AuthManager with resolved credentials and safe defaults.
func NewAuthManager(opts AuthOptions) *AuthManager {
	creds := ResolveCredentials(opts.ClientID, opts.ClientSecret)
	base := strings.TrimRight(strings.TrimSpace(opts.OAuthBaseURL), "/")
	if base == "" {
		base = DefaultOAuthBaseURL
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	key := strings.TrimSpace(opts.SecretKey)
	if key == "" {
		key = TransportID
	}
	return &AuthManager{
		secrets:      opts.Secrets,
		secretKey:    key,
		clientID:     creds.ClientID,
		clientSecret: creds.ClientSecret,
		oauthBaseURL: base,
		httpClient:   httpClient,
		now:          nowFn,
	}
}

// Status returns the current authorization status without leaking secrets.
func (m *AuthManager) Status() AuthStatus {
	m.mu.Lock()
	defer m.mu.Unlock()

	st := AuthStatus{
		HasClientID:      m.clientID != "",
		HasClientSecret:  m.clientSecret != "",
		PendingUserCode:  m.pendingUserCode,
		PendingVerifyURL: m.pendingVerifyURL,
	}
	tok, ok, err := m.loadTokenLocked()
	if err == nil && ok && strings.TrimSpace(tok.AccessToken) != "" {
		st.Connected = true
		st.ExpiresAt = tok.ExpiresAt
	}
	return st
}

// ClearPending resets any stored in-memory Device Code prompt metadata.
func (m *AuthManager) ClearPending() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pendingUserCode = ""
	m.pendingVerifyURL = ""
}

// SetCredentials updates in-memory credentials (for advanced UI overrides).
func (m *AuthManager) SetCredentials(clientID, clientSecret string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clientID = strings.TrimSpace(clientID)
	m.clientSecret = strings.TrimSpace(clientSecret)
}

// StartDeviceAuth requests a device_code/user_code pair from POST /device/code.
func (m *AuthManager) StartDeviceAuth(ctx context.Context, deviceID, deviceName string) (*DeviceCodeResponse, error) {
	m.mu.Lock()
	clientID := m.clientID
	base := m.oauthBaseURL
	httpClient := m.httpClient
	m.mu.Unlock()

	if clientID == "" {
		return nil, fmt.Errorf("yandex oauth: client_id is not configured")
	}

	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("scope", DefaultScope)
	if id := strings.TrimSpace(deviceID); id != "" {
		form.Set("device_id", id)
	}
	if name := strings.TrimSpace(deviceName); name != "" {
		form.Set("device_name", name)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/device/code", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("yandex oauth: build device code request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: yandex device code: %v", transport.ErrOffline, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: read device code response: %v", transport.ErrOffline, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errPayload oauthTokenResponse
		_ = json.Unmarshal(body, &errPayload)
		return nil, fmt.Errorf("yandex oauth: device/code HTTP %d (%s)", resp.StatusCode, sanitizeOAuthError(errPayload.Error, errPayload.ErrorDescription))
	}

	var out DeviceCodeResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("yandex oauth: decode device/code response: %w", err)
	}
	if out.Interval <= 0 {
		out.Interval = 5
	}

	m.mu.Lock()
	m.pendingUserCode = out.UserCode
	m.pendingVerifyURL = out.VerificationURL
	m.mu.Unlock()
	return &out, nil
}

// PollDeviceToken polls POST /token with grant_type=device_code until authorization completes,
// fails fatally, or ctx is cancelled.
func (m *AuthManager) PollDeviceToken(ctx context.Context, deviceCode string, interval time.Duration) (Token, error) {
	code := strings.TrimSpace(deviceCode)
	if code == "" {
		return Token{}, fmt.Errorf("yandex oauth: empty device_code")
	}
	if interval <= 0 {
		interval = 5 * time.Second
	}

	for {
		m.mu.Lock()
		clientID := m.clientID
		clientSecret := m.clientSecret
		m.mu.Unlock()

		form := url.Values{}
		form.Set("grant_type", "device_code")
		form.Set("code", code)
		form.Set("client_id", clientID)
		if clientSecret != "" {
			form.Set("client_secret", clientSecret)
		}

		tokResp, statusCode, err := m.postToken(ctx, form)
		if err != nil {
			return Token{}, err
		}
		if statusCode >= 200 && statusCode < 300 && strings.TrimSpace(tokResp.AccessToken) != "" {
			tok := m.buildToken(tokResp, "")
			if err := m.saveTokenAndClearPending(tok); err != nil {
				return Token{}, err
			}
			return tok, nil
		}

		switch tokResp.Error {
		case "authorization_pending":
			// keep polling
		case "slow_down":
			interval += 5 * time.Second
		case "expired_token":
			m.ClearPending()
			return Token{}, fmt.Errorf("%w: yandex device code expired", transport.ErrUnauthorized)
		case "access_denied":
			m.ClearPending()
			return Token{}, fmt.Errorf("%w: yandex authorization denied", transport.ErrForbidden)
		default:
			m.ClearPending()
			return Token{}, fmt.Errorf("%w: yandex device token HTTP %d (%s)", transport.ErrUnauthorized, statusCode, sanitizeOAuthError(tokResp.Error, tokResp.ErrorDescription))
		}

		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return Token{}, ctx.Err()
		case <-timer.C:
		}
	}
}

// GeneratePKCE creates a cryptographically random RFC 7636 verifier and S256 challenge.
func GeneratePKCE() (PKCEPair, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return PKCEPair{}, fmt.Errorf("yandex oauth: generate pkce entropy: %w", err)
	}
	verifier := base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	return PKCEPair{Verifier: verifier, Challenge: challenge}, nil
}

// AuthorizeURL builds the fallback browser authorization URL with the fixed verification_code redirect URI.
func (m *AuthManager) AuthorizeURL(codeChallenge, state string) (string, error) {
	m.mu.Lock()
	clientID := m.clientID
	base := m.oauthBaseURL
	m.mu.Unlock()

	if clientID == "" {
		return "", fmt.Errorf("yandex oauth: client_id is not configured")
	}
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", VerificationCodeRedirectURI)
	q.Set("scope", DefaultScope)
	if ch := strings.TrimSpace(codeChallenge); ch != "" {
		q.Set("code_challenge", ch)
		q.Set("code_challenge_method", "S256")
	}
	if st := strings.TrimSpace(state); st != "" {
		q.Set("state", st)
	}
	return base + "/authorize?" + q.Encode(), nil
}

// ExchangeCode exchanges a manual verification_code (with optional PKCE verifier) for OAuth tokens.
func (m *AuthManager) ExchangeCode(ctx context.Context, code, codeVerifier string) (Token, error) {
	trimmedCode := strings.TrimSpace(code)
	if trimmedCode == "" {
		return Token{}, fmt.Errorf("yandex oauth: empty authorization code")
	}
	m.mu.Lock()
	clientID := m.clientID
	clientSecret := m.clientSecret
	m.mu.Unlock()

	if clientID == "" {
		return Token{}, fmt.Errorf("yandex oauth: client_id is not configured")
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", trimmedCode)
	form.Set("client_id", clientID)
	form.Set("redirect_uri", VerificationCodeRedirectURI)
	if v := strings.TrimSpace(codeVerifier); v != "" {
		form.Set("code_verifier", v)
	}
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}

	tokResp, statusCode, err := m.postToken(ctx, form)
	if err != nil {
		return Token{}, err
	}
	if statusCode < 200 || statusCode >= 300 || strings.TrimSpace(tokResp.AccessToken) == "" {
		return Token{}, fmt.Errorf("%w: yandex exchange code HTTP %d (%s)", transport.ErrUnauthorized, statusCode, sanitizeOAuthError(tokResp.Error, tokResp.ErrorDescription))
	}

	tok := m.buildToken(tokResp, "")
	if err := m.saveTokenAndClearPending(tok); err != nil {
		return Token{}, err
	}
	return tok, nil
}

// AccessToken returns a valid access token, refreshing once if expired and a refresh token is stored.
func (m *AuthManager) AccessToken(ctx context.Context) (string, error) {
	m.mu.Lock()
	tok, ok, err := m.loadTokenLocked()
	now := m.now()
	m.mu.Unlock()

	if err != nil {
		return "", err
	}
	if !ok || strings.TrimSpace(tok.AccessToken) == "" {
		return "", transport.ErrUnauthorized
	}
	if !tok.IsExpired(now) {
		return tok.AccessToken, nil
	}
	if strings.TrimSpace(tok.RefreshToken) == "" {
		return "", transport.ErrUnauthorized
	}
	refreshed, err := m.Refresh(ctx)
	if err != nil {
		return "", err
	}
	return refreshed.AccessToken, nil
}

// Refresh performs a single refresh_token exchange and persists the new token in secrets.Store.
func (m *AuthManager) Refresh(ctx context.Context) (Token, error) {
	m.mu.Lock()
	tok, ok, err := m.loadTokenLocked()
	clientID := m.clientID
	clientSecret := m.clientSecret
	m.mu.Unlock()

	if err != nil {
		return Token{}, err
	}
	if !ok || strings.TrimSpace(tok.RefreshToken) == "" {
		return Token{}, transport.ErrUnauthorized
	}
	if clientID == "" {
		return Token{}, fmt.Errorf("%w: yandex client_id is not configured", transport.ErrUnauthorized)
	}

	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", tok.RefreshToken)
	form.Set("client_id", clientID)
	if clientSecret != "" {
		form.Set("client_secret", clientSecret)
	}

	tokResp, statusCode, err := m.postToken(ctx, form)
	if err != nil {
		return Token{}, err
	}
	if statusCode < 200 || statusCode >= 300 || strings.TrimSpace(tokResp.AccessToken) == "" {
		if statusCode == http.StatusBadRequest || statusCode == http.StatusUnauthorized ||
			tokResp.Error == "invalid_grant" || tokResp.Error == "invalid_client" {
			return Token{}, fmt.Errorf("%w: yandex refresh failed (%s)", transport.ErrUnauthorized, sanitizeOAuthError(tokResp.Error, tokResp.ErrorDescription))
		}
		return Token{}, fmt.Errorf("yandex oauth: refresh HTTP %d (%s)", statusCode, sanitizeOAuthError(tokResp.Error, tokResp.ErrorDescription))
	}

	next := m.buildToken(tokResp, tok.RefreshToken)
	m.mu.Lock()
	saveErr := m.saveTokenLocked(next)
	m.mu.Unlock()
	if saveErr != nil {
		return Token{}, saveErr
	}
	return next, nil
}

// Disconnect deletes stored Yandex OAuth tokens from secrets.Store.
func (m *AuthManager) Disconnect() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pendingUserCode = ""
	m.pendingVerifyURL = ""
	if m.secrets == nil {
		return nil
	}
	return m.secrets.Delete(m.secretKey)
}

func (m *AuthManager) postToken(ctx context.Context, form url.Values) (oauthTokenResponse, int, error) {
	m.mu.Lock()
	base := m.oauthBaseURL
	httpClient := m.httpClient
	m.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/token", strings.NewReader(form.Encode()))
	if err != nil {
		return oauthTokenResponse{}, 0, fmt.Errorf("yandex oauth: build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := httpClient.Do(req)
	if err != nil {
		return oauthTokenResponse{}, 0, fmt.Errorf("%w: yandex token request: %v", transport.ErrOffline, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return oauthTokenResponse{}, resp.StatusCode, fmt.Errorf("%w: read token response: %v", transport.ErrOffline, err)
	}

	var parsed oauthTokenResponse
	if len(bytes.TrimSpace(body)) > 0 {
		_ = json.Unmarshal(body, &parsed)
	}
	return parsed, resp.StatusCode, nil
}

func (m *AuthManager) buildToken(resp oauthTokenResponse, fallbackRefresh string) Token {
	refresh := strings.TrimSpace(resp.RefreshToken)
	if refresh == "" {
		refresh = strings.TrimSpace(fallbackRefresh)
	}
	tokenType := strings.TrimSpace(resp.TokenType)
	if tokenType == "" {
		tokenType = "bearer"
	}
	var expiresAt int64
	if resp.ExpiresIn > 0 {
		expiresAt = m.now().Add(time.Duration(resp.ExpiresIn) * time.Second).UnixMilli()
	}
	return Token{
		AccessToken:  strings.TrimSpace(resp.AccessToken),
		RefreshToken: refresh,
		TokenType:    tokenType,
		ExpiresAt:    expiresAt,
	}
}

func (m *AuthManager) saveTokenAndClearPending(tok Token) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.saveTokenLocked(tok); err != nil {
		return err
	}
	m.pendingUserCode = ""
	m.pendingVerifyURL = ""
	return nil
}

func (m *AuthManager) loadTokenLocked() (Token, bool, error) {
	if m.secrets == nil {
		return Token{}, false, nil
	}
	var tok Token
	ok, err := m.secrets.Get(m.secretKey, &tok)
	if err != nil {
		if errors.Is(err, transport.ErrUnauthorized) {
			return Token{}, false, err
		}
		return Token{}, false, err
	}
	return tok, ok, nil
}

func (m *AuthManager) saveTokenLocked(tok Token) error {
	if m.secrets == nil {
		return nil
	}
	return m.secrets.Set(m.secretKey, tok)
}

func sanitizeOAuthError(code, desc string) string {
	code = strings.TrimSpace(code)
	desc = strings.TrimSpace(desc)
	if code == "" && desc == "" {
		return "unknown_error"
	}
	if desc == "" {
		return code
	}
	if code == "" {
		return desc
	}
	return code + ": " + desc
}

// maskSecret obscures tokens and client secrets before displaying in diagnostic logs.
func maskSecret(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) <= 6 {
		return "***"
	}
	return trimmed[:3] + "***" + trimmed[len(trimmed)-3:]
}
