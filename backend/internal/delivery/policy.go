package delivery

import (
	"math/rand/v2"
	"time"
)

// Clock supplies the current time to the delivery pipeline. Tests inject a
// manually advanced clock so retry scheduling is asserted without sleeping.
type Clock interface {
	Now() time.Time
}

// SystemClock is the production Clock backed by the wall clock.
type SystemClock struct{}

// Now returns the current local time.
func (SystemClock) Now() time.Time { return time.Now() }

// RetryPolicy describes when a failed notification is tried again and when it
// becomes too old to replay. Delays are nominal; each actual delay gets
// +/-JitterFraction of the nominal value.
type RetryPolicy struct {
	// MaxAttempts bounds sends made for one notification. The attempt that
	// reaches this number records the terminal failure instead of scheduling.
	MaxAttempts int
	// Delays are the nominal waits after the 1st, 2nd, 3rd... failed attempt.
	// A failure beyond the end of the schedule reuses the last delay.
	Delays []time.Duration
	// MaxAge bounds how long unfinished work may be recovered. Rows older than
	// this are expired instead of delivered.
	MaxAge time.Duration
	// JitterFraction is the +/- fraction applied to each delay, e.g. 0.2 for
	// +/-20%. Zero or negative values select the documented default.
	JitterFraction float64
}

// DefaultRetryPolicy returns the documented policy: 3 attempts, 1s/10s/1m
// delays with +/-20% jitter, and a one-hour maximum age.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts:    DefaultMaxAttempts,
		Delays:         []time.Duration{time.Second, 10 * time.Second, time.Minute},
		MaxAge:         DefaultMaxAge,
		JitterFraction: DefaultJitterFraction,
	}
}

// Normalized fills unset fields with their documented defaults. A zero value
// therefore behaves exactly like DefaultRetryPolicy.
func (p RetryPolicy) Normalized() RetryPolicy {
	normalized := DefaultRetryPolicy()
	if p.MaxAttempts > 0 {
		normalized.MaxAttempts = p.MaxAttempts
	}
	if len(p.Delays) > 0 {
		normalized.Delays = append([]time.Duration(nil), p.Delays...)
	}
	if p.MaxAge > 0 {
		normalized.MaxAge = p.MaxAge
	}
	if p.JitterFraction > 0 {
		normalized.JitterFraction = p.JitterFraction
	}
	return normalized
}

// Delay returns the jittered wait after the given failed attempt (1-based).
// Out-of-range attempt numbers clamp to the first or last schedule entry.
func (p RetryPolicy) Delay(failedAttempt int) time.Duration {
	if len(p.Delays) == 0 {
		return 0
	}

	index := failedAttempt - 1
	if index < 0 {
		index = 0
	}
	if index >= len(p.Delays) {
		index = len(p.Delays) - 1
	}

	delay := p.Delays[index]
	if p.JitterFraction <= 0 {
		return delay
	}

	// rand.Float64 is in [0, 1), so the factor stays within
	// [1-JitterFraction, 1+JitterFraction).
	factor := 1 + p.JitterFraction*(2*rand.Float64()-1)
	return time.Duration(float64(delay) * factor)
}
