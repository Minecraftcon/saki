package target

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadFileDiscoversAndDeduplicatesAncestorInstructions(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "pkg", "deep")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("root claude rule"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pkg", "AGENTS.md"), []byte("pkg agents rule"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "CLAUDE.md"), []byte("deep claude rule"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "main.go"), []byte("package deep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "other.go"), []byte("package deep\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	lt, err := NewLocalTarget(root)
	if err != nil {
		t.Fatal(err)
	}
	tracker := NewInstructionTracker(filepath.Join(root, "AGENTS.md"))
	ctx := WithInstructionTracker(context.Background(), tracker)

	args1, _ := json.Marshal(map[string]any{"path": "pkg/deep/main.go"})
	res1, err := lt.Execute(ctx, "read_file", args1)
	if err != nil {
		t.Fatalf("read_file #1: %v", err)
	}
	for _, want := range []string{"root claude rule", "pkg agents rule", "deep claude rule"} {
		if !strings.Contains(res1, want) {
			t.Errorf("read_file #1 missing %q in:\n%s", want, res1)
		}
	}

	// Second read in same directory must not duplicate already-seen instructions.
	args2, _ := json.Marshal(map[string]any{"path": "pkg/deep/other.go"})
	res2, err := lt.Execute(ctx, "read_file", args2)
	if err != nil {
		t.Fatalf("read_file #2: %v", err)
	}
	if strings.Contains(res2, `<system type="instruction"`) {
		t.Errorf("read_file #2 should deduplicate seen instructions, got:\n%s", res2)
	}
}
