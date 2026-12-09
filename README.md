# Notimulti - Centralized Notification Server

> A simple, lightweight notification server that routes messages through multiple provider channels (Telegram, Email) via REST API.

[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&logo=go)](https://go.dev/)
[![Vue Version](https://img.shields.io/badge/Vue-3.3+-4FC08D?style=flat&logo=vue.js)](https://vuejs.org/)
[![License](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

## 🚀 Quick Start

**🐳 Docker Quick Start (Recommended)**

Get up and running in under 5 minutes with Docker:

```bash
# Clone the repository
git clone https://github.com/developertyrone/notimulti.git
cd notimulti

# Create a provider configuration
mkdir -p configs
cat > configs/telegram-example.json <<EOF
{
  "id": "telegram-example",
  "type": "telegram",
  "enabled": true,
  "config": {
    "bot_token": "YOUR_BOT_TOKEN",
    "default_chat_id": "YOUR_CHAT_ID"
  }
}
EOF

# Start with Docker Compose (pulls prebuilt image).
# The first start creates configs/api-keys.json with one admin key and prints
# it once to stdout; the configs/ mount must be writable.
docker-compose -f deploy/docker-compose.yml up -d
export NOTIMULTI_API_KEY="$(docker-compose -f deploy/docker-compose.yml logs notimulti \
  | sed -n 's/.* key: //p' | head -1)"

# Build locally (uses current source/Dockerfile)
docker-compose -f deploy/docker-compose.local.yml up -d --build

# Access the web UI
open http://localhost:8080
```

Already managing keys yourself? Set `CONFIG_AUTO_INIT=false` and provision
`CONFIG_DIR/api-keys.json` (the server never rewrites an existing file).

📖 **Full Docker Guide:** See [QUICKSTART.md](QUICKSTART.md)

📦 **Kubernetes Deployment:** See [deploy/k8s/README.md](deploy/k8s/README.md)

---

**💻 Development Setup**

### Prerequisites

- Go 1.26+
- Node.js 18+
- SQLite 3

### Installation

```bash
# Clone the repository
git clone https://github.com/developertyrone/notimulti.git
cd notimulti

# Set up backend
cd backend
go mod download
cp .env.example .env
# Edit .env with your configuration

# The first backend start creates configs/api-keys.json with one admin key
# and prints it once to stdout (see Authentication). To provision it yourself,
# set CONFIG_AUTO_INIT=false and generate an entry with:
#   go run ./cmd/keygen -id local -admin

# Set up frontend
cd ../frontend
npm install

# Start backend (terminal 1)
cd backend
go run cmd/server/main.go

# Start frontend (terminal 2)
cd frontend
npm run dev
```

### Send Your First Notification

```bash
# Create a Telegram provider config
cat > backend/configs/telegram-test.json << EOF
{
  "id": "telegram-test",
  "type": "telegram",
  "enabled": true,
  "config": {
    "bot_token": "YOUR_BOT_TOKEN",
    "default_chat_id": "YOUR_CHAT_ID",
    "parse_mode": "Markdown"
  }
}
EOF

# Use the key from backend/configs/api-keys.json (see Authentication)
export NOTIMULTI_API_KEY="nm_..."

# Send a notification
curl -X POST http://localhost:8080/api/v1/notifications \
  -H "Content-Type: application/json" \
  -H "X-API-Key: $NOTIMULTI_API_KEY" \
  -d '{
    "provider_id": "telegram-test",
    "recipient": "YOUR_CHAT_ID",
    "message": "Hello from Notimulti! 🎉"
  }'
```

## 📖 Features

### ✅ User Story 1: Send Notifications via REST API
- 🔌 **REST API** for sending notifications to multiple providers
- 📱 **Telegram support** with Markdown/HTML formatting
- 📧 **Email support** with SMTP/TLS
- 🔄 **Automatic retry** with exponential backoff
- 📊 **SQLite logging** for audit trail
- ⚡ **High throughput** (100+ concurrent requests)

### ✅ User Story 2: Dynamic Provider Configuration
- 📁 **File-based config** (JSON files in `configs/` directory)
- 🔄 **Auto-reload** on configuration changes (<30s detection)
- ✅ **Validation** before applying changes
- 🔀 **Atomic updates** without downtime
- 🛡️ **Error resilience** (keeps old config on failure)

### ✅ User Story 3: View Current Configuration
- 🎨 **Web dashboard** for monitoring provider status
- 🔒 **Sensitive data masking** (tokens, passwords)
- 📊 **Cached provider status** refreshed in the background (every 30s by default), so dashboard polling never triggers live probes
- 📱 **Mobile-responsive** UI with Tailwind CSS

## 🏗️ Architecture

```
┌─────────────┐          ┌──────────────────┐          ┌────────────┐
│   Client    │   HTTP   │   REST API       │          │  Providers │
│ Application │─────────▶│   (Gin Router)   │─────────▶│            │
└─────────────┘          └──────────────────┘          │  Telegram  │
                                  │                     │   Email    │
                                  │                     └────────────┘
                                  ▼                            ▲
                         ┌──────────────────┐                 │
                         │  Provider        │─────────────────┘
                         │  Registry        │
                         └──────────────────┘
                                  │
                         ┌────────┴────────┐
                         ▼                 ▼
                ┌──────────────┐  ┌──────────────┐
                │  File        │  │  SQLite      │
                │  Watcher     │  │  Database    │
                └──────────────┘  └──────────────┘
                         ▲
                         │
                    JSON Configs
```

### Technology Stack

**Backend:**
- Go 1.26+ with Gin web framework
- fsnotify for file watching
- gotgbot/v2 for context-aware Telegram integration
- go-mail for context-aware SMTP email
- SQLite 3 for persistence

**Frontend:**
- Vue 3 (Composition API)
- Vite 5 (dev server & build)
- Tailwind CSS 3 (styling)

## 📚 API Documentation

### Authentication

Every endpoint except the four anonymous operational paths — `/api/v1/health`,
`/api/v1/ready`, `/api/v1/docs`, and `/api/v1/openapi.yaml` — requires an API
key in the `X-API-Key` header:

```bash
curl -H "X-API-Key: $NOTIMULTI_API_KEY" http://localhost:8080/api/v1/providers
```

Keys live in `$CONFIG_DIR/api-keys.json` (`./configs/api-keys.json` locally,
`/app/configs/api-keys.json` in the container). On a first start with no key
file the server creates one containing a single admin key (id `initial-admin`)
and prints that key **once** to stdout in a marked block; capture it then,
because later starts are silent. The directory must be writable. Existing
files are never modified, and an invalid file refuses startup rather than
being repaired. Set `CONFIG_AUTO_INIT=false` to disable generation entirely
when configuration is seeded from elsewhere. The generated key is ordinary —
edit, disable or remove it like any other entry.

Create one entry per key; only entries with `"enabled": true` and a non-empty
`key` are accepted:

```json
{
  "keys": [
    {
      "id": "ci-runner",
      "key": "nm_<32 random bytes, base64url>",
      "enabled": true
    },
    {
      "id": "ops-admin",
      "key": "nm_<32 random bytes, base64url>",
      "enabled": true,
      "admin": true
    }
  ]
}
```

`"admin"` is optional and defaults to `false`. Every enabled key is send-only
by default: it may send notifications and read history and provider
information. Setting `"admin": true` additionally grants write authority for
provider configuration, so existing key files keep their current behaviour
until an operator opts a key in. A valid send-only key that attempts a provider
write receives `403 {"error":"admin key required"}`; it is not a credential
failure.

Generate a ready-to-paste entry with the bundled `keygen` command (run from
`backend/`). Add `-admin` to mint an admin key:

```bash
cd backend
go run ./cmd/keygen -id ci-runner          # send-only (default)
go run ./cmd/keygen -id ops-admin -admin   # admin authority
```

```json
{
  "id": "ops-admin",
  "key": "nm_...",
  "enabled": true,
  "admin": true
}
```

The browser UI asks for the key on the first `401`, stores it in
`localStorage` under `notimulti_api_key`, retries the failed request, and offers
**Sign out** to clear it. The UI's provider-configuration writes therefore need
an admin key; read pages work with any valid key. The key is never rendered
back into the page or written to the logs.

#### Authentication errors

| Status | Response body | Meaning |
|--------|---------------|---------|
| `401` | `{"error":"invalid or missing API key"}` | The header is missing or matches no enabled key. The response also sets `WWW-Authenticate: X-API-Key`. |
| `403` | `{"error":"admin key required"}` | The key is valid but send-only, and the request is a provider configuration write. The credential is accepted; its authority is not sufficient. |
| `503` | `{"error":"no API keys configured; set AUTH_DISABLED=true for local development"}` | The key file is missing, empty, or has no enabled entries (a file that is malformed at startup also leaves zero keys). This is a configuration failure, not a bad credential. |

Rejections are logged at `WARN` with the client IP, method, path, and a masked
key (at most the first eight characters). The full key is never logged.

#### Rotating keys

Edit `api-keys.json` and save; the configuration watcher debounces writes for
300 ms and reloads the key set. No restart is needed.

- **Add** an entry with `"enabled": true` to grant access.
- **Promote** a key to admin by adding `"admin": true`; remove the field (or
  set it to `false`) to demote it back to send-only.
- **Disable** an entry by setting `"enabled": false`.
- **Revoke** a key by deleting its entry.

A malformed edit keeps the last known-good key set and logs an `ERROR` (a file
that is malformed at startup leaves zero keys, so gated requests return `503`).
Deleting the file revokes every key.

#### `AUTH_DISABLED` (local development only)

Set `AUTH_DISABLED=true` to accept every request without a key. This is an
explicit local-development escape hatch: anyone who can reach the port can send
notifications, read history, and modify provider configuration, because the
mode also grants admin authority. The server logs a loud `WARN` at startup while
it is enabled. Unset, `false`, and `0` keep authentication enabled; invalid
values also keep it enabled and log a warning.

### Endpoints

Except for the anonymous paths listed above, every request must carry
`X-API-Key`.

#### Health Check

Anonymous — no API key required.

```http
GET /api/v1/health
```

**Response:**
```json
{
  "status": "ok",
  "version": "dev",
  "timestamp": "2025-11-06T10:30:00Z"
}
```

`version` is the build version injected at build time (`-X main.Version=...`). Local builds report `dev`; release images report their git tag.

#### Send Notification
```http
POST /api/v1/notifications
Content-Type: application/json
X-API-Key: nm_...
```

**Request Body:**
```json
{
  "provider_id": "telegram-alerts",
  "recipient": "-1001234567890",
  "message": "Server alert: High CPU usage",
  "priority": "high",
  "metadata": {
    "source": "monitoring-system",
    "severity": "warning"
  }
}
```

**Response (201 Created):**
```json
{
  "id": "42",
  "status": "queued",
  "timestamp": "2025-11-06T10:30:00Z",
  "message": "notification queued for delivery"
}
```

#### Delivery guarantees

`201 Created` means the notification row is **persisted and queued**, not that
the provider has received it. The server commits the row with
`status = pending` before writing the response; if that database write fails
the request returns `500` and no id is issued. Delivery then happens
asynchronously:

- A fixed pool of `QUEUE_WORKERS` workers (default `4`, clamped to `1`–`32`)
  sends queued notifications. The in-memory queue holds 1024 ids; when it is
  full, requests are still accepted because the row is already durable, and
  the scheduler's due-scan picks the row up on its next tick (every 5s).
- Retryable provider failures are rescheduled with `status = retrying` up to
  `QUEUE_MAX_ATTEMPTS` total sends (default `3`, integer ≥ 1). The nominal
  backoff is 1s, 10s, then 1m, each ±20% jitter; with the default budget the
  1s and 10s delays apply. Non-retryable errors fail immediately.
- Unfinished work older than `QUEUE_MAX_AGE` (default `1h`, Go duration
  syntax) is marked `failed` with `expired before delivery` instead of being
  replayed.
- Unfinished rows survive restarts and deploys: shutdown drains workers for up
  to 10s, and the next boot re-enqueues due work within the maximum age,
  logging the recovered and expired counts.
- Delivery state is visible in the history API as `pending`, `retrying`,
  `sent`, or `failed`, with the number of `attempts` and the final
  `error_message`.

Operators tune `QUEUE_WORKERS` to match provider rate limits,
`QUEUE_MAX_ATTEMPTS` to trade retry persistence against upstream calls, and
`QUEUE_MAX_AGE` to bound how stale a replayed notification may be. Workers are
goroutines in the single server process; this release does not support
multiple replicas.

#### List Providers
```http
GET /api/v1/providers
X-API-Key: nm_...
```

**Response:**
```json
{
  "providers": [
    {
      "id": "telegram-alerts",
      "type": "telegram",
      "status": "active",
      "last_updated": "2025-11-06T10:00:00Z"
    }
  ]
}
```

#### Get Provider Details
```http
GET /api/v1/providers/:id
X-API-Key: nm_...
```

**Response:**
```json
{
  "id": "telegram-alerts",
  "type": "telegram",
  "status": "active",
  "enabled": true,
  "last_updated": "2025-11-06T10:00:00Z",
  "config": {
    "default_chat_id": "-1001234567890",
    "parse_mode": "Markdown",
    "bot_token": "****masked****"
  }
}
```

For full API specification, see [specs/001-notification-server/contracts/openapi.yaml](specs/001-notification-server/contracts/openapi.yaml).

## ⚙️ Configuration

### Provider Configuration

Create JSON files in `backend/configs/` directory:

**Telegram Provider (`telegram-alerts.json`):**
```json
{
  "id": "telegram-alerts",
  "type": "telegram",
  "enabled": true,
  "config": {
    "bot_token": "1234567890:ABCdefGHIjklMNOpqrsTUVwxyz",
    "default_chat_id": "-1001234567890",
    "parse_mode": "Markdown",
    "timeout_seconds": 5
  }
}
```

**Email Provider (`email-prod.json`):**
```json
{
  "id": "email-prod",
  "type": "email",
  "enabled": true,
  "config": {
    "smtp_host": "smtp.gmail.com",
    "smtp_port": 587,
    "username": "your-email@gmail.com",
    "password": "your-app-password",
    "from_address": "your-email@gmail.com",
    "from_name": "Notification Server",
    "use_tls": true,
    "timeout_seconds": 30
  }
}
```

### Environment Variables

Create `backend/.env` from `.env.example`:

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8080` | HTTP port for the API and UI |
| `LOG_LEVEL` | `INFO` | Log level: `DEBUG`, `INFO`, `WARN`, `ERROR` |
| `LOG_FORMAT` | `json` | Log format: `json` or `text` |
| `CONFIG_DIR` | `./configs` (container: `/app/configs`) | Provider configuration directory (also holds `api-keys.json` and `rate-limits.json`) |
| `CONFIG_AUTO_INIT` | unset (bootstrap enabled) | First-run creation of a missing `api-keys.json` (one generated admin key, printed once) and `rate-limits.json` (defaults). `false`, `0` or `no` disables it; any other value keeps it enabled. |
| `AUTH_DISABLED` | unset (authentication enabled) | Local-development escape hatch; `true` accepts every request without an API key and logs a startup warning. Never enable in production. |
| `DB_PATH` | `./notimulti.db` (container: `/app/data/notifications.db`) | SQLite database file |
| `STATUS_REFRESH_SECONDS` | `30` | Seconds between background provider status checks; clamped to the 5–300 range |
| `LOG_RETENTION_DAYS` | `90` | Days to keep notification logs; `0` or a negative value disables cleanup |
| `QUEUE_WORKERS` | `4` | Delivery worker goroutines; integers outside the 1–32 range clamp to the nearest bound |
| `QUEUE_MAX_ATTEMPTS` | `3` | Total sends per notification (integer ≥ 1); retryable failures use the 1s/10s/1m backoff schedule |
| `QUEUE_MAX_AGE` | `1h` | Go duration; unfinished work older than this is marked failed with `expired before delivery` |

Provider status is cached in the registry and refreshed in the background every
`STATUS_REFRESH_SECONDS` (default 30). `GET /api/v1/providers` and the dashboard
read that cache, so polling no longer triggers live Telegram or SMTP probes; the
test button updates the cached status immediately. Retention cleanup runs at
startup and then daily.

## 🧪 Testing

### Run All Tests

```bash
# Backend tests
cd backend
go test ./... -v

# Backend tests with coverage
go test ./... -coverprofile=coverage.out
go tool cover -html=coverage.out

# Frontend tests
cd frontend
npm test

# Frontend tests with coverage
npm test -- --coverage
```

### Run Specific Test Suites

```bash
# Contract tests (API endpoints)
go test ./tests/contract/... -v

# Integration tests (file watching, database)
go test ./tests/integration/... -v

# Unit tests
go test ./tests/unit/... -v
```

## 🚀 Production Deployment

### 🐳 Docker Deployment

**Recommended for production use.** The server is packaged as a single container with embedded frontend.

```bash
# Build the Docker image (VERSION is reported by /api/v1/health)
docker build --build-arg VERSION=1.2.3 -t notimulti:1.2.3 .

# Run with Docker Compose
docker-compose -f deploy/docker-compose.yml up -d
```

**Features:**
- ✅ Multi-stage build (<100MB image size)
- ✅ Non-root user (UID 1000)
- ✅ Health checks for liveness/readiness
- ✅ Volume mounting for configs and database
- ✅ Automatic restart on failure
- ✅ Entry-point auto-fixes bind-mount permissions before dropping to the non-root user, so you rarely need manual `chown`

📖 **Full Guide:** [QUICKSTART.md](QUICKSTART.md)

---

### ☸️ Kubernetes Deployment

**For orchestrated production environments.**

```bash
# Add a real key to deploy/k8s/api-keys-secret.yaml first
kubectl apply -f deploy/k8s/api-keys-secret.yaml

# Apply Kubernetes manifests
kubectl apply -f deploy/k8s/configmap.yaml
kubectl apply -f deploy/k8s/deployment.yaml
kubectl apply -f deploy/k8s/service.yaml

# Optional: External access with Ingress
kubectl apply -f deploy/k8s/ingress.yaml
```

**Includes:**
- StatefulSet with database persistence
- Liveness and readiness probes
- Resource limits and security context
- ConfigMap for provider configuration
- Secret volume for `api-keys.json`
- Optional Ingress for HTTPS

📦 **Full Guide:** [deploy/k8s/README.md](deploy/k8s/README.md)

---

### � CI/CD - Automated Builds

**Automated Docker image builds with GitHub Actions.**

Every push to `main` or version tag automatically:
- ✅ Runs full test suite (backend + frontend)
- ✅ Enforces 80% code coverage
- ✅ Builds multi-arch Docker images (amd64, arm64)
- ✅ Scans for security vulnerabilities
- ✅ Pushes to Docker Hub

**Quick Start:**
```bash
# Pull latest image
docker pull developertyrone/notimulti:latest

# Or specific version
docker pull developertyrone/notimulti:1.0.0
```

### 🔢 Automated Versioning & Releases

- Every merge to `main` automatically bumps the patch version and pushes a new `vX.Y.Z` tag via the **Auto Semantic Versioning** workflow. The Docker pipeline now stalls briefly (up to ~5 minutes) while it waits for that tag to land on the commit, then stamps the Docker image with `1.2.3`, `1.2`, `1`, and `latest` in the same run—no extra triggers required.
- Need to cut a minor or major release? Dispatch the workflow with the desired bump level (requires the [GitHub CLI](https://cli.github.com/) and repo access):

```bash
gh workflow run "Auto Semantic Versioning" -f bump=minor
# or
gh workflow run "Auto Semantic Versioning" -f bump=major
```

**Legacy manual tagging (still supported):**
```bash
git tag v1.0.0
git push origin v1.0.0
# GitHub Actions builds and publishes automatically
```

**Required GitHub Secrets:**
- `DOCKERHUB_USERNAME` - Your Docker Hub username
- `DOCKERHUB_TOKEN` - Docker Hub access token ([create here](https://hub.docker.com/settings/security))

🔧 **Full Guide:** [.github/workflows/README.md](.github/workflows/README.md)

**Image Tags:**
- `latest` - Latest main branch build
- `1.2.3`, `1.2`, `1` - Semantic version tags
- `sha-abc123` - Specific commit SHA
- `pr-42` - Pull request builds (not pushed)

---

### �🖥️ Traditional Deployment

Build Production Artifacts

```bash
# Build backend binary
cd backend
go build -o notimulti-server -ldflags="-s -w" ./cmd/server

# Build frontend static files
cd frontend
npm run build
```

### Systemd Service (Linux)

Create `/etc/systemd/system/notimulti.service`:

```ini
[Unit]
Description=Notimulti Notification Server
After=network.target

[Service]
Type=simple
User=notimulti
Group=notimulti
WorkingDirectory=/opt/notimulti
ExecStart=/opt/notimulti/notimulti-server
Restart=on-failure
RestartSec=5s

# Environment
Environment="LOG_LEVEL=INFO"
Environment="LOG_FORMAT=json"
Environment="CONFIG_DIR=/etc/notimulti/configs"
Environment="DB_PATH=/var/lib/notimulti/notifications.db"
Environment="PORT=8080"

# Security
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/notimulti /etc/notimulti/configs

[Install]
WantedBy=multi-user.target
```

Enable and start:
```bash
sudo systemctl daemon-reload
sudo systemctl enable notimulti
sudo systemctl start notimulti
sudo systemctl status notimulti
```

### Reverse Proxy (Nginx)

```nginx
server {
    listen 80;
    server_name notifications.example.com;

    location /api/ {
        proxy_pass http://localhost:8080/api/;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }

    location / {
        root /opt/notimulti/frontend/dist;
        try_files $uri $uri/ /index.html;
    }
}
```

## 🔒 Security Considerations

1. **API authentication:**
   - All endpoints except `/health`, `/ready`, `/docs`, and `/openapi.yaml` require the `X-API-Key` header.
   - Keep `api-keys.json` at mode `600` and rotate keys by editing the file; the watcher reloads it without a restart.
   - A first start with bootstrap enabled prints one newly generated admin key to stdout (container/pod logs). Capture it once and treat those logs as sensitive; the key is never written to structured logs or the database. Deployments that seed configuration externally set `CONFIG_AUTO_INIT=false`.
   - Never enable `AUTH_DISABLED` outside local development. See [Authentication](#authentication).

2. **File Permissions:**
   ```bash
   chmod 600 backend/.env
   chmod 600 backend/configs/*.json
   chmod 600 backend/notimulti.db
   ```

3. **Secret Management:**
   - Never commit `.env`, provider configs, or `api-keys.json` to version control
   - Use secret management tools (Vault, AWS Secrets Manager) for production

4. **Network Security:**
   - Use reverse proxy with TLS/SSL
   - Configure firewall rules

5. **Monitoring:**
   - Monitor logs for errors and security events, including `401`/`503` spikes
   - Set up alerts for critical failures
   - Track disk usage for database growth

## 🐛 Troubleshooting

### Backend Won't Start

**Issue:** `panic: database is locked`
```bash
# Solution: Enable WAL mode (already configured in code)
# Or close other connections to the database
```

**Issue:** `Error loading provider: invalid bot token`
```bash
# Solution: Verify Telegram bot token
curl https://api.telegram.org/bot<YOUR_TOKEN>/getMe
```

### Configuration Not Reloading

**Issue:** Changes to config files not detected
```bash
# Check file watcher is running
# macOS: Increase file descriptor limit
ulimit -n 1024
```

### Notifications Not Delivering

**Issue:** Telegram messages not received
```bash
# Verify bot token and chat ID
# Ensure bot is added to the chat/channel
```

**Issue:** Emails not sending
```bash
# Check SMTP credentials and port
# Gmail: Use App Password instead of regular password
# Verify TLS/STARTTLS configuration
```

## 📊 Performance

- **API Response Time:** <2s (p95) for 100 concurrent requests
- **Configuration Reload:** <5s (typical: <2s)
- **UI Interaction:** <200ms (p95)
- **Provider Change Detection:** <30s (typical: <5s)

## 🗺️ Roadmap

See [CHANGELOG.md](CHANGELOG.md) for detailed feature roadmap.

**v1.1.0 (Planned):**
- SMS provider (Twilio)
- Slack, Discord, Microsoft Teams providers
- Notification templates

**v1.2.0 (Planned):**
- Retry queue for failed notifications
- Rate limiting
- Notification scheduling
- Configuration UI

**v2.0.0 (Planned):**
- PostgreSQL support
- Message queue integration
- Prometheus metrics
- Webhook callbacks

## 📄 License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.

## 🤝 Contributing

Contributions are welcome! Please see [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines.

## 📧 Support

- **Issues:** [GitHub Issues](https://github.com/developertyrone/notimulti/issues)
- **Documentation:** [specs/001-notification-server/](specs/001-notification-server/)
- **API Docs:** [OpenAPI Specification](specs/001-notification-server/contracts/openapi.yaml)

---

Made with ❤️ by [developertyrone](https://github.com/developertyrone)
