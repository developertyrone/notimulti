package unit

import (
	"bytes"
	"context"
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
	server, db, _ := newSendNotificationServer(t)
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

func TestHandleSendNotificationFailsWithoutPersistingOnInsertError(t *testing.T) {
	server, db, _ := newSendNotificationServer(t)
	defer server.Close()
	defer func() {
		if err := db.Close(); err != nil {
			t.Fatalf("close database: %v", err)
		}
	}()

	// Force every insert to fail while the server keeps running.
	if _, err := db.GetConn().Exec(`
		CREATE TRIGGER force_insert_failure
		BEFORE INSERT ON notification_logs
		BEGIN
			SELECT RAISE(ABORT, 'forced insert failure');
		END;`); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}

	body, err := json.Marshal(map[string]interface{}{
		"provider_id": "email-send",
		"recipient":   "user@example.com",
		"message":     "must not be acknowledged",
	})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}

	resp := testhelpers.DoAuthenticated(t, http.MethodPost, server.URL+"/api/v1/notifications", bytes.NewReader(body))
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Fatalf("close POST response: %v", closeErr)
		}
	}()

	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("POST status = %d, want 500 when the insert fails", resp.StatusCode)
	}

	var response map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		t.Fatalf("decode POST response: %v", err)
	}
	if response["error"] == nil {
		t.Error("failed insert response is missing an error field")
	}

	var count int
	if err := db.GetConn().QueryRow("SELECT COUNT(*) FROM notification_logs").Scan(&count); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if count != 0 {
		t.Fatalf("rows = %d, want 0 after a failed insert", count)
	}
}

// TestHandleSendNotificationSurvivesImmediateRestart models a process killed
// right after the 201: nothing is flushed from an in-memory buffer, so the row
// must already be in the database when it is reopened.
func TestHandleSendNotificationSurvivesImmediateRestart(t *testing.T) {
	server, db, dbPath := newSendNotificationServer(t)

	body, err := json.Marshal(map[string]interface{}{
		"provider_id": "email-send",
		"recipient":   "user@example.com",
		"message":     "survive the restart",
	})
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
	idString, _ := created["id"].(string)
	id, err := strconv.Atoi(idString)
	if err != nil {
		t.Fatalf("id %q is not a row id: %v", idString, err)
	}

	// Stop the process's HTTP server and database immediately after the 201.
	server.Close()
	if err := db.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}

	reopened, err := storage.InitDB(dbPath)
	if err != nil {
		t.Fatalf("reopen database: %v", err)
	}
	defer func() {
		if closeErr := reopened.Close(); closeErr != nil {
			t.Fatalf("close reopened database: %v", closeErr)
		}
	}()

	entry, err := storage.NewRepository(reopened.GetConn()).GetNotificationByID(context.Background(), id)
	if err != nil {
		t.Fatalf("read recovered row: %v", err)
	}
	if entry == nil {
		t.Fatal("notification acknowledged with 201 was lost after restart")
	}
	if entry.Status != storage.StatusPending || entry.Attempts != 0 {
		t.Fatalf("recovered row status=%q attempts=%d, want pending/0", entry.Status, entry.Attempts)
	}
	if !entry.NextAttemptAt.Valid || entry.NextAttemptAt.String == "" {
		t.Fatalf("recovered row next_attempt_at = %+v, want a non-null timestamp", entry.NextAttemptAt)
	}
}

// newSendNotificationServer builds the HTTP API seam with a real SQLite file
// and a fake provider. It also returns the database path for restart tests.
func newSendNotificationServer(t *testing.T) (*httptest.Server, *storage.DB, string) {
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

	router := api.SetupRouter(registry, repo, nil, "dev", testhelpers.NewTestAuthStore(t), false)
	return httptest.NewServer(router), db, dbPath
}
