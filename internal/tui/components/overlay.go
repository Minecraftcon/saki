package components

import (
	"fmt"
	"sort"
	"strings"

	"github.com/gdamore/tcell/v2"
)

var (
	overlayPoll  func() tcell.Event
	overlayTheme Theme
	hasOvTheme   bool
)

// SetOverlayTheme sets the default theme used by all Tcell* overlay submenus.
func SetOverlayTheme(t Theme) {
	overlayTheme = t
	hasOvTheme = true
}

func currentOverlayTheme() Theme {
	if hasOvTheme {
		return overlayTheme
	}
	return ThemeByName("default")
}

// SetOverlayEventSource sets the event reader used by Tcell* overlay functions.
func SetOverlayEventSource(fn func() tcell.Event) {
	overlayPoll = fn
}

// activeOverlayTheme is kept as an alias for currentOverlayTheme:
// the active theme applied to submenu overlays (pickers, settings
// browser, text fields), falling back to the "default" theme.
func activeOverlayTheme() Theme {
	return currentOverlayTheme()
}

// overlayMouseDown tracks a touch/mouse press already delivered to an
// overlay loop. Touch drags in Termux generate a storm of Button1
// motion events; delivering each one forces a full redraw per motion
// tick (the main source of picker/settings lag on mobile), and none
// of the overlay loops use drags. So: deliver the initial press,
// swallow subsequent held-button motion until release, and swallow
// bare motion/release entirely. Wheel events pass through.
var overlayMouseDown bool

func pollOverlayEvent(s tcell.Screen) tcell.Event {
	for {
		var ev tcell.Event
		if overlayPoll != nil {
			ev = overlayPoll()
		} else {
			ev = s.PollEvent()
		}
		if ev == nil {
			return ev
		}
		m, ok := ev.(*tcell.EventMouse)
		if !ok {
			return ev
		}
		btns := m.Buttons()
		if btns&(tcell.WheelUp|tcell.WheelDown) != 0 {
			return ev
		}
		if btns&tcell.Button1 == 0 {
			overlayMouseDown = false
			continue
		}
		if overlayMouseDown {
			continue
		}
		overlayMouseDown = true
		return ev
	}
}

func drawTextRow(s tcell.Screen, y, w int, line string, base tcell.Style) {
	cells := ParseANSILine(line, base)
	for x, c := range cells {
		if x >= w {
			break
		}
		s.SetContent(x, y, c.R, nil, c.Style)
	}
}

// TcellPickOne renders a searchable single-select picker directly on the tcell screen.
func TcellPickOne(s tcell.Screen, title string, items []string) int {
	if len(items) == 0 {
		return -1
	}
	var query []rune
	selected := 0

	for {
		w, h := s.Size()
		s.Clear()
		th := activeOverlayTheme()

		t := currentOverlayTheme()
		header := t.Gradient(title)
		if len(query) > 0 {
			header += fmt.Sprintf(" %s/ %s%s", t.Dim, string(query), Reset)
		}
		drawTextRow(s, 0, w, header, tcell.StyleDefault)

		q := strings.ToLower(string(query))
		var matches []int
		for i, it := range items {
			if q == "" || strings.Contains(strings.ToLower(it), q) {
				matches = append(matches, i)
			}
		}

		if len(matches) == 0 {
			drawTextRow(s, 1, w, fmt.Sprintf(" %s(no matches)%s", th.Dim, Reset), tcell.StyleDefault)
		} else {
			if selected >= len(matches) {
				selected = len(matches) - 1
			}
			if selected < 0 {
				selected = 0
			}
			maxVis := h - 3
			if maxVis < 1 {
				maxVis = 1
			}
			start := 0
			if selected >= maxVis {
				start = selected - maxVis + 1
			}
			end := start + maxVis
			if end > len(matches) {
				end = len(matches)
			}
			y := 1
			for i := start; i < end; i++ {
				item := items[matches[i]]
				if i == selected {
					drawTextRow(s, y, w, fmt.Sprintf(" %s>%s %s%s%s", t.Accent, Reset, t.Bold, item, Reset), tcell.StyleDefault)
				} else {
					drawTextRow(s, y, w, fmt.Sprintf(" - %s%s%s", t.Dim, item, Reset), tcell.StyleDefault)
				}
				y++
			}
			if rem := len(matches) - end; rem > 0 && y < h {
				drawTextRow(s, y, w, fmt.Sprintf(" %s(%d more ...)%s", t.Dim, rem, Reset), tcell.StyleDefault)
			}
		}
		s.HideCursor()
		s.Show()

		ev := pollOverlayEvent(s)
		if ev == nil { // ctx cancelled (SIGINT): abort so Run can restore the terminal
			return -1
		}
		switch e := ev.(type) {
		case *tcell.EventResize:
			s.Sync()
		case *tcell.EventMouse:
			btns := e.Buttons()
			_, clickY := e.Position()
			switch {
			case btns&tcell.WheelUp != 0:
				if selected > 0 {
					selected--
				}
			case btns&tcell.WheelDown != 0:
				if selected < len(matches)-1 {
					selected++
				}
			case btns&tcell.Button1 != 0 && clickY >= 1:
				// Tap on a row selects and confirms it (items
				// start at y=1 under the header).
				maxVis := h - 3
				if maxVis < 1 {
					maxVis = 1
				}
				start := 0
				if selected >= maxVis {
					start = selected - maxVis + 1
				}
				if idx := start + (clickY - 1); idx >= 0 && idx < len(matches) {
					return matches[idx]
				}
			}
		case *tcell.EventKey:
			switch e.Key() {
			case tcell.KeyEscape, tcell.KeyCtrlC:
				return -1
			case tcell.KeyEnter:
				if len(matches) == 0 {
					return -1
				}
				return matches[selected]
			case tcell.KeyUp:
				if selected > 0 {
					selected--
				}
			case tcell.KeyDown:
				if selected < len(matches)-1 {
					selected++
				}
			case tcell.KeyPgUp:
				selected -= 10
				if selected < 0 {
					selected = 0
				}
			case tcell.KeyPgDn:
				selected += 10
				if selected >= len(matches) {
					selected = len(matches) - 1
				}
			case tcell.KeyBackspace, tcell.KeyBackspace2:
				if len(query) > 0 {
					query = query[:len(query)-1]
					selected = 0
				}
			case tcell.KeyRune:
				query = append(query, e.Rune())
				selected = 0
			}
		}
	}
}

// TcellPickMany renders a searchable multi-select checklist directly on the tcell screen.
func TcellPickMany(s tcell.Screen, title string, items []string, preselected map[string]bool) []string {
	if len(items) == 0 {
		return nil
	}
	checked := make([]bool, len(items))
	for i, it := range items {
		if preselected != nil && preselected[it] {
			checked[i] = true
		}
	}
	var query []rune
	selected := 0

	for {
		w, h := s.Size()
		s.Clear()
		th := activeOverlayTheme()

		t := currentOverlayTheme()
		header := t.Gradient(title)
		if len(query) > 0 {
			header += fmt.Sprintf(" %s/ %s%s", t.Dim, string(query), Reset)
		}
		drawTextRow(s, 0, w, header, tcell.StyleDefault)

		q := strings.ToLower(string(query))
		var matches []int
		for i, it := range items {
			if q == "" || strings.Contains(strings.ToLower(it), q) {
				matches = append(matches, i)
			}
		}

		if len(matches) == 0 {
			drawTextRow(s, 1, w, fmt.Sprintf(" %s(no matches)%s", th.Dim, Reset), tcell.StyleDefault)
		} else {
			if selected >= len(matches) {
				selected = len(matches) - 1
			}
			if selected < 0 {
				selected = 0
			}
			maxVis := h - 3
			if maxVis < 1 {
				maxVis = 1
			}
			start := 0
			if selected >= maxVis {
				start = selected - maxVis + 1
			}
			end := start + maxVis
			if end > len(matches) {
				end = len(matches)
			}
			y := 1
			for i := start; i < end; i++ {
				orig := matches[i]
				mark := "[ ]"
				if checked[orig] {
					mark = "[x]"
				}
				if i == selected {
					drawTextRow(s, y, w, fmt.Sprintf(" %s>%s %s%s %s%s", t.Accent, Reset, t.Bold, mark, items[orig], Reset), tcell.StyleDefault)
				} else if checked[orig] {
					drawTextRow(s, y, w, fmt.Sprintf(" - %s%s%s %s%s", t.Accent, mark, Reset, items[orig], Reset), tcell.StyleDefault)
				} else {
					drawTextRow(s, y, w, fmt.Sprintf(" - %s%s %s%s", t.Dim, mark, items[orig], Reset), tcell.StyleDefault)
				}
				y++
			}
			if rem := len(matches) - end; rem > 0 && y < h {
				drawTextRow(s, y, w, fmt.Sprintf(" %s(%d more ...)%s", t.Dim, rem, Reset), tcell.StyleDefault)
			}
		}
		s.HideCursor()
		s.Show()

		ev := pollOverlayEvent(s)
		if ev == nil { // ctx cancelled (SIGINT): abort so Run can restore the terminal
			return nil
		}
		switch e := ev.(type) {
		case *tcell.EventResize:
			s.Sync()
		case *tcell.EventMouse:
			btns := e.Buttons()
			_, clickY := e.Position()
			switch {
			case btns&tcell.WheelUp != 0:
				if selected > 0 {
					selected--
				}
			case btns&tcell.WheelDown != 0:
				if selected < len(matches)-1 {
					selected++
				}
			case btns&tcell.Button1 != 0 && clickY >= 1:
				// Tap a row to toggle its check (items start
				// at y=1 under the header); Enter confirms.
				maxVis := h - 3
				if maxVis < 1 {
					maxVis = 1
				}
				start := 0
				if selected >= maxVis {
					start = selected - maxVis + 1
				}
				if idx := start + (clickY - 1); idx >= 0 && idx < len(matches) {
					selected = idx
					orig := matches[idx]
					checked[orig] = !checked[orig]
				}
			}
		case *tcell.EventKey:
			switch e.Key() {
			case tcell.KeyEscape, tcell.KeyCtrlC:
				return nil
			case tcell.KeyEnter:
				var out []string
				for i, it := range items {
					if checked[i] {
						out = append(out, it)
					}
				}
				return out
			case tcell.KeyUp:
				if selected > 0 {
					selected--
				}
			case tcell.KeyDown:
				if selected < len(matches)-1 {
					selected++
				}
			case tcell.KeyBackspace, tcell.KeyBackspace2:
				if len(query) > 0 {
					query = query[:len(query)-1]
					selected = 0
				}
			case tcell.KeyRune:
				if e.Rune() == ' ' {
					if len(matches) > 0 && selected < len(matches) {
						checked[matches[selected]] = !checked[matches[selected]]
					}
				} else {
					query = append(query, e.Rune())
					selected = 0
				}
			}
		}
	}
}

// TcellField prompts for a single-line input directly on the tcell screen with an optional Tab hint.
func TcellField(s tcell.Screen, title, label, hint string) (string, bool) {
	var buf []rune
	for {
		w, _ := s.Size()
		s.Clear()
		t := currentOverlayTheme()
		if title != "" {
			drawTextRow(s, 0, w, t.Gradient(title), tcell.StyleDefault)
		}
		y := 1
		if title == "" {
			y = 0
		}
		line := t.Accent + label + Reset + string(buf)
		if len(buf) == 0 && hint != "" {
			line += t.Dim + hint + Reset
		}
		drawTextRow(s, y, w, line, tcell.StyleDefault)
		cx := len(label) + len(buf)
		if cx >= w {
			cx = w - 1
		}
		s.ShowCursor(cx, y)
		s.Show()

		ev := pollOverlayEvent(s)
		if ev == nil { // ctx cancelled (SIGINT): abort so Run can restore the terminal
			return "", false
		}
		switch e := ev.(type) {
		case *tcell.EventResize:
			s.Sync()
		case *tcell.EventKey:
			switch e.Key() {
			case tcell.KeyEscape, tcell.KeyCtrlC:
				return "", false
			case tcell.KeyTab:
				if len(buf) == 0 && hint != "" {
					buf = []rune(hint)
				}
			case tcell.KeyEnter:
				return string(buf), true
			case tcell.KeyBackspace, tcell.KeyBackspace2:
				if len(buf) > 0 {
					buf = buf[:len(buf)-1]
				}
			case tcell.KeyRune:
				buf = append(buf, e.Rune())
			}
		}
	}
}

func drawTextRowAt(s tcell.Screen, x0, y, maxW int, line string, base tcell.Style) {
	if maxW <= 0 {
		return
	}
	cells := ParseANSILine(line, base)
	for i, c := range cells {
		if i >= maxW {
			break
		}
		s.SetContent(x0+i, y, c.R, nil, c.Style)
	}
}

// themeRichPreview is rebuilt from scratch on every picker frame
// (diff parsing + formatting per row); cache it per theme+width —
// navigating away and back, or any redraw at the same selection,
// then costs nothing.
var themePreviewCache = map[string][]string{}

func themeRichPreview(t Theme, width int) []string {
	if width < 16 {
		width = 16
	}
	cacheKey := fmt.Sprintf("%#v|%d", t, width)
	if lines, ok := themePreviewCache[cacheKey]; ok {
		return append([]string(nil), lines...)
	}
	rule := t.Gradient(strings.Repeat("─", width))
	sampleDiff := "ok\n---diff---\n  41: func draw(w int) {\n- 42:     pad := 80\n+ 42:     pad := w - 4\n  43:     render(pad)\n  44: }"
	diffBlock := strings.TrimRight(
		FormatToolResultView(
			"multi_replace_in_file",
			[]byte(`{"path":"internal/tui/tui.go"}`),
			sampleDiff,
			false, true, t, width,
		),
		"\n",
	)
	lines := []string{
		fmt.Sprintf("%s", t.Gradient(t.Name)),
		rule,
		fmt.Sprintf("%s>%s %srefactor diff width%s", t.Bold, Reset, t.Accent, Reset),
		"",
		fmt.Sprintf("  %s·%s Read %sinternal/tui/tui.go L1-48%s", t.Dim, Reset, t.Dim, Reset),
		fmt.Sprintf("  %s·%s Listed %sinternal/tui%s", t.Dim, Reset, t.Dim, Reset),
		"",
	}
	lines = append(lines, strings.Split(diffBlock, "\n")...)
	lines = append(lines,
		"",
		fmt.Sprintf("  %s× Edit failed%s %smain.go%s", t.Error, Reset, t.Dim, Reset),
		fmt.Sprintf("%sUp/Down preview · Enter apply · Esc cancel%s", t.Dim, Reset),
	)
	if len(themePreviewCache) > 64 {
		themePreviewCache = map[string][]string{}
	}
	themePreviewCache[cacheKey] = append([]string(nil), lines...)
	return lines
}

// TcellPickTheme renders a single-select theme picker with a live
// preview. It opens on the currently active theme, draws each name in
// its own theme's gradient, and scrolls the list when it exceeds the
// screen (side-by-side layout on wide terminals, stacked otherwise).
func TcellPickTheme(s tcell.Screen, title string, names []string) int {
	if len(names) == 0 {
		return -1
	}
	selected := 0
	for i, n := range names {
		if n == activeOverlayTheme().Name {
			selected = i
			break
		}
	}
	for {
		w, h := s.Size()
		t := ThemeByName(names[selected])
		s.SetStyle(tcell.StyleDefault)
		s.Clear()

		drawTextRow(s, 0, w, fmt.Sprintf("%s%s", t.Gradient(title), Reset), tcell.StyleDefault)

		if w >= 64 && h >= 8 {
			// Side-by-side: left selector, right live preview.
			leftW := w / 3
			if leftW < 18 {
				leftW = 18
			}
			if leftW > 30 {
				leftW = 30
			}
			divX := leftW
			rightX := divX + 2
			rightW := w - rightX

			listH := h - 2
			if listH < 1 {
				listH = 1
			}
			start := 0
			if selected >= listH {
				start = selected - listH + 1
			}
			end := start + listH
			if end > len(names) {
				end = len(names)
			}
			for i := start; i < end; i++ {
				y := 2 + (i - start)
				name := names[i]
				if i == selected {
					drawTextRowAt(s, 0, y, leftW, fmt.Sprintf(" > %s", ThemeByName(name).Gradient(name)), tcell.StyleDefault)
				} else {
					drawTextRowAt(s, 0, y, leftW, fmt.Sprintf(" - %s%s%s", t.Dim, name, Reset), tcell.StyleDefault)
				}
			}

			divLine := fmt.Sprintf("%s│%s", t.Border, Reset)
			for y := 1; y < h; y++ {
				drawTextRowAt(s, divX, y, 1, divLine, tcell.StyleDefault)
			}

			preview := themeRichPreview(t, rightW)
			for i, line := range preview {
				y := 2 + i
				if y >= h {
					break
				}
				drawTextRowAt(s, rightX, y, rightW, line, tcell.StyleDefault)
			}
		} else {
			// Stacked layout for narrow terminals.
			maxList := h / 3
			if maxList < 3 {
				maxList = 3
			}
			if maxList > len(names) {
				maxList = len(names)
			}
			start := 0
			if selected >= maxList {
				start = selected - maxList + 1
			}
			end := start + maxList
			if end > len(names) {
				end = len(names)
			}
			y := 1
			for i := start; i < end && y < h; i++ {
				name := names[i]
				if i == selected {
					drawTextRow(s, y, w, fmt.Sprintf(" > %s", ThemeByName(name).Gradient(name)), tcell.StyleDefault)
				} else {
					drawTextRow(s, y, w, fmt.Sprintf(" - %s%s%s", t.Dim, name, Reset), tcell.StyleDefault)
				}
				y++
			}
			y++
			for _, line := range themeRichPreview(t, w) {
				if y >= h {
					break
				}
				drawTextRow(s, y, w, line, tcell.StyleDefault)
				y++
			}
		}
		s.HideCursor()
		s.Show()

		ev := pollOverlayEvent(s)
		if ev == nil { // ctx cancelled (SIGINT): abort so Run can restore the terminal
			s.SetStyle(tcell.StyleDefault)
			return -1
		}
		switch e := ev.(type) {
		case *tcell.EventResize:
			s.Sync()
		case *tcell.EventKey:
			switch e.Key() {
			case tcell.KeyEscape, tcell.KeyCtrlC:
				s.SetStyle(tcell.StyleDefault)
				return -1
			case tcell.KeyEnter:
				s.SetStyle(tcell.StyleDefault)
				return selected
			case tcell.KeyUp:
				if selected > 0 {
					selected--
				}
			case tcell.KeyDown:
				if selected < len(names)-1 {
					selected++
				}
			}
		}
	}
}

// ReasoningMeterState holds the interactive state for TcellReasoningMeter.
type ReasoningMeterState struct {
	ScopeLabel string
	Enabled    bool
	Levels     []string
	Index      int // index into Levels
}

// TcellReasoningMeter renders a direct, single-screen themed reasoning meter:
//
//	Reasoning  [x]
//	  ●─────○─────○
//	  low   med   high
//
// Returns action: "save", "scope", "edit_levels", or "cancel".
func TcellReasoningMeter(s tcell.Screen, state *ReasoningMeterState) string {
	if len(state.Levels) == 0 {
		state.Levels = []string{"low", "medium", "high"}
	}
	if state.Index < 0 {
		state.Index = 0
	}
	if state.Index >= len(state.Levels) {
		state.Index = len(state.Levels) - 1
	}

	for {
		w, h := s.Size()
		t := currentOverlayTheme()
		s.SetStyle(tcell.StyleDefault)
		s.Clear()

		check := " "
		if state.Enabled {
			check = "x"
		}
		header := fmt.Sprintf("%s  %s[%s%s%s]%s  %s%s%s",
			t.Gradient("Reasoning"),
			t.Border, t.Accent, check, t.Border, Reset,
			t.Dim, state.ScopeLabel, Reset,
		)
		drawTextRow(s, 0, w, header, tcell.StyleDefault)

		if h > 2 {
			drawTextRow(s, 2, w, fmt.Sprintf("  %sEffort:%s %s%s%s", t.Dim, Reset, t.Bold, state.Levels[state.Index], Reset), tcell.StyleDefault)
		}

		// Compute spacing so the meter scales to the terminal width.
		n := len(state.Levels)
		segW := 6
		if n > 1 {
			avail := w - 6 - n
			if avail > 0 {
				calc := avail / (n - 1)
				if calc > 10 {
					calc = 10
				}
				if calc < 3 {
					calc = 3
				}
				segW = calc
			}
		}

		var meter strings.Builder
		var labels strings.Builder
		meter.WriteString("  ")
		labels.WriteString("  ")
		for i, lv := range state.Levels {
			if i == state.Index && state.Enabled {
				meter.WriteString(t.Gradient("●"))
			} else if i == state.Index {
				meter.WriteString(fmt.Sprintf("%s●%s", t.Dim, Reset))
			} else {
				meter.WriteString(fmt.Sprintf("%s○%s", t.Dim, Reset))
			}
			if i < n-1 {
				conn := strings.Repeat("─", segW)
				if state.Enabled && i < state.Index {
					meter.WriteString(t.Gradient(conn))
				} else {
					meter.WriteString(fmt.Sprintf("%s%s%s", t.Border, conn, Reset))
				}
			}

			cellW := segW + 1
			short := lv
			if len([]rune(short)) > cellW-1 && cellW > 2 {
				short = string([]rune(short)[:cellW-1])
			}
			pad := cellW - len([]rune(short))
			if pad < 0 {
				pad = 0
			}
			if i == state.Index && state.Enabled {
				labels.WriteString(fmt.Sprintf("%s%s%s%s", t.Accent, short, Reset, strings.Repeat(" ", pad)))
			} else {
				labels.WriteString(fmt.Sprintf("%s%s%s%s", t.Dim, short, Reset, strings.Repeat(" ", pad)))
			}
		}

		if h > 4 {
			drawTextRow(s, 4, w, meter.String(), tcell.StyleDefault)
		}
		if h > 5 {
			drawTextRow(s, 5, w, labels.String(), tcell.StyleDefault)
		}
		if h > 7 {
			drawTextRow(s, 7, w, fmt.Sprintf("%sLeft/Right: adjust · Space: toggle · M: model/provider · E: levels · Enter: save · Esc: cancel%s", t.Dim, Reset), tcell.StyleDefault)
		}
		s.HideCursor()
		s.Show()

		ev := pollOverlayEvent(s)
		if ev == nil {
			return "cancel"
		}
		switch e := ev.(type) {
		case *tcell.EventResize:
			s.Sync()
		case *tcell.EventKey:
			switch e.Key() {
			case tcell.KeyEscape, tcell.KeyCtrlC:
				return "cancel"
			case tcell.KeyEnter:
				return "save"
			case tcell.KeyLeft:
				if state.Index > 0 {
					state.Index--
				}
			case tcell.KeyRight:
				if state.Index < len(state.Levels)-1 {
					state.Index++
				}
			case tcell.KeyRune:
				switch e.Rune() {
				case ' ':
					state.Enabled = !state.Enabled
				case 'm', 'M':
					return "scope"
				case 'e', 'E':
					return "edit_levels"
				case 'h':
					if state.Index > 0 {
						state.Index--
					}
				case 'l':
					if state.Index < len(state.Levels)-1 {
						state.Index++
					}
				}
			}
		}
	}
}

// TcellOpenSettings runs the interactive /settings browser directly on the tcell screen.
func TcellOpenSettings(s tcell.Screen, m *Manager, vals map[string]any) {
	if vals == nil {
		vals = map[string]any{}
	}
	cats := m.Settings.Categories()
	if len(cats) == 0 {
		return
	}
	for {
		cIdx := TcellPickOne(s, "Settings", cats)
		if cIdx < 0 {
			return
		}
		cat := cats[cIdx]
		items := m.Settings.ByCategory(cat)
		sort.SliceStable(items, func(i, j int) bool { return items[i].Label < items[j].Label })
		for {
			labels := make([]string, len(items))
			for i, it := range items {
				cur := vals[it.Key]
				if cur == nil {
					cur = it.Default
				}
				labels[i] = fmt.Sprintf("%-28s %v", it.Label, cur)
			}
			iIdx := TcellPickOne(s, "Settings · "+cat, labels)
			if iIdx < 0 {
				break
			}
			it := items[iIdx]
			cur := vals[it.Key]
			if cur == nil {
				cur = it.Default
			}
			switch it.Kind {
			case SettingAction:
				if it.Key == "web.configure_keys" {
					EditWebSearchKeys(m, s, vals)
				}
			case SettingBool:
				b, _ := cur.(bool)
				vals[it.Key] = !b
			case SettingSelect:
				if it.Key == "appearance.theme" {
					// Pick up themes added/edited under ~/.config/saki/themes since startup.
					_, _ = ReloadCustomThemes()
					it.Options = ThemeNames()
				}
				if len(it.Options) > 0 {
					var oIdx int
					if it.Key == "appearance.theme" {
						oIdx = TcellPickTheme(s, it.Label, it.Options)
					} else {
						oIdx = TcellPickOne(s, it.Label, it.Options)
					}
					if oIdx >= 0 {
						vals[it.Key] = it.Options[oIdx]
					}
				}
			case SettingString:
				if v, ok := TcellField(s, "Settings · "+cat, it.Label+": ", ""); ok {
					vals[it.Key] = strings.TrimSpace(v)
				}
			}
			_ = SaveSettings(vals)
		}
	}
}
