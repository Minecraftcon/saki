package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildRuntimeSystemPromptReReadsAgentsMD(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ws := t.TempDir()

	p1 := BuildRuntimeSystemPrompt("BASE", ws, "openai", "gpt-a")
	if !strings.Contains(p1, "BASE") || !strings.Contains(p1, "model: gpt-a") || !strings.Contains(p1, "provider: openai") {
		t.Fatalf("unexpected initial prompt: %s", p1)
	}

	// Edit AGENTS.md and switch model; next assembly must pick up both live.
	if err := os.WriteFile(filepath.Join(ws, "AGENTS.md"), []byte("ALWAYS USE X"), 0o644); err != nil {
		t.Fatal(err)
	}
	p2 := BuildRuntimeSystemPrompt("BASE", ws, "nim", "gpt-b")
	if !strings.Contains(p2, "ALWAYS USE X") || !strings.Contains(p2, "model: gpt-b") || !strings.Contains(p2, "provider: nim") {
		t.Fatalf("expected updated AGENTS.md and model in prompt: %s", p2)
	}
}
