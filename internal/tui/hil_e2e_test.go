package tui

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"saki/internal/agent"
	"saki/internal/llm"
	"saki/internal/server"
	"saki/internal/target"
	"saki/internal/tui/components"

	"github.com/gdamore/tcell/v2"
)

type hilMockProvider struct {
	outsidePath string
}

func (p *hilMockProvider) Name() string { return "mock" }

func (p *hilMockProvider) Chat(_ context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	hasEditMode := false
	hasWriteResult := false
	for _, m := range req.Messages {
		if m.Role == llm.RoleTool && m.Name == "enter_edit_mode" {
			hasEditMode = true
		}
		if m.Role == llm.RoleTool && m.Name == "write_file" {
			hasWriteResult = true
		}
	}
	if !hasEditMode {
		return llm.ChatResponse{
			Message: llm.Message{
				Role: llm.RoleAssistant,
				ToolCalls: []llm.ToolCall{{
					ID:        "tc-0",
					Name:      "enter_edit_mode",
					Arguments: json.RawMessage(`{"goal":"test"}`),
				}},
			},
		}, nil
	}
	if !hasWriteResult {
		args, _ := json.Marshal(map[string]string{
			"path":    p.outsidePath,
			"content": "hello",
		})
		return llm.ChatResponse{
			Message: llm.Message{
				Role: llm.RoleAssistant,
				ToolCalls: []llm.ToolCall{{
					ID:        "tc-1",
					Name:      "write_file",
					Arguments: args,
				}},
			},
		}, nil
	}
	return llm.ChatResponse{
		Message: llm.Message{
			Role:    llm.RoleAssistant,
			Content: "done",
		},
	}, nil
}

func TestRemoteHILEndToEnd(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ws := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")

	lt, err := target.NewLocalTarget(ws)
	if err != nil {
		t.Fatal(err)
	}
	reg := target.NewRegistry()
	reg.Register(lt)

	ag := agent.New(&hilMockProvider{outsidePath: outside}, reg, "mock-model", "", 4)
	ag.GetOrCreateSession("e2e-hil-sess").Mode = agent.ModeEdit
	srv := server.New(ag)
	ts := httptest.NewServer(srv)
	defer ts.Close()

	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	s.SetSize(80, 24)
	defer s.Fini()

	sv := &components.ScreenView{Screen: s, BaseStyle: tcell.StyleDefault}
	ap := &app{
		ctx:         context.Background(),
		opts:        Options{Agent: ag, Verbose: false},
		sv:          sv,
		ui:          components.NewManager(),
		theme:       components.ThemeByName("default"),
		sessionID:   "e2e-hil-sess",
		remote:      newRemoteAPI(ts.URL),
		outsideAsks: make(chan outsideAskRequest, 4),
		asyncCh:     make(chan asyncResult, 4),
		running:     true,
	}

	evCh := make(chan agent.Event, 16)
	doneCh := make(chan error, 1)
	go func() {
		_, err := ap.remote.chatStream(context.Background(), ap.sessionID, "write outside", nil, func(ev agent.Event) {
			evCh <- ev
		})
		doneCh <- err
	}()

	// Wait for hil_request to arrive over SSE.
	deadline := time.After(3 * time.Second)
	gotHIL := false
	for !gotHIL {
		select {
		case ev := <-evCh:
			t.Logf("ev: type=%q tool=%q content=%q result=%q err=%q", ev.Type, ev.ToolName, ev.Content, ev.ToolResult, ev.Error)
			ap.handleAgentEvent(ev)
			if ev.Type == "hil_request" {
				gotHIL = true
			}
		case err := <-doneCh:
			t.Fatalf("chatStream exited early without hil_request: %v", err)
		case <-deadline:
			t.Fatal("timed out waiting for hil_request")
		}
	}

	if ap.activePopup == nil {
		t.Fatal("ap.activePopup is nil after hil_request")
	}
	ap.draw()

	// Verify PopupBubble rendered path and diff preview on the SimulationScreen.
	var screenText strings.Builder
	w, h := s.Size()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, _, _, _ := s.GetContent(x, y)
			if r == 0 {
				r = ' '
			}
			screenText.WriteRune(r)
		}
		screenText.WriteByte('\n')
	}
	if !strings.Contains(screenText.String(), "Outside workspace write") || !strings.Contains(screenText.String(), "+   1 | hello") {
		t.Fatalf("screen missing Outside workspace write popup/diff:\n%s", screenText.String())
	}

	// Simulate user pressing '2' (No / deny_once) on the popup.
	act, done := ap.activePopup.HandleEvent(tcell.NewEventKey(tcell.KeyRune, '2', tcell.ModNone))
	if !done || act != "deny_once" {
		t.Fatalf("expected key '2' -> deny_once, got act=%q done=%v", act, done)
	}
	if ap.activePopup.OnAction != nil {
		ap.activePopup.OnAction(act)
	}
	ap.activePopup = nil

	select {
	case err := <-doneCh:
		if err != nil {
			t.Fatalf("chatStream failed after HIL answer: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for chatStream to finish after HIL answer")
	}
}
