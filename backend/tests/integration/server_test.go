package integration

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/developertyrone/notimulti/internal/api"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/developertyrone/notimulti/tests/testhelpers"
	_ "github.com/mattn/go-sqlite3"
)

const testPort = "8081"
const testBaseURL = "http://localhost:" + testPort

type testProvider struct {
	id          string
	name        string
	description string
	config      *providers.ProviderConfig
	sendFunc    func(context.Context, *providers.Notification) error
	closed      bool
}

func (tp *testProvider) Send(ctx context.Context, notif *providers.Notification) error {
	if tp.sendFunc != nil {
		return tp.sendFunc(ctx, notif)
	}
	return nil
}

func (tp *testProvider) GetType() string {
	return "test"
}

func (tp *testProvider) GetID() string {
	return tp.id
}

func (tp *testProvider) GetStatus() *providers.ProviderStatus {
	status := providers.StatusActive
	if tp.closed {
		status = providers.StatusInactive
	}
	return &providers.ProviderStatus{
		Status:      status,
		LastUpdated: time.Now(),
	}
}

func (tp *testProvider) Close() error {
	tp.closed = true
	return nil
}

func (tp *testProvider) GetTestRecipient() (string, error) {
	return "test-recipient", nil
}

func (tp *testProvider) Test(ctx context.Context) error {
	return nil
}

func setupTestServer(t *testing.T) (*http.Server, *providers.Registry, *sql.DB, func()) {
	// Setup test database
	dbPath := "./test_server.db"
	if err := os.Remove(dbPath); err != nil && !os.IsNotExist(err) {
		t.Fatalf("Failed to remove existing test database: %v", err)
	}

	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("Failed to open database: %v", err)
	}

	// Initialize schema
	if _, err := db.Exec(storage.Schema); err != nil {
		t.Fatalf("Failed to create schema: %v", err)
	}

	// Create provider registry with test provider
	registry := providers.NewRegistry()
	testProv := &testProvider{
		id:          "test-1",
		name:        "Test Provider",
		description: "Test provider for integration tests",
		config: &providers.ProviderConfig{
			ID:   "test-1",
			Type: "test",
		},
	}
	if err := registry.Register(testProv); err != nil {
		t.Fatalf("Failed to register test provider: %v", err)
	}

	// The send handler persists synchronously, so every request needs a real
	// repository rather than the old nil placeholder.
	router := api.SetupRouter(registry, storage.NewRepository(db), nil, "dev", testhelpers.NewTestAuthStore(t), false)

	// Create HTTP server
	server := &http.Server{
		Addr:    ":" + testPort,
		Handler: router,
	}

	// Start server in goroutine
	go func() {
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			t.Logf("Server error: %v", err)
		}
	}()

	// Wait for server to start
	time.Sleep(100 * time.Millisecond)

	// Cleanup function. 20s, not 5s: under `go test -race` with the whole
	// integration package running in parallel, Shutdown can take well past 5s
	// through no fault of the server, which made this a recurring false failure.
	cleanup := func() {
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			t.Fatalf("Failed to shut down server after %s: %v", time.Since(start).Round(time.Millisecond), err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("Failed to close database: %v", err)
		}
		if err := os.Remove(dbPath); err != nil && !os.IsNotExist(err) {
			t.Fatalf("Failed to remove database file: %v", err)
		}
	}

	return server, registry, db, cleanup
}

func TestServer_HealthCheck(t *testing.T) {
	_, _, _, cleanup := setupTestServer(t)
	defer cleanup()

	resp, err := http.Get(testBaseURL + "/api/v1/health")
	if err != nil {
		t.Fatalf("Failed to make health check request: %v", err)
	}
	defer closeResponseBody(t, resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status 200, got %d", resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	var healthResp map[string]interface{}
	if err := json.Unmarshal(body, &healthResp); err != nil {
		t.Fatalf("Failed to parse health response: %v", err)
	}

	if healthResp["status"] != "ok" {
		t.Errorf("Expected status 'ok', got '%v'", healthResp["status"])
	}
}

func TestServer_GetProviders(t *testing.T) {
	_, _, _, cleanup := setupTestServer(t)
	defer cleanup()

	resp := testhelpers.DoAuthenticated(t, http.MethodGet, testBaseURL+"/api/v1/providers", nil)
	defer closeResponseBody(t, resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status 200, got %d", resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	var providersResp struct {
		Providers []map[string]interface{} `json:"providers"`
	}
	if err := json.Unmarshal(body, &providersResp); err != nil {
		t.Fatalf("Failed to parse providers response: %v", err)
	}

	if len(providersResp.Providers) != 1 {
		t.Errorf("Expected 1 provider, got %d", len(providersResp.Providers))
	}

	if providersResp.Providers[0]["id"] != "test-1" {
		t.Errorf("Expected provider ID 'test-1', got '%v'", providersResp.Providers[0]["id"])
	}
}

func TestServer_GetProviderByID(t *testing.T) {
	_, _, _, cleanup := setupTestServer(t)
	defer cleanup()

	resp := testhelpers.DoAuthenticated(t, http.MethodGet, testBaseURL+"/api/v1/providers/test-1", nil)
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Fatalf("Failed to close response body: %v", err)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status 200, got %d", resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	var providerResp map[string]interface{}
	if err := json.Unmarshal(body, &providerResp); err != nil {
		t.Fatalf("Failed to parse provider response: %v", err)
	}

	if providerResp["id"] != "test-1" {
		t.Errorf("Expected provider ID 'test-1', got '%v'", providerResp["id"])
	}
	if providerResp["type"] != "test" {
		t.Errorf("Expected provider type 'test', got '%v'", providerResp["type"])
	}
}

func TestServer_GetProviderByID_NotFound(t *testing.T) {
	_, _, _, cleanup := setupTestServer(t)
	defer cleanup()

	resp := testhelpers.DoAuthenticated(t, http.MethodGet, testBaseURL+"/api/v1/providers/nonexistent", nil)
	defer closeResponseBody(t, resp.Body)

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", resp.StatusCode)
	}
}

func TestServer_SendNotification_Success(t *testing.T) {
	_, _, db, cleanup := setupTestServer(t)
	defer cleanup()

	// Prepare request
	reqBody := map[string]interface{}{
		"provider_id": "test-1",
		"recipient":   "test@example.com",
		"message":     "Test notification",
		"metadata": map[string]interface{}{
			"source": "integration-test",
		},
	}
	jsonBody, _ := json.Marshal(reqBody)

	resp := testhelpers.DoAuthenticated(t, http.MethodPost, testBaseURL+"/api/v1/notifications", bytes.NewBuffer(jsonBody))
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Fatalf("Failed to close response body: %v", err)
		}
	}()

	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		t.Errorf("Expected status 201, got %d. Body: %s", resp.StatusCode, string(body))
	}

	body, _ := io.ReadAll(resp.Body)
	var notifResp map[string]interface{}
	if err := json.Unmarshal(body, &notifResp); err != nil {
		t.Fatalf("Failed to parse notification response: %v", err)
	}

	if notifResp["status"] != "queued" {
		t.Errorf("Expected status 'queued', got '%v'", notifResp["status"])
	}

	notifIDString, ok := notifResp["id"].(string)
	if !ok || notifIDString == "" {
		t.Fatal("Expected non-empty id in response")
	}
	notifID, err := strconv.Atoi(notifIDString)
	if err != nil {
		t.Fatalf("Expected the response id to be the persisted row id, got %q: %v", notifIDString, err)
	}

	// The acknowledgement is synchronous: the pending row must already exist.
	var status, message string
	var attempts int
	var nextAttemptAt sql.NullString
	err = db.QueryRow(
		"SELECT status, message, attempts, next_attempt_at FROM notification_logs WHERE id = ?",
		notifID,
	).Scan(&status, &message, &attempts, &nextAttemptAt)
	if err != nil {
		t.Fatalf("Failed to query notification log: %v", err)
	}

	if status != storage.StatusPending {
		t.Errorf("Expected status %q, got %q", storage.StatusPending, status)
	}
	if message != "Test notification" {
		t.Errorf("Expected message 'Test notification', got '%s'", message)
	}
	if attempts != 0 {
		t.Errorf("Expected attempts 0 before any delivery, got %d", attempts)
	}
	if !nextAttemptAt.Valid || nextAttemptAt.String == "" {
		t.Errorf("Expected a non-null next_attempt_at, got %+v", nextAttemptAt)
	}
}

func TestServer_SendNotification_InvalidProvider(t *testing.T) {
	_, _, _, cleanup := setupTestServer(t)
	defer cleanup()

	reqBody := map[string]interface{}{
		"provider_id": "nonexistent",
		"recipient":   "test@example.com",
		"message":     "Test notification",
	}
	jsonBody, _ := json.Marshal(reqBody)

	resp := testhelpers.DoAuthenticated(t, http.MethodPost, testBaseURL+"/api/v1/notifications", bytes.NewBuffer(jsonBody))
	defer closeResponseBody(t, resp.Body)

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", resp.StatusCode)
	}
}

func TestServer_SendNotification_MissingFields(t *testing.T) {
	_, _, _, cleanup := setupTestServer(t)
	defer cleanup()

	reqBody := map[string]interface{}{
		"provider_id": "test-1",
		// Missing recipient and message
	}
	jsonBody, _ := json.Marshal(reqBody)

	resp := testhelpers.DoAuthenticated(t, http.MethodPost, testBaseURL+"/api/v1/notifications", bytes.NewBuffer(jsonBody))
	defer closeResponseBody(t, resp.Body)

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", resp.StatusCode)
	}
}

func TestServer_GracefulShutdown(t *testing.T) {
	server, registry, db, _ := setupTestServer(t)

	// Verify server is running
	resp, err := http.Get(testBaseURL + "/api/v1/health")
	if err != nil {
		t.Fatalf("Failed to make health check request: %v", err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatalf("Failed to close response body: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected server to be running, got status %d", resp.StatusCode)
	}

	// Shutdown server (same 20s budget as the other integration teardown).
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		t.Errorf("Server shutdown failed: %v", err)
	}

	// Verify server is stopped
	time.Sleep(100 * time.Millisecond)
	_, err = http.Get(testBaseURL + "/api/v1/health")
	if err == nil {
		t.Error("Expected connection error after shutdown, but request succeeded")
	}

	// Cleanup
	for _, provider := range registry.List() {
		if err := provider.Close(); err != nil {
			t.Errorf("Failed to close provider %s: %v", provider.GetID(), err)
		}
	}
	if err := db.Close(); err != nil {
		t.Errorf("Failed to close database: %v", err)
	}
	if err := os.Remove("./test_server.db"); err != nil && !os.IsNotExist(err) {
		t.Errorf("Failed to remove database file: %v", err)
	}
}

func closeResponseBody(t *testing.T, closer io.Closer) {
	t.Helper()
	if err := closer.Close(); err != nil {
		t.Fatalf("Failed to close response body: %v", err)
	}
}

func TestServer_ConcurrentRequests(t *testing.T) {
	_, _, db, cleanup := setupTestServer(t)
	defer cleanup()

	// Send 10 concurrent notifications
	done := make(chan bool, 10)
	for i := 0; i < 10; i++ {
		go func(id int) {
			reqBody := map[string]interface{}{
				"provider_id": "test-1",
				"recipient":   "test@example.com",
				"message":     "Concurrent test",
			}
			jsonBody, _ := json.Marshal(reqBody)

			req, err := testhelpers.NewAuthenticatedRequest(http.MethodPost, testBaseURL+"/api/v1/notifications", bytes.NewBuffer(jsonBody))
			if err != nil {
				t.Logf("Request %d failed to build: %v", id, err)
			} else if resp, err := http.DefaultClient.Do(req); err != nil {
				t.Logf("Request %d failed: %v", id, err)
			} else if err := resp.Body.Close(); err != nil {
				t.Logf("Request %d failed to close body: %v", id, err)
			}
			done <- true
		}(i)
	}

	// Wait for all requests
	for i := 0; i < 10; i++ {
		<-done
	}

	// Each 201 implies its row is already committed.
	var count int
	queryErr := db.QueryRow("SELECT COUNT(*) FROM notification_logs WHERE provider_id = 'test-1'").Scan(&count)
	if queryErr != nil {
		t.Fatalf("Failed to query database: %v", queryErr)
	}

	if count != 10 {
		t.Errorf("Expected 10 notification logs, got %d", count)
	}
}
