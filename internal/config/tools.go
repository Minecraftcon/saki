package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// ToolsConfig stores per-tool enable/disable overrides.
// Stored at ~/.config/saki/tools.json.
type ToolsConfig struct {
	Disabled map[string]bool `json:"disabled,omitempty"`
}

// LoadToolsConfig reads ~/.config/saki/tools.json.
func LoadToolsConfig() (ToolsConfig, error) {
	cfg := ToolsConfig{Disabled: map[string]bool{}}
	dir, err := Dir()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "tools.json"))
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ToolsConfig{Disabled: map[string]bool{}}, err
	}
	if cfg.Disabled == nil {
		cfg.Disabled = map[string]bool{}
	}
	return cfg, nil
}

// SaveToolsConfig writes ~/.config/saki/tools.json.
func SaveToolsConfig(cfg ToolsConfig) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "tools.json"), append(b, '\n'), 0o644)
}

// IsEnabled returns true unless the tool is explicitly disabled.
func (c ToolsConfig) IsEnabled(name string) bool {
	return !c.Disabled[name]
}
