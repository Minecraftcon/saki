package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// DefaultContextTokens is assumed when no context configuration matches.
const DefaultContextTokens = 128000

// DefaultTriggerRatio is the context fill fraction at which
// auto-compaction triggers when nothing more specific is configured.
const DefaultTriggerRatio = 0.85

// ModelContextConfig is the per-model context setting. Models are keyed by
// model ID alone — provider is intentionally ignored, so the same model
// reached through different providers shares one entry.
type ModelContextConfig struct {
	Context int     `json:"context,omitempty"` // context window in tokens
	Trigger float64 `json:"trigger,omitempty"` // fill ratio (0..1) that triggers auto-compaction
}

// ContextConfig holds provider/model context-window settings.
// Stored at ~/.config/saki/context.json.
type ContextConfig struct {
	DefaultContext int                           `json:"default_context,omitempty"`
	TriggerRatio   float64                       `json:"trigger_ratio,omitempty"`
	Providers      map[string]int                `json:"providers,omitempty"`
	Models         map[string]ModelContextConfig `json:"models,omitempty"`
}

// LoadContextConfig reads ~/.config/saki/context.json.
func LoadContextConfig() (ContextConfig, error) {
	cfg := ContextConfig{
		Providers: map[string]int{},
		Models:    map[string]ModelContextConfig{},
	}
	dir, err := Dir()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "context.json"))
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ContextConfig{Providers: map[string]int{}, Models: map[string]ModelContextConfig{}}, err
	}
	if cfg.Providers == nil {
		cfg.Providers = map[string]int{}
	}
	if cfg.Models == nil {
		cfg.Models = map[string]ModelContextConfig{}
	}
	return cfg, nil
}

// SaveContextConfig writes ~/.config/saki/context.json.
func SaveContextConfig(cfg ContextConfig) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "context.json"), append(b, '\n'), 0o644)
}

// Resolve returns the effective (contextTokens, triggerRatio) for a
// provider+model pair. Precedence: model entry (by model ID only, provider
// ignored) > provider entry > default_context > DefaultContextTokens;
// trigger ratio likewise falls back to DefaultTriggerRatio (0.85) and is
// clamped to (0, 1].
func (c ContextConfig) Resolve(provider, model string) (int, float64) {
	ctxTokens := c.DefaultContext
	if ctxTokens <= 0 {
		ctxTokens = DefaultContextTokens
	}
	ratio := c.TriggerRatio
	if ratio <= 0 || ratio > 1 {
		ratio = DefaultTriggerRatio
	}
	if v, ok := c.Providers[provider]; ok && v > 0 {
		ctxTokens = v
	}
	if mc, ok := c.Models[model]; ok {
		if mc.Context > 0 {
			ctxTokens = mc.Context
		}
		if mc.Trigger > 0 && mc.Trigger <= 1 {
			ratio = mc.Trigger
		}
	}
	return ctxTokens, ratio
}
