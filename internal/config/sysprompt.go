package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// SysPromptConfig holds the structured system prompt configuration.
// Stored at ~/.config/saki/sysprompt.json.
type SysPromptConfig struct {
	Base  string `json:"base,omitempty"`
	Extra string `json:"extra,omitempty"`
}

// LoadSysPromptConfig reads ~/.config/saki/sysprompt.json.
func LoadSysPromptConfig() (SysPromptConfig, error) {
	var cfg SysPromptConfig
	dir, err := Dir()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "sysprompt.json"))
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return SysPromptConfig{}, err
	}
	return cfg, nil
}

// SaveSysPromptConfig writes ~/.config/saki/sysprompt.json.
func SaveSysPromptConfig(cfg SysPromptConfig) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "sysprompt.json"), append(b, '\n'), 0o644)
}
