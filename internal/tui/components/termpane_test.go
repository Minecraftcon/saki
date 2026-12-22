package components

import (
	"strings"
	"testing"
)

func TestTermPaneAppendAndRender(t *testing.T) {
	p := NewTermPane(nil)
	p.appendOutput("hello\nworld\nfoo\rbar")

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
}
