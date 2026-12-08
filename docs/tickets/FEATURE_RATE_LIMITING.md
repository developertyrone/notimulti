# FEATURE_RATE_LIMITING — key quotas and provider send rates

> Agent-ready spec. Decisions from design Round 24 (owner), grounded in the existing middleware, delivery pipeline and configuration watcher. Glossary terms in `GLOSSARY.md` (§Limits); rationale in `docs/adr/0002-rate-limiting.md`.

## Problem Statement

Two holes make the server unsafe to leave running unattended:

- **A key has no ceiling.** Anything holding a valid API key can issue requests as fast as it likes. A cron script stuck in a loop — the normal failure mode of `while true; do curl …; done` — saturates the server, fills the notification queue, and floods whichever channel the provider targets. With one shared key per integration there is no way to contain a single misbehaving caller.
- **Sending has no ceiling.** The delivery pipeline retries failed sends on a schedule and drains the queue as fast as it can. When a provider is slow or upstream rate-limits us (Telegram answers `429` per bot), the retry storm makes the situation worse and can earn a temporary ban. A burst of accepted notifications is delivered at whatever rate the network allows, with nothing protecting the upstream channel.

## Solution

Add two independent token-bucket limits, configured in one hot-reloaded file and with different failure behaviour:

- **Key quota** — per API key, enforced in middleware. When a key's bucket is empty the request is refused with `429` and `Retry-After`; the handler never runs and nothing is queued.
- **Provider send rate** — per provider instance, enforced in the delivery pipeline. When a provider's bucket is empty the notification is **deferred**: rescheduled forward without spending an attempt. Delivery slows; nothing is lost, and the retry budget is untouched.

Both are configured in `rate_limits.json` in the configuration directory, with built-in defaults when it is absent. Limits are per server process.

## User Stories

1. As the operator, I want each API key to have a request ceiling, so that one runaway integration cannot degrade the others.
2. As the operator, I want the ceiling expressed per minute with an explicit burst allowance, so that short spikes are not punished while sustained abuse is stopped.
3. As the operator, I want an over-limit request refused with `429` and `Retry-After`, so that a well-behaved client can back off instead of hammering.
4. As the operator, I want `429` responses to be distinguishable from `5xx` errors, so that my monitoring does not page me for client behaviour.
5. As the operator, I want the refusal to happen before any work is done, so that an abusive request cannot fill the queue or the database.
6. As the operator, I want per-key overrides in configuration, so that a noisy integration can be tightened without slowing the rest.
7. As the operator, I want a global default, so that a newly added key is protected without per-key ceremony.
8. As the operator, I want each provider to have a send ceiling, so that a burst of notifications cannot trip the upstream channel's own limits.
9. As the operator, I want an over-limit send to be delayed rather than failed, so that accepted notifications are still delivered.
10. As the operator, I want a delayed send to keep its queue position semantics and retry budget, so that rate limiting cannot make a notification die early.
11. As the operator, I want the delay to be exactly as long as needed for a token to free up, so that delivery resumes promptly instead of waiting a fixed penalty.
12. As the operator, I want per-provider overrides, so that a strict channel (e.g. one Telegram bot) can be throttled without slowing email.
13. As the operator, I want the limits to live in a configuration file that hot-reloads, so that I can adjust them while the server runs.
14. As the operator, I want sane built-in defaults when the file is missing, so that the server is protected out of the box.
15. As the operator, I want a malformed limits file to keep the last good configuration and log loudly, so that a typo cannot silently remove protection.
16. As the operator, I want negative or zero values rejected, so that "unlimited" cannot be configured by accident.
17. As the operator, I want health, readiness and documentation endpoints exempt, so that probes and docs never fail because of a quota.
18. As the operator, I want writes from the config UI to be subject to the same quota as any other request, so that the UI key is not a bypass.
19. As the operator, I want the applied limits and remaining allowance visible in responses, so that I can see throttling happening rather than inferring it.
20. As the operator, I want rate limiting to be observable in logs with the key/provider and limit that fired, so that I can diagnose without guessing.
21. As a client developer, I want a machine-readable retry hint on `429`, so that my integration can implement correct backoff without reading documentation.
22. As a client developer, I want the OpenAPI contract to document `429` and its headers, so that generated clients handle it.
23. As a maintainer, I want the limiter to take an injected clock, so that the tests are deterministic instead of sleep-based.
24. As a maintainer, I want the deferral path to be the same mechanism the queue already uses for future work, so that there is one way to postpone a notification.
25. As a maintainer, I want the limits file ignored by the provider loader, so that it is never mistaken for a provider configuration.
26. As a maintainer, I want the per-process nature of the limits documented, so that a future multi-replica deployment revisits this deliberately.

## Implementation Decisions

### Two limits, one mechanism

- A token bucket per **(limit kind, subject)**: subject is an API key id for key quotas and a provider instance id for send rates.
- Bucket state: tokens (float or integer-nano), last refill timestamp. Refill = `rate_per_minute / 60` tokens per second, capped at `burst`.
- Buckets are in memory, per process. The spec states explicitly: with N replicas the effective global limit is N × configured.

### Key quota (HTTP)

- Enforced in middleware, after authentication resolves the key id, before the handler.
- Exempt paths: `/health`, `/ready`, `/docs`, `/openapi.yaml`, and any non-`/api` static asset. Everything else under the API — including admin writes and the test-send endpoint — is counted.
- Exhausted bucket → `429` with:
  - header `Retry-After: <whole seconds, minimum 1>`
  - body `{"error":"rate limit exceeded","retry_after_seconds":N}`
- Successful responses carry `X-RateLimit-Limit` and `X-RateLimit-Remaining` for the calling key (informational; not part of the acceptance criteria for correctness, but required so clients can self-throttle).
- `AUTH_DISABLED` mode still applies the quota, keyed to a synthetic `anonymous` subject, so development cannot mask a limit bug.

### Provider send rate (pipeline)

- Checked immediately before the provider call, per provider instance.
- No token → **defer**: set `next_attempt_at = now + seconds_until_one_token`, leave `attempts` unchanged, leave status unchanged (`pending`, or `retrying` if it had prior failures). Log at info with the provider id and the wait.
- The existing due-scan already skips entries whose `next_attempt_at` is in the future, so the deferral needs no new scheduling path.
- **Invariant (non-negotiable): a deferral must never increment attempts and must never mark the notification failed.** Rate limiting is backpressure, not a delivery failure.
- A token is spent only when the send is actually attempted, so a provider that fails on its own still consumes both a token and an attempt — the two budgets are independent.

### Configuration

`rate_limits.json` in the configuration directory, hot-reloaded by the existing watcher, and **skipped by the provider loader** the same way the key file is.

```json
{
  "api": {
    "default": { "requests_per_minute": 60, "burst": 10 },
    "keys": { "ainews-cron": { "requests_per_minute": 30, "burst": 5 } }
  },
  "providers": {
    "default": { "sends_per_minute": 30, "burst": 10 },
    "instances": { "telegram-alerts": { "sends_per_minute": 20, "burst": 5 } }
  }
}
```

- Missing file → built-in defaults (API 60/min burst 10; providers 30/min burst 10).
- Missing section or missing `default` → built-in default for that section.
- Validation: `requests_per_minute`/`sends_per_minute` integer in `[1, 6000]`; `burst` integer in `[1, 1000]`. A file that fails validation is rejected as a whole: keep the last good configuration, log at error with the field and value. On first load with an invalid file, fall back to defaults and log.
- Overrides naming unknown keys or providers are permitted (the file may be written before the provider exists) but logged at warn.
- Reload semantics: a successful reload replaces limits; buckets for subjects that still exist are **preserved** (tokens and refill state), so tweaking one override does not hand every caller a fresh burst.

### Observability

- `429` responses and deferrals are logged with subject, configured limit, and the wait.
- `GET /api/v1/providers` includes, per instance, `rate_limit: {"sends_per_minute": N, "remaining": R}` — read-only, no secrets. (Useful for the UI later; not a blocker for the feature.)

### Contract

- `429` is added to the OpenAPI contract for gated endpoints, including the `Retry-After` header and the response body schema.
- No other status codes change. `503` remains "no keys configured", `401` remains "bad key", `403` remains "insufficient authority".

## Testing Decisions

Tests assert externally observable behaviour: status codes, headers, persisted queue state, and provider call counts. Nothing asserts bucket internals.

- **Primary seam — HTTP, with an injected clock and a temp configuration directory.** A harness builds the real router with a limiter whose clock the test controls. Covers: N requests succeed then the next is `429`; `Retry-After` is ≥1 and shrinks as the clock advances; advancing the clock refills the bucket; two keys have independent buckets; exempt paths never 429; admin writes are counted; `X-RateLimit-Remaining` decrements; a malformed limits file keeps the previous limits.
- **Second seam — the delivery pipeline with a fake provider and the same clock.** Covers the invariant that matters: with a provider limit of 1/minute, the second notification is deferred (`next_attempt_at` moves forward, `attempts` stays 0, status stays `pending`), then delivered after the clock advances; a genuinely failing provider still burns attempts; one provider's rate limit does not delay a different provider.
- **Config loader seam:** `rate_limits.json` is not returned as a provider by `LoadAll`; invalid values are rejected with the field named; reload preserves bucket state for existing subjects.
- **Prior art:** `backend/tests/integration/auth_watcher_test.go` (temp dir + real watcher), the durable-queue tests (fake clock, pipeline ticks), and `backend/tests/unit/auth_middleware_test.go` (middleware assertions).

## Out of Scope

- Distributed or database-backed limits (single replica today; documented limitation).
- Per-endpoint or per-method quotas (all gated endpoints share the key's bucket).
- Quotas on unauthenticated traffic by IP address (the API is key-gated; probes are exempt).
- A UI for editing limits (the config UI covers providers only; limits remain files).
- Alerting on `429` rates or dashboards.
- Cost-based limiting (large messages counted differently).
- Automatic limit discovery from upstream `429`s (Telegram's own headers are not consulted; the limit is configured).

## Further Notes

- **Cleanup travels separately.** The owner paired this spec with one chore ticket covering: the `"notifications": null` list defect (return `[]`, never `null`), the five pre-existing gofmt-dirty test files, and a PVC config recovery runbook (the Secret is bootstrap-only since the config UI shipped).
- **Default choice worth revisiting after real traffic:** 60 requests/minute per key and 30 sends/minute per provider are deliberately conservative. The current single consumer (a daily digest) will never approach them; if a future integration needs more, the override exists.
- **The deferral invariant is the whole feature.** If a deferral ever consumes an attempt, a burst at the send limit would silently kill notifications that the API already promised to deliver. Any implementation that "simplifies" by incrementing attempts on deferral must be rejected in review.
