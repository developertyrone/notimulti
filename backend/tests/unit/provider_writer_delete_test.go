package unit

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/developertyrone/notimulti/internal/config"
)

func TestProviderWriterDeleteRemovesOnlyTheProviderFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writer := config.NewWriter(dir)

	if _, err := writer.Create(telegramProviderConfig("delete-me")); err != nil {
		t.Fatalf("Create(delete-me) error = %v", err)
	}
	if _, err := writer.Create(emailProviderConfig("keep-me")); err != nil {
		t.Fatalf("Create(keep-me) error = %v", err)
	}

	if err := writer.Delete("delete-me"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "delete-me.json")); !os.IsNotExist(err) {
		t.Errorf("deleted provider file still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "keep-me.json")); err != nil {
		t.Errorf("Delete removed an unrelated provider file: %v", err)
	}

	if _, err := writer.Get("delete-me"); !errors.Is(err, config.ErrProviderNotFound) {
		t.Errorf("Get after delete error = %v, want ErrProviderNotFound", err)
	}
	if _, err := writer.Get("keep-me"); err != nil {
		t.Errorf("Get(keep-me) error = %v, want the provider to survive", err)
	}
}

func TestProviderWriterDeleteUnknownProviderChangesNothing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writer := config.NewWriter(dir)
	if _, err := writer.Create(telegramProviderConfig("survivor")); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	path := filepath.Join(dir, "survivor.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read original config: %v", err)
	}

	err = writer.Delete("missing-provider")
	if !errors.Is(err, config.ErrProviderNotFound) {
		t.Fatalf("Delete(unknown) error = %v, want ErrProviderNotFound", err)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config after failed delete: %v", err)
	}
	if string(before) != string(after) {
		t.Error("deleting an unknown provider modified another config file")
	}
}

func TestProviderWriterDeleteRejectsUnsafeIDs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		id   string
	}{
		{name: "path traversal", id: "../outside"},
		{name: "path separator", id: "nested/provider"},
		{name: "uppercase", id: "DeleteMe"},
		{name: "reserved key file", id: "api-keys"},
		{name: "empty", id: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			writer := config.NewWriter(dir)
			if _, err := writer.Create(telegramProviderConfig("safe-provider")); err != nil {
				t.Fatalf("Create() error = %v", err)
			}

			err := writer.Delete(tt.id)
			if err == nil {
				t.Fatal("Delete() error = nil, want a validation error")
			}

			var validationErr *config.ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("Delete() error = %v, want *config.ValidationError", err)
			}

			if _, statErr := os.Stat(filepath.Join(dir, "safe-provider.json")); statErr != nil {
				t.Errorf("rejected delete changed the config directory: %v", statErr)
			}
		})
	}
}

func TestProviderWriterDeleteReadOnlyDirectory(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}

	dir := t.TempDir()
	writer := config.NewWriter(dir)
	if _, err := writer.Create(telegramProviderConfig("read-only-delete")); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("make config directory read-only: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Logf("restore directory permissions: %v", err)
		}
	})

	err := writer.Delete("read-only-delete")
	if !errors.Is(err, config.ErrReadOnly) {
		t.Fatalf("Delete() error = %v, want ErrReadOnly", err)
	}

	if _, statErr := os.Stat(filepath.Join(dir, "read-only-delete.json")); statErr != nil {
		t.Errorf("failed delete removed the provider file: %v", statErr)
	}
}
