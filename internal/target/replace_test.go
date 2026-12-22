package target

import (
	"strings"
	"testing"
)

func TestApplyReplacementsPartialBatchAndTiers(t *testing.T) {
	src := "package main\n\nfunc hello() {\n\tprintln(\"hi\")\n}\n\nfunc dup() {}\nfunc dup() {}\n"
	reps := []ReplacementSpec{
		// Exact match -> succeeds
		{Target: `println("hi")`, Replacement: `println("hello")`},
		// Ambiguous match -> fails without aborting batch
		{Target: `func dup() {}`, Replacement: `func other() {}`},
		// Missing match with close line -> actionable hint
		{Target: "func hello() {\n\tprintln(\"nope\")\n}", Replacement: "noop"},
	}

	out, total, _, outcomes := ApplyReplacements(src, reps)
	if total != 1 {
		t.Fatalf("total applied = %d, want 1", total)
	}
	if !strings.Contains(out, `println("hello")`) {
		t.Errorf("expected first edit to be applied, got:\n%s", out)
	}
	if outcomes[0].Err != "" || outcomes[0].Mode != "exact" {
		t.Errorf("outcome[0] = %+v, want exact success", outcomes[0])
	}
	if !strings.Contains(outcomes[1].Err, "ambiguous target") || !strings.Contains(outcomes[1].Err, "lines 7, 8") {
		t.Errorf("outcome[1] = %+v, want ambiguous line hint", outcomes[1])
	}
	if !strings.Contains(outcomes[2].Err, "closest match at lines") {
		t.Errorf("outcome[2] = %+v, want closest match hint", outcomes[2])
	}
}

func TestApplyReplacementsIndentFlexAndReplaceAll(t *testing.T) {
	src := "if ok {\n    doWork()\n    done()\n}\n"
	out, total, _, outcomes := ApplyReplacements(src, []ReplacementSpec{
		{Target: "doWork()\ndone()", Replacement: "step1()\nstep2()"},
	})
	if total != 1 || outcomes[0].Mode != "indent-flex" {
		t.Fatalf("got total=%d outcome=%+v", total, outcomes[0])
	}
	if !strings.Contains(out, "    step1()\n    step2()") {
		t.Errorf("indentation not preserved:\n%s", out)
	}

	dup := "a = 1\na = 1\n"
	out2, total2, _, _ := ApplyReplacements(dup, []ReplacementSpec{
		{Target: "a = 1", Replacement: "a = 2", ReplaceAll: true},
	})
	if total2 != 2 || strings.Contains(out2, "a = 1") {
		t.Errorf("replace_all failed: total=%d out=%q", total2, out2)
	}
}
