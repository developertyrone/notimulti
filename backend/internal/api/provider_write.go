package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/developertyrone/notimulti/internal/config"
	"github.com/developertyrone/notimulti/internal/logging"
	"github.com/developertyrone/notimulti/internal/ratelimit"
	"github.com/gin-gonic/gin"
)

// ProviderConfigWriter persists provider configurations. It is satisfied by
// *config.Writer; tests use the real writer against a temp dir.
type ProviderConfigWriter interface {
	Create(*config.ProviderConfig) (*config.ProviderConfig, error)
	Update(*config.ProviderUpdate) (*config.ProviderConfig, error)
	SetEnabled(string, bool) (*config.ProviderConfig, error)
	Delete(string) error
}

// ProviderConfigReader reads provider configs from disk for the editable
// fields of the detail endpoint.
type ProviderConfigReader interface {
	Get(string) (*config.ProviderConfig, error)
	List() ([]*config.ProviderConfig, error)
}

// RouterOption customizes optional routes registered by SetupRouter.
type RouterOption func(*routerConfig)

type routerConfig struct {
	providerWriter      ProviderConfigWriter
	rateLimiter         *ratelimit.Limiter
	providerRateLimiter *ratelimit.Limiter
}

// WithProviderWriter enables the admin-gated provider write routes.
func WithProviderWriter(writer ProviderConfigWriter) RouterOption {
	return func(cfg *routerConfig) {
		cfg.providerWriter = writer
	}
}

// CreateProviderRequest is the body of POST /api/v1/providers.
type CreateProviderRequest struct {
	ID      string                 `json:"id"`
	Type    string                 `json:"type"`
	Enabled *bool                  `json:"enabled"`
	Config  map[string]interface{} `json:"config"`
}

// HandleCreateProvider handles POST /api/v1/providers. Validation runs before
// any filesystem write; the written file is the only source of truth and the
// watcher is what makes the provider live. The response carries the checksum
// clients poll for to confirm the reload.
func HandleCreateProvider(writer ProviderConfigWriter) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req CreateProviderRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error":   "invalid request body",
				"details": err.Error(),
			})
			return
		}

		providerConfig, fieldErrors := buildProviderConfig(&req)
		if len(fieldErrors) > 0 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error":   "validation failed",
				"details": fieldErrors,
			})
			return
		}

		created, err := writer.Create(providerConfig)
		if err != nil {
			switch {
			case errors.Is(err, config.ErrProviderExists):
				c.JSON(http.StatusConflict, gin.H{
					"error": "provider id already exists",
					"details": []ValidationError{{
						Field:   "id",
						Message: fmt.Sprintf("provider id %q already exists", providerConfig.ID),
					}},
				})
			case errors.Is(err, config.ErrReadOnly):
				c.JSON(http.StatusServiceUnavailable, gin.H{
					"error": config.ErrReadOnly.Error(),
				})
			case errors.Is(err, config.ErrReloadFailed):
				logging.LogWithContext(c.Request.Context()).Error("Created provider could not be reloaded",
					"provider_id", providerConfig.ID,
					"error", err,
				)
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			default:
				var validationErr *config.ValidationError
				if errors.As(err, &validationErr) {
					c.JSON(http.StatusBadRequest, gin.H{
						"error": "validation failed",
						"details": []ValidationError{{
							Field:   validationErr.Field,
							Message: validationErr.Message,
						}},
					})
					return
				}

				logging.LogWithContext(c.Request.Context()).Error("Failed to create provider",
					"provider_id", providerConfig.ID,
					"provider_type", providerConfig.Type,
					"error", err,
				)
				c.JSON(http.StatusInternalServerError, gin.H{
					"error": "failed to create provider",
				})
			}
			return
		}

		logging.LogWithContext(c.Request.Context()).Info("Provider created",
			"provider_id", created.ID,
			"provider_type", created.Type,
			"config_checksum", created.Checksum,
		)

		c.JSON(http.StatusCreated, providerMutationResponse(created))
	}
}

// UpdateProviderRequest is the body of PUT /api/v1/providers/:id. The id and
// type are optional only so clients may omit them; when present they must
// match the existing provider, because neither is mutable.
type UpdateProviderRequest struct {
	ID      *string                `json:"id"`
	Type    *string                `json:"type"`
	Enabled *bool                  `json:"enabled"`
	Config  map[string]interface{} `json:"config"`
}

// SetProviderEnabledRequest is the body of PATCH /api/v1/providers/:id.
type SetProviderEnabledRequest struct {
	Enabled *bool `json:"enabled"`
}

// HandleUpdateProvider handles PUT /api/v1/providers/:id. The submitted config
// replaces the stored one except for blank secrets, which keep their stored
// value. Validation runs before the atomic write; the watcher is still what
// makes the change live, which is why the response returns the checksum.
func HandleUpdateProvider(writer ProviderConfigWriter) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")

		var req UpdateProviderRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error":   "invalid request body",
				"details": err.Error(),
			})
			return
		}

		var fieldErrors []ValidationError
		if req.ID != nil && *req.ID != id {
			fieldErrors = append(fieldErrors, ValidationError{
				Field:   "id",
				Message: "id cannot be changed after creation",
			})
		}
		if req.Type != nil && *req.Type == "" {
			fieldErrors = append(fieldErrors, ValidationError{
				Field:   "type",
				Message: "type cannot be empty",
			})
		}
		if req.Config == nil {
			fieldErrors = append(fieldErrors, ValidationError{
				Field:   "config",
				Message: "config is required",
			})
		}
		if len(fieldErrors) > 0 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error":   "validation failed",
				"details": fieldErrors,
			})
			return
		}

		update := &config.ProviderUpdate{
			ID:      id,
			Enabled: req.Enabled,
			Config:  req.Config,
		}
		if req.Type != nil {
			update.Type = *req.Type
		}

		updated, err := writer.Update(update)
		if err != nil {
			respondProviderWriteError(c, "update", id, err)
			return
		}

		logging.LogWithContext(c.Request.Context()).Info("Provider updated",
			"provider_id", updated.ID,
			"provider_type", updated.Type,
			"enabled", updated.Enabled,
			"config_checksum", updated.Checksum,
		)

		c.JSON(http.StatusOK, providerMutationResponse(updated))
	}
}

// HandleSetProviderEnabled handles PATCH /api/v1/providers/:id, changing only
// the enabled flag so a toggle never resends secrets.
func HandleSetProviderEnabled(writer ProviderConfigWriter) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")

		var req SetProviderEnabledRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error":   "invalid request body",
				"details": err.Error(),
			})
			return
		}
		if req.Enabled == nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "validation failed",
				"details": []ValidationError{{
					Field:   "enabled",
					Message: "enabled is required",
				}},
			})
			return
		}

		updated, err := writer.SetEnabled(id, *req.Enabled)
		if err != nil {
			respondProviderWriteError(c, "toggle", id, err)
			return
		}

		logging.LogWithContext(c.Request.Context()).Info("Provider enabled state changed",
			"provider_id", updated.ID,
			"enabled", updated.Enabled,
			"config_checksum", updated.Checksum,
		)

		c.JSON(http.StatusOK, providerMutationResponse(updated))
	}
}

// HandleDeleteProvider handles DELETE /api/v1/providers/:id. Deletion is a
// config file removal: notification history is retained, and the watcher is
// what unregisters the provider. An unknown id is a 404 and changes nothing.
func HandleDeleteProvider(writer ProviderConfigWriter) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")

		if err := writer.Delete(id); err != nil {
			respondProviderWriteError(c, "delete", id, err)
			return
		}

		logging.LogWithContext(c.Request.Context()).Info("Provider deleted",
			"provider_id", id,
		)

		c.Status(http.StatusNoContent)
	}
}

// providerMutationResponse is the summary every write returns. Clients poll the
// checksum against GET /providers/:id to confirm the watcher applied it.
func providerMutationResponse(provider *config.ProviderConfig) gin.H {
	return gin.H{
		"id":              provider.ID,
		"type":            provider.Type,
		"enabled":         provider.Enabled,
		"config_checksum": provider.Checksum,
	}
}

// respondProviderWriteError maps writer errors to the documented responses.
// A written-but-unreloadable file is a 500 whose text carries the loader's
// reason, never a success with a stale checksum.
func respondProviderWriteError(c *gin.Context, action, providerID string, err error) {
	switch {
	case errors.Is(err, config.ErrProviderNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "provider not found"})
	case errors.Is(err, config.ErrReadOnly):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": config.ErrReadOnly.Error()})
	case errors.Is(err, config.ErrReloadFailed):
		logging.LogWithContext(c.Request.Context()).Error("Provider write could not be reloaded",
			"provider_id", providerID,
			"action", action,
			"error", err,
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	default:
		var validationErr *config.ValidationError
		if errors.As(err, &validationErr) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "validation failed",
				"details": []ValidationError{{
					Field:   validationErr.Field,
					Message: validationErr.Message,
				}},
			})
			return
		}

		logging.LogWithContext(c.Request.Context()).Error("Failed to change provider",
			"provider_id", providerID,
			"action", action,
			"error", err,
		)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": fmt.Sprintf("failed to %s provider", action),
		})
	}
}

// buildProviderConfig validates the request and turns it into the same
// ProviderConfig shape the loader validates. The API's id rule and the
// loader's type-specific rules are both applied, so anything accepted here is
// accepted by the watcher.
func buildProviderConfig(req *CreateProviderRequest) (*config.ProviderConfig, []ValidationError) {
	var fieldErrors []ValidationError

	if err := config.ValidateProviderID(req.ID); err != nil {
		fieldErrors = append(fieldErrors, fieldErrorFromConfig(err))
	}

	switch req.Type {
	case "telegram", "email":
	case "":
		fieldErrors = append(fieldErrors, ValidationError{Field: "type", Message: "type is required"})
	default:
		fieldErrors = append(fieldErrors, ValidationError{
			Field:   "type",
			Message: fmt.Sprintf("unsupported provider type: %s", req.Type),
		})
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	providerConfig := req.Config
	if providerConfig == nil {
		providerConfig = make(map[string]interface{})
	}

	provider := &config.ProviderConfig{
		ID:      req.ID,
		Type:    req.Type,
		Enabled: enabled,
		Config:  providerConfig,
	}

	if len(fieldErrors) == 0 {
		if err := config.ValidateConfig(provider); err != nil {
			fieldErrors = append(fieldErrors, fieldErrorFromConfig(err))
		}
	}

	return provider, fieldErrors
}

func fieldErrorFromConfig(err error) ValidationError {
	var validationErr *config.ValidationError
	if errors.As(err, &validationErr) {
		return ValidationError{Field: validationErr.Field, Message: validationErr.Message}
	}
	return ValidationError{Field: "config", Message: err.Error()}
}
