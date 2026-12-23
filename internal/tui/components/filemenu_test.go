package components

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestFileQuickMenuNavAndEnter(t *testing.T) {
	m := &FileQuickMenu{
		Pos:        QuickMenuBelow,
		MaxVisible: 8,
		Entries: []FileEntry{
			{Path: "README.md"},
			{Path: "go.mod"},
			{Path: "main.go"},
		},
	}
	var got FileEntry
	m.OnSelect = func(e FileEntry) { got = e }

	// Down moves to index 1 (go.mod).
	consumed, done := m.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
	if !consumed || done || m.Index != 1 {
		t.Fatalf("Down: consumed=%v done=%v idx=%d, want true false 1", consumed, done, m.Index)
	}

	// Enter selects go.mod.
	consumed, done = m.HandleKey(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if !consumed || !done || got.Path != "go.mod" {
		t.Fatalf("Enter: consumed=%v done=%v got=%+v, want true true go.mod", consumed, done, got)
	}
}
