package auth_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/developertyrone/notimulti/internal/auth"
)

const (
	keyA        = "nm_key_a_0123456789abcdefghijklmnop"
	keyB        = "nm_key_b_0123456789abcdefghijklmnop"
	disabledKey = "nm_key_disabled_0123456789abcdef"
)

func writeKeyFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
}

func keyFileContent(t *testing.T, keys ...auth.Key) string {
	t.Helper()
	data, err := json.Marshal(map[string]interface{}{"keys": keys})
	if err != nil {
		t.Fatalf("marshal key file: %v", err)
	}
	return string(data)
}

func newBufferLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return logger, &buf
}

func TestStoreReload(t *testing.T) {
	tests := []struct {
		name       string
		content    string
		wantCount  int
		wantValid  []string
		wantReject []string
		wantErr    bool
	}{
		{
			name: "enabled keys are accepted and disabled keys are ignored",
			content: keyFileContent(t,
				auth.Key{ID: "a", Key: keyA, Enabled: true},
				auth.Key{ID: "disabled", Key: disabledKey, Enabled: false},
			),
			wantCount:  1,
			wantValid:  []string{keyA},
			wantReject: []string{disabledKey, keyB, ""},
		},
		{
			name:      "empty key list means no keys",
			content:   `{"keys":[]}`,
			wantCount: 0,
			wantReject: []string{
				keyA, "",
			},
		},
		{
			name:      "malformed JSON is an error and loads no keys",
			content:   `{"keys":[`,
			wantCount: 0,
			wantErr:   true,
		},
		{
			name:      "wrong JSON shape is an error and loads no keys",
			content:   `{"keys":"nope"}`,
			wantCount: 0,
			wantErr:   true,
		},
		{
			name: "entries with an empty key are ignored",
			content: keyFileContent(t,
				auth.Key{ID: "empty", Key: "", Enabled: true},
			),
			wantCount:  0,
			wantReject: []string{"", keyA},
		},
		{
			name: "multiple enabled keys are all accepted",
			content: keyFileContent(t,
				auth.Key{ID: "a", Key: keyA, Enabled: true},
				auth.Key{ID: "b", Key: keyB, Enabled: true},
			),
			wantCount:  2,
			wantValid:  []string{keyA, keyB},
			wantReject: []string{disabledKey},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), auth.KeyFileName)
			writeKeyFile(t, path, tt.content)

			store := auth.NewStore(path, discardLogger())
			err := store.Reload()
			if tt.wantErr {
				if err == nil {
					t.Fatal("Reload returned nil error, want error")
				}
			} else if err != nil {
				t.Fatalf("Reload returned error: %v", err)
			}

			if got := store.Count(); got != tt.wantCount {
				t.Fatalf("Count() = %d, want %d", got, tt.wantCount)
			}
			for _, key := range tt.wantValid {
				if !store.Valid(key) {
					t.Fatalf("Valid(%q) = false, want true", key)
				}
			}
			for _, key := range tt.wantReject {
				if store.Valid(key) {
					t.Fatalf("Valid(%q) = true, want false", key)
				}
			}
		})
	}
}

func TestStoreIDsReturnsEnabledKeyIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), auth.KeyFileName)
	writeKeyFile(t, path, keyFileContent(t,
		auth.Key{ID: "a", Key: keyA, Enabled: true},
		auth.Key{ID: "disabled", Key: disabledKey, Enabled: false},
		auth.Key{ID: "b", Key: keyB, Enabled: true},
	))

	store := auth.NewStore(path, discardLogger())
	if err := store.Reload(); err != nil {
		t.Fatalf("Reload returned error: %v", err)
	}

	want := []string{"a", "b"}
	if got := store.IDs(); !slices.Equal(got, want) {
		t.Fatalf("IDs() = %v, want %v", got, want)
	}
}

func TestStoreAuthority(t *testing.T) {
	const (
		adminKey    = "nm_admin_key_0123456789abcdefghijklmnop"
		sendOnlyKey = "nm_send_only_key_0123456789abcdefghijkl"
	)

	tests := []struct {
		name      string
		content   string
		key       string
		wantValid bool
		wantAdmin bool
	}{
		{
			name: "admin key is valid with admin authority",
			content: keyFileContent(t,
				auth.Key{ID: "admin", Key: adminKey, Enabled: true, Admin: true},
			),
			key:       adminKey,
			wantValid: true,
			wantAdmin: true,
		},
		{
			name: "send-only key is valid without admin authority",
			content: keyFileContent(t,
				auth.Key{ID: "send-only", Key: sendOnlyKey, Enabled: true},
			),
			key:       sendOnlyKey,
			wantValid: true,
			wantAdmin: false,
		},
		{
			name: "disabled admin key has no authority",
			content: keyFileContent(t,
				auth.Key{ID: "disabled-admin", Key: adminKey, Enabled: false, Admin: true},
			),
			key:       adminKey,
			wantValid: false,
			wantAdmin: false,
		},
		{
			name: "unknown key has no authority",
			content: keyFileContent(t,
				auth.Key{ID: "admin", Key: adminKey, Enabled: true, Admin: true},
			),
			key:       keyB,
			wantValid: false,
			wantAdmin: false,
		},
		{
			name:      "key file without an admin field is send-only",
			content:   `{"keys":[{"id":"legacy","key":"` + sendOnlyKey + `","enabled":true}]}`,
			key:       sendOnlyKey,
			wantValid: true,
			wantAdmin: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), auth.KeyFileName)
			writeKeyFile(t, path, tt.content)

			store := auth.NewStore(path, discardLogger())
			if err := store.Reload(); err != nil {
				t.Fatalf("Reload returned error: %v", err)
			}

			valid, admin := store.Authority(tt.key)
			if valid != tt.wantValid {
				t.Fatalf("Authority(%q) valid = %v, want %v", tt.key, valid, tt.wantValid)
			}
			if admin != tt.wantAdmin {
				t.Fatalf("Authority(%q) admin = %v, want %v", tt.key, admin, tt.wantAdmin)
			}
			if got := store.Valid(tt.key); got != tt.wantValid {
				t.Fatalf("Valid(%q) = %v, want %v", tt.key, got, tt.wantValid)
			}
		})
	}
}

func TestStoreIdentify(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		key       string
		wantID    string
		wantValid bool
		wantAdmin bool
	}{
		{
			name: "enabled key resolves to its id",
			content: keyFileContent(t,
				auth.Key{ID: "ainews-cron", Key: keyA, Enabled: true},
			),
			key:       keyA,
			wantID:    "ainews-cron",
			wantValid: true,
		},
		{
			name: "admin key resolves to its id and authority",
			content: keyFileContent(t,
				auth.Key{ID: "operator", Key: keyA, Enabled: true, Admin: true},
			),
			key:       keyA,
			wantID:    "operator",
			wantValid: true,
			wantAdmin: true,
		},
		{
			name: "disabled key resolves to no id",
			content: keyFileContent(t,
				auth.Key{ID: "disabled", Key: keyA, Enabled: false},
			),
			key:       keyA,
			wantValid: false,
		},
		{
			name: "unknown key resolves to no id",
			content: keyFileContent(t,
				auth.Key{ID: "known", Key: keyA, Enabled: true},
			),
			key:       keyB,
			wantValid: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), auth.KeyFileName)
			writeKeyFile(t, path, tt.content)

			store := auth.NewStore(path, discardLogger())
			if err := store.Reload(); err != nil {
				t.Fatalf("Reload returned error: %v", err)
			}

			id, valid, admin := store.Identify(tt.key)
			if valid != tt.wantValid {
				t.Fatalf("Identify(%q) valid = %v, want %v", tt.key, valid, tt.wantValid)
			}
			if id != tt.wantID {
				t.Fatalf("Identify(%q) id = %q, want %q", tt.key, id, tt.wantID)
			}
			if admin != tt.wantAdmin {
				t.Fatalf("Identify(%q) admin = %v, want %v", tt.key, admin, tt.wantAdmin)
			}
		})
	}
}

func TestStoreMissingFileFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), auth.KeyFileName)
	logger, logs := newBufferLogger()

	store := auth.NewStore(path, logger)
	if err := store.Reload(); err != nil {
		t.Fatalf("Reload returned error for missing file: %v", err)
	}
	if got := store.Count(); got != 0 {
		t.Fatalf("Count() = %d, want 0", got)
	}
	if store.Valid(keyA) {
		t.Fatal("Valid returned true with no key file")
	}
	if !strings.Contains(logs.String(), "not found") {
		t.Fatalf("expected a not-found warning, got: %s", logs.String())
	}
}

func TestStoreMalformedReloadKeepsLastKnownGood(t *testing.T) {
	path := filepath.Join(t.TempDir(), auth.KeyFileName)
	writeKeyFile(t, path, keyFileContent(t, auth.Key{ID: "a", Key: keyA, Enabled: true}))

	logger, logs := newBufferLogger()
	store := auth.NewStore(path, logger)
	if err := store.Reload(); err != nil {
		t.Fatalf("initial Reload returned error: %v", err)
	}

	writeKeyFile(t, path, `{"keys":[{"id":"broken","key":`)
	if err := store.Reload(); err == nil {
		t.Fatal("Reload returned nil error for malformed file, want error")
	}

	if got := store.Count(); got != 1 {
		t.Fatalf("Count() after malformed reload = %d, want last known-good count 1", got)
	}
	if !store.Valid(keyA) {
		t.Fatal("last known-good key stopped working after malformed reload")
	}
	if store.Valid(keyB) {
		t.Fatal("unknown key became valid after malformed reload")
	}

	logsText := logs.String()
	if !strings.Contains(logsText, `"level":"ERROR"`) {
		t.Fatalf("expected an ERROR log for malformed key file, got: %s", logsText)
	}
	if !strings.Contains(logsText, "keeping last known-good") {
		t.Fatalf("expected the last-known-good message, got: %s", logsText)
	}
	if strings.Contains(logsText, keyA) {
		t.Fatal("store logged a full API key")
	}
}

func TestStoreReloadReplacesKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), auth.KeyFileName)
	writeKeyFile(t, path, keyFileContent(t, auth.Key{ID: "a", Key: keyA, Enabled: true}))

	store := auth.NewStore(path, discardLogger())
	if err := store.Reload(); err != nil {
		t.Fatalf("initial Reload returned error: %v", err)
	}

	writeKeyFile(t, path, keyFileContent(t, auth.Key{ID: "b", Key: keyB, Enabled: true}))
	if err := store.Reload(); err != nil {
		t.Fatalf("second Reload returned error: %v", err)
	}

	if store.Valid(keyA) {
		t.Fatal("revoked key is still valid")
	}
	if !store.Valid(keyB) {
		t.Fatal("newly added key is not valid")
	}
	if got := store.Count(); got != 1 {
		t.Fatalf("Count() = %d, want 1", got)
	}
}

func TestStoreConcurrentValidateAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), auth.KeyFileName)
	writeKeyFile(t, path, keyFileContent(t, auth.Key{ID: "a", Key: keyA, Enabled: true}))

	store := auth.NewStore(path, discardLogger())
	if err := store.Reload(); err != nil {
		t.Fatalf("initial Reload returned error: %v", err)
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_ = store.Valid(keyA)
					_ = store.Valid(keyB)
					_, _ = store.Authority(keyA)
					_, _ = store.Authority(keyB)
					_ = store.Count()
				}
			}
		}()
	}

	for i := 0; i < 50; i++ {
		content := keyFileContent(t, auth.Key{ID: "a", Key: keyA, Enabled: true})
		if i%2 == 0 {
			content = keyFileContent(t, auth.Key{ID: "b", Key: keyB, Enabled: true})
		}
		writeKeyFile(t, path, content)
		if err := store.Reload(); err != nil {
			t.Fatalf("Reload %d returned error: %v", i, err)
		}
	}

	close(stop)
	wg.Wait()
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(&bytes.Buffer{}, &slog.HandlerOptions{Level: slog.LevelError + 1}))
}
