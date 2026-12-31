package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"

	"saki/internal/agent"
	"saki/internal/target"
)

type hilManager struct {
	mu      sync.Mutex
	nextID  int
	pending map[string]chan target.OutsideWriteDecision
}

func newHILManager() *hilManager {
	return &hilManager{pending: make(map[string]chan target.OutsideWriteDecision)}
}

func (s *Server) ensureHILManager() *hilManager {
	s.hilOnce.Do(func() {
		s.hil = newHILManager()
	})
	return s.hil
}

// installHILApprover attaches a server-side OutsideWriteApprover to every
// LocalTarget so outside-workspace writes prompt connected SSE clients.
func (s *Server) installHILApprover() {
	if s.agent == nil || s.agent.Registry() == nil {
		return
	}
	for _, t := range s.agent.Registry().Targets() {
		if lt, ok := t.(*target.LocalTarget); ok {
			lt.SetOutsideWriteApprover(s.hilApprover)
			lt.SetOutsideWriteSource("server-hil")
		}
	}
}

func (s *Server) hilApprover(ctx context.Context, absPath string) target.OutsideWriteDecision {
	sessID := target.SessionIDFromContext(ctx)
	if sessID == "" || s.agent == nil {
		return target.DenyOutsideOnce
	}
	hm := s.ensureHILManager()
	hm.mu.Lock()
	hm.nextID++
	reqID := fmt.Sprintf("hil-%d", hm.nextID)
	ch := make(chan target.OutsideWriteDecision, 1)
	hm.pending[reqID] = ch
	hm.mu.Unlock()

	defer func() {
		hm.mu.Lock()
		delete(hm.pending, reqID)
		hm.mu.Unlock()
	}()

	if !s.agent.EmitSessionEvent(sessID, agent.Event{
		Type:       "hil_request",
		ToolName:   reqID,
		Content:    absPath,
		ToolResult: target.WritePreviewFromContext(ctx),
	}) {
		return target.DenyOutsideOnce
	}

	select {
	case dec := <-ch:
		return dec
	case <-ctx.Done():
		return target.DenyOutsideOnce
	}
}

func (s *Server) handleHILDecision(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Decision string `json:"decision"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	dec := target.OutsideWriteDecision(req.Decision)
	switch dec {
	case target.AllowOutsideOnce, target.DenyOutsideOnce, target.AllowOutsideAlways, target.DenyOutsideAlways:
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid decision"})
		return
	}
	hm := s.ensureHILManager()
	hm.mu.Lock()
	ch, ok := hm.pending[id]
	hm.mu.Unlock()
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown or expired hil request"})
		return
	}
	select {
	case ch <- dec:
	default:
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "decision": dec})
}
