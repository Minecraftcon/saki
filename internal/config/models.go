package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// ModelsConfig maps provider names to their available model IDs.
type ModelsConfig map[string][]string

// Dir returns ~/.config/saki, creating it if needed.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	dir := filepath.Join(base, "saki")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// DefaultModels returns an empty provider -> models mapping.
func DefaultModels() ModelsConfig {
	return ModelsConfig{}
}

// LoadModels reads ~/.config/saki/models.json, creating it with defaults if missing.
func LoadModels() (ModelsConfig, error) {
	dir, err := Dir()
	if err != nil {
		return DefaultModels(), err
	}
	path := filepath.Join(dir, "models.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		def := DefaultModels()
		b, merr := json.MarshalIndent(def, "", "  ")
		if merr == nil {
			_ = os.WriteFile(path, append(b, '\n'), 0o644)
		}
		return def, nil
	}
	if err != nil {
		return DefaultModels(), err
	}
	var cfg ModelsConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultModels(), err
	}
	if len(cfg) == 0 {
		return DefaultModels(), nil
	}
	return cfg, nil
}

// SaveModels writes ModelsConfig to ~/.config/saki/models.json.
func SaveModels(cfg ModelsConfig) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "models.json"), append(b, '\n'), 0o644)
}
