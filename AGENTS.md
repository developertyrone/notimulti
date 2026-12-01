# notimulti — Agent Rules

> Generated from the owner's profile rules + repo conventions (Dec 2026 setup).
> Claude Code auto-loads this file. AGENTS.md at the repo root is identical — edit both together.

## Code Standards (backend — Go)

- gofmt + go vet clean on every commit; idiomatic Go over clever Go
- Explicit error handling — always check err, wrap with fmt.Errorf("...: %w", err)
- Interfaces small and consumer-defined; accept interfaces, return structs
- Context propagation for all I/O; no global state; channel ownership clear
- Clean Code, DRY, KISS — keep things as simple as possible (owner's standing directive for this repo)

## Code Standards (frontend — Vue 3 + Vite + Tailwind)

- Minimal number of libraries (owner's directive); Vue 3 composition API, vue-router only
- Tailwind utility classes; no extra UI frameworks without explicit approval
- TypeScript where already used; match existing file conventions

## Testing

- Backend: stdlib testing; table-driven tests, t.Run subtests, t.Helper() in helpers; httptest for handlers
- Frontend: vitest + @vue/test-utils (jsdom)
- Write tests before implementation (RED-GREEN-REFACTOR)
- Edge cases: empty states, error paths, concurrent access (config hot-reload races)

## Execution Limits (standing rule — overrides any skill review loop)

- Implement + commit per logical unit; run ONLY targeted tests for the files you changed
  (e.g. `go test ./internal/<pkg>/...`, `pnpm vitest run <file>`)
- Do NOT run the full test suite, do NOT run release/docker builds inside a delegation
- The orchestrator runs the full gate (all tests + build + artifact check) after you exit
- End your run with a report: what changed + which targeted tests passed

## Documentation

- README.md — overview; QUICKSTART.md — run/test/debug; CHANGELOG.md — roadmap + release notes
- specs/ — spec-kit feature specs (001-notification-server, 002-enhanced-deployment); keep the convention for new features
- GLOSSARY.md + docs/adr/ — domain terms and decisions (created lazily by /domain-modeling)

## Tech Stack

- Backend: Go 1.23 (toolchain 1.24.x), Gin, fsnotify config hot-reload, SQLite (mattn/go-sqlite3), gomail, telegram-bot-api v5
- Frontend: Vue 3.5, Vite 7, Tailwind 3, vitest 2 — embedded into the Go binary's Docker image
- Deploy: single Docker image; k8s manifests in deploy/k8s/; GitHub Actions → DockerHub

## Project Rules

- Provider configs are JSON files in backend/configs/ (gitignored — they hold secrets). Never commit real bot tokens / SMTP creds; use .env.example-style placeholders.
- project.md is local orchestrator metadata — gitignored, never commit it.
- Never commit raw tokens anywhere. Secrets live outside the repo.
- UI stays read-only for configuration (spec 001 decision) unless a newer spec changes it.
- Tickets: GitHub Issues on the repo (gh CLI) — `/to-tickets` publishes them, with sub-issues and native blocking edges. Planning specs land in docs/tickets/. See docs/agents/issue-tracker.md. Never file issues into mattpocock/skills.
- Do not git push from a delegated run unless the brief explicitly says so; the orchestrator handles pushes.

## Agent skills

### Issue tracker

GitHub Issues on `developertyrone/notimulti`, driven by the `gh` CLI. Planning-stage feature briefs live as files in `docs/tickets/`; `/to-tickets` publishes implementation tickets as GitHub issues (sub-issues + native blocking edges). See `docs/agents/issue-tracker.md`.

### Triage labels

GitHub labels `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix` (applied with `gh issue edit <n> --add-label`). See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: `GLOSSARY.md` at repo root + `docs/adr/`. See `docs/agents/domain.md`.