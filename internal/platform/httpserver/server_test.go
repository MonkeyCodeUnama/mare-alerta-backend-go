package httpserver

import (
	"bytes"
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

func TestOpenAPIDocumentsExposeAnnotatedAPI(t *testing.T) {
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
		OpenAPI string `json:"openapi"`
		Info    struct {
			Title string `json:"title"`
		} `json:"info"`
		Tags []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"tags"`
		Paths map[string]map[string]struct {
			Summary   string                     `json:"summary"`
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if document.OpenAPI != "3.1.0" {
		t.Fatalf("openapi = %q, want 3.1.0", document.OpenAPI)
	}
	if got := len(document.Paths); got != 53 {
		t.Fatalf("documented path count = %d, want 53", got)
	}
	if document.Info.Title != "Maré Alerta API" {
		t.Fatalf("OpenAPI title = %q", document.Info.Title)
	}
	if len(document.Tags) != 9 {
		t.Fatalf("documented tag count = %d, want 9", len(document.Tags))
	}
	if len(document.Components.Schemas) != 30 {
		t.Fatalf("documented schema count = %d, want 30", len(document.Components.Schemas))
	}
	if got := document.Paths["/auth/login"]["post"].Summary; got != "Realizar login e obter par de tokens (Access + Refresh)" {
		t.Fatalf("login summary = %q", got)
	}
	if len(document.Paths["/auth/login"]["post"].Responses) != 2 {
		t.Fatalf("login response count = %d, want 2", len(document.Paths["/auth/login"]["post"].Responses))
	}
	if strings.Contains(response.Body.String(), "Java") {
		t.Fatal("OpenAPI JSON contains a reference to another backend")
	}
	if _, ok := document.Paths["/ocorrencias"]; !ok {
		t.Fatal("missing occurrences path")
	}

	yamlResponse := httptest.NewRecorder()
	handler.ServeHTTP(yamlResponse, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))
	if yamlResponse.Code != http.StatusOK {
		t.Fatalf("yaml status = %d, want %d", yamlResponse.Code, http.StatusOK)
	}
	if !bytes.Equal(yamlResponse.Body.Bytes(), response.Body.Bytes()) {
		t.Fatal("OpenAPI JSON and YAML endpoints expose different documents")
	}
	if strings.Contains(yamlResponse.Body.String(), "Java") {
		t.Fatal("OpenAPI YAML contains a reference to another backend")
	}
}
