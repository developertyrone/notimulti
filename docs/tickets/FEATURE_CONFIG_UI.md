# FEATURE_CONFIG_UI — provider configuration UI + UI redesign

> Agent-ready spec. Source: OpenDesign wireframe sheet (project `notimulti-ui-v2-wireframes-3bdc`, run `ba966f76-908f-41d6-93ae-61f5215487cd`, artifact `index.html`), owner decisions in design Round 20, and a code audit of the current read-only UI and API.

## Problem Statement

notimulti's UI is read-only. An operator who wants to add a provider, fix a credential, change a chat id, or disable a broken provider must open a shell, edit a JSON file in the configuration directory, and trust that the watcher picked it up. The dashboard shows status but not whether that status is stale; the history view is functional but visually disconnected from the status view. There is no way to change anything from the UI, no theme control, and no single place that answers "is this thing healthy right now?"

Three concrete gaps block a config UI today:

1. **No write API.** The server exposes `GET /providers`, `GET /providers/:id`, and `POST /providers/:id/test` only. Creating, editing, or deleting a provider is impossible over HTTP.
2. **No admin authority.** Every API key has identical power (send + read). A cron job's send-only key would be able to rewrite provider credentials if writes were added naively.
3. **The deployed configuration directory is read-only.** In the OKD overlay it is a Secret volume mounted `readOnly: true`, so any write attempt would fail at the filesystem.

## Solution

A three-page ops console (Dashboard, History, Settings) that reads the existing APIs and adds provider management on top of a **new admin-authorised write API** that persists provider files atomically into the watched configuration directory. The write path reuses the mechanism the server already has — files + watcher — rather than introducing a second source of truth. The UI reports write progress honestly: `saving → pending reload → applied` (or `reload failed`), driven by the provider's configuration checksum, not by optimistic UI.

Dark-first, dense ops-console styling with a light option; grayscale wireframes already approved as the structural reference.

## User Stories

1. As the operator, I want to see every provider instance with its status, so that I know what is healthy without opening a shell.
2. As the operator, I want to know how stale a provider's status is, so that I do not trust a five-minute-old "active".
3. As the operator, I want a 24-hour delivery-health strip (sent / failed / retrying), so that I can see trouble before opening history.
4. As the operator, I want to create a Telegram provider from the UI, choosing the type and filling only the fields that type needs, so that adding a channel needs no file editing.
5. As the operator, I want to create an email provider the same way, so that both supported types are manageable in one place.
6. As the operator, I want the provider id and type to be immutable after creation, so that existing notifications and references cannot be orphaned by a rename.
7. As the operator, I want to enable or disable a provider without deleting it, so that I can pause a noisy channel and keep its history.
8. As the operator, I want to delete a provider with a confirmation step, so that a mis-click cannot remove a working channel.
9. As the operator, I want to send a test notification from the UI, so that I can prove a configuration works immediately after changing it.
10. As the operator, I want secret fields (bot token, SMTP password) never returned by the API, so that reading the config cannot leak credentials.
11. As the operator, I want to leave a secret field blank when editing to keep the stored value, so that routine edits do not require re-entering credentials.
12. As the operator, I want clear field-level validation errors, so that a bad port or malformed chat id is fixed before saving.
13. As the operator, I want to be warned when I close a form with unsaved changes, so that I do not lose edits.
14. As the operator, I want honest save feedback — saving, pending reload, applied, or reload failed — so that I know whether the server actually picked up the change.
15. As the operator, I want the history list to filter by provider, type, status and date range, with a test-row toggle, so that I can find a specific delivery attempt.
16. As the operator, I want to open one notification and see its full body, metadata, attempts, error and delivered timestamp, so that I can diagnose a failure.
17. As the operator, I want cursor pagination that does not renumber when new rows arrive, so that paging is stable while the server is busy.
18. As the operator, I want a dark theme by default and a light option that persists, so that the console matches the rest of my tooling.
19. As the operator, I want the API-key modal to explain a rejected key and offer re-entry, so that an expired key is a two-second fix.
20. As the operator, I want a visible connection-error state that disables writes, so that I cannot queue changes against an unreachable server.
21. As the operator, I want every destructive action to state its blast radius, so that "delete provider" is not confused with "clear history".
22. As a send-only client (cron job), I want my key to remain unable to modify providers, so that a leaked notification key cannot reconfigure delivery.
23. As the operator, I want the cluster deployment to support editing (writable config storage), so that the feature is usable where it is deployed.
24. As the operator, I want the UI to work with zero providers (empty state with a create call-to-action), so that a fresh install is self-explanatory.
25. As the operator, I want an all-error state that names which providers are broken, so that I do not have to check each one.
26. As a maintainer, I want the write API to reuse the existing validation and loader, so that file and API paths cannot diverge.
27. As a maintainer, I want provider files written atomically, so that the watcher never reads a half-written file.
28. As a maintainer, I want the admin role to be additive and default-off, so that existing keys keep their current behaviour.

## Implementation Decisions

### Principle: the config file is the single source of truth

Every create, update, enable/disable and delete **is a write to a provider config file** in `CONFIG_DIR`. There is no database row, no in-memory override, and no cache that can outlive the file. The API is a thin, validated front-end to the filesystem; the watcher is the only thing that makes a change effective.

Consequences, which implementations must not weaken:

- If the file write fails, the operation fails and reports it — no "applied in memory, persisted later" fallback.
- The API never holds provider state that the file does not hold; a hand-edit and an API edit are the same kind of change and are indistinguishable to the server.
- A change is only "applied" when the watcher has reloaded the file, which is why write responses return the config checksum and the UI polls it.
- Validation runs before the write, using the loader's own validator, so what the API accepts is exactly what the loader accepts.
- Deleting a provider deletes its file. Nothing else is treated as the provider's definition.

### Write API (new)

- `POST /api/v1/providers` — create. Body: `{id, type, enabled, config:{…}}`. `id` must match `^[a-z0-9][a-z0-9-]{1,62}$` (no path separators, no traversal). `type` ∈ {telegram, email}. 201 on success with the provider summary, 409 if the id already exists, 400 with field errors on invalid input.
- `PUT /api/v1/providers/:id` — replace the mutable parts (`enabled`, `config`). `id` and `type` are immutable: changing them is a 400, not a rename.
- `PATCH /api/v1/providers/:id` — partial update of `enabled` only (needed for the toggle without resending secrets).
- `DELETE /api/v1/providers/:id` — 204, removes the provider file. History rows are retained (they are an audit trail, not configuration).
- `POST /api/v1/providers/:id/test` already exists and is reused unchanged.
- All write responses include the provider's `config_checksum` (before/after where relevant) so the UI can confirm the reload.

### Admin authority (additive, default-off)

- API key entries gain an optional `"admin": true` field. Absent = send-only (today's behaviour, unchanged).
- Write endpoints (`POST`/`PUT`/`PATCH`/`DELETE` on providers) require an admin key; a valid send-only key gets **403** with `{"error":"admin key required"}`, not 401 — the credential is valid, the authority is not.
- Existing deployments keep working untouched; the operator opts in by adding `"admin": true` to one key entry.
- The UI's stored key therefore needs admin rights to use Settings writes; read pages work with any valid key.

### Persistence: files, atomically, through the existing watcher

- The API writes `<id>.json` into `CONFIG_DIR` using write-temp → fsync → rename, then the existing watcher reloads. No second source of truth, no database for providers.
- Validation reuses the loader's existing `ValidateConfig` path, so an API-accepted provider is by definition a loader-accepted provider. Config JSON shape does not change.
- A write that the watcher cannot reload (validation drift, unreadable dir) surfaces as `reload failed` in the UI after a bounded poll, with the server's error text where available.
- Concurrent hand-edits and API writes are last-writer-wins at the file level; the UI never caches a provider config, so a hand-edit appears on the next poll.

### Secret handling

- Read responses never include secret values (`bot_token`, SMTP `password`); masked placeholders only.
- On update, a blank secret field means "keep the stored value"; a non-blank value replaces it. There is no read-back endpoint for secrets, by design.
- The UI must never log the key or secret field values, and must not render a stored secret back into the DOM.

### Deployment storage: writable PVC, seeded from the Secret (DECIDED)

- **Decision (owner, Round 21): option 1 — PVC seeded from the existing Secret on first start.** The Config UI writes to a real volume that survives pod restarts.
- Mechanics, in the OKD overlay:
  - New PVC `notimulti-config` (100Mi, RWO) mounted at `/app/configs` in the main container, **read-write**.
  - The existing `notimulti-configs` Secret is mounted into an **init container** at `/seed` (read-only), alongside the PVC at `/app/configs`.
  - Init command: `sh -c 'cp -n /seed/. /app/configs/ 2>/dev/null; true'` — no-clobber, so a restart never overwrites UI edits with stale Secret content.
  - The Secret remains the source of truth **for initial seeding only**.
- Consequences that must be documented in the overlay README:
  - Editing the Secret after first boot no longer changes the running configuration — the UI is the write path. Bootstrapping or disaster recovery means replacing PVC content (or deleting the PVC to force a re-seed).
  - `api-keys.json` lives in `CONFIG_DIR`, so it is seeded once and then owned by the volume; key rotation happens by updating the file on the PVC (or re-seeding deliberately). This is stated explicitly because it silently changes today's `oc edit secret` workflow.
  - The PVC is not backed by git; overlay README must describe how to inspect and back up `/app/configs`.
- Read-only deployments (outside this overlay, e.g. a plain Secret mount) remain supported: the server returns `503 config directory is read-only` on writes and the UI disables write controls with that reason. The overlay must not rely on this path.

### UI (Vue 3 + Tailwind only, no new UI libraries)

- Routes: `/` Dashboard, `/history` History, `/settings` Settings. Shared chrome: nav, sign-out, theme toggle, connection banner.
- **Theme:** dark-first; light available; choice persisted in `localStorage` under a dedicated key; no flash-of-wrong-theme on load.
- **Dashboard:** 24h health strip from the history API (one request, aggregate client-side); provider rows with status badge (text + shape, never colour alone), `status_checked_at` and a staleness marker above 5 minutes, last test result, actions Test / Edit. Empty state and all-error state are first-class.
- **History:** existing filters (provider, type, status, date range, include-tests), page size 50, cursor pagination using the existing `next_cursor`, row → detail drawer with body, metadata, attempts, error, `delivered_at`.
- **Settings:** provider table (id, type, enabled, status, last checked), a create/edit drawer with type-specific fields (telegram: bot token, default chat id, parse mode, timeout; email: host, port, username, password, from, TLS, timeout), inline validation, dirty-close guard, delete confirmation naming the provider id, and the save timeline (`saving → pending reload → applied | reload failed`) driven by polling `GET /providers/:id` for a changed `config_checksum`.
- Polling: dashboard 30s; settings save-feedback poll 1s up to 10s; no WebSocket in this feature.
- The 401 key modal and sign-out flow from the current build are retained; a 403 from a write shows "this key cannot modify providers" rather than reopening the modal.

### Compatibility

- Existing read endpoints and their JSON shape are unchanged (additive fields only, e.g. `config_checksum` already present).
- Provider config files stay in the same format; a directory populated only by hand remains fully valid.
- Send-only keys behave exactly as today.

## Testing Decisions

Tests assert observable behaviour: HTTP responses, file contents on disk, history rows, provider calls. No assertions on internal structs or component internals.

- **Primary seam (backend): the HTTP API with a temp `CONFIG_DIR` on the real filesystem and a real registry/watcher.** This is the highest existing seam and mirrors how integration tests already build a router. It covers: create → file exists with expected JSON → watcher reloads → `GET /providers` shows it; duplicate id → 409; bad id/type → 400 with field errors; PUT changing type → 400; PATCH toggling enabled → reload; DELETE → file gone, history retained; send-only key → 403 on writes, 200 on reads; missing key → 401; atomic write (no partial file observed by a concurrent reader); read-only directory → 503 with the documented message.
- **UI seam: existing vitest + @vue/test-utils setup with a mocked fetch layer.** Covers: theme persistence and no-flash, empty/all-error states, filters → query string, cursor pagination, create/edit form validation, dirty-close guard, save timeline transitions (saving → pending → applied and → reload failed), 403 handling, key modal on 401, connection banner disabling writes.
- **Prior art:** `backend/tests/integration/server_test.go` for the API harness; `backend/tests/integration/auth_watcher_test.go` for watcher-driven reload assertions; `frontend/tests/unit/ApiKeyModal.test.ts` and `Dashboard.test.ts` for the component/mocking pattern.

## Out of Scope

- API-key management in the UI (creating/revoking keys) — needs its own design and a stronger auth model.
- Multi-user accounts, RBAC beyond the admin flag, audit logging of who changed what.
- Provider types beyond telegram and email.
- Live updates (WebSocket/SSE) — polling only.
- Notification scheduling, bulk send, templates.
- Secret storage beyond the existing file-based model (no vault, no encryption at rest).
- The `sql.NullString`-style API warts and the `notifications: null` list defect — separate fixes.

## Further Notes

- **Wireframe reference:** the approved structure is the OpenDesign artifact `index.html` in project `notimulti-ui-v2-wireframes-3bdc`; the sheet's assumptions box (poll 30s, stale >5min, page size 50, immutable id/type, blank secret keeps value) is incorporated above.
- **The honest scope:** this is two features in one spec — a UI redesign (frontend-only) and provider CRUD (API + auth + storage). If they must ship separately, the UI redesign can land first against the existing read-only API, with Settings showing a disabled "managed by files" state.
- **Storage decision is closed:** PVC seeded from the Secret (Round 21). No remaining owner decisions gate implementation.
- **Breaking-ish:** `admin` becomes a meaningful key attribute; keys without it cannot write. Default-off keeps existing behaviour but the UI's Settings page is read-only until an admin key exists. Seeding puts `api-keys.json` on the PVC, so key rotation moves from `oc edit secret` to the volume — this must be called out in the release notes, not buried.
