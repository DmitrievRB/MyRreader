package fsutil

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteAndCopyFileAtomic(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "nested", "data.bin")

	payload := []byte("hello atomic world")
	if err := WriteFileAtomic(dst, payload, 0o644); err != nil {
		t.Fatalf("WriteFileAtomic failed: %v", err)
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("got %q, want %q", got, payload)
	}

	// Overwrite atomically
	payload2 := []byte("updated atomic payload")
	if err := WriteFileAtomic(dst, payload2, 0o644); err != nil {
		t.Fatalf("WriteFileAtomic overwrite failed: %v", err)
	}
	got2, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("ReadFile after overwrite failed: %v", err)
	}
	if !bytes.Equal(got2, payload2) {
		t.Fatalf("got %q, want %q", got2, payload2)
	}

	// CopyFileAtomic
	copied := filepath.Join(dir, "copied.bin")
	if err := CopyFileAtomic(dst, copied); err != nil {
		t.Fatalf("CopyFileAtomic failed: %v", err)
	}
	gotCopy, err := os.ReadFile(copied)
	if err != nil {
		t.Fatalf("ReadFile copy failed: %v", err)
	}
	if !bytes.Equal(gotCopy, payload2) {
		t.Fatalf("copy mismatch: got %q, want %q", gotCopy, payload2)
	}

	// Ensure no leftover .tmp-* files
	entries, err := os.ReadDir(filepath.Dir(dst))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "data.bin" {
			t.Errorf("unexpected leftover file in dir: %s", e.Name())
		}
	}
}
