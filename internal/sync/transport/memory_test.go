package transport_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"MyRreader/internal/sync/transport"
	"MyRreader/internal/sync/transport/transporttest"
)

type memoryFaultController struct {
	mem *transport.MemoryTransport
}

func (c *memoryFaultController) SetNextFault(kind transporttest.FaultKind, retryAfter time.Duration) {
	var err error
	switch kind {
	case transporttest.FaultUnauthorized:
		err = transport.ErrUnauthorized
	case transporttest.FaultForbidden:
		err = transport.ErrForbidden
	case transporttest.FaultRateLimited:
		err = &transport.RateLimitError{RetryAfter: retryAfter, Err: errors.New("rate limit")}
	case transporttest.FaultQuotaExceeded:
		err = transport.ErrQuotaExceeded
	case transporttest.FaultOffline:
		err = transport.ErrOffline
	}
	used := false
	c.mem.SetFaultHook(func(string, string) error {
		if used {
			return nil
		}
		used = true
		return err
	})
}

func (c *memoryFaultController) ClearFault() {
	c.mem.SetFaultHook(nil)
}

func TestMemoryTransportContract(t *testing.T) {
	transporttest.Run(t, func(t *testing.T) transporttest.Fixture {
		mem := transport.NewMemoryTransport()
		return transporttest.Fixture{
			Transport: mem,
			Faults:    &memoryFaultController{mem: mem},
		}
	})
}

func TestMemoryTransportConditionalWrite(t *testing.T) {
	ctx := context.Background()
	mem := transport.NewMemoryTransport()

	info, err := transport.PutBytes(ctx, mem, "Books/meta.json", []byte(`{"v":1}`), transport.PutOptions{})
	if err != nil {
		t.Fatalf("Put v1: %v", err)
	}
	if _, err := transport.PutBytes(ctx, mem, "Books/meta.json", []byte(`{"v":2}`), transport.PutOptions{IfMatchETag: "wrong-etag"}); !errors.Is(err, transport.ErrConflict) {
		t.Fatalf("expected ErrConflict on wrong ETag, got %v", err)
	}
	if _, err := transport.PutBytes(ctx, mem, "Books/missing.json", []byte(`{"v":1}`), transport.PutOptions{IfMatchETag: "any"}); !errors.Is(err, transport.ErrConflict) {
		t.Fatalf("expected ErrConflict on missing file with IfMatchETag, got %v", err)
	}
	info2, err := transport.PutBytes(ctx, mem, "Books/meta.json", []byte(`{"v":2}`), transport.PutOptions{IfMatchETag: info.ETag})
	if err != nil {
		t.Fatalf("Put v2 with matching ETag: %v", err)
	}
	got, _, err := transport.ReadAll(ctx, mem, "Books/meta.json", 128)
	if err != nil || !bytes.Equal(got, []byte(`{"v":2}`)) || info2.ETag == info.ETag {
		t.Fatalf("unexpected result after conditional write: %q, etag=%s, err=%v", got, info2.ETag, err)
	}
}
