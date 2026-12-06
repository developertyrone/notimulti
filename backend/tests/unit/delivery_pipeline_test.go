package unit

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/delivery"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/developertyrone/notimulti/tests/testhelpers"
)

func testDeliveryLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func waitForNotificationStatus(t *testing.T, repo *storage.Repository, id int64, want string) *storage.NotificationLogEntry {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for {
		entry, err := repo.GetNotificationByID(context.Background(), int(id))
		if err != nil {
			t.Fatalf("GetNotificationByID(%d): %v", id, err)
		}
		if entry == nil {
			t.Fatalf("notification %d disappeared", id)
		}
		if entry.Status == want {
			return entry
		}
		if time.Now().After(deadline) {
			t.Fatalf("notification %d status = %q after 5s, want %q", id, entry.Status, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func registerDeliveryProvider(t *testing.T, registry *providers.Registry, provider providers.Provider) {
	t.Helper()
	if err := registry.Register(provider); err != nil {
		t.Fatalf("register provider: %v", err)
	}
}

func TestPipelineRecordsSentOutcome(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	var sent []*providers.Notification
	var mu sync.Mutex
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, &testhelpers.MockProvider{
		IDFunc:   func() string { return "email-transition" },
		TypeFunc: func() string { return "email" },
		SendFunc: func(_ context.Context, notification *providers.Notification) error {
			mu.Lock()
			sent = append(sent, notification)
			mu.Unlock()
			return nil
		},
	})

	id := insertPendingForTransition(t, repo)

	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:  1,
		Capacity: 8,
		Logger:   testDeliveryLogger(),
	})
	pipeline.Start(context.Background())
	defer pipeline.Stop()

	if !pipeline.Enqueue(id) {
		t.Fatal("Enqueue rejected an id on an empty queue")
	}

	entry := waitForNotificationStatus(t, repo, id, storage.StatusSent)
	if entry.Attempts != 1 {
		t.Errorf("attempts = %d, want 1", entry.Attempts)
	}
	if !entry.DeliveredAt.Valid || entry.DeliveredAt.String == "" {
		t.Errorf("delivered_at = %+v, want a timestamp", entry.DeliveredAt)
	}
	if entry.NextAttemptAt.Valid {
		t.Errorf("next_attempt_at = %+v, want NULL after delivery", entry.NextAttemptAt)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 {
		t.Fatalf("provider Send calls = %d, want 1", len(sent))
	}
	if sent[0].ProviderID != "email-transition" {
		t.Errorf("provider_id sent = %q, want %q", sent[0].ProviderID, "email-transition")
	}
	if sent[0].Message != "transition me" {
		t.Errorf("message sent = %q, want %q", sent[0].Message, "transition me")
	}
}

func TestPipelineRecordsFailedOutcome(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, &testhelpers.MockProvider{
		IDFunc:   func() string { return "email-transition" },
		TypeFunc: func() string { return "email" },
		SendFunc: func(context.Context, *providers.Notification) error {
			return fmt.Errorf("%w: smtp auth rejected", providers.ErrNonRetryable)
		},
	})

	id := insertPendingForTransition(t, repo)

	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:  1,
		Capacity: 8,
		Logger:   testDeliveryLogger(),
	})
	pipeline.Start(context.Background())
	defer pipeline.Stop()

	if !pipeline.Enqueue(id) {
		t.Fatal("Enqueue rejected an id on an empty queue")
	}

	entry := waitForNotificationStatus(t, repo, id, storage.StatusFailed)
	if entry.Attempts != 1 {
		t.Errorf("attempts = %d, want 1", entry.Attempts)
	}
	if entry.ErrorMessage.String != "non-retryable error: smtp auth rejected" {
		t.Errorf("error_message = %q, want the non-retryable provider error", entry.ErrorMessage.String)
	}
	if entry.DeliveredAt.Valid {
		t.Errorf("delivered_at = %+v, want NULL on failure", entry.DeliveredAt)
	}
	if entry.NextAttemptAt.Valid {
		t.Errorf("next_attempt_at = %+v, want NULL on terminal failure", entry.NextAttemptAt)
	}
}

func TestPipelineFailsWhenProviderIsGone(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	registry := providers.NewRegistry()

	id := insertPendingForTransition(t, repo)

	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:  1,
		Capacity: 8,
		Logger:   testDeliveryLogger(),
	})
	pipeline.Start(context.Background())
	defer pipeline.Stop()

	if !pipeline.Enqueue(id) {
		t.Fatal("Enqueue rejected an id on an empty queue")
	}

	entry := waitForNotificationStatus(t, repo, id, storage.StatusFailed)
	if entry.Attempts != 0 {
		t.Errorf("attempts = %d, want 0: resolution failed before any send", entry.Attempts)
	}
	if entry.ErrorMessage.String == "" {
		t.Error("error_message is empty, want the provider resolution error")
	}
}

func TestPipelineFailsWithoutCountingAttemptWhenMetadataIsInvalid(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	var calls atomic.Int64
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, &testhelpers.MockProvider{
		IDFunc:   func() string { return "email-transition" },
		TypeFunc: func() string { return "email" },
		SendFunc: func(context.Context, *providers.Notification) error {
			calls.Add(1)
			return nil
		},
	})

	id := insertPendingForTransition(t, repo)
	if _, err := db.Exec(`UPDATE notification_logs SET metadata = '{not-json' WHERE id = ?`, id); err != nil {
		t.Fatalf("corrupt metadata: %v", err)
	}

	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:  1,
		Capacity: 8,
		Logger:   testDeliveryLogger(),
	})
	pipeline.Start(context.Background())
	defer pipeline.Stop()

	if !pipeline.Enqueue(id) {
		t.Fatal("Enqueue rejected the pending id")
	}

	entry := waitForNotificationStatus(t, repo, id, storage.StatusFailed)
	if entry.Attempts != 0 {
		t.Errorf("attempts = %d, want 0: metadata decoding failed before any send", entry.Attempts)
	}
	if !strings.Contains(entry.ErrorMessage.String, "decode notification metadata") {
		t.Errorf("error_message = %q, want the metadata decode error", entry.ErrorMessage.String)
	}
	if got := calls.Load(); got != 0 {
		t.Errorf("provider Send calls = %d, want 0", got)
	}
}

func TestPipelineFailsWithoutCountingAttemptWhenBudgetIsLowered(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)

	var calls atomic.Int64
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, &testhelpers.MockProvider{
		IDFunc:   func() string { return "retry-provider" },
		TypeFunc: func() string { return "email" },
		SendFunc: func(context.Context, *providers.Notification) error {
			calls.Add(1)
			return nil
		},
	})

	// A previous, higher budget left the row retrying at today's limit.
	id := insertScheduledRow(t, db, repo, storage.StatusRetrying, base.Add(-10*time.Minute),
		delivery.DefaultMaxAttempts, timePtr(base.Add(-time.Second)))

	pipeline := startRetryPipeline(t, repo, registry, clock, delivery.DefaultRetryPolicy())
	if !pipeline.Enqueue(id) {
		t.Fatal("Enqueue rejected the due retrying id")
	}

	entry := waitForNotificationStatus(t, repo, id, storage.StatusFailed)
	if entry.Attempts != delivery.DefaultMaxAttempts {
		t.Errorf("attempts = %d, want %d: the lowered-budget path made no send",
			entry.Attempts, delivery.DefaultMaxAttempts)
	}
	if !strings.Contains(entry.ErrorMessage.String, "retry budget exhausted") {
		t.Errorf("error_message = %q, want the budget-exhausted error", entry.ErrorMessage.String)
	}
	if got := calls.Load(); got != 0 {
		t.Errorf("provider Send calls = %d, want 0", got)
	}
}

func TestPipelineDoesNotSendTerminalRowsAgain(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	var calls int64
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, &testhelpers.MockProvider{
		IDFunc:   func() string { return "email-pipeline" },
		TypeFunc: func() string { return "email" },
		SendFunc: func(context.Context, *providers.Notification) error {
			atomic.AddInt64(&calls, 1)
			return nil
		},
	})

	terminalID := int64(insertLog(t, db, "email-pipeline", "email", storage.StatusSent, time.Now().Add(-time.Minute), false))
	liveID, err := repo.InsertPendingNotification(context.Background(), &providers.Notification{
		ProviderID: "email-pipeline",
		Recipient:  "user@example.com",
		Message:    "live",
		Priority:   providers.PriorityNormal,
		Timestamp:  time.Now(),
	}, "email")
	if err != nil {
		t.Fatalf("insert pending notification: %v", err)
	}

	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:  1,
		Capacity: 8,
		Logger:   testDeliveryLogger(),
	})
	pipeline.Start(context.Background())
	defer pipeline.Stop()

	// FIFO with one worker: once the live row is sent, the terminal row has
	// already been consumed.
	if !pipeline.Enqueue(terminalID) {
		t.Fatal("Enqueue rejected the terminal id")
	}
	if !pipeline.Enqueue(liveID) {
		t.Fatal("Enqueue rejected the live id")
	}

	waitForNotificationStatus(t, repo, liveID, storage.StatusSent)

	if got := atomic.LoadInt64(&calls); got != 1 {
		t.Fatalf("provider Send calls = %d, want 1 (terminal row must not be re-sent)", got)
	}
}

func goroutineCount() int {
	return runtime.NumGoroutine()
}

func waitForGoroutines(t *testing.T, baseline int, timeout time.Duration) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= baseline {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("goroutine leak: baseline = %d, current = %d", baseline, runtime.NumGoroutine())
}

func TestPipelineStopWaitsForWorkers(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	registry := providers.NewRegistry()
	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:  4,
		Capacity: 8,
		Logger:   testDeliveryLogger(),
	})

	baseline := goroutineCount()
	pipeline.Start(context.Background())
	pipeline.Stop()

	waitForGoroutines(t, baseline, 2*time.Second)
}
