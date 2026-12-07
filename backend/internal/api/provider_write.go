package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/developertyrone/notimulti/internal/config"
	"github.com/developertyrone/notimulti/internal/logging"
	"github.com/gin-gonic/gin"
)

// ProviderConfigWriter persists a new provider configuration. It is
// satisfied by *config.Writer; tests use the real writer against a temp dir.
type ProviderConfigWriter interface {
	Create(*config.ProviderConfig) (*config.ProviderConfig, error)
}

// RouterOption customizes optional routes registered by SetupRouter.
type RouterOption func(*routerConfig)

type routerConfig struct {
	providerWriter ProviderConfigWriter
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

		c.JSON(http.StatusCreated, gin.H{
			"id":              created.ID,
			"type":            created.Type,
			"enabled":         created.Enabled,
			"config_checksum": created.Checksum,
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
