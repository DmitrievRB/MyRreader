package directsync

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"MyRreader/internal/sync/transport"
)

const (
	// APIPrefix is the versioned LAN sync API base path.
	APIPrefix = "/api/sync/v1"
	// ProtocolVersion is reported by GET /api/sync/v1/ping.
	ProtocolVersion = 1
	// DefaultMaxUploadBytes caps single file uploads to 512 MiB.
	DefaultMaxUploadBytes int64 = 512 * 1024 * 1024
)

// ProfileHubTarget pairs an isolated LocalFolderTransport and HubCoordinator for a single profile's sync_hub/.
type ProfileHubTarget struct {
	ProfileID string
	HubDir    string
	Store     *transport.LocalFolderTransport
	Hub       *HubCoordinator
}

// HubResolver resolves the target (store, HubCoordinator) for an authenticated client's profileID.
type HubResolver func(profileID string) (*ProfileHubTarget, error)

// ServerConfig configures the local HTTPS direct sync hub server.
type ServerConfig struct {
	HubDir         string
	DeviceID       string
	DeviceName     string
	Identity       *TLSIdentity
	Pairing        *PairingManager
	Hub            *HubCoordinator
	ResolveHub     HubResolver
	MaxUploadBytes int64
	ListenIP       net.IP
	PreferredPort  int
}

// Server serves data/sync_hub/ over pinned TLS + Bearer auth for Android LAN sync.
type Server struct {
	cfg       ServerConfig
	store     *transport.LocalFolderTransport
	httpSrv   *http.Server
	listeners []net.Listener
	port      int
	listenIP  string
	mdns      *Advertiser

	mu      sync.Mutex
	running bool
}

type apiErrorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

type pingResponse struct {
	ProtocolVersion int    `json:"protocolVersion"`
	DeviceID        string `json:"deviceId"`
	DeviceName      string `json:"deviceName"`
	UsedBytes       int64  `json:"usedBytes"`
	TotalBytes      int64  `json:"totalBytes"`
	FreeBytes       int64  `json:"freeBytes"`
	QuotaKnown      bool   `json:"quotaKnown"`
}

type remoteFileDTO struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	MD5       string `json:"md5,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
	ModTimeMs int64  `json:"modTimeMs"`
	ETag      string `json:"etag,omitempty"`
	IsDir     bool   `json:"isDir"`
}

type listResponse struct {
	Items []remoteFileDTO `json:"items"`
}

type moveRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// NewServer constructs a direct sync Server isolated per profile hub directory.
func NewServer(cfg ServerConfig) (*Server, error) {
	if strings.TrimSpace(cfg.HubDir) == "" && cfg.ResolveHub == nil {
		return nil, fmt.Errorf("directsync: HubDir or ResolveHub is required")
	}
	if cfg.Pairing == nil {
		return nil, fmt.Errorf("directsync: PairingManager is required")
	}
	if cfg.Hub == nil {
		cfg.Hub = NewHubCoordinator(DefaultHubDebounce, nil)
	}
	if cfg.MaxUploadBytes <= 0 {
		cfg.MaxUploadBytes = DefaultMaxUploadBytes
	}
	var store *transport.LocalFolderTransport
	if strings.TrimSpace(cfg.HubDir) != "" {
		var err error
		store, err = transport.NewLocalFolderTransport(cfg.HubDir)
		if err != nil {
			return nil, fmt.Errorf("directsync: init hub store: %w", err)
		}
	}

	s := &Server{
		cfg:   cfg,
		store: store,
	}
	s.httpSrv = &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       90 * time.Second,
	}
	if cfg.Identity != nil {
		s.httpSrv.TLSConfig = &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{cfg.Identity.Certificate},
		}
	}
	return s, nil
}

// Store returns the LocalFolderTransport isolated to data/sync_hub/ for local PC Engine sync.
func (s *Server) Store() *transport.LocalFolderTransport {
	return s.store
}

// Handler builds the HTTP router for the LAN sync API (usable both in production and httptest.NewTLSServer).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(APIPrefix+"/pair", s.handlePair)
	mux.HandleFunc(APIPrefix+"/ping", s.withAuth(s.handlePing))
	mux.HandleFunc(APIPrefix+"/dir", s.withAuth(s.handleDir))
	mux.HandleFunc(APIPrefix+"/list", s.withAuth(s.handleList))
	mux.HandleFunc(APIPrefix+"/stat", s.withAuth(s.handleStat))
	mux.HandleFunc(APIPrefix+"/file", s.withAuth(s.handleFile))
	mux.HandleFunc(APIPrefix+"/move", s.withAuth(s.handleMove))
	mux.HandleFunc(APIPrefix+"/notify", s.withAuth(s.handleNotify))
	return mux
}

// Start binds listeners strictly on usable LAN IPv4 interfaces (never virtual/VPN), starts TLS serving,
// and starts pure-Go mDNS advertisement.
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil
	}
	if s.cfg.Identity == nil {
		return fmt.Errorf("directsync: TLS identity is required to start server")
	}

	ifaces, err := SelectLANInterfaces()
	if err != nil {
		return err
	}
	var primaryIP net.IP
	if s.cfg.ListenIP != nil {
		primaryIP = s.cfg.ListenIP
	} else if len(ifaces) > 0 {
		primaryIP = ifaces[0].IP
	}
	if primaryIP == nil {
		return fmt.Errorf("не найден активный Wi-Fi или Ethernet интерфейс локальной сети")
	}

	prefPort := s.cfg.PreferredPort
	if prefPort <= 0 {
		prefPort = DefaultPort
	}
	ln, port, err := PickListenPort(primaryIP, prefPort)
	if err != nil {
		return err
	}
	listeners := []net.Listener{ln}

	// Bind the same port on additional physical LAN adapters (e.g. Ethernet + Wi-Fi) if present,
	// while never binding virtual/VPN interfaces or 0.0.0.0.
	for _, nic := range ifaces {
		if nic.IP.Equal(primaryIP) {
			continue
		}
		if extraLn, _, err := PickListenPort(nic.IP, port); err == nil {
			listeners = append(listeners, extraLn)
		}
	}

	s.listeners = listeners
	s.port = port
	s.listenIP = primaryIP.String()
	s.running = true

	for _, l := range listeners {
		tlsLn := tls.NewListener(l, s.httpSrv.TLSConfig.Clone())
		go func(listener net.Listener) {
			_ = s.httpSrv.Serve(listener)
		}(tlsLn)
	}

	instanceName := "Istochnik"
	if s.cfg.DeviceID != "" {
		suffix := s.cfg.DeviceID
		if len(suffix) > 8 {
			suffix = suffix[:8]
		}
		instanceName = "Istochnik-" + suffix
	}
	if adv, err := StartMDNS(instanceName, s.cfg.DeviceID, port, ifaces); err == nil {
		s.mdns = adv
	}

	return nil
}

// Stop shuts down mDNS, closes all listeners, and stops the HTTP server cleanly.
func (s *Server) Stop(ctx context.Context) error {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return nil
	}
	s.running = false
	mdnsAdv := s.mdns
	s.mdns = nil
	listeners := s.listeners
	s.listeners = nil
	s.port = 0
	s.listenIP = ""
	s.mu.Unlock()

	if mdnsAdv != nil {
		mdnsAdv.Stop()
	}
	var firstErr error
	if s.httpSrv != nil {
		if err := s.httpSrv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			firstErr = err
		}
	}
	for _, l := range listeners {
		_ = l.Close()
	}
	return firstErr
}

// AddrInfo returns the running status, primary IPv4 address, and port.
func (s *Server) AddrInfo() (running bool, ip string, port int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running, s.listenIP, s.port
}

type authClientContextKey struct{}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		client, ok := s.cfg.Pairing.ValidateBearer(r.Header.Get("Authorization"))
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется авторизация")
			return
		}
		ctx := context.WithValue(r.Context(), authClientContextKey{}, client)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) resolveTarget(ctx context.Context) (*ProfileHubTarget, error) {
	profileID := DefaultProfileID
	if client, ok := ctx.Value(authClientContextKey{}).(PairedClient); ok {
		profileID = client.EffectiveProfileID()
	}
	if s.cfg.ResolveHub != nil {
		target, err := s.cfg.ResolveHub(profileID)
		if err != nil {
			return nil, err
		}
		if target == nil || target.Store == nil {
			return nil, fmt.Errorf("%w: hub target unavailable for profile %s", transport.ErrNotFound, profileID)
		}
		if target.Hub == nil {
			target.Hub = s.cfg.Hub
		}
		return target, nil
	}
	return &ProfileHubTarget{
		ProfileID: profileID,
		HubDir:    s.cfg.HubDir,
		Store:     s.store,
		Hub:       s.cfg.Hub,
	}, nil
}

func (s *Server) handlePair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	defer r.Body.Close()

	var req PairExchangeRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}

	remoteKey := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		remoteKey = host
	}

	resp, err := s.cfg.Pairing.Exchange(req, remoteKey)
	if err != nil {
		switch {
		case errors.Is(err, ErrPairRateLimited):
			writeError(w, http.StatusTooManyRequests, "rate_limited", err.Error())
		case errors.Is(err, ErrPairRegenerated):
			writeError(w, http.StatusUnauthorized, "pair_regenerated", err.Error())
		case errors.Is(err, ErrPairExpired), errors.Is(err, ErrPairInvalid):
			writeError(w, http.StatusUnauthorized, "unauthorized", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "internal", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	target, err := s.resolveTarget(r.Context())
	if err != nil {
		writeTransportError(w, err)
		return
	}
	target.Hub.RLock()
	defer target.Hub.RUnlock()

	if _, err := target.Store.Ping(r.Context()); err != nil {
		writeTransportError(w, err)
		return
	}
	used, total, known := diskQuotaForDir(target.HubDir)
	free := int64(0)
	if known && total >= used {
		free = total - used
	}
	writeJSON(w, http.StatusOK, pingResponse{
		ProtocolVersion: ProtocolVersion,
		DeviceID:        s.cfg.DeviceID,
		DeviceName:      s.cfg.DeviceName,
		UsedBytes:       used,
		TotalBytes:      total,
		FreeBytes:       free,
		QuotaKnown:      known,
	})
}

func (s *Server) handleDir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	cleanDir, err := extractSafeRelPath(r, "path", true)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
		return
	}
	target, err := s.resolveTarget(r.Context())
	if err != nil {
		writeTransportError(w, err)
		return
	}

	target.Hub.Lock()
	defer target.Hub.Unlock()
	if err := target.Store.EnsureDir(r.Context(), cleanDir); err != nil {
		writeTransportError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	cleanDir, err := extractSafeRelPath(r, "dir", true)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
		return
	}
	target, err := s.resolveTarget(r.Context())
	if err != nil {
		writeTransportError(w, err)
		return
	}

	target.Hub.RLock()
	defer target.Hub.RUnlock()
	items, err := target.Store.List(r.Context(), cleanDir)
	if err != nil {
		writeTransportError(w, err)
		return
	}
	dtos := make([]remoteFileDTO, 0, len(items))
	for _, it := range items {
		dtos = append(dtos, toRemoteFileDTO(it))
	}
	writeJSON(w, http.StatusOK, listResponse{Items: dtos})
}

func (s *Server) handleStat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	cleanPath, err := extractSafeRelPath(r, "path", false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
		return
	}
	target, err := s.resolveTarget(r.Context())
	if err != nil {
		writeTransportError(w, err)
		return
	}

	target.Hub.RLock()
	defer target.Hub.RUnlock()
	rf, err := target.Store.Stat(r.Context(), cleanPath)
	if err != nil {
		writeTransportError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toRemoteFileDTO(rf))
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	cleanPath, err := extractSafeRelPath(r, "path", false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
		return
	}
	target, err := s.resolveTarget(r.Context())
	if err != nil {
		writeTransportError(w, err)
		return
	}

	switch r.Method {
	case http.MethodGet:
		target.Hub.RLock()
		rc, rf, err := target.Store.Open(r.Context(), cleanPath)
		if err != nil {
			target.Hub.RUnlock()
			writeTransportError(w, err)
			return
		}
		dto := toRemoteFileDTO(rf)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", dto.Size))
		if dto.ETag != "" {
			w.Header().Set("ETag", dto.ETag)
		}
		if dto.MD5 != "" {
			w.Header().Set("X-File-MD5", dto.MD5)
		}
		if dto.SHA256 != "" {
			w.Header().Set("X-File-SHA256", dto.SHA256)
		}
		w.Header().Set("X-File-ModTime", fmt.Sprintf("%d", dto.ModTimeMs))
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, rc)
		_ = rc.Close()
		target.Hub.RUnlock()

	case http.MethodPut:
		s.handlePutFile(w, r, target, cleanPath)

	case http.MethodDelete:
		target.Hub.Lock()
		err := target.Store.Delete(r.Context(), cleanPath)
		target.Hub.Unlock()
		if err != nil {
			writeTransportError(w, err)
			return
		}
		target.Hub.NotifyMutated()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	}
}

func (s *Server) handlePutFile(w http.ResponseWriter, r *http.Request, target *ProfileHubTarget, cleanPath string) {
	if r.ContentLength > s.cfg.MaxUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "file exceeds upload size limit")
		return
	}

	// Spool upload to a temporary file outside RAM so large books stream smoothly.
	tmpDir := filepath.Join(target.HubDir, ".upload-tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	tmpFile, err := os.CreateTemp(tmpDir, "put-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	tmpName := tmpFile.Name()
	defer func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpName)
	}()

	limited := http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadBytes)
	size, err := io.Copy(tmpFile, limited)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "file exceeds upload size limit")
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if _, err := tmpFile.Seek(0, io.SeekStart); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}

	ifMatch := strings.TrimSpace(r.Header.Get("If-Match"))

	target.Hub.Lock()
	if ifMatch != "" {
		existing, statErr := target.Store.Stat(r.Context(), cleanPath)
		if statErr != nil {
			target.Hub.Unlock()
			if errors.Is(statErr, transport.ErrNotFound) {
				writeError(w, http.StatusConflict, "conflict", "precondition failed: file does not exist")
				return
			}
			writeTransportError(w, statErr)
			return
		}
		curETag := computeStrongETag(existing)
		if curETag != ifMatch && existing.ETag != ifMatch {
			target.Hub.Unlock()
			writeError(w, http.StatusConflict, "conflict", "etag mismatch")
			return
		}
	}

	rf, putErr := target.Store.Put(r.Context(), cleanPath, tmpFile, size, transport.PutOptions{})
	target.Hub.Unlock()
	if putErr != nil {
		writeTransportError(w, putErr)
		return
	}
	target.Hub.NotifyMutated()
	dto := toRemoteFileDTO(rf)
	if dto.ETag != "" {
		w.Header().Set("ETag", dto.ETag)
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleMove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	defer r.Body.Close()

	var req moveRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON payload")
		return
	}
	srcClean, err := validateDirectRelPath(req.From, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
		return
	}
	dstClean, err := validateDirectRelPath(req.To, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
		return
	}
	target, err := s.resolveTarget(r.Context())
	if err != nil {
		writeTransportError(w, err)
		return
	}

	target.Hub.Lock()
	moveErr := target.Store.Move(r.Context(), srcClean, dstClean)
	target.Hub.Unlock()
	if moveErr != nil {
		writeTransportError(w, moveErr)
		return
	}
	target.Hub.NotifyMutated()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleNotify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	target, err := s.resolveTarget(r.Context())
	if err != nil {
		writeTransportError(w, err)
		return
	}
	target.Hub.TriggerImmediate()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func toRemoteFileDTO(rf transport.RemoteFile) remoteFileDTO {
	return remoteFileDTO{
		Path:      rf.Path,
		Name:      rf.Name,
		Size:      rf.Size,
		MD5:       rf.MD5,
		SHA256:    rf.SHA256,
		ModTimeMs: rf.ModTime.UnixMilli(),
		ETag:      computeStrongETag(rf),
		IsDir:     rf.IsDir,
	}
}

func computeStrongETag(rf transport.RemoteFile) string {
	if rf.IsDir {
		return ""
	}
	if rf.SHA256 != "" {
		return fmt.Sprintf("%s-%d", rf.SHA256, rf.Size)
	}
	return rf.ETag
}

func extractSafeRelPath(r *http.Request, param string, allowEmpty bool) (string, error) {
	if strings.Contains(r.URL.RawQuery, ";") {
		return "", fmt.Errorf("%w: semicolon not allowed in query", transport.ErrInvalidPath)
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return "", fmt.Errorf("%w: malformed query", transport.ErrInvalidPath)
	}
	vals, exists := q[param]
	if len(vals) > 1 {
		return "", fmt.Errorf("%w: duplicate query param %s", transport.ErrInvalidPath, param)
	}
	raw := ""
	if exists && len(vals) == 1 {
		raw = vals[0]
	}
	return validateDirectRelPath(raw, allowEmpty)
}

func validateDirectRelPath(raw string, allowEmpty bool) (string, error) {
	if raw == "" {
		if allowEmpty {
			return "", nil
		}
		return "", fmt.Errorf("%w: empty path", transport.ErrInvalidPath)
	}
	lower := strings.ToLower(raw)
	// Reject double-encoded traversal / control sequences still present after single URL-decoding.
	for _, seq := range []string{"%2e", "%2f", "%5c", "%00", "%25"} {
		if strings.Contains(lower, seq) {
			return "", fmt.Errorf("%w: encoded sequence %s not allowed", transport.ErrInvalidPath, seq)
		}
	}
	// Reject Unicode lookalike path separators/dots (fullwidth dot/slash/backslash/colon).
	for _, r := range raw {
		switch r {
		case '\uFF0E', '\uFF0F', '\uFF3C', '\uFF1A', '\u2024', '\u2215':
			return "", fmt.Errorf("%w: disallowed unicode path character", transport.ErrInvalidPath)
		}
	}
	if allowEmpty {
		return transport.CleanRelDir(raw)
	}
	return transport.CleanRelPath(raw)
}

func writeTransportError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, transport.ErrInvalidPath):
		writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
	case errors.Is(err, transport.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, transport.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthorized", err.Error())
	case errors.Is(err, transport.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, transport.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, transport.ErrQuotaExceeded):
		writeError(w, http.StatusInsufficientStorage, "quota_exceeded", err.Error())
	case errors.Is(err, transport.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, "rate_limited", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	}
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, apiErrorBody{
		Code:  code,
		Error: msg,
	})
}

func writeJSON(w http.ResponseWriter, status int, val any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(val)
}
