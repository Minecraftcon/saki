package components

import (
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
)

// PlanMenuStep describes one step in PlanQuickMenu.
type PlanMenuStep struct {
	ID     int
	Title  string
	Status string // "pending", "running", "done"
	Info   string
}

// PlanScheduleItem describes one active or completed schedule in PlanQuickMenu.
type PlanScheduleItem struct {
	ID             string
	Kind           string // "timer" or "cron"
	Prompt         string
	Status         string
	TimerCondition string
	NextFireAt     time.Time
}

// PlanTaskItem describes one background terminal task in PlanQuickMenu.
type PlanTaskItem struct {
	ID         string
	Command    string
	Status     string // "running", "done", "failed", "killed"
	ElapsedSec int
	Output     string
}

// PlanQuickMenu renders planned tasks, scheduled tasks, and terminal tasks
// directly under the chat input box.
type PlanQuickMenu struct {
	Pos       QuickMenuPosition
	Steps     []PlanMenuStep
	Schedules []PlanScheduleItem
	Tasks     []PlanTaskItem
	Index     int
	SpinFrame int
	OnSelect  func(kind, id string)
	OnClose   func()
}

var planBraille = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (m *PlanQuickMenu) Name() string                { return "tasks" }
func (m *PlanQuickMenu) Position() QuickMenuPosition { return m.Pos }

type planEntryRef struct {
	kind string
	id   string
}

func (m *PlanQuickMenu) selectableRefs() []planEntryRef {
	var refs []planEntryRef
	for _, s := range m.Schedules {
		refs = append(refs, planEntryRef{kind: "schedule", id: s.ID})
	}
	for _, t := range m.Tasks {
		refs = append(refs, planEntryRef{kind: "task", id: t.ID})
	}
	return refs
}

func (m *PlanQuickMenu) Render(t Theme, width int) []string {
	if width < 16 {
		width = 16
	}
	var lines []string
	maxTitle := width - 10
	if maxTitle < 8 {
		maxTitle = 8
	}

	if len(m.Steps) > 0 {
		doneCount := 0
		for _, s := range m.Steps {
			if s.Status == "done" {
				doneCount++
			}
		}
		lines = append(lines, fmt.Sprintf("%sPlanned Tasks%s %s(%d/%d done)%s", t.Bold, Reset, t.Dim, doneCount, len(m.Steps), Reset))
		for _, s := range m.Steps {
			title := clampRunes(s.Title, maxTitle)
			switch s.Status {
			case "done":
				lines = append(lines, fmt.Sprintf("  %s✓ \033[9m%s\033[29m%s", t.Dim, title, Reset))
			case "running":
				wheel := planBraille[m.SpinFrame%len(planBraille)]
				lines = append(lines, fmt.Sprintf("  %s %s%s%s", t.Gradient(wheel), t.Bold, title, Reset))
			default:
				lines = append(lines, fmt.Sprintf("  %s○ %s%s", t.Dim, title, Reset))
			}
		}
	}

	selIdx := 0
	if len(m.Schedules) > 0 {
		lines = append(lines, fmt.Sprintf("%sScheduled Tasks%s", t.Bold, Reset))
		for _, sc := range m.Schedules {
			cursor := "  "
			if selIdx == m.Index {
				cursor = t.Accent + "▸ " + Reset
			}
			selIdx++
			tag := "[Timer]"
			switch sc.Kind {
			case "cron":
				tag = "[Cron]"
			case "interval":
				tag = "[Interval]"
			}
			rem := sc.Status
			if sc.Status == "active" && !sc.NextFireAt.IsZero() {
				d := int(time.Until(sc.NextFireAt).Seconds())
				if d < 0 {
					d = 0
				}
				rem = fmt.Sprintf("%ds", d)
			}
			label := clampRunes(strings.Join(strings.Fields(sc.Prompt), " "), maxTitle-len(rem)-10)
			lines = append(lines, fmt.Sprintf("%s%s%s%s %s %s(%s)%s", cursor, t.Accent, tag, Reset, label, t.Dim, rem, Reset))
		}
	}

	if len(m.Tasks) > 0 {
		lines = append(lines, fmt.Sprintf("%sTerminal Tasks%s", t.Bold, Reset))
		for _, tk := range m.Tasks {
			cursor := "  "
			if selIdx == m.Index {
				cursor = t.Accent + "▸ " + Reset
			}
			selIdx++
			state := tk.Status
			if tk.Status == "running" {
				wheel := planBraille[m.SpinFrame%len(planBraille)]
				state = fmt.Sprintf("%s running %ds", wheel, tk.ElapsedSec)
			} else if tk.ElapsedSec > 0 {
				state = fmt.Sprintf("%s · %ds", tk.Status, tk.ElapsedSec)
			}
			cmd := clampRunes(strings.Join(strings.Fields(tk.Command), " "), maxTitle-len(state)-12)
			lines = append(lines, fmt.Sprintf("%s%scommand:%s %s %s(%s)%s", cursor, t.Bold, Reset, cmd, t.Dim, state, Reset))
		}
	}

	if len(lines) == 0 {
		lines = append(lines, fmt.Sprintf("%sTasks%s", t.Bold, Reset))
		lines = append(lines, fmt.Sprintf("  %sNo planned, scheduled, or terminal tasks%s", t.Dim, Reset))
	}
	if selIdx > 0 {
		lines = append(lines, fmt.Sprintf("%s↑/↓: select · Enter: inspect output · Esc: close%s", t.Dim, Reset))
	} else {
		lines = append(lines, fmt.Sprintf("%sEsc / Enter: close%s", t.Dim, Reset))
	}
	return lines
}

func (m *PlanQuickMenu) HandleKey(e *tcell.EventKey) (consumed bool, done bool) {
	refs := m.selectableRefs()
	switch e.Key() {
	case tcell.KeyUp:
		if m.Index > 0 {
			m.Index--
		}
		return true, false
	case tcell.KeyDown:
		if m.Index < len(refs)-1 {
			m.Index++
		}
		return true, false
	case tcell.KeyEnter:
		if len(refs) > 0 && m.Index >= 0 && m.Index < len(refs) && m.OnSelect != nil {
			ref := refs[m.Index]
			m.OnSelect(ref.kind, ref.id)
			return true, true
		}
		if m.OnClose != nil {
			m.OnClose()
		}
		return true, true
	case tcell.KeyEscape:
		if m.OnClose != nil {
			m.OnClose()
		}
		return true, true
	}
	if strings.EqualFold(string(e.Rune()), "q") {
		if m.OnClose != nil {
			m.OnClose()
		}
		return true, true
	}
	return false, false
}
