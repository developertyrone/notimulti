package unit

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/developertyrone/notimulti/internal/auth"
	"github.com/developertyrone/notimulti/internal/config"
)

const validTelegramConfig = `{
	"id": "telegram-main",
	"type": "telegram",
	"enabled": true,
	"config": {
		"bot_token": "123456:test-token",
		"default_chat_id": "12345678"
	}
}`

// captureStderr runs fn while capturing writes to os.Stderr.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()

	original := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("create stderr pipe: %v", err)
	}
	os.Stderr = writer
	defer func() {
		os.Stderr = original
	}()

	fn()

	if err := writer.Close(); err != nil {
		t.Fatalf("close stderr writer: %v", err)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read captured stderr: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("close stderr reader: %v", err)
	}
	return string(data)
}

func TestLoadAllSkipsAPIKeyFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "telegram.json"), []byte(validTelegramConfig), 0o644); err != nil {
		t.Fatalf("write provider config: %v", err)
	}

	// Provider-shaped content proves the file is skipped by name: without the
	// skip this would register a bogus provider called "not-a-provider".
	bogus := `{
		"id": "not-a-provider",
		"type": "telegram",
		"enabled": true,
		"config": {
			"bot_token": "unused",
			"default_chat_id": "1"
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, auth.KeyFileName), []byte(bogus), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}

	configs, err := config.NewLoader(dir).LoadAll()
	if err != nil {
		t.Fatalf("LoadAll returned error: %v", err)
	}
	if len(configs) != 1 {
		t.Fatalf("LoadAll returned %d configs, want 1", len(configs))
	}
	if configs[0].ID != "telegram-main" {
		t.Fatalf("loaded provider %q, want telegram-main", configs[0].ID)
	}
}

func TestLoadAllDoesNotWarnOnRealKeyFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "telegram.json"), []byte(validTelegramConfig), 0o644); err != nil {
		t.Fatalf("write provider config: %v", err)
	}
	keyFile := `{"keys":[{"id":"test","key":"nm_test_key_0123456789abcdefghijklmnop","enabled":true}]}`
	if err := os.WriteFile(filepath.Join(dir, auth.KeyFileName), []byte(keyFile), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}

	var configs int
	stderr := captureStderr(t, func() {
		loaded, err := config.NewLoader(dir).LoadAll()
		if err != nil {
			t.Fatalf("LoadAll returned error: %v", err)
		}
		configs = len(loaded)
	})

	if configs != 1 {
		t.Fatalf("LoadAll returned %d configs, want 1", configs)
	}
	if strings.Contains(stderr, "Warning") {
		t.Fatalf("key file produced a loader warning: %s", stderr)
	}
}
