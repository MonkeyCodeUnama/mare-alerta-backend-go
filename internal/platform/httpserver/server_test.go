package httpserver

import (
	"net/http"
	"net/http/httptest"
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
