package unit

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
)

// insertScheduledRow persists a notification and then rewrites the scheduling
// columns directly. This is test setup, not the behaviour under test: it lets
// each case start from a precise persisted state.
func insertScheduledRow(t *testing.T, db *sql.DB, repo *storage.Repository, status string, created time.Time, attempts int, nextAttempt *time.Time) int64 {
	t.Helper()

	id, err := repo.InsertPendingNotification(context.Background(), &providers.Notification{
		ProviderID: "retry-provider",
		Recipient:  "user@example.com",
		Message:    "scheduled",
		Priority:   providers.PriorityNormal,
		Timestamp:  created,
	}, "email")
	if err != nil {
		t.Fatalf("insert pending notification: %v", err)
	}

	var next interface{}
	if nextAttempt != nil {
		next = *nextAttempt
	}
	if _, err := db.Exec(
		`UPDATE notification_logs SET status = ?, attempts = ?, next_attempt_at = ? WHERE id = ?`,
		status, attempts, next, id,
	); err != nil {
		t.Fatalf("seed scheduling row: %v", err)
	}

	return id
}

func scanNextAttemptAt(t *testing.T, db *sql.DB, id int64) sql.NullTime {
	t.Helper()

	var next sql.NullTime
	if err := db.QueryRow(`SELECT next_attempt_at FROM notification_logs WHERE id = ?`, id).Scan(&next); err != nil {
		t.Fatalf("scan next_attempt_at: %v", err)
	}
	return next
}

func TestMarkNotificationRetryingSchedulesNextAttempt(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	id := insertScheduledRow(t, db, repo, storage.StatusPending, base, 0, &base)
	nextAttempt := base.Add(time.Second)

	applied, err := repo.MarkNotificationRetrying(context.Background(), id, nextAttempt, "provider flapped")
	if err != nil {
		t.Fatalf("MarkNotificationRetrying: %v", err)
	}
	if !applied {
		t.Fatal("MarkNotificationRetrying reported no rows affected for a pending row")
	}

	entry, err := repo.GetNotificationByID(context.Background(), int(id))
	if err != nil {
		t.Fatalf("GetNotificationByID: %v", err)
	}
	if entry.Status != storage.StatusRetrying {
		t.Errorf("status = %q, want %q", entry.Status, storage.StatusRetrying)
	}
	if entry.Attempts != 1 {
		t.Errorf("attempts = %d, want 1", entry.Attempts)
	}
	if entry.ErrorMessage.String != "provider flapped" {
		t.Errorf("error_message = %q, want %q", entry.ErrorMessage.String, "provider flapped")
	}
	if entry.DeliveredAt.Valid {
		t.Errorf("delivered_at = %+v, want NULL while retrying", entry.DeliveredAt)
	}
	gotNext := scanNextAttemptAt(t, db, id)
	if !gotNext.Valid {
		t.Fatal("next_attempt_at is NULL, want the scheduled retry time")
	}
	if !gotNext.Time.Equal(nextAttempt) {
		t.Errorf("next_attempt_at = %s, want %s", gotNext.Time, nextAttempt)
	}

	// A terminal row cannot be moved back into the retry loop.
	if sent, err := repo.MarkNotificationSent(context.Background(), id, base.Add(time.Minute)); err != nil {
		t.Fatalf("MarkNotificationSent: %v", err)
	} else if !sent {
		t.Fatal("MarkNotificationSent rejected a retrying row")
	}
	applied, err = repo.MarkNotificationRetrying(context.Background(), id, nextAttempt.Add(time.Minute), "second failure")
	if err != nil {
		t.Fatalf("MarkNotificationRetrying after terminal transition: %v", err)
	}
	if applied {
		t.Fatal("MarkNotificationRetrying reported rows affected for a terminal row")
	}
	entry, err = repo.GetNotificationByID(context.Background(), int(id))
	if err != nil {
		t.Fatalf("GetNotificationByID after terminal transition: %v", err)
	}
	if entry.Status != storage.StatusSent || entry.Attempts != 2 {
		t.Errorf("terminal row changed: status=%q attempts=%d, want sent/2", entry.Status, entry.Attempts)
	}
	if entry.NextAttemptAt.Valid {
		t.Errorf("next_attempt_at = %+v, want NULL after a terminal transition", entry.NextAttemptAt)
	}
}

func TestMarkNotificationRetryingAcceptsRetryingRows(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	id := insertScheduledRow(t, db, repo, storage.StatusRetrying, base, 1, &base)
	nextAttempt := base.Add(10 * time.Second)

	applied, err := repo.MarkNotificationRetrying(context.Background(), id, nextAttempt, "still down")
	if err != nil {
		t.Fatalf("MarkNotificationRetrying: %v", err)
	}
	if !applied {
		t.Fatal("MarkNotificationRetrying rejected a retrying row")
	}

	entry, err := repo.GetNotificationByID(context.Background(), int(id))
	if err != nil {
		t.Fatalf("GetNotificationByID: %v", err)
	}
	if entry.Attempts != 2 {
		t.Errorf("attempts = %d, want 2", entry.Attempts)
	}
	if entry.Status != storage.StatusRetrying {
		t.Errorf("status = %q, want %q", entry.Status, storage.StatusRetrying)
	}
}

func TestDueNotificationIDsSelectsDueUnfinishedRows(t *testing.T) {
	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	createdAfter := base.Add(-time.Hour)

	tests := []struct {
		name        string
		status      string
		createdAt   time.Time
		nextAttempt *time.Time
		wantDue     bool
	}{
		{
			name:        "pending row whose retry time has arrived",
			status:      storage.StatusPending,
			createdAt:   base.Add(-10 * time.Minute),
			nextAttempt: timePtr(base.Add(-time.Second)),
			wantDue:     true,
		},
		{
			name:        "retrying row whose retry time has arrived",
			status:      storage.StatusRetrying,
			createdAt:   base.Add(-10 * time.Minute),
			nextAttempt: timePtr(base),
			wantDue:     true,
		},
		{
			name:        "pending row scheduled in the future",
			status:      storage.StatusPending,
			createdAt:   base.Add(-10 * time.Minute),
			nextAttempt: timePtr(base.Add(time.Minute)),
			wantDue:     false,
		},
		{
			name:        "legacy pending row with no schedule is due at recovery",
			status:      storage.StatusPending,
			createdAt:   base.Add(-10 * time.Minute),
			nextAttempt: nil,
			wantDue:     true,
		},
		{
			name:        "sent row is never due",
			status:      storage.StatusSent,
			createdAt:   base.Add(-10 * time.Minute),
			nextAttempt: timePtr(base.Add(-time.Minute)),
			wantDue:     false,
		},
		{
			name:        "failed row is never due",
			status:      storage.StatusFailed,
			createdAt:   base.Add(-10 * time.Minute),
			nextAttempt: timePtr(base.Add(-time.Minute)),
			wantDue:     false,
		},
		{
			name:        "row older than the maximum age is left for expiry",
			status:      storage.StatusPending,
			createdAt:   base.Add(-2 * time.Hour),
			nextAttempt: timePtr(base.Add(-time.Minute)),
			wantDue:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, db := setupTestRepository(t)
			defer closeSQLDB(t, db)

			id := insertScheduledRow(t, db, repo, tt.status, tt.createdAt, 1, tt.nextAttempt)

			ids, err := repo.DueNotificationIDs(context.Background(), base, createdAfter, 100)
			if err != nil {
				t.Fatalf("DueNotificationIDs: %v", err)
			}

			found := false
			for _, got := range ids {
				if got == id {
					found = true
				}
			}
			if found != tt.wantDue {
				t.Fatalf("due ids = %v (row %d present=%v), want present=%v", ids, id, found, tt.wantDue)
			}
		})
	}
}

func TestDueNotificationIDsOrdersAndLimits(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	createdAfter := base.Add(-time.Hour)

	first := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-time.Minute), 0, timePtr(base.Add(-2*time.Second)))
	second := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-time.Minute), 0, timePtr(base.Add(-time.Second)))
	third := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-time.Minute), 0, timePtr(base))

	ids, err := repo.DueNotificationIDs(context.Background(), base, createdAfter, 2)
	if err != nil {
		t.Fatalf("DueNotificationIDs: %v", err)
	}
	if len(ids) != 2 {
		t.Fatalf("due ids = %v, want exactly the limit of 2", ids)
	}
	if ids[0] != first || ids[1] != second {
		t.Fatalf("due ids = %v, want earliest schedule first [%d %d]", ids, first, second)
	}

	ids, err = repo.DueNotificationIDs(context.Background(), base, createdAfter, 100)
	if err != nil {
		t.Fatalf("DueNotificationIDs without limit pressure: %v", err)
	}
	if len(ids) != 3 || ids[2] != third {
		t.Fatalf("due ids = %v, want [%d %d %d]", ids, first, second, third)
	}
}

func TestExpireUnfinishedNotifications(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	cutoff := base.Add(-time.Hour)

	oldPending := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-2*time.Hour), 0, timePtr(base.Add(-time.Hour)))
	oldRetrying := insertScheduledRow(t, db, repo, storage.StatusRetrying, base.Add(-2*time.Hour), 2, timePtr(base.Add(-time.Hour)))
	youngPending := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-time.Minute), 0, timePtr(base))
	oldSent := insertScheduledRow(t, db, repo, storage.StatusSent, base.Add(-2*time.Hour), 1, nil)
	oldFailed := insertScheduledRow(t, db, repo, storage.StatusFailed, base.Add(-2*time.Hour), 3, nil)

	expired, err := repo.ExpireUnfinishedNotifications(context.Background(), cutoff, "expired before delivery", nil)
	if err != nil {
		t.Fatalf("ExpireUnfinishedNotifications: %v", err)
	}
	if expired != 2 {
		t.Fatalf("expired rows = %d, want 2 (old pending and old retrying)", expired)
	}

	assertExpired := func(id int64, wantAttempts int) {
		t.Helper()
		entry, err := repo.GetNotificationByID(context.Background(), int(id))
		if err != nil {
			t.Fatalf("GetNotificationByID(%d): %v", id, err)
		}
		if entry.Status != storage.StatusFailed {
			t.Errorf("expired row %d status = %q, want %q", id, entry.Status, storage.StatusFailed)
		}
		if entry.ErrorMessage.String != "expired before delivery" {
			t.Errorf("expired row %d error_message = %q, want %q", id, entry.ErrorMessage.String, "expired before delivery")
		}
		if entry.NextAttemptAt.Valid {
			t.Errorf("expired row %d next_attempt_at = %+v, want NULL", id, entry.NextAttemptAt)
		}
		if entry.Attempts != wantAttempts {
			t.Errorf("expired row %d attempts = %d, want %d (expiry is not an attempt)", id, entry.Attempts, wantAttempts)
		}
	}
	assertExpired(oldPending, 0)
	assertExpired(oldRetrying, 2)

	young, err := repo.GetNotificationByID(context.Background(), int(youngPending))
	if err != nil {
		t.Fatalf("GetNotificationByID(young): %v", err)
	}
	if young.Status != storage.StatusPending {
		t.Errorf("young pending status = %q, want %q", young.Status, storage.StatusPending)
	}

	for _, id := range []int64{oldSent, oldFailed} {
		entry, err := repo.GetNotificationByID(context.Background(), int(id))
		if err != nil {
			t.Fatalf("GetNotificationByID(terminal): %v", err)
		}
		if entry.ErrorMessage.String == "expired before delivery" {
			t.Errorf("terminal row %d was rewritten by expiry", id)
		}
	}

	expired, err = repo.ExpireUnfinishedNotifications(context.Background(), cutoff, "expired before delivery", nil)
	if err != nil {
		t.Fatalf("second ExpireUnfinishedNotifications: %v", err)
	}
	if expired != 0 {
		t.Fatalf("second expiry run changed %d rows, want 0", expired)
	}
}

func TestExpireUnfinishedNotificationsExcludesInFlightIDs(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	cutoff := base.Add(-time.Hour)

	inFlight := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-2*time.Hour), 0, timePtr(base.Add(-time.Hour)))
	expiredRow := insertScheduledRow(t, db, repo, storage.StatusRetrying, base.Add(-2*time.Hour), 1, timePtr(base.Add(-time.Hour)))

	expired, err := repo.ExpireUnfinishedNotifications(context.Background(), cutoff, "expired before delivery", []int64{inFlight})
	if err != nil {
		t.Fatalf("ExpireUnfinishedNotifications: %v", err)
	}
	if expired != 1 {
		t.Fatalf("expired rows = %d, want 1 (the in-flight id is excluded)", expired)
	}

	inFlightEntry, err := repo.GetNotificationByID(context.Background(), int(inFlight))
	if err != nil {
		t.Fatalf("GetNotificationByID(in-flight): %v", err)
	}
	if inFlightEntry.Status != storage.StatusPending {
		t.Errorf("in-flight row status = %q, want %q", inFlightEntry.Status, storage.StatusPending)
	}

	expiredEntry, err := repo.GetNotificationByID(context.Background(), int(expiredRow))
	if err != nil {
		t.Fatalf("GetNotificationByID(expired): %v", err)
	}
	if expiredEntry.Status != storage.StatusFailed {
		t.Errorf("expired row status = %q, want %q", expiredEntry.Status, storage.StatusFailed)
	}
}

func TestDeferNotificationReschedulesWithoutSpendingAttempt(t *testing.T) {
	tests := []struct {
		name         string
		status       string
		attempts     int
		errorMessage string
	}{
		{name: "pending row", status: storage.StatusPending, attempts: 0},
		{
			name:         "retrying row keeps its prior failure",
			status:       storage.StatusRetrying,
			attempts:     2,
			errorMessage: "previous failure",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, db := setupTestRepository(t)
			defer closeSQLDB(t, db)

			base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
			id := insertScheduledRow(t, db, repo, tt.status, base.Add(-time.Minute), tt.attempts, timePtr(base))
			if tt.errorMessage != "" {
				if _, err := db.Exec(`UPDATE notification_logs SET error_message = ? WHERE id = ?`,
					tt.errorMessage, id); err != nil {
					t.Fatalf("seed error_message: %v", err)
				}
			}

			nextAttempt := base.Add(30 * time.Second)
			applied, err := repo.DeferNotification(context.Background(), id, nextAttempt)
			if err != nil {
				t.Fatalf("DeferNotification: %v", err)
			}
			if !applied {
				t.Fatal("DeferNotification reported no rows affected for an unfinished row")
			}

			entry, err := repo.GetNotificationByID(context.Background(), int(id))
			if err != nil {
				t.Fatalf("GetNotificationByID: %v", err)
			}
			if entry.Status != tt.status {
				t.Errorf("status = %q, want %q: a deferral must not change the status", entry.Status, tt.status)
			}
			if entry.Attempts != tt.attempts {
				t.Errorf("attempts = %d, want %d: a deferral must not spend an attempt", entry.Attempts, tt.attempts)
			}
			if entry.ErrorMessage.String != tt.errorMessage {
				t.Errorf("error_message = %q, want %q", entry.ErrorMessage.String, tt.errorMessage)
			}
			if entry.DeliveredAt.Valid {
				t.Errorf("delivered_at = %+v, want NULL", entry.DeliveredAt)
			}
			gotNext := scanNextAttemptAt(t, db, id)
			if !gotNext.Valid {
				t.Fatal("next_attempt_at is NULL, want the deferred time")
			}
			if !gotNext.Time.Equal(nextAttempt) {
				t.Errorf("next_attempt_at = %s, want %s", gotNext.Time, nextAttempt)
			}
		})
	}
}

func TestDeferNotificationRejectsTerminalRows(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for _, status := range []string{storage.StatusSent, storage.StatusFailed} {
		t.Run(status, func(t *testing.T) {
			id := insertScheduledRow(t, db, repo, status, base.Add(-time.Minute), 1, nil)
			applied, err := repo.DeferNotification(context.Background(), id, base.Add(time.Minute))
			if err != nil {
				t.Fatalf("DeferNotification: %v", err)
			}
			if applied {
				t.Fatalf("DeferNotification reported rows affected for a %s row", status)
			}

			entry, err := repo.GetNotificationByID(context.Background(), int(id))
			if err != nil {
				t.Fatalf("GetNotificationByID: %v", err)
			}
			if entry.NextAttemptAt.Valid {
				t.Errorf("next_attempt_at = %+v, want unchanged NULL on a terminal row", entry.NextAttemptAt)
			}
		})
	}
}

func timePtr(t time.Time) *time.Time {
	return &t
}
