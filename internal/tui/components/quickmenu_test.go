package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// stripANSI measures visible width using the package's existing ansiRe.
func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

func TestOutsideWriteQuickMenuKeys(t *testing.T) {
	var actions []string
	m := &OutsideWriteQuickMenu{
		Pos:   QuickMenuBelow,
		Path:  "/home/u/other/project/file.txt",
		Index: 1, // No — safe default
		OnAction: func(action string, _ *OutsideWriteQuickMenu) {
			actions = append(actions, action)
		},
	}
	down := tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)
	up := tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone)
	enter := tcell.NewEventKey(tcell.KeyEnter, '\r', tcell.ModNone)
	esc := tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)

	// ↑ then Enter from No(1) -> Yes(0) allow_once
	if c, d := m.HandleKey(up); !c || d {
		t.Fatalf("up consumed=%v done=%v", c, d)
	}
	if _, d := m.HandleKey(enter); !d {
		t.Fatal("enter should finish")
	}
	if len(actions) != 1 || actions[0] != "allow_once" {
		t.Fatalf("actions = %v, want [allow_once]", actions)
	}

	// Down twice from No(1) -> Don't ask again, No(3)
	m.Index = 1
	m.HandleKey(down)
	m.HandleKey(down)
	m.HandleKey(down) // clamped at last option
	m.HandleKey(enter)
	if actions[len(actions)-1] != "deny_always" {
		t.Fatalf("want deny_always, got %v", actions)
	}

	// Digit jump-confirm: '3' -> allow_always
	m.HandleKey(tcell.NewEventKey(tcell.KeyRune, '3', tcell.ModNone))
	if actions[len(actions)-1] != "allow_always" {
		t.Fatalf("want allow_always via digit, got %v", actions)
	}

	// Esc denies once regardless of selection.
	m.Index = 0
	if _, d := m.HandleKey(esc); !d {
		t.Fatal("esc should finish")
	}
	if actions[len(actions)-1] != "deny_once" {
		t.Fatalf("want deny_once on esc, got %v", actions)
	}
}

func TestOutsideWriteQuickMenuRender(t *testing.T) {
	th := ThemeByName("default")
	m := &OutsideWriteQuickMenu{Pos: QuickMenuBelow, Path: "/home/u/other/project/file.txt", Index: 2}
	lines := m.Render(th, 80)
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"Outside workspace write", "file.txt", "Yes", "No", "Don't ask again, Yes", "Don't ask again, No", "Esc: No"} {
		if !strings.Contains(joined, want) {
			t.Errorf("render missing %q:\n%s", want, joined)
		}
	}
	if !strings.Contains(joined, "▸") {
		t.Errorf("selected marker missing:\n%s", joined)
	}
	// Long paths clamp instead of overflowing the width. Measure visible
	// width (ANSI escapes don't count) via the same stripping the TUI does.
	m.Path = "/very/long/" + strings.Repeat("segment/", 30) + "file.txt"
	for _, ln := range m.Render(th, 60) {
		visible := stripANSI(ln)
		if len([]rune(visible)) > 64 {
			t.Errorf("visible line too long (%d runes > 64): %q", len([]rune(visible)), visible)
		}
	}
}
