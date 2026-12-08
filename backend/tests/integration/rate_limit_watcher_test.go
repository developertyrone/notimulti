package integration

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/config"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/ratelimit"
)

// rateLimitWatcherClock is a manually advanced clock so quota behaviour stays
// deterministic while the real watcher runs in the background.
type rateLimitWatcherClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *rateLimitWatcherClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *rateLimitWatcherClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type rateLimitWatcherHarness struct {
	limitsPath      string
	clock           *rateLimitWatcherClock
	apiLimiter      *ratelimit.Limiter
	providerLimiter *ratelimit.Limiter
	registry        *providers.Registry
	logs            *syncBuffer
}

func (h *rateLimitWatcherHarness) writeLimits(t *testing.T, content string) {
	t.Helper()
	if err := os.WriteFile(h.limitsPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write rate limits file: %v", err)
	}
}

func (h *rateLimitWatcherHarness) logged() string {
	return h.logs.String()
}

func newRateLimitWatcherHarness(t *testing.T) *rateLimitWatcherHarness {
	t.Helper()

	dir := t.TempDir()
	logs := &syncBuffer{}
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	clock := &rateLimitWatcherClock{now: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	apiLimiter := ratelimit.NewLimiter(ratelimit.DefaultAPIConfig(), clock)
	providerLimiter := ratelimit.NewProviderLimiter(ratelimit.DefaultProvidersConfig(), clock)
	reloader := ratelimit.NewReloader(dir, apiLimiter, providerLimiter, logger,
		ratelimit.WithKnownKeys(func() []string { return []string{"known-key"} }),
		ratelimit.WithKnownProviders(func() []string { return []string{"known-provider"} }),
	)

	registry := providers.NewRegistry()
	registry.SetLogger(logger)

	h := &rateLimitWatcherHarness{
		limitsPath:      filepath.Join(dir, ratelimit.FileName),
		clock:           clock,
		apiLimiter:      apiLimiter,
		providerLimiter: providerLimiter,
		registry:        registry,
		logs:            logs,
	}

	// The initial load mirrors main: limiters start at the built-in defaults,
	// then the file is applied before the watcher starts.
	h.writeLimits(t, `{
		"api": {"default": {"requests_per_minute": 60, "burst": 3}},
		"providers": {"default": {"sends_per_minute": 30, "burst": 2}}
	}`)
	if err := reloader.Reload(); err != nil {
		t.Fatalf("initial rate limit load: %v", err)
	}

	watcher, err := config.NewWatcher(dir, registry, logger, config.WithDebounce(20*time.Millisecond))
	if err != nil {
		t.Fatalf("create watcher: %v", err)
	}
	watcher.SetRateLimitReloader(reloader)
	watcher.Start()
	t.Cleanup(func() {
		stopWatcher(t, watcher)
	})

	return h
}

func TestWatcherReloadsRateLimitsWithoutRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	h := newRateLimitWatcherHarness(t)

	t.Run("editing the limits file applies without a restart", func(t *testing.T) {
		for i := 0; i < 3; i++ {
			if decision := h.apiLimiter.Allow("key-a"); !decision.Allowed {
				t.Fatalf("request %d was refused before the burst was spent", i+1)
			}
		}
		if decision := h.apiLimiter.Allow("key-a"); decision.Allowed {
			t.Fatal("fourth request was allowed after the burst of 3")
		}

		for i := 0; i < 2; i++ {
			if decision := h.providerLimiter.Allow("known-provider"); !decision.Allowed {
				t.Fatalf("send %d was refused before the burst was spent", i+1)
			}
		}
		if decision := h.providerLimiter.Allow("known-provider"); decision.Allowed {
			t.Fatal("third send was allowed after the provider burst of 2")
		}

		h.writeLimits(t, `{
			"api": {
				"default": {"requests_per_minute": 30, "burst": 3},
				"keys": {"ghost-key": {"requests_per_minute": 7, "burst": 1}}
			},
			"providers": {
				"default": {"sends_per_minute": 15, "burst": 4},
				"instances": {"ghost-provider": {"sends_per_minute": 4, "burst": 1}}
			}
		}`)

		waitForCondition(t, 3*time.Second, "API limit to reload", func() bool {
			return h.apiLimiter.Peek("key-a").Limit == 30
		})
		waitForCondition(t, 3*time.Second, "provider limit to reload", func() bool {
			return h.providerLimiter.Peek("known-provider").Limit == 15
		})
		waitForCondition(t, 3*time.Second, "unknown override warnings", func() bool {
			logged := h.logged()
			return strings.Contains(logged, `"key_id":"ghost-key"`) &&
				strings.Contains(logged, `"provider_id":"ghost-provider"`)
		})

		// Unknown overrides are accepted and take effect.
		if got := h.apiLimiter.Peek("ghost-key").Limit; got != 7 {
			t.Fatalf("ghost-key limit = %d, want 7", got)
		}
		if got := h.providerLimiter.Peek("ghost-provider").Limit; got != 4 {
			t.Fatalf("ghost-provider limit = %d, want 4", got)
		}

		// Reloading must preserve the spent buckets: no fresh burst at the same
		// instant, and the new rate governs the refill afterwards.
		if decision := h.apiLimiter.Allow("key-a"); decision.Allowed {
			t.Fatal("reload handed key-a a fresh burst")
		}
		if decision := h.providerLimiter.Allow("known-provider"); decision.Allowed {
			t.Fatal("reload handed known-provider a fresh burst")
		}

		h.clock.Advance(2 * time.Second) // 30/minute is one token every 2s
		if decision := h.apiLimiter.Allow("key-a"); !decision.Allowed {
			t.Fatal("API bucket did not refill at the reloaded rate")
		}

		h.clock.Advance(2 * time.Second) // 15/minute is one token every 4s
		if decision := h.providerLimiter.Allow("known-provider"); !decision.Allowed {
			t.Fatal("provider bucket did not refill at the reloaded rate")
		}

		if got := h.registry.Count(); got != 0 {
			t.Fatalf("rate limits file registered %d providers, want 0", got)
		}
	})

	t.Run("an out-of-range edit keeps the previous limits and logs the field", func(t *testing.T) {
		h.writeLimits(t, `{"api":{"default":{"requests_per_minute":30,"burst":1001}}}`)

		waitForCondition(t, 3*time.Second, "invalid reload to be logged", func() bool {
			logged := h.logged()
			return strings.Contains(logged, `"level":"ERROR"`) &&
				strings.Contains(logged, `"field":"api.default.burst"`) &&
				strings.Contains(logged, `"value":1001`)
		})

		if got := h.apiLimiter.Peek("key-a").Limit; got != 30 {
			t.Fatalf("api limit after invalid edit = %d, want previous 30", got)
		}

		// The watcher keeps serving: a following valid edit is applied.
		h.writeLimits(t, `{"api":{"default":{"requests_per_minute":45,"burst":2}}}`)
		waitForCondition(t, 3*time.Second, "valid edit after the invalid one", func() bool {
			return h.apiLimiter.Peek("key-a").Limit == 45
		})
	})

	t.Run("a malformed edit keeps the previous limits", func(t *testing.T) {
		h.writeLimits(t, `{"api":`)

		waitForCondition(t, 3*time.Second, "malformed reload to be logged", func() bool {
			logged := h.logged()
			return strings.Contains(logged, "parse rate limit file") &&
				strings.Contains(logged, "keeping previous limits")
		})

		if got := h.apiLimiter.Peek("key-a").Limit; got != 45 {
			t.Fatalf("api limit after malformed edit = %d, want previous 45", got)
		}
	})

	t.Run("the limits file is not treated as a provider config", func(t *testing.T) {
		if got := h.registry.Count(); got != 0 {
			t.Fatalf("registry contains %d providers, want 0", got)
		}

		logged := h.logged()
		if strings.Contains(logged, "Failed to load configuration") {
			t.Fatalf("watcher parsed the rate limits file as a provider config: %s", logged)
		}
		if strings.Contains(logged, "Processing configuration change") {
			t.Fatalf("watcher processed the rate limits file as a provider config: %s", logged)
		}
	})
}
