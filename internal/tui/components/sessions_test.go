package components

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func simSessionScreen(t *testing.T, w, h int) tcell.SimulationScreen {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	s.SetSize(w, h)
	t.Cleanup(s.Fini)
	return s
}

func TestManageSessionsMultiselectAndActions(t *testing.T) {
	entries := []SessionEntry{
		{ID: "s1", Name: "first", UpdatedAt: "2026-12-23 10:00:00", Active: true},
		{ID: "s2", Name: "second", UpdatedAt: "2026-12-23 09:00:00"},
		{ID: "s3", Name: "third", UpdatedAt: "2026-12-23 08:00:00"},
	}

	// Alt+Space selects s1 (entering edit mode), Down+Space selects s2, Alt+D triggers bulk delete of [s1, s2].
	s := simSessionScreen(t, 80, 20)
	s.InjectKey(tcell.KeyRune, ' ', tcell.ModAlt)
	s.InjectKey(tcell.KeyDown, 0, tcell.ModNone)
	s.InjectKey(tcell.KeyRune, ' ', tcell.ModNone)
	s.InjectKey(tcell.KeyRune, 'd', tcell.ModAlt)

	act := TcellManageSessions(s, "Sessions", entries)
	if act.Kind != "delete" || len(act.IDs) != 2 || act.IDs[0] != "s1" || act.IDs[1] != "s2" {
		t.Fatalf("bulk delete action = %+v, want delete [s1 s2]", act)
	}

	// Down + Alt+R triggers rename of s2.
	s2 := simSessionScreen(t, 80, 20)
	s2.InjectKey(tcell.KeyDown, 0, tcell.ModNone)
	s2.InjectKey(tcell.KeyRune, 'r', tcell.ModAlt)
	act2 := TcellManageSessions(s2, "Sessions", entries)
	if act2.Kind != "rename" || act2.ID != "s2" {
		t.Fatalf("rename action = %+v, want rename s2", act2)
	}

	// Typing "third" filters to s3, then Enter resumes s3.
	s3 := simSessionScreen(t, 80, 20)
	for _, r := range "third" {
		s3.InjectKey(tcell.KeyRune, r, tcell.ModNone)
	}
	s3.InjectKey(tcell.KeyEnter, 0, tcell.ModNone)
	act3 := TcellManageSessions(s3, "Sessions", entries)
	if act3.Kind != "resume" || act3.ID != "s3" {
		t.Fatalf("search+resume action = %+v, want resume s3", act3)
	}
}
