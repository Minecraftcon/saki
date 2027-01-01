package tui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"saki/internal/agent"
	"saki/internal/tui/components"
)

func TestCollapsibleReasoningToggle(t *testing.T) {
	ap := &app{theme: components.ThemeByName("default")}
	ap.appendReasoningBlock("secret thought body line", 3)

	resolved := ap.partsString(80)
	// ("Thought" itself is gradient-split per-rune with ANSI codes,
	// so assert on the contiguous meta/hint text instead.)
	if !strings.Contains(resolved, "tokens") {
		t.Errorf("collapsed reasoning render wrong: %q", resolved)
	}
	if strings.Contains(resolved, "secret thought body") {
		t.Errorf("collapsed reasoning leaks body: %q", resolved)
	}
	_, spans := ap.assembleParts(80)
	if len(spans) != 1 {
		t.Fatalf("spans = %v, want 1", spans)
	}

	ap.toggleBlock(spans[0].id)
	resolved = ap.partsString(80)
	if !strings.Contains(resolved, "secret thought body") {
		t.Errorf("expanded reasoning render wrong: %q", resolved)
	}

	// Toggling again collapses it.
	ap.toggleBlock(spans[0].id)
	resolved = ap.partsString(80)
	if strings.Contains(resolved, "secret thought body") {
		t.Errorf("re-collapsed reasoning leaks body: %q", resolved)
	}

	// Global Ctrl+O default applies when no override exists.
	ap2 := &app{theme: components.ThemeByName("default"), expanded: true}
	ap2.appendReasoningBlock("globally expanded body", 1)
	resolved = ap2.partsString(80)
	if !strings.Contains(resolved, "globally expanded body") {
		t.Errorf("global expanded default ignored: %q", resolved)
	}
}

func TestCollapsibleToolToggle(t *testing.T) {
	ap := &app{theme: components.ThemeByName("default")}
	args := json.RawMessage(`{"command":"echo hi"}`)
	if !ap.appendToolBlock("run_command", args, "line-one\nline-two\n") {
		t.Fatal("run_command not registered as collapsible")
	}
	if ap.appendToolBlock("read_file", json.RawMessage(`{}`), "content") {
		t.Error("read_file unexpectedly collapsible")
	}

	resolved := ap.partsString(80)
	if !strings.Contains(resolved, "Ran") || strings.Contains(resolved, "line-one") {
		t.Errorf("collapsed command render wrong: %q", resolved)
	}

	_, toolSpans := ap.assembleParts(80)
	ap.toggleBlock(toolSpans[0].id)
	resolved = ap.partsString(80)
	if !strings.Contains(resolved, "line-one") || !strings.Contains(resolved, "line-two") {
		t.Errorf("expanded command render wrong: %q", resolved)
	}
}

func TestAppendModelTextGap(t *testing.T) {
	cases := []struct {
		name  string
		setup string
		want  string
	}{
		{"after tool line", "tool line\n", "tool line\n\nanswer\n\n"},
		{"already blank", "tool line\n\n", "tool line\n\nanswer\n\n"},
		{"no trailing newline", "tool line", "tool line\n\nanswer\n\n"},
		{"empty transcript", "", "answer\n\n"},
	}
	for _, tc := range cases {
		ap := &app{theme: components.ThemeByName("default")}
		if tc.setup != "" {
			ap.appendTranscript(tc.setup)
		}
		ap.appendModelText("answer")
		if got := ap.partsString(80); got != tc.want {
			t.Errorf("%s: transcript = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestAssemblePartsCaching(t *testing.T) {
	ap := &app{theme: components.ThemeByName("default")}
	ap.appendReasoningBlock("cacheable thought body", 2)
	first, _ := ap.assembleParts(80)
	if strings.Contains(first, "cacheable thought body") || !strings.Contains(first, "tokens") {
		t.Fatalf("first assemble should be collapsed header only: %q", first)
	}
	// Collapsed by default: body hidden. Expand via toggle.
	_, spans := ap.assembleParts(80)
	ap.toggleBlock(spans[0].id)
	second := ap.partsString(80)
	if !strings.Contains(second, "cacheable thought body") {
		t.Errorf("after toggle body missing: %q", second)
	}
	// Raw appends coalesce and invalidate the assembly cache.
	ap.appendTranscript("raw-tail\n")
	ap.appendTranscript("more-raw\n")
	if got := ap.partsString(80); !strings.Contains(got, "raw-tail\nmore-raw\n") {
		t.Errorf("raw coalescing broken: %q", got)
	}
	// Reset clears parts but keeps overrides: same reasoning body
	// re-appended stays expanded.
	ap.resetParts()
	if got := ap.partsString(80); got != "" {
		t.Errorf("after reset transcript = %q, want empty", got)
	}
	ap.appendReasoningBlock("cacheable thought body", 2)
	if got := ap.partsString(80); !strings.Contains(got, "cacheable thought body") {
		t.Errorf("override lost across reset: %q", got)
	}
}

func TestLiveReasoningPartLifecycle(t *testing.T) {
	ap := &app{theme: components.ThemeByName("default")}
	ap.handleAgentEvent(agent.Event{Type: "reasoning_delta", Content: "live thought "})
	ap.handleAgentEvent(agent.Event{Type: "reasoning_delta", Content: "body text"})
	if ap.liveReasoning == nil {
		t.Fatal("live reasoning part not created on first delta")
	}
	// Live part is in the parts list and tappable/expandable now,
	// before the reasoning block has finished.
	_, spans := ap.assembleParts(80)
	if len(spans) != 1 {
		t.Fatalf("live spans = %v, want 1", spans)
	}
	ap.toggleBlock(spans[0].id)
	if got := ap.partsString(80); !strings.Contains(got, "live thought body text") {
		t.Errorf("expanded live reasoning missing body: %q", got)
	}
	// Final reasoning event finalizes the same part (no duplicate).
	ap.handleAgentEvent(agent.Event{Type: "reasoning", Content: "live thought body text"})
	if ap.liveReasoning != nil {
		t.Fatal("live reasoning not finalized")
	}
	// A repeated final reasoning event must not duplicate the block.
	ap.handleAgentEvent(agent.Event{Type: "reasoning", Content: "live thought body text"})
	_, spans = ap.assembleParts(80)
	if len(spans) != 1 {
		t.Fatalf("after finalize spans = %v, want exactly 1 reasoning part", spans)
	}
	if got := ap.partsString(80); !strings.Contains(got, "live thought body text") {
		t.Errorf("finalized reasoning lost body/override: %q", got)
	}
}

func TestNoteRunError(t *testing.T) {
	ap := &app{theme: components.ThemeByName("default"), userCancelled: true}
	ap.noteRunError(nil)
	ap.noteRunError(contextCanceled())
	if got := ap.partsString(80); got != "" {
		t.Errorf("nil/user-canceled errors should stay silent, got %q", got)
	}
	ap.userCancelled = false
	apUnexp := &app{theme: components.ThemeByName("default")}
	apUnexp.noteRunError(contextCanceled())
	if got := apUnexp.partsString(80); !strings.Contains(got, "context canceled") {
		t.Errorf("unexpected cancel should surface, got %q", got)
	}
	ap.noteRunError(errBoom{})
	got := ap.partsString(80)
	if !strings.Contains(got, "error: boom") {
		t.Errorf("run error not surfaced: %q", got)
	}
	// Duplicate suppressed while runErrShown is set (error event
	// already showed it, or noteRunError itself just did).
	ap.noteRunError(errBoom{})
	if n := strings.Count(ap.partsString(80), "error: boom"); n != 1 {
		t.Errorf("duplicate run errors surfaced %d times", n)
	}
	// An explicit error event marks the run as shown.
	ap2 := &app{theme: components.ThemeByName("default")}
	ap2.handleAgentEvent(agent.Event{Type: "error", Error: "provider down"})
	ap2.noteRunError(errBoom{})
	if strings.Contains(ap2.partsString(80), "boom") {
		t.Errorf("noteRunError duplicated an error-event run: %q", ap2.partsString(80))
	}
}

type errBoom struct{}

func (errBoom) Error() string { return "boom" }

func contextCanceled() error { return context.Canceled }

func TestMarkerAtRow(t *testing.T) {
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	s.SetSize(40, 10)
	sv := &components.ScreenView{Screen: s, BaseStyle: tcell.StyleDefault}
	ap := &app{theme: components.ThemeByName("default"), sv: sv}
	sv.Render("header a\ncollapsible line\nheader b", nil, nil, 0, 0)
	ap.blockSpans = []collapsibleSpan{{id: "blk1", start: 1, end: 2}}

	if got := ap.markerAtRow(1); got != "blk1" {
		t.Errorf("markerAtRow(1) = %q, want blk1", got)
	}
	if got := ap.markerAtRow(0); got != "" {
		t.Errorf("markerAtRow(0) = %q, want empty", got)
	}
	if got := ap.markerAtRow(5); got != "" {
		t.Errorf("markerAtRow(5) = %q, want empty", got)
	}
}

func TestToolGroupBufferingAndExpand(t *testing.T) {
	ap := &app{theme: components.ThemeByName("default")}
	ap.appendToolGroupItem("read_file", json.RawMessage(`{"path":"a.go"}`), "package a")
	ap.appendToolGroupItem("read_file", json.RawMessage(`{"path":"b.go"}`), "package b")
	ap.appendToolGroupItem("write_file", json.RawMessage(`{"path":"c.go"}`), "wrote 10 bytes")
	ap.appendToolGroupItem("run_command", json.RawMessage(`{"command":"go test"}`), "ok")

	collapsed, spans := ap.assembleParts(80)
	if len(spans) != 1 {
		t.Fatalf("expected 1 collapsible tool group span, got %d", len(spans))
	}
	if !strings.Contains(collapsed, "Read 2 files, wrote 1 file and ran 1 command") {
		t.Fatalf("unexpected collapsed summary: %q", collapsed)
	}
	if strings.Contains(collapsed, "a.go") {
		t.Fatalf("collapsed view should not show individual files: %q", collapsed)
	}

	ap.toggleBlock(spans[0].id)
	expanded := ap.partsString(80)
	if !strings.Contains(expanded, "a.go") || !strings.Contains(expanded, "go test") {
		t.Fatalf("expanded view missing individual tool details: %q", expanded)
	}
}

func TestSimplifiedWorkingPhasesAndToggle(t *testing.T) {
	ap := &app{
		theme:        components.ThemeByName("default"),
		settingsVals: map[string]any{"tools.verbosity": "Simplified", "markdown.enabled": false},
		spinTick:     100,
	}
	ap.handleAgentEvent(agent.Event{Type: "reasoning_delta", Content: "thinking..."})
	if !ap.reasoningActive || ap.liveReasoning != nil {
		t.Fatalf("expected reasoningActive=true without liveReasoning in simplified mode")
	}
	ap.handleAgentEvent(agent.Event{Type: "reasoning", Content: "thinking..."})
	ap.lastArgs = json.RawMessage(`{"command":"ls"}`)
	ap.handleAgentEvent(agent.Event{
		Type:       "tool_result",
		ToolName:   "run_command",
		ToolResult: "ok",
	})
	if ap.turnThoughts != 1 || len(ap.turnToolItems) != 1 {
		t.Fatalf("expected 1 thought and 1 tool item, got %d thoughts, %d tools", ap.turnThoughts, len(ap.turnToolItems))
	}

	ap.toggleBlock("working_live")
	if !ap.expanded {
		t.Fatal("toggleBlock(working_live) did not expand")
	}
	ap.toggleBlock("working_item_0")
	if !ap.workingItemExpanded[0] {
		t.Fatal("toggleBlock(working_item_0) did not expand item 0")
	}

	// Mid-loop assistant message must finalize phase 1 and reset phase 2 counters/timer.
	ap.spinTick = 220
	ap.handleAgentEvent(agent.Event{Type: "assistant", Content: "Let me test it"})
	if ap.turnThoughts != 0 || len(ap.turnToolItems) != 0 || ap.phaseSpinBase != 220 || ap.workingItemExpanded != nil {
		t.Fatalf("mid-loop assistant did not reset phase: thoughts=%d tools=%d base=%d", ap.turnThoughts, len(ap.turnToolItems), ap.phaseSpinBase)
	}
	got := ap.partsString(80)
	if !strings.Contains(got, "Ran 1 command") || !strings.Contains(got, "Let me test it") {
		t.Fatalf("transcript missing finalized phase 1 or assistant text: %q", got)
	}
}
