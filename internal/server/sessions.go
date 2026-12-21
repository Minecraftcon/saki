package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"saki/internal/agent"
)

// usageInfo is the active-context usage snapshot returned alongside
// sessions and compaction results (same numbers Agent.ContextUsage
// reports to the in-process TUI status line).
type usageInfo struct {
	Used  int     `json:"used"`
	Limit int     `json:"limit"`
	Ratio float64 `json:"ratio"`
}

func (s *Server) usageFor(sess *agent.Session) usageInfo {
	used, limit, ratio := s.agent.ContextUsage(sess)
	return usageInfo{Used: used, Limit: limit, Ratio: ratio}
}

// findSession locates a session by ID in memory, falling back to the
// persisted store (a thin client may name a session this daemon
// process has not loaded yet). A found persisted session is loaded
// into the agent so subsequent chat/compact calls reuse it.
func (s *Server) findSession(id string) *agent.Session {
	if id == "" {
		return nil
	}
	sessions := s.agent.ListSessions()
	for _, sess := range sessions {
		if sess.ID == id {
			return sess
		}
	}
	if len(id) >= 4 {
		for _, sess := range sessions {
			if strings.HasPrefix(sess.ID, id) {
				return sess
			}
		}
	}
	if st := s.agent.Store(); st != nil {
		if saved, err := st.FindByID(id); err == nil {
			s.agent.LoadSession(saved)
			return saved
		}
	}
	return nil
}

// handleGetSession returns one full session — messages, mode, goal,
// provider/model and compaction state — plus its active-context usage.
// The session object appears both nested under "session" and flattened
// at the top level (next to "usage"), matching the shape a direct
// in-process caller would see.
func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess := s.findSession(id)
	if sess == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found: " + id})
		return
	}
	usage := s.usageFor(sess)

	// Flattened session fields next to the nested copy.
	raw, err := json.Marshal(sess)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	var flat map[string]any
	if err := json.Unmarshal(raw, &flat); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	flat["session"] = sess
	flat["usage"] = usage
	writeJSON(w, http.StatusOK, flat)
}

// compactResponse is the JSON result of POST /v1/compact. Compacted and
// Did are synonyms kept in sync: "compacted" reads naturally for API
// consumers, "did" mirrors agent.Compact's (did, err) return.
type compactResponse struct {
	SessionID string    `json:"session_id"`
	Compacted bool      `json:"compacted"`
	Did       bool      `json:"did"`
	Summary   string    `json:"summary,omitempty"`
	Usage     usageInfo `json:"usage"`
}

func compactResult(sessionID string, did bool, summary string, usage usageInfo) compactResponse {
	return compactResponse{
		SessionID: sessionID,
		Compacted: did,
		Did:       did,
		Summary:   summary,
		Usage:     usage,
	}
}

// handleCompact runs agent.Compact on the named session. Without
// streaming it returns a single JSON compactResponse; with
// {"stream": true} (or an SSE Accept header) it streams the agent's
// compaction_delta/compaction events and finishes with a compact_done
// event whose content is the JSON compactResponse (compact_error on
// failure) — the SSE counterpart of POST /v1/chat.
func (s *Server) handleCompact(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SessionID string `json:"session_id"`
		Stream    bool   `json:"stream"`
	}
	// Body is optional (session_id may come from the query string).
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.SessionID == "" {
		req.SessionID = r.URL.Query().Get("session_id")
	}
	if strings.TrimSpace(req.SessionID) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "session_id is required"})
		return
	}
	sess := s.findSession(req.SessionID)
	if sess == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found: " + req.SessionID})
		return
	}

	summary := ""
	capture := func(ev agent.Event) {
		if ev.Type == "compaction" {
			summary = ev.Content
		}
	}

	wantsSSE := req.Stream || strings.Contains(r.Header.Get("Accept"), "text/event-stream")
	if wantsSSE {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		flusher, _ := w.(http.Flusher)
		send := func(ev agent.Event) {
			b, err := json.Marshal(ev)
			if err != nil {
				return
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, b)
			if flusher != nil {
				flusher.Flush()
			}
		}
		did, err := s.agent.Compact(r.Context(), sess, func(ev agent.Event) {
			capture(ev)
			send(ev)
		})
		if err != nil {
			send(agent.Event{Type: "compact_error", Error: err.Error()})
			return
		}
		result := compactResult(sess.ID, did, summary, s.usageFor(sess))
		b, _ := json.Marshal(result)
		send(agent.Event{Type: "compact_done", Content: string(b)})
		return
	}

	did, err := s.agent.Compact(r.Context(), sess, capture)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, compactResult(sess.ID, did, summary, s.usageFor(sess)))
}
