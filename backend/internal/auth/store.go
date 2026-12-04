package auth

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"sync"
)

// keyFile is the on-disk schema: {"keys": [{"id", "key", "enabled"}]}.
type keyFile struct {
	Keys []Key `json:"keys"`
}

// Store holds the currently enabled API keys and reloads them from disk.
// A Store is safe for concurrent use: reloads replace an immutable snapshot
// while request goroutines read it.
type Store struct {
	path   string
	logger *slog.Logger

	mu   sync.RWMutex
	keys []Key
}

// NewStore returns a key store backed by path. The keys are not read until
// Reload is called.
func NewStore(path string, logger *slog.Logger) *Store {
	if logger == nil {
		logger = slog.Default()
	}
	return &Store{path: path, logger: logger}
}

// Path returns the key file path the store reloads from.
func (s *Store) Path() string {
	return s.path
}

// Count returns the number of enabled keys currently loaded.
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.keys)
}

// Valid reports whether candidate matches any enabled key. Every enabled key
// is compared with a constant-time comparison; there is no early exit.
func (s *Store) Valid(candidate string) bool {
	s.mu.RLock()
	keys := s.keys
	s.mu.RUnlock()

	var matched int
	for i := range keys {
		matched |= subtle.ConstantTimeCompare([]byte(keys[i].Key), []byte(candidate))
	}
	return matched == 1
}

// Reload re-reads the key file. A malformed file keeps the last known-good
// keys and is logged at ERROR. A missing file means no keys are configured
// (fail closed) and is logged as a warning. Reload returns an error only for
// unreadable or malformed files; the caller may log it, but the store has
// already preserved the safe state.
func (s *Store) Reload() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			s.replace(nil)
			s.logger.Warn("API key file not found; no API keys configured",
				"key_file", s.path)
			return nil
		}
		s.logger.Error("Failed to read API key file; keeping last known-good keys",
			"key_file", s.path,
			"error", err)
		return fmt.Errorf("read API key file %s: %w", s.path, err)
	}

	var file keyFile
	if err := json.Unmarshal(data, &file); err != nil {
		s.logger.Error("Failed to parse API key file; keeping last known-good keys",
			"key_file", s.path,
			"error", err)
		return fmt.Errorf("parse API key file %s: %w", s.path, err)
	}

	enabled := make([]Key, 0, len(file.Keys))
	for _, key := range file.Keys {
		if !key.Enabled {
			continue
		}
		if key.Key == "" {
			s.logger.Warn("Ignoring API key entry with an empty key",
				"key_id", key.ID)
			continue
		}
		enabled = append(enabled, key)
	}

	s.replace(enabled)
	s.logger.Info("API keys loaded",
		"key_file", s.path,
		"enabled_keys", len(enabled))
	return nil
}

// replace atomically installs a new immutable key snapshot.
func (s *Store) replace(keys []Key) {
	s.mu.Lock()
	s.keys = keys
	s.mu.Unlock()
}
