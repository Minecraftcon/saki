package config

import (
	"path/filepath"
	"testing"
)

func TestOutsideWriteDecisionLongestPrefix(t *testing.T) {
	cfg := OutsideWritesConfig{Rules: []OutsideWriteRule{
		{Dir: "/home/u", Decision: OutsideWriteDeny},
		{Dir: "/home/u/proj", Decision: OutsideWriteAllow},
		{Dir: "/home/u/proj/deep", Decision: OutsideWriteDeny},
	}}

	cases := []struct {
		path string
		want string
		ok   bool
	}{
		{"/home/u/proj/file.txt", OutsideWriteAllow, true},      // longest match wins
		{"/home/u/proj/deep/f.txt", OutsideWriteDeny, true},     // deeper rule wins
		{"/home/u/proj/deep/sub/f.txt", OutsideWriteDeny, true}, // inherited by children
		{"/home/u/other/f.txt", OutsideWriteDeny, true},         // parent rule
		{"/home/u2/f.txt", "", false},                           // prefix but not path-boundary
		{"/elsewhere/f.txt", "", false},                         // no rule
		{filepath.Join("/home/u/proj", "x.txt"), OutsideWriteAllow, true},
	}
	for _, c := range cases {
		got, ok := cfg.DecisionForPath(c.path)
		if ok != c.ok || got != c.want {
			t.Errorf("DecisionForPath(%q) = %q,%v want %q,%v", c.path, got, ok, c.want, c.ok)
		}
	}
}

func TestOutsideWriteRememberReplacesAndPersists(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	if err := SaveOutsideWriteRule("/tmp/proj", OutsideWriteAllow); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadOutsideWrites()
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := cfg.DecisionForPath("/tmp/proj/a.txt"); !ok || d != OutsideWriteAllow {
		t.Fatalf("after allow: %q,%v", d, ok)
	}

	// Same directory, flipped decision: replaced, not duplicated.
	if err := SaveOutsideWriteRule("/tmp/proj", OutsideWriteDeny); err != nil {
		t.Fatal(err)
	}
	cfg, _ = LoadOutsideWrites()
	if len(cfg.Rules) != 1 {
		t.Fatalf("want 1 rule after replace, got %d (%v)", len(cfg.Rules), cfg.Rules)
	}
	if d, ok := cfg.DecisionForPath("/tmp/proj/a.txt"); !ok || d != OutsideWriteDeny {
		t.Errorf("after deny replace: %q,%v", d, ok)
	}
}

func TestOutsideWritesMissingFileDefaultsEmpty(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg, err := LoadOutsideWrites()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Rules) != 0 {
		t.Errorf("want no rules, got %v", cfg.Rules)
	}
	if _, ok := cfg.DecisionForPath("/tmp/x/f.txt"); ok {
		t.Error("want no decision without rules")
	}
}
