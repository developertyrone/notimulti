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
)

// anonymousPaths are the only endpoints reachable without an API key:
// operational probes and API documentation.
var anonymousPaths = map[string]struct{}{
	"/api/v1/health":       {},
	"/api/v1/ready":        {},
	"/api/v1/docs":         {},
	"/api/v1/openapi.yaml": {},
}

// APIKeyStore is the slice of the auth key store the middleware needs.
type APIKeyStore interface {
	Count() int
	Valid(key string) bool
}

// APIKeyAuthMiddleware requires a valid X-API-Key on every request except
// anonymous probes and docs. With no configured keys it fails closed with 503
// unless authentication was explicitly disabled at startup.
func APIKeyAuthMiddleware(store APIKeyStore, disabled bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if disabled || isAnonymousPath(c.Request.URL.Path) {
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
		if presented == "" || !store.Valid(presented) {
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

		c.Next()
	}
}

// isAnonymousPath reports whether path is exempt from API-key checks. The
// comparison is exact: lookalike paths stay gated.
func isAnonymousPath(path string) bool {
	_, ok := anonymousPaths[path]
	return ok
}
