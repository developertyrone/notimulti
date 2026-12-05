package delivery

// Queue is a bounded, non-blocking in-memory queue of persisted notification
// ids awaiting delivery. Enqueue never blocks: when the buffer is full the id
// is skipped and the notification stays pending for the scheduler's due-scan.
type Queue struct {
	ids chan int64
}

// NewQueue returns a queue with the given capacity. A non-positive capacity
// falls back to DefaultQueueCapacity.
func NewQueue(capacity int) *Queue {
	if capacity <= 0 {
		capacity = DefaultQueueCapacity
	}
	return &Queue{ids: make(chan int64, capacity)}
}

// Enqueue offers an id to the queue without blocking. It reports whether the
// id was accepted; false means the buffer is full and the caller should leave
// the notification for the scheduler.
func (q *Queue) Enqueue(id int64) bool {
	select {
	case q.ids <- id:
		return true
	default:
		return false
	}
}

func (q *Queue) receive() <-chan int64 {
	return q.ids
}
