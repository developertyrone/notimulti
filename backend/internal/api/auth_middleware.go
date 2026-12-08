package api

import (
	"net/http"

	"github.com/developertyrone/notimulti/internal/auth"
	"github.com/developertyrone/notimulti/internal/logging"
	"github.com/gin-gonic/gin"
)

const (
	// APIKeyHeader carries the shared-secret API key.
	APIKeyHeader = "X-API-Key"

	invalidAPIKeyMessage = "invalid or missing API key"
	noAPIKeysMessage     = "no API keys configured; set AUTH_DISABLED=true for local development"
	adminRequiredMessage = "admin key required"

	// apiKeyAdminContextKey holds whether the authenticated request carries
	// admin authority. Handlers read it through IsAdminRequest.
	apiKeyAdminContextKey = "notimulti.api_key_admin"
)

// APIKeyStore is the slice of the auth key store the middleware needs.
type APIKeyStore interface {
	Count() int
	Identify(key string) (id string, valid, admin bool)
}

// APIKeyAuthMiddleware requires a valid X-API-Key on every request except
// anonymous probes and docs. With no configured keys it fails closed with 503
// unless authentication was explicitly disabled at startup. On success the
// caller's authority is exposed to handlers through IsAdminRequest;
// AUTH_DISABLED mode grants admin authority.
func APIKeyAuthMiddleware(store APIKeyStore, disabled bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if isAnonymousPath(c.Request.URL.Path) {
			c.Next()
			return
		}

		if disabled {
			c.Set(apiKeyAdminContextKey, true)
			c.Set(apiKeySubjectContextKey, AnonymousSubject)
			c.Next()
			return
		}

		if store == nil || store.Count() == 0 {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"error": noAPIKeysMessage,
			})
			return
		}

		presented := c.GetHeader(APIKeyHeader)
		subject, valid, admin := "", false, false
		if presented != "" {
			subject, valid, admin = store.Identify(presented)
		}
		if !valid {
			reason := "invalid"
			if presented == "" {
				reason = "missing"
			}
			logging.LogWithContext(c.Request.Context()).Warn("API request rejected",
				"reason", reason,
				"api_key", auth.MaskKey(presented),
				"client_ip", c.ClientIP(),
				"method", c.Request.Method,
				"path", c.Request.URL.Path,
			)

			c.Header("WWW-Authenticate", APIKeyHeader)
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": invalidAPIKeyMessage,
			})
			return
		}

		c.Set(apiKeyAdminContextKey, admin)
		c.Set(apiKeySubjectContextKey, subject)
		c.Next()
	}
}

// IsAdminRequest reports whether the current request was authenticated with an
// admin key. It is true when AUTH_DISABLED is enabled, matching that mode's
// role as a full local-development escape hatch.
func IsAdminRequest(c *gin.Context) bool {
	return c.GetBool(apiKeyAdminContextKey)
}

// RequireAdmin refuses requests made with a valid but send-only key. It must
// run after APIKeyAuthMiddleware: unauthenticated requests are rejected there
// with 401 before this handler runs. A send-only key gets 403, not 401, because
// the credential is valid and only its authority is insufficient.
func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !IsAdminRequest(c) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error": adminRequiredMessage,
			})
			return
		}
		c.Next()
	}
}

// isAnonymousPath reports whether path is exempt from API-key checks. Only
// operational probes and API documentation are anonymous; the comparison is
// exact, so lookalike paths stay gated.
func isAnonymousPath(path string) bool {
	switch path {
	case "/api/v1/health", "/api/v1/ready", "/api/v1/docs", "/api/v1/openapi.yaml":
		return true
	default:
		return false
	}
}
