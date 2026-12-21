package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"saki/internal/agent"
	"saki/internal/config"
	"saki/internal/llm"
)

func TestGetSessionEndpoint(t *testing.T) {
	agSessions := func(srv *Server) *agent.Session {
		return srv.agent.GetOrCreateSession("sess-1")
	}
	srv := newTestServer()
	sess := agSessions(srv)
	sess.Mode = agent.ModeEdit
	sess.Goal = "ship it"
	sess.Messages = append(sess.Messages, llm.Message{Role: llm.RoleUser, Content: "hello"})

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/sessions/sess-1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Session *agent.Session `json:"session"`
		Usage   usageInfo      `json:"usage"`
		Mode    agent.Mode     `json:"mode"`
		Goal    string         `json:"goal"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Session == nil || len(out.Session.Messages) != 2 || out.Session.Goal != "ship it" {
		t.Fatalf("session = %+v, want 2 messages + goal", out.Session)
	}
	if out.Mode != agent.ModeEdit || out.Goal != "ship it" {
		t.Fatalf("flat mode/goal = %q/%q, want edit/ship it", out.Mode, out.Goal)
	}
	if out.Usage.Limit <= 0 || out.Usage.Used <= 0 {
		t.Fatalf("usage = %+v, want positive used/limit", out.Usage)
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/sessions/nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown session status = %d, want 404", rec.Code)
	}
}

func TestCompactEndpointNoop(t *testing.T) {
	srv := newTestServer()
	srv.agent.GetOrCreateSession("sess-1") // system prompt only: nothing to compact

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/compact",
		strings.NewReader(`{"session_id":"sess-1"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out compactResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.SessionID != "sess-1" || out.Compacted || out.Did {
		t.Fatalf("compact result = %+v, want noop for sess-1", out)
	}
	if out.Usage.Limit <= 0 {
		t.Fatalf("usage = %+v, want positive limit", out.Usage)
	}

	// Missing session_id -> 400; unknown session -> 404.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/compact", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty compact status = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/compact",
		strings.NewReader(`{"session_id":"nope"}`)))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown compact status = %d, want 404", rec.Code)
	}
}

func TestModelRegistryEndpointAndHotApply(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	srv := newTestServer() // active model gpt-4o-mini

	// POST a unified entry for the active model.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/models/registry",
		strings.NewReader(`{"model":"gpt-4o-mini","reasoning":{"enabled":true,"effort":"high","levels":["low","high"]},"multimodal":true,"context_tokens":128000}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST registry status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := srv.agent.ReasoningEffort(); got != "high" {
		t.Fatalf("hot-applied reasoning effort = %q, want high", got)
	}

	// Persisted to the three underlying config files.
	if rcfg, _ := config.LoadReasoningConfig(); rcfg.Models["gpt-4o-mini"].Effort != "high" || !rcfg.Models["gpt-4o-mini"].Enabled {
		t.Fatalf("reasoning.json models = %+v", rcfg.Models)
	}
	if caps, _ := config.LoadCapabilities(); !caps.Models["gpt-4o-mini"].Multimodal {
		t.Fatalf("capabilities.json models = %+v", caps.Models)
	}
	if ctxCfg, _ := config.LoadContextConfig(); ctxCfg.Models["gpt-4o-mini"].Context != 128000 {
		t.Fatalf("context.json models = %+v", ctxCfg.Models)
	}

	// GET exposes the merged effective entry.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/models/registry", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET registry status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out struct {
		ActiveModel string          `json:"active_model"`
		Models      []registryEntry `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	var found *registryEntry
	for i := range out.Models {
		if out.Models[i].Model == "gpt-4o-mini" {
			found = &out.Models[i]
		}
	}
	if found == nil {
		t.Fatalf("registry models = %+v, want gpt-4o-mini entry", out.Models)
	}
	if !found.Reasoning.Enabled || found.Reasoning.Effort != "high" || len(found.Reasoning.Levels) != 2 ||
		!found.Multimodal || found.ContextTokens != 128000 {
		t.Fatalf("registry entry = %+v", *found)
	}

	// POST /v1/reasoning also hot-applies (disabling clears effort).
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/reasoning",
		strings.NewReader(`{"models":{"gpt-4o-mini":{"enabled":false}}}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST reasoning status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := srv.agent.ReasoningEffort(); got != "" {
		t.Fatalf("effort after disabling reasoning = %q, want empty", got)
	}

	// Missing model -> 400.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/models/registry",
		strings.NewReader(`{"multimodal":true}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("model-less registry POST status = %d, want 400", rec.Code)
	}
}
