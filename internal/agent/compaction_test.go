package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"saki/internal/config"
	"saki/internal/llm"
	"saki/internal/target"
)

type fakeSummarizer struct{ calls int }

func (f *fakeSummarizer) Name() string { return "fake" }

func (f *fakeSummarizer) Chat(_ context.Context, req llm.ChatRequest) (llm.ChatResponse, error) {
	f.calls++
	// The summarizer prompt must carry the rules and the conversation.
	joined := ""
	for _, m := range req.Messages {
		joined += m.Content + "\n"
	}
	if !strings.Contains(joined, "## Goal") || !strings.Contains(joined, "USER-SECRET-NEEDLE") {
		return llm.ChatResponse{}, errFakeMissing
	}
	return llm.ChatResponse{Message: llm.Message{Role: llm.RoleAssistant, Content: "## Goal\nfind the needle\n## Succeeded\nsearched files"}}, nil
}

var errFakeMissing = &fakeErr{"summarizer input missing expected content"}

type fakeErr struct{ s string }

func (e *fakeErr) Error() string { return e.s }

func newCompactionTestAgent(t *testing.T, fake *fakeSummarizer) (*Agent, *Session) {
	t.Helper()
	a := New(fake, target.NewRegistry(), "model-x", "system prompt", 0)
	sess := a.GetOrCreateSession("test-session")
	return a, sess
}

func appendMsgs(sess *Session, contents ...string) {
	for _, c := range contents {
		role := llm.RoleUser
		if strings.HasPrefix(c, "A:") {
			role = llm.RoleAssistant
			c = strings.TrimPrefix(c, "A:")
		}
		sess.Messages = append(sess.Messages, llm.Message{Role: role, Content: c})
	}
}

type fakeStreamSummarizer struct{ chunks []string }

func (f *fakeStreamSummarizer) Name() string { return "fake-stream" }

func (f *fakeStreamSummarizer) Chat(_ context.Context, _ llm.ChatRequest) (llm.ChatResponse, error) {
	return llm.ChatResponse{}, errFakeMissing // streaming must be preferred
}

func (f *fakeStreamSummarizer) ChatStream(_ context.Context, _ llm.ChatRequest, onDelta func(string)) (llm.ChatResponse, error) {
	full := ""
	for _, c := range f.chunks {
		onDelta(c)
		full += c
	}
	return llm.ChatResponse{Message: llm.Message{Role: llm.RoleAssistant, Content: full}}, nil
}

func TestCompactStreamsWhenProviderSupportsIt(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	fake := &fakeStreamSummarizer{chunks: []string{"## Goal\n", "find the needle\n", "## Succeeded\nsearched"}}
	a := New(fake, target.NewRegistry(), "model-x", "system prompt", 0)
	sess := a.GetOrCreateSession("stream-session")
	appendMsgs(sess, "please find USER-SECRET-NEEDLE", "A:looking", strings.Repeat("filler ", 400), "A:done looking")

	var types []string
	var deltas strings.Builder
	did, err := a.Compact(context.Background(), sess, func(ev Event) {
		types = append(types, ev.Type)
		if ev.Type == "compaction_delta" {
			deltas.WriteString(ev.Content)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !did {
		t.Fatal("expected compaction via streaming")
	}
	joined := deltas.String()
	if !strings.Contains(joined, "find the needle") {
		t.Errorf("streamed deltas = %q", joined)
	}
	last := types[len(types)-1]
	if last != "compaction" {
		t.Errorf("last event = %q, want final compaction after deltas (events=%v)", last, types)
	}
	if sess.Compaction == nil || !strings.Contains(sess.Compaction.Summary, "## Goal") {
		t.Errorf("summary not set from stream: %+v", sess.Compaction)
	}
}

func TestEstimateTokens(t *testing.T) {
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: strings.Repeat("s", 400)}, // 100 + 4
		{Role: llm.RoleUser, Content: strings.Repeat("u", 40)},    // 10 + 4
	}
	if got := EstimateTokens(msgs); got != 118 {
		t.Errorf("EstimateTokens = %d, want 118", got)
	}
	if got := EstimateTokens(nil); got != 0 {
		t.Errorf("empty = %d, want 0", got)
	}
}

func TestManualCompactKeepsFullTranscript(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	fake := &fakeSummarizer{}
	a, sess := newCompactionTestAgent(t, fake)

	appendMsgs(sess,
		"please find USER-SECRET-NEEDLE in the repo",
		"A:looking now",
		strings.Repeat("filler ", 200),
		"A:still looking",
		strings.Repeat("more filler ", 200),
		"USER-SECRET-NEEDLE is in file.go",
		"A:found it",
	)
	before := len(sess.Messages)

	var events []Event
	did, err := a.Compact(context.Background(), sess, func(ev Event) { events = append(events, ev) })
	if err != nil {
		t.Fatal(err)
	}
	if !did {
		t.Fatal("expected compaction to happen")
	}
	if fake.calls != 1 {
		t.Errorf("summarizer calls = %d, want 1", fake.calls)
	}
	// Full transcript untouched on the session.
	if len(sess.Messages) != before {
		t.Errorf("Messages mutated: %d -> %d", before, len(sess.Messages))
	}
	if sess.Compaction == nil || !strings.Contains(sess.Compaction.Summary, "find the needle") {
		t.Fatalf("compaction state wrong: %+v", sess.Compaction)
	}
	if sess.Compaction.Auto {
		t.Error("manual compaction marked auto")
	}

	// ContextUsage (status line) must count the ACTIVE (compacted) view,
	// not the full main transcript.
	usedActive, _, _ := a.ContextUsage(sess)
	if want := EstimateTokens(sess.ActiveMessages()); usedActive != want {
		t.Errorf("ContextUsage used=%d, want EstimateTokens(ActiveMessages)=%d", usedActive, want)
	}
	if full := EstimateTokens(sess.Messages); usedActive >= full {
		t.Errorf("active usage (%d) should be < full transcript usage (%d)", usedActive, full)
	}

	active := sess.ActiveMessages()
	if len(active) >= before {
		t.Errorf("active view (%d) should be shorter than full (%d)", len(active), before)
	}
	if active[0].Role != llm.RoleSystem {
		t.Error("active[0] should be the system prompt")
	}
	if !strings.Contains(active[1].Content, "compaction") || !strings.Contains(active[1].Content, "find the needle") {
		t.Errorf("active[1] should be the dashed compaction block:\n%s", active[1].Content)
	}
	// Block format: dashed header/footer.
	block := CompactionBlockText("SUMMARY")
	lines := strings.Split(block, "\n")
	if !strings.HasPrefix(lines[0], strings.Repeat("-", 20)+"compaction") || lines[1] != "SUMMARY" || len(lines[2]) != 57 {
		t.Errorf("block format wrong:\n%q", block)
	}

	found := false
	for _, ev := range events {
		if ev.Type == "compaction" {
			found = true
		}
	}
	if !found {
		t.Error("no compaction event emitted")
	}

	// Second manual compact with nothing new beyond the kept tail: no-op,
	// and no extra summarizer call.
	did, err = a.Compact(context.Background(), sess, nil)
	if err != nil {
		t.Fatal(err)
	}
	if did {
		t.Error("second compaction should be a no-op")
	}
	if fake.calls != 1 {
		t.Errorf("summarizer calls after no-op = %d, want 1", fake.calls)
	}
}

func TestAutoCompactTriggersAt85Percent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	cfgDir := filepath.Join(home, "saki")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Model-specific context (provider ignored): trigger at 85% of 1000 tokens.
	body := `{"models":{"model-x":{"context":1000,"trigger":0.85}}}`
	if err := os.WriteFile(filepath.Join(cfgDir, "context.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	fake := &fakeSummarizer{}
	a, sess := newCompactionTestAgent(t, fake)
	appendMsgs(sess,
		"USER-SECRET-NEEDLE hunt "+strings.Repeat("x", 2000), // ~500 tokens
		"A:working "+strings.Repeat("y", 2000),               // ~500 tokens -> over 85% of 1000
		"latest message",
	)

	sess.mu.Lock()
	did, err := a.compactLocked(context.Background(), sess, nil, true)
	sess.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if !did {
		t.Fatal("auto-compaction should trigger at >=85% fill")
	}
	if !sess.Compaction.Auto {
		t.Error("auto compaction not marked auto")
	}
	if sess.Compaction.ContextTokens != 1000 {
		t.Errorf("context tokens = %d, want 1000 from model entry", sess.Compaction.ContextTokens)
	}
}

func TestAutoCompactBelowThresholdNoops(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	cfgDir := filepath.Join(home, "saki")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"default_context":100000}`
	if err := os.WriteFile(filepath.Join(cfgDir, "context.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	fake := &fakeSummarizer{}
	a, sess := newCompactionTestAgent(t, fake)
	appendMsgs(sess, "short USER-SECRET-NEEDLE", "A:short reply")

	sess.mu.Lock()
	did, err := a.compactLocked(context.Background(), sess, nil, true)
	sess.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if did || fake.calls != 0 {
		t.Errorf("below threshold: did=%v calls=%d, want false/0", did, fake.calls)
	}
}

func TestContextUsage(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	fake := &fakeSummarizer{}
	a, sess := newCompactionTestAgent(t, fake)
	appendMsgs(sess, strings.Repeat("u", 4000))
	used, limit, ratio := a.ContextUsage(sess)
	if limit != config.DefaultContextTokens || used == 0 || ratio <= 0 || ratio >= 0.85 {
		t.Errorf("usage = %d/%d (%.3f), want small ratio of built-in default %d", used, limit, ratio, config.DefaultContextTokens)
	}
}
