package tui

import (
	"strings"
	"testing"

	"saki/internal/agent"
	"saki/internal/llm"
	"saki/internal/tui/components"
)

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

// The under-chatbox status line shows context usage only, right-aligned;
// the model name lives in the banner and must not appear here.
func TestStatusLineLayout(t *testing.T) {
	th := components.ThemeByName("default")

	line := visible(statusLine(th, 120, 30000, 65000, 30000.0/65000))
	if n := len([]rune(line)); n != 120 {
		t.Errorf("width120 visible len = %d, want 120: %q", n, line)
	}
	if !strings.HasSuffix(line, "46% · 30k/65k tokens") {
		t.Errorf("wide: usage should be right-aligned: %q", line)
	}
	if strings.Contains(line, "nemotron") {
		t.Errorf("wide: model name must not appear in status line: %q", line)
	}

	line = visible(statusLine(th, 44, 9000, 128000, 9000.0/128000))
	if n := len([]rune(line)); n != 44 {
		t.Errorf("width44 visible len = %d, want 44: %q", n, line)
	}
	if !strings.HasSuffix(line, "7% · 9k/128k tokens") {
		t.Errorf("narrow: usage should be right-aligned intact: %q", line)
	}

	// Tiny widths: usage text is returned unpadded (the renderer clips
	// rows to the screen width).
	line = visible(statusLine(th, 20, 100, 65000, 100.0/65000))
	if !strings.Contains(line, "tokens") {
		t.Errorf("tiny: want usage text, got %q", line)
	}
}

func TestLiveTurnTokensAndRemoteContextUsage(t *testing.T) {
	ap := &app{
		sessionID:   "s1",
		remote:      &remoteAPI{},
		remoteActiveModel: "test-model",
		remoteSession: &agent.Session{
			ID: "s1",
			Messages: []llm.Message{
				{Role: llm.RoleUser, Content: strings.Repeat("a", 400)}, // ~104 tokens
			},
		},
		remoteUsage: &remoteUsage{Limit: 1000},
	}

	used0, limit0, ratio0 := ap.contextUsage()
	if used0 != 104 || limit0 != 1000 || ratio0 <= 0.10 {
		t.Fatalf("baseline = (%d, %d, %.3f)", used0, limit0, ratio0)
	}

	// Simulate streaming deltas + tool call/result mid-run before daemon
	// session refresh lands.
	ap.handleAgentEvent(agent.Event{Type: "assistant_delta", Content: strings.Repeat("b", 400)})
	ap.handleAgentEvent(agent.Event{Type: "tool_result", ToolName: "run_command", ToolResult: strings.Repeat("c", 200)})

	used1, limit1, ratio1 := ap.contextUsage()
	if used1 <= used0 || limit1 != 1000 || ratio1 <= ratio0 {
		t.Errorf("expected live token increase: before=%d after=%d", used0, used1)
	}

	// When remoteSession is temporarily nil while fetching, cached usage
	// must not drop to 0.
	ap.remoteSession = nil
	used2, limit2, _ := ap.contextUsage()
	if used2 != used1 || limit2 != 1000 {
		t.Errorf("expected preserved usage during fetch: got (%d, %d), want (%d, 1000)", used2, limit2, used1)
	}
}
