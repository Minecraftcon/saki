package components

import (
	"fmt"
	"sync"
	"time"
)

var brailleFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

var playfulStatuses = []string{
	"initializing",
	"thinking",
	"pondering",
	"connecting dots",
	"reading the room",
	"sketching a plan",
	"wiring neurons",
	"checking context",
	"tracing paths",
	"synthesizing",
	"calibrating",
	"aligning tokens",
	"brewing ideas",
	"scanning horizon",
	"mapping dependencies",
	"weighing options",
	"crafting response",
	"polishing thoughts",
	"untangling threads",
	"focusing",
	"gathering signals",
	"inspecting details",
	"almost there",
	"wrapping up",
}

// Spinner renders a non-blocking braille spinner on a single terminal line.
type Spinner struct {
	mu      sync.Mutex
	active  bool
	msg     string
	stopCh  chan struct{}
	doneCh  chan struct{}
}

// NewSpinner creates a new Spinner.
func NewSpinner() *Spinner {
	return &Spinner{}
}

type spinnerModule struct{}

func (spinnerModule) Name() string { return "spinner" }
func (spinnerModule) Settings() []SettingItem {
	return []SettingItem{
		{Key: "spinner.enabled", Label: "Braille spinner", Category: "Appearance", Kind: SettingBool, Default: true},
	}
}

func init() { RegisterModule(spinnerModule{}) }

// Start begins animating the spinner. Safe to call if already running.
func (s *Spinner) Start(msg string) {
	s.mu.Lock()
	if s.active {
		s.msg = msg
		s.mu.Unlock()
		return
	}
	s.active = true
	s.msg = msg
	s.stopCh = make(chan struct{})
	s.doneCh = make(chan struct{})
	s.mu.Unlock()

	go func() {
		defer close(s.doneCh)
		frame := 0
		phraseIdx := 0
		tick := 0
		ticker := time.NewTicker(80 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-s.stopCh:
				fmt.Print("\r\033[K")
				return
			case <-ticker.C:
				s.mu.Lock()
				label := s.msg
				s.mu.Unlock()
				if label == "" {
					label = playfulStatuses[phraseIdx%len(playfulStatuses)]
				}
				fmt.Printf("\r\033[K%s%s %s%s", Dim, brailleFrames[frame%len(brailleFrames)], label, Reset)
				frame++
				tick++
				if tick%20 == 0 {
					phraseIdx++
				}
			}
		}
	}()
}

// Update changes the spinner's status message.
func (s *Spinner) Update(msg string) {
	s.mu.Lock()
	s.msg = msg
	s.mu.Unlock()
}

// Stop halts the spinner and clears its line.
func (s *Spinner) Stop() {
	s.mu.Lock()
	if !s.active {
		s.mu.Unlock()
		return
	}
	s.active = false
	close(s.stopCh)
	done := s.doneCh
	s.mu.Unlock()
	<-done
}
