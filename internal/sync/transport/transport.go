package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// RemoteFile describes a file or directory inside a Transport root.
type RemoteFile struct {
	Path    string
	Name    string
	Size    int64
	MD5     string // "" if provider does not expose MD5
	SHA256  string // "" if provider does not expose SHA256
	ModTime time.Time
	ETag    string // provider revision/ETag; "" if unavailable
	IsDir   bool
}

// Quota describes storage usage and capacity reported by Ping.
type Quota struct {
	UsedBytes  int64
	TotalBytes int64
	Known      bool
}

// Capabilities declares optional features supported by a Transport implementation.
type Capabilities struct {
	ContentMD5       bool // provider returns MD5 in List/Stat
	ContentSHA256    bool // provider returns SHA256 in List/Stat
	Quota            bool // Ping returns populated Quota
	ConditionalWrite bool // Put honors PutOptions.IfMatchETag
	NativeMove       bool // Move runs server-side without re-uploading bytes
}

// PutOptions controls optional upload preconditions.
type PutOptions struct {
	IfMatchETag string // ignored when !Capabilities().ConditionalWrite
}

// Transport abstracts a remote or local synchronization storage backend.
// All paths passed into Transport methods are relative to the backend root.
type Transport interface {
	ID() string
	DisplayName() string
	Capabilities() Capabilities

	Ping(ctx context.Context) (Quota, error)
	EnsureDir(ctx context.Context, relDir string) error
	List(ctx context.Context, relDir string) ([]RemoteFile, error)
	Stat(ctx context.Context, relPath string) (RemoteFile, error)
	Open(ctx context.Context, relPath string) (io.ReadCloser, RemoteFile, error)
	Put(ctx context.Context, relPath string, r io.ReadSeeker, size int64, opt PutOptions) (RemoteFile, error)
	Move(ctx context.Context, srcPath, dstPath string) error
	Delete(ctx context.Context, relPath string) error
}

// Typed sentinel errors mapped consistently across all transports.
var (
	ErrNotFound      = errors.New("transport: not found")
	ErrUnauthorized  = errors.New("transport: unauthorized")
	ErrForbidden     = errors.New("transport: forbidden")
	ErrRateLimited   = errors.New("transport: rate limited")
	ErrQuotaExceeded = errors.New("transport: quota exceeded")
	ErrOffline       = errors.New("transport: offline")
	ErrConflict      = errors.New("transport: conflict")
	ErrInvalidPath   = errors.New("transport: invalid path")
)

// RateLimitError wraps ErrRateLimited with an optional server-provided Retry-After delay.
type RateLimitError struct {
	RetryAfter time.Duration
	Err        error
}

// Error implements error.
func (e *RateLimitError) Error() string {
	if e == nil {
		return ErrRateLimited.Error()
	}
	base := ErrRateLimited.Error()
	if e.Err != nil {
		base = fmt.Sprintf("%s: %v", base, e.Err)
	}
	if e.RetryAfter > 0 {
		return fmt.Sprintf("%s (retry after %s)", base, e.RetryAfter)
	}
	return base
}

// Unwrap returns ErrRateLimited so errors.Is(err, ErrRateLimited) matches.
func (e *RateLimitError) Unwrap() error {
	return ErrRateLimited
}

// RetryAfterOf extracts a positive Retry-After hint from a RateLimitError chain.
func RetryAfterOf(err error) (time.Duration, bool) {
	var rl *RateLimitError
	if errors.As(err, &rl) && rl != nil && rl.RetryAfter > 0 {
		return rl.RetryAfter, true
	}
	return 0, false
}
