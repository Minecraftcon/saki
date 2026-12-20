package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSettingsValuesAndHelpers(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	body := `{"agent.load_skills":false,"tools.default_timeout_s":"7","tools.max_results":"33","appearance.show_reasoning":true}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	vals := LoadSettingsValues()
	if SettingBool(vals, "agent.load_skills", true) {
		t.Error("agent.load_skills: want false")
	}
	if !SettingBool(vals, "appearance.show_reasoning", false) {
		t.Error("appearance.show_reasoning: want true")
	}
	if got := SettingInt(vals, "tools.default_timeout_s", 5); got != 7 {
		t.Errorf("tools.default_timeout_s: got %d want 7", got)
	}
	if got := SettingInt(vals, "tools.max_results", 50); got != 33 {
		t.Errorf("tools.max_results: got %d want 33", got)
	}
	if got := SettingInt(vals, "missing", 42); got != 42 {
		t.Errorf("missing: got %d want def 42", got)
	}
	if got := SettingString(vals, "missing", "duckduckgo"); got != "duckduckgo" {
		t.Errorf("missing string: got %q", got)
	}
}

func TestLoadSettingsValuesMissingFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	vals := LoadSettingsValues()
	if len(vals) != 0 {
		t.Errorf("want empty map, got %v", vals)
	}
}
