package directsync

import (
	"context"
	"io"
	"sync"
	"time"

	"MyRreader/internal/sync/transport"
)

// DefaultHubDebounce is the delay before triggering PC Engine sync after Android mutates data/sync_hub/.
const DefaultHubDebounce = 1500 * time.Millisecond

// HubCoordinator serializes concurrent access to data/sync_hub/ between the local PC Engine
// and incoming Android HTTP requests, and triggers debounced PC sync after remote mutations.
type HubCoordinator struct {
	mu            sync.RWMutex
	syncRunMu     sync.Mutex
	debounceDelay time.Duration
	onSync        func(ctx context.Context)

	timerMu sync.Mutex
	timer   *time.Timer
	closed  bool
	rootCtx context.Context
	cancel  context.CancelFunc
}

// NewHubCoordinator creates a HubCoordinator with the given debounce delay and sync callback.
func NewHubCoordinator(debounce time.Duration, onSync func(ctx context.Context)) *HubCoordinator {
	if debounce <= 0 {
		debounce = DefaultHubDebounce
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &HubCoordinator{
		debounceDelay: debounce,
		onSync:        onSync,
		rootCtx:       ctx,
		cancel:        cancel,
	}
}

// RLock acquires a shared read lock on the hub directory.
func (h *HubCoordinator) RLock() {
	if h != nil {
		h.mu.RLock()
	}
}

// RUnlock releases the shared read lock on the hub directory.
func (h *HubCoordinator) RUnlock() {
	if h != nil {
		h.mu.RUnlock()
	}
}

// Lock acquires an exclusive write lock on the hub directory.
func (h *HubCoordinator) Lock() {
	if h != nil {
		h.mu.Lock()
	}
}

// Unlock releases the exclusive write lock on the hub directory.
func (h *HubCoordinator) Unlock() {
	if h != nil {
		h.mu.Unlock()
	}
}

// NotifyMutated schedules (or resets) a debounced PC sync against the hub.
func (h *HubCoordinator) NotifyMutated() {
	if h == nil || h.onSync == nil {
		return
	}
	h.timerMu.Lock()
	defer h.timerMu.Unlock()
	if h.closed {
		return
	}
	if h.timer != nil {
		h.timer.Stop()
	}
	h.timer = time.AfterFunc(h.debounceDelay, func() {
		h.dispatchSync()
	})
}

// TriggerImmediate cancels any pending debounce timer and starts PC sync immediately in the background.
func (h *HubCoordinator) TriggerImmediate() {
	if h == nil || h.onSync == nil {
		return
	}
	h.timerMu.Lock()
	if h.closed {
		h.timerMu.Unlock()
		return
	}
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	h.timerMu.Unlock()
	go h.dispatchSync()
}

func (h *HubCoordinator) dispatchSync() {
	if h == nil || h.onSync == nil {
		return
	}
	select {
	case <-h.rootCtx.Done():
		return
	default:
	}
	h.syncRunMu.Lock()
	defer h.syncRunMu.Unlock()
	select {
	case <-h.rootCtx.Done():
		return
	default:
	}
	ctx, cancel := context.WithTimeout(h.rootCtx, 2*time.Minute)
	defer cancel()
	h.onSync(ctx)
}

// Close stops pending timers and cancels any running background sync.
func (h *HubCoordinator) Close() {
	if h == nil {
		return
	}
	h.timerMu.Lock()
	h.closed = true
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
	h.timerMu.Unlock()
	h.cancel()
}

// WrapTransport wraps inner so that PC Engine reads/writes against data/sync_hub/ synchronize with HubCoordinator.
func (h *HubCoordinator) WrapTransport(inner transport.Transport) transport.Transport {
	if h == nil || inner == nil {
		return inner
	}
	return &coordinatedTransport{
		inner: inner,
		hub:   h,
	}
}

type coordinatedTransport struct {
	inner transport.Transport
	hub   *HubCoordinator
}

func (c *coordinatedTransport) ID() string                        { return c.inner.ID() }
func (c *coordinatedTransport) DisplayName() string               { return c.inner.DisplayName() }
func (c *coordinatedTransport) Capabilities() transport.Capabilities { return c.inner.Capabilities() }

func (c *coordinatedTransport) Ping(ctx context.Context) (transport.Quota, error) {
	c.hub.RLock()
	defer c.hub.RUnlock()
	return c.inner.Ping(ctx)
}

func (c *coordinatedTransport) EnsureDir(ctx context.Context, relDir string) error {
	c.hub.Lock()
	defer c.hub.Unlock()
	return c.inner.EnsureDir(ctx, relDir)
}

func (c *coordinatedTransport) List(ctx context.Context, relDir string) ([]transport.RemoteFile, error) {
	c.hub.RLock()
	defer c.hub.RUnlock()
	return c.inner.List(ctx, relDir)
}

func (c *coordinatedTransport) Stat(ctx context.Context, relPath string) (transport.RemoteFile, error) {
	c.hub.RLock()
	defer c.hub.RUnlock()
	return c.inner.Stat(ctx, relPath)
}

func (c *coordinatedTransport) Open(ctx context.Context, relPath string) (io.ReadCloser, transport.RemoteFile, error) {
	c.hub.RLock()
	rc, meta, err := c.inner.Open(ctx, relPath)
	if err != nil {
		c.hub.RUnlock()
		return nil, transport.RemoteFile{}, err
	}
	return &rlockReadCloser{
		rc:  rc,
		hub: c.hub,
	}, meta, nil
}

func (c *coordinatedTransport) Put(ctx context.Context, relPath string, r io.ReadSeeker, size int64, opt transport.PutOptions) (transport.RemoteFile, error) {
	c.hub.Lock()
	defer c.hub.Unlock()
	return c.inner.Put(ctx, relPath, r, size, opt)
}

func (c *coordinatedTransport) Move(ctx context.Context, srcPath, dstPath string) error {
	c.hub.Lock()
	defer c.hub.Unlock()
	return c.inner.Move(ctx, srcPath, dstPath)
}

func (c *coordinatedTransport) Delete(ctx context.Context, relPath string) error {
	c.hub.Lock()
	defer c.hub.Unlock()
	return c.inner.Delete(ctx, relPath)
}

type rlockReadCloser struct {
	rc   io.ReadCloser
	hub  *HubCoordinator
	once sync.Once
}

func (r *rlockReadCloser) Read(p []byte) (int, error) {
	return r.rc.Read(p)
}

func (r *rlockReadCloser) Close() error {
	err := r.rc.Close()
	r.once.Do(func() {
		r.hub.RUnlock()
	})
	return err
}
