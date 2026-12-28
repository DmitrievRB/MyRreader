package gdrive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"MyRreader/internal/sync/transport"
)

const (
	// PublicTransportID identifies the public drive.file mode rooted at MyReader/Books.
	PublicTransportID = "gdrive"
	// LegacyTransportID identifies the user-configured Drive folder mode (full drive scope).
	LegacyTransportID = "gdrive_legacy"
)

// ProviderIDStore persists path -> Google Drive fileId mappings (e.g. via SQLite remote_state).
type ProviderIDStore interface {
	GetProviderID(transportID, relPath string) (string, bool)
	SetProviderID(transportID, relPath, providerID string)
	DeleteProviderID(transportID, relPath string)
}

type cachedDriveNode struct {
	id       string
	parentID string
	isDir    bool
}

// GoogleDriveTransport adapts a Google Drive Manager to transport.Transport.
// It keeps a thread-safe path -> provider_id cache and resolves duplicate names deterministically.
type GoogleDriveTransport struct {
	manager     *Manager
	rootID      string
	transportID string
	store       ProviderIDStore

	mu      sync.RWMutex
	idCache map[string]cachedDriveNode // keyed by transport.PathKey(cleanPath)
}

// NewGoogleDriveTransport wraps manager in a transport.Transport rooted at rootID.
// If rootID is empty, the configured BooksFolderID (or "root") is used.
func NewGoogleDriveTransport(manager *Manager, rootID string) *GoogleDriveTransport {
	return &GoogleDriveTransport{
		manager:     manager,
		rootID:      strings.TrimSpace(rootID),
		transportID: LegacyTransportID,
		idCache:     make(map[string]cachedDriveNode),
	}
}

// WithID sets the persistent transport identifier (e.g. PublicTransportID "gdrive").
func (g *GoogleDriveTransport) WithID(id string) *GoogleDriveTransport {
	clean := strings.TrimSpace(id)
	if clean != "" {
		g.transportID = clean
	}
	return g
}

// WithProviderIDStore attaches an optional persistent store (remote_state) for path -> fileId mappings.
func (g *GoogleDriveTransport) WithProviderIDStore(store ProviderIDStore) *GoogleDriveTransport {
	g.mu.Lock()
	g.store = store
	g.mu.Unlock()
	return g
}

// ID implements transport.Transport.
func (g *GoogleDriveTransport) ID() string {
	if g.transportID != "" {
		return g.transportID
	}
	return LegacyTransportID
}

// EnsureAppRootBooksFolder idempotently finds or creates MyReader/Books under Drive root
// and saves Books as the manager's configured library folder.
// In drive.file mode Drive only returns folders created by this app.
func (m *Manager) EnsureAppRootBooksFolder(ctx context.Context) (*DriveFile, error) {
	if m == nil {
		return nil, ErrNotConfigured
	}
	appRoot, err := m.ensureChildFolder(ctx, "root", AppRootFolderName)
	if err != nil {
		return nil, err
	}
	books, err := m.ensureChildFolder(ctx, appRoot.ID, AppBooksFolderName)
	if err != nil {
		return nil, err
	}
	displayPath := "Мой Диск / " + AppRootFolderName + " / " + AppBooksFolderName
	if _, err := m.SetFolders(books.ID, books.Name, displayPath); err != nil {
		return nil, err
	}
	return books, nil
}

func (m *Manager) ensureChildFolder(ctx context.Context, parentID, name string) (*DriveFile, error) {
	children, err := m.ListChildren(ctx, parentID, true)
	if err != nil {
		return nil, err
	}
	targetKey := transport.PathKey(name)
	var matches []DriveFile
	for _, ch := range children {
		if ch.Trashed || !ch.IsFolder {
			continue
		}
		if transport.PathKey(ch.Name) == targetKey {
			matches = append(matches, ch)
		}
	}
	if len(matches) > 0 {
		best := pickNewestDriveFile(matches, name)
		return &best, nil
	}
	return m.CreateFolder(ctx, parentID, name)
}

// DisplayName implements transport.Transport.
func (g *GoogleDriveTransport) DisplayName() string {
	return "Google Drive"
}

// Capabilities implements transport.Transport.
func (g *GoogleDriveTransport) Capabilities() transport.Capabilities {
	return transport.Capabilities{
		ContentMD5:       true,
		ContentSHA256:    false,
		Quota:            true,
		ConditionalWrite: false,
		NativeMove:       true,
	}
}

func (g *GoogleDriveTransport) effectiveRootID() string {
	if g.rootID != "" {
		return g.rootID
	}
	if g.manager != nil {
		if id := strings.TrimSpace(g.manager.Status().BooksFolderID); id != "" {
			return id
		}
	}
	return "root"
}

// Ping implements transport.Transport.
func (g *GoogleDriveTransport) Ping(ctx context.Context) (transport.Quota, error) {
	used, total, known, err := g.manager.GetStorageQuota(ctx)
	if err != nil {
		return transport.Quota{}, mapDriveError(err)
	}
	return transport.Quota{
		UsedBytes:  used,
		TotalBytes: total,
		Known:      known,
	}, nil
}

// EnsureDir implements transport.Transport idempotently, creating missing parent folders.
func (g *GoogleDriveTransport) EnsureDir(ctx context.Context, relDir string) error {
	clean, err := transport.CleanRelDir(relDir)
	if err != nil {
		return err
	}
	_, err = g.ensureDirID(ctx, clean)
	return err
}

// List implements transport.Transport (non-recursive, deduplicating Drive name collisions).
func (g *GoogleDriveTransport) List(ctx context.Context, relDir string) ([]transport.RemoteFile, error) {
	clean, err := transport.CleanRelDir(relDir)
	if err != nil {
		return nil, err
	}
	dirID, err := g.resolveDirID(ctx, clean)
	if err != nil {
		return nil, err
	}
	children, err := g.manager.ListChildren(ctx, dirID, false)
	if err != nil {
		mapped := mapDriveError(err)
		if errors.Is(mapped, transport.ErrNotFound) && clean != "" {
			g.evictPath(clean)
		}
		return nil, mapped
	}

	selected := selectBestByName(children, clean)
	out := make([]transport.RemoteFile, 0, len(selected))
	for _, f := range selected {
		childRel := f.Name
		if clean != "" {
			childRel = path.Join(clean, f.Name)
		}
		childClean, normErr := transport.CleanRelPath(childRel)
		if normErr != nil {
			continue
		}
		g.putCache(childClean, cachedDriveNode{id: f.ID, parentID: dirID, isDir: f.IsFolder})
		out = append(out, driveFileToRemote(childClean, f))
	}
	sort.Slice(out, func(i, j int) bool {
		return transport.PathKey(out[i].Name) < transport.PathKey(out[j].Name)
	})
	return out, nil
}

// Stat implements transport.Transport.
func (g *GoogleDriveTransport) Stat(ctx context.Context, relPath string) (transport.RemoteFile, error) {
	clean, err := transport.CleanRelPath(relPath)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	f, _, err := g.resolveFile(ctx, clean)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	return driveFileToRemote(clean, *f), nil
}

// Open implements transport.Transport with streaming media download.
func (g *GoogleDriveTransport) Open(ctx context.Context, relPath string) (io.ReadCloser, transport.RemoteFile, error) {
	clean, err := transport.CleanRelPath(relPath)
	if err != nil {
		return nil, transport.RemoteFile{}, err
	}
	f, parentID, err := g.resolveFile(ctx, clean)
	if err != nil {
		return nil, transport.RemoteFile{}, err
	}
	if f.IsFolder {
		return nil, transport.RemoteFile{}, fmt.Errorf("%w: %s is a directory", transport.ErrNotFound, clean)
	}
	rc, err := g.manager.OpenFile(ctx, f.ID)
	if err != nil {
		mapped := mapDriveError(err)
		if errors.Is(mapped, transport.ErrNotFound) {
			g.evictPath(clean)
			// Retry resolution once in case the cached fileID went stale.
			fresh, _, resErr := g.resolveFile(ctx, clean)
			if resErr != nil {
				return nil, transport.RemoteFile{}, resErr
			}
			if fresh.ID != f.ID && !fresh.IsFolder {
				rc, err = g.manager.OpenFile(ctx, fresh.ID)
				if err != nil {
					return nil, transport.RemoteFile{}, mapDriveError(err)
				}
				g.putCache(clean, cachedDriveNode{id: fresh.ID, parentID: parentID, isDir: false})
				return rc, driveFileToRemote(clean, *fresh), nil
			}
		}
		return nil, transport.RemoteFile{}, mapped
	}
	return rc, driveFileToRemote(clean, *f), nil
}

// Put implements transport.Transport using files.update when the path already exists
// (avoiding duplicates) and files.create otherwise.
func (g *GoogleDriveTransport) Put(ctx context.Context, relPath string, r io.ReadSeeker, size int64, _ transport.PutOptions) (transport.RemoteFile, error) {
	clean, err := transport.CleanRelPath(relPath)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	parent, base := transport.SplitDirBase(clean)
	parentID, err := g.ensureDirID(ctx, parent)
	if err != nil {
		return transport.RemoteFile{}, err
	}
	mimeType := guessMimeType(base)

	existing, _, err := g.resolveChildInParent(ctx, parentID, clean, base)
	if err != nil && !errors.Is(err, transport.ErrNotFound) {
		return transport.RemoteFile{}, err
	}

	var uploaded *DriveFile
	if existing != nil {
		if existing.IsFolder {
			return transport.RemoteFile{}, fmt.Errorf("%w: %s is a directory", transport.ErrConflict, clean)
		}
		uploaded, err = g.manager.UpdateFileContent(ctx, existing.ID, base, mimeType, r, size)
		if err != nil {
			mapped := mapDriveError(err)
			if !errors.Is(mapped, transport.ErrNotFound) {
				return transport.RemoteFile{}, mapped
			}
			// Stale ID disappeared server-side: rewind and create fresh.
			g.evictPath(clean)
			if r != nil {
				if _, seekErr := r.Seek(0, io.SeekStart); seekErr != nil {
					return transport.RemoteFile{}, seekErr
				}
			}
			uploaded, err = g.manager.UploadNewFile(ctx, parentID, base, mimeType, r, size)
			if err != nil {
				return transport.RemoteFile{}, mapDriveError(err)
			}
		}
	} else {
		uploaded, err = g.manager.UploadNewFile(ctx, parentID, base, mimeType, r, size)
		if err != nil {
			return transport.RemoteFile{}, mapDriveError(err)
		}
	}

	g.putCache(clean, cachedDriveNode{id: uploaded.ID, parentID: parentID, isDir: false})
	return driveFileToRemote(clean, *uploaded), nil
}

// Move implements transport.Transport with server-side move and overwrite semantics.
func (g *GoogleDriveTransport) Move(ctx context.Context, srcPath, dstPath string) error {
	srcClean, err := transport.CleanRelPath(srcPath)
	if err != nil {
		return err
	}
	dstClean, err := transport.CleanRelPath(dstPath)
	if err != nil {
		return err
	}

	srcFile, srcParentID, err := g.resolveFile(ctx, srcClean)
	if err != nil {
		return err
	}
	if srcFile.IsFolder {
		return fmt.Errorf("%w: moving directories not supported: %s", transport.ErrInvalidPath, srcClean)
	}

	dstParent, dstBase := transport.SplitDirBase(dstClean)
	dstParentID, err := g.ensureDirID(ctx, dstParent)
	if err != nil {
		return err
	}

	// Overwrite existing target file with a different ID to avoid duplicate names.
	dstExisting, _, dstErr := g.resolveChildInParent(ctx, dstParentID, dstClean, dstBase)
	if dstErr != nil && !errors.Is(dstErr, transport.ErrNotFound) {
		return dstErr
	}
	if dstExisting != nil && dstExisting.ID != srcFile.ID {
		if dstExisting.IsFolder {
			return fmt.Errorf("%w: destination %s is a directory", transport.ErrConflict, dstClean)
		}
		if delErr := g.manager.DeleteFile(ctx, dstExisting.ID); delErr != nil {
			return mapDriveError(delErr)
		}
		g.evictPath(dstClean)
	}

	var addParent, removeParent string
	if dstParentID != srcParentID {
		addParent = dstParentID
		removeParent = srcParentID
	}
	moved, err := g.manager.MoveFile(ctx, srcFile.ID, addParent, removeParent, dstBase)
	if err != nil {
		return mapDriveError(err)
	}

	g.evictPath(srcClean)
	g.putCache(dstClean, cachedDriveNode{id: moved.ID, parentID: dstParentID, isDir: false})
	return nil
}

// Delete implements transport.Transport idempotently.
func (g *GoogleDriveTransport) Delete(ctx context.Context, relPath string) error {
	clean, err := transport.CleanRelPath(relPath)
	if err != nil {
		return err
	}
	f, _, err := g.resolveFile(ctx, clean)
	if err != nil {
		if errors.Is(err, transport.ErrNotFound) {
			g.evictPath(clean)
			return nil
		}
		return err
	}
	if err := g.manager.DeleteFile(ctx, f.ID); err != nil {
		mapped := mapDriveError(err)
		if errors.Is(mapped, transport.ErrNotFound) {
			g.evictPath(clean)
			return nil
		}
		return mapped
	}
	g.evictPath(clean)
	return nil
}

func (g *GoogleDriveTransport) resolveDirID(ctx context.Context, cleanDir string) (string, error) {
	if cleanDir == "" {
		return g.effectiveRootID(), nil
	}
	if node, ok := g.getCache(cleanDir); ok && node.isDir {
		return node.id, nil
	}
	parentID := g.effectiveRootID()
	segments := strings.Split(cleanDir, "/")
	cur := ""
	for _, seg := range segments {
		if cur == "" {
			cur = seg
		} else {
			cur = cur + "/" + seg
		}
		if node, ok := g.getCache(cur); ok && node.isDir {
			parentID = node.id
			continue
		}
		child, _, err := g.resolveChildInParent(ctx, parentID, cur, seg)
		if err != nil {
			return "", err
		}
		if !child.IsFolder {
			return "", fmt.Errorf("%w: %s is not a directory", transport.ErrInvalidPath, cur)
		}
		parentID = child.ID
	}
	return parentID, nil
}

func (g *GoogleDriveTransport) ensureDirID(ctx context.Context, cleanDir string) (string, error) {
	if cleanDir == "" {
		return g.effectiveRootID(), nil
	}
	parentID := g.effectiveRootID()
	segments := strings.Split(cleanDir, "/")
	cur := ""
	for _, seg := range segments {
		if cur == "" {
			cur = seg
		} else {
			cur = cur + "/" + seg
		}
		if node, ok := g.getCache(cur); ok && node.isDir {
			parentID = node.id
			continue
		}
		child, _, err := g.resolveChildInParent(ctx, parentID, cur, seg)
		if err == nil {
			if !child.IsFolder {
				return "", fmt.Errorf("%w: %s is a file", transport.ErrConflict, cur)
			}
			parentID = child.ID
			continue
		}
		if !errors.Is(err, transport.ErrNotFound) {
			return "", err
		}
		created, cErr := g.manager.CreateFolder(ctx, parentID, seg)
		if cErr != nil {
			return "", mapDriveError(cErr)
		}
		g.putCache(cur, cachedDriveNode{id: created.ID, parentID: parentID, isDir: true})
		parentID = created.ID
	}
	return parentID, nil
}

func (g *GoogleDriveTransport) resolveFile(ctx context.Context, cleanPath string) (*DriveFile, string, error) {
	parent, base := transport.SplitDirBase(cleanPath)
	parentID, err := g.resolveDirID(ctx, parent)
	if err != nil {
		return nil, "", err
	}
	if node, ok := g.getCache(cleanPath); ok {
		meta, gErr := g.manager.GetFile(ctx, node.id)
		if gErr == nil && meta != nil && !meta.Trashed {
			return meta, parentID, nil
		}
		if gErr != nil {
			mapped := mapDriveError(gErr)
			if !errors.Is(mapped, transport.ErrNotFound) {
				return nil, "", mapped
			}
		}
		g.evictPath(cleanPath)
	}
	return g.resolveChildInParent(ctx, parentID, cleanPath, base)
}

func (g *GoogleDriveTransport) resolveChildInParent(ctx context.Context, parentID, cleanPath, base string) (*DriveFile, string, error) {
	children, err := g.manager.ListChildren(ctx, parentID, false)
	if err != nil {
		return nil, "", mapDriveError(err)
	}
	targetKey := transport.PathKey(base)
	var matches []DriveFile
	for _, ch := range children {
		if ch.Trashed {
			continue
		}
		if transport.PathKey(ch.Name) == targetKey {
			matches = append(matches, ch)
		}
	}
	if len(matches) == 0 {
		return nil, "", fmt.Errorf("%w: %s", transport.ErrNotFound, cleanPath)
	}
	best := pickNewestDriveFile(matches, cleanPath)
	g.putCache(cleanPath, cachedDriveNode{id: best.ID, parentID: parentID, isDir: best.IsFolder})
	return &best, parentID, nil
}

// selectBestByName groups Drive children case-insensitively and picks one winner per name.
func selectBestByName(children []DriveFile, cleanDir string) []DriveFile {
	groups := make(map[string][]DriveFile)
	for _, ch := range children {
		if ch.Trashed {
			continue
		}
		key := transport.PathKey(ch.Name)
		groups[key] = append(groups[key], ch)
	}
	out := make([]DriveFile, 0, len(groups))
	for _, list := range groups {
		label := list[0].Name
		if cleanDir != "" {
			label = cleanDir + "/" + label
		}
		out = append(out, pickNewestDriveFile(list, label))
	}
	return out
}

// pickNewestDriveFile deterministically chooses the freshest duplicate by ModifiedMs,
// falling back to lexicographical ID order on tie. Duplicates are logged, never deleted.
func pickNewestDriveFile(matches []DriveFile, label string) DriveFile {
	best := matches[0]
	for _, cand := range matches[1:] {
		if cand.ModifiedMs > best.ModifiedMs || (cand.ModifiedMs == best.ModifiedMs && cand.ID > best.ID) {
			best = cand
		}
	}
	if len(matches) > 1 {
		log.Printf("gdrive transport: detected %d duplicate entries for %q, selected id=%s (mod=%d)", len(matches), label, best.ID, best.ModifiedMs)
	}
	return best
}

func driveFileToRemote(cleanPath string, f DriveFile) transport.RemoteFile {
	var modTime time.Time
	if f.ModifiedMs > 0 {
		modTime = time.UnixMilli(f.ModifiedMs).UTC()
	}
	return transport.RemoteFile{
		Path:    cleanPath,
		Name:    f.Name,
		Size:    f.Size,
		MD5:     strings.ToLower(strings.TrimSpace(f.MD5Checksum)),
		ModTime: modTime,
		IsDir:   f.IsFolder,
	}
}

func guessMimeType(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".json"):
		return "application/json"
	case strings.HasSuffix(lower, ".po"):
		return "text/plain; charset=utf-8"
	case strings.HasSuffix(lower, ".fb2"):
		return "application/xml"
	case strings.HasSuffix(lower, ".zip"):
		return "application/zip"
	case strings.HasSuffix(lower, ".epub"):
		return "application/epub+zip"
	default:
		if idx := strings.LastIndex(name, "."); idx >= 0 {
			if mt := mime.TypeByExtension(strings.ToLower(name[idx:])); mt != "" {
				return mt
			}
		}
		return "application/octet-stream"
	}
}

func (g *GoogleDriveTransport) getCache(cleanPath string) (cachedDriveNode, bool) {
	key := transport.PathKey(cleanPath)
	g.mu.RLock()
	node, ok := g.idCache[key]
	store := g.store
	g.mu.RUnlock()
	if ok {
		return node, true
	}
	if store != nil {
		if pid, found := store.GetProviderID(g.ID(), cleanPath); found && pid != "" {
			return cachedDriveNode{id: pid}, true
		}
	}
	return cachedDriveNode{}, false
}

func (g *GoogleDriveTransport) putCache(cleanPath string, node cachedDriveNode) {
	g.mu.Lock()
	g.idCache[transport.PathKey(cleanPath)] = node
	store := g.store
	g.mu.Unlock()
	if store != nil && node.id != "" {
		store.SetProviderID(g.ID(), cleanPath, node.id)
	}
}

func (g *GoogleDriveTransport) evictPath(cleanPath string) {
	key := transport.PathKey(cleanPath)
	g.mu.Lock()
	delete(g.idCache, key)
	store := g.store
	g.mu.Unlock()
	if store != nil {
		store.DeleteProviderID(g.ID(), cleanPath)
	}
}

func mapDriveError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if errors.Is(err, ErrNotConnected) || errors.Is(err, ErrNeedsReconnect) || errors.Is(err, ErrNotConfigured) {
		return fmt.Errorf("%w: %v", transport.ErrUnauthorized, err)
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		code := strings.ToLower(apiErr.Code)
		msg := strings.ToLower(apiErr.Message)
		switch apiErr.StatusCode {
		case 401:
			return fmt.Errorf("%w: %v", transport.ErrUnauthorized, apiErr)
		case 403:
			if strings.Contains(code, "storagequota") || strings.Contains(code, "quotaexceeded") || strings.Contains(msg, "storage quota") {
				return fmt.Errorf("%w: %v", transport.ErrQuotaExceeded, apiErr)
			}
			if strings.Contains(code, "ratelimit") || strings.Contains(msg, "rate limit") {
				return &transport.RateLimitError{RetryAfter: apiErr.RetryAfter, Err: apiErr}
			}
			return fmt.Errorf("%w: %v", transport.ErrForbidden, apiErr)
		case 404:
			return fmt.Errorf("%w: %v", transport.ErrNotFound, apiErr)
		case 409, 412:
			return fmt.Errorf("%w: %v", transport.ErrConflict, apiErr)
		case 429:
			return &transport.RateLimitError{RetryAfter: apiErr.RetryAfter, Err: apiErr}
		case 507:
			return fmt.Errorf("%w: %v", transport.ErrQuotaExceeded, apiErr)
		default:
			if apiErr.StatusCode >= 500 {
				return fmt.Errorf("%w: %v", transport.ErrOffline, apiErr)
			}
		}
		return err
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("%w: %v", transport.ErrOffline, err)
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return fmt.Errorf("%w: %v", transport.ErrOffline, err)
	}
	return err
}
