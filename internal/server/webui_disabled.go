//go:build nowebui

package server

import "net/http"

func (s *Server) handleWebUI(w http.ResponseWriter, _ *http.Request) {
	http.Error(w, "webui disabled in this build (-tags nowebui)", http.StatusNotFound)
}

func (s *Server) handleFavicon(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
