package transporttest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"MyRreader/internal/sync/transport"
)

// FaultKind identifies a transient or permanent backend error to inject in contract tests.
type FaultKind int

const (
	FaultUnauthorized FaultKind = iota
	FaultForbidden
	FaultRateLimited
	FaultQuotaExceeded
	FaultOffline
)

// FaultController is an optional test hook for verifying HTTP/network error mapping and retries.
type FaultController interface {
	SetNextFault(kind FaultKind, retryAfter time.Duration)
	ClearFault()
}

// Fixture holds a fresh Transport instance created for a single contract subtest.
type Fixture struct {
	Transport transport.Transport
	Faults    FaultController // optional
}

// Factory builds an isolated Fixture per subtest.
type Factory func(t *testing.T) Fixture

// Run executes the shared contract suite against any Transport implementation.
func Run(t *testing.T, factory Factory) {
	t.Helper()

	t.Run("Ping", func(t *testing.T) {
		fx := factory(t)
		ctx := context.Background()
		q, err := fx.Transport.Ping(ctx)
		if err != nil {
			t.Fatalf("Ping() unexpected error: %v", err)
		}
		if fx.Transport.Capabilities().Quota && !q.Known {
			t.Fatalf("Capabilities().Quota is true, but Ping returned Known=false")
		}
		if q.Known && (q.UsedBytes < 0 || q.TotalBytes < 0) {
			t.Fatalf("Ping() returned negative quota: %+v", q)
		}
	})

	t.Run("EnsureDirIdempotent", func(t *testing.T) {
		fx := factory(t)
		ctx := context.Background()
		dir := "Books/.myreader_quotes/processed"
		if err := fx.Transport.EnsureDir(ctx, dir); err != nil {
			t.Fatalf("first EnsureDir(%q): %v", dir, err)
		}
		if err := fx.Transport.EnsureDir(ctx, dir); err != nil {
			t.Fatalf("second EnsureDir(%q): %v", dir, err)
		}
		if err := fx.Transport.EnsureDir(ctx, "Books/.myreader_quotes"); err != nil {
			t.Fatalf("parent EnsureDir: %v", err)
		}
		if err := fx.Transport.EnsureDir(ctx, ""); err != nil {
			t.Fatalf("root EnsureDir: %v", err)
		}
	})

	t.Run("ListEmptyNonRecursiveAndPagination", func(t *testing.T) {
		fx := factory(t)
		ctx := context.Background()
		dir := "Books/list_test"
		if err := fx.Transport.EnsureDir(ctx, dir+"/sub"); err != nil {
			t.Fatalf("EnsureDir: %v", err)
		}
		empty, err := fx.Transport.List(ctx, dir+"/sub")
		if err != nil {
			t.Fatalf("List empty dir: %v", err)
		}
		if len(empty) != 0 {
			t.Fatalf("expected 0 items in empty dir, got %d", len(empty))
		}

		// Nested file must not show up in non-recursive List(dir).
		if _, err := transport.PutBytes(ctx, fx.Transport, dir+"/sub/nested.txt", []byte("nested"), transport.PutOptions{}); err != nil {
			t.Fatalf("Put nested file: %v", err)
		}

		const totalFiles = 35
		for i := 0; i < totalFiles; i++ {
			name := fmt.Sprintf("%s/file_%02d.json", dir, i)
			body := []byte(fmt.Sprintf(`{"i":%d}`, i))
			if _, err := transport.PutBytes(ctx, fx.Transport, name, body, transport.PutOptions{}); err != nil {
				t.Fatalf("Put %s: %v", name, err)
			}
		}

		items, err := fx.Transport.List(ctx, dir)
		if err != nil {
			t.Fatalf("List(%q): %v", dir, err)
		}
		var fileCount, dirCount int
		seen := make(map[string]bool)
		for _, it := range items {
			if it.Name == "nested.txt" {
				t.Fatalf("List(%q) returned nested file %q", dir, it.Path)
			}
			key := transport.PathKey(it.Name)
			if seen[key] {
				t.Fatalf("List(%q) returned duplicate entry %q", dir, it.Name)
			}
			seen[key] = true
			if it.IsDir {
				dirCount++
			} else {
				fileCount++
			}
		}
		if fileCount != totalFiles || dirCount != 1 {
			t.Fatalf("List(%q): got %d files and %d dirs, want %d files and 1 dir", dir, fileCount, dirCount, totalFiles)
		}
	})

	t.Run("StatAndNotFound", func(t *testing.T) {
		fx := factory(t)
		ctx := context.Background()
		_, err := fx.Transport.Stat(ctx, "Books/missing_file.po")
		if !errors.Is(err, transport.ErrNotFound) {
			t.Fatalf("Stat missing: got %v, want ErrNotFound", err)
		}
		exists, err := transport.Exists(ctx, fx.Transport, "Books/missing_file.po")
		if err != nil || exists {
			t.Fatalf("Exists missing: got (%v, %v), want (false, nil)", exists, err)
		}

		p := "Books/stat_target.json"
		payload := []byte(`{"ok":true}`)
		if _, err := transport.PutBytes(ctx, fx.Transport, p, payload, transport.PutOptions{}); err != nil {
			t.Fatalf("Put: %v", err)
		}
		info, err := fx.Transport.Stat(ctx, p)
		if err != nil {
			t.Fatalf("Stat existing: %v", err)
		}
		if info.Size != int64(len(payload)) || info.IsDir || info.Name != "stat_target.json" {
			t.Fatalf("Stat unexpected metadata: %+v", info)
		}
	})

	t.Run("PutOverwriteNoDuplicatesAndRetryRewind", func(t *testing.T) {
		fx := factory(t)
		ctx := context.Background()
		dir := "Books/put_test"
		p := dir + "/catalog.json"
		v1 := []byte(`{"version":1,"title":"first"}`)
		v2 := []byte(`{"version":2,"title":"updated-longer-payload"}`)

		if _, err := transport.PutBytes(ctx, fx.Transport, p, v1, transport.PutOptions{}); err != nil {
			t.Fatalf("Put v1: %v", err)
		}
		if _, err := transport.PutBytes(ctx, fx.Transport, p, v2, transport.PutOptions{}); err != nil {
			t.Fatalf("Put v2: %v", err)
		}

		items, err := fx.Transport.List(ctx, dir)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if len(items) != 1 {
			t.Fatalf("expected 1 file after overwrite, got %d: %+v", len(items), items)
		}
		got, _, err := transport.ReadAll(ctx, fx.Transport, p, 1024)
		if err != nil {
			t.Fatalf("ReadAll: %v", err)
		}
		if !bytes.Equal(got, v2) {
			t.Fatalf("content mismatch: got %q, want %q", got, v2)
		}

		// Verify WithRetry rewinds io.ReadSeeker on transient error.
		var attempts atomic.Int32
		flaky := &failOncePutTransport{
			Transport: fx.Transport,
			failLeft:  &attempts,
		}
		attempts.Store(1)
		v3 := []byte("rewound-readseeker-payload-0123456789")
		retried := transport.WithRetry(flaky, transport.RetryPolicy{
			MaxAttempts: 3,
			BaseDelay:   time.Millisecond,
			MaxDelay:    5 * time.Millisecond,
			Sleep:       func(context.Context, time.Duration) error { return nil },
		})
		if _, err := retried.Put(ctx, p, bytes.NewReader(v3), int64(len(v3)), transport.PutOptions{}); err != nil {
			t.Fatalf("WithRetry Put: %v", err)
		}
		got3, _, err := transport.ReadAll(ctx, fx.Transport, p, 1024)
		if err != nil {
			t.Fatalf("ReadAll v3: %v", err)
		}
		if !bytes.Equal(got3, v3) {
			t.Fatalf("rewound payload mismatch: got %q, want %q", got3, v3)
		}
	})

	t.Run("OpenStreamingLargeFile", func(t *testing.T) {
		fx := factory(t)
		ctx := context.Background()
		p := "Books/large_stream.bin"
		size := 1*1024*1024 + 137
		payload := make([]byte, size)
		for i := range payload {
			payload[i] = byte((i*31 + 17) & 0xff)
		}
		if _, err := fx.Transport.Put(ctx, p, bytes.NewReader(payload), int64(len(payload)), transport.PutOptions{}); err != nil {
			t.Fatalf("Put large file: %v", err)
		}
		rc, info, err := fx.Transport.Open(ctx, p)
		if err != nil {
			t.Fatalf("Open large file: %v", err)
		}
		defer rc.Close()

		got, err := io.ReadAll(rc)
		if err != nil {
			t.Fatalf("ReadAll stream: %v", err)
		}
		if info.Size != int64(size) || !bytes.Equal(got, payload) {
			t.Fatalf("large file mismatch: info.Size=%d, read=%d, want=%d", info.Size, len(got), size)
		}
	})

	t.Run("MoveAndOverwrite", func(t *testing.T) {
		fx := factory(t)
		ctx := context.Background()
		src := "Books/.myreader_quotes/quote_1.json"
		dst := "Books/.myreader_quotes/processed/quote_1.json"

		if err := fx.Transport.Move(ctx, "Books/no_such_file.json", dst); !errors.Is(err, transport.ErrNotFound) {
			t.Fatalf("Move missing src: got %v, want ErrNotFound", err)
		}

		if _, err := transport.PutBytes(ctx, fx.Transport, dst, []byte("old-dst"), transport.PutOptions{}); err != nil {
			t.Fatalf("Put old dst: %v", err)
		}
		body := []byte(`{"id":"quote_1","text":"hello"}`)
		if _, err := transport.PutBytes(ctx, fx.Transport, src, body, transport.PutOptions{}); err != nil {
			t.Fatalf("Put src: %v", err)
		}
		if err := fx.Transport.Move(ctx, src, dst); err != nil {
			t.Fatalf("Move: %v", err)
		}

		if _, err := fx.Transport.Stat(ctx, src); !errors.Is(err, transport.ErrNotFound) {
			t.Fatalf("source still exists after Move: %v", err)
		}
		got, _, err := transport.ReadAll(ctx, fx.Transport, dst, 1024)
		if err != nil {
			t.Fatalf("ReadAll dst: %v", err)
		}
		if !bytes.Equal(got, body) {
			t.Fatalf("moved content mismatch: got %q, want %q", got, body)
		}
	})

	t.Run("DeleteIdempotent", func(t *testing.T) {
		fx := factory(t)
		ctx := context.Background()
		p := "Books/to_delete.po"
		if err := fx.Transport.Delete(ctx, p); err != nil {
			t.Fatalf("Delete missing should be nil, got: %v", err)
		}
		if _, err := transport.PutBytes(ctx, fx.Transport, p, []byte("bye"), transport.PutOptions{}); err != nil {
			t.Fatalf("Put: %v", err)
		}
		if err := fx.Transport.Delete(ctx, p); err != nil {
			t.Fatalf("Delete existing: %v", err)
		}
		if _, err := fx.Transport.Stat(ctx, p); !errors.Is(err, transport.ErrNotFound) {
			t.Fatalf("Stat after Delete: got %v, want ErrNotFound", err)
		}
		if err := fx.Transport.Delete(ctx, p); err != nil {
			t.Fatalf("second Delete should be nil, got: %v", err)
		}
	})

	t.Run("UnicodeCyrillicAndInvalidPaths", func(t *testing.T) {
		fx := factory(t)
		ctx := context.Background()
		// NFD: 'и' (U+0438) + combining breve (U+0306) -> NFC: 'й' (U+0439)
		nfdPath := "Books/Тестовыи\u0306 фаи\u0306л с пробелами.fb2"
		nfcPath := "Books/Тестовый файл с пробелами.fb2"
		data := []byte("cyrillic-content")

		if _, err := transport.PutBytes(ctx, fx.Transport, nfdPath, data, transport.PutOptions{}); err != nil {
			t.Fatalf("Put NFD Cyrillic path: %v", err)
		}
		got, info, err := transport.ReadAll(ctx, fx.Transport, nfcPath, 1024)
		if err != nil {
			t.Fatalf("ReadAll NFC Cyrillic path: %v", err)
		}
		if !bytes.Equal(got, data) {
			t.Fatalf("content mismatch: got %q, want %q", got, data)
		}
		if info.Name != "Тестовый файл с пробелами.fb2" {
			t.Fatalf("expected NFC name, got %q", info.Name)
		}

		badPaths := []string{
			"",
			"..",
			"../secret",
			"Books/../secret",
			".",
			"Books/./a.fb2",
			"Books\\win.fb2",
			"/abs/path",
			"Books/trailing/",
			"Books//double.fb2",
			"C:/foo.fb2",
			"Books/a:b.fb2",
			"Books/nul\x00.fb2",
			"Books/nl\n.fb2",
		}
		for _, bp := range badPaths {
			if _, err := fx.Transport.Stat(ctx, bp); !errors.Is(err, transport.ErrInvalidPath) {
				t.Errorf("Stat(%q): got %v, want ErrInvalidPath", bp, err)
			}
			if _, err := transport.PutBytes(ctx, fx.Transport, bp, []byte("x"), transport.PutOptions{}); !errors.Is(err, transport.ErrInvalidPath) {
				t.Errorf("Put(%q): got %v, want ErrInvalidPath", bp, err)
			}
			if err := fx.Transport.Delete(ctx, bp); !errors.Is(err, transport.ErrInvalidPath) {
				t.Errorf("Delete(%q): got %v, want ErrInvalidPath", bp, err)
			}
		}
	})

	t.Run("FaultMapping", func(t *testing.T) {
		probe := factory(t)
		if probe.Faults == nil {
			t.Skip("transport fixture does not expose FaultController")
		}
		ctx := context.Background()
		cases := []struct {
			name       string
			kind       FaultKind
			retryAfter time.Duration
			wantErr    error
		}{
			{"Unauthorized", FaultUnauthorized, 0, transport.ErrUnauthorized},
			{"Forbidden", FaultForbidden, 0, transport.ErrForbidden},
			{"RateLimited", FaultRateLimited, 1 * time.Second, transport.ErrRateLimited},
			{"QuotaExceeded", FaultQuotaExceeded, 0, transport.ErrQuotaExceeded},
			{"Offline", FaultOffline, 0, transport.ErrOffline},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				fx := factory(t)
				fx.Faults.SetNextFault(tc.kind, tc.retryAfter)
				defer fx.Faults.ClearFault()

				_, err := fx.Transport.List(ctx, "")
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("got %v, want %v", err, tc.wantErr)
				}
				if tc.retryAfter > 0 {
					gotDelay, ok := transport.RetryAfterOf(err)
					if !ok || gotDelay < tc.retryAfter {
						t.Fatalf("expected RetryAfter >= %s, got (%s, %v) from %v", tc.retryAfter, gotDelay, ok, err)
					}
				}
			})
		}
	})
}

type failOncePutTransport struct {
	transport.Transport
	failLeft *atomic.Int32
}

func (f *failOncePutTransport) Put(ctx context.Context, relPath string, r io.ReadSeeker, size int64, opt transport.PutOptions) (transport.RemoteFile, error) {
	if f.failLeft.Add(-1) >= 0 {
		// Consume part of the stream to prove WithRetry calls Seek(0, io.SeekStart).
		var buf [8]byte
		_, _ = r.Read(buf[:])
		return transport.RemoteFile{}, &transport.RateLimitError{
			RetryAfter: time.Millisecond,
			Err:        errors.New("simulated 429"),
		}
	}
	return f.Transport.Put(ctx, relPath, r, size, opt)
}
