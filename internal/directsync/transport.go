package directsync

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"MyRreader/internal/sync/transport"
)

// ClientConfig configures DirectLanTransport against a PC direct sync hub.
type ClientConfig struct {
	BaseURL      string
	SharedSecret string
	CertFp       string // lowercase SHA-256 hex fingerprint of server leaf certificate
	HTTPClient   *http.Client
}

// DirectLanTransport implements transport.Transport over pinned TLS + Bearer auth.
type DirectLanTransport struct {
	baseURL      string
	sharedSecret string
	client       *http.Client
}

// NewDirectLanTransport creates a DirectLanTransport with SHA-256 certificate pinning.
func NewDirectLanTransport(cfg ClientConfig) (*DirectLanTransport, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		return nil, fmt.Errorf("directsync: empty BaseURL")
	}
	client := cfg.HTTPClient
	if client == nil {
		tlsCfg := NewPinnedTLSConfig(cfg.CertFp)
		client = &http.Client{
			Timeout: 60 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig:       tlsCfg,
				ResponseHeaderTimeout: 15 * time.Second,
			},
		}
	}
	return &DirectLanTransport{
		baseURL:      base,
		sharedSecret: strings.TrimSpace(cfg.SharedSecret),
		client:       client,
	}, nil
}

// NewPinnedTLSConfig returns a TLS config that verifies the peer leaf certificate SHA-256 fingerprint
// instead of hostname SANs (allowing seamless DHCP IP rediscovery).
func NewPinnedTLSConfig(expectedCertFp string) *tls.Config {
	expected := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(expectedCertFp, ":", "")))
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		// We perform strict SHA-256 leaf fingerprint pinning in VerifyPeerCertificate.
		InsecureSkipVerify: true, //nolint:gosec
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("directsync: server presented no certificate")
			}
			if expected == "" {
				return errors.New("directsync: missing pinned certificate fingerprint")
			}
			actual := ComputeCertFingerprint(rawCerts[0])
			if actual != expected {
				return fmt.Errorf("directsync: certificate fingerprint mismatch (got %s, want %s)", actual, expected)
			}
			return nil
		},
	}
}

// ID implements transport.Transport.
func (t *DirectLanTransport) ID() string { return "direct" }

// DisplayName implements transport.Transport.
func (t *DirectLanTransport) DisplayName() string { return "Прямая связь по Wi-Fi" }

// Capabilities implements transport.Transport.
func (t *DirectLanTransport) Capabilities() transport.Capabilities {
	return transport.Capabilities{
		ContentMD5:       true,
		ContentSHA256:    true,
		Quota:            true,
		ConditionalWrite: true,
		NativeMove:       true,
	}
}

// Ping implements transport.Transport.
func (t *DirectLanTransport) Ping(ctx context.Context) (transport.Quota, error) {
	req, err := t.newRequest(ctx, http.MethodGet, APIPrefix+"/ping", nil)
	if err != nil {
		return transport.Quota{}, err
	}
	resp, err := t.do(req)
	if err != nil {
		return transport.Quota{}, err
	}
	defer resp.Body.Close()

	var body pingResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return transport.Quota{}, err
	}
	return transport.Quota{
		UsedBytes:  body.UsedBytes,
		TotalBytes: body.TotalBytes,
		Known:      body.QuotaKnown,
	}, nil
}

// EnsureDir implements transport.Transport.
func (t *DirectLanTransport) EnsureDir(ctx context.Context, relDir string) error {
	clean, err := transport.CleanRelDir(relDir)
	if err != nil {
		return err
	}
	u := APIPrefix + "/dir?path=" + url.QueryEscape(clean)
	req, err := t.newRequest(ctx, http.MethodPost, u, nil)
	if err != nil {
		return err
	}
	resp, err := t.do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

// List implements transport.Transport.
func (t *DirectLanTransport) List(ctx context.Context, relDir string) ([]transport.RemoteFile, error) {
	clean, err := transport.CleanRelDir(relDir)
	if err != nil {
		return nil, err
	}
	u := APIPrefix + "/list?dir=" + url.QueryEscape(clean)
	req, err := t.newRequest(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := t.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var body listResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	out := make([]transport.RemoteFile, 0, len(body.Items))
	for _, it := range body.Items {
		out = append(out, fromRemoteFileDTO(it))
	}
	return out, nil
}

// Stat implements transport.Transport.
func (t *DirectLanTransport) Stat(ctx context.Context, relPath string) (transport.RemoteFile, error) {
	clean, err := transport.CleanRelPath(relPath)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	u := APIPrefix + "/stat?path=" + url.QueryEscape(clean)
	req, err := t.newRequest(ctx, http.MethodGet, u, nil)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	resp, err := t.do(req)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	defer resp.Body.Close()

	var dto remoteFileDTO
	if err := json.NewDecoder(resp.Body).Decode(&dto); err != nil {
		return transport.RemoteFile{}, err
	}
	return fromRemoteFileDTO(dto), nil
}

// Open implements transport.Transport.
func (t *DirectLanTransport) Open(ctx context.Context, relPath string) (io.ReadCloser, transport.RemoteFile, error) {
	clean, err := transport.CleanRelPath(relPath)
	if err != nil {
		return nil, transport.RemoteFile{}, err
	}
	u := APIPrefix + "/file?path=" + url.QueryEscape(clean)
	req, err := t.newRequest(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, transport.RemoteFile{}, err
	}
	resp, err := t.do(req)
	if err != nil {
		return nil, transport.RemoteFile{}, err
	}
	_, name := transport.SplitDirBase(clean)
	modMs := int64(0)
	if rawMod := resp.Header.Get("X-File-ModTime"); rawMod != "" {
		_, _ = fmt.Sscanf(rawMod, "%d", &modMs)
	}
	rf := transport.RemoteFile{
		Path:    clean,
		Name:    name,
		Size:    resp.ContentLength,
		MD5:     resp.Header.Get("X-File-MD5"),
		SHA256:  resp.Header.Get("X-File-SHA256"),
		ETag:    resp.Header.Get("ETag"),
		ModTime: time.UnixMilli(modMs).UTC(),
	}
	return resp.Body, rf, nil
}

// Put implements transport.Transport.
func (t *DirectLanTransport) Put(ctx context.Context, relPath string, r io.ReadSeeker, size int64, opt transport.PutOptions) (transport.RemoteFile, error) {
	clean, err := transport.CleanRelPath(relPath)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	if r != nil {
		if _, err := r.Seek(0, io.SeekStart); err != nil {
			return transport.RemoteFile{}, err
		}
	}
	var bodyReader io.Reader
	if r != nil {
		bodyReader = r
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	u := APIPrefix + "/file?path=" + url.QueryEscape(clean)
	req, err := t.newRequest(ctx, http.MethodPut, u, bodyReader)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	if size >= 0 {
		req.ContentLength = size
	}
	if opt.IfMatchETag != "" {
		req.Header.Set("If-Match", opt.IfMatchETag)
	}
	resp, err := t.do(req)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	defer resp.Body.Close()

	var dto remoteFileDTO
	if err := json.NewDecoder(resp.Body).Decode(&dto); err != nil {
		return transport.RemoteFile{}, err
	}
	return fromRemoteFileDTO(dto), nil
}

// Move implements transport.Transport.
func (t *DirectLanTransport) Move(ctx context.Context, srcPath, dstPath string) error {
	srcClean, err := transport.CleanRelPath(srcPath)
	if err != nil {
		return err
	}
	dstClean, err := transport.CleanRelPath(dstPath)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(moveRequest{From: srcClean, To: dstClean})
	if err != nil {
		return err
	}
	req, err := t.newRequest(ctx, http.MethodPost, APIPrefix+"/move", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := t.do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

// Delete implements transport.Transport.
func (t *DirectLanTransport) Delete(ctx context.Context, relPath string) error {
	clean, err := transport.CleanRelPath(relPath)
	if err != nil {
		return err
	}
	u := APIPrefix + "/file?path=" + url.QueryEscape(clean)
	req, err := t.newRequest(ctx, http.MethodDelete, u, nil)
	if err != nil {
		return err
	}
	resp, err := t.do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

// Notify triggers an immediate PC hub sync cycle.
func (t *DirectLanTransport) Notify(ctx context.Context) error {
	req, err := t.newRequest(ctx, http.MethodPost, APIPrefix+"/notify", nil)
	if err != nil {
		return err
	}
	resp, err := t.do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

func (t *DirectLanTransport) newRequest(ctx context.Context, method, pathAndQuery string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, t.baseURL+pathAndQuery, body)
	if err != nil {
		return nil, err
	}
	if t.sharedSecret != "" {
		req.Header.Set("Authorization", "Bearer "+t.sharedSecret)
	}
	return req, nil
}

func (t *DirectLanTransport) do(req *http.Request) (*http.Response, error) {
	resp, err := t.client.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %v", transport.ErrOffline, err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()
	var errBody apiErrorBody
	_ = json.NewDecoder(io.LimitReader(resp.Body, 8*1024)).Decode(&errBody)
	msg := errBody.Error
	if msg == "" {
		msg = resp.Status
	}
	switch resp.StatusCode {
	case http.StatusBadRequest:
		return nil, fmt.Errorf("%w: %s", transport.ErrInvalidPath, msg)
	case http.StatusUnauthorized:
		return nil, fmt.Errorf("%w: %s", transport.ErrUnauthorized, msg)
	case http.StatusForbidden:
		return nil, fmt.Errorf("%w: %s", transport.ErrForbidden, msg)
	case http.StatusNotFound:
		return nil, fmt.Errorf("%w: %s", transport.ErrNotFound, msg)
	case http.StatusConflict:
		return nil, fmt.Errorf("%w: %s", transport.ErrConflict, msg)
	case http.StatusTooManyRequests:
		return nil, &transport.RateLimitError{Err: errors.New(msg)}
	case http.StatusInsufficientStorage:
		return nil, fmt.Errorf("%w: %s", transport.ErrQuotaExceeded, msg)
	default:
		return nil, fmt.Errorf("directsync http %d: %s", resp.StatusCode, msg)
	}
}

func fromRemoteFileDTO(dto remoteFileDTO) transport.RemoteFile {
	return transport.RemoteFile{
		Path:    dto.Path,
		Name:    dto.Name,
		Size:    dto.Size,
		MD5:     dto.MD5,
		SHA256:  dto.SHA256,
		ModTime: time.UnixMilli(dto.ModTimeMs).UTC(),
		ETag:    dto.ETag,
		IsDir:   dto.IsDir,
	}
}
