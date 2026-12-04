# FEATURE_API_KEY_AUTH — API-key authentication

> Agent-ready brief. Written for an implementing agent that has never seen the planning conversation.
> Repo: github.com/developertyrone/notimulti · Base: `main` after the perf pass (d0ecc4d) · Work on a feature branch cut from `main`.
> Read `CLAUDE.md` and `docs/agents/*` first. Execution limits from CLAUDE.md apply: targeted tests only, NO full suite, NO docker builds inside a delegation; the orchestrator runs the full gate after you exit. Do NOT git push.

## Goal

Close an unauthenticated API. Today every endpoint — including `POST /notifications` (sends real messages through the owner's providers) and `GET /notifications/history` (message bodies) — is reachable by anyone who can reach the port. Introduce a shared-secret API key, configured in the existing watched config directory, required on all endpoints except operational probes and API docs.

Design rationale and rejected alternatives: `docs/adr/0001-api-key-authentication.md` (accepted).

## Settled decisions (owner-confirmed, planning rounds 6–8)

| # | Decision | Value | Round |
|---|---|---|---|
| A1 | Key storage | JSON file `api-keys.json` inside `CONFIG_DIR`, hot-reloaded by the existing fsnotify watcher | R6 Q1 |
| A2 | Scope model | Single scope: any valid key may send notifications and read history/providers | R6 Q2 |
| A3 | Gated surface | ALL endpoints gated EXCEPT `/api/v1/health`, `/api/v1/ready`, `/api/v1/docs`, `/api/v1/openapi.yaml` | R6 Q3 |
| A4 | Zero keys configured | Fail closed: API requests refused unless `AUTH_DISABLED=true` (explicit local-dev escape hatch) | R6 Q4 |
| A5 | Header | `X-API-Key` (already declared as `securitySchemes.ApiKeyAuth` in specs/001 OpenAPI) | R6 Q5 |
| A6 | Storage at rest | Plaintext keys in the file, generated format `nm_` + 32 random bytes (base64url, no padding) — consistent with provider configs that already hold plaintext bot tokens/SMTP passwords | R7 Q1 |
| A7 | Entry shape | Minimal: `{"id": string, "key": string, "enabled": bool}` | R7 Q2 |
| A8 | Browser UI | On first 401: modal asks for the key, stores in `localStorage`, retries the failed request; a "Sign out" control clears it | R7 Q3 |
| A9 | Tests | Backend tests run with auth ENABLED, using a fixed test key injected by the test helpers (auth path always exercised) | R7 Q4 |
| A10 | Feature scope | Code + OpenAPI security wiring + README/QUICKSTART + `.env.example` + k8s secret wiring, one feature | R7 Q5 |
| A11 | Key file path | Fixed: `CONFIG_DIR/api-keys.json`; the provider config loader must explicitly skip that filename (it globs `*.json`) | R8 Q1 |
| A12 | Malformed key file at runtime | Keep the last known-good keys, log ERROR — a typo must not open access, and must not cause an outage | R8 Q2 |
| A13 | Key minting | Small `keygen` command printing a ready-to-paste entry with a fresh `nm_` key | R8 Q3 |
| A14 | Rejected attempts | Logged at WARN with masked key (e.g. first 8 chars + …), client IP and path — never the full key | R8 Q4 |

## Codebase facts (verified, do not re-derive)

- Router: `backend/internal/api/routes.go` — `SetupRouter(registry, notifLogger, repo, version)` installs only Recovery, Logging, CORS. No auth anywhere.
- Error envelope everywhere: `{"error": "<message>"}` (plain string). 401s must match this shape.
- Config dir: `CONFIG_DIR` env (default `/app/configs` in container, `./configs` locally). `config.Loader.LoadAll()` globs `CONFIG_DIR/*.json` and parses EVERY file as a provider config — `api-keys.json` must be excluded there or the loader will emit a bogus provider warning on every reload.
- Watcher: `internal/config/watcher.go` — fsnotify with debouncing, reloads the provider registry on change; the key file change must trigger a key reload through the same mechanism.
- Frontend: `frontend/src/services/api.ts` — every call goes through fetch to `${API_BASE_URL}/api/v1/...`; views Dashboard + History; provider test button exists.
- k8s: `deploy/k8s/` StatefulSet with `CONFIG_DIR=/app/configs` from a ConfigMap; probes hit `/api/v1/health` + `/api/v1/ready` (anonymous — unaffected).
- Existing env pattern: `backend/.env.example` carries PORT/CONFIG_DIR/DB_PATH/LOG_*/STATUS_REFRESH_SECONDS/LOG_RETENTION_DAYS.

## Slices

### Slice 1 — Backend enforcement (ticket: backend auth)

Files: `backend/internal/auth/` (new package: key store + loader, constant-time compare, generation), `backend/internal/config/loader.go` (skip `api-keys.json`), `backend/internal/config/watcher.go` (reload keys on key-file change), `backend/internal/api/routes.go` (middleware wiring), `backend/cmd/server/main.go` (wire store), `backend/cmd/keygen/` (new command), `backend/.env.example`, `backend/tests/testhelpers/` + existing contract/integration tests (inject fixed test key per A9), `backend/openapi` if served from disk.

Behaviour:
- Load `CONFIG_DIR/api-keys.json` at startup: `{"keys": [{"id": "...", "key": "nm_...", "enabled": true}]}`. Disabled entries are ignored. Malformed file at startup = zero valid keys (fail closed) + ERROR log; malformed at runtime = keep last known-good (A12).
- Middleware on the `/api/v1` group (after logging/CORS): exempt exact paths for health, ready, docs, openapi.yaml. Compare with `crypto/subtle.ConstantTimeCompare`; scan all enabled keys (do not early-exit on id match alone).
- No keys configured and `AUTH_DISABLED` unset → 503 `{"error":"no API keys configured; set AUTH_DISABLED=true for local development"}` (a misconfiguration, not a credential failure). `AUTH_DISABLED=true` → requests pass AND a loud WARN is logged once at startup.
- Missing/invalid key → 401 `{"error":"invalid or missing API key"}` + `WWW-Authenticate: X-API-Key` header; WARN log with masked key prefix (first 8 chars), client IP, method, path (A14).
- `keygen` command: `go run ./cmd/keygen` prints one ready-to-paste JSON entry (id derived from a timestamp or a `-id` flag, fresh `nm_` key from crypto/rand).
- Test helpers: fixed key (e.g. `nm_test_key_<random once>`) added by default to every test router; contract/integration tests must pass unchanged in intent, now exercising the middleware.

### Slice 2 — Browser key entry (ticket: UI auth UX)

Files: `frontend/src/services/api.ts`, `frontend/src/App.vue` (+ a new modal component), `frontend/src/views/Dashboard.vue` / `History.vue` as needed, tests under `frontend/tests/`.

Behaviour (A8): a fetch receiving 401 stores nothing yet, emits a global "auth required" event; App shows a modal (single input, "Save", error text on another 401); on save → `localStorage.setItem('notimulti_api_key', key)` and retries the failed request(s); every request adds `X-API-Key` from localStorage when present; a "Sign out" control clears the key and shows the modal again. Never log or display the key. Keep the existing UI look (Tailwind, minimal libraries).

### Slice 3 — Contract, docs, deployment (ticket: auth docs+deploy)

Files: OpenAPI specs (`specs/001-notification-server/contracts/openapi.yaml`, the in-repo copy served by the API if any), `README.md`, `QUICKSTART.md`, `.env.example`, `deploy/k8s/` (Secret + volume/secretKeyRef wiring documented and applied in manifests), `CHANGELOG.md`.

Behaviour (A10): add `security: [{ApiKeyAuth: []}]` globally with the four anonymous paths overridden; document `AUTH_DISABLED`, the key file format, `keygen`, rotation (edit file, watcher reloads), and the k8s Secret pattern (Secret volume mounted at the key file path; note that `subPath` mounts do not hot-update — document restart requirement OR mount the Secret as a directory). README security section replaces the "no auth" caveat.

## Acceptance criteria (orchestrator verifies)

1. Unauthenticated `POST /api/v1/notifications` and `GET /api/v1/notifications/history` → 401 with the documented envelope; `/health`, `/ready`, `/docs`, `/openapi.yaml` → 200 without a key.
2. Valid key (enabled) → 200 on every gated route; disabled key → 401; unknown key → 401.
3. Zero keys configured → 503 on gated routes, `/health` still 200; `AUTH_DISABLED=true` → gated routes 200 + startup WARN.
4. Editing `api-keys.json` while running (add key, revoke key, disable key) takes effect without restart (watcher), and a malformed edit keeps the last known-good set with an ERROR log.
5. `api-keys.json` is NOT parsed as a provider config (no bogus provider, no warning) — `CONFIG_DIR` with both files yields exactly the configured providers.
6. Constant-time comparison (no early return on id) and no full key in any log line (grep the logs for the key string → zero matches).
7. Browser: with no key stored, first load shows the key modal; entering a valid key loads the dashboard; "Sign out" clears it; a wrong key shows an inline error. Frontend tests cover the 401 → modal → retry flow.
8. OpenAPI: `securitySchemes.ApiKeyAuth` referenced by all non-anonymous operations; anonymous paths documented as such.
9. k8s manifests reference a Secret for the key file; docs explain rotation and the subPath caveat.
10. Existing backend tests: all still pass, now through the middleware (fixed test key), including contract + integration suites.

## Out of scope

- User accounts, JWT/OAuth, per-key expiry, admin/read scopes (A2 deliberate), per-provider allowlists
- Rate limiting on auth failures (separate backlog item B-05)
- Config UI (backlog B-16)
- Any provider changes

## Rules for the implementing agent

- TDD (red-green-refactor), table-driven tests, `t.Run`/`t.Helper`.
- Never log, echo or commit a real key; `nm_` test keys in tests only.
- Preserve the existing error envelope and response shapes; additive fields only if unavoidable.
- If ambiguous: choose the option that fails closed and preserves existing behaviour for correctly-authenticated callers; log the choice to DECISIONS.md.
- Commit per slice with conventional messages (`feat(auth): ...`, `feat(ui): ...`, `docs: ...`).
- Targeted tests only; no full suite, no docker builds, no push. End with a report + the curl receipts for criteria 1–4.
