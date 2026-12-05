package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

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

// notificationInsert describes one notification_logs row to write.
type notificationInsert struct {
	notification  *providers.Notification
	providerType  string
	status        string
	errorMessage  *string
	attempts      int
	deliveredAt   *time.Time
	isTest        bool
	nextAttemptAt *time.Time
}

// insert writes a single notification_logs row. The statement is autocommit,
// so a nil error means the row is durably stored before the function returns.
func (r *Repository) insert(ctx context.Context, in notificationInsert) (int64, error) {
	if in.notification == nil {
		return 0, fmt.Errorf("insert notification: notification is nil")
	}

	var metadataJSON string
	if in.notification.Metadata != nil {
		encoded, err := json.Marshal(in.notification.Metadata)
		if err != nil {
			return 0, fmt.Errorf("marshal notification metadata: %w", err)
		}
		metadataJSON = string(encoded)
	}

	var errorMessage interface{}
	if in.errorMessage != nil {
		errorMessage = *in.errorMessage
	}

	var deliveredAt interface{}
	if in.deliveredAt != nil {
		deliveredAt = *in.deliveredAt
	}

	var nextAttemptAt interface{}
	if in.nextAttemptAt != nil {
		nextAttemptAt = *in.nextAttemptAt
	}

	isTest := 0
	if in.isTest {
		isTest = 1
	}

	result, err := r.db.ExecContext(ctx, `INSERT INTO notification_logs (
			provider_id, provider_type, recipient, message, subject, metadata,
			priority, status, error_message, attempts, created_at, delivered_at,
			is_test, next_attempt_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.notification.ProviderID,
		in.providerType,
		in.notification.Recipient,
		in.notification.Message,
		in.notification.Subject,
		metadataJSON,
		in.notification.Priority,
		in.status,
		errorMessage,
		in.attempts,
		in.notification.Timestamp,
		deliveredAt,
		isTest,
		nextAttemptAt,
	)
	if err != nil {
		return 0, fmt.Errorf("insert notification: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("insert notification: last insert id: %w", err)
	}

	return id, nil
}

// InsertPendingNotification persists a newly accepted notification as pending
// and returns its row id. The insert is committed before the function returns,
// so callers may acknowledge the notification only after a nil error.
func (r *Repository) InsertPendingNotification(ctx context.Context, notification *providers.Notification, providerType string) (int64, error) {
	if notification == nil {
		return 0, fmt.Errorf("insert pending notification: notification is nil")
	}

	nextAttemptAt := notification.Timestamp
	return r.insert(ctx, notificationInsert{
		notification:  notification,
		providerType:  providerType,
		status:        StatusPending,
		attempts:      0,
		nextAttemptAt: &nextAttemptAt,
	})
}

// InsertTestNotification persists a provider test outcome synchronously with
// is_test set. Test entries are terminal on write: attempts is 1 and no retry
// is scheduled.
func (r *Repository) InsertTestNotification(ctx context.Context, notification *providers.Notification, providerType, status, errorMessage string, deliveredAt time.Time) (int64, error) {
	if notification == nil {
		return 0, fmt.Errorf("insert test notification: notification is nil")
	}

	in := notificationInsert{
		notification: notification,
		providerType: providerType,
		status:       status,
		errorMessage: &errorMessage,
		attempts:     1,
		isTest:       true,
	}
	if status == StatusSent && !deliveredAt.IsZero() {
		in.deliveredAt = &deliveredAt
	}

	return r.insert(ctx, in)
}

// MarkNotificationSent applies the compare-and-set transition to sent. It
// increments attempts and clears next_attempt_at. The boolean reports whether
// the row moved: false means the row was already terminal or missing, and the
// caller must treat the transition as lost rather than retry it blindly.
func (r *Repository) MarkNotificationSent(ctx context.Context, id int64, deliveredAt time.Time) (bool, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE notification_logs
		SET status = ?, delivered_at = ?, error_message = NULL,
			next_attempt_at = NULL, attempts = attempts + 1
		WHERE id = ? AND status IN (?, ?)`,
		StatusSent, deliveredAt, id, StatusPending, StatusRetrying)
	if err != nil {
		return false, fmt.Errorf("mark notification %d sent: %w", id, err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("mark notification %d sent: rows affected: %w", id, err)
	}
	return affected == 1, nil
}

// MarkNotificationFailed applies the compare-and-set transition to failed with
// the provider error and an incremented attempt count.
func (r *Repository) MarkNotificationFailed(ctx context.Context, id int64, errorMessage string) (bool, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE notification_logs
		SET status = ?, error_message = ?, next_attempt_at = NULL,
			attempts = attempts + 1
		WHERE id = ? AND status IN (?, ?)`,
		StatusFailed, errorMessage, id, StatusPending, StatusRetrying)
	if err != nil {
		return false, fmt.Errorf("mark notification %d failed: %w", id, err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("mark notification %d failed: rows affected: %w", id, err)
	}
	return affected == 1, nil
}

// MarkNotificationRetrying applies the compare-and-set transition to retrying
// with the next attempt time and the error that caused the retry. It increments
// attempts, so the count reflects every send made, and clears delivered_at.
// The boolean reports whether the row moved; false means the row was already
// terminal or missing.
func (r *Repository) MarkNotificationRetrying(ctx context.Context, id int64, nextAttemptAt time.Time, errorMessage string) (bool, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE notification_logs
		SET status = ?, error_message = ?, next_attempt_at = ?, delivered_at = NULL,
			attempts = attempts + 1
		WHERE id = ? AND status IN (?, ?)`,
		StatusRetrying, errorMessage, nextAttemptAt, id, StatusPending, StatusRetrying)
	if err != nil {
		return false, fmt.Errorf("mark notification %d retrying: %w", id, err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("mark notification %d retrying: rows affected: %w", id, err)
	}
	return affected == 1, nil
}

// DueNotificationIDs returns the ids of unfinished notifications whose next
// attempt time has arrived and whose age is within the maximum age window. A
// legacy pending row with no schedule is treated as due, so recovery cannot
// strand work created before next_attempt_at existed. Rows are returned in
// schedule order, oldest first, bounded by limit.
func (r *Repository) DueNotificationIDs(ctx context.Context, now, createdAfter time.Time, limit int) ([]int64, error) {
	if limit <= 0 {
		return nil, nil
	}

	rows, err := r.db.QueryContext(ctx, `SELECT id FROM notification_logs
		WHERE status IN (?, ?)
			AND (next_attempt_at IS NULL OR next_attempt_at <= ?)
			AND created_at >= ?
		ORDER BY next_attempt_at, id
		LIMIT ?`,
		StatusPending, StatusRetrying, now, createdAfter, limit)
	if err != nil {
		return nil, fmt.Errorf("select due notifications: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan due notification: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate due notifications: %w", err)
	}

	return ids, nil
}

// ExpireUnfinishedNotifications marks unfinished notifications older than the
// cutoff as failed with the given reason, instead of replaying stale work. It
// does not increment attempts: expiry is not a delivery attempt. The terminal
// rows it writes are excluded from later expiry runs.
func (r *Repository) ExpireUnfinishedNotifications(ctx context.Context, cutoff time.Time, reason string) (int64, error) {
	result, err := r.db.ExecContext(ctx, `UPDATE notification_logs
		SET status = ?, error_message = ?, next_attempt_at = NULL
		WHERE status IN (?, ?) AND created_at < ?`,
		StatusFailed, reason, StatusPending, StatusRetrying, cutoff)
	if err != nil {
		return 0, fmt.Errorf("expire unfinished notifications: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("expire unfinished notifications: rows affected: %w", err)
	}
	return affected, nil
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
