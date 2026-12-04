package testhelpers

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/developertyrone/notimulti/internal/auth"
	"github.com/developertyrone/notimulti/internal/providers"
)

const (
	// TestAPIKeyID is the id of the fixed key used by test routers.
	TestAPIKeyID = "test-suite"

	// TestAPIKey is the fixed nm_ key accepted by routers built with
	// NewTestAuthStore. Tests run with authentication enabled (decision A9).
	TestAPIKey = "nm_test_key_0123456789abcdefghijklmnopqrst"
)

// NewTestAuthStore returns a key store loaded with TestAPIKey so contract and
// integration tests exercise the auth middleware with authentication enabled.
func NewTestAuthStore(t *testing.T) *auth.Store {
	t.Helper()
	return NewAuthStore(t, fmt.Sprintf(
		`{"keys":[{"id":%q,"key":%q,"enabled":true}]}`,
		TestAPIKeyID, TestAPIKey,
	))
}

// NewAuthStore writes content to a temporary api-keys.json and returns a
// loaded store. An empty content creates no file, which produces a store with
// zero configured keys (the fail-closed state).
func NewAuthStore(t *testing.T, content string) *auth.Store {
	t.Helper()

	path := filepath.Join(t.TempDir(), auth.KeyFileName)
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write test key file: %v", err)
		}
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	store := auth.NewStore(path, logger)
	if err := store.Reload(); err != nil {
		t.Fatalf("load test key file: %v", err)
	}
	return store
}

// MockProvider is a simple mock implementation for testing
type MockProvider struct {
	IDFunc               func() string
	TypeFunc             func() string
	SendFunc             func(context.Context, *providers.Notification) error
	StatusFunc           func() *providers.ProviderStatus
	CloseFunc            func() error
	GetTestRecipientFunc func() (string, error)
	TestFunc             func(context.Context) error
}

func (m *MockProvider) Send(ctx context.Context, notification *providers.Notification) error {
	if m.SendFunc != nil {
		return m.SendFunc(ctx, notification)
	}
	return nil
}

func (m *MockProvider) GetStatus() *providers.ProviderStatus {
	if m.StatusFunc != nil {
		return m.StatusFunc()
	}
	return &providers.ProviderStatus{Status: providers.StatusActive}
}

func (m *MockProvider) GetID() string {
	if m.IDFunc != nil {
		return m.IDFunc()
	}
	return ""
}

func (m *MockProvider) GetType() string {
	if m.TypeFunc != nil {
		return m.TypeFunc()
	}
	return ""
}

func (m *MockProvider) Close() error {
	if m.CloseFunc != nil {
		return m.CloseFunc()
	}
	return nil
}

func (m *MockProvider) GetTestRecipient() (string, error) {
	if m.GetTestRecipientFunc != nil {
		return m.GetTestRecipientFunc()
	}
	return "test@example.com", nil
}

func (m *MockProvider) Test(ctx context.Context) error {
	if m.TestFunc != nil {
		return m.TestFunc(ctx)
	}
	return nil
}

// NewAuthenticatedRequest builds a request carrying the fixed test API key.
// It returns an error rather than failing the test so goroutines can use it.
func NewAuthenticatedRequest(method, url string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-API-Key", TestAPIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

// DoAuthenticated performs a request with the fixed test API key and fails the
// test on transport errors.
func DoAuthenticated(t *testing.T, method, url string, body io.Reader) *http.Response {
	t.Helper()

	req, err := NewAuthenticatedRequest(method, url, body)
	if err != nil {
		t.Fatalf("build authenticated request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("perform authenticated request: %v", err)
	}
	return resp
}

// SetupTestDB creates a temporary test database
func SetupTestDB(t *testing.T) (*sql.DB, func()) {
	t.Helper()

	dbPath := t.TempDir() + "/test.db"
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("Failed to create test database: %v", err)
	}

	cleanup := func() {
		if err := db.Close(); err != nil {
			t.Fatalf("Failed to close test database: %v", err)
		}
		if err := os.Remove(dbPath); err != nil && !os.IsNotExist(err) {
			t.Fatalf("Failed to remove test database file: %v", err)
		}
	}

	return db, cleanup
}
