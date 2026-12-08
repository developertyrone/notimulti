package unit

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/developertyrone/notimulti/internal/ratelimit"
)

// rateLimitTestLogger returns a logger and the buffer its JSON output lands in.
func rateLimitTestLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return logger, &buf
}

func writeRateLimitsFile(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ratelimit.FileName), []byte(content), 0o600); err != nil {
		t.Fatalf("write rate limits file: %v", err)
	}
}

func TestLoadAPIConfigDefaults(t *testing.T) {
	tests := []struct {
		name    string
		content string
		write   bool
	}{
		{name: "missing file", write: false},
		{name: "empty object", content: `{}`, write: true},
		{name: "missing api section", content: `{"providers":{"default":{"sends_per_minute":5,"burst":2}}}`, write: true},
		{name: "missing api default", content: `{"api":{"keys":{}}}`, write: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.write {
				writeRateLimitsFile(t, dir, tt.content)
			}
			logger, _ := rateLimitTestLogger()

			cfg := ratelimit.LoadAPIConfig(dir, logger)

			want := ratelimit.DefaultAPIConfig()
			if cfg.Default.RequestsPerMinute != want.Default.RequestsPerMinute {
				t.Fatalf("default requests_per_minute = %d, want %d",
					cfg.Default.RequestsPerMinute, want.Default.RequestsPerMinute)
			}
			if cfg.Default.Burst != want.Default.Burst {
				t.Fatalf("default burst = %d, want %d", cfg.Default.Burst, want.Default.Burst)
			}
			if len(cfg.Keys) != 0 {
				t.Fatalf("key overrides = %v, want none", cfg.Keys)
			}
		})
	}
}

func TestLoadAPIConfigReadsAPIOverrides(t *testing.T) {
	dir := t.TempDir()
	writeRateLimitsFile(t, dir, `{
		"api": {
			"default": {"requests_per_minute": 30, "burst": 5},
			"keys": {"ainews-cron": {"requests_per_minute": 10, "burst": 2}}
		},
		"providers": {
			"default": {"sends_per_minute": 30, "burst": 10},
			"instances": {"telegram-alerts": {"sends_per_minute": 20, "burst": 5}}
		}
	}`)
	logger, _ := rateLimitTestLogger()

	cfg := ratelimit.LoadAPIConfig(dir, logger)

	if got := cfg.Default.RequestsPerMinute; got != 30 {
		t.Fatalf("default requests_per_minute = %d, want 30", got)
	}
	if got := cfg.Default.Burst; got != 5 {
		t.Fatalf("default burst = %d, want 5", got)
	}
	override, ok := cfg.Keys["ainews-cron"]
	if !ok {
		t.Fatalf("key override ainews-cron missing: %v", cfg.Keys)
	}
	if override.RequestsPerMinute != 10 || override.Burst != 2 {
		t.Fatalf("ainews-cron override = %+v, want 10/min burst 2", override)
	}
}

func TestLoadAPIConfigInvalidFileFallsBackToDefaultsAndLogs(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		wantField string
		wantValue int
	}{
		{
			name:      "requests per minute zero",
			content:   `{"api":{"default":{"requests_per_minute":0,"burst":10}}}`,
			wantField: "api.default.requests_per_minute",
			wantValue: 0,
		},
		{
			name:      "requests per minute above maximum",
			content:   `{"api":{"default":{"requests_per_minute":6001,"burst":10}}}`,
			wantField: "api.default.requests_per_minute",
			wantValue: 6001,
		},
		{
			name:      "burst zero",
			content:   `{"api":{"default":{"requests_per_minute":60,"burst":0}}}`,
			wantField: "api.default.burst",
			wantValue: 0,
		},
		{
			name:      "burst above maximum",
			content:   `{"api":{"default":{"requests_per_minute":60,"burst":1001}}}`,
			wantField: "api.default.burst",
			wantValue: 1001,
		},
		{
			name:      "invalid key override",
			content:   `{"api":{"keys":{"noisy":{"requests_per_minute":5,"burst":0}}}}`,
			wantField: "api.keys.noisy.burst",
			wantValue: 0,
		},
		{
			name:    "malformed json",
			content: `{"api":`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeRateLimitsFile(t, dir, tt.content)
			logger, logs := rateLimitTestLogger()

			cfg := ratelimit.LoadAPIConfig(dir, logger)

			want := ratelimit.DefaultAPIConfig()
			if cfg.Default != want.Default {
				t.Fatalf("default limit = %+v, want %+v", cfg.Default, want.Default)
			}
			if len(cfg.Keys) != 0 {
				t.Fatalf("key overrides = %v, want none after invalid file", cfg.Keys)
			}

			output := logs.String()
			if !strings.Contains(output, `"level":"ERROR"`) {
				t.Fatalf("invalid file did not log at error level: %s", output)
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

func TestLoadConfigProviderDefaults(t *testing.T) {
	tests := []struct {
		name    string
		content string
		write   bool
	}{
		{name: "missing file", write: false},
		{name: "empty object", content: `{}`, write: true},
		{
			name:    "missing providers section",
			content: `{"api":{"default":{"requests_per_minute":10,"burst":2}}}`,
			write:   true,
		},
		{name: "missing providers default", content: `{"providers":{"instances":{}}}`, write: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.write {
				writeRateLimitsFile(t, dir, tt.content)
			}
			logger, _ := rateLimitTestLogger()

			cfg := ratelimit.LoadConfig(dir, logger)

			want := ratelimit.DefaultProvidersConfig()
			if cfg.Providers.Default != want.Default {
				t.Fatalf("provider default = %+v, want %+v", cfg.Providers.Default, want.Default)
			}
			if len(cfg.Providers.Instances) != 0 {
				t.Fatalf("provider overrides = %v, want none", cfg.Providers.Instances)
			}
		})
	}
}

func TestLoadConfigReadsProviderOverrides(t *testing.T) {
	dir := t.TempDir()
	writeRateLimitsFile(t, dir, `{
		"api": {
			"default": {"requests_per_minute": 30, "burst": 5}
		},
		"providers": {
			"default": {"sends_per_minute": 20, "burst": 8},
			"instances": {"telegram-alerts": {"sends_per_minute": 5, "burst": 2}}
		}
	}`)
	logger, _ := rateLimitTestLogger()

	cfg := ratelimit.LoadConfig(dir, logger)

	if got := cfg.Providers.Default.SendsPerMinute; got != 20 {
		t.Fatalf("default sends_per_minute = %d, want 20", got)
	}
	if got := cfg.Providers.Default.Burst; got != 8 {
		t.Fatalf("default send burst = %d, want 8", got)
	}
	override, ok := cfg.Providers.Instances["telegram-alerts"]
	if !ok {
		t.Fatalf("provider override telegram-alerts missing: %v", cfg.Providers.Instances)
	}
	if override.SendsPerMinute != 5 || override.Burst != 2 {
		t.Fatalf("telegram-alerts override = %+v, want 5/min burst 2", override)
	}
}

func TestLoadConfigRejectsWholeFileOnInvalidProviderLimit(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		wantField string
		wantValue int
	}{
		{
			name:      "sends per minute zero",
			content:   `{"providers":{"default":{"sends_per_minute":0,"burst":10}}}`,
			wantField: "providers.default.sends_per_minute",
			wantValue: 0,
		},
		{
			name:      "sends per minute above maximum",
			content:   `{"providers":{"default":{"sends_per_minute":6001,"burst":10}}}`,
			wantField: "providers.default.sends_per_minute",
			wantValue: 6001,
		},
		{
			name:      "instance burst below minimum",
			content:   `{"providers":{"instances":{"telegram-alerts":{"sends_per_minute":5,"burst":0}}}}`,
			wantField: "providers.instances.telegram-alerts.burst",
			wantValue: 0,
		},
		{
			name: "invalid providers reject a valid api section too",
			content: `{"api":{"default":{"requests_per_minute":10,"burst":2}},` +
				`"providers":{"default":{"sends_per_minute":5,"burst":1001}}}`,
			wantField: "providers.default.burst",
			wantValue: 1001,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeRateLimitsFile(t, dir, tt.content)
			logger, logs := rateLimitTestLogger()

			cfg := ratelimit.LoadConfig(dir, logger)

			defaultAPI := ratelimit.DefaultAPIConfig()
			if cfg.API.Default != defaultAPI.Default {
				t.Fatalf("api default = %+v, want %+v after a whole-file rejection",
					cfg.API.Default, defaultAPI.Default)
			}
			defaultProviders := ratelimit.DefaultProvidersConfig()
			if cfg.Providers.Default != defaultProviders.Default {
				t.Fatalf("provider default = %+v, want %+v after an invalid file",
					cfg.Providers.Default, defaultProviders.Default)
			}

			output := logs.String()
			if !strings.Contains(output, `"level":"ERROR"`) {
				t.Fatalf("invalid file did not log at error level: %s", output)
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

func TestParseAPIConfigRejectsOutOfRangeLimit(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		wantField string
	}{
		{
			name:      "default rate too low",
			content:   `{"api":{"default":{"requests_per_minute":-1,"burst":10}}}`,
			wantField: "api.default.requests_per_minute",
		},
		{
			name:      "override burst too high",
			content:   `{"api":{"keys":{"cron":{"requests_per_minute":10,"burst":1001}}}}`,
			wantField: "api.keys.cron.burst",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ratelimit.ParseAPIConfig([]byte(tt.content))
			if err == nil {
				t.Fatal("ParseAPIConfig returned nil error for an out-of-range limit")
			}
			if !strings.Contains(err.Error(), tt.wantField) {
				t.Fatalf("error = %q, want field %q", err, tt.wantField)
			}
		})
	}
}
