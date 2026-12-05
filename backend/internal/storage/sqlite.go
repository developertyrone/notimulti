package storage

import (
	"database/sql"
	"fmt"

	_ "github.com/mattn/go-sqlite3"
)

// DB wraps the database connection
type DB struct {
	conn *sql.DB
}

// InitDB initializes the SQLite database with the schema
func InitDB(dbPath string) (*DB, error) {
	// Open SQLite connection
	conn, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// Set connection pool to 1 for SQLite
	conn.SetMaxOpenConns(1)

	// Enable WAL mode for better concurrency
	if _, err := conn.Exec("PRAGMA journal_mode=WAL"); err != nil {
		if closeErr := conn.Close(); closeErr != nil {
			fmt.Printf("warning: failed to close database after WAL mode error: %v\n", closeErr)
		}
		return nil, fmt.Errorf("failed to set WAL mode: %w", err)
	}

	// Set synchronous mode to NORMAL for balanced durability vs performance
	if _, err := conn.Exec("PRAGMA synchronous=NORMAL"); err != nil {
		if closeErr := conn.Close(); closeErr != nil {
			fmt.Printf("warning: failed to close database after synchronous mode error: %v\n", closeErr)
		}
		return nil, fmt.Errorf("failed to set synchronous mode: %w", err)
	}

	// Set busy timeout to 5000ms
	if _, err := conn.Exec("PRAGMA busy_timeout=5000"); err != nil {
		if closeErr := conn.Close(); closeErr != nil {
			fmt.Printf("warning: failed to close database after busy_timeout error: %v\n", closeErr)
		}
		return nil, fmt.Errorf("failed to set busy_timeout: %w", err)
	}

	// Enable foreign keys
	if _, err := conn.Exec("PRAGMA foreign_keys=ON"); err != nil {
		if closeErr := conn.Close(); closeErr != nil {
			fmt.Printf("warning: failed to close database after foreign key error: %v\n", closeErr)
		}
		return nil, fmt.Errorf("failed to enable foreign keys: %w", err)
	}

	// Create the base table first. On an existing database this is a no-op;
	// the migration below then adds columns that CREATE TABLE IF NOT EXISTS
	// cannot introduce.
	if _, err := conn.Exec(TableSchema); err != nil {
		if closeErr := conn.Close(); closeErr != nil {
			fmt.Printf("warning: failed to close database after schema creation error: %v\n", closeErr)
		}
		return nil, fmt.Errorf("failed to create schema: %w", err)
	}

	// Apply idempotent migrations before creating indexes that reference the
	// migrated columns.
	if err := migrate(conn); err != nil {
		if closeErr := conn.Close(); closeErr != nil {
			fmt.Printf("warning: failed to close database after migration error: %v\n", closeErr)
		}
		return nil, fmt.Errorf("failed to migrate schema: %w", err)
	}

	return &DB{conn: conn}, nil
}

// migrate brings an existing notification_logs table up to the current schema.
// It is safe to run on every startup: the column is added only when absent and
// every index is created with IF NOT EXISTS. No table rewrite or data
// deletion is performed.
func migrate(conn *sql.DB) error {
	hasNextAttemptAt, err := columnExists(conn, "notification_logs", "next_attempt_at")
	if err != nil {
		return fmt.Errorf("inspect notification_logs schema: %w", err)
	}
	if !hasNextAttemptAt {
		if _, err := conn.Exec("ALTER TABLE notification_logs ADD COLUMN next_attempt_at DATETIME"); err != nil {
			return fmt.Errorf("add next_attempt_at column: %w", err)
		}
	}

	if _, err := conn.Exec(Indexes); err != nil {
		return fmt.Errorf("create indexes: %w", err)
	}

	return nil
}

// columnExists reports whether table has a column with the given name. Both
// arguments are compile-time constants at every call site; PRAGMA does not
// support bind parameters for identifiers.
func columnExists(conn *sql.DB, table, column string) (bool, error) {
	rows, err := conn.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false, fmt.Errorf("inspect table_info: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, defaultValue, primaryKey sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return false, fmt.Errorf("scan table_info: %w", err)
		}
		if name == column {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("iterate table_info: %w", err)
	}

	return false, nil
}

// Close closes the database connection
func (db *DB) Close() error {
	if db.conn != nil {
		return db.conn.Close()
	}
	return nil
}

// GetConn returns the underlying database connection
func (db *DB) GetConn() *sql.DB {
	return db.conn
}

// Ping verifies the database connection is alive
func (db *DB) Ping() error {
	return db.conn.Ping()
}
