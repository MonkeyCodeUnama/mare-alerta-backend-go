package httpserver

import (
	_ "embed"
	"net/http"
)

//go:embed openapi.json
var openAPIDocument []byte

func (s *Server) openapiJSON(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(openAPIDocument)
}

func completeOpenAPIYAML() []byte {
	// JSON is valid YAML 1.2, so both documentation routes serve the same contract.
	return openAPIDocument
}
