package tui

import (
	"regexp"
	"strings"
	"testing"

	"saki/internal/tui/components"
)

var testANSIEscape = regexp.MustCompile("\x1b\\[[0-9;]*m")

func visible(s string) string { return testANSIEscape.ReplaceAllString(s, "") }

func testApp() *app {
	return &app{
		theme:        components.ThemeByName("default"),
		ui:           components.NewManager(),
		settingsVals: map[string]any{},
	}
}

func TestCompactionBlockStringCenteredFullWidth(t *testing.T) {
	ap := testApp()
	const w = 80
	block := ap.compactionBlockString("## Goal\nfind the **needle**", w, true)
	lines := strings.Split(block, "\n")
	if len(lines) < 3 {
		t.Fatalf("block lines = %d:\n%s", len(lines), block)
	}
	header := visible(lines[0])
	footer := visible(lines[len(lines)-1])

	if n := len([]rune(header)); n != w {
		t.Errorf("header visible width = %d, want %d: %q", n, w, header)
	}
	if n := len([]rune(footer)); n != w || strings.Trim(footer, "─") != "" {
		t.Errorf("footer should be %d dashes, got %d runes: %q", w, n, footer)
	}
	idx := strings.Index(header, "compaction")
	leftDashes := len([]rune(header[:idx]))
	rightDashes := len([]rune(header[idx+len("compaction"):]))
	if abs(leftDashes-rightDashes) > 2 {
		t.Errorf("title not centered: left=%d right=%d header=%q", leftDashes, rightDashes, header)
	}
	if !strings.HasPrefix(header, "─") || !strings.HasSuffix(header, "─") {
		t.Errorf("header should span edge to edge with rules: %q", header)
	}

	// Final block is markdown-rendered: heading text present, raw ** gone.
	body := visible(block)
	if !strings.Contains(body, "Goal") || !strings.Contains(body, "needle") {
		t.Errorf("markdown body missing content:\n%s", body)
	}
	if strings.Contains(body, "**") {
		t.Errorf("markdown markers should be rendered away:\n%s", body)
	}
}

func TestCompactionBlockStringLiveRawAndNarrow(t *testing.T) {
	ap := testApp()
	// Live (streaming) block: raw text preserved verbatim.
	live := visible(ap.compactionBlockString("raw ## stream", 60, false))
	if !strings.Contains(live, "raw ## stream") {
		t.Errorf("live block should carry raw streamed text:\n%s", live)
	}
	lines := strings.Split(live, "\n")
	if n := len([]rune(lines[0])); n != 60 {
		t.Errorf("live header width = %d, want 60", n)
	}
	// Narrow widths still produce a sane block (no panic, title present).
	narrow := visible(ap.compactionBlockString("x", 18, true))
	if !strings.Contains(narrow, "compaction") {
		t.Errorf("narrow block missing title:\n%s", narrow)
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
