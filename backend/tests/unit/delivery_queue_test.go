package unit

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/delivery"
)

func TestQueueEnqueueIsBoundedAndNonBlocking(t *testing.T) {
	tests := []struct {
		name     string
		capacity int
		ids      []int64
		want     []bool
	}{
		{
			name:     "accepts up to capacity then skips",
			capacity: 2,
			ids:      []int64{1, 2, 3, 4},
			want:     []bool{true, true, false, false},
		},
		{
			name:     "capacity of one accepts exactly one",
			capacity: 1,
			ids:      []int64{10, 11},
			want:     []bool{true, false},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			queue := delivery.NewQueue(tt.capacity)

			for i, id := range tt.ids {
				if got := queue.Enqueue(id); got != tt.want[i] {
					t.Fatalf("Enqueue(%d) = %v, want %v", id, got, tt.want[i])
				}
			}
		})
	}
}

func TestQueueEnqueueDoesNotBlockWhenFull(t *testing.T) {
	queue := delivery.NewQueue(1)
	if !queue.Enqueue(1) {
		t.Fatal("first Enqueue returned false on an empty queue")
	}

	done := make(chan bool, 1)
	go func() {
		done <- queue.Enqueue(2)
	}()

	select {
	case accepted := <-done:
		if accepted {
			t.Fatal("Enqueue on a full queue returned true")
		}
	case <-time.After(time.Second):
		t.Fatal("Enqueue blocked on a full queue")
	}
}

func TestQueueConcurrentEnqueuesAdmitExactlyCapacity(t *testing.T) {
	const (
		capacity  = 10
		producers = 100
	)

	queue := delivery.NewQueue(capacity)

	var accepted int64
	var wg sync.WaitGroup
	for i := 0; i < producers; i++ {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			if queue.Enqueue(id) {
				atomic.AddInt64(&accepted, 1)
			}
		}(int64(i))
	}
	wg.Wait()

	if got := int(atomic.LoadInt64(&accepted)); got != capacity {
		t.Fatalf("accepted = %d, want exactly the queue capacity %d", got, capacity)
	}
}
