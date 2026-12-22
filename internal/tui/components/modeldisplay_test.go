package components

import (
	"strings"
	"testing"
)

func TestClassifyTerm(t *testing.T) {
	tests := []struct {
		term string
		want TermClass
	}{
		{"", TermDumb},
		{"dumb", TermDumb},
		{"DUMB", TermDumb},
		{"linux", TermBasic},
		{"vt100", TermBasic},
		{"ansi", TermBasic},
		{"xterm-256color", TermRich},
		{"xterm-kitty", TermRich},
		{"tmux-256color", TermRich},
	}
	for _, tc := range tests {
		if got := ClassifyTerm(tc.term); got != tc.want {
			t.Errorf("ClassifyTerm(%q) = %v, want %v", tc.term, got, tc.want)
		}
	}
}

func TestShortenModelName(t *testing.T) {
	if got := ShortenModelName("nvidia/nemotron-3.5-super-vl-120b-a12b"); got != "nemotron-3.5-super-vl-120b-a12b" {
		t.Errorf("got %q", got)
	}
	if got := ShortenModelName("gpt-4o"); got != "gpt-4o" {
		t.Errorf("got %q", got)
	}
}

func TestFormatModelName(t *testing.T) {
	model := "nvidia/nemotron-3.5-super-vl-120b-a12b"

	// Wide + rich term -> full model name
	if got := FormatModelName(model, ComputeScreenLayout(120, 40), "xterm-256color", ModelDisplayAuto, 60); got != model {
		t.Errorf("wide rich: got %q, want %q", got, model)
	}
	// Wide + rich term, tight budget -> shortens by stripping prefix
	if got := FormatModelName(model, ComputeScreenLayout(120, 40), "xterm-256color", ModelDisplayAuto, 32); got != "nemotron-3.5-super-vl-120b-a12b" {
		t.Errorf("wide tight: got %q", got)
	}
	// Compact width -> short name
	if got := FormatModelName(model, ComputeScreenLayout(52, 24), "xterm-256color", ModelDisplayAuto, 35); got != "nemotron-3.5-super-vl-120b-a12b" {
		t.Errorf("compact: got %q", got)
	}
	// Basic term -> short name even on wide screen
	if got := FormatModelName(model, ComputeScreenLayout(120, 40), "linux", ModelDisplayAuto, 60); got != "nemotron-3.5-super-vl-120b-a12b" {
		t.Errorf("basic term: got %q", got)
	}
	// Dumb term -> hidden
	if got := FormatModelName(model, ComputeScreenLayout(120, 40), "dumb", ModelDisplayAuto, 60); got != "" {
		t.Errorf("dumb term: got %q, want empty", got)
	}
	// Tiny + narrow budget -> hidden
	if got := FormatModelName(model, ComputeScreenLayout(36, 18), "xterm-256color", ModelDisplayAuto, 10); got != "" {
		t.Errorf("tiny narrow: got %q, want empty", got)
	}
	// Explicit hidden mode -> hidden
	if got := FormatModelName(model, ComputeScreenLayout(120, 40), "xterm-256color", ModelDisplayHidden, 60); got != "" {
		t.Errorf("hidden mode: got %q, want empty", got)
	}
	// Clamping never exceeds maxWidth
	got := FormatModelName(model, ComputeScreenLayout(120, 40), "xterm-256color", ModelDisplayAuto, 16)
	if len([]rune(got)) > 16 || !strings.HasSuffix(got, "…") {
		t.Errorf("clamp 16: got %q (len %d)", got, len([]rune(got)))
	}
}

func TestRenderModelNameThemeMatched(t *testing.T) {
	th := Themes[0]
	got := RenderModelName(th, "openai/gpt-4o", ComputeScreenLayout(100, 30), "xterm-256color", ModelDisplayAuto, 40)
	if !strings.HasPrefix(got, th.Dim) || !strings.HasSuffix(got, Reset) || !strings.Contains(got, "openai/gpt-4o") {
		t.Errorf("unexpected styled output: %q", got)
	}
}
