package unit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/developertyrone/notimulti/internal/config"
	"github.com/developertyrone/notimulti/internal/ratelimit"
)

func TestLoadAllSkipsRateLimitFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "telegram.json"), []byte(validTelegramConfig), 0o644); err != nil {
		t.Fatalf("write provider config: %v", err)
	}

	// Provider-shaped content proves the file is skipped by name: without the
	// skip this would load a bogus provider called "not-a-provider".
	bogus := `{
		"id": "not-a-provider",
		"type": "telegram",
		"enabled": true,
		"config": {
			"bot_token": "unused",
			"default_chat_id": "1"
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, ratelimit.FileName), []byte(bogus), 0o600); err != nil {
		t.Fatalf("write rate limits file: %v", err)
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

func TestLoadAllDoesNotWarnOnRealRateLimitFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "telegram.json"), []byte(validTelegramConfig), 0o644); err != nil {
		t.Fatalf("write provider config: %v", err)
	}
	limitsFile := `{
		"api": {"default": {"requests_per_minute": 60, "burst": 10}},
		"providers": {"default": {"sends_per_minute": 30, "burst": 10}}
	}`
	if err := os.WriteFile(filepath.Join(dir, ratelimit.FileName), []byte(limitsFile), 0o600); err != nil {
		t.Fatalf("write rate limits file: %v", err)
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
		t.Fatalf("rate limits file produced a loader warning: %s", stderr)
	}
}
