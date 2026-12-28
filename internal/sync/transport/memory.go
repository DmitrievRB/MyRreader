package transport

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

type memoryEntry struct {
	path    string
	name    string
	isDir   bool
	data    []byte
	md5     string
	sha256  string
	etag    string
	modTime time.Time
}

// MemoryTransport is a thread-safe in-memory Transport intended for unit, contract,
// and multi-device convergence tests.
type MemoryTransport struct {
	mu      sync.RWMutex
	id      string
	name    string
	entries map[string]*memoryEntry // keyed by PathKey(cleanPath)
	quota   Quota
	now     func() time.Time
	rev     atomic.Uint64

	faultHook func(op string, relPath string) error
	delay     time.Duration
}

// NewMemoryTransport constructs a fresh in-memory Transport.
func NewMemoryTransport() *MemoryTransport {
	return &MemoryTransport{
		id:      "memory",
		name:    "In-Memory",
		entries: make(map[string]*memoryEntry),
		quota:   Quota{TotalBytes: 10 << 30, Known: true},
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// SetFaultHook installs an optional callback invoked before each operation.
// Returning a non-nil error short-circuits the operation with that error.
func (m *MemoryTransport) SetFaultHook(fn func(op string, relPath string) error) {
	m.mu.Lock()
	m.faultHook = fn
	m.mu.Unlock()
}

// SetDelay sets an optional artificial latency before each operation.
func (m *MemoryTransport) SetDelay(d time.Duration) {
	m.mu.Lock()
	m.delay = d
	m.mu.Unlock()
}

// SetQuota overrides the reported storage quota.
func (m *MemoryTransport) SetQuota(q Quota) {
	m.mu.Lock()
	m.quota = q
	m.mu.Unlock()
}

// ID implements Transport.
func (m *MemoryTransport) ID() string { return m.id }

// DisplayName implements Transport.
func (m *MemoryTransport) DisplayName() string { return m.name }

// Capabilities implements Transport.
func (m *MemoryTransport) Capabilities() Capabilities {
	return Capabilities{
		ContentMD5:       true,
		ContentSHA256:    true,
		Quota:            true,
		ConditionalWrite: true,
		NativeMove:       true,
	}
}

func (m *MemoryTransport) preflight(ctx context.Context, op, relPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.RLock()
	hook := m.faultHook
	d := m.delay
	m.mu.RUnlock()
	if d > 0 {
		if err := defaultSleepWithContext(ctx, d); err != nil {
			return err
		}
	}
	if hook != nil {
		if err := hook(op, relPath); err != nil {
			return err
		}
	}
	return nil
}

// Ping implements Transport.
func (m *MemoryTransport) Ping(ctx context.Context) (Quota, error) {
	if err := m.preflight(ctx, "ping", ""); err != nil {
		return Quota{}, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	var used int64
	for _, e := range m.entries {
		if !e.isDir {
			used += int64(len(e.data))
		}
	}
	q := m.quota
	q.UsedBytes = used
	return q, nil
}

// EnsureDir implements Transport.
func (m *MemoryTransport) EnsureDir(ctx context.Context, relDir string) error {
	if err := m.preflight(ctx, "ensure_dir", relDir); err != nil {
		return err
	}
	clean, err := CleanRelDir(relDir)
	if err != nil {
		return err
	}
	if clean == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ensureDirLocked(clean)
}

func (m *MemoryTransport) ensureDirLocked(cleanDir string) error {
	cur := cleanDir
	var chain []string
	for cur != "" {
		chain = append(chain, cur)
		parent, _ := SplitDirBase(cur)
		cur = parent
	}
	for i := len(chain) - 1; i >= 0; i-- {
		p := chain[i]
		key := PathKey(p)
		if existing, ok := m.entries[key]; ok {
			if !existing.isDir {
				return fmt.Errorf("%w: %s is a file", ErrConflict, p)
			}
			continue
		}
		_, base := SplitDirBase(p)
		m.entries[key] = &memoryEntry{
			path:    p,
			name:    base,
			isDir:   true,
			modTime: m.now(),
		}
	}
	return nil
}

// List implements Transport.
func (m *MemoryTransport) List(ctx context.Context, relDir string) ([]RemoteFile, error) {
	if err := m.preflight(ctx, "list", relDir); err != nil {
		return nil, err
	}
	clean, err := CleanRelDir(relDir)
	if err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	if clean != "" {
		dirEntry, ok := m.entries[PathKey(clean)]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, clean)
		}
		if !dirEntry.isDir {
			return nil, fmt.Errorf("%w: %s is not a directory", ErrInvalidPath, clean)
		}
	}

	targetDirKey := PathKey(clean)
	out := make([]RemoteFile, 0)
	for _, e := range m.entries {
		parent, _ := SplitDirBase(e.path)
		if PathKey(parent) == targetDirKey {
			out = append(out, e.toRemoteFile())
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return PathKey(out[i].Name) < PathKey(out[j].Name)
	})
	return out, nil
}

// Stat implements Transport.
func (m *MemoryTransport) Stat(ctx context.Context, relPath string) (RemoteFile, error) {
	if err := m.preflight(ctx, "stat", relPath); err != nil {
		return RemoteFile{}, err
	}
	clean, err := CleanRelPath(relPath)
	if err != nil {
		return RemoteFile{}, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	e, ok := m.entries[PathKey(clean)]
	if !ok {
		return RemoteFile{}, fmt.Errorf("%w: %s", ErrNotFound, clean)
	}
	return e.toRemoteFile(), nil
}

// Open implements Transport.
func (m *MemoryTransport) Open(ctx context.Context, relPath string) (io.ReadCloser, RemoteFile, error) {
	if err := m.preflight(ctx, "open", relPath); err != nil {
		return nil, RemoteFile{}, err
	}
	clean, err := CleanRelPath(relPath)
	if err != nil {
		return nil, RemoteFile{}, err
	}
	m.mu.RLock()
	e, ok := m.entries[PathKey(clean)]
	if !ok || e.isDir {
		m.mu.RUnlock()
		return nil, RemoteFile{}, fmt.Errorf("%w: %s", ErrNotFound, clean)
	}
	buf := make([]byte, len(e.data))
	copy(buf, e.data)
	info := e.toRemoteFile()
	m.mu.RUnlock()
	return io.NopCloser(bytes.NewReader(buf)), info, nil
}

// Put implements Transport.
func (m *MemoryTransport) Put(ctx context.Context, relPath string, r io.ReadSeeker, size int64, opt PutOptions) (RemoteFile, error) {
	if err := m.preflight(ctx, "put", relPath); err != nil {
		return RemoteFile{}, err
	}
	clean, err := CleanRelPath(relPath)
	if err != nil {
		return RemoteFile{}, err
	}
	var data []byte
	if r != nil {
		data, err = io.ReadAll(r)
		if err != nil {
			return RemoteFile{}, err
		}
	}
	if size >= 0 && int64(len(data)) != size {
		return RemoteFile{}, fmt.Errorf("transport: size mismatch for %s: read %d, declared %d", clean, len(data), size)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	key := PathKey(clean)
	if existing, ok := m.entries[key]; ok {
		if existing.isDir {
			return RemoteFile{}, fmt.Errorf("%w: %s is a directory", ErrConflict, clean)
		}
		if opt.IfMatchETag != "" && existing.etag != opt.IfMatchETag {
			return RemoteFile{}, fmt.Errorf("%w: etag mismatch for %s", ErrConflict, clean)
		}
	} else if opt.IfMatchETag != "" {
		return RemoteFile{}, fmt.Errorf("%w: %s does not exist for IfMatchETag", ErrConflict, clean)
	}

	parent, base := SplitDirBase(clean)
	if parent != "" {
		if err := m.ensureDirLocked(parent); err != nil {
			return RemoteFile{}, err
		}
	}

	md5Sum := md5.Sum(data)
	shaSum := sha256.Sum256(data)
	etag := fmt.Sprintf("mem-%d", m.rev.Add(1))
	e := &memoryEntry{
		path:    clean,
		name:    base,
		isDir:   false,
		data:    data,
		md5:     hex.EncodeToString(md5Sum[:]),
		sha256:  hex.EncodeToString(shaSum[:]),
		etag:    etag,
		modTime: m.now(),
	}
	m.entries[key] = e
	return e.toRemoteFile(), nil
}

// Move implements Transport.
func (m *MemoryTransport) Move(ctx context.Context, srcPath, dstPath string) error {
	if err := m.preflight(ctx, "move", srcPath); err != nil {
		return err
	}
	srcClean, err := CleanRelPath(srcPath)
	if err != nil {
		return err
	}
	dstClean, err := CleanRelPath(dstPath)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	srcKey := PathKey(srcClean)
	srcEntry, ok := m.entries[srcKey]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, srcClean)
	}
	if srcEntry.isDir {
		return fmt.Errorf("%w: moving directories not supported: %s", ErrInvalidPath, srcClean)
	}

	dstParent, dstBase := SplitDirBase(dstClean)
	if dstParent != "" {
		if err := m.ensureDirLocked(dstParent); err != nil {
			return err
		}
	}
	dstKey := PathKey(dstClean)
	if existing, exists := m.entries[dstKey]; exists && existing.isDir {
		return fmt.Errorf("%w: destination %s is a directory", ErrConflict, dstClean)
	}

	moved := *srcEntry
	moved.path = dstClean
	moved.name = dstBase
	moved.etag = fmt.Sprintf("mem-%d", m.rev.Add(1))
	moved.modTime = m.now()

	delete(m.entries, srcKey)
	m.entries[dstKey] = &moved
	return nil
}

// Delete implements Transport.
func (m *MemoryTransport) Delete(ctx context.Context, relPath string) error {
	if err := m.preflight(ctx, "delete", relPath); err != nil {
		return err
	}
	clean, err := CleanRelPath(relPath)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.entries, PathKey(clean))
	return nil
}

func (e *memoryEntry) toRemoteFile() RemoteFile {
	return RemoteFile{
		Path:    e.path,
		Name:    e.name,
		Size:    int64(len(e.data)),
		MD5:     e.md5,
		SHA256:  e.sha256,
		ModTime: e.modTime,
		ETag:    e.etag,
		IsDir:   e.isDir,
	}
}
