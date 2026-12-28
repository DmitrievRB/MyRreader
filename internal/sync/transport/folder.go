package transport

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/text/unicode/norm"
)

type hashCacheKey struct {
	path        string
	size        int64
	modTimeNano int64
}

type hashCacheVal struct {
	md5    string
	sha256 string
}

// LocalFolderTransport stores sync files inside a local filesystem directory.
// Writes are atomic (.tmp-<rand> -> Sync -> Rename) and guarded against path/symlink escape.
type LocalFolderTransport struct {
	rootAbs  string
	rootReal string
	id       string
	name     string

	mu        sync.RWMutex
	hashCache map[hashCacheKey]hashCacheVal
	hashCalcs atomic.Int64 // exposed for unit tests verifying hash caching
}

// NewLocalFolderTransport creates a LocalFolderTransport rooted at rootDir (creating it if absent).
func NewLocalFolderTransport(rootDir string) (*LocalFolderTransport, error) {
	if strings.TrimSpace(rootDir) == "" {
		return nil, fmt.Errorf("%w: empty root directory", ErrInvalidPath)
	}
	abs, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	realRoot, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	return &LocalFolderTransport{
		rootAbs:   abs,
		rootReal:  realRoot,
		id:        "folder",
		name:      "Локальная папка",
		hashCache: make(map[hashCacheKey]hashCacheVal),
	}, nil
}

// ID implements Transport.
func (f *LocalFolderTransport) ID() string { return f.id }

// DisplayName implements Transport.
func (f *LocalFolderTransport) DisplayName() string { return f.name }

// Capabilities implements Transport.
func (f *LocalFolderTransport) Capabilities() Capabilities {
	return Capabilities{
		ContentMD5:       true,
		ContentSHA256:    true,
		Quota:            false,
		ConditionalWrite: false,
		NativeMove:       true,
	}
}

// HashCalcs returns the total number of full-file hash computations performed since creation.
func (f *LocalFolderTransport) HashCalcs() int64 {
	return f.hashCalcs.Load()
}

// Ping implements Transport.
func (f *LocalFolderTransport) Ping(ctx context.Context) (Quota, error) {
	if err := ctx.Err(); err != nil {
		return Quota{}, err
	}
	info, err := os.Stat(f.rootReal)
	if err != nil {
		return Quota{}, fmt.Errorf("%w: %v", ErrOffline, err)
	}
	if !info.IsDir() {
		return Quota{}, fmt.Errorf("%w: root is not a directory", ErrInvalidPath)
	}
	return Quota{Known: false}, nil
}

// EnsureDir implements Transport.
func (f *LocalFolderTransport) EnsureDir(ctx context.Context, relDir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	clean, err := CleanRelDir(relDir)
	if err != nil {
		return err
	}
	if clean == "" {
		return nil
	}
	abs, err := f.resolveSafePath(clean)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return err
	}
	// Re-verify resolved path after creation.
	_, err = f.resolveSafePath(clean)
	return err
}

// List implements Transport.
func (f *LocalFolderTransport) List(ctx context.Context, relDir string) ([]RemoteFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	clean, err := CleanRelDir(relDir)
	if err != nil {
		return nil, err
	}
	dirAbs, err := f.resolveSafePath(clean)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dirAbs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, clean)
		}
		return nil, err
	}
	out := make([]RemoteFile, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".tmp-") {
			continue
		}
		nfcName := norm.NFC.String(name)
		var childRel string
		if clean == "" {
			childRel = nfcName
		} else {
			childRel = path.Join(clean, nfcName)
		}
		fullPath := filepath.Join(dirAbs, name)
		if err := f.ensureInsideRoot(fullPath); err != nil {
			return nil, err
		}
		fi, err := os.Stat(fullPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		rf := f.buildRemoteFile(childRel, nfcName, fullPath, fi)
		out = append(out, rf)
	}
	sort.Slice(out, func(i, j int) bool {
		return PathKey(out[i].Name) < PathKey(out[j].Name)
	})
	return out, nil
}

// Stat implements Transport.
func (f *LocalFolderTransport) Stat(ctx context.Context, relPath string) (RemoteFile, error) {
	if err := ctx.Err(); err != nil {
		return RemoteFile{}, err
	}
	clean, err := CleanRelPath(relPath)
	if err != nil {
		return RemoteFile{}, err
	}
	abs, err := f.resolveSafePath(clean)
	if err != nil {
		return RemoteFile{}, err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return RemoteFile{}, fmt.Errorf("%w: %s", ErrNotFound, clean)
		}
		return RemoteFile{}, err
	}
	_, base := SplitDirBase(clean)
	return f.buildRemoteFile(clean, base, abs, fi), nil
}

// Open implements Transport.
func (f *LocalFolderTransport) Open(ctx context.Context, relPath string) (io.ReadCloser, RemoteFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, RemoteFile{}, err
	}
	clean, err := CleanRelPath(relPath)
	if err != nil {
		return nil, RemoteFile{}, err
	}
	abs, err := f.resolveSafePath(clean)
	if err != nil {
		return nil, RemoteFile{}, err
	}
	file, err := os.Open(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, RemoteFile{}, fmt.Errorf("%w: %s", ErrNotFound, clean)
		}
		return nil, RemoteFile{}, err
	}
	fi, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, RemoteFile{}, err
	}
	if fi.IsDir() {
		_ = file.Close()
		return nil, RemoteFile{}, fmt.Errorf("%w: %s is a directory", ErrNotFound, clean)
	}
	_, base := SplitDirBase(clean)
	return file, f.buildRemoteFile(clean, base, abs, fi), nil
}

// Put implements Transport using atomic temp file write, fsync, and rename.
func (f *LocalFolderTransport) Put(ctx context.Context, relPath string, r io.ReadSeeker, size int64, _ PutOptions) (RemoteFile, error) {
	if err := ctx.Err(); err != nil {
		return RemoteFile{}, err
	}
	clean, err := CleanRelPath(relPath)
	if err != nil {
		return RemoteFile{}, err
	}
	abs, err := f.resolveSafePath(clean)
	if err != nil {
		return RemoteFile{}, err
	}
	parent := filepath.Dir(abs)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return RemoteFile{}, err
	}
	if err := f.ensureInsideRoot(parent); err != nil {
		return RemoteFile{}, err
	}

	tmpPath, err := randomTempPath(parent)
	if err != nil {
		return RemoteFile{}, err
	}
	tmpFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return RemoteFile{}, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	md5Hash := md5.New()
	shaHash := sha256.New()
	mw := io.MultiWriter(tmpFile, md5Hash, shaHash)
	var written int64
	if r != nil {
		written, err = io.Copy(mw, r)
		if err != nil {
			_ = tmpFile.Close()
			return RemoteFile{}, err
		}
	}
	if size >= 0 && written != size {
		_ = tmpFile.Close()
		return RemoteFile{}, fmt.Errorf("transport: size mismatch for %s: wrote %d, declared %d", clean, written, size)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return RemoteFile{}, err
	}
	if err := tmpFile.Close(); err != nil {
		return RemoteFile{}, err
	}

	if err := ctx.Err(); err != nil {
		return RemoteFile{}, err
	}
	if err := os.Rename(tmpPath, abs); err != nil {
		return RemoteFile{}, err
	}
	cleanup = false

	fi, err := os.Stat(abs)
	if err != nil {
		return RemoteFile{}, err
	}
	md5Hex := hex.EncodeToString(md5Hash.Sum(nil))
	shaHex := hex.EncodeToString(shaHash.Sum(nil))
	f.storeHashes(clean, fi.Size(), fi.ModTime().UnixNano(), md5Hex, shaHex)

	_, base := SplitDirBase(clean)
	return RemoteFile{
		Path:    clean,
		Name:    base,
		Size:    fi.Size(),
		MD5:     md5Hex,
		SHA256:  shaHex,
		ModTime: fi.ModTime().UTC(),
		ETag:    fmt.Sprintf("%d-%d", fi.Size(), fi.ModTime().UnixNano()),
		IsDir:   false,
	}, nil
}

// Move implements Transport using os.Rename within the transport root.
func (f *LocalFolderTransport) Move(ctx context.Context, srcPath, dstPath string) error {
	if err := ctx.Err(); err != nil {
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
	srcAbs, err := f.resolveSafePath(srcClean)
	if err != nil {
		return err
	}
	dstAbs, err := f.resolveSafePath(dstClean)
	if err != nil {
		return err
	}
	if _, err := os.Stat(srcAbs); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrNotFound, srcClean)
		}
		return err
	}
	dstParent := filepath.Dir(dstAbs)
	if err := os.MkdirAll(dstParent, 0o755); err != nil {
		return err
	}
	if err := f.ensureInsideRoot(dstParent); err != nil {
		return err
	}
	if err := os.Rename(srcAbs, dstAbs); err != nil {
		return err
	}
	f.evictPathLocked(srcClean)
	f.evictPathLocked(dstClean)
	return nil
}

// Delete implements Transport idempotently.
func (f *LocalFolderTransport) Delete(ctx context.Context, relPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	clean, err := CleanRelPath(relPath)
	if err != nil {
		return err
	}
	abs, err := f.resolveSafePath(clean)
	if err != nil {
		return err
	}
	err = os.Remove(abs)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f.evictPathLocked(clean)
	return nil
}

func (f *LocalFolderTransport) resolveSafePath(cleanRel string) (string, error) {
	if cleanRel == "" {
		return f.rootReal, nil
	}
	joined := filepath.Join(f.rootReal, filepath.FromSlash(cleanRel))
	if err := f.ensureInsideRoot(joined); err != nil {
		return "", err
	}
	return joined, nil
}

// ensureInsideRoot verifies that candidatePath (or its deepest existing ancestor)
// resolves inside f.rootReal after following symlinks.
func (f *LocalFolderTransport) ensureInsideRoot(candidatePath string) error {
	abs, err := filepath.Abs(candidatePath)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidPath, err)
	}
	if err := checkWithin(f.rootReal, abs); err != nil {
		return err
	}

	probe := abs
	var tail []string
	for {
		realPath, evalErr := filepath.EvalSymlinks(probe)
		if evalErr == nil {
			if err := checkWithin(f.rootReal, realPath); err != nil {
				return err
			}
			// Also check reconstructed path if non-existent suffix exists.
			if len(tail) > 0 {
				rebuilt := realPath
				for i := len(tail) - 1; i >= 0; i-- {
					rebuilt = filepath.Join(rebuilt, tail[i])
				}
				if err := checkWithin(f.rootReal, rebuilt); err != nil {
					return err
				}
			}
			return nil
		}
		if !errors.Is(evalErr, os.ErrNotExist) {
			return fmt.Errorf("%w: symlink check failed: %v", ErrInvalidPath, evalErr)
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return fmt.Errorf("%w: path escapes root", ErrInvalidPath)
		}
		tail = append(tail, filepath.Base(probe))
		probe = parent
	}
}

func checkWithin(root, target string) error {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidPath, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("%w: path escapes root directory", ErrInvalidPath)
	}
	return nil
}

func (f *LocalFolderTransport) buildRemoteFile(cleanRel, name, fullPath string, fi os.FileInfo) RemoteFile {
	rf := RemoteFile{
		Path:    cleanRel,
		Name:    name,
		Size:    fi.Size(),
		ModTime: fi.ModTime().UTC(),
		IsDir:   fi.IsDir(),
	}
	if fi.IsDir() {
		return rf
	}
	rf.ETag = fmt.Sprintf("%d-%d", fi.Size(), fi.ModTime().UnixNano())
	md5Hex, shaHex, err := f.getOrComputeHashes(cleanRel, fullPath, fi.Size(), fi.ModTime().UnixNano())
	if err == nil {
		rf.MD5 = md5Hex
		rf.SHA256 = shaHex
	}
	return rf
}

func (f *LocalFolderTransport) getOrComputeHashes(cleanRel, fullPath string, size, modNano int64) (string, string, error) {
	key := hashCacheKey{path: PathKey(cleanRel), size: size, modTimeNano: modNano}
	f.mu.RLock()
	cached, ok := f.hashCache[key]
	f.mu.RUnlock()
	if ok {
		return cached.md5, cached.sha256, nil
	}

	file, err := os.Open(fullPath)
	if err != nil {
		return "", "", err
	}
	defer file.Close()

	md5Hash := md5.New()
	shaHash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(md5Hash, shaHash), file); err != nil {
		return "", "", err
	}
	f.hashCalcs.Add(1)
	md5Hex := hex.EncodeToString(md5Hash.Sum(nil))
	shaHex := hex.EncodeToString(shaHash.Sum(nil))
	f.storeHashes(cleanRel, size, modNano, md5Hex, shaHex)
	return md5Hex, shaHex, nil
}

func (f *LocalFolderTransport) storeHashes(cleanRel string, size, modNano int64, md5Hex, shaHex string) {
	key := hashCacheKey{path: PathKey(cleanRel), size: size, modTimeNano: modNano}
	f.mu.Lock()
	f.hashCache[key] = hashCacheVal{md5: md5Hex, sha256: shaHex}
	f.mu.Unlock()
}

func (f *LocalFolderTransport) evictPathLocked(cleanRel string) {
	pk := PathKey(cleanRel)
	f.mu.Lock()
	for k := range f.hashCache {
		if k.path == pk {
			delete(f.hashCache, k)
		}
	}
	f.mu.Unlock()
}

func randomTempPath(dir string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return filepath.Join(dir, ".tmp-"+hex.EncodeToString(b[:])), nil
}
