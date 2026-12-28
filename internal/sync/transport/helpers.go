package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"strings"
	"time"
)

// ReadAll streams relPath into memory enforcing a hard maxBytes limit.
func ReadAll(ctx context.Context, t Transport, relPath string, maxBytes int64) ([]byte, RemoteFile, error) {
	if maxBytes < 0 {
		return nil, RemoteFile{}, fmt.Errorf("transport: invalid maxBytes %d", maxBytes)
	}
	rc, info, err := t.Open(ctx, relPath)
	if err != nil {
		return nil, RemoteFile{}, err
	}
	defer rc.Close()

	data, err := io.ReadAll(io.LimitReader(rc, maxBytes+1))
	if err != nil {
		return nil, RemoteFile{}, err
	}
	if int64(len(data)) > maxBytes {
		return nil, RemoteFile{}, fmt.Errorf("transport: %s exceeds maxBytes (%d)", relPath, maxBytes)
	}
	return data, info, nil
}

// PutBytes uploads an in-memory byte slice using bytes.Reader as io.ReadSeeker.
func PutBytes(ctx context.Context, t Transport, relPath string, data []byte, opt PutOptions) (RemoteFile, error) {
	return t.Put(ctx, relPath, bytes.NewReader(data), int64(len(data)), opt)
}

// PutFile streams a local file from disk via *os.File without loading it into memory.
func PutFile(ctx context.Context, t Transport, relPath, localPath string, opt PutOptions) (RemoteFile, error) {
	f, err := os.Open(localPath)
	if err != nil {
		return RemoteFile{}, err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return RemoteFile{}, err
	}
	return t.Put(ctx, relPath, f, fi.Size(), opt)
}

// Exists checks whether relPath exists using Stat, treating ErrNotFound as (false, nil).
func Exists(ctx context.Context, t Transport, relPath string) (bool, error) {
	_, err := t.Stat(ctx, relPath)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return false, err
}

// RetryPolicy configures retry behavior for WithRetry.
type RetryPolicy struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
	Sleep       func(ctx context.Context, d time.Duration) error
}

// DefaultRetryPolicy returns standard exponential backoff settings for network transports.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts: 3,
		BaseDelay:   250 * time.Millisecond,
		MaxDelay:    5 * time.Second,
		Sleep:       defaultSleepWithContext,
	}
}

// WithRetry decorates t with retry logic for transient failures.
// For Put, r.Seek(0, io.SeekStart) is invoked before every retry attempt.
func WithRetry(t Transport, policy RetryPolicy) Transport {
	if policy.MaxAttempts <= 0 {
		policy.MaxAttempts = 1
	}
	if policy.BaseDelay <= 0 {
		policy.BaseDelay = 100 * time.Millisecond
	}
	if policy.MaxDelay <= 0 {
		policy.MaxDelay = 5 * time.Second
	}
	if policy.Sleep == nil {
		policy.Sleep = defaultSleepWithContext
	}
	return &retryingTransport{inner: t, policy: policy}
}

type retryingTransport struct {
	inner  Transport
	policy RetryPolicy
}

func (r *retryingTransport) ID() string                 { return r.inner.ID() }
func (r *retryingTransport) DisplayName() string        { return r.inner.DisplayName() }
func (r *retryingTransport) Capabilities() Capabilities { return r.inner.Capabilities() }

func (r *retryingTransport) Ping(ctx context.Context) (Quota, error) {
	var q Quota
	err := r.do(ctx, func() error {
		var callErr error
		q, callErr = r.inner.Ping(ctx)
		return callErr
	})
	return q, err
}

func (r *retryingTransport) EnsureDir(ctx context.Context, relDir string) error {
	return r.do(ctx, func() error {
		return r.inner.EnsureDir(ctx, relDir)
	})
}

func (r *retryingTransport) List(ctx context.Context, relDir string) ([]RemoteFile, error) {
	var items []RemoteFile
	err := r.do(ctx, func() error {
		var callErr error
		items, callErr = r.inner.List(ctx, relDir)
		return callErr
	})
	return items, err
}

func (r *retryingTransport) Stat(ctx context.Context, relPath string) (RemoteFile, error) {
	var info RemoteFile
	err := r.do(ctx, func() error {
		var callErr error
		info, callErr = r.inner.Stat(ctx, relPath)
		return callErr
	})
	return info, err
}

func (r *retryingTransport) Open(ctx context.Context, relPath string) (io.ReadCloser, RemoteFile, error) {
	var rc io.ReadCloser
	var info RemoteFile
	err := r.do(ctx, func() error {
		var callErr error
		rc, info, callErr = r.inner.Open(ctx, relPath)
		return callErr
	})
	return rc, info, err
}

func (r *retryingTransport) Put(ctx context.Context, relPath string, body io.ReadSeeker, size int64, opt PutOptions) (RemoteFile, error) {
	var info RemoteFile
	var lastErr error
	for attempt := 1; attempt <= r.policy.MaxAttempts; attempt++ {
		if attempt > 1 {
			if body != nil {
				if _, seekErr := body.Seek(0, io.SeekStart); seekErr != nil {
					return RemoteFile{}, fmt.Errorf("transport: rewind before retry: %w", seekErr)
				}
			}
		}
		info, lastErr = r.inner.Put(ctx, relPath, body, size, opt)
		if lastErr == nil {
			return info, nil
		}
		if attempt == r.policy.MaxAttempts || !isRetryableError(ctx, lastErr) {
			return RemoteFile{}, lastErr
		}
		if sleepErr := r.policy.Sleep(ctx, r.backoff(attempt, lastErr)); sleepErr != nil {
			return RemoteFile{}, sleepErr
		}
	}
	return RemoteFile{}, lastErr
}

func (r *retryingTransport) Move(ctx context.Context, srcPath, dstPath string) error {
	return r.do(ctx, func() error {
		return r.inner.Move(ctx, srcPath, dstPath)
	})
}

func (r *retryingTransport) Delete(ctx context.Context, relPath string) error {
	return r.do(ctx, func() error {
		return r.inner.Delete(ctx, relPath)
	})
}

func (r *retryingTransport) do(ctx context.Context, fn func() error) error {
	var lastErr error
	for attempt := 1; attempt <= r.policy.MaxAttempts; attempt++ {
		lastErr = fn()
		if lastErr == nil {
			return nil
		}
		if attempt == r.policy.MaxAttempts || !isRetryableError(ctx, lastErr) {
			return lastErr
		}
		if sleepErr := r.policy.Sleep(ctx, r.backoff(attempt, lastErr)); sleepErr != nil {
			return sleepErr
		}
	}
	return lastErr
}

func (r *retryingTransport) backoff(attempt int, err error) time.Duration {
	if hint, ok := RetryAfterOf(err); ok {
		if hint > r.policy.MaxDelay {
			return r.policy.MaxDelay
		}
		return hint
	}
	delay := r.policy.BaseDelay
	for i := 1; i < attempt; i++ {
		delay *= 2
		if delay >= r.policy.MaxDelay {
			delay = r.policy.MaxDelay
			break
		}
	}
	jitterMax := delay / 4
	if jitterMax > 0 {
		delay += time.Duration(rand.Int64N(int64(jitterMax)))
	}
	if delay > r.policy.MaxDelay {
		return r.policy.MaxDelay
	}
	return delay
}

func isRetryableError(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if errors.Is(err, ErrNotFound) ||
		errors.Is(err, ErrUnauthorized) ||
		errors.Is(err, ErrForbidden) ||
		errors.Is(err, ErrQuotaExceeded) ||
		errors.Is(err, ErrConflict) ||
		errors.Is(err, ErrInvalidPath) {
		return false
	}
	if errors.Is(err, ErrRateLimited) || errors.Is(err, ErrOffline) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "unexpected eof")
}

func defaultSleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
