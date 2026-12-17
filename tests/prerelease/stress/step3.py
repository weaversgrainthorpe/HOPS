"""Stress step 3 on the big dashboard ("Stress Test", from gen.py, imported first): save, a stale-revision save, export,
re-import, the reports, and a backup's create, list, download and restore. It reads and sends the wire form HOPS's
pages use: a dashboard's tabs hold `items`, a folder item its own `folder.items`, and a save is
PUT /api/dashboards/{id} with {format, dashboard, revision}, the dashboard less its answer-only fields. The format
number and those fields are read from the browser's generated copy (frontend/src/lib/generated/wire.ts), so this
script never holds a second copy of them. Throwaway HOPS only (client.py)."""
import copy
import json
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
from client import Client, PASSWORD  # noqa: E402

WIRE = os.path.join(HERE, "../../../frontend/src/lib/generated/wire.ts")
wire_ts = open(WIRE, encoding="utf-8").read()
READ_FORMAT = int(re.search(r"export const READ_FORMAT = (\d+);", wire_ts).group(1))
ANSWER_ONLY = json.loads(re.search(r"export const WIRE_DASHBOARD_ANSWER_ONLY = (\[[^\]]*\]) as const;", wire_ts).group(1))

c = Client().login()
STRIP = {"id", "revision", "path", "name", "position"}


def shape(node):
    """Content of a dashboard with ids, revision, path, names and positions removed, for comparing copies."""
    if isinstance(node, dict):
        return {k: shape(v) for k, v in sorted(node.items()) if k not in STRIP}
    if isinstance(node, list):
        return [shape(v) for v in node]
    return node


def big(cfg):
    """The big dashboard: id stress-big as gen.py made it, else the first named Stress Test."""
    ds = cfg["dashboards"]
    return next((d for d in ds if d["id"] == "stress-big"), None) or next(d for d in ds if d["name"] == "Stress Test")


def count(d):
    """Every item of every tab, folders' items included."""
    n = 0

    def walk(items):
        nonlocal n
        for k in items:
            n += 1
            if k["kind"] == "folder":
                walk(k["folder"]["items"])

    for t in d["tabs"]:
        walk(t["items"])
    return n


def saved(d):
    """The dashboard as a save sends it: the wire form, less its answer-only fields."""
    return {k: v for k, v in d.items() if k not in ANSWER_ONLY}


code, cfg, raw, ms, _ = c.req("GET", "/api/config")
assert code == 200 and cfg.get("format") == READ_FORMAT, (code, (cfg or {}).get("format"), READ_FORMAT)
d0 = big(cfg)
did = d0["id"]
print(f"GET /api/config: {code}, {len(raw)/1e6:.2f} MB, {ms:.0f} ms; {d0['name']} has {count(d0)} items, {len(d0['tabs'])} tabs")

# Save: rename the first item of the last tab, as the editor would (the whole dashboard, PUT).
d1 = copy.deepcopy(d0)
first = d1["tabs"][-1]["items"][0]
first["name"] = "Renamed by stress test"
body = {"format": READ_FORMAT, "dashboard": saved(d1), "revision": d0["revision"]}
code, js, raw, ms, _ = c.req("PUT", f"/api/dashboards/{did}", body)
print(f"Save (PUT): {code} in {ms:.0f} ms, {len(json.dumps(body))/1e6:.2f} MB sent -> revision {(js or {}).get('revision')}")
assert code == 200, (code, json.dumps(js)[:300])
code, js, *_ = c.req("PUT", f"/api/dashboards/{did}", body)
print(f"Save again with the old revision: {code} -> {json.dumps(js)[:200]}")
assert code == 409, code
_, cfg, *_ = c.req("GET", "/api/config")
d2 = big(cfg)
print("Saved change present:", d2["tabs"][-1]["items"][0]["name"] == "Renamed by stress test", "| items still", count(d2))

# Export one dashboard, and every dashboard.
code, ex1, raw1, ms, _ = c.req("GET", f"/api/config/export?dashboardId={did}")
print(f"Export {d0['name']}: {code}, {len(raw1)/1e6:.2f} MB, {ms:.0f} ms")
code, exf, rawf, ms, _ = c.req("GET", "/api/config/export?scope=dashboards")
print(f"Export all: {code}, {len(rawf)/1e6:.2f} MB, {ms:.0f} ms, dashboards: {[x['name'] for x in exf['content']['dashboards']]}")

# Re-import the one-dashboard export: it comes in as a copy, and must match the original in content.
code, js, raw, ms, _ = c.upload("/api/config/import", "stress-export.json", raw1, mime="application/json")
print(f"Re-import of the export: {code} in {ms:.0f} ms -> {(js or {}).get('message', json.dumps(js)[:300])}")
_, cfg, *_ = c.req("GET", "/api/config")
copies = [d for d in cfg["dashboards"] if d["name"].startswith("Stress Test")]
print("Dashboards named Stress Test*:", [(d["name"], d["path"], d["id"]) for d in copies])
other = next(d for d in copies if d["id"] != did)
same = shape(saved(other)) == shape(saved(big(cfg)))
print("Re-imported copy identical in content (ids, names and positions aside):", same)
if not same:
    a, b = json.dumps(shape(saved(big(cfg))), sort_keys=True), json.dumps(shape(saved(other)), sort_keys=True)
    i = next((i for i in range(min(len(a), len(b))) if a[i] != b[i]), min(len(a), len(b)))
    print("  first difference:", a[max(0, i-150):i+150], "\n  vs:", b[max(0, i-150):i+150])

# Reports that walk every tile.
for p in ["/api/dead-links", "/api/icons/usage"]:
    code, js, raw, ms, _ = c.req("GET", p)
    print(f"GET {p}: {code}, {len(raw)/1e3:.0f} kB, {ms:.0f} ms")

# Backup: create, list, download, restore (a restore takes a new admin password: a backup holds none).
code, js, raw, ms, _ = c.req("POST", "/api/backups", {"reason": "by-you"})
name = (js or {}).get("name") or ((js or {}).get("backup") or {}).get("name")
print(f"Create backup: {code} in {ms:.0f} ms -> {json.dumps(js)[:200]}")
code, js, raw, ms, _ = c.req("GET", "/api/backups")
lst = js if isinstance(js, list) else (js or {}).get("backups", [])
print(f"List backups: {code}, {len(lst)} backups, {ms:.0f} ms")
if not name and lst:
    name = sorted(lst, key=lambda b: b.get("madeAt", b.get("name", "")))[-1]["name"]
code, js, raw, ms, _ = c.req("GET", "/api/backups/" + name)
print(f"Download backup {name}: {code}, {len(raw)/1e6:.2f} MB, {ms:.0f} ms")
code, js, raw, ms, _ = c.req("POST", "/api/backups/" + name, {"password": PASSWORD})
print(f"Restore backup: {code} in {ms:.0f} ms -> {json.dumps(js)[:300]}")
