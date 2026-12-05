package unit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/developertyrone/notimulti/internal/api"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/developertyrone/notimulti/tests/testhelpers"
	"github.com/gin-gonic/gin"
)

func TestProviderTestPersistsTestEntrySynchronously(t *testing.T) {
	tests := []struct {
		name       string
		testErr    error
		wantStatus string
		wantError  bool
	}{
		{
			name:       "successful test",
			wantStatus: storage.StatusSent,
		},
		{
			name:       "failed test",
			testErr:    errors.New("provider unreachable"),
			wantStatus: storage.StatusFailed,
			wantError:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, db := setupTestRepository(t)
			defer closeSQLDB(t, db)

			registry := providers.NewRegistry()
			if err := registry.Register(&testhelpers.MockProvider{
				IDFunc:   func() string { return "telegram-test-log" },
				TypeFunc: func() string { return "telegram" },
				TestFunc: func(context.Context) error { return tt.testErr },
			}); err != nil {
				t.Fatalf("register provider: %v", err)
			}

			handler := api.HandleTestProvider(registry, repo)

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/providers/telegram-test-log/test", nil)
			c.Params = gin.Params{{Key: "id", Value: "telegram-test-log"}}

			handler(c)

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
			}

			var isTest int
			var status, providerType string
			var attempts int
			var errorMessage, deliveredAt storage.NullString
			err := db.QueryRow(`SELECT is_test, status, provider_type, attempts, error_message, delivered_at
				FROM notification_logs WHERE provider_id = ?`, "telegram-test-log").
				Scan(&isTest, &status, &providerType, &attempts, &errorMessage, &deliveredAt)
			if err != nil {
				t.Fatalf("query test log row: %v", err)
			}

			if isTest != 1 {
				t.Errorf("is_test = %d, want 1", isTest)
			}
			if status != tt.wantStatus {
				t.Errorf("status = %q, want %q", status, tt.wantStatus)
			}
			if providerType != "telegram" {
				t.Errorf("provider_type = %q, want telegram", providerType)
			}
			if attempts != 1 {
				t.Errorf("attempts = %d, want 1", attempts)
			}
			if tt.wantError {
				if errorMessage.String != tt.testErr.Error() {
					t.Errorf("error_message = %q, want %q", errorMessage.String, tt.testErr.Error())
				}
				if deliveredAt.Valid {
					t.Errorf("delivered_at = %+v, want NULL on failure", deliveredAt)
				}
			} else if !deliveredAt.Valid {
				t.Error("delivered_at is NULL, want a timestamp on success")
			}
		})
	}
}
