package llm

import (
	"context"
	"encoding/json"
	"fmt"
)

// Role represents a chat message role.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message represents a single turn in a conversation.
type Message struct {
	Role       Role       `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

// ToolCall represents a model-requested tool invocation.
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// ToolDef describes a tool exposed to the model.
type ToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// StreamEvent is emitted during streaming responses.
type StreamEvent struct {
	Type      string    `json:"type"` // "delta", "tool_call", "done", "error"
	Delta     string    `json:"delta,omitempty"`
	ToolCall  *ToolCall `json:"tool_call,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// ChatRequest is the input to Provider.Chat.
type ChatRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Tools    []ToolDef `json:"tools,omitempty"`
}

// ChatResponse is the output of Provider.Chat.
type ChatResponse struct {
	Message Message `json:"message"`
}

// Provider is the unified interface for LLM backends.
type Provider interface {
	Name() string
	Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
}

// NewProvider constructs a Provider for the given name.
func NewProvider(name, apiKey, baseURL string) (Provider, error) {
	switch name {
	case "openai", "":
		return NewOpenAIProvider(apiKey, baseURL), nil
	case "anthropic":
		return NewAnthropicProvider(apiKey, baseURL), nil
	case "gemini":
		return NewGeminiProvider(apiKey, baseURL), nil
	default:
		return nil, fmt.Errorf("unknown provider: %s", name)
	}
}
