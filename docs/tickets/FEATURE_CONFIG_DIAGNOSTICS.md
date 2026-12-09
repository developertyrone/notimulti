# FEATURE_CONFIG_DIAGNOSTICS — one precise report for every configuration problem

> Agent-ready spec. Owner decisions from design Round 28 (strictness, aggregation, check mode, location). Cross-references: `FEATURE_CONFIG_BOOTSTRAP` (#83) owns first-run generation and the near-miss filename rule; this spec owns how problems are *reported* and which of them stop the process. Rationale in `docs/adr/0004-config-validation-strictness.md`; vocabulary in `GLOSSARY.md` §Diagnostics.

## Problem Statement

Configuration failures are reported as fragments, in the wrong place, with the wrong level:

- The provider loader already collects every per-file error, then prints `Warning: 1 config files failed to load` to stderr and discards the structure. The operator sees a count, not a cause.
- A missing or unreadable key file logs one warn (`API key file not found`) and one error (`No API keys configured`), while the server continues and answers `503` — healthy container, unusable service.
- Errors are found one at a time. Fix the typo in `api_keys.json` and discover, on the next start, that `telegram.json` has an invalid chat id, then on the next that `rate_limits.json` names a key that does not exist.
- Nothing states the *consequence*. "validation failed: id: ID is required" does not say that the server will not start, or that a provider was skipped, or that notifications to that provider will now 404.

Field evidence: a real deployment spent hours on a single underscore (`api_keys.json`), diagnosed through three unrelated-looking messages, none of which named the actual mistake.

## Solution

One aggregated configuration report, printed once at startup and available on demand through a read-only check mode. Every problem appears as a line with its file, the exact field, what was expected versus found, and what it costs — then a verdict: start, start degraded, or refuse. The process refuses to start only for problems that make serving unsafe or dishonest; an invalid provider file is reported and skipped while the rest of the server works.

## User Stories

1. As the operator, I want every configuration problem listed in one pass, so that I fix them all before restarting instead of discovering them one at a time.
2. As the operator, I want each problem to name the file, so that I know where to look.
3. As the operator, I want each problem to name the field, so that I know which value is wrong, not just which file.
4. As the operator, I want the received and expected values, so that a typo is obvious at a glance.
5. As the operator, I want the consequence of each problem, so that I know whether the server will start, whether a provider is skipped, or whether a channel will silently fail.
6. As the operator, I want a single verdict line, so that I do not have to infer the outcome from the log.
7. As the operator, I want the server to refuse to start when the key file is missing or invalid, so that a container that cannot authenticate anything is not left running and "healthy".
8. As the operator, I want the server to refuse to start when `rate_limits.json` is present but invalid, so that my intended ceilings are not silently replaced by defaults.
9. As the operator, I want an invalid provider file reported and skipped, so one bad provider does not take down the channels that work.
10. As the operator, I want duplicate provider ids to stop startup, so that delivery routing is never ambiguous.
11. As the operator, I want warnings (an unusable override naming an unknown id, for example) listed but non-fatal, so noise does not mask errors.
12. As the operator, I want a count summary per area (keys, limits, providers), so that I can see the shape of the configuration at a glance.
13. As the operator, I want to run the same report without starting the server, so that I can validate a configuration before deploying it.
14. As the operator, I want that check mode to be strictly read-only, so that validating never creates, repairs or migrates anything.
15. As the operator, I want a machine-readable form of the report, so that a deploy script or CI job can gate on it.
16. As the operator, I want stable exit codes — clean, fatal, degraded — so that scripting does not require parsing prose.
17. As the operator, I want the near-miss key filename diagnosis to appear in this same report, so that one typo produces one clear statement instead of three scattered messages.
18. As the operator, I want the report to appear even when startup succeeds with warnings, so that "it worked, but not how you configured it" is visible.
19. As a newcomer, I want the very first run to either work or tell me plainly what is wrong with the configuration I supplied, so that I am not debugging a `503`.
20. As a maintainer, I want the classification (fatal vs non-fatal) in one place, so that "will this stop the server?" is answerable without reading the whole startup path.
21. As a maintainer, I want the report built from structured problems rather than formatted strings, so that the human and JSON forms cannot drift.
22. As a maintainer, I want the check mode to share the startup validation path, so the two can never disagree about what is valid.
23. As a maintainer, I want tests over a table of directory states, so adding a new check forces a decision about its severity.
24. As the operator, I want one naming style across every file in the directory, so that a filename I half-remember is the filename that works.
25. As the operator with an existing deployment, I want the old `rate_limits.json` name to keep working, so a naming cleanup does not silently reset my limits to defaults.
26. As the operator, I want a warning that names the canonical file when I use the legacy one, so the correction is discoverable without reading release notes.
27. As a maintainer, I want documentation and samples to only ever show the canonical name, so I am not teaching the deprecated one.

## Implementation Decisions

### The problem record

A single struct is the unit everywhere: `severity` (`fatal` | `error` | `warn`), `area` (`keys` | `limits` | `providers` | `files`), `file`, `field` (JSON path when known), `message` (what is wrong, with received vs expected), `effect` (what it costs: "server refuses to start", "provider skipped — sends will 404", "override ignored").

Human and JSON output both render from that list; neither formats from raw strings.

### Classification (the only place severity is decided)

Fatal — the process exits non-zero:
- `api-keys.json` missing **and** bootstrap disabled (see #83: with bootstrap enabled it is created instead, and the report says so).
- `api-keys.json` present but unparseable or failing validation.
- Zero enabled keys while auth is not disabled (the server would refuse every gated request: a running-but-useless process is worse than a clear failure).
- Near-miss key filename (Round 27, folded in here).
- `rate_limits.json` present but unparseable or out of range.
- Duplicate provider ids across files.

Error, non-fatal (server starts, provider skipped):
- A provider file that fails parse or validation. The report names the file, the field, received vs expected, and states that notifications targeting that id will fail.

Warn, non-fatal:
- `rate_limits.json` absent (defaults in effect) — informational, not a problem line.
- Overrides naming an unknown key or provider id (already logged today).
- A key entry skipped for being disabled or empty.

`AUTH_DISABLED` deliberately suppresses the "zero enabled keys" fatal, since that mode is defined to serve without keys; the report still lists it at warn with the loud warning already present.

### Startup behaviour

1. Resolve the config directory (create if bootstrap is enabled and it is missing — #83).
2. Near-miss filename check (fatal if matched).
3. Bootstrap missing essentials (only when enabled; recorded in the report as `created`, not as a problem).
4. Validate everything: keys, limits, providers — collecting **all** problems, never stopping at the first.
5. Print the report (human by default; JSON when requested).
6. Refuse (exit non-zero) if any fatal problem exists; otherwise start. Non-fatal problems are repeated once at startup as a compact summary so they are not lost in scrollback.

Runtime hot reload keeps today's behaviour: log the problem, keep the last good configuration, never exit. The report is a startup and check-mode artefact.

### Report shape

Human form — sections per area, problems grouped by severity, verdict last:

```
notimulti configuration
  dir        /app/configs
  keys       ok        3 enabled (1 admin)
  limits     ok        defaults (rate_limits.json absent)
  providers  warn      2 loaded, 1 skipped

problems
  [fatal] keys: api-keys.json — unexpected end of JSON input (line 4)
          effect: server refuses to start
  [error] providers: telegram-main.json — config.default_chat_id: expected integer, got "abc"
          effect: provider skipped; sends to telegram-main will fail with 404
  [warn]  limits: rate_limits.json — api.keys."ghost" names no configured key; override ignored

verdict: refuse (1 fatal, 1 error, 1 warning)
```

Wording may change; the presence of file, field, received/expected, effect and verdict may not.

### File naming: canonical hyphenated names (Round 29)

The directory currently mixes conventions: `api-keys.json` (hyphen) and provider files derived from ids (hyphens only, `^[a-z0-9][a-z0-9-]{1,62}$`), beside `rate_limits.json` (underscore). The owner's decision is **all hyphens**, without breaking deployed configurations.

- Canonical name becomes **`rate-limits.json`**.
- **`rate_limits.json` remains accepted as a legacy alias**, read exactly as before. Using it produces a `[warn]` problem: `legacy filename; rename to rate-limits.json` — never fatal, because the file is valid and the operator did nothing wrong at the time they created it.
- If **both** files exist, `rate-limits.json` wins and the legacy file is reported as ignored at warn level. This is deterministic and testable; silently merging two limit files is not.
- No underscore alias is introduced for the key file: `api_keys.json` remains the fatal near-miss from Round 27. An alias there would defeat the point of the check, since the failure mode was a typo the operator did not know they had made.
- The implementing ticket updates `backend/configs/README.md`, `backend/configs/examples/rate_limits.json` → `rate-limits.json`, `QUICKSTART.md` and `docs/runbook-pvc-recovery.md` in the same change, so documentation never describes a canonical name the code does not accept.
- **Scope of "consistent naming"**: filenames only. Environment variables stay `SCREAMING_SNAKE` (a different layer with its own convention) and JSON field names inside config files stay `snake_case` (renaming those is a data migration, not tidying).

### Check mode

- `server --check-config` runs steps 1–5 read-only and exits: **0** clean, **1** fatal problems, **2** non-fatal problems only.
- It must not: write any file (bootstrap is skipped entirely, including directory creation), open the database, bind a port, start the watcher, or send anything.
- `--check-config --json` emits the same report as JSON: `{"config_dir", "verdict": "ok|degraded|refuse", "counts": {"fatal","error","warn"}, "areas": {…}, "problems": [{severity, area, file, field, message, effect}]}`.
- `--json` on a normal start prints the JSON report to stdout once, then serves; it does not repeat on reload.

### Validation message quality

Where existing validators produce a message, the report does not rewrite it — it adds file and effect around it. Where a validator can cheaply distinguish "missing" from "wrong type" from "out of range", it should, because "expected integer, got string" is actionable and "validation failed" is not. The provider loader's per-file error list becomes the provider area's problem list instead of being discarded.

## Testing Decisions

Tests assert the rendered report (human and JSON) and the process outcome — exit code and whether the port binds. No assertions on internal collection order.

- **Primary seam — process-level, driving the real binary with a temp `CONFIG_DIR`.** Table of directory states, each asserting exit code, the problems present (severity + file + field), and the verdict:
  - clean directory with valid keys + one provider → exit 0, verdict ok, port serves;
  - invalid provider only → starts (exit 0), verdict degraded, provider listed as skipped;
  - invalid keys → exit non-zero, no port bound;
  - invalid limits → exit non-zero;
  - duplicate provider ids → exit non-zero;
  - `api_keys.json` near-miss → exit non-zero, message names both paths;
  - three problems at once → all three reported (proves aggregation, not first-error);
  - **legacy limits filename (Round 29):** `rate_limits.json` (underscore) loads its limits normally and produces exactly one `[warn]` naming `rate-limits.json`; the applied ceilings equal the file's, proving the alias is read and not ignored;
  - both limits filenames present → `rate-limits.json` wins, the legacy file is reported as ignored, and the applied ceilings come from the canonical file;
  - canonical `api-keys.json` plus a stray `api_keys.json` → startup proceeds (no fatal), the stray is reported at warn as unused.
- **Check mode:** same table with `--check-config`, asserting exit codes 0/1/2, that no file was created or modified (directory hash before/after), and that no port was bound.
- **JSON form:** asserts the fields exist and the verdict matches the human form for the same directory — the two must not disagree.
- **Prior art:** the temp-dir startup harnesses in `tests/integration/` (`provider_update_test.go`, `auth_watcher_test.go`) and `cmd/server` tests; the loader's existing per-file error collection.

## Out of Scope

- Validating provider *connectivity* at startup (the status cache already probes in the background; the report is about configuration, not reachability).
- Auto-repair of any problem (Round 26 Q4 stands: never touch an existing file).
- Live reload reporting in the check report (reload keeps its current log-only behaviour).
- A web UI for the report; the UI already shows provider errors per provider.
- Localisation of messages.

## Further Notes

- **This spec supersedes the loose ends in #83.** The bootstrap spec still owns *what gets created*; this one owns *what is reported* and *what stops the process*. The near-miss rule (#83, Round 27) is implemented through this report, so the two must be built together or the near-miss ends up with two different messages.
- **The "running but useless" case is the real target.** A container that answers `/health` and refuses every API call is worse than a crash: orchestrators keep it alive, dashboards show green, and the operator looks in the wrong place. Refusing to start on a missing/invalid key file is the honest behaviour.
- **Severity is a product decision, not an implementation detail.** If a future change wants to make provider errors fatal, it belongs in the classification table above, reviewed as such — not quietly in a handler.
