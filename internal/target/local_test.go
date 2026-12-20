package target

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testLocalWithSession(t *testing.T) (*LocalTarget, context.Context, string) {
	t.Helper()
	root := t.TempDir()
	lt, err := NewLocalTarget(root)
	if err != nil {
		t.Fatal(err)
	}
	sessDir := filepath.Join(t.TempDir(), "sess")
	ctx := WithTaskDir(context.Background(), filepath.Join(sessDir, "tasks"))
	ctx = WithScratchDir(ctx, filepath.Join(sessDir, "scratch"))
	return lt, ctx, sessDir
}

func savedOutputs(t *testing.T, sessDir string) []os.DirEntry {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(sessDir, "output"))
	if err != nil {
		t.Fatalf("output folder: %v", err)
	}
	return entries
}

func TestCapCommandOutputUnderLimitUnchanged(t *testing.T) {
	lt, ctx, sessDir := testLocalWithSession(t)
	out := strings.Repeat("hello\n", 100)
	if got := lt.capCommandOutput(ctx, out); got != out {
		t.Errorf("under-limit output changed")
	}
	if _, err := os.Stat(filepath.Join(sessDir, "output")); !os.IsNotExist(err) {
		t.Errorf("output folder should not be created under the cap (stat err=%v)", err)
	}
}

func TestCapCommandOutputOverLimitSavesFull(t *testing.T) {
	lt, ctx, sessDir := testLocalWithSession(t)
	full := strings.Repeat("a", 30000) + "\n" + strings.Repeat("b", 30000) // 60001 bytes
	got := lt.capCommandOutput(ctx, full)

	if len(got) > maxCommandOutputBytes+512 {
		t.Errorf("capped result too long: %d bytes (cap %d)", len(got), maxCommandOutputBytes)
	}
	if !strings.Contains(got, "(truncated: showing first ") || !strings.Contains(got, "of 60001 bytes") {
		t.Errorf("truncation marker missing:\n%.200s", got)
	}
	if !strings.Contains(got, "; full output saved to "+filepath.Join(sessDir, "output")) {
		t.Errorf("saved-path hint missing or wrong:\n%.300s", got)
	}
	if !strings.HasPrefix(got, "aaaa") || !strings.HasSuffix(strings.TrimSpace(got), "bbbb") {
		t.Errorf("head/tail not preserved")
	}

	entries := savedOutputs(t, sessDir)
	if len(entries) != 1 {
		t.Fatalf("want exactly 1 saved output, got %d", len(entries))
	}
	data, err := os.ReadFile(filepath.Join(sessDir, "output", entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != full {
		t.Errorf("saved file (%d bytes) != full output (%d bytes)", len(data), len(full))
	}
}

func TestExecuteRunCommandCapsAt42KB(t *testing.T) {
	lt, ctx, sessDir := testLocalWithSession(t)
	args, _ := json.Marshal(map[string]any{
		"command": "head -c 100000 /dev/zero | tr '\\0' 'x'",
	})
	out, err := lt.Execute(ctx, "run_command", args)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) > maxCommandOutputBytes+1024 {
		t.Errorf("run_command result too long: %d bytes", len(out))
	}
	if !strings.Contains(out, "(truncated:") || !strings.Contains(out, "full output saved to ") {
		t.Errorf("missing truncation hint:\n%.300s", out)
	}
	entries := savedOutputs(t, sessDir)
	if len(entries) != 1 {
		t.Fatalf("want 1 saved output file, got %d", len(entries))
	}
	fi, err := os.Stat(filepath.Join(sessDir, "output", entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() < 100000 {
		t.Errorf("saved output size = %d, want >= 100000 (full stream)", fi.Size())
	}
	// The hinted path in the result must be the file we saved.
	if !strings.Contains(out, filepath.Join(sessDir, "output", entries[0].Name())) {
		t.Errorf("hint path does not match saved file:\n%s", out[:min(400, len(out))])
	}
}
