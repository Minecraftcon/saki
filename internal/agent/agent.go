package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"saki/internal/llm"
	"saki/internal/target"
)

// Event represents a real-time agent lifecycle event for UIs (TUI, SSE, WS).
type Event struct {
	Type       string        `json:"type"` // "assistant", "tool_batch", "tool_call", "tool_result", "error", "done"
	Content    string        `json:"content,omitempty"`
	BatchSize  int           `json:"batch_size,omitempty"`
	ToolCall   *llm.ToolCall `json:"tool_call,omitempty"`
	ToolName   string        `json:"tool_name,omitempty"`
	ToolResult string        `json:"tool_result,omitempty"`
	Error      string        `json:"error,omitempty"`
}

// Session stores conversation history for a single client/thread.
type Session struct {
	ID         string        `json:"id"`
	Name       string        `json:"name,omitempty"`
	Mode       Mode          `json:"mode,omitempty"`
	Goal       string        `json:"goal,omitempty"`
	TargetDir  string        `json:"target_dir,omitempty"`
	Provider   string        `json:"provider,omitempty"`
	Model      string        `json:"model,omitempty"`
	Dir        string        `json:"-"`
	ScratchDir string        `json:"-"`
	CreatedAt  time.Time     `json:"created_at"`
	UpdatedAt  time.Time     `json:"updated_at"`
	Messages   []llm.Message `json:"messages"`
	mu         sync.Mutex
}

// Agent orchestrates LLM calls and target tool execution.
type Agent struct {
	provider     llm.Provider
	registry     *target.Registry
	model        string
	maxTurns     int
	systemPrompt string
	store        *SessionStore

	mu       sync.RWMutex
	sessions map[string]*Session
}

// New creates a new Agent instance. maxTurns <= 0 means infinite turns.
func New(provider llm.Provider, registry *target.Registry, model, systemPrompt string, maxTurns int) *Agent {
	return &Agent{
		provider:     provider,
		registry:     registry,
		model:        model,
		maxTurns:     maxTurns,
		systemPrompt: systemPrompt,
		sessions:     make(map[string]*Session),
	}
}

// SetStore attaches a persistent SessionStore to the agent.
func (a *Agent) SetStore(store *SessionStore) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.store = store
}

// SetProvider hot-swaps the active LLM provider and model.
func (a *Agent) SetProvider(p llm.Provider, model string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.provider = p
	if model != "" {
		a.model = model
	}
}

// SetModel hot-swaps the active model.
func (a *Agent) SetModel(model string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.model = model
}

// SetMaxTurns updates the maximum turns per run (<= 0 means infinite).
func (a *Agent) SetMaxTurns(n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.maxTurns = n
}

// Store returns the attached persistent SessionStore, if any.
func (a *Agent) Store() *SessionStore {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.store
}

// ProviderName returns the active provider name.
func (a *Agent) ProviderName() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.provider.Name()
}

// Model returns the active model name.
func (a *Agent) Model() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.model
}

// LoadSession registers an existing session in memory.
func (a *Agent) LoadSession(s *Session) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sessions[s.ID] = s
}

// GetOrCreateSession returns an existing session or creates a new one.
func (a *Agent) GetOrCreateSession(id string) *Session {
	if id == "" {
		id = fmt.Sprintf("sess_%d", time.Now().UnixNano())
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if s, ok := a.sessions[id]; ok {
		return s
	}
	now := time.Now()
	s := &Session{
		ID:        id,
		CreatedAt: now,
		UpdatedAt: now,
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: a.systemPrompt},
		},
	}
	a.sessions[id] = s
	return s
}

// ListSessions returns all active session IDs.
func (a *Agent) ListSessions() []*Session {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]*Session, 0, len(a.sessions))
	for _, s := range a.sessions {
		out = append(out, s)
	}
	return out
}

// Registry exposes the attached target registry.
func (a *Agent) Registry() *target.Registry {
	return a.registry
}

// Run executes the agent loop for a user message, streaming events to onEvent.
func (a *Agent) Run(ctx context.Context, sessionID, userInput string, onEvent func(Event)) (string, error) {
	sess := a.GetOrCreateSession(sessionID)
	sess.mu.Lock()
	defer sess.mu.Unlock()

	sess.Messages = append(sess.Messages, llm.Message{
		Role:    llm.RoleUser,
		Content: userInput,
	})
	mode := ModeInspect
	sess.Mode = mode
	sess.Goal = ""
	sess.UpdatedAt = time.Now()
	if onEvent != nil {
		onEvent(Event{Type: "mode", Content: string(mode)})
	}

	allTools := a.registry.Tools()
	var finalContent string

	a.mu.RLock()
	prov := a.provider
	model := a.model
	store := a.store
	a.mu.RUnlock()

	sess.Provider = prov.Name()
	sess.Model = model
	if store != nil {
		sess.TargetDir = store.targetDir
		if _, err := store.ensureDir(sess); err == nil && sess.ScratchDir != "" {
			ctx = target.WithScratchDir(ctx, sess.ScratchDir)
		}
		_ = store.Save(sess)
	}

	for turn := 0; a.maxTurns <= 0 || turn < a.maxTurns; turn++ {
		var resp llm.ChatResponse
		var err error
		req := llm.ChatRequest{
			Model:    model,
			Messages: sess.Messages,
			Tools:    buildTools(mode, allTools, sess.Name == ""),
		}
		backoffs := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second}
		for attempt := 0; attempt <= len(backoffs); attempt++ {
			if sp, ok := prov.(llm.StreamingProvider); ok && onEvent != nil {
				resp, err = sp.ChatStream(ctx, req, func(delta string) {
					onEvent(Event{Type: "assistant_delta", Content: delta})
				})
			} else {
				resp, err = prov.Chat(ctx, req)
			}
			if err == nil || ctx.Err() != nil || attempt == len(backoffs) || !isRetryable(err) {
				break
			}
			wait := backoffs[attempt]
			if onEvent != nil {
				onEvent(Event{
					Type:    "retry",
					Content: fmt.Sprintf("Retrying %d/%d in %s", attempt+1, len(backoffs), wait),
					Error:   err.Error(),
				})
			}
			select {
			case <-ctx.Done():
				err = ctx.Err()
				break
			case <-time.After(wait):
			}
		}
		if err != nil {
			sess.UpdatedAt = time.Now()
			_ = store.Save(sess)
			if onEvent != nil {
				onEvent(Event{Type: "error", Error: err.Error()})
			}
			return "", err
		}

		msg := resp.Message
		if msg.Role == "" {
			msg.Role = llm.RoleAssistant
		}
		sess.Messages = append(sess.Messages, msg)

		if msg.Content != "" {
			finalContent = msg.Content
			if onEvent != nil {
				onEvent(Event{Type: "assistant", Content: msg.Content})
			}
		}

		if len(msg.ToolCalls) == 0 {
			if sess.Name == "" {
				sess.Name = fallbackSessionName(userInput)
			}
			sess.Mode = ModeDone
			sess.UpdatedAt = time.Now()
			_ = store.Save(sess)
			if onEvent != nil {
				onEvent(Event{Type: "mode", Content: string(ModeDone)})
				onEvent(Event{Type: "done", Content: finalContent})
			}
			return finalContent, nil
		}

		if onEvent != nil {
			batch := 0
			for i := range msg.ToolCalls {
				n := msg.ToolCalls[i].Name
				if n != "set_session_name" && n != "finish_response" && n != "enter_edit_mode" {
					batch++
				}
			}
			if batch > 0 {
				onEvent(Event{Type: "tool_batch", BatchSize: batch})
			}
		}

		for i := range msg.ToolCalls {
			tc := msg.ToolCalls[i]
			if onEvent != nil {
				onEvent(Event{Type: "tool_call", ToolCall: &tc, ToolName: tc.Name})
			}

			var result string
			if tc.Name == "finish_response" {
				var p struct {
					Text string `json:"text"`
				}
				if err := json.Unmarshal(tc.Arguments, &p); err == nil {
					finalContent = p.Text
				}
				if sess.Name == "" {
					sess.Name = fallbackSessionName(userInput)
				}
				sess.Messages = append(sess.Messages, llm.Message{
					Role:       llm.RoleTool,
					ToolCallID: tc.ID,
					Name:       tc.Name,
					Content:    "done",
				})
				if finalContent != "" {
					sess.Messages = append(sess.Messages, llm.Message{
						Role:    llm.RoleAssistant,
						Content: finalContent,
					})
				}
				sess.Mode = ModeDone
				sess.UpdatedAt = time.Now()
				_ = store.Save(sess)
				if onEvent != nil {
					if finalContent != "" {
						onEvent(Event{Type: "assistant", Content: finalContent})
					}
					onEvent(Event{Type: "mode", Content: string(ModeDone)})
					onEvent(Event{Type: "done", Content: finalContent})
				}
				return finalContent, nil
			} else if tc.Name == "enter_edit_mode" {
				var p struct {
					Goal string `json:"goal"`
				}
				_ = json.Unmarshal(tc.Arguments, &p)
				mode = ModeEdit
				sess.Mode = mode
				sess.Goal = strings.TrimSpace(p.Goal)
				result = "entered edit mode"
				if onEvent != nil {
					onEvent(Event{Type: "mode", Content: string(mode), ToolResult: sess.Goal})
				}
			} else if tc.Name == "set_session_name" {
				var p struct {
					SessionName string `json:"session_name"`
				}
				if err := json.Unmarshal(tc.Arguments, &p); err == nil && strings.TrimSpace(p.SessionName) != "" {
					sess.Name = strings.TrimSpace(p.SessionName)
					result = "session_name set to: " + sess.Name
				} else {
					result = "invalid session_name"
				}
			} else if mode == ModeInspect && !isReadOnlyTool(tc.Name) {
				result = fmt.Sprintf("error: %s is locked in inspect mode; call enter_edit_mode(goal) first", tc.Name)
			} else {
				var execErr error
				result, execErr = a.registry.Execute(ctx, tc.Name, tc.Arguments)
				if execErr != nil {
					result = "error: " + execErr.Error()
				}
			}

			if onEvent != nil {
				onEvent(Event{Type: "tool_result", ToolName: tc.Name, ToolResult: result})
			}

			sess.Messages = append(sess.Messages, llm.Message{
				Role:       llm.RoleTool,
				ToolCallID: tc.ID,
				Name:       tc.Name,
				Content:    result,
			})
			sess.UpdatedAt = time.Now()
			_ = store.Save(sess)
		}
	}

	err := fmt.Errorf("exceeded max turns (%d)", a.maxTurns)
	sess.UpdatedAt = time.Now()
	_ = store.Save(sess)
	if onEvent != nil {
		onEvent(Event{Type: "error", Error: err.Error()})
	}
	return finalContent, err
}

func isRetryable(err error) bool {
	s := err.Error()
	for _, code := range []string{"(400)", "(401)", "(403)", "(404)", "status code: 400", "status code: 401", "status code: 403", "status code: 404"} {
		if strings.Contains(s, code) {
			return false
		}
	}
	return true
}

func fallbackSessionName(input string) string {
	s := strings.Join(strings.Fields(input), " ")
	if len(s) > 36 {
		return s[:36] + "..."
	}
	if s == "" {
		return "Untitled session"
	}
	return s
}
