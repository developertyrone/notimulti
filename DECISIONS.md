# Implementation Decisions

Choices made while implementing specs where the brief was silent or where the
library's real API forced a deviation. External behaviour is preserved unless a
decision says otherwise.

## Ticket #25 — Cached provider status

- **Registration seeds an `initializing` placeholder without probing.** The
  background loop refreshes immediately at startup, so a slow or unreachable
  provider cannot delay registration or startup. `status_checked_at` is omitted
  until the first real probe; the rest of the provider JSON is unchanged.
- **Refresh probes are context-aware but `GetStatus()` is still the probe.**
  Telegram and email implement an optional `GetStatusWithContext`; the registry
  caps each probe at 10s and each provider still applies its configured
  timeout. Stubs and `FailedProvider` fall back to `GetStatus()`, which is
  expected to be self-bounded.
- **A generation guard drops stale refresh results.** If a provider is replaced
  or removed while its probe is in flight, the result is discarded instead of
  overwriting the newer provider's cache entry.
- **Cache updates preserve the config checksum.** Periodic probes do not know
  the checksum, so an empty incoming checksum is carried over from the previous
  snapshot; hot reload can keep comparing against the cache rather than
  probing.
- **Hot reload registers/replaces before seeding.** The provider becomes
  visible immediately; the seed probe then populates the cache. Removed and
  disabled providers drop their cache entry through `Registry.Remove`.
- **The test button synthesizes the cached status from its result.** Success
  stores active/`success`; failure stores error/`failed` with the test error.
  Rate limiting also reads the cache, so POST `/providers/:id/test` performs no
  extra status probe.
- **Invalid `STATUS_REFRESH_SECONDS` falls back to 30; out-of-range values are
  clamped to 5–300** (with a WARN log). This matches the documented default and
  keeps the cache from being refreshed more aggressively than intended.

## Ticket #26 — Notification log retention

- **Invalid `LOG_RETENTION_DAYS` falls back to 90 with a WARN log.** The brief
  defines the default and disabled modes but not malformed input. Falling back
  to the documented default preserves the server's safe behaviour (old logs are
  still pruned) instead of silently disabling retention or refusing to start.
- **Deletes run in 5000-row batches.** A batch is a standalone autocommit
  `DELETE`, so the single-connection SQLite writer pool is released between
  batches instead of being held for one large delete. The loop stops when a
  batch deletes fewer than 5000 rows.
- **A non-positive retention period also short-circuits in the repository.**
  The runner is not started for ≤0, and `CleanupOldLogs` independently returns
  `(0, nil)` so any future caller cannot delete with a disabled policy.
- **The startup cleanup runs inside the runner goroutine immediately after
  `InitDB`**, matching the watcher's Start/Stop ctx+WaitGroup pattern and
  keeping startup non-blocking. Shutdown cancels in-flight batches via
  `ExecContext`.

## Ticket #33 — API-key authentication (slice 1 backend)

- **A missing key file means zero keys; a malformed one keeps last known-good.**
  Deleting `api-keys.json` at runtime revokes every key (gated requests return
  503 until a key file returns), while a file that exists but cannot be parsed
  leaves the previous set active (A12). This is the fail-closed reading of the
  brief: deletion is a deliberate act, a typo is not.
- **`AUTH_DISABLED` parsing uses `strconv.ParseBool`; invalid values keep auth
  enabled with one WARN.** `true`/`1`/`TRUE` disable authentication; unset,
  `false`, and `0` keep it enabled. Malformed input never opens the API.
- **Only enabled entries with a non-empty key are loaded.** An omitted
  `enabled` field defaults to false, so a half-written entry cannot grant
  access; empty-key entries are ignored with a WARN. IDs are optional and are
  never used for comparison.
- **The watcher learns about the key store through `SetKeyReloader` before
  `Start`.** This keeps the existing `NewWatcher` signature (and every watcher
  test) unchanged. The watcher skips `api-keys.json` unconditionally and only
  reloads it when a reloader is configured.
- **`X-API-Key` is added to `Access-Control-Allow-Headers`.** Browser clients
  must survive CORS preflight once the UI starts sending the header; the change
  is additive to the existing allow-list.
- **`keygen` defaults its id to `keygen-<UTC yyyyMMddTHHmmssZ>`.** It prints one
  indented JSON object with a trailing newline; the operator pastes it into the
  `keys` array.
- **`SetupRouter` takes the key store and `authDisabled` explicitly.** A nil
  store is treated as zero keys (503), so every caller fails closed. Contract
  and integration tests pass `testhelpers.NewTestAuthStore(t)` and therefore
  exercise the middleware with authentication enabled (A9).

## Ticket #24 — Email provider on go-mail v0.8.2

- **Port 465 keeps implicit TLS.** D5 maps `use_tls` to STARTTLS policies, but
  gomail's `NewDialer` silently enabled implicit TLS whenever the port was 465.
  go-mail's STARTTLS policies would fail against such servers, so port 465 is
  configured with `mail.WithSSL()` regardless of `use_tls`. Every other port
  follows D5 (`true` → `mail.TLSMandatory`, `false` → `mail.TLSOpportunistic`).
- **Default timeout is 10s.** gomail used a 10s dial timeout and no send
  deadline. 10s now bounds the whole send (dial, TLS, AUTH, DATA) when
  `timeout_seconds` is absent or zero, preserving the historical dial budget.
- **`WithTLSPolicy`, not `WithTLSPortPolicy`.** `WithTLSPortPolicy` rewrites the
  port to 587 and installs a port-25 fallback when the client is on the default
  port. Because the provider always dials the operator's configured port, the
  plain `WithTLSPolicy` option is used instead; this matches the brief's policy
  mapping without changing configured ports. Verified against the v0.8.2
  source in the module cache.
- **SMTP AUTH is enabled only when a username is configured**, via
  `mail.SMTPAuthAutoDiscover` (the closest match to gomail's automatic
  CRAM-MD5/LOGIN/PLAIN selection). A server that does not advertise AUTH now
  fails with a clear dial error when credentials are configured, where gomail
  would silently send unauthenticated. Failing loudly is intentional for an
  auth misconfiguration.
- **Mail headers are semantically preserved, not byte-preserved.** go-mail
  parses addresses and renders mailboxes as `From: <addr>` / `To: <addr>`
  instead of gomail's bare `addr`, and rejects malformed `from` values at send
  time. Subject, default subject ("Notification"), text/plain body and recipient
  validation are unchanged.
- **The module's `go` directive is now 1.26.10.** go-mail v0.8.2 declares
  `go 1.26.10`, and `go mod tidy` requires the main module to be at least that.
  The old `toolchain go1.24.10` line is gone; builders need Go >= 1.26.10 (the
  local toolchain is 1.27.4). The Docker builder moves from `golang:1.23-alpine`
  to `golang:1.26-alpine` because official Go images set `GOTOOLCHAIN=local`,
  so they cannot auto-download the newer toolchain. This also upgraded the
  `golang.org/x/*` family and cleared 54 pre-existing OSV advisories (see
  `docs/DEPENDENCY_AUDIT.md`).

## Ticket #39 — Persist before acknowledging

- **The request path no longer starts a delivery goroutine.** Ticket #39 owns
  the durable insert; the queue and workers are later tickets. Keeping the old
  fire-and-forget send would write a second history row for the same request
  and leave the acknowledged `pending` row permanently untruthful. Until the
  queue lands on this feature branch, an accepted notification is stored but
  not delivered. The HTTP response shape is unchanged, so clients see the same
  contract.
- **The response `id` is the SQLite row id rendered as a string.** The existing
  field is a JSON string and must stay one; using the persisted primary key
  lets callers correlate the 201 with `GET /notifications/:id` and history.
- **The insert is a single autocommit `ExecContext`.** "Committed before the
  201" means the call returned successfully; an explicit transaction around one
  statement would add ceremony without changing durability. A failed insert
  returns HTTP 500 with a generic error, never a 201.
- **Migration order is table → column → indexes.** `CREATE TABLE IF NOT EXISTS`
  cannot add columns to the deployed PVC's existing table, so `InitDB` creates
  the base table, checks `PRAGMA table_info`, adds `next_attempt_at` with
  `ALTER TABLE` only when absent, then creates the indexes (including the
  `(status, next_attempt_at)` due-scan index). No table rewrite or row changes.
- **`next_attempt_at` is additive in history/detail responses.** The existing
  flattened nullable fields are unchanged; the new nullable field is exposed so
  the persisted scheduling state is observable. `NULL` is serialized as `null`
  through the existing `NullString` type.
- **Nil metadata keeps the previous empty-string storage.** The retired
  `NotificationLogger` wrote `""` when metadata was absent; the repository
  insert preserves that representation rather than introducing `null` or
  `{}`.

## Ticket #40 — Bounded queue + worker pool

- **The batched `NotificationLogger` is deleted, not repurposed.** Notification
  rows are written once, synchronously: the request path inserts `pending`;
  workers apply the terminal transition. Provider test entries keep their
  history by calling the repository directly (`is_test = 1`, `attempts = 1`).
  There is no post-hoc write and no full-buffer drop path left to test.
- **Workers rely on the provider's own timeout.** `Provider.Send` already wraps
  the whole send in `context.WithTimeout` using the configured
  `timeout_seconds`; the interface stays unchanged, so the worker passes its
  pipeline context through rather than imposing a second, conflicting deadline.
- **Queue capacity is fixed at 1024; only the worker count is configurable.**
  The brief fixes the buffer at ~1024 and makes `QUEUE_WORKERS` the operator
  knob (default 4, clamped to 1–32, invalid values fall back to 4, matching the
  `STATUS_REFRESH_SECONDS` parsing style).
- **A full queue skips the enqueue, never the request.** The handler logs a WARN
  with the notification id and still returns `201`; the row stays `pending` for
  the scheduler's due-scan. With the scheduler landing in ticket #41, a skipped
  row is intentionally not retried by this branch.
- **Terminal rows are skipped before calling the provider.** A duplicate queue
  entry for an already `sent`/`failed` row returns without a provider call; the
  compare-and-set update is the second line of defence and is what prevents a
  duplicate transition from incrementing `attempts` twice.
- **`attempts` increments inside the CAS update.** It is not set to a constant:
  each winning transition executes `attempts = attempts + 1`, so a first-try
  delivery records 1 and a duplicate (lost-race) transition records nothing.
- **Shutdown uses context cancellation, not a drain.** `Pipeline.Stop` cancels
  the worker context and waits; an interrupted send leaves the row `pending`
  for recovery rather than writing a failure caused by our own shutdown.
  Graceful drain and startup recovery remain ticket #41.
- **Provider resolution failures are terminal failures.** If a worker cannot
  load the row or resolve its provider, the row moves to `failed` with the
  resolution error (when the row exists); an unreadable metadata blob is
  likewise recorded as a failed attempt rather than silently sending without
  metadata.
- **Successful test entries keep `error_message = ""`.** The retired logger
  stored an empty string rather than NULL for successful provider tests; the
  repository insert preserves that representation so history consumers see the
  same field value.
- **`SetupRouter` accepts a nil queue for persistence-only tests.** Production
  always passes a started pipeline; nil means "no asynchronous delivery in this
  test", matching how the existing tests passed a nil logger.
- **The HTTP response shape is unchanged.** `201` still carries
  `id`/`status: "queued"`/`timestamp`/`message`; the semantic change lives
  behind the endpoint.
