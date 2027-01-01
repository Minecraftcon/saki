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

	inspect := buildTools(ModeInspect, reg)
	inspectNames := map[string]bool{}
	for _, td := range inspect {
		inspectNames[td.Name] = true
	}
	for _, want := range []string{"read_file", "list_dir", "run_command", "plan_create", "plan_update", "enter_edit_mode", "schedule", "finish_response"} {
		if !inspectNames[want] {
			t.Fatalf("ModeInspect missing %s", want)
		}
	}
	for _, forbid := range []string{"write_file", "multi_replace_in_file", "http_request", "set_session_name"} {
		if inspectNames[forbid] {
			t.Fatalf("ModeInspect must not expose %s", forbid)
		}
	}

	edit := buildTools(ModeEdit, reg)
	editNames := map[string]bool{}
	for _, td := range edit {
		editNames[td.Name] = true
	}
	for _, want := range []string{"read_file", "write_file", "multi_replace_in_file", "run_command", "http_request", "schedule", "finish_response"} {
		if !editNames[want] {
			t.Fatalf("ModeEdit missing %s", want)
		}
	}
	if editNames["set_session_name"] {
		t.Fatalf("ModeEdit must not expose set_session_name")
	}
	if editNames["list_dir"] {
		t.Fatalf("ModeEdit must not expose list_dir when run_command is available")
	}
	if editNames["enter_edit_mode"] {
		t.Fatalf("ModeEdit must not expose enter_edit_mode")
	}
	if editNames["plan_create"] || editNames["plan_update"] {
		t.Fatalf("ModeEdit must not expose plan_create/plan_update")
	}
}

func TestPlanStateLifecycle(t *testing.T) {
	ps := CreatePlan([]string{"ONE", "Two", "Step 3"})
	if len(ps.Steps) != 3 || ps.Steps[0].Status != PlanStepRunning || ps.Steps[1].Status != PlanStepPending {
		t.Fatalf("unexpected initial plan state: %+v", ps.Steps)
	}
	if err := ps.UpdateStep(1, PlanStepDone, "Step info"); err != nil {
		t.Fatalf("UpdateStep(1, done): %v", err)
	}
	if ps.Steps[0].Status != PlanStepDone || ps.Steps[0].Info != "Step info" || ps.Steps[1].Status != PlanStepRunning {
		t.Fatalf("unexpected plan state after step 1 done: %+v", ps.Steps)
	}
	if sys := ps.FormatForSystem(); sys == "" {
		t.Fatal("FormatForSystem returned empty string")
	}
}
