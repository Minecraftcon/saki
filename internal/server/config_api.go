package server

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"saki/internal/config"
	"saki/internal/llm"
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
	// Hot-apply: the daemon agent picks up the new effort for its
	// active model without a restart.
	s.applyModelToAgent(cfg)
	writeJSON(w, http.StatusOK, cfg)
}

// applyModelToAgent hot-applies the active model's reasoning effort
// to the daemon agent. Capabilities (multimodal) and context windows
// need no setter: the agent re-reads capabilities.json per read_file
// call and context.json per compaction/usage check, so saving those
// files is itself the hot-apply.
func (s *Server) applyModelToAgent(reasoningCfg config.ReasoningConfig) {
	if s.agent == nil {
		return
	}
	effort, _, enabled := reasoningCfg.Resolve(s.activeProviderName(), s.agent.Model())
	if enabled && effort != "" {
		s.agent.SetReasoningEffort(effort)
	} else {
		s.agent.SetReasoningEffort("")
	}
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
	// Hot-apply is implicit: the agent re-reads capabilities.json on
	// every read_file call (agent.RunWithImages), so the saved
	// multimodal flag takes effect for the active model immediately.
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

// handlePostProvider creates or updates a custom provider in
// providers.json. This is the HTTP counterpart of the TUI's
// /provider -> + Add new flow, so a headless TUI can manage providers
// through the daemon instead of writing config files itself.
func (s *Server) handlePostProvider(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name          string `json:"name"`
		Kind          string `json:"kind,omitempty"`
		BaseURL       string `json:"base_url"`
		APIKey        string `json:"api_key,omitempty"`
		ContextTokens int    `json:"context_tokens,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.BaseURL = strings.TrimSpace(req.BaseURL)
	if req.Name == "" || req.BaseURL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name and base_url are required"})
		return
	}
	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		kind = "openai"
	}
	providers, _ := config.LoadProviders()
	if providers == nil {
		providers = map[string]config.CustomProvider{}
	}
	cp := config.CustomProvider{Name: req.Name, Kind: kind, BaseURL: req.BaseURL, APIKey: req.APIKey}
	providers[req.Name] = cp
	if err := config.SaveProviders(providers); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if req.ContextTokens > 0 {
		_ = config.SetProviderContext(req.Name, req.ContextTokens)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name": cp.Name, "kind": cp.Kind, "base_url": cp.BaseURL, "custom": true, "created": true,
	})
}

// handleFetchModels fetches the model list from an OpenAI-compatible
// endpoint (GET <base_url>/models) server-side. The TUI calls this
// from a goroutine instead of blocking its event loop on the network.
func (s *Server) handleFetchModels(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Provider string `json:"provider,omitempty"`
		BaseURL  string `json:"base_url,omitempty"`
		APIKey   string `json:"api_key,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	baseURL, apiKey := strings.TrimSpace(req.BaseURL), req.APIKey
	if req.Provider != "" {
		providers, _ := config.LoadProviders()
		if cp, ok := providers[req.Provider]; ok {
			if baseURL == "" {
				baseURL = cp.BaseURL
			}
			if apiKey == "" {
				apiKey = cp.APIKey
			}
		}
	}
	if baseURL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "base_url (or a known provider) is required"})
		return
	}
	models, err := config.FetchOpenAIModels(r.Context(), config.ExpandEnvVars(baseURL), config.ExpandEnvVars(apiKey))
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models, "count": len(models)})
}

// handleSwitchProvider hot-swaps the daemon agent's active provider
// (and model). This is what a daemon-client TUI calls instead of
// constructing providers in-process.
func (s *Server) handleSwitchProvider(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  string `json:"name"`
		Model string `json:"model,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name is required"})
		return
	}
	custom, _ := config.LoadProviders()
	var prov llm.Provider
	if cp, ok := custom[name]; ok {
		rk, rb := config.ExpandEnvVars(cp.APIKey), config.ExpandEnvVars(cp.BaseURL)
		if cp.Kind == "anthropic" {
			prov = llm.NewAnthropicProvider(rk, rb)
		} else {
			prov = llm.NewOpenAIProvider(rk, rb)
		}
	} else {
		var err error
		prov, err = llm.NewProvider(name, os.Getenv("SAKI_API_KEY"), "")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		if ms, _ := config.LoadModels(); len(ms[name]) > 0 {
			model = ms[name][0]
		}
	}
	s.agent.SetProvider(prov, model)
	_ = config.SaveState(config.State{Provider: name, Model: model})
	writeJSON(w, http.StatusOK, map[string]string{
		"active_provider": s.activeProviderName(),
		"active_model":    s.agent.Model(),
	})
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
