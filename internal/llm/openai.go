package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"saki/internal/netx"
)

func init() {
	RegisterProvider("openai", func(apiKey, baseURL string) Provider {
		return NewOpenAIProvider(apiKey, baseURL)
	})
}

// OpenAIProvider implements Provider and StreamingProvider for
// OpenAI-compatible Chat Completions APIs — including endpoints like
// Gemini's OpenAI compatibility layer, which attaches
// extra_content.google.thought_signature to tool calls. The wire types
// below are hand-rolled (instead of a generic OpenAI client) precisely
// so that field is preserved: Gemini 3.x rejects follow-up requests
// that don't echo it back ("missing thought signature").
type OpenAIProvider struct {
	apiKey  string
	baseURL string
	client  *http.Client
}

// NewOpenAIProvider creates an OpenAI-compatible provider.
func NewOpenAIProvider(apiKey, baseURL string) *OpenAIProvider {
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	client := netx.Client(0)
	// Long-context prefill (60k-256k tokens) can take >60s before the
	// provider emits HTTP headers or the first SSE chunk; extend
	// ResponseHeaderTimeout so netx's 60s default doesn't abort runs.
	if tr, ok := client.Transport.(*http.Transport); ok {
		cloned := tr.Clone()
		cloned.ResponseHeaderTimeout = 5 * time.Minute
		client.Transport = cloned
	}
	return &OpenAIProvider{
		apiKey:  apiKey,
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  client,
	}
}

func (p *OpenAIProvider) Name() string { return "openai" }

// ---- wire types ----

type oaExtraContent struct {
	Google *struct {
		ThoughtSignature string `json:"thought_signature,omitempty"`
	} `json:"google,omitempty"`
}

type oaFunctionCall struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

type oaToolCall struct {
	Index        *int            `json:"index,omitempty"`
	ID           string          `json:"id,omitempty"`
	Type         string          `json:"type,omitempty"`
	Function     oaFunctionCall  `json:"function"`
	ExtraContent *oaExtraContent `json:"extra_content,omitempty"`
}

func (tc oaToolCall) thoughtSignature() string {
	if tc.ExtraContent != nil && tc.ExtraContent.Google != nil {
		return tc.ExtraContent.Google.ThoughtSignature
	}
	return ""
}

// oaMessage is used for responses (plain-text content).
type oaMessage struct {
	Role             string       `json:"role"`
	Content          string       `json:"content,omitempty"`
	ReasoningContent string       `json:"reasoning_content,omitempty"`
	ToolCalls        []oaToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string       `json:"tool_call_id,omitempty"`
	Name             string       `json:"name,omitempty"`
}

// oaRequestMessage is used for requests, where Content may be a
// string or a multimodal parts array (text + image_url).
type oaRequestMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content,omitempty"`
	ToolCalls  []oaToolCall    `json:"tool_calls,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	Name       string          `json:"name,omitempty"`
	// Images, when present, are carried as Content parts instead of
	// the plain Content string in the request built below.
	MultiContent []oaContentPart `json:"-"`
}

type oaContentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL *struct {
		URL string `json:"url"`
	} `json:"image_url,omitempty"`
}

type oaTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

type oaRequest struct {
	Model           string             `json:"model"`
	Messages        []oaRequestMessage `json:"messages"`
	Tools           []oaTool           `json:"tools,omitempty"`
	Stream          bool               `json:"stream,omitempty"`
	ReasoningEffort string             `json:"reasoning_effort,omitempty"`
}

type oaError struct {
	Message string `json:"message"`
	Type    string `json:"type,omitempty"`
	Code    any    `json:"code,omitempty"`
}

type oaResponse struct {
	Error   *oaError `json:"error,omitempty"`
	Choices []struct {
		Message      oaMessage `json:"message"`
		FinishReason string    `json:"finish_reason,omitempty"`
	} `json:"choices"`
}

type oaChunk struct {
	Error   *oaError `json:"error,omitempty"`
	Choices []struct {
		Delta        oaMessage `json:"delta"`
		FinishReason string    `json:"finish_reason,omitempty"`
	} `json:"choices"`
}

// ---- conversion ----

func toWireToolCall(tc ToolCall) oaToolCall {
	out := oaToolCall{
		ID:   tc.ID,
		Type: "function",
		Function: oaFunctionCall{
			Name:      tc.Name,
			Arguments: string(tc.Arguments),
		},
	}
	if tc.ThoughtSignature != "" {
		out.ExtraContent = &oaExtraContent{}
		out.ExtraContent.Google = &struct {
			ThoughtSignature string `json:"thought_signature,omitempty"`
		}{ThoughtSignature: tc.ThoughtSignature}
	}
	return out
}

func fromWireToolCall(tc oaToolCall) ToolCall {
	return ToolCall{
		ID:               tc.ID,
		Name:             tc.Function.Name,
		Arguments:        json.RawMessage(tc.Function.Arguments),
		ThoughtSignature: tc.thoughtSignature(),
	}
}

func (p *OpenAIProvider) buildRequest(req ChatRequest, stream bool) oaRequest {
	msgs := make([]oaRequestMessage, 0, len(req.Messages))
	for _, m := range req.Messages {
		content := m.Content
		if content == "" && m.Role == RoleTool {
			content = "(empty)"
		}
		om := oaRequestMessage{
			Role:       string(m.Role),
			ToolCallID: m.ToolCallID,
			Name:       m.Name,
		}
		if len(m.Images) > 0 {
			if content != "" {
				om.MultiContent = append(om.MultiContent, oaContentPart{
					Type: "text",
					Text: content,
				})
			}
			for _, img := range m.Images {
				mime := img.MIMEType
				if mime == "" {
					mime = "image/png"
				}
				part := oaContentPart{Type: "image_url"}
				part.ImageURL = &struct {
					URL string `json:"url"`
				}{URL: "data:" + mime + ";base64," + img.Data}
				om.MultiContent = append(om.MultiContent, part)
			}
			om.Content, _ = json.Marshal(om.MultiContent)
		} else {
			om.Content, _ = json.Marshal(content)
		}
		for _, tc := range m.ToolCalls {
			om.ToolCalls = append(om.ToolCalls, toWireToolCall(tc))
		}
		msgs = append(msgs, om)
	}

	tools := make([]oaTool, 0, len(req.Tools))
	for _, t := range req.Tools {
		tool := oaTool{Type: "function"}
		tool.Function.Name = t.Name
		tool.Function.Description = t.Description
		tool.Function.Parameters = t.Parameters
		tools = append(tools, tool)
	}

	return oaRequest{
		Model:           req.Model,
		Messages:        msgs,
		Tools:           tools,
		Stream:          stream,
		ReasoningEffort: req.ReasoningEffort,
	}
}

func (p *OpenAIProvider) doChat(ctx context.Context, req ChatRequest, stream bool) (*http.Response, error) {
	body, err := json.Marshal(p.buildRequest(req, stream))
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return nil, fmt.Errorf("error, status code: %d, body: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	return resp, nil
}

func (p *OpenAIProvider) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	resp, err := p.doChat(ctx, req, false)
	if err != nil {
		return ChatResponse{}, err
	}
	defer resp.Body.Close()

	var parsed oaResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return ChatResponse{}, err
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return ChatResponse{}, fmt.Errorf("provider error: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return ChatResponse{}, errors.New("openai API returned no choices")
	}
	raw := parsed.Choices[0].Message
	out := Message{
		Role:      Role(raw.Role),
		Content:   raw.Content,
		Reasoning: raw.ReasoningContent,
	}
	for _, tc := range raw.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, fromWireToolCall(tc))
	}
	return ChatResponse{Message: out}, nil
}

// mergeSignature folds a streamed thought_signature fragment into the
// accumulator. Signatures arrive atomically with a tool-call delta
// (and may repeat), so keep the first complete value; only replace it
// when a later value strictly extends it.
func mergeSignature(current, next string) string {
	if next == "" || next == current {
		return current
	}
	if current == "" || strings.HasPrefix(next, current) {
		return next
	}
	return current
}

func (p *OpenAIProvider) ChatStream(ctx context.Context, req ChatRequest, onDelta func(string)) (ChatResponse, error) {
	return p.ChatStreamReasoning(ctx, req, onDelta, nil)
}

func (p *OpenAIProvider) ChatStreamReasoning(ctx context.Context, req ChatRequest, onDelta func(string), onReasoning func(string)) (ChatResponse, error) {
	resp, err := p.doChat(ctx, req, true)
	if err != nil {
		return ChatResponse{}, err
	}
	defer resp.Body.Close()

	out := Message{Role: RoleAssistant}
	type tcAcc struct {
		id        string
		name      strings.Builder
		args      strings.Builder
		signature string
	}
	acc := map[int]*tcAcc{}
	maxIdx := -1
	finishReason := ""
	sawDone := false

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64<<10), 10<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			sawDone = true
			continue
		}
		var chunk oaChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			return ChatResponse{}, fmt.Errorf("provider stream error: %s", chunk.Error.Message)
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		if chunk.Choices[0].FinishReason != "" {
			finishReason = chunk.Choices[0].FinishReason
		}
		d := chunk.Choices[0].Delta
		if d.ReasoningContent != "" {
			out.Reasoning += d.ReasoningContent
			if onReasoning != nil {
				onReasoning(d.ReasoningContent)
			}
		}
		if d.Content != "" {
			out.Content += d.Content
			if onDelta != nil {
				onDelta(d.Content)
			}
		}
		for _, tc := range d.ToolCalls {
			idx := 0
			if tc.Index != nil {
				idx = *tc.Index
			}
			if idx > maxIdx {
				maxIdx = idx
			}
			a, ok := acc[idx]
			if !ok {
				a = &tcAcc{}
				acc[idx] = a
			}
			if tc.ID != "" {
				a.id = tc.ID
			}
			a.name.WriteString(tc.Function.Name)
			a.args.WriteString(tc.Function.Arguments)
			a.signature = mergeSignature(a.signature, tc.thoughtSignature())
		}
	}
	if err := scanner.Err(); err != nil {
		return ChatResponse{}, err
	}

	for i := 0; i <= maxIdx; i++ {
		if a, ok := acc[i]; ok {
			out.ToolCalls = append(out.ToolCalls, ToolCall{
				ID:               a.id,
				Name:             a.name.String(),
				Arguments:        json.RawMessage(a.args.String()),
				ThoughtSignature: a.signature,
			})
		}
	}
	if out.Content == "" && out.Reasoning == "" && len(out.ToolCalls) == 0 {
		return ChatResponse{}, fmt.Errorf("empty completion from provider (saw_done=%t, finish_reason=%q)", sawDone, finishReason)
	}
	if finishReason == "length" && out.Content == "" && len(out.ToolCalls) == 0 {
		return ChatResponse{}, fmt.Errorf("provider output truncated at token limit before emitting content or tool calls (finish_reason=length)")
	}
	return ChatResponse{Message: out}, nil
}
