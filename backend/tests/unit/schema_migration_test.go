package unit

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/storage"
	_ "github.com/mattn/go-sqlite3"
)

// legacyNotificationLogsSchema mirrors the notification_logs table before
// ticket #39. It is deliberately frozen here so the migration is exercised
// against a database created by an older binary, not against storage.Schema.
const legacyNotificationLogsSchema = `
CREATE TABLE notification_logs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    provider_id TEXT NOT NULL,
    provider_type TEXT NOT NULL,
    recipient TEXT NOT NULL,
    message TEXT NOT NULL,
    subject TEXT,
    metadata TEXT,
    priority TEXT DEFAULT 'normal',
    status TEXT NOT NULL,
    error_message TEXT,
    attempts INTEGER DEFAULT 0,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    delivered_at DATETIME,
    is_test INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_provider_created ON notification_logs(provider_id, created_at DESC);
CREATE INDEX idx_status_created ON notification_logs(status, created_at DESC);
CREATE INDEX idx_type_created ON notification_logs(provider_type, created_at DESC);
CREATE INDEX idx_created_id ON notification_logs(created_at DESC, id DESC);
`

func TestInitDBMigratesNotificationLogsSchema(t *testing.T) {
	tests := []struct {
		name   string
		legacy bool
	}{
		{name: "fresh database", legacy: false},
		{name: "existing database with history", legacy: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "notimulti.db")

			if tt.legacy {
				seedLegacyDatabase(t, dbPath)
			}

			db, err := storage.InitDB(dbPath)
			if err != nil {
				t.Fatalf("first InitDB failed: %v", err)
			}
			conn := db.GetConn()

			assertNextAttemptAtColumn(t, conn)
			assertDueScanIndex(t, conn)

			var count int
			if err := conn.QueryRow("SELECT COUNT(*) FROM notification_logs").Scan(&count); err != nil {
				t.Fatalf("count rows: %v", err)
			}
			wantRows := 0
			if tt.legacy {
				wantRows = 2
				assertLegacyRowsIntact(t, conn)
			}
			if count != wantRows {
				t.Fatalf("rows after migration = %d, want %d", count, wantRows)
			}

			if err := db.Close(); err != nil {
				t.Fatalf("close first database: %v", err)
			}

			// Applying the migration a second time must be a no-op.
			db2, err := storage.InitDB(dbPath)
			if err != nil {
				t.Fatalf("second InitDB failed: %v", err)
			}
			defer func() {
				if closeErr := db2.Close(); closeErr != nil {
					t.Fatalf("close second database: %v", closeErr)
				}
			}()

			conn2 := db2.GetConn()
			assertNextAttemptAtColumn(t, conn2)
			assertDueScanIndex(t, conn2)

			if err := conn2.QueryRow("SELECT COUNT(*) FROM notification_logs").Scan(&count); err != nil {
				t.Fatalf("count rows after second migration: %v", err)
			}
			if count != wantRows {
				t.Fatalf("rows after second migration = %d, want %d", count, wantRows)
			}
			if tt.legacy {
				assertLegacyRowsIntact(t, conn2)
			}
		})
	}
}

func TestDueScanIndexIsUsedByRecoveryQuery(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "notimulti.db")
	db, err := storage.InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			t.Fatalf("close database: %v", closeErr)
		}
	}()

	const query = `
		SELECT id FROM notification_logs
		WHERE status IN ('pending', 'retrying') AND next_attempt_at <= ?
		ORDER BY next_attempt_at
		LIMIT 100`

	rows, err := db.GetConn().Query("EXPLAIN QUERY PLAN "+query, time.Now())
	if err != nil {
		t.Fatalf("explain due-scan query: %v", err)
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

	if !strings.Contains(plan.String(), "idx_status_next_attempt_at") {
		t.Fatalf("due-scan query does not use idx_status_next_attempt_at:\n%s", plan.String())
	}
}

// seedLegacyDatabase creates a database using the pre-ticket schema and inserts
// two history rows, as the deployed PVC would contain.
func seedLegacyDatabase(t *testing.T, dbPath string) {
	t.Helper()

	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("open legacy database: %v", err)
	}
	if _, err := db.Exec(legacyNotificationLogsSchema); err != nil {
		if closeErr := db.Close(); closeErr != nil {
			t.Fatalf("close legacy database after schema error: %v", closeErr)
		}
		t.Fatalf("create legacy schema: %v", err)
	}

	rows := []struct {
		providerID   string
		providerType string
		status       string
		attempts     int
	}{
		{providerID: "telegram-legacy", providerType: "telegram", status: "sent", attempts: 1},
		{providerID: "email-legacy", providerType: "email", status: "failed", attempts: 3},
	}
	for _, row := range rows {
		if _, err := db.Exec(`INSERT INTO notification_logs (
				provider_id, provider_type, recipient, message, subject, metadata,
				priority, status, error_message, attempts, created_at, delivered_at, is_test
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			row.providerID, row.providerType, "recipient@example.com", "legacy message",
			"legacy subject", "{}", "normal", row.status, "", row.attempts,
			"2026-12-01 10:00:00", nil, 0,
		); err != nil {
			if closeErr := db.Close(); closeErr != nil {
				t.Fatalf("close legacy database after insert error: %v", closeErr)
			}
			t.Fatalf("seed legacy row %s: %v", row.providerID, err)
		}
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close legacy database: %v", err)
	}
}

func assertLegacyRowsIntact(t *testing.T, conn *sql.DB) {
	t.Helper()

	checks := []struct {
		providerID string
		status     string
		attempts   int
	}{
		{providerID: "telegram-legacy", status: "sent", attempts: 1},
		{providerID: "email-legacy", status: "failed", attempts: 3},
	}
	for _, check := range checks {
		var status, message string
		var attempts int
		err := conn.QueryRow(
			"SELECT status, message, attempts FROM notification_logs WHERE provider_id = ?",
			check.providerID,
		).Scan(&status, &message, &attempts)
		if err != nil {
			t.Fatalf("query legacy row %s: %v", check.providerID, err)
		}
		if status != check.status || attempts != check.attempts || message != "legacy message" {
			t.Fatalf("legacy row %s changed: status=%q attempts=%d message=%q",
				check.providerID, status, attempts, message)
		}
	}
}

func assertNextAttemptAtColumn(t *testing.T, conn *sql.DB) {
	t.Helper()

	rows, err := conn.Query("PRAGMA table_info(notification_logs)")
	if err != nil {
		t.Fatalf("read table info: %v", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			t.Fatalf("close table info rows: %v", closeErr)
		}
	}()

	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, defaultValue, primaryKey sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatalf("scan table info: %v", err)
		}
		if name == "next_attempt_at" {
			return
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate table info: %v", err)
	}
	t.Fatal("notification_logs is missing next_attempt_at")
}

func assertDueScanIndex(t *testing.T, conn *sql.DB) {
	t.Helper()

	var name string
	err := conn.QueryRow(
		"SELECT name FROM sqlite_master WHERE type = 'index' AND name = 'idx_status_next_attempt_at'",
	).Scan(&name)
	if err != nil {
		t.Fatalf("due-scan index not found: %v", err)
	}

	rows, err := conn.Query("PRAGMA index_info(idx_status_next_attempt_at)")
	if err != nil {
		t.Fatalf("read due-scan index columns: %v", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			t.Fatalf("close index info rows: %v", closeErr)
		}
	}()

	var columns []string
	for rows.Next() {
		var seqNo, cid int
		var columnName string
		if err := rows.Scan(&seqNo, &cid, &columnName); err != nil {
			t.Fatalf("scan index info: %v", err)
		}
		columns = append(columns, columnName)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate index info: %v", err)
	}

	want := []string{"status", "next_attempt_at"}
	if len(columns) != len(want) || columns[0] != want[0] || columns[1] != want[1] {
		t.Fatalf("due-scan index columns = %v, want %v", columns, want)
	}
}
