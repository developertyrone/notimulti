package unit

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/developertyrone/notimulti/internal/config"
)

func writeLoaderFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestLoadAllWithErrorsCollectsEveryInvalidFile(t *testing.T) {
	dir := t.TempDir()
	writeLoaderFile(t, dir, "telegram.json", validTelegramConfig)
	writeLoaderFile(t, dir, "broken.json", `{"id": "broken",`)
	writeLoaderFile(t, dir, "bad-chat.json", `{
		"id": "bad-chat",
		"type": "telegram",
		"enabled": true,
		"config": {"bot_token": "123:token", "default_chat_id": "abc"}
	}`)

	// A near-miss key filename must be reported by the diagnostics, never as a
	// broken provider. Provider-shaped content proves the name skip is what
	// suppresses it.
	writeLoaderFile(t, dir, "api_keys.json", validTelegramConfig)

	configs, loadErrors, err := config.NewLoader(dir).LoadAllWithErrors()
	if err != nil {
		t.Fatalf("LoadAllWithErrors() error = %v", err)
	}
	if len(configs) != 1 {
		t.Fatalf("LoadAllWithErrors() returned %d configs, want 1", len(configs))
	}
	if configs[0].SourceFile != "telegram.json" {
		t.Fatalf("SourceFile = %q, want telegram.json", configs[0].SourceFile)
	}
	if len(loadErrors) != 2 {
		t.Fatalf("LoadAllWithErrors() returned %d errors, want 2: %+v", len(loadErrors), loadErrors)
	}

	files := map[string]error{}
	for _, loadErr := range loadErrors {
		files[loadErr.File] = loadErr.Err
	}
	if _, ok := files["broken.json"]; !ok {
		t.Fatalf("broken.json missing from load errors: %+v", loadErrors)
	}
	var validationErr *config.ValidationError
	if !errors.As(files["bad-chat.json"], &validationErr) {
		t.Fatalf("bad-chat.json error = %v, want *config.ValidationError", files["bad-chat.json"])
	}
	if validationErr.Field != "default_chat_id" {
		t.Fatalf("validation field = %q, want default_chat_id", validationErr.Field)
	}
}

func TestValidationMessagesNameExpectedAndReceived(t *testing.T) {
	tests := []struct {
		name      string
		config    *config.ProviderConfig
		wantField string
		wantParts []string
	}{
		{
			name: "chat id is not an integer",
			config: &config.ProviderConfig{
				ID:      "bad-chat",
				Type:    "telegram",
				Enabled: true,
				Config: map[string]interface{}{
					"bot_token":       "123:token",
					"default_chat_id": "abc",
				},
			},
			wantField: "default_chat_id",
			wantParts: []string{"expected integer", `got "abc"`},
		},
		{
			name: "chat id is missing",
			config: &config.ProviderConfig{
				ID:      "no-chat",
				Type:    "telegram",
				Enabled: true,
				Config:  map[string]interface{}{"bot_token": "123:token"},
			},
			wantField: "default_chat_id",
			wantParts: []string{"expected integer", "got missing"},
		},
		{
			name: "bot token is missing",
			config: &config.ProviderConfig{
				ID:      "no-token",
				Type:    "telegram",
				Enabled: true,
				Config:  map[string]interface{}{"default_chat_id": "1"},
			},
			wantField: "bot_token",
			wantParts: []string{"expected non-empty string", "got missing"},
		},
		{
			name: "email port is not a number",
			config: &config.ProviderConfig{
				ID:      "bad-port",
				Type:    "email",
				Enabled: true,
				Config: map[string]interface{}{
					"host":     "smtp.example.com",
					"port":     "not-a-port",
					"username": "ops@example.com",
					"password": "secret",
					"from":     "ops@example.com",
				},
			},
			wantField: "port",
			wantParts: []string{"expected integer between 1 and 65535", `got "not-a-port"`},
		},
		{
			name: "provider id has illegal characters",
			config: &config.ProviderConfig{
				ID:      "Bad_ID",
				Type:    "telegram",
				Enabled: true,
				Config: map[string]interface{}{
					"bot_token":       "123:token",
					"default_chat_id": "1",
				},
			},
			wantField: "id",
			wantParts: []string{"expected lowercase letters, numbers, and hyphens", `got "Bad_ID"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := config.ValidateConfig(tt.config)
			if err == nil {
				t.Fatal("ValidateConfig() returned nil, want an error")
			}

			var validationErr *config.ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("error = %v, want *config.ValidationError", err)
			}
			if validationErr.Field != tt.wantField {
				t.Fatalf("field = %q, want %q", validationErr.Field, tt.wantField)
			}
			for _, part := range tt.wantParts {
				if !strings.Contains(validationErr.Message, part) {
					t.Fatalf("message %q does not contain %q", validationErr.Message, part)
				}
			}
		})
	}
}
