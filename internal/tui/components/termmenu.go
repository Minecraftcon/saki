package components

import (
	"fmt"

	"github.com/gdamore/tcell/v2"
)

// TermMenuEntry describes one open terminal in TerminalQuickMenu.
type TermMenuEntry struct {
	Name    string
	Running bool
	Active  bool
}

// TerminalQuickMenu is a QuickMenu that lets the user switch between open
// terminals, spawn a new terminal ("New +"), or terminate one with Alt+T.
type TerminalQuickMenu struct {
	Pos      QuickMenuPosition
	Entries  []TermMenuEntry
	PaneOpen bool
	Index    int
	OnSelect func(idx int) // idx == len(Entries) means "New +"
	OnKill   func(idx int) // Alt+T on an existing terminal
	OnHide   func()        // hide split-screen pane without killing terminals
	OnCancel func()
}

func (m *TerminalQuickMenu) Name() string                { return "terminal" }
func (m *TerminalQuickMenu) Position() QuickMenuPosition { return m.Pos }

func (m *TerminalQuickMenu) totalRows() int {
	n := len(m.Entries) + 1 // +1 for "New +"
	if m.PaneOpen {
		n++ // +1 for "Hide pane"
	}
	return n
}

func (m *TerminalQuickMenu) Render(t Theme, width int) []string {
	total := m.totalRows()
	if m.Index >= total {
		m.Index = total - 1
	}
	if m.Index < 0 {
		m.Index = 0
	}

	lines := []string{fmt.Sprintf("  %sOpen Terminals%s", t.Accent+t.Bold, Reset)}
	for i, e := range m.Entries {
		mark := " "
		if e.Active {
			mark = t.Accent + "*" + Reset
		}
		state := ""
		if !e.Running {
			state = fmt.Sprintf(" %s(exited)%s", t.Dim, Reset)
		}
		if i == m.Index {
			lines = append(lines, fmt.Sprintf("  %s>%s %s %s%s%s%s", t.Accent, Reset, mark, t.Bold, e.Name, Reset, state))
		} else {
			lines = append(lines, fmt.Sprintf("    %s %s%s%s%s", mark, t.Dim, e.Name, Reset, state))
		}
	}
	newIdx := len(m.Entries)
	if m.Index == newIdx {
		lines = append(lines, fmt.Sprintf("  %s>%s   %sNew +%s", t.Accent, Reset, t.Bold, Reset))
	} else {
		lines = append(lines, fmt.Sprintf("      %sNew +%s", t.Dim, Reset))
	}
	if m.PaneOpen {
		hideIdx := newIdx + 1
		if m.Index == hideIdx {
			lines = append(lines, fmt.Sprintf("  %s>%s   %sHide pane%s", t.Accent, Reset, t.Bold, Reset))
		} else {
			lines = append(lines, fmt.Sprintf("      %sHide pane%s", t.Dim, Reset))
		}
	}
	lines = append(lines, fmt.Sprintf("  %sEnter: open/new · Alt+T: terminate · Esc: close%s", t.Dim, Reset))
	return lines
}

func (m *TerminalQuickMenu) HandleKey(e *tcell.EventKey) (consumed bool, done bool) {
	total := m.totalRows()
	switch e.Key() {
	case tcell.KeyEscape:
		if m.OnCancel != nil {
			m.OnCancel()
		}
		return true, true
	case tcell.KeyUp:
		if m.Index > 0 {
			m.Index--
		}
		return true, false
	case tcell.KeyDown:
		if m.Index < total-1 {
			m.Index++
		}
		return true, false
	case tcell.KeyEnter:
		if m.PaneOpen && m.Index == len(m.Entries)+1 {
			if m.OnHide != nil {
				m.OnHide()
			}
			return true, true
		}
		if m.OnSelect != nil {
			m.OnSelect(m.Index)
		}
		return true, true
	case tcell.KeyRune:
		r := e.Rune()
		if e.Modifiers()&tcell.ModAlt != 0 && (r == 't' || r == 'T') {
			if m.Index >= 0 && m.Index < len(m.Entries) && m.OnKill != nil {
				m.OnKill(m.Index)
				return true, len(m.Entries) == 0
			}
			return true, false
		}
	}
	return false, false
}
