package components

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

// ExternalModule represents an executable module loaded from ~/.config/saki/modules/.
type ExternalModule struct {
	ModName  string        `json:"name"`
	ModItems []SettingItem `json:"settings"`
}

func (e ExternalModule) Name() string            { return e.ModName }
func (e ExternalModule) Settings() []SettingItem { return e.ModItems }

var externalOnce sync.Once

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
			var mod ExternalModule
			if json.Unmarshal(out, &mod) == nil && mod.ModName != "" {
				RegisterModule(mod)
			}
		}
	})
}
