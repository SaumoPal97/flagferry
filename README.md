<p align="center"><img src="docs/logo.svg" width="96" alt="flagferry logo"></p>

# flagferry

[![Build and Test](https://github.com/SaumoPal97/flagferry/actions/workflows/pull-request.yml/badge.svg)](https://github.com/SaumoPal97/flagferry/actions/workflows/pull-request.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Diff and promote Flagsmith feature flags between environments, segment overrides and A/B weights included.**

▶ **[Watch the 3-minute demo](https://youtu.be/ZIUPXuIVXWY)**

You configure a flag carefully in Development: on for beta testers, a different
value for users in India, a 34/33/33 A/B split. Now you need the *same*
configuration in Staging, then Production. In Flagsmith today that means
re-creating every override by hand, in every environment, and hoping you didn't
miss one.

flagferry is a terminal dashboard for your flags across every environment. It
shows you exactly where your environments disagree, copies a flag's full
configuration from one environment to another, and lets you turn a flag on or
off or change its value in any environment. Every change gets a preview, an
atomic write, verification and one-command undo. It's built for
**self-hosted Flagsmith** and works with Flagsmith Cloud too.

```
   FLAG                     DEVELOPMENT (source)     STAGING               PRODUCTION
⚠  checkout_button_color    ON "green"               ON "green"            ON "blue"  ≠1
✓  dark_mode                ON                       ON                    ON
⚠  holiday_sale_banner      OFF                      OFF                   ON "Flat 50% off tod… +1 seg  ≠3
⚠  new_checkout             ON "v2" +3 seg           ON "v2" +1 seg  ≠2    OFF "v1"  ≠5
⚠  pricing_page_experiment  ON "control" A/B +1 seg  ON "control" A/B  ≠3  OFF "control" A/B  ≠4
⚠  recommendations_v2       ON +1 seg                ON +1 seg             OFF  ≠2

⚠ 6 of 9 flags differ from Development.
```

```
$ flagferry promote new_checkout --from Development --to Production

● new_checkout  Development → Production, 5 changes
    ~ default · enabled       off → on
    ~ default · value         "v1" → "v2"
    + segment internal_staff  add  on "v2-debug"
    + segment beta_testers    add  on "v2"
    + segment india           add  on "v2-upi-first"

Apply 1 flag to Production? [y/N] y
Backup of the previous state: ~/.flagferry/backups/20261128-101500-demo-shop-production.yaml
✓ new_checkout  updated in Production and verified
Undo with: flagferry import ~/.flagferry/backups/20261128-101500-demo-shop-production.yaml --env "Production"
```

## Why this exists

Moving a flag's configuration between environments is one of the longest-standing
requests in Flagsmith's tracker:

- [Flagsmith#542](https://github.com/Flagsmith/flagsmith/issues/542): *Compare environments: apply feature(s) from one environment to another* (open since 2021; [#541](https://github.com/Flagsmith/flagsmith/issues/541), *Copy feature from 1 environment to another*, asked the same the same day)
- [Flagsmith#7072](https://github.com/Flagsmith/flagsmith/issues/7072): *Export/import single feature configurations for cross-environment migration* ("our developers are seriously struggling")
- [Flagsmith#1472](https://github.com/Flagsmith/flagsmith/issues/1472): *Sync segment overrides across all environments*

Flagsmith's own answer, Release Pipelines, is a closed beta whose epics
([#5486](https://github.com/Flagsmith/flagsmith/issues/5486),
[#5757](https://github.com/Flagsmith/flagsmith/issues/5757)) were closed as not
planned in November 2026.

Comparing A/B tests is subtle too. Until mid-2026 Flagsmith's own compare view
didn't notice when two environments split a flag's variants differently
([Flagsmith#7619](https://github.com/Flagsmith/flagsmith/issues/7619), fixed in
[#7635](https://github.com/Flagsmith/flagsmith/pull/7635); see also
[#543](https://github.com/Flagsmith/flagsmith/issues/543)). flagferry compares
variant weights, segment overrides and their order.

What exists today (checked against Flagsmith 2.295 and flagsmith-cli 2.0):

| | Compare | Apply to an existing env | Segment overrides |
|---|---|---|---|
| Dashboard "Compare environments" | ✓ | ✗ | view only |
| `flagsmith environment clone` | ✗ | ✗ (creates a *new* env) | ✓ |
| Feature export / import | ✗ | ✓ | ✗ (skipped) |
| Release Pipelines (closed beta) | n/a | on/off only: stages turn a flag on or off per environment | ✗ (values, weights and overrides aren't copied) |
| **flagferry** | ✓ | ✓ | ✓ |

## Quick start: try it in 2 minutes

Needs Docker and Go 1.27+.

```sh
git clone https://github.com/SaumoPal97/flagferry && cd flagferry

# 1. Self-hosted Flagsmith + a "Demo Shop" project whose environments have drifted apart
make demo                     # = docker compose -f demo/docker-compose.yml up -d (+ waits for the seed)

# 2. Build and point flagferry at it (the seed wrote an Admin API key for you)
make build
set -a; source demo/out/flagferry.env; set +a

# 3. Look around
./flagferry                   # interactive view
./flagferry diff              # the grid above
./flagferry diff new_checkout # change by change
```

The Flagsmith dashboard is at <http://localhost:8000> (`demo@flagferry.dev` /
`Ferry-Demo-2026!`). Open it next to flagferry to watch promotions land.
`make demo-reset` puts the demo data back into its drifted state (with a fresh
experiment running in Production), and `make demo-down` removes it.

## Use it with your own Flagsmith

Download a binary for Linux, macOS or Windows from the
[latest release](https://github.com/SaumoPal97/flagferry/releases/latest), or build it with Go:

```sh
go install github.com/SaumoPal97/flagferry@latest

export FLAGSMITH_API_URL=https://flagsmith.your-company.com   # default http://localhost:8000
export FLAGSMITH_API_KEY=…   # Organisation settings → API Keys → create an Admin key
flagferry --project "My Project"
```

The variable names are the same ones the official Flagsmith CLI uses. Requires
**Flagsmith 2.263 or newer** (self-hosted or Cloud).

## Commands

| Command | What it does |
|---|---|
| `flagferry` / `flagferry ui` | Interactive dashboard. See every flag in every environment, toggle or edit a flag, compare and promote. |
| `flagferry diff [flag…]` | Grid of every flag in every environment, or a change-by-change list for the named flags. `--from`, `--to`, `--json`, `--only-drift`, `--fail-on-drift` |
| `flagferry promote <flag…> --to <env>` | Copy flags' full configuration. `--from` defaults to the environment created just before `--to`. `--all` promotes every flag that differs. `--dry-run`, `--yes` |
| `flagferry export --env <env> [flag…]` | Save flags to a YAML manifest (`-o file`). |
| `flagferry import <file> --env <env>` | Make an environment match a manifest. Also restores backups. |
| `flagferry check <file> --env <env>` | Exit 1 if the environment drifted from the manifest (for CI). |

Global flags: `--project/-p`, `--envs/-e Development,Staging` (choose and order
columns), `--api-url`, `--api-key`, `--no-color`.

Exit codes: `0` ok · `1` drift found (`--fail-on-drift`, `check`) · `2` error.

### Interactive view

| Key | |
|---|---|
| `↑ ↓` | move between flags |
| `← →` | choose the target environment (highlighted column) |
| `s` | make the target column the source (★). Every cell is compared with it |
| `space` / `a` | mark a flag / mark every flag that differs in the target |
| `p` | promote marked flags (or the current one): preview, then `y` to apply |
| `t` | turn the current flag on or off in the target environment |
| `e` | edit the current flag's value in the target environment (it keeps its type) |
| `f` | show only flags that differ somewhere |
| `r` / `?` / `q` | reload / help / quit |

Toggling and editing write the same way a promotion does: preview, backup,
stale check, atomic write and read-back.

Cells read `= …` when they match the source, a yellow `≠ …` when they don't, and
`⚗ …` when an experiment is running on the flag there. The panel underneath shows
both states and the exact changes the target needs.

## A/B tests and experiments

flagferry works alongside [Flagsmith Experimentation](https://docs.flagsmith.com/experimentation).
Experiments run where the real users are, usually Production. While one runs on a flag,
Flagsmith manages that flag's split there: it sets the default's variant weights to 0
and serves the variants through a hidden rollout segment. A release that copies the
flag from Development or Staging would overwrite that split and spoil the experiment.
Flagsmith is still tightening which edits it blocks during a live experiment
([Flagsmith#8766](https://github.com/Flagsmith/flagsmith/issues/8766),
[#9164](https://github.com/Flagsmith/flagsmith/issues/9164)), so flagferry checks for
itself:

- it marks the flag with `⚗` in that environment, in the grid and the interactive view,
  and names the experiment in `diff` (and in `diff --json`)
- a release holds the flag back: `promote --all` (or `a` then `p` in the interactive
  view) promotes everything else and lists the flag as `⚗ held back`, without failing
- promoting, importing, toggling or editing just that flag there is refused, and so is
  promoting it *from* there, until the experiment ends
- it checks again right before writing, so an experiment started after the preview
  still stops the write
- it leaves the experiment's rollout override out of every diff, and `check` skips the
  flag instead of failing CI

When the experiment ends and Flagsmith rolls the winner out, the winner exists only in
that environment. Staging and Development still have the old split, so the next release
would quietly undo it. `flagferry promote --from Production` brings them up to date.
The demo runs the whole loop:

```sh
make demo                  # Production runs "Annual or monthly plan first" on 4,000 simulated shoppers
./flagferry promote --all --from Development --to Production --dry-run   # ⚗ pricing_page_experiment held back
make demo-experiment-end   # reads Flagsmith's results, ends the experiment, rolls out annual_first
./flagferry promote pricing_page_experiment --from Production --to Staging
```

## How it works

```
┌────────────┐  Admin API (Api-Key)  ┌───────────────────────────────┐
│ flagferry  │ ────────────────────▶ │ Flagsmith (self-hosted)       │
│  diff      │  list projects, envs, │  /api/v1/…  features,         │
│  promote   │  features, segments   │             segments, envs    │
│  ui        │                       │  /api/__future__/environments/│
│  import    │  GET  flag (all of it)│     {env}/features/{id}/      │
│  check     │  PUT  flag (replace)  │  one transaction per flag     │
└────────────┘                       └───────────────────────────────┘
```

1. **Load.** For the chosen project, flagferry lists environments, features,
   segments and each environment's experiments, then reads every flag in every
   environment (in parallel) through
   Flagsmith's flag endpoint `GET /api/__future__/environments/{env}/features/{id}/`,
   which returns the environment default *and* every segment override with its
   priority and A/B weights in one response.
2. **Normalise.** Each flag becomes an ID-free model: segments and variants by
   *name*, overrides in evaluation order. That makes environments, other projects
   and YAML files directly comparable.
3. **Diff.** For each flag: on/off, value (type-aware: `"50"` ≠ `50`), variant
   weights, overrides added or removed, and priority re-ordering.
4. **Promote**, for each flag:
   - **preview** the exact changes and ask (non-interactive runs must pass `--yes`)
   - **back up** the target's current state to `~/.flagferry/backups/*.yaml`
   - **stale check:** re-read the target and refuse if someone changed it, or started
     an experiment on it, since the preview
   - **atomic write:** one `PUT` that replaces the flag (default + overrides) inside a
     single database transaction. Overrides that shouldn't exist are removed. It
     works with both v1 and v2 feature versioning.
   - **verify:** read the flag back and diff it against what was intended
5. **Undo** is just `flagferry import <backup> --env <env>`: backups are manifests.

### How Flagsmith is used

- **Self-hosted Flagsmith** (`demo/docker-compose.yml`, Flagsmith 2.295.2 + Postgres)
  is both the development target and the demo. A seed script uses Flagsmith's own
  APIs to create a user, organisation, project, three environments, four segments,
  nine features (standard, multivariate and typed values), an experiment and an
  Admin API key.
- The **Admin API** (`Api-Key` auth with an organisation key) lists projects,
  environments, features (with multivariate options) and segments.
- The **flag API** (`/api/__future__/…/features/{id}/`) is the core: `GET` to read a
  flag's whole configuration, `PUT` to replace it atomically. flagferry relies on
  its replace semantics, its transaction and its handling of versioned environments.
- **Experimentation** (`EXPERIMENTATION_ENABLED`, with the Flagsmith database as the
  warehouse) runs the demo's A/B test in Staging. The seed creates a metric and an
  experiment, asks Flagsmith which version each of 800 simulated shoppers sees
  (through the SDK's identities endpoint) and sends their exposures and checkouts
  to `/api/v1/events/`. `make demo-experiment-end` reads the results Flagsmith
  computes and ends the experiment with the winner. flagferry reads
  `/api/v1/environments/{env}/experiments/` to keep away from flags in an experiment.
- Behaviour was verified against a live instance, including the API's edge cases
  (variants must be *omitted* on standard flags, `null` clears a value, priorities
  aren't renumbered).

## Flags as code (CI)

```sh
flagferry export --env Production -o flags/production.yaml   # commit this
flagferry check flags/production.yaml --env Production       # in CI: exit 1 on drift
flagferry diff --from Staging --to Production --fail-on-drift
```

See [`examples/flag-drift-check.yml`](examples/flag-drift-check.yml) for a GitHub
Actions workflow. A manifest looks like this:

```yaml
version: 1
project: Demo Shop
environment: Development
flags:
  - feature: new_checkout
    enabled: true
    value: v2
    segments:                # in priority order, the first match wins
      - segment: internal_staff
        enabled: true
        value: v2-debug
      - segment: beta_testers
        enabled: true
        value: v2
  - feature: pricing_page_experiment
    enabled: true
    value: control
    variants:
      annual_first: 34
      monthly_first: 33
  - feature: search_results_limit
    enabled: true
    value: 50                # integer; "50" would be a string
```

Manifests are matched by **name**, so a file exported from one project can be
applied to another project with the same feature, segment and variant names.

## Limitations

- **Identity overrides** (per-user values) are deliberately not copied.
- Environments with **change requests** enabled are refused by the API, so make the
  change through a change request instead.
- flagferry doesn't create missing features, segments or variants in a target
  project. It reports them by name instead.
- Segment rules themselves are project-level and shared by every environment, so
  only *overrides* need promoting.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md). In short:

```sh
make install-hooks  # pre-commit hooks: golangci-lint, shellcheck, ruff, …
make test           # unit tests, against an in-memory Flagsmith
make coverage       # coverage report (coverage.html)
make lint           # every linter and formatter
make e2e            # end-to-end against the dockerised self-hosted Flagsmith
```

The tooling mirrors Flagsmith's own Go repositories: golangci-lint with their
linter set, pre-commit hooks, CI on Linux, macOS and Windows, Renovate, and
releases through release-please and GoReleaser.

```
main.go                  entrypoint
internal/flagsmith       Admin API + flag API client
internal/model           name-based flag model
internal/workspace       loads a project; name ⇄ id catalog
internal/diff            change-by-change comparison
internal/promote         plan → stale check → atomic write → verify; backups
internal/manifest        YAML format
internal/flagsmithtest   in-memory Flagsmith for tests
internal/cli             cobra commands
internal/tui             Bubble Tea interactive view
demo/                    docker-compose + seed for self-hosted Flagsmith
scripts/e2e.sh           end-to-end test
```

**Apple Silicon:** the demo uses the `linux/amd64` Flagsmith image by default,
because the arm64 image crashes with `SIGILL` on some Docker VMs. If yours works
natively, set `FLAGSMITH_PLATFORM=linux/arm64` for a faster stack.

## License

MIT
