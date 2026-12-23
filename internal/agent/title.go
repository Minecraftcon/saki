package agent

import (
	"context"
	"strings"
	"time"

	"saki/internal/llm"
)

const titleSystemPrompt = `You are a session title generator.
Given the user's opening message, output ONLY a concise 2-5 word title in the same language as the message.
Rules:
- Plain text only: no quotes, no markdown, no prefixes, no trailing punctuation.
- Maximum 50 characters.`

// cleanGeneratedTitle normalizes an LLM-generated session title.
func cleanGeneratedTitle(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	s = strings.TrimLeft(s, "#*- ")
	s = strings.Trim(s, `"'`+"`")
	s = strings.TrimRight(s, ".!?:;")
	s = strings.Join(strings.Fields(s), " ")
	if rs := []rune(s); len(rs) > 50 {
		s = strings.TrimSpace(string(rs[:50]))
	}
	return s
}

// ensureTitleAsync immediately assigns a fallback title when sess.Name is
// empty and asynchronously refines it via a background tool-free LLM call
// (OpenCode-style ensureTitle). Best-effort: failures keep the fallback.
func ensureTitleAsync(prov llm.Provider, model string, sess *Session, userInput string, store *SessionStore) {
	if sess == nil || sess.Name != "" {
		return
	}
	fallback := fallbackSessionName(userInput)
	sess.Name = fallback
	if store != nil {
		_ = store.Save(sess)
	}
	if prov == nil || strings.TrimSpace(userInput) == "" {
		return
	}

	snippet := strings.TrimSpace(userInput)
	if rs := []rune(snippet); len(rs) > 600 {
		snippet = string(rs[:600])
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		resp, err := prov.Chat(ctx, llm.ChatRequest{
			Model: model,
			Messages: []llm.Message{
				{Role: llm.RoleSystem, Content: titleSystemPrompt},
				{Role: llm.RoleUser, Content: snippet},
			},
		})
		if err != nil {
			return
		}
		title := cleanGeneratedTitle(resp.Message.Content)
		if title == "" {
			return
		}
		sess.mu.Lock()
		if sess.Name == fallback {
			sess.Name = title
			sess.UpdatedAt = time.Now()
			if store != nil {
				_ = store.Save(sess)
			}
		}
		sess.mu.Unlock()
	}()
}
