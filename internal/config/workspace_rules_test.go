package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceRuleDecisionLongestPrefix(t *testing.T) {
	cfg := WorkspaceRulesConfig{Rules: []WorkspaceRule{
		{Dir: "/home/u", Decision: WorkspaceRuleDeny},
		{Dir: "/home/u/proj", Decision: WorkspaceRuleAllow},
		{Dir: "/home/u/proj/deep", Decision: WorkspaceRuleDeny},
	}}

	cases := []struct {
		path string
		want string
		ok   bool
	}{
		{"/home/u/proj/file.txt", WorkspaceRuleAllow, true},      // longest match wins
		{"/home/u/proj/deep/f.txt", WorkspaceRuleDeny, true},     // deeper rule wins
		{"/home/u/proj/deep/sub/f.txt", WorkspaceRuleDeny, true}, // inherited by children
		{"/home/u/other/f.txt", WorkspaceRuleDeny, true},         // parent rule
		{"/home/u2/f.txt", "", false},                            // prefix but not path-boundary
		{"/elsewhere/f.txt", "", false},                          // no rule
	}
	for _, c := range cases {
		got, ok := cfg.DecisionForPath(c.path)
		if ok != c.ok || got != c.want {
			t.Errorf("DecisionForPath(%q) = %q,%v want %q,%v", c.path, got, ok, c.want, c.ok)
		}
	}
}

func TestWorkspaceRuleRememberRichAndPersisted(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	if err := SaveWorkspaceRule("/ws/one", "/tmp/proj", WorkspaceRuleAllow, "tui-quickmenu"); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadWorkspaceRules()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Rules) != 1 {
		t.Fatalf("want 1 rule, got %v", cfg.Rules)
	}
	r := cfg.Rules[0]
	if r.Workspace != "/ws/one" || r.Dir != "/tmp/proj" || r.Decision != WorkspaceRuleAllow || r.Source != "tui-quickmenu" {
		t.Errorf("rich fields not persisted: %+v", r)
	}
	if r.CreatedAt == "" || r.UpdatedAt == "" {
		t.Errorf("timestamps missing: %+v", r)
	}
	if cfg.Version != 1 {
		t.Errorf("version = %d, want 1", cfg.Version)
	}

	// Same directory, flipped decision + different granting workspace:
	// entry replaced (with fresh audit fields), not duplicated.
	if err := SaveWorkspaceRule("/ws/two", "/tmp/proj", WorkspaceRuleDeny, "stdin"); err != nil {
		t.Fatal(err)
	}
	cfg, _ = LoadWorkspaceRules()
	if len(cfg.Rules) != 1 {
		t.Fatalf("want 1 rule after replace, got %d (%v)", len(cfg.Rules), cfg.Rules)
	}
	r = cfg.Rules[0]
	if r.Decision != WorkspaceRuleDeny || r.Workspace != "/ws/two" || r.Source != "stdin" {
		t.Errorf("replace did not update rich fields: %+v", r)
	}
}

func TestWorkspaceRuleRecordHit(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := SaveWorkspaceRule("/ws", "/tmp/proj", WorkspaceRuleAllow, "tui-quickmenu"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := LoadWorkspaceRules()
	if err := cfg.RecordHit("/tmp/proj", "/tmp/proj/a.txt"); err != nil {
		t.Fatal(err)
	}
	cfg, _ = LoadWorkspaceRules()
	if err := cfg.RecordHit("/tmp/proj", "/tmp/proj/sub/b.txt"); err != nil {
		t.Fatal(err)
	}
	cfg, _ = LoadWorkspaceRules()
	r := cfg.Rules[0]
	if r.Hits != 2 || r.LastPath != "/tmp/proj/sub/b.txt" || r.LastUsedAt == "" {
		t.Errorf("hit bookkeeping wrong: %+v", r)
	}
}

func TestWorkspaceRulesLegacyMigration(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	legacy := `{"rules":[{"dir":"/tmp/legacy","decision":"allow"}]}`
	if err := os.WriteFile(filepath.Join(dir, "outside_writes.json"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadWorkspaceRules()
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := cfg.DecisionForPath("/tmp/legacy/f.txt"); !ok || d != WorkspaceRuleAllow {
		t.Fatalf("legacy rule not loaded: %q,%v (%v)", d, ok, cfg.Rules)
	}

	// Saving migrates: new file written, legacy removed, data preserved.
	if err := SaveWorkspaceRules(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "workspace_rules.json")); err != nil {
		t.Errorf("workspace_rules.json not written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "outside_writes.json")); !os.IsNotExist(err) {
		t.Error("legacy outside_writes.json should be removed after migration")
	}
	data, _ := os.ReadFile(filepath.Join(dir, "workspace_rules.json"))
	if !strings.Contains(string(data), "/tmp/legacy") || !strings.Contains(string(data), `"version": 1`) {
		t.Errorf("migrated file content wrong:\n%s", data)
	}
}

func TestWorkspaceRulesMissingFileDefaultsEmpty(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg, err := LoadWorkspaceRules()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Rules) != 0 {
		t.Errorf("want no rules, got %v", cfg.Rules)
	}
}
