package unit

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/config"
	"github.com/developertyrone/notimulti/internal/providers"
)

// TestWatcherDebouncing tests that rapid file changes are debounced
func TestWatcherDebouncing(t *testing.T) {
	// Create temporary test directory
	testDir := t.TempDir()

	// Create initial config file
	configPath := filepath.Join(testDir, "test-provider.json")
	configContent := `{
		"id": "test-provider",
		"type": "telegram",
		"enabled": true,
		"config": {
			"bot_token": "test-token",
			"default_chat_id": "123456"
		}
	}`
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("Failed to create test config: %v", err)
	}

	// Create registry and logger
	registry := providers.NewRegistry()
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	registry.SetLogger(logger)

	// Create watcher
	watcher, err := config.NewWatcher(testDir, registry, logger)
	if err != nil {
		t.Fatalf("Failed to create watcher: %v", err)
	}
	defer stopUnitWatcher(t, watcher)

	// Start watcher
	watcher.Start()

	// Wait for initial state
	time.Sleep(100 * time.Millisecond)

	// Write to file multiple times rapidly
	writeCount := 5
	for i := 0; i < writeCount; i++ {
		updatedContent := configContent // Same content, should be debounced
		if err := os.WriteFile(configPath, []byte(updatedContent), 0644); err != nil {
			t.Fatalf("Failed to write config: %v", err)
		}
		time.Sleep(50 * time.Millisecond) // Write every 50ms
	}

	// Wait for debounce period (300ms) + processing time
	time.Sleep(500 * time.Millisecond)

	// The watcher should have processed the changes, but checksum comparison
	// should prevent unnecessary reloads. We just verify no panic occurred.
	// Detailed verification would require exposing internal counters.
	t.Log("Debouncing test completed without errors")
}

// TestWatcherWithDebounceHonoursDelay verifies that WithDebounce replaces the
// default coalescing window instead of being silently ignored.
func TestWatcherWithDebounceHonoursDelay(t *testing.T) {
	testDir := t.TempDir()

	registry := providers.NewRegistry()
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	registry.SetLogger(logger)

	const debounce = 600 * time.Millisecond
	watcher, err := config.NewWatcher(testDir, registry, logger, config.WithDebounce(debounce))
	if err != nil {
		t.Fatalf("Failed to create watcher: %v", err)
	}
	defer stopUnitWatcher(t, watcher)

	watcher.Start()

	configPath := filepath.Join(testDir, "debounced-provider.json")
	configContent := `{
		"id": "debounced-provider",
		"type": "telegram",
		"enabled": true,
		"config": {
			"bot_token": "test-token",
			"default_chat_id": "123456"
		}
	}`
	writtenAt := time.Now()
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("Failed to write config: %v", err)
	}

	// Well inside the configured window the watcher must not have applied the
	// change yet.
	time.Sleep(debounce / 4)
	if _, err := registry.Get("debounced-provider"); err == nil {
		t.Fatalf("Provider registered before the configured %s debounce elapsed", debounce)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := registry.Get("debounced-provider"); err == nil {
			if elapsed := time.Since(writtenAt); elapsed < debounce {
				t.Fatalf("Provider applied after %s, want at least the configured %s", elapsed, debounce)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("Provider was not registered after the configured debounce elapsed")
}

// TestWatcherContextCancellation tests that Stop() properly terminates the watcher
func TestWatcherContextCancellation(t *testing.T) {
	testDir := t.TempDir()

	// Create initial config
	configPath := filepath.Join(testDir, "valid-provider.json")
	configContent := `{
		"id": "valid-provider",
		"type": "telegram",
		"enabled": true,
		"config": {
			"bot_token": "test-token",
			"default_chat_id": "123456"
		}
	}`
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("Failed to create test config: %v", err)
	}

	registry := providers.NewRegistry()
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))

	watcher, err := config.NewWatcher(testDir, registry, logger)
	if err != nil {
		t.Fatalf("Failed to create watcher: %v", err)
	}

	// Start watcher
	watcher.Start()
	time.Sleep(100 * time.Millisecond)

	// Stop watcher - should not hang or panic
	done := make(chan error, 1)
	go func() {
		done <- watcher.Stop()
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Stop() returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Stop() timed out - context cancellation may not be working")
	}
}

// TestWatcherMalformedConfig tests that malformed configs don't crash the watcher
func TestWatcherMalformedConfig(t *testing.T) {
	testDir := t.TempDir()

	registry := providers.NewRegistry()
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	registry.SetLogger(logger)

	watcher, err := config.NewWatcher(testDir, registry, logger)
	if err != nil {
		t.Fatalf("Failed to create watcher: %v", err)
	}
	defer stopUnitWatcher(t, watcher)

	watcher.Start()
	time.Sleep(100 * time.Millisecond)

	// Create malformed JSON config
	malformedPath := filepath.Join(testDir, "malformed.json")
	malformedContent := `{
		"id": "malformed-provider",
		"type": "telegram",
		"enabled": true,
		INVALID JSON HERE
	}`
	if err := os.WriteFile(malformedPath, []byte(malformedContent), 0644); err != nil {
		t.Fatalf("Failed to create malformed config: %v", err)
	}

	// Wait for processing
	time.Sleep(500 * time.Millisecond)

	// Verify watcher is still running (no panic)
	// Create a valid config to ensure watcher still processes events
	validPath := filepath.Join(testDir, "valid.json")
	validContent := `{
		"id": "valid-provider",
		"type": "telegram",
		"enabled": true,
		"config": {
			"bot_token": "test-token",
			"default_chat_id": "123456"
		}
	}`
	if err := os.WriteFile(validPath, []byte(validContent), 0644); err != nil {
		t.Fatalf("Failed to create valid config: %v", err)
	}

	time.Sleep(500 * time.Millisecond)

	// If we get here without panic, the test passes
	t.Log("Malformed config test completed - watcher remained operational")
}

// TestWatcherEventHandling tests CREATE/WRITE/REMOVE routing
// Note: This test validates that the watcher processes events without crashing.
// Actual provider registration may fail due to invalid credentials, but the watcher
// should handle these errors gracefully and continue operating.
func TestWatcherEventHandling(t *testing.T) {
	testDir := t.TempDir()

	registry := providers.NewRegistry()
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	registry.SetLogger(logger)

	watcher, err := config.NewWatcher(testDir, registry, logger)
	if err != nil {
		t.Fatalf("Failed to create watcher: %v", err)
	}
	defer stopUnitWatcher(t, watcher)

	watcher.Start()
	time.Sleep(100 * time.Millisecond)

	// Test CREATE event - watcher should process without crashing
	createPath := filepath.Join(testDir, "create-test.json")
	createContent := `{
		"id": "create-test",
		"type": "telegram",
		"enabled": true,
		"config": {
			"bot_token": "create-token",
			"default_chat_id": "123456"
		}
	}`
	if err := os.WriteFile(createPath, []byte(createContent), 0644); err != nil {
		t.Fatalf("Failed to create config: %v", err)
	}
	time.Sleep(500 * time.Millisecond)

	// Test WRITE event (modify existing) - watcher should process without crashing
	writeContent := `{
		"id": "create-test",
		"type": "telegram",
		"enabled": true,
		"config": {
			"bot_token": "updated-token",
			"default_chat_id": "789012"
		}
	}`
	if err := os.WriteFile(createPath, []byte(writeContent), 0644); err != nil {
		t.Fatalf("Failed to write config: %v", err)
	}
	time.Sleep(500 * time.Millisecond)

	// Test REMOVE event - watcher should process without crashing
	if err := os.Remove(createPath); err != nil {
		t.Fatalf("Failed to remove config: %v", err)
	}
	time.Sleep(500 * time.Millisecond)

	// If we reach here without panic, the watcher handled all events correctly
	t.Log("Event handling test completed - watcher processed CREATE/WRITE/REMOVE events")
}

func TestWatcherMaintainsProviderStatusCache(t *testing.T) {
	testDir := t.TempDir()

	registry := providers.NewRegistry()
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	registry.SetLogger(logger)

	watcher, err := config.NewWatcher(testDir, registry, logger)
	if err != nil {
		t.Fatalf("Failed to create watcher: %v", err)
	}
	defer stopUnitWatcher(t, watcher)

	watcher.Start()
	time.Sleep(100 * time.Millisecond)

	configPath := filepath.Join(testDir, "cache-test.json")
	configContent := `{
		"id": "cache-test",
		"type": "email",
		"enabled": true,
		"config": {
			"host": "127.0.0.1",
			"port": 1,
			"username": "alerts@example.com",
			"password": "secret",
			"from": "alerts@example.com",
			"use_tls": false,
			"timeout_seconds": 1
		}
	}`
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatalf("Failed to create config: %v", err)
	}

	created := waitForCachedStatus(t, registry, "cache-test", func(cached providers.CachedProviderStatus) bool {
		return !cached.CheckedAt.IsZero()
	})
	if created.Status.Status != providers.StatusError {
		t.Fatalf("cached status = %q, want %q for the unreachable host", created.Status.Status, providers.StatusError)
	}
	if created.Status.ConfigChecksum == "" {
		t.Fatal("cached status has no config checksum after hot reload")
	}
	firstChecksum := created.Status.ConfigChecksum

	updatedContent := `{
		"id": "cache-test",
		"type": "email",
		"enabled": true,
		"config": {
			"host": "127.0.0.1",
			"port": 2,
			"username": "alerts@example.com",
			"password": "secret",
			"from": "alerts@example.com",
			"use_tls": false,
			"timeout_seconds": 1
		}
	}`
	if err := os.WriteFile(configPath, []byte(updatedContent), 0644); err != nil {
		t.Fatalf("Failed to update config: %v", err)
	}

	waitForCachedStatus(t, registry, "cache-test", func(cached providers.CachedProviderStatus) bool {
		return !cached.CheckedAt.IsZero() && cached.Status.ConfigChecksum != firstChecksum
	})

	if err := os.Remove(configPath); err != nil {
		t.Fatalf("Failed to remove config: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := registry.CachedStatus("cache-test"); err != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("cached status still present after the provider config was removed")
}

func waitForCachedStatus(t *testing.T, registry *providers.Registry, id string, ready func(providers.CachedProviderStatus) bool) providers.CachedProviderStatus {
	t.Helper()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cached, err := registry.CachedStatus(id)
		if err == nil && ready(cached) {
			return cached
		}
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("cached status for %s did not reach the expected state within 3s", id)
	return providers.CachedProviderStatus{}
}

func stopUnitWatcher(t *testing.T, watcher *config.Watcher) {
	t.Helper()
	if watcher == nil {
		return
	}
	if err := watcher.Stop(); err != nil {
		t.Fatalf("Failed to stop watcher: %v", err)
	}
}

// TestWatcherIgnoresNonJSONFiles tests that non-JSON files are ignored
func TestWatcherIgnoresNonJSONFiles(t *testing.T) {
	testDir := t.TempDir()

	registry := providers.NewRegistry()
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))

	watcher, err := config.NewWatcher(testDir, registry, logger)
	if err != nil {
		t.Fatalf("Failed to create watcher: %v", err)
	}
	defer stopUnitWatcher(t, watcher)

	watcher.Start()
	time.Sleep(100 * time.Millisecond)

	// Create non-JSON files
	txtPath := filepath.Join(testDir, "readme.txt")
	if err := os.WriteFile(txtPath, []byte("This is a text file"), 0644); err != nil {
		t.Fatalf("Failed to create txt file: %v", err)
	}

	yamlPath := filepath.Join(testDir, "config.yaml")
	if err := os.WriteFile(yamlPath, []byte("key: value"), 0644); err != nil {
		t.Fatalf("Failed to create yaml file: %v", err)
	}

	time.Sleep(500 * time.Millisecond)

	// Registry should be empty (no providers registered from non-JSON files)
	providers := registry.List()
	if len(providers) != 0 {
		t.Errorf("Expected no providers, got %d", len(providers))
	}
}

func TestWatcherCreatesEmailProvider(t *testing.T) {
	testDir := t.TempDir()

	registry := providers.NewRegistry()
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	registry.SetLogger(logger)

	watcher, err := config.NewWatcher(testDir, registry, logger)
	if err != nil {
		t.Fatalf("Failed to create watcher: %v", err)
	}
	defer stopUnitWatcher(t, watcher)

	watcher.Start()
	time.Sleep(100 * time.Millisecond)

	emailConfig := `{
		"id": "email-provider",
		"type": "email",
		"enabled": true,
		"config": {
			"host": "smtp.example.com",
			"port": 2525,
			"username": "alerts@example.com",
			"password": "sup3r-secret",
			"from": "alerts@example.com",
			"smtp_host": "smtp.example.com",
			"smtp_port": 2525,
			"from_address": "alerts@example.com",
			"use_tls": true
		}
	}`

	configPath := filepath.Join(testDir, "email-provider.json")
	if err := os.WriteFile(configPath, []byte(emailConfig), 0644); err != nil {
		t.Fatalf("Failed to write email config: %v", err)
	}

	time.Sleep(500 * time.Millisecond)

	provider, err := registry.Get("email-provider")
	if err != nil {
		t.Fatalf("Expected email provider to be registered: %v", err)
	}
	if provider.GetType() != "email" {
		t.Fatalf("Expected provider type email, got %s", provider.GetType())
	}
}

// TestWatcherDebounceOption proves the watcher honours an injected debounce
// delay. The custom delay is deliberately longer than the 300ms default, so an
// option that is ignored (or wired to zero) registers the provider too early
// and fails the lower-bound assertion.
func TestWatcherDebounceOption(t *testing.T) {
	tests := []struct {
		name     string
		opts     []config.WatcherOption
		minDelay time.Duration
	}{
		{
			name:     "configured delay defers the reload",
			opts:     []config.WatcherOption{config.WithDebounce(500 * time.Millisecond)},
			minDelay: 400 * time.Millisecond,
		},
		{
			name:     "default delay still applies",
			minDelay: 200 * time.Millisecond,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testDir := t.TempDir()
			registry := providers.NewRegistry()
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			registry.SetLogger(logger)

			watcher, err := config.NewWatcher(testDir, registry, logger, tt.opts...)
			if err != nil {
				t.Fatalf("Failed to create watcher: %v", err)
			}
			defer stopUnitWatcher(t, watcher)
			watcher.Start()

			configPath := filepath.Join(testDir, "debounce-option.json")
			content := `{
				"id": "debounce-option",
				"type": "email",
				"enabled": true,
				"config": {
					"host": "smtp.example.com",
					"port": 2525,
					"username": "alerts@example.com",
					"password": "test-password",
					"from": "alerts@example.com"
				}
			}`

			started := time.Now()
			if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
				t.Fatalf("Failed to write config: %v", err)
			}

			waitForCachedStatus(t, registry, "debounce-option", func(cached providers.CachedProviderStatus) bool {
				return cached.Status != nil
			})

			elapsed := time.Since(started)
			t.Logf("provider applied after %v (minimum %v)", elapsed, tt.minDelay)
			if elapsed < tt.minDelay {
				t.Fatalf("provider applied after %v, want at least %v: debounce delay not honoured", elapsed, tt.minDelay)
			}
		})
	}
}
