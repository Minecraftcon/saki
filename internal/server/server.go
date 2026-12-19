package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"saki/internal/agent"
	"saki/internal/config"
	"saki/internal/tui/components"
)

// Server exposes saki over HTTP/REST and Server-Sent Events (SSE).
type Server struct {
	agent *agent.Agent
	mux   *http.ServeMux
}

// New creates a new HTTP/SSE Server wrapping the given Agent.
func New(a *agent.Agent) *Server {
	s := &Server{
		agent: a,
		mux:   http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("GET /v1/targets", s.handleTargets)
	s.mux.HandleFunc("GET /v1/sessions", s.handleSessions)
	s.mux.HandleFunc("GET /v1/settings", s.handleGetSettings)
	s.mux.HandleFunc("POST /v1/settings", s.handlePostSettings)
	s.mux.HandleFunc("GET /v1/models", s.handleModels)
	s.mux.HandleFunc("GET /v1/providers", s.handleProviders)
	s.mux.HandleFunc("POST /v1/chat", s.handleChat)
}

// ServeHTTP implements http.Handler with CORS headers for external UIs.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "agent": "saki"})
}

func (s *Server) handleTargets(w http.ResponseWriter, _ *http.Request) {
	type targetInfo struct {
		Name  string `json:"name"`
		Kind  string `json:"kind"`
		Tools int    `json:"tools"`
	}
	targets := s.agent.Registry().Targets()
	out := make([]targetInfo, 0, len(targets))
	for _, t := range targets {
		out = append(out, targetInfo{
			Name:  t.Name(),
			Kind:  t.Kind(),
			Tools: len(t.Tools()),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"targets": out})
}

func (s *Server) handleSessions(w http.ResponseWriter, _ *http.Request) {
	sessions := s.agent.ListSessions()
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	mgr := components.NewManager()
	cats := mgr.Settings.Categories()
	schema := make(map[string][]components.SettingItem, len(cats))
	for _, c := range cats {
		schema[c] = mgr.Settings.ByCategory(c)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"categories": cats,
		"schema":     schema,
		"values":     components.LoadSettings(),
	})
}

func (s *Server) handlePostSettings(w http.ResponseWriter, r *http.Request) {
	var updates map[string]any
	if err := json.NewDecoder(r.Body).Decode(&updates); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	vals := components.LoadSettings()
	for k, v := range updates {
		vals[k] = v
	}
	if err := components.SaveSettings(vals); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"values": vals})
}

func (s *Server) handleModels(w http.ResponseWriter, _ *http.Request) {
	models, _ := config.LoadModels()
	writeJSON(w, http.StatusOK, map[string]any{
		"active_provider": s.agent.ProviderName(),
		"active_model":    s.agent.Model(),
		"models":          models,
	})
}

func (s *Server) handleProviders(w http.ResponseWriter, _ *http.Request) {
	custom, _ := config.LoadProviders()
	type provInfo struct {
		Name    string `json:"name"`
		BaseURL string `json:"base_url,omitempty"`
		Custom  bool   `json:"custom"`
	}
	out := []provInfo{
		{Name: "openai"},
		{Name: "anthropic"},
		{Name: "gemini"},
	}
	for _, cp := range custom {
		out = append(out, provInfo{Name: cp.Name, BaseURL: cp.BaseURL, Custom: true})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"active_provider": s.agent.ProviderName(),
		"providers":       out,
	})
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
		Message   string `json:"message"`
		Stream    bool   `json:"stream"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "message is required"})
		return
	}

	wantsSSE := req.Stream || strings.Contains(r.Header.Get("Accept"), "text/event-stream")
	if wantsSSE {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		flusher, _ := w.(http.Flusher)

		_, _ = s.agent.Run(r.Context(), req.SessionID, req.Message, func(ev agent.Event) {
			b, err := json.Marshal(ev)
			if err != nil {
				return
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, b)
			if flusher != nil {
				flusher.Flush()
			}
		})
		return
	}

	reply, err := s.agent.Run(r.Context(), req.SessionID, req.Message, nil)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"reply": reply})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
