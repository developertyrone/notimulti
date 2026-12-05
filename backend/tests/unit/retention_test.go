package unit

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/storage"
)

func TestRepositoryCleanupOldLogs(t *testing.T) {
	tests := []struct {
		name          string
		retentionDays int
		wantDeleted   int64
		wantOldGone   bool
	}{
		{
			name:          "deletes only rows older than cutoff",
			retentionDays: 90,
			wantDeleted:   2,
			wantOldGone:   true,
		},
		{
			name:          "zero retention disables cleanup",
			retentionDays: 0,
			wantDeleted:   0,
			wantOldGone:   false,
		},
		{
			name:          "negative retention disables cleanup",
			retentionDays: -7,
			wantDeleted:   0,
			wantOldGone:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, db := setupTestRepository(t)
			defer closeSQLDB(t, db)

			now := time.Now()
			oldIDs := []int{
				insertLog(t, db, "email-old", "email", storage.StatusSent, now.Add(-120*24*time.Hour), false),
				insertLog(t, db, "email-old", "email", storage.StatusFailed, now.Add(-100*24*time.Hour), false),
			}
			newIDs := []int{
				insertLog(t, db, "email-new", "email", storage.StatusSent, now.Add(-10*24*time.Hour), false),
				insertLog(t, db, "email-new", "email", storage.StatusPending, now.Add(-time.Hour), false),
			}

			deleted, err := repo.CleanupOldLogs(context.Background(), tt.retentionDays)
			if err != nil {
				t.Fatalf("CleanupOldLogs returned error: %v", err)
			}
			if deleted != tt.wantDeleted {
				t.Fatalf("deleted = %d, want %d", deleted, tt.wantDeleted)
			}

			for _, id := range oldIDs {
				entry, err := repo.GetNotificationByID(context.Background(), id)
				if err != nil {
					t.Fatalf("GetNotificationByID(%d) failed: %v", id, err)
				}
				if gone := entry == nil; gone != tt.wantOldGone {
					t.Fatalf("old row %d gone = %v, want %v", id, gone, tt.wantOldGone)
				}
			}
			for _, id := range newIDs {
				entry, err := repo.GetNotificationByID(context.Background(), id)
				if err != nil {
					t.Fatalf("GetNotificationByID(%d) failed: %v", id, err)
				}
				if entry == nil {
					t.Fatalf("new row %d was deleted", id)
				}
			}
		})
	}
}

func TestRepositoryCleanupOldLogsLargeBacklog(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	const (
		oldRows = 12000 // exceeds the 5000-row delete batch
		newRows = 50
	)

	seedLogsBulk(t, db, oldRows, time.Now().Add(-120*24*time.Hour))
	seedLogsBulk(t, db, newRows, time.Now().Add(-24*time.Hour))

	deleted, err := repo.CleanupOldLogs(context.Background(), 90)
	if err != nil {
		t.Fatalf("CleanupOldLogs returned error: %v", err)
	}
	if deleted != oldRows {
		t.Fatalf("deleted = %d, want %d", deleted, oldRows)
	}

	var remaining int
	if err := db.QueryRow("SELECT COUNT(*) FROM notification_logs").Scan(&remaining); err != nil {
		t.Fatalf("failed to count remaining rows: %v", err)
	}
	if remaining != newRows {
		t.Fatalf("remaining rows = %d, want %d (only the newer rows should survive)", remaining, newRows)
	}
}

func TestRepositoryCleanupOldLogsHonoursCancelledContext(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	insertLog(t, db, "email-old", "email", storage.StatusSent, time.Now().Add(-120*24*time.Hour), false)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := repo.CleanupOldLogs(ctx, 90); err == nil {
		t.Fatal("CleanupOldLogs with a cancelled context returned nil error")
	}

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM notification_logs").Scan(&count); err != nil {
		t.Fatalf("failed to count rows: %v", err)
	}
	if count != 1 {
		t.Fatalf("rows = %d, want 1 (cancelled cleanup must not delete)", count)
	}
}

func seedLogsBulk(t *testing.T, db *sql.DB, count int, created time.Time) {
	t.Helper()

	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("failed to begin seed transaction: %v", err)
	}

	stmt, err := tx.Prepare(`INSERT INTO notification_logs (
        provider_id, provider_type, recipient, message, subject, metadata,
        priority, status, error_message, attempts, created_at, delivered_at, is_test
    ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("failed to prepare seed statement: %v", err)
	}

	createdValue := created.Format("2006-01-02 15:04:05")
	for i := 0; i < count; i++ {
		if _, err := stmt.Exec(
			"bulk", "email", "recipient@example.com", "hello", nil, "{}",
			"normal", storage.StatusSent, "", 1, createdValue, createdValue, 0,
		); err != nil {
			_ = stmt.Close()
			_ = tx.Rollback()
			t.Fatalf("failed to seed row %d: %v", i, err)
		}
	}

	if err := stmt.Close(); err != nil {
		_ = tx.Rollback()
		t.Fatalf("failed to close seed statement: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("failed to commit seed transaction: %v", err)
	}
}
