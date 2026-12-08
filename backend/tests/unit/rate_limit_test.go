package unit

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/api"
	"github.com/developertyrone/notimulti/internal/auth"
	"github.com/developertyrone/notimulti/internal/config"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/ratelimit"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/developertyrone/notimulti/tests/testhelpers"
)

const (
	rateLimitKeyA     = "nm_rate_limit_key_a_0123456789abcdef"
	rateLimitKeyB     = "nm_rate_limit_key_b_0123456789abcdef"
	rateLimitAdminKey = "nm_rate_limit_admin_0123456789abcdef"
)

func rateLimitKeysFile() string {
	return fmt.Sprintf(
		`{"keys":[`+
			`{"id":"key-a","key":%q,"enabled":true},`+
			`{"id":"key-b","key":%q,"enabled":true},`+
			`{"id":"admin","key":%q,"enabled":true,"admin":true}`+
			`]}`,
		rateLimitKeyA, rateLimitKeyB, rateLimitAdminKey,
	)
}

type rateLimitHarnessOptions struct {
	authDisabled bool
	limitsFile   string
	writeLimits  bool
	withWriter   bool
	withFrontend bool
}

type rateLimitHarness struct {
	server *httptest.Server
	clock  *fakeClock
	logs   *bytes.Buffer
	db     *sql.DB
}

func newRateLimitHarness(t *testing.T, opts rateLimitHarnessOptions) *rateLimitHarness {
	t.Helper()

	dir := t.TempDir()
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	if !opts.authDisabled {
		keysPath := filepath.Join(dir, auth.KeyFileName)
		if err := os.WriteFile(keysPath, []byte(rateLimitKeysFile()), 0o600); err != nil {
			t.Fatalf("write test key file: %v", err)
		}
	}
	if opts.writeLimits {
		if err := os.WriteFile(filepath.Join(dir, ratelimit.FileName), []byte(opts.limitsFile), 0o600); err != nil {
			t.Fatalf("write rate limits file: %v", err)
		}
	}

	keyStore := auth.NewStore(filepath.Join(dir, auth.KeyFileName), logger)
	if err := keyStore.Reload(); err != nil {
		t.Fatalf("load test keys: %v", err)
	}

	registry := providers.NewRegistry()
	if err := registry.Register(&testhelpers.MockProvider{
		IDFunc:   func() string { return "test-1" },
		TypeFunc: func() string { return "test" },
	}); err != nil {
		t.Fatalf("register mock provider: %v", err)
	}

	db, cleanup := testhelpers.SetupTestDB(t)
	t.Cleanup(cleanup)
	if _, err := db.Exec(storage.Schema); err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	repo := storage.NewRepository(db)

	clock := newFakeClock(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	limiter := ratelimit.NewLimiter(ratelimit.LoadAPIConfig(dir, logger), clock)

	routerOpts := []api.RouterOption{api.WithRateLimiter(limiter)}
	if opts.withWriter {
		routerOpts = append(routerOpts, api.WithProviderWriter(config.NewWriter(dir)))
	}

	router := api.SetupRouter(registry, repo, nil, "dev", keyStore, opts.authDisabled, routerOpts...)

	if opts.withFrontend {
		dist := filepath.Join(dir, "dist")
		if err := os.MkdirAll(filepath.Join(dist, "assets"), 0o755); err != nil {
			t.Fatalf("create frontend dist: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<html></html>"), 0o600); err != nil {
			t.Fatalf("write frontend index: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dist, "assets", "app.js"), []byte("console.log('hi')"), 0o600); err != nil {
			t.Fatalf("write frontend asset: %v", err)
		}
		api.ServeFrontendFromDisk(router, dist)
	}

	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	return &rateLimitHarness{server: server, clock: clock, logs: &logs, db: db}
}

func (h *rateLimitHarness) do(t *testing.T, method, path, apiKey string, body []byte) httpResult {
	t.Helper()
	return performRequest(t, method, h.server.URL+path, apiKey, body)
}

func requireRateLimitStatus(t *testing.T, result httpResult, want int) {
	t.Helper()
	if result.status != want {
		t.Fatalf("status = %d, want %d; body: %s", result.status, want, string(result.body))
	}
}

func decodeRateLimitBody(t *testing.T, body []byte) map[string]interface{} {
	t.Helper()
	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode rate limit body from %q: %v", string(body), err)
	}
	return payload
}

func TestRateLimitAdmitsQuotaThenRefuses(t *testing.T) {
	// 60 requests/minute with a burst of 3: the burst admits the first three,
	// one token refills per second, and the 63rd request (N+B) is still
	// admitted. The 64th finds the bucket empty.
	h := newRateLimitHarness(t, rateLimitHarnessOptions{
		writeLimits: true,
		limitsFile:  `{"api":{"default":{"requests_per_minute":60,"burst":3}}}`,
	})

	for i := 0; i < 3; i++ {
		requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil), http.StatusOK)
	}

	for i := 0; i < 60; i++ {
		h.clock.Advance(time.Second)
		requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil), http.StatusOK)
	}

	result := h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil)
	requireRateLimitStatus(t, result, http.StatusTooManyRequests)
	if got := result.header.Get("Retry-After"); got != "1" {
		t.Fatalf("Retry-After = %q, want 1", got)
	}
	if got := result.header.Get("X-RateLimit-Limit"); got != "60" {
		t.Fatalf("X-RateLimit-Limit = %q, want 60", got)
	}
	if got := result.header.Get("X-RateLimit-Remaining"); got != "0" {
		t.Fatalf("X-RateLimit-Remaining = %q, want 0", got)
	}

	payload := decodeRateLimitBody(t, result.body)
	if got, ok := payload["error"].(string); !ok || got != "rate limit exceeded" {
		t.Fatalf("error = %v, want rate limit exceeded; body: %s", payload["error"], string(result.body))
	}
	if got, ok := payload["retry_after_seconds"].(float64); !ok || got != 1 {
		t.Fatalf("retry_after_seconds = %v, want 1; body: %s", payload["retry_after_seconds"], string(result.body))
	}
}

func TestRateLimitRefillsWhenClockAdvances(t *testing.T) {
	h := newRateLimitHarness(t, rateLimitHarnessOptions{
		writeLimits: true,
		limitsFile:  `{"api":{"default":{"requests_per_minute":60,"burst":1}}}`,
	})

	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil), http.StatusOK)
	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil), http.StatusTooManyRequests)

	h.clock.Advance(time.Second)
	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil), http.StatusOK)
}

func TestRateLimitKeysHaveIndependentBuckets(t *testing.T) {
	h := newRateLimitHarness(t, rateLimitHarnessOptions{
		writeLimits: true,
		limitsFile:  `{"api":{"default":{"requests_per_minute":60,"burst":1}}}`,
	})

	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil), http.StatusOK)
	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyB, nil), http.StatusOK)
	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil), http.StatusTooManyRequests)
	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyB, nil), http.StatusTooManyRequests)
}

func TestRateLimitUsesPerKeyOverride(t *testing.T) {
	h := newRateLimitHarness(t, rateLimitHarnessOptions{
		writeLimits: true,
		limitsFile: `{"api":{` +
			`"default":{"requests_per_minute":60,"burst":5},` +
			`"keys":{"key-a":{"requests_per_minute":60,"burst":1}}` +
			`}}`,
	})

	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil), http.StatusOK)
	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil), http.StatusTooManyRequests)
	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyB, nil), http.StatusOK)
}

func TestRateLimitReportsRemainingAllowance(t *testing.T) {
	h := newRateLimitHarness(t, rateLimitHarnessOptions{
		writeLimits: true,
		limitsFile:  `{"api":{"default":{"requests_per_minute":60,"burst":3}}}`,
	})

	wantRemaining := []string{"2", "1", "0"}
	for i, want := range wantRemaining {
		result := h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil)
		requireRateLimitStatus(t, result, http.StatusOK)
		if got := result.header.Get("X-RateLimit-Limit"); got != "60" {
			t.Fatalf("request %d X-RateLimit-Limit = %q, want 60", i+1, got)
		}
		if got := result.header.Get("X-RateLimit-Remaining"); got != want {
			t.Fatalf("request %d X-RateLimit-Remaining = %q, want %q", i+1, got, want)
		}
	}
}

func TestRateLimitExemptsAnonymousAndStaticPaths(t *testing.T) {
	specPath := filepath.Join(t.TempDir(), "openapi.yaml")
	if err := os.WriteFile(specPath, []byte("openapi: 3.0.0\n"), 0o644); err != nil {
		t.Fatalf("write test OpenAPI spec: %v", err)
	}
	t.Setenv("OPENAPI_SPEC_PATH", specPath)

	h := newRateLimitHarness(t, rateLimitHarnessOptions{
		writeLimits:  true,
		limitsFile:   `{"api":{"default":{"requests_per_minute":60,"burst":1}}}`,
		withFrontend: true,
	})

	// Exhaust the caller's bucket.
	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil), http.StatusOK)
	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil), http.StatusTooManyRequests)

	exempt := []struct {
		name string
		path string
	}{
		{name: "health", path: "/api/v1/health"},
		{name: "ready", path: "/api/v1/ready"},
		{name: "docs", path: "/api/v1/docs"},
		{name: "openapi", path: "/api/v1/openapi.yaml"},
		{name: "static asset", path: "/assets/app.js"},
	}

	for _, tt := range exempt {
		t.Run(tt.name, func(t *testing.T) {
			result := h.do(t, http.MethodGet, tt.path, "", nil)
			requireRateLimitStatus(t, result, http.StatusOK)

			// An exempt request must not have refilled the caller's bucket.
			after := h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil)
			requireRateLimitStatus(t, after, http.StatusTooManyRequests)
		})
	}
}

func TestRateLimitCountsAdminWritesAndProviderTests(t *testing.T) {
	createBody := []byte(`{"id":"new-provider","type":"telegram","enabled":true,` +
		`"config":{"bot_token":"123456:ABCDEF","default_chat_id":"12345678"}}`)

	tests := []struct {
		name       string
		method     string
		path       string
		apiKey     string
		body       []byte
		wantStatus int
	}{
		{
			name:       "admin provider write",
			method:     http.MethodPost,
			path:       "/api/v1/providers",
			apiKey:     rateLimitAdminKey,
			body:       createBody,
			wantStatus: http.StatusCreated,
		},
		{
			name:       "provider test send",
			method:     http.MethodPost,
			path:       "/api/v1/providers/test-1/test",
			apiKey:     rateLimitAdminKey,
			wantStatus: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newRateLimitHarness(t, rateLimitHarnessOptions{
				writeLimits: true,
				limitsFile:  `{"api":{"default":{"requests_per_minute":60,"burst":1}}}`,
				withWriter:  tt.method == http.MethodPost && tt.path == "/api/v1/providers",
			})

			requireRateLimitStatus(t, h.do(t, tt.method, tt.path, tt.apiKey, tt.body), tt.wantStatus)

			// The privileged-looking request spent the only token, so the
			// next gated request is refused regardless of its authority.
			result := h.do(t, http.MethodGet, "/api/v1/providers", rateLimitAdminKey, nil)
			requireRateLimitStatus(t, result, http.StatusTooManyRequests)
		})
	}
}

func TestRateLimitMissingFileUsesDocumentedDefaults(t *testing.T) {
	h := newRateLimitHarness(t, rateLimitHarnessOptions{})

	for i := 0; i < 10; i++ {
		result := h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil)
		requireRateLimitStatus(t, result, http.StatusOK)
		if got := result.header.Get("X-RateLimit-Limit"); got != "60" {
			t.Fatalf("request %d X-RateLimit-Limit = %q, want default 60", i+1, got)
		}
	}

	result := h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil)
	requireRateLimitStatus(t, result, http.StatusTooManyRequests)
	if got := result.header.Get("Retry-After"); got != "1" {
		t.Fatalf("Retry-After = %q, want 1", got)
	}
}

func TestRateLimitInvalidFileFallsBackToDefaultsNotDisabled(t *testing.T) {
	h := newRateLimitHarness(t, rateLimitHarnessOptions{
		writeLimits: true,
		limitsFile:  `{"api":{"default":{"requests_per_minute":0,"burst":10}}}`,
	})

	if !strings.Contains(h.logs.String(), `"level":"ERROR"`) {
		t.Fatalf("invalid rate limits file was not logged at error level: %s", h.logs.String())
	}

	for i := 0; i < 10; i++ {
		requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil), http.StatusOK)
	}
	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", rateLimitKeyA, nil), http.StatusTooManyRequests)
}

func TestRateLimitAuthDisabledUsesAnonymousSubject(t *testing.T) {
	h := newRateLimitHarness(t, rateLimitHarnessOptions{
		authDisabled: true,
		writeLimits:  true,
		limitsFile:   `{"api":{"default":{"requests_per_minute":60,"burst":1}}}`,
	})

	// Different presented keys share the synthetic anonymous subject, so the
	// second request is refused even though it carries a different header.
	requireRateLimitStatus(t, h.do(t, http.MethodGet, "/api/v1/providers", "first-client-key", nil), http.StatusOK)
	result := h.do(t, http.MethodGet, "/api/v1/providers", "second-client-key", nil)
	requireRateLimitStatus(t, result, http.StatusTooManyRequests)
}

func TestRateLimitRefusesBeforeHandlerRuns(t *testing.T) {
	h := newRateLimitHarness(t, rateLimitHarnessOptions{
		writeLimits: true,
		limitsFile:  `{"api":{"default":{"requests_per_minute":60,"burst":1}}}`,
	})

	body := []byte(`{"provider_id":"test-1","recipient":"12345678","message":"hello"}`)
	requireRateLimitStatus(t, h.do(t, http.MethodPost, "/api/v1/notifications", rateLimitKeyA, body), http.StatusCreated)

	result := h.do(t, http.MethodPost, "/api/v1/notifications", rateLimitKeyA, body)
	requireRateLimitStatus(t, result, http.StatusTooManyRequests)

	var count int
	if err := h.db.QueryRow(`SELECT COUNT(*) FROM notification_logs`).Scan(&count); err != nil {
		t.Fatalf("count notification rows: %v", err)
	}
	if count != 1 {
		t.Fatalf("notification rows = %d, want 1; the refused request must not reach the handler", count)
	}
}

func TestLimiterAllowsExactlyBurstUnderConcurrency(t *testing.T) {
	cfg := ratelimit.APIConfig{
		Default: ratelimit.Limit{RequestsPerMinute: 60, Burst: 5},
	}
	limiter := ratelimit.NewLimiter(cfg, newFakeClock(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)))

	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if limiter.Allow("shared-subject").Allowed {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()

	if got := int(allowed.Load()); got != 5 {
		t.Fatalf("allowed = %d, want exactly the burst 5", got)
	}
}

func TestLimiterRetryAfterCountsDownAsClockAdvances(t *testing.T) {
	cfg := ratelimit.APIConfig{
		Default: ratelimit.Limit{RequestsPerMinute: 30, Burst: 1},
	}
	clock := newFakeClock(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	limiter := ratelimit.NewLimiter(cfg, clock)

	if decision := limiter.Allow("key-a"); !decision.Allowed {
		t.Fatal("first request was refused, want allowed")
	}

	decision := limiter.Allow("key-a")
	if decision.Allowed {
		t.Fatal("second request was allowed with an empty bucket")
	}
	if decision.RetryAfter != 2*time.Second {
		t.Fatalf("RetryAfter = %v, want 2s at 30 requests/minute", decision.RetryAfter)
	}

	clock.Advance(time.Second)
	decision = limiter.Allow("key-a")
	if decision.Allowed {
		t.Fatal("request was allowed after only one of the two needed seconds")
	}
	if decision.RetryAfter != time.Second {
		t.Fatalf("RetryAfter = %v, want 1s after one second elapsed", decision.RetryAfter)
	}

	clock.Advance(time.Second)
	if decision := limiter.Allow("key-a"); !decision.Allowed {
		t.Fatal("request was refused after the bucket refilled")
	}
}
