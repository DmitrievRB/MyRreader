package directsync

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"MyRreader/internal/sync/secrets"
	"MyRreader/internal/sync/transport"
)

func TestHubDebounceAndImmediateTrigger(t *testing.T) {
	var syncCalls atomic.Int32
	doneCh := make(chan struct{}, 10)
	hub := NewHubCoordinator(80*time.Millisecond, func(ctx context.Context) {
		syncCalls.Add(1)
		doneCh <- struct{}{}
	})
	defer hub.Close()

	// Rapid mutations must coalesce into a single debounced callback.
	for i := 0; i < 6; i++ {
		hub.NotifyMutated()
		time.Sleep(15 * time.Millisecond)
	}

	select {
	case <-doneCh:
	case <-time.After(1 * time.Second):
		t.Fatalf("timed out waiting for debounced hub sync")
	}
	// Give extra window to verify no duplicate triggers fired.
	time.Sleep(120 * time.Millisecond)
	if got := syncCalls.Load(); got != 1 {
		t.Fatalf("expected 1 coalesced debounced sync, got %d", got)
	}

	// TriggerImmediate cancels debounce and fires promptly.
	hub.NotifyMutated()
	hub.TriggerImmediate()
	select {
	case <-doneCh:
	case <-time.After(1 * time.Second):
		t.Fatalf("timed out waiting for immediate hub sync")
	}
	time.Sleep(120 * time.Millisecond)
	if got := syncCalls.Load(); got != 2 {
		t.Fatalf("expected 2 total sync calls after immediate trigger, got %d", got)
	}
}

func TestHubConcurrentPCAccessAndHTTPClients(t *testing.T) {
	tmp := t.TempDir()
	hubDir := filepath.Join(tmp, "sync_hub")
	store := secrets.NewStoreWithProtector(filepath.Join(tmp, "sync_secrets.dpapi"), testProtector{})
	id, err := LoadOrCreateIdentity(filepath.Join(tmp, "directsync"), store, []net.IP{net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	pm := NewPairingManager(store, nil)
	sess, err := pm.StartSession("127.0.0.1", 48731, "pc", "PC", id.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	ex, err := pm.Exchange(PairExchangeRequest{PairToken: sess.PairToken, ClientDeviceID: "phone"}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}

	var autoSyncs atomic.Int32
	hub := NewHubCoordinator(40*time.Millisecond, func(ctx context.Context) {
		autoSyncs.Add(1)
	})
	defer hub.Close()

	srv, err := NewServer(ServerConfig{
		HubDir:     hubDir,
		DeviceID:   "pc",
		DeviceName: "PC",
		Identity:   id,
		Pairing:    pm,
		Hub:        hub,
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{id.Certificate},
	}
	ts.StartTLS()
	defer ts.Close()

	androidTr, err := NewDirectLanTransport(ClientConfig{
		BaseURL:      ts.URL,
		SharedSecret: ex.SharedSecret,
		CertFp:       id.Fingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}
	pcTr := hub.WrapTransport(srv.Store())

	ctx := context.Background()
	if err := pcTr.EnsureDir(ctx, "Books"); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	// Concurrent PC writes + reads and Android HTTP writes + reads on shared library_catalog.json.
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 8; i++ {
				payload := []byte(fmt.Sprintf(`{"worker":%d,"iter":%d}`, worker, i))
				if worker%2 == 0 {
					if _, err := pcTr.Put(ctx, "Books/library_catalog.json", bytes.NewReader(payload), int64(len(payload)), transport.PutOptions{}); err != nil {
						t.Errorf("pc Put: %v", err)
					}
					if _, err := pcTr.List(ctx, "Books"); err != nil {
						t.Errorf("pc List: %v", err)
					}
				} else {
					if _, err := transport.PutBytes(ctx, androidTr, "Books/library_catalog.json", payload, transport.PutOptions{}); err != nil {
						t.Errorf("android Put: %v", err)
					}
					if _, err := androidTr.Stat(ctx, "Books/library_catalog.json"); err != nil {
						t.Errorf("android Stat: %v", err)
					}
				}
			}
		}(g)
	}
	wg.Wait()

	// Final catalog must remain valid and readable by both PC and Android.
	data, _, err := transport.ReadAll(ctx, androidTr, "Books/library_catalog.json", 4096)
	if err != nil || len(data) == 0 {
		t.Fatalf("read final catalog: data=%q err=%v", string(data), err)
	}
	time.Sleep(80 * time.Millisecond)
	if autoSyncs.Load() == 0 {
		t.Fatalf("expected at least one debounced auto-sync after Android mutations")
	}
}
