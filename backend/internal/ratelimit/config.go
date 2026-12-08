// Package ratelimit implements the in-memory token buckets that protect the
// server from misbehaving callers. Buckets are per process: running N replicas
// multiplies the effective global limit by N.
package ratelimit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
)

const (
	// FileName is the fixed name of the rate limit file inside CONFIG_DIR.
	// The provider config loader must skip it because it globs *.json.
	FileName = "rate_limits.json"

	// DefaultRequestsPerMinute is the built-in key quota when the limits file
	// is missing, has no API section, or is invalid.
	DefaultRequestsPerMinute = 60

	// DefaultBurst is the built-in burst allowance that accompanies
	// DefaultRequestsPerMinute.
	DefaultBurst = 10

	// MinRequestsPerMinute and MaxRequestsPerMinute bound a configured rate.
	MinRequestsPerMinute = 1
	MaxRequestsPerMinute = 6000

	// MinBurst and MaxBurst bound a configured burst allowance.
	MinBurst = 1
	MaxBurst = 1000
)

// Limit configures one token bucket in requests per minute with an explicit
// burst cap.
type Limit struct {
	RequestsPerMinute int `json:"requests_per_minute"`
	Burst             int `json:"burst"`
}

// APIConfig is the key-quota section of the limits file: one default limit
// plus optional per-key overrides. The subject is the API key id.
type APIConfig struct {
	Default Limit            `json:"default"`
	Keys    map[string]Limit `json:"keys,omitempty"`
}

// DefaultAPIConfig returns the built-in key quota (60 requests/minute with a
// burst of 10).
func DefaultAPIConfig() APIConfig {
	return APIConfig{
		Default: Limit{
			RequestsPerMinute: DefaultRequestsPerMinute,
			Burst:             DefaultBurst,
		},
	}
}

// ConfigError names the field and value that made a limits file invalid.
type ConfigError struct {
	Field  string
	Value  int
	Reason string
}

// Error implements error.
func (e *ConfigError) Error() string {
	return fmt.Sprintf("rate limit %s=%d %s", e.Field, e.Value, e.Reason)
}

// fileConfig mirrors the on-disk schema. The providers section is deliberately
// ignored here; the send-rate limits belong to the delivery pipeline.
type fileConfig struct {
	API *apiSection `json:"api"`
}

type apiSection struct {
	Default *Limit           `json:"default"`
	Keys    map[string]Limit `json:"keys"`
}

// ParseAPIConfig parses and validates the API section of a limits file. A
// missing section or missing default yields the built-in defaults. Any invalid
// value rejects the file as a whole so a typo can never silently remove
// protection.
func ParseAPIConfig(data []byte) (APIConfig, error) {
	var file fileConfig
	if err := json.Unmarshal(data, &file); err != nil {
		return APIConfig{}, fmt.Errorf("parse rate limit file: %w", err)
	}

	cfg := DefaultAPIConfig()
	if file.API == nil {
		return cfg, nil
	}

	if file.API.Default != nil {
		if err := validateLimit("api.default", *file.API.Default); err != nil {
			return APIConfig{}, err
		}
		cfg.Default = *file.API.Default
	}

	if len(file.API.Keys) == 0 {
		return cfg, nil
	}

	// Validate in name order so the reported error is deterministic.
	names := make([]string, 0, len(file.API.Keys))
	for name := range file.API.Keys {
		names = append(names, name)
	}
	sort.Strings(names)

	cfg.Keys = make(map[string]Limit, len(file.API.Keys))
	for _, name := range names {
		limit := file.API.Keys[name]
		if err := validateLimit("api.keys."+name, limit); err != nil {
			return APIConfig{}, err
		}
		cfg.Keys[name] = limit
	}

	return cfg, nil
}

func validateLimit(prefix string, limit Limit) error {
	if limit.RequestsPerMinute < MinRequestsPerMinute || limit.RequestsPerMinute > MaxRequestsPerMinute {
		return &ConfigError{
			Field:  prefix + ".requests_per_minute",
			Value:  limit.RequestsPerMinute,
			Reason: fmt.Sprintf("must be between %d and %d", MinRequestsPerMinute, MaxRequestsPerMinute),
		}
	}
	if limit.Burst < MinBurst || limit.Burst > MaxBurst {
		return &ConfigError{
			Field:  prefix + ".burst",
			Value:  limit.Burst,
			Reason: fmt.Sprintf("must be between %d and %d", MinBurst, MaxBurst),
		}
	}
	return nil
}

// LoadAPIConfig reads rate_limits.json from configDir and returns the key
// quota to apply. A missing file is normal and yields the built-in defaults.
// An unreadable or invalid file is logged at error and also yields the
// defaults, so a configuration mistake can never disable limiting.
func LoadAPIConfig(configDir string, logger *slog.Logger) APIConfig {
	if logger == nil {
		logger = slog.Default()
	}

	path := filepath.Join(configDir, FileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			logger.Info("Rate limit file not found; using built-in defaults",
				"file", path,
				"requests_per_minute", DefaultRequestsPerMinute,
				"burst", DefaultBurst,
			)
			return DefaultAPIConfig()
		}
		logger.Error("Failed to read rate limit file; using built-in defaults",
			"file", path,
			"error", err,
		)
		return DefaultAPIConfig()
	}

	cfg, err := ParseAPIConfig(data)
	if err != nil {
		attrs := []any{"file", path, "error", err}
		var configErr *ConfigError
		if errors.As(err, &configErr) {
			attrs = append(attrs, "field", configErr.Field, "value", configErr.Value)
		}
		logger.Error("Invalid rate limit file; using built-in defaults", attrs...)
		return DefaultAPIConfig()
	}

	logger.Info("Rate limits loaded",
		"file", path,
		"requests_per_minute", cfg.Default.RequestsPerMinute,
		"burst", cfg.Default.Burst,
		"key_overrides", len(cfg.Keys),
	)
	return cfg
}
