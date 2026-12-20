package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	goopenai "github.com/sashabaranov/go-openai"
)

func init() {
	RegisterProvider("openai", func(apiKey, baseURL string) Provider {
		return NewOpenAIProvider(apiKey, baseURL)
	})
}

// OpenAIProvider implements Provider and StreamingProvider using go-openai.
type OpenAIProvider struct {
	client *goopenai.Client
}

// NewOpenAIProvider creates an OpenAI-compatible provider.
func NewOpenAIProvider(apiKey, baseURL string) *OpenAIProvider {
	cfg := goopenai.DefaultConfig(apiKey)
	if baseURL != "" {
		cfg.BaseURL = strings.TrimRight(baseURL, "/")
	}
	return &OpenAIProvider{
		client: goopenai.NewClientWithConfig(cfg),
	}
}

func (p *OpenAIProvider) Name() string { return "openai" }

func (p *OpenAIProvider) buildRequest(req ChatRequest, stream bool) goopenai.ChatCompletionRequest {
	msgs := make([]goopenai.ChatCompletionMessage, 0, len(req.Messages))
	for _, m := range req.Messages {
		content := m.Content
		if content == "" && m.Role == RoleTool {
			content = "(empty)"
		}
		om := goopenai.ChatCompletionMessage{
			Role:       string(m.Role),
			ToolCallID: m.ToolCallID,
			Name:       m.Name,
		}
		if len(m.Images) > 0 {
			if content != "" {
				om.MultiContent = append(om.MultiContent, goopenai.ChatMessagePart{
					Type: goopenai.ChatMessagePartTypeText,
					Text: content,
				})
			}
			for _, img := range m.Images {
				mime := img.MIMEType
				if mime == "" {
					mime = "image/png"
				}
				om.MultiContent = append(om.MultiContent, goopenai.ChatMessagePart{
					Type: goopenai.ChatMessagePartTypeImageURL,
					ImageURL: &goopenai.ChatMessageImageURL{
						URL: "data:" + mime + ";base64," + img.Data,
					},
				})
			}
		} else {
			om.Content = content
		}
		for _, tc := range m.ToolCalls {
			om.ToolCalls = append(om.ToolCalls, goopenai.ToolCall{
				ID:   tc.ID,
				Type: goopenai.ToolTypeFunction,
				Function: goopenai.FunctionCall{
					Name:      tc.Name,
					Arguments: string(tc.Arguments),
				},
			})
		}
		msgs = append(msgs, om)
	}

	tools := make([]goopenai.Tool, 0, len(req.Tools))
	for _, t := range req.Tools {
		tools = append(tools, goopenai.Tool{
			Type: goopenai.ToolTypeFunction,
			Function: &goopenai.FunctionDefinition{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			},
		})
	}

	return goopenai.ChatCompletionRequest{
		Model:           req.Model,
		Messages:        msgs,
		Tools:           tools,
		Stream:          stream,
		ReasoningEffort: req.ReasoningEffort,
	}
}

func (p *OpenAIProvider) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	resp, err := p.client.CreateChatCompletion(ctx, p.buildRequest(req, false))
	if err != nil {
		return ChatResponse{}, err
	}
	if len(resp.Choices) == 0 {
		return ChatResponse{}, errors.New("openai API returned no choices")
	}
	raw := resp.Choices[0].Message
	out := Message{
		Role:    Role(raw.Role),
		Content: raw.Content,
	}
	for _, tc := range raw.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, ToolCall{
			ID:        tc.ID,
			Name:      tc.Function.Name,
			Arguments: json.RawMessage(tc.Function.Arguments),
		})
	}
	return ChatResponse{Message: out}, nil
}

func (p *OpenAIProvider) ChatStream(ctx context.Context, req ChatRequest, onDelta func(string)) (ChatResponse, error) {
	return p.ChatStreamReasoning(ctx, req, onDelta, nil)
}

func (p *OpenAIProvider) ChatStreamReasoning(ctx context.Context, req ChatRequest, onDelta func(string), onReasoning func(string)) (ChatResponse, error) {
	stream, err := p.client.CreateChatCompletionStream(ctx, p.buildRequest(req, true))
	if err != nil {
		return ChatResponse{}, err
	}
	defer stream.Close()

	out := Message{Role: RoleAssistant}
	type tcAcc struct {
		id   string
		name string
		args strings.Builder
	}
	acc := map[int]*tcAcc{}

	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return ChatResponse{}, err
		}
		if len(chunk.Choices) == 0 {
			continue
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
			a, ok := acc[idx]
			if !ok {
				a = &tcAcc{}
				acc[idx] = a
			}
			if tc.ID != "" {
				a.id = tc.ID
			}
			if tc.Function.Name != "" {
				a.name += tc.Function.Name
			}
			if tc.Function.Arguments != "" {
				a.args.WriteString(tc.Function.Arguments)
			}
		}
	}

	for i := 0; i < len(acc); i++ {
		if a, ok := acc[i]; ok {
			out.ToolCalls = append(out.ToolCalls, ToolCall{
				ID:        a.id,
				Name:      a.name,
				Arguments: json.RawMessage(a.args.String()),
			})
		}
	}
	return ChatResponse{Message: out}, nil
}
