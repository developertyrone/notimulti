package api

import (
	"math"
	"net/http"
	"strconv"

	"github.com/developertyrone/notimulti/internal/logging"
	"github.com/developertyrone/notimulti/internal/ratelimit"
	"github.com/gin-gonic/gin"
)

const (
	// AnonymousSubject is the synthetic quota subject used when AUTH_DISABLED
	// accepts requests without a key. Development must not mask a limit bug.
	AnonymousSubject = "anonymous"

	// apiKeySubjectContextKey holds the API key id that identified the
	// request. Rate limiting reads it after authentication resolves the key.
	apiKeySubjectContextKey = "notimulti.api_key_subject"
)

// WithRateLimiter enforces the per-key request quota on every gated route.
func WithRateLimiter(limiter *ratelimit.Limiter) RouterOption {
	return func(cfg *routerConfig) {
		cfg.rateLimiter = limiter
	}
}

// WithProviderRateLimiter exposes each provider instance's configured send
// rate and remaining allowance in the provider read API.
func WithProviderRateLimiter(limiter *ratelimit.Limiter) RouterOption {
	return func(cfg *routerConfig) {
		cfg.providerRateLimiter = limiter
	}
}

// ProviderRateLimitReporter reports a provider's send budget without spending
// a token. It is satisfied by *ratelimit.Limiter.
type ProviderRateLimitReporter interface {
	Peek(providerID string) ratelimit.Decision
}

// RateLimitMiddleware refuses a request whose key has exhausted its bucket,
// before any handler runs. Health, readiness, docs and the OpenAPI contract are
// exempt, as are static assets (which never enter the /api/v1 group).
// Successful responses report the applied limit and remaining allowance so a
// well-behaved client can self-throttle.
func RateLimitMiddleware(limiter *ratelimit.Limiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if isAnonymousPath(c.Request.URL.Path) {
			c.Next()
			return
		}

		subject := c.GetString(apiKeySubjectContextKey)
		if subject == "" {
			// Gated routes authenticate first; an empty subject here can only
			// mean AUTH_DISABLED or a key entry without an id. Both share the
			// synthetic subject rather than escaping the limit.
			subject = AnonymousSubject
		}

		decision := limiter.Allow(subject)
		c.Header("X-RateLimit-Limit", strconv.Itoa(decision.Limit))
		c.Header("X-RateLimit-Remaining", strconv.Itoa(decision.Remaining))

		if decision.Allowed {
			c.Next()
			return
		}

		retryAfterSeconds := int(math.Ceil(decision.RetryAfter.Seconds()))
		if retryAfterSeconds < 1 {
			retryAfterSeconds = 1
		}
		c.Header("Retry-After", strconv.Itoa(retryAfterSeconds))

		logging.LogWithContext(c.Request.Context()).Warn("API key rate limit exceeded",
			"subject", subject,
			"requests_per_minute", decision.Limit,
			"retry_after_seconds", retryAfterSeconds,
		)

		c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
			"error":               "rate limit exceeded",
			"retry_after_seconds": retryAfterSeconds,
		})
	}
}
