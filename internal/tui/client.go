package tui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"saki/internal/agent"
	"saki/internal/config"
	"saki/internal/llm"
	"saki/internal/netx"
	"saki/internal/skills"
	"saki/internal/target"
	"saki/internal/tui/components"
)

// HTTP client for talking to a `saki serve` daemon. When
// Options.ServerURL is set, the TUI is a thin client: chat, sessions,
// models/providers and settings all go through these calls — the
// daemon performs the work in its own process, so the TUI event loop
// stays responsive. Without a server URL the TUI falls back to
// calling the same packages in-process (still off-loop for network
// operations, via startFetchModels' goroutine).

func serverClient() *http.Client {
	return &http.Client{Timeout: 120 * time.Second, Transport: netx.Transport()}
}

func fetchModelsViaServer(ctx context.Context, serverURL, provider, baseURL, apiKey string) ([]string, error) {
	payloadMap := map[string]string{}
	if provider != "" {
		payloadMap["provider"] = provider
	}
	if baseURL != "" {
		payloadMap["base_url"] = baseURL
	}
	if apiKey != "" {
		payloadMap["api_key"] = apiKey
	}
	payload, err := json.Marshal(payloadMap)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(serverURL, "/")+"/v1/models/fetch", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := serverClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		if e.Error != "" {
			return nil, fmt.Errorf("server: %s", e.Error)
		}
		return nil, fmt.Errorf("server: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Models []string `json:"models"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return out.Models, nil
}

func createProviderViaServer(ctx context.Context, serverURL string, add *pendingAddProvider) error {
	payload, err := json.Marshal(map[string]any{
		"name": add.name, "kind": add.kind, "base_url": add.base, "api_key": add.key,
		"context_tokens": add.contextTokens,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimRight(serverURL, "/")+"/v1/providers", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := serverClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		if e.Error != "" {
			return fmt.Errorf("server: %s", e.Error)
		}
		return fmt.Errorf("server: HTTP %d creating provider: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// ---- remoteAPI: full daemon client used in --server mode ----

type remotePTYClient struct {
	c *remoteAPI
}

func (c *remoteAPI) ptyBackend() components.RemotePTYBackend {
	return &remotePTYClient{c: c}
}

func (p *remotePTYClient) Spawn(cols, rows int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var res struct {
		ID string `json:"id"`
	}
	if err := p.c.doJSON(ctx, http.MethodPost, "/v1/pty", map[string]int{"cols": cols, "rows": rows}, &res); err != nil {
		return "", err
	}
	return res.ID, nil
}

func (p *remotePTYClient) Stream(ctx context.Context, id string, onData func([]byte)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.c.base+"/v1/pty/"+url.PathEscape(id)+"/stream", nil)
	if err != nil {
		return err
	}
	resp, err := p.c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		raw := strings.TrimSpace(line[5:])
		var msg struct {
			Type string `json:"type"`
			Data string `json:"data"`
		}
		if json.Unmarshal([]byte(raw), &msg) == nil {
			if msg.Type == "exit" {
				return nil
			}
			if msg.Data != "" && onData != nil {
				onData([]byte(msg.Data))
			}
		}
	}
	return scanner.Err()
}

func (p *remotePTYClient) Write(id string, data []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return p.c.doJSON(ctx, http.MethodPost, "/v1/pty/"+url.PathEscape(id)+"/input", map[string]string{"input": string(data)}, nil)
}

func (p *remotePTYClient) Resize(id string, cols, rows int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return p.c.doJSON(ctx, http.MethodPost, "/v1/pty/"+url.PathEscape(id)+"/resize", map[string]int{"cols": cols, "rows": rows}, nil)
}

func (p *remotePTYClient) Close(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return p.c.doJSON(ctx, http.MethodDelete, "/v1/pty/"+url.PathEscape(id), nil, nil)
}

func (c *remoteAPI) answerHIL(ctx context.Context, id, decision string) error {
	return c.doJSON(ctx, http.MethodPost, "/v1/hil/"+url.PathEscape(id), map[string]string{"decision": decision}, nil)
}

func (c *remoteAPI) listSkills(ctx context.Context) ([]skills.Skill, error) {
	var res struct {
		Skills []skills.Skill `json:"skills"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/v1/skills", nil, &res); err != nil {
		return nil, err
	}
	return res.Skills, nil
}

func (c *remoteAPI) listFiles(ctx context.Context, query string, limit int) ([]target.WorkspaceFile, error) {
	u := fmt.Sprintf("/v1/files?q=%s&limit=%d", url.QueryEscape(query), limit)
	var res struct {
		Files []target.WorkspaceFile `json:"files"`
	}
	if err := c.doJSON(ctx, http.MethodGet, u, nil, &res); err != nil {
		return nil, err
	}
	return res.Files, nil
}

func (c *remoteAPI) renameSession(ctx context.Context, id, name string) error {
	return c.doJSON(ctx, http.MethodPatch, "/v1/sessions/"+url.PathEscape(id), map[string]string{"name": name}, nil)
}

func (c *remoteAPI) deleteSession(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodDelete, "/v1/sessions/"+url.PathEscape(id), nil, nil)
}

type remoteAPI struct {
	base   string
	client *http.Client // no overall timeout: chat streams can be long; ctx governs
}

func newRemoteAPI(serverURL string) *remoteAPI {
	tr := netx.Transport()
	if ht, ok := tr.(*http.Transport); ok {
		cloned := ht.Clone()
		cloned.ResponseHeaderTimeout = 0
		tr = cloned
	}
	return &remoteAPI{
		base:   strings.TrimRight(serverURL, "/"),
		client: &http.Client{Transport: tr},
	}
}

func (r *remoteAPI) doJSON(ctx context.Context, method, path string, payload any, out any) error {
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.base+path, body)
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error != "" {
			return fmt.Errorf("server: %s", e.Error)
		}
		return fmt.Errorf("server: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// chatStream runs one prompt on the daemon and forwards every agent
// event to onEvent as it arrives (SSE). Returns the final reply text.
func (r *remoteAPI) chatStream(ctx context.Context, sessionID, message string, images []llm.ImagePart, onEvent func(agent.Event)) (string, error) {
	payloadMap := map[string]any{
		"session_id": sessionID, "message": message, "stream": true,
	}
	if len(images) > 0 {
		payloadMap["images"] = images
	}
	payload, err := json.Marshal(payloadMap)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.base+"/v1/chat", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := r.client.Do(req)
	if err != nil {
		if onEvent != nil {
			onEvent(agent.Event{Type: "error", Error: err.Error()})
		}
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		msg := e.Error
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		if onEvent != nil {
			onEvent(agent.Event{Type: "error", Error: msg})
		}
		return "", fmt.Errorf("server: %s", msg)
	}
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		// Non-streaming reply shape: {"reply": "..."}
		var out struct {
			Reply string `json:"reply"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			return "", err
		}
		if onEvent != nil && out.Reply != "" {
			onEvent(agent.Event{Type: "assistant", Content: out.Reply})
		}
		return out.Reply, nil
	}
	reply := ""
	sawDone := false
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var ev agent.Event
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			continue
		}
		if ev.Type == "done" {
			reply = ev.Content
			sawDone = true
		}
		if onEvent != nil {
			onEvent(ev)
		}
	}
	if err := scanner.Err(); err != nil {
		if ctx.Err() == nil && onEvent != nil {
			onEvent(agent.Event{Type: "error", Error: err.Error()})
		}
		return reply, err
	}
	if !sawDone && ctx.Err() == nil {
		// Stream ended cleanly but the daemon never signalled
		// completion (daemon stopped/restarted, proxy timeout):
		// surface it instead of silently ending the run.
		msg := "stream ended without completion (daemon disconnected?)"
		if onEvent != nil {
			onEvent(agent.Event{Type: "error", Error: msg})
		}
		return reply, fmt.Errorf("%s", msg)
	}
	return reply, nil
}

func (r *remoteAPI) getPlan(ctx context.Context, sessionID string) (*agent.PlanState, error) {
	var out agent.PlanState
	if err := r.doJSON(ctx, http.MethodGet, "/v1/plan?session_id="+url.QueryEscape(sessionID), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (r *remoteAPI) getSchedules(ctx context.Context, sessionID string) ([]agent.ScheduleInfo, error) {
	var out struct {
		Schedules []agent.ScheduleInfo `json:"schedules"`
	}
	if err := r.doJSON(ctx, http.MethodGet, "/v1/schedules?session_id="+url.QueryEscape(sessionID), nil, &out); err != nil {
		return nil, err
	}
	return out.Schedules, nil
}

func (r *remoteAPI) cancelSchedule(ctx context.Context, sessionID, id string) error {
	return r.doJSON(ctx, http.MethodDelete, "/v1/schedules/"+url.PathEscape(id)+"?session_id="+url.QueryEscape(sessionID), nil, nil)
}

func (r *remoteAPI) getTask(ctx context.Context, id string) (target.TaskInfo, error) {
	var out target.TaskInfo
	if err := r.doJSON(ctx, http.MethodGet, "/v1/tasks/"+url.PathEscape(id), nil, &out); err != nil {
		return target.TaskInfo{}, err
	}
	return out, nil
}

func (r *remoteAPI) killTask(ctx context.Context, id string) error {
	return r.doJSON(ctx, http.MethodPost, "/v1/tasks/"+url.PathEscape(id)+"/kill", nil, nil)
}

func (r *remoteAPI) drainWake(ctx context.Context, sessionID string) (string, error) {
	var out struct {
		Prompt string `json:"prompt"`
	}
	if err := r.doJSON(ctx, http.MethodGet, "/v1/wake?session_id="+url.QueryEscape(sessionID), nil, &out); err != nil {
		return "", err
	}
	return out.Prompt, nil
}

func (r *remoteAPI) listSessions(ctx context.Context) ([]*agent.Session, error) {
	var out struct {
		Sessions []*agent.Session `json:"sessions"`
	}
	if err := r.doJSON(ctx, http.MethodGet, "/v1/sessions", nil, &out); err != nil {
		return nil, err
	}
	return out.Sessions, nil
}

type remoteModelsState struct {
	Models map[string][]string `json:"models"`
	Active string              `json:"active_provider"`
	Model  string              `json:"active_model"`
}

func (r *remoteAPI) modelsState(ctx context.Context) (*remoteModelsState, error) {
	var out remoteModelsState
	if err := r.doJSON(ctx, http.MethodGet, "/v1/models", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (r *remoteAPI) setModel(ctx context.Context, model string) error {
	return r.doJSON(ctx, http.MethodPost, "/v1/models", map[string]string{"model": model}, nil)
}

func (r *remoteAPI) setModelsList(ctx context.Context, models map[string][]string) error {
	return r.doJSON(ctx, http.MethodPost, "/v1/models", map[string]any{"models": models}, nil)
}

func (r *remoteAPI) switchProvider(ctx context.Context, name, model string) error {
	return r.doJSON(ctx, http.MethodPost, "/v1/providers/switch",
		map[string]string{"name": name, "model": model}, nil)
}

func (r *remoteAPI) settingsValues(ctx context.Context) (map[string]any, error) {
	var out struct {
		Values map[string]any `json:"values"`
	}
	if err := r.doJSON(ctx, http.MethodGet, "/v1/settings", nil, &out); err != nil {
		return nil, err
	}
	return out.Values, nil
}

func (r *remoteAPI) postSettings(ctx context.Context, vals map[string]any) error {
	return r.doJSON(ctx, http.MethodPost, "/v1/settings", vals, nil)
}

type remoteTargetInfo struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Tools int    `json:"tools"`
}

type remoteToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

// ---- sessions: full fetch + compaction ----

// remoteUsage is the daemon's active-context usage snapshot
// (GET /v1/sessions/{id}, POST /v1/compact).
type remoteUsage struct {
	Used  int     `json:"used"`
	Limit int     `json:"limit"`
	Ratio float64 `json:"ratio"`
}

// remoteSessionResult wraps GET /v1/sessions/{id}: the full session
// (messages, mode, goal, model, compaction) plus its usage. The
// server returns the session both nested under "session" and
// flattened at the top level; both shapes decode here.
type remoteSessionResult struct {
	Session *agent.Session `json:"session"`
	Usage   remoteUsage    `json:"usage"`
}

func (res *remoteSessionResult) UnmarshalJSON(data []byte) error {
	var wrapped struct {
		Session *agent.Session `json:"session"`
		Usage   *remoteUsage   `json:"usage"`
	}
	if err := json.Unmarshal(data, &wrapped); err == nil && wrapped.Session != nil {
		res.Session = wrapped.Session
		if wrapped.Usage != nil {
			res.Usage = *wrapped.Usage
		}
		return nil
	}
	var sess agent.Session
	if err := json.Unmarshal(data, &sess); err != nil {
		return err
	}
	res.Session = &sess
	var flat struct {
		Usage *remoteUsage `json:"usage"`
	}
	if err := json.Unmarshal(data, &flat); err == nil && flat.Usage != nil {
		res.Usage = *flat.Usage
	}
	return nil
}

func (r *remoteAPI) getSession(ctx context.Context, id string) (*remoteSessionResult, error) {
	var out remoteSessionResult
	if err := r.doJSON(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// remoteCompactResult is the JSON result of POST /v1/compact.
// Compacted and Did are synced synonyms (see server.compactResponse).
type remoteCompactResult struct {
	SessionID string      `json:"session_id"`
	Compacted bool        `json:"compacted"`
	Did       bool        `json:"did"`
	Summary   string      `json:"summary,omitempty"`
	Usage     remoteUsage `json:"usage"`
}

func (res *remoteCompactResult) normalize() {
	if res.Did {
		res.Compacted = true
	}
	if res.Compacted {
		res.Did = true
	}
}

// compactSession runs a manual compaction on the daemon session,
// streaming compaction_delta/compaction events to onEvent when the
// server streams (it does when asked). A non-streaming JSON reply is
// adapted to the same event shape: a compacted result with a summary
// produces one "compaction" event. Errors return (never as events),
// except that streamed deltas/done already forwarded stay forwarded.
func (r *remoteAPI) compactSession(ctx context.Context, sessionID string, onEvent func(agent.Event)) (*remoteCompactResult, error) {
	payload, err := json.Marshal(map[string]any{"session_id": sessionID, "stream": true})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.base+"/v1/compact", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		if e.Error != "" {
			return nil, fmt.Errorf("server: %s", e.Error)
		}
		return nil, fmt.Errorf("server: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		var out remoteCompactResult
		if len(data) > 0 {
			if err := json.Unmarshal(data, &out); err != nil {
				return nil, err
			}
		}
		out.normalize()
		if out.Compacted && out.Summary != "" && onEvent != nil {
			onEvent(agent.Event{Type: "compaction", Content: out.Summary})
		}
		return &out, nil
	}
	var result *remoteCompactResult
	sawCompaction := false
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var ev agent.Event
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			continue
		}
		switch ev.Type {
		case "compact_done":
			var done remoteCompactResult
			if err := json.Unmarshal([]byte(ev.Content), &done); err == nil {
				done.normalize()
				result = &done
			}
		case "compact_error":
			msg := ev.Error
			if msg == "" {
				msg = ev.Content
			}
			return result, fmt.Errorf("server: %s", msg)
		default:
			if ev.Type == "compaction" {
				sawCompaction = true
			}
			if onEvent != nil {
				onEvent(ev)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return result, err
	}
	if result == nil {
		result = &remoteCompactResult{SessionID: sessionID, Compacted: sawCompaction, Did: sawCompaction}
	}
	result.normalize()
	return result, nil
}

// ---- background tasks ----

func (r *remoteAPI) getTasks(ctx context.Context) ([]target.TaskInfo, error) {
	var out struct {
		Tasks []target.TaskInfo `json:"tasks"`
	}
	if err := r.doJSON(ctx, http.MethodGet, "/v1/tasks", nil, &out); err != nil {
		return nil, err
	}
	return out.Tasks, nil
}

// ---- reasoning / capabilities configs ----

func (r *remoteAPI) getReasoning(ctx context.Context) (*config.ReasoningConfig, error) {
	var out config.ReasoningConfig
	if err := r.doJSON(ctx, http.MethodGet, "/v1/reasoning", nil, &out); err != nil {
		return nil, err
	}
	if out.Providers == nil {
		out.Providers = map[string]config.ReasoningRule{}
	}
	if out.Models == nil {
		out.Models = map[string]config.ReasoningRule{}
	}
	return &out, nil
}

func (r *remoteAPI) postReasoning(ctx context.Context, cfg config.ReasoningConfig) (*config.ReasoningConfig, error) {
	var out config.ReasoningConfig
	if err := r.doJSON(ctx, http.MethodPost, "/v1/reasoning", cfg, &out); err != nil {
		return nil, err
	}
	if out.Providers == nil {
		out.Providers = map[string]config.ReasoningRule{}
	}
	if out.Models == nil {
		out.Models = map[string]config.ReasoningRule{}
	}
	return &out, nil
}

func (r *remoteAPI) getCapabilities(ctx context.Context) (*config.CapabilitiesConfig, error) {
	var out config.CapabilitiesConfig
	if err := r.doJSON(ctx, http.MethodGet, "/v1/capabilities", nil, &out); err != nil {
		return nil, err
	}
	if out.Models == nil {
		out.Models = map[string]config.ModelCapability{}
	}
	return &out, nil
}

func (r *remoteAPI) postCapabilities(ctx context.Context, cfg config.CapabilitiesConfig) (*config.CapabilitiesConfig, error) {
	var out config.CapabilitiesConfig
	if err := r.doJSON(ctx, http.MethodPost, "/v1/capabilities", cfg, &out); err != nil {
		return nil, err
	}
	if out.Models == nil {
		out.Models = map[string]config.ModelCapability{}
	}
	return &out, nil
}

// ---- unified model registry ----

// remoteModelRegistryEntry is one model's merged settings:
// reasoning rule, multimodal flag and context window.
type remoteModelRegistryEntry struct {
	Model         string               `json:"model"`
	Reasoning     config.ReasoningRule `json:"reasoning"`
	Multimodal    bool                 `json:"multimodal"`
	ContextTokens int                  `json:"context_tokens"`
}

// remoteModelRegistry is the GET /v1/models/registry payload. Models
// may arrive as a list ("models"/"entries") or a map keyed by model
// ID ("registry"); UnmarshalJSON normalizes all three views.
type remoteModelRegistry struct {
	ActiveProvider string                              `json:"active_provider"`
	ActiveModel    string                              `json:"active_model"`
	Models         []remoteModelRegistryEntry          `json:"models"`
	Entries        []remoteModelRegistryEntry          `json:"entries,omitempty"`
	Registry       map[string]remoteModelRegistryEntry `json:"registry,omitempty"`
}

func decodeRegistryEntries(raw json.RawMessage) ([]remoteModelRegistryEntry, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	var list []remoteModelRegistryEntry
	if err := json.Unmarshal(raw, &list); err == nil {
		return list, true
	}
	var byModel map[string]remoteModelRegistryEntry
	if err := json.Unmarshal(raw, &byModel); err == nil {
		out := make([]remoteModelRegistryEntry, 0, len(byModel))
		for model, e := range byModel {
			if e.Model == "" {
				e.Model = model
			}
			out = append(out, e)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Model < out[j].Model })
		return out, true
	}
	return nil, false
}

func (reg *remoteModelRegistry) UnmarshalJSON(data []byte) error {
	// Bare list form.
	var bare []remoteModelRegistryEntry
	if err := json.Unmarshal(data, &bare); err == nil {
		reg.normalize(bare)
		return nil
	}
	var raw struct {
		ActiveProvider string          `json:"active_provider"`
		ActiveModel    string          `json:"active_model"`
		Models         json.RawMessage `json:"models"`
		Entries        json.RawMessage `json:"entries"`
		Registry       json.RawMessage `json:"registry"`
		// Single-entry flat form (POST echo): reasoning/multimodal/
		// context_tokens at the top level next to "model".
		Model         string               `json:"model"`
		Reasoning     config.ReasoningRule `json:"reasoning"`
		Multimodal    bool                 `json:"multimodal"`
		ContextTokens int                  `json:"context_tokens"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	reg.ActiveProvider = raw.ActiveProvider
	reg.ActiveModel = raw.ActiveModel
	for _, candidate := range []json.RawMessage{raw.Models, raw.Entries, raw.Registry} {
		if entries, ok := decodeRegistryEntries(candidate); ok && len(entries) > 0 {
			reg.normalize(entries)
			return nil
		}
	}
	if raw.Model != "" {
		reg.normalize([]remoteModelRegistryEntry{{
			Model:         raw.Model,
			Reasoning:     raw.Reasoning,
			Multimodal:    raw.Multimodal,
			ContextTokens: raw.ContextTokens,
		}})
		return nil
	}
	reg.normalize(nil)
	return nil
}

func (reg *remoteModelRegistry) normalize(models []remoteModelRegistryEntry) {
	if models == nil {
		models = []remoteModelRegistryEntry{}
	}
	reg.Models = models
	reg.Entries = models
	reg.Registry = make(map[string]remoteModelRegistryEntry, len(models))
	for _, e := range models {
		reg.Registry[e.Model] = e
	}
}

func (r *remoteAPI) getModelRegistry(ctx context.Context) (*remoteModelRegistry, error) {
	var out remoteModelRegistry
	if err := r.doJSON(ctx, http.MethodGet, "/v1/models/registry", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (r *remoteAPI) postModelRegistry(ctx context.Context, entries []remoteModelRegistryEntry) (*remoteModelRegistry, error) {
	if entries == nil {
		entries = []remoteModelRegistryEntry{}
	}
	var out remoteModelRegistry
	if err := r.doJSON(ctx, http.MethodPost, "/v1/models/registry", map[string]any{"models": entries}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (r *remoteAPI) targetsAndTools(ctx context.Context) ([]remoteTargetInfo, []remoteToolInfo, error) {
	var tout struct {
		Targets []remoteTargetInfo `json:"targets"`
	}
	if err := r.doJSON(ctx, http.MethodGet, "/v1/targets", nil, &tout); err != nil {
		return nil, nil, err
	}
	var toolOut struct {
		Tools []remoteToolInfo `json:"tools"`
	}
	if err := r.doJSON(ctx, http.MethodGet, "/v1/tools", nil, &toolOut); err != nil {
		return nil, nil, err
	}
	return tout.Targets, toolOut.Tools, nil
}
