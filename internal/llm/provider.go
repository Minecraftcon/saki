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

// ImagePart holds a base64-encoded image attached to a chat message.
type ImagePart struct {
	MIMEType string `json:"mime_type"`
	Data     string `json:"data"`
	Name     string `json:"name,omitempty"`
}

// Message represents a single turn in a conversation.
type Message struct {
	Role       Role        `json:"role"`
	Content    string      `json:"content,omitempty"`
	Reasoning  string      `json:"reasoning,omitempty"`
	Images     []ImagePart `json:"images,omitempty"`
	ToolCalls  []ToolCall  `json:"tool_calls,omitempty"`
	ToolCallID string      `json:"tool_call_id,omitempty"`
	Name       string      `json:"name,omitempty"`
}

// ToolCall represents a model-requested tool invocation.
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	// ThoughtSignature is the opaque, encrypted thought signature some
	// providers (Gemini 3.x, OpenAI-compatible endpoint:
	// extra_content.google.thought_signature; native API:
	// part.thoughtSignature) attach to tool calls. It must be preserved
	// and echoed back verbatim in subsequent turns or the provider
	// rejects the request ("missing thought signature").
	ThoughtSignature string `json:"thought_signature,omitempty"`
}

// ToolDef describes a tool exposed to the model.
type ToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// StreamEvent is emitted during streaming responses.
type StreamEvent struct {
	Type     string    `json:"type"` // "delta", "tool_call", "done", "error"
	Delta    string    `json:"delta,omitempty"`
	ToolCall *ToolCall `json:"tool_call,omitempty"`
	Error    string    `json:"error,omitempty"`
}

// ChatRequest is the input to Provider.Chat.
type ChatRequest struct {
	Model           string    `json:"model"`
	Messages        []Message `json:"messages"`
	Tools           []ToolDef `json:"tools,omitempty"`
	ReasoningEffort string    `json:"reasoning_effort,omitempty"`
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

// StreamingProvider is an optional interface for providers that support text delta streaming.
type StreamingProvider interface {
	ChatStream(ctx context.Context, req ChatRequest, onDelta func(string)) (ChatResponse, error)
}

// ReasoningStreamProvider is an optional interface for providers that stream
// reasoning/thinking deltas separately from assistant content deltas.
type ReasoningStreamProvider interface {
	ChatStreamReasoning(ctx context.Context, req ChatRequest, onDelta func(string), onReasoning func(string)) (ChatResponse, error)
}

// ProviderFactory constructs a Provider given an API key and optional base URL.
type ProviderFactory func(apiKey, baseURL string) Provider

var providerRegistry = map[string]ProviderFactory{}

// RegisterProvider registers a named LLM provider module.
func RegisterProvider(name string, factory ProviderFactory) {
	providerRegistry[name] = factory
}

// NewProvider constructs a Provider for the given name.
func NewProvider(name, apiKey, baseURL string) (Provider, error) {
	if name == "" {
		name = "openai"
	}
	if factory, ok := providerRegistry[name]; ok {
		return factory(apiKey, baseURL), nil
	}
	return nil, fmt.Errorf("unknown provider: %s", name)
}
