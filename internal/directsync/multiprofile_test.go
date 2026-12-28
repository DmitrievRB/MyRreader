package directsync

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"MyRreader/internal/sync/secrets"
	"MyRreader/internal/sync/transport"
)

func TestMigrateLegacySecretsFromDefault(t *testing.T) {
	tmp := t.TempDir()
	directDir := filepath.Join(tmp, "shared", "directsync")
	sharedPath := filepath.Join(tmp, "shared", "directsync_secrets.dpapi")
	legacyPath := filepath.Join(tmp, "profiles", "default", "sync_secrets.dpapi")

	legacyStore := secrets.NewStoreWithProtector(legacyPath, testProtector{})
	sharedStore := secrets.NewStoreWithProtector(sharedPath, testProtector{})

	// Seed an identity and legacy client (without profileId) into legacyStore.
	origID, err := LoadOrCreateIdentity(directDir, legacyStore, []net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("LoadOrCreateIdentity legacy: %v", err)
	}
	legacySecret := "legacy-shared-secret-token-value-1234567890"
	legacyClients := map[string]PairedClient{
		"legacy-phone-1": {
			DeviceID:   "legacy-phone-1",
			Name:       "Legacy Pixel",
			SecretHash: hashBearerSecret(legacySecret),
			PairedAtMs: 1700000000000,
			// ProfileID intentionally omitted to verify empty -> "default" handling.
		},
	}
	if err := legacyStore.Set(pairedClientsSecretID, legacyClients); err != nil {
		t.Fatalf("seed legacy direct_clients: %v", err)
	}
	// Seed an unrelated non-direct secret in default profile that must stay untouched.
	if err := legacyStore.Set("yandex", map[string]string{"token": "ya-tok"}); err != nil {
		t.Fatalf("seed legacy yandex: %v", err)
	}

	if err := MigrateLegacySecrets(sharedStore, legacyStore); err != nil {
		t.Fatalf("MigrateLegacySecrets: %v", err)
	}

	// Verify TLS identity reloads with exact same certFp without regenerating server.crt.
	reloadedID, err := LoadOrCreateIdentity(directDir, sharedStore, []net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("LoadOrCreateIdentity shared: %v", err)
	}
	if reloadedID.Fingerprint != origID.Fingerprint {
		t.Fatalf("certFp changed after migration: got %s, want %s", reloadedID.Fingerprint, origID.Fingerprint)
	}

	// Verify legacy client validates and defaults to ProfileID "default".
	pm := NewPairingManager(sharedStore, nil)
	client, ok := pm.ValidateBearer("Bearer " + legacySecret)
	if !ok {
		t.Fatalf("expected migrated legacy client Bearer to validate")
	}
	if client.DeviceID != "legacy-phone-1" || client.ProfileID != DefaultProfileID || client.EffectiveProfileID() != DefaultProfileID {
		t.Fatalf("unexpected migrated client: %+v", client)
	}

	// Verify legacy direct keys were removed and unrelated secrets preserved.
	if has, _ := legacyStore.Has(tlsKeySecretID); has {
		t.Fatalf("expected direct_tls_key removed from legacy store")
	}
	if has, _ := legacyStore.Has(pairedClientsSecretID); has {
		t.Fatalf("expected direct_clients removed from legacy store")
	}
	var ya map[string]string
	if ok, err := legacyStore.Get("yandex", &ya); err != nil || !ok || ya["token"] != "ya-tok" {
		t.Fatalf("expected non-direct secret preserved in legacy store, ok=%v err=%v ya=%+v", ok, err, ya)
	}

	// Add a new client to sharedStore and verify re-running MigrateLegacySecrets is a no-op.
	sess, err := pm.StartSessionForProfile("mom", "127.0.0.1", DefaultPort, "pc", "PC", reloadedID.Fingerprint)
	if err != nil {
		t.Fatalf("StartSessionForProfile: %v", err)
	}
	ex, err := pm.Exchange(PairExchangeRequest{PairToken: sess.PairToken, ClientDeviceID: "mom-phone"}, "127.0.0.1")
	if err != nil {
		t.Fatalf("Exchange mom: %v", err)
	}
	if err := MigrateLegacySecrets(sharedStore, legacyStore); err != nil {
		t.Fatalf("second MigrateLegacySecrets: %v", err)
	}
	pm2 := NewPairingManager(sharedStore, nil)
	if c, ok := pm2.ValidateBearer("Bearer " + ex.SharedSecret); !ok || c.ProfileID != "mom" {
		t.Fatalf("expected mom client intact after second migration call, ok=%v c=%+v", ok, c)
	}
}

func TestPairingProfileBindingAndFiltering(t *testing.T) {
	tmp := t.TempDir()
	store := secrets.NewStoreWithProtector(filepath.Join(tmp, "directsync_secrets.dpapi"), testProtector{})
	id, err := LoadOrCreateIdentity(filepath.Join(tmp, "directsync"), store, []net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}

	pm := NewPairingManager(store, nil)

	// Empty ProfileID on PairedClient must normalize to "default".
	if got := (PairedClient{DeviceID: "d1"}).EffectiveProfileID(); got != DefaultProfileID {
		t.Fatalf("expected empty ProfileID -> %q, got %q", DefaultProfileID, got)
	}

	// Pair mom client.
	sessMom, err := pm.StartSessionForProfile("mom", "127.0.0.1", DefaultPort, "pc", "PC", id.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	exMom, err := pm.Exchange(PairExchangeRequest{
		PairToken:      sessMom.PairToken,
		ClientDeviceID: "phone-mom",
		ClientName:     "Mom Phone",
	}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}

	// Pair dad client after 5 failed attempts (regenerated session must preserve "dad").
	if _, err := pm.StartSessionForProfile("dad", "127.0.0.1", DefaultPort, "pc", "PC", id.Fingerprint); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxPairAttempts-1; i++ {
		if _, err := pm.Exchange(PairExchangeRequest{Code: "000000", ClientDeviceID: "phone-dad"}, "127.0.0.2"); !errors.Is(err, ErrPairInvalid) {
			t.Fatalf("expected ErrPairInvalid, got %v", err)
		}
	}
	if _, err := pm.Exchange(PairExchangeRequest{Code: "000000", ClientDeviceID: "phone-dad"}, "127.0.0.2"); !errors.Is(err, ErrPairRegenerated) {
		t.Fatalf("expected ErrPairRegenerated, got %v", err)
	}
	regenSess, ok := pm.ActiveSession()
	if !ok || regenSess.ProfileID != "dad" {
		t.Fatalf("expected regenerated session bound to dad, ok=%v sess=%+v", ok, regenSess)
	}
	exDad, err := pm.Exchange(PairExchangeRequest{
		PairToken:      regenSess.PairToken,
		ClientDeviceID: "phone-dad",
		ClientName:     "Dad Phone",
	}, "127.0.0.2")
	if err != nil {
		t.Fatal(err)
	}

	// ValidateBearer returns PairedClient with bound ProfileID.
	cMom, ok := pm.ValidateBearer("Bearer " + exMom.SharedSecret)
	if !ok || cMom.ProfileID != "mom" {
		t.Fatalf("expected mom client, ok=%v c=%+v", ok, cMom)
	}
	cDad, ok := pm.ValidateBearer("Bearer " + exDad.SharedSecret)
	if !ok || cDad.ProfileID != "dad" {
		t.Fatalf("expected dad client, ok=%v c=%+v", ok, cDad)
	}

	// ListClientsForProfile filters strictly.
	if list := pm.ListClientsForProfile("mom"); len(list) != 1 || list[0].DeviceID != "phone-mom" {
		t.Fatalf("unexpected mom clients: %+v", list)
	}
	if list := pm.ListClientsForProfile("dad"); len(list) != 1 || list[0].DeviceID != "phone-dad" {
		t.Fatalf("unexpected dad clients: %+v", list)
	}
	if list := pm.ListClientsForProfile("default"); len(list) != 0 {
		t.Fatalf("expected 0 default clients, got %+v", list)
	}

	// Cross-profile RevokeForProfile must not revoke another profile's client.
	if err := pm.RevokeForProfile("mom", "phone-dad"); err != nil {
		t.Fatal(err)
	}
	if _, ok := pm.ValidateBearer("Bearer " + exDad.SharedSecret); !ok {
		t.Fatalf("RevokeForProfile(mom) must not revoke dad's client")
	}
	if err := pm.RevokeForProfile("dad", "phone-dad"); err != nil {
		t.Fatal(err)
	}
	if _, ok := pm.ValidateBearer("Bearer " + exDad.SharedSecret); ok {
		t.Fatalf("expected dad client revoked")
	}
}

func TestServerMultiProfileRoutingAndParallelIsolation(t *testing.T) {
	tmp := t.TempDir()
	store := secrets.NewStoreWithProtector(filepath.Join(tmp, "shared", "directsync_secrets.dpapi"), testProtector{})
	id, err := LoadOrCreateIdentity(filepath.Join(tmp, "shared", "directsync"), store, []net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}

	pm := NewPairingManager(store, nil)

	pairFor := func(profileID, clientID string) string {
		sess, err := pm.StartSessionForProfile(profileID, "127.0.0.1", DefaultPort, "pc", "PC", id.Fingerprint)
		if err != nil {
			t.Fatalf("StartSessionForProfile(%s): %v", profileID, err)
		}
		ex, err := pm.Exchange(PairExchangeRequest{
			PairToken:      sess.PairToken,
			ClientDeviceID: clientID,
			ClientName:     clientID,
		}, "127.0.0.1")
		if err != nil {
			t.Fatalf("Exchange(%s): %v", profileID, err)
		}
		return ex.SharedSecret
	}

	secretDefault := pairFor("default", "phone-default")
	secretMom := pairFor("mom", "phone-mom")
	secretGhost := pairFor("ghost", "phone-ghost")

	var defaultSyncs, momSyncs atomic.Int32
	hubDefaultDir := filepath.Join(tmp, "profiles", "default", "sync_hub")
	hubMomDir := filepath.Join(tmp, "profiles", "mom", "sync_hub")

	storeDefault, err := transport.NewLocalFolderTransport(hubDefaultDir)
	if err != nil {
		t.Fatal(err)
	}
	storeMom, err := transport.NewLocalFolderTransport(hubMomDir)
	if err != nil {
		t.Fatal(err)
	}

	hubDefault := NewHubCoordinator(25*time.Millisecond, func(ctx context.Context) {
		defaultSyncs.Add(1)
	})
	defer hubDefault.Close()
	hubMom := NewHubCoordinator(25*time.Millisecond, func(ctx context.Context) {
		momSyncs.Add(1)
	})
	defer hubMom.Close()

	targets := map[string]*ProfileHubTarget{
		"default": {ProfileID: "default", HubDir: hubDefaultDir, Store: storeDefault, Hub: hubDefault},
		"mom":     {ProfileID: "mom", HubDir: hubMomDir, Store: storeMom, Hub: hubMom},
	}

	srv, err := NewServer(ServerConfig{
		DeviceID:   "pc",
		DeviceName: "PC",
		Identity:   id,
		Pairing:    pm,
		ResolveHub: func(profileID string) (*ProfileHubTarget, error) {
			tgt, ok := targets[profileID]
			if !ok {
				return nil, fmt.Errorf("%w: unknown profile %s", transport.ErrForbidden, profileID)
			}
			return tgt, nil
		},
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
	defer ts.Close()

	trDefault, err := NewDirectLanTransport(ClientConfig{
		BaseURL:      ts.URL,
		SharedSecret: secretDefault,
		CertFp:       id.Fingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}
	trMom, err := NewDirectLanTransport(ClientConfig{
		BaseURL:      ts.URL,
		SharedSecret: secretMom,
		CertFp:       id.Fingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}
	trGhost, err := NewDirectLanTransport(ClientConfig{
		BaseURL:      ts.URL,
		SharedSecret: secretGhost,
		CertFp:       id.Fingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}
	trInvalid, err := NewDirectLanTransport(ClientConfig{
		BaseURL:      ts.URL,
		SharedSecret: "totally-invalid-token",
		CertFp:       id.Fingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// Unauthorized & unknown-profile requests must be rejected.
	if _, err := trInvalid.Ping(ctx); !errors.Is(err, transport.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for invalid token, got %v", err)
	}
	if _, err := trGhost.Ping(ctx); !errors.Is(err, transport.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for unknown profile, got %v", err)
	}

	// Concurrent uploads/reads/moves/deletes from both profiles on identical relative paths.
	var wg sync.WaitGroup
	runWorker := func(tr *DirectLanTransport, tag string) {
		defer wg.Done()
		if err := tr.EnsureDir(ctx, "Books/.myreader_positions"); err != nil {
			t.Errorf("%s EnsureDir: %v", tag, err)
			return
		}
		for i := 0; i < 6; i++ {
			rel := "Books/.myreader_positions/shared.po"
			payload := []byte(fmt.Sprintf("profile=%s;iter=%d", tag, i))
			if _, err := transport.PutBytes(ctx, tr, rel, payload, transport.PutOptions{}); err != nil {
				t.Errorf("%s PutBytes: %v", tag, err)
				return
			}
			got, _, err := transport.ReadAll(ctx, tr, rel, 4096)
			if err != nil {
				t.Errorf("%s ReadAll: %v", tag, err)
				return
			}
			if string(got) != string(payload) {
				t.Errorf("%s isolation breach: got %q, want %q", tag, string(got), string(payload))
				return
			}
		}
		// Unique per-profile file to verify cross-profile invisibility.
		uniquePath := fmt.Sprintf("Books/%s-secret.txt", tag)
		if _, err := transport.PutBytes(ctx, tr, uniquePath, []byte(tag), transport.PutOptions{}); err != nil {
			t.Errorf("%s PutBytes unique: %v", tag, err)
		}
	}

	wg.Add(2)
	go runWorker(trDefault, "default")
	go runWorker(trMom, "mom")
	wg.Wait()

	// Cross-profile access check: default cannot see mom's file and vice versa.
	if _, err := trDefault.Stat(ctx, "Books/mom-secret.txt"); !errors.Is(err, transport.ErrNotFound) {
		t.Fatalf("default must NOT see mom's hub file, got err=%v", err)
	}
	if _, err := trMom.Stat(ctx, "Books/default-secret.txt"); !errors.Is(err, transport.ErrNotFound) {
		t.Fatalf("mom must NOT see default's hub file, got err=%v", err)
	}

	// Verify physical files landed strictly in their own sync_hub/ directories.
	if _, err := os.Stat(filepath.Join(hubDefaultDir, "Books", "default-secret.txt")); err != nil {
		t.Fatalf("expected default file on disk: %v", err)
	}
	if _, err := os.Stat(filepath.Join(hubDefaultDir, "Books", "mom-secret.txt")); !os.IsNotExist(err) {
		t.Fatalf("mom file leaked into default sync_hub!")
	}
	if _, err := os.Stat(filepath.Join(hubMomDir, "Books", "mom-secret.txt")); err != nil {
		t.Fatalf("expected mom file on disk: %v", err)
	}
	if _, err := os.Stat(filepath.Join(hubMomDir, "Books", "default-secret.txt")); !os.IsNotExist(err) {
		t.Fatalf("default file leaked into mom sync_hub!")
	}

	time.Sleep(60 * time.Millisecond)
	if defaultSyncs.Load() == 0 || momSyncs.Load() == 0 {
		t.Fatalf("expected both profile coordinators to trigger independently: default=%d mom=%d", defaultSyncs.Load(), momSyncs.Load())
	}
}
