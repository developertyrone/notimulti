package integration

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/auth"
	"github.com/developertyrone/notimulti/internal/config"
	"github.com/developertyrone/notimulti/internal/providers"
)

const (
	watcherKeyA        = "nm_watcher_key_a_0123456789abcdefghijk"
	watcherKeyB        = "nm_watcher_key_b_0123456789abcdefghijk"
	watcherAdminKey    = "nm_watcher_admin_0123456789abcdefghijk"
	watcherSendOnlyKey = "nm_watcher_send_only_0123456789abcdef"
)

// syncBuffer is an io.Writer safe for concurrent watcher and test access.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func watcherKeyFile(t *testing.T, keys ...auth.Key) string {
	t.Helper()

	data, err := json.Marshal(map[string][]auth.Key{"keys": keys})
	if err != nil {
		t.Fatalf("marshal key file: %v", err)
	}
	return string(data)
}

func writeWatcherKeyFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
}

func waitForCondition(t *testing.T, timeout time.Duration, description string, condition func() bool) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
}

func TestWatcherDoesNotLoadNearMissKeyFileAsProvider(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	testDir := t.TempDir()
	logs := &syncBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	registry := providers.NewRegistry()
	registry.SetLogger(logger)

	watcher, err := config.NewWatcher(testDir, registry, logger)
	if err != nil {
		t.Fatalf("create watcher: %v", err)
	}
	watcher.Start()
	defer stopWatcher(t, watcher)

	// Provider-shaped content proves the name check stops the file being
	// registered: without it this is a valid provider called near-miss-provider.
	writeWatcherKeyFile(t, filepath.Join(testDir, "api_keys.json"), `{
		"id": "near-miss-provider",
		"type": "telegram",
		"enabled": true,
		"config": {"bot_token": "123:token", "default_chat_id": "42"}
	}`)

	waitForCondition(t, 3*time.Second, "near-miss key filename diagnostic", func() bool {
		return strings.Contains(logs.String(), "misspelled API key file")
	})
	if _, err := registry.Get("near-miss-provider"); err == nil {
		t.Fatal("near-miss key file was registered as a provider")
	}
}

func TestWatcherReloadsAPIKeysWithoutRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	testDir := t.TempDir()
	keyPath := filepath.Join(testDir, auth.KeyFileName)

	logs := &syncBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	writeWatcherKeyFile(t, keyPath, watcherKeyFile(t,
		auth.Key{ID: "a", Key: watcherKeyA, Enabled: true},
	))

	store := auth.NewStore(keyPath, logger)
	if err := store.Reload(); err != nil {
		t.Fatalf("initial key load: %v", err)
	}

	registry := providers.NewRegistry()
	registry.SetLogger(logger)

	watcher, err := config.NewWatcher(testDir, registry, logger)
	if err != nil {
		t.Fatalf("create watcher: %v", err)
	}
	watcher.SetKeyReloader(store)
	watcher.Start()
	defer stopWatcher(t, watcher)

	t.Run("adding a key takes effect", func(t *testing.T) {
		writeWatcherKeyFile(t, keyPath, watcherKeyFile(t,
			auth.Key{ID: "a", Key: watcherKeyA, Enabled: true},
			auth.Key{ID: "b", Key: watcherKeyB, Enabled: true},
		))

		waitForCondition(t, 3*time.Second, "new key to become valid", func() bool {
			return store.Valid(watcherKeyB)
		})
		if !store.Valid(watcherKeyA) {
			t.Fatal("existing key stopped working after adding a key")
		}
	})

	t.Run("disabling a key takes effect", func(t *testing.T) {
		writeWatcherKeyFile(t, keyPath, watcherKeyFile(t,
			auth.Key{ID: "a", Key: watcherKeyA, Enabled: true},
			auth.Key{ID: "b", Key: watcherKeyB, Enabled: false},
		))

		waitForCondition(t, 3*time.Second, "disabled key to be rejected", func() bool {
			return !store.Valid(watcherKeyB)
		})
		if !store.Valid(watcherKeyA) {
			t.Fatal("enabled key stopped working after disabling another key")
		}
	})

	t.Run("revoking a key takes effect", func(t *testing.T) {
		writeWatcherKeyFile(t, keyPath, watcherKeyFile(t,
			auth.Key{ID: "b", Key: watcherKeyB, Enabled: true},
		))

		waitForCondition(t, 3*time.Second, "revoked key to be rejected", func() bool {
			return !store.Valid(watcherKeyA)
		})
		if !store.Valid(watcherKeyB) {
			t.Fatal("remaining key stopped working after revoking another key")
		}
	})

	t.Run("malformed edit keeps last known-good keys", func(t *testing.T) {
		writeWatcherKeyFile(t, keyPath, `{"keys":[{"id":"broken","key":`)

		// Wait past the debounce window so the watcher has attempted the reload.
		time.Sleep(800 * time.Millisecond)

		if !store.Valid(watcherKeyB) {
			t.Fatal("last known-good key was lost after a malformed edit")
		}
		if got := store.Count(); got != 1 {
			t.Fatalf("Count() after malformed edit = %d, want 1", got)
		}
	})

	t.Run("key file is not treated as a provider config", func(t *testing.T) {
		if got := registry.Count(); got != 0 {
			t.Fatalf("registry contains %d providers, want 0", got)
		}
		combined := logs.String()
		if strings.Contains(combined, "Failed to load configuration") {
			t.Fatalf("watcher parsed the key file as a provider config: %s", combined)
		}
		if !strings.Contains(combined, "keeping last known-good") {
			t.Fatalf("malformed key file did not log ERROR: %s", combined)
		}
	})
}

func TestWatcherReloadsAdminAuthority(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	testDir := t.TempDir()
	keyPath := filepath.Join(testDir, auth.KeyFileName)

	logs := &syncBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	// Neither entry uses the admin field on the send-only key, so this doubles
	// as coverage for key files written before admin authority existed.
	writeWatcherKeyFile(t, keyPath, watcherKeyFile(t,
		auth.Key{ID: "send-only", Key: watcherSendOnlyKey, Enabled: true},
		auth.Key{ID: "admin", Key: watcherAdminKey, Enabled: true, Admin: true},
	))

	store := auth.NewStore(keyPath, logger)
	if err := store.Reload(); err != nil {
		t.Fatalf("initial key load: %v", err)
	}

	assertAuthority := func(t *testing.T, key string, wantValid, wantAdmin bool) {
		t.Helper()

		valid, admin := store.Authority(key)
		if valid != wantValid || admin != wantAdmin {
			t.Fatalf("Authority(%q) = (valid=%v, admin=%v), want (valid=%v, admin=%v)",
				key, valid, admin, wantValid, wantAdmin)
		}
	}

	t.Run("initial load distinguishes admin from send-only", func(t *testing.T) {
		assertAuthority(t, watcherSendOnlyKey, true, false)
		assertAuthority(t, watcherAdminKey, true, true)
	})

	registry := providers.NewRegistry()
	registry.SetLogger(logger)

	watcher, err := config.NewWatcher(testDir, registry, logger)
	if err != nil {
		t.Fatalf("create watcher: %v", err)
	}
	watcher.SetKeyReloader(store)
	watcher.Start()
	defer stopWatcher(t, watcher)

	t.Run("promoting and demoting keys takes effect after reload", func(t *testing.T) {
		writeWatcherKeyFile(t, keyPath, watcherKeyFile(t,
			auth.Key{ID: "send-only", Key: watcherSendOnlyKey, Enabled: true, Admin: true},
			auth.Key{ID: "admin", Key: watcherAdminKey, Enabled: true},
		))

		waitForCondition(t, 3*time.Second, "send-only key to gain admin authority", func() bool {
			_, admin := store.Authority(watcherSendOnlyKey)
			return admin
		})

		assertAuthority(t, watcherSendOnlyKey, true, true)
		assertAuthority(t, watcherAdminKey, true, false)
	})
}
