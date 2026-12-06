package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/developertyrone/notimulti/internal/logging"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/gin-gonic/gin"
)

// NotificationRequest represents the incoming notification request
type NotificationRequest struct {
	ProviderID string                 `json:"provider_id" binding:"required"`
	Recipient  string                 `json:"recipient" binding:"required"`
	Message    string                 `json:"message" binding:"required"`
	Subject    string                 `json:"subject,omitempty"`
	Metadata   map[string]interface{} `json:"metadata,omitempty"`
	Priority   string                 `json:"priority,omitempty"`
}

// NotificationResponse represents the response after sending a notification
type NotificationResponse struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	Timestamp time.Time `json:"timestamp"`
	Message   string    `json:"message,omitempty"`
}

// HealthResponse represents the health check response
type HealthResponse struct {
	Status    string    `json:"status"`
	Version   string    `json:"version"`
	Timestamp time.Time `json:"timestamp"`
}

// NotificationQueue accepts persisted notification ids for asynchronous
// delivery. Enqueue must not block; false means the buffer is full and the
// caller leaves the notification for the scheduler's due-scan.
type NotificationQueue interface {
	Enqueue(id int64) bool
}

// HandleSendNotification handles POST /api/v1/notifications. The notification
// row is committed synchronously before the 201 is written; delivery is owned
// by the durable queue, not by this request.
func HandleSendNotification(registry *providers.Registry, repo *storage.Repository, queue NotificationQueue) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req NotificationRequest

		// Bind JSON
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error":   "invalid request body",
				"details": err.Error(),
			})
			return
		}

		// Validate request
		validationErrors := ValidateNotificationRequest(&req)
		if len(validationErrors) > 0 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error":   "validation failed",
				"details": validationErrors,
			})
			return
		}

		// Get provider from registry
		provider, err := registry.Get(req.ProviderID)
		if err != nil || provider == nil {
			c.JSON(http.StatusNotFound, gin.H{
				"error": fmt.Sprintf("provider not found: %s", req.ProviderID),
			})
			return
		}

		timestamp := time.Now()
		notification := &providers.Notification{
			ProviderID: req.ProviderID,
			Recipient:  req.Recipient,
			Message:    req.Message,
			Subject:    req.Subject,
			Metadata:   req.Metadata,
			Priority:   req.Priority,
			Timestamp:  timestamp,
		}

		// Persist before acknowledging. A nil error means the row is committed
		// and the id may be returned to the caller.
		id, err := repo.InsertPendingNotification(c.Request.Context(), notification, provider.GetType())
		if err != nil {
			logging.LogWithContext(c.Request.Context()).Error("Failed to persist notification",
				"provider_id", req.ProviderID,
				"error", err,
			)
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "failed to persist notification",
			})
			return
		}

		// Queue pressure never rejects a request: the row is already durable,
		// so a full buffer simply defers delivery to the scheduler's due-scan.
		if queue != nil && !queue.Enqueue(id) {
			logging.LogWithContext(c.Request.Context()).Warn("Delivery queue full; notification remains pending for the scheduler",
				"notification_id", id,
				"provider_id", req.ProviderID,
			)
		}

		c.JSON(http.StatusCreated, NotificationResponse{
			ID:        strconv.FormatInt(id, 10),
			Status:    "queued",
			Timestamp: timestamp,
			Message:   "notification queued for delivery",
		})
	}
}

// HandleHealthCheck handles GET /api/v1/health. version is the build version
// injected via ldflags (see cmd/server); it defaults to "dev".
func HandleHealthCheck(version string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, HealthResponse{
			Status:    "ok",
			Version:   version,
			Timestamp: time.Now(),
		})
	}
}

// HandleGetProviders handles GET /api/v1/providers
func HandleGetProviders(registry *providers.Registry) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Read from the registry cache only: live probes are the background
		// refresh loop's job, not the dashboard polling path.
		providersList := registry.ListCached()
		response := make([]gin.H, len(providersList))

		for i, cached := range providersList {
			status := cached.Status
			summary := gin.H{
				"id":           cached.ID,
				"type":         cached.Type,
				"status":       status.Status,
				"last_updated": status.LastUpdated,
			}

			// Include error message if present
			if status.ErrorMessage != "" {
				summary["error_message"] = status.ErrorMessage
			}

			// T056: Include last test metadata
			if status.LastTestAt != nil {
				summary["last_test_at"] = status.LastTestAt.Format(time.RFC3339)
			}
			if status.LastTestStatus != "" {
				summary["last_test_status"] = status.LastTestStatus
			}

			// Expose staleness without triggering a probe.
			if !cached.CheckedAt.IsZero() {
				summary["status_checked_at"] = cached.CheckedAt.Format(time.RFC3339)
			}

			response[i] = summary
		}

		c.JSON(http.StatusOK, gin.H{
			"providers": response,
			"count":     len(response),
		})
	}
}

// HandleGetProvider handles GET /api/v1/providers/:id
func HandleGetProvider(registry *providers.Registry) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		cached, err := registry.CachedStatus(id)

		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{
				"error": fmt.Sprintf("provider not found: %s", id),
			})
			return
		}

		status := cached.Status

		response := gin.H{
			"id":              cached.ID,
			"type":            cached.Type,
			"status":          status.Status,
			"last_updated":    status.LastUpdated,
			"config_checksum": status.ConfigChecksum,
		}

		// Include error message if present
		if status.ErrorMessage != "" {
			response["error_message"] = status.ErrorMessage
		}

		// Expose staleness without triggering a probe.
		if !cached.CheckedAt.IsZero() {
			response["status_checked_at"] = cached.CheckedAt.Format(time.RFC3339)
		}

		c.JSON(http.StatusOK, response)
	}
}

// HandleGetNotificationHistory handles GET /api/v1/notifications/history
func HandleGetNotificationHistory(repo *storage.Repository) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Parse query parameters
		filters := storage.HistoryFilters{
			ProviderID:   c.Query("provider_id"),
			ProviderType: c.Query("provider_type"),
			Status:       c.Query("status"),
			DateFrom:     c.Query("date_from"),
			DateTo:       c.Query("date_to"),
			IncludeTests: c.Query("include_tests") != "false", // Default true
			Cursor:       0,
			PageSize:     50, // Default page size
			SortOrder:    "DESC",
		}

		// Parse cursor if provided
		if cursorStr := c.Query("cursor"); cursorStr != "" {
			if _, err := fmt.Sscanf(cursorStr, "%d", &filters.Cursor); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{
					"error": "cursor must be a valid integer",
				})
				return
			}
		}

		// Parse page size if provided
		if pageSizeStr := c.Query("page_size"); pageSizeStr != "" {
			if _, err := fmt.Sscanf(pageSizeStr, "%d", &filters.PageSize); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{
					"error": "page_size must be a valid integer",
				})
				return
			}
			if filters.PageSize < 1 || filters.PageSize > 100 {
				c.JSON(http.StatusBadRequest, gin.H{
					"error": "page_size must be between 1 and 100",
				})
				return
			}
		}

		// Get notification history
		notifications, nextCursor, err := repo.GetNotificationHistory(filters)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "failed to retrieve notification history",
			})
			return
		}

		// Build response
		response := gin.H{
			"notifications": notifications,
			"pagination": gin.H{
				"page_size": filters.PageSize,
				"has_more":  nextCursor != nil,
			},
		}

		if nextCursor != nil {
			response["pagination"].(gin.H)["next_cursor"] = *nextCursor
		}

		c.JSON(http.StatusOK, response)
	}
}

// HandleGetNotificationDetail handles GET /api/v1/notifications/:id
func HandleGetNotificationDetail(repo *storage.Repository) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Parse ID from path
		var id int
		if _, err := fmt.Sscanf(c.Param("id"), "%d", &id); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "invalid notification ID",
			})
			return
		}

		// Get notification by ID
		notification, err := repo.GetNotificationByID(c.Request.Context(), id)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "failed to retrieve notification",
			})
			return
		}

		if notification == nil {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "notification not found",
			})
			return
		}

		c.JSON(http.StatusOK, notification)
	}
}

// HandleReadinessCheck handles GET /api/v1/ready (T071)
func HandleReadinessCheck(registry *providers.Registry, repo *storage.Repository) gin.HandlerFunc {
	return func(c *gin.Context) {
		checks := gin.H{}

		// T071: Check database connection with "SELECT 1" query
		dbOk := true
		if err := repo.Ping(); err != nil {
			checks["database"] = fmt.Sprintf("error: %v", err)
			dbOk = false
		} else {
			checks["database"] = "ok"
		}

		// Check providers loaded
		providers := registry.List()
		if len(providers) > 0 {
			checks["providers"] = "ok"
		} else {
			checks["providers"] = "no providers loaded"
		}

		// T071: Determine overall status - return 503 if any check fails
		allOk := dbOk && len(providers) > 0

		if allOk {
			c.JSON(http.StatusOK, gin.H{
				"status": "ready",
				"checks": checks,
			})
		} else {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"status": "not_ready",
				"checks": checks,
			})
		}
	}
}

// HandleTestProvider handles POST /api/v1/providers/:id/test (T053)
func HandleTestProvider(registry *providers.Registry, repo *storage.Repository) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")

		// Get provider from registry
		provider, err := registry.Get(id)
		if err != nil || provider == nil {
			c.JSON(http.StatusNotFound, gin.H{
				"code":    "PROVIDER_NOT_FOUND",
				"message": fmt.Sprintf("Provider with ID '%s' not found", id),
			})
			return
		}

		// T054: Check rate limit (10 seconds between tests) against the cache,
		// so this path never performs a live probe.
		if cached, cacheErr := registry.CachedStatus(id); cacheErr == nil && cached.Status.LastTestAt != nil {
			timeSinceLastTest := time.Since(*cached.Status.LastTestAt)
			if timeSinceLastTest < 10*time.Second {
				retryAfter := int((10*time.Second - timeSinceLastTest).Seconds())
				c.Header("Retry-After", fmt.Sprintf("%d", retryAfter))
				c.JSON(http.StatusTooManyRequests, gin.H{
					"code":    "RATE_LIMITED",
					"message": "Provider test already in progress or tested recently. Please wait.",
				})
				return
			}
		}

		// T055: Structured logging for test operation
		logging.LogWithContext(c.Request.Context()).Info("Provider test initiated",
			"test_initiator", "UI",
			"provider_id", id,
			"provider_type", provider.GetType(),
		)

		// T053: Call provider Test() method
		testCtx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()

		testErr := provider.Test(testCtx)
		testedAt := time.Now()

		// Persist the test outcome immediately so the next GET serves it
		// without probing; the background loop will refresh it later.
		cachedTestStatus := &providers.ProviderStatus{
			Status:         providers.StatusActive,
			LastUpdated:    testedAt,
			LastTestAt:     &testedAt,
			LastTestStatus: "success",
		}
		if testErr != nil {
			cachedTestStatus.Status = providers.StatusError
			cachedTestStatus.ErrorMessage = testErr.Error()
			cachedTestStatus.LastTestStatus = "failed"
		}
		if cacheErr := registry.UpdateCachedStatus(id, cachedTestStatus, testedAt); cacheErr != nil {
			logging.LogWithContext(c.Request.Context()).Warn("Failed to update cached provider status after test",
				"provider_id", id,
				"error", cacheErr,
			)
		}

		// Prepare response
		response := gin.H{
			"tested_at": testedAt.Format(time.RFC3339),
		}

		// Log test execution to history so UI can display it
		recipient, recipientErr := provider.GetTestRecipient()
		if recipientErr != nil {
			recipient = "test-recipient-unavailable"
		}

		logStatus := storage.StatusSent
		logError := ""
		deliveredAt := testedAt

		if testErr != nil {
			logStatus = storage.StatusFailed
			logError = testErr.Error()
			deliveredAt = time.Time{}
		}

		if repo != nil {
			_, persistErr := repo.InsertTestNotification(c.Request.Context(), &providers.Notification{
				ID:         fmt.Sprintf("test-%s-%d", id, testedAt.Unix()),
				ProviderID: id,
				Recipient:  recipient,
				Subject:    "Test from notimulti",
				Message:    fmt.Sprintf("Test notification from notimulti server - %s", testedAt.UTC().Format("2006-01-02 15:04:05 MST")),
				Priority:   providers.PriorityNormal,
				Timestamp:  testedAt,
			}, provider.GetType(), logStatus, logError, deliveredAt)
			if persistErr != nil {
				logging.LogWithContext(c.Request.Context()).Warn("Failed to persist provider test history entry",
					"provider_id", id,
					"error", persistErr,
				)
			}
		}

		if testErr != nil {
			// Test failed
			response["result"] = "failed"
			response["message"] = "Test notification failed"
			response["error_details"] = testErr.Error()

			// T055: Log test failure
			logging.LogWithContext(c.Request.Context()).Error("Provider test failed",
				"provider_id", id,
				"result", "failed",
				"error", testErr.Error(),
				"tested_at", testedAt.Format(time.RFC3339),
			)

			c.JSON(http.StatusOK, response) // Return 200 even on test failure
		} else {
			// Test succeeded
			response["result"] = "success"
			response["message"] = fmt.Sprintf("Test notification sent successfully to provider %s", id)

			// T055: Log test success
			logging.LogWithContext(c.Request.Context()).Info("Provider test succeeded",
				"provider_id", id,
				"result", "success",
				"tested_at", testedAt.Format(time.RFC3339),
			)

			c.JSON(http.StatusOK, response)
		}
	}
}
