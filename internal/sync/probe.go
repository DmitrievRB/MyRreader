package sync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"MyRreader/internal/sync/transport"
)

// ProbeStep reports the outcome of a single stage in RunSyncProbe ("Пробный шар").
type ProbeStep struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// ProbeResult summarizes the end-to-end connectivity, directory, and read/write/move/delete check.
type ProbeResult struct {
	OK           bool        `json:"ok"`
	TransportID  string      `json:"transportId"`
	QuotaKnown   bool        `json:"quotaKnown"`
	UsedBytes    int64       `json:"usedBytes"`
	TotalBytes   int64       `json:"totalBytes"`
	FreeBytes    int64       `json:"freeBytes"`
	Steps        []ProbeStep `json:"steps"`
	ErrorCode    string      `json:"errorCode,omitempty"`
	ErrorMessage string      `json:"errorMessage,omitempty"`
}

// ClassifyTransportError maps a Go transport error chain into a stable UI error key.
func ClassifyTransportError(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, transport.ErrUnauthorized):
		return "unauthorized"
	case errors.Is(err, transport.ErrForbidden):
		return "forbidden"
	case errors.Is(err, transport.ErrRateLimited):
		return "rate_limited"
	case errors.Is(err, transport.ErrQuotaExceeded):
		return "quota_exceeded"
	case errors.Is(err, transport.ErrOffline):
		return "offline"
	case errors.Is(err, transport.ErrConflict):
		return "conflict"
	case errors.Is(err, transport.ErrNotFound):
		return "not_found"
	case errors.Is(err, transport.ErrInvalidPath):
		return "invalid_path"
	default:
		msg := strings.ToLower(err.Error())
		switch {
		case strings.Contains(msg, "unauthorized") || strings.Contains(msg, "401") || strings.Contains(msg, "не авториз"):
			return "unauthorized"
		case strings.Contains(msg, "forbidden") || strings.Contains(msg, "403"):
			return "forbidden"
		case strings.Contains(msg, "429") || strings.Contains(msg, "rate limit"):
			return "rate_limited"
		case strings.Contains(msg, "507") || strings.Contains(msg, "quota") || strings.Contains(msg, "insufficient storage"):
			return "quota_exceeded"
		case strings.Contains(msg, "timeout") || strings.Contains(msg, "no such host") || strings.Contains(msg, "connection refused") || strings.Contains(msg, "offline"):
			return "offline"
		default:
			return "unknown"
		}
	}
}

// ProbeTransport executes the "Пробный шар" check against t:
// Ping -> EnsureDir(booksRoot and sync subfolders) -> Put/Open/Move/Delete .myreader_probe.
func ProbeTransport(ctx context.Context, t transport.Transport, booksRoot string) ProbeResult {
	res := ProbeResult{
		Steps: make([]ProbeStep, 0, 6),
	}
	if t == nil {
		res.ErrorCode = "unauthorized"
		res.ErrorMessage = "Хранилище не подключено"
		return res
	}
	res.TransportID = t.ID()

	fail := func(stepName string, err error) ProbeResult {
		res.Steps = append(res.Steps, ProbeStep{
			Name:   stepName,
			OK:     false,
			Detail: err.Error(),
		})
		res.OK = false
		res.ErrorCode = ClassifyTransportError(err)
		res.ErrorMessage = err.Error()
		return res
	}

	// 1. Ping & Quota
	quota, err := t.Ping(ctx)
	if err != nil {
		return fail("ping", err)
	}
	res.QuotaKnown = quota.Known
	res.UsedBytes = quota.UsedBytes
	res.TotalBytes = quota.TotalBytes
	if quota.Known && quota.TotalBytes >= quota.UsedBytes && quota.UsedBytes >= 0 {
		res.FreeBytes = quota.TotalBytes - quota.UsedBytes
	}
	res.Steps = append(res.Steps, ProbeStep{Name: "ping", OK: true})

	// 2. EnsureDir structure
	cleanRoot := strings.Trim(strings.TrimSpace(booksRoot), "/")
	dirs := []string{}
	if cleanRoot != "" {
		dirs = append(dirs, cleanRoot)
	}
	subfolders := []string{
		positionsSubfolderName,
		".myreader_quotes",
		".myreader_layers",
		".myreader_vocab",
	}
	for _, sub := range subfolders {
		if cleanRoot != "" {
			dirs = append(dirs, path.Join(cleanRoot, sub))
		} else {
			dirs = append(dirs, sub)
		}
	}
	for _, dir := range dirs {
		if err := t.EnsureDir(ctx, dir); err != nil {
			return fail("ensure_dir", err)
		}
	}
	res.Steps = append(res.Steps, ProbeStep{Name: "ensure_dir", OK: true})

	probePath := ".myreader_probe"
	movedPath := ".myreader_probe.moved"
	if cleanRoot != "" {
		probePath = path.Join(cleanRoot, ".myreader_probe")
		movedPath = path.Join(cleanRoot, ".myreader_probe.moved")
	}
	// Best-effort cleanup of stale probe files before and after test.
	_ = t.Delete(ctx, probePath)
	_ = t.Delete(ctx, movedPath)
	defer func() {
		_ = t.Delete(ctx, probePath)
		_ = t.Delete(ctx, movedPath)
	}()

	payload := []byte("myreader-sync-probe-v1\n")

	// 3. Put
	if _, err := t.Put(ctx, probePath, bytes.NewReader(payload), int64(len(payload)), transport.PutOptions{}); err != nil {
		return fail("put", err)
	}
	res.Steps = append(res.Steps, ProbeStep{Name: "put", OK: true})

	// 4. Open & verify
	rc, _, err := t.Open(ctx, probePath)
	if err != nil {
		return fail("open", err)
	}
	got, readErr := io.ReadAll(io.LimitReader(rc, 1024))
	_ = rc.Close()
	if readErr != nil {
		return fail("open", readErr)
	}
	if !bytes.Equal(got, payload) {
		return fail("open", fmt.Errorf("probe content mismatch"))
	}
	res.Steps = append(res.Steps, ProbeStep{Name: "open", OK: true})

	// 5. Move
	if err := t.Move(ctx, probePath, movedPath); err != nil {
		return fail("move", err)
	}
	res.Steps = append(res.Steps, ProbeStep{Name: "move", OK: true})

	// 6. Delete
	if err := t.Delete(ctx, movedPath); err != nil {
		return fail("delete", err)
	}
	res.Steps = append(res.Steps, ProbeStep{Name: "delete", OK: true})

	res.OK = true
	return res
}
