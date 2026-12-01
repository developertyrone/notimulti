# Domain Docs

How the engineering skills should consume this repo's domain documentation when exploring the codebase.

## Before exploring, read these

- **`GLOSSARY.md`** at the repo root
- **`docs/adr/`**: read ADRs that touch the area you're about to work in.

If any of these files don't exist, **proceed silently**. Don't flag their absence; don't suggest creating them upfront. The `/domain-modeling` skill (reached via `/grill-with-docs` and `/improve-codebase-architecture`) creates them lazily when terms or decisions actually get resolved.

## File structure

Single-context repo:

```
/
├── GLOSSARY.md
├── docs/adr/
│   ├── 0001-....md
│   └── 0002-....md
├── backend/          ← Go server (Gin)
├── frontend/         ← Vue 3 UI
└── specs/            ← spec-kit feature specs (001, 002, ...)
```

## Existing spec convention

Feature specs from the spec-kit era live in `specs/<NNN>-<feature>/` (spec.md, plan.md, tasks.md, contracts/). New planning-stage feature briefs go to `docs/tickets/FEATURE_<NAME>.md`; implementation tickets go to `.scratch/<feature-slug>/issues/` per `issue-tracker.md`. Do not rewrite the historical specs/ directories.