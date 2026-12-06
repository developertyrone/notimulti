package unit

import (
	"context"
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/delivery"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/developertyrone/notimulti/tests/testhelpers"
)

func TestPipelineShutdownDrainsQueuedAndInFlightWork(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)

	started := make(chan struct{}, 8)
	release := make(chan struct{})
	provider := &testhelpers.MockProvider{
		IDFunc:   func() string { return "retry-provider" },
		TypeFunc: func() string { return "email" },
		SendFunc: func(ctx context.Context, _ *providers.Notification) error {
			started <- struct{}{}
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, provider)

	ids := []int64{
		insertPendingAt(t, repo, base),
		insertPendingAt(t, repo, base),
		insertPendingAt(t, repo, base),
	}

	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:           1,
		Capacity:          8,
		Logger:            testDeliveryLogger(),
		Clock:             clock,
		Retry:             delivery.DefaultRetryPolicy(),
		SchedulerInterval: time.Hour,
	})
	pipeline.Start(context.Background())

	for _, id := range ids {
		if !pipeline.Enqueue(id) {
			t.Fatalf("Enqueue(%d) rejected while the pipeline was accepting", id)
		}
	}

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("worker never started the first delivery")
	}

	shutdownErr := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdownErr <- pipeline.Shutdown(ctx)
	}()

	close(release)

	select {
	case err := <-shutdownErr:
		if err != nil {
			t.Fatalf("Shutdown drained with error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Shutdown did not return after the provider was released")
	}

	// Shutdown returns only after the workers have finished, so every queued
	// row must already be terminal with no further waiting.
	for _, id := range ids {
		entry, err := repo.GetNotificationByID(context.Background(), int(id))
		if err != nil {
			t.Fatalf("GetNotificationByID(%d): %v", id, err)
		}
		if entry.Status != storage.StatusSent || entry.Attempts != 1 {
			t.Errorf("row %d after drain = %q/attempts %d, want sent/1", id, entry.Status, entry.Attempts)
		}
	}

	// Intake is closed and repeated shutdowns are safe.
	if pipeline.Enqueue(ids[0]) {
		t.Fatal("Enqueue accepted an id after Shutdown")
	}
	pipeline.Stop()
	pipeline.Stop()

	t.Logf("drain evidence: queued=3 delivered=3 shutdown_error=nil enqueue_after_shutdown=false repeated_shutdown=ok")
}

func TestPipelinePersistsSentWhenDrainCancelsAfterSuccessfulSend(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)

	started := make(chan struct{}, 1)
	provider := &testhelpers.MockProvider{
		IDFunc:   func() string { return "retry-provider" },
		TypeFunc: func() string { return "email" },
		SendFunc: func(ctx context.Context, _ *providers.Notification) error {
			started <- struct{}{}
			// The provider completes successfully at the exact moment the drain
			// deadline cancels the worker context.
			<-ctx.Done()
			return nil
		},
	}
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, provider)

	id := insertPendingAt(t, repo, base)

	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:           1,
		Capacity:          8,
		Logger:            testDeliveryLogger(),
		Clock:             clock,
		Retry:             delivery.DefaultRetryPolicy(),
		SchedulerInterval: time.Hour,
	})
	pipeline.Start(context.Background())

	if !pipeline.Enqueue(id) {
		t.Fatal("Enqueue rejected the pending id")
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("worker never started the delivery")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	err := pipeline.Shutdown(ctx)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown error = %v, want the drain deadline", err)
	}

	// The send succeeded, so the outcome must be persisted even though our own
	// context was cancelled. Leaving it pending would re-send on the next boot.
	entry, err := repo.GetNotificationByID(context.Background(), int(id))
	if err != nil {
		t.Fatalf("GetNotificationByID: %v", err)
	}
	if entry.Status != storage.StatusSent || entry.Attempts != 1 {
		t.Fatalf("row after a successful send interrupted by shutdown = %q/attempts %d, want sent/1",
			entry.Status, entry.Attempts)
	}
	if !entry.DeliveredAt.Valid {
		t.Error("delivered_at is NULL for a sent row")
	}

	// A fresh boot must not deliver the notification a second time.
	success, successCalls, _ := scriptedProvider("retry-provider")
	freshRegistry := providers.NewRegistry()
	registerDeliveryProvider(t, freshRegistry, success)

	resumed := delivery.NewPipeline(freshRegistry, repo, delivery.Options{
		Workers:           1,
		Capacity:          8,
		Logger:            testDeliveryLogger(),
		Clock:             clock,
		Retry:             delivery.DefaultRetryPolicy(),
		SchedulerInterval: time.Hour,
	})
	resumed.Start(context.Background())
	defer resumed.Stop()

	stats, err := resumed.Recover(context.Background())
	if err != nil {
		t.Fatalf("Recover after restart: %v", err)
	}
	if stats.Recovered != 0 || stats.Expired != 0 {
		t.Fatalf("recovery after restart = %+v, want no work", stats)
	}
	if got := successCalls.Load(); got != 0 {
		t.Fatalf("provider Send calls after restart = %d, want 0 (no duplicate delivery)", got)
	}
}

func TestPipelineShutdownTimeoutLeavesRemainingWorkResumable(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)

	baseline := goroutineCount()

	started := make(chan struct{}, 1)
	var blockedCalls atomic.Int32
	blocker := &testhelpers.MockProvider{
		IDFunc:   func() string { return "retry-provider" },
		TypeFunc: func() string { return "email" },
		SendFunc: func(ctx context.Context, _ *providers.Notification) error {
			blockedCalls.Add(1)
			started <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		},
	}
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, blocker)

	inFlight := insertPendingAt(t, repo, base)
	queued := insertPendingAt(t, repo, base)

	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:           1,
		Capacity:          8,
		Logger:            testDeliveryLogger(),
		Clock:             clock,
		Retry:             delivery.DefaultRetryPolicy(),
		SchedulerInterval: time.Hour,
	})
	pipeline.Start(context.Background())

	if !pipeline.Enqueue(inFlight) {
		t.Fatal("Enqueue rejected the first id")
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("worker never started the first delivery")
	}
	if !pipeline.Enqueue(queued) {
		t.Fatal("Enqueue rejected the buffered id")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	err := pipeline.Shutdown(ctx)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown error = %v, want the drain deadline", err)
	}
	if got := blockedCalls.Load(); got != 1 {
		t.Fatalf("blocked provider calls = %d, want 1 (the buffered row must not start after the deadline)", got)
	}

	// Neither row may be recorded as failed: our own shutdown is not a provider
	// failure, and both must remain resumable.
	for _, id := range []int64{inFlight, queued} {
		entry, err := repo.GetNotificationByID(context.Background(), int(id))
		if err != nil {
			t.Fatalf("GetNotificationByID(%d): %v", id, err)
		}
		if entry.Status != storage.StatusPending {
			t.Errorf("row %d after forced shutdown = %q, want pending", id, entry.Status)
		}
		if entry.Attempts != 0 {
			t.Errorf("row %d attempts = %d, want 0", id, entry.Attempts)
		}
		if entry.ErrorMessage.Valid && entry.ErrorMessage.String != "" {
			t.Errorf("row %d error_message = %q, want empty", id, entry.ErrorMessage.String)
		}
	}
	if pipeline.Enqueue(queued) {
		t.Fatal("Enqueue accepted an id after a forced shutdown")
	}

	// The next boot resumes both rows from persisted state.
	success, successCalls, _ := scriptedProvider("retry-provider")
	freshRegistry := providers.NewRegistry()
	registerDeliveryProvider(t, freshRegistry, success)

	resumed := delivery.NewPipeline(freshRegistry, repo, delivery.Options{
		Workers:           2,
		Capacity:          8,
		Logger:            testDeliveryLogger(),
		Clock:             clock,
		Retry:             delivery.DefaultRetryPolicy(),
		SchedulerInterval: time.Hour,
	})
	resumed.Start(context.Background())

	stats, err := resumed.Recover(context.Background())
	if err != nil {
		t.Fatalf("Recover after restart: %v", err)
	}
	if stats.Recovered != 2 {
		t.Fatalf("recovery after restart = %+v, want recovered=2", stats)
	}

	waitForNotificationState(t, repo, inFlight, storage.StatusSent, 1)
	waitForNotificationState(t, repo, queued, storage.StatusSent, 1)
	if got := successCalls.Load(); got != 2 {
		t.Fatalf("recovered provider calls = %d, want 2 (no work lost, no duplicate)", got)
	}

	resumed.Stop()
	waitForGoroutines(t, baseline, 5*time.Second)

	t.Logf("shutdown evidence: drain_deadline=100ms remaining_rows=pending/0 resumed=2 delivered=2 goroutines_baseline=%d goroutines_after=%d",
		baseline, runtime.NumGoroutine())
}
