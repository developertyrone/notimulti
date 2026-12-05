package unit

import (
	"bytes"
	"context"
	"log/slog"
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

func startSchedulerPipeline(t *testing.T, repo *storage.Repository, registry *providers.Registry, clock delivery.Clock, logger *slog.Logger, tick <-chan time.Time) *delivery.Pipeline {
	t.Helper()

	if logger == nil {
		logger = testDeliveryLogger()
	}
	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:           2,
		Capacity:          16,
		Logger:            logger,
		Clock:             clock,
		Retry:             delivery.DefaultRetryPolicy(),
		SchedulerInterval: time.Hour,
		SchedulerTick:     tick,
	})
	pipeline.Start(context.Background())
	t.Cleanup(pipeline.Stop)
	return pipeline
}

func TestPipelineTickReenqueuesDueWorkOnly(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)
	provider, calls, _ := scriptedProvider("retry-provider")
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, provider)

	duePending := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-10*time.Minute), 0,
		timePtr(base.Add(-time.Second)))
	dueRetrying := insertScheduledRow(t, db, repo, storage.StatusRetrying, base.Add(-10*time.Minute), 1,
		timePtr(base))
	future := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-10*time.Minute), 0,
		timePtr(base.Add(time.Minute)))

	pipeline := startSchedulerPipeline(t, repo, registry, clock, nil, nil)

	stats, err := pipeline.Tick(context.Background())
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if stats.Recovered != 2 || stats.Expired != 0 {
		t.Fatalf("tick stats = %+v, want recovered=2 expired=0", stats)
	}

	waitForNotificationState(t, repo, duePending, storage.StatusSent, 1)
	waitForNotificationState(t, repo, dueRetrying, storage.StatusSent, 2)

	futureEntry, err := repo.GetNotificationByID(context.Background(), int(future))
	if err != nil {
		t.Fatalf("GetNotificationByID(future): %v", err)
	}
	if futureEntry.Status != storage.StatusPending || futureEntry.Attempts != 0 {
		t.Fatalf("future row = %q/attempts %d, want pending/0 (not due)", futureEntry.Status, futureEntry.Attempts)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("provider Send calls = %d, want 2 (only due rows)", got)
	}
	t.Logf("scheduler evidence: recovered=2 expired=0 provider_calls=2 future_row=pending/0")
}

func TestPipelineTickExpiresStaleWorkInsteadOfDelivering(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)
	provider, calls, _ := scriptedProvider("retry-provider")
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, provider)

	oldPending := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-2*time.Hour), 0,
		timePtr(base.Add(-time.Hour)))
	oldRetrying := insertScheduledRow(t, db, repo, storage.StatusRetrying, base.Add(-2*time.Hour), 2,
		timePtr(base.Add(-time.Hour)))
	young := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-time.Minute), 0,
		timePtr(base.Add(time.Minute)))

	pipeline := startSchedulerPipeline(t, repo, registry, clock, nil, nil)

	stats, err := pipeline.Tick(context.Background())
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if stats.Expired != 2 || stats.Recovered != 0 {
		t.Fatalf("tick stats = %+v, want expired=2 recovered=0", stats)
	}

	for _, tt := range []struct {
		id           int64
		wantAttempts int
	}{
		{id: oldPending, wantAttempts: 0},
		{id: oldRetrying, wantAttempts: 2},
	} {
		entry, err := repo.GetNotificationByID(context.Background(), int(tt.id))
		if err != nil {
			t.Fatalf("GetNotificationByID(%d): %v", tt.id, err)
		}
		if entry.Status != storage.StatusFailed {
			t.Errorf("stale row %d status = %q, want %q", tt.id, entry.Status, storage.StatusFailed)
		}
		if entry.ErrorMessage.String != delivery.ExpiredBeforeDeliveryMessage {
			t.Errorf("stale row %d error_message = %q, want %q", tt.id, entry.ErrorMessage.String, delivery.ExpiredBeforeDeliveryMessage)
		}
		if entry.NextAttemptAt.Valid {
			t.Errorf("stale row %d next_attempt_at = %+v, want NULL", tt.id, entry.NextAttemptAt)
		}
		if entry.Attempts != tt.wantAttempts {
			t.Errorf("stale row %d attempts = %d, want unchanged %d", tt.id, entry.Attempts, tt.wantAttempts)
		}
	}

	youngEntry, err := repo.GetNotificationByID(context.Background(), int(young))
	if err != nil {
		t.Fatalf("GetNotificationByID(young): %v", err)
	}
	if youngEntry.Status != storage.StatusPending {
		t.Fatalf("young row status = %q, want pending", youngEntry.Status)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("provider Send calls = %d, want 0 (expired rows are not delivered)", got)
	}
	t.Logf("expiry evidence: expired=2 recovered=0 provider_calls=0 rows=[pending->failed,retrying->failed] attempts_unchanged=[0,2]")
}

func TestPipelineTickDoesNotExpireInFlightDelivery(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseSend := func() { releaseOnce.Do(func() { close(release) }) }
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

	// The row is already older than the maximum age, but its send is in flight.
	// Expiry must leave it alone; otherwise the successful send is recorded as
	// failed ("expired before delivery").
	id := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-2*time.Hour), 0,
		timePtr(base.Add(-time.Hour)))
	pipeline := startSchedulerPipeline(t, repo, registry, clock, nil, nil)
	// Registered after the pipeline cleanup so it runs first (LIFO) and a
	// failed assertion cannot leave Stop waiting on the blocked provider.
	t.Cleanup(releaseSend)

	if !pipeline.Enqueue(id) {
		t.Fatal("Enqueue rejected the due id")
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("worker never started the delivery")
	}

	stats, err := pipeline.Tick(context.Background())
	if err != nil {
		t.Fatalf("Tick during in-flight delivery: %v", err)
	}
	if stats.Expired != 0 {
		t.Fatalf("tick expired %d row(s) while the send was in flight, want 0", stats.Expired)
	}

	releaseSend()
	entry := waitForNotificationState(t, repo, id, storage.StatusSent, 1)
	if entry.ErrorMessage.String == delivery.ExpiredBeforeDeliveryMessage {
		t.Fatalf("delivered row recorded error_message = %q", entry.ErrorMessage.String)
	}
	if !entry.DeliveredAt.Valid {
		t.Error("delivered_at is NULL for the in-flight delivery")
	}
}

func TestPipelineRecoverLogsCountsAndReenqueues(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)
	provider, _, _ := scriptedProvider("retry-provider")
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, provider)

	fresh := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-10*time.Minute), 0,
		timePtr(base.Add(-time.Second)))
	stale := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-2*time.Hour), 0,
		timePtr(base.Add(-time.Hour)))

	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	pipeline := startSchedulerPipeline(t, repo, registry, clock, logger, nil)

	stats, err := pipeline.Recover(context.Background())
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if stats.Recovered != 1 || stats.Expired != 1 {
		t.Fatalf("recovery stats = %+v, want recovered=1 expired=1", stats)
	}

	output := logs.String()
	for _, want := range []string{"recovered=1", "expired=1"} {
		if !strings.Contains(output, want) {
			t.Fatalf("recovery log does not contain %q:\n%s", want, output)
		}
	}

	waitForNotificationState(t, repo, fresh, storage.StatusSent, 1)
	staleEntry, err := repo.GetNotificationByID(context.Background(), int(stale))
	if err != nil {
		t.Fatalf("GetNotificationByID(stale): %v", err)
	}
	if staleEntry.Status != storage.StatusFailed {
		t.Fatalf("stale row status = %q, want failed", staleEntry.Status)
	}
}

func TestPipelineSchedulerTickChannelDrivesDueScan(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)
	provider, _, _ := scriptedProvider("retry-provider")
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, provider)

	// Seeded before Start: Start does not auto-recover, so only the scheduler
	// tick can pick this row up.
	due := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-10*time.Minute), 0,
		timePtr(base.Add(-time.Second)))

	tick := make(chan time.Time)
	startSchedulerPipeline(t, repo, registry, clock, nil, tick)

	select {
	case tick <- clock.Now():
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler did not consume a tick")
	}

	waitForNotificationState(t, repo, due, storage.StatusSent, 1)
}

func TestPipelineRecoverDoesNotDoubleDeliverInFlightWork(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	provider := &testhelpers.MockProvider{
		IDFunc:   func() string { return "retry-provider" },
		TypeFunc: func() string { return "email" },
		SendFunc: func(ctx context.Context, _ *providers.Notification) error {
			calls.Add(1)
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

	due := insertScheduledRow(t, db, repo, storage.StatusPending, base.Add(-10*time.Minute), 0,
		timePtr(base.Add(-time.Second)))
	pipeline := startSchedulerPipeline(t, repo, registry, clock, nil, nil)

	stats, err := pipeline.Recover(context.Background())
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if stats.Recovered != 1 {
		t.Fatalf("first recovery = %+v, want recovered=1", stats)
	}

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("worker never started the recovered delivery")
	}

	// The row is still pending while the send is in flight, so a second scan
	// sees it as due. The queue must not enqueue a second copy.
	stats, err = pipeline.Recover(context.Background())
	if err != nil {
		t.Fatalf("second Recover: %v", err)
	}
	if stats.Recovered != 0 {
		t.Fatalf("second recovery = %+v, want recovered=0 while the row is in flight", stats)
	}
	stats, err = pipeline.Tick(context.Background())
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if stats.Recovered != 0 {
		t.Fatalf("tick during flight = %+v, want recovered=0", stats)
	}

	close(release)
	waitForNotificationState(t, repo, due, storage.StatusSent, 1)

	if got := calls.Load(); got != 1 {
		t.Fatalf("provider Send calls = %d, want exactly 1", got)
	}
}

func TestPipelineRestartResumesUnfinishedWorkOnce(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)
	provider, calls, _ := scriptedProvider("retry-provider")
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, provider)

	// A previous process failed once and scheduled the retry, then stopped.
	// The fresh process must pick the row up from persisted state.
	id := insertScheduledRow(t, db, repo, storage.StatusRetrying, base.Add(-10*time.Minute), 1,
		timePtr(base.Add(-time.Second)))

	pipeline := startSchedulerPipeline(t, repo, registry, clock, nil, nil)

	stats, err := pipeline.Recover(context.Background())
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if stats.Recovered != 1 {
		t.Fatalf("recovery = %+v, want recovered=1", stats)
	}

	entry := waitForNotificationState(t, repo, id, storage.StatusSent, 2)
	if !entry.DeliveredAt.Valid || entry.DeliveredAt.String == "" {
		t.Errorf("delivered_at = %+v, want a timestamp", entry.DeliveredAt)
	}
	if entry.NextAttemptAt.Valid {
		t.Errorf("next_attempt_at = %+v, want NULL after delivery", entry.NextAttemptAt)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("provider Send calls after restart = %d, want exactly 1", got)
	}
	t.Logf("restart evidence: recovered=1 attempts=1->2 status=%s provider_calls=1 duplicate_transitions=0",
		entry.Status)

	// Recovery is idempotent once the row is terminal.
	stats, err = pipeline.Recover(context.Background())
	if err != nil {
		t.Fatalf("second Recover: %v", err)
	}
	if stats.Recovered != 0 || stats.Expired != 0 {
		t.Fatalf("second recovery = %+v, want no work", stats)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("provider Send calls after second recovery = %d, want 1 (no duplicate delivery)", got)
	}
}
