package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"saki/internal/skills"
	"saki/internal/target"
)

func (s *Server) targetRoot() string {
	if s.agent != nil && s.agent.Registry() != nil {
		for _, t := range s.agent.Registry().Targets() {
			if rp, ok := t.(interface{ Root() string }); ok && rp.Root() != "" {
				return rp.Root()
			}
		}
	}
	return "."
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	limit := 200
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 1000 {
			limit = n
		}
	}
	all := target.ScanWorkspaceFiles(s.targetRoot(), target.DefaultIgnoredDirs)
	var out []target.WorkspaceFile
	for _, f := range all {
		if q != "" && !strings.Contains(strings.ToLower(f.Path), q) {
			continue
		}
		out = append(out, f)
		if len(out) >= limit {
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": out})
}

func (s *Server) handleGetSkills(w http.ResponseWriter, r *http.Request) {
	list := skills.Load(s.targetRoot()).Skills
	writeJSON(w, http.StatusOK, map[string]any{"skills": list})
}

func (s *Server) handleRenameSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name is required"})
		return
	}
	if s.agent != nil {
		if st := s.agent.Store(); st != nil {
			if err := st.Rename(id, req.Name); err != nil {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
				return
			}
		}
		if sess := s.findSession(id); sess != nil {
			sess.Name = req.Name
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": req.Name})
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.agent != nil {
		if st := s.agent.Store(); st != nil {
			if err := st.Delete(id); err != nil {
				writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
				return
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}
