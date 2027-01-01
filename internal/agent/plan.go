package agent

import (
	"encoding/json"
	"fmt"
	"strings"
)

// PlanStepStatus represents the execution state of a planned step.
type PlanStepStatus string

const (
	PlanStepPending PlanStepStatus = "pending"
	PlanStepRunning PlanStepStatus = "running"
	PlanStepDone    PlanStepStatus = "done"
)

// PlanStep is one step in a multi-step agent plan.
type PlanStep struct {
	ID     int            `json:"id"`
	Title  string         `json:"title"`
	Status PlanStepStatus `json:"status"`
	Info   string         `json:"info,omitempty"`
}

// PlanState holds the ordered steps for a session's active plan.
type PlanState struct {
	Steps []PlanStep `json:"steps"`
}

// RunningStep returns the currently running step, if any.
func (p *PlanState) RunningStep() *PlanStep {
	if p == nil {
		return nil
	}
	for i := range p.Steps {
		if p.Steps[i].Status == PlanStepRunning {
			return &p.Steps[i]
		}
	}
	return nil
}

// CreatePlan initializes a PlanState from step titles, marking the first step running.
func CreatePlan(titles []string) *PlanState {
	var steps []PlanStep
	for _, raw := range titles {
		t := strings.TrimSpace(raw)
		if t == "" {
			continue
		}
		st := PlanStepPending
		if len(steps) == 0 {
			st = PlanStepRunning
		}
		steps = append(steps, PlanStep{
			ID:     len(steps) + 1,
			Title:  t,
			Status: st,
		})
	}
	return &PlanState{Steps: steps}
}

// UpdateStep updates stepID (1-based) to status and optional info. When marking
// a step done, the next pending step automatically becomes running.
func (p *PlanState) UpdateStep(stepID int, status PlanStepStatus, info string) error {
	if p == nil || len(p.Steps) == 0 {
		return fmt.Errorf("no active plan; call plan_create first")
	}
	idx := -1
	for i := range p.Steps {
		if p.Steps[i].ID == stepID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("plan step %d not found (have %d steps)", stepID, len(p.Steps))
	}
	if status == "" {
		status = PlanStepDone
	}
	p.Steps[idx].Status = status
	if strings.TrimSpace(info) != "" {
		p.Steps[idx].Info = strings.TrimSpace(info)
	}
	if status == PlanStepRunning {
		for i := range p.Steps {
			if i != idx && p.Steps[i].Status == PlanStepRunning {
				p.Steps[i].Status = PlanStepPending
			}
		}
	} else if status == PlanStepDone {
		hasRunning := false
		for i := range p.Steps {
			if p.Steps[i].Status == PlanStepRunning {
				hasRunning = true
				break
			}
		}
		if !hasRunning {
			for i := idx + 1; i < len(p.Steps); i++ {
				if p.Steps[i].Status == PlanStepPending {
					p.Steps[i].Status = PlanStepRunning
					break
				}
			}
		}
	}
	return nil
}

// FormatForSystem returns a concise summary of the current plan for continuation
// after restarts/resumes.
func (p *PlanState) FormatForSystem() string {
	if p == nil || len(p.Steps) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("<system type=\"plan\">\nActive plan state:\n")
	for _, s := range p.Steps {
		line := fmt.Sprintf("  %d. [%s] %s", s.ID, s.Status, s.Title)
		if s.Info != "" {
			line += " — " + s.Info
		}
		sb.WriteString(line + "\n")
	}
	sb.WriteString("</system>")
	return sb.String()
}

func (p *PlanState) MarshalString() string {
	if p == nil {
		return ""
	}
	b, err := json.Marshal(p)
	if err != nil {
		return ""
	}
	return string(b)
}
