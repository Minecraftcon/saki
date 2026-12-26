package server

import (
	"net/http"
	"os"
	"path/filepath"
)

func resolveWebUIDir() string {
	var candidates []string
	if env := os.Getenv("SAKI_WEBUI_DIR"); env != "" {
		candidates = append(candidates, env)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "webui"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".saki", "webui"))
	}
	candidates = append(candidates, filepath.Join("internal", "server", "webui"))

	for _, dir := range candidates {
		if st, err := os.Stat(filepath.Join(dir, "index.html")); err == nil && !st.IsDir() {
			return dir
		}
	}
	return ""
}

func (s *Server) handleWebUI(w http.ResponseWriter, r *http.Request) {
	dir := resolveWebUIDir()
	if dir == "" {
		http.Error(w, "webui directory not found (place webui/ next to saki binary, in ~/.saki/webui, or set SAKI_WEBUI_DIR)", http.StatusNotFound)
		return
	}
	if r.URL.Path == "/" || r.URL.Path == "/webui" || r.URL.Path == "/webui/" {
		data, err := os.ReadFile(filepath.Join(dir, "index.html"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(data)
		return
	}
	if r.URL.Path == "/saki-adapter.js" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.FileServer(http.Dir(dir)).ServeHTTP(w, r)
}

func (s *Server) handleFavicon(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
