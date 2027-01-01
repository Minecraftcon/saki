package agent

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestScheduleTimerFiresAndWakes(t *testing.T) {
	sm := NewScheduleManager()
	nq := NewNotificationQueue()
	woke := make(chan struct{}, 1)
	nq.SetOnWake(func() {
		select {
		case woke <- struct{}{}:
		default:
		}
	})
	info, err := sm.Create(context.Background(), ScheduleSpec{
		Prompt:          "check build",
		DurationSeconds: 1,
	}, nq)
	if err != nil {
		t.Fatalf("Create timer: %v", err)
	}
	if info.Kind != "timer" || info.Status != "active" {
		t.Fatalf("unexpected info: %+v", info)
	}
	select {
	case <-woke:
	case <-time.After(2500 * time.Millisecond):
		t.Fatal("timer did not wake NotificationQueue")
	}
	got := nq.DrainPrompt()
	if !strings.Contains(got, "check build") || !strings.Contains(got, info.ID) {
		t.Fatalf("unexpected wakeup payload: %q", got)
	}
}

func TestScheduleTimerConditionEarlyCancel(t *testing.T) {
	sm := NewScheduleManager()
	nq := NewNotificationQueue()
	info, err := sm.Create(context.Background(), ScheduleSpec{
		Prompt:          "timeout",
		DurationSeconds: 30,
		TimerCondition:  "task_42",
	}, nq)
	if err != nil {
		t.Fatalf("Create conditional timer: %v", err)
	}
	if n := sm.NotifyEvent("task_other"); n != 0 {
		t.Fatalf("unrelated task cancelled timer: %d", n)
	}
	if n := sm.NotifyEvent("task_42"); n != 1 {
		t.Fatalf("expected 1 early-cancelled timer, got %d", n)
	}
	list := sm.List()
	if len(list) != 1 || list[0].ID != info.ID || list[0].Status != "cancelled_early" {
		t.Fatalf("unexpected schedule list after early cancel: %+v", list)
	}
}

func TestScheduleCronValidationAndNext(t *testing.T) {
	cs, err := parseCronStandard("*/5 * * * *")
	if err != nil {
		t.Fatalf("parseCronStandard: %v", err)
	}
	base := time.Date(2027, 1, 1, 12, 2, 0, 0, time.UTC)
	next := cs.nextAfter(base)
	if next.Minute() != 5 {
		t.Fatalf("nextAfter(12:02) = %v, want minute 5", next)
	}
	if _, err := parseCronStandard("bad cron"); err == nil {
		t.Fatal("expected error for invalid cron")
	}
}

func TestScheduleIntervalFiresAndStopsOnCondition(t *testing.T) {
	sm := NewScheduleManager()
	nq := NewNotificationQueue()
	woke := make(chan struct{}, 4)
	nq.SetOnWake(func() {
		select {
		case woke <- struct{}{}:
		default:
		}
	})
	info, err := sm.Create(context.Background(), ScheduleSpec{
		Prompt:          "interval tick",
		IntervalSeconds: 1,
		MaxIterations:   2,
		TimerCondition:  "task_bg",
	}, nq)
	if err != nil {
		t.Fatalf("Create interval: %v", err)
	}
	if info.Kind != "interval" {
		t.Fatalf("kind = %q, want interval", info.Kind)
	}
	select {
	case <-woke:
	case <-time.After(2500 * time.Millisecond):
		t.Fatal("interval did not fire")
	}
	if n := sm.NotifyEvent("task_bg"); n != 1 {
		t.Fatalf("expected interval early cancel on task_bg, got %d", n)
	}
}
