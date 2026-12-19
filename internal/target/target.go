package target

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"saki/internal/llm"
)

// Target represents anything saki can point to (local workspace, MCP server, HTTP endpoint).
type Target interface {
	Name() string
	Kind() string
	Tools() []llm.ToolDef
	Execute(ctx context.Context, toolName string, args json.RawMessage) (string, error)
}

// Registry manages attached targets and routes tool calls to the owning target.
type Registry struct {
	mu      sync.RWMutex
	targets []Target
	routes  map[string]Target
}

// NewRegistry creates an empty target registry.
func NewRegistry() *Registry {
	return &Registry{
		routes: make(map[string]Target),
	}
}

// Register adds a target and indexes its tools.
func (r *Registry) Register(t Target) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.targets = append(r.targets, t)
	for _, tool := range t.Tools() {
		r.routes[tool.Name] = t
	}
}

// Targets returns all registered targets.
func (r *Registry) Targets() []Target {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Target, len(r.targets))
	copy(out, r.targets)
	return out
}

// Tools returns all tool definitions across all registered targets.
func (r *Registry) Tools() []llm.ToolDef {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []llm.ToolDef
	for _, t := range r.targets {
		out = append(out, t.Tools()...)
	}
	return out
}

// Execute dispatches a tool call to the target that owns it.
func (r *Registry) Execute(ctx context.Context, toolName string, args json.RawMessage) (string, error) {
	r.mu.RLock()
	t, ok := r.routes[toolName]
	r.mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("unknown tool: %s", toolName)
	}
	return t.Execute(ctx, toolName, args)
}

// Close closes any registered targets that implement io.Closer (e.g. MCPTarget).
func (r *Registry) Close() {
	r.mu.RLock()
	targets := make([]Target, len(r.targets))
	copy(targets, r.targets)
	r.mu.RUnlock()
	for _, t := range targets {
		if c, ok := t.(interface{ Close() error }); ok {
			_ = c.Close()
		}
	}
}
