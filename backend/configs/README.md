# Configuration directory

The server reads everything in this directory at startup and re-reads it when files change — no restart. **Four kinds of file live here**, distinguished by name and shape:

| File | Purpose | Loaded by |
|---|---|---|
| `<provider-id>.json` | One provider instance (Telegram or email) | provider loader + watcher |
| `api-keys.json` | Valid API keys, send-only and admin | key store |
| `rate-limits.json` | Key quotas and provider send rates | rate limiter |
| anything else | Ignored | — |

`api-keys.json` and `rate-limits.json` are recognised by their exact names and are never treated as providers. Any other `.json` file is a provider and must validate.

Ready-to-copy samples live in [`examples/`](examples/) — they are deliberately in a subdirectory so the server does not try to load them:

- [`examples/telegram.json`](examples/telegram.json)
- [`examples/email.json`](examples/email.json)
- [`examples/api-keys.json`](examples/api-keys.json)
- [`examples/rate-limits.json`](examples/rate-limits.json)

## Provider file

```json
{
  "id": "telegram-main",
  "type": "telegram",
  "enabled": true,
  "config": { }
}
```

`id` must be unique across the directory, lowercase letters/digits/hyphens, max 63 characters. `type` is `telegram` or `email`. `enabled: false` keeps the provider configured and visible but stops all delivery through it. `id` and `type` cannot be changed after creation (rename = create a new provider and delete the old one).

### Telegram `config`

| Field | Required | Notes |
|---|---|---|
| `bot_token` | yes | From `@BotFather` — `/newbot` |
| `default_chat_id` | yes | Numeric chat id (negative for groups) or `@channelname` |
| `parse_mode` | no | `HTML` or `Markdown` |
| `timeout_seconds` | no | Per-send timeout; default from server policy |
| `api_endpoint` | no | Override for a local Bot API server |

Getting the chat id: message the bot, then read `https://api.telegram.org/bot<TOKEN>/getUpdates` and take `"chat":{"id": …}`.

### Email `config`

| Field | Required | Notes |
|---|---|---|
| `host`, `port` | yes | SMTP server; 587 (STARTTLS) or 465 (implicit TLS) |
| `username`, `password` | yes | For Gmail use an **app password**, never the account password |
| `from` | yes | Envelope/header sender |
| `use_tls` | no | `true` → mandatory TLS; `false`/absent → opportunistic STARTTLS |
| `timeout_seconds` | no | Per-send timeout |
| `test_recipient` | no | Default recipient for the UI's Test button |

## `api-keys.json`

```json
{
  "keys": [
    { "id": "cron-sender", "key": "nm_…", "enabled": true },
    { "id": "hermes-admin", "key": "nm_…", "enabled": true, "admin": true }
  ]
}
```

- Generate entries with `go run ./cmd/keygen -id <id>` (add `-admin` for an admin key). It prints a ready-to-paste entry.
- **Send-only** keys (no `admin`) can read everything and send notifications.
- **Admin** keys (`"admin": true`) can additionally create, edit, enable/disable and delete providers through the API/UI. Without an admin key the Settings page is read-only.
- Keys are compared in constant time and hot-reload — add, disable or remove an entry and it takes effect immediately.
- With no enabled keys, gated endpoints return `503` while `/health` and `/ready` stay available. `AUTH_DISABLED=true` exists for local development only.

## `rate-limits.json`

```json
{
  "api": {
    "default": { "requests_per_minute": 60, "burst": 10 },
    "keys": { "cron-sender": { "requests_per_minute": 30, "burst": 5 } }
  },
  "providers": {
    "default": { "sends_per_minute": 30, "burst": 10 },
    "instances": { "telegram-main": { "sends_per_minute": 20, "burst": 5 } }
  }
}
```

- Two independent token buckets: one per API key, one per provider instance.
- **API over the limit** → `429` with `Retry-After`; the request is refused before any work happens. Health/readiness/docs are exempt.
- **Provider over the limit** → the notification is **deferred** (rescheduled, attempt count untouched), never failed.
- Omit the file entirely to use the defaults shown above. Ranges: rate `1…6000`, burst `1…1000`. A malformed file keeps the last good limits and logs the offending field — it never silently disables limiting.
- Limits are **per server process**. One replica means exact; two replicas double the effective ceiling.

## Editing by hand vs through the UI

Both are supported and equally valid — the file is the source of truth, and the UI writes these same files atomically. A hand edit and a UI edit cannot diverge.

**In the cluster deployment** (`deploy/k8s/overlays/okd-hermes-playground`), this directory is a PVC seeded once from the Secret. After first boot the Secret is bootstrap-only: edit files on the volume (or through the UI), not with `oc edit secret`. See [`docs/runbook-pvc-recovery.md`](../../docs/runbook-pvc-recovery.md).

## Troubleshooting

| Symptom | Check |
|---|---|
| Provider missing from the dashboard | File is valid JSON, `id` matches the filename-free uniqueness rule, `type` is `telegram`/`email`, `enabled` is true |
| Provider shows `error` | Credentials or connectivity: invalid bot token, wrong SMTP port, unreachable host |
| Gated endpoints return `503` | No enabled key in `api-keys.json` |
| Writes return `403` | The key is send-only; use an `admin: true` key |
| Requests return `429` | Key quota exceeded — see `Retry-After`; adjust `rate-limits.json` |
| Change not picked up | Validate the file: `jq . <file>`; the watcher ignores files that fail validation and logs the reason |
