package components

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// SessionEntry is one row in the interactive session manager overlay.
type SessionEntry struct {
	ID        string
	Name      string
	UpdatedAt string
	Group     string // optional section header (e.g. "Today", "Yesterday", or directory)
	Active    bool
}

// SessionAction describes the user's chosen operation in TcellManageSessions.
type SessionAction struct {
	Kind string   // "resume", "rename", "delete", "" (cancelled)
	ID   string   // target ID for resume/rename/single delete
	IDs  []string // selected IDs for bulk delete
}

// TcellManageSessions renders a theme-matched, responsive session list
// (following TcellPickProvider conventions) with instant type-to-search,
// edit mode (Alt+E), multiselect ([x] checkboxes, Alt+Space / Space in edit
// mode, Alt+A select/clear all), rename (Alt+R), delete (Alt+D / Del),
// and resume (Enter).
func TcellManageSessions(s tcell.Screen, title string, entries []SessionEntry) SessionAction {
	if s == nil || len(entries) == 0 {
		return SessionAction{}
	}
	cursor := 0
	for i, e := range entries {
		if e.Active {
			cursor = i
			break
		}
	}
	editMode := false
	selected := map[string]bool{}
	query := ""

	filterIdx := func() []int {
		if query == "" {
			out := make([]int, len(entries))
			for i := range entries {
				out[i] = i
			}
			return out
		}
		q := strings.ToLower(query)
		var out []int
		for i, e := range entries {
			if strings.Contains(strings.ToLower(e.Name), q) || strings.Contains(strings.ToLower(e.ID), q) {
				out = append(out, i)
			}
		}
		return out
	}

	selectedIDs := func() []string {
		var ids []string
		for _, e := range entries {
			if selected[e.ID] {
				ids = append(ids, e.ID)
			}
		}
		return ids
	}

	scroll := 0
	for {
		visible := filterIdx()
		if len(visible) == 0 {
			cursor = 0
		} else if cursor >= len(visible) {
			cursor = len(visible) - 1
		}
		if cursor < 0 {
			cursor = 0
		}

		w, h := s.Size()
		layout := ComputeScreenLayout(w, h)
		t := currentOverlayTheme()
		maxVis := layout.VisibleRows(4)
		if maxVis < 1 {
			maxVis = 1
		}
		scroll = ScrollToVisible(cursor, len(visible), maxVis, scroll)

		s.Clear()
		header := title
		if editMode || len(selected) > 0 {
			header = fmt.Sprintf("%s  ·  %d selected", title, len(selected))
		}
		if query != "" {
			header += "  /" + query
		}
		drawTextRow(s, 0, w, layout.Fit(t.Gradient(header)), tcell.StyleDefault)

		end := scroll + maxVis
		if end > len(visible) {
			end = len(visible)
		}
		y := 2
		lastGroup := ""
		if scroll > 0 && scroll-1 < len(visible) {
			lastGroup = entries[visible[scroll-1]].Group
		}
		for vi := scroll; vi < end && y < h-1; vi++ {
			e := entries[visible[vi]]
			if e.Group != "" && e.Group != lastGroup {
				lastGroup = e.Group
				drawTextRow(s, y, w, layout.Fit(fmt.Sprintf(" %s%s%s%s", t.Accent, t.Bold, e.Group, Reset)), tcell.StyleDefault)
				y++
				if y >= h-1 {
					break
				}
			}
			name := e.Name
			if name == "" {
				name = e.ID
			}
			mark := " "
			if e.Active {
				mark = t.Accent + "*" + Reset
			}
			check := ""
			if editMode || len(selected) > 0 {
				if selected[e.ID] {
					check = t.Accent + "[x]" + Reset + " "
				} else {
					check = t.Dim + "[ ]" + Reset + " "
				}
			}

			var line string
			if vi == cursor {
				if layout.Compact || e.UpdatedAt == "" {
					line = fmt.Sprintf(" %s>%s %s%s %s%s%s", t.Accent, Reset, check, mark, t.Bold, name, Reset)
				} else {
					maxName := w - 28
					if maxName < 12 {
						maxName = 12
					}
					line = fmt.Sprintf(" %s>%s %s%s %s%-*s%s  %s%s%s", t.Accent, Reset, check, mark, t.Bold, maxName, clampRunes(name, maxName), Reset, t.Dim, e.UpdatedAt, Reset)
				}
			} else {
				if layout.Compact || e.UpdatedAt == "" {
					line = fmt.Sprintf("   %s%s %s%s%s", check, mark, t.Dim, name, Reset)
				} else {
					maxName := w - 28
					if maxName < 12 {
						maxName = 12
					}
					line = fmt.Sprintf("   %s%s %s%-*s%s  %s%s%s", check, mark, t.Dim, maxName, clampRunes(name, maxName), Reset, t.Dim, e.UpdatedAt, Reset)
				}
			}
			drawTextRow(s, y, w, layout.Fit(line), tcell.StyleDefault)
			y++
		}
		if rem := len(visible) - end; rem > 0 && y < h-1 {
			drawTextRow(s, y, w, layout.Fit(fmt.Sprintf("   %s(%d more ...)%s", t.Dim, rem, Reset)), tcell.StyleDefault)
		}

		if h > 1 {
			hint := "Type to search · Enter: open · Alt+E: edit · Alt+R: rename · Alt+D: del · Esc"
			if layout.Compact {
				hint = "Type: search · Enter · Alt+E/R/D · Esc"
			}
			if editMode || len(selected) > 0 {
				hint = "Space: toggle · Alt+A: all · Alt+R: rename · Alt+D: del · Alt+E: done · Esc"
				if layout.Compact {
					hint = "Spc: sel · Alt+A/R/D/E · Esc"
				}
			}
			drawTextRow(s, h-1, w, layout.Fit(fmt.Sprintf(" %s%s%s", t.Dim, hint, Reset)), tcell.StyleDefault)
		}
		s.HideCursor()
		s.Show()

		ev := pollOverlayEvent(s)
		if ev == nil {
			return SessionAction{}
		}
		switch e := ev.(type) {
		case *tcell.EventResize:
			s.Sync()
		case *tcell.EventMouse:
			btns := e.Buttons()
			_, my := e.Position()
			if btns&tcell.WheelUp != 0 && cursor > 0 {
				cursor--
			} else if btns&tcell.WheelDown != 0 && cursor < len(visible)-1 {
				cursor++
			} else if btns&tcell.Button1 != 0 && my >= 2 && my < 2+(end-scroll) {
				vi := scroll + (my - 2)
				if vi >= 0 && vi < len(visible) {
					cursor = vi
					if editMode || len(selected) > 0 {
						id := entries[visible[cursor]].ID
						if selected[id] {
							delete(selected, id)
						} else {
							selected[id] = true
						}
					} else {
						return SessionAction{Kind: "resume", ID: entries[visible[cursor]].ID}
					}
				}
			}
		case *tcell.EventKey:
			switch e.Key() {
			case tcell.KeyCtrlC:
				return SessionAction{}
			case tcell.KeyEscape:
				if query != "" {
					query = ""
					continue
				}
				if len(selected) > 0 {
					selected = map[string]bool{}
					continue
				}
				if editMode {
					editMode = false
					continue
				}
				return SessionAction{}
			case tcell.KeyBackspace, tcell.KeyBackspace2:
				if len(query) > 0 {
					rs := []rune(query)
					query = string(rs[:len(rs)-1])
				}
			case tcell.KeyUp:
				if cursor > 0 {
					cursor--
				}
			case tcell.KeyDown:
				if cursor < len(visible)-1 {
					cursor++
				}
			case tcell.KeyEnter:
				if len(visible) > 0 {
					return SessionAction{Kind: "resume", ID: entries[visible[cursor]].ID}
				}
			case tcell.KeyDelete:
				if ids := selectedIDs(); len(ids) > 0 {
					return SessionAction{Kind: "delete", IDs: ids}
				}
				if len(visible) > 0 {
					id := entries[visible[cursor]].ID
					return SessionAction{Kind: "delete", ID: id, IDs: []string{id}}
				}
			case tcell.KeyRune:
				r := e.Rune()
				if e.Modifiers()&tcell.ModAlt != 0 {
					switch r {
					case ' ':
						if len(visible) > 0 {
							editMode = true
							id := entries[visible[cursor]].ID
							if selected[id] {
								delete(selected, id)
							} else {
								selected[id] = true
							}
						}
					case 'e', 'E':
						editMode = !editMode
					case 'a', 'A':
						editMode = true
						allSel := len(visible) > 0
						for _, idx := range visible {
							if !selected[entries[idx].ID] {
								allSel = false
								break
							}
						}
						if allSel {
							for _, idx := range visible {
								delete(selected, entries[idx].ID)
							}
						} else {
							for _, idx := range visible {
								selected[entries[idx].ID] = true
							}
						}
					case 'r', 'R':
						if len(visible) > 0 {
							return SessionAction{Kind: "rename", ID: entries[visible[cursor]].ID}
						}
					case 'd', 'D':
						if ids := selectedIDs(); len(ids) > 0 {
							return SessionAction{Kind: "delete", IDs: ids}
						}
						if len(visible) > 0 {
							id := entries[visible[cursor]].ID
							return SessionAction{Kind: "delete", ID: id, IDs: []string{id}}
						}
					}
					continue
				}
				if r == ' ' && editMode {
					if len(visible) > 0 {
						id := entries[visible[cursor]].ID
						if selected[id] {
							delete(selected, id)
						} else {
							selected[id] = true
						}
					}
					continue
				}
				query += string(r)
			}
		}
	}
}
