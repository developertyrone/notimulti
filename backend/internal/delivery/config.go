package delivery

// Delivery pipeline defaults and bounds. The worker count is overridable with
// QUEUE_WORKERS; the queue capacity is fixed at the documented default.
const (
	// DefaultQueueCapacity bounds the in-memory buffer of pending delivery ids.
	DefaultQueueCapacity = 1024

	// DefaultWorkers is the number of delivery workers started when none is
	// configured.
	DefaultWorkers = 4

	// MinWorkers and MaxWorkers bound QUEUE_WORKERS.
	MinWorkers = 1
	MaxWorkers = 32
)
