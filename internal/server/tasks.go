package server

import (
	"encoding/json"
	"net/http"
	"strconv"

	"saki/internal/target"
)

func (s *Server) taskManagers() []*target.TaskManager {
	var out []*target.TaskManager
	for _, t := range s.agent.Registry().Targets() {
		if lt, ok := t.(*target.LocalTarget); ok && lt.Tasks() != nil {
			out = append(out, lt.Tasks())
		}
	}
	return out
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	var all []target.TaskInfo
	for _, tm := range s.taskManagers() {
		all = append(all, tm.List()...)
	}
	if all == nil {
		all = []target.TaskInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": all})
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	tailLines := 20
	if raw := r.URL.Query().Get("tail_lines"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			tailLines = n
		}
	}
	for _, tm := range s.taskManagers() {
		if info, err := tm.Status(id, tailLines); err == nil {
			writeJSON(w, http.StatusOK, info)
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "task not found: " + id})
}

func (s *Server) handleTaskInput(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Text string   `json:"text"`
		Keys []string `json:"keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	for _, tm := range s.taskManagers() {
		info, err := tm.SendInput(id, req.Text, req.Keys)
		if err == nil {
			writeJSON(w, http.StatusOK, info)
			return
		}
		if info.TaskID != "" {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "task not found: " + id})
}

func (s *Server) handleKillTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, tm := range s.taskManagers() {
		if info, err := tm.Kill(id); err == nil {
			writeJSON(w, http.StatusOK, info)
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "task not found: " + id})
}
