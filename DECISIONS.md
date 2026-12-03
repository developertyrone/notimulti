# Implementation Decisions

Choices made while implementing specs where the brief was silent or where the
library's real API forced a deviation. External behaviour is preserved unless a
decision says otherwise.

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
