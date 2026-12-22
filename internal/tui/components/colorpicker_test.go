package components

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestHSVConversions(t *testing.T) {
	cases := []struct {
		h, s, v float64
		want    RGB
	}{
		{0, 1, 1, RGB{255, 0, 0}},
		{120, 1, 1, RGB{0, 255, 0}},
		{240, 1, 1, RGB{0, 0, 255}},
		{60, 1, 1, RGB{255, 255, 0}},
		{0, 0, 1, RGB{255, 255, 255}},
		{0, 0, 0, RGB{0, 0, 0}},
		{0, 0, 0.5, RGB{127, 127, 127}},
		{230, 0, 1, RGB{255, 255, 255}},
	}
	for _, tc := range cases {
		if got := hsvToRGB(tc.h, tc.s, tc.v); got != tc.want {
			t.Errorf("hsvToRGB(%v,%v,%v) = %v, want %v", tc.h, tc.s, tc.v, got, tc.want)
		}
	}
	// rgbToHSV inverts at the primaries.
	for _, c := range []RGB{{255, 0, 0}, {0, 255, 0}, {0, 0, 255}, {255, 255, 255}, {0, 0, 0}, {26, 27, 38}} {
		h, s, v := rgbToHSV(c)
		if back := hsvToRGB(h, s, v); back != c {
			t.Errorf("roundtrip %v -> hsv(%v,%v,%v) -> %v", c, h, s, v, back)
		}
	}
	if h, _, _ := rgbToHSV(RGB{0, 0, 255}); h != 240 {
		t.Errorf("blue hue = %v, want 240", h)
	}
}

func TestColorPickerLayoutAndDrag(t *testing.T) {
	cp := newColorPickerState("#ff0000")
	cp.layoutFor(40, 24)
	// Square sits above the hue strip; buttons below the strip.
	if !(cp.sqY < cp.stripY && cp.stripY+cp.stripH <= cp.btnY && cp.btnY < 24) {
		t.Fatalf("layout order wrong: sqY=%d stripY=%d btnY=%d", cp.sqY, cp.stripY, cp.btnY)
	}
	if cp.stripW != cp.sqW {
		t.Errorf("strip width %d != square width %d (strip should span the square)", cp.stripW, cp.sqW)
	}

	// Drag to square top-left: saturation 0, value 1 -> white.
	cp.HandleEvent(tcell.NewEventMouse(cp.sqX, cp.sqY, tcell.Button1, tcell.ModNone))
	if got := cp.hex(); got != "#ffffff" {
		t.Errorf("top-left drag hex = %s, want #ffffff", got)
	}
	// Drag to square bottom-right: saturation 1, value 0 -> black.
	cp.HandleEvent(tcell.NewEventMouse(cp.sqX+cp.sqW-1, cp.sqY+cp.sqH-1, tcell.Button1, tcell.ModNone))
	if got := cp.hex(); got != "#000000" {
		t.Errorf("bottom-right drag hex = %s, want #000000", got)
	}
	// Drag on the hue strip right edge: hue 360 == red (s/v reset first).
	cp.HandleEvent(tcell.NewEventMouse(cp.sqX, cp.sqY, tcell.Button1, tcell.ModNone))          // white (s=0,v=1)
	cp.HandleEvent(tcell.NewEventMouse(cp.sqX+cp.sqW-1, cp.sqY, tcell.Button1, tcell.ModNone)) // s=1,v=1, hue still 0
	cp.HandleEvent(tcell.NewEventMouse(cp.stripX+cp.stripW-1, cp.stripY, tcell.Button1, tcell.ModNone))
	if got := cp.hex(); got != "#ff0000" {
		t.Errorf("strip right-edge hex = %s, want #ff0000 (hue 360)", got)
	}
	// Strip left edge: hue 0.
	cp.HandleEvent(tcell.NewEventMouse(cp.stripX, cp.stripY+1, tcell.Button1, tcell.ModNone))
	if cp.hue != 0 {
		t.Errorf("strip left hue = %v, want 0", cp.hue)
	}
	// Buttons: save / clear / cancel hit regions on the button row.
	if cp.HandleEvent(tcell.NewEventMouse(cp.saveX0+1, cp.btnY, tcell.Button1, tcell.ModNone)) != true || cp.choice != colorSave {
		t.Errorf("save tap: choice=%v", cp.choice)
	}
	cp.choice = colorNone
	if cp.HandleEvent(tcell.NewEventMouse(cp.clearX0+1, cp.btnY, tcell.Button1, tcell.ModNone)) != true || cp.choice != colorClear {
		t.Errorf("clear tap: choice=%v", cp.choice)
	}
	cp.choice = colorNone
	if cp.HandleEvent(tcell.NewEventMouse(cp.cancelX0+1, cp.btnY, tcell.Button1, tcell.ModNone)) != true || cp.choice != colorCancel {
		t.Errorf("cancel tap: choice=%v", cp.choice)
	}
}

func TestTcellPickColor(t *testing.T) {
	// layout coords at the sim size (40x24 via simScreen default +
	// explicit resize below).
	cp := newColorPickerState("")
	cp.layoutFor(40, 24)

	run := func(events []tcell.Event) (string, bool) {
		s := simScreen(t)
		s.SetSize(40, 24)
		i := 0
		SetOverlayEventSource(func() tcell.Event {
			if i >= len(events) {
				return tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)
			}
			ev := events[i]
			i++
			return ev
		})
		return TcellPickColor(s, "Terminal pane background", "#ff0000")
	}

	// Enter with no changes round-trips the initial color.
	if got, ok := run([]tcell.Event{tcell.NewEventKey(tcell.KeyEnter, '\r', tcell.ModNone)}); !ok || got != "#ff0000" {
		t.Errorf("enter = %q,%v, want #ff0000,true", got, ok)
	}
	// Drag to square top-left (white), then tap Save.
	if got, ok := run([]tcell.Event{
		tcell.NewEventMouse(cp.sqX, cp.sqY, tcell.Button1, tcell.ModNone),
		tcell.NewEventMouse(cp.saveX0+1, cp.btnY, tcell.Button1, tcell.ModNone),
	}); !ok || got != "#ffffff" {
		t.Errorf("drag+save = %q,%v, want #ffffff,true", got, ok)
	}
	// Clear button -> ("", true).
	if got, ok := run([]tcell.Event{
		tcell.NewEventMouse(cp.clearX0+1, cp.btnY, tcell.Button1, tcell.ModNone),
	}); !ok || got != "" {
		t.Errorf("clear = %q,%v, want \"\",true", got, ok)
	}
	// Esc cancels.
	if got, ok := run([]tcell.Event{tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)}); ok || got != "" {
		t.Errorf("esc = %q,%v, want \"\",false", got, ok)
	}
	// Arrow keys: Right (sat+0.02) then Enter from pure red still
	// saturates at 1 -> stays near-red; Down twice (val-0.04) darkens.
	if got, ok := run([]tcell.Event{
		tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone),
		tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone),
		tcell.NewEventKey(tcell.KeyEnter, '\r', tcell.ModNone),
	}); !ok || got != "#f40000" {
		t.Errorf("arrows = %q,%v, want #f40000,true", got, ok)
	}
}
