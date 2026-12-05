package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/developertyrone/notimulti/internal/providers"
)

// cleanupBatchSize bounds how many rows a single retention delete statement
// removes, keeping write locks short on the single-connection SQLite pool.
const cleanupBatchSize = 5000

// Repository handles database queries for notification history
type Repository struct {
	db *sql.DB
}

// NewRepository creates a new repository instance
func NewRepository(db *sql.DB) *Repository {
	return &Repository{
		db: db,
	}
}

// Ping checks database connectivity using a simple SELECT 1 query
func (r *Repository) Ping() error {
	_, err := r.db.Exec("SELECT 1")
	return err
}

// HistoryFilters represents query filters for notification history
type HistoryFilters struct {
	ProviderID   string
	ProviderType string
	Status       string
	DateFrom     string
	DateTo       string
	IncludeTests bool
	Cursor       int
	PageSize     int
	SortOrder    string
}

// NotificationLogEntry represents a notification log record from the database
type NotificationLogEntry struct {
	ID            int        `json:"id"`
	ProviderID    string     `json:"provider_id"`
	ProviderType  string     `json:"provider_type"`
	Recipient     string     `json:"recipient"`
	Message       string     `json:"message"`
	Subject       NullString `json:"subject"`
	Metadata      NullString `json:"metadata"`
	Priority      string     `json:"priority"`
	Status        string     `json:"status"`
	ErrorMessage  NullString `json:"error_message"`
	Attempts      int        `json:"attempts"`
	CreatedAt     string     `json:"created_at"`
	DeliveredAt   NullString `json:"delivered_at"`
	IsTest        bool       `json:"is_test"`
	NextAttemptAt NullString `json:"next_attempt_at"`
}

// notificationLogColumns is the explicit column list used by every read.
// SELECT * must not be used: the table gains columns over time and implicit
// column order would break existing callers.
const notificationLogColumns = `id, provider_id, provider_type, recipient, message,
	subject, metadata, priority, status, error_message, attempts, created_at,
	delivered_at, is_test, next_attempt_at`

// InsertPendingNotification persists a newly accepted notification as pending
// and returns its row id. The insert is committed before the function returns,
// so callers may acknowledge the notification only after a nil error.
func (r *Repository) InsertPendingNotification(ctx context.Context, notification *providers.Notification, providerType string) (int64, error) {
	if notification == nil {
		return 0, fmt.Errorf("insert pending notification: notification is nil")
	}

	var metadataJSON string
	if notification.Metadata != nil {
		encoded, err := json.Marshal(notification.Metadata)
		if err != nil {
			return 0, fmt.Errorf("marshal notification metadata: %w", err)
		}
		metadataJSON = string(encoded)
	}

	result, err := r.db.ExecContext(ctx, `INSERT INTO notification_logs (
			provider_id, provider_type, recipient, message, subject, metadata,
			priority, status, error_message, attempts, created_at, delivered_at,
			is_test, next_attempt_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		notification.ProviderID,
		providerType,
		notification.Recipient,
		notification.Message,
		notification.Subject,
		metadataJSON,
		notification.Priority,
		StatusPending,
		nil,
		0,
		notification.Timestamp,
		nil,
		0,
		notification.Timestamp,
	)
	if err != nil {
		return 0, fmt.Errorf("insert pending notification: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("insert pending notification: last insert id: %w", err)
	}

	return id, nil
}

// buildHistoryQuery constructs the SQL query with filters
func (r *Repository) buildHistoryQuery(filters HistoryFilters) (string, []interface{}) {
	query := `SELECT ` + notificationLogColumns + ` FROM notification_logs WHERE 1=1`
	args := []interface{}{}

	if filters.ProviderID != "" {
		query += " AND provider_id = ?"
		args = append(args, filters.ProviderID)
	}
	if filters.ProviderType != "" {
		query += " AND provider_type = ?"
		args = append(args, filters.ProviderType)
	}
	if filters.Status != "" {
		query += " AND status = ?"
		args = append(args, filters.Status)
	}
	if filters.DateFrom != "" {
		query += " AND created_at >= ?"
		args = append(args, filters.DateFrom)
	}
	if filters.DateTo != "" {
		query += " AND created_at <= ?"
		args = append(args, filters.DateTo)
	}
	if !filters.IncludeTests {
		query += " AND is_test = 0"
	}
	if filters.Cursor > 0 {
		query += " AND id < ?"
		args = append(args, filters.Cursor)
	}

	// Sort by created_at and id for cursor pagination
	query += " ORDER BY created_at " + filters.SortOrder + ", id " + filters.SortOrder
	query += " LIMIT ?"
	args = append(args, filters.PageSize+1) // Fetch one extra to determine "has more"

	return query, args
}

// GetNotificationHistory retrieves notification history with filters and pagination
func (r *Repository) GetNotificationHistory(filters HistoryFilters) ([]NotificationLogEntry, *int, error) {
	query, args := r.buildHistoryQuery(filters)

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		_ = rows.Close()
	}()

	var entries []NotificationLogEntry
	for rows.Next() {
		var entry NotificationLogEntry
		var isTestInt int
		err := rows.Scan(
			&entry.ID,
			&entry.ProviderID,
			&entry.ProviderType,
			&entry.Recipient,
			&entry.Message,
			&entry.Subject,
			&entry.Metadata,
			&entry.Priority,
			&entry.Status,
			&entry.ErrorMessage,
			&entry.Attempts,
			&entry.CreatedAt,
			&entry.DeliveredAt,
			&isTestInt,
			&entry.NextAttemptAt,
		)
		if err != nil {
			return nil, nil, err
		}
		entry.IsTest = isTestInt != 0
		entries = append(entries, entry)
	}

	if err = rows.Err(); err != nil {
		return nil, nil, err
	}

	// Determine if there are more results
	var nextCursor *int
	if len(entries) > filters.PageSize {
		// Remove the extra entry
		entries = entries[:filters.PageSize]
		lastID := entries[len(entries)-1].ID
		nextCursor = &lastID
	}

	return entries, nextCursor, nil
}

// GetNotificationByID retrieves a specific notification by ID
func (r *Repository) GetNotificationByID(id int) (*NotificationLogEntry, error) {
	query := `SELECT ` + notificationLogColumns + ` FROM notification_logs WHERE id = ?`

	var entry NotificationLogEntry
	var isTestInt int
	err := r.db.QueryRow(query, id).Scan(
		&entry.ID,
		&entry.ProviderID,
		&entry.ProviderType,
		&entry.Recipient,
		&entry.Message,
		&entry.Subject,
		&entry.Metadata,
		&entry.Priority,
		&entry.Status,
		&entry.ErrorMessage,
		&entry.Attempts,
		&entry.CreatedAt,
		&entry.DeliveredAt,
		&isTestInt,
		&entry.NextAttemptAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	entry.IsTest = isTestInt != 0
	return &entry, nil
}

// CleanupOldLogs removes notifications older than the retention period in
// bounded batches. It returns the number of rows deleted. A non-positive
// retention period disables cleanup and is a no-op.
func (r *Repository) CleanupOldLogs(ctx context.Context, retentionDays int) (int64, error) {
	if retentionDays <= 0 {
		return 0, nil
	}

	const query = `DELETE FROM notification_logs WHERE id IN (
		SELECT id FROM notification_logs
		WHERE created_at < datetime('now', '-' || ? || ' days')
		LIMIT ?
	)`

	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, fmt.Errorf("cleanup old logs: %w", err)
		}

		result, err := r.db.ExecContext(ctx, query, retentionDays, cleanupBatchSize)
		if err != nil {
			return total, fmt.Errorf("cleanup old logs: %w", err)
		}

		deleted, err := result.RowsAffected()
		if err != nil {
			return total, fmt.Errorf("cleanup old logs: rows affected: %w", err)
		}
		total += deleted

		if deleted < cleanupBatchSize {
			return total, nil
		}
	}
}
