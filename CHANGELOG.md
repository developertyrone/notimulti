# Changelog

All notable changes to the Centralized Notification Server will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- **First-run bootstrap**: a start with no `api-keys.json` now creates one containing a single enabled admin key (id `initial-admin`) and prints that key exactly once to stdout in a marked block; when neither `rate-limits.json` nor the legacy `rate_limits.json` exists it writes `rate-limits.json` with the built-in defaults. Both files are written atomically with mode `0600`. Existing files are never touched, an invalid key file still refuses startup instead of being repaired, a near-miss `api_keys.json` suppresses generation, and a non-writable directory logs the failure, prints no key, and serves gated requests with `503`. `CONFIG_AUTO_INIT=false` disables the step; the OKD overlay sets it because configuration is seeded from its Secret. **The generated admin key lands in stdout — container/pod logs on a fresh instance. Capture it once, treat those logs as sensitive, and keep the cluster on the kill switch.**
- **Aggregated configuration diagnostics and read-only check mode**: startup now prints one report naming every configuration problem — severity, area, file, field, expected versus received, and the effect on the service — before a single verdict line. Fatal problems (missing or invalid keys, zero enabled keys unless `AUTH_DISABLED`, invalid limits, duplicate provider ids, a near-miss `api_keys.json`) refuse to start; an invalid provider file is reported, skipped, and the server starts degraded. `--check-config` runs the same validation without writing, opening the database or binding a port, and exits `0` clean, `1` fatal, `2` degraded; add `--json` for the machine-readable report. On a normal start, `--json` prints the report once before serving.
- **Provider deletion and test sends from Settings**: `DELETE /api/v1/providers/:id` (admin key) removes the provider's config file and lets the watcher unregister it, while notification history is retained as an audit trail. Deleting an unknown id is a 404 and changes nothing. The Settings list now offers a **Test** action that reports the real delivery outcome, the provider's actual error text on failure, and the last tested time on the row; a **Delete** action requires confirmation in a dialog that names the provider and states that history is kept. Test sends remain available to send-only keys because they are not configuration writes.
- **Provider editing and toggling from Settings**: `PUT /api/v1/providers/:id` replaces the mutable fields (id and type are rejected if changed) and `PATCH /api/v1/providers/:id` toggles `enabled` without resending secrets. Both are validated atomic file writes behind the admin gate; a blank `bot_token`/`password` keeps the stored value. The edit drawer prefills non-secret values, blanks secrets, is guarded against discarding unsaved edits, and reports `saving → pending reload → applied` only when `GET /providers/:id` returns the write's `config_checksum`; a watcher load failure surfaces as `reload failed` with the loader's text. Disabled providers stay listed (from the config files) with their status, so the list toggle can pause and resume delivery after the watcher reloads.
- **Provider creation from Settings**: `POST /api/v1/providers` (admin key) validates input with the loader's own validator and writes `<id>.json` atomically into `CONFIG_DIR` (temp → fsync → rename), so the watcher applies the new provider without a restart. The Settings drawer supports the Telegram and email field sets, shows 400/409 errors against the offending field, and secrets are write-only: no read endpoint or create response returns them. A send-only key receives `403 {"error":"admin key required"}`, and a duplicate id is refused with 409 without touching the existing file.
- **Admin-scoped API keys**: `api-keys.json` entries accept an optional `"admin": true`. Absent or `false` keeps the existing send-only behaviour; admin keys additionally pass the admin gate on provider configuration writes, where a valid send-only key receives `403 {"error":"admin key required"}`. `keygen -admin` mints an admin entry, `AUTH_DISABLED=true` grants admin authority, and hot reload preserves the field.
- **Durable delivery queue**: `POST /api/v1/notifications` now commits the notification row before returning `201`, so the response means persisted and queued rather than a goroutine was started. Ids flow through a bounded queue (1024) into a fixed worker pool (`QUEUE_WORKERS`, default 4, clamped to 1–32); retryable failures are scheduled from persisted state with `retrying`, `next_attempt_at`, and 1s/10s/1m ±20% backoff up to `QUEUE_MAX_ATTEMPTS` total sends (default 3). Unfinished work older than `QUEUE_MAX_AGE` (default 1h) is marked failed with `expired before delivery`, and work left by a restart is recovered on boot. Shutdown drains workers for up to 10s; anything unfinished stays persisted for the next process.
- **API-key authentication**: every `/api/v1` endpoint except `/health`, `/ready`, `/docs`, and `/openapi.yaml` now requires an `X-API-Key` header matching an enabled entry in `CONFIG_DIR/api-keys.json`. The key file is hot-reloaded by the configuration watcher (add, disable, or remove a key without a restart); `backend/cmd/keygen` prints a ready-to-paste entry; zero configured keys fails closed with `503` unless `AUTH_DISABLED=true`. The browser UI prompts for the key on the first `401`, stores it in `localStorage`, and offers **Sign out**. OpenAPI now declares `ApiKeyAuth` on every gated operation, and the Kubernetes manifests mount the key file from a Secret.
- **Build version canary**: `GET /api/v1/health` now reports the version injected at build time with `-ldflags "-X main.Version=..."`. The default build reports `dev`; the Docker build accepts `--build-arg VERSION=...`, and the release workflow passes the detected git tag.
- **Notification log retention enforcement**: `LOG_RETENTION_DAYS` (default 90) now prunes old logs at startup and once per day, deleting in batches. `0` or a negative value disables cleanup.
- **Background provider status refresh**: `STATUS_REFRESH_SECONDS` (default 30, clamped to 5–300) controls the registry refresh loop, and provider responses expose the additive `status_checked_at` timestamp.

### Changed
- **Canonical `rate-limits.json` filename**: the limits file is now `rate-limits.json` throughout. The legacy `rate_limits.json` is still read, with a startup warning that names the canonical file; when both exist, `rate-limits.json` wins and the legacy file is reported as ignored. Samples and documentation use the canonical name.
- **Kubernetes config storage is now a writable PVC seeded from the Secret**: the OKD overlay mounts `notimulti-config` (100Mi, RWO) at `/app/configs` read-write so provider CRUD persists, and an init container seeds a fresh volume from the `notimulti-config` Secret with `cp -n` (no-clobber). After first boot the Secret is bootstrap-only: edits to it no longer reach the running configuration, and `api-keys.json` lives on the PVC, so key rotation moves from `oc edit secret` to updating the file on the volume. See `deploy/k8s/overlays/okd-hermes-playground/README.md`.
- `GET /api/v1/providers` and `GET /api/v1/providers/:id` now serve cached provider status instead of performing live probes per request, so dashboard polling no longer blocks on Telegram or SMTP round-trips.
- Telegram sends use `github.com/PaulSonOfLars/gotgbot/v2` with context-aware requests and real HTTP timeouts.
- Email sends use `github.com/wneessen/go-mail` with `DialAndSendWithContext`, so the configured timeout bounds dial, TLS, AUTH, and send.
- The build now requires Go 1.26.10 (the minimum declared by go-mail); the Docker builder uses `golang:1.26-alpine`.

### Security
- Upgraded `golang.org/x/crypto` to v0.59.0, `golang.org/x/net` to v0.63.0 and `github.com/quic-go/quic-go` to v0.66.0, and cleared the `github.com/yuin/goldmark` advisory (the module is no longer in the module graph), removing the previously recorded OSV advisories. One accepted residual remains: `rsc.io/pdf` v0.1.1 (GO-2026-5781) is module-graph-only and is not compiled into the server — see `docs/DEPENDENCY_AUDIT.md`.

## [2.0.0] - 2025-11-08

### Added - Phase 2: Enhanced Deployment & Operations

#### User Story 1: Notification History (P1)
- **Notification history API** `GET /api/v1/notifications/history` with filtering and pagination
- **Cursor-based pagination** for efficient browsing of large history datasets
- **Advanced filters**: provider ID, provider type, status, date range, test/production toggle
- **Sorting options**: ascending/descending by creation date
- **History detail API** `GET /api/v1/notifications/:id` for individual notification details
- **Async notification logger** with buffered queue (1000 entries) and 5-second batch flush
- **UI history page** at `/history` with interactive filters and pagination controls
- **Performance**: Queries <1s for 100k+ records with optimized indexes

#### User Story 2: Provider Testing (P2)
- **Provider test API** `POST /api/v1/providers/:id/test` for validating provider configuration
- **Test mode flag** (`is_test`) to distinguish test notifications from production
- **Test recipient configuration** via `test_recipient` in provider config
- **Test metadata tracking**: last test timestamp and result status
- **UI test button** on each provider card with result display
- **Test notifications appear in history** with visual indicator

#### User Story 3: Containerization (P3)
- **Multi-stage Dockerfile** with optimized build (<100MB final image)
  - Stage 1: Frontend build (node:18-alpine)
  - Stage 2: Backend build with embedded frontend (golang:1.21-alpine)
  - Stage 3: Runtime (alpine:3.18)
- **Embedded frontend** serving from Go binary (single deployment artifact)
- **Docker Compose** configuration for quick local deployment
- **Kubernetes manifests** (StatefulSet, Service, ConfigMap, PVC, Ingress)
- **Health probes**: liveness (`/api/v1/health`) and readiness (`/api/v1/ready`)
- **Non-root container** user (UID 1000) for security
- **Volume mounting** for configs (read-only) and database (read-write)
- **Environment variables** for containerized deployment
- **Multi-architecture support**: linux/amd64, linux/arm64

#### User Story 4: CI/CD Automation (P4)
- **GitHub Actions workflow** for automated builds and publishing
- **Test enforcement**: backend and frontend tests must pass before build
- **Coverage requirement**: ≥80% code coverage enforced
- **Multi-architecture builds**: amd64 and arm64 via Docker Buildx
- **Layer caching**: GitHub Actions cache for faster builds
- **Security scanning**: Trivy vulnerability scan (fails on CRITICAL/HIGH)
- **Semantic versioning**: automatic tagging (v1.2.3 → 1.2.3, 1.2, 1, latest)
- **Docker Hub publishing**: automatic push on main branch and version tags
- **Pull request builds**: test-only (no publish) for PRs

### Changed

#### Breaking Changes
- **Database schema**: Added `is_test` column to `notification_logs` table
  - **Migration required**: Run `backend/migrations/002_enhanced_deployment.sql`
  - Existing notifications will be marked as non-test (production)
- **Environment variables**: Renamed for container compatibility
  - `SERVER_PORT` → `PORT`
  - `DB_PATH` default changed to `/app/data/notifications.db`
  - `CONFIG_DIR` default changed to `/app/configs`
- **Frontend serving**: Now embedded in Go binary (no separate static file serving required)
- **Provider interface**: Added `GetTestRecipient()` and `Test()` methods
  - **Impact**: Custom providers must implement new methods

#### Non-Breaking Changes
- **Improved logging**: Added structured context for notification operations
- **Database indexes**: Added composite indexes for faster history queries
- **Error messages**: More user-friendly and actionable across API and UI
- **Performance**: Optimized query performance for large datasets

### Fixed
- Concurrent write handling in SQLite with WAL mode
- Provider reload race conditions with proper locking
- Memory leaks in async logger worker goroutine
- Frontend SPA routing for non-API paths

### Performance Improvements
- **History queries**: <1s for 100k records (10x improvement)
- **Docker build**: <5 minutes full, <1 minute incremental
- **Image size**: <100MB (multi-stage build optimization)
- **Provider tests**: <10s including external API calls

### Security Enhancements
- **Container security**: Non-root user, minimal base image
- **Vulnerability scanning**: Automated Trivy scans in CI/CD
- **Sensitive data redaction**: Enhanced to cover all debug modes
- **HTTPS support**: Ready for Ingress/reverse proxy deployment

### Documentation
- **QUICKSTART.md**: Docker-first quick start guide (5-minute deployment)
- **Kubernetes guide**: Complete deployment guide at `deploy/k8s/README.md`
- **CI/CD guide**: GitHub Actions workflow documentation at `.github/workflows/README.md`
- **Migration guide**: Database migration script with rollback instructions
- **Updated README.md**: Added Docker, Kubernetes, and CI/CD sections

### Developer Experience
- **Simplified deployment**: Single `docker-compose up` command
- **Local development**: Frontend dist embedded for easier backend testing
- **CI/CD automation**: No manual Docker builds or publishing required
- **Test coverage**: Automated enforcement in CI pipeline

## [1.0.0] - 2025-11-06

### Added

#### User Story 1: Send Notifications via REST API (P1)
- REST API endpoint `POST /api/v1/notifications` for sending notifications
- Telegram provider implementation with exponential backoff retry logic
- Email provider (SMTP) implementation with TLS/STARTTLS support
- Provider interface and registry for managing multiple provider instances
- SQLite database for notification history and audit trail
- Structured JSON logging with configurable levels (DEBUG, INFO, WARN, ERROR)
- Health check endpoint `GET /api/v1/health`
- Request validation with detailed error messages for field-level errors
- Support for notification priorities (low, normal, high)
- Support for custom metadata (up to 10 key-value pairs per notification)

#### User Story 2: Dynamic Provider Configuration (P2)
- File-based configuration using JSON files in `configs/` directory
- File system watching with automatic provider reload on configuration changes
- Configuration validation before applying changes (malformed configs rejected)
- Atomic provider replacement during configuration updates
- Debounced file watching to prevent reload storms during editor saves
- Graceful error handling for invalid configurations (keeps existing provider active)
- Configuration change detection within 30 seconds (typical: <5 seconds)
- Support for enabling/disabling providers without restart

#### User Story 3: View Current Server Configuration (P3)
- Read-only web UI for monitoring provider status
- Dashboard view showing all configured providers
- Provider list endpoint `GET /api/v1/providers`
- Provider detail endpoint `GET /api/v1/providers/:id`
- Sensitive field masking in API responses (tokens, passwords)
- Auto-refresh every 30 seconds for real-time status updates
- Status indicators: active, error, disabled, initializing
- Responsive UI with Tailwind CSS (mobile-friendly)

#### Technical Features
- Go 1.21+ backend with Gin web framework
- Vue 3 + Vite + Tailwind CSS frontend
- SQLite 3 for metadata persistence with WAL mode
- Concurrent request handling (100+ concurrent requests supported)
- Graceful shutdown with proper resource cleanup
- CORS middleware for frontend-backend communication
- Request ID propagation for distributed tracing
- Environment-based configuration via .env files

### Supported Providers

- **Telegram**: Send messages via Telegram Bot API
  - Markdown and HTML parse modes
  - Rate limiting with exponential backoff
  - Timeout configuration (default: 5s)
  - Retry logic for transient failures (max 3 retries)

- **Email (SMTP)**: Send emails via SMTP
  - TLS/STARTTLS support
  - Connection pooling for performance
  - Plain text and HTML email bodies
  - Subject and metadata support
  - Timeout configuration (default: 30s)
  - Retry logic for transient failures (max 3 retries)

### Performance

- API response time: <2s (p95) for 100 concurrent requests
- Configuration reload: <5s (typically <2s)
- UI interaction: <200ms (p95)
- Provider change detection: <30s (typically <5s)

### Security

- Sensitive data redaction in logs (tokens, passwords)
- File permission recommendations for configuration files
- Masked sensitive fields in API responses
- Secure SMTP connection support (TLS/STARTTLS)

### Testing

- Comprehensive test suite with 80%+ code coverage
- Contract tests for all API endpoints
- Integration tests for file watching and configuration reload
- Unit tests for all core components
- End-to-end tests for complete workflows

### Documentation

- README.md with quick start guide and architecture overview
- Quickstart guide with step-by-step setup instructions
- OpenAPI 3.0 specification for REST API
- Environment variable documentation
- Production deployment guide

## Known Limitations

### v1.0.0
- **No WebSocket support**: UI uses polling (30s interval) instead of real-time updates
- **No message queue**: Notifications are sent synchronously (no guaranteed delivery on server crash)
- **Single instance**: No horizontal scaling support (SQLite limitation)
- **No attachment support**: Email provider doesn't support attachments yet
- **No retry queue**: Failed notifications are logged but not automatically retried
- **Limited provider types**: Only Telegram and Email supported (no SMS, Slack, Discord, etc.)
- **No configuration UI**: Provider configurations must be edited as JSON files
- **No notification templates**: Messages must be constructed by the client application
- **No rate limiting**: No per-provider or per-client rate limiting

### Workarounds
- **Real-time updates**: Implement WebSocket endpoint in future version or use Server-Sent Events
- **Guaranteed delivery**: Use external message queue (Redis, RabbitMQ) in future version
- **Horizontal scaling**: Migrate to PostgreSQL for multi-instance support
- **Attachments**: Use base64 encoding in metadata as temporary workaround
- **Retry queue**: Implement background job processor in future version

## Future Roadmap

### v1.1.0 (Planned)
- Additional providers: SMS (Twilio), Slack, Discord, Microsoft Teams
- Notification templates with variable substitution
- WebSocket support for real-time UI updates
- Email attachment support

### v1.2.0 (Planned)
- Retry queue for failed notifications
- Rate limiting per provider and per client
- Notification scheduling (send at specific time)
- Bulk notification sending
- Configuration UI (web-based provider management)

### v2.0.0 (Planned)
- PostgreSQL support for horizontal scaling
- Message queue integration (Redis, RabbitMQ)
- Prometheus metrics export
- Webhook callbacks for delivery confirmation
- Multi-tenancy support

## Migration Notes

### Upgrading to v1.0.0
This is the initial release. No migration required.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for contribution guidelines.

## License

See [LICENSE](LICENSE) for license information.

---

For detailed feature specifications, see [specs/001-notification-server/spec.md](specs/001-notification-server/spec.md).
