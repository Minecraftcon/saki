package agent

import (
	"testing"

	"saki/internal/llm"
)

func TestBuildToolsModes(t *testing.T) {
	reg := []llm.ToolDef{
		{Name: "read_file"},
		{Name: "list_dir"},
		{Name: "write_file"},
		{Name: "multi_replace_in_file"},
		{Name: "run_command"},
		{Name: "http_request"},
	}

	inspect := buildTools(ModeInspect, reg, false)
	inspectNames := map[string]bool{}
	for _, td := range inspect {
		inspectNames[td.Name] = true
	}
	for _, want := range []string{"read_file", "list_dir", "run_command", "enter_edit_mode", "finish_response"} {
		if !inspectNames[want] {
			t.Fatalf("ModeInspect missing %s", want)
		}
	}
	for _, forbid := range []string{"write_file", "multi_replace_in_file", "http_request"} {
		if inspectNames[forbid] {
			t.Fatalf("ModeInspect must not expose %s", forbid)
		}
	}

	edit := buildTools(ModeEdit, reg, true)
	editNames := map[string]bool{}
	for _, td := range edit {
		editNames[td.Name] = true
	}
	for _, want := range []string{"read_file", "write_file", "multi_replace_in_file", "run_command", "http_request", "finish_response", "set_session_name"} {
		if !editNames[want] {
			t.Fatalf("ModeEdit missing %s", want)
		}
	}
	if editNames["list_dir"] {
		t.Fatalf("ModeEdit must not expose list_dir when run_command is available")
	}
	if editNames["enter_edit_mode"] {
		t.Fatalf("ModeEdit must not expose enter_edit_mode")
	}
}
