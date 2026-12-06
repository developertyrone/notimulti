package delivery

import (
	"context"
	"fmt"
	"time"
)

// ExpiredBeforeDeliveryMessage is recorded on unfinished work that exceeded the
// maximum age instead of being replayed.
const ExpiredBeforeDeliveryMessage = "expired before delivery"

// RecoveryStats reports what one due-scan changed or enqueued.
type RecoveryStats struct {
	// Recovered counts due rows accepted by the in-memory queue.
	Recovered int
	// Expired counts rows marked failed because they exceeded the maximum age.
	Expired int
}

// Recover runs the startup scan: stale unfinished work is expired, then due
// work within the maximum age is enqueued. Counts are logged so an operator can
// see what a restart picked up.
func (p *Pipeline) Recover(ctx context.Context) (RecoveryStats, error) {
	stats, err := p.scan(ctx)
	if err != nil {
		p.logger.Error("delivery recovery failed", "error", err)
		return stats, err
	}

	p.logger.Info("delivery recovery completed",
		"recovered", stats.Recovered,
		"expired", stats.Expired)
	return stats, nil
}

// Tick runs one due-scan. The scheduler calls it on every tick; tests call it
// directly to assert scheduling without waiting for a ticker.
func (p *Pipeline) Tick(ctx context.Context) (RecoveryStats, error) {
	stats, err := p.scan(ctx)
	if err != nil {
		p.logger.Error("delivery scheduler scan failed", "error", err)
		return stats, err
	}
	if stats.Recovered > 0 || stats.Expired > 0 {
		p.logger.Debug("delivery scheduler scan completed",
			"recovered", stats.Recovered,
			"expired", stats.Expired)
	}
	return stats, nil
}

// scan expires stale rows first, so they cannot be enqueued by the due query,
// then offers every due row to the queue. A full or already-tracked queue
// leaves the row for the next scan.
func (p *Pipeline) scan(ctx context.Context) (RecoveryStats, error) {
	now := p.clock.Now()
	cutoff := now.Add(-p.policy.MaxAge)

	expired, err := p.expireStale(ctx, cutoff)
	if err != nil {
		return RecoveryStats{}, fmt.Errorf("expire unfinished work: %w", err)
	}
	stats := RecoveryStats{Expired: int(expired)}

	ids, err := p.store.DueNotificationIDs(ctx, now, cutoff, RecoveryBatchSize)
	if err != nil {
		return stats, fmt.Errorf("scan due work: %w", err)
	}
	for _, id := range ids {
		if p.Enqueue(id) {
			stats.Recovered++
		}
	}

	return stats, nil
}

// expireStale expires unfinished rows while excluding ids with a send in
// flight. The in-flight snapshot and the database update are serialised with
// markInFlight, so a delivery that started before the update is never failed,
// and one that starts afterwards sees the terminal row and skips the send.
func (p *Pipeline) expireStale(ctx context.Context, cutoff time.Time) (int64, error) {
	p.inflightMu.Lock()
	defer p.inflightMu.Unlock()

	exclude := make([]int64, 0, len(p.inflight))
	for id := range p.inflight {
		exclude = append(exclude, id)
	}
	return p.store.ExpireUnfinishedNotifications(ctx, cutoff, ExpiredBeforeDeliveryMessage, exclude)
}

// runScheduler ticks the due-scan until the context is cancelled. An explicit
// tick channel replaces the ticker so tests control scan timing exactly.
func (p *Pipeline) runScheduler(ctx context.Context) {
	defer p.schedWG.Done()

	var tick <-chan time.Time
	if p.tick != nil {
		tick = p.tick
	} else {
		ticker := time.NewTicker(p.interval)
		defer ticker.Stop()
		tick = ticker.C
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
			if _, err := p.Tick(ctx); err != nil && ctx.Err() != nil {
				return
			}
		}
	}
}
