package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseContextSize(t *testing.T) {
	valid := map[string]int{
		"128000":      128000,
		"128K":        128000,
		"128k":        128000,
		"64K":         64000,
		"65K":         65000,
		"1M":          1000000,
		"1.5M":        1500000,
		"0.5K":        500,
		" 256K ":      256000,
		"128K tokens": 128000,
		"128k token":  128000,
		"1,000,000":   1000000,
		"2G":          2000000000,
		"32000":       32000,
	}
	for in, want := range valid {
		got, err := ParseContextSize(in)
		if err != nil || got != want {
			t.Errorf("ParseContextSize(%q) = %d,%v want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "  ", "abc", "0", "-5", "10X", "K", "12.34.56"} {
		if got, err := ParseContextSize(in); err == nil {
			t.Errorf("ParseContextSize(%q) = %d, want error", in, got)
		}
	}
}

func TestSetProviderContext(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := SetProviderContext("NVIDIA NIM", 131072); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadContextConfig()
	if err != nil {
		t.Fatal(err)
	}
	if ctx, _ := cfg.Resolve("NVIDIA NIM", "any/model"); ctx != 131072 {
		t.Errorf("resolve after set = %d, want 131072", ctx)
	}
	// Model entry still wins over the provider entry set at setup time.
	cfg.Models["any/model"] = ModelContextConfig{Context: 32000}
	if err := SaveContextConfig(cfg); err != nil {
		t.Fatal(err)
	}
	cfg2, _ := LoadContextConfig()
	if ctx, _ := cfg2.Resolve("NVIDIA NIM", "any/model"); ctx != 32000 {
		t.Errorf("model entry should beat provider entry, got %d", ctx)
	}
	// File really on disk at context.json.
	dir, _ := Dir()
	data, _ := os.ReadFile(filepath.Join(dir, "context.json"))
	if !strings.Contains(string(data), `"NVIDIA NIM": 131072`) {
		t.Errorf("context.json missing provider entry:\n%s", data)
	}
	if err := SetProviderContext("x", 0); err == nil {
		t.Error("zero tokens should be rejected")
	}
}

func TestResolveContextPrecedence(t *testing.T) {
	cfg := ContextConfig{
		DefaultContext: 64000,
		TriggerRatio:   0.8,
		Providers:      map[string]int{"openai": 128000, "NVIDIA NIM": 256000},
		Models: map[string]ModelContextConfig{
			"gpt-4o-mini":  {Context: 128000, Trigger: 0.9},
			"shared/model": {Context: 32000}, // no trigger -> falls back to global ratio
			"trigger/only": {Trigger: 0.5},   // no context -> provider/default context
		},
	}

	cases := []struct {
		provider, model string
		wantCtx         int
		wantRatio       float64
	}{
		{"openai", "gpt-4o-mini", 128000, 0.9},       // model beats provider
		{"openai", "unknown/model", 128000, 0.8},     // provider beats default
		{"NVIDIA NIM", "shared/model", 32000, 0.8},   // model-keyed (provider ignored), global ratio
		{"someone-else", "shared/model", 32000, 0.8}, // same model via another provider: same entry
		{"openai", "trigger/only", 128000, 0.5},      // model trigger + provider context
		{"nobody", "nothing", 64000, 0.8},            // configured defaults
	}
	for _, c := range cases {
		ctx, ratio := cfg.Resolve(c.provider, c.model)
		if ctx != c.wantCtx || ratio != c.wantRatio {
			t.Errorf("Resolve(%q,%q) = %d,%v want %d,%v", c.provider, c.model, ctx, ratio, c.wantCtx, c.wantRatio)
		}
	}
}

func TestResolveContextBuiltInDefaults(t *testing.T) {
	var cfg ContextConfig
	ctx, ratio := cfg.Resolve("openai", "gpt-4o-mini")
	if ctx != DefaultContextTokens || ratio != DefaultTriggerRatio {
		t.Errorf("empty config = %d,%v want %d,%v", ctx, ratio, DefaultContextTokens, DefaultTriggerRatio)
	}
	// Out-of-range ratios fall back to 0.85.
	cfg.TriggerRatio = 1.5
	if _, ratio := cfg.Resolve("p", "m"); ratio != DefaultTriggerRatio {
		t.Errorf("ratio 1.5 should clamp to default, got %v", ratio)
	}
	cfg.Models = map[string]ModelContextConfig{"m": {Context: -5, Trigger: 0}}
	if ctx, _ := cfg.Resolve("p", "m"); ctx != DefaultContextTokens {
		t.Errorf("negative model context should be ignored, got %d", ctx)
	}
}
