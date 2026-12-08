package unit

import (
	"bytes"
	"context"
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
	"github.com/developertyrone/notimulti/internal/config"
	"github.com/developertyrone/notimulti/internal/delivery"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/ratelimit"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/developertyrone/notimulti/tests/testhelpers"
)

// syncBuffer is an io.Writer safe for a slog handler shared with worker
// goroutines. Reading the deferral log while a worker writes it must not race.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func insertPendingForProvider(t *testing.T, repo *storage.Repository, providerID string, at time.Time) int64 {
	t.Helper()

	id, err := repo.InsertPendingNotification(context.Background(), &providers.Notification{
		ProviderID: providerID,
		Recipient:  "user@example.com",
		Message:    "rate limited",
		Priority:   providers.PriorityNormal,
		Timestamp:  at,
	}, "email")
	if err != nil {
		t.Fatalf("insert pending notification for %s: %v", providerID, err)
	}
	return id
}

func startSendRatePipeline(t *testing.T, repo *storage.Repository, registry *providers.Registry, clock *fakeClock, limiter *ratelimit.Limiter, logger *slog.Logger) *delivery.Pipeline {
	t.Helper()

	if logger == nil {
		logger = testDeliveryLogger()
	}
	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:           1,
		Capacity:          8,
		Logger:            logger,
		Clock:             clock,
		SendRateLimiter:   limiter,
		SchedulerInterval: time.Hour,
	})
	pipeline.Start(context.Background())
	t.Cleanup(pipeline.Stop)
	return pipeline
}

// waitForNextAttemptAfter waits until the row carries a schedule later than
// after, which is the visible evidence of a deferral.
func waitForNextAttemptAfter(t *testing.T, repo *storage.Repository, id int64, after time.Time) *storage.NotificationLogEntry {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for {
		entry, err := repo.GetNotificationByID(context.Background(), int(id))
		if err != nil {
			t.Fatalf("GetNotificationByID(%d): %v", id, err)
		}
		if entry == nil {
			t.Fatalf("notification %d disappeared", id)
		}
		if entry.NextAttemptAt.Valid {
			next, err := time.Parse(time.RFC3339Nano, entry.NextAttemptAt.String)
			if err == nil && next.After(after) {
				return entry
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("notification %d next_attempt_at = %+v after 5s, want a schedule after %s",
				id, entry.NextAttemptAt, after)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitForLogContaining(t *testing.T, logs *syncBuffer, substr string) string {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for {
		output := logs.String()
		if strings.Contains(output, substr) {
			return output
		}
		if time.Now().After(deadline) {
			t.Fatalf("log output does not contain %q: %s", substr, output)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestProviderSendRateDefersSecondNotificationWithoutSpendingAttempt is the
// regression test for the feature invariant: an exhausted provider bucket
// reschedules the notification and charges neither an attempt nor a failure.
func TestProviderSendRateDefersSecondNotificationWithoutSpendingAttempt(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)
	logs := &syncBuffer{}
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo}))

	var calls atomic.Int32
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, &testhelpers.MockProvider{
		IDFunc:   func() string { return "throttled" },
		TypeFunc: func() string { return "email" },
		SendFunc: func(context.Context, *providers.Notification) error {
			calls.Add(1)
			return nil
		},
	})

	limiter := ratelimit.NewProviderLimiter(ratelimit.ProvidersConfig{
		Default: ratelimit.SendLimit{SendsPerMinute: 1, Burst: 1},
	}, clock)
	pipeline := startSendRatePipeline(t, repo, registry, clock, limiter, logger)

	first := insertPendingForProvider(t, repo, "throttled", base)
	second := insertPendingForProvider(t, repo, "throttled", base)

	if !pipeline.Enqueue(first) {
		t.Fatal("Enqueue rejected the first notification")
	}
	waitForNotificationState(t, repo, first, storage.StatusSent, 1)

	if !pipeline.Enqueue(second) {
		t.Fatal("Enqueue rejected the second notification")
	}

	deferred := waitForNextAttemptAfter(t, repo, second, base)
	if deferred.Status != storage.StatusPending {
		t.Fatalf("status = %q, want %q after a deferral", deferred.Status, storage.StatusPending)
	}
	if deferred.Attempts != 0 {
		t.Fatalf("attempts = %d, want 0: a deferral must not spend an attempt", deferred.Attempts)
	}
	if deferred.ErrorMessage.Valid && deferred.ErrorMessage.String != "" {
		t.Fatalf("error_message = %q, want empty: a deferral is not a failure", deferred.ErrorMessage.String)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("provider Send calls = %d, want 1 while the second send is deferred", got)
	}

	next, err := time.Parse(time.RFC3339Nano, deferred.NextAttemptAt.String)
	if err != nil {
		t.Fatalf("parse next_attempt_at %q: %v", deferred.NextAttemptAt.String, err)
	}
	if want := base.Add(time.Minute); !next.Equal(want) {
		t.Fatalf("next_attempt_at = %s, want %s for 1 send/minute", next, want)
	}

	output := waitForLogContaining(t, logs, "notification deferred by provider send rate limit")
	for _, want := range []string{
		`"level":"INFO"`,
		`"provider_id":"throttled"`,
		`"wait":"1m0s"`,
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("deferral log missing %s: %s", want, output)
		}
	}

	clock.Advance(time.Minute)
	if _, err := pipeline.Tick(context.Background()); err != nil {
		t.Fatalf("Tick after the deferral: %v", err)
	}

	delivered := waitForNotificationState(t, repo, second, storage.StatusSent, 1)
	if delivered.NextAttemptAt.Valid {
		t.Fatalf("next_attempt_at = %+v, want NULL after delivery", delivered.NextAttemptAt)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("provider Send calls = %d, want 2 after the deferred send ran", got)
	}
}

func TestProviderSendRateDefersRetryingRowWithoutChangingStatusOrAttempts(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)
	logs := &syncBuffer{}
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo}))

	var calls atomic.Int32
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, &testhelpers.MockProvider{
		IDFunc:   func() string { return "retry-provider" },
		TypeFunc: func() string { return "email" },
		SendFunc: func(context.Context, *providers.Notification) error {
			calls.Add(1)
			return nil
		},
	})

	limiter := ratelimit.NewProviderLimiter(ratelimit.ProvidersConfig{
		Default: ratelimit.SendLimit{SendsPerMinute: 1, Burst: 1},
	}, clock)

	id := insertScheduledRow(t, db, repo, storage.StatusRetrying, base.Add(-time.Minute), 1, timePtr(base))
	if _, err := db.Exec(`UPDATE notification_logs SET error_message = ? WHERE id = ?`, "previous failure", id); err != nil {
		t.Fatalf("seed previous error message: %v", err)
	}

	// The bucket is already empty when the due row reaches the worker.
	if decision := limiter.Allow("retry-provider"); !decision.Allowed {
		t.Fatal("seeding the provider bucket did not spend its only token")
	}

	pipeline := startSendRatePipeline(t, repo, registry, clock, limiter, logger)
	if !pipeline.Enqueue(id) {
		t.Fatal("Enqueue rejected the due retrying row")
	}

	deferred := waitForNextAttemptAfter(t, repo, id, base)
	if deferred.Status != storage.StatusRetrying {
		t.Fatalf("status = %q, want %q: a deferral must not change the status", deferred.Status, storage.StatusRetrying)
	}
	if deferred.Attempts != 1 {
		t.Fatalf("attempts = %d, want 1: a deferral must not spend an attempt", deferred.Attempts)
	}
	if deferred.ErrorMessage.String != "previous failure" {
		t.Fatalf("error_message = %q, want the prior failure preserved", deferred.ErrorMessage.String)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("provider Send calls = %d, want 0 while deferred", got)
	}

	clock.Advance(time.Minute)
	if _, err := pipeline.Tick(context.Background()); err != nil {
		t.Fatalf("Tick after the deferral: %v", err)
	}

	delivered := waitForNotificationState(t, repo, id, storage.StatusSent, 2)
	if delivered.ErrorMessage.Valid {
		t.Fatalf("error_message = %q, want cleared after delivery", delivered.ErrorMessage.String)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("provider Send calls = %d, want 1 after the deferred send ran", got)
	}
}

func TestProviderSendRateAndRetryBudgetAreIndependent(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)

	provider, calls, _ := scriptedProvider("flaky", fmt.Errorf("smtp is down"))
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, provider)

	limiter := ratelimit.NewProviderLimiter(ratelimit.ProvidersConfig{
		Default: ratelimit.SendLimit{SendsPerMinute: 60, Burst: 10},
	}, clock)
	pipeline := startSendRatePipeline(t, repo, registry, clock, limiter, nil)

	id := insertPendingForProvider(t, repo, "flaky", base)
	if !pipeline.Enqueue(id) {
		t.Fatal("Enqueue rejected the pending notification")
	}

	waitForNotificationState(t, repo, id, storage.StatusRetrying, 1)
	if got := calls.Load(); got != 1 {
		t.Fatalf("provider Send calls = %d, want 1", got)
	}
	// A genuinely failing send spends a token as well as an attempt.
	if got := limiter.Peek("flaky").Remaining; got != 9 {
		t.Fatalf("remaining tokens = %d, want 9 after one failed send from a burst of 10", got)
	}

	// The retry is due long before the next token would matter; the retry
	// budget still advances normally.
	clock.Advance(time.Minute)
	if _, err := pipeline.Tick(context.Background()); err != nil {
		t.Fatalf("Tick for the retry: %v", err)
	}

	waitForNotificationState(t, repo, id, storage.StatusRetrying, 2)
	if got := calls.Load(); got != 2 {
		t.Fatalf("provider Send calls = %d, want 2", got)
	}
	if got := limiter.Peek("flaky").Remaining; got != 9 {
		t.Fatalf("remaining tokens = %d, want 9 after the refill and second failed send", got)
	}
}

func TestProviderSendRateThrottlesOnlyTheLimitedProvider(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)

	var telegramCalls atomic.Int32
	var emailCalls atomic.Int32
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, &testhelpers.MockProvider{
		IDFunc:   func() string { return "telegram-alerts" },
		TypeFunc: func() string { return "telegram" },
		SendFunc: func(context.Context, *providers.Notification) error {
			telegramCalls.Add(1)
			return nil
		},
	})
	registerDeliveryProvider(t, registry, &testhelpers.MockProvider{
		IDFunc:   func() string { return "email-main" },
		TypeFunc: func() string { return "email" },
		SendFunc: func(context.Context, *providers.Notification) error {
			emailCalls.Add(1)
			return nil
		},
	})

	limiter := ratelimit.NewProviderLimiter(ratelimit.ProvidersConfig{
		Default: ratelimit.SendLimit{SendsPerMinute: 60, Burst: 10},
		Instances: map[string]ratelimit.SendLimit{
			"telegram-alerts": {SendsPerMinute: 1, Burst: 1},
		},
	}, clock)
	pipeline := startSendRatePipeline(t, repo, registry, clock, limiter, nil)

	telegramFirst := insertPendingForProvider(t, repo, "telegram-alerts", base)
	telegramSecond := insertPendingForProvider(t, repo, "telegram-alerts", base)
	email := insertPendingForProvider(t, repo, "email-main", base)

	if !pipeline.Enqueue(telegramFirst) {
		t.Fatal("Enqueue rejected the first telegram notification")
	}
	waitForNotificationState(t, repo, telegramFirst, storage.StatusSent, 1)

	if !pipeline.Enqueue(telegramSecond) {
		t.Fatal("Enqueue rejected the second telegram notification")
	}
	if !pipeline.Enqueue(email) {
		t.Fatal("Enqueue rejected the email notification")
	}

	waitForNotificationState(t, repo, email, storage.StatusSent, 1)
	deferred := waitForNextAttemptAfter(t, repo, telegramSecond, base)
	if deferred.Status != storage.StatusPending || deferred.Attempts != 0 {
		t.Fatalf("telegram notification = %q/attempts %d, want pending/0 while deferred",
			deferred.Status, deferred.Attempts)
	}

	if got := telegramCalls.Load(); got != 1 {
		t.Fatalf("telegram Send calls = %d, want 1", got)
	}
	if got := emailCalls.Load(); got != 1 {
		t.Fatalf("email Send calls = %d, want 1: another provider's throttle must not delay it", got)
	}
}

func TestGetProvidersReportsPerInstanceSendRate(t *testing.T) {
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, &testhelpers.MockProvider{
		IDFunc:   func() string { return "email-main" },
		TypeFunc: func() string { return "email" },
	})
	registerDeliveryProvider(t, registry, &testhelpers.MockProvider{
		IDFunc:   func() string { return "telegram-alerts" },
		TypeFunc: func() string { return "telegram" },
	})

	clock := newFakeClock(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	limiter := ratelimit.NewProviderLimiter(ratelimit.ProvidersConfig{
		Default: ratelimit.SendLimit{SendsPerMinute: 30, Burst: 10},
		Instances: map[string]ratelimit.SendLimit{
			"telegram-alerts": {SendsPerMinute: 5, Burst: 2},
		},
	}, clock)
	// Spend one of the telegram instance's two burst tokens.
	if decision := limiter.Allow("telegram-alerts"); !decision.Allowed {
		t.Fatal("spending the telegram token failed")
	}

	router := api.SetupRouter(registry, nil, nil, "dev", testhelpers.NewTestAuthStore(t), false,
		api.WithProviderRateLimiter(limiter))
	server := httptest.NewServer(router)
	defer server.Close()

	type rateLimitSummary struct {
		SendsPerMinute int `json:"sends_per_minute"`
		Remaining      int `json:"remaining"`
	}
	type providerSummary struct {
		ID        string            `json:"id"`
		RateLimit *rateLimitSummary `json:"rate_limit"`
	}

	fetch := func() map[string]providerSummary {
		t.Helper()

		req, err := testhelpers.NewAuthenticatedRequest(http.MethodGet, server.URL+"/api/v1/providers", nil)
		if err != nil {
			t.Fatalf("build request: %v", err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET /api/v1/providers: %v", err)
		}
		defer func() {
			_ = resp.Body.Close()
		}()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}

		var body struct {
			Providers []providerSummary `json:"providers"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode providers response: %v", err)
		}
		byID := make(map[string]providerSummary, len(body.Providers))
		for _, provider := range body.Providers {
			byID[provider.ID] = provider
		}
		return byID
	}

	providersByID := fetch()
	telegram, ok := providersByID["telegram-alerts"]
	if !ok || telegram.RateLimit == nil {
		t.Fatalf("telegram-alerts rate_limit missing: %+v", providersByID)
	}
	if telegram.RateLimit.SendsPerMinute != 5 || telegram.RateLimit.Remaining != 1 {
		t.Fatalf("telegram-alerts rate_limit = %+v, want 5/min with 1 remaining", telegram.RateLimit)
	}

	email, ok := providersByID["email-main"]
	if !ok || email.RateLimit == nil {
		t.Fatalf("email-main rate_limit missing: %+v", providersByID)
	}
	if email.RateLimit.SendsPerMinute != 30 || email.RateLimit.Remaining != 10 {
		t.Fatalf("email-main rate_limit = %+v, want the 30/min burst-10 default", email.RateLimit)
	}

	// Reading the listing must not spend a token.
	again := fetch()
	if got := again["telegram-alerts"].RateLimit; got == nil || got.Remaining != 1 {
		t.Fatalf("second listing rate_limit = %+v, want remaining still 1", got)
	}
}

// TestGetProvidersReportsSendRateWithConfigReader covers the production path:
// main configures a provider writer, so the list is built from the config files
// rather than the registry alone.
func TestGetProvidersReportsSendRateWithConfigReader(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"email-main.json": `{"id":"email-main","type":"email","enabled":true,` +
			`"config":{"host":"smtp.example.com","port":587,"username":"user",` +
			`"password":"secret","from":"notifications@example.com"}}`,
		"telegram-alerts.json": `{"id":"telegram-alerts","type":"telegram","enabled":true,` +
			`"config":{"bot_token":"123456:ABCDEF","default_chat_id":"12345678"}}`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatalf("write provider config %s: %v", name, err)
		}
	}

	clock := newFakeClock(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	limiter := ratelimit.NewProviderLimiter(ratelimit.ProvidersConfig{
		Default: ratelimit.SendLimit{SendsPerMinute: 30, Burst: 10},
		Instances: map[string]ratelimit.SendLimit{
			"telegram-alerts": {SendsPerMinute: 5, Burst: 2},
		},
	}, clock)
	registry := providers.NewRegistry()

	router := api.SetupRouter(registry, nil, nil, "dev", testhelpers.NewTestAuthStore(t), false,
		api.WithProviderWriter(config.NewWriter(dir)),
		api.WithProviderRateLimiter(limiter))
	server := httptest.NewServer(router)
	defer server.Close()

	req, err := testhelpers.NewAuthenticatedRequest(http.MethodGet, server.URL+"/api/v1/providers", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/v1/providers: %v", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	var body struct {
		Providers []struct {
			ID        string `json:"id"`
			RateLimit *struct {
				SendsPerMinute int `json:"sends_per_minute"`
				Remaining      int `json:"remaining"`
			} `json:"rate_limit"`
		} `json:"providers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode providers response: %v", err)
	}

	remaining := make(map[string]int, len(body.Providers))
	rates := make(map[string]int, len(body.Providers))
	for _, provider := range body.Providers {
		if provider.RateLimit == nil {
			t.Fatalf("provider %s has no rate_limit: %+v", provider.ID, provider)
		}
		remaining[provider.ID] = provider.RateLimit.Remaining
		rates[provider.ID] = provider.RateLimit.SendsPerMinute
	}

	if got := rates["telegram-alerts"]; got != 5 {
		t.Fatalf("telegram-alerts sends_per_minute = %d, want 5", got)
	}
	if got := remaining["telegram-alerts"]; got != 2 {
		t.Fatalf("telegram-alerts remaining = %d, want the burst 2", got)
	}
	if got := rates["email-main"]; got != 30 {
		t.Fatalf("email-main sends_per_minute = %d, want the default 30", got)
	}
	if got := remaining["email-main"]; got != 10 {
		t.Fatalf("email-main remaining = %d, want the default burst 10", got)
	}
}
