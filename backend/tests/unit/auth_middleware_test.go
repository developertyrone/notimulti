package unit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/developertyrone/notimulti/internal/api"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/developertyrone/notimulti/tests/testhelpers"
	"github.com/gin-gonic/gin"
)

const (
	mwEnabledKey  = "nm_enabled_key_0123456789abcdefghijklmn"
	mwDisabledKey = "nm_disabled_key_0123456789abcdefghijk"
	mwUnknownKey  = "nm_unknown_key_0123456789abcdefghijklmn"
	mwAdminKey    = "nm_admin_key_0123456789abcdefghijklmnop"
	mwSendOnlyKey = "nm_send_only_key_0123456789abcdefghijkl"
)

type httpResult struct {
	status int
	header http.Header
	body   []byte
}

func newAuthTestServer(t *testing.T, store api.APIKeyStore, authDisabled bool) *httptest.Server {
	t.Helper()

	registry := providers.NewRegistry()
	err := registry.Register(&testhelpers.MockProvider{
		IDFunc:   func() string { return "test-1" },
		TypeFunc: func() string { return "test" },
	})
	if err != nil {
		t.Fatalf("register mock provider: %v", err)
	}

	db, cleanup := testhelpers.SetupTestDB(t)
	t.Cleanup(cleanup)
	if _, err := db.Exec(storage.Schema); err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	repo := storage.NewRepository(db)

	router := api.SetupRouter(registry, repo, nil, "dev", store, authDisabled)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

// newAdminGateTestServer builds a router with a read route and an admin-gated
// write route, mirroring how the provider write endpoints are wired.
func newAdminGateTestServer(t *testing.T, store api.APIKeyStore, authDisabled bool) *httptest.Server {
	t.Helper()

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(api.APIKeyAuthMiddleware(store, authDisabled))

	router.GET("/api/v1/providers", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	router.POST("/api/v1/providers", api.RequireAdmin(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

func performRequest(t *testing.T, method, url, apiKey string, body []byte) httpResult {
	t.Helper()

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	if apiKey != "" {
		req.Header.Set("X-API-Key", apiKey)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("perform request: %v", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Fatalf("close response body: %v", err)
		}
	}()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return httpResult{status: resp.StatusCode, header: resp.Header, body: data}
}

func decodeErrorEnvelope(t *testing.T, body []byte) string {
	t.Helper()

	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode error envelope from %q: %v", string(body), err)
	}
	if len(payload) != 1 {
		t.Fatalf("error envelope has %d fields, want 1: %q", len(payload), string(body))
	}
	message, ok := payload["error"].(string)
	if !ok {
		t.Fatalf("error envelope missing string \"error\": %q", string(body))
	}
	return message
}

func TestGatedRoutesRejectMissingKey(t *testing.T) {
	server := newAuthTestServer(t, testhelpers.NewTestAuthStore(t), false)

	tests := []struct {
		name   string
		method string
		path   string
		body   []byte
	}{
		{name: "send notification", method: http.MethodPost, path: "/api/v1/notifications", body: []byte(`{}`)},
		{name: "notification history", method: http.MethodGet, path: "/api/v1/notifications/history"},
		{name: "notification detail", method: http.MethodGet, path: "/api/v1/notifications/123"},
		{name: "provider list", method: http.MethodGet, path: "/api/v1/providers"},
		{name: "provider detail", method: http.MethodGet, path: "/api/v1/providers/test-1"},
		{name: "provider test", method: http.MethodPost, path: "/api/v1/providers/test-1/test"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := performRequest(t, tt.method, server.URL+tt.path, "", tt.body)

			if result.status != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401; body: %s", result.status, string(result.body))
			}
			if got := result.header.Get("WWW-Authenticate"); got != "X-API-Key" {
				t.Fatalf("WWW-Authenticate = %q, want X-API-Key", got)
			}
			if got := decodeErrorEnvelope(t, result.body); got != "invalid or missing API key" {
				t.Fatalf("error = %q, want invalid or missing API key", got)
			}
		})
	}
}

func TestGatedRoutesAcceptValidKey(t *testing.T) {
	server := newAuthTestServer(t, testhelpers.NewTestAuthStore(t), false)

	tests := []struct {
		name       string
		method     string
		path       string
		body       []byte
		wantStatus int
	}{
		{name: "send notification", method: http.MethodPost, path: "/api/v1/notifications", body: []byte(`{}`), wantStatus: http.StatusBadRequest},
		{name: "notification history", method: http.MethodGet, path: "/api/v1/notifications/history", wantStatus: http.StatusOK},
		{name: "notification detail", method: http.MethodGet, path: "/api/v1/notifications/not-an-int", wantStatus: http.StatusBadRequest},
		{name: "provider list", method: http.MethodGet, path: "/api/v1/providers", wantStatus: http.StatusOK},
		{name: "provider detail", method: http.MethodGet, path: "/api/v1/providers/test-1", wantStatus: http.StatusOK},
		{name: "provider test", method: http.MethodPost, path: "/api/v1/providers/test-1/test", wantStatus: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := performRequest(t, tt.method, server.URL+tt.path, testhelpers.TestAPIKey, tt.body)

			if result.status != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body: %s", result.status, tt.wantStatus, string(result.body))
			}
		})
	}
}

func TestAnonymousRoutesAllowMissingKey(t *testing.T) {
	specPath := filepath.Join(t.TempDir(), "openapi.yaml")
	if err := os.WriteFile(specPath, []byte("openapi: 3.0.0\n"), 0o644); err != nil {
		t.Fatalf("write test OpenAPI spec: %v", err)
	}
	t.Setenv("OPENAPI_SPEC_PATH", specPath)

	server := newAuthTestServer(t, testhelpers.NewTestAuthStore(t), false)

	tests := []struct {
		name string
		path string
	}{
		{name: "health", path: "/api/v1/health"},
		{name: "ready", path: "/api/v1/ready"},
		{name: "docs", path: "/api/v1/docs"},
		{name: "openapi", path: "/api/v1/openapi.yaml"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := performRequest(t, http.MethodGet, server.URL+tt.path, "", nil)

			if result.status != http.StatusOK {
				t.Fatalf("status = %d, want 200 without a key; body: %s", result.status, string(result.body))
			}
		})
	}
}

func TestKeyValidation(t *testing.T) {
	store := testhelpers.NewAuthStore(t, fmt.Sprintf(
		`{"keys":[{"id":"enabled","key":%q,"enabled":true},{"id":"disabled","key":%q,"enabled":false}]}`,
		mwEnabledKey, mwDisabledKey,
	))
	server := newAuthTestServer(t, store, false)

	tests := []struct {
		name       string
		key        string
		wantStatus int
	}{
		{name: "missing key", key: "", wantStatus: http.StatusUnauthorized},
		{name: "unknown key", key: mwUnknownKey, wantStatus: http.StatusUnauthorized},
		{name: "disabled key", key: mwDisabledKey, wantStatus: http.StatusUnauthorized},
		{name: "enabled key", key: mwEnabledKey, wantStatus: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := performRequest(t, http.MethodGet, server.URL+"/api/v1/providers", tt.key, nil)

			if result.status != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body: %s", result.status, tt.wantStatus, string(result.body))
			}
			if tt.wantStatus == http.StatusUnauthorized {
				if got := decodeErrorEnvelope(t, result.body); got != "invalid or missing API key" {
					t.Fatalf("error = %q, want invalid or missing API key", got)
				}
			}
		})
	}
}

func TestZeroConfiguredKeysFailsClosed(t *testing.T) {
	server := newAuthTestServer(t, testhelpers.NewAuthStore(t, ""), false)

	t.Run("gated route returns 503", func(t *testing.T) {
		result := performRequest(t, http.MethodGet, server.URL+"/api/v1/providers", "", nil)

		if result.status != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503; body: %s", result.status, string(result.body))
		}
		want := "no API keys configured; set AUTH_DISABLED=true for local development"
		if got := decodeErrorEnvelope(t, result.body); got != want {
			t.Fatalf("error = %q, want %q", got, want)
		}
	})

	t.Run("any presented key still returns 503", func(t *testing.T) {
		result := performRequest(t, http.MethodGet, server.URL+"/api/v1/providers", mwEnabledKey, nil)

		if result.status != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503; body: %s", result.status, string(result.body))
		}
	})

	t.Run("health stays anonymous", func(t *testing.T) {
		result := performRequest(t, http.MethodGet, server.URL+"/api/v1/health", "", nil)

		if result.status != http.StatusOK {
			t.Fatalf("status = %d, want 200; body: %s", result.status, string(result.body))
		}
	})
}

func TestAuthDisabledAllowsRequestsWithoutKey(t *testing.T) {
	server := newAuthTestServer(t, testhelpers.NewAuthStore(t, ""), true)

	tests := []struct {
		name string
		key  string
	}{
		{name: "no key", key: ""},
		{name: "invalid key", key: mwUnknownKey},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := performRequest(t, http.MethodGet, server.URL+"/api/v1/providers", tt.key, nil)

			if result.status != http.StatusOK {
				t.Fatalf("status = %d, want 200 with AUTH_DISABLED; body: %s", result.status, string(result.body))
			}
		})
	}
}

func TestAdminAuthorityGatesWriteRoutes(t *testing.T) {
	store := testhelpers.NewAuthStore(t, fmt.Sprintf(
		`{"keys":[`+
			`{"id":"admin","key":%q,"enabled":true,"admin":true},`+
			`{"id":"send-only","key":%q,"enabled":true},`+
			`{"id":"disabled-admin","key":%q,"enabled":false,"admin":true}`+
			`]}`,
		mwAdminKey, mwSendOnlyKey, mwDisabledKey,
	))
	server := newAdminGateTestServer(t, store, false)

	tests := []struct {
		name       string
		method     string
		key        string
		wantStatus int
		wantError  string
	}{
		{name: "send-only key may read", method: http.MethodGet, key: mwSendOnlyKey, wantStatus: http.StatusOK},
		{name: "send-only key may not write", method: http.MethodPost, key: mwSendOnlyKey, wantStatus: http.StatusForbidden, wantError: "admin key required"},
		{name: "admin key may read", method: http.MethodGet, key: mwAdminKey, wantStatus: http.StatusOK},
		{name: "admin key may write", method: http.MethodPost, key: mwAdminKey, wantStatus: http.StatusNoContent},
		{name: "missing key stays unauthorized", method: http.MethodPost, key: "", wantStatus: http.StatusUnauthorized, wantError: "invalid or missing API key"},
		{name: "unknown key stays unauthorized", method: http.MethodPost, key: mwUnknownKey, wantStatus: http.StatusUnauthorized, wantError: "invalid or missing API key"},
		{name: "disabled admin key stays unauthorized", method: http.MethodPost, key: mwDisabledKey, wantStatus: http.StatusUnauthorized, wantError: "invalid or missing API key"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := performRequest(t, tt.method, server.URL+"/api/v1/providers", tt.key, nil)

			if result.status != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body: %s", result.status, tt.wantStatus, string(result.body))
			}
			if tt.wantError != "" {
				if got := decodeErrorEnvelope(t, result.body); got != tt.wantError {
					t.Fatalf("error = %q, want %q", got, tt.wantError)
				}
			}
			if tt.wantStatus == http.StatusForbidden {
				if got := result.header.Get("WWW-Authenticate"); got != "" {
					t.Fatalf("WWW-Authenticate = %q on a 403, want empty", got)
				}
			}
			if tt.wantStatus == http.StatusUnauthorized {
				if got := result.header.Get("WWW-Authenticate"); got != "X-API-Key" {
					t.Fatalf("WWW-Authenticate = %q, want X-API-Key", got)
				}
			}
		})
	}
}

func TestAuthDisabledGrantsAdminAuthority(t *testing.T) {
	server := newAdminGateTestServer(t, testhelpers.NewAuthStore(t, ""), true)

	tests := []struct {
		name string
		key  string
	}{
		{name: "no key", key: ""},
		{name: "invalid key", key: mwUnknownKey},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := performRequest(t, http.MethodPost, server.URL+"/api/v1/providers", tt.key, nil)

			if result.status != http.StatusNoContent {
				t.Fatalf("status = %d, want 204 with AUTH_DISABLED; body: %s", result.status, string(result.body))
			}
		})
	}
}

func TestZeroConfiguredKeysRejectWritesWith503(t *testing.T) {
	server := newAdminGateTestServer(t, testhelpers.NewAuthStore(t, ""), false)

	result := performRequest(t, http.MethodPost, server.URL+"/api/v1/providers", mwAdminKey, nil)

	if result.status != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body: %s", result.status, string(result.body))
	}
	want := "no API keys configured; set AUTH_DISABLED=true for local development"
	if got := decodeErrorEnvelope(t, result.body); got != want {
		t.Fatalf("error = %q, want %q", got, want)
	}
}
