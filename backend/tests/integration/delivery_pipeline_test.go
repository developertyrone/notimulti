package integration

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/api"
	"github.com/developertyrone/notimulti/internal/delivery"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/developertyrone/notimulti/tests/testhelpers"
)

// concurrencyProvider records how many Send calls overlap and can hold every
// call at a barrier until the test releases it.
type concurrencyProvider struct {
	id string

	mu          sync.Mutex
	inFlight    int
	peak        int
	calls       int
	recipients  []string
	started     chan struct{}
	release     chan struct{}
	blockOnSend bool
}

func newConcurrencyProvider(id string, blockOnSend bool) *concurrencyProvider {
	return &concurrencyProvider{
		id:          id,
		started:     make(chan struct{}, 10000),
		release:     make(chan struct{}),
		blockOnSend: blockOnSend,
	}
}

func (p *concurrencyProvider) Send(ctx context.Context, notification *providers.Notification) error {
	p.mu.Lock()
	p.inFlight++
	p.calls++
	p.recipients = append(p.recipients, notification.Recipient)
	if p.inFlight > p.peak {
		p.peak = p.inFlight
	}
	p.mu.Unlock()

	p.started <- struct{}{}

	if p.blockOnSend {
		select {
		case <-p.release:
		case <-ctx.Done():
			p.mu.Lock()
			p.inFlight--
			p.mu.Unlock()
			return ctx.Err()
		}
	}

	p.mu.Lock()
	p.inFlight--
	p.mu.Unlock()
	return nil
}

func (p *concurrencyProvider) GetStatus() *providers.ProviderStatus {
	return &providers.ProviderStatus{Status: providers.StatusActive, LastUpdated: time.Now()}
}

func (p *concurrencyProvider) GetID() string { return p.id }

func (p *concurrencyProvider) GetType() string { return "test" }

func (p *concurrencyProvider) Close() error { return nil }

func (p *concurrencyProvider) GetTestRecipient() (string, error) { return "test@example.com", nil }

func (p *concurrencyProvider) Test(context.Context) error { return nil }

func (p *concurrencyProvider) stats() (calls, peak int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls, p.peak
}

type deliveryTestEnv struct {
	server   *httptest.Server
	repo     *storage.Repository
	db       *storage.DB
	pipeline *delivery.Pipeline
}

func setupDeliveryTestEnv(t *testing.T, provider providers.Provider, workers, capacity int) *deliveryTestEnv {
	t.Helper()

	db, err := storage.InitDB(filepath.Join(t.TempDir(), "delivery-pipeline.db"))
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}

	repo := storage.NewRepository(db.GetConn())
	registry := providers.NewRegistry()
	if err := registry.Register(provider); err != nil {
		t.Fatalf("register provider: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:  workers,
		Capacity: capacity,
		Logger:   logger,
		// These tests cover queue/worker behaviour; keep the due-scan out of
		// the way so a slow run cannot deliver a row the test expects pending.
		SchedulerInterval: time.Hour,
	})
	pipeline.Start(context.Background())

	router := api.SetupRouter(registry, repo, pipeline, "dev", testhelpers.NewTestAuthStore(t), false)
	server := httptest.NewServer(router)

	env := &deliveryTestEnv{server: server, repo: repo, db: db, pipeline: pipeline}

	var once sync.Once
	t.Cleanup(func() {
		once.Do(func() {
			server.Close()
			pipeline.Stop()
			if closeErr := db.Close(); closeErr != nil {
				t.Errorf("close database: %v", closeErr)
			}
		})
	})
	return env
}

// close releases the environment early; the registered cleanup repeats these
// idempotent calls safely.
func (e *deliveryTestEnv) close() {
	e.server.Close()
	e.pipeline.Stop()
	_ = e.db.Close()
}

func postDeliveryNotification(t *testing.T, server *httptest.Server, recipient, message string) int64 {
	t.Helper()

	body, err := json.Marshal(map[string]interface{}{
		"provider_id": "delivery-worker",
		"recipient":   recipient,
		"message":     message,
	})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}

	resp := testhelpers.DoAuthenticated(t, http.MethodPost, server.URL+"/api/v1/notifications", bytes.NewReader(body))
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Fatalf("close POST response: %v", closeErr)
		}
	}()

	if resp.StatusCode != http.StatusCreated {
		payload, _ := io.ReadAll(resp.Body)
		t.Fatalf("POST status = %d, want 201; body: %s", resp.StatusCode, payload)
	}

	var created map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode POST response: %v", err)
	}
	idString, _ := created["id"].(string)
	id, err := strconv.ParseInt(idString, 10, 64)
	if err != nil {
		t.Fatalf("response id %q is not a row id: %v", idString, err)
	}
	return id
}

func waitForNotificationStatus(t *testing.T, repo *storage.Repository, id int64, want string) *storage.NotificationLogEntry {
	t.Helper()

	deadline := time.Now().Add(15 * time.Second)
	for {
		entry, err := repo.GetNotificationByID(context.Background(), int(id))
		if err != nil {
			t.Fatalf("GetNotificationByID(%d): %v", id, err)
		}
		if entry == nil {
			t.Fatalf("notification %d disappeared", id)
		}
		if entry.Status == want {
			return entry
		}
		if time.Now().After(deadline) {
			t.Fatalf("notification %d status = %q after 15s, want %q", id, entry.Status, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitForRowCount(t *testing.T, db *sql.DB, query string, want int) {
	t.Helper()

	deadline := time.Now().Add(20 * time.Second)
	for {
		var got int
		if err := db.QueryRow(query).Scan(&got); err != nil {
			t.Fatalf("count rows: %v", err)
		}
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("row count = %d after 20s, want %d", got, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitForProviderCalls(t *testing.T, provider *concurrencyProvider, want int) {
	t.Helper()

	deadline := time.Now().Add(15 * time.Second)
	for {
		calls, _ := provider.stats()
		if calls == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("provider Send calls = %d after 15s, want %d", calls, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitForGoroutines(t *testing.T, baseline int, timeout time.Duration) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= baseline {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("goroutine leak: baseline = %d, current = %d", baseline, runtime.NumGoroutine())
}

func TestDeliveryBurstOf100RespectsWorkerConcurrency(t *testing.T) {
	const (
		notificationCount = 100
		workers           = 4
	)

	provider := newConcurrencyProvider("delivery-worker", true)
	env := setupDeliveryTestEnv(t, provider, workers, delivery.DefaultQueueCapacity)

	// Fill the worker pool first: every Send blocks at the barrier, so the
	// remaining requests can only be buffered.
	for i := 0; i < workers; i++ {
		postDeliveryNotification(t, env.server, fmt.Sprintf("burst-%d@example.com", i), "burst")
	}
	for i := 0; i < workers; i++ {
		select {
		case <-provider.started:
		case <-time.After(10 * time.Second):
			t.Fatalf("only %d of %d workers reached the provider", i, workers)
		}
	}

	if _, peak := provider.stats(); peak != workers {
		t.Fatalf("peak provider concurrency = %d while saturated, want %d", peak, workers)
	}

	for i := workers; i < notificationCount; i++ {
		postDeliveryNotification(t, env.server, fmt.Sprintf("burst-%d@example.com", i), "burst")
	}

	// Posting 100 must never open more than the worker count of upstream calls.
	if calls, peak := provider.stats(); calls != workers || peak != workers {
		t.Fatalf("provider calls/peak = %d/%d while the queue holds the rest, want %d/%d", calls, peak, workers, workers)
	}

	close(provider.release)
	waitForProviderCalls(t, provider, notificationCount)
	waitForRowCount(t, env.db.GetConn(),
		`SELECT COUNT(*) FROM notification_logs WHERE status IN ('sent', 'failed')`,
		notificationCount)

	rows, err := env.db.GetConn().Query(
		`SELECT status, attempts, delivered_at FROM notification_logs ORDER BY id`)
	if err != nil {
		t.Fatalf("query terminal rows: %v", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var terminal int
	for rows.Next() {
		var status string
		var attempts int
		var deliveredAt storage.NullString
		if err := rows.Scan(&status, &attempts, &deliveredAt); err != nil {
			t.Fatalf("scan terminal row: %v", err)
		}
		terminal++
		if status != storage.StatusSent {
			t.Errorf("status = %q, want %q for every delivered row", status, storage.StatusSent)
		}
		if attempts != 1 {
			t.Errorf("attempts = %d, want exactly 1 for a first-attempt delivery", attempts)
		}
		if !deliveredAt.Valid {
			t.Error("delivered_at is NULL for a sent row")
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate terminal rows: %v", err)
	}
	if terminal != notificationCount {
		t.Fatalf("terminal rows = %d, want %d", terminal, notificationCount)
	}

	calls, peak := provider.stats()
	if peak != workers {
		t.Fatalf("peak provider concurrency = %d after the burst, want exactly %d", peak, workers)
	}

	t.Logf("burst evidence: notifications=%d workers=%d provider_calls=%d peak_concurrency=%d terminal_rows=%d min_attempts=1",
		notificationCount, workers, calls, peak, terminal)
}

func TestDeliveryFullQueueStillAcceptsRequest(t *testing.T) {
	provider := newConcurrencyProvider("delivery-worker", true)
	env := setupDeliveryTestEnv(t, provider, 1, 1)

	firstID := postDeliveryNotification(t, env.server, "first@example.com", "first")
	select {
	case <-provider.started:
	case <-time.After(10 * time.Second):
		t.Fatal("the single worker never started the first delivery")
	}

	// The worker is blocked in Send, so the capacity-1 buffer takes exactly one
	// more id; the third request must be accepted with its enqueue skipped.
	secondID := postDeliveryNotification(t, env.server, "second@example.com", "second")
	thirdID := postDeliveryNotification(t, env.server, "third@example.com", "third")

	close(provider.release)

	waitForNotificationStatus(t, env.repo, firstID, storage.StatusSent)
	waitForNotificationStatus(t, env.repo, secondID, storage.StatusSent)

	// The skipped row must still exist and be pending before the due-scan runs.
	skipped, err := env.repo.GetNotificationByID(context.Background(), int(thirdID))
	if err != nil {
		t.Fatalf("GetNotificationByID(%d): %v", thirdID, err)
	}
	if skipped == nil {
		t.Fatal("notification skipped by the full queue was lost")
	}
	if skipped.Status != storage.StatusPending {
		t.Fatalf("skipped notification status = %q, want %q", skipped.Status, storage.StatusPending)
	}
	if skipped.Attempts != 0 {
		t.Fatalf("skipped notification attempts = %d, want 0", skipped.Attempts)
	}

	if calls, _ := provider.stats(); calls != 2 {
		t.Fatalf("provider Send calls = %d, want 2 (the skipped row must not be sent)", calls)
	}

	var persisted int
	if err := env.db.GetConn().QueryRow(
		`SELECT COUNT(*) FROM notification_logs WHERE id = ? AND message = ?`, thirdID, "third").Scan(&persisted); err != nil {
		t.Fatalf("query skipped row: %v", err)
	}
	if persisted != 1 {
		t.Fatal("skipped notification was not persisted")
	}

	// One scheduler tick must pick the skipped row up from the due-scan and
	// deliver it; the full queue only defers work, it never drops it.
	stats, err := env.pipeline.Tick(context.Background())
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if stats.Recovered != 1 {
		t.Fatalf("tick recovered = %d, want 1 (the skipped row)", stats.Recovered)
	}
	delivered := waitForNotificationStatus(t, env.repo, thirdID, storage.StatusSent)
	if delivered.Attempts != 1 {
		t.Fatalf("delivered skipped row attempts = %d, want 1", delivered.Attempts)
	}
	if !delivered.DeliveredAt.Valid {
		t.Error("delivered_at is NULL for the delivered skipped row")
	}
	waitForProviderCalls(t, provider, 3)

	calls, _ := provider.stats()
	t.Logf("full-queue evidence: third_request_status=201 skipped_row_id=%d pre_tick=pending/0 tick_recovered=%d final_status=%s provider_calls=%d",
		thirdID, stats.Recovered, delivered.Status, calls)
}

func TestDeliveryPipelineNoGoroutineGrowthUnderSustainedLoad(t *testing.T) {
	const load = 200

	provider := newConcurrencyProvider("delivery-worker", false)
	env := setupDeliveryTestEnv(t, provider, 4, delivery.DefaultQueueCapacity)

	baseline := runtime.NumGoroutine()

	for i := 0; i < load; i++ {
		postDeliveryNotification(t, env.server, fmt.Sprintf("leak-%d@example.com", i), "sustained load")
	}

	waitForRowCount(t, env.db.GetConn(),
		`SELECT COUNT(*) FROM notification_logs WHERE status = 'sent' AND attempts >= 1`,
		load)

	if calls, peak := provider.stats(); calls != load {
		t.Fatalf("provider Send calls = %d, want %d", calls, load)
	} else if peak > 4 {
		t.Fatalf("peak provider concurrency = %d, want <= 4 workers", peak)
	}

	env.close()
	waitForGoroutines(t, baseline, 10*time.Second)

	t.Logf("leak evidence: notifications=%d workers=4 goroutines_baseline=%d goroutines_after_stop=%d",
		load, baseline, runtime.NumGoroutine())
}
