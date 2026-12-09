package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/developertyrone/notimulti/internal/auth"
	"github.com/developertyrone/notimulti/internal/ratelimit"
)

// Loader handles loading provider configurations from files
type Loader struct {
	configDir string
}

// LoadError names one provider file that failed to load. The error is returned
// rather than logged so callers can render it in the configuration report.
type LoadError struct {
	// File is the base name of the offending file.
	File string
	// Err is the parse or validation error for that file.
	Err error
}

// NewLoader creates a new configuration loader
func NewLoader(configDir string) *Loader {
	return &Loader{
		configDir: configDir,
	}
}

// LoadAll loads every valid provider configuration and discards per-file
// errors, which are available through LoadAllWithErrors. An unreadable or
// missing directory is returned as an error; individual invalid files are not.
func (l *Loader) LoadAll() ([]*ProviderConfig, error) {
	configs, _, err := l.LoadAllWithErrors()
	return configs, err
}

// LoadAllWithErrors loads every provider configuration and returns the valid
// ones plus one error per invalid file. All files are inspected before
// returning, so a report can name every problem in one pass. The API key file,
// its near-miss spellings, and both limits filenames are not providers and are
// skipped by name.
func (l *Loader) LoadAllWithErrors() ([]*ProviderConfig, []LoadError, error) {
	entries, err := os.ReadDir(l.configDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("config directory does not exist: %s", l.configDir)
		}
		return nil, nil, fmt.Errorf("failed to list config directory %s: %w", l.configDir, err)
	}

	var configs []*ProviderConfig
	var loadErrors []LoadError

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}

		file := filepath.Join(l.configDir, name)
		// api-keys.json, its near-miss spellings, and both limits filenames
		// live in the same directory but are not provider configs; auth.Store,
		// the diagnostics, and ratelimit.Reloader own them.
		if auth.IsKeyFile(file) || auth.IsNearMissKeyFile(file) || ratelimit.IsRateLimitFile(file) {
			continue
		}

		config, err := l.LoadFile(file)
		if err != nil {
			loadErrors = append(loadErrors, LoadError{File: name, Err: err})
			continue
		}
		configs = append(configs, config)
	}

	return configs, loadErrors, nil
}

// LoadFile loads a single provider configuration from a file
func (l *Loader) LoadFile(filename string) (*ProviderConfig, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	var config ProviderConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse JSON: %w", err)
	}
	config.SourceFile = filepath.Base(filename)

	// Validate the config
	if err := ValidateConfig(&config); err != nil {
		return nil, fmt.Errorf("validation failed: %w", err)
	}

	// Compute checksum for change detection
	if err := config.ComputeChecksum(); err != nil {
		return nil, fmt.Errorf("failed to compute checksum: %w", err)
	}

	return &config, nil
}

// GetConfigPath returns the absolute path for a config file
func (l *Loader) GetConfigPath(filename string) string {
	return filepath.Join(l.configDir, filename)
}
