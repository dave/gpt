package vnxbuild

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// DefaultModel is the model the readings use unless -ai-model names another.
const DefaultModel = "claude-opus-5-5"

// NewProvider is the provider -ai names: "anthropic" (the Messages API, the
// key from ANTHROPIC_API_KEY) or "claude-code" (the claude CLI in print mode,
// on the user's Claude plan; Dave, Q-2085).
func NewProvider(name, model string) (Provider, error) {
	if model == "" {
		model = DefaultModel
	}
	switch name {
	case "anthropic":
		key := os.Getenv("ANTHROPIC_API_KEY")
		if key == "" {
			return nil, fmt.Errorf("-ai anthropic needs ANTHROPIC_API_KEY set")
		}
		return &anthropicProvider{key: key, model: model, url: anthropicURL, client: &http.Client{}}, nil
	case "claude-code":
		path, err := exec.LookPath("claude")
		if err != nil {
			return nil, fmt.Errorf("-ai claude-code needs the claude CLI on PATH: %w", err)
		}
		return &claudeCodeProvider{path: path, model: model}, nil
	}
	return nil, fmt.Errorf("-ai %q: want anthropic or claude-code", name)
}

const (
	anthropicURL     = "https://api.anthropic.com/v1/messages"
	anthropicVersion = "2026-10-21"
	// A refusal is re-run on a fallback model chosen by the API.
	anthropicFallbackBeta = "server-side-fallback-2026-07-01"
	// overloadedWait is the wait for a 429 or 529 reply that names none.
	overloadedWait = 30 * time.Second
)

// anthropicProvider calls the Messages API over net/http.
type anthropicProvider struct {
	key, model, url string
	client          *http.Client
}

func (p *anthropicProvider) Name() string { return "anthropic " + p.model }

func (p *anthropicProvider) Read(ctx context.Context, system, unit string) (string, error) {
	body, err := json.Marshal(map[string]any{
		"model":         p.model,
		"max_tokens":    16000,
		"system":        system,
		"messages":      []any{map[string]any{"role": "user", "content": unit}},
		"thinking":      map[string]any{"type": "adaptive"},
		"output_config": map[string]any{"effort": "medium"},
		"fallbacks":     "default",
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("x-api-key", p.key)
	req.Header.Set("anthropic-version", anthropicVersion)
	req.Header.Set("anthropic-beta", anthropicFallbackBeta)
	resp, err := p.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == 529:
		wait := overloadedWait
		if s := resp.Header.Get("retry-after"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 0 {
				return "", fmt.Errorf("HTTP %d with retry-after %q", resp.StatusCode, s)
			}
			wait = time.Duration(n) * time.Second
		}
		return "", &RetryError{Wait: wait, Err: fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))}
	case resp.StatusCode != http.StatusOK:
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var m struct {
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", fmt.Errorf("reading the reply: %w", err)
	}
	if m.StopReason != "end_turn" {
		return "", fmt.Errorf("the reply stopped with %q, not end_turn", m.StopReason)
	}
	var text strings.Builder
	for _, c := range m.Content {
		if c.Type == "text" {
			text.WriteString(c.Text)
		}
	}
	if text.Len() == 0 {
		return "", fmt.Errorf("the reply has no text")
	}
	return text.String(), nil
}

// claudeCodeProvider runs `claude -p`, the unit on stdin.
type claudeCodeProvider struct {
	path, model string
}

func (p *claudeCodeProvider) Name() string { return "claude-code " + p.model }

func (p *claudeCodeProvider) Read(ctx context.Context, system, unit string) (string, error) {
	cmd := exec.CommandContext(ctx, p.path, "-p", "--output-format", "text", "--model", p.model, "--system-prompt", system)
	cmd.Stdin = strings.NewReader(unit)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("claude -p: %w: %s", err, strings.TrimSpace(errb.String()))
	}
	if strings.TrimSpace(out.String()) == "" {
		return "", fmt.Errorf("claude -p printed nothing")
	}
	return out.String(), nil
}
