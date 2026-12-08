package ratelimit

import (
	"math"
	"sync"
	"time"
)

// Clock supplies the current time. Tests inject a manually advanced clock so
// quota behaviour is deterministic without sleeping.
type Clock interface {
	Now() time.Time
}

// RealClock reports the wall-clock time.
type RealClock struct{}

// Now implements Clock.
func (RealClock) Now() time.Time {
	return time.Now()
}

// Decision is the outcome of one token-bucket check.
type Decision struct {
	// Allowed reports whether a token was available and spent.
	Allowed bool
	// Limit is the configured requests-per-minute for the subject.
	Limit int
	// Remaining is the whole number of tokens left after the check.
	Remaining int
	// RetryAfter is how long until one token is available. It is zero when
	// the request was allowed.
	RetryAfter time.Duration
}

// Limiter holds one token bucket per subject. It is safe for concurrent use.
type Limiter struct {
	mu           sync.Mutex
	clock        Clock
	defaultLimit Limit
	overrides    map[string]Limit
	buckets      map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

// NewLimiter returns a limiter for the supplied key-quota configuration. A nil
// clock falls back to RealClock.
func NewLimiter(cfg APIConfig, clock Clock) *Limiter {
	if clock == nil {
		clock = RealClock{}
	}

	overrides := make(map[string]Limit, len(cfg.Keys))
	for subject, limit := range cfg.Keys {
		overrides[subject] = limit
	}

	return &Limiter{
		clock:        clock,
		defaultLimit: cfg.Default,
		overrides:    overrides,
		buckets:      make(map[string]*bucket),
	}
}

// Allow spends one token for subject, refilling the bucket according to the
// elapsed time first. A new bucket starts full, so a fresh key may use its
// whole burst immediately.
func (l *Limiter) Allow(subject string) Decision {
	now := l.clock.Now()

	l.mu.Lock()
	defer l.mu.Unlock()

	limit := l.limitFor(subject)
	b, ok := l.buckets[subject]
	if !ok {
		b = &bucket{tokens: float64(limit.Burst), last: now}
		l.buckets[subject] = b
	}

	ratePerSecond := float64(limit.RequestsPerMinute) / 60.0
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens = math.Min(float64(limit.Burst), b.tokens+elapsed*ratePerSecond)
		b.last = now
	}

	decision := Decision{Limit: limit.RequestsPerMinute}

	// The tolerance keeps an exactly refilled token from being lost to
	// floating-point error (e.g. 0.9999999999 tokens).
	const tolerance = 1e-9
	if b.tokens >= 1-tolerance {
		b.tokens = math.Max(0, b.tokens-1)
		decision.Allowed = true
		decision.Remaining = int(math.Floor(b.tokens + tolerance))
		return decision
	}

	waitSeconds := math.Ceil((1 - b.tokens) / ratePerSecond)
	if waitSeconds < 1 {
		waitSeconds = 1
	}
	decision.RetryAfter = time.Duration(waitSeconds) * time.Second
	return decision
}

func (l *Limiter) limitFor(subject string) Limit {
	if limit, ok := l.overrides[subject]; ok {
		return limit
	}
	return l.defaultLimit
}
