package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"saki/internal/agent"
	"saki/internal/llm"
	"saki/internal/target"
)

func newTestServer() *Server {
	ag := agent.New(llm.NewOpenAIProvider("test-key", ""), target.NewRegistry(), "gpt-4o-mini", "prompt", 0)
	return New(ag)
}

func TestFetchModelsEndpoint(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("upstream path = %s, want /v1/models", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("Authorization = %q, want Bearer test-key", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"models/gemini-x"},{"id":"gpt-y"}]}`))
	}))
	defer upstream.Close()

	srv := newTestServer()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/models/fetch",
		strings.NewReader(`{"base_url":"`+upstream.URL+`/v1","api_key":"test-key"}`))
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Models []string `json:"models"`
		Count  int      `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || len(out.Models) != 2 || out.Models[0] != "gemini-x" || out.Models[1] != "gpt-y" {
		t.Fatalf("models = %+v, want [gemini-x gpt-y] (prefix stripped)", out)
	}

	// Missing base_url -> 400.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/models/fetch", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty fetch status = %d, want 400", rec.Code)
	}
}

func TestSwitchProviderEndpoint(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	srv := newTestServer()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/providers/switch",
		strings.NewReader(`{"name":"anthropic","model":"claude-x"}`))
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["active_provider"] != "anthropic" || out["active_model"] != "claude-x" {
		t.Fatalf("switch result = %v", out)
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/providers/switch",
		strings.NewReader(`{"name":"no-such-provider"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown provider status = %d, want 400", rec.Code)
	}
}

func TestPostProviderEndpoint(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	srv := newTestServer()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/providers",
		strings.NewReader(`{"name":"My Prov","kind":"openai","base_url":"https://example.invalid/v1","api_key":"secret","context_tokens":128000}`))
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("response leaks api_key: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/providers", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "My Prov") {
		t.Fatalf("GET providers after POST = %d %s", rec.Code, rec.Body.String())
	}

	// Missing name/base_url -> 400.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/providers", strings.NewReader(`{"name":"x"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("incomplete provider status = %d, want 400", rec.Code)
	}
}
