package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Workspace write decisions persisted for directories outside a target
// workspace root, set via the human-in-the-loop prompt
// ("Don't ask again, Yes/No") and consulted before every outside write.
const (
	WorkspaceRuleAllow = "allow"
	WorkspaceRuleDeny  = "deny"
)

// WorkspaceRule remembers an allow/deny decision for a directory (the
// destination file's parent directory at decision time). The rule applies
// to that directory and everything under it, regardless of which workspace
// approved it; Workspace records where it was granted (audit metadata).
// Hits/LastUsedAt/LastPath track how often the rule has fired since.
type WorkspaceRule struct {
	Workspace  string `json:"workspace,omitempty"` // target root that was active when granted
	Dir        string `json:"dir"`
	Decision   string `json:"decision"`         // "allow" | "deny"
	Source     string `json:"source,omitempty"` // e.g. "tui-quickmenu", "stdin", "manual"
	CreatedAt  string `json:"created_at,omitempty"`
	UpdatedAt  string `json:"updated_at,omitempty"`
	Hits       int    `json:"hits,omitempty"`
	LastUsedAt string `json:"last_used_at,omitempty"`
	LastPath   string `json:"last_path,omitempty"`
}

// WorkspaceRulesConfig is stored at ~/.config/saki/workspace_rules.json
// (migrated from the former outside_writes.json on first save).
type WorkspaceRulesConfig struct {
	Version int             `json:"version,omitempty"`
	Rules   []WorkspaceRule `json:"rules,omitempty"`
}

func workspaceRulesPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "workspace_rules.json"), nil
}

func legacyOutsideWritesPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "outside_writes.json"), nil
}

func nowRFC3339() string { return time.Now().Format(time.RFC3339) }

// LoadWorkspaceRules reads ~/.config/saki/workspace_rules.json, falling
// back to the legacy outside_writes.json (same rules shape) when the new
// file does not exist yet. The legacy file is removed on next save.
func LoadWorkspaceRules() (WorkspaceRulesConfig, error) {
	cfg := WorkspaceRulesConfig{Rules: []WorkspaceRule{}}
	path, err := workspaceRulesPath()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		// Legacy fallback: outside_writes.json (pre-rename shape).
		if legacy, lerr := legacyOutsideWritesPath(); lerr == nil {
			if ldata, rerr := os.ReadFile(legacy); rerr == nil {
				_ = json.Unmarshal(ldata, &cfg)
			}
		}
	} else if err != nil {
		return cfg, err
	} else if err := json.Unmarshal(data, &cfg); err != nil {
		return WorkspaceRulesConfig{Rules: []WorkspaceRule{}}, err
	}
	if cfg.Rules == nil {
		cfg.Rules = []WorkspaceRule{}
	}
	return cfg, nil
}

// SaveWorkspaceRules writes ~/.config/saki/workspace_rules.json (and
// removes the legacy outside_writes.json once migrated).
func SaveWorkspaceRules(cfg WorkspaceRulesConfig) error {
	path, err := workspaceRulesPath()
	if err != nil {
		return err
	}
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		return err
	}
	if legacy, lerr := legacyOutsideWritesPath(); lerr == nil {
		_ = os.Remove(legacy)
	}
	return nil
}

// MatchRule returns the rule governing a write to absPath: the one with
// the longest Dir that is the destination's parent directory or an
// ancestor of it, plus its index in Rules.
func (c WorkspaceRulesConfig) MatchRule(absPath string) (WorkspaceRule, int, bool) {
	parent := filepath.Clean(filepath.Dir(absPath))
	best := WorkspaceRule{}
	bestIdx, bestLen := -1, -1
	for i, r := range c.Rules {
		dir := filepath.Clean(r.Dir)
		if dir == "" {
			continue
		}
		if parent == dir || strings.HasPrefix(parent, dir+string(filepath.Separator)) {
			if len(dir) > bestLen {
				best, bestIdx, bestLen = r, i, len(dir)
			}
		}
	}
	if bestIdx < 0 {
		return WorkspaceRule{}, -1, false
	}
	return best, bestIdx, true
}

// DecisionForPath returns the remembered decision for a write to absPath.
func (c WorkspaceRulesConfig) DecisionForPath(absPath string) (string, bool) {
	rule, _, ok := c.MatchRule(absPath)
	if !ok {
		return "", false
	}
	return rule.Decision, true
}

// Remember records (replacing any rule for the same directory) a persisted
// allow/deny decision granted from workspace via source, and saves.
func (c *WorkspaceRulesConfig) Remember(workspace, dir, decision, source string) error {
	now := nowRFC3339()
	entry := WorkspaceRule{
		Workspace: workspace,
		Dir:       filepath.Clean(dir),
		Decision:  decision,
		Source:    source,
		CreatedAt: now,
		UpdatedAt: now,
	}
	found := false
	for i, r := range c.Rules {
		if filepath.Clean(r.Dir) == entry.Dir {
			c.Rules[i] = entry
			found = true
		}
	}
	if !found {
		c.Rules = append(c.Rules, entry)
	}
	return SaveWorkspaceRules(*c)
}

// RecordHit increments the use counter for the rule on dir, stamps
// LastUsedAt/LastPath, and saves (best-effort audit bookkeeping).
func (c *WorkspaceRulesConfig) RecordHit(dir, absPath string) error {
	dir = filepath.Clean(dir)
	for i, r := range c.Rules {
		if filepath.Clean(r.Dir) == dir {
			c.Rules[i].Hits++
			c.Rules[i].LastUsedAt = nowRFC3339()
			c.Rules[i].LastPath = absPath
			return SaveWorkspaceRules(*c)
		}
	}
	return nil
}

// SaveWorkspaceRule loads the config, remembers workspace/dir/decision/
// source, and saves.
func SaveWorkspaceRule(workspace, dir, decision, source string) error {
	cfg, _ := LoadWorkspaceRules()
	return cfg.Remember(workspace, dir, decision, source)
}
