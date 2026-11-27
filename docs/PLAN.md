# flagferry — build plan

> Diff and promote Flagsmith feature flags between environments, including
> segment overrides and multivariate weights. Built for self-hosted Flagsmith.

## 1. Problem

A flag in Flagsmith is configured **per environment** (Development, Staging,
Production…). Once a flag has segment overrides and A/B weights, moving that
exact configuration to the next environment means re-creating it by hand.

- [Flagsmith#542](https://github.com/Flagsmith/flagsmith/issues/542) — "Compare
  environments: Apply feature(s) from 1 environment to another" (open since 2021).
- [Flagsmith#7072](https://github.com/Flagsmith/flagsmith/issues/7072) — export /
  import a single flag across environments; users "seriously struggling".
- [Flagsmith#1472](https://github.com/Flagsmith/flagsmith/issues/1472) — sync
  segment overrides across environments.

What exists today (verified in source, Flagsmith 2.295.2 / flagsmith-cli 2.0.0):

| Capability | Status |
|---|---|
| Dashboard "Compare environments" | read-only, cannot apply |
| `flagsmith environment clone` | copies a *whole* environment into a *new* one |
| Feature export / import | skips segment overrides (`feature_segment__isnull=True`) |
| Release Pipelines | models only in OSS; logic is Enterprise |

## 2. Key technical finding

Flagsmith ≥ 2.263 ships an experimental flag endpoint:

```
GET  /api/__future__/environments/{env_key}/features/{feature_id}/
PUT  /api/__future__/environments/{env_key}/features/{feature_id}/
```

Shape (both directions):

```json
{
  "environment_default": {"enabled": true, "value": {"type": "string", "value": "x"}, "variants": [{"id": 1, "weight": 50}]},
  "segment_overrides": [{"segment": {"id": 7}, "priority": 0, "enabled": true, "value": null, "variants": []}]
}
```

`PUT` = replace: overrides not listed are deleted, all inside one DB
transaction, and it handles v1 *and* v2 feature versioning. So a promote is:
**read source → one atomic write to target → read back to verify**.

Segments and multivariate options are project-scoped, so IDs are identical across
environments of the same project. For files (export/import) we use **names**
(feature name, segment name, variant key) and resolve them against the target
project, which also makes cross-project import possible.

## 3. Architecture

```
cmd/            cobra CLI: diff, promote, export, import, ui (default)
internal/
  flagsmith/    HTTP client for the Admin API (Api-Key auth, pagination)
  model/        normalized, ID-independent flag model + comparison helpers
  workspace/    loads project → environments → features → segments → flags
  diff/         compares two flags, produces human-readable changes
  promote/      builds the PUT body for a target env, applies, verifies
  manifest/     YAML export/import format
  tui/          Bubble Tea app: env×flag grid, detail view, promote modal
demo/           docker-compose (self-hosted Flagsmith) + seed script
```

Design rules:
- Everything the TUI does is also available as a plain CLI command (scriptable, CI).
- Writes always show a preview and require confirmation (`--yes` for CI).
- Every write is verified by reading the target back and re-diffing.
- Exit codes: `0` in sync, `1` drift found (`--fail-on-drift`), `2` error.
- Env vars compatible with the official CLI: `FLAGSMITH_API_URL`, `FLAGSMITH_API_KEY`.

## 4. Scope

Must have
1. `diff` — grid of flags × environments, drift markers; per-flag detail.
2. `promote` — one or many flags, preview → confirm → apply → verify.
3. TUI — the same, interactively.
4. `demo/` — `docker compose up` gives self-hosted Flagsmith with seeded drift.

Should have
5. `export` / `import` YAML (Git-friendly, cross-project by name).
6. `--fail-on-drift` + GitHub Action example for CI.

Out of scope
- Identity overrides (user-specific, should not be promoted).
- Environments with change requests enabled (API refuses; we report it clearly).
- Creating missing segments/features in a target project on import.

## 5. Milestones / commits

1. scaffold + plan
2. demo stack + seed data
3. API client
4. model + workspace loader
5. diff engine (+ tests) → `diff` command
6. promote engine (+ tests) → `promote` command
7. manifest export/import (+ tests)
8. TUI grid → detail → promote flow
9. README, demo script, CI, e2e script

## 6. Risks

| Risk | Mitigation |
|---|---|
| `__future__` API is experimental | pin demo image; clear error on 404 explaining min version |
| Change requests enabled on target | detect error, tell user to use a change request |
| Segment name collisions on import | refuse with a clear error listing the ambiguous names |
| Time | CLI first; TUI is a layer over the same engine |
