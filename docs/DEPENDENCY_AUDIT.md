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

## 2026-12-03 — implementation close-out (final go.sum scan, ticket #23)

Scanner: OSV.dev `POST /v1/query` (package name + selected version, ecosystem Go), run over the final build list from `go list -m all` (61 modules) after `go mod tidy`. Raw responses archived in the session scratch (`osv-final-results.json`).

### New dependency re-check

| Package | Pinned version | OSV findings |
|---|---|---|
| github.com/PaulSonOfLars/gotgbot/v2 | v2.0.0-rc.37 | **0** |

`github.com/go-telegram-bot-api/telegram-bot-api/v5` is no longer in `go.mod` or `go.sum`.

### Full build-list findings (itemized)

The full-graph scan surfaces 65 advisory IDs in 8 pre-existing transitive modules. "In server build" = module provides at least one package reached by `go list -deps ./cmd/server`; the others are module-graph/test-only entries and are not compiled into the server binary.

| Module | Version | Advisories | In server build |
|---|---|---|---|
| `golang.org/x/crypto` | `v0.40.0` | 34 | yes |
| `golang.org/x/net` | `v0.42.0` | 18 | yes |
| `github.com/quic-go/quic-go` | `v0.54.0` | 6 | yes |
| `golang.org/x/mod` | `v0.25.0` | 2 | no |
| `golang.org/x/text` | `v0.27.0` | 2 | yes |
| `github.com/yuin/goldmark` | `v1.4.13` | 1 | no |
| `golang.org/x/sys` | `v0.35.0` | 1 | yes |
| `rsc.io/pdf` | `v0.1.1` | 1 | no |

Advisory IDs:

- `golang.org/x/crypto`: GHSA-45gg-vh54-h5m9, GHSA-5cgq-3rg8-m6cv, GHSA-78mq-xcr3-xm33, GHSA-89gr-r52h-f8rx, GHSA-9m57-25v3-79x9, GHSA-f5wc-c3c7-36mc, GHSA-f6x5-jh6r-wrfv, GHSA-j5w8-q4qc-rx2x, GHSA-jppx-rxg9-jmrx, GHSA-q4h4-gmj2-qvw2, GHSA-qpw4-5x99-6vjp, GHSA-rm3j-f69w-wqmq, GHSA-vgwf-h737-ff37, GHSA-w879-237q-wc7r, GHSA-x527-x647-q7gg, GO-2025-4116, GO-2025-4134, GO-2025-4135, GO-2026-5005, GO-2026-5006, GO-2026-5013, GO-2026-5014, GO-2026-5015, GO-2026-5016, GO-2026-5017, GO-2026-5018, GO-2026-5019, GO-2026-5020, GO-2026-5021, GO-2026-5033, GO-2026-5932, GO-2026-6303, GO-2026-6354, GO-2026-6355
- `golang.org/x/net`: GHSA-5cv4-jp36-h3mw, GO-2026-4440, GO-2026-4441, GO-2026-4918, GO-2026-5025, GO-2026-5026, GO-2026-5027, GO-2026-5028, GO-2026-5029, GO-2026-5030, GO-2026-5942, GO-2026-6603, GO-2026-6610, GO-2026-6611, GO-2026-6612, GO-2026-6617, GO-2026-6860, GO-2026-6866
- `github.com/quic-go/quic-go`: GHSA-47m2-4cr7-mhcw, GHSA-g754-hx8w-x2g6, GHSA-vvgj-x9jq-8cj9, GO-2025-4017, GO-2025-4233, GO-2026-5676
- `golang.org/x/mod`: GO-2026-6179, GO-2026-6180
- `golang.org/x/text`: GO-2026-5970, GO-2026-6629
- `github.com/yuin/goldmark`: GO-2026-5320
- `golang.org/x/sys`: GO-2026-5024
- `rsc.io/pdf`: GO-2026-5781

### Verdict

The dependency added by ticket #23 (`gotgbot/v2` rc.37) scans clean, and the removed library is gone. The repository-wide scan is **not** clean: 65 advisory IDs exist in pre-existing transitive modules (5 of the affected modules are compiled into the server). These versions predate this change; remediation requires a coordinated dependency upgrade (gin/quic-go/x-* family) and is out of scope for the Telegram provider swap. Track it as a separate dependency-upgrade ticket; do not merge this scan as a clean bill of health.

## 2026-12-03 — implementation close-out (final go.sum scan, ticket #24)

Scanner: OSV.dev `POST /v1/query` (package name + selected version, ecosystem Go), run over the final build list from `go list -m all` (61 modules including the main module; 60 dependencies) after `go mod tidy`. Raw responses archived in session scratch (`osv-final-results.json`; the ticket #23 snapshot is kept alongside as `osv-final-results-ticket23.json`).

### New dependency re-check

| Package | Pinned version | OSV findings |
|---|---|---|
| github.com/wneessen/go-mail | v0.8.2 | **0** |

`gopkg.in/gomail.v2` is no longer in `go.mod` or `go.sum`.

### Module graph change caused by the pin

go-mail v0.8.2 declares `go 1.26.10` in its own `go.mod`, so `go get`/`go mod tidy` raised this module's `go` directive from `1.24` to `1.26.10` and dropped the now-redundant `toolchain go1.24.10` line. Builders therefore need a Go toolchain of at least 1.26.10. The Docker backend builder moves from `golang:1.23-alpine` to `golang:1.26-alpine`: official Go images set `GOTOOLCHAIN=local` (docker-library/golang `Dockerfile-linux.template`), so they cannot auto-download the newer toolchain. This bump also upgraded the `golang.org/x/*` family: `x/crypto` 0.40.0→0.58.0, `x/net` 0.42.0→0.60.0, `x/mod` 0.25.0→0.41.0, `x/sync` 0.16.0→0.24.0, `x/sys` 0.35.0→0.49.0, `x/text` 0.27.0→0.43.0, `x/tools` 0.34.0→0.51.0.

### Delta vs the ticket #23 scan

The full graph now surfaces **11 advisory IDs in 5 modules**, down from 65 IDs in 8 modules: the `x/*` upgrades cleared 54 unique advisory IDs. Three advisory IDs persist at their new versions (`GO-2026-5932` in `x/crypto`, `GO-2026-6860` and `GO-2026-6866` in `x/net`); no advisory ID appears that was absent from the prior scan. `x/mod`, `x/text` and `x/sys` are now clean.

| Module | Version | Advisories | In server build |
|---|---|---|---|
| `golang.org/x/crypto` | `v0.58.0` | 1 — GO-2026-5932 | yes |
| `golang.org/x/net` | `v0.60.0` | 2 — GO-2026-6860, GO-2026-6866 | yes |
| `github.com/quic-go/quic-go` | `v0.54.0` | 6 — GHSA-47m2-4cr7-mhcw, GHSA-g754-hx8w-x2g6, GHSA-vvgj-x9jq-8cj9, GO-2025-4017, GO-2025-4233, GO-2026-5676 | yes |
| `github.com/yuin/goldmark` | `v1.4.13` | 1 — GO-2026-5320 | no |
| `rsc.io/pdf` | `v0.1.1` | 1 — GO-2026-5781 | no |

### Verdict

The dependency added by ticket #24 (`go-mail` v0.8.2) scans clean, and the removed library is gone. The remaining 11 advisory IDs are the pre-existing transitives recorded above and in the ticket #23 close-out (quic-go and the two non-build modules are untouched by this swap; the x/crypto and x/net IDs persist at the upgraded versions). The repository-wide scan is still **not** clean; remediation remains a separate dependency-upgrade ticket, and this scan is not a clean bill of health.

## 2026-12-03 — security bump (owner directive: fix vulnerabilities first)

Bumped to latest OSV-clean releases on `feat/perf-tuning`:

| Module | From | To | Advisories cleared |
|---|---|---|---|
| golang.org/x/crypto | v0.58.0 | v0.59.0 | GO-2026-5932 |
| golang.org/x/net | v0.60.0 | v0.63.0 | GO-2026-6860, GO-2026-6866 |
| github.com/quic-go/quic-go | v0.54.0 | v0.66.0 | GHSA-47m2-4cr7-mhcw, GHSA-g754-hx8w-x2g6, GHSA-vvgj-x9jq-8cj9, GO-2025-4017, GO-2025-4233, GO-2026-5676 |
| github.com/yuin/goldmark | v1.4.13 | v1.8.7 | GO-2026-5320 |

Side-effect upgrades from `go mod tidy`: x/mod v0.42.0, x/sync v0.25.0, x/sys v0.50.0, x/text v0.44.0, x/tools v0.52.0 (all scan clean).

### Post-bump full-graph scan (54 modules, OSV.dev)

**1 finding remains: `rsc.io/pdf v0.1.1` — GO-2026-5781** (uncatchable stack-overflow DoS).
- No fixed version exists (advisory range: introduced 0, no fixed event; v0.1.1 is the only release).
- `go mod why rsc.io/pdf`: **main module does not need the package** — module-graph-only entry (pulled via golang.org/x/arch), never compiled into the server binary or any test we run.
- Disposition: **accepted residual risk, not exploitable in this build.** Re-check when x/arch drops the dependency or rsc.io/pdf ships a fix. Do not treat as a merge blocker.

### Verdict

All server-build modules scan clean. Security gate: PASS with the documented non-build residual above.
