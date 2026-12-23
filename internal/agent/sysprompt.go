package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"saki/internal/config"
	"saki/internal/skills"
)

// BuildRuntimeSystemPrompt dynamically assembles the system prompt for a turn:
//  1. Base prompt (sysprompt.json Base when set, else defaultBase) + Extra
//  2. Freshly discovered global/workspace AGENTS.md & skills (when agent.load_skills is enabled)
//  3. Dynamic runtime context block (date, workspace, provider, model)
func BuildRuntimeSystemPrompt(defaultBase, targetDir, provider, model string) string {
	sysPrompt := defaultBase
	if sp, err := config.LoadSysPromptConfig(); err == nil {
		if strings.TrimSpace(sp.Base) != "" {
			sysPrompt = sp.Base
		}
		if strings.TrimSpace(sp.Extra) != "" {
			sysPrompt += "\n\n" + sp.Extra
		}
	}
	if config.SettingBool(config.LoadSettingsValues(), "agent.load_skills", true) {
		if ctxExtra := skills.Load(targetDir).FormatPromptContext(); ctxExtra != "" {
			sysPrompt += ctxExtra
		}
	}
	var env strings.Builder
	env.WriteString("\n\n<environment>")
	env.WriteString("\n  date: " + time.Now().Format("2006-01-02"))
	if targetDir != "" {
		env.WriteString("\n  workspace: " + targetDir)
	}
	if provider != "" {
		env.WriteString("\n  provider: " + provider)
	}
	if model != "" {
		env.WriteString("\n  model: " + model)
	}
	env.WriteString("\n</environment>")
	return sysPrompt + env.String()
}

func preseenInstructionPaths(targetDir string, sessSeen map[string]bool) []string {
	var paths []string
	for p, ok := range sessSeen {
		if ok {
			paths = append(paths, p)
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		paths = append(paths, filepath.Join(home, ".agents", "AGENTS.md"))
	}
	if targetDir != "" {
		paths = append(paths, filepath.Join(targetDir, "AGENTS.md"))
	}
	return paths
}

func fmtEnvNote(key, val string) string {
	return fmt.Sprintf("\n  %s: %s", key, val)
}
