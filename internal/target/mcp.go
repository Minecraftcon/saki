package target

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"

	"saki/internal/llm"
)

// MCPTarget connects to a Model Context Protocol (MCP) server over stdio.
type MCPTarget struct {
	name      string
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	reader    *bufio.Reader
	mu        sync.Mutex
	closeOnce sync.Once
	nextID    atomic.Int64
	tools     []llm.ToolDef
}

// NewMCPTarget spawns an MCP stdio server, initializes it, and discovers its tools.
func NewMCPTarget(ctx context.Context, name, command string, args ...string) (*MCPTarget, error) {
	cmd := exec.CommandContext(ctx, command, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	m := &MCPTarget{
		name:   name,
		cmd:    cmd,
		stdin:  stdin,
		reader: bufio.NewReader(stdout),
	}

	if err := m.initialize(); err != nil {
		_ = cmd.Process.Kill()
		return nil, err
	}
	if err := m.refreshTools(); err != nil {
		_ = cmd.Process.Kill()
		return nil, err
	}
	return m, nil
}

func (m *MCPTarget) Name() string         { return m.name }
func (m *MCPTarget) Kind() string         { return "mcp" }
func (m *MCPTarget) Tools() []llm.ToolDef { return m.tools }

// Close terminates the spawned MCP stdio subprocess. It must not take
// mu: an in-flight call holds mu while blocked reading a reply, so
// locking here would deadlock shutdown (e.g. Ctrl+C exit) until the
// server answers. Killing the process EOFs that read instead.
func (m *MCPTarget) Close() error {
	var err error
	m.closeOnce.Do(func() {
		if m.stdin != nil {
			_ = m.stdin.Close()
		}
		if m.cmd != nil && m.cmd.Process != nil {
			err = m.cmd.Process.Kill()
		}
	})
	return err
}

func (m *MCPTarget) call(method string, params any) (json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	id := m.nextID.Add(1)
	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}
	b, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if _, err := fmt.Fprintf(m.stdin, "%s\n", b); err != nil {
		return nil, err
	}

	line, err := m.reader.ReadBytes('\n')
	if err != nil {
		return nil, err
	}
	var resp struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, err
	}
	if resp.Error != nil {
		return nil, fmt.Errorf("mcp error (%d): %s", resp.Error.Code, resp.Error.Message)
	}
	return resp.Result, nil
}

func (m *MCPTarget) initialize() error {
	_, err := m.call("initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "saki", "version": "0.1.0"},
	})
	return err
}

func (m *MCPTarget) refreshTools() error {
	res, err := m.call("tools/list", map[string]any{})
	if err != nil {
		return err
	}
	var parsed struct {
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(res, &parsed); err != nil {
		return err
	}
	m.tools = make([]llm.ToolDef, 0, len(parsed.Tools))
	for _, t := range parsed.Tools {
		m.tools = append(m.tools, llm.ToolDef{
			Name:        t.Name,
			Description: t.Description,
			Parameters:  t.InputSchema,
		})
	}
	return nil
}

func (m *MCPTarget) Execute(_ context.Context, toolName string, args json.RawMessage) (string, error) {
	var parsedArgs any
	if len(args) > 0 {
		_ = json.Unmarshal(args, &parsedArgs)
	}
	res, err := m.call("tools/call", map[string]any{
		"name":      toolName,
		"arguments": parsedArgs,
	})
	if err != nil {
		return "", err
	}
	return string(res), nil
}
