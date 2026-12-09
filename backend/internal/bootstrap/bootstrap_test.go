package bootstrap_test

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/developertyrone/notimulti/internal/auth"
	"github.com/developertyrone/notimulti/internal/bootstrap"
	"github.com/developertyrone/notimulti/internal/ratelimit"
)

const (
	existingKeys   = `{"keys":[{"id":"existing","key":"nm_existing_key_0123456789abcdef","enabled":true}]}`
	existingLimits = `{
		"api": {"default": {"requests_per_minute": 11, "burst": 3}},
		"providers": {"default": {"sends_per_minute": 7, "burst": 2}}
	}`
)

func writeBootstrapFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func readBootstrapFile(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return data
}

func fileMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return info.Mode().Perm()
}

// snapshotDirectory records every regular file's name, mode and content so a
// second bootstrap run can be proven to change nothing.
func snapshotDirectory(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	snapshot := make(map[string]string, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			t.Fatalf("stat %s: %v", entry.Name(), err)
		}
		snapshot[entry.Name()] = info.Mode().String() + "\x00" + string(readBootstrapFile(t, dir, entry.Name()))
	}
	return snapshot
}

func TestRunCreatesEssentialsInEmptyDirectory(t *testing.T) {
	dir := t.TempDir()

	result, err := bootstrap.Run(dir)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !result.CreatedKeys || !result.CreatedLimits {
		t.Fatalf("Result = %+v, want both files reported as created", result)
	}
	if result.AdminKeyID != bootstrap.InitialAdminKeyID {
		t.Fatalf("AdminKeyID = %q, want %q", result.AdminKeyID, bootstrap.InitialAdminKeyID)
	}
	if !strings.HasPrefix(result.AdminKey, "nm_") {
		t.Fatalf("AdminKey = %q, want an nm_ key", result.AdminKey)
	}

	keyPath := filepath.Join(dir, auth.KeyFileName)
	if mode := fileMode(t, keyPath); mode != 0o600 {
		t.Fatalf("%s mode = %o, want 600", auth.KeyFileName, mode)
	}

	entries, err := auth.ParseKeyFile(readBootstrapFile(t, dir, auth.KeyFileName))
	if err != nil {
		t.Fatalf("parse generated key file: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("generated %d key entries, want exactly 1", len(entries))
	}
	entry := entries[0]
	if entry.ID != bootstrap.InitialAdminKeyID || !entry.Enabled || !entry.Admin {
		t.Fatalf("generated entry = %+v, want an enabled admin with id %q", entry, bootstrap.InitialAdminKeyID)
	}
	if entry.Key != result.AdminKey {
		t.Fatalf("stored key does not match the printed key")
	}

	limitsPath := filepath.Join(dir, ratelimit.FileName)
	if mode := fileMode(t, limitsPath); mode != 0o600 {
		t.Fatalf("%s mode = %o, want 600", ratelimit.FileName, mode)
	}
	cfg, err := ratelimit.ParseConfig(readBootstrapFile(t, dir, ratelimit.FileName))
	if err != nil {
		t.Fatalf("parse generated limits file: %v", err)
	}
	if !reflect.DeepEqual(cfg, ratelimit.DefaultConfig()) {
		t.Fatalf("generated limits = %+v, want the built-in defaults %+v", cfg, ratelimit.DefaultConfig())
	}

	if _, err := os.Stat(filepath.Join(dir, ratelimit.LegacyFileName)); !os.IsNotExist(err) {
		t.Fatalf("bootstrap created the legacy %s instead of the canonical file", ratelimit.LegacyFileName)
	}
}

func TestRunSecondStartChangesNothing(t *testing.T) {
	dir := t.TempDir()

	first, err := bootstrap.Run(dir)
	if err != nil {
		t.Fatalf("first Run() error = %v", err)
	}
	if first.AdminKey == "" {
		t.Fatal("first Run() printed no key")
	}
	before := snapshotDirectory(t, dir)

	second, err := bootstrap.Run(dir)
	if err != nil {
		t.Fatalf("second Run() error = %v", err)
	}
	if second.CreatedKeys || second.CreatedLimits || second.AdminKey != "" || second.AdminKeyID != "" {
		t.Fatalf("second Run() = %+v, want no creations and no key", second)
	}

	after := snapshotDirectory(t, dir)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("second Run() changed the directory:\nbefore: %v\nafter:  %v", before, after)
	}
}

func TestRunLeavesExistingFilesUntouched(t *testing.T) {
	dir := t.TempDir()
	writeBootstrapFile(t, dir, auth.KeyFileName, existingKeys)
	writeBootstrapFile(t, dir, ratelimit.FileName, existingLimits)
	before := snapshotDirectory(t, dir)

	result, err := bootstrap.Run(dir)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.CreatedKeys || result.CreatedLimits || result.AdminKey != "" {
		t.Fatalf("Run() = %+v, want no creations beside existing files", result)
	}

	after := snapshotDirectory(t, dir)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("Run() changed existing files:\nbefore: %v\nafter:  %v", before, after)
	}
}

func TestRunDoesNotRepairInvalidKeyFile(t *testing.T) {
	dir := t.TempDir()
	invalid := `{"keys": [`
	writeBootstrapFile(t, dir, auth.KeyFileName, invalid)

	result, err := bootstrap.Run(dir)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.CreatedKeys || result.AdminKey != "" || result.AdminKeyID != "" {
		t.Fatalf("Run() = %+v, want the invalid key file left alone", result)
	}
	if got := string(readBootstrapFile(t, dir, auth.KeyFileName)); got != invalid {
		t.Fatalf("invalid key file was modified: %q", got)
	}
	if !result.CreatedLimits {
		t.Fatal("Run() did not create the missing limits file")
	}
}

func TestRunDoesNotRepairInvalidLimitsFile(t *testing.T) {
	dir := t.TempDir()
	invalid := `{"api": {"default": {"requests_per_minute": 7000, "burst": 3}}}`
	writeBootstrapFile(t, dir, ratelimit.FileName, invalid)

	result, err := bootstrap.Run(dir)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !result.CreatedKeys {
		t.Fatal("Run() did not create the missing key file")
	}
	if result.CreatedLimits {
		t.Fatal("Run() rewrote an invalid limits file")
	}
	if got := string(readBootstrapFile(t, dir, ratelimit.FileName)); got != invalid {
		t.Fatalf("invalid limits file was modified: %q", got)
	}
}

func TestRunSkipsEverythingOnNearMissKeyFilename(t *testing.T) {
	dir := t.TempDir()
	writeBootstrapFile(t, dir, "api_keys.json", existingKeys)

	result, err := bootstrap.Run(dir)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.CreatedKeys || result.CreatedLimits || result.AdminKey != "" {
		t.Fatalf("Run() = %+v, want bootstrap suppressed by the near-miss filename", result)
	}

	for _, name := range []string{auth.KeyFileName, ratelimit.FileName, ratelimit.LegacyFileName} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("Run() created %s beside a near-miss key file", name)
		}
	}
	if got := string(readBootstrapFile(t, dir, "api_keys.json")); got != existingKeys {
		t.Fatalf("near-miss file was modified: %q", got)
	}
}

func TestRunDoesNotShadowLegacyLimitsFile(t *testing.T) {
	dir := t.TempDir()
	writeBootstrapFile(t, dir, ratelimit.LegacyFileName, existingLimits)

	result, err := bootstrap.Run(dir)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !result.CreatedKeys {
		t.Fatal("Run() did not create the missing key file")
	}
	if result.CreatedLimits {
		t.Fatal("Run() created the canonical file beside a legacy limits file")
	}
	if _, err := os.Stat(filepath.Join(dir, ratelimit.FileName)); !os.IsNotExist(err) {
		t.Fatalf("Run() created %s; the canonical file would shadow the legacy limits", ratelimit.FileName)
	}
	if got := string(readBootstrapFile(t, dir, ratelimit.LegacyFileName)); got != existingLimits {
		t.Fatalf("legacy limits file was modified: %q", got)
	}
}

func TestRunCreatesMissingDirectory(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "configs")

	if _, err := bootstrap.Run(dir); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("config directory was not created: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("%s is not a directory", dir)
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		t.Fatalf("created directory mode = %o, want 700", mode)
	}
	for _, name := range []string{auth.KeyFileName, ratelimit.FileName} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s was not created: %v", name, err)
		}
	}
}

func TestRunWriteFailureLeavesFilesAbsent(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}

	dir := t.TempDir()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("make directory read-only: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	result, err := bootstrap.Run(dir)
	if err == nil {
		t.Fatal("Run() error = nil, want a write failure")
	}
	if result.CreatedKeys || result.CreatedLimits || result.AdminKey != "" {
		t.Fatalf("Run() = %+v, want nothing created on a write failure", result)
	}
	if bytes.Contains([]byte(err.Error()), []byte("nm_")) {
		t.Fatalf("bootstrap error leaks key material: %v", err)
	}
	for _, name := range []string{auth.KeyFileName, ratelimit.FileName} {
		if _, statErr := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(statErr) {
			t.Fatalf("%s exists after a failed write", name)
		}
	}
}

func TestBannerNamesTheKeyAndTheOneTimeWarning(t *testing.T) {
	banner := bootstrap.Banner(bootstrap.InitialAdminKeyID, "nm_banner_key")

	for _, want := range []string{
		"generated an initial admin API key",
		bootstrap.InitialAdminKeyID,
		"nm_banner_key",
		"ONCE",
		"X-API-Key",
		auth.KeyFileName,
	} {
		if !strings.Contains(banner, want) {
			t.Fatalf("banner does not contain %q:\n%s", want, banner)
		}
	}
	if !strings.HasSuffix(banner, "\n") {
		t.Fatal("banner does not end with a newline")
	}
}
