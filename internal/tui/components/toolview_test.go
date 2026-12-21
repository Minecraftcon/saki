package components

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestToolStatusLabel(t *testing.T) {
	cases := []struct{ name, args, want string }{
		{"run_command", `{"command":"sleep 10"}`, "Running sleep 10"},
		{"read_file", `{"path":"a/b.go"}`, "Reading a/b.go"},
		{"write_file", `{"path":"a/b.go"}`, "Writing a/b.go"},
		{"multi_replace_in_file", `{"path":"a/b.go"}`, "Editing a/b.go"},
		{"list_dir", `{"path":"."}`, "Listing ."},
		{"http_request", `{"url":"http://x.test/"}`, "Requesting http://x.test/"},
		{"some_tool", `{"path":"p"}`, "some_tool p"},
		{"finish_response", `{"text":"hi"}`, ""},
		{"set_session_name", `{"session_name":"x"}`, ""},
		{"run_command", `{}`, "Running"},
	}
	for _, tc := range cases {
		if got := ToolStatusLabel(tc.name, json.RawMessage(tc.args)); got != tc.want {
			t.Errorf("ToolStatusLabel(%q,%s) = %q, want %q", tc.name, tc.args, got, tc.want)
		}
	}
}

func rowText(cells []StyledCell) string {
	var sb strings.Builder
	for _, c := range cells {
		sb.WriteRune(c.R)
	}
	return sb.String()
}

func blankRow(cells []StyledCell) bool {
	return strings.TrimSpace(rowText(cells)) == ""
}

// TestDiffFitsNarrowTerminals: a diff built for the actual (Termux-sized)
// width must render one screen row per diff line -- no phantom blank
// continuation rows from trailing padding wrapping, tabs included.
func TestDiffFitsNarrowTerminals(t *testing.T) {
	result := "applied 1 replacement(s) in x.go\n---diff---\n  ctx unchanged\n- \told line\n+ \tnew line here\n  tail"
	args := json.RawMessage(`{"path":"x.go"}`)
	theme := ThemeByName("default")
	for _, w := range []int{80, 40, 30, 20, 12} {
		block := FormatToolResultBlock("multi_replace_in_file", args, result, false, theme, w)
		rows := WrapStyledLines(block, w, tcell.StyleDefault)
		// header + 4 diff lines + footer (trailing "" from final \n)
		want := 1 + 4 + 1 + 1
		if len(rows) != want {
			t.Errorf("w=%d: %d rows, want %d", w, len(rows), want)
		}
		for i, r := range rows {
			if len(r) > w {
				t.Errorf("w=%d row %d: %d cells > width", w, i, len(r))
			}
			if i > 0 && i < len(rows)-1 && blankRow(r) {
				t.Errorf("w=%d row %d: phantom blank row %q", w, i, rowText(r))
			}
		}
	}
}

// TestWrapDropsPaddingRemainder: even if a block was built for a wider
// terminal than the current one (stale width after resize), wrapping
// must not emit all-space continuation rows from diff padding.
func TestWrapDropsPaddingRemainder(t *testing.T) {
	result := "applied 1 replacement(s) in x.go\n---diff---\n- short\n+ also short\n  ctx"
	args := json.RawMessage(`{"path":"x.go"}`)
	block := FormatToolResultBlock("multi_replace_in_file", args, result, false, ThemeByName("default"), 80)
	for _, w := range []int{40, 30} {
		rows := WrapStyledLines(block, w, tcell.StyleDefault)
		for i, r := range rows {
			if len(r) > 0 && blankRow(r) {
				t.Errorf("w=%d row %d: blank continuation row %q", w, i, rowText(r))
			}
		}
	}
}
