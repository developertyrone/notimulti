package delivery

import "sync"

// Queue is a bounded, non-blocking in-memory queue of persisted notification
// ids awaiting delivery. Enqueue never blocks: when the buffer is full the id
// is skipped and the notification stays pending for the scheduler's due-scan.
//
// The queue also tracks ids that are buffered or in flight. A duplicate id
// (for example a handler enqueue followed by a scheduler scan, or two recovery
// scans racing) is rejected until the worker finishes the attempt, so a slow
// provider cannot receive two concurrent sends for one notification.
type Queue struct {
	mu      sync.Mutex
	ids     chan int64
	tracked map[int64]struct{}
	closed  bool
}

// NewQueue returns a queue with the given capacity. A non-positive capacity
// falls back to DefaultQueueCapacity.
func NewQueue(capacity int) *Queue {
	if capacity <= 0 {
		capacity = DefaultQueueCapacity
	}
	return &Queue{
		ids:     make(chan int64, capacity),
		tracked: make(map[int64]struct{}),
	}
}

// Enqueue offers an id to the queue without blocking. It reports whether the
// id was accepted; false means the buffer is full, the id is already buffered
// or in flight, or the queue is closed.
func (q *Queue) Enqueue(id int64) bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	if q.closed {
		return false
	}
	if _, ok := q.tracked[id]; ok {
		return false
	}

	select {
	case q.ids <- id:
		q.tracked[id] = struct{}{}
		return true
	default:
		return false
	}
}

// Done releases an id after its attempt has finished, allowing a later retry
// or recovery scan to enqueue it again.
func (q *Queue) Done(id int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.tracked, id)
}

// Close stops intake and closes the id channel so workers drain buffered ids
// and exit. It is idempotent, and an Enqueue racing with Close is rejected
// rather than panicking.
func (q *Queue) Close() {
	q.mu.Lock()
	defer q.mu.Unlock()

	if q.closed {
		return
	}
	q.closed = true
	close(q.ids)
}

func (q *Queue) receive() <-chan int64 {
	return q.ids
}
