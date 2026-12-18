package config

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// CustomProvider stores user-added OpenAI-compatible provider credentials.
type CustomProvider struct {
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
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
func FetchOpenAIModels(baseURL, apiKey string) ([]string, error) {
	url := strings.TrimRight(baseURL, "/") + "/models"
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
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
			ids = append(ids, m.ID)
		}
	}
	sort.Strings(ids)
	return ids, nil
}
