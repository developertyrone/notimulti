# ADR 0003 — First-run bootstrap generates an admin key

Status: Accepted (2026-12-09)

## Context

A fresh configuration directory has no key file, so the server starts fail-closed: every gated endpoint returns `503`, and the operator's first action is a Go invocation (`go run ./cmd/keygen`) before the server is usable. That is a reasonable security posture and a poor first-run experience — the service looks broken to anyone who ran the container or the binary and expected it to work, and the QUICKSTART has to teach a two-step shell incantation to get past it.

The owner asked for the essentials to be generated when they do not exist, automatically, on first start, with a generated **admin** key printed once.

## Decision

On startup, before the key store loads, run a bootstrap step that creates any **missing** essential file:

- `api-keys.json` — one entry, id `initial-admin`, admin authority, freshly generated `nm_` key. The key is printed **once** to standard output inside a clearly marked block, and never written to structured logs, the database, or any other file.
- `rate_limits.json` — the built-in defaults, written out explicitly so the operator can see and edit them.

Rules:

- **Absent only.** An existing file is never opened for writing by the bootstrap — valid, invalid, empty, or unreadable. If a file exists but does not validate, startup proceeds with the existing fail-closed behaviour (`503`) and logs the validation error; the bootstrap does not "fix" it.
- **Fail closed on write errors.** A read-only or full configuration directory means no key file, which means `503` — never a server that serves requests without authentication.
- **`CONFIG_AUTO_INIT=false` disables it entirely.** Deployments that seed configuration from elsewhere (the OKD overlay seeds a PVC from a Secret) set this so a broken seed fails loudly instead of silently minting new credentials.

## Alternatives considered

**An explicit command (`notimulti init-config`).** Clearer to audit, but it just moves the two-step incantation from `keygen` to `init-config`; the first-run experience stays broken. Rejected by the owner.

**Generate a send-only key.** Safer default, but then the first action after bootstrap is a shell command to mint an admin key, which defeats the purpose on a fresh install.

**No key generation; write an empty `api-keys.json` and refuse to serve.** Honest, but the operator is left exactly where they started, with an extra file explaining why.

**Auto-bootstrap inside the Docker entrypoint.** Rejected: the entrypoint is bypassed in the cluster (restricted SCC runs the binary directly), so the behaviour would differ between environments — the worst possible outcome for a security-relevant default.

## Consequences

- **A generated admin key lands in stdout, which in Kubernetes is pod logs.** That is a real exposure: anyone with log access gets admin authority on a fresh instance. Mitigations: print once with an explicit warning, never reprint, and keep the cluster on `CONFIG_AUTO_INIT=false` so its stdout never carries key material.
- **A wiped PVC with a working Secret seed is fine** (the seed restores the file), but a wiped PVC *without* a seed would, with bootstrap enabled, mint a new admin key and appear healthy. The kill switch exists precisely to make that failure mode visible instead of convenient: with bootstrap disabled and no key file, the diagnostics verdict is fatal and the process refuses to start (ADR 0004).
- Anyone running the image locally now starts with working, authenticated API access and one admin credential to copy. Rotation is a normal `keygen` + edit of `api-keys.json`, unchanged.
- The bootstrap is idempotent and silent on subsequent starts: files exist, nothing is printed, nothing is written.
- **A near-miss key filename blocks bootstrap entirely** (Round 27). If the directory holds `api_keys.json` but not `api-keys.json`, startup refuses with an explicit message instead of generating a new key. Otherwise bootstrap would hand the operator a fresh admin credential beside the file they already wrote — the worst possible outcome of a deliberate action, dressed as success.
