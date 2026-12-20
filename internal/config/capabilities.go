package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// ModelCapability stores per-model capability overrides.
type ModelCapability struct {
	Multimodal bool `json:"multimodal"`
}

// CapabilitiesConfig maps model IDs to capability overrides.
// Stored at ~/.config/saki/capabilities.json.
type CapabilitiesConfig struct {
	Models map[string]ModelCapability `json:"models,omitempty"`
}

// LoadCapabilities reads ~/.config/saki/capabilities.json.
func LoadCapabilities() (CapabilitiesConfig, error) {
	cfg := CapabilitiesConfig{Models: map[string]ModelCapability{}}
	dir, err := Dir()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "capabilities.json"))
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return CapabilitiesConfig{Models: map[string]ModelCapability{}}, err
	}
	if cfg.Models == nil {
		cfg.Models = map[string]ModelCapability{}
	}
	return cfg, nil
}

// SaveCapabilities writes ~/.config/saki/capabilities.json.
func SaveCapabilities(cfg CapabilitiesConfig) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "capabilities.json"), append(b, '\n'), 0o644)
}

// GuessMultimodal returns a best-effort default based on the model name.
func GuessMultimodal(model string) bool {
	m := strings.ToLower(model)
	for _, tok := range []string{"-vl", "_vl", "vision", "gpt-4o", "gpt-4.1", "gemini", "claude-3", "claude-4", "pixtral", "llava"} {
		if strings.Contains(m, tok) {
			return true
		}
	}
	return false
}

// IsMultimodal returns the explicit override for model, or GuessMultimodal(model).
func (c CapabilitiesConfig) IsMultimodal(model string) bool {
	if cap, ok := c.Models[model]; ok {
		return cap.Multimodal
	}
	return GuessMultimodal(model)
}
