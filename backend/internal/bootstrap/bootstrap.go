// Package bootstrap creates the essential configuration files on a fresh
// installation: api-keys.json with one generated admin key, and
// rate-limits.json with the built-in defaults.
//
// Bootstrap is deliberately narrow. It writes only when a file is absent, so
// an existing file — valid, invalid, empty or unreadable — is never opened for
// writing or repaired. A near-miss spelling of the key filename suppresses the
// whole step, because minting a fresh key beside the operator's file would
// hand them a credential that is not the one they intended.
package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/developertyrone/notimulti/internal/auth"
	"github.com/developertyrone/notimulti/internal/ratelimit"
)

// InitialAdminKeyID is the id of the key generated on first start. It is an
// ordinary key entry: it can be disabled, rotated or removed like any other.
const InitialAdminKeyID = "initial-admin"

// Result describes what one bootstrap run created. AdminKey is the only copy
// of the generated secret; callers must print it once and never log it.
type Result struct {
	CreatedKeys   bool
	CreatedLimits bool
	AdminKeyID    string
	AdminKey      string
}

// Run creates any missing essential file in dir. It creates dir itself (0700)
// when missing, which is why it must never run in check mode. Existing files
// are left untouched. A write failure is returned as an error and leaves the
// affected file absent; the caller continues with the fail-closed behaviour.
func Run(dir string) (Result, error) {
	var result Result

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return result, fmt.Errorf("create config directory %s: %w", dir, err)
	}

	keyPath := filepath.Join(dir, auth.KeyFileName)
	keyExists, err := pathExists(keyPath)
	if err != nil {
		return result, fmt.Errorf("check key file %s: %w", keyPath, err)
	}
	// The near-miss diagnosis is fatal and is reported by diagnostics. Do not
	// create anything here: a fresh key beside the operator's file would be
	// mistaken for success.
	if !keyExists && hasNearMissKeyFile(dir) {
		return result, nil
	}

	var errs []error
	if !keyExists {
		key, writeErr := writeKeyFile(keyPath)
		if writeErr != nil {
			errs = append(errs, writeErr)
		} else {
			result.CreatedKeys = true
			result.AdminKeyID = InitialAdminKeyID
			result.AdminKey = key
		}
	}

	limitsPath := filepath.Join(dir, ratelimit.FileName)
	limitsExists, err := pathExists(limitsPath)
	if err != nil {
		errs = append(errs, fmt.Errorf("check limits file %s: %w", limitsPath, err))
	} else if !limitsExists {
		legacyPath := filepath.Join(dir, ratelimit.LegacyFileName)
		legacyExists, legacyErr := pathExists(legacyPath)
		if legacyErr != nil {
			errs = append(errs, fmt.Errorf("check legacy limits file %s: %w", legacyPath, legacyErr))
		} else if !legacyExists {
			// Never create the canonical file beside a legacy one: the canonical
			// name wins, so it would silently replace the operator's ceilings.
			if writeErr := writeLimitsFile(limitsPath); writeErr != nil {
				errs = append(errs, writeErr)
			} else {
				result.CreatedLimits = true
			}
		}
	}

	return result, errors.Join(errs...)
}

// Banner renders the one-time credential block. It is printed to standard
// output by the caller, never through the structured logger.
func Banner(id, key string) string {
	const rule = "================================================================"
	lines := []string{
		rule,
		" notimulti: generated an initial admin API key",
		" id:  " + id,
		" key: " + key,
		" This key is shown ONCE. Store it now; use it as X-API-Key.",
		" Change or rotate it by editing " + auth.KeyFileName + ".",
		rule,
	}
	return strings.Join(lines, "\n") + "\n"
}

// writeKeyFile generates the initial admin entry and writes the key file
// atomically. It returns the generated secret for the caller to print once.
func writeKeyFile(path string) (string, error) {
	key, err := auth.GenerateKey()
	if err != nil {
		return "", fmt.Errorf("generate initial admin key: %w", err)
	}

	file := struct {
		Keys []auth.Key `json:"keys"`
	}{
		Keys: []auth.Key{{
			ID:      InitialAdminKeyID,
			Key:     key,
			Enabled: true,
			Admin:   true,
		}},
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode initial key file: %w", err)
	}
	data = append(data, '\n')

	if err := writeFileAtomic(path, data, 0o600); err != nil {
		return "", err
	}
	return key, nil
}

// writeLimitsFile writes the built-in defaults explicitly so the operator can
// see and edit the ceilings.
func writeLimitsFile(path string) error {
	data, err := json.MarshalIndent(ratelimit.DefaultConfig(), "", "  ")
	if err != nil {
		return fmt.Errorf("encode default limits file: %w", err)
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data, 0o600)
}

// hasNearMissKeyFile reports whether dir contains a likely misspelling of the
// key filename. A directory that cannot be listed yields false; the write that
// follows then surfaces the real error.
func hasNearMissKeyFile(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if auth.IsNearMissKeyFile(entry.Name()) {
			return true
		}
	}
	return false
}

// pathExists distinguishes absence from other stat failures so an unreadable
// file is never treated as missing and overwritten.
func pathExists(path string) (bool, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// writeFileAtomic writes data to a hidden temp file in the target directory,
// fsyncs it, and renames it into place with the requested mode. Readers see
// either no file or a complete file, never a partial one.
func writeFileAtomic(path string, data []byte, mode os.FileMode) (err error) {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file for %s: %w", path, err)
	}
	tempName := temp.Name()
	defer func() {
		if err != nil {
			_ = temp.Close()
			_ = os.Remove(tempName)
		}
	}()

	if err = temp.Chmod(mode); err != nil {
		return fmt.Errorf("set mode on temp file for %s: %w", path, err)
	}
	if _, err = temp.Write(data); err != nil {
		return fmt.Errorf("write temp file for %s: %w", path, err)
	}
	if err = temp.Sync(); err != nil {
		return fmt.Errorf("sync temp file for %s: %w", path, err)
	}
	if err = temp.Close(); err != nil {
		return fmt.Errorf("close temp file for %s: %w", path, err)
	}
	if err = os.Rename(tempName, path); err != nil {
		return fmt.Errorf("rename temp file to %s: %w", path, err)
	}

	// Best effort: the rename is already atomic. Syncing the directory makes it
	// durable across a crash where the filesystem supports it.
	syncDirectory(dir)
	return nil
}

func syncDirectory(dir string) {
	handle, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = handle.Sync()
	_ = handle.Close()
}
