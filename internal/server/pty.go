package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unicode/utf8"

	"github.com/creack/pty"
)

type ptySession struct {
	id   string
	cmd  *exec.Cmd
	ptmx *os.File

	mu   sync.Mutex
	subs map[chan []byte]struct{}
	done chan struct{}
}

type ptyManager struct {
	mu       sync.Mutex
	nextID   int
	sessions map[string]*ptySession
}

func newPTYManager() *ptyManager {
	return &ptyManager{sessions: make(map[string]*ptySession)}
}

func (m *ptyManager) create(dir string, cols, rows int) (*ptySession, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	cmd := exec.Command(shell)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{
		Cols: uint16(cols),
		Rows: uint16(rows),
	})
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	m.nextID++
	id := fmt.Sprintf("pty-%d", m.nextID)
	ps := &ptySession{
		id:   id,
		cmd:  cmd,
		ptmx: ptmx,
		subs: make(map[chan []byte]struct{}),
		done: make(chan struct{}),
	}
	m.sessions[id] = ps
	m.mu.Unlock()

	go ps.readLoop()
	return ps, nil
}

func (ps *ptySession) readLoop() {
	defer close(ps.done)
	buf := make([]byte, 16384)
	var carry []byte
	for {
		n, err := ps.ptmx.Read(buf)
		if n > 0 {
			data := append(carry, buf[:n]...)
			carry = nil
			// Hold back any incomplete trailing UTF-8 sequence so json.Marshal
			// never corrupts multi-byte characters across read boundaries.
			validLen := len(data)
			for i := 1; i <= 3 && i <= validLen; i++ {
				if utf8.RuneStart(data[validLen-i]) {
					if !utf8.FullRune(data[validLen-i:]) {
						carry = append([]byte(nil), data[validLen-i:]...)
						validLen -= i
					}
					break
				}
			}
			if validLen > 0 {
				chunk := make([]byte, validLen)
				copy(chunk, data[:validLen])
				ps.mu.Lock()
				for ch := range ps.subs {
					ch <- chunk
				}
				ps.mu.Unlock()
			}
		}
		if err != nil {
			return
		}
	}
}

func (m *ptyManager) get(id string) (*ptySession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ps, ok := m.sessions[id]
	return ps, ok
}

func (m *ptyManager) close(id string) {
	m.mu.Lock()
	ps, ok := m.sessions[id]
	if ok {
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	if !ok {
		return
	}
	if ps.cmd.Process != nil {
		_ = syscall.Kill(-ps.cmd.Process.Pid, syscall.SIGKILL)
	}
	_ = ps.ptmx.Close()
}

func (s *Server) ensurePTYManager() *ptyManager {
	s.ptyOnce.Do(func() {
		s.ptys = newPTYManager()
	})
	return s.ptys
}

func (s *Server) handleCreatePTY(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Cols int `json:"cols"`
		Rows int `json:"rows"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	ps, err := s.ensurePTYManager().create(s.targetRoot(), req.Cols, req.Rows)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": ps.id})
}

func (s *Server) handleStreamPTY(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ps, ok := s.ensurePTYManager().get(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown pty"})
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan []byte, 1024)
	ps.mu.Lock()
	ps.subs[ch] = struct{}{}
	ps.mu.Unlock()
	defer func() {
		ps.mu.Lock()
		delete(ps.subs, ch)
		ps.mu.Unlock()
	}()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ps.done:
			_, _ = fmt.Fprintf(w, "data: {\"type\":\"exit\",\"exit_code\":0}\n\n")
			flusher.Flush()
			return
		case chunk := <-ch:
			payload, _ := json.Marshal(map[string]string{
				"type": "data",
				"data": string(chunk),
			})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
			flusher.Flush()
		}
	}
}

func (s *Server) handleInputPTY(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ps, ok := s.ensurePTYManager().get(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown pty"})
		return
	}
	var req struct {
		Data  string `json:"data"`
		Input string `json:"input"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	payload := req.Data
	if payload == "" {
		payload = req.Input
	}
	if _, err := ps.ptmx.Write([]byte(payload)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleResizePTY(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ps, ok := s.ensurePTYManager().get(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown pty"})
		return
	}
	var req struct {
		Cols int `json:"cols"`
		Rows int `json:"rows"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Cols <= 0 || req.Rows <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cols and rows must be positive"})
		return
	}
	if err := pty.Setsize(ps.ptmx, &pty.Winsize{Cols: uint16(req.Cols), Rows: uint16(req.Rows)}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeletePTY(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.ensurePTYManager().close(id)
	writeJSON(w, http.StatusOK, map[string]string{"closed": id})
}
