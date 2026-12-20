package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// WebProviderConfig holds optional API credentials/endpoints for a web search/fetch backend.
type WebProviderConfig struct {
	APIKey  string `json:"api_key,omitempty"`
	BaseURL string `json:"base_url,omitempty"`
}

// WebConfig configures web search & fetch providers.
// Stored at ~/.config/saki/web.json. Defaults to keyless providers when unset.
type WebConfig struct {
	SearchProvider string                       `json:"search_provider,omitempty"` // default: "duckduckgo"
	FetchProvider  string                       `json:"fetch_provider,omitempty"`  // default: "direct"
	Providers      map[string]WebProviderConfig `json:"providers,omitempty"`
}

// LoadWebConfig reads ~/.config/saki/web.json.
func LoadWebConfig() (WebConfig, error) {
	cfg := WebConfig{
		SearchProvider: "duckduckgo",
		FetchProvider:  "direct",
		Providers:      map[string]WebProviderConfig{},
	}
	dir, err := Dir()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "web.json"))
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return WebConfig{
			SearchProvider: "duckduckgo",
			FetchProvider:  "direct",
			Providers:      map[string]WebProviderConfig{},
		}, err
	}
	if cfg.SearchProvider == "" {
		cfg.SearchProvider = "duckduckgo"
	}
	if cfg.FetchProvider == "" {
		cfg.FetchProvider = "direct"
	}
	if cfg.Providers == nil {
		cfg.Providers = map[string]WebProviderConfig{}
	}
	return cfg, nil
}

// SaveWebConfig writes ~/.config/saki/web.json.
func SaveWebConfig(cfg WebConfig) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "web.json"), append(b, '\n'), 0o644)
}
