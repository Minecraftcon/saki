package target

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"saki/internal/llm"
)

type ctxKey string

const scratchDirKey ctxKey = "saki_scratch_dir"

// WithScratchDir attaches a session scratch directory to ctx.
func WithScratchDir(ctx context.Context, dir string) context.Context {
	return context.WithValue(ctx, scratchDirKey, dir)
}

// ScratchDirFromContext returns the session scratch directory from ctx, if any.
func ScratchDirFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(scratchDirKey).(string); ok {
		return v
	}
	return ""
}

// LocalTarget exposes filesystem and shell tools scoped to a root directory.
type LocalTarget struct {
	root string
}

// NewLocalTarget creates a LocalTarget rooted at the given path.
func NewLocalTarget(root string) (*LocalTarget, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return &LocalTarget{root: abs}, nil
}

func (l *LocalTarget) Name() string { return l.root }
func (l *LocalTarget) Kind() string { return "local" }

func (l *LocalTarget) Tools() []llm.ToolDef {
	return []llm.ToolDef{
		{
			Name:        "read_file",
			Description: "Read the contents of a file relative to the target root. Optionally specify 1-based start_line and end_line.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"start_line":{"type":"integer"},"end_line":{"type":"integer"}},"required":["path"]}`),
		},
		{
			Name:        "write_file",
			Description: "Write content to a file relative to the target root.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"]}`),
		},
		{
			Name:        "multi_replace_in_file",
			Description: "Apply one or more exact-text replacements (preserving whitespace) to a file relative to the target root. Fails atomically if any target is not found.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"replacements":{"type":"array","items":{"type":"object","properties":{"target":{"type":"string"},"replacement":{"type":"string"}},"required":["target","replacement"]}}},"required":["path","replacements"]}`),
		},
		{
			Name:        "list_dir",
			Description: "List files and directories at a path relative to the target root.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
		},
		{
			Name:        "run_command",
			Description: "Run a shell command in the target root directory.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"command":{"type":"string"}},"required":["command"]}`),
		},
	}
}

func (l *LocalTarget) resolve(rel string) (string, error) {
	if rel == "" {
		rel = "."
	}
	joined := filepath.Join(l.root, rel)
	abs, err := filepath.Abs(joined)
	if err != nil {
		return "", err
	}
	if abs != l.root && !strings.HasPrefix(abs, l.root+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes target root: %s", rel)
	}
	return abs, nil
}

func (l *LocalTarget) Execute(ctx context.Context, toolName string, args json.RawMessage) (string, error) {
	switch toolName {
	case "read_file":
		var p struct {
			Path      string `json:"path"`
			StartLine int    `json:"start_line"`
			EndLine   int    `json:"end_line"`
		}
		if err := json.Unmarshal(args, &p); err != nil {
			return "", err
		}
		full, err := l.resolve(p.Path)
		if err != nil {
			return "", err
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return "", err
		}
		probe := data
		if len(probe) > 512 {
			probe = probe[:512]
		}
		if bytes.IndexByte(probe, 0) >= 0 {
			info := describeFile(full, probe)
			return fmt.Sprintf("non-text file (%d bytes): %s", len(data), info), nil
		}
		if p.StartLine > 0 || p.EndLine > 0 {
			lines := strings.Split(string(data), "\n")
			start := p.StartLine
			if start < 1 {
				start = 1
			}
			end := p.EndLine
			if end < 1 || end > len(lines) {
				end = len(lines)
			}
			if start > len(lines) {
				return "", nil
			}
			return strings.Join(lines[start-1:end], "\n"), nil
		}
		const maxReadBytes = 64 * 1024
		if len(data) > maxReadBytes {
			return string(data[:maxReadBytes]) + fmt.Sprintf("\n... (truncated, %d total bytes)", len(data)), nil
		}
		return string(data), nil

	case "write_file":
		var p struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal(args, &p); err != nil {
			return "", err
		}
		full, err := l.resolve(p.Path)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(full, []byte(p.Content), 0o644); err != nil {
			return "", err
		}
		return fmt.Sprintf("wrote %d bytes to %s", len(p.Content), p.Path), nil

	case "multi_replace_in_file":
		var p struct {
			Path         string `json:"path"`
			Replacements []struct {
				Target      string `json:"target"`
				Replacement string `json:"replacement"`
			} `json:"replacements"`
		}
		if err := json.Unmarshal(args, &p); err != nil {
			return "", err
		}
		if len(p.Replacements) == 0 {
			return "", fmt.Errorf("no replacements provided")
		}
		full, err := l.resolve(p.Path)
		if err != nil {
			return "", err
		}
		raw, err := os.ReadFile(full)
		if err != nil {
			return "", err
		}
		content := string(raw)
		var missing []int
		for i, rep := range p.Replacements {
			if rep.Target == "" || !strings.Contains(content, rep.Target) {
				missing = append(missing, i+1)
			}
		}
		if len(missing) > 0 {
			return "", fmt.Errorf("replacement target(s) not found (no edits applied): %v", missing)
		}
		total := 0
		var diffBuf strings.Builder
		for i, rep := range p.Replacements {
			if i > 0 {
				diffBuf.WriteString("···\n")
			}
			count := strings.Count(content, rep.Target)
			diffBuf.WriteString(buildContextDiff(content, rep.Target, rep.Replacement, 2))
			content = strings.ReplaceAll(content, rep.Target, rep.Replacement)
			total += count
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return "", err
		}
		out := fmt.Sprintf("applied %d replacement(s) in %s", total, p.Path)
		if d := strings.TrimSpace(diffBuf.String()); d != "" {
			out += "\n---diff---\n" + d
		}
		return out, nil

	case "list_dir":
		var p struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(args, &p)
		full, err := l.resolve(p.Path)
		if err != nil {
			return "", err
		}
		entries, err := os.ReadDir(full)
		if err != nil {
			return "", err
		}
		var names []string
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() {
				name += "/"
			}
			names = append(names, name)
		}
		return strings.Join(names, "\n"), nil

	case "run_command":
		var p struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal(args, &p); err != nil {
			return "", err
		}
		cmdCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(cmdCtx, "bash", "-c", p.Command)
		cmd.Dir = l.root
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error {
			if cmd.Process != nil {
				return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
			return nil
		}
		cmd.WaitDelay = 2 * time.Second
		if scratch := ScratchDirFromContext(ctx); scratch != "" {
			cmd.Env = append(os.Environ(), "SCRATCH="+scratch)
		}
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		err := cmd.Run()
		if err != nil {
			return out.String() + "\nerror: " + err.Error(), nil
		}
		return out.String(), nil

	default:
		return "", fmt.Errorf("unknown local tool: %s", toolName)
	}
}

func buildContextDiff(content, target, replacement string, ctxLines int) string {
	idx := strings.Index(content, target)
	if idx < 0 {
		return ""
	}
	beforeAll := strings.Split(content[:idx], "\n")
	afterAll := strings.Split(content[idx+len(target):], "\n")
	targetLine := len(beforeAll) // 1-based line number of match start

	var sb strings.Builder
	start := len(beforeAll) - ctxLines - 1
	if start < 0 {
		start = 0
	}
	for i := start; i < len(beforeAll)-1; i++ {
		fmt.Fprintf(&sb, "  %4d: %s\n", i+1, beforeAll[i])
	}
	targetLines := strings.Split(target, "\n")
	for i, line := range targetLines {
		fmt.Fprintf(&sb, "- %4d: %s\n", targetLine+i, line)
	}
	replLines := strings.Split(replacement, "\n")
	for i, line := range replLines {
		fmt.Fprintf(&sb, "+ %4d: %s\n", targetLine+i, line)
	}
	end := ctxLines + 1
	if end > len(afterAll) {
		end = len(afterAll)
	}
	afterLine := targetLine + len(targetLines)
	for i := 1; i < end; i++ {
		fmt.Fprintf(&sb, "  %4d: %s\n", afterLine+i-1, afterAll[i])
	}
	return sb.String()
}

func describeFile(path string, probe []byte) string {
	if out, err := exec.Command("file", "-b", path).Output(); err == nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			return s
		}
	}
	return fmt.Sprintf("binary (%d byte header)", len(probe))
}
