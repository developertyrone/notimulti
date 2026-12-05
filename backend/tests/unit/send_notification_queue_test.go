package unit

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/developertyrone/notimulti/internal/api"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/developertyrone/notimulti/tests/testhelpers"
	"github.com/gin-gonic/gin"
)

type recordingQueue struct {
	mu     sync.Mutex
	ids    []int64
	accept bool
}

func (q *recordingQueue) Enqueue(id int64) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.accept {
		q.ids = append(q.ids, id)
	}
	return q.accept
}

func (q *recordingQueue) enqueued() []int64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]int64(nil), q.ids...)
}

func postNotificationToHandler(t *testing.T, handler gin.HandlerFunc, body string) *httptest.ResponseRecorder {
	t.Helper()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/notifications", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	handler(c)
	return w
}

func newSendHandlerForQueueTest(t *testing.T, queue api.NotificationQueue) (gin.HandlerFunc, *storage.Repository, *sql.DB) {
	t.Helper()

	repo, db := setupTestRepository(t)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	registry := providers.NewRegistry()
	if err := registry.Register(&testhelpers.MockProvider{
		IDFunc:   func() string { return "email-queue" },
		TypeFunc: func() string { return "email" },
	}); err != nil {
		t.Fatalf("register provider: %v", err)
	}

	return api.HandleSendNotification(registry, repo, queue), repo, db
}

func TestSendNotificationEnqueuesPersistedID(t *testing.T) {
	queue := &recordingQueue{accept: true}
	handler, repo, _ := newSendHandlerForQueueTest(t, queue)

	w := postNotificationToHandler(t, handler, `{
		"provider_id": "email-queue",
		"recipient": "user@example.com",
		"message": "deliver me"
	}`)

	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body: %s", w.Code, w.Body.String())
	}

	var response map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	idString, _ := response["id"].(string)
	if idString == "" {
		t.Fatal("response id is empty")
	}

	ids := queue.enqueued()
	if len(ids) != 1 {
		t.Fatalf("enqueued ids = %v, want exactly the persisted id", ids)
	}
	entry, err := repo.GetNotificationByID(context.Background(), int(ids[0]))
	if err != nil {
		t.Fatalf("GetNotificationByID: %v", err)
	}
	if entry == nil {
		t.Fatal("enqueued id does not resolve to a persisted row")
	}
	if entry.Status != storage.StatusPending {
		t.Errorf("status = %q, want %q", entry.Status, storage.StatusPending)
	}
}

func TestSendNotificationAcceptsWhenQueueIsFull(t *testing.T) {
	queue := &recordingQueue{accept: false}
	handler, _, db := newSendHandlerForQueueTest(t, queue)

	w := postNotificationToHandler(t, handler, `{
		"provider_id": "email-queue",
		"recipient": "user@example.com",
		"message": "still accepted"
	}`)

	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 even when the queue is full; body: %s", w.Code, w.Body.String())
	}
	if ids := queue.enqueued(); len(ids) != 0 {
		t.Fatalf("enqueued ids = %v, want none when the queue is full", ids)
	}

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM notification_logs WHERE status = ?", storage.StatusPending).Scan(&count); err != nil {
		t.Fatalf("count pending rows: %v", err)
	}
	if count != 1 {
		t.Fatalf("pending rows = %d, want 1 (persisted, left for the scheduler)", count)
	}
}
