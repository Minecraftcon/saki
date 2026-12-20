package components

import (
	"strings"
	"testing"

	"saki/internal/config"
)

// Web is a separate section under the Tools category in /settings:
// it must not be a top-level category, and every web.* key must live
// under Tools (and nowhere else).
func TestWebSettingsUnderTools(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := NewManager()
	want := map[string]bool{
		"web.search_provider": true,
		"web.fetch_provider":  true,
		// Keys/base URLs are configured via the "Web search keys…" action
		// form, not as scalar rows in the list.
		"web.configure_keys": true,
	}
	found := map[string]bool{}
	for _, cat := range m.Settings.Categories() {
		if cat == "Web" {
			t.Fatal("/settings has a top-level Web category; web belongs under Tools")
		}
		for _, it := range m.Settings.ByCategory(cat) {
			if strings.HasPrefix(it.Key, "web.") {
				if cat != "Tools" {
					t.Fatalf("setting %q is in category %q, want Tools", it.Key, cat)
				}
				found[it.Key] = true
			}
		}
	}
	for k := range want {
		if !found[k] {
			t.Errorf("web setting %q missing from Tools category", k)
		}
	}
}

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
		"web.search_provider":   "tavily",
		"web.tavily_key":        "{TAVILY_API_KEY}",
		"web.tavily_base_url":   "https://example.invalid/search",
		"web.tinyfish_base_url": "https://example.invalid/tf",
		"unrelated.key":         "ignored",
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
	if got := cfg.Providers["tavily"].APIKey; got != "{TAVILY_API_KEY}" {
		t.Errorf("tavily key: got %q want {TAVILY_API_KEY} placeholder preserved", got)
	}
	if got := cfg.Providers["tavily"].BaseURL; got != "https://example.invalid/search" {
		t.Errorf("tavily base: got %q want synced base url", got)
	}
	if got := cfg.Providers["tinyfish"].BaseURL; got != "https://example.invalid/tf" {
		t.Errorf("tinyfish base: got %q want synced base url", got)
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
