package config

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"saki/internal/netx"
)

// CustomProvider stores user-added OpenAI- or Anthropic-compatible provider credentials.
type CustomProvider struct {
	Name    string `json:"name"`
	Kind    string `json:"kind,omitempty"` // "openai" (default) or "anthropic"
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
}

var envBraceRe = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// ExpandEnvVars resolves {VAR_NAME} placeholders using os.Getenv.
func ExpandEnvVars(s string) string {
	return envBraceRe.ReplaceAllStringFunc(s, func(m string) string {
		name := m[1 : len(m)-1]
		if v := os.Getenv(name); v != "" {
			return v
		}
		return m
	})
}

// UnsetEnvVars returns the names of {VAR} placeholders in s whose env
// var is unset (empty counts as unset, matching ExpandEnvVars),
// de-duplicated in first-seen order. Callers use it to fail loudly
// with "env var X is not set" instead of silently sending an
// unexpanded "{X}" bearer token to a provider endpoint.
func UnsetEnvVars(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range envBraceRe.FindAllString(s, -1) {
		name := m[1 : len(m)-1]
		if seen[name] {
			continue
		}
		seen[name] = true
		if os.Getenv(name) == "" {
			out = append(out, name)
		}
	}
	return out
}

// LoadProviders reads ~/.config/saki/providers.json.
func LoadProviders() (map[string]CustomProvider, error) {
	dir, err := Dir()
	if err != nil {
		return map[string]CustomProvider{}, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "providers.json"))
	if os.IsNotExist(err) {
		return map[string]CustomProvider{}, nil
	}
	if err != nil {
		return map[string]CustomProvider{}, err
	}
	var out map[string]CustomProvider
	if err := json.Unmarshal(data, &out); err != nil {
		return map[string]CustomProvider{}, err
	}
	if out == nil {
		out = map[string]CustomProvider{}
	}
	return out, nil
}

// SaveProviders writes ~/.config/saki/providers.json.
func SaveProviders(providers map[string]CustomProvider) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(providers, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "providers.json"), append(b, '\n'), 0o644)
}

// FetchOpenAIModels queries GET <baseURL>/models and returns sorted model IDs.
func FetchOpenAIModels(ctx context.Context, baseURL, apiKey string) ([]string, error) {
	url := strings.TrimRight(baseURL, "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	client := netx.Client(15 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		// url.Error already carries the cause (dial refused, timeout,
		// DNS); prefix the endpoint so the message is actionable in
		// the TUI transcript without guessing which provider failed.
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	if resp.StatusCode >= 400 {
		msg := string(body)
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		return nil, fmt.Errorf("GET %s: HTTP %d: %s", url, resp.StatusCode, msg)
	}

	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		if m.ID != "" {
			ids = append(ids, strings.TrimPrefix(m.ID, "models/"))
		}
	}
	sort.Strings(ids)
	return ids, nil
}
