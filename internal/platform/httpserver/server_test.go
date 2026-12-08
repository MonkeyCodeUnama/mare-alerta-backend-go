package httpserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MonkeyCodeUnama/mare-alerta-backend-go/internal/platform/config"
)

func TestLiveness(t *testing.T) {
	handler, err := New(nil, config.Config{JWTKey: "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE="})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if got := response.Body.String(); got != "{\"status\":\"UP\"}\n" {
		t.Fatalf("body = %q", got)
	}
}

func TestUnknownRoute(t *testing.T) {
	handler, err := New(nil, config.Config{JWTKey: "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE="})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/not-found", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestOpenAPICompatibilityDocumentHasJavaPathInventory(t *testing.T) {
	handler, err := New(nil, config.Config{JWTKey: "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE="})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v3/api-docs", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	var document struct {
		OpenAPI string                     `json:"openapi"`
		Paths   map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if document.OpenAPI != "3.0.3" {
		t.Fatalf("openapi = %q, want 3.0.3", document.OpenAPI)
	}
	if got := len(document.Paths); got != 53 {
		t.Fatalf("documented path count = %d, want Java inventory count 53", got)
	}
	if _, ok := document.Paths["/ocorrencias"]; !ok {
		t.Fatal("missing occurrences path")
	}

	yamlResponse := httptest.NewRecorder()
	handler.ServeHTTP(yamlResponse, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))
	if yamlResponse.Code != http.StatusOK {
		t.Fatalf("yaml status = %d, want %d", yamlResponse.Code, http.StatusOK)
	}
	if got := strings.Count(yamlResponse.Body.String(), "\n  /"); got != 56 {
		t.Fatalf("YAML documented path count = %d, want 56 (53 API contract paths plus 3 infrastructure paths)", got)
	}
}
