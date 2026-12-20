package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
)

// LoadSettingsValues reads ~/.config/saki/settings.json (the flat key/value
// store written by the TUI /settings browser) as a generic map. Missing or
// malformed files yield an empty map.
func LoadSettingsValues() map[string]any {
	dir, err := Dir()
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

// SettingString returns settings[key] as a string, or def when unset/non-string.
func SettingString(vals map[string]any, key, def string) string {
	if v, ok := vals[key].(string); ok {
		return v
	}
	return def
}

// SettingBool returns settings[key] as a bool, or def when unset/non-bool.
func SettingBool(vals map[string]any, key string, def bool) bool {
	if v, ok := vals[key].(bool); ok {
		return v
	}
	return def
}

// SettingInt parses settings[key] (stored as a string by the TUI) as an int,
// returning def when unset/unparseable.
func SettingInt(vals map[string]any, key string, def int) int {
	switch v := vals[key].(type) {
	case string:
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	case float64:
		return int(v)
	}
	return def
}
