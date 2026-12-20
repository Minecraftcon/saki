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

func TestWriteOutsideDeniedWithoutApprover(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	lt, _, _ := testLocalWithSession(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	args, _ := json.Marshal(map[string]any{"path": outside, "content": "hi"})
	if _, err := lt.Execute(context.Background(), "write_file", args); err == nil {
		t.Fatal("outside write without approver/rule should be denied")
	} else if !strings.Contains(err.Error(), "denied by human-in-the-loop") {
		t.Errorf("unexpected error: %v", err)
	}
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Error("denied write must not create the file")
	}
}

func TestWriteOutsideApproverOnceAndPersistedRules(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	lt, _, _ := testLocalWithSession(t)
	outDir := t.TempDir()

	calls := 0
	lt.SetOutsideWriteApprover(func(_ context.Context, _ string) OutsideWriteDecision {
		calls++
		if calls == 1 {
			return AllowOutsideAlways // first ask: remember this directory
		}
		return DenyOutsideOnce
	})

	write := func(name string) error {
		args, _ := json.Marshal(map[string]any{"path": filepath.Join(outDir, "proj", name), "content": "x"})
		_, err := lt.Execute(context.Background(), "write_file", args)
		return err
	}

	// First write: approver allows always -> file written + rule persisted.
	if err := write("a.txt"); err != nil {
		t.Fatalf("first outside write: %v", err)
	}
	if calls != 1 {
		t.Fatalf("approver calls = %d, want 1", calls)
	}
	// Second write in same dir: persisted allow rule, approver NOT consulted.
	if err := write("b.txt"); err != nil {
		t.Fatalf("second outside write (rule): %v", err)
	}
	if calls != 1 {
		t.Errorf("approver consulted despite persisted rule (calls=%d)", calls)
	}
	for _, n := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(outDir, "proj", n)); err != nil {
			t.Errorf("expected %s written: %v", n, err)
		}
	}

	// Persisted deny: flip the rule for a new dir via approver, then the
	// approver must not be consulted again.
	lt.SetOutsideWriteApprover(func(_ context.Context, _ string) OutsideWriteDecision {
		calls++
		return DenyOutsideAlways
	})
	denyDir := filepath.Join(t.TempDir(), "nope")
	args, _ := json.Marshal(map[string]any{"path": filepath.Join(denyDir, "c.txt"), "content": "x"})
	if _, err := lt.Execute(context.Background(), "write_file", args); err == nil {
		t.Fatal("should be denied by approver")
	}
	callsAfterDeny := calls
	if _, err := lt.Execute(context.Background(), "write_file", args); err == nil {
		t.Fatal("should be denied by persisted rule")
	}
	if calls != callsAfterDeny {
		t.Error("approver consulted despite persisted deny rule")
	}
	if _, err := os.Stat(filepath.Join(denyDir, "c.txt")); !os.IsNotExist(err) {
		t.Error("denied (persisted) write must not create the file")
	}
}

func TestWriteInsideUnaffectedByApprover(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	lt, _, _ := testLocalWithSession(t)
	called := false
	lt.SetOutsideWriteApprover(func(_ context.Context, _ string) OutsideWriteDecision {
		called = true
		return DenyOutsideOnce
	})
	args, _ := json.Marshal(map[string]any{"path": "inside.txt", "content": "hi"})
	out, err := lt.Execute(context.Background(), "write_file", args)
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Error("approver consulted for inside-root write")
	}
	if !strings.Contains(out, "wrote") {
		t.Errorf("unexpected result: %s", out)
	}
	if _, err := os.Stat(filepath.Join(lt.root, "inside.txt")); err != nil {
		t.Error(err)
	}
	// Reads stay root-scoped even with an approver installed.
	args, _ = json.Marshal(map[string]any{"path": filepath.Join(t.TempDir(), "x.txt")})
	if _, err := lt.Execute(context.Background(), "read_file", args); err == nil {
		t.Error("read_file outside root should still be rejected")
	}
}

func TestUnsafeAllowsReadWriteEverywhere(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	lt, _, _ := testLocalWithSession(t)
	lt.SetUnsafe(true)
	if !lt.Unsafe() {
		t.Fatal("Unsafe() = false after SetUnsafe(true)")
	}

	// Approver that would deny must be bypassed entirely.
	called := false
	lt.SetOutsideWriteApprover(func(_ context.Context, _ string) OutsideWriteDecision {
		called = true
		return DenyOutsideOnce
	})

	outDir := t.TempDir()
	outside := filepath.Join(outDir, "file.txt")
	args, _ := json.Marshal(map[string]any{"path": outside, "content": "unsafe-write"})
	if _, err := lt.Execute(context.Background(), "write_file", args); err != nil {
		t.Fatalf("unsafe outside write: %v", err)
	}
	if called {
		t.Error("approver consulted in unsafe mode")
	}
	if data, _ := os.ReadFile(outside); string(data) != "unsafe-write" {
		t.Errorf("outside file content = %q", data)
	}

	// Reads outside the root also allowed in unsafe mode.
	args, _ = json.Marshal(map[string]any{"path": outside})
	out, err := lt.Execute(context.Background(), "read_file", args)
	if err != nil || out != "unsafe-write" {
		t.Errorf("unsafe outside read = %q, %v", out, err)
	}

	// Relative escape (../) allowed too.
	args, _ = json.Marshal(map[string]any{"path": filepath.Join("..", "unsafe-escape.txt"), "content": "esc"})
	if _, err := lt.Execute(context.Background(), "write_file", args); err != nil {
		t.Fatalf("unsafe ../ write: %v", err)
	}
	escaped := filepath.Join(filepath.Dir(lt.root), "unsafe-escape.txt")
	defer os.Remove(escaped)
	if _, err := os.Stat(escaped); err != nil {
		t.Errorf("../ write landed at %s: %v", escaped, err)
	}

	// No persisted rules are consulted or written in unsafe mode.
	cfgDir, _ := configDirForTest()
	if _, err := os.Stat(filepath.Join(cfgDir, "workspace_rules.json")); !os.IsNotExist(err) {
		t.Error("unsafe mode should not persist workspace rules")
	}
}

func configDirForTest() (string, error) {
	// Mirror config.Dir() resolution (UserConfigDir honors XDG_CONFIG_HOME).
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "saki"), nil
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
