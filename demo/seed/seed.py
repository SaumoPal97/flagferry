"""Seed a self-hosted Flagsmith with a drifted "Demo Shop" project for flagferry.

Creates (idempotently):
  * user      demo@flagferry.dev / Ferry-Demo-2026!
  * org       Flagferry Demo
  * project   Demo Shop  (re-created on every run, so the demo always starts drifted)
  * envs      Development, Staging, Production
  * an Admin (organisation) API key, written to /out/flagferry.env

Only uses the Python standard library so it runs inside the Flagsmith image
(or anywhere with python3):  FLAGSMITH_URL=http://localhost:8000 python3 seed.py
"""

from __future__ import annotations

import http.client
import json
import os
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


def call(method: str, path: str, body: object | None = None, auth: str | None = None):
    url = path if path.startswith("http") else f"{BASE}{path}"
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(url, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    req.add_header("Accept", "application/json")
    if auth:
        req.add_header("Authorization", auth)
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
    set_flag(
        auth,
        prd,
        pricing,
        state(False, "control", {"annual_first": 0, "monthly_first": 0}),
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
    wait_for_api()
    auth = login()
    org_id = ensure_org(auth)
    project_id = fresh_project(auth, org_id)
    seed(auth, project_id)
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
