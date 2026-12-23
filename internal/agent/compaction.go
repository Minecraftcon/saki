package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"saki/internal/config"
	"saki/internal/llm"
	"saki/internal/target"
)

// CompactionState records a completed compaction of a session's history.
// The full, un-compacted transcript stays in Messages (persisted to
// session.json); ActiveMessages() is the compacted view actually sent to
// the model: system prompt + this summary + the messages from FromIndex on.
type CompactionState struct {
	Summary       string    `json:"summary"`
	FromIndex     int       `json:"from_index"` // first index of the kept tail in Messages
	Model         string    `json:"model,omitempty"`
	Auto          bool      `json:"auto,omitempty"` // triggered at fill threshold vs manual /compact
	TokensBefore  int       `json:"tokens_before,omitempty"`
	ContextTokens int       `json:"context_tokens,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// CompactionBlockText renders a compaction summary in the canonical
// dashed-block transcript format.
func CompactionBlockText(summary string) string {
	return strings.Repeat("-", 20) + "compaction" + strings.Repeat("-", 27) + "\n" +
		strings.TrimSpace(summary) + "\n" +
		strings.Repeat("-", 57)
}

// compactionMessage wraps a summary as the user-role message that heads the
// active (compacted) transcript.
func compactionMessage(summary string) llm.Message {
	return llm.Message{Role: llm.RoleUser, Content: CompactionBlockText(summary)}
}

// ActiveMessages returns the message list to send to the provider: the full
// Messages when never compacted, otherwise system prompt + compaction
// summary + the kept tail. Messages themselves are never mutated.
func (s *Session) ActiveMessages() []llm.Message {
	if s == nil {
		return nil
	}
	if s.Compaction == nil || len(s.Messages) == 0 {
		return s.Messages
	}
	head := 0
	if s.Messages[0].Role == llm.RoleSystem {
		head = 1
	}
	from := s.Compaction.FromIndex
	if from < head {
		from = head
	}
	if from > len(s.Messages) {
		from = len(s.Messages)
	}
	out := make([]llm.Message, 0, head+1+len(s.Messages)-from)
	out = append(out, s.Messages[:head]...)
	out = append(out, compactionMessage(s.Compaction.Summary))
	out = append(out, s.Messages[from:]...)
	return out
}

// EstimateTokens approximates token usage without a tokenizer dependency:
// ~4 chars/token over all text fields, +4/message overhead, +1000/image.
func EstimateTokens(msgs []llm.Message) int {
	total := 0
	for _, m := range msgs {
		n := len([]rune(m.Content)) + len([]rune(m.Reasoning))
		for _, tc := range m.ToolCalls {
			n += len([]rune(tc.Name)) + len([]rune(string(tc.Arguments)))
		}
		total += n/4 + 4 + len(m.Images)*1000
	}
	return total
}

// ContextUsage reports estimated active-context tokens, the resolved
// context limit, and the fill ratio for a session (for /compact status).
func (a *Agent) ContextUsage(sess *Session) (used, limit int, ratio float64) {
	provName, model := a.providerModelFor(sess)
	cfg, _ := config.LoadContextConfig()
	limit, _ = cfg.Resolve(provName, model)
	used = EstimateTokens(sess.ActiveMessages())
	if limit > 0 {
		ratio = float64(used) / float64(limit)
	}
	return used, limit, ratio
}

func providerStreaming(p llm.Provider) bool {
	_, ok := p.(llm.StreamingProvider)
	return ok
}

func providerReasoningStreaming(p llm.Provider) bool {
	_, ok := p.(llm.ReasoningStreamProvider)
	return ok
}

func (a *Agent) providerModelFor(sess *Session) (string, string) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	provName := ""
	if a.provider != nil {
		provName = a.provider.Name()
	}
	model := a.model
	if sess != nil {
		if sess.Provider != "" {
			provName = sess.Provider
		}
		if sess.Model != "" {
			model = sess.Model
		}
	}
	return provName, model
}

const compactionSystemPrompt = `You are compacting conversation context for saki, an autonomous coding agent. Replace the conversation so far with a faithful, self-contained summary that lets the agent continue seamlessly.

Write EXACTLY these sections, in this order:
## Goal
The user's current goal/task and overall objective.
## Compaction rules & constraints
Standing rules, conventions, and instructions (from user or system) that must keep being followed — including any rule about how compaction itself should be done.
## Important data & facts
Exact paths, identifiers, values, decisions, error strings, API endpoints, config keys — anything needed later, verbatim.
## Succeeded
What is done / confirmed working, briefly.
## Failed / blockers
What failed, dead ends, and mistakes NOT to repeat, with the error/reason.
## User preferences
Style, verbosity, tools, and interaction preferences the user expressed.
## Files & commands
Key files touched and commands run that matter going forward.
## Pending & next steps
What remains, in order.

Rules: preserve facts over narrative; drop routine chatter and superseded attempts; if a PREVIOUS SUMMARY is included, merge it (keep still-true items, drop replaced ones). Do not invent facts not present. Be concise but complete — this summary replaces the raw history.`

// Compact manually compacts a session (used by /compact). It locks the
// session; the in-loop auto-compaction path calls compactLocked directly
// (Run already holds sess.mu). Returns false when there is nothing new to
// compact. Emits a "compaction" event on success.
func (a *Agent) Compact(ctx context.Context, sess *Session, onEvent func(Event)) (bool, error) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return a.compactLocked(ctx, sess, onEvent, false)
}

// compactLocked performs compaction; caller must hold sess.mu.
// When auto is true it no-ops (false, nil) below the configured trigger ratio.
func (a *Agent) compactLocked(ctx context.Context, sess *Session, onEvent func(Event), auto bool) (bool, error) {
	provName, model := a.providerModelFor(sess)
	cfg, _ := config.LoadContextConfig()
	ctxTokens, ratio := cfg.Resolve(provName, model)

	usedBefore := EstimateTokens(sess.ActiveMessages())
	if auto && float64(usedBefore) < ratio*float64(ctxTokens) {
		return false, nil
	}

	msgs := sess.Messages
	head := 0
	if len(msgs) > 0 && msgs[0].Role == llm.RoleSystem {
		head = 1
	}
	prevFrom := head
	var prevSummary string
	if sess.Compaction != nil {
		prevFrom = sess.Compaction.FromIndex
		if prevFrom < head {
			prevFrom = head
		}
		prevSummary = sess.Compaction.Summary
	}

	// Kept-tail budget: auto-compaction keeps the last ~1/8 of the window;
	// a manual /compact keeps only the last ~250 tokens so it always makes
	// visible progress on short conversations too.
	budget := ctxTokens / 8
	if !auto && budget > 250 {
		budget = 250
	}
	tailStart := findTailStart(msgs, head, budget)
	if tailStart <= prevFrom || tailStart >= len(msgs) {
		return false, nil
	}

	// Render the to-be-compacted range for the summarizer, bounded so the
	// summarization call itself fits the context (drop oldest first, but
	// always keep any previous summary).
	blocks := renderForSummary(msgs[prevFrom:tailStart])
	maxChars := ctxTokens * 2 // ~half the window in chars (conservative)
	for len(blocks) > 1 && totalRunes(blocks) > maxChars {
		blocks = blocks[1:]
	}
	var input strings.Builder
	if strings.TrimSpace(prevSummary) != "" {
		input.WriteString("PREVIOUS SUMMARY (merge into the new one):\n")
		input.WriteString(prevSummary)
		input.WriteString("\n\n---\n\n")
	}
	input.WriteString(strings.Join(blocks, "\n"))

	a.mu.RLock()
	prov := a.provider
	a.mu.RUnlock()
	if prov == nil {
		return false, fmt.Errorf("compaction: no provider configured")
	}
	// Stream the summary when the provider supports it so UIs can render
	// the compaction block live; otherwise fall back to a one-shot Chat.
	var streamed strings.Builder
	emitDelta := func(d string) {
		if d == "" {
			return
		}
		streamed.WriteString(d)
		if onEvent != nil {
			onEvent(Event{Type: "compaction_delta", Content: d})
		}
	}

	var resp llm.ChatResponse
	var err error
	for level := 0; level <= 3; level++ {
		streamed.Reset()
		reqInput := input.String()
		if level > 0 {
			degraded := renderForSummary(degradeMessages(msgs[prevFrom:tailStart], level))
			for len(degraded) > 1 && totalRunes(degraded) > maxChars {
				degraded = degraded[1:]
			}
			var b strings.Builder
			if strings.TrimSpace(prevSummary) != "" {
				b.WriteString("PREVIOUS SUMMARY (merge into the new one):\n")
				b.WriteString(prevSummary)
				b.WriteString("\n\n---\n\n")
			}
			b.WriteString(strings.Join(degraded, "\n"))
			reqInput = b.String()
		}
		sreq := llm.ChatRequest{
			Model: model,
			Messages: []llm.Message{
				{Role: llm.RoleSystem, Content: compactionSystemPrompt},
				{Role: llm.RoleUser, Content: reqInput},
			},
		}
		switch {
		case providerStreaming(prov):
			resp, err = prov.(llm.StreamingProvider).ChatStream(ctx, sreq, emitDelta)
		case providerReasoningStreaming(prov):
			resp, err = prov.(llm.ReasoningStreamProvider).ChatStreamReasoning(ctx, sreq, emitDelta, func(string) {})
		default:
			resp, err = prov.Chat(ctx, sreq)
		}
		if err == nil || !isOverflowErr(err) || level == 3 {
			break
		}
	}
	if err != nil {
		return false, fmt.Errorf("compaction: %w", err)
	}
	summary := strings.TrimSpace(resp.Message.Content)
	if summary == "" {
		summary = strings.TrimSpace(streamed.String())
	}
	if summary == "" {
		return false, fmt.Errorf("compaction: model returned an empty summary")
	}
	if bg := a.backgroundWorkSnapshot(); bg != "" {
		summary = summary + "\n\n" + bg
	}

	now := time.Now()
	sess.Compaction = &CompactionState{
		Summary:       summary,
		FromIndex:     tailStart,
		Model:         model,
		Auto:          auto,
		TokensBefore:  usedBefore,
		ContextTokens: ctxTokens,
		CreatedAt:     now,
	}
	sess.UpdatedAt = now
	if a.store != nil {
		_ = a.store.Save(sess) // persists full transcript + compaction state
		a.writeActiveTranscript(sess)
	}
	if onEvent != nil {
		onEvent(Event{Type: "compaction", Content: summary})
	}
	return true, nil
}

// degradeMessages progressively shrinks older messages on overflow:
//   - 0: full
//   - 1: clip long tool outputs (>200 chars)
//   - 2: drop tool output bodies (keep tool name/args + text)
//   - 3: user text only for older messages (never omits the last message)
func degradeMessages(msgs []llm.Message, level int) []llm.Message {
	if level <= 0 || len(msgs) == 0 {
		return msgs
	}
	out := make([]llm.Message, 0, len(msgs))
	lastIdx := len(msgs) - 1
	for i, m := range msgs {
		if i == lastIdx && level >= 3 {
			out = append(out, m)
			continue
		}
		switch level {
		case 1:
			if m.Role == llm.RoleTool && len([]rune(m.Content)) > 200 {
				rs := []rune(m.Content)
				m.Content = string(rs[:200]) + fmt.Sprintf("\n... (%d chars omitted)", len(rs)-200)
			}
			out = append(out, m)
		case 2:
			if m.Role == llm.RoleTool {
				m.Content = "[tool output omitted]"
			}
			out = append(out, m)
		default: // level >= 3
			if m.Role == llm.RoleUser {
				out = append(out, m)
			}
		}
	}
	return out
}

func isOverflowErr(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, tok := range []string{"context length", "context_length", "maximum context", "token limit", "payload too large", "status code: 413", "http 413"} {
		if strings.Contains(s, tok) {
			return true
		}
	}
	return false
}

func (a *Agent) backgroundWorkSnapshot() string {
	if a.registry == nil {
		return ""
	}
	var lines []string
	for _, tgt := range a.registry.Targets() {
		lt, ok := tgt.(*target.LocalTarget)
		if !ok || lt.Tasks() == nil {
			continue
		}
		for _, info := range lt.Tasks().List() {
			if info.Status != "running" {
				continue
			}
			cmd := strings.Join(strings.Fields(info.Command), " ")
			if rs := []rune(cmd); len(rs) > 200 {
				cmd = string(rs[:199]) + "…"
			}
			lines = append(lines, fmt.Sprintf("- %s (%ds, %s): %s", info.TaskID, info.ElapsedMs/1000, info.Status, cmd))
			if len(lines) >= 20 {
				break
			}
		}
		if len(lines) >= 20 {
			break
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "<background-work>\n" + strings.Join(lines, "\n") + "\n</background-work>"
}

// findTailStart picks where the kept (uncompacted) tail begins: walk from
// the end accumulating estimated tokens up to budget, never crossing into
// the system message (head), then back up over any tool-role messages so a
// tool call is never separated from its result.
func findTailStart(msgs []llm.Message, head, budget int) int {
	if budget < 64 {
		budget = 64
	}
	start := len(msgs)
	acc := 0
	for i := len(msgs) - 1; i >= head; i-- {
		acc += EstimateTokens(msgs[i : i+1])
		start = i
		if acc >= budget {
			break
		}
	}
	if start < head {
		start = head
	}
	for start > head+1 && msgs[start].Role == llm.RoleTool {
		start--
	}
	return start
}

func totalRunes(blocks []string) int {
	n := 0
	for _, b := range blocks {
		n += len([]rune(b))
	}
	return n
}

const summaryMsgCap = 3000

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + fmt.Sprintf("\n... (%d runes truncated)", len(r)-max)
}

// renderForSummary renders messages as labelled text blocks for the
// summarizer: role, capped content, tool calls and capped reasoning.
func renderForSummary(msgs []llm.Message) []string {
	blocks := make([]string, 0, len(msgs))
	for _, m := range msgs {
		var sb strings.Builder
		switch m.Role {
		case llm.RoleUser:
			if strings.HasPrefix(strings.TrimSpace(m.Content), "<system ") {
				continue // notification injections carry no durable facts
			}
			sb.WriteString("USER:\n")
		case llm.RoleAssistant:
			sb.WriteString("ASSISTANT:\n")
		case llm.RoleTool:
			sb.WriteString(fmt.Sprintf("TOOL RESULT (%s):\n", m.Name))
		default:
			sb.WriteString(strings.ToUpper(string(m.Role)) + ":\n")
		}
		if m.Content != "" {
			sb.WriteString(truncateRunes(m.Content, summaryMsgCap))
			sb.WriteString("\n")
		}
		for _, tc := range m.ToolCalls {
			sb.WriteString(fmt.Sprintf("[called %s(%s)]\n", tc.Name, truncateRunes(string(tc.Arguments), 1000)))
		}
		if m.Reasoning != "" {
			sb.WriteString("[reasoning: " + truncateRunes(m.Reasoning, 1000) + "]\n")
		}
		if len(m.Images) > 0 {
			sb.WriteString(fmt.Sprintf("[%d image(s) attached]\n", len(m.Images)))
		}
		if s := strings.TrimSpace(sb.String()); s != "" {
			blocks = append(blocks, s)
		}
	}
	return blocks
}

// writeActiveTranscript persists the compacted view actually sent to the
// model as <session_dir>/active_transcript.md, alongside the untouched
// full transcript in session.json.
func (a *Agent) writeActiveTranscript(sess *Session) {
	if a.store == nil {
		return
	}
	dir, err := a.store.ensureDir(sess)
	if err != nil {
		return
	}
	var sb strings.Builder
	sb.WriteString("# Active transcript (compacted view)\n\n")
	sb.WriteString("This is what is sent to the model. The full un-compacted transcript remains in session.json.\n")
	if sess.Compaction != nil {
		sb.WriteString("\n")
		sb.WriteString(CompactionBlockText(sess.Compaction.Summary))
		sb.WriteString("\n\n")
	}
	for _, m := range sess.ActiveMessages() {
		sb.WriteString(fmt.Sprintf("## %s\n\n", strings.ToUpper(string(m.Role))))
		if m.Content != "" {
			sb.WriteString(m.Content)
			sb.WriteString("\n\n")
		}
		for _, tc := range m.ToolCalls {
			sb.WriteString(fmt.Sprintf("[called %s(%s)]\n\n", tc.Name, string(tc.Arguments)))
		}
	}
	_ = os.WriteFile(filepath.Join(dir, "active_transcript.md"), []byte(sb.String()), 0o644)
}
