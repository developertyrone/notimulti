# Quickstart Guide: Enhanced Deployment & Operations

**Feature**: 002-enhanced-deployment  
**Date**: 2025-11-06  
**Purpose**: Get the notification server running with Docker in under 5 minutes

## Prerequisites

- Docker 20.10+ and Docker Compose 2.0+
- Git (to clone the repository)
- Basic understanding of notification providers (Telegram bot token or SMTP credentials)

## Quick Start with Docker Compose

### 1. Clone and Navigate

```bash
git clone https://github.com/yourusername/notimulti.git
cd notimulti
```

### 2. Create Provider Configuration

Create a Telegram provider configuration file:

```bash
mkdir -p configs
cat > configs/telegram-example.json <<EOF
{
  "id": "telegram-example",
  "type": "telegram",
  "enabled": true,
  "config": {
    "bot_token": "YOUR_BOT_TOKEN_HERE",
    "default_chat_id": "YOUR_CHAT_ID_HERE",
    "parse_mode": "Markdown",
    "timeout_seconds": 5
  }
}
EOF
```

**Getting Telegram Credentials**:
1. Talk to [@BotFather](https://t.me/BotFather) on Telegram
2. Send `/newbot` and follow instructions to get your `bot_token`
3. Get your chat ID by messaging [@userinfobot](https://t.me/userinfobot)

Or create an Email provider:

```bash
cat > configs/email-example.json <<EOF
{
  "id": "email-example",
  "type": "email",
  "enabled": true,
  "config": {
    "smtp_host": "smtp.gmail.com",
    "smtp_port": 587,
    "username": "your-email@gmail.com",
    "password": "your-app-password",
    "from_address": "your-email@gmail.com",
    "from_name": "Notimulti Server",
    "use_tls": true,
    "timeout_seconds": 30
  }
}
EOF
```

### 3. API Key: Generated on First Start (Recommended)

You no longer need to create `configs/api-keys.json` before the first start.
When the server starts and the file is absent, it creates one containing a
single **admin** key (id `initial-admin`) and prints that key **once** to
stdout in a marked block:

```
================================================================
 notimulti: generated an initial admin API key
 id:  initial-admin
 key: nm_…
 This key is shown ONCE. Store it now; use it as X-API-Key.
 Change or rotate it by editing api-keys.json.
================================================================
```

Capture it from the first start's logs (step 4) and store it securely. Every
later start is silent. If you lose the key, read `configs/api-keys.json` (mode
`600`) or rotate it as described in [Rotate an API Key](#rotate-an-api-key).

Every endpoint except `/api/v1/health`, `/api/v1/ready`, `/api/v1/docs`, and
`/api/v1/openapi.yaml` requires an `X-API-Key` header. The generated key is an
ordinary entry: it has admin authority so the Settings page can configure
providers immediately, and it can be disabled, rotated or removed like any
other key.

If you prefer to create the file yourself (or run with
`CONFIG_AUTO_INIT=false`), `keygen` still works. It requires Go, and manual
entries are send-only unless you pass `-admin`:

```bash
# keygen prints one ready-to-paste entry, e.g.
# {"id":"quickstart","key":"nm_...","enabled":true,"admin":true}
(cd backend && go run ./cmd/keygen -id quickstart -admin) > /tmp/notimulti-key-entry.json

# Wrap the entry in the keys array required by api-keys.json
{ echo '{"keys": ['; cat /tmp/notimulti-key-entry.json; echo ']}'; } > configs/api-keys.json

# Used by the curl examples below
export NOTIMULTI_API_KEY="$(sed -n 's/.*"key": "\(.*\)",/\1/p' /tmp/notimulti-key-entry.json)"
```

Existing files are never overwritten. An invalid `api-keys.json` refuses startup
instead of being repaired, and a near-miss name such as `api_keys.json` is
reported instead of triggering generation. `CONFIG_AUTO_INIT=false` disables
generation entirely for deployments that seed configuration externally.

### 4. Start the Server

```bash
docker-compose up -d
```

This will:
- Build the Docker image with backend and frontend
- Start the notification server on http://localhost:8080
- Mount `configs/` directory for provider configurations
- Mount `data/` directory for SQLite database persistence

On the first start, capture the generated admin key into the variable used by
the examples below (the banner appears only once):

```bash
export NOTIMULTI_API_KEY="$(docker-compose logs notimulti \
  | sed -n 's/.* key: //p' | head -1)"
```

The `configs/` directory must be writable by the container: first-run
generation and Settings writes persist there. If it is read-only, the server
logs the bootstrap failure, prints no key, and gated endpoints return `503`.

To validate the configuration without starting the server, run check mode. It is
strictly read-only and exits `0` clean, `1` fatal, `2` degraded:

```bash
docker compose run --rm --no-deps --entrypoint /app/server notimulti --check-config

# Machine-readable form for a deploy script or CI job:
docker compose run --rm --no-deps --entrypoint /app/server notimulti --check-config --json
```

Bypass the entrypoint as shown: the entrypoint creates directories and fixes
ownership, which check mode deliberately never does.

### 5. Verify It's Running

```bash
# Check health endpoint (anonymous — no API key required)
curl http://localhost:8080/api/v1/health

# Expected output:
# {"status":"ok","version":"dev","timestamp":"2025-11-06T10:30:00Z"}

# List providers (gated)
curl -H "X-API-Key: $NOTIMULTI_API_KEY" \
  http://localhost:8080/api/v1/providers

# Expected output:
# {"providers":[{"id":"telegram-example","type":"telegram","status":"active",...}]}
```

### 6. Open the Web UI

Navigate to http://localhost:8080 in your browser. Paste the key from
`configs/api-keys.json` when the UI prompts for it. You should see:
- Dashboard with your configured provider(s)
- "Test" button next to each provider
- Notification history page (empty initially)
- A "Sign out" control that clears the stored key

### 7. Test Your Provider

**Via UI**:
1. Click the "Test" button next to your provider
2. Wait for the result (success or error message)
3. Check your Telegram chat or email inbox for the test message

**Via API**:
```bash
curl -X POST http://localhost:8080/api/v1/providers/telegram-example/test \
  -H "X-API-Key: $NOTIMULTI_API_KEY"

# Expected output:
# {"result":"success","tested_at":"2025-11-06T10:30:00Z","message":"Test notification sent successfully"}
```

### 8. Send a Real Notification

```bash
curl -X POST http://localhost:8080/api/v1/notifications \
  -H "Content-Type: application/json" \
  -H "X-API-Key: $NOTIMULTI_API_KEY" \
  -d '{
    "provider_id": "telegram-example",
    "recipient": "YOUR_CHAT_ID_HERE",
    "message": "Hello from notimulti! 🚀",
    "priority": "normal"
  }'

# Expected output (201 Created — persisted and queued, not yet delivered):
# {"id":"1","status":"queued","timestamp":"2025-11-06T10:30:00Z","message":"notification queued for delivery"}
```

### 9. View Notification History

**Via UI**:
- Navigate to http://localhost:8080/history
- See all sent notifications with status, timestamps, errors
- Use filters to narrow results by provider, status, date

**Via API**:
```bash
curl -H "X-API-Key: $NOTIMULTI_API_KEY" \
  "http://localhost:8080/api/v1/notifications/history?page_size=10"

# Returns paginated notification history
```

## Docker Compose Configuration

The `deploy/docker-compose.yml` file contains:

```yaml
version: '3.8'

services:
  notimulti:
    build:
      context: .
      dockerfile: Dockerfile
    image: notimulti:latest
    container_name: notimulti
    ports:
      - "8080:8080"
    environment:
      - PORT=8080
      - LOG_LEVEL=info
      - CONFIG_DIR=/app/configs
      - DB_PATH=/app/data/notifications.db
      - LOG_RETENTION_DAYS=90
    volumes:
      - ./configs:/app/configs
      - ./data:/app/data
    restart: unless-stopped
    healthcheck:
      test: ["CMD", "wget", "--quiet", "--tries=1", "--spider", "http://localhost:8080/api/v1/health"]
      interval: 30s
      timeout: 10s
      retries: 3
      start_period: 10s
```

**Key Configuration**:
- `configs/` mounted read-write: the first start creates `api-keys.json` and `rate-limits.json` there, and the Settings page writes provider files
- The first start prints one admin key to stdout; later starts are silent. If bootstrap is disabled (`CONFIG_AUTO_INIT=false`), `configs/api-keys.json` must exist or startup refuses
- `data/` mounted for database persistence
- Health check monitors server availability
- `restart: unless-stopped` ensures automatic recovery

## Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | 8080 | HTTP port for API and UI |
| `LOG_LEVEL` | info | Log level (debug, info, warn, error) |
| `CONFIG_DIR` | /app/configs | Provider configuration directory (also holds `api-keys.json` and `rate-limits.json`) |
| `CONFIG_AUTO_INIT` | unset (bootstrap enabled) | First-run creation of a missing `api-keys.json` and `rate-limits.json`. `false`, `0` or `no` disables it (case-insensitive); any other value keeps it enabled. |
| `AUTH_DISABLED` | unset (authentication enabled) | Local-development escape hatch; `true` accepts every request without a key and logs a startup warning. Never enable in production. |
| `DB_PATH` | /app/data/notifications.db | SQLite database file path |
| `STATUS_REFRESH_SECONDS` | 30 | Seconds between background provider status checks; clamped to the 5–300 range |
| `LOG_RETENTION_DAYS` | 90 | Days to keep notification logs; `0` or a negative value disables cleanup |
| `QUEUE_WORKERS` | 4 | Delivery worker goroutines; integers outside the 1–32 range clamp to the nearest bound |
| `QUEUE_MAX_ATTEMPTS` | 3 | Total sends per notification (integer ≥ 1); retryable failures use the 1s/10s/1m backoff schedule |
| `QUEUE_MAX_AGE` | 1h | Go duration; unfinished work older than this is marked failed with `expired before delivery` |

Provider status is cached and refreshed in the background by the server. The
dashboard and `GET /api/v1/providers` read the cached status, so UI polling no
longer triggers live Telegram or SMTP probes. The "Test" button refreshes the
cached status immediately.

The `version` field in `/api/v1/health` is injected at build time. Images built
locally with the default Dockerfile report `dev`; images built by the release
workflow report their git tag. Override it with
`docker build --build-arg VERSION=1.2.3 ...`.

## Delivery Guarantees

`POST /api/v1/notifications` returns `201` only after the notification row is
committed to SQLite. The response `status` is `queued`; delivery is
asynchronous. `QUEUE_WORKERS` worker goroutines (default 4, clamped to 1–32)
send queued notifications. Retryable failures are retried up to
`QUEUE_MAX_ATTEMPTS` total sends (default 3; the 1s and 10s delays apply with
the default budget, ±20% jitter), and unfinished work older than
`QUEUE_MAX_AGE` (default 1h) is marked failed with `expired before delivery`
instead of being replayed. Pending and retrying rows survive a restart, and
the next boot re-enqueues due work within that age. See
[README.md](README.md#delivery-guarantees) for the full contract and tuning
guidance.

## Directory Structure

```text
.
├── configs/                  # Provider configurations
│   ├── telegram-example.json
│   └── email-example.json
├── data/                     # Database persistence
│   └── notifications.db      # SQLite database (auto-created)
├── deploy/
│   └── docker-compose.yml    # Docker Compose config
└── Dockerfile                # Multi-stage build definition
```

## Common Tasks

### Add a New Provider

1. Create config file in `configs/`:
   ```bash
   cat > configs/telegram-alerts.json <<EOF
   {
     "id": "telegram-alerts",
     "type": "telegram",
     "enabled": true,
     "config": {
       "bot_token": "YOUR_BOT_TOKEN",
       "default_chat_id": "YOUR_CHAT_ID"
     }
   }
   EOF
   ```

2. Server detects new file within 30 seconds (no restart needed)
3. Check UI or API to verify provider is loaded

### Update Provider Configuration

1. Edit the config file:
   ```bash
   nano configs/telegram-example.json
   ```

2. Save changes - server reloads within 30 seconds

### Rotate an API Key

1. Edit `configs/api-keys.json` — add an entry, set `"enabled": false` to
   suspend a key, or delete an entry to revoke it:
   ```bash
   nano configs/api-keys.json
   ```
2. Save. The watcher debounces writes for 300 ms and reloads the key set; no
   restart is needed. Clients using a disabled or deleted key get
   `401 {"error":"invalid or missing API key"}`.
3. A malformed edit logs `ERROR` and keeps the last known-good keys. Deleting
   the file revokes every key; gated endpoints then return `503` until a key
   file is restored.

### View Logs

```bash
# Follow logs in real-time
docker-compose logs -f notimulti

# View last 100 lines
docker-compose logs --tail=100 notimulti

# Filter for errors
docker-compose logs notimulti | grep ERROR
```

### Backup Database

```bash
# Stop the container
docker-compose stop notimulti

# Backup database
cp data/notifications.db data/notifications.db.backup-$(date +%Y%m%d)

# Restart container
docker-compose start notimulti
```

### Clean Old Logs

The server automatically deletes notification logs older than `LOG_RETENTION_DAYS`
(default 90 days) at startup and then once per day. There is no manual cleanup
command; restart the container to trigger the startup pass, or set
`LOG_RETENTION_DAYS=0` to disable retention:

```bash
docker-compose restart notimulti
```

## Troubleshooting

### Provider Status Shows "error"

Check the error message in the UI or via API:
```bash
curl -H "X-API-Key: $NOTIMULTI_API_KEY" \
  http://localhost:8080/api/v1/providers/telegram-example
```

Common issues:
- **Invalid bot token**: Verify token with @BotFather
- **Invalid chat ID**: Check chat ID format (should start with `-` for groups)
- **Network timeout**: Check firewall/network connectivity

### Test Fails but Configuration Looks Correct

Enable debug logging:
```bash
# Edit docker-compose.yml and change LOG_LEVEL=debug
docker-compose up -d

# Check logs for detailed error
docker-compose logs -f notimulti
```

### 401 or 503 from the API

- `401 {"error":"invalid or missing API key"}`: the `X-API-Key` header is
  missing or does not match an enabled key. Check the key in
  `configs/api-keys.json` and the `export NOTIMULTI_API_KEY=...` line.
- `503 {"error":"no API keys configured; set AUTH_DISABLED=true for local development"}`:
  the key file is missing, empty, or has no enabled entries. The first start
  creates it only when `CONFIG_DIR` is writable and `CONFIG_AUTO_INIT` is not
  disabled; check the startup log for a `bootstrap failed` line. Otherwise
  create `configs/api-keys.json` (step 3) or check the `api-keys.json` mount.

### Database Locked Errors

SQLite uses WAL mode for concurrent access, but if you see locking errors:
```bash
# Check if database file has correct permissions
docker-compose exec notimulti ls -la /app/data/

# If needed, fix permissions
docker-compose exec notimulti chown -R notimulti:notimulti /app/data/
```

### Container Fails to Start

```bash
# Check container logs
docker-compose logs notimulti

# Check if ports are available
lsof -i :8080

# Verify Docker resources
docker info
```

## Next Steps

- **Production Deployment**: See Kubernetes quickstart in `deploy/k8s/README.md`
- **API Documentation**: Full OpenAPI spec at `specs/002-enhanced-deployment/contracts/openapi.yaml`
- **CI/CD Setup**: Configure GitHub Actions workflow with your Docker Hub credentials
- **Monitoring**: Export logs to your logging system (JSON format on stdout)
- **Scaling**: For high volume, consider multiple instances with external database

## Production Checklist

Before deploying to production:

- [ ] Replace example credentials with real provider tokens
- [ ] Provision `CONFIG_DIR/api-keys.json` deliberately (set `CONFIG_AUTO_INIT=false` and seed it), or capture the generated first-run admin key once and keep the file at mode `600`
- [ ] Keep `AUTH_DISABLED` unset in production
- [ ] Set `LOG_LEVEL=info` (not debug)
- [ ] Configure log aggregation (Elasticsearch, CloudWatch, etc.)
- [ ] Set up database backups (volume snapshots or periodic exports)
- [ ] Enable HTTPS with reverse proxy (nginx, Traefik, Ingress)
- [ ] Configure monitoring and alerting
- [ ] Review and adjust `LOG_RETENTION_DAYS` based on compliance requirements
- [ ] Set resource limits in Docker Compose (memory, CPU)
- [ ] Configure provider-specific rate limits if needed
- [ ] Document runbook for common operational tasks

## Getting Help

- **Issues**: Check GitHub Issues for known problems
- **Logs**: Always include relevant log snippets when reporting issues
- **Configuration**: Validate config files with JSON linter before reporting errors
- **Testing**: Use the built-in provider test feature to isolate provider configuration issues
