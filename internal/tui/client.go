package tui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"saki/internal/agent"
	"saki/internal/llm"
	"saki/internal/netx"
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
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 400 {
		return fmt.Errorf("server: HTTP %d creating provider", resp.StatusCode)
	}
	return nil
}

// ---- remoteAPI: full daemon client used in --server mode ----

type remoteAPI struct {
	base   string
	client *http.Client // no overall timeout: chat streams can be long; ctx governs
}

func newRemoteAPI(serverURL string) *remoteAPI {
	return &remoteAPI{
		base:   strings.TrimRight(serverURL, "/"),
		client: &http.Client{Transport: netx.Transport()},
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
		}
		if onEvent != nil {
			onEvent(ev)
		}
	}
	if err := scanner.Err(); err != nil {
		return reply, err
	}
	return reply, nil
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
