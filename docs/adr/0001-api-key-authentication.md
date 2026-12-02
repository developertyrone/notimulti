# 0001 — API-key authentication is file-based, single-scope, and fails closed

- **Status**: Accepted (draft until the feature spec is approved), 2026-12-01
- **Deciders**: repository owner
- **Supersedes**: nothing

## Context

The server exposes `POST /api/v1/notifications` and read endpoints (history, provider list/detail, provider test) with **no authentication of any kind** — the router installs only recovery, request logging, and CORS middleware. Anyone able to reach the port can send messages through the owner's providers and read the notification history, which contains message bodies.

The 001 spec's OpenAPI contract already declared a `securitySchemes.ApiKeyAuth` entry (`type: apiKey`, `in: header`, `name: X-API-Key`) described as "optional, for future use", but no endpoint referenced it — the contract anticipated this feature and never implemented it.

Operationally the server already has an established configuration model: JSON files in a watched `CONFIG_DIR`, hot-reloaded by an fsnotify watcher with debouncing; provider configs in that directory already hold plaintext external credentials (bot tokens, SMTP passwords). Environment variables are used only for server-level settings.

## Decision

1. **Keys are configured in a JSON key file inside `CONFIG_DIR`**, watched by the existing reload mechanism. Rotation and revocation happen by editing the file — no restart, no new management API.
2. **One scope.** Every valid key may both send notifications and read history/provider information. No send-vs-admin roles, no per-provider allowlists in this version.
3. **All endpoints are gated** except `/health`, `/ready`, `/docs`, and `/openapi.yaml`, which remain anonymous so probes and contract discovery work before credentials are distributed.
4. **Fail closed.** If no keys are configured and auth-disabled mode is not set, the server refuses API requests rather than serving them openly. `AUTH_DISABLED` is the explicit, documented local-development escape hatch.
5. **The key travels in the `X-API-Key` header**, matching the scheme the 001 contract already declared.

## Consequences

**Positive**
- One operational model for everything configurable: same directory, same watcher, same container mount, same k8s secret projection as provider configs.
- Revocation is immediate and needs no redeploy.
- The declared-but-unused OpenAPI scheme becomes real; the contract stops being aspirational.
- Fail-closed means an operator who forgets to configure keys gets a loud, safe failure instead of a silently open server.
- Gating reads closes the history/privacy exposure that the "gate only the send endpoint" option would leave open.

**Negative**
- **The browser UI now needs a key.** Gating read endpoints means the SPA cannot load data anonymously; the frontend must acquire and store a key from the operator.
- Anyone holding the file holds every credential in it — no per-key expiry, no audit trail of which key did what.
- Rotating a key requires editing a file on every deployment (or its secret projection), not calling an API.
- Because there is no per-key identity, "who sent this notification" cannot be answered from the logs by key name unless the key file carries stable ids.

**Neutral / to revisit**
- Hashing keys at rest was considered and rejected for consistency with provider configs, which already store plaintext external secrets; it becomes worthwhile only if the key file is ever exposed to a lower-trust audience.
- Two-role access control and per-provider allowlists are the natural next step before a web-based configuration UI ships.

## Alternatives considered

- **Env var (`API_KEYS`)** — simplest to wire into k8s secrets, but rotation needs a restart and multi-key management becomes a blob-editing exercise. Rejected because the file+watcher model already exists.
- **SQLite keys with admin endpoints** — enables a future management UI, but adds a management API that must itself be authenticated, plus schema and migration work, before any of it is needed.
- **`Authorization: Bearer`** — the wider convention and friendlier to proxies and gateways, but contradicts the scheme already written into this repo's contract. Rejected in favour of consistency; a Bearer alias remains a cheap later addition.
- **Gate only `POST /notifications`** — leaves provider configuration and notification history readable by anyone on the network. Rejected as the worst of both worlds.
- **Exempt localhost/private networks** — sounds convenient, but the exact deployment (k8s behind an ingress) makes "local" ambiguous, and the exemption silently weakens security in ingress setups. Rejected in favour of an explicit `AUTH_DISABLED` flag.
