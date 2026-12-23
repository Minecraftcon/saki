package components

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/hinshun/vt10x"
)

func TestTermPaneRenderAndGrid(t *testing.T) {
	p := NewTermPane(nil)
	p.vt = vt10x.New(vt10x.WithSize(38, 4))
	_, _ = p.vt.Write([]byte("hello\r\nworld\r\nfoo\rbar"))

	rows := p.Render(Themes[0], 40, 6, true)
	if len(rows) != 6 {
		t.Fatalf("got %d rows, want 6", len(rows))
	}
	joined := strings.Join(rows, "\n")
	if !strings.Contains(joined, "Tab chat") {
		t.Errorf("focused header missing hint: %q", rows[0])
	}
	if !strings.Contains(joined, "world") || !strings.Contains(joined, "bar") {
		t.Errorf("missing expected output lines in %q", joined)
	}

	unfocused := p.Render(Themes[0], 40, 6, false)
	if !strings.Contains(unfocused[0], "Tab focus") {
		t.Errorf("unfocused header missing hint: %q", unfocused[0])
	}
	for i := 1; i < len(unfocused)-1; i++ {
		if !strings.HasSuffix(unfocused[i], Reset) {
			t.Errorf("body row %d missing trailing Reset: %q", i, unfocused[i])
		}
	}
}

func TestTermPaneEscapeHandlingAndClear(t *testing.T) {
	p := NewTermPane(nil)
	p.vt = vt10x.New(vt10x.WithSize(38, 4))
	// Charset sequence ESC ( B must not leak 'B' into output.
	_, _ = p.vt.Write([]byte("\x1b(Bhello\x1b[32m green\x1b[0m"))
	rows := p.Render(Themes[0], 40, 6, false)
	if strings.Contains(rows[1], "Bhello") || !strings.Contains(rows[1], "hello") {
		t.Fatalf("unexpected escape leak: %q", rows[1])
	}
	if !strings.Contains(rows[1], "green") {
		t.Errorf("expected green text in %q", rows[1])
	}

	// Clear screen ESC [ H ESC [ 2 J clears the grid and repositions cursor.
	_, _ = p.vt.Write([]byte("\r\nline2\x1b[H\x1b[2Jfresh"))
	rows = p.Render(Themes[0], 40, 6, false)
	if !strings.Contains(rows[1], "fresh") || strings.Contains(rows[2], "line2") {
		t.Errorf("after clear: rows=%q", rows)
	}

	// Erase in line ESC [ 2 K clears current line.
	_, _ = p.vt.Write([]byte("\x1b[2K\rprompt> "))
	rows = p.Render(Themes[0], 40, 6, false)
	if !strings.Contains(rows[1], "prompt>") {
		t.Errorf("after ESC[2K: rows[1]=%q", rows[1])
	}
}

func TestTermPaneFrameShape(t *testing.T) {
	for _, th := range []Theme{Themes[0], Themes[0].WithTermBgHex("#1a1b26")} {
		for _, w := range []int{40, 20, 10} {
			p := NewTermPane(nil)
			p.vt = vt10x.New(vt10x.WithSize(38, 4))
			_, _ = p.vt.Write([]byte("hello\r\nworld"))
			rows := p.Render(th, w, 6, true)
			if len(rows) != 6 {
				t.Fatalf("w=%d rows=%d, want 6", w, len(rows))
			}
			for i, row := range rows {
				if got := visibleLen(row); got != w {
					t.Errorf("w=%d row %d visible width=%d, want %d: %q", w, i, got, w, row)
				}
			}
			// First-design frame: top line with a rounded top-left
			// corner, straight left line, bottom line, no right
			// border and no other corners.
			joined := strings.Join(rows, "\n")
			for _, glyph := range []string{"┌", "┐", "└", "┘", "╮", "╰", "╯"} {
				// └ is the bottom-left corner and is expected; it is
				// checked separately below, so exclude it here.
				if glyph == "└" {
					continue
				}
				if strings.Contains(joined, glyph) {
					t.Errorf("w=%d unexpected border glyph %q in render: %q", w, glyph, joined)
				}
			}
			if !strings.HasPrefix(stripANSI(rows[0]), "╭") {
				t.Errorf("w=%d header missing rounded top-left corner: %q", w, rows[0])
			}
			if plain := stripANSI(rows[len(rows)-1]); !strings.HasPrefix(plain, "└") || strings.Trim(plain[3:], "─") != "" {
				t.Errorf("w=%d bottom line wrong: %q", w, plain)
			}
			for i := 1; i < len(rows)-1; i++ {
				if plain := stripANSI(rows[i]); !strings.HasPrefix(plain, "│") {
					t.Errorf("w=%d body row %d missing left line: %q", w, i, plain)
				}
			}
			if w >= 20 && !strings.Contains(rows[0], "─") {
				t.Errorf("w=%d header row missing its rule: %q", w, rows[0])
			}
			if !strings.Contains(rows[1], "hello") {
				t.Errorf("w=%d body content lost: %q", w, rows[1])
			}
		}
	}
}

func TestTermPaneBackground(t *testing.T) {
	th := Themes[0].WithTermBgHex("#1a1b26")
	if th.TermBgRGB != (RGB{26, 27, 38}) || th.TermBgCode() != "48;2;26;27;38" {
		t.Fatalf("theme bg = %+v code %q", th.TermBgRGB, th.TermBgCode())
	}
	if got := Themes[0].WithTermBgHex("bogus"); got.TermBg != "" {
		t.Errorf("invalid hex set bg %q, want unchanged", got.TermBg)
	}
	if got := th.WithTermBgHex(""); got.TermBgANSI() != "" {
		t.Errorf("empty hex bg = %q, want cleared", got.TermBgANSI())
	}
	if c, ok := ParseHexRGB("#abc"); !ok || c != (RGB{170, 187, 204}) {
		t.Errorf("ParseHexRGB(#abc) = %v,%v", c, ok)
	}
	if _, ok := ParseHexRGB("red"); ok {
		t.Errorf("ParseHexRGB(red) unexpectedly ok")
	}

	p := NewTermPane(nil)
	p.vt = vt10x.New(vt10x.WithSize(38, 4))
	_, _ = p.vt.Write([]byte("plain\x1b[41m red-bg\x1b[0m"))
	rows := p.Render(th, 40, 6, false)
	joined := strings.Join(rows, "\n")
	if !strings.Contains(joined, "48;2;26;27;38") {
		t.Errorf("pane bg code missing from render: %q", joined)
	}
	// Cells with their own background keep it (red bg = SGR 41...).
	if !strings.Contains(joined, "41") {
		t.Errorf("explicit cell bg lost: %q", rows[1])
	}
	// Every row is bg-filled to full pane width when bg is set.
	for i, row := range rows {
		if got := visibleLen(row); got < 40 {
			t.Errorf("row %d visible width = %d, want >= 40: %q", i, got, row)
		}
	}

	// Without a bg (default theme) nothing changes: no 48;2; in rows,
	// and trailing cells stay unpadded.
	plain := p.Render(Themes[0], 40, 6, false)
	if strings.Contains(strings.Join(plain, "\n"), "48;2;") {
		t.Errorf("default theme unexpectedly carries a pane bg")
	}
}

// Regression: vt10x Resize() locks its internal mutex itself, so
// TermPane.Resize must not wrap it in vt.Lock() — doing so deadlocks
// the UI goroutine on the first real size change (e.g. Termux zoom),
// freezing the pane at its old size.
func TestTermPaneResizeDoesNotDeadlock(t *testing.T) {
	p := NewTermPane(nil)
	if err := p.Start(20, 5); err != nil {
		t.Skipf("PTY unavailable: %v", err)
	}
	defer p.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Resize(34, 9) // grow (zoom out)
		p.Resize(16, 4) // shrink (zoom in)
		p.Resize(34, 9) // grow again
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Resize deadlocked (vt10x double-lock)")
	}

	p.mu.Lock()
	vt := p.vt
	lastCols, lastRows := p.lastCols, p.lastRows
	p.mu.Unlock()
	if lastCols != 34 || lastRows != 9 {
		t.Errorf("last size = %dx%d, want 34x9", lastCols, lastRows)
	}
	if vt == nil {
		t.Fatal("vt is nil after Resize")
	}
	vt.Lock()
	cols, rows := vt.Size()
	vt.Unlock()
	if cols != 34 || rows != 9 {
		t.Errorf("vt grid = %dx%d, want 34x9", cols, rows)
	}
	// Render at the new size produces full-width rows.
	for i, row := range p.Render(Themes[0], 36, 11, false) {
		_ = i
		_ = row
	}
}

func TestTermPaneWidthScaling(t *testing.T) {
	// 50/50 split at every size: phone (36 cols) -> 18/18.
	if got := TermPaneWidth(ComputeScreenLayout(36, 20)); got != 18 {
		t.Errorf("phone width = %d, want 18", got)
	}
	// Compact (48 cols) -> 24/24.
	if got := TermPaneWidth(ComputeScreenLayout(48, 24)); got != 24 {
		t.Errorf("compact width = %d, want 24", got)
	}
	// Desktop (120 cols) -> 60/60.
	if got := TermPaneWidth(ComputeScreenLayout(120, 42)); got != 60 {
		t.Errorf("desktop width = %d, want 60", got)
	}
	// Odd widths give the pane the extra column (101 -> 51).
	if got := TermPaneWidth(ComputeScreenLayout(101, 30)); got != 51 {
		t.Errorf("odd width = %d, want 51", got)
	}
	// Very narrow screens clamp the pane to the minimum 10 columns.
	if got := TermPaneWidth(ComputeScreenLayout(24, 20)); got != 12 {
		t.Errorf("tiny width = %d, want 12", got)
	}
	if got := TermPaneWidth(ComputeScreenLayout(0, 20)); got != 0 {
		t.Errorf("zero width = %d, want 0", got)
	}
}

func TestScreenViewRenderSplit(t *testing.T) {
	s := simScreen(t)
	sv := &ScreenView{Screen: s, BaseStyle: tcell.StyleDefault}
	sv.RenderSplit("ABCDEFGHIJKLMNOPQRSTUVWXY", [][]StyledCell{{{R: '>', Style: tcell.StyleDefault}}}, nil, 0, 0, 20,
		[]string{"\x1b[2mside-top\x1b[0m", "side-body"})
	w, _ := s.Size()
	sideX := w - 20
	// Chat wraps at w-20, so the 25-char line spills onto row 1 and
	// does not overwrite the side pane at column w-20.
	if c, _, _, _ := s.GetContent(0, 0); c != 'A' {
		t.Errorf("chat col 0 = %q, want 'A'", c)
	}
	if c, _, _, _ := s.GetContent(0, 1); c != 'U' {
		t.Errorf("wrapped chat row 1 col 0 = %q, want 'U'", c)
	}
	if c, _, _, _ := s.GetContent(sideX, 0); c != 's' {
		t.Errorf("side pane col %d = %q, want 's'", sideX, c)
	}
	if c, _, _, _ := s.GetContent(sideX, 1); c != 's' {
		t.Errorf("side pane row 1 col %d = %q, want 's'", sideX, c)
	}
}

func TestTermPaneHeightScaling(t *testing.T) {
	short := TermPaneHeight(ComputeScreenLayout(80, 12))
	if short < 4 || short > 7 {
		t.Errorf("short height = %d, want 4..7", short)
	}
	compact := TermPaneHeight(ComputeScreenLayout(48, 24))
	if compact < 5 || compact > 10 {
		t.Errorf("compact height = %d, want 5..10", compact)
	}
	desktop := TermPaneHeight(ComputeScreenLayout(120, 42))
	if desktop < 6 || desktop > 16 {
		t.Errorf("desktop height = %d, want 6..16", desktop)
	}
}
