package main

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/auth"
)

func TestGenerateEntry(t *testing.T) {
	fixed := time.Date(2026, 12, 4, 8, 30, 0, 0, time.UTC)

	tests := []struct {
		name      string
		id        string
		admin     bool
		now       time.Time
		wantID    string
		wantAdmin bool
	}{
		{name: "explicit id", id: "ops-laptop", now: fixed, wantID: "ops-laptop"},
		{name: "timestamp id", id: "", now: fixed, wantID: "keygen-20261204T083000Z"},
		{name: "admin key", id: "ops-admin", admin: true, now: fixed, wantID: "ops-admin", wantAdmin: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output, err := generateEntry(tt.id, tt.admin, tt.now)
			if err != nil {
				t.Fatalf("generateEntry returned error: %v", err)
			}
			if !strings.HasSuffix(output, "\n") {
				t.Fatal("keygen output must end with a newline")
			}

			var entry auth.Key
			if err := json.Unmarshal([]byte(output), &entry); err != nil {
				t.Fatalf("output is not a JSON key entry: %v\n%s", err, output)
			}

			if entry.ID != tt.wantID {
				t.Fatalf("id = %q, want %q", entry.ID, tt.wantID)
			}
			if !entry.Enabled {
				t.Fatal("generated entry is not enabled")
			}
			if entry.Admin != tt.wantAdmin {
				t.Fatalf("admin = %v, want %v", entry.Admin, tt.wantAdmin)
			}
			if got := strings.Contains(output, `"admin"`); got != tt.wantAdmin {
				t.Fatalf("output contains an admin field = %v, want %v:\n%s", got, tt.wantAdmin, output)
			}
			if !strings.HasPrefix(entry.Key, "nm_") {
				t.Fatalf("key %q does not start with nm_", entry.Key)
			}
			raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(entry.Key, "nm_"))
			if err != nil {
				t.Fatalf("key suffix is not base64url without padding: %v", err)
			}
			if len(raw) != 32 {
				t.Fatalf("decoded key length = %d bytes, want 32", len(raw))
			}
		})
	}
}

func TestGenerateEntryProducesDistinctKeys(t *testing.T) {
	now := time.Date(2026, 12, 4, 8, 30, 0, 0, time.UTC)

	first, err := generateEntry("same-id", false, now)
	if err != nil {
		t.Fatalf("first generateEntry returned error: %v", err)
	}
	second, err := generateEntry("same-id", false, now)
	if err != nil {
		t.Fatalf("second generateEntry returned error: %v", err)
	}
	if first == second {
		t.Fatal("keygen produced identical output twice")
	}
}
