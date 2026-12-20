package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadWorkspaceAgentsAndSkills(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("Be concise."), 0o644); err != nil {
		t.Fatal(err)
	}
	skDir := filepath.Join(dir, ".agents", "skills", "demo")
	if err := os.MkdirAll(skDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skillMD := "---\nname: demo-skill\ndescription: A demo skill\n---\n# Demo\n"
	if err := os.WriteFile(filepath.Join(skDir, "SKILL.md"), []byte(skillMD), 0o644); err != nil {
		t.Fatal(err)
	}

	b := Load(dir)
	ctx := b.FormatPromptContext()
	if !strings.Contains(ctx, "Be concise.") {
		t.Fatalf("missing AGENTS.md content in: %s", ctx)
	}
	if !strings.Contains(ctx, "demo-skill (workspace): A demo skill") {
		t.Fatalf("missing skill entry in: %s", ctx)
	}
}
