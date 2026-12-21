package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func simScreen(t *testing.T) tcell.SimulationScreen {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	s.SetSize(40, 20)
	t.Cleanup(func() {
		SetOverlayEventSource(nil)
		SetOverlayTheme(Themes[0])
	})
	return s
}

// The theme picker must open on the currently active theme, not index 0
// (pressing Enter immediately used to silently switch to "default").
func TestPickThemeOpensOnActiveTheme(t *testing.T) {
	s := simScreen(t)
	SetOverlayTheme(ThemeByName("nord"))
	SetOverlayEventSource(func() tcell.Event {
		return tcell.NewEventKey(tcell.KeyEnter, '\r', tcell.ModNone)
	})
	idx := TcellPickTheme(s, "Theme", []string{"default", "nord", "ember"})
	if idx != 1 {
		t.Fatalf("idx = %d, want 1 (nord, the active theme)", idx)
	}
}

// Submenu rows must use the active overlay theme, not the hardcoded
// Bold/Dim defaults: the selected row of a nord-themed picker carries
// nord's bold foreground color.
func TestPickOneUsesOverlayTheme(t *testing.T) {
	s := simScreen(t)
	SetOverlayTheme(ThemeByName("nord"))
	SetOverlayEventSource(func() tcell.Event {
		return tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)
	})
	if idx := TcellPickOne(s, "Settings", []string{"Appearance", "Tools"}); idx != -1 {
		t.Fatalf("idx = %d, want -1 (Esc)", idx)
	}
	cells, w, _ := s.GetContents()
	// Row 1 is the selected item " > Appearance"; find the 'A' cell and
	// check its style's foreground is nord's bold color (229,233,240).
	var found bool
	for x := 0; x < w; x++ {
		c := cells[1*w+x]
		if len(c.Runes) == 1 && c.Runes[0] == 'A' {
			fg, _, _ := c.Style.Decompose()
			want := tcell.NewRGBColor(229, 233, 240)
			if fg != want {
				t.Fatalf("selected row fg = %v, want nord bold %v", fg, want)
			}
			found = true
			break
		}
	}
	if !found {
		t.Fatal("selected item row not found in simulated screen")
	}
}

// Touch drags must not flood overlay loops with redraws: only the
// initial press is delivered; held-button motion and releases are
// swallowed inside pollOverlayEvent.
func TestPollOverlayEventCoalescesTouchDrag(t *testing.T) {
	overlayMouseDown = false
	defer func() { overlayMouseDown = false }()

	events := []tcell.Event{
		tcell.NewEventMouse(1, 1, tcell.Button1, tcell.ModNone), // press
		tcell.NewEventMouse(5, 5, tcell.Button1, tcell.ModNone), // drag motion
		tcell.NewEventMouse(9, 9, tcell.Button1, tcell.ModNone), // drag motion
		tcell.NewEventMouse(9, 9, 0, tcell.ModNone),             // release
		tcell.NewEventMouse(2, 3, tcell.Button1, tcell.ModNone), // next press
		tcell.NewEventKey(tcell.KeyEnter, '\r', tcell.ModNone),
	}
	i := 0
	SetOverlayEventSource(func() tcell.Event {
		if i >= len(events) {
			return tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)
		}
		ev := events[i]
		i++
		return ev
	})
	defer SetOverlayEventSource(nil)

	ev := pollOverlayEvent(nil)
	m, ok := ev.(*tcell.EventMouse)
	if !ok {
		t.Fatalf("first poll = %T, want mouse press", ev)
	}
	if x, y := m.Position(); x != 1 || y != 1 {
		t.Fatalf("first press at (%d,%d), want (1,1)", x, y)
	}

	ev = pollOverlayEvent(nil)
	m, ok = ev.(*tcell.EventMouse)
	if !ok {
		t.Fatalf("second poll = %T, want next press after drag+release", ev)
	}
	if x, y := m.Position(); x != 2 || y != 3 {
		t.Fatalf("second press at (%d,%d), want (2,3) — drag motion leaked through", x, y)
	}

	ev = pollOverlayEvent(nil)
	if _, ok := ev.(*tcell.EventKey); !ok {
		t.Fatalf("third poll = %T, want key event", ev)
	}
}

// keyEvents feeds a fixed event sequence to an overlay picker.
func keyEvents(events ...tcell.EventKey) func() tcell.Event {
	i := 0
	return func() tcell.Event {
		if i >= len(events) {
			return tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)
		}
		ev := events[i]
		i++
		return &ev
	}
}

func runeKeys(s string) []tcell.EventKey {
	out := make([]tcell.EventKey, 0, len(s))
	for _, r := range s {
		out = append(out, *tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	return out
}

func groupedEntries() []ModelPickerEntry {
	return []ModelPickerEntry{
		{Provider: "openai", Label: "openai", Header: true},
		{Provider: "openai", Model: "gpt-old", Label: "gpt-old", Active: true},
		{Provider: "openai", Model: "gpt-new", Label: "gpt-new [vl] [128k]"},
		{Provider: "NVIDIA NIM", Label: "NVIDIA NIM", Header: true},
		{Provider: "NVIDIA NIM", Label: "Fetch / manage models…", FetchModels: true},
		{Provider: "NVIDIA NIM", Model: "nemotron", Label: "nemotron [65k]"},
		{Label: "+ Add provider...", AddProvider: true},
	}
}

// The unified picker opens on the active (marked *) entry.
func TestPickModelOpensOnActive(t *testing.T) {
	s := simScreen(t)
	SetOverlayEventSource(keyEvents(*tcell.NewEventKey(tcell.KeyEnter, '\r', tcell.ModNone)))
	if idx := TcellPickModel(s, "Select model", groupedEntries()); idx != 1 {
		t.Fatalf("idx = %d, want 1 (active gpt-old)", idx)
	}
}

// Navigation skips provider headers (and PgDn lands on the last
// selectable, the add-provider row).
func TestPickModelNavigationSkipsHeaders(t *testing.T) {
	s := simScreen(t)
	down := *tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)
	down2 := *tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)
	enter := *tcell.NewEventKey(tcell.KeyEnter, '\r', tcell.ModNone)
	SetOverlayEventSource(keyEvents(down, down2, enter))
	// Down x2 from gpt-old: gpt-new, then (skipping the NVIDIA header) Fetch.
	if idx := TcellPickModel(s, "Select model", groupedEntries()); idx != 4 {
		t.Fatalf("idx = %d, want 4 (fetch entry, header skipped)", idx)
	}

	SetOverlayEventSource(keyEvents(*tcell.NewEventKey(tcell.KeyPgDn, 0, tcell.ModNone), enter))
	if idx := TcellPickModel(s, "Select model", groupedEntries()); idx != 6 {
		t.Fatalf("PgDn idx = %d, want 6 (+ Add provider...)", idx)
	}
}

// Searching matches provider names and model IDs/badges; the group
// header follows its visible models.
func TestPickModelSearch(t *testing.T) {
	s := simScreen(t)
	enter := *tcell.NewEventKey(tcell.KeyEnter, '\r', tcell.ModNone)

	evs := append(runeKeys("nemotron"), enter)
	SetOverlayEventSource(keyEvents(evs...))
	if idx := TcellPickModel(s, "Select model", groupedEntries()); idx != 5 {
		t.Fatalf("search nemotron idx = %d, want 5", idx)
	}

	evs = append(runeKeys("add provider"), enter)
	SetOverlayEventSource(keyEvents(evs...))
	if idx := TcellPickModel(s, "Select model", groupedEntries()); idx != 6 {
		t.Fatalf("search add provider idx = %d, want 6", idx)
	}

	if rows := visibleModelRows(groupedEntries(), "nvidia"); len(rows) != 3 || rows[0] != 3 {
		t.Fatalf("provider search rows = %v, want [3 4 5] (header + its rows)", rows)
	}
}

// The active marker and badges are rendered on the picker rows.
func TestPickModelRendersActiveAndBadges(t *testing.T) {
	s := simScreen(t)
	SetOverlayEventSource(keyEvents(*tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)))
	if idx := TcellPickModel(s, "Select model", groupedEntries()); idx != -1 {
		t.Fatalf("idx = %d, want -1 (Esc)", idx)
	}
	cells, w, h := s.GetContents()
	var text string
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if len(cells[y*w+x].Runes) > 0 {
				text += string(cells[y*w+x].Runes)
			}
		}
		text += "\n"
	}
	for _, want := range []string{"openai", "* gpt-old", "gpt-new [vl] [128k]", "NVIDIA NIM", "nemotron [65k]", "+ Add provider..."} {
		if !strings.Contains(text, want) {
			t.Fatalf("picker screen missing %q:\n%s", want, text)
		}
	}
}

// Tapping a model row in the grouped picker confirms it; tapping a
// header does not.
func TestPickModelTapSelects(t *testing.T) {
	// The injected press latches the drag-coalescing flag; release it
	// so later tap tests are not swallowed as drag motion.
	defer func() { overlayMouseDown = false }()
	s := simScreen(t)
	SetOverlayTheme(ThemeByName("default"))
	// y=1 header openai, y=2 gpt-old, y=3 gpt-new.
	s.InjectMouse(2, 3, tcell.Button1, tcell.ModNone)
	if got := TcellPickModel(s, "Select model", groupedEntries()); got != 2 {
		t.Fatalf("tap at y=3 picked %d, want 2 (gpt-new)", got)
	}
}

// Tapping a row in PickOne selects and confirms it (touch support).
func TestPickOneTapSelects(t *testing.T) {
	s := simScreen(t)
	SetOverlayTheme(ThemeByName("default"))
	s.InjectMouse(2, 2, tcell.Button1, tcell.ModNone) // row y=2 -> second item
	got := TcellPickOne(s, "Pick", []string{"alpha", "beta", "gamma"})
	if got != 1 {
		t.Fatalf("tap at y=2 picked %d, want 1 (beta)", got)
	}
}
