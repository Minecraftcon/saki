package components

import (
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/creack/pty"
	"github.com/gdamore/tcell/v2"
)

// TermPane hosts a real shell PTY inside the TUI for split-screen use.
type TermPane struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	ptmx     *os.File
	lines    []string
	cur      string
	maxLines int
	running  bool
	onOutput func()
}

// NewTermPane constructs a closed TermPane. Call Start to spawn the shell.
func NewTermPane(onOutput func()) *TermPane {
	return &TermPane{
		maxLines: 200,
		onOutput: onOutput,
	}
}

// Running reports whether the underlying PTY shell is alive.
func (p *TermPane) Running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// Start launches the user's shell ($SHELL or /bin/sh) attached to a PTY.
func (p *TermPane) Start(cols, rows int) error {
	p.mu.Lock()
	if p.running {
		p.mu.Unlock()
		return nil
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	if cols < 10 {
		cols = 80
	}
	if rows < 3 {
		rows = 10
	}
	cmd := exec.Command(shell)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{
		Rows: uint16(rows),
		Cols: uint16(cols),
	})
	if err != nil {
		p.mu.Unlock()
		return err
	}
	p.cmd = cmd
	p.ptmx = ptmx
	p.running = true
	p.lines = nil
	p.cur = ""
	p.mu.Unlock()

	go p.readLoop(ptmx)
	return nil
}

func (p *TermPane) readLoop(f *os.File) {
	buf := make([]byte, 4096)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			p.appendOutput(string(buf[:n]))
			if p.onOutput != nil {
				p.onOutput()
			}
		}
		if err != nil {
			if err != io.EOF {
				p.appendOutput("\n[term closed]\n")
			}
			break
		}
	}
	p.mu.Lock()
	if p.ptmx == f {
		p.running = false
		_ = f.Close()
		p.ptmx = nil
	}
	p.mu.Unlock()
	if p.onOutput != nil {
		p.onOutput()
	}
}

func (p *TermPane) appendOutput(s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch ch {
		case '\n':
			p.lines = append(p.lines, p.cur)
			if len(p.lines) > p.maxLines {
				p.lines = p.lines[len(p.lines)-p.maxLines:]
			}
			p.cur = ""
		case '\r':
			p.cur = ""
		case '\b':
			if len(p.cur) > 0 {
				rs := []rune(p.cur)
				p.cur = string(rs[:len(rs)-1])
			}
		default:
			p.cur += string(ch)
		}
	}
}

// Resize updates the PTY window size if running.
func (p *TermPane) Resize(cols, rows int) {
	p.mu.Lock()
	f := p.ptmx
	p.mu.Unlock()
	if f == nil || cols < 10 || rows < 3 {
		return
	}
	_ = pty.Setsize(f, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
}

// Write sends raw bytes to the PTY stdin.
func (p *TermPane) Write(b []byte) error {
	p.mu.Lock()
	f := p.ptmx
	p.mu.Unlock()
	if f == nil {
		return io.ErrClosedPipe
	}
	_, err := f.Write(b)
	return err
}

// HandleKey forwards a tcell key event to the PTY.
func (p *TermPane) HandleKey(e *tcell.EventKey) bool {
	if !p.Running() {
		return false
	}
	var data []byte
	switch e.Key() {
	case tcell.KeyRune:
		r := e.Rune()
		if e.Modifiers()&tcell.ModCtrl != 0 && r >= 'a' && r <= 'z' {
			data = []byte{byte(r - 'a' + 1)}
		} else {
			data = []byte(string(r))
		}
	case tcell.KeyEnter:
		data = []byte{'\r'}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		data = []byte{0x7f}
	case tcell.KeyDelete:
		data = []byte("\x1b[3~")
	case tcell.KeyUp:
		data = []byte("\x1b[A")
	case tcell.KeyDown:
		data = []byte("\x1b[B")
	case tcell.KeyRight:
		data = []byte("\x1b[C")
	case tcell.KeyLeft:
		data = []byte("\x1b[D")
	case tcell.KeyHome:
		data = []byte("\x1b[H")
	case tcell.KeyEnd:
		data = []byte("\x1b[F")
	case tcell.KeyCtrlC:
		data = []byte{0x03}
	case tcell.KeyCtrlD:
		data = []byte{0x04}
	case tcell.KeyCtrlL:
		data = []byte{0x0c}
	case tcell.KeyCtrlZ:
		data = []byte{0x1a}
	case tcell.KeyEscape:
		data = []byte{0x1b}
	default:
		return false
	}
	_ = p.Write(data)
	return true
}

// Close terminates the PTY shell and clears its handles.
func (p *TermPane) Close() {
	p.mu.Lock()
	cmd := p.cmd
	f := p.ptmx
	p.cmd = nil
	p.ptmx = nil
	p.running = false
	p.mu.Unlock()

	if f != nil {
		_ = f.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
}

// Render returns framed lines for the split terminal pane.
func (p *TermPane) Render(t Theme, width, maxRows int, focused bool) []string {
	if width < 10 {
		width = 10
	}
	if maxRows < 4 {
		maxRows = 4
	}
	bodyRows := maxRows - 2

	borderColor := t.Dim
	hint := "Tab focus"
	if focused {
		borderColor = t.Accent
		hint = "Tab chat"
	}
	label := " term · " + hint + " "
	dashCount := width - len([]rune(label)) - 2
	if dashCount < 0 {
		dashCount = 0
		label = ClampLine(label, width-2)
	}
	top := borderColor + "┌─" + label + strings.Repeat("─", dashCount) + Reset
	bot := borderColor + "└" + strings.Repeat("─", width-1) + Reset

	p.mu.Lock()
	all := make([]string, len(p.lines)+1)
	copy(all, p.lines)
	all[len(p.lines)] = p.cur
	p.mu.Unlock()

	start := len(all) - bodyRows
	if start < 0 {
		start = 0
	}
	out := make([]string, 0, maxRows)
	out = append(out, top)
	for i := 0; i < bodyRows; i++ {
		idx := start + i
		line := ""
		if idx < len(all) {
			line = ClampLine(all[idx], width-2)
		}
		out = append(out, borderColor+"│"+Reset+" "+line)
	}
	out = append(out, bot)
	return out
}
