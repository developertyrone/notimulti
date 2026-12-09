package auth_test

import (
	"testing"

	"github.com/developertyrone/notimulti/internal/auth"
)

func TestIsNearMissKeyFile(t *testing.T) {
	tests := []struct {
		name string
		path string
		want bool
	}{
		{name: "canonical file is not a near miss", path: "/app/configs/api-keys.json", want: false},
		{name: "underscore typo", path: "/app/configs/api_keys.json", want: true},
		{name: "upper case typo", path: "/app/configs/API-KEYS.json", want: true},
		{name: "mixed case underscore typo", path: "/app/configs/Api_Keys.JSON", want: true},
		{name: "missing hyphen typo", path: "/app/configs/apikeys.json", want: true},
		{name: "bare name", path: "api_keys.json", want: true},
		{name: "provider file", path: "/app/configs/telegram.json", want: false},
		{name: "prefix lookalike", path: "/app/configs/my-api-keys.json", want: false},
		{name: "backup suffix", path: "/app/configs/api-keys.json.bak", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := auth.IsNearMissKeyFile(tt.path); got != tt.want {
				t.Fatalf("IsNearMissKeyFile(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

func TestParseKeyFileReturnsEveryEntry(t *testing.T) {
	data := []byte(`{
		"keys": [
			{"id": "active", "key": "nm_active", "enabled": true, "admin": true},
			{"id": "disabled", "key": "nm_disabled", "enabled": false},
			{"id": "empty", "key": "", "enabled": true}
		]
	}`)

	keys, err := auth.ParseKeyFile(data)
	if err != nil {
		t.Fatalf("ParseKeyFile returned error: %v", err)
	}
	if len(keys) != 3 {
		t.Fatalf("ParseKeyFile returned %d entries, want 3", len(keys))
	}
	if keys[0].ID != "active" || !keys[0].Enabled || !keys[0].Admin {
		t.Fatalf("first entry = %+v, want the active admin key", keys[0])
	}
	if keys[1].Enabled {
		t.Fatalf("second entry = %+v, want it disabled", keys[1])
	}
	if keys[2].Key != "" {
		t.Fatalf("third entry = %+v, want an empty key", keys[2])
	}
}

func TestParseKeyFileRejectsMalformedJSON(t *testing.T) {
	if _, err := auth.ParseKeyFile([]byte(`{"keys": [`)); err == nil {
		t.Fatal("ParseKeyFile accepted malformed JSON")
	}
}
