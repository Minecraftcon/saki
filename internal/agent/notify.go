package agent

import (
	"strings"
	"sync"
)

// NotificationQueue batches asynchronous system notifications (such as
// background task completions) so they are injected cleanly at turn boundaries
// or used to auto-invoke an idle session.
type NotificationQueue struct {
	mu      sync.Mutex
	pending []string
	onWake  func()
}

// NewNotificationQueue creates an empty NotificationQueue.
func NewNotificationQueue() *NotificationQueue {
	return &NotificationQueue{}
}

// SetOnWake registers a callback invoked when a notification is pushed while
// no turn is actively draining.
func (q *NotificationQueue) SetOnWake(fn func()) {
	q.mu.Lock()
	q.onWake = fn
	q.mu.Unlock()
}

// Push enqueues a notification XML/text block. If autoWake is true and a wake
// handler is registered, onWake is invoked asynchronously.
func (q *NotificationQueue) Push(msg string, autoWake bool) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return
	}
	q.mu.Lock()
	q.pending = append(q.pending, msg)
	wake := q.onWake
	q.mu.Unlock()
	if autoWake && wake != nil {
		go wake()
	}
}

// Drain removes and returns all queued notifications in FIFO order.
func (q *NotificationQueue) Drain() []string {
	q.mu.Lock()
	if len(q.pending) == 0 {
		q.mu.Unlock()
		return nil
	}
	out := q.pending
	q.pending = nil
	q.mu.Unlock()
	return out
}

// DrainPrompt joins all queued notifications into a single user-role prompt
// string, or returns "" if the queue is empty.
func (q *NotificationQueue) DrainPrompt() string {
	items := q.Drain()
	if len(items) == 0 {
		return ""
	}
	return strings.Join(items, "\n\n")
}
