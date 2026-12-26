package components

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/creack/pty"
	"github.com/gdamore/tcell/v2"
	"github.com/hinshun/vt10x"
)

// vt10x Glyph.Mode bit flags (mirrors unexported constants in vt10x/state.go).
const (
	vtAttrReverse   int16 = 1 << 0
	vtAttrUnderline int16 = 1 << 1
	vtAttrBold      int16 = 1 << 2
	vtAttrItalic    int16 = 1 << 4
)

// RemotePTYBackend connects TermPane to a daemon-hosted PTY (e.g. /v1/pty)
// instead of spawning a local shell.
type RemotePTYBackend interface {
	Spawn(cols, rows int) (id string, err error)
	Stream(ctx context.Context, id string, onData func([]byte)) error
	Write(id string, data []byte) error
	Resize(id string, cols, rows int) error
	Close(id string) error
}

// TermPane hosts a real shell PTY rendered through a vt10x terminal emulator
// inside the TUI split-screen pane.
type TermPane struct {
	Remote RemotePTYBackend

	mu           sync.Mutex
	cmd          *exec.Cmd
	ptmx         *os.File
	remoteID     string
	remoteCancel context.CancelFunc
	vt           vt10x.Terminal
	running      bool
	lastCols     int
	lastRows     int
	onOutput     func()
	dirty        atomic.Bool
	ver          atomic.Uint64
}

// NewTermPane constructs a closed TermPane. Call Start to spawn the shell.
func NewTermPane(onOutput func()) *TermPane {
	return &TermPane{
		onOutput: onOutput,
	}
}

// Version returns a monotonically increasing counter bumped whenever
// output or state changes. Safe to call from any goroutine.
func (p *TermPane) Version() uint64 {
	return p.ver.Load()
}

// Running reports whether the underlying PTY shell is alive.
func (p *TermPane) Running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// Start launches the user's shell ($SHELL or /bin/sh) attached to a PTY and
// backed by a real vt10x screen grid.
func (p *TermPane) Start(cols, rows int) error {
	p.mu.Lock()
	if p.running {
		p.mu.Unlock()
		return nil
	}
	if cols < 10 {
		cols = 80
	}
	if rows < 3 {
		rows = 10
	}
	if p.Remote != nil {
		rem := p.Remote
		p.mu.Unlock()
		id, err := rem.Spawn(cols, rows)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithCancel(context.Background())
		rw := &remotePTYWriter{rem: rem, id: id}
		p.mu.Lock()
		p.remoteID = id
		p.remoteCancel = cancel
		p.vt = vt10x.New(vt10x.WithSize(cols, rows), vt10x.WithWriter(rw))
		p.running = true
		p.lastCols = cols
		p.lastRows = rows
		p.ver.Add(1)
		p.mu.Unlock()
		go func(vt vt10x.Terminal) {
			_ = rem.Stream(ctx, id, func(chunk []byte) {
				_, _ = vt.Write(chunk)
				p.ver.Add(1)
				p.dirty.Store(true)
			})
			_, _ = vt.Write([]byte("\r\n[term exited]\r\n"))
			p.ver.Add(1)
			p.dirty.Store(true)
			p.mu.Lock()
			if p.remoteID == id {
				p.running = false
				p.remoteID = ""
			}
			p.mu.Unlock()
		}(p.vt)
		go p.notifyLoop(nil)
		return nil
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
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
	p.vt = vt10x.New(vt10x.WithSize(cols, rows), vt10x.WithWriter(ptmx))
	p.running = true
	p.lastCols = cols
	p.lastRows = rows
	p.ver.Add(1)
	p.mu.Unlock()

	go p.readLoop(ptmx, p.vt)
	go p.notifyLoop(ptmx)
	return nil
}

// notifyLoop coalesces PTY output into at most ~30 redraws/sec so fast
// output never floods the tcell event loop.
func (p *TermPane) notifyLoop(f *os.File) {
	ticker := time.NewTicker(33 * time.Millisecond)
	defer ticker.Stop()
	for range ticker.C {
		p.mu.Lock()
		alive := p.ptmx == f && p.running
		p.mu.Unlock()
		if !alive {
			if p.dirty.Swap(false) && p.onOutput != nil {
				p.onOutput()
			}
			return
		}
		if p.dirty.Swap(false) && p.onOutput != nil {
			p.onOutput()
		}
	}
}

func (p *TermPane) readLoop(f *os.File, vt vt10x.Terminal) {
	buf := make([]byte, 8192)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			_, _ = vt.Write(buf[:n])
			p.ver.Add(1)
			p.dirty.Store(true)
		}
		if err != nil {
			if err == io.EOF {
				_, _ = vt.Write([]byte("\r\n[term exited]\r\n"))
			} else {
				_, _ = vt.Write([]byte("\r\n[term closed]\r\n"))
			}
			p.ver.Add(1)
			p.dirty.Store(true)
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
}

// Resize updates both the PTY window size and the vt10x cell grid when
// dimensions actually change (avoiding SIGWINCH redraw loops).
func (p *TermPane) Resize(cols, rows int) {
	if cols < 10 || rows < 3 {
		return
	}
	p.mu.Lock()
	f := p.ptmx
	vt := p.vt
	rem := p.Remote
	remID := p.remoteID
	if (f == nil && remID == "") || vt == nil || (cols == p.lastCols && rows == p.lastRows) {
		p.mu.Unlock()
		return
	}
	p.lastCols = cols
	p.lastRows = rows
	p.mu.Unlock()

	// NOTE: vt10x Resize() locks its internal mutex itself — wrapping
	// it in vt.Lock() here self-deadlocks (sync.Mutex is not
	// reentrant) on the first real size change, freezing the pane.
	vt.Resize(cols, rows)
	if rem != nil && remID != "" {
		_ = rem.Resize(remID, cols, rows)
	} else if f != nil {
		_ = pty.Setsize(f, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
	}
}

// Write sends raw bytes to the PTY stdin.
func (p *TermPane) Write(b []byte) error {
	p.mu.Lock()
	f := p.ptmx
	rem := p.Remote
	remID := p.remoteID
	p.mu.Unlock()
	if rem != nil && remID != "" {
		return rem.Write(remID, b)
	}
	if f == nil {
		return io.ErrClosedPipe
	}
	_, err := f.Write(b)
	return err
}

type remotePTYWriter struct {
	rem RemotePTYBackend
	id  string
}

func (w *remotePTYWriter) Write(p []byte) (int, error) {
	if err := w.rem.Write(w.id, p); err != nil {
		return 0, err
	}
	return len(p), nil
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
	case tcell.KeyPgUp:
		data = []byte("\x1b[5~")
	case tcell.KeyPgDn:
		data = []byte("\x1b[6~")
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

// Close terminates the PTY shell and clears its handles without blocking.
func (p *TermPane) Close() {
	p.mu.Lock()
	cmd := p.cmd
	f := p.ptmx
	rem := p.Remote
	remID := p.remoteID
	remCancel := p.remoteCancel
	p.cmd = nil
	p.ptmx = nil
	p.remoteID = ""
	p.remoteCancel = nil
	p.vt = nil
	p.running = false
	p.lastCols = 0
	p.lastRows = 0
	p.mu.Unlock()

	if remCancel != nil {
		remCancel()
	}
	if rem != nil && remID != "" {
		go func() { _ = rem.Close(remID) }()
	}

	if f != nil {
		_ = f.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		go func() { _, _ = cmd.Process.Wait() }()
	}
}

// TermPaneWidth returns the side-pane width (including the
// left/right borders): the terminal sits beside the chat in an even
// 50/50 split of the screen width (the pane gets the extra column on
// odd widths).
func TermPaneWidth(layout ScreenLayout) int {
	w := layout.Width
	if w <= 0 {
		return 0
	}
	width := (w + 1) / 2
	if width < 10 {
		width = 10
	}
	if width >= w {
		return 0
	}
	return width
}

// TermPaneHeight returns a responsive split-pane height (including
// top/bottom borders) derived from ScreenLayout so the terminal
// autoscales cleanly across desktop, compact, and short screens.
func TermPaneHeight(layout ScreenLayout) int {
	h := layout.Height / 3
	switch {
	case layout.Short:
		if h < 4 {
			h = 4
		}
		if h > 7 {
			h = 7
		}
	case layout.Compact:
		if h < 5 {
			h = 5
		}
		if h > 10 {
			h = 10
		}
	default:
		if h < 6 {
			h = 6
		}
		if h > 16 {
			h = 16
		}
	}
	return h
}

func vtColorSGR(c vt10x.Color, isBG bool) string {
	if c == vt10x.DefaultFG || c == vt10x.DefaultBG || c == vt10x.DefaultCursor {
		return ""
	}
	if c.ANSI() {
		if isBG {
			if c < 8 {
				return fmt.Sprintf("%d", 40+int(c))
			}
			return fmt.Sprintf("%d", 100+int(c-8))
		}
		if c < 8 {
			return fmt.Sprintf("%d", 30+int(c))
		}
		return fmt.Sprintf("%d", 90+int(c-8))
	}
	if c < 256 {
		if isBG {
			return fmt.Sprintf("48;5;%d", int(c))
		}
		return fmt.Sprintf("38;5;%d", int(c))
	}
	// 24-bit RGB color (0x00RRGGBB)
	r := (c >> 16) & 0xff
	g := (c >> 8) & 0xff
	b := c & 0xff
	if isBG {
		return fmt.Sprintf("48;2;%d;%d;%d", r, g, b)
	}
	return fmt.Sprintf("38;2;%d;%d;%d", r, g, b)
}

func glyphSGR(g vt10x.Glyph, isCursor bool) string {
	var codes []string
	if g.Mode&vtAttrBold != 0 {
		codes = append(codes, "1")
	}
	if g.Mode&vtAttrItalic != 0 {
		codes = append(codes, "3")
	}
	if g.Mode&vtAttrUnderline != 0 {
		codes = append(codes, "4")
	}
	if (g.Mode&vtAttrReverse != 0) != isCursor {
		codes = append(codes, "7")
	}
	if fg := vtColorSGR(g.FG, false); fg != "" {
		codes = append(codes, fg)
	}
	if bg := vtColorSGR(g.BG, true); bg != "" {
		codes = append(codes, bg)
	}
	if len(codes) == 0 {
		return ""
	}
	return "\x1b[" + strings.Join(codes, ";") + "m"
}

// Render returns framed lines containing the current vt10x screen grid.
func (p *TermPane) Render(t Theme, width, maxRows int, focused bool) []string {
	if width < 10 {
		width = 10
	}
	if maxRows < 4 {
		maxRows = 4
	}
	// Frame: top line (rounded top-left corner), straight left line,
	// and a bottom line. No right border — it sits at the screen edge.
	bodyRows := maxRows - 2
	shellCols := width - 1
	if shellCols < 1 {
		shellCols = 1
	}

	borderColor := t.Dim
	hint := "Tab focus"
	labelStyle := t.Dim
	if focused {
		borderColor = t.Accent
		hint = "Tab chat"
		labelStyle = t.Accent + t.Bold
	}
	label := " term · " + hint + " "
	labelW := visibleLen(label)
	// Reserve room for the rounded corner + dash ("╭─").
	if maxLabel := width - 2; labelW > maxLabel {
		if maxLabel < 0 {
			maxLabel = 0
		}
		label = ClampLine(label, maxLabel)
		labelW = visibleLen(label)
	}
	dashCount := width - labelW - 2
	if dashCount < 0 {
		dashCount = 0
	}
	// Optional pane background: fills the frame and cells whose own
	// background is default (explicit app colors win).
	bgSeq := t.TermBgANSI()
	bgCode := t.TermBgCode()
	header := borderColor + bgSeq + "╭─" + labelStyle + label + borderColor + bgSeq +
		strings.Repeat("─", dashCount) + Reset
	bot := borderColor + bgSeq + "└" + strings.Repeat("─", width-1) + Reset

	out := make([]string, 0, maxRows)
	out = append(out, header)

	p.mu.Lock()
	vt := p.vt
	p.mu.Unlock()

	if vt == nil {
		for i := 0; i < bodyRows; i++ {
			out = append(out, borderColor+bgSeq+"│"+bgSeq+strings.Repeat(" ", shellCols)+Reset)
		}
		out = append(out, bot)
		return out
	}

	vt.Lock()
	vtCols, vtRows := vt.Size()
	cur := vt.Cursor()
	showCursor := focused && vt.CursorVisible()
	rows := vtRows
	if rows > bodyRows {
		rows = bodyRows
	}
	cols := vtCols
	if cols > shellCols {
		cols = shellCols
	}

	var sb strings.Builder
	for y := 0; y < bodyRows; y++ {
		sb.Reset()
		// Straight left line (border colour, pane bg behind it).
		sb.WriteString(borderColor + bgSeq + "│")
		if bgSeq != "" {
			sb.WriteString(bgSeq)
		}

		if y >= rows {
			// Blank row below the vt grid: fill the shell columns
			// (with the pane bg when set) so the right border aligns.
			sb.WriteString(strings.Repeat(" ", shellCols))
		}
		if y < rows {
			// Find last non-blank / styled / cursor cell to avoid emitting trailing spaces.
			last := -1
			for x := cols - 1; x >= 0; x-- {
				g := vt.Cell(x, y)
				if (g.Char != 0 && g.Char != ' ') || g.BG != vt10x.DefaultBG || g.Mode&vtAttrReverse != 0 || (showCursor && cur.Y == y && cur.X == x) {
					last = x
					break
				}
			}
			if bgSeq != "" {
				// Fill the row: trailing default cells carry the bg.
				last = cols - 1
			}
			curStyle := bgSeq
			for x := 0; x <= last; x++ {
				g := vt.Cell(x, y)
				isCur := showCursor && cur.Y == y && cur.X == x
				sgr := glyphSGR(g, isCur)
				if bgCode != "" && g.BG == vt10x.DefaultBG {
					if sgr == "" {
						sgr = "\x1b[" + bgCode + "m"
					} else {
						sgr = sgr[:len(sgr)-1] + ";" + bgCode + "m"
					}
				}
				if sgr != curStyle {
					if curStyle != "" {
						sb.WriteString(Reset)
					}
					sb.WriteString(sgr)
					curStyle = sgr
				}
				ch := g.Char
				if ch == 0 {
					ch = ' '
				}
				sb.WriteRune(ch)
			}
			// Pad to the full shell width (bg-filled when a pane bg
			// is set) so every row spans the pane.
			if pad := shellCols - (last + 1); pad > 0 {
				if bgSeq != "" {
					if curStyle != bgSeq {
						sb.WriteString(bgSeq)
					}
				} else {
					sb.WriteString(Reset)
				}
				sb.WriteString(strings.Repeat(" ", pad))
			}
		}
		sb.WriteString(Reset)
		out = append(out, sb.String())
	}
	vt.Unlock()

	out = append(out, bot)
	return out
}
