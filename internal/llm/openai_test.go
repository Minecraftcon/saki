package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildRequestPreservesThoughtSignature(t *testing.T) {
	p := NewOpenAIProvider("test-key", "https://example.invalid/v1")
	req := ChatRequest{
		Model: "gemini-3.1-flash-lite",
		Messages: []Message{
			{Role: RoleUser, Content: "list files"},
			{Role: RoleAssistant, ToolCalls: []ToolCall{{
				ID:               "call_1",
				Name:             "list_files",
				Arguments:        json.RawMessage(`{"path":"."}`),
				ThoughtSignature: "sig-abc-123",
			}}},
			{Role: RoleTool, ToolCallID: "call_1", Name: "list_files", Content: "a.txt"},
		},
	}
	body, err := json.Marshal(p.buildRequest(req, false))
	if err != nil {
		t.Fatal(err)
	}
	s := string(body)
	if !strings.Contains(s, `"extra_content":{"google":{"thought_signature":"sig-abc-123"}}`) {
		t.Fatalf("request does not echo thought_signature:\n%s", s)
	}
}

func TestChatStreamCapturesThoughtSignature(t *testing.T) {
	const sig = "test-signature-value"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %s, want /chat/completions", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		// Shape captured from Gemini's OpenAI-compatible endpoint.
		chunks := []string{
			`{"choices":[{"delta":{"role":"assistant","tool_calls":[{"extra_content":{"google":{"thought_signature":"` + sig + `"}},"function":{"arguments":"{\"path\":\".\"}","name":"list_files"},"id":"call_1","type":"function","index":0}]}}]}`,
			`{"choices":[{"delta":{"content":""}}]}`,
		}
		for _, c := range chunks {
			_, _ = w.Write([]byte("data: " + c + "\n\n"))
		}
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer srv.Close()

	p := NewOpenAIProvider("test-key", srv.URL)
	resp, err := p.ChatStream(context.Background(), ChatRequest{
		Model:    "gemini-3.1-flash-lite",
		Messages: []Message{{Role: RoleUser, Content: "list files"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Message.ToolCalls) != 1 {
		t.Fatalf("tool calls = %d, want 1 (%+v)", len(resp.Message.ToolCalls), resp.Message)
	}
	tc := resp.Message.ToolCalls[0]
	if tc.ThoughtSignature != sig {
		t.Fatalf("ThoughtSignature = %q, want %q", tc.ThoughtSignature, sig)
	}
	if tc.Name != "list_files" || string(tc.Arguments) != `{"path":"."}` {
		t.Fatalf("tool call = %+v", tc)
	}
}

func TestMergeSignature(t *testing.T) {
	cases := []struct{ cur, next, want string }{
		{"", "abc", "abc"},
		{"abc", "", "abc"},
		{"abc", "abc", "abc"},  // repeated delivery: keep first
		{"ab", "abcd", "abcd"}, // growing delivery: take longer
		{"abc", "xyz", "abc"},  // conflicting: keep first
	}
	for _, c := range cases {
		if got := mergeSignature(c.cur, c.next); got != c.want {
			t.Errorf("mergeSignature(%q, %q) = %q, want %q", c.cur, c.next, got, c.want)
		}
	}
}

func TestChatStreamRejectsSilentFailures(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantSub string
	}{
		{
			name:    "sse error payload",
			body:    "data: {\"error\":{\"message\":\"context limit exceeded\"}}\n\ndata: [DONE]\n\n",
			wantSub: "context limit exceeded",
		},
		{
			name:    "empty completion",
			body:    "data: {\"choices\":[]}\n\ndata: [DONE]\n\n",
			wantSub: "empty completion",
		},
		{
			name:    "length truncated reasoning only",
			body:    "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"hmm\"},\"finish_reason\":\"length\"}]}\n\ndata: [DONE]\n\n",
			wantSub: "truncated at token limit",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			p := NewOpenAIProvider("k", srv.URL)
			_, err := p.ChatStreamReasoning(context.Background(), ChatRequest{Model: "m"}, nil, nil)
			if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("got err=%v, want substring %q", err, tc.wantSub)
			}
		})
	}
}
