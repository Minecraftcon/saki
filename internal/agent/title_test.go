package agent

import (
	"context"
	"sync"
	"testing"
	"time"

	"saki/internal/llm"
)

type stubTitleProvider struct {
	reply string
	err   error
	mu    sync.Mutex
	calls int
}

func (p *stubTitleProvider) Name() string { return "stub" }
func (p *stubTitleProvider) Chat(_ context.Context, _ llm.ChatRequest) (llm.ChatResponse, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	if p.err != nil {
		return llm.ChatResponse{}, p.err
	}
	return llm.ChatResponse{Message: llm.Message{Role: llm.RoleAssistant, Content: p.reply}}, nil
}

func TestCleanGeneratedTitle(t *testing.T) {
	cases := map[string]string{
		`  "Fix split terminal!"  `: "Fix split terminal",
		"# Add Touch Support.\nextra": "Add Touch Support",
		"   ":                         "",
	}
	for in, want := range cases {
		if got := cleanGeneratedTitle(in); got != want {
			t.Errorf("cleanGeneratedTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEnsureTitleAsyncRefinesFallback(t *testing.T) {
	prov := &stubTitleProvider{reply: `"Refactor Session Naming"`}
	sess := &Session{ID: "s1"}

	ensureTitleAsync(prov, "fast-model", sess, "Please refactor session naming to work asynchronously", nil)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		sess.mu.Lock()
		name := sess.Name
		sess.mu.Unlock()
		if name == "Refactor Session Naming" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	t.Fatalf("expected async title update, got %q", sess.Name)
}
