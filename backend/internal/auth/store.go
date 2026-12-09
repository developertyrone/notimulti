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

// ParseKeyFile decodes an api-keys.json payload and returns every entry as
// written, including disabled entries and entries with an empty key. Callers
// that need the usable keys must filter with EnabledKeys.
func ParseKeyFile(data []byte) ([]Key, error) {
	var file keyFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("parse API key file: %w", err)
	}
	return file.Keys, nil
}

// EnabledKeys returns the entries that can authenticate a request: enabled
// and carrying a non-empty key, in file order.
func EnabledKeys(keys []Key) []Key {
	enabled := make([]Key, 0, len(keys))
	for _, key := range keys {
		if !key.Enabled || key.Key == "" {
			continue
		}
		enabled = append(enabled, key)
	}
	return enabled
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

// IDs returns the ids of the enabled keys currently loaded, in file order. It
// lets rate-limit validation report overrides that name a key which does not
// exist without exposing any key material.
func (s *Store) IDs() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ids := make([]string, 0, len(s.keys))
	for _, key := range s.keys {
		ids = append(ids, key.ID)
	}
	return ids
}

// Identify resolves candidate to the id and authority of the enabled key it
// matches. The id is the quota subject used by rate limiting. Every enabled
// key is compared with a constant-time comparison; there is no early exit. A
// send-only key is valid but not admin. Unknown, disabled, and empty
// candidates resolve to no id and no authority.
func (s *Store) Identify(candidate string) (id string, valid, admin bool) {
	s.mu.RLock()
	keys := s.keys
	s.mu.RUnlock()

	var matched int
	var adminMatched int
	for i := range keys {
		equal := subtle.ConstantTimeCompare([]byte(keys[i].Key), []byte(candidate))
		if equal == 1 {
			id = keys[i].ID
		}
		matched |= equal
		if keys[i].Admin {
			adminMatched |= equal
		}
	}
	return id, matched == 1, adminMatched == 1
}

// Authority reports whether candidate matches any enabled key and whether the
// matched key carries admin authority.
func (s *Store) Authority(candidate string) (valid, admin bool) {
	_, valid, admin = s.Identify(candidate)
	return valid, admin
}

// Valid reports whether candidate matches any enabled key.
func (s *Store) Valid(candidate string) bool {
	valid, _ := s.Authority(candidate)
	return valid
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

	keys, err := ParseKeyFile(data)
	if err != nil {
		s.logger.Error("Failed to parse API key file; keeping last known-good keys",
			"key_file", s.path,
			"error", err)
		return fmt.Errorf("parse API key file %s: %w", s.path, err)
	}

	enabled := make([]Key, 0, len(keys))
	for _, key := range keys {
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
