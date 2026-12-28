package directsync

import (
	"bytes"
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"MyRreader/internal/sync/secrets"
	"MyRreader/internal/sync/transport"
	"MyRreader/internal/sync/transport/transporttest"
)

type testProtector struct{}

func (testProtector) Protect(p []byte) ([]byte, error)   { return append([]byte("ENC:"), p...), nil }
func (testProtector) Unprotect(c []byte) ([]byte, error) { return bytes.TrimPrefix(c, []byte("ENC:")), nil }

func newTestServerFixture(t *testing.T, maxUploadBytes int64) (*Server, *httptest.Server, *TLSIdentity, string) {
	t.Helper()
	tmp := t.TempDir()
	hubDir := filepath.Join(tmp, "sync_hub")
	directDir := filepath.Join(tmp, "directsync")
	store := secrets.NewStoreWithProtector(filepath.Join(tmp, "sync_secrets.dpapi"), testProtector{})

	id, err := LoadOrCreateIdentity(directDir, store, []net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("LoadOrCreateIdentity: %v", err)
	}
	pm := NewPairingManager(store, nil)
	sess, err := pm.StartSession("127.0.0.1", 48731, "pc-dev-1", "Test PC", id.Fingerprint)
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	ex, err := pm.Exchange(PairExchangeRequest{
		PairToken:      sess.PairToken,
		ClientDeviceID: "android-1",
		ClientName:     "Pixel Test",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}

	hub := NewHubCoordinator(100*time.Millisecond, nil)
	t.Cleanup(hub.Close)

	srv, err := NewServer(ServerConfig{
		HubDir:         hubDir,
		DeviceID:       "pc-dev-1",
		DeviceName:     "Test PC",
		Identity:       id,
		Pairing:        pm,
		Hub:            hub,
		MaxUploadBytes: maxUploadBytes,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{id.Certificate},
	}
	ts.StartTLS()
	t.Cleanup(ts.Close)

	return srv, ts, id, ex.SharedSecret
}

func TestDirectLanTransportContract(t *testing.T) {
	transporttest.Run(t, func(t *testing.T) transporttest.Fixture {
		_, ts, id, secret := newTestServerFixture(t, 0)
		tr, err := NewDirectLanTransport(ClientConfig{
			BaseURL:      ts.URL,
			SharedSecret: secret,
			CertFp:       id.Fingerprint,
		})
		if err != nil {
			t.Fatalf("NewDirectLanTransport: %v", err)
		}
		return transporttest.Fixture{Transport: tr}
	})
}

func TestPinnedTLSRejectsWrongFingerprint(t *testing.T) {
	_, ts, _, secret := newTestServerFixture(t, 0)
	tr, err := NewDirectLanTransport(ClientConfig{
		BaseURL:      ts.URL,
		SharedSecret: secret,
		CertFp:       strings.Repeat("0", 64),
	})
	if err != nil {
		t.Fatalf("NewDirectLanTransport: %v", err)
	}
	_, err = tr.Ping(context.Background())
	if err == nil {
		t.Fatalf("expected TLS pinning failure for mismatched fingerprint")
	}
}

func TestUploadSizeLimitAndUnauthorized(t *testing.T) {
	_, ts, id, secret := newTestServerFixture(t, 64)

	unauthTr, err := NewDirectLanTransport(ClientConfig{
		BaseURL:      ts.URL,
		SharedSecret: "wrong-secret",
		CertFp:       id.Fingerprint,
	})
	if err != nil {
		t.Fatalf("NewDirectLanTransport: %v", err)
	}
	if _, err := unauthTr.Ping(context.Background()); err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}

	tr, err := NewDirectLanTransport(ClientConfig{
		BaseURL:      ts.URL,
		SharedSecret: secret,
		CertFp:       id.Fingerprint,
	})
	if err != nil {
		t.Fatalf("NewDirectLanTransport: %v", err)
	}

	// Oversized PUT must fail with 413 Payload Too Large.
	big := bytes.Repeat([]byte("A"), 256)
	req, err := http.NewRequest(http.MethodPut, ts.URL+APIPrefix+"/file?path=big.bin", bytes.NewReader(big))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	resp, err := tr.client.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 Request Entity Too Large, got %d", resp.StatusCode)
	}

	// Also ensure a normal small upload succeeds.
	if _, err := transport.PutBytes(context.Background(), tr, "small.txt", []byte("ok"), transport.PutOptions{}); err != nil {
		t.Fatalf("small PutBytes: %v", err)
	}
}

func TestNetIfaceFiltering(t *testing.T) {
	inputs := []InterfaceInput{
		{Name: "Loopback Pseudo-Interface 1", Flags: net.FlagUp | net.FlagLoopback, IPs: []net.IP{net.ParseIP("127.0.0.1")}},
		{Name: "vEthernet (Default Switch)", Flags: net.FlagUp, IPs: []net.IP{net.ParseIP("172.25.16.1")}},
		{Name: "vEthernet (WSL)", Flags: net.FlagUp, IPs: []net.IP{net.ParseIP("172.29.112.1")}},
		{Name: "VirtualBox Host-Only Network", Flags: net.FlagUp, IPs: []net.IP{net.ParseIP("192.168.56.1")}},
		{Name: "VMware Network Adapter VMnet8", Flags: net.FlagUp, IPs: []net.IP{net.ParseIP("192.168.199.1")}},
		{Name: "Tailscale", Flags: net.FlagUp | net.FlagPointToPoint, IPs: []net.IP{net.ParseIP("100.64.0.1")}},
		{Name: "WireGuard Tunnel", Flags: net.FlagUp, IPs: []net.IP{net.ParseIP("10.8.0.2")}},
		{Name: "Wintun Userspace Tunnel", Flags: net.FlagUp, IPs: []net.IP{net.ParseIP("10.9.0.2")}},
		{Name: "TAP-Windows Adapter V9", Flags: net.FlagUp, IPs: []net.IP{net.ParseIP("10.10.0.2")}},
		{Name: "Ethernet", Flags: net.FlagUp, IPs: []net.IP{net.ParseIP("169.254.12.34")}}, // link-local only -> skip
		{Name: "Ethernet 2", Flags: net.FlagUp, IPs: []net.IP{net.ParseIP("192.168.1.50")}},
		{Name: "Wi-Fi", Flags: net.FlagUp, IPs: []net.IP{net.ParseIP("192.168.1.77")}},
		{Name: "Wi-Fi Down", Flags: 0, IPs: []net.IP{net.ParseIP("192.168.1.88")}},
	}

	selected := SelectLANInterfacesFrom(inputs)
	if len(selected) != 2 {
		t.Fatalf("expected 2 usable interfaces, got %d: %+v", len(selected), selected)
	}
	if selected[0].Name != "Wi-Fi" || selected[0].IP.String() != "192.168.1.77" {
		t.Fatalf("expected Wi-Fi first, got %+v", selected[0])
	}
	if selected[1].Name != "Ethernet 2" || selected[1].IP.String() != "192.168.1.50" {
		t.Fatalf("expected Ethernet 2 second, got %+v", selected[1])
	}
}

func TestIdentityReloadAndDPAPIFallback(t *testing.T) {
	tmp := t.TempDir()
	directDir := filepath.Join(tmp, "directsync")
	secretsPath := filepath.Join(tmp, "sync_secrets.dpapi")
	store := secrets.NewStoreWithProtector(secretsPath, testProtector{})

	id1, err := LoadOrCreateIdentity(directDir, store, []net.IP{net.ParseIP("192.168.1.10")})
	if err != nil {
		t.Fatalf("first LoadOrCreateIdentity: %v", err)
	}
	id2, err := LoadOrCreateIdentity(directDir, store, []net.IP{net.ParseIP("192.168.1.10")})
	if err != nil {
		t.Fatalf("second LoadOrCreateIdentity: %v", err)
	}
	if id1.Fingerprint != id2.Fingerprint {
		t.Fatalf("expected persisted identity fingerprint %s, got %s", id1.Fingerprint, id2.Fingerprint)
	}

	// Simulate moving data/ to another machine where DPAPI cannot decrypt the old key.
	if err := os.WriteFile(secretsPath, []byte("UNREADABLE_CIPHER"), 0o600); err != nil {
		t.Fatal(err)
	}
	id3, err := LoadOrCreateIdentity(directDir, store, []net.IP{net.ParseIP("192.168.1.10")})
	if err != nil {
		t.Fatalf("recovery LoadOrCreateIdentity: %v", err)
	}
	if id3.Fingerprint == "" || id3.Fingerprint == id1.Fingerprint {
		t.Fatalf("expected regenerated identity after DPAPI loss")
	}
}
