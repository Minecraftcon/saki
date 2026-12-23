package skills

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Skill describes a discovered SKILL.md entry.
type Skill struct {
	Name        string
	Description string
	Path        string
	Scope       string // "workspace" or "global"
}

// InstructionFile represents a discovered AGENTS.md or CLAUDE.md file.
type InstructionFile struct {
	Path    string
	RelPath string
	Content string
}

// DiscoverAncestorInstructions walks from filepath.Dir(filePath) up to
// targetRoot (inclusive) and returns any non-empty AGENTS.md and CLAUDE.md
// files ordered from ancestor (closest to root) down to the file's directory.
func DiscoverAncestorInstructions(targetRoot, filePath string) []InstructionFile {
	absRoot, err := filepath.Abs(targetRoot)
	if err != nil {
		return nil
	}
	absFile, err := filepath.Abs(filePath)
	if err != nil {
		return nil
	}
	dir := filepath.Dir(absFile)
	if dir != absRoot && !strings.HasPrefix(dir, absRoot+string(filepath.Separator)) {
		return nil
	}

	var dirs []string
	cur := dir
	for {
		dirs = append(dirs, cur)
		if cur == absRoot {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}

	var out []InstructionFile
	// Reverse so root-level ancestors come before deeper subdirectories.
	for i := len(dirs) - 1; i >= 0; i-- {
		d := dirs[i]
		for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
			p := filepath.Join(d, name)
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			content := strings.TrimSpace(string(data))
			if content == "" {
				continue
			}
			rel, rerr := filepath.Rel(absRoot, p)
			if rerr != nil {
				rel = p
			}
			out = append(out, InstructionFile{
				Path:    p,
				RelPath: rel,
				Content: content,
			})
		}
	}
	return out
}

// Bundle holds all instructions and skills discovered for a target directory.
type Bundle struct {
	Instructions []string // contents of AGENTS.md files (global, then workspace)
	Skills       []Skill
}

// Load discovers AGENTS.md and SKILL.md files from:
//   - ~/.agents/AGENTS.md and <target>/AGENTS.md
//   - ~/.agents/skills/*/SKILL.md (global)
//   - <target>/.agents/skills/*/SKILL.md (workspace, overrides global by name)
func Load(targetDir string) Bundle {
	var b Bundle
	home, _ := os.UserHomeDir()

	// AGENTS.md files (global first, workspace second so workspace takes precedence).
	if home != "" {
		if data, err := os.ReadFile(filepath.Join(home, ".agents", "AGENTS.md")); err == nil {
			if s := strings.TrimSpace(string(data)); s != "" {
				b.Instructions = append(b.Instructions, s)
			}
		}
	}
	if targetDir != "" {
		if data, err := os.ReadFile(filepath.Join(targetDir, "AGENTS.md")); err == nil {
			if s := strings.TrimSpace(string(data)); s != "" {
				b.Instructions = append(b.Instructions, s)
			}
		}
	}

	byName := map[string]Skill{}
	if home != "" {
		for _, sk := range scanSkillsDir(filepath.Join(home, ".agents", "skills"), "global") {
			byName[sk.Name] = sk
		}
	}
	if targetDir != "" {
		for _, sk := range scanSkillsDir(filepath.Join(targetDir, ".agents", "skills"), "workspace") {
			byName[sk.Name] = sk
		}
	}

	for _, sk := range byName {
		b.Skills = append(b.Skills, sk)
	}
	sort.Slice(b.Skills, func(i, j int) bool { return b.Skills[i].Name < b.Skills[j].Name })
	return b
}

// FormatPromptContext renders the discovered AGENTS.md instructions and skill
// index as a compact system-prompt appendix.
func (b Bundle) FormatPromptContext() string {
	if len(b.Instructions) == 0 && len(b.Skills) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, instr := range b.Instructions {
		sb.WriteString("\n\n# Project Instructions (AGENTS.md)\n")
		sb.WriteString(instr)
	}
	if len(b.Skills) > 0 {
		sb.WriteString("\n\n# Available Skills\n")
		sb.WriteString("Use read_file on a skill's SKILL.md path when relevant to the task:\n")
		for _, sk := range b.Skills {
			if sk.Description != "" {
				sb.WriteString("- " + sk.Name + " (" + sk.Scope + "): " + sk.Description + " — " + sk.Path + "\n")
			} else {
				sb.WriteString("- " + sk.Name + " (" + sk.Scope + "): " + sk.Path + "\n")
			}
		}
	}
	return sb.String()
}

func scanSkillsDir(dir, scope string) []Skill {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Skill
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		path := filepath.Join(dir, e.Name(), "SKILL.md")
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		name, desc := parseFrontmatter(string(data))
		if name == "" {
			name = e.Name()
		}
		out = append(out, Skill{
			Name:        name,
			Description: desc,
			Path:        path,
			Scope:       scope,
		})
	}
	return out
}

func parseFrontmatter(content string) (name, description string) {
	if !strings.HasPrefix(content, "---") {
		return "", ""
	}
	rest := content[3:]
	rest = strings.TrimPrefix(rest, "\r")
	if !strings.HasPrefix(rest, "\n") {
		return "", ""
	}
	rest = rest[1:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return "", ""
	}
	for _, line := range strings.Split(rest[:end], "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch k {
		case "name":
			name = v
		case "description":
			description = v
		}
	}
	return name, description
}
