# FEATURE_PERF_TUNING — Performance & Resilience Pass

> Agent-ready brief. Written for an implementing agent that has never seen the planning conversation.
> Repo: github.com/developertyrone/notimulti · Base: `main` @ 04e6950 · Branch: work on `feat/perf-tuning` cut from `main`.
> Rules: read `CLAUDE.md` (auto-loaded) and `docs/agents/*` first. Execution limits in CLAUDE.md apply: targeted tests only, NO full suite, NO release/docker builds inside the delegation; the orchestrator runs the full gate after you exit. Do NOT git push.

## Goal

Eliminate the three proven performance/resilience defects found in the 2026-12-03 static review, without schema changes and without queue redesign:

1. **P1** — `GET /api/v1/providers` performs live external probes (Telegram `GetMe`, full SMTP dial) per provider per request, serially. The dashboard polls this endpoint, so every UI tick costs N external round-trips; one dead SMTP host blocks the response for its dial timeout.
2. **P2** — Provider send timeouts are decorative: `telegram-bot-api/v5` uses `http.Client{}` with no timeout and no ctx; `gomail.v2` has no ctx support (10s dial timeout only). A hung upstream blocks the send goroutine indefinitely despite the 30s wrapper ctx in `handlers.go:92`.
3. **P5** — `Repository.CleanupOldLogs` (`internal/storage/repository.go:186`) exists but is never called; `LOG_RETENTION_DAYS` is set in k8s but read by nothing. The DB grows forever.
4. **P6 (cosmetic)** — `HandleHealthCheck` hardcodes `Version: "1.0.0"` (`internal/api/handlers.go:145`); actual release lineage is v1.0.12+.

## Settled decisions (planning rounds 9–11, all owner-confirmed)

| # | Decision | Value | Source |
|---|---|---|---|
| D1 | Feature scope | P1 + P2 + P5 + P6 only. Queue/workers (P3) and SQLite reader-pool/pagination (P4) are OUT | Round 9 Q1 |
| D2 | Status freshness | Cache in registry; background refresh loop; TTL 30s default; env `STATUS_REFRESH_SECONDS` overrides; test button forces immediate refresh | Round 9 Q2, Round 10 Q2 |
| D3 | Telegram library | Replace `go-telegram-bot-api/v5` with `github.com/PaulSonOfLars/gotgbot/v2`, **pin v2.0.0-rc.37 exactly** (v2 ships rc tags only; upgrades are deliberate reviewed diffs) | Round 9 Q3, docs/DEPENDENCY_AUDIT.md |
| D4 | Email library | Replace `gopkg.in/gomail.v2` with `github.com/wneessen/go-mail`, pin v0.8.2 | Round 9 Q3 |
| D5 | TLS mapping | Config `use_tls=true` → `mail.TLSMandatory`; `use_tls=false` → opportunistic (preserves gomail's effective behaviour; no existing config may break) | Round 10 Q1 |
| D6 | Supply chain | OSV scan of both new libs: 0 findings (docs/DEPENDENCY_AUDIT.md). After `go mod tidy`, re-scan final go.sum and append results to that file before finishing | Round 10 Q3 |
| D7 | Language | Stay on Go. Rust migration evaluated and rejected 2026-12-02: workload is I/O-bound (provider round-trips 100–500ms vs ~µs of Go work), upstream rate limits are the ceiling, rewrite cost 4–8 weeks + permanent velocity tax. Owner confirmed "keep go" 2026-12-03 | owner directive + session evaluation |

## Slices (commit per slice; targeted tests per slice)

### Slice 1 — Cached provider status (P1)

Files: `backend/internal/providers/registry.go`, `backend/internal/providers/provider.go`, `backend/internal/providers/telegram.go`, `backend/internal/providers/email.go`, `backend/internal/api/handlers.go` (HandleGetProviders ~line 152, HandleGetProvider ~line 190), `backend/cmd/server/main.go`.

- Add a cached-status layer to the registry: each provider entry holds `cachedStatus *ProviderStatus` + `statusCheckedAt time.Time`, guarded by the existing RWMutex pattern (`registry.go` already uses sync.RWMutex correctly — extend, don't replace).
- New registry method `CachedStatus(id)` / `ListCached()` returning the stored status WITHOUT calling `provider.GetStatus()`. Handlers switch to cached reads.
- Background refresh loop started in `main.go` (context-cancellable, WaitGroup-tracked like the existing watcher): every `STATUS_REFRESH_SECONDS` (default 30, parse with sane bounds 5–300) probe all providers **concurrently with a per-probe timeout** (reuse each provider's configured timeout, cap 10s), store results.
- `HandleTestProvider` (handlers.go ~361) after a successful/failed test must update the cached status immediately (test already computes fresh status — persist it into the cache).
- Config hot-reload (watcher) must seed/refresh cache entries for added/changed providers and drop removed ones.
- `GetStatus()` on providers stays as the *probe* implementation (used by the loop and test); it must gain real timeouts (Slice 2).
- Response shape of `/providers` and `/providers/:id` stays byte-compatible (same JSON fields); ADD `status_checked_at` (RFC3339) so the UI can show staleness. Frontend change optional-minimal: display nothing new unless trivial; do not redesign UI in this feature.
- Tests: registry cache unit tests (fresh/stale/expired, concurrent access with -race), handler test asserting NO live probe occurs on GET (use a provider stub whose GetStatus panics if called).

### Slice 2 — Real timeouts + library swaps (P2)

Files: `backend/internal/providers/telegram.go`, `backend/internal/providers/email.go`, `backend/internal/providers/factory.go`, `backend/go.mod`, `backend/go.sum`, affected tests under `backend/tests/`.

- Telegram: construct `gotgbot.NewBot(token, &gotgbot.BotOpts{BotClient: gotgbot.BaseBotClient{Client: &http.Client{Timeout: ...}}})` (verify exact option names against the pinned rc.37 source in the module cache — do not guess API shape). All sends use `SendMessageWithContext(ctx, ...)`; `GetMe` probe uses ctx with timeout. Delete the dead unused `context.WithTimeout` at telegram.go:129. Keep: parse-mode default HTML, subject-as-bold-prefix formatting (telegram.go:77), chat-id parsing, 3-attempt exponential backoff 1s/2s/4s, retryable-error classification incl. 429 RetryAfter (map gotgbot's error type — inspect `gotgbot.TelegramError` in the pinned source).
- Email: `mail.NewClient(host, mail.WithPort(port), mail.WithUsername/Password, mail.WithTLSPortPolicy(policy per D5), mail.WithTimeout(...))`; send via `DialAndSendWithContext(ctx, msg)`. Preserve: From/To/Subject headers, default subject "Notification", text/plain body, email-format validation, 3-attempt backoff, retryable classification (rewrite `isRetryableEmailError` against go-mail/net error types — keep semantics: temporary network/4xx SMTP retryable, auth/5xx permanent not).
- The 30s ctx from handlers.go:92 must now actually bound the whole send incl. dial/TLS/AUTH/DATA. Add a test with a deliberately black-holed TCP listener proving the send returns ctx.DeadlineExceeded within ~timeout+ε (no goroutine leak; use -race and goroutine-count assertion).
- Remove both old deps from go.mod; `go mod tidy`; re-run OSV scan per D6 and append to docs/DEPENDENCY_AUDIT.md.
- Config compatibility: `backend/configs/*.json` schema UNCHANGED (bot_token, default_chat_id, parse_mode, timeout_seconds; smtp host/port/username/password/from/use_tls/timeout_seconds). Existing example configs and k8s configmap must keep working verbatim.

### Slice 3 — Retention enforcement (P5)

Files: `backend/cmd/server/main.go`, `backend/internal/storage/repository.go` (only if a batched delete is needed), `.env.example`, `deploy/k8s/deployment.yaml` (already sets LOG_RETENTION_DAYS=90 — wire, don't duplicate).

- Read `LOG_RETENTION_DAYS` (default 90; 0 or negative = disabled, log once at startup).
- Ticker goroutine (daily interval; run once at startup after schema init): call `CleanupOldLogs(days)`. For large backlogs delete in batches (e.g. `DELETE ... WHERE id IN (SELECT id ... LIMIT 5000)` loop) to avoid long write locks on the single-conn pool.
- Log rows deleted at INFO. Graceful shutdown via the same ctx/WaitGroup pattern as the watcher.
- Tests: seed rows older/newer than cutoff, run cleanup, assert only old rows gone; disabled-mode no-op.

### Slice 4 — Cosmetics + docs (P6)

Files: `backend/internal/api/handlers.go` (health version), `backend/cmd/server/main.go` (version var), `.env.example` (document STATUS_REFRESH_SECONDS, LOG_RETENTION_DAYS), `README.md` + `QUICKSTART.md` (provider status now cached; env vars table), `CHANGELOG.md` (Unreleased entry).

- Version: introduce `var Version = "dev"` in main package set via `-ldflags "-X main.Version=..."`; Dockerfile build arg already exists? — inspect Dockerfile; wire ldflags there too (this is a build-file edit, allowed; do NOT run docker build). Health endpoint returns it.
- Keep OpenAPI contract in sync if health schema documents version example.

## Acceptance criteria (orchestrator verifies after your exit)

1. `go build ./...` and `go vet ./...` clean; targeted tests for every touched package pass with `-race`.
2. **P1 proof**: with a config containing an unreachable SMTP host (e.g. 10.255.255.1:25), `GET /api/v1/providers` returns in <50ms (measure with curl timing, 10 consecutive calls) while the background loop marks that provider error. Before this change the same call blocks ≥10s.
3. **P2 proof**: black-hole listener test — telegram and email sends against it return within configured timeout + 1s, error wraps context.DeadlineExceeded; no goroutine growth after 100 timed-out sends.
4. **P5 proof**: cleanup test passes; startup log shows retention config; k8s env unchanged in meaning.
5. Config compatibility: all existing example configs load without edits; provider test button still works end-to-end against a stub.
6. `go.mod` contains neither old library; docs/DEPENDENCY_AUDIT.md updated with final go.sum scan (0 known advisories or findings itemized).
7. Response JSON of /providers, /providers/:id, /notifications/history unchanged except the additive `status_checked_at` field.
8. Full gate (orchestrator): entire `go test ./...` + frontend `pnpm build && pnpm vitest run` + docker build succeed.

## Out of scope (do NOT touch)

- Worker pool / durable queue / pending-before-201 (backlog B-04, separate spec)
- SQLite reader pool, SELECT projection, cursor-pagination fix, SortOrder whitelist (backlog P4/B-03-adjacent, separate spec)
- API-key auth (parked on branch spec/api-key-auth, separate spec)
- Any frontend redesign, WebSocket, new providers, templates
- Schema migrations (none needed)
- Version tagging / releases / pushes (orchestrator + owner)

## Rules for the implementing agent

- TDD per CLAUDE.md: red-green-refactor, table-driven tests, t.Run/t.Helper.
- Verify library API shapes against the PINNED module source in the module cache, never from memory (gotgbot rc API differs from v1 blog posts).
- If ambiguous: choose the option preserving existing external behaviour, log the choice to DECISIONS.md at repo root.
- Commit per slice with conventional messages (`perf(providers): ...`, `fix(providers): ...`, `feat(storage): ...`, `chore: ...`).
- Targeted tests only (`go test ./internal/providers/... ./internal/api/... -race` etc.). NO full suite, NO docker/release builds. End with a report: changes per slice + which targeted tests passed.
