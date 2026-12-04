package auth_test

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/developertyrone/notimulti/internal/auth"
)

func TestGenerateKey(t *testing.T) {
	t.Run("nm prefix and 32 random bytes", func(t *testing.T) {
		key, err := auth.GenerateKey()
		if err != nil {
			t.Fatalf("GenerateKey returned error: %v", err)
		}

		if !strings.HasPrefix(key, "nm_") {
			t.Fatalf("key %q does not start with nm_", key)
		}

		encoded := strings.TrimPrefix(key, "nm_")
		raw, err := base64.RawURLEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatalf("key suffix is not base64url without padding: %v", err)
		}
		if len(raw) != 32 {
			t.Fatalf("decoded key length = %d bytes, want 32", len(raw))
		}
	})

	t.Run("generated keys are distinct", func(t *testing.T) {
		seen := make(map[string]struct{}, 64)
		for i := 0; i < 64; i++ {
			key, err := auth.GenerateKey()
			if err != nil {
				t.Fatalf("GenerateKey returned error: %v", err)
			}
			if _, exists := seen[key]; exists {
				t.Fatalf("GenerateKey repeated a key after %d draws", i)
			}
			seen[key] = struct{}{}
		}
	})
}

func TestMaskKey(t *testing.T) {
	tests := []struct {
		name string
		key  string
		want string
	}{
		{name: "missing key", key: "", want: "(missing)"},
		{name: "short key is fully hidden", key: "abc", want: "***"},
		{name: "eight character key is fully hidden", key: "abcdefgh", want: "***"},
		{name: "long key keeps first eight characters", key: "nm_abcdefghijklmnop", want: "nm_abcde..."},
		{name: "nine character key keeps prefix", key: "abcdefghi", want: "abcdefgh..."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := auth.MaskKey(tt.key); got != tt.want {
				t.Fatalf("MaskKey(%q) = %q, want %q", tt.key, got, tt.want)
			}

			if tt.key != "" && auth.MaskKey(tt.key) == tt.key {
				t.Fatalf("MaskKey(%q) leaked the full key", tt.key)
			}
		})
	}
}

func TestIsKeyFile(t *testing.T) {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "plain filename", path: "api-keys.json", want: true},
		{name: "absolute path", path: "/app/configs/api-keys.json", want: true},
		{name: "relative path", path: "./configs/api-keys.json", want: true},
		{name: "different filename", path: "/app/configs/telegram.json", want: false},
		{name: "prefix lookalike", path: "/app/configs/my-api-keys.json", want: false},
		{name: "case sensitive", path: "/app/configs/API-KEYS.json", want: false},
		{name: "directory without file", path: "/app/configs", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := auth.IsKeyFile(tt.path); got != tt.want {
				t.Fatalf("IsKeyFile(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

func TestDisabledFromValue(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    bool
		wantErr bool
	}{
		{name: "unset keeps auth enabled", raw: "", want: false},
		{name: "true disables auth", raw: "true", want: true},
		{name: "one disables auth", raw: "1", want: true},
		{name: "false keeps auth enabled", raw: "false", want: false},
		{name: "zero keeps auth enabled", raw: "0", want: false},
		{name: "mixed case true disables auth", raw: "TRUE", want: true},
		{name: "invalid value fails closed", raw: "yes", want: false, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := auth.DisabledFromValue(tt.raw)
			if tt.wantErr {
				if err == nil {
					t.Fatal("DisabledFromValue returned nil error, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("DisabledFromValue returned error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("DisabledFromValue(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}
