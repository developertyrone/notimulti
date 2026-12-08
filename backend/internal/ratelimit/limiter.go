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
	// Limit is the configured rate per minute for the subject: requests for a
	// key quota, sends for a provider send rate.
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
	defaultLimit bucketLimit
	overrides    map[string]bucketLimit
	buckets      map[string]*bucket
}

// bucketLimit is the internal representation shared by key quotas and
// provider send rates; the two configurations differ only in their field name.
type bucketLimit struct {
	perMinute int
	burst     int
}

type bucket struct {
	tokens float64
	last   time.Time
}

// NewLimiter returns a limiter for the supplied key-quota configuration. A nil
// clock falls back to RealClock.
func NewLimiter(cfg APIConfig, clock Clock) *Limiter {
	overrides := make(map[string]bucketLimit, len(cfg.Keys))
	for subject, limit := range cfg.Keys {
		overrides[subject] = bucketLimit{perMinute: limit.RequestsPerMinute, burst: limit.Burst}
	}

	return newLimiter(bucketLimit{
		perMinute: cfg.Default.RequestsPerMinute,
		burst:     cfg.Default.Burst,
	}, overrides, clock)
}

// NewProviderLimiter returns a limiter for the supplied provider send-rate
// configuration, one bucket per provider instance. A nil clock falls back to
// RealClock.
func NewProviderLimiter(cfg ProvidersConfig, clock Clock) *Limiter {
	overrides := make(map[string]bucketLimit, len(cfg.Instances))
	for subject, limit := range cfg.Instances {
		overrides[subject] = bucketLimit{perMinute: limit.SendsPerMinute, burst: limit.Burst}
	}

	return newLimiter(bucketLimit{
		perMinute: cfg.Default.SendsPerMinute,
		burst:     cfg.Default.Burst,
	}, overrides, clock)
}

func newLimiter(defaultLimit bucketLimit, overrides map[string]bucketLimit, clock Clock) *Limiter {
	if clock == nil {
		clock = RealClock{}
	}

	return &Limiter{
		clock:        clock,
		defaultLimit: defaultLimit,
		overrides:    overrides,
		buckets:      make(map[string]*bucket),
	}
}

// Allow spends one token for subject, refilling the bucket according to the
// elapsed time first. A new bucket starts full, so a fresh subject may use its
// whole burst immediately.
func (l *Limiter) Allow(subject string) Decision {
	return l.check(subject, true)
}

// Peek reports subject's current allowance without spending a token. It
// refills the bucket exactly like Allow, so the reported remaining allowance is
// what the next send would see.
func (l *Limiter) Peek(subject string) Decision {
	return l.check(subject, false)
}

func (l *Limiter) check(subject string, spend bool) Decision {
	now := l.clock.Now()

	l.mu.Lock()
	defer l.mu.Unlock()

	limit := l.limitFor(subject)
	b, ok := l.buckets[subject]
	if !ok {
		b = &bucket{tokens: float64(limit.burst), last: now}
		l.buckets[subject] = b
	}

	ratePerSecond := float64(limit.perMinute) / 60.0
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens = math.Min(float64(limit.burst), b.tokens+elapsed*ratePerSecond)
		b.last = now
	}

	decision := Decision{Limit: limit.perMinute}
	decision.Remaining = int(math.Floor(b.tokens + tokenTolerance))

	// The tolerance keeps an exactly refilled token from being lost to
	// floating-point error (e.g. 0.9999999999 tokens).
	if b.tokens >= 1-tokenTolerance {
		if spend {
			b.tokens = math.Max(0, b.tokens-1)
			decision.Remaining = int(math.Floor(b.tokens + tokenTolerance))
		}
		decision.Allowed = true
		return decision
	}

	waitSeconds := math.Ceil((1 - b.tokens) / ratePerSecond)
	if waitSeconds < 1 {
		waitSeconds = 1
	}
	decision.RetryAfter = time.Duration(waitSeconds) * time.Second
	return decision
}

// tokenTolerance absorbs floating-point error in refilled token counts.
const tokenTolerance = 1e-9

func (l *Limiter) limitFor(subject string) bucketLimit {
	if limit, ok := l.overrides[subject]; ok {
		return limit
	}
	return l.defaultLimit
}
