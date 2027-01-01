package agent

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ScheduleSpec defines a one-shot timer, recurring interval, or 5-field cron schedule.
type ScheduleSpec struct {
	Prompt          string `json:"Prompt"`
	DurationSeconds int    `json:"DurationSeconds,omitempty"`
	IntervalSeconds int    `json:"IntervalSeconds,omitempty"`
	TimerCondition  string `json:"TimerCondition,omitempty"` // "never" (default), "any", or task/sender ID
	CronExpression  string `json:"CronExpression,omitempty"`
	ExactTiming     bool   `json:"ExactTiming,omitempty"`
	IsDaemon        bool   `json:"IsDaemon,omitempty"`
	MaxIterations   int    `json:"MaxIterations,omitempty"`
}

// ScheduleInfo summarizes an active or completed schedule.
type ScheduleInfo struct {
	ID             string    `json:"id"`
	Kind           string    `json:"kind"` // "timer" or "cron"
	Prompt         string    `json:"prompt"`
	TimerCondition string    `json:"timer_condition,omitempty"`
	CronExpression string    `json:"cron_expression,omitempty"`
	Status         string    `json:"status"` // "active", "fired", "cancelled_early", "cancelled", "completed"
	Iterations     int       `json:"iterations"`
	MaxIterations  int       `json:"max_iterations,omitempty"`
	NextFireAt     time.Time `json:"next_fire_at,omitempty"`
}

type activeSchedule struct {
	info   ScheduleInfo
	spec   ScheduleSpec
	cancel context.CancelFunc
}

// ScheduleManager owns background timers and cron jobs for a session.
type ScheduleManager struct {
	mu    sync.Mutex
	seq   int
	items map[string]*activeSchedule
}

func NewScheduleManager() *ScheduleManager {
	return &ScheduleManager{items: map[string]*activeSchedule{}}
}

// Create starts a one-shot timer or recurring cron job that pushes Prompt into nq.
func (m *ScheduleManager) Create(parent context.Context, spec ScheduleSpec, nq *NotificationQueue) (ScheduleInfo, error) {
	if strings.TrimSpace(spec.Prompt) == "" {
		return ScheduleInfo{}, fmt.Errorf("Prompt is required")
	}
	modes := 0
	if spec.DurationSeconds > 0 {
		modes++
	}
	if spec.IntervalSeconds > 0 {
		modes++
	}
	if strings.TrimSpace(spec.CronExpression) != "" {
		modes++
	}
	if modes != 1 {
		return ScheduleInfo{}, fmt.Errorf("set exactly one of DurationSeconds, IntervalSeconds, or CronExpression")
	}

	cond := strings.TrimSpace(spec.TimerCondition)
	if cond == "" {
		cond = "never"
	}

	var cronSched *cronSpec
	kind := "timer"
	var firstFire time.Time
	if spec.CronExpression != "" {
		kind = "cron"
		var err error
		cronSched, err = parseCronStandard(spec.CronExpression)
		if err != nil {
			return ScheduleInfo{}, err
		}
		firstFire = cronSched.nextAfter(time.Now())
		if !spec.ExactTiming {
			firstFire = firstFire.Add(cronJitter(spec.CronExpression, spec.Prompt))
		}
	} else if spec.IntervalSeconds > 0 {
		kind = "interval"
		firstFire = time.Now().Add(time.Duration(spec.IntervalSeconds) * time.Second)
	} else {
		firstFire = time.Now().Add(time.Duration(spec.DurationSeconds) * time.Second)
	}

	m.mu.Lock()
	m.seq++
	id := fmt.Sprintf("sched_%d", m.seq)
	ctx, cancel := context.WithCancel(context.Background())
	if parent != nil && !spec.IsDaemon {
		// Tie non-daemon schedules to the session lifetime (not per-turn cancel),
		// unless explicitly cancelled or early-cancelled.
		_ = parent
	}
	entry := &activeSchedule{
		info: ScheduleInfo{
			ID:             id,
			Kind:           kind,
			Prompt:         spec.Prompt,
			TimerCondition: cond,
			CronExpression: spec.CronExpression,
			Status:         "active",
			MaxIterations:  spec.MaxIterations,
			NextFireAt:     firstFire,
		},
		spec:   spec,
		cancel: cancel,
	}
	m.items[id] = entry
	m.mu.Unlock()

	switch kind {
	case "timer":
		go m.runTimer(ctx, id, time.Duration(spec.DurationSeconds)*time.Second, spec.Prompt, nq)
	case "interval":
		go m.runInterval(ctx, id, time.Duration(spec.IntervalSeconds)*time.Second, spec, nq)
	default:
		go m.runCron(ctx, id, cronSched, spec, nq)
	}
	return entry.info, nil
}

func (m *ScheduleManager) runTimer(ctx context.Context, id string, dur time.Duration, prompt string, nq *NotificationQueue) {
	t := time.NewTimer(dur)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return
	case <-t.C:
	}
	m.mu.Lock()
	entry, ok := m.items[id]
	if !ok || entry.info.Status != "active" {
		m.mu.Unlock()
		return
	}
	entry.info.Status = "fired"
	entry.info.Iterations = 1
	m.mu.Unlock()

	if nq != nil {
		msg := fmt.Sprintf("<system type=\"schedule\" id=\"%s\" kind=\"timer\">\n%s\n</system>", id, prompt)
		nq.Push(msg, true)
	}
}

func (m *ScheduleManager) runInterval(ctx context.Context, id string, every time.Duration, spec ScheduleSpec, nq *NotificationQueue) {
	for {
		next := time.Now().Add(every)
		m.mu.Lock()
		if e, ok := m.items[id]; ok {
			e.info.NextFireAt = next
		}
		m.mu.Unlock()

		t := time.NewTimer(every)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}

		m.mu.Lock()
		entry, ok := m.items[id]
		if !ok || entry.info.Status != "active" {
			m.mu.Unlock()
			return
		}
		entry.info.Iterations++
		iter := entry.info.Iterations
		done := spec.MaxIterations > 0 && iter >= spec.MaxIterations
		if done {
			entry.info.Status = "completed"
		}
		m.mu.Unlock()

		if nq != nil {
			msg := fmt.Sprintf("<system type=\"schedule\" id=\"%s\" kind=\"interval\" iteration=\"%d\">\n%s\n</system>", id, iter, spec.Prompt)
			nq.Push(msg, true)
		}
		if done {
			return
		}
	}
}

func (m *ScheduleManager) runCron(ctx context.Context, id string, cs *cronSpec, spec ScheduleSpec, nq *NotificationQueue) {
	jitter := time.Duration(0)
	if !spec.ExactTiming {
		jitter = cronJitter(spec.CronExpression, spec.Prompt)
	}
	for {
		next := cs.nextAfter(time.Now()).Add(jitter)
		wait := time.Until(next)
		if wait < 0 {
			wait = 0
		}
		m.mu.Lock()
		if e, ok := m.items[id]; ok {
			e.info.NextFireAt = next
		}
		m.mu.Unlock()

		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}

		m.mu.Lock()
		entry, ok := m.items[id]
		if !ok || entry.info.Status != "active" {
			m.mu.Unlock()
			return
		}
		entry.info.Iterations++
		iter := entry.info.Iterations
		done := spec.MaxIterations > 0 && iter >= spec.MaxIterations
		if done {
			entry.info.Status = "completed"
		}
		m.mu.Unlock()

		if nq != nil {
			msg := fmt.Sprintf("<system type=\"schedule\" id=\"%s\" kind=\"cron\" iteration=\"%d\">\n%s\n</system>", id, iter, spec.Prompt)
			nq.Push(msg, true)
		}
		if done {
			return
		}
	}
}

// NotifyEvent cancels any active timer whose TimerCondition matches senderID (or "any").
func (m *ScheduleManager) NotifyEvent(senderID string) int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cancelled := 0
	for _, e := range m.items {
		if e.info.Status != "active" {
			continue
		}
		cond := strings.TrimSpace(e.info.TimerCondition)
		if cond == "" || strings.EqualFold(cond, "never") {
			continue
		}
		if strings.EqualFold(cond, "any") || (senderID != "" && cond == senderID) {
			e.info.Status = "cancelled_early"
			e.cancel()
			cancelled++
		}
	}
	return cancelled
}

// Cancel stops an active schedule by ID.
func (m *ScheduleManager) Cancel(id string) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.items[id]
	if !ok {
		return false
	}
	if e.info.Status == "active" {
		e.info.Status = "cancelled"
	}
	e.cancel()
	return true
}

// List returns all schedules in the session.
func (m *ScheduleManager) List() []ScheduleInfo {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ScheduleInfo, 0, len(m.items))
	for _, e := range m.items {
		out = append(out, e.info)
	}
	return out
}

func cronJitter(expr, prompt string) time.Duration {
	h := sha256.Sum256([]byte(expr + "\x00" + prompt))
	n := binary.LittleEndian.Uint32(h[:4]) % 5000
	return time.Duration(n) * time.Millisecond
}

type cronSpec struct {
	min   [60]bool
	hour  [24]bool
	dom   [32]bool
	month [13]bool
	dow   [7]bool
}

func parseCronStandard(expr string) (*cronSpec, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return nil, fmt.Errorf("invalid CronExpression %q: expected 5 fields (min hour dom month dow)", expr)
	}
	var cs cronSpec
	if err := parseCronField(fields[0], 0, 59, cs.min[:]); err != nil {
		return nil, fmt.Errorf("cron minute: %w", err)
	}
	if err := parseCronField(fields[1], 0, 23, cs.hour[:]); err != nil {
		return nil, fmt.Errorf("cron hour: %w", err)
	}
	if err := parseCronField(fields[2], 1, 31, cs.dom[:]); err != nil {
		return nil, fmt.Errorf("cron day-of-month: %w", err)
	}
	if err := parseCronField(fields[3], 1, 12, cs.month[:]); err != nil {
		return nil, fmt.Errorf("cron month: %w", err)
	}
	if err := parseCronField(fields[4], 0, 6, cs.dow[:]); err != nil {
		return nil, fmt.Errorf("cron day-of-week: %w", err)
	}
	return &cs, nil
}

func parseCronField(field string, minVal, maxVal int, dst []bool) error {
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		step := 1
		if base, stStr, ok := strings.Cut(part, "/"); ok {
			st, err := strconv.Atoi(stStr)
			if err != nil || st <= 0 {
				return fmt.Errorf("invalid step %q", part)
			}
			step = st
			part = base
		}
		lo, hi := minVal, maxVal
		if part != "*" {
			if aStr, bStr, ok := strings.Cut(part, "-"); ok {
				a, err1 := strconv.Atoi(aStr)
				b, err2 := strconv.Atoi(bStr)
				if err1 != nil || err2 != nil || a < minVal || b > maxVal || a > b {
					return fmt.Errorf("invalid range %q", part)
				}
				lo, hi = a, b
			} else {
				v, err := strconv.Atoi(part)
				if err != nil || v < minVal || v > maxVal {
					return fmt.Errorf("invalid value %q", part)
				}
				lo, hi = v, v
			}
		}
		for v := lo; v <= hi; v += step {
			dst[v] = true
		}
	}
	return nil
}

func (cs *cronSpec) nextAfter(from time.Time) time.Time {
	t := from.Truncate(time.Minute).Add(time.Minute)
	limit := t.Add(366 * 24 * time.Hour)
	for !t.After(limit) {
		if cs.month[int(t.Month())] && cs.dom[t.Day()] && cs.dow[int(t.Weekday())] && cs.hour[t.Hour()] && cs.min[t.Minute()] {
			return t
		}
		t = t.Add(time.Minute)
	}
	return from.Add(time.Minute)
}

func formatScheduleJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}
