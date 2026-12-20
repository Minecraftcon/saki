package components

import "saki/internal/config"

// syncWebSettings mirrors any web.* settings keys (set via /settings) into
// ~/.config/saki/web.json, which is what the web tool actually reads.
// Only keys present in vals are touched; existing providers/base URLs and
// unrelated web.json fields are preserved.
func syncWebSettings(vals map[string]any) {
	if vals == nil {
		return
	}
	search, hasSearch := vals["web.search_provider"].(string)
	fetch, hasFetch := vals["web.fetch_provider"].(string)
	tinyfishKey, hasTinyfish := vals["web.tinyfish_key"].(string)
	tavilyKey, hasTavily := vals["web.tavily_key"].(string)
	braveKey, hasBrave := vals["web.brave_key"].(string)
	if !hasSearch && !hasFetch && !hasTinyfish && !hasTavily && !hasBrave {
		return
	}
	cfg, _ := config.LoadWebConfig()
	if cfg.Providers == nil {
		cfg.Providers = map[string]config.WebProviderConfig{}
	}
	if hasSearch {
		cfg.SearchProvider = search
	}
	if hasFetch {
		cfg.FetchProvider = fetch
	}
	setKey := func(name, key string, present bool) {
		if !present {
			return
		}
		pc := cfg.Providers[name]
		pc.APIKey = key
		cfg.Providers[name] = pc
	}
	setKey("tinyfish", tinyfishKey, hasTinyfish)
	setKey("tavily", tavilyKey, hasTavily)
	setKey("brave", braveKey, hasBrave)
	_ = config.SaveWebConfig(cfg)
}

// Web settings live as a separate section under the Tools category in
// /settings (not a top-level category and not a / command). Edits land in
// settings.json and are mirrored into web.json by syncWebSettings above,
// which is what the web tool actually reads. Base URLs are not exposed
// here; they remain editable via web.json / POST /v1/web.

type webSettingsModule struct{}

func (webSettingsModule) Name() string { return "web" }
func (webSettingsModule) Settings() []SettingItem {
	return []SettingItem{
		{Key: "web.search_provider", Label: "Web search provider", Category: "Tools", Kind: SettingSelect, Options: []string{"duckduckgo", "tinyfish", "tavily", "brave"}, Default: "duckduckgo"},
		{Key: "web.fetch_provider", Label: "Web fetch provider", Category: "Tools", Kind: SettingSelect, Options: []string{"direct", "tinyfish"}, Default: "direct"},
		{Key: "web.tinyfish_key", Label: "Web TinyFish API key", Category: "Tools", Kind: SettingString, Default: ""},
		{Key: "web.tavily_key", Label: "Web Tavily API key", Category: "Tools", Kind: SettingString, Default: ""},
		{Key: "web.brave_key", Label: "Web Brave API key", Category: "Tools", Kind: SettingString, Default: ""},
	}
}

type extraToolsModule struct{}

func (extraToolsModule) Name() string { return "tools_extra" }
func (extraToolsModule) Settings() []SettingItem {
	return []SettingItem{
		{Key: "tools.default_timeout_s", Label: "Default command timeout (s)", Category: "Tools", Kind: SettingString, Default: "5"},
		{Key: "tools.max_results", Label: "Max search results", Category: "Tools", Kind: SettingString, Default: "50"},
		{Key: "tools.max_diff_lines", Label: "Collapsed diff lines", Category: "Tools", Kind: SettingString, Default: "20"},
	}
}

type extraAppearanceModule struct{}

func (extraAppearanceModule) Name() string { return "appearance_extra" }
func (extraAppearanceModule) Settings() []SettingItem {
	return []SettingItem{
		{Key: "appearance.show_reasoning", Label: "Show reasoning blocks", Category: "Appearance", Kind: SettingBool, Default: true},
		{Key: "appearance.live_tty_lines", Label: "Live TTY window lines", Category: "Appearance", Kind: SettingString, Default: "5"},
	}
}

type extraAgentModule struct{}

func (extraAgentModule) Name() string { return "agent_extra" }
func (extraAgentModule) Settings() []SettingItem {
	return []SettingItem{
		{Key: "agent.auto_background", Label: "Auto-background after timeout", Category: "Agent", Kind: SettingBool, Default: true},
		{Key: "agent.load_skills", Label: "Load AGENTS.md & skills", Category: "Agent", Kind: SettingBool, Default: true},
	}
}

func init() {
	RegisterModule(webSettingsModule{})
	RegisterModule(extraToolsModule{})
	RegisterModule(extraAppearanceModule{})
	RegisterModule(extraAgentModule{})
}
