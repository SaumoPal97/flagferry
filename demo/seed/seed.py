"""Seed a self-hosted Flagsmith with a drifted "Demo Shop" project for flagferry.

Creates (idempotently):
  * user      demo@flagferry.dev / Ferry-Demo-2026!
  * org       Flagferry Demo
  * project   Demo Shop  (re-created on every run, so the demo always starts drifted)
  * envs      Development, Staging, Production
  * an experiment in Production on pricing_page_experiment, with simulated shoppers
  * an Admin (organisation) API key, written to /out/flagferry.env

`seed.py end-experiment` ends that experiment and rolls its winner out in Production.

Only uses the Python standard library so it runs inside the Flagsmith image
(or anywhere with python3):  FLAGSMITH_URL=http://localhost:8000 python3 seed.py
"""

from __future__ import annotations

import http.client
import json
import os
import random
import sys
import time
import urllib.error
import urllib.request

BASE = os.environ.get("FLAGSMITH_URL", "http://localhost:8000").rstrip("/")
PUBLIC_URL = os.environ.get("PUBLIC_API_URL", BASE).rstrip("/")
OUT_DIR = os.environ.get("OUT_DIR", "/out")

EMAIL = "demo@flagferry.dev"
PASSWORD = "Ferry-Demo-2026!"
ORG = "Flagferry Demo"
PROJECT = "Demo Shop"
ENVS = ["Development", "Staging", "Production"]


# --------------------------------------------------------------------------- http


class APIError(RuntimeError):
    pass


def call(
    method: str,
    path: str,
    body: object | None = None,
    auth: str | None = None,
    env_key: str | None = None,
):
    url = path if path.startswith("http") else f"{BASE}{path}"
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(url, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    req.add_header("Accept", "application/json")
    if auth:
        req.add_header("Authorization", auth)
    if env_key:  # the SDK endpoints authenticate with an environment key
        req.add_header("X-Environment-Key", env_key)
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            raw = resp.read()
            return json.loads(raw) if raw else None
    except urllib.error.HTTPError as err:
        raise APIError(f"{method} {path} -> {err.code}: {err.read().decode()[:400]}") from None


def results(page):
    """Flagsmith lists are either plain arrays or DRF pages."""
    return page["results"] if isinstance(page, dict) else page


def wait_for_api(timeout: int = 600) -> None:
    deadline = time.time() + timeout
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(f"{BASE}/health/liveness/", timeout=5) as resp:
                if resp.status == 200:
                    return
        except (OSError, http.client.HTTPException) as err:
            print(f"waiting for Flagsmith API ... ({err})", flush=True)
        else:
            print("waiting for Flagsmith API ...", flush=True)
        time.sleep(3)
    sys.exit("Flagsmith API did not become healthy in time")


# ----------------------------------------------------------------------- bootstrap


def login() -> str:
    try:
        call(
            "POST",
            "/api/v1/auth/users/",
            {
                "email": EMAIL,
                "password": PASSWORD,
                "first_name": "Demo",
                "last_name": "User",
                "sign_up_type": "NO_INVITE",
            },
        )
        print(f"created user {EMAIL}")
    except APIError as err:
        if "already exists" not in str(err):  # anything else (e.g. weak password) is fatal
            raise
    token = call("POST", "/api/v1/auth/login/", {"email": EMAIL, "password": PASSWORD})["key"]
    return f"Token {token}"


def ensure_org(auth: str) -> int:
    for org in results(call("GET", "/api/v1/organisations/", auth=auth)):
        if org["name"] == ORG:
            return org["id"]
    return call("POST", "/api/v1/organisations/", {"name": ORG}, auth)["id"]


def fresh_project(auth: str, org_id: int) -> int:
    for project in results(call("GET", f"/api/v1/projects/?organisation={org_id}", auth=auth)):
        if project["name"] == PROJECT and project["organisation"] == org_id:
            call("DELETE", f"/api/v1/projects/{project['id']}/", auth=auth)
            print(f"deleted previous '{PROJECT}' project")
    return call("POST", "/api/v1/projects/", {"name": PROJECT, "organisation": org_id}, auth)["id"]


def create_segment(auth: str, project_id: int, name: str, prop: str, op: str, value: str) -> int:
    body = {
        "name": name,
        "project": project_id,
        "rules": [
            {
                "type": "ALL",
                "rules": [
                    {
                        "type": "ANY",
                        "rules": [],
                        "conditions": [{"property": prop, "operator": op, "value": value}],
                    }
                ],
                "conditions": [],
            }
        ],
    }
    return call("POST", f"/api/v1/projects/{project_id}/segments/", body, auth)["id"]


def create_feature(
    auth: str,
    project_id: int,
    name: str,
    description: str,
    initial_value=None,
    variants=(),
):
    body = {
        "name": name,
        "description": description,
        "default_enabled": False,
        "initial_value": initial_value,
    }
    if variants:
        body["multivariate_options"] = [
            {"type": "unicode", "string_value": v, "default_percentage_allocation": 0}
            for v in variants
        ]
    feature = call("POST", f"/api/v1/projects/{project_id}/features/", body, auth)
    # The key labels a variant in experiment results; Flagsmith only takes it
    # once the option exists.
    for option in feature["multivariate_options"]:
        call(
            "PUT",
            f"/api/v1/projects/{project_id}/features/{feature['id']}/mv-options/{option['id']}/",
            {**option, "key": option["string_value"], "feature": feature["id"]},
            auth,
        )
    # variant value -> id, so flag states below can refer to variants by name
    feature["variant_ids"] = {o["string_value"]: o["id"] for o in feature["multivariate_options"]}
    return feature


# ------------------------------------------------------------------------ flag data


def val(v):
    """Python value -> __future__ API typed value."""
    if v is None:
        return None
    if isinstance(v, bool):
        return {"type": "boolean", "value": "true" if v else "false"}
    if isinstance(v, int):
        return {"type": "integer", "value": str(v)}
    return {"type": "string", "value": str(v)}


def state(enabled: bool, value=None, variants: dict | None = None) -> dict:
    s = {"enabled": enabled, "value": val(value)}
    if variants is not None:
        s["variants"] = variants
    return s


def set_flag(auth, env_key, feature, default, overrides=()):
    """Replace a flag's full state in one environment.

    overrides: list of (segment_id, state) in priority order.
    Variants are given by value name and translated to ids here.
    """

    def resolve(s):
        s = dict(s)
        if "variants" in s:
            s["variants"] = [
                {"id": feature["variant_ids"][k], "weight": w} for k, w in s["variants"].items()
            ]
        return s

    body = {
        "environment_default": resolve(default),
        "segment_overrides": [
            {"segment": {"id": seg}, "priority": i, **resolve(s)}
            for i, (seg, s) in enumerate(overrides)
        ],
    }
    call(
        "PUT",
        f"/api/__future__/environments/{env_key}/features/{feature['id']}/",
        body,
        auth,
    )


def seed(auth: str, project_id: int) -> None:
    envs = {
        name: call("POST", "/api/v1/environments/", {"name": name, "project": project_id}, auth)[
            "api_key"
        ]
        for name in ENVS
    }
    dev, stg, prd = envs["Development"], envs["Staging"], envs["Production"]

    seg = {
        "beta_testers": create_segment(
            auth, project_id, "beta_testers", "email", "REGEX", r".*@beta\.example$"
        ),
        "india": create_segment(auth, project_id, "india", "country", "EQUAL", "IN"),
        "internal_staff": create_segment(
            auth, project_id, "internal_staff", "is_staff", "EQUAL", "true"
        ),
        "power_users": create_segment(
            auth, project_id, "power_users", "orders", "GREATER_THAN", "10"
        ),
    }

    def f(*a, **kw):
        return create_feature(auth, project_id, *a, **kw)

    # 1. The hero: configured in Development, half-copied to Staging, absent in Production.
    checkout = f("new_checkout", "One-page checkout rewrite", "v1")
    set_flag(
        auth,
        dev,
        checkout,
        state(True, "v2"),
        [
            (seg["internal_staff"], state(True, "v2-debug")),
            (seg["beta_testers"], state(True, "v2")),
            (seg["india"], state(True, "v2-upi-first")),
        ],
    )
    set_flag(
        auth,
        stg,
        checkout,
        state(True, "v2"),
        [(seg["beta_testers"], state(True, "v2"))],
    )
    set_flag(auth, prd, checkout, state(False, "v1"))

    # 2. A/B test with different weights everywhere.
    pricing = f(
        "pricing_page_experiment",
        "Which plan to show first",
        "control",
        variants=["annual_first", "monthly_first"],
    )
    set_flag(
        auth,
        dev,
        pricing,
        state(True, "control", {"annual_first": 34, "monthly_first": 33}),
        [
            (
                seg["internal_staff"],
                state(True, "control", {"annual_first": 100, "monthly_first": 0}),
            )
        ],
    )
    set_flag(
        auth,
        stg,
        pricing,
        state(True, "control", {"annual_first": 50, "monthly_first": 0}),
    )
    # Production shows everyone the current page until the experiment starts.
    set_flag(
        auth,
        prd,
        pricing,
        state(True, "control", {"annual_first": 0, "monthly_first": 0}),
    )

    # 3. Simple value drift.
    color = f("checkout_button_color", "Primary CTA colour", "blue")
    set_flag(auth, dev, color, state(True, "green"))
    set_flag(auth, stg, color, state(True, "green"))
    set_flag(auth, prd, color, state(True, "blue"))

    limit = f("search_results_limit", "Results per search page", 20)
    set_flag(auth, dev, limit, state(True, 50))
    set_flag(auth, stg, limit, state(True, 50))
    set_flag(auth, prd, limit, state(True, 20))

    # 4. Dev and Staging agree, Production lags behind.
    recs = f("recommendations_v2", "New recommendation model")
    for env in (dev, stg):
        set_flag(auth, env, recs, state(True), [(seg["power_users"], state(True))])
    set_flag(auth, prd, recs, state(False))

    # 5. A hotfix made directly in Production that never went back to Development.
    sale = f("holiday_sale_banner", "Homepage sale banner", "")
    set_flag(auth, dev, sale, state(False, ""))
    set_flag(auth, stg, sale, state(False, ""))
    set_flag(
        auth,
        prd,
        sale,
        state(True, "Flat 50% off today"),
        [(seg["india"], state(True, "Flat 50% off + free UPI cashback"))],
    )

    # 6. Flags that are already in sync everywhere.
    dark = f("dark_mode", "Dark theme toggle")
    shipping = f("free_shipping_threshold", "Cart value for free shipping", 499)
    banner = f("maintenance_banner", "Planned maintenance notice", "")
    for env in envs.values():
        set_flag(auth, env, dark, state(True))
        set_flag(auth, env, shipping, state(True, 499))
        set_flag(auth, env, banner, state(False, ""))

    return {"envs": envs, "pricing": pricing}


# ---------------------------------------------------------------------- experiment

EXPERIMENT = "Annual or monthly plan first"
METRIC_EVENT = "checkout_started"
SHOPPERS = 4000
# How often each version of the pricing page leads to a checkout, for the
# simulated shoppers. The lift is modest, as real pricing-page tests are
# (about +35% for annual first), so it takes a few thousand shoppers for
# Flagsmith to be ~99% sure. Each group converts at exactly its rate, so the
# result is the same on every seed.
CHECKOUT_RATE = {"control": 0.08, "annual_first": 0.11, "monthly_first": 0.075}


def run_experiment(auth: str, env_key: str, pricing: dict) -> None:
    """Run an A/B test on pricing_page_experiment in one environment with
    Flagsmith Experimentation: Flagsmith picks each shopper's variant and
    records their exposure and checkout, then computes the results."""
    base = f"/api/v1/environments/{env_key}"
    try:
        # Self-hosted on Postgres: the Flagsmith database stores the events.
        call(
            "POST",
            f"{base}/warehouse-connections/",
            {
                "warehouse_type": "postgres",
                "name": "Flagsmith database",
                "config": {"source": "flagsmith_database"},
            },
            auth,
        )
    except APIError as err:
        print(f"skipping the experiment: Experimentation is not available ({err})", flush=True)
        return
    metric = call(
        "POST",
        f"{base}/experiment-metrics/",
        {
            "name": "Checkout started",
            "aggregation": "occurrence",
            "direction": "up",
            "definition": {"version": 1, "event": METRIC_EVENT},
        },
        auth,
    )
    variant = pricing["variant_ids"]
    experiment = call(
        "POST",
        f"{base}/experiments/",
        {
            "feature": pricing["id"],
            "name": EXPERIMENT,
            "hypothesis": "Showing the annual plan first gets more shoppers to start checkout.",
            "metrics": [{"metric": metric["id"], "expected_direction": "increase"}],
            "experiment_rollout": {
                "enabled": True,
                "rollout_percentage": 100,
                "feature_state_value": {"type": "string", "value": "control"},
                "multivariate_feature_state_values": [
                    {
                        "multivariate_feature_option": variant["annual_first"],
                        "percentage_allocation": 34,
                    },
                    {
                        "multivariate_feature_option": variant["monthly_first"],
                        "percentage_allocation": 33,
                    },
                ],
                "audience": {"match": "any", "segment_ids": []},
            },
        },
        auth,
    )
    call("POST", f"{base}/experiments/{experiment['id']}/start/", auth=auth)

    rng = random.Random(7)
    events, served, last = [], {}, 0
    for i in range(SHOPPERS):
        shopper = f"shopper-{i:04d}"
        # Ask Flagsmith which version this shopper sees, as an SDK would.
        flags = call("GET", f"/api/v1/identities/?identifier={shopper}", env_key=env_key)["flags"]
        seen = next(
            f["feature_state_value"] for f in flags if f["feature"]["name"] == pricing["name"]
        )
        served[seen] = served.get(seen, 0) + 1
        at = int(time.time() * 1000)
        events.append(
            {
                "event": "$flag_exposure",
                "feature_name": pricing["name"],
                "identifier": shopper,
                "value": seen,
                "timestamp": at,
            }
        )
        # The nth shopper of a group checks out when n x rate passes a whole number.
        if int(served[seen] * CHECKOUT_RATE[seen]) > int((served[seen] - 1) * CHECKOUT_RATE[seen]):
            last = at + rng.randint(1, 3000)  # checks out a moment after seeing the page
            events.append({"event": METRIC_EVENT, "identifier": shopper, "timestamp": last})
    for start in range(0, len(events), 500):
        call("POST", "/api/v1/events/", {"events": events[start : start + 500]}, env_key=env_key)
    # Results only count events up to now, so let the last checkout happen.
    time.sleep(max(0, last / 1000 - time.time()))
    split = ", ".join(f"{k} {v}" for k, v in sorted(served.items()))
    print(
        f"experiment '{EXPERIMENT}' running in Production: {SHOPPERS} shoppers ({split})",
        flush=True,
    )


def production_experiment(auth: str) -> tuple[str, dict]:
    org_id = ensure_org(auth)
    project = next(
        p
        for p in results(call("GET", f"/api/v1/projects/?organisation={org_id}", auth=auth))
        if p["name"] == PROJECT
    )
    envs = results(call("GET", f"/api/v1/environments/?project={project['id']}", auth=auth))
    env_key = next(e["api_key"] for e in envs if e["name"] == "Production")
    page = call("GET", f"/api/v1/environments/{env_key}/experiments/?status=running", auth=auth)
    running = results(page)
    if not running:
        sys.exit("no running experiment in Production: run `make demo-reset` to start one")
    return env_key, running[0]


def experiment_results(auth: str, env_key: str, experiment_id: int) -> dict:
    """Ask Flagsmith to (re)compute the results and wait for them."""
    base = f"/api/v1/environments/{env_key}/experiments/{experiment_id}/results"
    requested = time.time()
    try:
        call("POST", f"{base}/refresh/", auth=auth)
    except APIError as err:  # refreshed in the last 5 minutes: use what is there
        print(f"note: {err}", flush=True)
        requested = 0
    for _ in range(60):
        got = (call("GET", f"{base}/", auth=auth) or {}).get("results") or {}
        as_of = got.get("as_of")
        if (
            got
            and got.get("payload")
            and as_of
            and (
                requested == 0
                or not got.get("refresh_requested_at")
                or as_of >= got["refresh_requested_at"]
            )
        ):
            return got["payload"]
        time.sleep(2)
    sys.exit("Flagsmith did not compute the experiment's results in time")


def end_experiment() -> None:
    """Read the experiment's results, end it and roll the winner out."""
    wait_for_api()
    auth = login()
    env_key, experiment = production_experiment(auth)
    payload = experiment_results(auth, env_key, experiment["id"])
    inference = payload["metrics"][0]["inference"]
    chances = {k: v["chance_to_win"] for k, v in inference.items() if v}
    for name, chance in sorted(chances.items(), key=lambda kv: -kv[1]):
        print(f"  {name:<14} {chance:6.1%} chance to beat control", flush=True)
    winner, chance = max(chances.items(), key=lambda kv: kv[1])
    if chance < 0.95:
        sys.exit(f"no clear winner yet (best: {winner} at {chance:.0%})")
    option = next(
        o["id"] for o in experiment["feature"]["multivariate_options"] if o["key"] == winner
    )
    call(
        "POST",
        f"/api/v1/environments/{env_key}/experiments/{experiment['id']}/complete/",
        {"rollout_decision": "variant", "rollout_variant": option},
        auth,
    )
    print(
        f"\nEnded '{experiment['name']}': Production now serves {winner} to everyone.\n"
        "Staging still has the old split, so the next release would undo the winner.\n"
        "Bring it up to date:\n"
        "  flagferry promote pricing_page_experiment --from Production --to Staging",
        flush=True,
    )


def write_credentials(auth: str, org_id: int) -> str:
    key = call(
        "POST",
        f"/api/v1/organisations/{org_id}/master-api-keys/",
        {"name": "flagferry-demo", "is_admin": True},
        auth,
    )["key"]
    os.makedirs(OUT_DIR, exist_ok=True)
    path = os.path.join(OUT_DIR, "flagferry.env")
    with open(path, "w") as fh:
        fh.write(f"FLAGSMITH_API_URL={PUBLIC_URL}\nFLAGSMITH_API_KEY={key}\n")
    return key


def main() -> None:
    if sys.argv[1:] == ["end-experiment"]:
        end_experiment()
        return
    wait_for_api()
    auth = login()
    org_id = ensure_org(auth)
    project_id = fresh_project(auth, org_id)
    seeded = seed(auth, project_id)
    run_experiment(auth, seeded["envs"]["Production"], seeded["pricing"])
    write_credentials(auth, org_id)
    print(
        f"""
Seeded project '{PROJECT}' with environments {", ".join(ENVS)}.

  Dashboard : {PUBLIC_URL}   ({EMAIL} / {PASSWORD})
  API key   : written to demo/out/flagferry.env

Next:
  set -a; source demo/out/flagferry.env; set +a
  flagferry
""",
        flush=True,
    )


if __name__ == "__main__":
    main()
