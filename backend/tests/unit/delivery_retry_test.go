package unit

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/delivery"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/developertyrone/notimulti/tests/testhelpers"
)

// fakeClock is a manually advanced delivery Clock. Retry tests move time
// forward instead of sleeping.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock(now time.Time) *fakeClock {
	return &fakeClock{now: now}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// scriptedProvider returns a MockProvider whose Send records every call and
// returns the scripted error for that attempt (reusing the last error).
func scriptedProvider(id string, errs ...error) (*testhelpers.MockProvider, *atomic.Int32, <-chan struct{}) {
	calls := &atomic.Int32{}
	callCh := make(chan struct{}, 64)

	provider := &testhelpers.MockProvider{
		IDFunc:   func() string { return id },
		TypeFunc: func() string { return "email" },
		SendFunc: func(context.Context, *providers.Notification) error {
			attempt := int(calls.Add(1)) - 1
			callCh <- struct{}{}
			if len(errs) == 0 {
				return nil
			}
			if attempt >= len(errs) {
				attempt = len(errs) - 1
			}
			return errs[attempt]
		},
	}
	return provider, calls, callCh
}

func insertPendingAt(t *testing.T, repo *storage.Repository, at time.Time) int64 {
	t.Helper()

	id, err := repo.InsertPendingNotification(context.Background(), &providers.Notification{
		ProviderID: "retry-provider",
		Recipient:  "user@example.com",
		Message:    "retry me",
		Priority:   providers.PriorityNormal,
		Timestamp:  at,
	}, "email")
	if err != nil {
		t.Fatalf("insert pending notification: %v", err)
	}
	return id
}

func waitForNotificationState(t *testing.T, repo *storage.Repository, id int64, status string, attempts int) *storage.NotificationLogEntry {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for {
		entry, err := repo.GetNotificationByID(int(id))
		if err != nil {
			t.Fatalf("GetNotificationByID(%d): %v", id, err)
		}
		if entry == nil {
			t.Fatalf("notification %d disappeared", id)
		}
		if entry.Status == status && entry.Attempts == attempts {
			return entry
		}
		if time.Now().After(deadline) {
			t.Fatalf("notification %d after 5s: status=%q attempts=%d, want status=%q attempts=%d",
				id, entry.Status, entry.Attempts, status, attempts)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// enqueueEventually waits until the worker has released the id. The row is
// persisted as retrying before the queue tracking entry is cleared, so an
// immediate duplicate Enqueue can briefly observe it still in flight.
func enqueueEventually(t *testing.T, pipeline *delivery.Pipeline, id int64) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if pipeline.Enqueue(id) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("Enqueue(%d) kept rejecting the id for 5s", id)
		}
		time.Sleep(time.Millisecond)
	}
}

func startRetryPipeline(t *testing.T, repo *storage.Repository, registry *providers.Registry, clock delivery.Clock, policy delivery.RetryPolicy) *delivery.Pipeline {
	t.Helper()

	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:           1,
		Capacity:          8,
		Logger:            testDeliveryLogger(),
		Clock:             clock,
		Retry:             policy,
		SchedulerInterval: time.Hour,
	})
	pipeline.Start(context.Background())
	t.Cleanup(pipeline.Stop)
	return pipeline
}

func TestPipelineSchedulesRetriesUntilBudgetExhausted(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)
	provider, calls, _ := scriptedProvider("retry-provider", fmt.Errorf("smtp is down"))
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, provider)

	id := insertPendingAt(t, repo, base)
	pipeline := startRetryPipeline(t, repo, registry, clock, delivery.DefaultRetryPolicy())

	if !pipeline.Enqueue(id) {
		t.Fatal("Enqueue rejected the pending id")
	}

	// Attempt 1 fails: retrying is observable with the first backoff.
	entry := waitForNotificationState(t, repo, id, storage.StatusRetrying, 1)
	if entry.ErrorMessage.String != "smtp is down" {
		t.Errorf("error_message after attempt 1 = %q, want %q", entry.ErrorMessage.String, "smtp is down")
	}
	assertRetryDelayWithin(t, entry, base, time.Second, 0.2)
	t.Logf("retry evidence: attempt=1 status=%s attempts=%d next_attempt_at=%s",
		entry.Status, entry.Attempts, entry.NextAttemptAt.String)

	// Not yet due: a second attempt only happens after the clock moves.
	clock.Advance(2 * time.Second)

	// Attempt 2 fails: attempts counts sends, and the second backoff applies.
	enqueueEventually(t, pipeline, id)
	entry = waitForNotificationState(t, repo, id, storage.StatusRetrying, 2)
	assertRetryDelayWithin(t, entry, clock.Now(), 10*time.Second, 0.2)
	t.Logf("retry evidence: attempt=2 status=%s attempts=%d next_attempt_at=%s",
		entry.Status, entry.Attempts, entry.NextAttemptAt.String)

	clock.Advance(20 * time.Second)

	// Attempt 3 exhausts the budget: terminal failure with the provider error.
	enqueueEventually(t, pipeline, id)
	entry = waitForNotificationState(t, repo, id, storage.StatusFailed, 3)
	if entry.ErrorMessage.String != "smtp is down" {
		t.Errorf("terminal error_message = %q, want the provider error %q", entry.ErrorMessage.String, "smtp is down")
	}
	if entry.NextAttemptAt.Valid {
		t.Errorf("next_attempt_at = %+v, want NULL after terminal failure", entry.NextAttemptAt)
	}
	t.Logf("retry evidence: terminal status=%s attempts=%d error=%q next_attempt_at=NULL",
		entry.Status, entry.Attempts, entry.ErrorMessage.String)

	// The terminal row is never sent again, so a fourth failure cannot happen.
	pipeline.Enqueue(id)
	time.Sleep(50 * time.Millisecond)
	if got := calls.Load(); got != 3 {
		t.Fatalf("provider Send calls = %d, want exactly 3", got)
	}
	t.Logf("retry evidence: provider_calls=3 attempts_recorded=1,2,3 fourth_failure=never")
}

func TestPipelineFailsAfterSingleNonRetryableAttempt(t *testing.T) {
	repo, db := setupTestRepository(t)
	defer closeSQLDB(t, db)

	base := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(base)
	provider, calls, _ := scriptedProvider("retry-provider",
		fmt.Errorf("%w: bot token rejected", providers.ErrNonRetryable))
	registry := providers.NewRegistry()
	registerDeliveryProvider(t, registry, provider)

	id := insertPendingAt(t, repo, base)
	pipeline := startRetryPipeline(t, repo, registry, clock, delivery.DefaultRetryPolicy())

	if !pipeline.Enqueue(id) {
		t.Fatal("Enqueue rejected the pending id")
	}

	entry := waitForNotificationState(t, repo, id, storage.StatusFailed, 1)
	if entry.ErrorMessage.String != "non-retryable error: bot token rejected" {
		t.Errorf("error_message = %q, want the provider error", entry.ErrorMessage.String)
	}
	if entry.NextAttemptAt.Valid {
		t.Errorf("next_attempt_at = %+v, want NULL for a non-retryable failure", entry.NextAttemptAt)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("provider Send calls = %d, want exactly 1", got)
	}
	t.Logf("non-retryable evidence: status=%s attempts=%d provider_calls=1 next_attempt_at=NULL error=%q",
		entry.Status, entry.Attempts, entry.ErrorMessage.String)
}

// assertRetryDelayWithin checks that next_attempt_at is attemptAt plus the
// nominal delay, jittered within +/-jitter.
func assertRetryDelayWithin(t *testing.T, entry *storage.NotificationLogEntry, attemptAt time.Time, nominal time.Duration, jitter float64) {
	t.Helper()

	if !entry.NextAttemptAt.Valid {
		t.Fatal("next_attempt_at is NULL, want a scheduled retry")
	}
	got, err := time.Parse(time.RFC3339Nano, entry.NextAttemptAt.String)
	if err != nil {
		t.Fatalf("parse next_attempt_at %q: %v", entry.NextAttemptAt.String, err)
	}

	delay := got.Sub(attemptAt)
	low := time.Duration(float64(nominal) * (1 - jitter))
	high := time.Duration(float64(nominal) * (1 + jitter))
	if delay < low || delay > high {
		t.Fatalf("scheduled retry delay = %s (next_attempt_at %s from %s), want within [%s, %s]",
			delay, got, attemptAt, low, high)
	}
	t.Logf("backoff evidence: fake_clock_now=%s nominal=%s scheduled_delay=%s jitter_bounds=[%s,%s]",
		attemptAt.Format(time.RFC3339), nominal, delay, low, high)
}
