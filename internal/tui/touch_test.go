package tui

import "testing"

func TestTouchFocusAction(t *testing.T) {
	prompt := touchRegion{top: 8, bot: 11}
	term := touchRegion{top: 11, bot: 21}

	if got := touchFocusAction(15, true, term, prompt); got != "term" {
		t.Errorf("tap in term = %q, want term", got)
	}
	if got := touchFocusAction(9, true, term, prompt); got != "chat" {
		t.Errorf("tap in prompt = %q, want chat", got)
	}
	if got := touchFocusAction(3, true, term, prompt); got != "chat" {
		t.Errorf("tap in transcript while term open = %q, want chat", got)
	}
	if got := touchFocusAction(15, false, touchRegion{}, prompt); got != "" {
		t.Errorf("tap below prompt when term closed = %q, want empty", got)
	}
	if got := touchFocusAction(9, false, touchRegion{}, prompt); got != "chat" {
		t.Errorf("tap in prompt when term closed = %q, want chat", got)
	}
}
