package server

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"

	"saki/internal/config"
)

// Unified per-model registry: one entry per model merging the three
// separate config files the TUI used to edit directly —
// reasoning.json (ReasoningRule), capabilities.json (multimodal) and
// context.json (context window). GET exposes the effective values
// (explicit overrides resolved over provider/default rules); POST
// writes them back to the same files. When the edited model is the
// agent's active model the settings hot-apply (see applyModelToAgent).

type registryReasoning struct {
	Enabled bool     `json:"enabled"`
	Effort  string   `json:"effort,omitempty"`
	Levels  []string `json:"levels,omitempty"`
}

// registryEntry is the wire shape of one model's unified settings.
type registryEntry struct {
	Model         string            `json:"model"`
	Reasoning     registryReasoning `json:"reasoning"`
	Multimodal    bool              `json:"multimodal"`
	ContextTokens int               `json:"context_tokens"`
}

// registryUpdate is the POST shape: pointer fields distinguish
// "leave unchanged" (absent) from an explicit false/0.
type registryUpdate struct {
	Model         string             `json:"model"`
	Reasoning     *registryReasoning `json:"reasoning,omitempty"`
	Multimodal    *bool              `json:"multimodal,omitempty"`
	ContextTokens *int               `json:"context_tokens,omitempty"`
	// Context is accepted as an alias for context_tokens.
	Context *int `json:"context,omitempty"`
}

func (u *registryUpdate) contextTokens() *int {
	if u.ContextTokens != nil {
		return u.ContextTokens
	}
	return u.Context
}

// modelProviders maps known model IDs to the provider whose model
// list contains them (first wins), for resolving provider-scoped
// reasoning/context rules for non-active models.
func modelProviders() map[string]string {
	out := map[string]string{}
	if models, err := config.LoadModels(); err == nil {
		// Deterministic: providers in sorted order.
		names := make([]string, 0, len(models))
		for p := range models {
			names = append(names, p)
		}
		sort.Strings(names)
		for _, p := range names {
			for _, m := range models[p] {
				if _, ok := out[m]; !ok {
					out[m] = p
				}
			}
		}
	}
	return out
}

// registryEntriesFor builds effective entries for the given models
// from the three config files. providerFor hints which provider's
// rules apply per model (the active provider for the active model).
func (s *Server) registryEntriesFor(models []string) []registryEntry {
	reasoningCfg, _ := config.LoadReasoningConfig()
	capsCfg, _ := config.LoadCapabilities()
	ctxCfg, _ := config.LoadContextConfig()
	providers := modelProviders()
	active := s.agent.Model()

	sorted := append([]string(nil), models...)
	sort.Strings(sorted)
	out := make([]registryEntry, 0, len(sorted))
	for _, model := range sorted {
		prov := providers[model]
		if model == active {
			prov = s.activeProviderName()
		}
		effort, levels, enabled := reasoningCfg.Resolve(prov, model)
		ctxTokens, _ := ctxCfg.Resolve(prov, model)
		out = append(out, registryEntry{
			Model: model,
			Reasoning: registryReasoning{
				Enabled: enabled,
				Effort:  effort,
				Levels:  append([]string(nil), levels...),
			},
			Multimodal:    capsCfg.IsMultimodal(model),
			ContextTokens: ctxTokens,
		})
	}
	return out
}

// allRegistryModels is the union of every model mentioned by the
// reasoning/capabilities/context configs, the enabled-model lists,
// and the currently active model.
func (s *Server) allRegistryModels() []string {
	set := map[string]bool{}
	add := func(m string) {
		if m = strings.TrimSpace(m); m != "" {
			set[m] = true
		}
	}
	add(s.agent.Model())
	if reasoningCfg, err := config.LoadReasoningConfig(); err == nil {
		for m := range reasoningCfg.Models {
			add(m)
		}
	}
	if capsCfg, err := config.LoadCapabilities(); err == nil {
		for m := range capsCfg.Models {
			add(m)
		}
	}
	if ctxCfg, err := config.LoadContextConfig(); err == nil {
		for m := range ctxCfg.Models {
			add(m)
		}
	}
	if models, err := config.LoadModels(); err == nil {
		for _, list := range models {
			for _, m := range list {
				add(m)
			}
		}
	}
	out := make([]string, 0, len(set))
	for m := range set {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

func registryMap(entries []registryEntry) map[string]registryEntry {
	out := make(map[string]registryEntry, len(entries))
	for _, e := range entries {
		out[e.Model] = e
	}
	return out
}

func (s *Server) registryResponse(entries []registryEntry) map[string]any {
	if entries == nil {
		entries = []registryEntry{}
	}
	return map[string]any{
		"active_provider": s.activeProviderName(),
		"active_model":    s.agent.Model(),
		"models":          entries,
		"entries":         entries,
		"registry":        registryMap(entries),
	}
}

// handleGetModelRegistry returns the unified per-model editor state.
func (s *Server) handleGetModelRegistry(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.registryResponse(s.registryEntriesFor(s.allRegistryModels())))
}

// parseRegistryUpdates accepts the shapes an editor might post:
// a single entry object, {"models": [entries]}, {"models": {id: entry}},
// or the same under "entries"/"registry" keys.
func parseRegistryUpdates(r io.Reader) ([]registryUpdate, error) {
	data, err := io.ReadAll(io.LimitReader(r, 1<<20))
	if err != nil {
		return nil, err
	}
	decodeList := func(raw json.RawMessage) ([]registryUpdate, bool) {
		var list []registryUpdate
		if err := json.Unmarshal(raw, &list); err == nil {
			return list, true
		}
		var byModel map[string]registryUpdate
		if err := json.Unmarshal(raw, &byModel); err == nil {
			out := make([]registryUpdate, 0, len(byModel))
			for model, u := range byModel {
				if strings.TrimSpace(u.Model) == "" {
					u.Model = model
				}
				out = append(out, u)
			}
			sort.Slice(out, func(i, j int) bool { return out[i].Model < out[j].Model })
			return out, true
		}
		return nil, false
	}

	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		// Bare array of entries.
		if list, ok := decodeList(data); ok {
			return list, nil
		}
		return nil, err
	}
	for _, key := range []string{"models", "entries", "registry"} {
		if raw, ok := top[key]; ok {
			if list, ok := decodeList(raw); ok && len(list) > 0 {
				return list, nil
			}
		}
	}
	var single registryUpdate
	if err := json.Unmarshal(data, &single); err != nil {
		return nil, err
	}
	return []registryUpdate{single}, nil
}

// handlePostModelRegistry saves unified per-model settings to
// reasoning.json / capabilities.json / context.json, then hot-applies
// them when the edited model is active. Only sections present in the
// request are touched, so partial updates preserve the rest.
func (s *Server) handlePostModelRegistry(w http.ResponseWriter, r *http.Request) {
	updates, err := parseRegistryUpdates(r.Body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if len(updates) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no model entries provided"})
		return
	}

	reasoningCfg, _ := config.LoadReasoningConfig()
	if reasoningCfg.Models == nil {
		reasoningCfg.Models = map[string]config.ReasoningRule{}
	}
	if reasoningCfg.Providers == nil {
		reasoningCfg.Providers = map[string]config.ReasoningRule{}
	}
	capsCfg, _ := config.LoadCapabilities()
	if capsCfg.Models == nil {
		capsCfg.Models = map[string]config.ModelCapability{}
	}
	ctxCfg, _ := config.LoadContextConfig()
	if ctxCfg.Models == nil {
		ctxCfg.Models = map[string]config.ModelContextConfig{}
	}

	touchReasoning, touchCaps, touchCtx := false, false, false
	updated := make([]string, 0, len(updates))
	for _, u := range updates {
		model := strings.TrimSpace(u.Model)
		if model == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "model is required for every entry"})
			return
		}
		if u.Reasoning != nil {
			reasoningCfg.Models[model] = config.ReasoningRule{
				Enabled: u.Reasoning.Enabled,
				Effort:  u.Reasoning.Effort,
				Levels:  append([]string(nil), u.Reasoning.Levels...),
			}
			touchReasoning = true
		}
		if u.Multimodal != nil {
			capsCfg.Models[model] = config.ModelCapability{Multimodal: *u.Multimodal}
			touchCaps = true
		}
		if ct := u.contextTokens(); ct != nil && *ct > 0 {
			mc := ctxCfg.Models[model] // preserve trigger ratio
			mc.Context = *ct
			ctxCfg.Models[model] = mc
			touchCtx = true
		}
		updated = append(updated, model)
	}

	if touchReasoning {
		if err := config.SaveReasoningConfig(reasoningCfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	if touchCaps {
		if err := config.SaveCapabilities(capsCfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	if touchCtx {
		if err := config.SaveContextConfig(ctxCfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}

	// Hot-apply when the active model was edited.
	for _, model := range updated {
		if model == s.agent.Model() {
			s.applyModelToAgent(reasoningCfg)
			break
		}
	}

	entries := s.registryEntriesFor(updated)
	resp := s.registryResponse(entries)
	if len(entries) == 1 {
		// Flat single-entry view alongside the list/map views.
		resp["entry"] = entries[0]
		resp["model"] = entries[0].Model
		resp["reasoning"] = entries[0].Reasoning
		resp["multimodal"] = entries[0].Multimodal
		resp["context_tokens"] = entries[0].ContextTokens
	}
	writeJSON(w, http.StatusOK, resp)
}
