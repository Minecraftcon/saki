//go:build !nowebui

package server

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed webui
var webUIFS embed.FS

func (s *Server) handleWebUI(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(webUIFS, "webui")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if r.URL.Path == "/" || r.URL.Path == "/webui" || r.URL.Path == "/webui/" {
		data, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(data)
		return
	}
	http.FileServer(http.FS(sub)).ServeHTTP(w, r)
}

func (s *Server) handleFavicon(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
