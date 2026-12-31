package components

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"

	"saki/internal/config"
)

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
	tinyfishBase, hasTinyfishBase := vals["web.tinyfish_base_url"].(string)
	tavilyBase, hasTavilyBase := vals["web.tavily_base_url"].(string)
	braveBase, hasBraveBase := vals["web.brave_base_url"].(string)
	if !hasSearch && !hasFetch && !hasTinyfish && !hasTavily && !hasBrave &&
		!hasTinyfishBase && !hasTavilyBase && !hasBraveBase {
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
	setBase := func(name, base string, present bool) {
		if !present {
			return
		}
		pc := cfg.Providers[name]
		pc.BaseURL = base
		cfg.Providers[name] = pc
	}
	setBase("tinyfish", tinyfishBase, hasTinyfishBase)
	setBase("tavily", tavilyBase, hasTavilyBase)
	setBase("brave", braveBase, hasBraveBase)
	_ = config.SaveWebConfig(cfg)
}

// Web settings live as a separate "Web Search" section under the Tools
// category in /settings (not a top-level category and not a / command):
// provider selects inline, plus a "Web search keys…" action that opens
// the dedicated key/base-URL form below. Edits land in settings.json and
// are mirrored into web.json by syncWebSettings above, which is what the
// web tool actually reads.

type webSettingsModule struct{}

func (webSettingsModule) Name() string { return "web" }
func (webSettingsModule) Settings() []SettingItem {
	return []SettingItem{
		{Key: "web.search_provider", Label: "Search provider", Category: "Tools", Kind: SettingSelect, Options: []string{"duckduckgo", "tinyfish", "tavily", "brave"}, Default: "duckduckgo"},
		{Key: "web.fetch_provider", Label: "Fetch provider", Category: "Tools", Kind: SettingSelect, Options: []string{"direct", "tinyfish"}, Default: "direct"},
		{Key: "web.configure_keys", Label: "Configure Keys", Category: "Tools", Kind: SettingAction, Default: "configure ›"},
	}
}

// webKeyProvider describes one keyed web search/fetch backend for the
// Configure Keys form. defBase mirrors the built-in default in
// internal/target/web.go (shown as the field hint, like provider presets).
type webKeyProvider struct {
	name, label, envHint, defBase string
}

var webKeyProviders = []webKeyProvider{
	{"tinyfish", "TinyFish", "{TINYFISH_API_KEY}", "https://api.search.tinyfish.ai"},
	{"tavily", "Tavily", "{TAVILY_API_KEY}", "https://api.tavily.com/search"},
	{"brave", "Brave", "{BRAVE_API_KEY}", "https://api.search.brave.com/res/v1/web/search"},
}

// EditWebSearchKeys is the Web Search key configuration form (Tools section
// of /settings), reusing the provider-screen pattern: pick a provider, then
// API Key / Base URL fields with hints. Keys may be literal values or
// {ENV_VAR} placeholders (expanded by the web tool at runtime). Esc on the
// list exits; Esc on a field returns to the list without saving that
// provider. Changes are written to vals and saved (syncing web.json).
// s == nil selects the non-tcell Manager pickers/fields.
func EditWebSearchKeys(m *Manager, s tcell.Screen, vals map[string]any) {
	if vals == nil {
		return
	}
	pick := func(title string, items []string) int {
		if s != nil {
			return TcellPickOne(s, title, items)
		}
		return m.PickOne(title, items)
	}
	field := func(title, label, hint string) (string, bool) {
		if s != nil {
			return TcellField(s, title, label, hint)
		}
		if hint != "" {
			label += "[" + hint + "] "
		}
		return m.Field(label)
	}
	// displayKey never reveals a literal key: placeholders ({ENV_VAR}) are
	// shown verbatim (not secret), real keys only as a length.
	displayKey := func(v string) string {
		v = strings.TrimSpace(v)
		if v == "" {
			return "not set"
		}
		if strings.HasPrefix(v, "{") && strings.HasSuffix(v, "}") {
			return v
		}
		return fmt.Sprintf("set (%d chars)", len(v))
	}
	// Seed vals from web.json so the form reflects effective config even
	// before any web.* key exists in settings.json.
	if cfg, err := config.LoadWebConfig(); err == nil {
		for _, p := range webKeyProviders {
			if _, ok := vals["web."+p.name+"_key"]; !ok {
				vals["web."+p.name+"_key"] = cfg.Providers[p.name].APIKey
			}
			if _, ok := vals["web."+p.name+"_base_url"]; !ok {
				vals["web."+p.name+"_base_url"] = cfg.Providers[p.name].BaseURL
			}
		}
	}

	for {
		labels := make([]string, len(webKeyProviders))
		for i, p := range webKeyProviders {
			key, _ := vals["web."+p.name+"_key"].(string)
			base, _ := vals["web."+p.name+"_base_url"].(string)
			if strings.TrimSpace(base) == "" {
				base = "(default)"
			}
			labels[i] = fmt.Sprintf("%-10s key %-28s base %s", p.label, displayKey(key), base)
		}
		idx := pick("Web Search — configure keys", labels)
		if idx < 0 || idx >= len(webKeyProviders) {
			return
		}
		p := webKeyProviders[idx]
		key, ok := field(p.label, "API Key (empty clears): ", p.envHint+" or paste key")
		if !ok {
			continue
		}
		base, ok := field(p.label, "Base URL (empty = default): ", p.defBase)
		if !ok {
			continue
		}
		vals["web."+p.name+"_key"] = strings.TrimSpace(key)
		vals["web."+p.name+"_base_url"] = strings.TrimSpace(base)
		_ = SaveSettings(vals)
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
		{Key: "appearance.blocky", Label: "Blocky surfaces", Category: "Appearance", Kind: SettingBool, Default: false},
		{Key: "appearance.blocky_items", Label: "Blocky elements", Category: "Appearance", Kind: SettingString, Default: "command,diff,user,model"},
		{Key: "appearance.live_tty_lines", Label: "Live TTY window lines", Category: "Appearance", Kind: SettingString, Default: "5"},
		{Key: "appearance.term_bg", Label: "Terminal pane background (#rrggbb, empty = none)", Category: "Appearance", Kind: SettingColor, Default: ""},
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
