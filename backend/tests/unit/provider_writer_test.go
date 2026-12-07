package unit

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/developertyrone/notimulti/internal/config"
)

func telegramProviderConfig(id string) *config.ProviderConfig {
	return &config.ProviderConfig{
		ID:      id,
		Type:    "telegram",
		Enabled: true,
		Config: map[string]interface{}{
			"bot_token":       "123456:test-bot-token",
			"default_chat_id": "987654321",
			"parse_mode":      "HTML",
			"timeout_seconds": float64(5),
		},
	}
}

func emailProviderConfig(id string) *config.ProviderConfig {
	return &config.ProviderConfig{
		ID:      id,
		Type:    "email",
		Enabled: true,
		Config: map[string]interface{}{
			"host":            "smtp.example.com",
			"port":            float64(587),
			"username":        "ops@example.com",
			"password":        "smtp-password",
			"from":            "ops@example.com",
			"use_tls":         true,
			"timeout_seconds": float64(10),
		},
	}
}

func providerConfigFiles(t *testing.T, dir string) []string {
	t.Helper()

	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		t.Fatalf("list config files: %v", err)
	}
	return files
}

func TestProviderWriterCreateWritesValidatedFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		config   *config.ProviderConfig
		wantType string
		wantKeys []string
	}{
		{
			name:     "telegram",
			config:   telegramProviderConfig("ops-telegram"),
			wantType: "telegram",
			wantKeys: []string{"bot_token", "default_chat_id", "parse_mode", "timeout_seconds"},
		},
		{
			name:     "email",
			config:   emailProviderConfig("ops-email"),
			wantType: "email",
			wantKeys: []string{"host", "port", "username", "password", "from", "use_tls", "timeout_seconds"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			writer := config.NewWriter(dir)

			created, err := writer.Create(tt.config)
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}

			if created.ID != tt.config.ID {
				t.Errorf("created ID = %q, want %q", created.ID, tt.config.ID)
			}
			if created.Type != tt.wantType {
				t.Errorf("created type = %q, want %q", created.Type, tt.wantType)
			}
			if created.Checksum == "" {
				t.Error("created checksum is empty")
			}

			path := filepath.Join(dir, tt.config.ID+".json")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read written config: %v", err)
			}

			var onDisk config.ProviderConfig
			if err := json.Unmarshal(data, &onDisk); err != nil {
				t.Fatalf("written config is not valid JSON: %v", err)
			}
			if onDisk.ID != tt.config.ID || onDisk.Type != tt.wantType || !onDisk.Enabled {
				t.Fatalf("written config = %+v, want id=%q type=%q enabled=true", onDisk, tt.config.ID, tt.wantType)
			}
			for _, key := range tt.wantKeys {
				if _, ok := onDisk.Config[key]; !ok {
					t.Errorf("written config missing %q: %v", key, onDisk.Config)
				}
			}

			loaded, err := config.NewLoader(dir).LoadFile(path)
			if err != nil {
				t.Fatalf("loader rejects the written config: %v", err)
			}
			if loaded.Checksum != created.Checksum {
				t.Errorf("created checksum = %q, loader checksum = %q", created.Checksum, loaded.Checksum)
			}

			info, err := os.Stat(path)
			if err != nil {
				t.Fatalf("stat written config: %v", err)
			}
			if perm := info.Mode().Perm(); perm != 0o600 {
				t.Errorf("written config permissions = %o, want 600", perm)
			}

			tempFiles, err := filepath.Glob(filepath.Join(dir, ".ops-*.tmp-*"))
			if err != nil {
				t.Fatalf("list temp files: %v", err)
			}
			if len(tempFiles) != 0 {
				t.Errorf("temp files left behind: %v", tempFiles)
			}
		})
	}
}

func TestProviderWriterCreateRefusesDuplicate(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writer := config.NewWriter(dir)
	original := telegramProviderConfig("duplicate")
	if _, err := writer.Create(original); err != nil {
		t.Fatalf("first Create() error = %v", err)
	}

	path := filepath.Join(dir, "duplicate.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read original config: %v", err)
	}

	replacement := emailProviderConfig("duplicate")
	_, err = writer.Create(replacement)
	if !errors.Is(err, config.ErrProviderExists) {
		t.Fatalf("second Create() error = %v, want ErrProviderExists", err)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config after duplicate create: %v", err)
	}
	if string(before) != string(after) {
		t.Error("duplicate create modified the existing config file")
	}
}

func TestProviderWriterCreateRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		config    *config.ProviderConfig
		wantField string
	}{
		{
			name: "missing telegram token",
			config: &config.ProviderConfig{
				ID:      "no-token",
				Type:    "telegram",
				Enabled: true,
				Config:  map[string]interface{}{"default_chat_id": "123"},
			},
			wantField: "bot_token",
		},
		{
			name: "malformed chat id",
			config: &config.ProviderConfig{
				ID:      "bad-chat",
				Type:    "telegram",
				Enabled: true,
				Config: map[string]interface{}{
					"bot_token":       "123:token",
					"default_chat_id": "not-a-number",
				},
			},
			wantField: "default_chat_id",
		},
		{
			name: "email port out of range",
			config: &config.ProviderConfig{
				ID:      "bad-port",
				Type:    "email",
				Enabled: true,
				Config: map[string]interface{}{
					"host":     "smtp.example.com",
					"port":     float64(70000),
					"username": "ops@example.com",
					"password": "secret",
					"from":     "ops@example.com",
				},
			},
			wantField: "port",
		},
		{
			name: "missing email host",
			config: &config.ProviderConfig{
				ID:      "no-host",
				Type:    "email",
				Enabled: true,
				Config: map[string]interface{}{
					"port":     float64(587),
					"username": "ops@example.com",
					"password": "secret",
					"from":     "ops@example.com",
				},
			},
			wantField: "host",
		},
		{
			name: "invalid id shape",
			config: &config.ProviderConfig{
				ID:      "Bad_ID",
				Type:    "telegram",
				Enabled: true,
				Config:  telegramProviderConfig("ignored").Config,
			},
			wantField: "id",
		},
		{
			name: "id reserved for the key file",
			config: &config.ProviderConfig{
				ID:      "api-keys",
				Type:    "telegram",
				Enabled: true,
				Config:  telegramProviderConfig("ignored").Config,
			},
			wantField: "id",
		},
		{
			name: "unsupported type",
			config: &config.ProviderConfig{
				ID:      "sms-provider",
				Type:    "sms",
				Enabled: true,
				Config:  map[string]interface{}{},
			},
			wantField: "type",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			writer := config.NewWriter(dir)

			_, err := writer.Create(tt.config)
			if err == nil {
				t.Fatal("Create() error = nil, want a validation error")
			}

			var validationErr *config.ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("Create() error = %v, want *config.ValidationError", err)
			}
			if validationErr.Field != tt.wantField {
				t.Errorf("validation field = %q, want %q (%v)", validationErr.Field, tt.wantField, err)
			}

			if files := providerConfigFiles(t, dir); len(files) != 0 {
				t.Errorf("invalid create left files behind: %v", files)
			}
		})
	}
}

func TestProviderWriterCreateReadOnlyDirectory(t *testing.T) {
	t.Parallel()

	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}

	dir := t.TempDir()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("make config directory read-only: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Logf("restore directory permissions: %v", err)
		}
	})

	writer := config.NewWriter(dir)
	_, err := writer.Create(telegramProviderConfig("read-only"))
	if !errors.Is(err, config.ErrReadOnly) {
		t.Fatalf("Create() error = %v, want ErrReadOnly", err)
	}

	if files := providerConfigFiles(t, dir); len(files) != 0 {
		t.Errorf("read-only create left files behind: %v", files)
	}
}

func TestProviderWriterCreateConcurrentSameID(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writer := config.NewWriter(dir)

	const attempts = 10
	var wg sync.WaitGroup
	results := make(chan error, attempts)

	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := writer.Create(telegramProviderConfig("concurrent"))
			results <- err
		}()
	}
	wg.Wait()
	close(results)

	var successes, duplicates int
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, config.ErrProviderExists):
			duplicates++
		default:
			t.Fatalf("unexpected Create() error: %v", err)
		}
	}

	if successes != 1 || duplicates != attempts-1 {
		t.Fatalf("successes = %d, duplicates = %d; want 1 and %d", successes, duplicates, attempts-1)
	}

	files := providerConfigFiles(t, dir)
	if len(files) != 1 {
		t.Fatalf("config files = %v, want exactly one", files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatalf("read config file: %v", err)
	}
	if !json.Valid(data) {
		t.Fatalf("written config is not valid JSON: %s", data)
	}
}

func TestProviderWriterUpdateKeepsBlankSecrets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		initial     *config.ProviderConfig
		update      *config.ProviderUpdate
		wantSecret  string
		wantChanged map[string]interface{}
	}{
		{
			name:    "telegram blank token keeps stored value",
			initial: telegramProviderConfig("ops-telegram"),
			update: &config.ProviderUpdate{
				ID: "ops-telegram",
				Config: map[string]interface{}{
					"bot_token":       "",
					"default_chat_id": "111222333",
					"parse_mode":      "MarkdownV2",
					"timeout_seconds": float64(7),
				},
			},
			wantSecret: "123456:test-bot-token",
			wantChanged: map[string]interface{}{
				"default_chat_id": "111222333",
				"parse_mode":      "MarkdownV2",
				"timeout_seconds": float64(7),
			},
		},
		{
			name:    "email blank password keeps stored value",
			initial: emailProviderConfig("ops-email"),
			update: &config.ProviderUpdate{
				ID: "ops-email",
				Config: map[string]interface{}{
					"host":            "smtp.example.com",
					"port":            float64(2525),
					"username":        "ops@example.com",
					"password":        "",
					"from":            "ops@example.com",
					"use_tls":         false,
					"timeout_seconds": float64(10),
				},
			},
			wantSecret: "smtp-password",
			wantChanged: map[string]interface{}{
				"port":    float64(2525),
				"use_tls": false,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			writer := config.NewWriter(dir)

			created, err := writer.Create(tt.initial)
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}

			updated, err := writer.Update(tt.update)
			if err != nil {
				t.Fatalf("Update() error = %v", err)
			}
			if updated.Checksum == created.Checksum {
				t.Error("Update() checksum did not change after a real edit")
			}

			path := filepath.Join(dir, tt.initial.ID+".json")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read written config: %v", err)
			}
			var onDisk config.ProviderConfig
			if err := json.Unmarshal(data, &onDisk); err != nil {
				t.Fatalf("written config is not valid JSON: %v", err)
			}

			var secretKey string
			if tt.initial.Type == "telegram" {
				secretKey = "bot_token"
			} else {
				secretKey = "password"
			}
			if got := onDisk.Config[secretKey]; got != tt.wantSecret {
				t.Errorf("%s = %v, want the stored secret %q", secretKey, got, tt.wantSecret)
			}
			for key, want := range tt.wantChanged {
				if got := onDisk.Config[key]; got != want {
					t.Errorf("%s = %v, want %v", key, got, want)
				}
			}
			if updated.Enabled != tt.initial.Enabled {
				t.Errorf("enabled = %v, want %v when no update was supplied", updated.Enabled, tt.initial.Enabled)
			}

			loaded, err := config.NewLoader(dir).LoadFile(path)
			if err != nil {
				t.Fatalf("loader rejects the updated config: %v", err)
			}
			if loaded.Checksum != updated.Checksum {
				t.Errorf("updated checksum = %q, loader checksum = %q", updated.Checksum, loaded.Checksum)
			}
		})
	}
}

func TestProviderWriterUpdateReplacesSecretWhenProvided(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writer := config.NewWriter(dir)
	if _, err := writer.Create(emailProviderConfig("replace-secret")); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	_, err := writer.Update(&config.ProviderUpdate{
		ID: "replace-secret",
		Config: map[string]interface{}{
			"host":            "smtp.example.com",
			"port":            float64(587),
			"username":        "ops@example.com",
			"password":        "new-smtp-password",
			"from":            "ops@example.com",
			"use_tls":         true,
			"timeout_seconds": float64(10),
		},
	})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "replace-secret.json"))
	if err != nil {
		t.Fatalf("read written config: %v", err)
	}
	var onDisk config.ProviderConfig
	if err := json.Unmarshal(data, &onDisk); err != nil {
		t.Fatalf("written config is not valid JSON: %v", err)
	}
	if got := onDisk.Config["password"]; got != "new-smtp-password" {
		t.Errorf("password = %v, want the replacement secret", got)
	}
}

func TestProviderWriterUpdateRejectsImmutableTypeAndMissingProvider(t *testing.T) {
	t.Parallel()

	t.Run("type change", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writer := config.NewWriter(dir)
		if _, err := writer.Create(telegramProviderConfig("immutable")); err != nil {
			t.Fatalf("Create() error = %v", err)
		}

		before, err := os.ReadFile(filepath.Join(dir, "immutable.json"))
		if err != nil {
			t.Fatalf("read original config: %v", err)
		}

		_, err = writer.Update(&config.ProviderUpdate{
			ID:     "immutable",
			Type:   "email",
			Config: emailProviderConfig("ignored").Config,
		})
		var validationErr *config.ValidationError
		if !errors.As(err, &validationErr) {
			t.Fatalf("Update() error = %v, want *config.ValidationError", err)
		}
		if validationErr.Field != "type" {
			t.Errorf("validation field = %q, want type", validationErr.Field)
		}

		after, err := os.ReadFile(filepath.Join(dir, "immutable.json"))
		if err != nil {
			t.Fatalf("read config after rejected update: %v", err)
		}
		if string(before) != string(after) {
			t.Error("rejected update modified the config file")
		}
	})

	t.Run("missing provider", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		writer := config.NewWriter(dir)

		_, err := writer.Update(&config.ProviderUpdate{
			ID:     "unknown-provider",
			Config: telegramProviderConfig("ignored").Config,
		})
		if !errors.Is(err, config.ErrProviderNotFound) {
			t.Fatalf("Update() error = %v, want ErrProviderNotFound", err)
		}
		if files := providerConfigFiles(t, dir); len(files) != 0 {
			t.Errorf("failed update created files: %v", files)
		}
	})
}

func TestProviderWriterSetEnabledPreservesConfigAndSecret(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writer := config.NewWriter(dir)
	created, err := writer.Create(telegramProviderConfig("toggle-me"))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	disabled, err := writer.SetEnabled("toggle-me", false)
	if err != nil {
		t.Fatalf("SetEnabled(false) error = %v", err)
	}
	if disabled.Enabled {
		t.Error("SetEnabled(false) left enabled true")
	}
	if disabled.Checksum == created.Checksum {
		t.Error("SetEnabled(false) did not change the checksum")
	}

	path := filepath.Join(dir, "toggle-me.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read written config: %v", err)
	}
	var onDisk config.ProviderConfig
	if err := json.Unmarshal(data, &onDisk); err != nil {
		t.Fatalf("written config is not valid JSON: %v", err)
	}
	if onDisk.Enabled {
		t.Error("written config is still enabled")
	}
	if got := onDisk.Config["bot_token"]; got != "123456:test-bot-token" {
		t.Errorf("bot_token = %v, want the stored value", got)
	}

	enabled, err := writer.SetEnabled("toggle-me", true)
	if err != nil {
		t.Fatalf("SetEnabled(true) error = %v", err)
	}
	if !enabled.Enabled {
		t.Error("SetEnabled(true) left enabled false")
	}
	if enabled.Checksum != created.Checksum {
		t.Errorf("re-enabled checksum = %q, want the original %q", enabled.Checksum, created.Checksum)
	}
}

func TestProviderWriterUpdateValidatesBeforeWriting(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writer := config.NewWriter(dir)
	if _, err := writer.Create(telegramProviderConfig("validate-me")); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	path := filepath.Join(dir, "validate-me.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read original config: %v", err)
	}

	_, err = writer.Update(&config.ProviderUpdate{
		ID: "validate-me",
		Config: map[string]interface{}{
			"bot_token":       "123456:test-bot-token",
			"default_chat_id": "not-a-number",
		},
	})
	var validationErr *config.ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("Update() error = %v, want *config.ValidationError", err)
	}
	if validationErr.Field != "default_chat_id" {
		t.Errorf("validation field = %q, want default_chat_id", validationErr.Field)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config after rejected update: %v", err)
	}
	if string(before) != string(after) {
		t.Error("invalid update modified the config file")
	}
}

func TestProviderWriterCreateIsAtomicForConcurrentReaders(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writer := config.NewWriter(dir)

	stop := make(chan struct{})
	readerErr := make(chan error, 1)

	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}

			files, err := filepath.Glob(filepath.Join(dir, "*.json"))
			if err != nil {
				readerErr <- err
				return
			}
			for _, file := range files {
				data, err := os.ReadFile(file)
				if err != nil {
					// The writer never deletes provider files; a rename can only
					// make a complete file visible, so this is a real failure.
					readerErr <- fmt.Errorf("read %s: %w", filepath.Base(file), err)
					return
				}
				var cfg config.ProviderConfig
				if err := json.Unmarshal(data, &cfg); err != nil {
					readerErr <- fmt.Errorf("observed a partial config file %s: %w", filepath.Base(file), err)
					return
				}
				if strings.TrimSpace(cfg.ID) == "" {
					readerErr <- fmt.Errorf("observed a config file without an id: %s", filepath.Base(file))
					return
				}
			}
		}
	}()

	for i := 0; i < 25; i++ {
		if _, err := writer.Create(telegramProviderConfig(fmt.Sprintf("atomic-%d", i))); err != nil {
			close(stop)
			t.Fatalf("Create(%d) error = %v", i, err)
		}
	}
	close(stop)

	select {
	case err := <-readerErr:
		t.Fatalf("concurrent reader failed: %v", err)
	default:
	}
}
