package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"saki/internal/agent"
	"saki/internal/config"
	"saki/internal/llm"
	"saki/internal/settings"
)

// Server exposes saki over HTTP/REST and Server-Sent Events (SSE).
type Server struct {
	agent   *agent.Agent
	mux     *http.ServeMux
	ptyOnce sync.Once
	ptys    *ptyManager
	hilOnce sync.Once
	hil     *hilManager
}

// New creates a new HTTP/SSE Server wrapping the given Agent.
func New(a *agent.Agent) *Server {
	s := &Server{
		agent: a,
		mux:   http.NewServeMux(),
	}
	s.installHILApprover()
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /{$}", s.handleWebUI)
	s.mux.HandleFunc("GET /webui", s.handleWebUI)
	s.mux.HandleFunc("GET /saki-adapter.js", s.handleWebUI)
	s.mux.HandleFunc("GET /dist/", s.handleWebUI)
	s.mux.HandleFunc("GET /styles/", s.handleWebUI)
	s.mux.HandleFunc("GET /src/", s.handleWebUI)
	s.mux.HandleFunc("GET /vendor/", s.handleWebUI)
	s.mux.HandleFunc("GET /scripts/", s.handleWebUI)
	s.mux.HandleFunc("GET /favicon.ico", s.handleFavicon)
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("GET /v1/targets", s.handleTargets)
	s.mux.HandleFunc("GET /v1/tasks", s.handleListTasks)
	s.mux.HandleFunc("GET /v1/tasks/{id}", s.handleGetTask)
	s.mux.HandleFunc("POST /v1/tasks/{id}/input", s.handleTaskInput)
	s.mux.HandleFunc("POST /v1/tasks/{id}/kill", s.handleKillTask)
	s.mux.HandleFunc("GET /v1/sessions", s.handleSessions)
	s.mux.HandleFunc("GET /v1/sessions/{id}", s.handleGetSession)
	s.mux.HandleFunc("GET /v1/plan", s.handleGetPlan)
	s.mux.HandleFunc("GET /v1/schedules", s.handleGetSchedules)
	s.mux.HandleFunc("DELETE /v1/schedules/{id}", s.handleDeleteSchedule)
	s.mux.HandleFunc("GET /v1/wake", s.handleDrainWake)
	s.mux.HandleFunc("PATCH /v1/sessions/{id}", s.handleRenameSession)
	s.mux.HandleFunc("DELETE /v1/sessions/{id}", s.handleDeleteSession)
	s.mux.HandleFunc("GET /v1/files", s.handleFiles)
	s.mux.HandleFunc("GET /v1/skills", s.handleGetSkills)
	s.mux.HandleFunc("POST /v1/pty", s.handleCreatePTY)
	s.mux.HandleFunc("GET /v1/pty/{id}/stream", s.handleStreamPTY)
	s.mux.HandleFunc("POST /v1/pty/{id}/input", s.handleInputPTY)
	s.mux.HandleFunc("POST /v1/pty/{id}/resize", s.handleResizePTY)
	s.mux.HandleFunc("DELETE /v1/pty/{id}", s.handleDeletePTY)
	s.mux.HandleFunc("POST /v1/hil/{id}", s.handleHILDecision)
	s.mux.HandleFunc("POST /v1/compact", s.handleCompact)
	s.mux.HandleFunc("GET /v1/models/registry", s.handleGetModelRegistry)
	s.mux.HandleFunc("POST /v1/models/registry", s.handlePostModelRegistry)
	s.mux.HandleFunc("GET /v1/settings", s.handleGetSettings)
	s.mux.HandleFunc("POST /v1/settings", s.handlePostSettings)
	s.mux.HandleFunc("GET /v1/web", s.handleGetWebConfig)
	s.mux.HandleFunc("POST /v1/web", s.handlePostWebConfig)
	s.mux.HandleFunc("GET /v1/reasoning", s.handleGetReasoning)
	s.mux.HandleFunc("POST /v1/reasoning", s.handlePostReasoning)
	s.mux.HandleFunc("GET /v1/capabilities", s.handleGetCapabilities)
	s.mux.HandleFunc("POST /v1/capabilities", s.handlePostCapabilities)
	s.mux.HandleFunc("GET /v1/tools", s.handleGetTools)
	s.mux.HandleFunc("POST /v1/tools", s.handlePostTools)
	s.mux.HandleFunc("GET /v1/sysprompt", s.handleGetSysPrompt)
	s.mux.HandleFunc("POST /v1/sysprompt", s.handlePostSysPrompt)
	s.mux.HandleFunc("POST /v1/providers", s.handlePostProvider)
	s.mux.HandleFunc("POST /v1/providers/switch", s.handleSwitchProvider)
	s.mux.HandleFunc("DELETE /v1/providers/{name}", s.handleDeleteProvider)
	s.mux.HandleFunc("POST /v1/models/fetch", s.handleFetchModels)
	s.mux.HandleFunc("GET /v1/models", s.handleModels)
	s.mux.HandleFunc("POST /v1/models", s.handleSetModel)
	s.mux.HandleFunc("GET /v1/providers", s.handleProviders)
	s.mux.HandleFunc("POST /v1/chat", s.handleChat)
}

// ServeHTTP implements http.Handler with CORS headers for external UIs.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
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

func (s *Server) handleDrainWake(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("session_id"))
	if id == "" {
		writeJSON(w, http.StatusOK, map[string]string{"prompt": ""})
		return
	}
	sess := s.findSession(id)
	if sess == nil {
		writeJSON(w, http.StatusOK, map[string]string{"prompt": ""})
		return
	}
	note := sess.Notifications().DrainPrompt()
	writeJSON(w, http.StatusOK, map[string]string{"prompt": note})
}

func (s *Server) handleGetSchedules(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("session_id"))
	if id == "" {
		writeJSON(w, http.StatusOK, map[string]any{"schedules": []agent.ScheduleInfo{}})
		return
	}
	sess := s.findSession(id)
	if sess == nil {
		writeJSON(w, http.StatusOK, map[string]any{"schedules": []agent.ScheduleInfo{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"schedules": sess.Schedules().List()})
}

func (s *Server) handleDeleteSchedule(w http.ResponseWriter, r *http.Request) {
	schedID := r.PathValue("id")
	sessID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	sess := s.findSession(sessID)
	if sess == nil || !sess.Schedules().Cancel(schedID) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "schedule not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancelled"})
}

func (s *Server) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("session_id"))
	if id == "" {
		writeJSON(w, http.StatusOK, map[string]any{"steps": []agent.PlanStep{}})
		return
	}
	sess := s.findSession(id)
	if sess == nil || sess.Plan == nil {
		writeJSON(w, http.StatusOK, map[string]any{"steps": []agent.PlanStep{}})
		return
	}
	writeJSON(w, http.StatusOK, sess.Plan)
}

func (s *Server) handleSessions(w http.ResponseWriter, _ *http.Request) {
	sessions := s.agent.ListSessions()
	if st := s.agent.Store(); st != nil {
		if saved, err := st.List(); err == nil {
			seen := make(map[string]bool, len(sessions))
			for _, sess := range sessions {
				seen[sess.ID] = true
			}
			for _, sess := range saved {
				if !seen[sess.ID] {
					sessions = append(sessions, sess)
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	reg := settings.NewRegistry()
	cats := reg.Categories()
	schema := make(map[string][]settings.Item, len(cats))
	for _, c := range cats {
		schema[c] = reg.ByCategory(c)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"categories": cats,
		"schema":     schema,
		"values":     settings.Load(),
	})
}

func (s *Server) handlePostSettings(w http.ResponseWriter, r *http.Request) {
	var updates map[string]any
	if err := json.NewDecoder(r.Body).Decode(&updates); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	vals := settings.Load()
	for k, v := range updates {
		vals[k] = v
	}
	if err := settings.Save(vals); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"values": vals})
}

// activeProviderName returns the configured provider name. Custom
// OpenAI-compatible providers report their internal kind name
// ("openai") via ProviderName(), losing e.g. "NVIDIA NIM" — the name
// persisted in state.json at switch time is the configured one.
func (s *Server) activeProviderName() string {
	if st := config.LoadState(); st.Provider != "" {
		return st.Provider
	}
	return s.agent.ProviderName()
}

func (s *Server) handleModels(w http.ResponseWriter, _ *http.Request) {
	models, _ := config.LoadModels()
	writeJSON(w, http.StatusOK, map[string]any{
		"active_provider": s.activeProviderName(),
		"active_model":    s.agent.Model(),
		"models":          models,
	})
}

func (s *Server) handleSetModel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model  string              `json:"model"`
		Models map[string][]string `json:"models,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	// Persisting the enabled-models list (daemon-client TUI flow).
	if strings.TrimSpace(req.Model) == "" && len(req.Models) > 0 {
		if err := config.SaveModels(req.Models); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"models": req.Models})
		return
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "model is required"})
		return
	}
	s.agent.SetModel(model)
	_ = config.SaveState(config.State{Provider: s.activeProviderName(), Model: model})
	writeJSON(w, http.StatusOK, map[string]string{
		"active_provider": s.activeProviderName(),
		"active_model":    s.agent.Model(),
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
		"active_provider": s.activeProviderName(),
		"providers":       out,
	})
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string          `json:"session_id"`
		Message   string          `json:"message"`
		Stream    bool            `json:"stream"`
		Images    []llm.ImagePart `json:"images,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "message is required"})
		return
	}

	// A thin-client TUI resumes sessions it didn't create in this
	// daemon process: load the persisted session on first use so the
	// conversation history (and thought signatures) survive the hop.
	if req.SessionID != "" {
		found := false
		for _, sess := range s.agent.ListSessions() {
			if sess.ID == req.SessionID {
				found = true
				break
			}
		}
		if !found {
			if st := s.agent.Store(); st != nil {
				if saved, err := st.FindByID(req.SessionID); err == nil {
					s.agent.LoadSession(saved)
				}
			}
		}
	}

	wantsSSE := req.Stream || strings.Contains(r.Header.Get("Accept"), "text/event-stream")
	if wantsSSE {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		var sseMu sync.Mutex
		sseMu.Lock()
		_, _ = fmt.Fprint(w, ": connected\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		sseMu.Unlock()

		keepaliveStop := make(chan struct{})
		go func() {
			t := time.NewTicker(15 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-keepaliveStop:
					return
				case <-r.Context().Done():
					return
				case <-t.C:
					sseMu.Lock()
					_, _ = fmt.Fprint(w, ": ping\n\n")
					if flusher != nil {
						flusher.Flush()
					}
					sseMu.Unlock()
				}
			}
		}()

		_, runErr := s.agent.RunWithImages(r.Context(), req.SessionID, req.Message, req.Images, func(ev agent.Event) {
			b, err := json.Marshal(ev)
			if err != nil {
				return
			}
			sseMu.Lock()
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, b)
			if flusher != nil {
				flusher.Flush()
			}
			sseMu.Unlock()
		})
		close(keepaliveStop)
		if runErr != nil {
			log.Printf("chat run failed (session=%s): %v", req.SessionID, runErr)
		}
		return
	}

	reply, err := s.agent.RunWithImages(r.Context(), req.SessionID, req.Message, req.Images, nil)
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
