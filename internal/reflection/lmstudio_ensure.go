package reflection

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"MyRreader/internal/models"
)

// DefaultPreferredChatModel is the preferred local LM Studio chat model used when
// the user did not pin a specific model in settings.
const DefaultPreferredChatModel = "qwen3.8-9b-distill"

const (
	lmsStartTimeout = 20 * time.Second
	lmsPsTimeout    = 10 * time.Second
	lmsLsTimeout    = 10 * time.Second
	lmsLoadTimeout  = 90 * time.Second
	lmsReadyWait    = 10 * time.Second
	lmsPostLoadWait = 5 * time.Second
)

var (
	lmsFindFn       = findLmsBinary
	lmsRunFn        = runLmsCommand
	lmsProbeFn      = ProbeLMStudio
	lmsPollInterval = 500 * time.Millisecond
)

type lmsModelEntry struct {
	Type       string `json:"type"`
	ModelKey   string `json:"modelKey"`
	Identifier string `json:"identifier"`
}

func findLmsBinary() string {
	for _, name := range []string{"lms", "lms.exe"} {
		if p, err := exec.LookPath(name); err == nil && strings.TrimSpace(p) != "" {
			return p
		}
	}
	var candidates []string
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		candidates = append(candidates,
			filepath.Join(home, ".lmstudio", "bin", "lms.exe"),
			filepath.Join(home, ".cache", "lm-studio", "bin", "lms.exe"),
		)
	}
	if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
		candidates = append(candidates,
			filepath.Join(localAppData, "Programs", "LM Studio", "resources", "app", ".webpack", "lms.exe"),
		)
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func isLocalLMStudioURL(rawURL string) bool {
	u, err := url.Parse(NormalizeBaseURL(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func lmStudioPort(rawURL string) string {
	u, err := url.Parse(NormalizeBaseURL(rawURL))
	if err != nil {
		return ""
	}
	_, port, err := net.SplitHostPort(u.Host)
	if err != nil {
		return u.Port()
	}
	return strings.TrimSpace(port)
}

func runLmsCommand(ctx context.Context, exe string, timeout time.Duration, args ...string) ([]byte, error) {
	cmdCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		cmdCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(cmdCtx, exe, args...)
	hideWindow(cmd)
	return cmd.Output()
}

func parseLmsModelsJSON(data []byte, preferIdentifier bool) []string {
	var raw []lmsModelEntry
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, entry := range raw {
		if strings.Contains(strings.ToLower(strings.TrimSpace(entry.Type)), "embed") {
			continue
		}
		var id string
		if preferIdentifier {
			id = strings.TrimSpace(entry.Identifier)
			if id == "" {
				id = strings.TrimSpace(entry.ModelKey)
			}
		} else {
			id = strings.TrimSpace(entry.ModelKey)
			if id == "" {
				id = strings.TrimSpace(entry.Identifier)
			}
		}
		if id == "" || IsEmbeddingModelID(id) {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func matchChatModel(modelsList []string, preferred string) string {
	pref := strings.TrimSpace(preferred)
	if pref == "" || IsEmbeddingModelID(pref) {
		return ""
	}
	prefLow := strings.ToLower(pref)
	// Exact match first.
	for _, m := range modelsList {
		if !IsEmbeddingModelID(m) && strings.EqualFold(strings.TrimSpace(m), pref) {
			return m
		}
	}
	// Substring fallback (e.g. publisher/model-variant keys).
	for _, m := range modelsList {
		if !IsEmbeddingModelID(m) && strings.Contains(strings.ToLower(m), prefLow) {
			return m
		}
	}
	return ""
}

func pickLoadedChatModel(loaded []string, preferred string) string {
	pref := strings.TrimSpace(preferred)
	if pref != "" && !IsEmbeddingModelID(pref) {
		return matchChatModel(loaded, pref)
	}
	if m := matchChatModel(loaded, DefaultPreferredChatModel); m != "" {
		return m
	}
	for _, m := range loaded {
		if !IsEmbeddingModelID(m) {
			return m
		}
	}
	return ""
}

func pickModelToLoad(installed []string, fallbackModels []string, preferred string) string {
	pref := strings.TrimSpace(preferred)
	if pref != "" && !IsEmbeddingModelID(pref) {
		if m := matchChatModel(installed, pref); m != "" {
			return m
		}
		return pref
	}
	pool := installed
	if len(pool) == 0 {
		pool = fallbackModels
	}
	if m := matchChatModel(pool, DefaultPreferredChatModel); m != "" {
		return m
	}
	for _, m := range pool {
		if !IsEmbeddingModelID(m) {
			return m
		}
	}
	return ""
}

func waitForProbe(ctx context.Context, baseURL string, maxWait time.Duration) models.LLMProbeResult {
	deadline := time.Now().Add(maxWait)
	for {
		probe := lmsProbeFn(ctx, baseURL)
		if probe.Available {
			return probe
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return probe
		}
		timer := time.NewTimer(lmsPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return probe
		case <-timer.C:
		}
	}
}

func listLoadedLmsModels(ctx context.Context, exe string) []string {
	out, err := lmsRunFn(ctx, exe, lmsPsTimeout, "ps", "--json")
	if err != nil {
		return nil
	}
	return parseLmsModelsJSON(out, true)
}

func listInstalledLmsModels(ctx context.Context, exe string) []string {
	out, err := lmsRunFn(ctx, exe, lmsLsTimeout, "ls", "--llm", "--json")
	if err != nil {
		return nil
	}
	return parseLmsModelsJSON(out, false)
}

// EnsureLMStudioReady checks LM Studio reachability and, for local URLs when the
// `lms` CLI is available, automatically starts the server and loads a suitable
// non-embedding chat model (preferring preferredModel or DefaultPreferredChatModel).
func EnsureLMStudioReady(ctx context.Context, baseURL, preferredModel string) models.LLMProbeResult {
	normURL := NormalizeBaseURL(baseURL)
	probe := lmsProbeFn(ctx, normURL)

	if !isLocalLMStudioURL(normURL) {
		return probe
	}

	lmsExe := lmsFindFn()
	if strings.TrimSpace(lmsExe) == "" {
		return probe
	}

	if !probe.Available {
		startArgs := []string{"server", "start"}
		if port := lmStudioPort(normURL); port != "" && port != "1234" {
			startArgs = append(startArgs, "--port", port)
		}
		_, _ = lmsRunFn(ctx, lmsExe, lmsStartTimeout, startArgs...)
		probe = waitForProbe(ctx, normURL, lmsReadyWait)
		if !probe.Available {
			return probe
		}
	}

	loaded := listLoadedLmsModels(ctx, lmsExe)
	if chosen := pickLoadedChatModel(loaded, preferredModel); chosen != "" {
		probe.SelectedModel = chosen
		return probe
	}

	installed := listInstalledLmsModels(ctx, lmsExe)
	target := pickModelToLoad(installed, probe.Models, preferredModel)
	if target == "" {
		return probe
	}

	_, _ = lmsRunFn(ctx, lmsExe, lmsLoadTimeout, "load", target, "--yes")

	// Re-probe HTTP API and verify loaded model via `lms ps --json`.
	probe = waitForProbe(ctx, normURL, lmsPostLoadWait)
	deadline := time.Now().Add(lmsPostLoadWait)
pollLoop:
	for {
		loaded = listLoadedLmsModels(ctx, lmsExe)
		if chosen := pickLoadedChatModel(loaded, preferredModel); chosen != "" {
			probe.SelectedModel = chosen
			return probe
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			break
		}
		timer := time.NewTimer(lmsPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			break pollLoop
		case <-timer.C:
		}
	}
	if probe.Available && probe.SelectedModel == "" {
		probe.SelectedModel = ChooseChatModel(probe.Models, preferredModel)
	}
	return probe
}
