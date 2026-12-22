package tui

import "testing"

func TestTouchFocusAction(t *testing.T) {
	// Side-by-side layout: chat on columns 0..59, terminal side pane on
	// columns 60..99 full height; prompt sits at rows 8..11 on the left.
	prompt := touchRegion{left: 0, right: 60, top: 8, bot: 11}
	term := touchRegion{left: 60, right: 100, top: 0, bot: 20}

	if got := touchFocusAction(70, 15, true, term, prompt); got != "term" {
		t.Errorf("tap in term = %q, want term", got)
	}
	if got := touchFocusAction(20, 9, true, term, prompt); got != "chat" {
		t.Errorf("tap in prompt = %q, want chat", got)
	}
	if got := touchFocusAction(20, 3, true, term, prompt); got != "chat" {
		t.Errorf("tap in chat transcript while term open = %q, want chat", got)
	}
	if got := touchFocusAction(20, 15, false, touchRegion{}, prompt); got != "" {
		t.Errorf("tap below prompt when term closed = %q, want empty", got)
	}
	if got := touchFocusAction(20, 9, false, touchRegion{}, prompt); got != "chat" {
		t.Errorf("tap in prompt when term closed = %q, want chat", got)
	}
}
