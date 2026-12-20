package server

import (
	"encoding/json"
	"net/http"

	"saki/internal/config"
)

func (s *Server) handleGetWebConfig(w http.ResponseWriter, r *http.Request) {
	cfg, _ := config.LoadWebConfig()
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handlePostWebConfig(w http.ResponseWriter, r *http.Request) {
	var cfg config.WebConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := config.SaveWebConfig(cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleGetReasoning(w http.ResponseWriter, r *http.Request) {
	cfg, _ := config.LoadReasoningConfig()
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handlePostReasoning(w http.ResponseWriter, r *http.Request) {
	var cfg config.ReasoningConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := config.SaveReasoningConfig(cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleGetCapabilities(w http.ResponseWriter, r *http.Request) {
	cfg, _ := config.LoadCapabilities()
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handlePostCapabilities(w http.ResponseWriter, r *http.Request) {
	var cfg config.CapabilitiesConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := config.SaveCapabilities(cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleGetTools(w http.ResponseWriter, r *http.Request) {
	tcfg, _ := config.LoadToolsConfig()
	var items []map[string]any
	for _, t := range s.agent.Registry().Tools() {
		items = append(items, map[string]any{
			"name":        t.Name,
			"description": t.Description,
			"enabled":     tcfg.IsEnabled(t.Name),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": items, "disabled": tcfg.Disabled})
}

func (s *Server) handlePostTools(w http.ResponseWriter, r *http.Request) {
	var cfg config.ToolsConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := config.SaveToolsConfig(cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleGetSysPrompt(w http.ResponseWriter, r *http.Request) {
	cfg, _ := config.LoadSysPromptConfig()
	if cfg.Base == "" {
		cfg.Base = config.Default().SystemPrompt
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handlePostSysPrompt(w http.ResponseWriter, r *http.Request) {
	var cfg config.SysPromptConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := config.SaveSysPromptConfig(cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleDeleteProvider(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	providers, _ := config.LoadProviders()
	if _, ok := providers[name]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "provider not found: " + name})
		return
	}
	delete(providers, name)
	if err := config.SaveProviders(providers); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": name})
}
