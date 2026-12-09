// Package ratelimit implements the in-memory token buckets that protect the
// server from misbehaving callers and from overwhelming upstream providers.
// Buckets are per process: running N replicas multiplies the effective global
// limit by N.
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
	// FileName is the canonical name of the rate limit file inside CONFIG_DIR.
	// The provider config loader must skip it because it globs *.json.
	FileName = "rate-limits.json"

	// LegacyFileName is the pre-Round-29 name of the rate limit file. It is
	// still read so existing deployments keep their ceilings, but the canonical
	// FileName wins when both exist.
	LegacyFileName = "rate_limits.json"

	// DefaultRequestsPerMinute is the built-in key quota when the limits file
	// is missing, has no API section, or is invalid.
	DefaultRequestsPerMinute = 60

	// DefaultBurst is the built-in burst allowance that accompanies
	// DefaultRequestsPerMinute.
	DefaultBurst = 10

	// MinRequestsPerMinute and MaxRequestsPerMinute bound a configured rate.
	MinRequestsPerMinute = 1
	MaxRequestsPerMinute = 6000

	// DefaultSendsPerMinute is the built-in provider send rate when the limits
	// file is missing, has no providers section, or is invalid.
	DefaultSendsPerMinute = 30

	// DefaultSendBurst is the built-in burst allowance that accompanies
	// DefaultSendsPerMinute.
	DefaultSendBurst = 10

	// MinSendsPerMinute and MaxSendsPerMinute bound a configured send rate.
	MinSendsPerMinute = 1
	MaxSendsPerMinute = 6000

	// MinBurst and MaxBurst bound a configured burst allowance.
	MinBurst = 1
	MaxBurst = 1000
)

// IsRateLimitFile reports whether path names either the canonical limits file
// or its legacy alias. The comparison is by exact base name so provider
// configs with similar names are still treated as providers.
func IsRateLimitFile(path string) bool {
	base := filepath.Base(path)
	return base == FileName || base == LegacyFileName
}

// FileRef identifies the limits file a directory resolves to.
type FileRef struct {
	// Path is the file to read. It is empty when no limits file exists.
	Path string
	// Legacy reports that Path uses the deprecated underscore name.
	Legacy bool
	// Exists reports whether a limits file is present.
	Exists bool
}

// ResolveFile returns the limits file to read from dir: the canonical
// rate-limits.json when present, otherwise the legacy rate_limits.json. When
// neither exists Exists is false and Path is empty. Resolution is purely by
// filename; parsing is the caller's responsibility.
func ResolveFile(dir string) (FileRef, error) {
	canonical := filepath.Join(dir, FileName)
	exists, err := fileExists(canonical)
	if err != nil {
		return FileRef{}, fmt.Errorf("check rate limit file %s: %w", canonical, err)
	}
	if exists {
		return FileRef{Path: canonical, Exists: true}, nil
	}

	legacy := filepath.Join(dir, LegacyFileName)
	exists, err = fileExists(legacy)
	if err != nil {
		return FileRef{}, fmt.Errorf("check rate limit file %s: %w", legacy, err)
	}
	if exists {
		return FileRef{Path: legacy, Legacy: true, Exists: true}, nil
	}

	return FileRef{}, nil
}

// fileExists reports whether path exists, distinguishing absence from other
// stat failures so an unreadable directory is not mistaken for a missing file.
func fileExists(path string) (bool, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// Limit configures one key-quota token bucket in requests per minute with an
// explicit burst cap.
type Limit struct {
	RequestsPerMinute int `json:"requests_per_minute"`
	Burst             int `json:"burst"`
}

// SendLimit configures one provider send-rate token bucket in sends per minute
// with an explicit burst cap.
type SendLimit struct {
	SendsPerMinute int `json:"sends_per_minute"`
	Burst          int `json:"burst"`
}

// APIConfig is the key-quota section of the limits file: one default limit
// plus optional per-key overrides. The subject is the API key id.
type APIConfig struct {
	Default Limit            `json:"default"`
	Keys    map[string]Limit `json:"keys,omitempty"`
}

// ProvidersConfig is the provider send-rate section of the limits file: one
// default limit plus optional per-instance overrides. The subject is the
// provider instance id.
type ProvidersConfig struct {
	Default   SendLimit            `json:"default"`
	Instances map[string]SendLimit `json:"instances,omitempty"`
}

// Config is the complete limits file: the key quota and the provider send rate
// are validated together, so one bad value rejects the file as a whole. The
// JSON tags let bootstrap write the built-in defaults in the documented shape.
type Config struct {
	API       APIConfig       `json:"api"`
	Providers ProvidersConfig `json:"providers"`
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

// DefaultProvidersConfig returns the built-in provider send rate (30
// sends/minute with a burst of 10).
func DefaultProvidersConfig() ProvidersConfig {
	return ProvidersConfig{
		Default: SendLimit{
			SendsPerMinute: DefaultSendsPerMinute,
			Burst:          DefaultSendBurst,
		},
	}
}

// DefaultConfig returns the built-in limits used when the file is missing or
// invalid.
func DefaultConfig() Config {
	return Config{
		API:       DefaultAPIConfig(),
		Providers: DefaultProvidersConfig(),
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

// fileConfig mirrors the on-disk schema.
type fileConfig struct {
	API       *apiSection       `json:"api"`
	Providers *providersSection `json:"providers"`
}

type apiSection struct {
	Default *Limit           `json:"default"`
	Keys    map[string]Limit `json:"keys"`
}

type providersSection struct {
	Default   *SendLimit           `json:"default"`
	Instances map[string]SendLimit `json:"instances"`
}

// ParseConfig parses and validates both sections of a limits file. A missing
// section or missing default yields the built-in defaults for that section.
// Any invalid value rejects the file as a whole so a typo can never silently
// remove protection.
func ParseConfig(data []byte) (Config, error) {
	var file fileConfig
	if err := json.Unmarshal(data, &file); err != nil {
		return Config{}, fmt.Errorf("parse rate limit file: %w", err)
	}

	api, err := parseAPISection(file.API)
	if err != nil {
		return Config{}, err
	}
	providers, err := parseProvidersSection(file.Providers)
	if err != nil {
		return Config{}, err
	}

	return Config{API: api, Providers: providers}, nil
}

// ParseAPIConfig parses and validates a limits file and returns its API
// section. The providers section is validated as well, because a malformed
// file is rejected as a whole.
func ParseAPIConfig(data []byte) (APIConfig, error) {
	cfg, err := ParseConfig(data)
	if err != nil {
		return APIConfig{}, err
	}
	return cfg.API, nil
}

// ParseProvidersConfig parses and validates a limits file and returns its
// providers section. The API section is validated as well, because a malformed
// file is rejected as a whole.
func ParseProvidersConfig(data []byte) (ProvidersConfig, error) {
	cfg, err := ParseConfig(data)
	if err != nil {
		return ProvidersConfig{}, err
	}
	return cfg.Providers, nil
}

func parseAPISection(section *apiSection) (APIConfig, error) {
	cfg := DefaultAPIConfig()
	if section == nil {
		return cfg, nil
	}

	if section.Default != nil {
		if err := validateLimit("api.default", *section.Default); err != nil {
			return APIConfig{}, err
		}
		cfg.Default = *section.Default
	}

	if len(section.Keys) == 0 {
		return cfg, nil
	}

	// Validate in name order so the reported error is deterministic.
	names := make([]string, 0, len(section.Keys))
	for name := range section.Keys {
		names = append(names, name)
	}
	sort.Strings(names)

	cfg.Keys = make(map[string]Limit, len(section.Keys))
	for _, name := range names {
		limit := section.Keys[name]
		if err := validateLimit("api.keys."+name, limit); err != nil {
			return APIConfig{}, err
		}
		cfg.Keys[name] = limit
	}

	return cfg, nil
}

func parseProvidersSection(section *providersSection) (ProvidersConfig, error) {
	cfg := DefaultProvidersConfig()
	if section == nil {
		return cfg, nil
	}

	if section.Default != nil {
		if err := validateSendLimit("providers.default", *section.Default); err != nil {
			return ProvidersConfig{}, err
		}
		cfg.Default = *section.Default
	}

	if len(section.Instances) == 0 {
		return cfg, nil
	}

	// Validate in name order so the reported error is deterministic.
	names := make([]string, 0, len(section.Instances))
	for name := range section.Instances {
		names = append(names, name)
	}
	sort.Strings(names)

	cfg.Instances = make(map[string]SendLimit, len(section.Instances))
	for _, name := range names {
		limit := section.Instances[name]
		if err := validateSendLimit("providers.instances."+name, limit); err != nil {
			return ProvidersConfig{}, err
		}
		cfg.Instances[name] = limit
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

func validateSendLimit(prefix string, limit SendLimit) error {
	if limit.SendsPerMinute < MinSendsPerMinute || limit.SendsPerMinute > MaxSendsPerMinute {
		return &ConfigError{
			Field:  prefix + ".sends_per_minute",
			Value:  limit.SendsPerMinute,
			Reason: fmt.Sprintf("must be between %d and %d", MinSendsPerMinute, MaxSendsPerMinute),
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

// LoadConfig reads the limits file from configDir and returns the key quota
// and provider send rate to apply. The canonical rate-limits.json wins; the
// legacy rate_limits.json is read when the canonical file is absent, with a
// warning naming the canonical filename. A missing file is normal and yields
// the built-in defaults. An unreadable or invalid file is logged at error and
// also yields the defaults, so a configuration mistake can never disable
// limiting.
func LoadConfig(configDir string, logger *slog.Logger) Config {
	if logger == nil {
		logger = slog.Default()
	}

	ref, err := ResolveFile(configDir)
	if err != nil {
		logger.Error("Failed to resolve rate limit file; using built-in defaults",
			"error", err,
		)
		return DefaultConfig()
	}
	if !ref.Exists {
		logger.Info("Rate limit file not found; using built-in defaults",
			"file", filepath.Join(configDir, FileName),
			"requests_per_minute", DefaultRequestsPerMinute,
			"burst", DefaultBurst,
			"sends_per_minute", DefaultSendsPerMinute,
			"send_burst", DefaultSendBurst,
		)
		return DefaultConfig()
	}

	data, err := os.ReadFile(ref.Path)
	if err != nil {
		logger.Error("Failed to read rate limit file; using built-in defaults",
			"file", ref.Path,
			"error", err,
		)
		return DefaultConfig()
	}

	cfg, err := ParseConfig(data)
	if err != nil {
		attrs := []any{"file", ref.Path, "error", err}
		var configErr *ConfigError
		if errors.As(err, &configErr) {
			attrs = append(attrs, "field", configErr.Field, "value", configErr.Value)
		}
		logger.Error("Invalid rate limit file; using built-in defaults", attrs...)
		return DefaultConfig()
	}

	if ref.Legacy {
		logger.Warn("Legacy rate limit filename; rename to the canonical name",
			"file", ref.Path,
			"canonical", filepath.Join(configDir, FileName),
		)
	}

	logger.Info("Rate limits loaded",
		"file", ref.Path,
		"requests_per_minute", cfg.API.Default.RequestsPerMinute,
		"burst", cfg.API.Default.Burst,
		"key_overrides", len(cfg.API.Keys),
		"sends_per_minute", cfg.Providers.Default.SendsPerMinute,
		"send_burst", cfg.Providers.Default.Burst,
		"provider_overrides", len(cfg.Providers.Instances),
	)
	return cfg
}

// LoadAPIConfig reads the limits file and returns its key-quota section. A
// missing or invalid file yields the built-in defaults.
func LoadAPIConfig(configDir string, logger *slog.Logger) APIConfig {
	return LoadConfig(configDir, logger).API
}

// LoadProvidersConfig reads the limits file and returns its provider send-rate
// section. A missing or invalid file yields the built-in defaults.
func LoadProvidersConfig(configDir string, logger *slog.Logger) ProvidersConfig {
	return LoadConfig(configDir, logger).Providers
}
