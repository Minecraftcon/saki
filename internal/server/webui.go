package server

import (
	_ "embed"
	"net/http"
)

//go:embed webui/index.html
var webUIHTML []byte

// handleWebUI serves the embedded single-page web UI (see
// webui/index.html). The page is same-origin with the API, so it
// can call /v1/* directly without CORS or configuration.
func (s *Server) handleWebUI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(webUIHTML)
}

func (s *Server) handleFavicon(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
