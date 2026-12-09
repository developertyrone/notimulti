# ADR 0004 — Configuration strictness: refuse only what makes serving dishonest

Status: Accepted (2026-12-09)

## Context

Configuration problems surfaced as fragments: the provider loader counted failures then discarded the detail, key failures logged and served `503`, and `rate_limits.json` errors fell back to defaults. Each decision was locally reasonable; together they produce a container that reports healthy while refusing every useful request, and an operator who fixes errors one restart at a time.

The owner asked for one report that names the file, the field and the consequence.

## Decision

Adopt a single aggregated configuration report with explicit severity, and refuse to start only when continuing would be dishonest:

- **Fatal:** key file missing (with bootstrap disabled), key file invalid, zero enabled keys (unless `AUTH_DISABLED`), near-miss key filename, invalid `rate_limits.json`, duplicate provider ids.
- **Non-fatal:** an invalid provider file is reported, that provider is skipped, the server serves.
- **Warn:** unusable overrides and skipped key entries.

The same report is available through a read-only `--check-config` mode with stable exit codes (0 clean, 1 fatal, 2 degraded) and a JSON form.

## Alternatives considered

**All-or-nothing strictness (any invalid file refuses startup).** Rejected: one broken provider would take down every working channel. The operator's intent — "this configuration is what I want" — is not uniform across files; a bad SMTP host should not stop Telegram delivery.

**Warn-only (today's behaviour, better messages).** Rejected: it preserves the worst failure mode. A container that answers `/health` and `503`s every API call keeps orchestrators happy and humans confused. The near-miss incident spent hours in exactly this state.

**Fail on the first error.** Rejected: it converts one restart into N restarts, which is how the near-miss was found.

**Auto-repair or auto-rename.** Rejected in Round 26 and again here: silently "fixing" a file the operator wrote is how a typo becomes a wrong credential — precisely the scenario bootstrap-before-near-miss would have created.

## Consequences

- An operator with a broken key file gets a crashed container instead of a healthy-looking one. This is a deliberate trade: crashes are visible to the same tooling that would otherwise hide the problem.
- A present-but-invalid `rate_limits.json` now stops startup rather than serving with defaults. Intent matters: if the file exists, the operator meant those numbers, and silently exceeding them is how a bot gets rate-limited upstream.
- Provider errors stay survivable, so one malformed file cannot take the service down — but they are no longer invisible: they appear in the report, in the startup summary, and on the provider row in the UI (existing `error` status).
- Runtime reload cannot exit, so it keeps the last good configuration and logs; the report is a startup and check-mode artefact. The two behaviours are documented together so nobody "fixes" reload by crashing the process.
- `--check-config` makes the validation rules testable without a running server and gives deployment pipelines a gate that does not depend on parsing prose.
