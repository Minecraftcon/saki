package components

import (
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

func TestPopupBubbleAlignAndInteraction(t *testing.T) {
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	s.SetSize(80, 24)
	defer s.Fini()

	p := &PopupBubble{
		Title: "Confirm Action",
		Body:  []string{"Proceed with outside write?"},
		Align: AlignRight,
		Buttons: []PopupButton{
			{Label: "Cancel", Action: "cancel"},
			{Label: "Confirm", Action: "confirm", Primary: true},
		},
	}

	// Inject Right arrow to move from Cancel (0) to Confirm (1), then Enter.
	s.InjectKey(tcell.KeyRight, 0, tcell.ModNone)
	s.InjectKey(tcell.KeyEnter, 0, tcell.ModNone)

	got := TcellPopupBubble(s, p)
	if got != "confirm" {
		t.Fatalf("TcellPopupBubble = %q, want confirm", got)
	}
}

func TestNotificationManagerPushAndRender(t *testing.T) {
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	s.SetSize(80, 24)
	defer s.Fini()

	nm := NewNotificationManager()
	nm.Push("Saved", "Settings updated", NotifySuccess, 2*time.Second)
	if len(nm.Active()) != 1 {
		t.Fatalf("expected 1 active toast, got %d", len(nm.Active()))
	}
	nm.Render(s, ThemeByName("default"))

	// Verify title rendered in top-right area.
	found := false
	for x := 40; x < 80; x++ {
		r, _, _, _ := s.GetContent(x, 2)
		if r == 'S' {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected toast title to render in top-right corner")
	}
}
