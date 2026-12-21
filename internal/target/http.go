package target

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"saki/internal/llm"
	"saki/internal/netx"
)

// HTTPTarget allows saki to call custom HTTP/REST endpoints & webhooks.
type HTTPTarget struct {
	name    string
	baseURL string
	client  *http.Client
}

// NewHTTPTarget creates an HTTPTarget for a base URL (or empty for arbitrary URLs).
func NewHTTPTarget(name, baseURL string) *HTTPTarget {
	return &HTTPTarget{
		name:    name,
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  netx.Client(30 * time.Second),
	}
}

func (h *HTTPTarget) Name() string { return h.name }
func (h *HTTPTarget) Kind() string { return "http" }

func (h *HTTPTarget) Tools() []llm.ToolDef {
	return []llm.ToolDef{
		{
			Name:        "http_request",
			Description: "Send an HTTP/REST request or webhook call and return the status and response body.",
			Parameters: json.RawMessage(`{
				"type":"object",
				"properties":{
					"method":{"type":"string","description":"HTTP method (GET, POST, PUT, DELETE, PATCH)"},
					"url":{"type":"string","description":"Full URL or path relative to configured base URL"},
					"headers":{"type":"object","additionalProperties":{"type":"string"}},
					"body":{"type":"string","description":"Optional request body"}
				},
				"required":["method","url"]
			}`),
		},
	}
}

func (h *HTTPTarget) Execute(ctx context.Context, toolName string, args json.RawMessage) (string, error) {
	if toolName != "http_request" {
		return "", fmt.Errorf("unknown http tool: %s", toolName)
	}
	var p struct {
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", err
	}

	targetURL := p.URL
	if h.baseURL != "" && !strings.HasPrefix(targetURL, "http://") && !strings.HasPrefix(targetURL, "https://") {
		targetURL = h.baseURL + "/" + strings.TrimLeft(targetURL, "/")
	}

	var bodyReader io.Reader
	if p.Body != "" {
		bodyReader = bytes.NewBufferString(p.Body)
	}

	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(p.Method), targetURL, bodyReader)
	if err != nil {
		return "", err
	}
	for k, v := range p.Headers {
		req.Header.Set(k, v)
	}

	resp, err := h.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("HTTP %d\n%s", resp.StatusCode, string(respBytes)), nil
}
