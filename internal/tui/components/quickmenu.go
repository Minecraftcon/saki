package components

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// QuickMenuPosition specifies where a QuickMenu renders relative to the chatbox.
type QuickMenuPosition int

const (
	QuickMenuBelow QuickMenuPosition = iota
	QuickMenuAbove
)

// QuickMenu is a modular inline UI component that renders above or below the
// chatbox without taking over the full terminal screen.
type QuickMenu interface {
	Name() string
	Position() QuickMenuPosition
	Render(t Theme, width int) []string
	HandleKey(e *tcell.EventKey) (consumed bool, done bool)
}

// VisionQuickMenu renders a compact inline multimodal/vision toggle under the chatbox.
type VisionQuickMenu struct {
	Pos      QuickMenuPosition
	Model    string
	Enabled  bool
	OnAction func(action string, state *VisionQuickMenu)
}

func (m *VisionQuickMenu) Name() string                { return "vision" }
func (m *VisionQuickMenu) Position() QuickMenuPosition { return m.Pos }

func (m *VisionQuickMenu) Render(t Theme, width int) []string {
	check := " "
	title := t.Dim + "Vision" + Reset
	boxColor := t.Dim
	if m.Enabled {
		check = "x"
		title = t.Gradient("Vision")
		boxColor = t.Accent
	}
	header := fmt.Sprintf("  %s  %s[%s%s%s]%s  %smodel: %s%s",
		title, t.Border, boxColor, check, t.Border, Reset, t.Dim, m.Model, Reset,
	)
	hint := fmt.Sprintf("  %sSpace: toggle multimodal · Enter: save · Esc: close%s", t.Dim, Reset)
	return []string{header, hint}
}

func (m *VisionQuickMenu) HandleKey(e *tcell.EventKey) (consumed bool, done bool) {
	switch e.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlC:
		if m.OnAction != nil {
			m.OnAction("cancel", m)
		}
		return true, true
	case tcell.KeyEnter:
		if m.OnAction != nil {
			m.OnAction("save", m)
		}
		return true, true
	case tcell.KeyRune:
		if e.Rune() == ' ' {
			m.Enabled = !m.Enabled
			return true, false
		}
	}
	return false, false
}

// ReasoningQuickMenu renders a compact inline reasoning meter directly under
// (or above) the chatbox. When Enabled is false, the meter is grayed out.
type ReasoningQuickMenu struct {
	Pos        QuickMenuPosition
	ScopeLabel string
	Enabled    bool
	Levels     []string
	Index      int
	Saved      bool
	OnAction   func(action string, state *ReasoningQuickMenu)
}

func (m *ReasoningQuickMenu) Name() string { return "reasoning" }
func (m *ReasoningQuickMenu) Position() QuickMenuPosition {
	return m.Pos
}

func (m *ReasoningQuickMenu) Render(t Theme, width int) []string {
	if len(m.Levels) == 0 {
		m.Levels = []string{"low", "medium", "high"}
	}
	if m.Index < 0 {
		m.Index = 0
	}
	if m.Index >= len(m.Levels) {
		m.Index = len(m.Levels) - 1
	}

	check := " "
	title := t.Dim + "Reasoning" + Reset
	if m.Enabled {
		check = "x"
		title = t.Gradient("Reasoning")
	}
	header := fmt.Sprintf("  %s  %s[%s%s%s]%s  %s%s%s",
		title,
		t.Border, func() string {
			if m.Enabled {
				return t.Accent
			}
			return t.Dim
		}(), check, t.Border, Reset,
		t.Dim, m.ScopeLabel, Reset,
	)

	n := len(m.Levels)
	segW := 6
	if n > 1 {
		avail := width - 8 - n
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
	for i, lv := range m.Levels {
		if !m.Enabled {
			if i == m.Index {
				meter.WriteString(fmt.Sprintf("%s●%s", t.Dim, Reset))
			} else {
				meter.WriteString(fmt.Sprintf("%s○%s", t.Dim, Reset))
			}
		} else if i == m.Index {
			meter.WriteString(t.Gradient("●"))
		} else {
			meter.WriteString(fmt.Sprintf("%s○%s", t.Dim, Reset))
		}
		if i < n-1 {
			conn := strings.Repeat("─", segW)
			if m.Enabled && i < m.Index {
				meter.WriteString(t.Gradient(conn))
			} else {
				meter.WriteString(fmt.Sprintf("%s%s%s", t.Dim, conn, Reset))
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
		if m.Enabled && i == m.Index {
			labels.WriteString(fmt.Sprintf("%s%s%s%s", t.Accent, short, Reset, strings.Repeat(" ", pad)))
		} else {
			labels.WriteString(fmt.Sprintf("%s%s%s%s", t.Dim, short, Reset, strings.Repeat(" ", pad)))
		}
	}

	hint := fmt.Sprintf("  %sLeft/Right: adjust · Space: toggle · M: scope · Enter: save · Esc: close%s", t.Dim, Reset)
	return []string{header, meter.String(), labels.String(), hint}
}

func (m *ReasoningQuickMenu) HandleKey(e *tcell.EventKey) (consumed bool, done bool) {
	switch e.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlC:
		m.Saved = false
		if m.OnAction != nil {
			m.OnAction("cancel", m)
		}
		return true, true
	case tcell.KeyEnter:
		m.Saved = true
		if m.OnAction != nil {
			m.OnAction("save", m)
		}
		return true, true
	case tcell.KeyLeft:
		if m.Index > 0 {
			m.Index--
		}
		return true, false
	case tcell.KeyRight:
		if m.Index < len(m.Levels)-1 {
			m.Index++
		}
		return true, false
	case tcell.KeyRune:
		switch e.Rune() {
		case ' ':
			m.Enabled = !m.Enabled
			return true, false
		case 'h':
			if m.Index > 0 {
				m.Index--
			}
			return true, false
		case 'l':
			if m.Index < len(m.Levels)-1 {
				m.Index++
			}
			return true, false
		case 'm', 'M':
			if m.OnAction != nil {
				m.OnAction("scope", m)
			}
			return true, false
		}
	}
	return false, false
}
