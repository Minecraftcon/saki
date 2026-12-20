package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// OutsideWrite decisions persisted for directories outside the target root.
// Set via the human-in-the-loop prompt ("Don't ask again, Yes/No") and
// consulted before every outside-workspace write.
const (
	OutsideWriteAllow = "allow"
	OutsideWriteDeny  = "deny"
)

// OutsideWriteRule remembers an allow/deny decision for a directory
// (the destination file's parent directory at decision time). The rule
// applies to that directory and everything under it.
type OutsideWriteRule struct {
	Dir      string `json:"dir"`
	Decision string `json:"decision"` // "allow" | "deny"
}

// OutsideWritesConfig is stored at ~/.config/saki/outside_writes.json.
type OutsideWritesConfig struct {
	Rules []OutsideWriteRule `json:"rules,omitempty"`
}

// LoadOutsideWrites reads ~/.config/saki/outside_writes.json.
func LoadOutsideWrites() (OutsideWritesConfig, error) {
	cfg := OutsideWritesConfig{Rules: []OutsideWriteRule{}}
	dir, err := Dir()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "outside_writes.json"))
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return OutsideWritesConfig{Rules: []OutsideWriteRule{}}, err
	}
	if cfg.Rules == nil {
		cfg.Rules = []OutsideWriteRule{}
	}
	return cfg, nil
}

// SaveOutsideWrites writes ~/.config/saki/outside_writes.json.
func SaveOutsideWrites(cfg OutsideWritesConfig) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "outside_writes.json"), append(b, '\n'), 0o644)
}

// DecisionForPath returns the remembered decision for a write to absPath:
// the decision of the longest rule directory that is the destination's
// parent directory or an ancestor of it. ok=false means no rule matches
// (the caller should ask a human).
func (c OutsideWritesConfig) DecisionForPath(absPath string) (string, bool) {
	parent := filepath.Clean(filepath.Dir(absPath))
	best := ""
	bestLen := -1
	for _, r := range c.Rules {
		dir := filepath.Clean(r.Dir)
		if dir == "" {
			continue
		}
		if parent == dir || strings.HasPrefix(parent, dir+string(filepath.Separator)) {
			if len(dir) > bestLen {
				best, bestLen = r.Decision, len(dir)
			}
		}
	}
	if bestLen < 0 {
		return "", false
	}
	return best, true
}

// Remember records (replacing any rule for the same directory) a persisted
// allow/deny decision for dir and saves the config.
func (c *OutsideWritesConfig) Remember(dir, decision string) error {
	dir = filepath.Clean(dir)
	found := false
	for i, r := range c.Rules {
		if filepath.Clean(r.Dir) == dir {
			c.Rules[i].Decision = decision
			found = true
		}
	}
	if !found {
		c.Rules = append(c.Rules, OutsideWriteRule{Dir: dir, Decision: decision})
	}
	return SaveOutsideWrites(*c)
}

// SaveOutsideWriteRule loads the config, remembers dir->decision, and saves.
func SaveOutsideWriteRule(dir, decision string) error {
	cfg, _ := LoadOutsideWrites()
	return cfg.Remember(dir, decision)
}
