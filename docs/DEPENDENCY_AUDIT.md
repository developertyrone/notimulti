# Dependency Audit — notimulti

Standing rule: every pinned dependency gets an advisory scan (OSV.dev) before use. This file records the scans; re-run when versions change.

## 2026-12-03 — performance & resilience pass planning

Scanner: OSV.dev `/v1/query` (package name + pinned version, ecosystem Go). Script: orchestrator scratch (`osv_scan.py`); raw results archived in session.

### New dependencies (to be added by FEATURE_PERF_TUNING)

| Package | Pinned version | OSV findings | Notes |
|---|---|---|---|
| github.com/PaulSonOfLars/gotgbot/v2 | v2.0.0-rc.37 | **0** | v2 line ships only rc tags (latest rc.37); context-aware API (`SendMessageWithContext`, `RequestOpts.Timeout`), injectable `http.Client`. Replaces go-telegram-bot-api/v5 (last push 2024-08-14). **Risk flag: pre-1.0-style rc versioning — pin the exact rc tag; upgrades are deliberate, reviewed diffs.** |
| github.com/wneessen/go-mail | v0.8.2 | **0** | Active (pushed 2026-12-02). `DialAndSendWithContext` honors ctx through dial/TLS/AUTH/send. Replaces gopkg.in/gomail.v2 (stale since 2016/2023, no ctx support). TLS mapping decided: `use_tls=true` → TLSMandatory; `false` → opportunistic (preserves gomail's effective behaviour). |

### Existing dependencies (kept)

| Package | Version | OSV findings |
|---|---|---|
| github.com/gin-gonic/gin | v1.11.0 | 0 |
| github.com/fsnotify/fsnotify | v1.9.0 | 0 |
| github.com/mattn/go-sqlite3 | v1.14.32 | 0 |
| github.com/google/uuid | v1.6.0 | 0 |
| github.com/joho/godotenv | v1.5.1 | 0 |

### Removed by this feature (record)

| Package | Version | OSV findings | Reason |
|---|---|---|---|
| github.com/go-telegram-bot-api/telegram-bot-api/v5 | v5.5.1 | 0 | Unmaintained (2024-08); no ctx support; `http.Client{}` without timeout |
| gopkg.in/gomail.v2 | v2.0.0-20160411212932 | 0 | Abandoned; dial-only timeout, hung-server sends block forever |

### Transitive deps

gotgbot/v2 and go-mail are stdlib-only at their core (no third-party runtime requirements in their go.mod at the pinned versions); the implementing agent MUST re-run this scan against the final `go.sum` after `go mod tidy` and append results here before merge. Frontend deps unchanged by this feature (see pnpm-lock.yaml).

### Verdict

No known advisories on any pinned version. Supply-chain gate: PASS for planning; re-scan required at implementation close-out.
