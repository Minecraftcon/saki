package tui

import (
	"strings"
	"testing"

	"saki/internal/tui/components"
)

func TestShortModelName(t *testing.T) {
	cases := []struct {
		model string
		max   int
		want  string
	}{
		{"nvidia/nemotron-3.5-super-vl-120b-a12b", 100, "nemotron-3.5-super-vl-120b-a12b"}, // vendor prefix dropped
		{"gpt-4o-mini", 100, "gpt-4o-mini"},
		{"models/gemini-2.5-flash", 100, "gemini-2.5-flash"},
		{"nvidia/nemotron-3.5-super-vl-120b-a12b", 12, "nemot…b-a12b"}, // middle-truncated to exactly 12
		{"abcdefghij", 5, "ab…ij"},
		{"abcdefghij", 1, "…"},
		{"abcdefghij", 0, ""},
	}
	for _, c := range cases {
		got := shortModelName(c.model, c.max)
		if got != c.want {
			t.Errorf("shortModelName(%q,%d) = %q, want %q", c.model, c.max, got, c.want)
		}
		if c.max > 0 && len([]rune(got)) > c.max {
			t.Errorf("shortModelName(%q,%d) overflowed: %q (%d runes)", c.model, c.max, got, len([]rune(got)))
		}
	}
}

func TestFormatTokenCountAndPercent(t *testing.T) {
	toks := map[int]string{0: "0", 950: "950", 1000: "1k", 54300: "54.3k", 65000: "65k", 1000000: "1M", 1500000: "1.5M", 128000: "128k"}
	for in, want := range toks {
		if got := formatTokenCount(in); got != want {
			t.Errorf("formatTokenCount(%d) = %q, want %q", in, got, want)
		}
	}
	pcts := map[float64]string{0: "0%", 0.004: "0.4%", 0.05: "5%", 0.4615: "46%", 0.85: "85%", 1.0: "100%", 3.12: "312%"}
	for in, want := range pcts {
		if got := formatPercent(in); got != want {
			t.Errorf("formatPercent(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestStatusLineLayout(t *testing.T) {
	th := components.ThemeByName("default")
	model := "nvidia/nemotron-3.5-super-vl-120b-a12b"

	// Wide: full short name left, usage right-aligned, exact width.
	line := visible(statusLine(th, model, 120, 30000, 65000, 30000.0/65000))
	if n := len([]rune(line)); n != 120 {
		t.Errorf("width120 visible len = %d, want 120: %q", n, line)
	}
	if !strings.HasPrefix(line, "nemotron-3.5-super-vl-120b-a12b") {
		t.Errorf("wide: short model should lead: %q", line)
	}
	if !strings.HasSuffix(line, "46% · 30k/65k tokens") {
		t.Errorf("wide: usage should be right-aligned: %q", line)
	}

	// Narrow: model middle-truncates dynamically, usage stays intact/right.
	line = visible(statusLine(th, model, 44, 9000, 128000, 9000.0/128000))
	if n := len([]rune(line)); n != 44 {
		t.Errorf("width44 visible len = %d, want 44: %q", n, line)
	}
	if !strings.Contains(line, "…") || !strings.HasSuffix(line, "7% · 9k/128k tokens") {
		t.Errorf("narrow: want elided model + intact right side: %q", line)
	}

	// Tiny: model omitted entirely, usage still shown.
	line = visible(statusLine(th, model, 20, 100, 65000, 100.0/65000))
	if !strings.Contains(line, "tokens") || strings.Contains(line, "nemotron") {
		t.Errorf("tiny: want usage only, got %q", line)
	}
}
