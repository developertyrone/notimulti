package unit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/api"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/tests/testhelpers"
	"github.com/gin-gonic/gin"
)

// panicStatusProvider fails the test if any handler performs a live status
// probe. Registration must not probe either.
type panicStatusProvider struct {
	id           string
	providerType string
}

func (p *panicStatusProvider) Send(context.Context, *providers.Notification) error { return nil }

func (p *panicStatusProvider) GetStatus() *providers.ProviderStatus {
	panic("GetStatus must not be called while serving provider GET endpoints")
}

func (p *panicStatusProvider) GetID() string { return p.id }

func (p *panicStatusProvider) GetType() string { return p.providerType }

func (p *panicStatusProvider) Close() error { return nil }

func (p *panicStatusProvider) GetTestRecipient() (string, error) { return "test@example.com", nil }

func (p *panicStatusProvider) Test(context.Context) error { return nil }

func TestProviderGetEndpointsServeCacheWithoutProbing(t *testing.T) {
	gin.SetMode(gin.TestMode)

	registry := providers.NewRegistry()
	if err := registry.Register(&panicStatusProvider{id: "panic", providerType: "email"}); err != nil {
		t.Fatalf("Register() failed: %v", err)
	}

	checkedAt := time.Date(2026, 12, 3, 10, 15, 30, 0, time.UTC)
	lastTestAt := checkedAt.Add(-time.Minute)
	status := &providers.ProviderStatus{
		Status:         providers.StatusError,
		LastUpdated:    checkedAt,
		ErrorMessage:   "SMTP connectivity check failed",
		ConfigChecksum: "checksum-1",
		LastTestAt:     &lastTestAt,
		LastTestStatus: "failed",
	}
	if err := registry.UpdateCachedStatus("panic", status, checkedAt); err != nil {
		t.Fatalf("UpdateCachedStatus() failed: %v", err)
	}

	tests := []struct {
		name   string
		route  string
		handle gin.HandlerFunc
		path   string
	}{
		{
			name:   "list providers",
			route:  "/api/v1/providers",
			handle: api.HandleGetProviders(registry),
			path:   "/api/v1/providers",
		},
		{
			name:   "provider detail",
			route:  "/api/v1/providers/:id",
			handle: api.HandleGetProvider(registry),
			path:   "/api/v1/providers/panic",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := gin.New()
			router.GET(tt.route, tt.handle)

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			router.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
			}

			var body map[string]interface{}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("failed to parse response: %v", err)
			}

			providerBody := body
			if tt.name == "list providers" {
				list, ok := body["providers"].([]interface{})
				if !ok || len(list) != 1 {
					t.Fatalf("providers = %v, want one entry", body["providers"])
				}
				providerBody = list[0].(map[string]interface{})
			}

			if providerBody["status"] != providers.StatusError {
				t.Fatalf("status = %v, want %q", providerBody["status"], providers.StatusError)
			}
			if providerBody["error_message"] != "SMTP connectivity check failed" {
				t.Fatalf("error_message = %v, want the cached error", providerBody["error_message"])
			}
			if providerBody["status_checked_at"] != checkedAt.Format(time.RFC3339) {
				t.Fatalf("status_checked_at = %v, want %s", providerBody["status_checked_at"], checkedAt.Format(time.RFC3339))
			}
			if tt.name == "provider detail" && providerBody["config_checksum"] != "checksum-1" {
				t.Fatalf("config_checksum = %v, want checksum-1", providerBody["config_checksum"])
			}
		})
	}
}

func TestProviderGetEndpointsReturnInitializingBeforeFirstCheck(t *testing.T) {
	gin.SetMode(gin.TestMode)

	registry := providers.NewRegistry()
	if err := registry.Register(&panicStatusProvider{id: "panic", providerType: "telegram"}); err != nil {
		t.Fatalf("Register() failed: %v", err)
	}

	router := gin.New()
	router.GET("/api/v1/providers", api.HandleGetProviders(registry))
	router.GET("/api/v1/providers/:id", api.HandleGetProvider(registry))

	for _, path := range []string{"/api/v1/providers", "/api/v1/providers/panic"} {
		t.Run(path, func(t *testing.T) {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", w.Code)
			}

			var body map[string]interface{}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("failed to parse response: %v", err)
			}

			providerBody := body
			if path == "/api/v1/providers" {
				providerBody = body["providers"].([]interface{})[0].(map[string]interface{})
			}

			if providerBody["status"] != providers.StatusInitializing {
				t.Fatalf("status = %v, want %q", providerBody["status"], providers.StatusInitializing)
			}
			if _, ok := providerBody["status_checked_at"]; ok {
				t.Fatalf("status_checked_at should be omitted before the first check: %v", providerBody["status_checked_at"])
			}
		})
	}
}

func TestHandleTestProviderUpdatesCacheImmediately(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name           string
		testErr        error
		wantResult     string
		wantStatus     string
		wantTestStatus string
		wantError      string
	}{
		{
			name:           "successful test marks provider active",
			wantResult:     "success",
			wantStatus:     providers.StatusActive,
			wantTestStatus: "success",
		},
		{
			name:           "failed test marks provider error",
			testErr:        errors.New("dial tcp: connection refused"),
			wantResult:     "failed",
			wantStatus:     providers.StatusError,
			wantTestStatus: "failed",
			wantError:      "dial tcp: connection refused",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			registry := providers.NewRegistry()
			mock := &testhelpers.MockProvider{
				IDFunc:   func() string { return "provider-1" },
				TypeFunc: func() string { return "email" },
				TestFunc: func(context.Context) error { return tt.testErr },
			}
			if err := registry.Register(mock); err != nil {
				t.Fatalf("Register() failed: %v", err)
			}

			router := gin.New()
			router.POST("/api/v1/providers/:id/test", api.HandleTestProvider(registry, nil))

			before := time.Now()
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/providers/provider-1/test", nil))
			after := time.Now()

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
			}

			var body map[string]interface{}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("failed to parse response: %v", err)
			}
			if body["result"] != tt.wantResult {
				t.Fatalf("result = %v, want %q", body["result"], tt.wantResult)
			}

			cached, err := registry.CachedStatus("provider-1")
			if err != nil {
				t.Fatalf("CachedStatus() failed: %v", err)
			}
			if cached.Status.Status != tt.wantStatus {
				t.Fatalf("cached status = %q, want %q", cached.Status.Status, tt.wantStatus)
			}
			if cached.Status.LastTestStatus != tt.wantTestStatus {
				t.Fatalf("cached last_test_status = %q, want %q", cached.Status.LastTestStatus, tt.wantTestStatus)
			}
			if cached.Status.LastTestAt == nil {
				t.Fatal("cached last_test_at is nil, want the test time")
			}
			if cached.Status.LastTestAt.Before(before) || cached.Status.LastTestAt.After(after) {
				t.Fatalf("cached last_test_at = %v, want between %v and %v", cached.Status.LastTestAt, before, after)
			}
			if tt.wantError != "" && cached.Status.ErrorMessage != tt.wantError {
				t.Fatalf("cached error_message = %q, want %q", cached.Status.ErrorMessage, tt.wantError)
			}
			if cached.CheckedAt.IsZero() {
				t.Fatal("cached status_checked_at is zero, want the test time")
			}

			// The test result must also gate the rate limit without a live probe.
			w = httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/providers/provider-1/test", nil))
			if w.Code != http.StatusTooManyRequests {
				t.Fatalf("second test status = %d, want 429 from the updated cache; body: %s", w.Code, w.Body.String())
			}
		})
	}
}
