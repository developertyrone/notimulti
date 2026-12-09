# FEATURE_CONFIG_BOOTSTRAP — generate essentials on first start

> Agent-ready spec. Owner decisions from design Round 26; rationale and rejected alternatives in `docs/adr/0003-first-run-bootstrap.md`. Glossary terms in `GLOSSARY.md` §Bootstrap.

## Problem Statement

A fresh installation is inert. The server starts, finds no `api-keys.json`, and — correctly — refuses every gated request with `503`. Before it can do anything, the operator has to run a Go program (`go run ./cmd/keygen`), hand-assemble a JSON wrapper around its output, and write the file. Anyone who pulled the image or built the binary and expected a working service instead encounters a wall, and the documentation has to teach a two-step shell incantation to get past it.

The same is true of limits: `rate_limits.json` is optional and silently absent, so the operator has no file to look at when they want to understand or change the ceilings.

## Solution

On startup, before the key store loads, create any **missing** essential file:

- `api-keys.json` — containing one freshly generated **admin** key, printed **once** to stdout in a clearly marked block.
- `rate_limits.json` — containing the built-in defaults, written out so it can be seen and edited.

Existing files are never touched, invalid files are never repaired, and write failures fail closed. A single switch (`CONFIG_AUTO_INIT=false`) turns the whole behaviour off for deployments that seed configuration from elsewhere.

## User Stories

1. As the operator, I want a fresh install to be immediately usable, so that running the binary does not leave me staring at `503` responses.
2. As the operator, I want the first key generated for me, so that I do not need a Go toolchain to start the server.
3. As the operator, I want that first key to have admin authority, so that I can configure providers from the UI without a second shell step.
4. As the operator, I want the generated key printed exactly once, so that I can capture it and know it will not be shown again.
5. As the operator, I want a clear, unmistakable banner around the key, so that I do not mistake it for noise and lose it.
6. As the operator, I want the key kept out of structured logs and the database, so that routine log shipping does not leak credentials.
7. As the operator, I want `api-keys.json` written with restrictive permissions, so that a shared host does not expose the key to other users.
8. As the operator, I want the file written atomically, so that the watcher never reads a half-written key file.
9. As the operator, I want `rate_limits.json` created with the defaults, so that I can see the ceilings and edit them without consulting documentation.
10. As the operator, I want bootstrap to be silent on every subsequent start, so that logs do not repeat key material or overwrite my edits.
11. As the operator, I want an existing `api-keys.json` left completely alone, so that bootstrap can never lock me out or rotate my keys.
12. As the operator, I want an invalid existing file reported rather than repaired, so that a configuration mistake is visible instead of silently replaced.
13. As the operator, I want a read-only configuration directory to fail closed, so that bootstrap cannot accidentally serve traffic without authentication.
14. As the operator, I want to disable bootstrap with one environment variable, so that deployments seeding configuration externally can rely on the seed.
15. As the operator, I want the cluster deployment to disable bootstrap, so that a broken Secret seed is a visible failure rather than a silently healthy server with new credentials.
16. As a newcomer, I want the quickstart to describe the one-step path, so that I can go from image to first notification without reading source.
17. As a maintainer, I want the bootstrap in one place with one responsibility, so that "generate if missing" logic is not scattered across startup code.
18. As a maintainer, I want the bootstrap covered by startup-level tests, so that a regression in the fail-closed path is caught before release.
19. As the operator, I want a misnamed key file to stop the server with a message naming the expected filename, so that I fix a typo instead of debugging `503`s and provider validation errors.
20. As the operator, I want that check to run *before* bootstrap, so the server never mints a fresh admin key beside the key file I actually wrote.
21. As the operator, I want the same diagnosis reported by a running server when the file is renamed into place, so I learn about it without restarting.
22. As the operator, I want a misnamed limits file to stay harmless (defaults apply), so a typo in the optional file cannot stop the service.

## Implementation Decisions

### Trigger and order

- A single bootstrap step runs during startup, **after** the configuration directory is resolved and **before** the key store loads and before the watcher starts.
- It runs once per process start, is idempotent, and does nothing when both files exist.
- It is skipped entirely when `CONFIG_AUTO_INIT` parses as false. Parsing follows the existing boolean-env conventions (`DisabledFromValue`-style: accepts `false`, `0`, `no` case-insensitively; anything else means enabled).

### Directory handling

- If `CONFIG_DIR` does not exist, create it (`0700`) only when bootstrap is enabled. With bootstrap disabled, the current startup error stands.
- If the directory exists but is not writable, the bootstrap cannot create files: log the error. With no usable keys the diagnostics verdict is **fatal** (`ADR 0004`), so the process refuses to start rather than serving unauthenticated requests. A non-writable directory that already holds a valid key file serves normally.

### `api-keys.json` generation

- Only when the file is absent. Never opened for writing if it exists, in any state.
- Content: exactly one entry, `{"id": "initial-admin", "key": "nm_…", "enabled": true, "admin": true}`, wrapped in the documented `{"keys": [...]}` envelope. The key is produced by the existing key generator; no new crypto.
- Written atomically (temp file in the same directory → fsync → rename) with mode `0600`.
- Printed **once** to stdout in a marked block, including the id and an explicit warning that it is shown only once and should be stored securely. The value must not appear in structured logs, error messages, or the database. Subsequent starts print nothing.

Suggested block (wording may change; shape may not):

```
================================================================
 notimulti: generated an initial admin API key
 id:  initial-admin
 key: nm_…
 This key is shown ONCE. Store it now; use it as X-API-Key.
 Change or rotate it by editing api-keys.json.
================================================================
```

- The generated entry is an ordinary key: it hot-reloads, can be disabled or removed like any other, and receives the default key quota (no exemption, no special-casing anywhere else in the codebase).

### `rate_limits.json` generation

- Only when the file is absent.
- Content: the built-in defaults, written explicitly — `api.default {requests_per_minute: 60, burst: 10}` and `providers.default {sends_per_minute: 30, burst: 10}` — no overrides, no comments.
- Same atomic write and permissions as above (`0600`).
- If the file exists but is invalid, bootstrap does nothing: the rate limiter's existing "keep last good, log the field" behaviour applies.

### Never-repair rule

- Bootstrap's only write condition is `os.Stat` → `IsNotExist`. Any other outcome (invalid JSON, failed validation, unreadable file) is reported by the components that already own validation and is **not** acted on.
- A failed write (permissions, disk) logs the path and error and leaves the file absent; it never falls back to writing somewhere else.

### Configuration diagnostics: near-miss key filenames (Round 27)

Observed in the field: a real deployment placed `api_keys.json` (underscore) in the config directory. The key store looks up `api-keys.json` exactly, found nothing, and failed closed with `503 "no API keys configured"`. Meanwhile the provider loader globbed the same file, tried to parse it as a provider, and logged `validation failed: id: ID is required`. Three misleading signals — wrong file, wrong component, wrong field — for a one-character typo.

Decisions:

- **Startup refuses to run** when the config directory contains a near-miss of the key filename while `api-keys.json` is absent. Refusal means: log the error, exit non-zero, do not serve.
- Near-miss definition: the filename, lowercased and with `_` normalised to `-`, equals `api-keys.json`, or lowercasing it alone equals `apikeys.json`. So `api_keys.json`, `API-KEYS.json`, `Api_Keys.JSON` and `apikeys.json` all match. A legitimate provider file cannot collide: provider ids must match `^[a-z0-9][a-z0-9-]{1,62}$` and the comparison requires the full name to normalise to the key filename.
- The error names both paths and the fix, e.g.:
  `config: found /app/configs/api_keys.json but the key file must be named api-keys.json; rename it (mv api_keys.json api-keys.json) and restart`
- **This check runs before bootstrap.** If it ran after, a near-miss would leave `api-keys.json` absent, bootstrap would mint a brand-new admin key beside the operator's real one, and the operator would be handed a credential that is not the one they intended. Near-miss wins; bootstrap does not fire.
- Only the key file gets this treatment. `rate_limits.json` legitimately uses an underscore, so an `api-keys`-style normalisation for it would be wrong; a misnamed limits file simply falls back to defaults, which is safe and already logged by the limiter.
- At runtime (file appears or is renamed while the server runs), the watcher logs the same diagnostic at error level and keeps serving — it cannot exit, and refusing to read a file it never promises to read is the correct behaviour.
- The check applies regardless of `CONFIG_AUTO_INIT`: an operator who disabled bootstrap still deserves the diagnosis.

### Cluster overlay

- `deploy/k8s/overlays/okd-hermes-playground` sets `CONFIG_AUTO_INIT=false` on the container. Configuration there is a PVC seeded from a Secret; a missing seed must surface as a **refusal to start** (the diagnostics verdict is fatal), not as a fresh admin key in pod logs and not as a healthy pod answering `503`.

### Documentation

- `QUICKSTART.md`: the key-generation step becomes optional — describe the one-step first run and keep `keygen` documented for rotation and for use with bootstrap disabled.
- `backend/configs/README.md`: add a short "first start" note stating which files are created, that they are never overwritten, and how to disable it.
- `docs/runbook-pvc-recovery.md`: state that the cluster runs with bootstrap disabled and why.

## Testing Decisions

Tests assert externally visible effects: files on disk, HTTP status codes, and what appears on stdout. No assertions on internal helper structure.

- **Primary seam — startup against a temp directory, driving the real server wiring.** Covers:
  - Empty directory → both files exist, `api-keys.json` has exactly one enabled admin entry, `rate_limits.json` equals the defaults, file modes are `0600`.
  - The generated key actually works: a gated request with it returns `200`, and an admin write succeeds — proving the printed credential is the stored one.
  - Second start with the same directory changes neither file's content hash and prints no key.
  - Pre-existing valid files are byte-identical after startup.
  - A pre-existing **invalid** `api-keys.json` is untouched, and startup **refuses** (diagnostics fatal, exit non-zero) — it never serves degraded.
  - `CONFIG_AUTO_INIT=false` on an empty directory creates nothing, and startup refuses because keys are missing and bootstrap is disabled.
  - A non-writable directory that already holds a valid key file serves normally; an empty non-writable directory refuses to start, without printing a key.
  - **Near-miss (Round 27):** a directory containing `api_keys.json` (and no `api-keys.json`) makes the process **exit non-zero** with a message naming both paths; it must not bootstrap, must not print a key, and must not serve. Same for `API-KEYS.JSON` and `apikeys.json`.
  - A directory containing only `rate_limits_bad_name.json` still starts, uses default limits, and does not stop.
  - A legitimate provider whose id happens to contain "apikeys" (e.g. `api-keys-backup.json` is *not* a provider id, so test with a valid id such as `apikey-store.json`) still loads as a provider — proving the near-miss matcher does not over-trigger.
- **Prior art:** the integration harnesses that build the real router with a temp `CONFIG_DIR` (`tests/integration/provider_update_test.go`, `auth_watcher_test.go`), and the key-store tests for the fail-closed path.
- **Stdout assertions** must capture the process's stdout, not the logger, so "printed once and never logged" is genuinely proven.

## Out of Scope

- Generating provider stubs (owner declined): providers stay a deliberate act.
- Automatic key rotation, expiry, or revocation.
- A `notimulti init` subcommand (rejected in ADR 0003 in favour of automatic first-run bootstrap).
- Any change to how keys are authorised, scoped, or limited once created.
- Bootstrapping secrets for a future second configuration source (database, vault).

## Further Notes

- **The trade this accepts, stated plainly:** an auto-generated admin key on stdout is a credential in a place logs usually end up — CI output, `docker logs`, pod logs. The design prints it once, keeps it out of structured logs, and disables the behaviour on the cluster; it does not pretend the exposure is zero. The release notes must say so.
- **The dangerous silent case** is a deployment with bootstrap enabled whose configuration seed breaks: it looks healthy and holds a new admin key. That is why the kill switch exists and why the cluster sets it.
- **Wording of the banner is a UX decision**, but it must always contain: the id, the key, the "shown once" warning, and the file to edit afterwards.
- **Field evidence behind the near-miss rule (Round 27):** a real docker-compose deployment ran `api_keys.json` (underscore). The symptom was a healthy container with `/ready` green, `503 "no API keys configured"` on every API call, and a provider-loader warning about a missing `id` — none of which named the actual mistake. The cost of that diagnosis was hours; the cost of the check is one filename comparison at startup.
