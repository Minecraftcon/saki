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

func pollOverlayEvent(s tcell.Screen) tcell.Event {
	if overlayPoll != nil {
		return overlayPoll()
	}
	return s.PollEvent()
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
			drawTextRow(s, 1, w, fmt.Sprintf(" %s(no matches)%s", Dim, Reset), tcell.StyleDefault)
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
			drawTextRow(s, 1, w, fmt.Sprintf(" %s(no matches)%s", Dim, Reset), tcell.StyleDefault)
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

// TcellPickTheme renders a single-select theme picker with a live preview below.
func TcellPickTheme(s tcell.Screen, title string, names []string) int {
	if len(names) == 0 {
		return -1
	}
	selected := 0
	for {
		w, h := s.Size()
		t := ThemeByName(names[selected])
		s.SetStyle(tcell.StyleDefault)
		s.Clear()

		drawTextRow(s, 0, w, fmt.Sprintf("%s%s%s", t.Gradient(title), "", Reset), tcell.StyleDefault)
		y := 1
		for i, name := range names {
			if y >= h {
				break
			}
			if i == selected {
				drawTextRow(s, y, w, fmt.Sprintf(" > %s", t.Gradient(name)), tcell.StyleDefault)
			} else {
				drawTextRow(s, y, w, fmt.Sprintf(" - %s%s%s", t.Dim, name, Reset), tcell.StyleDefault)
			}
			y++
		}
		y++
		for _, line := range ThemePreviewLines(t) {
			if y >= h {
				break
			}
			drawTextRow(s, y, w, line, tcell.StyleDefault)
			y++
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
