package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"saki/internal/agent"
	"saki/internal/config"
)

func TestRemoteChatStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat" {
			t.Errorf("path = %s, want /v1/chat", r.URL.Path)
		}
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req["session_id"] != "sess-1" || req["message"] != "hi" {
			t.Errorf("request = %v", req)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		events := []agent.Event{
			{Type: "assistant_delta", Content: "o"},
			{Type: "assistant_delta", Content: "k"},
			{Type: "done", Content: "ok"},
		}
		for _, ev := range events {
			b, _ := json.Marshal(ev)
			_, _ = w.Write([]byte("event: " + ev.Type + "\ndata: " + string(b) + "\n\n"))
		}
	}))
	defer srv.Close()

	remote := newRemoteAPI(srv.URL)
	var got []agent.Event
	reply, err := remote.chatStream(context.Background(), "sess-1", "hi", nil, func(ev agent.Event) {
		got = append(got, ev)
	})
	if err != nil {
		t.Fatal(err)
	}
	if reply != "ok" {
		t.Fatalf("reply = %q, want ok", reply)
	}
	if len(got) != 3 || got[0].Content != "o" || got[2].Type != "done" {
		t.Fatalf("events = %+v", got)
	}

	// HTTP error surfaces as an error event + returned error.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":"upstream down"}`))
	}))
	defer bad.Close()
	var errEvents []agent.Event
	_, err = newRemoteAPI(bad.URL).chatStream(context.Background(), "s", "hi", nil, func(ev agent.Event) {
		errEvents = append(errEvents, ev)
	})
	if err == nil || !strings.Contains(err.Error(), "upstream down") {
		t.Fatalf("err = %v, want upstream down", err)
	}
	if len(errEvents) != 1 || errEvents[0].Type != "error" {
		t.Fatalf("error events = %+v", errEvents)
	}
}

func TestRemoteChatStreamNoDone(t *testing.T) {
	// Stream closes without a done event (daemon went away):
	// must surface an error instead of ending the run silently.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		ev := agent.Event{Type: "assistant_delta", Content: "partial"}
		b, _ := json.Marshal(ev)
		_, _ = fmt.Fprintf(w, "event: assistant_delta\ndata: %s\n\n", b)
	}))
	defer srv.Close()

	var events []agent.Event
	_, err := newRemoteAPI(srv.URL).chatStream(context.Background(), "s", "hi", nil, func(ev agent.Event) {
		events = append(events, ev)
	})
	if err == nil || !strings.Contains(err.Error(), "without completion") {
		t.Fatalf("err = %v, want without-completion error", err)
	}
	last := events[len(events)-1]
	if last.Type != "error" || !strings.Contains(last.Error, "without completion") {
		t.Fatalf("last event = %+v, want error event", last)
	}
}

func TestRemoteSessionTasksAndRegistry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/v1/sessions/"):
			_, _ = w.Write([]byte(`{"session":{"id":"sess-1","mode":"edit","goal":"ship","messages":[{"role":"system","content":"s"},{"role":"user","content":"hi"}]},"usage":{"used":42,"limit":1000,"ratio":0.042}}`))
		case r.URL.Path == "/v1/tasks":
			_, _ = w.Write([]byte(`{"tasks":[{"task_id":"t-1","command":"sleep 1","status":"running","elapsed_ms":5}]}`))
		case r.URL.Path == "/v1/reasoning" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"providers":{},"models":{"gpt-x":{"enabled":true,"effort":"high","levels":["low","high"]}}}`))
		case r.URL.Path == "/v1/reasoning" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"providers":{},"models":{"gpt-x":{"enabled":true,"effort":"low"}}}`))
		case r.URL.Path == "/v1/capabilities" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"models":{"gpt-x":{"multimodal":true}}}`))
		case r.URL.Path == "/v1/capabilities" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"models":{"gpt-x":{"multimodal":false}}}`))
		case r.URL.Path == "/v1/models/registry" && r.Method == http.MethodGet:
			// Map ("registry") form must normalize to a list too.
			_, _ = w.Write([]byte(`{"active_model":"gpt-x","registry":{"gpt-x":{"model":"gpt-x","reasoning":{"enabled":true,"effort":"high"},"multimodal":true,"context_tokens":128000}}}`))
		case r.URL.Path == "/v1/models/registry" && r.Method == http.MethodPost:
			var req struct {
				Models []remoteModelRegistryEntry `json:"models"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if len(req.Models) != 1 || req.Models[0].Model != "gpt-x" || req.Models[0].ContextTokens != 64000 {
				t.Errorf("registry POST = %+v", req.Models)
			}
			_, _ = w.Write([]byte(`{"models":[{"model":"gpt-x","reasoning":{"enabled":true,"effort":"low"},"multimodal":false,"context_tokens":64000}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		}
	}))
	defer srv.Close()
	remote := newRemoteAPI(srv.URL)
	ctx := context.Background()

	got, err := remote.getSession(ctx, "sess-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Session == nil || got.Session.Goal != "ship" || len(got.Session.Messages) != 2 || got.Usage.Used != 42 {
		t.Fatalf("getSession = %+v", got)
	}

	tasks, err := remote.getTasks(ctx)
	if err != nil || len(tasks) != 1 || tasks[0].TaskID != "t-1" {
		t.Fatalf("getTasks = %+v, %v", tasks, err)
	}

	rcfg, err := remote.getReasoning(ctx)
	if err != nil || rcfg.Models["gpt-x"].Effort != "high" {
		t.Fatalf("getReasoning = %+v, %v", rcfg, err)
	}
	if _, err := remote.postReasoning(ctx, config.ReasoningConfig{
		Providers: map[string]config.ReasoningRule{},
		Models:    map[string]config.ReasoningRule{"gpt-x": {Enabled: true, Effort: "low"}},
	}); err != nil {
		t.Fatal(err)
	}

	caps, err := remote.getCapabilities(ctx)
	if err != nil || !caps.Models["gpt-x"].Multimodal {
		t.Fatalf("getCapabilities = %+v, %v", caps, err)
	}
	if _, err := remote.postCapabilities(ctx, config.CapabilitiesConfig{
		Models: map[string]config.ModelCapability{"gpt-x": {Multimodal: false}},
	}); err != nil {
		t.Fatal(err)
	}

	reg, err := remote.getModelRegistry(ctx)
	if err != nil || len(reg.Models) != 1 || reg.Models[0].ContextTokens != 128000 || !reg.Models[0].Multimodal {
		t.Fatalf("getModelRegistry = %+v, %v", reg, err)
	}
	reg, err = remote.postModelRegistry(ctx, []remoteModelRegistryEntry{{
		Model: "gpt-x", Reasoning: config.ReasoningRule{Enabled: true, Effort: "low"}, ContextTokens: 64000,
	}})
	if err != nil || len(reg.Models) != 1 || reg.Models[0].ContextTokens != 64000 {
		t.Fatalf("postModelRegistry = %+v, %v", reg, err)
	}
}

func TestRemoteCompactSession(t *testing.T) {
	// SSE form: streamed compaction event + compact_done result.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/compact" {
			t.Errorf("path = %s, want /v1/compact", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		events := []agent.Event{
			{Type: "compaction_delta", Content: "sum"},
			{Type: "compaction", Content: "summary text"},
			{Type: "compact_done", Content: `{"session_id":"sess-1","compacted":true,"did":true,"summary":"summary text","usage":{"used":10,"limit":1000,"ratio":0.01}}`},
		}
		for _, ev := range events {
			b, _ := json.Marshal(ev)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, b)
		}
	}))
	defer srv.Close()
	var got []agent.Event
	res, err := newRemoteAPI(srv.URL).compactSession(context.Background(), "sess-1", func(ev agent.Event) {
		got = append(got, ev)
	})
	if err != nil {
		t.Fatal(err)
	}
	if res == nil || !res.Did || !res.Compacted || res.Usage.Used != 10 {
		t.Fatalf("compact result = %+v", res)
	}
	if len(got) != 2 || got[1].Type != "compaction" {
		t.Fatalf("forwarded events = %+v, want delta+compaction (done suppressed)", got)
	}

	// JSON form: summary synthesized into a compaction event.
	jsonSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"session_id":"sess-1","compacted":true,"did":true,"summary":"json summary","usage":{"used":5,"limit":1000,"ratio":0.005}}`))
	}))
	defer jsonSrv.Close()
	got = nil
	res, err = newRemoteAPI(jsonSrv.URL).compactSession(context.Background(), "sess-1", func(ev agent.Event) {
		got = append(got, ev)
	})
	if err != nil {
		t.Fatal(err)
	}
	if res == nil || !res.Did || len(got) != 1 || got[0].Content != "json summary" {
		t.Fatalf("json compact = %+v events=%+v", res, got)
	}
}
