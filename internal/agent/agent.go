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
	Type       string        `json:"type"` // "assistant", "tool_call", "tool_result", "error", "done"
	Content    string        `json:"content,omitempty"`
	ToolCall   *llm.ToolCall `json:"tool_call,omitempty"`
	ToolName   string        `json:"tool_name,omitempty"`
	ToolResult string        `json:"tool_result,omitempty"`
	Error      string        `json:"error,omitempty"`
}

// Session stores conversation history for a single client/thread.
type Session struct {
	ID         string        `json:"id"`
	Name       string        `json:"name,omitempty"`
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

// New creates a new Agent instance.
func New(provider llm.Provider, registry *target.Registry, model, systemPrompt string, maxTurns int) *Agent {
	if maxTurns <= 0 {
		maxTurns = 20
	}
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
	sess.UpdatedAt = time.Now()

	tools := a.registry.Tools()
	tools = append(tools, llm.ToolDef{
		Name:        "finish_response",
		Description: "Send the final response to the user and stop the agent loop.",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`),
	})
	if sess.Name == "" {
		tools = append(tools, llm.ToolDef{
			Name:        "set_session_name",
			Description: "Set a short 2-5 word title for this session based on the user's first message.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"session_name":{"type":"string"}},"required":["session_name"]}`),
		})
	}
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
	}

	for turn := 0; turn < a.maxTurns; turn++ {
		resp, err := prov.Chat(ctx, llm.ChatRequest{
			Model:    model,
			Messages: sess.Messages,
			Tools:    tools,
		})
		if err != nil {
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
			sess.UpdatedAt = time.Now()
			_ = store.Save(sess)
			if onEvent != nil {
				onEvent(Event{Type: "done", Content: finalContent})
			}
			return finalContent, nil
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
				sess.UpdatedAt = time.Now()
				_ = store.Save(sess)
				if onEvent != nil {
					if finalContent != "" {
						onEvent(Event{Type: "assistant", Content: finalContent})
					}
					onEvent(Event{Type: "done", Content: finalContent})
				}
				return finalContent, nil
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
		}
	}

	err := fmt.Errorf("exceeded max turns (%d)", a.maxTurns)
	if onEvent != nil {
		onEvent(Event{Type: "error", Error: err.Error()})
	}
	return finalContent, err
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
