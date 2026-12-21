package tui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"saki/internal/agent"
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
