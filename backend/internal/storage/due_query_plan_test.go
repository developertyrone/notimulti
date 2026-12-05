package storage

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDueNotificationQueryUsesDueScanIndex explains the exact SQL that
// DueNotificationIDs executes. The scheduled due scan must be served by
// idx_status_next_attempt_at without a temporary B-tree sort; otherwise the
// scheduler scans history by status/created_at on every tick.
func TestDueNotificationQueryUsesDueScanIndex(t *testing.T) {
	db, err := InitDB(filepath.Join(t.TempDir(), "due-plan.db"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			t.Fatalf("close database: %v", closeErr)
		}
	}()

	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	createdAfter := now.Add(-time.Hour)

	for _, status := range []string{StatusPending, StatusRetrying} {
		plan := explainQueryPlan(t, db.GetConn(), dueScheduledQuery,
			status, now, createdAfter, 1024)
		if !strings.Contains(plan, "idx_status_next_attempt_at") {
			t.Fatalf("due-scan query for status %q does not use idx_status_next_attempt_at:\n%s", status, plan)
		}
		if strings.Contains(plan, "TEMP B-TREE") {
			t.Fatalf("due-scan query for status %q needs a temporary sort:\n%s", status, plan)
		}
	}

	// The legacy NULL-schedule branch is separate; it must still be index-backed
	// rather than a full table scan.
	legacyPlan := explainQueryPlan(t, db.GetConn(), dueLegacyQuery,
		StatusPending, StatusRetrying, createdAfter, 1024)
	if strings.Contains(legacyPlan, "SCAN notification_logs") {
		t.Fatalf("legacy due-scan query performs a full table scan:\n%s", legacyPlan)
	}
}

func explainQueryPlan(t *testing.T, conn *sql.DB, query string, args ...interface{}) string {
	t.Helper()

	rows, err := conn.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("explain query plan: %v", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			t.Fatalf("close query plan rows: %v", closeErr)
		}
	}()

	var plan strings.Builder
	for rows.Next() {
		var id, parent, notUsed int
		var detail string
		if err := rows.Scan(&id, &parent, &notUsed, &detail); err != nil {
			t.Fatalf("scan query plan: %v", err)
		}
		plan.WriteString(detail)
		plan.WriteString("\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate query plan: %v", err)
	}
	return plan.String()
}
