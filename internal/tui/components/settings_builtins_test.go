package components

import (
	"testing"

	"saki/internal/config"
)

func TestSyncWebSettings(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	// Pre-existing web.json content must be preserved where not overwritten.
	if err := config.SaveWebConfig(config.WebConfig{
		SearchProvider: "duckduckgo",
		FetchProvider:  "direct",
		Providers: map[string]config.WebProviderConfig{
			"brave": {APIKey: "keep-me", BaseURL: "https://example.invalid"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	syncWebSettings(map[string]any{
		"web.search_provider": "tavily",
		"web.tavily_key":      "tv-key",
		"unrelated.key":       "ignored",
	})

	cfg, err := config.LoadWebConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SearchProvider != "tavily" {
		t.Errorf("SearchProvider: got %q want tavily", cfg.SearchProvider)
	}
	if cfg.FetchProvider != "direct" {
		t.Errorf("FetchProvider: got %q want direct (preserved)", cfg.FetchProvider)
	}
	if got := cfg.Providers["tavily"].APIKey; got != "tv-key" {
		t.Errorf("tavily key: got %q want tv-key", got)
	}
	if got := cfg.Providers["brave"].APIKey; got != "keep-me" {
		t.Errorf("brave key: got %q want keep-me (preserved)", got)
	}
	if got := cfg.Providers["brave"].BaseURL; got != "https://example.invalid" {
		t.Errorf("brave base: got %q (preserved)", got)
	}
}

func TestSyncWebSettingsNoWebKeysIsNoop(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	syncWebSettings(map[string]any{"tools.verbose": true})
	cfg, _ := config.LoadWebConfig()
	if cfg.SearchProvider != "duckduckgo" || len(cfg.Providers) != 0 {
		t.Errorf("want defaults untouched, got %+v", cfg)
	}
}
