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
	// Clamp to the screen width with an ellipsis instead of
	// cutting mid-word (or mid-escape) at the right edge.
	line = ClampLine(line, w)
	cells := ParseANSILine(line, base)
	for x, c := range cells {
		if x >= w {
			break
		}
		s.SetContent(x, y, c.R, nil, c.Style)
	}
}

// TcellPickProvider renders a single-list provider selector where each
// provider appears once (active marked with "*"). Pressing Enter selects
// the highlighted item; pressing 'e'/'E' returns action "edit".
func TcellPickProvider(s tcell.Screen, title string, items []string, activeName string) (idx int, action string) {
	if len(items) == 0 {
		return -1, "cancel"
	}
	selected := 0
	for i, it := range items {
		if it == activeName {
			selected = i
			break
		}
	}
	for {
		w, h := s.Size()
		layout := ComputeScreenLayout(w, h)
		s.Clear()
		t := currentOverlayTheme()

		drawTextRow(s, 0, w, layout.Fit(t.Gradient(title)), tcell.StyleDefault)
		maxVis := layout.VisibleRows(3)
		if maxVis < 1 {
			maxVis = 1
		}
		start := 0
		if selected >= maxVis {
			start = selected - maxVis + 1
		}
		end := start + maxVis
		if end > len(items) {
			end = len(items)
		}
		y := 2
		for i := start; i < end && y < h-1; i++ {
			item := items[i]
			mark := " "
			if item == activeName {
				mark = "*"
			}
			if i == selected {
				drawTextRow(s, y, w, layout.Fit(fmt.Sprintf(" %s>%s %s %s%s%s", t.Accent, Reset, mark, t.Bold, item, Reset)), tcell.StyleDefault)
			} else {
				drawTextRow(s, y, w, layout.Fit(fmt.Sprintf("   %s %s%s%s", mark, t.Dim, item, Reset)), tcell.StyleDefault)
			}
			y++
		}
		if h > 1 {
			hint := "Enter: switch · E: edit · Esc: cancel"
			if layout.Compact {
				hint = "Enter: use · E: edit · Esc"
			}
			drawTextRow(s, h-1, w, layout.Fit(fmt.Sprintf(" %s%s%s", t.Dim, hint, Reset)), tcell.StyleDefault)
		}
		s.HideCursor()
		s.Show()

		ev := pollOverlayEvent(s)
		if ev == nil {
			return -1, "cancel"
		}
		switch e := ev.(type) {
		case *tcell.EventResize:
			s.Sync()
		case *tcell.EventKey:
			switch e.Key() {
			case tcell.KeyEscape, tcell.KeyCtrlC:
				return -1, "cancel"
			case tcell.KeyEnter:
				return selected, "select"
			case tcell.KeyUp:
				if selected > 0 {
					selected--
				}
			case tcell.KeyDown:
				if selected < len(items)-1 {
					selected++
				}
			case tcell.KeyRune:
				switch e.Rune() {
				case 'e', 'E':
					return selected, "edit"
				case 'k':
					if selected > 0 {
						selected--
					}
				case 'j':
					if selected < len(items)-1 {
						selected++
					}
				}
			}
		}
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
		layout := ComputeScreenLayout(w, h)
		s.Clear()
		th := activeOverlayTheme()

		t := currentOverlayTheme()
		header := t.Gradient(title)
		if len(query) > 0 {
			header += fmt.Sprintf(" %s/ %s%s", t.Dim, string(query), Reset)
		}
		drawTextRow(s, 0, w, layout.Fit(header), tcell.StyleDefault)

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
			maxVis := layout.PickerRows()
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
					drawTextRow(s, y, w, layout.Fit(fmt.Sprintf(" %s>%s %s%s%s", t.Accent, Reset, t.Bold, item, Reset)), tcell.StyleDefault)
				} else {
					drawTextRow(s, y, w, layout.Fit(fmt.Sprintf(" - %s%s%s", t.Dim, item, Reset)), tcell.StyleDefault)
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
				maxVis := layout.PickerRows()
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

// ModelPickerEntry is one row of the unified /models picker: either a
// provider group header (Header, not selectable), a concrete model
// (Provider+Model set, Label is the display text incl. any badges), a
// per-provider "fetch / manage models" action (FetchModels), or the
// trailing "+ Add provider..." action (AddProvider).
type ModelPickerEntry struct {
	Provider    string
	Model       string
	Label       string
	Active      bool // the currently active provider+model (marked *)
	Header      bool
	FetchModels bool
	AddProvider bool
}

// modelEntryMatches reports whether e matches the lower-cased query q
// by provider, model ID or display label (so searching a provider name
// shows all of its models).
func modelEntryMatches(e ModelPickerEntry, q string) bool {
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(e.Provider+" "+e.Model+" "+e.Label), q)
}

// visibleModelRows returns the entry indices to draw for query q:
// matching selectable entries plus the header of every group that has
// at least one visible entry (all headers when q is empty).
func visibleModelRows(entries []ModelPickerEntry, q string) []int {
	var rows []int
	for i, e := range entries {
		if e.Header {
			if q == "" {
				rows = append(rows, i)
				continue
			}
			for j := i + 1; j < len(entries) && !entries[j].Header; j++ {
				if modelEntryMatches(entries[j], q) {
					rows = append(rows, i)
					break
				}
			}
			continue
		}
		if modelEntryMatches(e, q) {
			rows = append(rows, i)
		}
	}
	return rows
}

// TcellPickModel renders the searchable, provider-grouped single-select
// model picker. It opens on the Active entry (falling back to the first
// selectable row), skips headers while navigating, and returns the
// index into entries of the chosen row (-1 on cancel/no match).
func TcellPickModel(s tcell.Screen, title string, entries []ModelPickerEntry) int {
	idx, _ := TcellPickModelAction(s, title, entries)
	return idx
}

// TcellPickModelAction is like TcellPickModel but also supports pressing
// Ctrl+E on a highlighted model to return action="edit".
func TcellPickModelAction(s tcell.Screen, title string, entries []ModelPickerEntry) (int, string) {
	selected := -1
	for i, e := range entries {
		if e.Header {
			continue
		}
		if selected < 0 {
			selected = i
		}
		if e.Active {
			selected = i
			break
		}
	}
	if selected < 0 {
		return -1, "cancel"
	}
	var query []rune

	for {
		w, h := s.Size()
		layout := ComputeScreenLayout(w, h)
		s.Clear()
		t := currentOverlayTheme()

		header := t.Gradient(title)
		if len(query) > 0 {
			header += fmt.Sprintf(" %s/ %s%s", t.Dim, string(query), Reset)
		}
		drawTextRow(s, 0, w, layout.Fit(header), tcell.StyleDefault)

		q := strings.ToLower(string(query))
		rows := visibleModelRows(entries, q)
		var selectable []int
		selRow := -1
		for ri, ei := range rows {
			if entries[ei].Header {
				continue
			}
			selectable = append(selectable, ei)
			if ei == selected {
				selRow = ri
			}
		}
		if len(selectable) == 0 {
			selected = -1
			selRow = -1
		} else if selRow < 0 {
			// Query changed (or selection filtered out): reset to the
			// first visible selectable, matching TcellPickOne.
			selected = selectable[0]
			for ri, ei := range rows {
				if ei == selected {
					selRow = ri
					break
				}
			}
		}
		move := func(delta int) {
			if len(selectable) == 0 || selected < 0 {
				return
			}
			pos := 0
			for i, ei := range selectable {
				if ei == selected {
					pos = i
					break
				}
			}
			pos += delta
			if pos < 0 {
				pos = 0
			}
			if pos >= len(selectable) {
				pos = len(selectable) - 1
			}
			selected = selectable[pos]
		}

		maxVis := layout.PickerRows()
		start := 0
		if selRow >= maxVis {
			start = selRow - maxVis + 1
		}
		end := start + maxVis
		if end > len(rows) {
			end = len(rows)
		}

		if len(rows) == 0 {
			drawTextRow(s, 1, w, fmt.Sprintf(" %s(no matches)%s", t.Dim, Reset), tcell.StyleDefault)
		} else {
			y := 1
			for ri := start; ri < end && y < h; ri++ {
				e := entries[rows[ri]]
				switch {
				case e.Header:
					drawTextRow(s, y, w, layout.Fit(fmt.Sprintf(" %s%s%s", t.Accent, t.Bold+e.Label, Reset)), tcell.StyleDefault)
				case rows[ri] == selected:
					activeMark := " "
					if e.Active {
						activeMark = "*"
					}
					drawTextRow(s, y, w, layout.Fit(fmt.Sprintf(" %s>%s%s %s%s%s", t.Accent, activeMark, Reset, t.Bold, e.Label, Reset)), tcell.StyleDefault)
				case e.Active:
					drawTextRow(s, y, w, layout.Fit(fmt.Sprintf("  %s*%s %s%s%s", t.Accent, Reset, t.Bold, e.Label, Reset)), tcell.StyleDefault)
				case e.AddProvider:
					drawTextRow(s, y, w, layout.Fit(fmt.Sprintf(" -  %s%s%s", t.Accent, e.Label, Reset)), tcell.StyleDefault)
				default:
					drawTextRow(s, y, w, layout.Fit(fmt.Sprintf(" -  %s%s%s", t.Dim, e.Label, Reset)), tcell.StyleDefault)
				}
				y++
			}
			if rem := len(rows) - end; rem > 0 && y < h {
				drawTextRow(s, y, w, fmt.Sprintf(" %s(%d more ...)%s", t.Dim, rem, Reset), tcell.StyleDefault)
			}
		}
		if h > 1 {
			hint := "Enter: use · Ctrl+E: edit model · Esc: cancel"
			if layout.Compact {
				hint = "Enter · ^E: edit · Esc"
			}
			drawTextRow(s, h-1, w, layout.Fit(fmt.Sprintf(" %s%s%s", t.Dim, hint, Reset)), tcell.StyleDefault)
		}
		s.HideCursor()
		s.Show()

		ev := pollOverlayEvent(s)
		if ev == nil { // ctx cancelled (SIGINT): abort so Run can restore the terminal
			return -1, "cancel"
		}
		switch e := ev.(type) {
		case *tcell.EventResize:
			s.Sync()
		case *tcell.EventMouse:
			btns := e.Buttons()
			_, clickY := e.Position()
			switch {
			case btns&tcell.WheelUp != 0:
				move(-1)
			case btns&tcell.WheelDown != 0:
				move(1)
			case btns&tcell.Button1 != 0 && clickY >= 1:
				if ri := start + (clickY - 1); ri >= 0 && ri < len(rows) && !entries[rows[ri]].Header {
					return rows[ri], "select"
				}
			}
		case *tcell.EventKey:
			switch e.Key() {
			case tcell.KeyEscape, tcell.KeyCtrlC:
				return -1, "cancel"
			case tcell.KeyCtrlE:
				if selected >= 0 && selected < len(entries) && entries[selected].Model != "" {
					return selected, "edit"
				}
			case tcell.KeyEnter:
				if selected < 0 {
					return -1, "cancel"
				}
				return selected, "select"
			case tcell.KeyUp:
				move(-1)
			case tcell.KeyDown:
				move(1)
			case tcell.KeyPgUp:
				move(-10)
			case tcell.KeyPgDn:
				move(10)
			case tcell.KeyBackspace, tcell.KeyBackspace2:
				if len(query) > 0 {
					query = query[:len(query)-1]
				}
			case tcell.KeyRune:
				query = append(query, e.Rune())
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
		layout := ComputeScreenLayout(w, h)
		s.Clear()
		th := activeOverlayTheme()

		t := currentOverlayTheme()
		header := t.Gradient(title)
		if len(query) > 0 {
			header += fmt.Sprintf(" %s/ %s%s", t.Dim, string(query), Reset)
		}
		drawTextRow(s, 0, w, layout.Fit(header), tcell.StyleDefault)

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
			maxVis := layout.PickerRows()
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
					drawTextRow(s, y, w, layout.Fit(fmt.Sprintf(" %s>%s %s%s %s%s", t.Accent, Reset, t.Bold, mark, items[orig], Reset)), tcell.StyleDefault)
				} else if checked[orig] {
					drawTextRow(s, y, w, layout.Fit(fmt.Sprintf(" - %s%s%s %s%s", t.Accent, mark, Reset, items[orig], Reset)), tcell.StyleDefault)
				} else {
					drawTextRow(s, y, w, layout.Fit(fmt.Sprintf(" - %s%s %s%s", t.Dim, mark, items[orig], Reset)), tcell.StyleDefault)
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
				maxVis := layout.PickerRows()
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
// On Compact/Tiny widths the label stacks above the input (full
// width, horizontally scrolled to keep the cursor visible)
// instead of sharing its row.
func TcellField(s tcell.Screen, title, label, hint string) (string, bool) {
	var buf []rune
	for {
		w, h := s.Size()
		layout := ComputeScreenLayout(w, h)
		s.Clear()
		t := currentOverlayTheme()
		if title != "" {
			drawTextRow(s, 0, w, layout.Fit(t.Gradient(title)), tcell.StyleDefault)
		}
		contentY := 1
		if title == "" {
			contentY = 0
		}
		labelRunes := len([]rune(label))

		// Input column and visible width in this layout: beside
		// the label on desktop, below it (full width) on mobile.
		inputCol, inputY, avail := labelRunes, contentY, w-labelRunes
		indent := ""
		if layout.StackedLabels() {
			indent = strings.Repeat(" ", layout.Padding())
			inputCol = layout.Padding()
			inputY = contentY + 1
			avail = layout.InnerWidth() - layout.Padding()
		}
		if avail < 1 {
			avail = 1
		}
		// Keep the (end) cursor visible by scrolling the input.
		offset := 0
		if len(buf) > avail {
			offset = len(buf) - avail
		}
		end := offset + avail
		if end > len(buf) {
			end = len(buf)
		}
		visible := string(buf[offset:end])
		hintText := ""
		if len(buf) == 0 && hint != "" {
			hintText = t.Dim + hint + Reset
		}

		if layout.StackedLabels() {
			labelLine := indent + t.Accent + label + Reset
			if contentY < h {
				drawTextRow(s, contentY, w, layout.Fit(labelLine), tcell.StyleDefault)
			}
			if inputY < h {
				drawTextRow(s, inputY, w, indent+visible+hintText, tcell.StyleDefault)
			}
		} else {
			line := t.Accent + label + Reset + visible + hintText
			if contentY < h {
				drawTextRow(s, contentY, w, line, tcell.StyleDefault)
			}
		}
		cx := inputCol + (len(buf) - offset)
		if cx >= w {
			cx = w - 1
		}
		if cx < 0 {
			cx = 0
		}
		if inputY < h && w > 0 {
			s.ShowCursor(cx, inputY)
		} else {
			s.HideCursor()
		}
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
	line = ClampLine(line, maxW)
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
		layout := ComputeScreenLayout(w, h)
		t := ThemeByName(names[selected])
		s.SetStyle(tcell.StyleDefault)
		s.Clear()

		drawTextRow(s, 0, w, layout.Fit(fmt.Sprintf("%s%s", t.Gradient(title), Reset)), tcell.StyleDefault)

		if !layout.Compact && layout.Width >= 64 && layout.Height >= 8 {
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

			listH := layout.VisibleRows(2)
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
			// Stacked layout for narrow/short terminals: a short
			// list on top, preview below it in the remaining rows.
			maxList := layout.Height / 3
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
		layout := ComputeScreenLayout(w, h)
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
		drawTextRow(s, 0, w, layout.Fit(header), tcell.StyleDefault)

		if layout.Height > 2 {
			drawTextRow(s, 2, w, layout.Fit(fmt.Sprintf("  %sEffort:%s %s%s%s", t.Dim, Reset, t.Bold, state.Levels[state.Index], Reset)), tcell.StyleDefault)
		}

		// Compute spacing so the meter scales to the safe inner
		// width (the meter row itself starts with two spaces).
		n := len(state.Levels)
		segW := 6
		if n > 1 {
			avail := layout.InnerWidth() - 2 - n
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

		if layout.Height > 4 {
			drawTextRow(s, 4, w, layout.Fit(meter.String()), tcell.StyleDefault)
		}
		if layout.Height > 5 {
			drawTextRow(s, 5, w, layout.Fit(labels.String()), tcell.StyleDefault)
		}
		if layout.Height > 7 {
			hint := "Left/Right: adjust · Space: toggle · M: model/provider · E: levels · Enter: save · Esc: cancel"
			switch {
			case layout.Tiny:
				hint = "←/→ adjust · Space · Enter save"
			case layout.Compact:
				hint = "Left/Right adjust · Space · Enter save"
			}
			drawTextRow(s, 7, w, layout.Fit(fmt.Sprintf("%s%s%s", t.Dim, hint, Reset)), tcell.StyleDefault)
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

func formatSettingValue(t Theme, it SettingItem, cur any) string {
	switch it.Kind {
	case SettingAction:
		return t.Bold + "›" + Reset
	case SettingBool:
		b, _ := cur.(bool)
		if b {
			return t.Accent + "● on" + Reset
		}
		return t.Dim + "○ off" + Reset
	case SettingColor:
		s, _ := cur.(string)
		if s == "" {
			return t.Dim + "(unset)" + Reset
		}
		return s
	default:
		if cur == nil || fmt.Sprintf("%v", cur) == "" {
			return t.Dim + "(unset)" + Reset
		}
		return t.Dim + fmt.Sprintf("%v", cur) + Reset
	}
}

// TcellOpenSettings runs the interactive tabbed /settings browser directly on the tcell screen.
func TcellOpenSettings(s tcell.Screen, m *Manager, vals map[string]any) {
	if s == nil || m == nil {
		return
	}
	if vals == nil {
		vals = map[string]any{}
	}
	cats := m.Settings.Categories()
	if len(cats) == 0 {
		return
	}

	catIdx := 0
	itemIdx := 0
	scroll := 0

	for {
		cat := cats[catIdx]
		items := m.Settings.ByCategory(cat)
		sort.SliceStable(items, func(i, j int) bool {
			wi := strings.HasPrefix(items[i].Key, "web.")
			wj := strings.HasPrefix(items[j].Key, "web.")
			if wi != wj {
				return !wi // non-web items first, Web Search section after
			}
			if wi && wj {
				ai := items[i].Kind == SettingAction
				aj := items[j].Kind == SettingAction
				if ai != aj {
					return !ai // Configure Keys last in Web Search
				}
			}
			return items[i].Label < items[j].Label
		})
		if itemIdx >= len(items) {
			itemIdx = len(items) - 1
		}
		if itemIdx < 0 {
			itemIdx = 0
		}

		w, h := s.Size()
		layout := ComputeScreenLayout(w, h)
		t := currentOverlayTheme()
		maxVis := layout.VisibleRows(5)
		if maxVis < 1 {
			maxVis = 1
		}
		scroll = ScrollToVisible(itemIdx, len(items), maxVis, scroll)

		s.Clear()
		drawTextRow(s, 0, w, layout.Fit(t.Gradient("Settings")), tcell.StyleDefault)

		type tabSpan struct{ start, end int }
		tabSpans := make([]tabSpan, len(cats))
		var tabLine strings.Builder
		tabLine.WriteByte(' ')
		curX := 1
		for i, c := range cats {
			if i > 0 {
				tabLine.WriteString("  ")
				curX += 2
			}
			start := curX
			if i == catIdx {
				txt := "[" + c + "]"
				tabLine.WriteString(t.Accent + t.Bold + txt + Reset)
				curX += len([]rune(txt))
			} else {
				tabLine.WriteString(t.Dim + c + Reset)
				curX += len([]rune(c))
			}
			tabSpans[i] = tabSpan{start: start, end: curX}
		}
		drawTextRow(s, 1, w, layout.Fit(tabLine.String()), tcell.StyleDefault)

		// Snug label column based on the actual labels in this category.
		labelW := 12
		for _, it := range items {
			if rl := len([]rune(it.Label)); rl > labelW {
				labelW = rl
			}
		}
		maxLabelW := w - 16
		if maxLabelW < 12 {
			maxLabelW = 12
		}
		if labelW > maxLabelW {
			labelW = maxLabelW
		}

		end := scroll + maxVis
		if end > len(items) {
			end = len(items)
		}
		rowItem := make(map[int]int, end-scroll)
		y := 3
		inWeb := false
		for i := scroll; i < end && y < h-1; i++ {
			it := items[i]
			if strings.HasPrefix(it.Key, "web.") && !inWeb {
				inWeb = true
				if i > scroll && y+2 < h-1 {
					y++
				}
				drawTextRow(s, y, w, layout.Fit(fmt.Sprintf(" %s%sWeb Search%s", t.Accent, t.Bold, Reset)), tcell.StyleDefault)
				y++
				if y >= h-1 {
					break
				}
			}
			cur := vals[it.Key]
			if cur == nil {
				cur = it.Default
			}
			valStr := formatSettingValue(t, it, cur)
			lbl := clampRunes(it.Label, labelW)
			indent := "   "
			if inWeb {
				indent = "    "
			}
			lblStyle := t.Dim
			if i == itemIdx || it.Kind == SettingAction {
				lblStyle = t.Bold
			}
			var line string
			if i == itemIdx {
				line = fmt.Sprintf(" %s>%s%s%s%-*s%s  %s", t.Accent, Reset, indent[2:], lblStyle, labelW, lbl, Reset, valStr)
			} else {
				line = fmt.Sprintf("%s%s%-*s%s  %s", indent, lblStyle, labelW, lbl, Reset, valStr)
			}
			drawTextRow(s, y, w, layout.Fit(line), tcell.StyleDefault)
			rowItem[y] = i
			y++
		}
		if rem := len(items) - end; rem > 0 && y < h-1 {
			drawTextRow(s, y, w, layout.Fit(fmt.Sprintf("   %s(%d more ...)%s", t.Dim, rem, Reset)), tcell.StyleDefault)
		}
		if h > 1 {
			hint := "↑/↓: item · ←/→/Tab: category · Enter/Space/Tap: edit · Esc"
			if layout.Compact {
				hint = "↑/↓ · Tab: cat · Tap/Enter · Esc"
			}
			drawTextRow(s, h-1, w, layout.Fit(fmt.Sprintf(" %s%s%s", t.Dim, hint, Reset)), tcell.StyleDefault)
		}
		s.HideCursor()
		s.Show()

		ev := pollOverlayEvent(s)
		if ev == nil {
			return
		}
		switch e := ev.(type) {
		case *tcell.EventResize:
			s.Sync()
		case *tcell.EventMouse:
			btns := e.Buttons()
			mx, my := e.Position()
			if btns&tcell.WheelUp != 0 && itemIdx > 0 {
				itemIdx--
			} else if btns&tcell.WheelDown != 0 && itemIdx < len(items)-1 {
				itemIdx++
			} else if btns&tcell.Button1 != 0 {
				if my == 1 {
					for i, sp := range tabSpans {
						if mx >= sp.start && mx < sp.end {
							catIdx = i
							itemIdx, scroll = 0, 0
							break
						}
					}
				} else if idx, ok := rowItem[my]; ok {
					itemIdx = idx
					applySettingEdit(s, m, cat, items[itemIdx], vals)
				}
			}
		case *tcell.EventKey:
			switch e.Key() {
			case tcell.KeyEscape, tcell.KeyCtrlC:
				return
			case tcell.KeyLeft:
				catIdx = (catIdx - 1 + len(cats)) % len(cats)
				itemIdx, scroll = 0, 0
			case tcell.KeyRight, tcell.KeyTab:
				catIdx = (catIdx + 1) % len(cats)
				itemIdx, scroll = 0, 0
			case tcell.KeyUp:
				if itemIdx > 0 {
					itemIdx--
				}
			case tcell.KeyDown:
				if itemIdx < len(items)-1 {
					itemIdx++
				}
			case tcell.KeyRune:
				switch e.Rune() {
				case 'q', 'Q':
					return
				case 'h':
					catIdx = (catIdx - 1 + len(cats)) % len(cats)
					itemIdx, scroll = 0, 0
				case 'l':
					catIdx = (catIdx + 1) % len(cats)
					itemIdx, scroll = 0, 0
				case 'k':
					if itemIdx > 0 {
						itemIdx--
					}
				case 'j':
					if itemIdx < len(items)-1 {
						itemIdx++
					}
				case ' ':
					if len(items) > 0 {
						applySettingEdit(s, m, cat, items[itemIdx], vals)
					}
				}
			case tcell.KeyEnter:
				if len(items) > 0 {
					applySettingEdit(s, m, cat, items[itemIdx], vals)
				}
			}
		}
	}
}

func applySettingEdit(s tcell.Screen, m *Manager, cat string, it SettingItem, vals map[string]any) {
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
				if it.Key == "appearance.theme" {
					SetOverlayTheme(ThemeByName(it.Options[oIdx]))
				}
			}
		}
	case SettingColor:
		curStr, _ := cur.(string)
		if hex, ok := TcellPickColor(s, it.Label, curStr); ok {
			vals[it.Key] = hex
		}
	case SettingString:
		if v, ok := TcellField(s, "Settings · "+cat, it.Label+": ", ""); ok {
			vals[it.Key] = strings.TrimSpace(v)
		}
	}
	_ = SaveSettings(vals)
}
