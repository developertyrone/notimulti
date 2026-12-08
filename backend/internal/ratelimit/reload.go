package ratelimit

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
)

// Reloader loads rate_limits.json and applies it to the live limiters. A
// successful reload replaces the configuration while keeping every existing
// bucket's tokens and refill timestamp. A malformed or out-of-range file is
// rejected as a whole and the previous limits stay in force.
type Reloader struct {
	configDir      string
	api            *Limiter
	providers      *Limiter
	logger         *slog.Logger
	knownKeys      func() []string
	knownProviders func() []string
}

// ReloaderOption customizes optional Reloader behaviour.
type ReloaderOption func(*Reloader)

// WithKnownKeys supplies the ids of the currently configured API keys.
// Overrides that match none of them are still applied but logged at WARN.
func WithKnownKeys(ids func() []string) ReloaderOption {
	return func(r *Reloader) { r.knownKeys = ids }
}

// WithKnownProviders supplies the ids of the currently registered provider
// instances. Overrides that match none of them are still applied but logged
// at WARN.
func WithKnownProviders(ids func() []string) ReloaderOption {
	return func(r *Reloader) { r.knownProviders = ids }
}

// NewReloader returns a reloader that applies rate_limits.json to the supplied
// limiters. A nil logger falls back to slog.Default.
func NewReloader(configDir string, api, providers *Limiter, logger *slog.Logger, opts ...ReloaderOption) *Reloader {
	if logger == nil {
		logger = slog.Default()
	}

	r := &Reloader{
		configDir: configDir,
		api:       api,
		providers: providers,
		logger:    logger,
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// Reload reads the limits file and applies it. A missing file restores the
// built-in defaults, matching startup. An unreadable, malformed, or
// out-of-range file leaves the current limits untouched, logs the offending
// field and value at ERROR, and returns the error; callers may log it, but the
// safe state has already been preserved.
func (r *Reloader) Reload() error {
	path := filepath.Join(r.configDir, FileName)

	cfg, err := readConfigFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			cfg = DefaultConfig()
			r.logger.Info("Rate limit file not found; using built-in defaults",
				"file", path,
				"requests_per_minute", DefaultRequestsPerMinute,
				"burst", DefaultBurst,
				"sends_per_minute", DefaultSendsPerMinute,
				"send_burst", DefaultSendBurst,
			)
		} else {
			attrs := []any{"file", path, "error", err}
			var configErr *ConfigError
			if errors.As(err, &configErr) {
				attrs = append(attrs, "field", configErr.Field, "value", configErr.Value)
			}
			r.logger.Error("Invalid rate limit file; keeping previous limits", attrs...)
			return err
		}
	}

	if r.api != nil {
		r.api.ApplyAPIConfig(cfg.API)
	}
	if r.providers != nil {
		r.providers.ApplyProvidersConfig(cfg.Providers)
	}
	r.warnUnknownOverrides(cfg)

	r.logger.Info("Rate limits reloaded",
		"file", path,
		"requests_per_minute", cfg.API.Default.RequestsPerMinute,
		"burst", cfg.API.Default.Burst,
		"key_overrides", len(cfg.API.Keys),
		"sends_per_minute", cfg.Providers.Default.SendsPerMinute,
		"send_burst", cfg.Providers.Default.Burst,
		"provider_overrides", len(cfg.Providers.Instances),
	)
	return nil
}

// warnUnknownOverrides accepts overrides for subjects that do not exist yet —
// the file may be written before the key or provider is added — but makes the
// mismatch visible at WARN.
func (r *Reloader) warnUnknownOverrides(cfg Config) {
	if r.knownKeys != nil {
		known := subjectSet(r.knownKeys())
		for _, id := range sortedKeys(cfg.API.Keys) {
			if _, ok := known[id]; ok {
				continue
			}
			limit := cfg.API.Keys[id]
			r.logger.Warn("Rate limit override names an unknown API key; applying anyway",
				"key_id", id,
				"requests_per_minute", limit.RequestsPerMinute,
				"burst", limit.Burst)
		}
	}

	if r.knownProviders != nil {
		known := subjectSet(r.knownProviders())
		for _, id := range sortedKeys(cfg.Providers.Instances) {
			if _, ok := known[id]; ok {
				continue
			}
			limit := cfg.Providers.Instances[id]
			r.logger.Warn("Rate limit override names an unknown provider; applying anyway",
				"provider_id", id,
				"sends_per_minute", limit.SendsPerMinute,
				"burst", limit.Burst)
		}
	}
}

func readConfigFile(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read rate limit file %s: %w", path, err)
	}

	cfg, err := ParseConfig(data)
	if err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func subjectSet(ids []string) map[string]struct{} {
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		set[id] = struct{}{}
	}
	return set
}

// sortedKeys returns the map keys in name order so warnings are deterministic.
func sortedKeys[V any](limits map[string]V) []string {
	names := make([]string, 0, len(limits))
	for name := range limits {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
