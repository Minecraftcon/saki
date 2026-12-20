package config

import "testing"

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
