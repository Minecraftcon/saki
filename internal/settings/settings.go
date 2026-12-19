package settings

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"saki/internal/config"
)

// Kind defines the input type for a setting.
type Kind string

const (
	Bool   Kind = "bool"
	String Kind = "string"
	Select Kind = "select"
)

// Item describes a single configurable setting exposed by a module.
type Item struct {
	Key      string   `json:"Key"`
	Label    string   `json:"Label"`
	Category string   `json:"Category"`
	Kind     Kind     `json:"Kind"`
	Options  []string `json:"Options,omitempty"`
	Default  any      `json:"Default,omitempty"`
}

// Module is implemented by any core or UI module that exposes settings.
type Module interface {
	Name() string
	Settings() []Item
}

var (
	regMu             sync.RWMutex
	registeredModules []Module
	externalOnce      sync.Once
)

// RegisterModule registers a module so its settings are exposed to all UIs and HTTP.
func RegisterModule(m Module) {
	regMu.Lock()
	defer regMu.Unlock()
	registeredModules = append(registeredModules, m)
}

// Registry holds settings registered by modules, grouped by category.
type Registry struct {
	items []Item
	order []string
	seen  map[string]bool
}

// NewRegistry collects settings from all registered built-in and external modules.
func NewRegistry() *Registry {
	LoadExternalModules()
	r := &Registry{seen: make(map[string]bool)}
	regMu.RLock()
	mods := append([]Module(nil), registeredModules...)
	regMu.RUnlock()
	for _, m := range mods {
		r.Register(m.Settings()...)
	}
	return r
}

// Register adds settings under their declared categories (including custom categories).
func (r *Registry) Register(items ...Item) {
	for _, it := range items {
		if it.Category == "" {
			it.Category = "General"
		}
		if !r.seen[it.Category] {
			r.seen[it.Category] = true
			r.order = append(r.order, it.Category)
		}
		r.items = append(r.items, it)
	}
}

// Categories returns all registered categories in registration order.
func (r *Registry) Categories() []string {
	out := make([]string, len(r.order))
	copy(out, r.order)
	return out
}

// ByCategory returns all settings belonging to a category.
func (r *Registry) ByCategory(cat string) []Item {
	var out []Item
	for _, it := range r.items {
		if it.Category == cat {
			out = append(out, it)
		}
	}
	return out
}

// Load reads ~/.config/saki/settings.json.
func Load() map[string]any {
	dir, err := config.Dir()
	if err != nil {
		return map[string]any{}
	}
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

// Save writes ~/.config/saki/settings.json.
func Save(vals map[string]any) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(vals, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "settings.json"), append(b, '\n'), 0o644)
}

type externalModule struct {
	ModName  string `json:"name"`
	ModItems []Item `json:"settings"`
}

func (e externalModule) Name() string     { return e.ModName }
func (e externalModule) Settings() []Item { return e.ModItems }

// LoadExternalModules discovers executables in ~/.config/saki/modules/ and registers them.
func LoadExternalModules() {
	externalOnce.Do(func() {
		dir, err := config.Dir()
		if err != nil {
			return
		}
		modDir := filepath.Join(dir, "modules")
		entries, err := os.ReadDir(modDir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			info, err := e.Info()
			if err != nil || info.Mode()&0o111 == 0 {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			out, err := exec.CommandContext(ctx, filepath.Join(modDir, e.Name()), "--manifest").Output()
			cancel()
			if err != nil {
				continue
			}
			var mod externalModule
			if json.Unmarshal(out, &mod) == nil && mod.ModName != "" {
				RegisterModule(mod)
			}
		}
	})
}
