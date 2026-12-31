package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"saki/internal/agent"
	"saki/internal/target"
)

func TestHILApproveOverHTTP(t *testing.T) {
	reg := target.NewRegistry()
	ag := agent.New(nil, reg, "test-model", "", 1)
	srv := New(ag)

	sess := ag.GetOrCreateSession("s-hil")
	// Test hilApprover when no listener is active (must deny_once immediately),
	// and via pending map + handleHILDecision.
	ctx, cancel := context.WithTimeout(target.WithSessionID(context.Background(), sess.ID), 2*time.Second)
	defer cancel()

	// Without an active SSE listener, hilApprover must fail-closed immediately.
	if dec := srv.hilApprover(ctx, "/tmp/outside.txt"); dec != target.DenyOutsideOnce {
		t.Fatalf("expected DenyOutsideOnce without listener, got %q", dec)
	}

	// With a pending HIL request, POST /v1/hil/{id} unblocks it with the chosen decision.
	hm := srv.ensureHILManager()
	ch := make(chan target.OutsideWriteDecision, 1)
	hm.mu.Lock()
	hm.pending["hil-99"] = ch
	hm.mu.Unlock()

	body, _ := json.Marshal(map[string]string{"decision": "allow_once"})
	req := httptest.NewRequest(http.MethodPost, "/v1/hil/hil-99", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /v1/hil/hil-99 status = %d, body = %s", rec.Code, rec.Body.String())
	}
	select {
	case got := <-ch:
		if got != target.AllowOutsideOnce {
			t.Fatalf("decision = %q, want %q", got, target.AllowOutsideOnce)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for HIL decision")
	}
}
