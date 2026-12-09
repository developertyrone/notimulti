package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/developertyrone/notimulti/internal/api"
	"github.com/developertyrone/notimulti/internal/auth"
	"github.com/developertyrone/notimulti/internal/bootstrap"
	"github.com/developertyrone/notimulti/internal/config"
	"github.com/developertyrone/notimulti/internal/delivery"
	"github.com/developertyrone/notimulti/internal/diagnostics"
	"github.com/developertyrone/notimulti/internal/logging"
	"github.com/developertyrone/notimulti/internal/providers"
	"github.com/developertyrone/notimulti/internal/ratelimit"
	"github.com/developertyrone/notimulti/internal/storage"
	"github.com/joho/godotenv"
)

// Version is the build version reported by GET /api/v1/health. It defaults to
// "dev" and is overridden at build time, for example:
//
//	go build -ldflags "-X main.Version=v1.2.3" ./cmd/server
var Version = "dev"

const (
	defaultRetentionDays = 90
	retentionInterval    = 24 * time.Hour

	defaultStatusRefreshSeconds = 30
	minStatusRefreshSeconds     = 5
	maxStatusRefreshSeconds     = 300
)

func main() {
	checkConfig := flag.Bool("check-config", false,
		"validate the configuration directory, print the report, and exit (0 clean, 1 fatal, 2 degraded)")
	jsonReport := flag.Bool("json", false, "print the configuration report as JSON")
	flag.Parse()

	// Load environment variables from .env file (if exists)
	_ = godotenv.Load()

	// T070: Use CONFIG_DIR environment variable with default
	configDir := os.Getenv("CONFIG_DIR")
	if configDir == "" {
		configDir = "/app/configs" // Default for container
	}

	// AUTH_DISABLED deliberately downgrades the zero-enabled-keys fatal: that
	// mode is defined to serve without keys.
	authDisabled, authErr := auth.DisabledFromValue(os.Getenv("AUTH_DISABLED"))
	if authErr != nil {
		authDisabled = false
	}

	bootstrapEnabled := config.AutoInitEnabledFromValue(os.Getenv("CONFIG_AUTO_INIT"))

	// First-run bootstrap runs only on a real start: check mode is strictly
	// read-only and never creates the directory or any file. It runs before
	// validation so the report can describe the generated files as created.
	// Existing files are never touched, and a near-miss key filename suppresses
	// the whole step (diagnostics then refuses startup).
	var bootstrapResult bootstrap.Result
	var bootstrapErr error
	if !*checkConfig && bootstrapEnabled {
		bootstrapResult, bootstrapErr = bootstrap.Run(configDir)
	}

	// Diagnose the whole configuration once, before any other side effect. In
	// check mode this is the entire process; on a normal start it decides
	// whether the process may serve and supplies the provider list and limits.
	result := diagnostics.Check(diagnostics.Options{
		ConfigDir:        configDir,
		BootstrapEnabled: bootstrapEnabled,
		Bootstrap: diagnostics.BootstrapState{
			Attempted:     !*checkConfig && bootstrapEnabled,
			CreatedKeys:   bootstrapResult.CreatedKeys,
			CreatedLimits: bootstrapResult.CreatedLimits,
		},
		AuthDisabled: authDisabled,
	})

	if *checkConfig {
		writeConfigurationReport(result.Report, *jsonReport)
		os.Exit(result.Report.ExitCode())
	}

	// Print the report before the structured logger starts so --json output
	// begins with exactly one parseable report line.
	writeConfigurationReport(result.Report, *jsonReport)

	// The generated credential goes to stdout exactly once, outside the
	// structured logger and never to any other sink. Print it even when a
	// later fatal problem refuses startup: the file is already on disk, and
	// subsequent starts are silent, so this is the operator's only chance to
	// see it.
	if bootstrapResult.AdminKey != "" {
		fmt.Fprint(os.Stdout, bootstrap.Banner(bootstrapResult.AdminKeyID, bootstrapResult.AdminKey))
	}

	if result.Report.Verdict == diagnostics.VerdictRefuse {
		if bootstrapErr != nil {
			fmt.Fprintf(os.Stderr, "first-run configuration bootstrap failed: %v\n", bootstrapErr)
		}
		fmt.Fprintf(os.Stderr, "configuration is invalid; refusing to start (%d fatal problem(s))\n",
			result.Report.Counts.Fatal)
		os.Exit(1)
	}

	// Initialize logger
	logger := logging.InitLogger()
	logger.Info("Starting notification server", "version", Version)
	if bootstrapErr != nil {
		logger.Error("First-run configuration bootstrap failed; affected files remain absent",
			"config_dir", configDir,
			"error", bootstrapErr)
	}
	if authErr != nil {
		logger.Warn("Invalid AUTH_DISABLED value; authentication remains enabled",
			"value", os.Getenv("AUTH_DISABLED"),
			"error", authErr)
	}
	if result.Report.Verdict == diagnostics.VerdictDegraded {
		logger.Warn("Configuration degraded; the server will start with the problems reported above",
			"errors", result.Report.Counts.Error,
			"warnings", result.Report.Counts.Warn)
	}

	// Initialize database
	// T070: Use DB_PATH environment variable with default
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "/app/data/notifications.db" // Default for container
	}

	dbWrapper, err := storage.InitDB(dbPath)
	if err != nil {
		logger.Error("Failed to initialize database", "error", err)
		os.Exit(1)
	}
	defer func() {
		if err := dbWrapper.Close(); err != nil {
			logger.Error("Failed to close database", "error", err)
		}
	}()
	logger.Info("Database initialized", "path", dbPath)

	// Initialize repository for notification history queries
	repo := storage.NewRepository(dbWrapper.GetConn())
	logger.Info("Repository initialized")

	// Enforce notification log retention (once now, then daily)
	retention := startRetention(repo, retentionDaysFromEnv(logger), logger)

	// Load API keys. Fail closed: zero keys refuses API requests unless the
	// operator explicitly disables authentication for local development.
	keyStore := auth.NewStore(filepath.Join(configDir, auth.KeyFileName), logger)
	if err := keyStore.Reload(); err != nil {
		logger.Error("API key file could not be loaded; API requests will be refused",
			"key_file", keyStore.Path(),
			"error", err)
	}
	if authDisabled {
		logger.Warn("AUTH_DISABLED is enabled: API authentication is disabled; all requests are accepted without a key",
			"key_file", keyStore.Path())
	} else if keyStore.Count() == 0 {
		if _, statErr := os.Stat(keyStore.Path()); statErr == nil {
			// The report said at least one key was enabled; the file changed
			// between validation and load. Refuse rather than serve 503s.
			logger.Error("No enabled API keys after reload; refusing to start",
				"key_file", keyStore.Path())
			os.Exit(1)
		}
		// Bootstrap was enabled but could not create the key file (for example
		// a read-only CONFIG_DIR). Fail closed: the server may run, but every
		// gated request answers 503 until a key file is provisioned.
		logger.Error("No API keys configured; gated endpoints will return 503",
			"key_file", keyStore.Path())
	}

	// Provider configurations were validated by the report above; invalid
	// files are already excluded and duplicate ids refused startup.
	configs := result.Providers

	// Create provider registry
	registry := providers.NewRegistry()
	registry.SetLogger(logger)

	// Load initial providers from existing config files
	factory := providers.NewFactory()
	for _, cfg := range configs {
		// Skip disabled providers
		if !cfg.Enabled {
			logger.Info("Skipping disabled provider", "id", cfg.ID, "type", cfg.Type)
			continue
		}

		// Convert config.Config to providers.ProviderConfig
		providerConfig := &providers.ProviderConfig{
			ID:   cfg.ID,
			Type: cfg.Type,
		}

		// Set type-specific config
		var parseErr error
		switch cfg.Type {
		case "telegram":
			if tgConfig, err := parseTelegramConfig(cfg.Config); err == nil {
				providerConfig.Telegram = tgConfig
			} else {
				parseErr = err
				logger.Error("Failed to parse Telegram config", "id", cfg.ID, "error", err)
			}
		case "email":
			if emailConfig, err := parseEmailConfig(cfg.Config); err == nil {
				providerConfig.Email = emailConfig
			} else {
				parseErr = err
				logger.Error("Failed to parse Email config", "id", cfg.ID, "error", err)
			}
		default:
			parseErr = fmt.Errorf("unknown provider type: %s", cfg.Type)
			logger.Error("Unknown provider type", "id", cfg.ID, "type", cfg.Type)
		}

		// Create provider (or failed provider if parsing failed)
		var provider providers.Provider
		if parseErr != nil {
			// Register as failed provider so it shows in UI with error
			provider = providers.NewFailedProvider(cfg.ID, cfg.Type, parseErr)
			logger.Warn("Registering provider with parse error", "id", cfg.ID, "error", parseErr)
		} else {
			// Try to create the actual provider
			var err error
			provider, err = factory.NewProvider(providerConfig)
			if err != nil {
				// Provider initialization failed - register as failed provider
				provider = providers.NewFailedProvider(cfg.ID, cfg.Type, err)
				logger.Warn("Registering provider with initialization error", "id", cfg.ID, "error", err)
			} else {
				logger.Info("Provider loaded successfully", "id", cfg.ID, "type", cfg.Type)
			}
		}

		// Always register the provider (even if failed)
		if err := registry.Register(provider); err != nil {
			logger.Error("Failed to register provider", "id", cfg.ID, "error", err)
			if closeErr := provider.Close(); closeErr != nil {
				logger.Error("Failed to close provider after registration failure", "id", cfg.ID, "error", closeErr)
			}
			continue
		}
	}

	logger.Info("Provider registry initialized", "count", registry.Count())

	// The report already resolved the limits file (canonical wins over legacy)
	// and supplied the parsed configuration; invalid files refused startup, so
	// both limiters start with the intended values. The reloader keeps them
	// live and is wired to the watcher below.
	clock := ratelimit.RealClock{}
	rateLimiter := ratelimit.NewLimiter(result.Limits.API, clock)
	providerRateLimiter := ratelimit.NewProviderLimiter(result.Limits.Providers, clock)
	rateLimitReloader := ratelimit.NewReloader(configDir, rateLimiter, providerRateLimiter, logger,
		ratelimit.WithKnownKeys(keyStore.IDs),
		ratelimit.WithKnownProviders(providerIDs(registry)),
	)

	// Start the delivery pipeline: persisted ids flow through a bounded queue
	// into a fixed worker pool. Queue pressure degrades throughput, never
	// acceptance; undelivered rows remain for the scheduler.
	queueWorkers := queueWorkersFromEnv(logger)
	queueMaxAttempts := queueMaxAttemptsFromEnv(logger)
	queueMaxAge := queueMaxAgeFromEnv(logger)
	pipeline := delivery.NewPipeline(registry, repo, delivery.Options{
		Workers:         queueWorkers,
		Capacity:        delivery.DefaultQueueCapacity,
		Logger:          logger,
		SendRateLimiter: providerRateLimiter,
		Retry: delivery.RetryPolicy{
			MaxAttempts: queueMaxAttempts,
			MaxAge:      queueMaxAge,
		},
	})
	pipeline.Start(context.Background())
	defer pipeline.Stop()
	logger.Info("Delivery pipeline started",
		"workers", queueWorkers,
		"queue_capacity", delivery.DefaultQueueCapacity,
		"max_attempts", queueMaxAttempts,
		"max_age", queueMaxAge)

	// Resume work left behind by the previous process. Stale rows are expired
	// and due rows are enqueued; Recover logs its own failure, so startup
	// continues without logging the same error twice.
	_, _ = pipeline.Recover(context.Background())

	// Keep the registry's cached provider statuses fresh in the background.
	statusRefreshSeconds := statusRefreshSecondsFromEnv(logger)
	registry.SetStatusTTL(time.Duration(statusRefreshSeconds) * time.Second)
	statusRefresh := startStatusRefresh(registry, statusRefreshSeconds, logger)

	// Start configuration file watcher
	watcher, err := config.NewWatcher(configDir, registry, logger)
	if err != nil {
		logger.Error("Failed to initialize configuration watcher", "error", err)
		os.Exit(1)
	}
	watcher.SetKeyReloader(keyStore)
	watcher.SetRateLimitReloader(rateLimitReloader)
	watcher.Start()
	logger.Info("Configuration watcher started", "directory", configDir)

	// Setup API router and serve frontend from built assets (copied into /app/cmd/server/dist).
	// Provider writes go through the watched config directory, like hand edits.
	providerWriter := config.NewWriter(configDir)
	router := api.SetupRouter(registry, repo, pipeline, Version, keyStore, authDisabled,
		api.WithProviderWriter(providerWriter),
		api.WithRateLimiter(rateLimiter),
		api.WithProviderRateLimiter(providerRateLimiter),
	)
	api.ServeFrontendFromDisk(router, "./cmd/server/dist")

	// Get server port
	// T070: Use PORT environment variable (standard for containers)
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080" // Default port
	}

	// Create HTTP server
	server := &http.Server{
		Addr:    fmt.Sprintf(":%s", port),
		Handler: router,
	}

	// Start server in a goroutine
	go func() {
		logger.Info("Server starting", "port", port)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("Server failed", "error", err)
			os.Exit(1)
		}
	}()

	// Wait for interrupt signal for graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("Server shutting down...")

	// Stop configuration watcher
	if err := watcher.Stop(); err != nil {
		logger.Error("Error stopping watcher", "error", err)
	}

	// Stop background provider status refresh
	statusRefresh.Stop()

	// Stop retention cleanup
	if retention != nil {
		retention.Stop()
	}

	// Graceful shutdown with 10 second timeout
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		logger.Error("Server forced to shutdown", "error", err)
	}

	// Stop delivery workers before closing providers and the database.
	pipeline.Stop()

	// Close all providers
	for _, provider := range registry.List() {
		if err := provider.Close(); err != nil {
			logger.Error("Failed to close provider", "id", provider.GetID(), "error", err)
		}
	}

	logger.Info("Server stopped")
}

// writeConfigurationReport renders the aggregated report to stdout, human or
// JSON. A write failure is reported to stderr but never changes the verdict.
func writeConfigurationReport(report diagnostics.Report, asJSON bool) {
	var err error
	if asJSON {
		err = report.WriteJSON(os.Stdout)
	} else {
		err = report.WriteHuman(os.Stdout)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to write configuration report: %v\n", err)
	}
}

// logCleaner is the slice of the repository the retention runner needs.
type logCleaner interface {
	CleanupOldLogs(ctx context.Context, retentionDays int) (int64, error)
}

// retentionRunner enforces notification log retention on a fixed interval.
type retentionRunner struct {
	cleaner  logCleaner
	days     int
	interval time.Duration
	logger   *slog.Logger
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

func newRetentionRunner(cleaner logCleaner, days int, interval time.Duration, logger *slog.Logger) *retentionRunner {
	ctx, cancel := context.WithCancel(context.Background())
	return &retentionRunner{
		cleaner:  cleaner,
		days:     days,
		interval: interval,
		logger:   logger,
		ctx:      ctx,
		cancel:   cancel,
	}
}

// startRetention logs the retention policy once and starts the cleanup loop.
// A non-positive retention period disables retention entirely.
func startRetention(cleaner logCleaner, days int, logger *slog.Logger) *retentionRunner {
	if days <= 0 {
		logger.Info("Notification log retention disabled", "log_retention_days", days)
		return nil
	}

	logger.Info("Notification log retention enabled",
		"log_retention_days", days,
		"check_interval", retentionInterval)

	runner := newRetentionRunner(cleaner, days, retentionInterval, logger)
	runner.Start()
	return runner
}

func (r *retentionRunner) Start() {
	r.wg.Add(1)
	go r.run()
}

func (r *retentionRunner) run() {
	defer r.wg.Done()

	// Run once at startup, after schema initialization.
	r.cleanup()

	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	for {
		select {
		case <-r.ctx.Done():
			return
		case <-ticker.C:
			r.cleanup()
		}
	}
}

func (r *retentionRunner) cleanup() {
	deleted, err := r.cleaner.CleanupOldLogs(r.ctx, r.days)
	if err != nil {
		if r.ctx.Err() != nil {
			return // shutdown cancelled an in-flight cleanup
		}
		r.logger.Error("Notification log retention cleanup failed",
			"error", err,
			"retention_days", r.days)
		return
	}

	r.logger.Info("Notification log retention cleanup completed",
		"rows_deleted", deleted,
		"retention_days", r.days)
}

// Stop cancels the cleanup loop and waits for it to exit.
func (r *retentionRunner) Stop() {
	r.cancel()
	r.wg.Wait()
}

// retentionDaysFromEnv reads LOG_RETENTION_DAYS, defaulting to 90 when unset
// or invalid. Zero and negative values disable cleanup.
func retentionDaysFromEnv(logger *slog.Logger) int {
	raw := os.Getenv("LOG_RETENTION_DAYS")
	if raw == "" {
		return defaultRetentionDays
	}

	days, err := strconv.Atoi(raw)
	if err != nil {
		logger.Warn("Invalid LOG_RETENTION_DAYS; using default",
			"value", raw,
			"default", defaultRetentionDays)
		return defaultRetentionDays
	}

	return days
}

// queueWorkersFromEnv reads QUEUE_WORKERS, defaulting to 4 when unset or
// invalid and clamping out-of-range values to 1..32.
func queueWorkersFromEnv(logger *slog.Logger) int {
	raw := os.Getenv("QUEUE_WORKERS")
	if raw == "" {
		return delivery.DefaultWorkers
	}

	workers, err := strconv.Atoi(raw)
	if err != nil {
		logger.Warn("Invalid QUEUE_WORKERS; using default",
			"value", raw,
			"default", delivery.DefaultWorkers)
		return delivery.DefaultWorkers
	}

	if workers < delivery.MinWorkers {
		logger.Warn("QUEUE_WORKERS below minimum; clamping",
			"value", workers,
			"minimum", delivery.MinWorkers)
		return delivery.MinWorkers
	}
	if workers > delivery.MaxWorkers {
		logger.Warn("QUEUE_WORKERS above maximum; clamping",
			"value", workers,
			"maximum", delivery.MaxWorkers)
		return delivery.MaxWorkers
	}

	return workers
}

// queueMaxAttemptsFromEnv reads QUEUE_MAX_ATTEMPTS, defaulting to 3 when unset
// or invalid. The value is the total number of sends for one notification.
func queueMaxAttemptsFromEnv(logger *slog.Logger) int {
	raw := os.Getenv("QUEUE_MAX_ATTEMPTS")
	if raw == "" {
		return delivery.DefaultMaxAttempts
	}

	attempts, err := strconv.Atoi(raw)
	if err != nil || attempts < 1 {
		logger.Warn("Invalid QUEUE_MAX_ATTEMPTS; using default",
			"value", raw,
			"default", delivery.DefaultMaxAttempts)
		return delivery.DefaultMaxAttempts
	}

	return attempts
}

// queueMaxAgeFromEnv reads QUEUE_MAX_AGE as a Go duration, defaulting to 1h
// when unset, invalid, or non-positive.
func queueMaxAgeFromEnv(logger *slog.Logger) time.Duration {
	raw := os.Getenv("QUEUE_MAX_AGE")
	if raw == "" {
		return delivery.DefaultMaxAge
	}

	age, err := time.ParseDuration(raw)
	if err != nil || age <= 0 {
		logger.Warn("Invalid QUEUE_MAX_AGE; using default",
			"value", raw,
			"default", delivery.DefaultMaxAge)
		return delivery.DefaultMaxAge
	}

	return age
}

// statusRefresher is the slice of the provider registry the refresh loop
// needs.
type statusRefresher interface {
	RefreshAll(ctx context.Context) (int, error)
}

// statusRefreshRunner refreshes cached provider statuses on a fixed interval.
type statusRefreshRunner struct {
	refresher statusRefresher
	interval  time.Duration
	logger    *slog.Logger
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

func newStatusRefreshRunner(refresher statusRefresher, interval time.Duration, logger *slog.Logger) *statusRefreshRunner {
	if interval <= 0 {
		interval = providers.DefaultStatusTTL
	}

	ctx, cancel := context.WithCancel(context.Background())
	return &statusRefreshRunner{
		refresher: refresher,
		interval:  interval,
		logger:    logger,
		ctx:       ctx,
		cancel:    cancel,
	}
}

// startStatusRefresh logs the refresh cadence and starts the loop.
func startStatusRefresh(refresher statusRefresher, seconds int, logger *slog.Logger) *statusRefreshRunner {
	logger.Info("Provider status refresh enabled", "status_refresh_seconds", seconds)

	runner := newStatusRefreshRunner(refresher, time.Duration(seconds)*time.Second, logger)
	runner.Start()
	return runner
}

func (r *statusRefreshRunner) Start() {
	r.wg.Add(1)
	go r.run()
}

func (r *statusRefreshRunner) run() {
	defer r.wg.Done()

	// Refresh once at startup so the cache is warm before the first polls.
	r.refresh()

	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	for {
		select {
		case <-r.ctx.Done():
			return
		case <-ticker.C:
			r.refresh()
		}
	}
}

func (r *statusRefreshRunner) refresh() {
	checked, err := r.refresher.RefreshAll(r.ctx)
	if err != nil {
		if r.ctx.Err() != nil {
			return // shutdown cancelled an in-flight refresh
		}
		r.logger.Error("Provider status refresh failed", "error", err)
		return
	}

	r.logger.Debug("Provider status refresh completed", "providers_checked", checked)
}

// Stop cancels the refresh loop and waits for it to exit.
func (r *statusRefreshRunner) Stop() {
	r.cancel()
	r.wg.Wait()
}

// statusRefreshSecondsFromEnv reads STATUS_REFRESH_SECONDS, defaulting to 30
// when unset or invalid and clamping out-of-range values to 5..300.
func statusRefreshSecondsFromEnv(logger *slog.Logger) int {
	raw := os.Getenv("STATUS_REFRESH_SECONDS")
	if raw == "" {
		return defaultStatusRefreshSeconds
	}

	seconds, err := strconv.Atoi(raw)
	if err != nil {
		logger.Warn("Invalid STATUS_REFRESH_SECONDS; using default",
			"value", raw,
			"default", defaultStatusRefreshSeconds)
		return defaultStatusRefreshSeconds
	}

	if seconds < minStatusRefreshSeconds {
		logger.Warn("STATUS_REFRESH_SECONDS below minimum; clamping",
			"value", seconds,
			"minimum", minStatusRefreshSeconds)
		return minStatusRefreshSeconds
	}
	if seconds > maxStatusRefreshSeconds {
		logger.Warn("STATUS_REFRESH_SECONDS above maximum; clamping",
			"value", seconds,
			"maximum", maxStatusRefreshSeconds)
		return maxStatusRefreshSeconds
	}

	return seconds
}

// providerIDs returns the ids currently registered, for rate-limit override
// validation. It is evaluated at reload time so providers added or removed by
// the watcher are recognised.
func providerIDs(registry *providers.Registry) func() []string {
	return func() []string {
		list := registry.List()
		ids := make([]string, 0, len(list))
		for _, provider := range list {
			ids = append(ids, provider.GetID())
		}
		return ids
	}
}

// Helper functions to parse type-specific configs
func parseTelegramConfig(config map[string]interface{}) (*providers.TelegramConfig, error) {
	tgConfig := &providers.TelegramConfig{}

	if botToken, ok := config["bot_token"].(string); ok {
		tgConfig.BotToken = botToken
	} else {
		return nil, fmt.Errorf("missing or invalid bot_token")
	}

	if chatID, ok := config["default_chat_id"].(string); ok {
		tgConfig.DefaultChatID = chatID
	}

	if parseMode, ok := config["parse_mode"].(string); ok {
		tgConfig.ParseMode = parseMode
	}

	if timeout, ok := config["timeout_seconds"].(float64); ok {
		tgConfig.TimeoutSeconds = int(timeout)
	}

	return tgConfig, nil
}

func parseEmailConfig(config map[string]interface{}) (*providers.EmailConfig, error) {
	emailConfig := &providers.EmailConfig{}

	if host, ok := config["host"].(string); ok {
		emailConfig.Host = host
	} else {
		return nil, fmt.Errorf("missing or invalid host")
	}

	if port, ok := config["port"].(float64); ok {
		emailConfig.Port = int(port)
	} else {
		return nil, fmt.Errorf("missing or invalid port")
	}

	if username, ok := config["username"].(string); ok {
		emailConfig.Username = username
	}

	if password, ok := config["password"].(string); ok {
		emailConfig.Password = password
	}

	if from, ok := config["from"].(string); ok {
		emailConfig.From = from
	} else {
		return nil, fmt.Errorf("missing or invalid from")
	}

	if useTLS, ok := config["use_tls"].(bool); ok {
		emailConfig.UseTLS = useTLS
	}

	if timeout, ok := config["timeout_seconds"].(float64); ok {
		emailConfig.TimeoutSeconds = int(timeout)
	}

	return emailConfig, nil
}
