package delivery

import "time"

// Delivery pipeline defaults and bounds. The worker count is overridable with
// QUEUE_WORKERS; the retry budget and maximum age with QUEUE_MAX_ATTEMPTS and
// QUEUE_MAX_AGE; the queue capacity is fixed at the documented default.
const (
	// DefaultQueueCapacity bounds the in-memory buffer of pending delivery ids.
	DefaultQueueCapacity = 1024

	// DefaultWorkers is the number of delivery workers started when none is
	// configured.
	DefaultWorkers = 4

	// MinWorkers and MaxWorkers bound QUEUE_WORKERS.
	MinWorkers = 1
	MaxWorkers = 32

	// DefaultMaxAttempts bounds sends made for one notification.
	DefaultMaxAttempts = 3

	// DefaultMaxAge is how old unfinished work may be before it is expired
	// instead of delivered.
	DefaultMaxAge = time.Hour

	// DefaultJitterFraction is the +/- fraction applied to retry delays.
	DefaultJitterFraction = 0.2

	// DefaultSchedulerInterval is how often the due-scan runs.
	DefaultSchedulerInterval = 5 * time.Second

	// DefaultDrainTimeout bounds the graceful worker drain on shutdown.
	DefaultDrainTimeout = 10 * time.Second

	// RecoveryBatchSize bounds how many due rows one scan enqueues. Matching
	// the queue capacity lets a boot refill an empty buffer in one scan.
	RecoveryBatchSize = DefaultQueueCapacity
)
