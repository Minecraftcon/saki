package target

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/creack/pty"

	"saki/internal/config"
	"saki/internal/llm"
	"saki/internal/skills"
)

// defaultTimeoutSeconds is the foreground window for run_command when the
// model omits timeout_seconds: tools.default_timeout_s from settings.json
// (default 5), clamped to 1..30. When agent.auto_background is false the
// full 30s blocking cap is used instead of backgrounding early.
func defaultTimeoutSeconds() int {
	vals := config.LoadSettingsValues()
	if !config.SettingBool(vals, "agent.auto_background", true) {
		return 30
	}
	sec := config.SettingInt(vals, "tools.default_timeout_s", 5)
	if sec < 1 {
		sec = 1
	}
	if sec > 30 {
		sec = 30
	}
	return sec
}

type ctxKey string

const (
	scratchDirKey         ctxKey = "saki_scratch_dir"
	cmdOutputKey          ctxKey = "saki_cmd_output"
	multimodalKey         ctxKey = "saki_multimodal"
	instructionTrackerKey ctxKey = "saki_instruction_tracker"
)

// InstructionTracker deduplicates dynamically discovered instruction files
// (AGENTS.md / CLAUDE.md) across tool calls within a single session.
type InstructionTracker struct {
	mu   sync.Mutex
	seen map[string]bool
}

// NewInstructionTracker initializes a tracker pre-seeded with already-loaded paths.
func NewInstructionTracker(preseen ...string) *InstructionTracker {
	m := make(map[string]bool, len(preseen))
	for _, p := range preseen {
		if p != "" {
			if abs, err := filepath.Abs(p); err == nil {
				m[abs] = true
			} else {
				m[p] = true
			}
		}
	}
	return &InstructionTracker{seen: m}
}

// MarkIfNew records path as seen and returns true if it had not been seen before.
func (t *InstructionTracker) MarkIfNew(path string) bool {
	if t == nil || path == "" {
		return false
	}
	key := path
	if abs, err := filepath.Abs(path); err == nil {
		key = abs
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.seen[key] {
		return false
	}
	t.seen[key] = true
	return true
}

// Snapshot returns a copy of all seen instruction paths.
func (t *InstructionTracker) Snapshot() map[string]bool {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[string]bool, len(t.seen))
	for k, v := range t.seen {
		out[k] = v
	}
	return out
}

// WithInstructionTracker attaches an InstructionTracker to ctx.
func WithInstructionTracker(ctx context.Context, tracker *InstructionTracker) context.Context {
	if tracker == nil {
		return ctx
	}
	return context.WithValue(ctx, instructionTrackerKey, tracker)
}

func instructionTrackerFromContext(ctx context.Context) *InstructionTracker {
	if ctx == nil {
		return nil
	}
	t, _ := ctx.Value(instructionTrackerKey).(*InstructionTracker)
	return t
}

// WithMultimodal enables image reading in read_file for vision-capable models.
func WithMultimodal(ctx context.Context, enabled bool) context.Context {
	return context.WithValue(ctx, multimodalKey, enabled)
}

func multimodalFromContext(ctx context.Context) bool {
	if v, ok := ctx.Value(multimodalKey).(bool); ok {
		return v
	}
	return false
}

// WithCommandOutput attaches a live output callback for run_command PTY streaming.
func WithCommandOutput(ctx context.Context, fn func(chunk string)) context.Context {
	return context.WithValue(ctx, cmdOutputKey, fn)
}

func commandOutputFromContext(ctx context.Context) func(string) {
	if v, ok := ctx.Value(cmdOutputKey).(func(string)); ok {
		return v
	}
	return nil
}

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

// maxCommandOutputBytes caps run_command output returned to the model.
// Output past this is truncated (head + tail kept) and the full text is
// saved to the session output folder, with the path in the result hint.
const maxCommandOutputBytes = 42 * 1024

// outputDirFromContext resolves where oversized command output is saved:
// an "output" folder beside the session's tasks/ (or scratch/) directory,
// falling back to $TMPDIR/saki-output outside a session.
func outputDirFromContext(ctx context.Context) string {
	if d := TaskDirFromContext(ctx); d != "" {
		return filepath.Join(filepath.Dir(d), "output")
	}
	if d := ScratchDirFromContext(ctx); d != "" {
		return filepath.Join(filepath.Dir(d), "output")
	}
	return filepath.Join(os.TempDir(), "saki-output")
}

// OutsideWriteDecision is the human-in-the-loop verdict for a write
// outside the workspace root.
type OutsideWriteDecision string

const (
	AllowOutsideOnce   OutsideWriteDecision = "allow_once"
	DenyOutsideOnce    OutsideWriteDecision = "deny_once"
	AllowOutsideAlways OutsideWriteDecision = "allow_always"
	DenyOutsideAlways  OutsideWriteDecision = "deny_always"
)

// OutsideWriteApprover asks a human (TUI quick-menu, or stdin in passive
// mode) whether a write to absPath may proceed. Returning an *Always
// decision persists the choice for the destination directory
// (~/.config/saki/workspace_rules.json) so future writes there skip the prompt.
type OutsideWriteApprover func(ctx context.Context, absPath string) OutsideWriteDecision

// LocalTarget exposes filesystem and shell tools scoped to a root directory.
type LocalTarget struct {
	root      string
	tasks     *TaskManager
	outputSeq atomic.Int64
	approver  OutsideWriteApprover
	// approverSource labels who granted persisted rules ("tui-quickmenu",
	// "stdin", …), recorded in workspace_rules.json for audit.
	approverSource string
	// unsafe (--unsafe / SAKI_UNSAFE) disables the workspace-root scoping
	// and the human-in-the-loop outside-write gate entirely: reads and
	// writes may target any path, no prompt, no rules consulted.
	unsafe bool
}

// Root returns the configured workspace root directory for this local target.
func (l *LocalTarget) Root() string { return l.root }

// SetOutsideWriteApprover installs the human-in-the-loop approver consulted
// for writes outside the workspace root (nil = deny outside writes).
func (l *LocalTarget) SetOutsideWriteApprover(fn OutsideWriteApprover) {
	l.approver = fn
}

// SetOutsideWriteSource labels persisted rule provenance (recorded in
// workspace_rules.json as "source").
func (l *LocalTarget) SetOutsideWriteSource(source string) {
	l.approverSource = source
}

// SetUnsafe enables unsafe mode: no workspace-root scoping for reads or
// writes, and no human-in-the-loop prompt/rules for outside writes.
func (l *LocalTarget) SetUnsafe(v bool) { l.unsafe = v }

// Unsafe reports whether unsafe mode is on.
func (l *LocalTarget) Unsafe() bool { return l.unsafe }

// saveFullOutput writes out to the session output folder and returns its path.
func (l *LocalTarget) saveFullOutput(ctx context.Context, out string) string {
	dir := outputDirFromContext(ctx)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	name := fmt.Sprintf("output-%d-%d.log", time.Now().UnixNano(), l.outputSeq.Add(1))
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
		return ""
	}
	return path
}

// capCommandOutput enforces maxCommandOutputBytes on run_command results:
// within the cap the output is returned unchanged; over it, the full text
// is saved to the session output folder and head+tail are returned with a
// marker naming the saved path.
func (l *LocalTarget) capCommandOutput(ctx context.Context, out string) string {
	if len(out) <= maxCommandOutputBytes {
		return out
	}
	saved := l.saveFullOutput(ctx, out)
	half := maxCommandOutputBytes / 2
	head, tail := out[:half], out[len(out)-half:]
	// Adjust to line boundaries where possible (avoid slicing mid-line).
	if i := strings.LastIndex(head, "\n"); i > half/2 {
		head = head[:i+1]
	}
	if i := strings.Index(tail, "\n"); i >= 0 && i < half/2 {
		tail = tail[i+1:]
	}
	where := "; could not save full output to a file"
	if saved != "" {
		where = fmt.Sprintf("; full output saved to %s", saved)
	}
	marker := fmt.Sprintf("\n... (truncated: showing first %d and last %d of %d bytes%s) ...\n", len(head), len(tail), len(out), where)
	return head + marker + tail
}

// NewLocalTarget creates a LocalTarget rooted at the given path.
func NewLocalTarget(root string) (*LocalTarget, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	return &LocalTarget{root: abs, tasks: NewTaskManager()}, nil
}

// Tasks returns the target's background PTY TaskManager.
func (l *LocalTarget) Tasks() *TaskManager { return l.tasks }

func (l *LocalTarget) Name() string { return l.root }
func (l *LocalTarget) Kind() string { return "local" }

func (l *LocalTarget) Tools() []llm.ToolDef {
	return []llm.ToolDef{
		{
			Name:        "read_file",
			Description: "Read the contents of a file (relative paths resolve from target root; absolute paths allowed). Optionally specify 1-based start_line and end_line.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"start_line":{"type":"integer"},"end_line":{"type":"integer"}},"required":["path"]}`),
		},
		{
			Name:        "write_file",
			Description: "Write content to a file (relative paths resolve from target root; absolute paths and paths outside the workspace are supported and trigger UI approval automatically — always call the tool rather than refusing).",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"]}`),
		},
		{
			Name:        "multi_replace_in_file",
			Description: "Apply one or more replacements to a file (relative paths resolve from target root; absolute paths and paths outside the workspace are supported and trigger UI approval automatically) using tiered matching (exact, line-trimmed, then indentation-flexible). Each replacement is applied independently: valid edits succeed while ambiguous or missing ones report precise errors (matching line numbers or closest match) without aborting the batch. Set replace_all: true to replace every occurrence of a target.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"replacements":{"type":"array","items":{"type":"object","properties":{"target":{"type":"string"},"replacement":{"type":"string"},"replace_all":{"type":"boolean"}},"required":["target","replacement"]}}},"required":["path","replacements"]}`),
		},
		{
			Name:        "list_dir",
			Description: "List files and directories at a path (relative paths resolve from target root; absolute paths allowed).",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
		},
		{
			Name:        "grep_search",
			Description: "Search file contents for a pattern (relative paths resolve from target root; absolute paths allowed). Uses ripgrep (rg) if available, otherwise falls back to system grep.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"path":{"type":"string"},"case_insensitive":{"type":"boolean"},"max_results":{"type":"integer"}},"required":["query"]}`),
		},
		{
			Name:        "run_command",
			Description: fmt.Sprintf("Run a shell command in a real PTY inside the target root directory. Omit timeout_seconds to auto-background after %ds (tools.default_timeout_s in settings, default 5s) and free the agent immediately (recommended for long-running commands). Explicit timeout_seconds blocks up to 30s (or up to 1800s when wait_for_output is true). Output is capped at 42 KB (head + tail shown); when exceeded, the full output is saved to the session output folder and its path is included in the result.", defaultTimeoutSeconds()),
			Parameters:  json.RawMessage(`{"type":"object","properties":{"command":{"type":"string"},"timeout_seconds":{"type":"integer"},"wait_for_output":{"type":"boolean"}},"required":["command"]}`),
		},
		{
			Name:        "manage_task",
			Description: fmt.Sprintf("Manage background PTY tasks started by run_command after the %ds foreground window. Full task output is saved to <session_dir>/tasks/<task_id>.log for later inspection with read_file or grep_search.", defaultTimeoutSeconds()),
			Parameters:  json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","enum":["list","status","send_input","kill"],"description":"Operation to perform."},"task_id":{"type":"string","description":"Task ID returned by run_command (e.g. \"t-1\"). Required for status, send_input, and kill."},"tail_lines":{"type":"integer","description":"Optional trailing log lines to return on status (default: 20, max: 200)."},"text":{"type":"string","description":"Literal text to write to the task PTY before any keys (used with send_input)."},"keys":{"type":"array","items":{"type":"string","enum":["enter","tab","esc","backspace","ctrl+c","ctrl+d","ctrl+z","up","down","left","right"]},"description":"Named keycodes sent in order after text (used with send_input)."}},"required":["action"]}`),
		},
	}
}

func (l *LocalTarget) resolve(rel string) (string, error) {
	return l.absPath(rel)
}

// absPath resolves rel (relative to the target root, or absolute) to a
// cleaned absolute path without any containment check.
func (l *LocalTarget) absPath(rel string) (string, error) {
	if rel == "" {
		rel = "."
	}
	if !filepath.IsAbs(rel) {
		rel = filepath.Join(l.root, rel)
	}
	return filepath.Abs(rel)
}

func (l *LocalTarget) insideRoot(abs string) bool {
	return abs == l.root || strings.HasPrefix(abs, l.root+string(filepath.Separator))
}

// decideOutsideWrite resolves an outside-workspace write: a persisted
// per-directory rule wins; otherwise the human approver is consulted, and
// an *Always verdict is persisted for the destination directory.
func (l *LocalTarget) decideOutsideWrite(ctx context.Context, abs string) OutsideWriteDecision {
	if rules, err := config.LoadWorkspaceRules(); err == nil {
		if rule, _, ok := rules.MatchRule(abs); ok {
			_ = rules.RecordHit(rule.Dir, abs) // audit: hits/last-used/last-path
			if rule.Decision == config.WorkspaceRuleAllow {
				return AllowOutsideOnce
			}
			return DenyOutsideOnce
		}
	}
	if l.approver == nil {
		return DenyOutsideOnce
	}
	source := l.approverSource
	if source == "" {
		source = "unknown"
	}
	dec := l.approver(ctx, abs)
	switch dec {
	case AllowOutsideAlways:
		_ = config.SaveWorkspaceRule(l.root, filepath.Dir(abs), config.WorkspaceRuleAllow, source)
	case DenyOutsideAlways:
		_ = config.SaveWorkspaceRule(l.root, filepath.Dir(abs), config.WorkspaceRuleDeny, source)
	}
	return dec
}

type writePreviewCtxKey struct{}

// WithWritePreview attaches a compact diff preview for HIL approval prompts.
func WithWritePreview(ctx context.Context, preview string) context.Context {
	return context.WithValue(ctx, writePreviewCtxKey{}, preview)
}

// WritePreviewFromContext returns any attached HIL write preview from ctx.
func WritePreviewFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(writePreviewCtxKey{}).(string); ok {
		return v
	}
	return ""
}

func formatWriteFilePreview(absPath, content string) string {
	var out []string
	if old, err := os.ReadFile(absPath); err == nil {
		oldLines := strings.Split(strings.TrimRight(string(old), "\n"), "\n")
		for i, l := range oldLines {
			if i >= 6 {
				out = append(out, "···")
				break
			}
			out = append(out, fmt.Sprintf("- %3d | %s", i+1, l))
		}
	}
	newLines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	for i, l := range newLines {
		if i >= 12 {
			out = append(out, fmt.Sprintf("··· (+%d more lines)", len(newLines)-i))
			break
		}
		out = append(out, fmt.Sprintf("+ %3d | %s", i+1, l))
	}
	return strings.Join(out, "\n")
}

func formatReplacementsPreview(absPath string, reps []ReplacementSpec) string {
	var src string
	if raw, err := os.ReadFile(absPath); err == nil {
		src = string(raw)
	}
	var out []string
	for i, r := range reps {
		if i > 0 {
			out = append(out, "···")
		}
		startLine := 1
		if src != "" && r.Target != "" {
			if idx := strings.Index(src, r.Target); idx >= 0 {
				startLine = 1 + strings.Count(src[:idx], "\n")
			}
		}
		for j, l := range strings.Split(strings.TrimRight(r.Target, "\n"), "\n") {
			if j >= 6 {
				out = append(out, "···")
				break
			}
			out = append(out, fmt.Sprintf("- %3d | %s", startLine+j, l))
		}
		for j, l := range strings.Split(strings.TrimRight(r.Replacement, "\n"), "\n") {
			if j >= 6 {
				out = append(out, "···")
				break
			}
			out = append(out, fmt.Sprintf("+ %3d | %s", startLine+j, l))
		}
		if len(out) >= 24 {
			break
		}
	}
	return strings.Join(out, "\n")
}

// resolveForWrite is resolve for mutating tools: inside the workspace it
// behaves like resolve; outside, the write is allowed only when the
// human-in-the-loop decision (persisted rule or live approver) allows it.
func (l *LocalTarget) resolveForWrite(ctx context.Context, rel string) (string, error) {
	abs, err := l.absPath(rel)
	if err != nil {
		return "", err
	}
	if l.unsafe || l.insideRoot(abs) {
		return abs, nil // unsafe: no HIL prompt, no persisted-rule lookup
	}
	switch l.decideOutsideWrite(ctx, abs) {
	case AllowOutsideOnce, AllowOutsideAlways:
		return abs, nil
	}
	return "", fmt.Errorf("write outside workspace denied by human-in-the-loop approval: %s (target root: %s)", abs, l.root)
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
		if multimodalFromContext(ctx) && isImageExt(full) {
			const maxImgBytes = 10 * 1024 * 1024
			if len(data) <= maxImgBytes {
				mime := imageMIME(full)
				name := filepath.Base(full)
				return fmt.Sprintf("\x00IMAGE:%s:%s:%s\x00", mime, name, base64.StdEncoding.EncodeToString(data)), nil
			}
		}
		probe := data
		if len(probe) > 512 {
			probe = probe[:512]
		}
		if bytes.IndexByte(probe, 0) >= 0 {
			info := describeFile(full, probe)
			return fmt.Sprintf("non-text file (%d bytes): %s", len(data), info), nil
		}
		var out string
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
			if start > len(lines) || start > end {
				out = ""
			} else {
				out = strings.Join(lines[start-1:end], "\n")
			}
		} else {
			const defaultMaxLines = 400
			const maxReadBytes = 64 * 1024
			lines := strings.Split(string(data), "\n")
			if len(lines) > defaultMaxLines {
				out = strings.Join(lines[:defaultMaxLines], "\n") + fmt.Sprintf("\n... (showing lines 1-%d of %d; pass start_line/end_line to read more)", defaultMaxLines, len(lines))
			} else {
				out = string(data)
			}
			if len(out) > maxReadBytes {
				out = out[:maxReadBytes] + fmt.Sprintf("\n... (truncated at %d bytes, %d total bytes)", maxReadBytes, len(data))
			}
		}
		if tracker := instructionTrackerFromContext(ctx); tracker != nil {
			base := filepath.Base(full)
			if base == "AGENTS.md" || base == "CLAUDE.md" {
				tracker.MarkIfNew(full)
			}
			if instrs := skills.DiscoverAncestorInstructions(l.root, full); len(instrs) > 0 {
				var extra strings.Builder
				for _, ins := range instrs {
					if tracker.MarkIfNew(ins.Path) {
						extra.WriteString("\n\n<system type=\"instruction\" path=\"")
						extra.WriteString(ins.RelPath)
						extra.WriteString("\">\n")
						extra.WriteString(ins.Content)
						extra.WriteString("\n</system>")
					}
				}
				if extra.Len() > 0 {
					out += extra.String()
				}
			}
		}
		return out, nil

	case "write_file":
		var p struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal(args, &p); err != nil {
			return "", err
		}
		if abs, aerr := l.absPath(p.Path); aerr == nil {
			ctx = WithWritePreview(ctx, formatWriteFilePreview(abs, p.Content))
		}
		full, err := l.resolveForWrite(ctx, p.Path)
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
			Path         string            `json:"path"`
			Replacements []ReplacementSpec `json:"replacements"`
		}
		if err := json.Unmarshal(args, &p); err != nil {
			return "", err
		}
		if len(p.Replacements) == 0 {
			return "", fmt.Errorf("no replacements provided")
		}
		if abs, aerr := l.absPath(p.Path); aerr == nil {
			ctx = WithWritePreview(ctx, formatReplacementsPreview(abs, p.Replacements))
		}
		full, err := l.resolveForWrite(ctx, p.Path)
		if err != nil {
			return "", err
		}
		raw, err := os.ReadFile(full)
		if err != nil {
			return "", err
		}
		updated, total, diff, outcomes := ApplyReplacements(string(raw), p.Replacements)
		var failedLines []string
		for _, o := range outcomes {
			if o.Err != "" {
				failedLines = append(failedLines, fmt.Sprintf("  #%d: %s", o.Index, o.Err))
			}
		}
		if total == 0 {
			return "", fmt.Errorf("no replacements applied in %s:\n%s", p.Path, strings.Join(failedLines, "\n"))
		}
		if err := os.WriteFile(full, []byte(updated), 0o644); err != nil {
			return "", err
		}
		out := fmt.Sprintf("applied %d replacement(s) in %s", total, p.Path)
		if len(failedLines) > 0 {
			out += fmt.Sprintf(" (%d failed):\n%s", len(failedLines), strings.Join(failedLines, "\n"))
		}
		if diff != "" {
			out += "\n---diff---\n" + diff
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
			Command        string `json:"command"`
			TimeoutSeconds int    `json:"timeout_seconds"`
			WaitForOutput  bool   `json:"wait_for_output"`
		}
		if err := json.Unmarshal(args, &p); err != nil {
			return "", err
		}
		timeout := time.Duration(defaultTimeoutSeconds()) * time.Second
		if p.TimeoutSeconds > 0 {
			maxSec := 30
			if p.WaitForOutput {
				maxSec = 1800 // 30 minutes
			}
			sec := p.TimeoutSeconds
			if sec > maxSec {
				sec = maxSec
			}
			timeout = time.Duration(sec) * time.Second
		}
		return l.runCommandPTY(ctx, l.root, p.Command, timeout)

	case "manage_task":
		var p struct {
			Action     string   `json:"action"`
			TaskID     string   `json:"task_id"`
			TailLines  int      `json:"tail_lines"`
			IncludeOld bool     `json:"include_old"`
			Text       string   `json:"text"`
			Keys       []string `json:"keys"`
		}
		if err := json.Unmarshal(args, &p); err != nil {
			return "", err
		}
		switch p.Action {
		case "list":
			return formatJSON(l.tasks.ListSummary(p.IncludeOld)), nil
		case "status":
			info, err := l.tasks.Status(p.TaskID, p.TailLines)
			if err != nil {
				return "error: " + err.Error(), nil
			}
			return formatJSON(info), nil
		case "send_input":
			info, err := l.tasks.SendInput(p.TaskID, p.Text, p.Keys)
			if err != nil {
				return "error: " + err.Error(), nil
			}
			return formatJSON(info), nil
		case "kill":
			info, err := l.tasks.Kill(p.TaskID)
			if err != nil {
				return "error: " + err.Error(), nil
			}
			return formatJSON(info), nil
		default:
			return "error: unknown action (expected list, status, send_input, kill)", nil
		}

	case "grep_search":
		var p struct {
			Query           string `json:"query"`
			Path            string `json:"path"`
			CaseInsensitive bool   `json:"case_insensitive"`
			MaxResults      int    `json:"max_results"`
		}
		if err := json.Unmarshal(args, &p); err != nil {
			return "", err
		}
		if p.Query == "" {
			return "error: query is required", nil
		}
		if p.MaxResults <= 0 {
			p.MaxResults = config.SettingInt(config.LoadSettingsValues(), "tools.max_results", 50)
			if p.MaxResults <= 0 {
				p.MaxResults = 50
			}
		}
		full, err := l.resolve(p.Path)
		if err != nil {
			return "", err
		}
		return runGrepSearch(ctx, full, p.Query, p.CaseInsensitive, p.MaxResults)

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

func (l *LocalTarget) runCommandPTY(ctx context.Context, dir, command string, timeout time.Duration) (string, error) {
	cmd := exec.Command("bash", "-c", command)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	if scratch := ScratchDirFromContext(ctx); scratch != "" {
		cmd.Env = append(cmd.Env, "SCRATCH="+scratch)
	}
	onOutput := commandOutputFromContext(ctx)
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		// Fallback to non-PTY execution if PTY allocation fails.
		cmdCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		fb := exec.CommandContext(cmdCtx, "bash", "-c", command)
		fb.Dir = dir
		fb.Env = cmd.Env
		fb.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		fb.Cancel = func() error {
			if fb.Process != nil {
				return syscall.Kill(-fb.Process.Pid, syscall.SIGKILL)
			}
			return nil
		}
		fb.WaitDelay = 2 * time.Second
		var out bytes.Buffer
		fb.Stdout = &out
		fb.Stderr = &out
		rerr := fb.Run()
		if onOutput != nil && out.Len() > 0 {
			onOutput(out.String())
		}
		result := l.capCommandOutput(ctx, out.String())
		if rerr != nil {
			return result + "\nerror: " + rerr.Error(), nil
		}
		return result, nil
	}

	var mu sync.Mutex
	var out bytes.Buffer
	promoted := false
	readDone := make(chan struct{})
	buf := make([]byte, 4096)
	go func() {
		defer close(readDone)
		for {
			mu.Lock()
			if promoted {
				mu.Unlock()
				return
			}
			mu.Unlock()
			n, rerr := ptmx.Read(buf)
			if n > 0 {
				chunk := string(buf[:n])
				mu.Lock()
				if promoted {
					mu.Unlock()
					return
				}
				out.Write(buf[:n])
				mu.Unlock()
				if onOutput != nil {
					onOutput(chunk)
				}
			}
			if rerr != nil {
				return
			}
		}
	}()

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case waitErr := <-waitCh:
		_ = ptmx.Close()
		select {
		case <-readDone:
		case <-time.After(300 * time.Millisecond):
		}
		mu.Lock()
		result := strings.ReplaceAll(out.String(), "\r\n", "\n")
		mu.Unlock()
		result = l.capCommandOutput(ctx, result)
		if waitErr != nil {
			return result + "\nerror: " + waitErr.Error(), nil
		}
		return result, nil

	case <-timer.C:
		mu.Lock()
		promoted = true
		initial := append([]byte(nil), out.Bytes()...)
		mu.Unlock()
		info := l.tasks.PromoteWithSession(cmd, ptmx, command, TaskDirFromContext(ctx), SessionIDFromContext(ctx), initial, nil, readDone)
		// Tail lines can still be enormous; cap the inline output (the
		// full stream is already in log_file).
		outputTail := info.OutputTail
		if len(outputTail) > maxCommandOutputBytes {
			outputTail = fmt.Sprintf("... (truncated to last %d of %d bytes; full output in log_file) ...\n%s",
				maxCommandOutputBytes, len(outputTail), outputTail[len(outputTail)-maxCommandOutputBytes:])
		}
		return formatJSON(map[string]any{
			"status":     "backgrounded",
			"task_id":    info.TaskID,
			"command":    info.Command,
			"elapsed_ms": info.ElapsedMs,
			"log_file":   info.LogFile,
			"output":     outputTail,
			"hint":       info.Hint,
		}), nil

	case <-ctx.Done():
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		_ = ptmx.Close()
		return "", ctx.Err()
	}
}

func runGrepSearch(ctx context.Context, root, query string, caseInsensitive bool, maxResults int) (string, error) {
	var cmd *exec.Cmd
	if rgPath, err := exec.LookPath("rg"); err == nil {
		argv := []string{"--line-number", "--no-heading", "--color=never", "--max-count", fmt.Sprintf("%d", maxResults)}
		if caseInsensitive {
			argv = append(argv, "-i")
		}
		argv = append(argv, "--", query, ".")
		cmd = exec.CommandContext(ctx, rgPath, argv...)
	} else {
		grepPath, gerr := exec.LookPath("grep")
		if gerr != nil {
			return "", fmt.Errorf("neither rg nor grep found in PATH")
		}
		argv := []string{"-rnE", "--binary-files=without-match", "--exclude-dir=.git", "--exclude-dir=node_modules"}
		if caseInsensitive {
			argv = append(argv, "-i")
		}
		argv = append(argv, "-e", query, ".")
		cmd = exec.CommandContext(ctx, grepPath, argv...)
	}
	cmd.Dir = root
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 && stderr.Len() == 0 {
			return "no matches found", nil
		}
		if stderr.Len() > 0 {
			return "error: " + strings.TrimSpace(stderr.String()), nil
		}
		return "error: " + err.Error(), nil
	}
	raw := strings.TrimRight(out.String(), "\n")
	if raw == "" {
		return "no matches found", nil
	}
	lines := strings.Split(raw, "\n")
	truncated := 0
	if len(lines) > maxResults {
		truncated = len(lines) - maxResults
		lines = lines[:maxResults]
	}
	res := strings.Join(lines, "\n")
	if truncated > 0 {
		res += fmt.Sprintf("\n... (%d more matches truncated)", truncated)
	}
	const maxBytes = 32 * 1024
	if len(res) > maxBytes {
		res = res[:maxBytes] + "\n... (truncated)"
	}
	return res, nil
}

func isImageExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	}
	return false
}

func imageMIME(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return "image/png"
	}
}

func describeFile(path string, probe []byte) string {
	if out, err := exec.Command("file", "-b", path).Output(); err == nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			return s
		}
	}
	return fmt.Sprintf("binary (%d byte header)", len(probe))
}
