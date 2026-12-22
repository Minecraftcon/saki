package components

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"saki/internal/config"
)

// SettingKind defines the input type for a setting.
type SettingKind string

const (
	SettingBool   SettingKind = "bool"
	SettingString SettingKind = "string"
	SettingSelect SettingKind = "select"
	// SettingColor is a "#rrggbb" hex color edited with the touch
	// colour picker (SV square + hue strip) on tcell screens; the
	// non-tcell browser falls back to a text field.
	SettingColor SettingKind = "color"
	// SettingAction opens a dedicated sub-flow (e.g. the Web Search keys
	// form) instead of editing a scalar value inline. Handled by key in
	// OpenSettings/TcellOpenSettings.
	SettingAction SettingKind = "action"
)

// SettingItem describes a single configurable setting exposed by a module.
type SettingItem struct {
	Key      string
	Label    string
	Category string
	Kind     SettingKind
	Options  []string
	Default  any
}

// SettingsRegistry holds settings registered by modules, grouped by category.
type SettingsRegistry struct {
	items []SettingItem
	order []string
	seen  map[string]bool
}

// NewSettingsRegistry creates an empty SettingsRegistry.
func NewSettingsRegistry() *SettingsRegistry {
	return &SettingsRegistry{seen: make(map[string]bool)}
}

// Register adds settings from a module under their declared categories (including custom categories).
func (r *SettingsRegistry) Register(items ...SettingItem) {
	for _, it := range items {
		if it.Category == "" {
			it.Category = "General"
		}
		if !r.seen[it.Category] {
			r.seen[it.Category] = true
			r.order = append(r.order, it.Category)
		}
		r.items = append(r.items, it)
	}
}

// Categories returns all registered categories in registration order.
func (r *SettingsRegistry) Categories() []string {
	out := make([]string, len(r.order))
	copy(out, r.order)
	return out
}

// ByCategory returns all settings belonging to a category.
func (r *SettingsRegistry) ByCategory(cat string) []SettingItem {
	var out []SettingItem
	for _, it := range r.items {
		if it.Category == cat {
			out = append(out, it)
		}
	}
	return out
}

// LoadSettings reads ~/.config/saki/settings.json.
func LoadSettings() map[string]any {
	dir, err := config.Dir()
	if err != nil {
		return map[string]any{}
	}
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

// SaveSettings writes ~/.config/saki/settings.json.
func SaveSettings(vals map[string]any) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(vals, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), append(b, '\n'), 0o644); err != nil {
		return err
	}
	// Keep web.json (read by the web tool) in sync with any web.* keys.
	syncWebSettings(vals)
	return nil
}

// OpenSettings runs the interactive /settings browser over registered module categories.
func (m *Manager) OpenSettings(vals map[string]any) {
	if vals == nil {
		vals = map[string]any{}
	}
	cats := m.Settings.Categories()
	if len(cats) == 0 {
		fmt.Printf("%sno settings registered%s\n\n", Dim, Reset)
		return
	}

	for {
		cIdx := m.PickOne("Settings", cats)
		if cIdx < 0 {
			return
		}
		cat := cats[cIdx]
		items := m.Settings.ByCategory(cat)
		sort.SliceStable(items, func(i, j int) bool { return items[i].Label < items[j].Label })

		for {
			labels := make([]string, len(items))
			for i, it := range items {
				cur := vals[it.Key]
				if cur == nil {
					cur = it.Default
				}
				labels[i] = fmt.Sprintf("%-28s %v", it.Label, cur)
			}
			iIdx := m.PickOne("Settings · "+cat, labels)
			if iIdx < 0 {
				break
			}
			it := items[iIdx]
			cur := vals[it.Key]
			if cur == nil {
				cur = it.Default
			}
			switch it.Kind {
			case SettingAction:
				if it.Key == "web.configure_keys" {
					EditWebSearchKeys(m, nil, vals)
				}
			case SettingBool:
				b, _ := cur.(bool)
				vals[it.Key] = !b
			case SettingSelect:
				if it.Key == "appearance.theme" {
					_, _ = ReloadCustomThemes()
					it.Options = ThemeNames()
				}
				if len(it.Options) > 0 {
					oIdx := m.PickOne(it.Label, it.Options)
					if oIdx >= 0 {
						vals[it.Key] = it.Options[oIdx]
					}
				}
			case SettingString, SettingColor:
				if v, ok := m.Field(fmt.Sprintf("  %s: ", it.Label)); ok {
					vals[it.Key] = strings.TrimSpace(v)
				}
			}
			_ = SaveSettings(vals)
		}
	}
}
