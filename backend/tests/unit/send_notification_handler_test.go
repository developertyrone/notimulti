package unit

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/api"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/developertyrone/notimulti/tests/testhelpers"
)

func TestHandleSendNotificationPersistsBeforeResponding(t *testing.T) {
	server, db := newSendNotificationServer(t)
	defer server.Close()
	defer func() {
		if err := db.Close(); err != nil {
			t.Fatalf("close database: %v", err)
		}
	}()

	payload := map[string]interface{}{
		"provider_id": "email-send",
		"recipient":   "user@example.com",
		"message":     "durable hello",
		"subject":     "Durable",
		"priority":    "high",
		"metadata": map[string]interface{}{
			"source": "handler-test",
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}

	resp := testhelpers.DoAuthenticated(t, http.MethodPost, server.URL+"/api/v1/notifications", bytes.NewReader(body))
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Fatalf("close POST response: %v", closeErr)
		}
	}()

	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST status = %d, want 201", resp.StatusCode)
	}

	var created map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode POST response: %v", err)
	}

	if created["status"] != "queued" {
		t.Errorf("status = %v, want queued", created["status"])
	}
	if message, _ := created["message"].(string); message == "" {
		t.Error("message is missing from the response")
	}
	timestamp, ok := created["timestamp"].(string)
	if !ok {
		t.Fatalf("timestamp = %v, want a JSON string", created["timestamp"])
	}
	if _, err := time.Parse(time.RFC3339Nano, timestamp); err != nil {
		t.Errorf("timestamp %q is not RFC3339: %v", timestamp, err)
	}

	idString, ok := created["id"].(string)
	if !ok || idString == "" {
		t.Fatalf("id = %v, want a non-empty string", created["id"])
	}
	id, err := strconv.Atoi(idString)
	if err != nil {
		t.Fatalf("id %q is not the persisted row id: %v", idString, err)
	}

	// The id must resolve to the row that was committed before the 201.
	detailResp := testhelpers.DoAuthenticated(t, http.MethodGet, server.URL+"/api/v1/notifications/"+idString, nil)
	defer func() {
		if closeErr := detailResp.Body.Close(); closeErr != nil {
			t.Fatalf("close detail response: %v", closeErr)
		}
	}()
	if detailResp.StatusCode != http.StatusOK {
		t.Fatalf("GET detail status = %d, want 200", detailResp.StatusCode)
	}

	var detail map[string]interface{}
	if err := json.NewDecoder(detailResp.Body).Decode(&detail); err != nil {
		t.Fatalf("decode detail response: %v", err)
	}

	if got, _ := detail["id"].(float64); int(got) != id {
		t.Errorf("detail id = %v, want %d", detail["id"], id)
	}
	if detail["status"] != storage.StatusPending {
		t.Errorf("detail status = %v, want %s", detail["status"], storage.StatusPending)
	}
	if attempts, _ := detail["attempts"].(float64); attempts != 0 {
		t.Errorf("detail attempts = %v, want 0", detail["attempts"])
	}
	nextAttemptAt, ok := detail["next_attempt_at"].(string)
	if !ok || nextAttemptAt == "" {
		t.Errorf("detail next_attempt_at = %v, want a non-null timestamp", detail["next_attempt_at"])
	}
	if detail["delivered_at"] != nil {
		t.Errorf("detail delivered_at = %v, want null before delivery", detail["delivered_at"])
	}
}

// newSendNotificationServer builds the HTTP API seam with a real SQLite file
// and a fake provider.
func newSendNotificationServer(t *testing.T) (*httptest.Server, *storage.DB) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "notifications.db")
	db, err := storage.InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}

	repo := storage.NewRepository(db.GetConn())
	registry := providers.NewRegistry()
	err = registry.Register(&testhelpers.MockProvider{
		IDFunc:   func() string { return "email-send" },
		TypeFunc: func() string { return "email" },
	})
	if err != nil {
		t.Fatalf("register provider: %v", err)
	}

	router := api.SetupRouter(registry, nil, repo, "dev", testhelpers.NewTestAuthStore(t), false)
	return httptest.NewServer(router), db
}
