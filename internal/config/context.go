package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// DefaultContextTokens is assumed when no context configuration matches,
// and is the pre-filled default offered when a provider is set up.
const DefaultContextTokens = 65000

// DefaultTriggerRatio is the context fill fraction at which
// auto-compaction triggers when nothing more specific is configured.
const DefaultTriggerRatio = 0.93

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

// ParseContextSize parses a human context-window size: a plain integer
// ("128000"), a suffixed value ("64K", "128k", "1M", "1.5M"), optionally
// with commas/spaces or a trailing "tokens" ("128K tokens"). K/M/G are
// decimal (×1e3/×1e6/×1e9), so "128K" = 128000 and "65K" = 65000.
func ParseContextSize(s string) (int, error) {
	orig := s
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.TrimSpace(strings.TrimSuffix(s, "tokens"))
	s = strings.TrimSpace(strings.TrimSuffix(s, "token"))
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return 0, fmt.Errorf("empty context size")
	}
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "k"):
		mult, s = 1e3, strings.TrimSuffix(s, "k")
	case strings.HasSuffix(s, "m"):
		mult, s = 1e6, strings.TrimSuffix(s, "m")
	case strings.HasSuffix(s, "g"):
		mult, s = 1e9, strings.TrimSuffix(s, "g")
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("invalid context size %q (try e.g. 128K, 1M, or 128000)", orig)
	}
	n := int(v*mult + 0.5)
	if n <= 0 {
		return 0, fmt.Errorf("invalid context size %q (try e.g. 128K, 1M, or 128000)", orig)
	}
	return n, nil
}

// SetProviderContext persists a per-provider context-window size in
// context.json (the value asked for during provider setup).
func SetProviderContext(provider string, tokens int) error {
	if tokens <= 0 {
		return fmt.Errorf("context tokens must be positive")
	}
	cfg, _ := LoadContextConfig()
	if cfg.Providers == nil {
		cfg.Providers = map[string]int{}
	}
	cfg.Providers[provider] = tokens
	return SaveContextConfig(cfg)
}

// Resolve returns the effective (contextTokens, triggerRatio) for a
// provider+model pair. Precedence: model entry (by model ID only, provider
// ignored) > provider entry > default_context > DefaultContextTokens;
// trigger ratio likewise falls back to DefaultTriggerRatio (0.93) and is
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
