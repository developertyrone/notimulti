package delivery

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/ratelimit"
	"github.com/developertyrone/notimulti/internal/storage"
)

// outcomePersistTimeout bounds the non-cancelled write that records a
// successful send after the worker context has been cancelled.
const outcomePersistTimeout = 5 * time.Second

// ProviderRegistry resolves a provider instance by id.
type ProviderRegistry interface {
	Get(id string) (providers.Provider, error)
}

// SendRateLimiter grants one send token per provider instance. Allow spends a
// token when one is available; otherwise the returned RetryAfter says when the
// bucket will have refilled.
type SendRateLimiter interface {
	Allow(providerID string) ratelimit.Decision
}

// NotificationStore is the persistence surface the delivery workers need.
type NotificationStore interface {
	GetNotificationByID(ctx context.Context, id int) (*storage.NotificationLogEntry, error)
	MarkNotificationSent(ctx context.Context, id int64, deliveredAt time.Time) (bool, error)
	MarkNotificationFailed(ctx context.Context, id int64, errorMessage string) (bool, error)
	MarkNotificationFailedBeforeSend(ctx context.Context, id int64, errorMessage string) (bool, error)
	MarkNotificationRetrying(ctx context.Context, id int64, nextAttemptAt time.Time, errorMessage string) (bool, error)
	DeferNotification(ctx context.Context, id int64, nextAttemptAt time.Time) (bool, error)
	DueNotificationIDs(ctx context.Context, now, createdAfter time.Time, limit int) ([]int64, error)
	ExpireUnfinishedNotifications(ctx context.Context, cutoff time.Time, reason string, excludeIDs []int64) (int64, error)
}

// Options configures a Pipeline. Zero values select the documented defaults.
type Options struct {
	Workers  int
	Capacity int
	Logger   *slog.Logger
	// Clock supplies scheduling time. Nil selects the system clock.
	Clock Clock
	// Retry configures the attempt budget, backoff schedule, and maximum age.
	// Its zero value selects DefaultRetryPolicy.
	Retry RetryPolicy
	// SchedulerInterval is how often the due-scan runs. Zero selects
	// DefaultSchedulerInterval.
	SchedulerInterval time.Duration
	// SchedulerTick overrides the interval with an explicit tick channel,
	// letting tests drive scans deterministically. Nil uses a ticker.
	SchedulerTick <-chan time.Time
	// SendRateLimiter bounds sends per provider instance. Nil disables the
	// provider bucket.
	SendRateLimiter SendRateLimiter
}

// Pipeline couples a bounded queue with a fixed worker pool and a due-scan
// scheduler. Persisted notification ids are enqueued after the insert commits;
// workers resolve the provider, send once, and record the outcome. Retry and
// expiry decisions are persisted, so a restart can resume unfinished work.
type Pipeline struct {
	queue    *Queue
	registry ProviderRegistry
	store    NotificationStore
	workers  int
	logger   *slog.Logger
	clock    Clock
	policy   RetryPolicy
	interval time.Duration
	tick     <-chan time.Time
	limiter  SendRateLimiter

	inflightMu sync.Mutex
	inflight   map[int64]struct{}

	mu              sync.Mutex
	workerCancel    context.CancelFunc
	schedCancel     context.CancelFunc
	started         bool
	accepting       bool
	shutdownStarted bool
	shutdownDone    chan struct{}
	workerWG        sync.WaitGroup
	schedWG         sync.WaitGroup
}

// NewPipeline builds a pipeline. It does not start any goroutines until Start
// is called.
func NewPipeline(registry ProviderRegistry, store NotificationStore, opts Options) *Pipeline {
	workers := opts.Workers
	if workers <= 0 {
		workers = DefaultWorkers
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	clock := opts.Clock
	if clock == nil {
		clock = SystemClock{}
	}
	interval := opts.SchedulerInterval
	if interval <= 0 {
		interval = DefaultSchedulerInterval
	}

	return &Pipeline{
		queue:    NewQueue(opts.Capacity),
		inflight: make(map[int64]struct{}),
		registry: registry,
		store:    store,
		workers:  workers,
		logger:   logger,
		clock:    clock,
		policy:   opts.Retry.Normalized(),
		interval: interval,
		tick:     opts.SchedulerTick,
		limiter:  opts.SendRateLimiter,
	}
}

// Enqueue offers a notification id for delivery without blocking. It reports
// false when intake is closed, the in-memory buffer is full, or the id is
// already buffered or in flight; the notification stays persisted and is
// picked up by the scheduler's due-scan instead.
func (p *Pipeline) Enqueue(id int64) bool {
	p.mu.Lock()
	accepting := p.accepting
	p.mu.Unlock()

	if !accepting {
		return false
	}
	return p.queue.Enqueue(id)
}

// Start launches the worker pool and the due-scan scheduler. Work stops when
// ctx is cancelled or Shutdown is called.
func (p *Pipeline) Start(ctx context.Context) {
	p.mu.Lock()
	if p.started {
		p.mu.Unlock()
		return
	}
	p.started = true
	p.accepting = true
	workerCtx, workerCancel := context.WithCancel(ctx)
	schedCtx, schedCancel := context.WithCancel(ctx)
	p.workerCancel = workerCancel
	p.schedCancel = schedCancel
	p.shutdownDone = make(chan struct{})
	p.mu.Unlock()

	for i := 0; i < p.workers; i++ {
		p.workerWG.Add(1)
		go p.worker(workerCtx)
	}
	p.schedWG.Add(1)
	go p.runScheduler(schedCtx)
}

// Shutdown stops intake and the scheduler, closes the queue, and waits for the
// workers to finish every buffered attempt. If ctx expires first, in-flight
// sends are cancelled and the remaining rows stay pending/retrying in the
// database, so the next boot can resume them. It is safe to call repeatedly.
func (p *Pipeline) Shutdown(ctx context.Context) error {
	p.mu.Lock()
	if !p.started {
		p.mu.Unlock()
		return nil
	}
	if p.shutdownStarted {
		done := p.shutdownDone
		p.mu.Unlock()
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	p.shutdownStarted = true
	p.accepting = false
	schedCancel := p.schedCancel
	workerCancel := p.workerCancel
	done := p.shutdownDone
	p.mu.Unlock()

	if schedCancel != nil {
		schedCancel()
	}
	p.schedWG.Wait()

	p.queue.Close()

	workersDone := make(chan struct{})
	go func() {
		p.workerWG.Wait()
		close(workersDone)
	}()

	// Prefer a completed drain over a context that happened to expire at the
	// same moment.
	select {
	case <-workersDone:
		close(done)
		return nil
	default:
	}

	select {
	case <-workersDone:
		close(done)
		return nil
	case <-ctx.Done():
		if workerCancel != nil {
			workerCancel()
		}
		<-workersDone
		close(done)
		return ctx.Err()
	}
}

// Stop drains with the documented default timeout. Anything unfinished after
// that stays persisted for the next boot.
func (p *Pipeline) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), DefaultDrainTimeout)
	defer cancel()

	if err := p.Shutdown(ctx); err != nil {
		p.logger.Warn("delivery drain timed out; unfinished work will resume on restart",
			"error", err)
	}
}

func (p *Pipeline) worker(ctx context.Context) {
	defer p.workerWG.Done()

	for {
		select {
		case <-ctx.Done():
			return
		case id, ok := <-p.queue.receive():
			if !ok {
				return
			}
			// Do not start a new attempt once the drain deadline cancelled the
			// worker context. The row stays persisted for the next boot.
			if ctx.Err() != nil {
				p.queue.Done(id)
				return
			}
			p.deliver(ctx, id)
			p.queue.Done(id)
		}
	}
}

// markInFlight records that the id's send is running. Expiry holds the same
// lock while it updates the database, so a row cannot be expired between the
// worker's read and its Send.
func (p *Pipeline) markInFlight(id int64) {
	p.inflightMu.Lock()
	p.inflight[id] = struct{}{}
	p.inflightMu.Unlock()
}

func (p *Pipeline) clearInFlight(id int64) {
	p.inflightMu.Lock()
	delete(p.inflight, id)
	p.inflightMu.Unlock()
}

func (p *Pipeline) deliver(ctx context.Context, id int64) {
	logger := p.logger.With("notification_id", id)

	p.markInFlight(id)
	defer p.clearInFlight(id)

	entry, err := p.store.GetNotificationByID(ctx, int(id))
	if err != nil {
		logger.Error("failed to load notification for delivery", "error", err)
		return
	}
	if entry == nil {
		logger.Error("notification for delivery not found")
		return
	}
	if entry.Status != storage.StatusPending && entry.Status != storage.StatusRetrying {
		logger.Debug("skipping notification in a terminal state", "status", entry.Status)
		return
	}
	// A scheduler scan may have read this id as due before a failure persisted
	// its retry schedule. Enqueueing that stale id must not bypass the backoff.
	if next, scheduled := nextAttemptTime(entry); scheduled && next.After(p.clock.Now()) {
		logger.Debug("skipping notification until its next attempt time",
			"next_attempt_at", next)
		return
	}
	// A lowered budget can leave a retrying row at the limit; fail it without
	// spending another send.
	if entry.Attempts >= p.policy.MaxAttempts {
		p.markFailedBeforeSend(ctx, logger, id, entry.ProviderID,
			fmt.Errorf("retry budget exhausted after %d attempts", entry.Attempts))
		return
	}

	notification, err := notificationFromEntry(entry)
	if err != nil {
		p.markFailedBeforeSend(ctx, logger, id, entry.ProviderID, err)
		return
	}

	provider, err := p.registry.Get(entry.ProviderID)
	if err != nil || provider == nil {
		if err == nil {
			err = fmt.Errorf("provider not registered")
		}
		p.markFailedBeforeSend(ctx, logger, id, entry.ProviderID,
			fmt.Errorf("resolve provider %s: %w", entry.ProviderID, err))
		return
	}

	// The send-rate token is spent only when the send is actually attempted, so
	// a provider that fails on its own still consumes both a token and an
	// attempt: the two budgets are independent.
	if p.limiter != nil {
		decision := p.limiter.Allow(entry.ProviderID)
		if !decision.Allowed {
			p.deferNotification(ctx, logger, entry, decision)
			return
		}
	}

	// Providers apply their own configured timeout to the single send attempt.
	sendErr := provider.Send(ctx, notification)
	if sendErr == nil {
		// A successful send is final: record it even if shutdown cancelled the
		// worker context while the provider was finishing. Leaving the row
		// pending would deliver the same message again on the next boot.
		p.recordSent(ctx, logger, entry, id)
		return
	}
	if ctx.Err() != nil {
		// Shutdown interrupted the attempt: leave the row pending so recovery
		// owns it rather than recording a failure caused by our own stop.
		logger.Warn("delivery interrupted; notification remains pending", "error", sendErr)
		return
	}

	p.handleSendFailure(ctx, logger, entry, sendErr)
}

// recordSent persists a successful delivery with a bounded context that
// ignores cancellation, so a drain deadline cannot discard a delivered message.
func (p *Pipeline) recordSent(ctx context.Context, logger *slog.Logger, entry *storage.NotificationLogEntry, id int64) {
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), outcomePersistTimeout)
	defer cancel()

	applied, err := p.store.MarkNotificationSent(persistCtx, id, p.clock.Now())
	if err != nil {
		logger.Error("failed to record delivery outcome",
			"provider_id", entry.ProviderID,
			"error", err)
		return
	}
	if !applied {
		logger.Warn("delivery transition lost; notification was already terminal",
			"provider_id", entry.ProviderID)
		return
	}

	logger.Info("notification delivered", "provider_id", entry.ProviderID)
}

// handleSendFailure turns one failed send into either a durable retry or a
// terminal failure. The decision uses the attempt count stored in the row, so
// it survives restarts and cannot be spoofed by an in-memory counter.
func (p *Pipeline) handleSendFailure(ctx context.Context, logger *slog.Logger, entry *storage.NotificationLogEntry, sendErr error) {
	attemptsMade := entry.Attempts + 1
	if !providers.IsRetryable(sendErr) || attemptsMade >= p.policy.MaxAttempts {
		p.markFailed(ctx, logger, int64(entry.ID), entry.ProviderID, sendErr)
		return
	}

	nextAttemptAt := p.clock.Now().Add(p.policy.Delay(attemptsMade))
	applied, err := p.store.MarkNotificationRetrying(ctx, int64(entry.ID), nextAttemptAt, sendErr.Error())
	if err != nil {
		logger.Error("failed to record retry schedule",
			"provider_id", entry.ProviderID,
			"error", err)
		return
	}
	if !applied {
		logger.Warn("retry transition lost; notification was already terminal",
			"provider_id", entry.ProviderID)
		return
	}

	logger.Warn("notification delivery failed; retry scheduled",
		"provider_id", entry.ProviderID,
		"attempt", attemptsMade,
		"next_attempt_at", nextAttemptAt,
		"error", sendErr)
}

// deferNotification reschedules a notification whose provider bucket is empty.
// It deliberately leaves attempts and status untouched: rate limiting is
// backpressure, not a delivery failure, and a deferral must never consume the
// retry budget.
func (p *Pipeline) deferNotification(ctx context.Context, logger *slog.Logger, entry *storage.NotificationLogEntry, decision ratelimit.Decision) {
	wait := decision.RetryAfter
	if wait < time.Second {
		wait = time.Second
	}
	nextAttemptAt := p.clock.Now().Add(wait)

	applied, err := p.store.DeferNotification(ctx, int64(entry.ID), nextAttemptAt)
	if err != nil {
		logger.Error("failed to record provider send rate deferral",
			"provider_id", entry.ProviderID,
			"error", err)
		return
	}
	if !applied {
		logger.Warn("deferral transition lost; notification was already terminal",
			"provider_id", entry.ProviderID)
		return
	}

	logger.Info("notification deferred by provider send rate limit",
		"provider_id", entry.ProviderID,
		"sends_per_minute", decision.Limit,
		"wait", wait.String(),
		"next_attempt_at", nextAttemptAt)
}

// markFailedBeforeSend records a terminal failure for a row whose send never
// happened, leaving attempts unchanged.
func (p *Pipeline) markFailedBeforeSend(ctx context.Context, logger *slog.Logger, id int64, providerID string, failure error) {
	applied, err := p.store.MarkNotificationFailedBeforeSend(ctx, id, failure.Error())
	if err != nil {
		logger.Error("failed to record delivery failure",
			"provider_id", providerID,
			"error", err)
		return
	}
	if !applied {
		logger.Warn("delivery transition lost; notification was already terminal",
			"provider_id", providerID)
		return
	}

	logger.Warn("notification delivery failed",
		"provider_id", providerID,
		"error", failure)
}

func (p *Pipeline) markFailed(ctx context.Context, logger *slog.Logger, id int64, providerID string, failure error) {
	applied, err := p.store.MarkNotificationFailed(ctx, id, failure.Error())
	if err != nil {
		logger.Error("failed to record delivery failure",
			"provider_id", providerID,
			"error", err)
		return
	}
	if !applied {
		logger.Warn("delivery transition lost; notification was already terminal",
			"provider_id", providerID)
		return
	}

	logger.Warn("notification delivery failed",
		"provider_id", providerID,
		"error", failure)
}

// nextAttemptTime returns the persisted retry schedule, if the row has one.
// A malformed value is treated as unscheduled so delivery is not stranded.
func nextAttemptTime(entry *storage.NotificationLogEntry) (time.Time, bool) {
	if !entry.NextAttemptAt.Valid || entry.NextAttemptAt.String == "" {
		return time.Time{}, false
	}
	next, err := time.Parse(time.RFC3339Nano, entry.NextAttemptAt.String)
	if err != nil {
		return time.Time{}, false
	}
	return next, true
}

// notificationFromEntry rebuilds the provider-facing notification from its
// persisted row.
func notificationFromEntry(entry *storage.NotificationLogEntry) (*providers.Notification, error) {
	notification := &providers.Notification{
		ProviderID: entry.ProviderID,
		Recipient:  entry.Recipient,
		Message:    entry.Message,
		Priority:   entry.Priority,
	}
	if entry.Subject.Valid {
		notification.Subject = entry.Subject.String
	}
	if entry.Metadata.Valid && entry.Metadata.String != "" {
		if err := json.Unmarshal([]byte(entry.Metadata.String), &notification.Metadata); err != nil {
			return nil, fmt.Errorf("decode notification metadata: %w", err)
		}
	}
	return notification, nil
}
