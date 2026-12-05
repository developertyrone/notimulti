package unit

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
)

func TestRepositoryInsertPendingNotification(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	timestamp := time.Date(2026, 12, 5, 10, 30, 0, 0, time.UTC)
	notification := &providers.Notification{
		ID:         "not-used-by-storage",
		ProviderID: "email-insert",
		Recipient:  "user@example.com",
		Message:    "hello durable world",
		Subject:    "Durable",
		Metadata: map[string]interface{}{
			"source": "unit-test",
		},
		Priority:  providers.PriorityHigh,
		Timestamp: timestamp,
	}

	id, err := repo.InsertPendingNotification(context.Background(), notification, "email")
	if err != nil {
		t.Fatalf("InsertPendingNotification failed: %v", err)
	}
	if id <= 0 {
		t.Fatalf("InsertPendingNotification returned id %d, want positive", id)
	}

	entry, err := repo.GetNotificationByID(context.Background(), int(id))
	if err != nil {
		t.Fatalf("GetNotificationByID failed: %v", err)
	}
	if entry == nil {
		t.Fatal("inserted notification not found")
	}

	if entry.ProviderID != notification.ProviderID {
		t.Errorf("provider_id = %q, want %q", entry.ProviderID, notification.ProviderID)
	}
	if entry.ProviderType != "email" {
		t.Errorf("provider_type = %q, want email", entry.ProviderType)
	}
	if entry.Status != storage.StatusPending {
		t.Errorf("status = %q, want %q", entry.Status, storage.StatusPending)
	}
	if entry.Attempts != 0 {
		t.Errorf("attempts = %d, want 0", entry.Attempts)
	}
	if !entry.NextAttemptAt.Valid || entry.NextAttemptAt.String == "" {
		t.Errorf("next_attempt_at = %+v, want a non-null timestamp", entry.NextAttemptAt)
	}
	if entry.DeliveredAt.Valid {
		t.Errorf("delivered_at = %+v, want NULL before delivery", entry.DeliveredAt)
	}
	if entry.IsTest {
		t.Error("is_test = true, want false")
	}

	var metadata map[string]interface{}
	if err := json.Unmarshal([]byte(entry.Metadata.String), &metadata); err != nil {
		t.Fatalf("metadata is not valid JSON (%q): %v", entry.Metadata.String, err)
	}
	if metadata["source"] != "unit-test" {
		t.Errorf("metadata[source] = %v, want unit-test", metadata["source"])
	}
}

func TestRepositoryInsertPendingNotificationFailsWithoutDatabase(t *testing.T) {
	repo, db := setupTestRepository(t)

	if err := db.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}

	_, err := repo.InsertPendingNotification(context.Background(), &providers.Notification{
		ProviderID: "email-closed",
		Recipient:  "user@example.com",
		Message:    "will not persist",
		Timestamp:  time.Now(),
	}, "email")
	if err == nil {
		t.Fatal("InsertPendingNotification with a closed database returned nil error")
	}
}
