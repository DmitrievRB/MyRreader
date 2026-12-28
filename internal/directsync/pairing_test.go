package directsync

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"MyRreader/internal/sync/secrets"
)

func TestPairingLifecycleTTLAttemptsAndRevoke(t *testing.T) {
	tmp := t.TempDir()
	store := secrets.NewStoreWithProtector(filepath.Join(tmp, "sync_secrets.dpapi"), testProtector{})

	now := time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)
	pm := NewPairingManager(store, func() time.Time { return now })

	id, err := LoadOrCreateIdentity(filepath.Join(tmp, "directsync"), store, []net.IP{net.ParseIP("192.168.1.42")})
	if err != nil {
		t.Fatalf("identity: %v", err)
	}

	sess, err := pm.StartSession("192.168.1.42", DefaultPort, "pc-1", "Kabinet-PC", id.Fingerprint)
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	if !strings.HasPrefix(sess.QRDataURL, "data:image/png;base64,") {
		t.Fatalf("expected PNG data URL, got %q", sess.QRDataURL[:min(32, len(sess.QRDataURL))])
	}
	if len(sess.Code) != 6 {
		t.Fatalf("expected 6-digit code, got %q", sess.Code)
	}
	if len(strings.Split(sess.SAS, "-")) != 4 {
		t.Fatalf("expected 4-group SAS, got %q", sess.SAS)
	}
	var payload QRPayload
	if err := json.Unmarshal([]byte(sess.QRJson), &payload); err != nil {
		t.Fatalf("QRJson unmarshal: %v", err)
	}
	if payload.V != 1 || payload.IP != "192.168.1.42" || payload.Port != DefaultPort || payload.PairToken != sess.PairToken || payload.CertFp != id.Fingerprint {
		t.Fatalf("unexpected QRPayload: %+v", payload)
	}

	// 1. TTL expiration after 5 minutes.
	now = now.Add(PairTokenTTL + time.Second)
	_, err = pm.Exchange(PairExchangeRequest{PairToken: sess.PairToken, ClientDeviceID: "phone-1"}, "192.168.1.99")
	if !errors.Is(err, ErrPairExpired) {
		t.Fatalf("expected ErrPairExpired, got %v", err)
	}

	// 2. 5 wrong attempts regenerate code/token.
	sess, err = pm.StartSession("192.168.1.42", DefaultPort, "pc-1", "Kabinet-PC", id.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	oldCode := sess.Code
	for i := 1; i < MaxPairAttempts; i++ {
		_, err = pm.Exchange(PairExchangeRequest{Code: "000000", ClientDeviceID: "phone-1"}, "192.168.1.99")
		if !errors.Is(err, ErrPairInvalid) {
			t.Fatalf("attempt %d: expected ErrPairInvalid, got %v", i, err)
		}
	}
	_, err = pm.Exchange(PairExchangeRequest{Code: "000000", ClientDeviceID: "phone-1"}, "192.168.1.99")
	if !errors.Is(err, ErrPairRegenerated) {
		t.Fatalf("5th attempt: expected ErrPairRegenerated, got %v", err)
	}
	newSess, ok := pm.ActiveSession()
	if !ok {
		t.Fatalf("expected regenerated active session")
	}
	if newSess.PairToken == sess.PairToken {
		t.Fatalf("pairToken must be regenerated after 5 failures")
	}
	if newSess.Code == oldCode {
		// Edge case 1-in-1,000,000 collision; check token changed at least.
		t.Logf("note: random 6-digit code matched old code")
	}

	// 3. Valid exchange returns 32-byte CSPRNG secret and consumes one-time session.
	ex, err := pm.Exchange(PairExchangeRequest{
		Code:           newSess.Code,
		ClientDeviceID: "phone-1",
		ClientName:     "Pixel 9",
	}, "192.168.1.99")
	if err != nil {
		t.Fatalf("valid exchange: %v", err)
	}
	if len(ex.SharedSecret) < 40 {
		t.Fatalf("expected 32-byte encoded sharedSecret, got len=%d", len(ex.SharedSecret))
	}
	if _, ok := pm.ActiveSession(); ok {
		t.Fatalf("session must be single-use")
	}

	// 4. Persisted client survives manager reload and validates Bearer.
	pmReloaded := NewPairingManager(store, func() time.Time { return now })
	client, ok := pmReloaded.ValidateBearer("Bearer " + ex.SharedSecret)
	if !ok || client.DeviceID != "phone-1" {
		t.Fatalf("expected Bearer validation after reload, got ok=%v client=%+v", ok, client)
	}

	// 5. Revoke invalidates access immediately.
	if err := pmReloaded.Revoke("phone-1"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, ok := pmReloaded.ValidateBearer("Bearer " + ex.SharedSecret); ok {
		t.Fatalf("revoked device Bearer token must be rejected")
	}
}

func TestPairingRateLimitAndHTTPRevoke(t *testing.T) {
	srv, ts, id, secret := newTestServerFixture(t, 0)
	tr, err := NewDirectLanTransport(ClientConfig{
		BaseURL:      ts.URL,
		SharedSecret: secret,
		CertFp:       id.Fingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Ping works while paired.
	if _, err := tr.Ping(context.Background()); err != nil {
		t.Fatalf("initial Ping: %v", err)
	}

	// Revoke via PairingManager -> HTTP immediately returns 401.
	if err := srv.cfg.Pairing.Revoke("android-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Ping(context.Background()); err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("expected unauthorized after revoke, got %v", err)
	}

	// Hammer /pair beyond MaxPairRequestsPerWindow -> 429 Too Many Requests.
	if _, err := srv.cfg.Pairing.StartSession("127.0.0.1", 48731, "pc-dev-1", "Test PC", id.Fingerprint); err != nil {
		t.Fatal(err)
	}
	got429 := false
	for i := 0; i < MaxPairRequestsPerWindow+3; i++ {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+APIPrefix+"/pair", strings.NewReader(`{"code":"999999"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := tr.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatalf("expected 429 Too Many Requests from /pair rate limiter")
	}
}
