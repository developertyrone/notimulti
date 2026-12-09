package unit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/developertyrone/notimulti/internal/ratelimit"
)

const (
	canonicalLimitsJSON = `{
		"api": {"default": {"requests_per_minute": 11, "burst": 3}},
		"providers": {"default": {"sends_per_minute": 7, "burst": 2}}
	}`
	legacyLimitsJSON = `{
		"api": {"default": {"requests_per_minute": 22, "burst": 4}},
		"providers": {"default": {"sends_per_minute": 9, "burst": 1}}
	}`
)

func TestRateLimitFileNames(t *testing.T) {
	if ratelimit.FileName != "rate-limits.json" {
		t.Fatalf("FileName = %q, want the canonical hyphenated name", ratelimit.FileName)
	}
	if ratelimit.LegacyFileName != "rate_limits.json" {
		t.Fatalf("LegacyFileName = %q, want the legacy underscore alias", ratelimit.LegacyFileName)
	}
}

func TestIsRateLimitFileAcceptsCanonicalAndLegacy(t *testing.T) {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "canonical", path: ratelimit.FileName, want: true},
		{name: "canonical absolute", path: filepath.Join("/app/configs", ratelimit.FileName), want: true},
		{name: "legacy", path: ratelimit.LegacyFileName, want: true},
		{name: "legacy absolute", path: filepath.Join("/app/configs", ratelimit.LegacyFileName), want: true},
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

func writeLimitsFileNamed(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestReloaderReadsCanonicalFile(t *testing.T) {
	dir := t.TempDir()
	writeLimitsFileNamed(t, dir, ratelimit.FileName, canonicalLimitsJSON)
	logger, logs := rateLimitTestLogger()
	reloader, apiLimiter, providerLimiter, _ := newReloaderFixture(t, dir, logger)

	if err := reloader.Reload(); err != nil {
		t.Fatalf("Reload() error = %v", err)
	}
	if got := apiLimiter.Peek("any").Limit; got != 11 {
		t.Fatalf("api limit = %d, want 11 from the canonical file", got)
	}
	if got := providerLimiter.Peek("any").Limit; got != 7 {
		t.Fatalf("provider limit = %d, want 7 from the canonical file", got)
	}
	if strings.Contains(logs.String(), "Legacy rate limit filename") {
		t.Fatalf("canonical file produced a legacy warning: %s", logs.String())
	}
}

func TestReloaderReadsLegacyFileAndWarns(t *testing.T) {
	dir := t.TempDir()
	writeLimitsFileNamed(t, dir, ratelimit.LegacyFileName, legacyLimitsJSON)
	logger, logs := rateLimitTestLogger()
	reloader, apiLimiter, providerLimiter, _ := newReloaderFixture(t, dir, logger)

	if err := reloader.Reload(); err != nil {
		t.Fatalf("Reload() error = %v", err)
	}
	if got := apiLimiter.Peek("any").Limit; got != 22 {
		t.Fatalf("api limit = %d, want 22 from the legacy file", got)
	}
	if got := providerLimiter.Peek("any").Limit; got != 9 {
		t.Fatalf("provider limit = %d, want 9 from the legacy file", got)
	}

	warning := logs.String()
	if !strings.Contains(warning, "Legacy rate limit filename") {
		t.Fatalf("legacy file produced no warning: %s", warning)
	}
	if !strings.Contains(warning, ratelimit.FileName) {
		t.Fatalf("legacy warning does not name %s: %s", ratelimit.FileName, warning)
	}
}

func TestReloaderCanonicalFileWinsOverLegacy(t *testing.T) {
	dir := t.TempDir()
	writeLimitsFileNamed(t, dir, ratelimit.FileName, canonicalLimitsJSON)
	writeLimitsFileNamed(t, dir, ratelimit.LegacyFileName, legacyLimitsJSON)
	logger, logs := rateLimitTestLogger()
	reloader, apiLimiter, _, _ := newReloaderFixture(t, dir, logger)

	if err := reloader.Reload(); err != nil {
		t.Fatalf("Reload() error = %v", err)
	}
	if got := apiLimiter.Peek("any").Limit; got != 11 {
		t.Fatalf("api limit = %d, want 11 from the canonical file", got)
	}
	if !strings.Contains(logs.String(), "ignored") {
		t.Fatalf("legacy file present beside the canonical one was not reported ignored: %s", logs.String())
	}
}

func TestLoadConfigReadsLegacyFile(t *testing.T) {
	dir := t.TempDir()
	writeLimitsFileNamed(t, dir, ratelimit.LegacyFileName, legacyLimitsJSON)
	logger, logs := rateLimitTestLogger()

	cfg := ratelimit.LoadConfig(dir, logger)
	if got := cfg.API.Default.RequestsPerMinute; got != 22 {
		t.Fatalf("legacy api limit = %d, want 22", got)
	}
	if !strings.Contains(logs.String(), ratelimit.FileName) {
		t.Fatalf("legacy LoadConfig warning does not name %s: %s", ratelimit.FileName, logs.String())
	}
}

func TestResolveFile(t *testing.T) {
	t.Run("neither file", func(t *testing.T) {
		ref, err := ratelimit.ResolveFile(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveFile() error = %v", err)
		}
		if ref.Exists {
			t.Fatalf("ResolveFile() = %+v, want no file", ref)
		}
	})

	t.Run("legacy only", func(t *testing.T) {
		dir := t.TempDir()
		writeLimitsFileNamed(t, dir, ratelimit.LegacyFileName, legacyLimitsJSON)

		ref, err := ratelimit.ResolveFile(dir)
		if err != nil {
			t.Fatalf("ResolveFile() error = %v", err)
		}
		if !ref.Exists || !ref.Legacy {
			t.Fatalf("ResolveFile() = %+v, want the legacy file", ref)
		}
		if filepath.Base(ref.Path) != ratelimit.LegacyFileName {
			t.Fatalf("ResolveFile() path = %q, want the legacy name", ref.Path)
		}
	})

	t.Run("canonical wins", func(t *testing.T) {
		dir := t.TempDir()
		writeLimitsFileNamed(t, dir, ratelimit.FileName, canonicalLimitsJSON)
		writeLimitsFileNamed(t, dir, ratelimit.LegacyFileName, legacyLimitsJSON)

		ref, err := ratelimit.ResolveFile(dir)
		if err != nil {
			t.Fatalf("ResolveFile() error = %v", err)
		}
		if !ref.Exists || ref.Legacy {
			t.Fatalf("ResolveFile() = %+v, want the canonical file", ref)
		}
		if filepath.Base(ref.Path) != ratelimit.FileName {
			t.Fatalf("ResolveFile() path = %q, want the canonical name", ref.Path)
		}
	})
}
