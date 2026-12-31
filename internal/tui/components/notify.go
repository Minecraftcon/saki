package components

import (
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
)

// NotifyKind classifies the visual accent of a ToastNotification.
type NotifyKind int

const (
	NotifyInfo NotifyKind = iota
	NotifySuccess
	NotifyWarn
	NotifyError
)

// ToastNotification is a compact non-blocking notification bubble rendered
// over the top-right corner of the TUI screen.
type ToastNotification struct {
	ID        string
	Title     string
	Message   string
	Kind      NotifyKind
	Action    string // optional clickable button label
	OnAction  func()
	ExpiresAt time.Time
}

// NotificationManager tracks active ToastNotifications and renders them as
// theme-adaptive darker floating cards.
type NotificationManager struct {
	mu      sync.Mutex
	nextID  int
	items   []ToastNotification
	btnRect struct {
		x, y, w int
		id      string
	}
}

// NewNotificationManager creates an empty NotificationManager.
func NewNotificationManager() *NotificationManager {
	return &NotificationManager{}
}

// Push adds a notification toast with an optional duration (defaults to 4s).
func (nm *NotificationManager) Push(title, message string, kind NotifyKind, ttl time.Duration) string {
	if ttl <= 0 {
		ttl = 4 * time.Second
	}
	nm.mu.Lock()
	defer nm.mu.Unlock()
	nm.nextID++
	id := string(rune('a' + (nm.nextID % 26)))
	nm.items = append(nm.items, ToastNotification{
		ID:        id,
		Title:     title,
		Message:   message,
		Kind:      kind,
		ExpiresAt: time.Now().Add(ttl),
	})
	if len(nm.items) > 3 {
		nm.items = nm.items[len(nm.items)-3:]
	}
	return id
}

// Prune removes expired notifications and reports whether any remain.
func (nm *NotificationManager) Prune() bool {
	now := time.Now()
	nm.mu.Lock()
	defer nm.mu.Unlock()
	kept := nm.items[:0]
	for _, it := range nm.items {
		if it.ExpiresAt.IsZero() || now.Before(it.ExpiresAt) {
			kept = append(kept, it)
		}
	}
	nm.items = kept
	return len(nm.items) > 0
}

// Active returns a snapshot of non-expired notifications.
func (nm *NotificationManager) Active() []ToastNotification {
	nm.Prune()
	nm.mu.Lock()
	defer nm.mu.Unlock()
	out := make([]ToastNotification, len(nm.items))
	copy(out, nm.items)
	return out
}

// Render draws active toast notifications at the top-right of s.
func (nm *NotificationManager) Render(s tcell.Screen, t Theme) {
	if s == nil {
		return
	}
	items := nm.Active()
	if len(items) == 0 {
		return
	}
	sw, sh := s.Size()
	boxW := 36
	if sw-4 < boxW {
		boxW = sw - 4
	}
	if boxW < 18 {
		return
	}
	bg := darkerBubbleBg(t)
	fg := toTcellRGB(t.BoldRGB)
	if t.BoldRGB == (RGB{}) {
		fg = tcell.ColorWhite
	}
	dimFg := toTcellRGB(t.DimRGB)
	if t.DimRGB == (RGB{}) {
		dimFg = tcell.ColorSilver
	}
	accentFg := toTcellRGB(t.AccentRGB)
	errFg := toTcellRGB(t.ErrorRGB)
	if errFg == 0 {
		errFg = tcell.ColorRed
	}

	y := 1
	for _, it := range items {
		boxH := 3
		if it.Message != "" {
			boxH = 4
		}
		if y+boxH >= sh {
			break
		}
		bx := sw - boxW - 2
		if bx < 0 {
			bx = 0
		}
		bFg := accentFg
		if it.Kind == NotifyError {
			bFg = errFg
		}
		borderSt := tcell.StyleDefault.Background(bg).Foreground(bFg)
		titleSt := tcell.StyleDefault.Background(bg).Foreground(fg).Bold(true)
		msgSt := tcell.StyleDefault.Background(bg).Foreground(dimFg)

		for dy := 0; dy < boxH; dy++ {
			for dx := 0; dx < boxW; dx++ {
				ch := ' '
				st := msgSt
				switch {
				case dy == 0 && dx == 0:
					ch, st = '┌', borderSt
				case dy == 0 && dx == boxW-1:
					ch, st = '┐', borderSt
				case dy == boxH-1 && dx == 0:
					ch, st = '└', borderSt
				case dy == boxH-1 && dx == boxW-1:
					ch, st = '┘', borderSt
				case dy == 0 || dy == boxH-1:
					ch, st = '─', borderSt
				case dx == 0 || dx == boxW-1:
					ch, st = '│', borderSt
				}
				s.SetContent(bx+dx, y+dy, ch, nil, st)
			}
		}
		for i, r := range clampRunes(it.Title, boxW-4) {
			s.SetContent(bx+2+i, y+1, r, nil, titleSt)
		}
		if it.Message != "" {
			for i, r := range clampRunes(it.Message, boxW-4) {
				s.SetContent(bx+2+i, y+2, r, nil, msgSt)
			}
		}
		y += boxH + 1
	}
}
