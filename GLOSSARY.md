# Glossary

The vocabulary this project uses. Terms are defined here once, so specs, tickets and code can refer to them without re-explaining. Implementation details do not belong in this file.

## Core

**Notification**
A single message submitted to the server for delivery to one provider instance. Carries a target provider, a body, and a subject/metadata depending on the channel. Recorded in the notification history with a lifecycle status.

**Notification history**
The durable record of notifications the server has attempted, including their outcome. Readable through the API and the UI. Contains message contents, so it is sensitive.

**Notification status**
The lifecycle position of a notification: `pending` (accepted, not yet delivered), `retrying` (delivery failed, another attempt is under way), `sent` (delivered), `failed` (delivery abandoned).

## Providers

**Provider**
A configured external delivery channel — currently Telegram or Email. A provider has an identity, a type, and type-specific settings. Multiple provider instances of the same type may coexist (e.g. two Telegram bots for different chats).

**Provider instance**
One configured provider: an entry in the configuration directory with its own id. The unit that notifications target and that the UI lists.

**Provider configuration**
The JSON file that defines a provider instance. Lives in the configuration directory. Changes are picked up while the server runs, without a restart.

**Provider registry**
The in-memory set of provider instances the server currently knows about. Reflects the configuration directory at the last successful load.

**Provider status**
The health of a provider instance: configured/working, error (initialisation failed), or disabled.

## Access control

**API key**
A shared secret string that authorises a caller to use the HTTP API. Holding a valid key is sufficient; there are no users, identities, or login sessions. In this version every valid key grants the same authority.

**Key file**
The JSON file in the configuration directory that lists valid API keys. Adding, removing or disabling a key takes effect without a restart.

**Gated endpoint**
An HTTP endpoint that requires a valid API key. All API endpoints are gated except the anonymous ones.

**Anonymous endpoint**
An endpoint reachable without an API key. Limited to operational probes and documentation: health, readiness, API docs, and the OpenAPI contract.

**Auth-disabled mode**
An explicit operator opt-out (`AUTH_DISABLED`) for local development, in which requests are accepted without a key. The server's default posture is the opposite: no valid keys configured means no requests are served.

**Client**
An application or person calling the API. Identified only by the key it presents; the server does not model clients as first-class entities.

## Configuration

**Configuration directory**
The filesystem location the server reads provider configurations (and the key file) from. Watched for changes; the running server re-reads it when files change.

**Environment configuration**
Server-level settings supplied as environment variables (port, database path, configuration directory, log level, auth-disabled mode). Distinct from provider configuration, which is per-provider file content.

## Limits

**Rate limit**
A ceiling on how fast work is accepted or performed. This project applies two independent kinds: a **key quota** on API requests and a **provider send rate** on outbound deliveries.

**Key quota**
The maximum rate of API requests one API key may make. Exceeding it is refused with `429` and a `Retry-After` hint — the request does not happen, and nothing is queued.

**Provider send rate**
The maximum rate at which the server sends through one provider instance. Exceeding it is **not** an error: the notification is deferred to a later attempt, so a burst slows delivery instead of failing it. This protects the upstream channel (e.g. Telegram's per-bot limits) from being hit by a retry storm.

**Token bucket**
The mechanism behind both limits: a bucket of tokens that refills at a fixed rate up to a cap. A request or send spends one token; an empty bucket means "wait". The cap is the maximum burst.

**Deferral**
Rescheduling a queued notification to a later attempt because its provider has no token available. A deferral is not a failed attempt: it must not consume the retry budget, and the notification stays `pending`/`retrying` rather than `failed`.

**Retry budget**
The fixed number of delivery attempts a notification may consume before it is marked `failed`. Deferrals and rate limiting must never draw from it — only genuine delivery failures do.

**Limit configuration**
The `rate-limits.json` file in the configuration directory that carries both kinds of limit, per default and per key/provider override. Hot-reloaded like provider configuration; missing file means the built-in defaults apply. The legacy name `rate_limits.json` is still read (with a warning naming the canonical file) so existing deployments keep their ceilings; when both exist, the hyphenated file wins. Config filenames are hyphenated throughout — `api-keys.json`, `rate-limits.json`, and provider files derived from hyphen-only ids.

## Bootstrap

**First-run bootstrap**
The one-time creation of the essential configuration files (`api-keys.json`, `rate_limits.json`) when a configuration directory has none. It runs only when a file is absent, never replaces an existing file, and never runs at all when disabled.

**Initial admin key**
The key the bootstrap generates and writes as the first entry of a new `api-keys.json`. It carries admin authority so a fresh install can configure itself, is printed once to standard output, and is never written to logs or the database. Treat it as a secret from the moment it appears.

**Bootstrap kill switch**
`CONFIG_AUTO_INIT=false` disables first-run bootstrap. Deployments where configuration is seeded from an external source (the cluster's PVC-from-Secret) set it so a missing seed fails closed instead of minting new credentials.

## Diagnostics

**Configuration report**
The single, aggregated list of everything wrong with a configuration directory: one entry per problem with its area, file, field, what was received versus expected, and the effect on the service. Printed at startup and available on demand before starting.

**Fatal problem**
A configuration problem that makes serving dishonest — the process exits non-zero rather than run degraded. Missing or invalid keys, zero usable keys, invalid limits, duplicate provider ids, and a near-miss key filename are fatal. An invalid provider file is not.

**Degraded start**
A run (or a check) where the configuration is usable but not as written: some providers were skipped or some settings ignored. The server serves; the report says what is off.

**Check mode**
`--check-config` runs the same validation as startup, prints the report, and exits without serving — and without writing anything. Exit codes: `0` clean, `1` fatal, `2` degraded.



