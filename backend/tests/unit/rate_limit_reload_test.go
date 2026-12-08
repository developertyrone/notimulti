package unit

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/ratelimit"
)

// newReloaderFixture builds the two live limiters plus the reloader that will
// edit them, all driven by the same manual clock.
func newReloaderFixture(t *testing.T, dir string, logger *slog.Logger, opts ...ratelimit.ReloaderOption) (*ratelimit.Reloader, *ratelimit.Limiter, *ratelimit.Limiter, *fakeClock) {
	t.Helper()

	clock := newFakeClock(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	apiLimiter := ratelimit.NewLimiter(ratelimit.DefaultAPIConfig(), clock)
	providerLimiter := ratelimit.NewProviderLimiter(ratelimit.DefaultProvidersConfig(), clock)
	reloader := ratelimit.NewReloader(dir, apiLimiter, providerLimiter, logger, opts...)
	return reloader, apiLimiter, providerLimiter, clock
}

func TestReloaderAppliesValidLimitsToBothLimiters(t *testing.T) {
	dir := t.TempDir()
	writeRateLimitsFile(t, dir, `{
		"api": {
			"default": {"requests_per_minute": 30, "burst": 5},
			"keys": {"ainews-cron": {"requests_per_minute": 10, "burst": 2}}
		},
		"providers": {
			"default": {"sends_per_minute": 20, "burst": 4},
			"instances": {"telegram-alerts": {"sends_per_minute": 5, "burst": 1}}
		}
	}`)
	logger, _ := rateLimitTestLogger()
	reloader, apiLimiter, providerLimiter, _ := newReloaderFixture(t, dir, logger)

	if err := reloader.Reload(); err != nil {
		t.Fatalf("Reload() error = %v", err)
	}

	tests := []struct {
		name          string
		decision      ratelimit.Decision
		wantLimit     int
		wantRemaining int
	}{
		{name: "api default", decision: apiLimiter.Peek("key-a"), wantLimit: 30, wantRemaining: 5},
		{name: "api override", decision: apiLimiter.Peek("ainews-cron"), wantLimit: 10, wantRemaining: 2},
		{name: "provider default", decision: providerLimiter.Peek("email-main"), wantLimit: 20, wantRemaining: 4},
		{name: "provider override", decision: providerLimiter.Peek("telegram-alerts"), wantLimit: 5, wantRemaining: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.decision.Limit != tt.wantLimit {
				t.Fatalf("Limit = %d, want %d", tt.decision.Limit, tt.wantLimit)
			}
			if tt.decision.Remaining != tt.wantRemaining {
				t.Fatalf("Remaining = %d, want %d", tt.decision.Remaining, tt.wantRemaining)
			}
		})
	}
}

func TestReloaderRejectsInvalidFileAndKeepsPreviousLimits(t *testing.T) {
	previous := `{
		"api": {"default": {"requests_per_minute": 45, "burst": 7}},
		"providers": {"default": {"sends_per_minute": 25, "burst": 6}}
	}`

	tests := []struct {
		name      string
		content   string
		wantField string
		wantValue int
	}{
		{
			name:      "api rate below minimum",
			content:   `{"api":{"default":{"requests_per_minute":0,"burst":10}}}`,
			wantField: "api.default.requests_per_minute",
			wantValue: 0,
		},
		{
			name:      "api rate above maximum",
			content:   `{"api":{"default":{"requests_per_minute":6001,"burst":10}}}`,
			wantField: "api.default.requests_per_minute",
			wantValue: 6001,
		},
		{
			name:      "api burst below minimum",
			content:   `{"api":{"default":{"requests_per_minute":60,"burst":0}}}`,
			wantField: "api.default.burst",
			wantValue: 0,
		},
		{
			name:      "api burst above maximum",
			content:   `{"api":{"default":{"requests_per_minute":60,"burst":1001}}}`,
			wantField: "api.default.burst",
			wantValue: 1001,
		},
		{
			name:      "provider rate below minimum",
			content:   `{"providers":{"default":{"sends_per_minute":0,"burst":10}}}`,
			wantField: "providers.default.sends_per_minute",
			wantValue: 0,
		},
		{
			name:      "provider burst above maximum",
			content:   `{"providers":{"default":{"sends_per_minute":30,"burst":1001}}}`,
			wantField: "providers.default.burst",
			wantValue: 1001,
		},
		{
			name:    "malformed json",
			content: `{"api":`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeRateLimitsFile(t, dir, previous)
			logger, logs := rateLimitTestLogger()
			reloader, apiLimiter, providerLimiter, _ := newReloaderFixture(t, dir, logger)

			if err := reloader.Reload(); err != nil {
				t.Fatalf("initial Reload() error = %v", err)
			}

			writeRateLimitsFile(t, dir, tt.content)
			if err := reloader.Reload(); err == nil {
				t.Fatal("Reload() accepted an invalid file")
			}

			// Both sections of the last good file stay in force.
			api := apiLimiter.Peek("key-a")
			if api.Limit != 45 || api.Remaining != 7 {
				t.Fatalf("api decision = %+v, want limit 45 remaining 7", api)
			}
			providers := providerLimiter.Peek("email-main")
			if providers.Limit != 25 || providers.Remaining != 6 {
				t.Fatalf("provider decision = %+v, want limit 25 remaining 6", providers)
			}

			output := logs.String()
			if !strings.Contains(output, `"level":"ERROR"`) {
				t.Fatalf("invalid reload did not log at error level: %s", output)
			}
			if !strings.Contains(output, "keeping previous limits") {
				t.Fatalf("invalid reload did not explain that previous limits were kept: %s", output)
			}
			if tt.wantField == "" {
				return
			}
			if !strings.Contains(output, fmt.Sprintf(`"field":%q`, tt.wantField)) {
				t.Fatalf("log output does not name field %q: %s", tt.wantField, output)
			}
			if !strings.Contains(output, fmt.Sprintf(`"value":%d`, tt.wantValue)) {
				t.Fatalf("log output does not name value %d: %s", tt.wantValue, output)
			}
		})
	}
}

func TestReloaderPreservesBucketTokens(t *testing.T) {
	dir := t.TempDir()
	writeRateLimitsFile(t, dir, `{"api":{"default":{"requests_per_minute":60,"burst":1}}}`)
	logger, _ := rateLimitTestLogger()
	reloader, apiLimiter, _, _ := newReloaderFixture(t, dir, logger)

	if err := reloader.Reload(); err != nil {
		t.Fatalf("initial Reload() error = %v", err)
	}
	if decision := apiLimiter.Allow("key-a"); !decision.Allowed {
		t.Fatal("first request was refused, want allowed")
	}

	// An edit that leaves key-a in place must not refill its empty bucket.
	writeRateLimitsFile(t, dir, `{
		"api": {
			"default": {"requests_per_minute": 60, "burst": 1},
			"keys": {"other": {"requests_per_minute": 10, "burst": 1}}
		}
	}`)
	if err := reloader.Reload(); err != nil {
		t.Fatalf("second Reload() error = %v", err)
	}

	if decision := apiLimiter.Allow("key-a"); decision.Allowed {
		t.Fatal("reload handed key-a a fresh burst")
	}
}

func TestReloaderPreservesBucketRefillTimestamp(t *testing.T) {
	dir := t.TempDir()
	writeRateLimitsFile(t, dir, `{"api":{"default":{"requests_per_minute":30,"burst":1}}}`)
	logger, _ := rateLimitTestLogger()
	reloader, apiLimiter, _, clock := newReloaderFixture(t, dir, logger)

	if err := reloader.Reload(); err != nil {
		t.Fatalf("initial Reload() error = %v", err)
	}
	if decision := apiLimiter.Allow("key-a"); !decision.Allowed {
		t.Fatal("first request was refused, want allowed")
	}

	// Thirty seconds at 30/minute is exactly one token. Reloading before the
	// next check must keep the original refill timestamp, or the elapsed time
	// would be lost and the bucket would still be empty.
	clock.Advance(30 * time.Second)
	writeRateLimitsFile(t, dir, `{
		"api": {
			"default": {"requests_per_minute": 30, "burst": 1},
			"keys": {"other": {"requests_per_minute": 5, "burst": 1}}
		}
	}`)
	if err := reloader.Reload(); err != nil {
		t.Fatalf("second Reload() error = %v", err)
	}

	if decision := apiLimiter.Allow("key-a"); !decision.Allowed {
		t.Fatal("reload reset the refill timestamp and lost the accrued token")
	}
}

func TestReloaderWarnsOnUnknownOverrides(t *testing.T) {
	dir := t.TempDir()
	writeRateLimitsFile(t, dir, `{
		"api": {
			"default": {"requests_per_minute": 60, "burst": 5},
			"keys": {
				"known-key": {"requests_per_minute": 20, "burst": 2},
				"ghost-key": {"requests_per_minute": 10, "burst": 1}
			}
		},
		"providers": {
			"default": {"sends_per_minute": 30, "burst": 5},
			"instances": {
				"known-provider": {"sends_per_minute": 15, "burst": 2},
				"ghost-provider": {"sends_per_minute": 5, "burst": 1}
			}
		}
	}`)
	logger, logs := rateLimitTestLogger()
	reloader, apiLimiter, providerLimiter, _ := newReloaderFixture(t, dir, logger,
		ratelimit.WithKnownKeys(func() []string { return []string{"known-key"} }),
		ratelimit.WithKnownProviders(func() []string { return []string{"known-provider"} }),
	)

	if err := reloader.Reload(); err != nil {
		t.Fatalf("Reload() error = %v", err)
	}

	// Unknown subjects are accepted, not rejected.
	if got := apiLimiter.Peek("ghost-key").Limit; got != 10 {
		t.Fatalf("ghost-key limit = %d, want 10", got)
	}
	if got := providerLimiter.Peek("ghost-provider").Limit; got != 5 {
		t.Fatalf("ghost-provider limit = %d, want 5", got)
	}

	output := logs.String()
	warnings := []struct {
		name  string
		attrs []string
	}{
		{
			name:  "unknown api key",
			attrs: []string{`"level":"WARN"`, `"key_id":"ghost-key"`, "unknown API key"},
		},
		{
			name:  "unknown provider",
			attrs: []string{`"level":"WARN"`, `"provider_id":"ghost-provider"`, "unknown provider"},
		},
	}

	for _, tt := range warnings {
		t.Run(tt.name, func(t *testing.T) {
			for _, needle := range tt.attrs {
				if !strings.Contains(output, needle) {
					t.Fatalf("log output does not contain %q: %s", needle, output)
				}
			}
		})
	}

	for _, known := range []string{`"key_id":"known-key"`, `"provider_id":"known-provider"`} {
		if strings.Contains(output, known) {
			t.Fatalf("known subject %s was logged as unknown: %s", known, output)
		}
	}
}

func TestReloaderMissingFileRestoresBuiltInDefaults(t *testing.T) {
	dir := t.TempDir()
	writeRateLimitsFile(t, dir, `{
		"api": {"default": {"requests_per_minute": 12, "burst": 3}},
		"providers": {"default": {"sends_per_minute": 8, "burst": 2}}
	}`)
	logger, _ := rateLimitTestLogger()
	reloader, apiLimiter, providerLimiter, _ := newReloaderFixture(t, dir, logger)

	if err := reloader.Reload(); err != nil {
		t.Fatalf("initial Reload() error = %v", err)
	}
	if err := os.Remove(filepath.Join(dir, ratelimit.FileName)); err != nil {
		t.Fatalf("remove rate limits file: %v", err)
	}
	if err := reloader.Reload(); err != nil {
		t.Fatalf("Reload() after removal error = %v", err)
	}

	if got := apiLimiter.Peek("key-a").Limit; got != ratelimit.DefaultRequestsPerMinute {
		t.Fatalf("api limit = %d, want built-in default %d", got, ratelimit.DefaultRequestsPerMinute)
	}
	if got := providerLimiter.Peek("email-main").Limit; got != ratelimit.DefaultSendsPerMinute {
		t.Fatalf("provider limit = %d, want built-in default %d", got, ratelimit.DefaultSendsPerMinute)
	}
}

func TestIsRateLimitFile(t *testing.T) {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "bare file name", path: ratelimit.FileName, want: true},
		{name: "absolute path", path: filepath.Join("/app/configs", ratelimit.FileName), want: true},
		{name: "backup suffix", path: "rate_limits.json.bak", want: false},
		{name: "prefixed name", path: "my-rate_limits.json", want: false},
		{name: "other json file", path: "telegram.json", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ratelimit.IsRateLimitFile(tt.path); got != tt.want {
				t.Fatalf("IsRateLimitFile(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}
