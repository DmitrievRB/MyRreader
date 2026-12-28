package directsync

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"MyRreader/internal/sync/secrets"
	"MyRreader/internal/sync/transport"
	qrcode "github.com/skip2/go-qrcode"
)

const (
	// PairTokenTTL defines the lifetime of a one-time pairing token and 6-digit code.
	PairTokenTTL = 5 * time.Minute
	// MaxPairAttempts limits wrong code/token attempts before regenerating the pairing secret.
	MaxPairAttempts = 5
	// PairRateWindow and MaxPairRequestsPerWindow throttle brute-force attempts against /pair.
	PairRateWindow           = 1 * time.Minute
	MaxPairRequestsPerWindow = 12

	pairedClientsSecretID = "direct_clients"
)

var (
	// ErrPairExpired indicates the active pairing session expired or does not exist.
	ErrPairExpired = errors.New("pairing session expired or inactive")
	// ErrPairInvalid indicates an incorrect pairing code or token.
	ErrPairInvalid = errors.New("invalid pairing token or code")
	// ErrPairRegenerated indicates the limit of failed attempts was reached and a new code was issued.
	ErrPairRegenerated = errors.New("too many invalid attempts, pairing code regenerated")
	// ErrPairRateLimited indicates too many /pair requests in the rate-limit window.
	ErrPairRateLimited = errors.New("too many pairing requests")
)

// QRPayload matches §6.4 TZ: {v:1, ip, port, pairToken, deviceId, deviceName, certFp}.
type QRPayload struct {
	V          int    `json:"v"`
	IP         string `json:"ip"`
	Port       int    `json:"port"`
	PairToken  string `json:"pairToken"`
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	CertFp     string `json:"certFp"`
}

// DefaultProfileID is used when PairedClient.ProfileID is empty (legacy pre-P2 clients).
const DefaultProfileID = "default"

// PairingSession exposes non-secret UI info and QR image for Step 2 pairing.
type PairingSession struct {
	ProfileID  string    `json:"profileId,omitempty"`
	IP         string    `json:"ip"`
	Port       int       `json:"port"`
	PairToken  string    `json:"pairToken"`
	Code       string    `json:"code"`
	DeviceID   string    `json:"deviceId"`
	DeviceName string    `json:"deviceName"`
	CertFp     string    `json:"certFp"`
	SAS        string    `json:"sas"`
	QRJson     string    `json:"qrJson"`
	QRDataURL  string    `json:"qrDataUrl"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

// PairExchangeRequest is sent by Android to POST /api/sync/v1/pair.
type PairExchangeRequest struct {
	PairToken      string `json:"pairToken,omitempty"`
	Code           string `json:"code,omitempty"`
	ClientDeviceID string `json:"clientDeviceId"`
	ClientName     string `json:"clientName"`
}

// PairExchangeResponse is returned by POST /api/sync/v1/pair upon success.
type PairExchangeResponse struct {
	SharedSecret string `json:"sharedSecret"`
	DeviceID     string `json:"deviceId"`
	DeviceName   string `json:"deviceName"`
	CertFp       string `json:"certFp"`
	SAS          string `json:"sas"`
}

// PairedClient represents an authorized Android client stored in DPAPI secrets.
type PairedClient struct {
	DeviceID   string `json:"deviceId"`
	Name       string `json:"name"`
	ProfileID  string `json:"profileId,omitempty"`
	SecretHash string `json:"secretHash"`
	PairedAtMs int64  `json:"pairedAtMs"`
}

// EffectiveProfileID returns the client's normalized profile ID ("default" when empty).
func (c PairedClient) EffectiveProfileID() string {
	return normalizeProfileID(c.ProfileID)
}

func normalizeProfileID(profileID string) string {
	id := strings.TrimSpace(profileID)
	if id == "" {
		return DefaultProfileID
	}
	return id
}

// PairingManager manages one-time pairing sessions, rate-limiting, client Bearer validation, and revocation.
type PairingManager struct {
	mu      sync.Mutex
	store   *secrets.Store
	now     func() time.Time
	session *PairingSession
	failed  int
	reqLog  map[string][]time.Time
	clients map[string]PairedClient
	onPair  func(PairedClient)
}

// NewPairingManager constructs a PairingManager backed by store (DPAPI in production) and loads persisted clients.
func NewPairingManager(store *secrets.Store, now func() time.Time) *PairingManager {
	if now == nil {
		now = time.Now
	}
	pm := &PairingManager{
		store:   store,
		now:     now,
		reqLog:  make(map[string][]time.Time),
		clients: make(map[string]PairedClient),
	}
	pm.loadClientsLocked()
	return pm
}

// SetOnPaired registers an optional callback invoked when a client completes pairing.
func (pm *PairingManager) SetOnPaired(fn func(PairedClient)) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.onPair = fn
}

func (pm *PairingManager) loadClientsLocked() {
	if pm.store == nil {
		return
	}
	var saved map[string]PairedClient
	ok, err := pm.store.Get(pairedClientsSecretID, &saved)
	if err != nil {
		if errors.Is(err, transport.ErrUnauthorized) {
			pm.clients = make(map[string]PairedClient)
		}
		return
	}
	if ok && saved != nil {
		for id, c := range saved {
			c.ProfileID = normalizeProfileID(c.ProfileID)
			saved[id] = c
		}
		pm.clients = saved
	}
}

func (pm *PairingManager) persistClientsLocked() error {
	if pm.store == nil {
		return nil
	}
	return pm.store.Set(pairedClientsSecretID, pm.clients)
}

// StartSession creates (or replaces) the active single-use pairing session bound to the default profile.
func (pm *PairingManager) StartSession(ip string, port int, deviceID, deviceName, certFp string) (*PairingSession, error) {
	return pm.StartSessionForProfile(DefaultProfileID, ip, port, deviceID, deviceName, certFp)
}

// StartSessionForProfile creates (or replaces) the active single-use pairing session bound to profileID.
func (pm *PairingManager) StartSessionForProfile(profileID, ip string, port int, deviceID, deviceName, certFp string) (*PairingSession, error) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	return pm.createSessionLocked(profileID, ip, port, deviceID, deviceName, certFp)
}

// ActiveSession returns a copy of the active pairing session if present and unexpired.
func (pm *PairingManager) ActiveSession() (*PairingSession, bool) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if pm.session == nil || pm.now().After(pm.session.ExpiresAt) {
		pm.session = nil
		return nil, false
	}
	cp := *pm.session
	return &cp, true
}

func (pm *PairingManager) createSessionLocked(profileID, ip string, port int, deviceID, deviceName, certFp string) (*PairingSession, error) {
	tokenBytes := make([]byte, 16)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, fmt.Errorf("pairing token rand: %w", err)
	}
	pairToken := hex.EncodeToString(tokenBytes)

	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return nil, fmt.Errorf("pairing code rand: %w", err)
	}
	code := fmt.Sprintf("%06d", n.Int64())

	payload := QRPayload{
		V:          1,
		IP:         strings.TrimSpace(ip),
		Port:       port,
		PairToken:  pairToken,
		DeviceID:   strings.TrimSpace(deviceID),
		DeviceName: strings.TrimSpace(deviceName),
		CertFp:     strings.TrimSpace(certFp),
	}
	rawJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	pngBytes, err := qrcode.Encode(string(rawJSON), qrcode.Medium, 256)
	if err != nil {
		return nil, fmt.Errorf("encode qr: %w", err)
	}
	qrDataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	sess := &PairingSession{
		ProfileID:  normalizeProfileID(profileID),
		IP:         payload.IP,
		Port:       payload.Port,
		PairToken:  pairToken,
		Code:       code,
		DeviceID:   payload.DeviceID,
		DeviceName: payload.DeviceName,
		CertFp:     payload.CertFp,
		SAS:        FormatSAS(payload.CertFp),
		QRJson:     string(rawJSON),
		QRDataURL:  qrDataURL,
		ExpiresAt:  pm.now().Add(PairTokenTTL),
	}
	pm.session = sess
	pm.failed = 0
	cp := *sess
	return &cp, nil
}

// Exchange validates a pairing token or 6-digit code, enforces TTL, rate-limit, and 5-attempt cap,
// and issues a permanent 32-byte CSPRNG sharedSecret for the client device.
func (pm *PairingManager) Exchange(req PairExchangeRequest, remoteKey string) (*PairExchangeResponse, error) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	now := pm.now()
	if !pm.allowRequestLocked(remoteKey, now) {
		return nil, ErrPairRateLimited
	}

	if pm.session == nil || now.After(pm.session.ExpiresAt) {
		pm.session = nil
		return nil, ErrPairExpired
	}

	tok := strings.TrimSpace(req.PairToken)
	code := strings.TrimSpace(req.Code)
	matched := false
	if tok != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(pm.session.PairToken)) == 1 {
		matched = true
	} else if code != "" && subtle.ConstantTimeCompare([]byte(code), []byte(pm.session.Code)) == 1 {
		matched = true
	}

	if !matched {
		pm.failed++
		if pm.failed >= MaxPairAttempts {
			_, _ = pm.createSessionLocked(
				pm.session.ProfileID,
				pm.session.IP,
				pm.session.Port,
				pm.session.DeviceID,
				pm.session.DeviceName,
				pm.session.CertFp,
			)
			return nil, ErrPairRegenerated
		}
		return nil, ErrPairInvalid
	}

	clientID := strings.TrimSpace(req.ClientDeviceID)
	if clientID == "" {
		b := make([]byte, 12)
		if _, err := rand.Read(b); err == nil {
			clientID = "android-" + hex.EncodeToString(b)
		}
	}
	clientName := strings.TrimSpace(req.ClientName)
	if clientName == "" {
		clientName = "Android-устройство"
	}

	secretBytes := make([]byte, 32)
	if _, err := rand.Read(secretBytes); err != nil {
		return nil, fmt.Errorf("generate shared secret: %w", err)
	}
	sharedSecret := base64.RawURLEncoding.EncodeToString(secretBytes)

	client := PairedClient{
		DeviceID:   clientID,
		Name:       clientName,
		ProfileID:  normalizeProfileID(pm.session.ProfileID),
		SecretHash: hashBearerSecret(sharedSecret),
		PairedAtMs: now.UnixMilli(),
	}
	pm.clients[clientID] = client
	if err := pm.persistClientsLocked(); err != nil {
		delete(pm.clients, clientID)
		return nil, err
	}

	resp := &PairExchangeResponse{
		SharedSecret: sharedSecret,
		DeviceID:     pm.session.DeviceID,
		DeviceName:   pm.session.DeviceName,
		CertFp:       pm.session.CertFp,
		SAS:          pm.session.SAS,
	}
	// Single-use pairing token: invalidate session immediately after successful exchange.
	pm.session = nil
	pm.failed = 0

	cb := pm.onPair
	if cb != nil {
		go cb(client)
	}
	return resp, nil
}

func (pm *PairingManager) allowRequestLocked(remoteKey string, now time.Time) bool {
	key := strings.TrimSpace(remoteKey)
	if key == "" {
		key = "_default"
	}
	cutoff := now.Add(-PairRateWindow)
	hist := pm.reqLog[key]
	kept := hist[:0]
	for _, ts := range hist {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= MaxPairRequestsPerWindow {
		pm.reqLog[key] = kept
		return false
	}
	kept = append(kept, now)
	pm.reqLog[key] = kept
	return true
}

// ValidateBearer verifies an HTTP Authorization header (`Bearer <sharedSecret>`) in constant time.
func (pm *PairingManager) ValidateBearer(authHeader string) (PairedClient, bool) {
	const prefix = "Bearer "
	if len(authHeader) <= len(prefix) || !strings.EqualFold(authHeader[:len(prefix)], prefix) {
		return PairedClient{}, false
	}
	token := strings.TrimSpace(authHeader[len(prefix):])
	if token == "" {
		return PairedClient{}, false
	}
	candidateHash := hashBearerSecret(token)

	pm.mu.Lock()
	defer pm.mu.Unlock()
	for _, c := range pm.clients {
		if subtle.ConstantTimeCompare([]byte(candidateHash), []byte(c.SecretHash)) == 1 {
			c.ProfileID = normalizeProfileID(c.ProfileID)
			return c, true
		}
	}
	return PairedClient{}, false
}

// Revoke removes a paired device immediately so its Bearer token is rejected on subsequent calls.
func (pm *PairingManager) Revoke(deviceID string) error {
	id := strings.TrimSpace(deviceID)
	if id == "" {
		return nil
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if _, ok := pm.clients[id]; !ok {
		return nil
	}
	delete(pm.clients, id)
	return pm.persistClientsLocked()
}

// RevokeForProfile removes a paired device only if it belongs to profileID.
func (pm *PairingManager) RevokeForProfile(profileID, deviceID string) error {
	id := strings.TrimSpace(deviceID)
	if id == "" {
		return nil
	}
	target := normalizeProfileID(profileID)
	pm.mu.Lock()
	defer pm.mu.Unlock()
	c, ok := pm.clients[id]
	if !ok || normalizeProfileID(c.ProfileID) != target {
		return nil
	}
	delete(pm.clients, id)
	return pm.persistClientsLocked()
}

// ListClients returns a snapshot of paired clients (without secret hashes).
func (pm *PairingManager) ListClients() []PairedClient {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	out := make([]PairedClient, 0, len(pm.clients))
	for _, c := range pm.clients {
		out = append(out, PairedClient{
			DeviceID:   c.DeviceID,
			Name:       c.Name,
			ProfileID:  normalizeProfileID(c.ProfileID),
			PairedAtMs: c.PairedAtMs,
		})
	}
	return out
}

// ListClientsForProfile returns a snapshot of paired clients belonging to profileID (without secret hashes).
func (pm *PairingManager) ListClientsForProfile(profileID string) []PairedClient {
	target := normalizeProfileID(profileID)
	pm.mu.Lock()
	defer pm.mu.Unlock()
	out := make([]PairedClient, 0)
	for _, c := range pm.clients {
		if normalizeProfileID(c.ProfileID) != target {
			continue
		}
		out = append(out, PairedClient{
			DeviceID:   c.DeviceID,
			Name:       c.Name,
			ProfileID:  target,
			PairedAtMs: c.PairedAtMs,
		})
	}
	return out
}

func hashBearerSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}
