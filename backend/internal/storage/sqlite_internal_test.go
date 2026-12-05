package storage

import (
	"database/sql"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

// TestColumnExistsWrapsDriverError pins the error-wrapping contract of the
// schema inspector: a failure to read table_info must say which inspection
// failed instead of returning a bare driver error.
func TestColumnExistsWrapsDriverError(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close sqlite: %v", err)
	}

	_, err = columnExists(db, "notification_logs", "next_attempt_at")
	if err == nil {
		t.Fatal("columnExists with a closed database returned nil error")
	}
	if !strings.Contains(err.Error(), "inspect table_info") {
		t.Fatalf("columnExists error = %q, want it wrapped as an inspect table_info failure", err)
	}
}
