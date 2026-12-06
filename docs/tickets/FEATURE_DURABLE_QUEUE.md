# FEATURE_DURABLE_QUEUE — durable delivery queue with bounded workers

> Agent-ready spec. Source: design discussion 2026-12-05 (architecture + sequence diagrams), review of the current send path (`api/handlers.go`, `storage/logger.go`, `internal/providers`), and backlog item B-04. Supersedes the implicit "fire-and-forget goroutine" design.

## Problem Statement

Today a notification is considered accepted the moment a goroutine is spawned. Nothing about the send is durable:

- `POST /api/v1/notifications` returns `201 {"status":"queued"}` while the delivery runs in an unbounded goroutine per request. A burst of N requests opens N concurrent Telegram calls / SMTP connections with no backpressure.
- Delivery attempts happen with 1s/2s/4s in-process backoff; if all three attempts fail, the notification is gone. The `retrying` status exists in the schema but nothing ever produces it.
- The history row is written **after** the attempt, through an asynchronous batched logger (channel of 1000, batches of 100 every 5s). A restart loses every in-flight notification and up to 5 seconds of log entries; when the channel is full the logger **drops entries** and only logs an error.
- `attempts` is always recorded as `1`, so a consumer cannot tell how hard the server tried.
- A process restart, deploy, or OOM kill silently destroys work that was already acknowledged to the caller.

The user's experience: "I got a 201 and the message never arrived, and there's no record that it was ever attempted."

## Solution

Accept-then-deliver. A notification is persisted as `pending` before the API responds, then delivered by a bounded pool of workers, with retries scheduled from durable state rather than from a sleeping goroutine.

1. `POST /api/v1/notifications` validates, inserts a row with `status = pending`, `attempts = 0`, `next_attempt_at = now`, enqueues its id, and only then returns `201` with the id. If the DB write fails, the request fails — no acknowledgement without durability.
2. A bounded in-memory queue feeds a fixed worker pool. Workers call the existing `Provider.Send(ctx, …)` (already context-aware since the perf pass) and record the outcome with a compare-and-set update.
3. A scheduler re-enqueues rows whose `next_attempt_at` is due, and on startup re-enqueues work left unfinished by the previous process (bounded by a maximum age).
4. Retry becomes data: `attempts` increments per attempt, backoff is computed and stored in `next_attempt_at`, and terminal failure writes `status = failed` with the error message. `retrying` finally means something.
5. Shutdown stops intake, drains briefly, and leaves remaining work `pending` for the next boot.

The caller-visible contract barely changes: same endpoint, same response shape (`status: "queued"` already reads this way), but the promise behind it is now real.

## User Stories

1. As a client application, I want a `201` to mean the notification is durably stored, so that I can stop worrying about it and not retry it myself.
2. As a client application, I want the notification id returned immediately, so that I can correlate my logs with the server's history.
3. As a client application, I want the HTTP response to stay fast even when the upstream provider is slow, so that my own request path is not blocked by Telegram or SMTP latency.
4. As a client application, I want burst sends to be accepted without the server opening hundreds of upstream connections, so that the server stays healthy under load.
5. As the operator, I want deliveries retried after transient failures without me restarting anything, so that a five-minute Telegram outage does not lose messages.
6. As the operator, I want retries to stop after a bounded number of attempts and a bounded age, so that a permanently broken provider does not accumulate work forever.
7. As the operator, I want to see *how many* attempts were made for each notification, so that I can distinguish "provider flapped" from "provider is dead".
8. As the operator, I want the `retrying` status to be observable before a notification succeeds or fails, so that the history tells the truth about in-progress work.
9. As the operator, I want an in-flight notification to survive a restart or deploy, so that rolling out a new version never silently drops messages.
10. As the operator, I want unfinished work from a previous process to be picked up automatically on boot, so that recovery needs no manual step.
11. As the operator, I want very old unfinished rows not to be replayed forever, so that a week-long outage does not produce a burst of stale messages.
12. As the operator, I want the worker concurrency to be configurable, so that I can match the provider's rate limits instead of guessing.
13. As the operator, I want a graceful shutdown that finishes what it can and leaves the rest queued, so that deploys are not lossy.
14. As the operator, I want queue and retry behaviour to be logged with the notification id, so that I can follow one message's lifecycle.
15. As the operator, I want the history to never silently drop entries, so that the audit trail is trustworthy.
16. As the operator, I want the response to include a clear status, so that a health check or dashboard can distinguish queued from delivered.
17. As a consumer of the history API, I want the same JSON fields as before, so that this change does not break my client.
18. As a developer, I want the delivery pipeline testable without real network calls, so that retry and recovery logic is covered by fast tests.
19. As a developer, I want the retry schedule driven by an injectable clock, so that tests do not sleep for minutes.
20. As a developer, I want state transitions to be compare-and-set, so that a future multi-worker or multi-replica deployment cannot double-send.
21. As a developer, I want the enqueue path to have a DB-backed fallback, so that a full in-memory buffer degrades throughput rather than losing work.
22. As a future maintainer, I want the schema to carry everything needed to resume work (`next_attempt_at`, `attempts`, `error_message`), so that moving to a shared database later does not require a redesign.
23. As the operator, I want failed notifications to carry the final provider error, so that I can fix the provider config without guessing.

## Implementation Decisions

**Delivery pipeline (new package, e.g. `internal/delivery`)**
- One `Queue` (bounded channel, default 1024) + a `WorkerPool` (default 4 workers, `QUEUE_WORKERS` env, bounds 1–32) + a `Scheduler` (ticker, default 5s).
- Workers take an id, load the row, resolve the provider from the registry, call `Provider.Send` with the configured provider timeout, and write the outcome.
- On a full in-memory queue the enqueue is *skipped, not failed*: the row is already persisted and the scheduler's due-scan picks it up on its next tick. No request is ever rejected because of queue pressure.
- Provider interface is unchanged (`Send(ctx, *Notification) error`, `Test(ctx)`); the worker pool is the only new caller.

**Durability boundary**
- The initial insert becomes **synchronous** in the request path; the response is written after the commit.
- The asynchronous batched `NotificationLogger` is retired as the write path for notification rows. Its two defects — post-hoc writes and silent drops when full — are the reason this feature exists. Any remaining use (e.g. provider test entries) routes through the same repository writes.

**State machine**
- `pending` → (attempt fails, retryable, budget remains) → `retrying` with `next_attempt_at` set → (scheduler) → attempt → …
- `pending`/`retrying` → `sent` (sets `delivered_at`) or `failed` (sets `error_message`, `next_attempt_at` NULL).
- Every transition is `UPDATE … WHERE id = ? AND status IN (…)` (compare-and-set) with the affected-row count checked; a lost race is logged and ignored, never retried blindly.
- `attempts` counts attempts *made*; it increments on each attempt, not once per notification.

**Retry policy (defaults, all env-overridable)**
- Max attempts: 3. Delays: 1s, 10s, 1m, each ±20% jitter.
- Maximum age: 1h from `created_at`; older unfinished work becomes `failed` with `error_message = "expired before delivery"` instead of being retried.
- Rationale (owner decision, Round 18): a notification that cannot be delivered within an hour is stale for this user's workloads (digests, alerts); replaying hours-old messages is worse than dropping them with a recorded error.
- Non-retryable classification is delegated to the providers (they already distinguish auth/permanent from transient); a non-retryable error goes straight to `failed`.

**Startup recovery**
- On boot, rows in (`pending`, `retrying`) with `next_attempt_at <= now` and `created_at >= now - 1h` are enqueued (bounded batch, logged with the count).
- Rows older than the maximum age are marked `failed` with the expiry reason, also logged with the count.

**Shutdown**
- Stop accepting new work → close the queue → wait up to 10s for workers to drain → stop the scheduler → close the DB. Anything unfinished stays `pending`/`retrying` and is recovered on the next boot.

**Schema**
- Add `next_attempt_at DATETIME NULL` to `notification_logs`; `attempts`, `error_message`, `delivered_at`, and the four status values already exist.
- Add an index supporting the due-scan: `(status, next_attempt_at)`.
- Migration must be idempotent and applied at startup against an existing database that already holds history (the deployed PVC). No destructive changes, no table rewrite.

**API contract**
- `POST /api/v1/notifications` keeps `201 Created` and the existing response fields (`id`, `status: "queued"`, `timestamp`, `message`). Semantics change: the id now refers to a persisted row.
- History and detail responses keep their field names and shape (flattened nullable fields already shipped in 1.0.18).
- `GET /api/v1/ready` continues to reflect provider and DB health; queue depth is **not** added to readiness in this feature.

**Deployment**
- No new containers, pods, or PVCs: single process, single replica, workers are goroutines. New env: `QUEUE_WORKERS`, and retry bounds (`QUEUE_MAX_ATTEMPTS`, `QUEUE_MAX_AGE`), documented in `.env.example` and the k8s manifests/overlay.

**Concurrency and future scale**
- All state lives in the database; the in-memory queue is an optimisation. Rows carry `next_attempt_at` and `attempts`, so a future shared-database deployment can add a lease/claim column and run multiple consumers without redesigning the pipeline.

## Testing Decisions

Good tests here assert **observable behaviour**, not internals: what the API returns, what ends up in the history table, and which provider calls were made. No assertions on goroutine counts except explicit leak checks.

**Primary seam: the HTTP API with a fake provider and a real SQLite file.** This is the highest existing seam and is already how contract/integration tests work (test helpers build a router with a registry of test providers and a temp DB). One seam covers:
- 201 + persisted `pending` row after send (and no row when the insert fails)
- unknown provider still 404, validation still 400 (unchanged paths)
- a provider that fails twice then succeeds → history ends `sent`, `attempts = 3`
- a provider that always fails terminally → `failed` with `error_message`
- a non-retryable error → `failed` immediately, `attempts = 1`
- provider not receiving more than one in-flight call per notification (fake provider records concurrency)

**Scheduler seam: the repository plus an injected clock.** Retry scheduling is tested by manipulating `next_attempt_at` and advancing a fake clock/interval, never by sleeping.

**Recovery seam: repository + a fresh process-shaped start.** Seed rows in `pending`/`retrying` (one fresh, one older than max age), start the pipeline, assert the fresh one is delivered and the stale one becomes `failed` with the expiry message.

**Shutdown seam:** cancel the context mid-flight and assert the unfinished row remains resumable (not `failed`) and no goroutine leak (mirroring the black-hole/leak tests added in the perf pass).

**Prior art:** `backend/tests/integration/server_test.go` and `backend/tests/testhelpers` for the API-level harness; the timeout/leak tests in `backend/tests/unit/telegram_context_test.go` for the bounded-call pattern; `backend/tests/unit/status_refresh_test.go` for injected-interval scheduling.

## Out of Scope

- Rate limiting / token buckets per provider (backlog B-05) — worker count is the only throttle here.
- Horizontal scaling: multiple replicas, Postgres, message queues (B-18/B-19). The schema supports the migration; the code does not implement leases in this feature.
- Scheduling ("send at time"), bulk send, webhooks, templates, new providers.
- UI changes of any kind (the dashboard reads the same history API).
- Prometheus metrics for queue depth (B-17 later).
- Rewriting the provider interface.

## Further Notes

- **Topology:** one container, one replica. Workers are goroutines in the same process; the SQLite file on a `ReadWriteOnce` PVC makes multi-replica deployment impossible today anyway.
- **Breaking-ish change:** `201` now means "persisted and queued", not "goroutine started". Clients that assumed synchronous delivery were already wrong; the response body is unchanged.
- **Removal with a purpose:** retiring the batched logger removes a silent-drop path. If batches were kept for throughput, the correct fix would still be to persist before acknowledging — the batching was in the wrong place in the pipeline.
- **Decisions from the Round 18 grill** (owner, 2026-12-05): saturation = always accept (never reject); workers = 4 (env `QUEUE_WORKERS`, 1–32); retry = 3 attempts at 1s/10s/1m ±20% with a 1h maximum age (fail fast — stale alerts are worse than a recorded failure); success code stays `201`; rate limiting stays out of scope.
