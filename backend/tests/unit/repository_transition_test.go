package unit

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
)

func insertPendingForTransition(t *testing.T, repo *storage.Repository) int64 {
	t.Helper()

	id, err := repo.InsertPendingNotification(context.Background(), &providers.Notification{
		ProviderID: "email-transition",
		Recipient:  "user@example.com",
		Message:    "transition me",
		Priority:   providers.PriorityNormal,
		Timestamp:  time.Now(),
	}, "email")
	if err != nil {
		t.Fatalf("insert pending notification: %v", err)
	}
	return id
}

func TestMarkNotificationSentAppliesOnce(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	id := insertPendingForTransition(t, repo)

	deliveredAt := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	applied, err := repo.MarkNotificationSent(context.Background(), id, deliveredAt)
	if err != nil {
		t.Fatalf("MarkNotificationSent: %v", err)
	}
	if !applied {
		t.Fatal("MarkNotificationSent reported no rows affected for a pending row")
	}

	entry, err := repo.GetNotificationByID(context.Background(), int(id))
	if err != nil {
		t.Fatalf("GetNotificationByID: %v", err)
	}
	if entry.Status != storage.StatusSent {
		t.Errorf("status = %q, want %q", entry.Status, storage.StatusSent)
	}
	if entry.Attempts != 1 {
		t.Errorf("attempts = %d, want 1", entry.Attempts)
	}
	if !entry.DeliveredAt.Valid || entry.DeliveredAt.String == "" {
		t.Errorf("delivered_at = %+v, want a timestamp", entry.DeliveredAt)
	}
	if entry.NextAttemptAt.Valid {
		t.Errorf("next_attempt_at = %+v, want NULL after a terminal transition", entry.NextAttemptAt)
	}

	// A duplicate transition must be ignored, not applied twice.
	firstDeliveredAt := entry.DeliveredAt.String
	applied, err = repo.MarkNotificationSent(context.Background(), id, deliveredAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("second MarkNotificationSent: %v", err)
	}
	if applied {
		t.Fatal("duplicate MarkNotificationSent reported rows affected")
	}

	entry, err = repo.GetNotificationByID(context.Background(), int(id))
	if err != nil {
		t.Fatalf("GetNotificationByID after duplicate: %v", err)
	}
	if entry.Attempts != 1 {
		t.Errorf("attempts after duplicate = %d, want 1", entry.Attempts)
	}
	if entry.DeliveredAt.String != firstDeliveredAt {
		t.Errorf("delivered_at after duplicate = %q, want unchanged %q", entry.DeliveredAt.String, firstDeliveredAt)
	}
}

func TestMarkNotificationFailedAppliesOnce(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	id := insertPendingForTransition(t, repo)

	applied, err := repo.MarkNotificationFailed(context.Background(), id, "provider exploded")
	if err != nil {
		t.Fatalf("MarkNotificationFailed: %v", err)
	}
	if !applied {
		t.Fatal("MarkNotificationFailed reported no rows affected for a pending row")
	}

	entry, err := repo.GetNotificationByID(context.Background(), int(id))
	if err != nil {
		t.Fatalf("GetNotificationByID: %v", err)
	}
	if entry.Status != storage.StatusFailed {
		t.Errorf("status = %q, want %q", entry.Status, storage.StatusFailed)
	}
	if entry.Attempts != 1 {
		t.Errorf("attempts = %d, want 1", entry.Attempts)
	}
	if entry.ErrorMessage.String != "provider exploded" {
		t.Errorf("error_message = %q, want %q", entry.ErrorMessage.String, "provider exploded")
	}
	if entry.DeliveredAt.Valid {
		t.Errorf("delivered_at = %+v, want NULL on failure", entry.DeliveredAt)
	}
	if entry.NextAttemptAt.Valid {
		t.Errorf("next_attempt_at = %+v, want NULL on terminal failure", entry.NextAttemptAt)
	}

	// A pending row that already transitioned cannot transition again.
	applied, err = repo.MarkNotificationFailed(context.Background(), id, "second failure")
	if err != nil {
		t.Fatalf("second MarkNotificationFailed: %v", err)
	}
	if applied {
		t.Fatal("duplicate MarkNotificationFailed reported rows affected")
	}
	if entry, err = repo.GetNotificationByID(context.Background(), int(id)); err != nil {
		t.Fatalf("GetNotificationByID after duplicate: %v", err)
	}
	if entry.Attempts != 1 || entry.ErrorMessage.String != "provider exploded" {
		t.Errorf("duplicate failure changed the row: attempts=%d error=%q", entry.Attempts, entry.ErrorMessage.String)
	}
}

func TestMarkNotificationFailedBeforeSendDoesNotIncrementAttempts(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	id := insertPendingForTransition(t, repo)

	applied, err := repo.MarkNotificationFailedBeforeSend(context.Background(), id, "provider not registered")
	if err != nil {
		t.Fatalf("MarkNotificationFailedBeforeSend: %v", err)
	}
	if !applied {
		t.Fatal("MarkNotificationFailedBeforeSend reported no rows affected for a pending row")
	}

	entry, err := repo.GetNotificationByID(context.Background(), int(id))
	if err != nil {
		t.Fatalf("GetNotificationByID: %v", err)
	}
	if entry.Status != storage.StatusFailed {
		t.Errorf("status = %q, want %q", entry.Status, storage.StatusFailed)
	}
	if entry.Attempts != 0 {
		t.Errorf("attempts = %d, want 0: no send was made", entry.Attempts)
	}
	if entry.ErrorMessage.String != "provider not registered" {
		t.Errorf("error_message = %q, want the pre-send error", entry.ErrorMessage.String)
	}
	if entry.NextAttemptAt.Valid {
		t.Errorf("next_attempt_at = %+v, want NULL after a terminal transition", entry.NextAttemptAt)
	}

	// The compare-and-set still rejects an already terminal row.
	applied, err = repo.MarkNotificationFailedBeforeSend(context.Background(), id, "second failure")
	if err != nil {
		t.Fatalf("second MarkNotificationFailedBeforeSend: %v", err)
	}
	if applied {
		t.Fatal("duplicate MarkNotificationFailedBeforeSend reported rows affected")
	}
}

func TestNotificationTransitionsAreCompareAndSet(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	id := insertPendingForTransition(t, repo)

	var wg sync.WaitGroup
	results := make(chan bool, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		applied, err := repo.MarkNotificationSent(context.Background(), id, time.Now())
		if err != nil {
			t.Errorf("MarkNotificationSent: %v", err)
			return
		}
		results <- applied
	}()
	go func() {
		defer wg.Done()
		applied, err := repo.MarkNotificationFailed(context.Background(), id, "race failure")
		if err != nil {
			t.Errorf("MarkNotificationFailed: %v", err)
			return
		}
		results <- applied
	}()
	wg.Wait()
	close(results)

	var appliedCount int
	for applied := range results {
		if applied {
			appliedCount++
		}
	}
	if appliedCount != 1 {
		t.Fatalf("applied transitions = %d, want exactly 1", appliedCount)
	}

	entry, err := repo.GetNotificationByID(context.Background(), int(id))
	if err != nil {
		t.Fatalf("GetNotificationByID: %v", err)
	}
	if entry.Attempts != 1 {
		t.Errorf("attempts = %d, want 1 after one winning transition", entry.Attempts)
	}
	if entry.Status != storage.StatusSent && entry.Status != storage.StatusFailed {
		t.Errorf("status = %q, want a terminal status", entry.Status)
	}
}

func TestInsertTestNotificationRecordsTestEntries(t *testing.T) {
	deliveredAt := time.Date(2026, 12, 5, 13, 0, 0, 0, time.UTC)
	tests := []struct {
		name         string
		status       string
		errorMessage string
		deliveredAt  time.Time
		wantError    bool
	}{
		{
			name:        "successful test entry",
			status:      storage.StatusSent,
			deliveredAt: deliveredAt,
		},
		{
			name:         "failed test entry",
			status:       storage.StatusFailed,
			errorMessage: "test send failed",
			wantError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, db := setupTestRepository(t)
			defer closeSQLDB(t, db)

			notification := &providers.Notification{
				ProviderID: "telegram-test-entry",
				Recipient:  "12345678",
				Subject:    "Test from notimulti",
				Message:    "test notification",
				Priority:   providers.PriorityNormal,
				Timestamp:  time.Now(),
			}

			id, err := repo.InsertTestNotification(context.Background(), notification, "telegram", tt.status, tt.errorMessage, tt.deliveredAt)
			if err != nil {
				t.Fatalf("InsertTestNotification: %v", err)
			}

			entry, err := repo.GetNotificationByID(context.Background(), int(id))
			if err != nil {
				t.Fatalf("GetNotificationByID: %v", err)
			}
			if entry == nil {
				t.Fatal("test entry was not persisted")
			}
			if !entry.IsTest {
				t.Error("is_test = false, want true")
			}
			if entry.Status != tt.status {
				t.Errorf("status = %q, want %q", entry.Status, tt.status)
			}
			if entry.Attempts != 1 {
				t.Errorf("attempts = %d, want 1", entry.Attempts)
			}
			if entry.NextAttemptAt.Valid {
				t.Errorf("next_attempt_at = %+v, want NULL for a test entry", entry.NextAttemptAt)
			}
			if tt.wantError {
				if entry.ErrorMessage.String != tt.errorMessage {
					t.Errorf("error_message = %q, want %q", entry.ErrorMessage.String, tt.errorMessage)
				}
				if entry.DeliveredAt.Valid {
					t.Errorf("delivered_at = %+v, want NULL on a failed test", entry.DeliveredAt)
				}
			} else {
				if !entry.DeliveredAt.Valid || entry.DeliveredAt.String == "" {
					t.Errorf("delivered_at = %+v, want a timestamp", entry.DeliveredAt)
				}
				// The retired logger stored "" (not NULL) for successful test
				// entries; the repository path preserves that representation.
				if !entry.ErrorMessage.Valid || entry.ErrorMessage.String != "" {
					t.Errorf("error_message = %+v, want an empty string on success", entry.ErrorMessage)
				}
			}
		})
	}
}
