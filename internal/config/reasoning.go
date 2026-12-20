package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// DefaultReasoningLevels are the default progressive levels when a provider/model
// enables reasoning controls without defining custom levels.
var DefaultReasoningLevels = []string{"low", "medium", "high"}

// KnownReasoningLevels lists the standard progressive reasoning effort names.
var KnownReasoningLevels = []string{"none", "low", "medium", "high", "xhigh", "max"}

// ReasoningRule configures reasoning effort for a single provider or model.
type ReasoningRule struct {
	Enabled bool     `json:"enabled"`
	Effort  string   `json:"effort,omitempty"`
	Levels  []string `json:"levels,omitempty"`
}

// EffectiveLevels returns the configured levels or DefaultReasoningLevels.
func (r ReasoningRule) EffectiveLevels() []string {
	if len(r.Levels) > 0 {
		return r.Levels
	}
	return DefaultReasoningLevels
}

// ReasoningConfig holds per-provider and per-model reasoning overrides.
// Stored at ~/.config/saki/reasoning.json.
type ReasoningConfig struct {
	Providers map[string]ReasoningRule `json:"providers,omitempty"`
	Models    map[string]ReasoningRule `json:"models,omitempty"`
}

// LoadReasoningConfig reads ~/.config/saki/reasoning.json.
func LoadReasoningConfig() (ReasoningConfig, error) {
	cfg := ReasoningConfig{
		Providers: map[string]ReasoningRule{},
		Models:    map[string]ReasoningRule{},
	}
	dir, err := Dir()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "reasoning.json"))
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ReasoningConfig{
			Providers: map[string]ReasoningRule{},
			Models:    map[string]ReasoningRule{},
		}, err
	}
	if cfg.Providers == nil {
		cfg.Providers = map[string]ReasoningRule{}
	}
	if cfg.Models == nil {
		cfg.Models = map[string]ReasoningRule{}
	}
	return cfg, nil
}

// SaveReasoningConfig writes ~/.config/saki/reasoning.json.
func SaveReasoningConfig(cfg ReasoningConfig) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "reasoning.json"), append(b, '\n'), 0o644)
}

// Resolve returns the effective reasoning effort, progressive levels, and whether
// reasoning control is enabled for the given provider and model. Model overrides
// take precedence over provider defaults.
func (c ReasoningConfig) Resolve(provider, model string) (effort string, levels []string, enabled bool) {
	if r, ok := c.Models[model]; ok {
		return r.Effort, r.EffectiveLevels(), r.Enabled
	}
	if r, ok := c.Providers[provider]; ok {
		return r.Effort, r.EffectiveLevels(), r.Enabled
	}
	return "", DefaultReasoningLevels, false
}

// NextLevel cycles progressively through levels (starting at levels[0] when
// current is empty or unknown, wrapping around to "" / default after the last).
func NextLevel(current string, levels []string) string {
	if len(levels) == 0 {
		levels = DefaultReasoningLevels
	}
	if current == "" {
		return levels[0]
	}
	for i, lv := range levels {
		if lv == current {
			if i+1 < len(levels) {
				return levels[i+1]
			}
			return ""
		}
	}
	return levels[0]
}
