package api

import (
	"embed"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/gin-gonic/gin"
)

// SetupRouter initializes and configures the Gin router. version is reported by
// the health endpoint and is set at build time. keyStore supplies the API keys
// enforced on the /api/v1 group; a nil store or zero keys fails closed unless
// authDisabled is true. queue receives persisted notification ids for delivery;
// nil disables asynchronous delivery (used by persistence-focused tests).
// Options enable routes that need extra storage, such as the provider write API.
func SetupRouter(registry *providers.Registry, repo *storage.Repository, queue NotificationQueue, version string, keyStore APIKeyStore, authDisabled bool, opts ...RouterOption) *gin.Engine {
	// Set Gin to release mode for production
	gin.SetMode(gin.ReleaseMode)

	options := routerConfig{}
	for _, opt := range opts {
		opt(&options)
	}

	// The writer also reads configs from the same directory, so the read
	// endpoints can expose editable fields and disabled providers without a
	// second source of truth.
	var providerReader ProviderConfigReader
	if options.providerWriter != nil {
		if reader, ok := options.providerWriter.(ProviderConfigReader); ok {
			providerReader = reader
		}
	}

	// Keep the reporter interface nil when no provider limiter is configured:
	// a typed nil *ratelimit.Limiter in the interface would still call Peek.
	var providerRateLimiter ProviderRateLimitReporter
	if options.providerRateLimiter != nil {
		providerRateLimiter = options.providerRateLimiter
	}

	router := gin.New()

	// Add recovery middleware to handle panics
	router.Use(gin.Recovery())

	// Add logging middleware
	router.Use(LoggingMiddleware())

	// Add CORS middleware
	router.Use(CORSMiddleware())

	// API v1 routes. Everything in this group is gated except the anonymous
	// probes and docs paths exempted inside the middleware.
	v1 := router.Group("/api/v1")
	v1.Use(APIKeyAuthMiddleware(keyStore, authDisabled))
	if options.rateLimiter != nil {
		v1.Use(RateLimitMiddleware(options.rateLimiter))
	}
	{
		// Notification endpoints
		v1.POST("/notifications", HandleSendNotification(registry, repo, queue))
		v1.GET("/notifications/history", HandleGetNotificationHistory(repo))
		v1.GET("/notifications/:id", HandleGetNotificationDetail(repo))

		// API documentation (Swagger UI + OpenAPI spec)
		v1.GET("/docs", HandleSwaggerDocs())
		v1.GET("/openapi.yaml", HandleOpenAPISpec())

		// Health check
		v1.GET("/health", HandleHealthCheck(version))
		v1.GET("/ready", HandleReadinessCheck(registry, repo))

		// Provider endpoints
		v1.GET("/providers", handleGetProviders(registry, providerRateLimiter, providerReader))
		v1.GET("/providers/:id", HandleGetProvider(registry, providerReader))
		v1.POST("/providers/:id/test", HandleTestProvider(registry, repo))
		if options.providerWriter != nil {
			v1.POST("/providers", RequireAdmin(), HandleCreateProvider(options.providerWriter))
			v1.PUT("/providers/:id", RequireAdmin(), HandleUpdateProvider(options.providerWriter))
			v1.PATCH("/providers/:id", RequireAdmin(), HandleSetProviderEnabled(options.providerWriter))
			v1.DELETE("/providers/:id", RequireAdmin(), HandleDeleteProvider(options.providerWriter))
		}
	}

	return router
}

// HandleSwaggerDocs serves a minimal Swagger UI that points to /api/v1/openapi.yaml
func HandleSwaggerDocs() gin.HandlerFunc {
	// Use Swagger UI from CDN to avoid bundling assets
	const swaggerHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <title>notimulti API Docs</title>
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5.17.14/swagger-ui.css" />
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5.17.14/swagger-ui-bundle.js"></script>
  <script>
    window.onload = () => {
      window.ui = SwaggerUIBundle({
        url: '/api/v1/openapi.yaml',
        dom_id: '#swagger-ui',
        presets: [SwaggerUIBundle.presets.apis],
      });
    };
  </script>
</body>
</html>`

	return func(c *gin.Context) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(swaggerHTML))
	}
}

// HandleOpenAPISpec serves the OpenAPI YAML from disk with sensible defaults and fallback
func HandleOpenAPISpec() gin.HandlerFunc {
	return func(c *gin.Context) {
		specPath := os.Getenv("OPENAPI_SPEC_PATH")
		if specPath == "" {
			specPath = "/app/contracts/openapi.yaml"
		}

		data, err := os.ReadFile(specPath)
		if err != nil {
			// Fallback to repo path for local dev
			fallback := filepath.Clean(filepath.Join("..", "specs", "002-enhanced-deployment", "contracts", "openapi.yaml"))
			data, err = os.ReadFile(fallback)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "OpenAPI specification not found"})
				return
			}
		}

		c.Data(http.StatusOK, "application/x-yaml", data)
	}
}

// ServeFrontend serves embedded frontend static files (T069)
func ServeFrontend(router *gin.Engine, frontendFS embed.FS) {
	// Extract the dist subdirectory from the embedded filesystem
	distFS, err := fs.Sub(frontendFS, "dist")
	if err != nil {
		// If dist doesn't exist (dev mode), just return
		return
	}

	// Serve static files from /assets/*
	router.StaticFS("/assets", http.FS(distFS))

	// Serve index.html for all non-API routes (SPA routing)
	router.NoRoute(func(c *gin.Context) {
		// Don't serve frontend for API routes
		if len(c.Request.URL.Path) >= 4 && c.Request.URL.Path[:4] == "/api" {
			c.JSON(http.StatusNotFound, gin.H{"error": "API endpoint not found"})
			return
		}

		// Serve index.html for all other routes
		data, err := distFS.Open("index.html")
		if err != nil {
			c.String(http.StatusNotFound, "Frontend not available")
			return
		}
		defer func() {
			if closeErr := data.Close(); closeErr != nil {
				_ = c.Error(closeErr)
			}
		}()

		c.DataFromReader(http.StatusOK, -1, "text/html", data, nil)
	})
}

// ServeFrontendFromDisk serves frontend files from a directory on disk (Docker runtime path).
// This is used when the dist assets are copied into the image instead of embedded.
func ServeFrontendFromDisk(router *gin.Engine, distPath string) {
	// Ensure the directory exists; if not, skip registration
	info, err := os.Stat(distPath)
	if err != nil || !info.IsDir() {
		return
	}

	// Serve static assets (Vite outputs /assets/*)
	router.StaticFS("/assets", gin.Dir(filepath.Join(distPath, "assets"), false))

	// SPA fallback for all non-API routes
	router.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api") {
			c.JSON(http.StatusNotFound, gin.H{"error": "API endpoint not found"})
			return
		}

		c.File(filepath.Join(distPath, "index.html"))
	})
}

// CORSMiddleware handles Cross-Origin Resource Sharing
func CORSMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		allowOrigin := "*"
		if origin != "" {
			allowOrigin = origin
		}

		h := c.Writer.Header()
		h.Set("Access-Control-Allow-Origin", allowOrigin)
		h.Set("Vary", "Origin")
		h.Set("Access-Control-Allow-Credentials", "true")
		h.Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, X-API-Key, accept, origin, Cache-Control, X-Requested-With")
		h.Set("Access-Control-Allow-Methods", "POST, OPTIONS, GET, PUT, PATCH, DELETE")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}

		c.Next()
	}
}
