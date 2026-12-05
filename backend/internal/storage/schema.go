package storage

// TableSchema creates the notification_logs table. It is applied before
// Indexes so that an existing table can be migrated (ALTER TABLE) before any
// index references a newly added column; CREATE TABLE IF NOT EXISTS alone
// cannot add columns to a table that already exists.
const TableSchema = `
CREATE TABLE IF NOT EXISTS notification_logs (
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
    is_test INTEGER NOT NULL DEFAULT 0,
    next_attempt_at DATETIME
);
`

// Indexes contains the current indexes. Every statement is idempotent so the
// set can be re-applied on every startup after column migrations have run.
const Indexes = `
-- Composite indexes for common query patterns (Phase 2 optimization)
CREATE INDEX IF NOT EXISTS idx_provider_created
    ON notification_logs(provider_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_status_created
    ON notification_logs(status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_type_created
    ON notification_logs(provider_type, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_created_id
    ON notification_logs(created_at DESC, id DESC);

-- Due-scan index for the durable queue scheduler (status, next_attempt_at).
CREATE INDEX IF NOT EXISTS idx_status_next_attempt_at
    ON notification_logs(status, next_attempt_at);
`

// Schema is the complete current schema, useful for tests and fresh databases.
// InitDB applies TableSchema, then migrations, then Indexes instead.
const Schema = TableSchema + Indexes

// Status constants for notification logs
const (
	StatusPending  = "pending"
	StatusSent     = "sent"
	StatusFailed   = "failed"
	StatusRetrying = "retrying"
)
