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
	watcherKeyA = "nm_watcher_key_a_0123456789abcdefghijk"
	watcherKeyB = "nm_watcher_key_b_0123456789abcdefghijk"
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
