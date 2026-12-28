package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"MyRreader/internal/db"
	"MyRreader/internal/directsync"
	"MyRreader/internal/paths"
	"MyRreader/internal/profiles"
	syncpkg "MyRreader/internal/sync"
	"MyRreader/internal/sync/secrets"
	"MyRreader/internal/sync/transport"
)

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestAppMultiProfileDirectSyncIntegration(t *testing.T) {
	baseDir := t.TempDir()

	// 1. Initialize default profile paths and create a second profile "mom".
	defPaths, err := paths.ResolveFromBaseForProfile(baseDir, profiles.DefaultProfileID)
	if err != nil {
		t.Fatalf("ResolveFromBaseForProfile(default): %v", err)
	}
	momProf, err := profiles.Create(defPaths.DataDir, "mom", "#d97706")
	if err != nil {
		t.Fatalf("profiles.Create(mom): %v", err)
	}

	// 2. Seed pre-P2 legacy directsync state in profiles/default/sync_secrets.dpapi + shared/directsync/server.crt.
	legacyStore := secrets.NewStore(defPaths.SyncSecretsPath)
	origID, err := directsync.LoadOrCreateIdentity(defPaths.DirectSyncDir, legacyStore, []net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("seed LoadOrCreateIdentity: %v", err)
	}
	legacySecret := "default-legacy-bearer-secret-998877665544332211"
	if err := legacyStore.Set("direct_clients", map[string]directsync.PairedClient{
		"default-phone-1": {
			DeviceID:   "default-phone-1",
			Name:       "Default Pixel",
			SecretHash: sha256Hex(legacySecret),
			PairedAtMs: 1700000000100,
			// Empty ProfileID to test backward compatibility -> "default".
		},
	}); err != nil {
		t.Fatalf("seed legacy direct_clients: %v", err)
	}

	// 3. Boot App on default profile: must migrate secrets once, preserve certFp, and filter UI list.
	defConn, err := db.Open(defPaths.DBPath)
	if err != nil {
		t.Fatalf("db.Open(default): %v", err)
	}
	appDef := NewApp(defPaths)
	appDef.initStore(defConn)

	// Verify auto-start predicate returns true because paired client exists after migration.
	defSyncProf, err := appDef.loadOrMigrateSyncProfile()
	if err != nil {
		t.Fatalf("loadOrMigrateSyncProfile(default): %v", err)
	}
	if !appDef.shouldAutoStartDirectServer(defSyncProf) {
		t.Fatalf("expected shouldAutoStartDirectServer=true when migrated paired client exists")
	}

	// Verify certFp matches original server.crt and legacy keys migrated out of default/sync_secrets.dpapi.
	defIdentity, err := directsync.LoadOrCreateIdentity(defPaths.DirectSyncDir, appDef.directSecrets, []net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("LoadOrCreateIdentity(default shared): %v", err)
	}
	if defIdentity.Fingerprint != origID.Fingerprint {
		t.Fatalf("certFp changed after migration: got %s, want %s", defIdentity.Fingerprint, origID.Fingerprint)
	}
	if has, _ := legacyStore.Has("direct_tls_key"); has {
		t.Fatalf("expected direct_tls_key migrated out of default/sync_secrets.dpapi")
	}
	if has, _ := legacyStore.Has("direct_clients"); has {
		t.Fatalf("expected direct_clients migrated out of default/sync_secrets.dpapi")
	}

	dstDef, err := appDef.GetDirectSyncStatus()
	if err != nil {
		t.Fatalf("GetDirectSyncStatus(default): %v", err)
	}
	if len(dstDef.PairedDevices) != 1 || dstDef.PairedDevices[0].DeviceID != "default-phone-1" {
		t.Fatalf("expected 1 default paired device in UI, got %+v", dstDef.PairedDevices)
	}

	// Shutdown default App instance (simulates clean process restart on profile switch).
	appDef.shutdown(context.Background())
	_ = defConn.Close()

	// 4. Boot App on profile "mom" (without touching mom's direct config yet).
	momPaths, err := paths.ResolveFromBaseForProfile(baseDir, momProf.ID)
	if err != nil {
		t.Fatalf("ResolveFromBaseForProfile(mom): %v", err)
	}
	momConn, err := db.Open(momPaths.DBPath)
	if err != nil {
		t.Fatalf("db.Open(mom): %v", err)
	}
	defer momConn.Close()

	appMom := NewApp(momPaths)
	appMom.initStore(momConn)
	defer appMom.shutdown(context.Background())

	// Even when active profile is "mom", certFp MUST stay identical to "default".
	momIdentity, err := directsync.LoadOrCreateIdentity(momPaths.DirectSyncDir, appMom.directSecrets, []net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("LoadOrCreateIdentity(mom): %v", err)
	}
	if momIdentity.Fingerprint != origID.Fingerprint {
		t.Fatalf("certFp MUST remain invariant across profile switch: got %s, want %s", momIdentity.Fingerprint, origID.Fingerprint)
	}

	// Auto-start must still be true when active profile is "mom" because "default" has paired clients.
	momSyncProf, err := appMom.loadOrMigrateSyncProfile()
	if err != nil {
		t.Fatalf("loadOrMigrateSyncProfile(mom): %v", err)
	}
	if !appMom.shouldAutoStartDirectServer(momSyncProf) {
		t.Fatalf("expected shouldAutoStartDirectServer=true because default profile has paired client")
	}

	// UI for "mom" must NOT show "default"'s paired devices.
	dstMom0, err := appMom.GetDirectSyncStatus()
	if err != nil {
		t.Fatalf("GetDirectSyncStatus(mom): %v", err)
	}
	if len(dstMom0.PairedDevices) != 0 {
		t.Fatalf("mom UI must show 0 paired devices initially, got %+v", dstMom0.PairedDevices)
	}
	if _, err := appMom.SelectSyncTransport(syncpkg.TransportDirect, ""); err != nil {
		t.Fatalf("SelectSyncTransport(mom, direct): %v", err)
	}
	spMom0, err := appMom.GetSyncProfile()
	if err != nil {
		t.Fatalf("GetSyncProfile(mom): %v", err)
	}
	if spMom0.Connected || len(spMom0.PairedDevices) != 0 {
		t.Fatalf("mom SyncProfileView must not count default's paired devices, got %+v", spMom0)
	}

	// Pair a phone specifically for "mom".
	sessMom, err := appMom.directPairing.StartSessionForProfile(momProf.ID, "127.0.0.1", directsync.DefaultPort, "pc-mom", "PC", momIdentity.Fingerprint)
	if err != nil {
		t.Fatalf("StartSessionForProfile(mom): %v", err)
	}
	exMom, err := appMom.directPairing.Exchange(directsync.PairExchangeRequest{
		PairToken:      sessMom.PairToken,
		ClientDeviceID: "mom-phone-1",
		ClientName:     "Mom Pixel",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("Exchange(mom): %v", err)
	}
	// Wait briefly for async onPair callback to update mom's sync_profile.json.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st, _ := appMom.GetDirectSyncStatus()
		if len(st.PairedDevices) == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	dstMom1, err := appMom.GetDirectSyncStatus()
	if err != nil {
		t.Fatalf("GetDirectSyncStatus(mom after pair): %v", err)
	}
	if len(dstMom1.PairedDevices) != 1 || dstMom1.PairedDevices[0].DeviceID != "mom-phone-1" {
		t.Fatalf("expected only mom-phone-1 in mom UI, got %+v", dstMom1.PairedDevices)
	}

	// 5. Start an httptest TLS server backed by appMom.resolveDirectProfileHub and verify routing isolation.
	var activeSyncTriggered atomic.Int32
	appMom.directMu.Lock()
	if appMom.directHub != nil {
		appMom.directHub.Close()
	}
	appMom.directHub = directsync.NewHubCoordinator(25*time.Millisecond, func(ctx context.Context) {
		activeSyncTriggered.Add(1)
	})
	appMom.directProfileHubs = make(map[string]*directsync.ProfileHubTarget)
	appMom.directMu.Unlock()

	srv, err := directsync.NewServer(directsync.ServerConfig{
		DeviceID:   "pc-station",
		DeviceName: "Family PC",
		Identity:   momIdentity,
		Pairing:    appMom.directPairing,
		Hub:        appMom.directHub,
		ResolveHub: appMom.resolveDirectProfileHub,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{momIdentity.Certificate},
	}
	ts.StartTLS()
	defer ts.Close()

	trDefault, err := directsync.NewDirectLanTransport(directsync.ClientConfig{
		BaseURL:      ts.URL,
		SharedSecret: legacySecret,
		CertFp:       momIdentity.Fingerprint,
	})
	if err != nil {
		t.Fatalf("NewDirectLanTransport(default): %v", err)
	}
	trMom, err := directsync.NewDirectLanTransport(directsync.ClientConfig{
		BaseURL:      ts.URL,
		SharedSecret: exMom.SharedSecret,
		CertFp:       momIdentity.Fingerprint,
	})
	if err != nil {
		t.Fatalf("NewDirectLanTransport(mom): %v", err)
	}

	ctx := context.Background()
	// Inactive profile ("default") client uploads a file -> must land in profiles/default/sync_hub/ without triggering active ("mom") hub auto-sync!
	if _, err := transport.PutBytes(ctx, trDefault, "Books/default-only.txt", []byte("from-default"), transport.PutOptions{}); err != nil {
		t.Fatalf("trDefault PutBytes: %v", err)
	}
	time.Sleep(60 * time.Millisecond)
	if activeSyncTriggered.Load() != 0 {
		t.Fatalf("inactive profile write must NOT trigger active profile auto-sync, got %d", activeSyncTriggered.Load())
	}
	if _, err := os.Stat(filepath.Join(defPaths.SyncHubDir, "Books", "default-only.txt")); err != nil {
		t.Fatalf("expected file in default sync_hub: %v", err)
	}
	if _, err := os.Stat(filepath.Join(momPaths.SyncHubDir, "Books", "default-only.txt")); !os.IsNotExist(err) {
		t.Fatalf("default file leaked into mom sync_hub")
	}

	// Active profile ("mom") client uploads a file -> must land in profiles/<mom>/sync_hub/ AND trigger active hub auto-sync.
	if _, err := transport.PutBytes(ctx, trMom, "Books/mom-only.txt", []byte("from-mom"), transport.PutOptions{}); err != nil {
		t.Fatalf("trMom PutBytes: %v", err)
	}
	time.Sleep(60 * time.Millisecond)
	if activeSyncTriggered.Load() == 0 {
		t.Fatalf("expected active profile write to trigger active HubCoordinator auto-sync")
	}
	if _, err := os.Stat(filepath.Join(momPaths.SyncHubDir, "Books", "mom-only.txt")); err != nil {
		t.Fatalf("expected file in mom sync_hub: %v", err)
	}
	if _, err := os.Stat(filepath.Join(defPaths.SyncHubDir, "Books", "mom-only.txt")); !os.IsNotExist(err) {
		t.Fatalf("mom file leaked into default sync_hub")
	}

	// Cross-profile token cannot access the other profile's files, and RevokeDirectDevice("default-phone-1") from "mom" must NOT revoke default's client.
	if _, err := appMom.RevokeDirectDevice("default-phone-1"); err != nil {
		t.Fatalf("RevokeDirectDevice cross-profile: %v", err)
	}
	if _, err := trDefault.Ping(ctx); err != nil {
		t.Fatalf("mom must not revoke default's client, got %v", err)
	}

	// Verify active profile can still verify lanEnabled auto-start for inactive profile when pairing store is empty.
	_ = appMom.directSecrets.Clear()
	appMom.directPairing = directsync.NewPairingManager(appMom.directSecrets, nil)
	defSyncProf.TransportParams = map[string]string{"lanEnabled": "true"}
	defSyncProf.ActiveTransport = syncpkg.TransportDirect
	defSyncProf.PairedDevices = nil
	if err := syncpkg.SaveProfile(defPaths.SyncProfilePath, defSyncProf); err != nil {
		t.Fatalf("SaveProfile(default): %v", err)
	}
	momSyncProf.TransportParams = map[string]string{"lanEnabled": "false"}
	momSyncProf.PairedDevices = nil
	if !appMom.shouldAutoStartDirectServer(momSyncProf) {
		t.Fatalf("expected shouldAutoStartDirectServer=true when inactive default has lanEnabled=true")
	}
	if strings.TrimSpace(momIdentity.SAS) == "" {
		t.Fatalf("expected non-empty SAS")
	}
}
