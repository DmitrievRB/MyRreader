package reflection

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"MyRreader/internal/models"
)

func saveEnsureHooks(t *testing.T) {
	t.Helper()
	origFind := lmsFindFn
	origRun := lmsRunFn
	origProbe := lmsProbeFn
	origPoll := lmsPollInterval
	lmsPollInterval = 5 * time.Millisecond
	t.Cleanup(func() {
		lmsFindFn = origFind
		lmsRunFn = origRun
		lmsProbeFn = origProbe
		lmsPollInterval = origPoll
	})
}

func TestEnsureLMStudioReady_AlreadyRunningAndLoaded(t *testing.T) {
	saveEnsureHooks(t)

	var cmds []string
	lmsFindFn = func() string { return `C:\fake\lms.exe` }
	lmsProbeFn = func(_ context.Context, baseURL string) models.LLMProbeResult {
		return models.LLMProbeResult{
			Available:     true,
			BaseURL:       baseURL,
			Models:        []string{"qwen3.8-9b-distill", "text-embedding-nomic-embed-text-v1.5"},
			SelectedModel: "qwen3.8-9b-distill",
		}
	}
	lmsRunFn = func(_ context.Context, _ string, _ time.Duration, args ...string) ([]byte, error) {
		cmds = append(cmds, strings.Join(args, " "))
		if len(args) >= 1 && args[0] == "ps" {
			return []byte(`[{"type":"llm","modelKey":"qwen3.8-9b-distill","identifier":"qwen3.8-9b-distill"}]`), nil
		}
		t.Fatalf("unexpected lms command: %v", args)
		return nil, nil
	}

	res := EnsureLMStudioReady(context.Background(), "http://127.0.0.1:1234/v1", "")
	if !res.Available {
		t.Fatalf("expected Available=true, got %+v", res)
	}
	if res.SelectedModel != "qwen3.8-9b-distill" {
		t.Fatalf("expected qwen3.8-9b-distill, got %q", res.SelectedModel)
	}
	if len(cmds) != 1 || cmds[0] != "ps --json" {
		t.Fatalf("expected only ps --json, got %v", cmds)
	}
}

func TestEnsureLMStudioReady_ServerOffStartsAndLoads(t *testing.T) {
	saveEnsureHooks(t)

	serverUp := false
	modelLoaded := false
	var cmds []string

	lmsFindFn = func() string { return `C:\fake\lms.exe` }
	lmsProbeFn = func(_ context.Context, baseURL string) models.LLMProbeResult {
		if !serverUp {
			return models.LLMProbeResult{Available: false, BaseURL: baseURL, Error: "connection refused"}
		}
		return models.LLMProbeResult{
			Available: true,
			BaseURL:   baseURL,
			Models:    []string{"qwen3.8-9b-distill", "text-embedding-nomic-embed-text-v1.5"},
		}
	}
	lmsRunFn = func(_ context.Context, _ string, _ time.Duration, args ...string) ([]byte, error) {
		cmd := strings.Join(args, " ")
		cmds = append(cmds, cmd)
		switch cmd {
		case "server start --port 1235":
			serverUp = true
			return []byte("started"), nil
		case "ps --json":
			if !modelLoaded {
				return []byte(`[]`), nil
			}
			return []byte(`[{"type":"llm","modelKey":"qwen3.8-9b-distill","identifier":"qwen3.8-9b-distill"}]`), nil
		case "ls --llm --json":
			return []byte(`[{"type":"llm","modelKey":"other-model"},{"type":"llm","modelKey":"qwen3.8-9b-distill"}]`), nil
		case "load qwen3.8-9b-distill --yes":
			modelLoaded = true
			return []byte("loaded"), nil
		default:
			t.Fatalf("unexpected lms command: %s", cmd)
			return nil, nil
		}
	}

	res := EnsureLMStudioReady(context.Background(), "http://127.0.0.1:1235/v1", "")
	if !res.Available {
		t.Fatalf("expected Available=true, got %+v", res)
	}
	if res.SelectedModel != "qwen3.8-9b-distill" {
		t.Fatalf("expected qwen3.8-9b-distill, got %q", res.SelectedModel)
	}
	want := []string{
		"server start --port 1235",
		"ps --json",
		"ls --llm --json",
		"load qwen3.8-9b-distill --yes",
		"ps --json",
	}
	if !slices.Equal(cmds, want) {
		t.Fatalf("unexpected command sequence:\ngot:  %v\nwant: %v", cmds, want)
	}
}

func TestEnsureLMStudioReady_ServerOnModelNotLoaded(t *testing.T) {
	saveEnsureHooks(t)

	modelLoaded := false
	var cmds []string

	lmsFindFn = func() string { return `C:\fake\lms.exe` }
	lmsProbeFn = func(_ context.Context, baseURL string) models.LLMProbeResult {
		return models.LLMProbeResult{
			Available: true,
			BaseURL:   baseURL,
			Models:    []string{"text-embedding-nomic-embed-text-v1.5", "my-custom-chat"},
		}
	}
	lmsRunFn = func(_ context.Context, _ string, _ time.Duration, args ...string) ([]byte, error) {
		cmd := strings.Join(args, " ")
		cmds = append(cmds, cmd)
		switch cmd {
		case "ps --json":
			if !modelLoaded {
				return []byte(`[{"type":"embedding","modelKey":"text-embedding-nomic-embed-text-v1.5","identifier":"text-embedding-nomic-embed-text-v1.5"}]`), nil
			}
			return []byte(`[{"type":"llm","modelKey":"my-custom-chat","identifier":"my-custom-chat"}]`), nil
		case "ls --llm --json":
			return []byte(`[{"type":"llm","modelKey":"my-custom-chat"}]`), nil
		case "load my-custom-chat --yes":
			modelLoaded = true
			return []byte("loaded"), nil
		default:
			t.Fatalf("unexpected lms command: %s", cmd)
			return nil, nil
		}
	}

	res := EnsureLMStudioReady(context.Background(), "http://localhost:1234/v1", "")
	if !res.Available {
		t.Fatalf("expected Available=true, got %+v", res)
	}
	if res.SelectedModel != "my-custom-chat" {
		t.Fatalf("expected my-custom-chat, got %q", res.SelectedModel)
	}
	want := []string{
		"ps --json",
		"ls --llm --json",
		"load my-custom-chat --yes",
		"ps --json",
	}
	if !slices.Equal(cmds, want) {
		t.Fatalf("unexpected command sequence:\ngot:  %v\nwant: %v", cmds, want)
	}
}

func TestEnsureLMStudioReady_RemoteURLSkipsLms(t *testing.T) {
	saveEnsureHooks(t)

	lmsFindFn = func() string {
		t.Fatal("lmsFindFn must not be called for remote URL")
		return ""
	}
	lmsRunFn = func(_ context.Context, _ string, _ time.Duration, _ ...string) ([]byte, error) {
		t.Fatal("lmsRunFn must not be called for remote URL")
		return nil, nil
	}
	lmsProbeFn = func(_ context.Context, baseURL string) models.LLMProbeResult {
		return models.LLMProbeResult{Available: false, BaseURL: baseURL, Error: "timeout"}
	}

	res := EnsureLMStudioReady(context.Background(), "http://192.168.1.50:1234/v1", "")
	if res.Available {
		t.Fatalf("expected Available=false for unreachable remote URL")
	}
}
