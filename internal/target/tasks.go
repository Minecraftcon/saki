package target

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

type taskDirCtxKey struct{}
type sessionIDCtxKey struct{}

// WithTaskDir attaches a session task log directory to ctx.
func WithTaskDir(ctx context.Context, dir string) context.Context {
	return context.WithValue(ctx, taskDirCtxKey{}, dir)
}

// TaskDirFromContext returns the session task log directory from ctx, if any.
func TaskDirFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(taskDirCtxKey{}).(string); ok {
		return v
	}
	return ""
}

// WithSessionID attaches a session ID to ctx.
func WithSessionID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, sessionIDCtxKey{}, id)
}

// SessionIDFromContext returns the session ID from ctx, if any.
func SessionIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(sessionIDCtxKey{}).(string); ok {
		return v
	}
	return ""
}

// KeycodeMap maps named keycodes to raw terminal byte sequences.
var KeycodeMap = map[string]string{
	"enter":     "\r",
	"tab":       "\t",
	"esc":       "\x1b",
	"backspace": "\x7f",
	"ctrl+c":    "\x03",
	"ctrl+d":    "\x04",
	"ctrl+z":    "\x1a",
	"up":        "\x1b[A",
	"down":      "\x1b[B",
	"right":     "\x1b[C",
	"left":      "\x1b[D",
}

// TaskInfo is the JSON-serializable snapshot of a background PTY task.
type TaskInfo struct {
	TaskID        string  `json:"task_id"`
	SessionID     string  `json:"session_id,omitempty"`
	Command       string  `json:"command"`
	Status        string  `json:"status"` // "running", "completed", "failed", "killed"
	ExitCode      int     `json:"exit_code,omitempty"`
	ElapsedMs     int64   `json:"elapsed_ms"`
	RunningForSec float64 `json:"running_for_sec"`
	LastOutputSec float64 `json:"last_output_sec"`
	StartedOn     string  `json:"started_on"`
	LastLine      string  `json:"last_line,omitempty"`
	LogFile       string  `json:"log_file"`
	OutputPath    string  `json:"output_path"`
	OutputTail    string  `json:"output_tail,omitempty"`
	Hint          string  `json:"hint,omitempty"`
}

// TaskListStats summarizes task counts in TaskListResponse.
type TaskListStats struct {
	Total     int `json:"total"`
	Running   int `json:"running"`
	Ended     int `json:"ended"`
	OldHidden int `json:"old_hidden,omitempty"`
}

// TaskListResponse is the structured response for manage_task(action="list").
type TaskListResponse struct {
	Stats TaskListStats `json:"stats"`
	Tasks []TaskInfo    `json:"tasks"`
	Hint  string        `json:"hint,omitempty"`
}

// NotificationXML formats a task completion notification in the <system type="notification"> tag format.
func (ti TaskInfo) NotificationXML() string {
	return fmt.Sprintf(
		"<system type=\"notification\" task_id=\"%s\" status=\"%s\" exit_code=\"%d\" log_file=\"%s\">\nCommand `%s` finished in %.1fs (exit %d).\nFull log saved to: %s\nLast output:\n%s\n</system>",
		ti.TaskID, ti.Status, ti.ExitCode, ti.LogFile,
		ti.Command, float64(ti.ElapsedMs)/1000.0, ti.ExitCode,
		ti.LogFile, ti.OutputTail,
	)
}

type bgTask struct {
	id        string
	sessionID string
	command   string
	cmd       *exec.Cmd
	ptmx      *os.File
	logFile   *os.File
	logPath   string
	startedAt time.Time

	mu           sync.Mutex
	buf          bytes.Buffer
	status       string
	exitCode     int
	endedAt      time.Time
	lastOutputAt time.Time
}

// TaskManager tracks background PTY tasks for a LocalTarget.
type TaskManager struct {
	mu     sync.Mutex
	nextID int
	tasks  map[string]*bgTask
	onDone func(TaskInfo)
}

// NewTaskManager creates a new TaskManager.
func NewTaskManager() *TaskManager {
	return &TaskManager{
		tasks: make(map[string]*bgTask),
	}
}

// SetOnDone registers an optional callback invoked when any background task finishes.
func (m *TaskManager) SetOnDone(fn func(TaskInfo)) {
	m.mu.Lock()
	m.onDone = fn
	m.mu.Unlock()
}

// Promote hands an already-started PTY command to the TaskManager.
func (m *TaskManager) Promote(cmd *exec.Cmd, ptmx *os.File, command, logDir string, initialOut []byte, onOutput func(string), readDone <-chan struct{}) TaskInfo {
	return m.PromoteWithSession(cmd, ptmx, command, logDir, "", initialOut, onOutput, readDone)
}

// PromoteWithSession hands an already-started PTY command to the TaskManager
// tagged with sessionID.
func (m *TaskManager) PromoteWithSession(cmd *exec.Cmd, ptmx *os.File, command, logDir, sessionID string, initialOut []byte, onOutput func(string), readDone <-chan struct{}) TaskInfo {
	m.mu.Lock()
	m.nextID++
	id := fmt.Sprintf("t-%d", m.nextID)
	m.mu.Unlock()

	if logDir == "" {
		logDir = filepath.Join(os.TempDir(), "saki-tasks")
	}
	_ = os.MkdirAll(logDir, 0o755)
	logPath := filepath.Join(logDir, id+".log")
	lf, _ := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if lf != nil && len(initialOut) > 0 {
		_, _ = lf.Write(initialOut)
	}

	now := time.Now()
	t := &bgTask{
		id:           id,
		sessionID:    sessionID,
		command:      command,
		cmd:          cmd,
		ptmx:         ptmx,
		logFile:      lf,
		logPath:      logPath,
		startedAt:    now.Add(-5 * time.Second),
		lastOutputAt: now,
		status:       "running",
	}
	t.buf.Write(initialOut)

	m.mu.Lock()
	m.tasks[id] = t
	m.mu.Unlock()

	// Continue draining the PTY until exit.
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				t.mu.Lock()
				t.buf.Write(chunk)
				t.lastOutputAt = time.Now()
				if t.logFile != nil {
					_, _ = t.logFile.Write(chunk)
				}
				t.mu.Unlock()
				if onOutput != nil {
					onOutput(string(chunk))
				}
			}
			if err != nil {
				break
			}
		}
		if readDone != nil {
			select {
			case <-readDone:
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()

	go func() {
		waitErr := cmd.Wait()
		_ = ptmx.Close()
		t.mu.Lock()
		if t.logFile != nil {
			_ = t.logFile.Close()
			t.logFile = nil
		}
		t.endedAt = time.Now()
		if t.status == "running" {
			if waitErr != nil {
				t.status = "failed"
				if ee, ok := waitErr.(*exec.ExitError); ok {
					t.exitCode = ee.ExitCode()
				} else {
					t.exitCode = -1
				}
			} else {
				t.status = "completed"
				t.exitCode = 0
			}
		}
		info := m.snapshotLocked(t, 20)
		cb := m.onDone
		t.mu.Unlock()
		if cb != nil {
			cb(info)
		}
	}()

	t.mu.Lock()
	info := m.snapshotLocked(t, 20)
	t.mu.Unlock()
	info.Hint = fmt.Sprintf(
		"Still running in background. Full output is streaming to log_file. Use manage_task(action=\"send_input\", task_id=\"%s\", text=\"...\", keys=[\"enter\"]) if it expects input, or wait for the <system type=\"notification\"> when it finishes.",
		id,
	)
	return info
}

// List returns snapshots of all tasks ordered by ID.
func (m *TaskManager) List() []TaskInfo {
	m.mu.Lock()
	list := make([]*bgTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		list = append(list, t)
	}
	m.mu.Unlock()

	out := make([]TaskInfo, 0, len(list))
	for _, t := range list {
		t.mu.Lock()
		out = append(out, m.snapshotLocked(t, 5))
		t.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TaskID < out[j].TaskID })
	return out
}

// ListSummary returns a structured TaskListResponse with stats, hiding ended
// tasks older than 1 hour unless includeOld is true.
func (m *TaskManager) ListSummary(includeOld bool) TaskListResponse {
	m.mu.Lock()
	list := make([]*bgTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		list = append(list, t)
	}
	m.mu.Unlock()

	now := time.Now()
	var stats TaskListStats
	var out []TaskInfo
	for _, t := range list {
		t.mu.Lock()
		stats.Total++
		isRunning := t.status == "running"
		if isRunning {
			stats.Running++
		} else {
			stats.Ended++
		}
		isOld := !isRunning && !t.endedAt.IsZero() && now.Sub(t.endedAt) > time.Hour
		if isOld && !includeOld {
			stats.OldHidden++
			t.mu.Unlock()
			continue
		}
		info := m.snapshotLocked(t, 0)
		t.mu.Unlock()
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TaskID < out[j].TaskID })
	res := TaskListResponse{
		Stats: stats,
		Tasks: out,
	}
	if stats.OldHidden > 0 {
		res.Hint = fmt.Sprintf("(%d more old tasks — pass include_old: true to list them)", stats.OldHidden)
	}
	return res
}

func (m *TaskManager) lookup(taskID string) (*bgTask, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.tasks[taskID]; ok {
		return t, true
	}
	norm := "t-" + strings.TrimPrefix(strings.TrimSpace(taskID), "t-")
	t, ok := m.tasks[norm]
	return t, ok
}

// Status returns a snapshot of a single task with tailLines of output.
func (m *TaskManager) Status(taskID string, tailLines int) (TaskInfo, error) {
	if tailLines <= 0 {
		tailLines = 20
	}
	if tailLines > 200 {
		tailLines = 200
	}
	t, ok := m.lookup(taskID)
	if !ok {
		return TaskInfo{}, fmt.Errorf("unknown task_id: %s", taskID)
	}
	t.mu.Lock()
	info := m.snapshotLocked(t, tailLines)
	t.mu.Unlock()
	if info.Status == "running" {
		info.Hint = "Still running. Wait for the finish notification instead of polling in a loop; inspect log_file with read_file/grep_search if you need full output."
	}
	return info, nil
}

// SendInput writes text followed by named keycodes to the task's PTY.
func (m *TaskManager) SendInput(taskID, text string, keys []string) (TaskInfo, error) {
	m.mu.Lock()
	t, ok := m.tasks[taskID]
	m.mu.Unlock()
	if !ok {
		return TaskInfo{}, fmt.Errorf("unknown task_id: %s", taskID)
	}
	t.mu.Lock()
	if t.status != "running" {
		info := m.snapshotLocked(t, 20)
		t.mu.Unlock()
		return info, fmt.Errorf("task %s is not running (status=%s)", taskID, info.Status)
	}
	ptmx := t.ptmx
	t.mu.Unlock()

	var payload strings.Builder
	payload.WriteString(text)
	for _, k := range keys {
		seq, ok := KeycodeMap[strings.ToLower(k)]
		if !ok {
			return TaskInfo{}, fmt.Errorf("unknown keycode: %s", k)
		}
		payload.WriteString(seq)
	}
	if _, err := ptmx.Write([]byte(payload.String())); err != nil {
		return TaskInfo{}, err
	}
	time.Sleep(300 * time.Millisecond)
	return m.Status(taskID, 20)
}

// Kill terminates a running task's process group.
func (m *TaskManager) Kill(taskID string) (TaskInfo, error) {
	m.mu.Lock()
	t, ok := m.tasks[taskID]
	m.mu.Unlock()
	if !ok {
		return TaskInfo{}, fmt.Errorf("unknown task_id: %s", taskID)
	}
	t.mu.Lock()
	if t.status == "running" {
		t.status = "killed"
		t.endedAt = time.Now()
		if t.cmd.Process != nil {
			_ = syscall.Kill(-t.cmd.Process.Pid, syscall.SIGKILL)
		}
		_ = t.ptmx.Close()
	}
	info := m.snapshotLocked(t, 20)
	t.mu.Unlock()
	return info, nil
}

func (m *TaskManager) snapshotLocked(t *bgTask, tailLines int) TaskInfo {
	now := time.Now()
	end := t.endedAt
	if end.IsZero() {
		end = now
	}
	raw := strings.ReplaceAll(t.buf.String(), "\r\n", "\n")
	raw = strings.TrimRight(raw, "\n")
	tail := ""
	lastLine := ""
	if raw != "" {
		lines := strings.Split(raw, "\n")
		if t.status == "running" {
			for i := len(lines) - 1; i >= 0; i-- {
				if l := strings.TrimSpace(lines[i]); l != "" {
					if len(l) > 2048 {
						l = l[len(l)-2048:]
					}
					lastLine = l
					break
				}
			}
		}
		if tailLines > 0 {
			if len(lines) > tailLines {
				lines = lines[len(lines)-tailLines:]
			}
			tail = strings.Join(lines, "\n")
		}
	}
	lastOut := t.lastOutputAt
	if lastOut.IsZero() {
		lastOut = t.startedAt
	}
	return TaskInfo{
		TaskID:        t.id,
		SessionID:     t.sessionID,
		Command:       t.command,
		Status:        t.status,
		ExitCode:      t.exitCode,
		ElapsedMs:     end.Sub(t.startedAt).Milliseconds(),
		RunningForSec: float64(end.Sub(t.startedAt).Milliseconds()) / 1000.0,
		LastOutputSec: float64(now.Sub(lastOut).Milliseconds()) / 1000.0,
		StartedOn:     t.startedAt.Local().Format(time.RFC3339),
		LastLine:      lastLine,
		LogFile:       t.logPath,
		OutputPath:    t.logPath,
		OutputTail:    tail,
	}
}

func formatJSON(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprintf("error: %v", err)
	}
	return string(b)
}
