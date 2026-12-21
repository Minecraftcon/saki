package components

import (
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
