package integration

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProviderDeleteRemovesFileAndKeepsHistory(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	h := newUpdateHarness(t)

	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, telegramPayload("delete-history"))
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body: %s", status, string(body))
	}
	created := decodeCreateResponse(t, body)
	waitForCondition(t, 10*time.Second, "provider to be reloaded before deletion", func() bool {
		cached, err := h.registry.CachedStatus("delete-history")
		return err == nil && cached.Status.ConfigChecksum == created.ConfigChecksum
	})

	// A queued notification gives the provider a history row that must outlive
	// the config file. Queue is nil in this harness, so the row stays pending.
	status, body, _ = h.do(t, http.MethodPost, "/api/v1/notifications", createSendOnlyKey, map[string]interface{}{
		"provider_id": "delete-history",
		"recipient":   "123456",
		"message":     "this audit trail must survive provider deletion",
	})
	if status != http.StatusCreated {
		t.Fatalf("send status = %d, want 201; body: %s", status, string(body))
	}
	if rows := providerHistoryRows(t, h, "delete-history"); len(rows) != 1 {
		t.Fatalf("history rows before delete = %d, want 1", len(rows))
	}

	path := filepath.Join(h.dir, "delete-history.json")
	status, body, _ = h.do(t, http.MethodDelete, "/api/v1/providers/delete-history", createAdminKey, nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204; body: %s", status, string(body))
	}
	if len(body) != 0 {
		t.Errorf("delete response body = %q, want empty", string(body))
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("provider file still exists after delete: %v", err)
	}

	// The watcher is what applies a deletion, just as it applies a write.
	waitForCondition(t, 10*time.Second, "watcher to unregister the deleted provider", func() bool {
		_, err := h.registry.Get("delete-history")
		return err != nil
	})
	waitForCondition(t, 10*time.Second, "GET /providers to stop listing the deleted provider", func() bool {
		return !providerListContains(t, h, "delete-history")
	})

	rows := providerHistoryRows(t, h, "delete-history")
	if len(rows) != 1 {
		t.Fatalf("history rows after delete = %d, want the retained row", len(rows))
	}
	if got := rows[0]["message"]; got != "this audit trail must survive provider deletion" {
		t.Errorf("retained history message = %v, want the original message", got)
	}
	if got := rows[0]["provider_id"]; got != "delete-history" {
		t.Errorf("retained history provider_id = %v, want delete-history", got)
	}
}

func TestProviderDeleteUnknownProviderChangesNothing(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	h := newUpdateHarness(t)

	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, telegramPayload("delete-survivor"))
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body: %s", status, string(body))
	}

	path := filepath.Join(h.dir, "delete-survivor.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read original config: %v", err)
	}

	status, body, _ = h.do(t, http.MethodDelete, "/api/v1/providers/never-existed", createAdminKey, nil)
	if status != http.StatusNotFound {
		t.Fatalf("delete unknown status = %d, want 404; body: %s", status, string(body))
	}
	if got := decodeErrorEnvelope(t, body).Error; got != "provider not found" {
		t.Errorf("error = %q, want provider not found", got)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config after unknown delete: %v", err)
	}
	if string(before) != string(after) {
		t.Error("deleting an unknown provider modified an existing config file")
	}

	waitForCondition(t, 10*time.Second, "existing provider to remain listed", func() bool {
		return providerListContains(t, h, "delete-survivor")
	})
}

func TestProviderDeleteAuthorization(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	h := newUpdateHarness(t)
	status, body, _ := h.do(t, http.MethodPost, "/api/v1/providers", createAdminKey, telegramPayload("auth-delete"))
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body: %s", status, string(body))
	}

	path := filepath.Join(h.dir, "auth-delete.json")

	t.Run("send-only key is forbidden", func(t *testing.T) {
		status, body, header := h.do(t, http.MethodDelete, "/api/v1/providers/auth-delete", createSendOnlyKey, nil)
		if status != http.StatusForbidden {
			t.Fatalf("status = %d, want 403; body: %s", status, string(body))
		}
		if got := decodeErrorEnvelope(t, body).Error; got != "admin key required" {
			t.Errorf("error = %q, want admin key required", got)
		}
		if got := header.Get("WWW-Authenticate"); got != "" {
			t.Errorf("WWW-Authenticate = %q on 403, want empty", got)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("forbidden delete removed the provider file: %v", err)
		}
	})

	t.Run("missing key is unauthorized", func(t *testing.T) {
		status, body, _ := h.do(t, http.MethodDelete, "/api/v1/providers/auth-delete", "", nil)
		if status != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401; body: %s", status, string(body))
		}
		if got := decodeErrorEnvelope(t, body).Error; got != "invalid or missing API key" {
			t.Errorf("error = %q, want invalid or missing API key", got)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("unauthorized delete removed the provider file: %v", err)
		}
	})

	t.Run("admin key deletes", func(t *testing.T) {
		status, body, _ := h.do(t, http.MethodDelete, "/api/v1/providers/auth-delete", createAdminKey, nil)
		if status != http.StatusNoContent {
			t.Fatalf("status = %d, want 204; body: %s", status, string(body))
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("admin delete left the provider file: %v", err)
		}
	})
}

func providerListContains(t *testing.T, h *updateHarness, id string) bool {
	t.Helper()

	status, body, _ := h.do(t, http.MethodGet, "/api/v1/providers", createAdminKey, nil)
	if status != http.StatusOK {
		t.Fatalf("list status = %d, want 200; body: %s", status, string(body))
	}

	var list struct {
		Providers []map[string]interface{} `json:"providers"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatalf("decode provider list: %v", err)
	}

	for _, provider := range list.Providers {
		if provider["id"] == id {
			return true
		}
	}
	return false
}

func providerHistoryRows(t *testing.T, h *updateHarness, providerID string) []map[string]interface{} {
	t.Helper()

	status, body, _ := h.do(t, http.MethodGet,
		"/api/v1/notifications/history?provider_id="+providerID+"&include_tests=true",
		createSendOnlyKey, nil)
	if status != http.StatusOK {
		t.Fatalf("history status = %d, want 200; body: %s", status, string(body))
	}

	var history struct {
		Notifications []map[string]interface{} `json:"notifications"`
	}
	if err := json.Unmarshal(body, &history); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	return history.Notifications
}
