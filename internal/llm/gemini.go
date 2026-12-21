package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"saki/internal/netx"
)

func init() {
	RegisterProvider("gemini", func(apiKey, baseURL string) Provider {
		return NewGeminiProvider(apiKey, baseURL)
	})
}

// GeminiProvider implements Provider for the Google Gemini REST API.
type GeminiProvider struct {
	apiKey  string
	baseURL string
	client  *http.Client
}

// NewGeminiProvider creates a Google Gemini provider.
func NewGeminiProvider(apiKey, baseURL string) *GeminiProvider {
	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com/v1beta"
	}
	return &GeminiProvider{
		apiKey:  apiKey,
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  netx.Client(120 * time.Second),
	}
}

func (p *GeminiProvider) Name() string { return "gemini" }

func (p *GeminiProvider) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	type gemPart struct {
		Text             string `json:"text,omitempty"`
		ThoughtSignature string `json:"thoughtSignature,omitempty"`
		FunctionCall     *struct {
			Name string          `json:"name"`
			Args json.RawMessage `json:"args"`
		} `json:"functionCall,omitempty"`
		FunctionResponse *struct {
			Name     string         `json:"name"`
			Response map[string]any `json:"response"`
		} `json:"functionResponse,omitempty"`
	}
	type gemContent struct {
		Role  string    `json:"role"`
		Parts []gemPart `json:"parts"`
	}

	var sysInstruction *gemContent
	var contents []gemContent
	for _, m := range req.Messages {
		if m.Role == RoleSystem {
			sysInstruction = &gemContent{Parts: []gemPart{{Text: m.Content}}}
			continue
		}
		if m.Role == RoleTool {
			contents = append(contents, gemContent{
				Role: "user",
				Parts: []gemPart{{
					FunctionResponse: &struct {
						Name     string         `json:"name"`
						Response map[string]any `json:"response"`
					}{
						Name:     m.Name,
						Response: map[string]any{"result": m.Content},
					},
				}},
			})
			continue
		}
		role := "user"
		if m.Role == RoleAssistant {
			role = "model"
		}
		var parts []gemPart
		if m.Content != "" {
			parts = append(parts, gemPart{Text: m.Content})
		}
		for _, tc := range m.ToolCalls {
			parts = append(parts, gemPart{
				ThoughtSignature: tc.ThoughtSignature,
				FunctionCall: &struct {
					Name string          `json:"name"`
					Args json.RawMessage `json:"args"`
				}{
					Name: tc.Name,
					Args: tc.Arguments,
				},
			})
		}
		contents = append(contents, gemContent{Role: role, Parts: parts})
	}

	payload := map[string]any{
		"contents": contents,
	}
	if sysInstruction != nil {
		payload["systemInstruction"] = sysInstruction
	}
	if len(req.Tools) > 0 {
		decls := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			decls = append(decls, map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.Parameters,
			})
		}
		payload["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return ChatResponse{}, err
	}

	url := fmt.Sprintf("%s/models/%s:generateContent?key=%s", p.baseURL, req.Model, p.apiKey)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return ChatResponse{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return ChatResponse{}, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return ChatResponse{}, err
	}
	if resp.StatusCode >= 400 {
		return ChatResponse{}, fmt.Errorf("gemini API error (%d): %s", resp.StatusCode, string(respBytes))
	}

	var parsed struct {
		Candidates []struct {
			Content gemContent `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return ChatResponse{}, err
	}
	if len(parsed.Candidates) == 0 {
		return ChatResponse{}, fmt.Errorf("gemini API returned no candidates")
	}

	out := Message{Role: RoleAssistant}
	for i, part := range parsed.Candidates[0].Content.Parts {
		if part.Text != "" {
			out.Content += part.Text
		}
		if part.FunctionCall != nil {
			out.ToolCalls = append(out.ToolCalls, ToolCall{
				ID:               fmt.Sprintf("call_%d", i),
				Name:             part.FunctionCall.Name,
				Arguments:        part.FunctionCall.Args,
				ThoughtSignature: part.ThoughtSignature,
			})
		}
	}
	return ChatResponse{Message: out}, nil
}
