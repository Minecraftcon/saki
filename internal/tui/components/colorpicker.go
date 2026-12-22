package components

import (
	"fmt"

	"github.com/gdamore/tcell/v2"
)

// hsvToRGB converts HSV (h in degrees [0,360), s/v in [0,1]) to RGB.
func hsvToRGB(h, s, v float64) RGB {
	h = fmod360(h)
	s = clamp01(s)
	v = clamp01(v)
	c := v * s
	x := c * (1 - absf(modf(h/60, 2)-1))
	m := v - c
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return RGB{int((r + m) * 255), int((g + m) * 255), int((b + m) * 255)}
}

// rgbToHSV converts RGB to HSV (h in degrees [0,360), s/v in [0,1]).
func rgbToHSV(c RGB) (h, s, v float64) {
	r := float64(c.R) / 255
	g := float64(c.G) / 255
	b := float64(c.B) / 255
	max := r
	if g > max {
		max = g
	}
	if b > max {
		max = b
	}
	min := r
	if g < min {
		min = g
	}
	if b < min {
		min = b
	}
	v = max
	d := max - min
	if max == 0 {
		s = 0
	} else {
		s = d / max
	}
	var sector float64
	switch {
	case d == 0:
		sector = 0
	case max == r:
		sector = modf((g-b)/d, 6)
	case max == g:
		sector = (b-r)/d + 2
	default:
		sector = (r-g)/d + 4
	}
	h = sector * 60
	return fmod360(h), s, v
}

func fmod360(h float64) float64 {
	h = h - float64(int(h/360))*360
	if h < 0 {
		h += 360
	}
	return h
}

func modf(a, b float64) float64 {
	r := a - float64(int(a/b))*b
	if r < 0 {
		r += b
	}
	return r
}

func absf(a float64) float64 {
	if a < 0 {
		return -a
	}
	return a
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// colorChoice is the outcome of the touch color picker.
type colorChoice int

const (
	colorNone colorChoice = iota
	colorSave
	colorClear
	colorCancel
)

// colorPickerState holds the picker's HSV state plus its last drawn
// layout (hit regions). Split from the draw/poll loop so mouse and
// keyboard handling can be unit-tested without a live screen.
type colorPickerState struct {
	hue, sat, val float64
	focusStrip    bool
	choice        colorChoice

	sqX, sqY, sqW, sqH int
	stripX, stripY     int
	stripW, stripH     int
	btnY               int
	saveX0, saveX1     int
	clearX0, clearX1   int
	cancelX0, cancelX1 int
}

func newColorPickerState(initial string) *colorPickerState {
	cp := &colorPickerState{sat: 1, val: 1}
	if c, ok := ParseHexRGB(initial); ok {
		cp.hue, cp.sat, cp.val = rgbToHSV(c)
		return cp
	}
	if a := currentOverlayTheme().AccentRGB; a != (RGB{}) {
		cp.hue, cp.sat, cp.val = rgbToHSV(a)
	} else {
		cp.hue = 220
	}
	return cp
}

// hex returns the current color as "#rrggbb".
func (cp *colorPickerState) hex() string {
	c := hsvToRGB(cp.hue, cp.sat, cp.val)
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// layoutFor computes hit regions for a w x h screen: title row,
// preview row, the saturation/value square, then the hue strip
// beneath it and a Save/Clear/Cancel button row.
func (cp *colorPickerState) layoutFor(w, h int) {
	margin := 2
	if w < 30 {
		margin = 1
	}
	cp.sqX = margin
	cp.sqY = 2
	cp.sqW = clampInt(w-2*margin, 12, 48)
	cp.sqH = clampInt(h-8, 5, 15)
	cp.stripX = cp.sqX
	cp.stripY = cp.sqY + cp.sqH + 1
	cp.stripW = cp.sqW
	cp.stripH = 2
	cp.btnY = cp.stripY + cp.stripH + 1
	cp.saveX0, cp.saveX1 = cp.sqX, cp.sqX+8
	cp.clearX0, cp.clearX1 = cp.saveX1+1, cp.saveX1+10
	cp.cancelX0, cp.cancelX1 = cp.clearX1+1, cp.clearX1+11
}

func (cp *colorPickerState) rgb() RGB { return hsvToRGB(cp.hue, cp.sat, cp.val) }

func (cp *colorPickerState) inSquare(x, y int) bool {
	return x >= cp.sqX && x < cp.sqX+cp.sqW && y >= cp.sqY && y < cp.sqY+cp.sqH
}

func (cp *colorPickerState) inStrip(x, y int) bool {
	return x >= cp.stripX && x < cp.stripX+cp.stripW && y >= cp.stripY && y < cp.stripY+cp.stripH
}

// setFromSquare maps a point in the square to saturation/value.
func (cp *colorPickerState) setFromSquare(x, y int) {
	if cp.sqW > 1 {
		cp.sat = clamp01(float64(x-cp.sqX) / float64(cp.sqW-1))
	}
	if cp.sqH > 1 {
		cp.val = 1 - clamp01(float64(y-cp.sqY)/float64(cp.sqH-1))
	}
	cp.focusStrip = false
}

// setFromStrip maps a point on the hue strip to hue (degrees).
func (cp *colorPickerState) setFromStrip(x int) {
	if cp.stripW > 1 {
		cp.hue = clamp01(float64(x-cp.stripX)/float64(cp.stripW-1)) * 360
	}
	cp.focusStrip = true
}

// HandleEvent applies one input event. It reports done=true when the
// picker should close (check cp.choice for save/clear/cancel).
func (cp *colorPickerState) HandleEvent(ev tcell.Event) bool {
	switch e := ev.(type) {
	case *tcell.EventMouse:
		btns := e.Buttons()
		x, y := e.Position()
		switch {
		case btns&tcell.WheelUp != 0:
			cp.hue = fmod360(cp.hue - 5)
		case btns&tcell.WheelDown != 0:
			cp.hue = fmod360(cp.hue + 5)
		case btns&tcell.Button1 != 0:
			// Touch/mouse drag: press and held-motion both land
			// here (this picker polls raw events, bypassing the
			// overlay drag coalescer, so sliders feel continuous).
			switch {
			case cp.inSquare(x, y):
				cp.setFromSquare(x, y)
			case cp.inStrip(x, y):
				cp.setFromStrip(x)
			case y == cp.btnY && x >= cp.saveX0 && x < cp.saveX1:
				cp.choice = colorSave
				return true
			case y == cp.btnY && x >= cp.clearX0 && x < cp.clearX1:
				cp.choice = colorClear
				return true
			case y == cp.btnY && x >= cp.cancelX0 && x < cp.cancelX1:
				cp.choice = colorCancel
				return true
			}
		}
	case *tcell.EventKey:
		step := 0.02
		if e.Modifiers()&tcell.ModShift != 0 {
			step = 0.1
		}
		switch e.Key() {
		case tcell.KeyEscape, tcell.KeyCtrlC:
			cp.choice = colorCancel
			return true
		case tcell.KeyEnter:
			cp.choice = colorSave
			return true
		case tcell.KeyTab:
			cp.focusStrip = !cp.focusStrip
		case tcell.KeyLeft:
			if cp.focusStrip {
				cp.hue = fmod360(cp.hue - 360*step)
			} else {
				cp.sat = clamp01(cp.sat - step)
			}
		case tcell.KeyRight:
			if cp.focusStrip {
				cp.hue = fmod360(cp.hue + 360*step)
			} else {
				cp.sat = clamp01(cp.sat + step)
			}
		case tcell.KeyUp:
			if cp.focusStrip {
				cp.hue = fmod360(cp.hue + 360*step)
			} else {
				cp.val = clamp01(cp.val + step)
			}
		case tcell.KeyDown:
			if cp.focusStrip {
				cp.hue = fmod360(cp.hue - 360*step)
			} else {
				cp.val = clamp01(cp.val - step)
			}
		case tcell.KeyBackspace, tcell.KeyBackspace2, tcell.KeyDelete:
			cp.choice = colorClear
			return true
		case tcell.KeyRune:
			switch e.Rune() {
			case 'c', 'C':
				cp.choice = colorClear
				return true
			case 's', 'S':
				cp.choice = colorSave
				return true
			}
		}
	}
	return false
}

func (cp *colorPickerState) draw(s tcell.Screen, title string) {
	w, h := s.Size()
	layout := ComputeScreenLayout(w, h)
	t := currentOverlayTheme()
	s.Clear()

	cur := cp.rgb()
	bgStyle := tcell.StyleDefault.Background(tcell.NewRGBColor(int32(cur.R), int32(cur.G), int32(cur.B)))
	bgANSI := bgANSI(cur)

	drawTextRow(s, 0, w, layout.Fit(t.Gradient(title)), tcell.StyleDefault)

	// Preview swatch + hex readout (and which slider has focus).
	if h > 1 {
		mode := "SV square"
		if cp.focusStrip {
			mode = "hue strip"
		}
		line := "         " + fmt.Sprintf("%s%s%s %s%s%s", bgANSI, cp.hex(), Reset, t.Dim, mode, Reset)
		drawTextRow(s, 1, w, line, tcell.StyleDefault)
		for x := 0; x < 8 && x < w; x++ {
			s.SetContent(x, 1, ' ', nil, bgStyle)
		}
	}

	// Saturation/value square: x = saturation, y = value (top = 1).
	for dy := 0; dy < cp.sqH; dy++ {
		y := cp.sqY + dy
		if y >= h {
			break
		}
		for dx := 0; dx < cp.sqW; dx++ {
			x := cp.sqX + dx
			if x >= w {
				break
			}
			sat := 0.0
			if cp.sqW > 1 {
				sat = float64(dx) / float64(cp.sqW-1)
			}
			val := 1.0
			if cp.sqH > 1 {
				val = 1 - float64(dy)/float64(cp.sqH-1)
			}
			c := hsvToRGB(cp.hue, sat, val)
			st := tcell.StyleDefault.Background(tcell.NewRGBColor(int32(c.R), int32(c.G), int32(c.B)))
			s.SetContent(x, y, ' ', nil, st)
		}
	}
	// Square marker.
	mx := cp.sqX
	if cp.sqW > 1 {
		mx += int(cp.sat*float64(cp.sqW-1) + 0.5)
	}
	my := cp.sqY
	if cp.sqH > 1 {
		my += int((1-cp.val)*float64(cp.sqH-1) + 0.5)
	}
	if mx < w && my < h {
		s.SetContent(mx, my, '+', nil, tcell.StyleDefault.Foreground(tcell.ColorWhite).Background(tcell.ColorBlack).Bold(true))
	}

	// Hue strip under the square.
	for dy := 0; dy < cp.stripH; dy++ {
		y := cp.stripY + dy
		if y >= h {
			break
		}
		for dx := 0; dx < cp.stripW; dx++ {
			x := cp.stripX + dx
			if x >= w {
				break
			}
			hue := 360.0
			if cp.stripW > 1 {
				hue = float64(dx) / float64(cp.stripW-1) * 360
			}
			c := hsvToRGB(hue, 1, 1)
			st := tcell.StyleDefault.Background(tcell.NewRGBColor(int32(c.R), int32(c.G), int32(c.B)))
			s.SetContent(x, y, ' ', nil, st)
		}
	}
	// Strip marker: white bar at the current hue.
	sx := cp.stripX
	if cp.stripW > 1 {
		sx += int(cp.hue/360*float64(cp.stripW-1) + 0.5)
	}
	for dy := 0; dy < cp.stripH; dy++ {
		y := cp.stripY + dy
		if sx < w && y < h {
			s.SetContent(sx, y, ' ', nil, tcell.StyleDefault.Background(tcell.ColorWhite))
		}
	}

	// Buttons (tap targets): Save / Clear / Cancel.
	if cp.btnY < h {
		drawTextRow(s, cp.btnY, w, fmt.Sprintf("%s%s[ Save ]%s %s[ Clear ]%s %s[ Cancel ]%s",
			t.Bold, bgANSI, Reset, t.Dim, Reset, t.Dim, Reset), tcell.StyleDefault)
	}

	if h > 1 {
		hint := "drag square/strip · Tab: SV/hue · arrows · Enter: save · Esc: cancel"
		if layout.Compact {
			hint = "drag · Tab · arrows · Enter/Esc"
		}
		drawTextRow(s, h-1, w, layout.Fit(fmt.Sprintf(" %s%s%s", t.Dim, hint, Reset)), tcell.StyleDefault)
	}
}

// TcellPickColor runs the touch colour picker on a tcell screen: a
// saturation/value square (gradient) with a hue strip (colour line)
// underneath it. Dragging either with touch/mouse updates the colour
// live; the Save/Clear/Cancel buttons are tappable, as are Enter
// (save), Esc (cancel) and Backspace/'c' (clear). It returns the
// chosen "#rrggbb" ("" when cleared) and whether a choice was made
// (false = cancelled).
func TcellPickColor(s tcell.Screen, title, initial string) (string, bool) {
	cp := newColorPickerState(initial)
	for {
		w, h := s.Size()
		cp.layoutFor(w, h)
		cp.draw(s, title)
		s.HideCursor()
		s.Show()

		var ev tcell.Event
		if overlayPoll != nil {
			ev = overlayPoll()
		} else {
			ev = s.PollEvent()
		}
		if ev == nil {
			return "", false
		}
		if _, ok := ev.(*tcell.EventResize); ok {
			s.Sync()
			continue
		}
		if cp.HandleEvent(ev) {
			switch cp.choice {
			case colorSave:
				return cp.hex(), true
			case colorClear:
				return "", true
			default:
				return "", false
			}
		}
	}
}
