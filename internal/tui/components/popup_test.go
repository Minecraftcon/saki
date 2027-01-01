package components

import (
	"strings"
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

func TestBlockyThemeAndRender(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	th := ThemeByName("nord")
	th.Blocky = true
	th.BlockyItems = []string{"command", "diff"}
	if !th.IsBlocky("command") || !th.IsBlocky("diff") || th.IsBlocky("user") {
		t.Fatalf("unexpected IsBlocky results: cmd=%v diff=%v user=%v", th.IsBlocky("command"), th.IsBlocky("diff"), th.IsBlocky("user"))
	}
	line := RenderBlockyLine(th, 40, th.Accent, "$ ls -la")
	if !strings.Contains(line, "▌") || !strings.Contains(line, "$ ls -la") {
		t.Fatalf("unexpected RenderBlockyLine output: %q", line)
	}
	if th.BlockBgRGBFor("user") == th.BlockBgRGBFor("command") {
		t.Fatalf("expected distinct block bg for user vs command, got %+v", th.BlockBgRGBFor("user"))
	}
	block := RenderBlockyBlock(th, 40, th.Accent, "model", []string{"hello\033[39;49m world"})
	if strings.Count(block, "\n") != 3 {
		t.Fatalf("expected 3 lines (top pad, content, bottom pad), got %q", block)
	}
	bg := th.BlockBgANSIFor("model")
	if !strings.Contains(block, "\033[39;49m"+bg) {
		t.Fatalf("expected block bg re-applied after SGR 39;49 reset: %q", block)
	}
	wrapped := WrapANSI("\033[01;34mbackup\033[0m  \033[01;34mplaylists\033[0m  \033[01;34msaves\033[0m", 16)
	if len(wrapped) != 2 {
		t.Fatalf("expected 2 wrapped lines, got %d: %q", len(wrapped), wrapped)
	}
	for _, wl := range wrapped {
		if len(ParseANSILine(wl, th.Base)) > 16 {
			t.Fatalf("WrapANSI exceeded width 16: %q", wl)
		}
	}
}
