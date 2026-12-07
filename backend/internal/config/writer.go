package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"

	"github.com/developertyrone/notimulti/internal/auth"
)

var (
	// ErrProviderExists is returned when the target provider config file
	// already exists. Creation never overwrites an existing provider.
	ErrProviderExists = errors.New("provider already exists")

	// ErrReadOnly is returned when the config directory cannot be written.
	// It maps to the documented 503 response, not a generic server error.
	ErrReadOnly = errors.New("config directory is read-only")
)

// providerIDPattern is the id shape accepted by the write API: 2-63
// characters, lowercase alphanumerics and hyphens, and never a leading
// hyphen. It is deliberately stricter than the loader's historical pattern
// because new ids are chosen through the API.
var providerIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)

// ValidateProviderID validates an id for a newly created provider.
func ValidateProviderID(id string) error {
	if id == "" {
		return &ValidationError{Field: "id", Message: "id is required"}
	}
	if !providerIDPattern.MatchString(id) {
		return &ValidationError{
			Field:   "id",
			Message: "id must be 2-63 characters of lowercase letters, numbers, or hyphens and start with a letter or number",
		}
	}
	if IsReservedID(id) {
		return &ValidationError{Field: "id", Message: fmt.Sprintf("id %q is reserved", id)}
	}
	return nil
}

// IsReservedID reports whether id would collide with a non-provider file in
// the config directory. The API key file is the only such file today.
func IsReservedID(id string) bool {
	return id == strings.TrimSuffix(auth.KeyFileName, ".json")
}

// Writer persists provider configurations into the watched config directory.
// Every write is validated first and then made visible atomically (temp file,
// fsync, rename). Writes are serialized so two creates cannot both claim the
// same id.
type Writer struct {
	configDir string
	mu        sync.Mutex
}

// NewWriter creates a writer for the given config directory.
func NewWriter(configDir string) *Writer {
	return &Writer{configDir: configDir}
}

// Create validates provider, refuses to overwrite an existing id, and writes
// <id>.json atomically into the config directory. It returns the config as
// reloaded from disk by the same loader the watcher uses, including the
// checksum clients poll for after the reload.
func (w *Writer) Create(provider *ProviderConfig) (*ProviderConfig, error) {
	if provider == nil {
		return nil, fmt.Errorf("provider config cannot be nil")
	}

	if err := ValidateProviderID(provider.ID); err != nil {
		return nil, err
	}
	if err := ValidateConfig(provider); err != nil {
		return nil, fmt.Errorf("validate provider %s: %w", provider.ID, err)
	}

	data, err := json.MarshalIndent(provider, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode provider %s: %w", provider.ID, err)
	}
	data = append(data, '\n')

	filename := provider.ID + ".json"
	path := filepath.Join(w.configDir, filename)

	w.mu.Lock()
	defer w.mu.Unlock()

	if _, err := os.Stat(path); err == nil {
		return nil, fmt.Errorf("%w: %s", ErrProviderExists, provider.ID)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("check provider %s: %w", provider.ID, classifyWriteError(err))
	}

	if err := writeFileAtomic(w.configDir, filename, data); err != nil {
		return nil, err
	}

	// Reload through the watcher's own path so the response's checksum is
	// exactly what GET /providers will report once the watcher applies it.
	loaded, err := NewLoader(w.configDir).LoadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reload written provider %s: %w", provider.ID, err)
	}
	return loaded, nil
}

// writeFileAtomic writes data to a hidden temp file in dir, fsyncs it, and
// renames it into place. Readers therefore see either no file or a complete
// file, never a partial one.
func writeFileAtomic(dir, filename string, data []byte) (err error) {
	temp, err := os.CreateTemp(dir, "."+filename+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp config file: %w", classifyWriteError(err))
	}
	tempName := temp.Name()
	defer func() {
		if err != nil {
			_ = temp.Close()
			_ = os.Remove(tempName)
		}
	}()

	if _, err = temp.Write(data); err != nil {
		return classifyWriteError(fmt.Errorf("write temp config file: %w", err))
	}
	if err = temp.Sync(); err != nil {
		return classifyWriteError(fmt.Errorf("sync temp config file: %w", err))
	}
	if err = temp.Close(); err != nil {
		return classifyWriteError(fmt.Errorf("close temp config file: %w", err))
	}
	if err = os.Rename(tempName, filepath.Join(dir, filename)); err != nil {
		return classifyWriteError(fmt.Errorf("rename temp config file: %w", err))
	}

	// Best effort: the rename is already atomic. Syncing the directory makes the
	// rename durable across a crash where the filesystem supports it.
	syncDirectory(dir)
	return nil
}

// classifyWriteError turns permission and read-only-filesystem failures into
// ErrReadOnly so the API can answer with the documented 503.
func classifyWriteError(err error) error {
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS) {
		return fmt.Errorf("%w: %w", ErrReadOnly, err)
	}
	return err
}

func syncDirectory(dir string) {
	handle, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = handle.Sync()
	_ = handle.Close()
}
