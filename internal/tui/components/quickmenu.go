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
	hintText := "Space: toggle multimodal · Enter: save · Esc: close"
	layout := LayoutForWidth(width)
	if width > 0 {
		switch {
		case layout.Tiny:
			hintText = "Space toggle · Enter save · Esc"
		case layout.Compact:
			hintText = "Space toggle · Enter save · Esc close"
		}
		// Clamp the model name / hint to the safe inner width so
		// the toggle never overflows a narrow mobile screen.
		header = layout.Fit(header)
	}
	hint := fmt.Sprintf("  %s%s%s", t.Dim, hintText, Reset)
	if width > 0 {
		hint = layout.Fit(hint)
	}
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

// OutsideWriteQuickMenu is the human-in-the-loop approval prompt shown
// (under the chatbox, like the reasoning meter) when the agent wants to
// write a file outside the workspace root. The human picks exactly one of:
//
//	Yes                    allow this write once
//	No                     deny this write once
//	Don't ask again, Yes   allow + remember for this directory (persisted)
//	Don't ask again, No    deny + remember for this directory (persisted)
//
// ↑/↓ or j/k move, 1-4 jump-confirm, Enter/Space confirm, Esc/Ctrl+C = No.
type OutsideWriteQuickMenu struct {
	Pos      QuickMenuPosition
	Path     string
	Index    int // selected option; callers default to 1 (No) — safe default
	OnAction func(action string, state *OutsideWriteQuickMenu)
}

// OutsideWriteOptionActions[i] is the OnAction action string for option i.
var OutsideWriteOptionActions = []string{"allow_once", "deny_once", "allow_always", "deny_always"}

// OutsideWriteOptions are the display labels, in selection order.
var OutsideWriteOptions = []string{
	"Yes",
	"No",
	"Don't ask again, Yes",
	"Don't ask again, No",
}

func (m *OutsideWriteQuickMenu) Name() string                { return "outside_write" }
func (m *OutsideWriteQuickMenu) Position() QuickMenuPosition { return m.Pos }

func (m *OutsideWriteQuickMenu) clampIndex() {
	if m.Index < 0 {
		m.Index = 0
	}
	if m.Index >= len(OutsideWriteOptions) {
		m.Index = len(OutsideWriteOptions) - 1
	}
}

func (m *OutsideWriteQuickMenu) Render(t Theme, width int) []string {
	m.clampIndex()
	path := m.Path
	layout := LayoutForWidth(width)
	var lines []string
	if width > 0 && layout.Compact {
		// Mobile widths: the one-line header alone is wider
		// than the screen, so wrap it — title on one row, the
		// path tail (filename end) on the next, sized to what
		// actually fits beside its prefix.
		lines = append(lines, fmt.Sprintf("  %sHIL approval%s", t.Gradient("HIL approval"), Reset))
		const prefix = "Outside workspace write: "
		budget := layout.InnerWidth() - 2 - len([]rune(prefix))
		if budget < 1 {
			budget = 1
		}
		if r := []rune(path); len(r) > budget {
			if budget == 1 {
				path = "…"
			} else {
				path = "…" + string(r[len(r)-budget+1:])
			}
		}
		lines = append(lines, layout.Fit(fmt.Sprintf("  %s%s%s%s", t.Dim, prefix, path, Reset)))
	} else {
		// Clamp the path to the available width (keep the tail — the filename
		// end is the informative part for deep paths). The header prefix
		// ("  HIL approvalOutside workspace write ") is ~38 visible cells.
		maxPath := width - 40
		if maxPath < 12 {
			maxPath = 12
		}
		if r := []rune(path); len(r) > maxPath && maxPath > 1 {
			path = "…" + string(r[len(r)-maxPath+1:])
		}
		lines = append(lines, fmt.Sprintf("  %sOutside workspace write%s %s%s%s", t.Gradient("HIL approval"), Reset, t.Dim, path, Reset))
	}
	for i, opt := range OutsideWriteOptions {
		var line string
		if i == m.Index {
			line = fmt.Sprintf("  %s▸ %s%s", t.Accent, opt, Reset)
		} else {
			line = fmt.Sprintf("  %s  %s%s", t.Dim, opt, Reset)
		}
		if width > 0 && layout.Compact {
			line = layout.Fit(line)
		}
		lines = append(lines, line)
	}
	hintText := "↑/↓: choose · Enter: confirm · Esc: No"
	if width > 0 && layout.Tiny {
		hintText = "↑/↓ choose · Enter · Esc: No"
	}
	hint := fmt.Sprintf("  %s%s%s", t.Dim, hintText, Reset)
	if width > 0 && layout.Compact {
		hint = layout.Fit(hint)
	}
	lines = append(lines, hint)
	return lines
}

func (m *OutsideWriteQuickMenu) confirm() {
	m.clampIndex()
	if m.OnAction != nil {
		m.OnAction(OutsideWriteOptionActions[m.Index], m)
	}
}

func (m *OutsideWriteQuickMenu) HandleKey(e *tcell.EventKey) (consumed bool, done bool) {
	m.clampIndex()
	switch e.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlC:
		if m.OnAction != nil {
			m.OnAction("deny_once", m)
		}
		return true, true
	case tcell.KeyEnter:
		m.confirm()
		return true, true
	case tcell.KeyUp:
		if m.Index > 0 {
			m.Index--
		}
		return true, false
	case tcell.KeyDown:
		if m.Index < len(OutsideWriteOptions)-1 {
			m.Index++
		}
		return true, false
	case tcell.KeyRune:
		switch e.Rune() {
		case ' ':
			m.confirm()
			return true, true
		case 'k':
			if m.Index > 0 {
				m.Index--
			}
			return true, false
		case 'j':
			if m.Index < len(OutsideWriteOptions)-1 {
				m.Index++
			}
			return true, false
		case '1', '2', '3', '4':
			m.Index = int(e.Rune() - '1')
			m.confirm()
			return true, true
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

	layout := LayoutForWidth(width)
	n := len(m.Levels)
	segW := 6
	if n > 1 {
		avail := width - 8 - n
		if width > 0 {
			// Scale to the safe inner width (same budget the
			// full-screen reasoning meter uses).
			avail = layout.InnerWidth() - 2 - n
		}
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

	hintText := "Left/Right: adjust · Space: toggle · M: scope · Enter: save · Esc: close"
	if width > 0 {
		switch {
		case layout.Tiny:
			hintText = "←/→ adjust · Space · Enter save"
		case layout.Compact:
			hintText = "Left/Right adjust · Space · Enter save"
		}
		header = layout.Fit(header)
	}
	hint := fmt.Sprintf("  %s%s%s", t.Dim, hintText, Reset)
	meterLine, labelsLine := meter.String(), labels.String()
	if width > 0 {
		hint = layout.Fit(hint)
		meterLine = layout.Fit(meterLine)
		labelsLine = layout.Fit(labelsLine)
	}
	return []string{header, meterLine, labelsLine, hint}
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
