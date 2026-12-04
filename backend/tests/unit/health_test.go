package unit

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/developertyrone/notimulti/internal/api"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/tests/testhelpers"
)

func TestHealthCheckReportsVersion(t *testing.T) {
	tests := []struct {
		name    string
		version string
	}{
		{name: "injected build version", version: "v1.2.3"},
		{name: "development default", version: "dev"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			registry := providers.NewRegistry()
			router := api.SetupRouter(registry, nil, nil, tt.version, testhelpers.NewTestAuthStore(t), false)

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
			router.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d", w.Code)
			}

			var body api.HealthResponse
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("failed to parse response: %v", err)
			}
			if body.Version != tt.version {
				t.Fatalf("version = %q, want %q", body.Version, tt.version)
			}
			if body.Status != "ok" {
				t.Fatalf("status = %q, want %q", body.Status, "ok")
			}
		})
	}
}
