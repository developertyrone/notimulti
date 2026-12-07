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

	// ErrProviderNotFound is returned when an update targets an id that has no
	// provider config file.
	ErrProviderNotFound = errors.New("provider not found")

	// ErrReadOnly is returned when the config directory cannot be written.
	// It maps to the documented 503 response, not a generic server error.
	ErrReadOnly = errors.New("config directory is read-only")

	// ErrReloadFailed is returned when a file was written but the loader could
	// not read it back. The write happened, so callers must not report success.
	ErrReloadFailed = errors.New("reload failed")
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

// ValidateExistingProviderID validates an id used to address an existing
// provider file. It applies the loader's historical id rule rather than the
// stricter create rule, so a hand-written provider can still be edited through
// the API. The pattern also prevents path traversal through the path parameter.
func ValidateExistingProviderID(id string) error {
	if id == "" {
		return &ValidationError{Field: "id", Message: "id is required"}
	}
	if !idPattern.MatchString(id) {
		return &ValidationError{
			Field:   "id",
			Message: "id must contain only lowercase letters, numbers, and hyphens",
		}
	}
	if IsReservedID(id) {
		return &ValidationError{Field: "id", Message: fmt.Sprintf("id %q is reserved", id)}
	}
	return nil
}

// ProviderUpdate describes the mutable parts of an existing provider. A nil
// Enabled keeps the stored value; a nil Config keeps the stored config. Type is
// empty when unchanged and is rejected when it differs from the file.
type ProviderUpdate struct {
	ID      string
	Type    string
	Enabled *bool
	Config  map[string]interface{}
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

	filename := provider.ID + ".json"
	path := filepath.Join(w.configDir, filename)

	w.mu.Lock()
	defer w.mu.Unlock()

	if _, err := os.Stat(path); err == nil {
		return nil, fmt.Errorf("%w: %s", ErrProviderExists, provider.ID)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("check provider %s: %w", provider.ID, classifyWriteError(err))
	}

	return w.writeLocked(provider)
}

// Get loads one provider config from disk. It is the read side used by the
// detail endpoint's editable fields; the file remains the source of truth.
func (w *Writer) Get(id string) (*ProviderConfig, error) {
	if err := ValidateExistingProviderID(id); err != nil {
		return nil, err
	}
	return w.load(id)
}

// List loads every provider config from disk. Invalid files are skipped by the
// loader (and reported to stderr), matching the watcher's behaviour.
func (w *Writer) List() ([]*ProviderConfig, error) {
	configs, err := NewLoader(w.configDir).LoadAll()
	if err != nil {
		return nil, fmt.Errorf("list providers: %w", err)
	}
	return configs, nil
}

// Update replaces the mutable parts of an existing provider. The id and type
// are fixed by the existing file. Secrets left empty in the submitted config
// keep their stored values, which is what lets the edit form omit them.
func (w *Writer) Update(update *ProviderUpdate) (*ProviderConfig, error) {
	if update == nil {
		return nil, fmt.Errorf("provider update cannot be nil")
	}
	if err := ValidateExistingProviderID(update.ID); err != nil {
		return nil, err
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	existing, err := w.load(update.ID)
	if err != nil {
		return nil, err
	}

	if update.Type != "" && update.Type != existing.Type {
		return nil, &ValidationError{
			Field:   "type",
			Message: "type cannot be changed after creation",
		}
	}

	mergedConfig := existing.Config
	if update.Config != nil {
		mergedConfig = mergeSecrets(existing.Type, update.Config, existing.Config)
	}

	enabled := existing.Enabled
	if update.Enabled != nil {
		enabled = *update.Enabled
	}

	provider := &ProviderConfig{
		ID:      existing.ID,
		Type:    existing.Type,
		Enabled: enabled,
		Config:  mergedConfig,
	}
	if err := ValidateConfig(provider); err != nil {
		return nil, err
	}

	return w.writeLocked(provider)
}

// SetEnabled toggles only the enabled flag, preserving the stored config
// (including secrets the caller never sent).
func (w *Writer) SetEnabled(id string, enabled bool) (*ProviderConfig, error) {
	return w.Update(&ProviderUpdate{ID: id, Enabled: &enabled})
}

// Delete removes the provider's config file. Notification history lives in the
// database and is deliberately untouched: it is an audit trail, not part of
// the provider's definition. The watcher observes the removal and unregisters
// the provider, just as it applies a write.
func (w *Writer) Delete(id string) error {
	if err := ValidateExistingProviderID(id); err != nil {
		return err
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	path := filepath.Join(w.configDir, id+".json")
	if err := os.Remove(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: %s", ErrProviderNotFound, id)
		}
		return fmt.Errorf("delete provider %s: %w", id, classifyWriteError(err))
	}

	// The removal is atomic at the filesystem level; syncing the directory makes
	// it durable across a crash where the filesystem supports it.
	syncDirectory(w.configDir)
	return nil
}

// writeLocked validates, atomically replaces the provider file, and returns
// the config as reloaded through the watcher's own loader. Callers hold w.mu.
func (w *Writer) writeLocked(provider *ProviderConfig) (*ProviderConfig, error) {
	if err := ValidateConfig(provider); err != nil {
		return nil, err
	}

	data, err := json.MarshalIndent(provider, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode provider %s: %w", provider.ID, err)
	}
	data = append(data, '\n')

	filename := provider.ID + ".json"
	if err := writeFileAtomic(w.configDir, filename, data); err != nil {
		return nil, err
	}

	// Reload through the watcher's own path so the response's checksum is
	// exactly what GET /providers will report once the watcher applies it.
	loaded, err := NewLoader(w.configDir).LoadFile(filepath.Join(w.configDir, filename))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrReloadFailed, err)
	}
	return loaded, nil
}

// load reads and validates an existing provider file.
func (w *Writer) load(id string) (*ProviderConfig, error) {
	path := filepath.Join(w.configDir, id+".json")
	loaded, err := NewLoader(w.configDir).LoadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrProviderNotFound, id)
		}
		return nil, fmt.Errorf("load provider %s: %w", id, err)
	}
	return loaded, nil
}

// mergeSecrets copies the submitted config and restores any secret the caller
// left blank or omitted. An empty secret field means "unchanged".
func mergeSecrets(providerType string, submitted, stored map[string]interface{}) map[string]interface{} {
	merged := make(map[string]interface{}, len(submitted))
	for key, value := range submitted {
		merged[key] = value
	}

	for _, key := range secretKeys(providerType) {
		value, ok := merged[key].(string)
		if ok && value != "" {
			continue
		}
		if storedValue, ok := stored[key]; ok {
			merged[key] = storedValue
		}
	}

	return merged
}

func secretKeys(providerType string) []string {
	switch providerType {
	case "telegram":
		return []string{"bot_token"}
	case "email":
		return []string{"password"}
	default:
		return nil
	}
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
