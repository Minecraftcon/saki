package components

import (
	"strings"
	"testing"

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
