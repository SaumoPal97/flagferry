# Demo video script (about 2½ minutes)

Before recording:

```sh
make demo-reset                          # fresh drifted data
make build && set -a && source demo/out/flagferry.env && set +a
```

Have two windows side by side: a terminal (≥ 120 columns) and the Flagsmith
dashboard at http://localhost:8000 (`demo@flagferry.dev` / `Ferry-Demo-2026!`),
opened on **Demo Shop → Production → new_checkout → Segment overrides**.

## 1. The problem (0:00–0:30)

- In the dashboard, show `new_checkout` in **Development**: three segment overrides
  (internal_staff, beta_testers, india) with different values.
- Switch to **Production**: off, no overrides.
- Say: *"Getting this exact setup into Production means recreating every override
  by hand. That's Flagsmith issue #542, open since 2021."* Flash the issue page.

## 2. Self-hosted in one command (0:30–0:45)

- `make demo`: "This is self-hosted Flagsmith with a seeded project whose three
  environments have drifted apart. Anyone can reproduce this."

## 3. See the drift (0:45–1:15)

- `./flagferry` opens the grid. Point at ★ Development (source), the yellow `≠` cells
  and the header "6 of 9 flags differ".
- Arrow down to `new_checkout`, right to **Production**. The panel shows the five
  exact differences.

## 4. Promote safely (1:15–1:50)

- Press `a` to mark everything that differs in Production, then `p`.
- Scroll the preview and stop at `holiday_sale_banner`: *"The preview shows this would
  **remove** a hotfix someone made directly in Production. Good thing we looked."*
- `n` to cancel, `space` to unmark `holiday_sale_banner`, `p`, then `y`.
- Status line: "✓ Promoted 5 flag(s) to Production and verified. Undo: …"
- Refresh the dashboard: the segment overrides are there.

## 5. Go the other way (1:50–2:05)

- Move to the Production column and press `s` (Production becomes the source), then
  go to `holiday_sale_banner` → Development and `p`, `y`: the hotfix is back-ported.

## 5b. Toggle and edit (about 15 s)

- Move to `dark_mode` → Production and press `t`: preview "Turn dark_mode off in
  Production?", then `y`. The cell turns yellow `≠ OFF`.
- On `search_results_limit` → Production press `e`, type `35`, Enter, `y`: the value
  is written as a number, verified, with an undo command.

## 5c. A release during an experiment, then the winner (about 30 s)

- `pricing_page_experiment` shows `⚗` in Production: an experiment, "Annual or monthly
  plan first", runs there on 4,000 simulated shoppers.
- Target Production, `a` then `p`: the preview lists `⚗ pricing_page_experiment held
  back`. `y` promotes everything else and leaves the experiment alone.
- `make demo-experiment-end`: Flagsmith's results give annual_first a ~99% chance to beat
  control, so the experiment ends and Production serves annual_first to everyone.
- Staging still has the old split, so the next release would undo the winner:
  `flagferry promote pricing_page_experiment --from Production --to Staging`, `y`, verified.

## 6. Undo, Git and CI (2:05–2:30)

- Paste the undo command from the status line: Production is back as it was.
- `./flagferry export --env Production -o flags.yaml && ./flagferry check flags.yaml --env Production`
- *"Commit that file and `flagferry check` fails CI when Production drifts."*
  Show `examples/flag-drift-check.yml`.

Close: *"flagferry: open source, built on Flagsmith's own flag API, works with any
self-hosted Flagsmith 2.263+."*
