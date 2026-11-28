#!/usr/bin/env bash
# End-to-end test: real self-hosted Flagsmith (demo stack) + the flagferry binary.
#
#   scripts/e2e.sh            # starts the demo stack if needed, leaves it running
#
# Exits non-zero on the first unexpected result. Re-seeds the demo at the end so
# it is left in its original drifted state.
set -euo pipefail
cd "$(dirname "$0")/.."

compose=(docker compose -f demo/docker-compose.yml)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

step() { printf '\n\033[1m▶ %s\033[0m\n' "$*"; }
expect_exit() { # expect_exit <code> <command...>
	local want=$1
	shift
	set +e
	"$@" >"$work/out" 2>&1
	local got=$?
	set -e
	if [[ $got -ne $want ]]; then
		cat "$work/out"
		echo "✗ expected exit $want, got $got: $*"
		exit 1
	fi
	echo "✓ exit $got: ${*:1:4}…"
}

step "Starting self-hosted Flagsmith and seeding demo data"
"${compose[@]}" up -d
"${compose[@]}" wait seed >/dev/null || {
	"${compose[@]}" logs seed
	exit 1
}
set -a
# shellcheck source=/dev/null # written by the seed at run time
source demo/out/flagferry.env
set +a

step "Building flagferry"
go build -o "$work/flagferry" .
ff() { "$work/flagferry" --project "Demo Shop" "$@"; }

step "Integration tests (Go) against the seeded data"
FLAGFERRY_SNAPSHOT_DIR="$work" expect_exit 0 go test -tags integration -count=1 ./internal/workspace ./internal/tui -run Live

step "Seeded data has drift"
expect_exit 1 ff diff --fail-on-drift
expect_exit 0 ff diff --fail-on-drift dark_mode free_shipping_threshold maintenance_banner

step "Promote new_checkout Development → Production (with backup)"
expect_exit 0 ff promote new_checkout --from Development --to Production --yes --backup-dir "$work/backups"
expect_exit 0 ff diff new_checkout --from Development --to Production --fail-on-drift

step "Undo from the backup restores the drift"
backup=$(ls "$work"/backups/*.yaml)
expect_exit 0 ff import "$backup" --env Production --yes --no-backup
expect_exit 1 ff diff new_checkout --from Development --to Production --fail-on-drift

step "Refuses to write without --yes when not interactive"
expect_exit 2 ff promote new_checkout --from Development --to Production </dev/null

step "A running experiment in Production keeps flagferry away from its flag"
expect_exit 2 ff promote pricing_page_experiment --from Development --to Production --yes
expect_exit 2 ff promote pricing_page_experiment --from Production --to Staging --yes
expect_exit 0 ff promote --all --from Development --to Production --dry-run
grep -q "held back: Production is running the experiment" "$work/out" || {
	cat "$work/out"
	echo "a release should hold the experiment's flag back"
	exit 1
}

step "Ending the experiment rolls the winner out in Production; flagferry back-ports it"
"${compose[@]}" run --rm --no-deps seed end-experiment
expect_exit 0 ff promote pricing_page_experiment --from Production --to Staging --yes --no-backup
expect_exit 0 ff diff pricing_page_experiment --from Staging --to Production --fail-on-drift

step "Export / check / import round trip"
expect_exit 0 ff export --env Development -o "$work/dev.yaml"
expect_exit 0 ff check "$work/dev.yaml" --env Development
expect_exit 1 ff check "$work/dev.yaml" --env Staging
expect_exit 0 ff import "$work/dev.yaml" --env Staging --yes --no-backup
expect_exit 0 ff check "$work/dev.yaml" --env Staging
expect_exit 0 ff diff --from Development --to Staging --fail-on-drift

step "Promote everything that differs Staging → Production"
expect_exit 0 ff promote --all --from Staging --to Production --yes --no-backup
expect_exit 0 ff diff --fail-on-drift

step "Re-seeding the demo"
"${compose[@]}" run --rm seed >/dev/null 2>&1
set -a
# shellcheck source=/dev/null # written by the seed at run time
source demo/out/flagferry.env
set +a
expect_exit 1 "$work/flagferry" diff --fail-on-drift

printf '\n\033[32m✓ end-to-end OK\033[0m\n'
