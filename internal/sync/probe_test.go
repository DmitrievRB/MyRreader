package sync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"MyRreader/internal/sync/transport"
)

type probeErrorTransport struct {
	transport.Transport
	failOn string
	err    error
}

func (p *probeErrorTransport) Ping(ctx context.Context) (transport.Quota, error) {
	if p.failOn == "ping" {
		return transport.Quota{}, p.err
	}
	return p.Transport.Ping(ctx)
}

func (p *probeErrorTransport) EnsureDir(ctx context.Context, relDir string) error {
	if p.failOn == "ensure_dir" {
		return p.err
	}
	return p.Transport.EnsureDir(ctx, relDir)
}

func (p *probeErrorTransport) Put(ctx context.Context, relPath string, r io.ReadSeeker, size int64, opt transport.PutOptions) (transport.RemoteFile, error) {
	if p.failOn == "put" {
		return transport.RemoteFile{}, p.err
	}
	return p.Transport.Put(ctx, relPath, r, size, opt)
}

func (p *probeErrorTransport) Open(ctx context.Context, relPath string) (io.ReadCloser, transport.RemoteFile, error) {
	if p.failOn == "open" {
		return nil, transport.RemoteFile{}, p.err
	}
	return p.Transport.Open(ctx, relPath)
}

func (p *probeErrorTransport) Move(ctx context.Context, srcPath, dstPath string) error {
	if p.failOn == "move" {
		return p.err
	}
	return p.Transport.Move(ctx, srcPath, dstPath)
}

func (p *probeErrorTransport) Delete(ctx context.Context, relPath string) error {
	if p.failOn == "delete" {
		return p.err
	}
	return p.Transport.Delete(ctx, relPath)
}

func TestProbeTransportSuccessAndCleanup(t *testing.T) {
	mem := transport.NewMemoryTransport()
	mem.SetQuota(transport.Quota{
		UsedBytes:  1024,
		TotalBytes: 5 * 1024 * 1024 * 1024,
		Known:      true,
	})

	res := ProbeTransport(context.Background(), mem, "Books")
	if !res.OK {
		t.Fatalf("expected OK probe, got err=%q (%s)", res.ErrorMessage, res.ErrorCode)
	}
	if !res.QuotaKnown || res.TotalBytes != 5*1024*1024*1024 || res.FreeBytes != 5*1024*1024*1024 {
		t.Fatalf("unexpected quota: %+v", res)
	}
	if len(res.Steps) != 6 {
		t.Fatalf("expected 6 probe steps, got %d", len(res.Steps))
	}

	// Ensure subfolders were created and probe files were removed.
	for _, dir := range []string{
		"Books",
		"Books/.myreader_positions",
		"Books/.myreader_quotes",
		"Books/.myreader_layers",
		"Books/.myreader_vocab",
	} {
		info, err := mem.Stat(context.Background(), dir)
		if err != nil || !info.IsDir {
			t.Fatalf("expected directory %q to exist, err=%v", dir, err)
		}
	}
	if _, err := mem.Stat(context.Background(), "Books/.myreader_probe"); !errors.Is(err, transport.ErrNotFound) {
		t.Fatalf("expected .myreader_probe to be deleted, err=%v", err)
	}
	if _, err := mem.Stat(context.Background(), "Books/.myreader_probe.moved"); !errors.Is(err, transport.ErrNotFound) {
		t.Fatalf("expected .myreader_probe.moved to be deleted, err=%v", err)
	}
}

func TestProbeTransportRootEmptyForLegacyGDrive(t *testing.T) {
	mem := transport.NewMemoryTransport()
	res := ProbeTransport(context.Background(), mem, "")
	if !res.OK {
		t.Fatalf("expected OK probe with empty booksRoot, got %+v", res)
	}
	if _, err := mem.Stat(context.Background(), ".myreader_positions"); err != nil {
		t.Fatalf("expected .myreader_positions at root: %v", err)
	}
	if _, err := mem.Stat(context.Background(), ".myreader_probe"); !errors.Is(err, transport.ErrNotFound) {
		t.Fatalf("expected root .myreader_probe to be cleaned up, err=%v", err)
	}
}

func TestProbeTransportErrorClassification(t *testing.T) {
	cases := []struct {
		failOn   string
		err      error
		wantCode string
	}{
		{failOn: "ping", err: fmt.Errorf("wrap: %w", transport.ErrUnauthorized), wantCode: "unauthorized"},
		{failOn: "ensure_dir", err: fmt.Errorf("wrap: %w", transport.ErrForbidden), wantCode: "forbidden"},
		{failOn: "put", err: fmt.Errorf("wrap: %w", transport.ErrQuotaExceeded), wantCode: "quota_exceeded"},
		{failOn: "move", err: &transport.RateLimitError{Err: errors.New("429")}, wantCode: "rate_limited"},
		{failOn: "open", err: fmt.Errorf("wrap: %w", transport.ErrOffline), wantCode: "offline"},
	}

	for _, tc := range cases {
		mem := transport.NewMemoryTransport()
		wrapped := &probeErrorTransport{Transport: mem, failOn: tc.failOn, err: tc.err}
		res := ProbeTransport(context.Background(), wrapped, "Books")
		if res.OK {
			t.Fatalf("expected failure on %s", tc.failOn)
		}
		if res.ErrorCode != tc.wantCode {
			t.Fatalf("failOn=%s: got code %q, want %q", tc.failOn, res.ErrorCode, tc.wantCode)
		}
	}
}
