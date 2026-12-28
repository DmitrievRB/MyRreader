package transport_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"MyRreader/internal/sync/transport"
	"MyRreader/internal/sync/transport/transporttest"
)

func TestLocalFolderTransportContract(t *testing.T) {
	transporttest.Run(t, func(t *testing.T) transporttest.Fixture {
		dir := t.TempDir()
		ft, err := transport.NewLocalFolderTransport(dir)
		if err != nil {
			t.Fatalf("NewLocalFolderTransport: %v", err)
		}
		return transporttest.Fixture{Transport: ft}
	})
}

func TestLocalFolderTransportHashCacheAndTempFiltering(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	ft, err := transport.NewLocalFolderTransport(dir)
	if err != nil {
		t.Fatalf("NewLocalFolderTransport: %v", err)
	}

	// Write a file externally so hash cache is initially cold for it.
	booksDir := filepath.Join(dir, "Books")
	if err := os.MkdirAll(booksDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	extFile := filepath.Join(booksDir, "cached.fb2")
	if err := os.WriteFile(extFile, []byte("cached-book-body"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	// Stale temporary artifact must be hidden from List.
	if err := os.WriteFile(filepath.Join(booksDir, ".tmp-leftover1234"), []byte("partial"), 0o644); err != nil {
		t.Fatalf("WriteFile tmp: %v", err)
	}

	items1, err := ft.List(ctx, "Books")
	if err != nil {
		t.Fatalf("first List: %v", err)
	}
	if len(items1) != 1 || items1[0].Name != "cached.fb2" {
		t.Fatalf("expected only cached.fb2 (temp ignored), got %+v", items1)
	}
	if items1[0].MD5 == "" || items1[0].SHA256 == "" {
		t.Fatalf("expected populated hashes, got %+v", items1[0])
	}
	if got := ft.HashCalcs(); got != 1 {
		t.Fatalf("expected 1 hash computation after first List, got %d", got)
	}

	// Second List and Stat must reuse cached hashes.
	if _, err := ft.List(ctx, "Books"); err != nil {
		t.Fatalf("second List: %v", err)
	}
	if _, err := ft.Stat(ctx, "Books/cached.fb2"); err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if got := ft.HashCalcs(); got != 1 {
		t.Fatalf("expected cache hit (still 1 hash computation), got %d", got)
	}

	// Put leaves no .tmp-* files behind and warms cache directly.
	if _, err := transport.PutBytes(ctx, ft, "Books/fresh.fb2", []byte("fresh-body"), transport.PutOptions{}); err != nil {
		t.Fatalf("PutBytes: %v", err)
	}
	entries, err := os.ReadDir(booksDir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if e.Name() != ".tmp-leftover1234" && strings.HasPrefix(e.Name(), ".tmp-") {
			t.Fatalf("unexpected temp file left behind: %s", e.Name())
		}
	}
	if _, err := ft.Stat(ctx, "Books/fresh.fb2"); err != nil {
		t.Fatalf("Stat fresh: %v", err)
	}
	if got := ft.HashCalcs(); got != 1 {
		t.Fatalf("expected Put to warm cache (still 1 external hash calc), got %d", got)
	}
}

func TestLocalFolderTransportSymlinkEscape(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o644); err != nil {
		t.Fatalf("WriteFile outside: %v", err)
	}

	linkPath := filepath.Join(root, "escape_dir")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skipf("symlinks unavailable in this environment: %v", err)
	}

	ft, err := transport.NewLocalFolderTransport(root)
	if err != nil {
		t.Fatalf("NewLocalFolderTransport: %v", err)
	}
	if _, err := ft.Stat(ctx, "escape_dir/secret.txt"); !errors.Is(err, transport.ErrInvalidPath) {
		t.Fatalf("Stat through symlink escape: got %v, want ErrInvalidPath", err)
	}
	if _, err := transport.PutBytes(ctx, ft, "escape_dir/evil.txt", []byte("x"), transport.PutOptions{}); !errors.Is(err, transport.ErrInvalidPath) {
		t.Fatalf("Put through symlink escape: got %v, want ErrInvalidPath", err)
	}
}
