# ADR 0002 — Rate limiting: refuse requests, defer sends

Status: Accepted (2026-12-08)

## Context

The server accepts notifications from any holder of a valid API key and delivers them through provider instances. Two different protections were missing:

- Nothing bounded how many requests one key could make. A looping cron job could exhaust server resources, and a leaked key had no ceiling on abuse.
- Nothing bounded how fast the server sends through a provider. Telegram enforces per-bot rate limits and answers `429` when they are exceeded; a retry storm on a broken provider can therefore turn a transient failure into a temporary ban.

The two risks point in opposite directions: an API caller can simply be told "no", but a notification that has already been accepted cannot be dropped without breaking the promise the API made when it returned `201`.

## Decision

Apply **two independent token-bucket limits**, with different failure semantics:

1. **Key quota** — per API key, checked in HTTP middleware before the handler runs. An exhausted bucket returns `429` with `Retry-After`; the request is not processed and nothing is queued. Health, readiness, docs and static assets are exempt.

2. **Provider send rate** — per provider instance, checked in the delivery pipeline immediately before a send. An exhausted bucket does not fail the notification: it is **deferred**, by setting its next attempt time forward without incrementing its attempt count. The retry budget is never charged for a deferral; only genuine delivery failures draw from it.

Both limits are configured in `rate_limits.json` in the configuration directory, hot-reloaded by the same watcher as provider configuration, with built-in defaults when the file is absent or invalid.

## Alternatives considered

**Reject at both layers (429 on the send path).** Rejected: the API has already acknowledged the notification with `201` and the operator has no way to distinguish "rate limited" from "delivery failed". Turning backpressure into failure converts a slow burst into lost messages.

**Queue everything at the API boundary (never 429).** Rejected: an abusive or looping caller would fill the queue and the database with work it never intended to send, and the operator would lose the immediate signal that something is misbehaving.

**Third-party limiter library (e.g. `golang.org/x/time/rate`).** Rejected for this scope: the bucket needs per-key and per-provider adaptation, clock injection for deterministic tests, and inspection for the API response. A small in-package implementation with an injectable clock is less code than adapting a general library, and it keeps the dependency surface flat.

**Database-backed counters (shared across replicas).** Rejected: the deployment runs a single replica and SQLite is the only store. Per-pod buckets are exact today and the spec documents that the limits are per pod, so a future horizontal scale-out must revisit this deliberately rather than inherit a false sense of global accuracy.

## Consequences

- A burst of sends slows down instead of failing. Delivery latency becomes a function of the configured send rate — visible and intended.
- Deferral must be implemented as "reschedule without spending an attempt", which is the same mechanism the queue already uses to skip an entry whose next attempt time is in the future. If that invariant is broken, notifications die early under load: this is the single most important test in the feature.
- Limits are per process. Running two replicas doubles the effective global limit; the spec states this rather than hiding it.
- Configuration mistakes (zero or negative rates) must fail safe: keep the last good configuration and log loudly, never silently disable limiting.
- `429` becomes part of the API contract and is documented in the OpenAPI schema, including the `Retry-After` header.
