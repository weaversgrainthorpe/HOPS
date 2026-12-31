#!/usr/bin/env python3
"""Generate the synthetic upgrade fixtures (v2 and v3 layoutVersion 2, and the listing fixtures with their pictures).
Hosts are .example.lan / .invalid only, but for the two picture addresses on this computer (127.0.0.1)."""
import base64, json, os, struct, sys, zlib

OUT = sys.argv[1]

ICONS = ["mdi:server", "mdi:router", "mdi:database", "mdi:cloud", "mdi:lightbulb", "mdi:camera", "mdi:music",
         "mdi:movie", "mdi:key", "mdi:chart-line", "mdi:bell", "mdi:email", "mdi:git", "mdi:nas",
         "mdi:television-classic", "mdi:thermometer", "mdi:weather-partly-cloudy", "mdi:lock", "mdi:wifi", "mdi:harddisk"]
_n = [0]


def host(i):
    return f"https://svc-{i}.example.lan/" if i % 3 else f"https://svc-{i}.upgrade.invalid/"


# ---------------- v3 (layoutVersion 2, 24 columns) ----------------

def tile(pid, name, size, x=None, y=None, **kw):
    _n[0] += 1
    i = _n[0]
    t = {"id": f"{pid}", "kind": "tile", "type": kw.pop("type", "link"), "name": name, "size": size, "order": kw.pop("order", 0)}
    if t["type"] == "link":
        t.update({"url": host(i), "icon": ICONS[i % len(ICONS)], "openMode": "newtab"})
    t.update(kw)
    if x is not None:
        span = {"small": 1, "medium": 2, "large": 4}[size]
        t["placement"] = {"x": x, "y": y, "w": span, "h": span}
    return t


def kids(prefix, n, size="medium", start=0):
    return [tile(f"{prefix}-{k}", f"{prefix.split('-')[-1].title()} {k + 1}", size, order=k) for k in range(start, start + n)]


def folder(fid, name, size, content_size, display, children, x=None, y=None, w=None, h=None, **kw):
    f = {"id": fid, "kind": "folder", "name": name, "display": display, "shape": kw.pop("shape", "rounded"),
         "showTitle": kw.pop("showTitle", True), "size": size, "contentSize": content_size,
         "content": {"children": children}, "order": kw.pop("order", 0)}
    f.update(kw)
    if x is not None:
        f["placement"] = {"x": x, "y": y, "w": w, "h": h}
    return f


def order(children):
    for i, c in enumerate(children):
        c["order"] = i
    return children


tab_grid = order([
    tile("g-s0", "Corner", "small", 0, 0),
    tile("g-s1", "Odd one", "small", 1, 1),
    tile("g-m1", "Odd medium", "medium", 3, 0),
    tile("g-l1", "Odd large", "large", 5, 1),
    tile("g-s2", "Edge", "small", 23, 0),
    tile("g-m2", "Edge medium", "medium", 22, 2),
    tile("g-l2", "Edge large", "large", 20, 5),
    tile("g-n1", "A note", "medium", 9, 0, type="note", description="Notes have no address; this one says so in a longer line of text."),
    tile("g-c1", "Coloured", "medium", 11, 1, color="#b91c1c", opacity=0.7),
    tile("g-c2", "Pale", "small", 13, 0, color="#fde68a", textColor="dark"),
    tile("g-d1", "Described", "large", 14, 1, description="A large tile with a description line"),
    tile("g-s3", "Far down", "small", 0, 13),
    tile("g-m3", "Further", "medium", 7, 15),
    tile("g-s4", "Last row", "small", 17, 17),
])

tab_folders = order([
    folder("f-sm", "Small, small items", "small", "small", "expanded", kids("f-sm-k", 5, "small"), 0, 0, 3, 5),
    folder("f-md", "Medium", "medium", "medium", "expanded", kids("f-md-k", 4), 3, 0, 7, 6, shape="simple-tab", tabPosition="right", color="#0f766e"),
    folder("f-lg", "Large items", "large", "large", "expanded", kids("f-lg-k", 3, "large"), 11, 0, 13, 9, shape="folder-outline", tabPosition="centre"),
    folder("f-col-s", "Shut small", "small", "small", "collapsed", kids("f-col-s-k", 2), 0, 6, 3, 5),
    folder("f-col-m", "Shut medium", "medium", "medium", "collapsed", kids("f-col-m-k", 9), 3, 7, 6, 6, shape="folder-cartoon", tabPosition="left", color="#9333ea"),
    folder("f-col-l", "Shut large", "large", "small", "collapsed", kids("f-col-l-k", 1), 11, 10, 12, 8, shape="folder-paper", tabPosition="right"),
    folder("f-many", "Paged", "medium", "medium", "expanded", kids("f-many-k", 30), 0, 18, 9, 7, shape="folder-flat", tabPosition="left"),
    folder("f-empty", "Empty", "medium", "medium", "expanded", [], 10, 19, 6, 6, showTitle=False),
    folder("f-nest", "Nested", "medium", "medium", "expanded", order([
        tile("f-nest-1", "Outer tile", "medium"),
        folder("f-nest-a", "Inner", "medium", "small", "expanded", kids("f-nest-a-k", 6)),
        tile("f-nest-2", "Outer small", "small"),
        folder("f-nest-b", "Inner shut", "small", "medium", "collapsed", kids("f-nest-b-k", 3), shape="folder-open"),
    ]), 16, 19, 8, 10, shape="folder-open", tabPosition="centre", color="#1d4ed8", opacity=0.85),
])

tab_mixed = order([
    tile("m-l", "Big", "large", 0, 0),
    folder("m-f", "Between", "medium", "small", "expanded", kids("m-f-k", 7, "small"), 4, 0, 5, 7),
    tile("m-s", "Tiny", "small", 9, 0),
    tile("m-m", "Mid", "medium", 10, 1),
    folder("m-g", "Wide", "medium", "medium", "expanded", kids("m-g-k", 6), 12, 0, 12, 4, color="#ca8a04"),
    tile("m-n", "Note here", "small", 9, 5, type="note"),
])

# Tab 4, the B3 case (first added to v3-layouts.json by hand, in 41fafe2a): a folder at 3.1's minimum
# holding a folder, with neighbours, so the proof exercises B3. Kept as its JSON, so it is written as committed.
tab_b3 = json.loads('{"id": "upg-t-b3", "name": "Nested minimum", "order": 3, "root": {"columns": 24, "children": [{"id": "b3-f", "kind": "folder", "name": "Tight", "display": "expanded", "shape": "rounded", "showTitle": true, "size": "medium", "contentSize": "medium", "content": {"children": [{"id": "b3-k1", "kind": "tile", "type": "link", "name": "Inside", "size": "medium", "order": 0, "url": "https://svc-91.upgrade.invalid/", "icon": "mdi:lan", "openMode": "newtab"}, {"id": "b3-sub", "kind": "folder", "name": "Sub", "display": "collapsed", "shape": "folder-flat", "showTitle": true, "size": "medium", "contentSize": "medium", "content": {"children": [{"id": "b3-k2", "kind": "tile", "type": "link", "name": "Deep", "size": "medium", "order": 0, "url": "https://svc-92.upgrade.invalid/", "icon": "mdi:lan", "openMode": "newtab"}]}}]}, "order": 0, "placement": {"x": 0, "y": 0, "w": 3, "h": 4}}, {"id": "b3-beside", "kind": "tile", "type": "link", "name": "Beside", "size": "medium", "order": 0, "url": "https://svc-93.upgrade.invalid/", "icon": "mdi:lan", "openMode": "newtab", "placement": {"x": 3, "y": 0, "w": 2, "h": 2}}, {"id": "b3-below", "kind": "tile", "type": "link", "name": "Below", "size": "medium", "order": 0, "url": "https://svc-94.upgrade.invalid/", "icon": "mdi:lan", "openMode": "newtab", "placement": {"x": 0, "y": 4, "w": 2, "h": 2}}]}}')

# Task 195: an outside icon the upgrade can't copy in (nothing listens on port 1 of this computer).
OUTSIDE_ICON = "http://127.0.0.1:1/upgrade-195.png"

SETTINGS = {"statusChecksEnabled": False, "statusCheckIntervalMinutes": None, "statusCheckTimeoutSeconds": None, "editIdleTimeoutMinutes": None, "animatedFolderBackgrounds": None}

v3 = {
    "format": "hops-export",
    "schemaVersion": 3,
    "exportedAt": "2026-11-04T00:00:00Z",
    "exportType": "dashboards",
    "config": {
        "layoutVersion": 2,
        "dashboards": [
            {"id": "upg-grid", "name": "Upgrade grid", "path": "/upgrade-grid", "order": 0, "revision": 1, "settings": SETTINGS,
             "background": {"type": "color", "value": "#1e293b"},
             "tabs": [
                 # Task 195 (owner, 2026-11-27: "Yes, add it"): one outside icon, at an address nothing answers
                 # (no network): the upgrade removes it and lists it. On a tab, so no canvas capture shows it.
                 {"id": "upg-t-grid", "name": "Offsets", "order": 0, "iconUrl": OUTSIDE_ICON, "root": {"columns": 24, "children": tab_grid}},
                 {"id": "upg-t-folders", "name": "Folders", "order": 1, "color": "#0e7490", "root": {"columns": 24, "children": tab_folders}},
                 {"id": "upg-t-mixed", "name": "Mixed", "order": 2, "background": {"type": "color", "value": "#3f3f46"}, "root": {"columns": 24, "children": tab_mixed}},
                 tab_b3,
             ]},
            {"id": "upg-empty", "name": "Upgrade quiet", "path": "/upgrade-quiet", "order": 1, "revision": 1, "settings": SETTINGS,
             "tabs": [
                 {"id": "upg-t-empty", "name": "Nothing yet", "order": 0, "root": {"columns": 24, "children": []}},
                 {"id": "upg-t-one", "name": "One", "order": 1, "root": {"columns": 24, "children": [tile("q-1", "Alone", "medium", 11, 0)]}},
             ]},
        ],
    },
}

# ---------------- v2 (HOPS 2.2.1 export) ----------------
_e = [0]


def entry(name, size, **kw):
    _e[0] += 1
    i = 500 + _e[0]
    e = {"id": f"v2e-{_e[0]}", "name": name, "url": host(i), "icon": ICONS[i % len(ICONS)], "openMode": "newtab",
         "size": size, "order": kw.pop("order", 0)}
    if kw.get("type") == "note":
        e["url"] = ""
        e["icon"] = ""
    e.update(kw)
    return e


def entries(n, size="medium", **kw):
    return [entry(f"Item {k + 1}", size, order=k, **kw) for k in range(n)]


def group(gid, name, ents, order_, **kw):
    g = {"id": gid, "name": name, "collapsed": kw.pop("collapsed", False), "entries": ents, "order": order_}
    g.update(kw)
    return g


v2 = {
    "dashboards": [
        {"id": "v2-home", "name": "V2 home", "path": "/v2-home", "order": 0,
         "background": {"type": "color", "value": "#0f172a"},
         "tabs": [
             {"id": "v2-t1", "name": "Widths", "order": 0, "iconUrl": OUTSIDE_ICON, "groups": [
                 group("v2-g-full", "Full width", entries(7), 0),
                 group("v2-g-half-a", "Half A", entries(3, "small"), 1, width="half", color="#1d4ed8", textColor="dark"),
                 group("v2-g-half-b", "Half B", entries(2, "large"), 2, width="half"),
                 group("v2-g-third-a", "Third A", entries(4), 3, width="third"),
                 group("v2-g-third-b", "Third B", [entry("Note", "medium", type="note", description="A v2 note tile")], 4, width="third", textColor="light"),
                 group("v2-g-third-c", "Third C", entries(1, "small"), 5, width="third", opacity=0.6),
             ]},
             {"id": "v2-t2", "name": "Shut groups", "order": 1, "color": "#7c2d12", "groups": [
                 group("v2-g-shut", "Collapsed", entries(5), 0, collapsed=True),
                 group("v2-g-open", "Open mixed", [entry("Big", "large", order=0), entry("Mid", "medium", order=1),
                                                   entry("Tiny", "small", order=2, color="#be123c")], 1, textColor="auto"),
                 group("v2-g-many", "Many", entries(24, "small"), 2, width="half"),
             ]},
         ]},
        {"id": "v2-second", "name": "V2 second", "path": "/v2-second", "order": 1,
         "tabs": [
             {"id": "v2-t3", "name": "Only", "order": 0, "groups": [
                 group("v2-g-solo", "Solo", entries(2), 0),
             ]},
         ]},
    ],
    "theme": {"mode": "dark"},
    "settings": {"searchHotkey": "/", "defaultView": ""},
}

# ---------------- the listing fixtures: one of each group of the upgrade's list ----------------
# Seeded by seed-listing.mjs into each release's own fresh install (never screenshotted: they prove the list, the
# tables and the files, not the drawing). Each thing here is something that release itself accepts and keeps; what
# the release's own screens do to its data (uploads, a built-in renamed, a Discovery scan) seed-listing.mjs does
# through that release's own API.

# A picture at another website that answers: the proof serves it on this computer only (upgrade.spec.ts), so the
# upgrade copies it in. The one at OUTSIDE_ICON answers nothing, so the upgrade removes it.
COPIED_PORT = 18381
COPIED_ICON = f"http://127.0.0.1:{COPIED_PORT}/upgrade-copied.png"


def png(w, h, rgb):
    """A plain PNG of w x h in one colour, with a lighter cross, made the same way each time."""
    rows = b""
    for y in range(h):
        row = b"\x00"
        for x in range(w):
            c = tuple(min(255, v + 90) for v in rgb) if (x == w // 2 or y == h // 2) else rgb
            row += bytes(c)
        rows += row

    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)) +
            chunk(b"IDAT", zlib.compress(rows, 9)) + chunk(b"IEND", b""))


pictures = {
    "_comment": "Pictures for the listing fixtures (generate.py): `uploaded` is uploaded twice as an icon and once as a "
                "background by seed-listing.mjs; `copied` is what the proof serves at `copiedAddress`.",
    "copiedAddress": COPIED_ICON,
    "outsideAddress": OUTSIDE_ICON,
    "uploaded": base64.b64encode(png(64, 64, (30, 64, 175))).decode(),
    "copied": base64.b64encode(png(32, 32, (190, 18, 60))).decode(),
}

v3_listing = {
    "format": "hops-export",
    "schemaVersion": 3,
    "exportedAt": "2026-12-18T00:00:00Z",
    "exportType": "dashboards",
    "config": {
        "layoutVersion": 2,
        "dashboards": [
            {"id": "lst-dash", "name": "Listing groups", "path": "/listing-groups", "order": 0, "revision": 1, "settings": SETTINGS,
             "tabs": [
                 # Pictures at another website: one copied in, one removed.
                 {"id": "lst-t-copied", "name": "Copied", "order": 0, "iconUrl": COPIED_ICON, "root": {"columns": 24, "children": [
                     # A colour written with capitals (as an import from another dashboard app keeps it).
                     tile("lst-capitals", "Capitals", "medium", 0, 0, color="#B91C1C"),
                 ]}},
                 {"id": "lst-t-removed", "name": "Removed", "order": 1, "iconUrl": OUTSIDE_ICON, "root": {"columns": 24, "children": [
                     # A colour background on a folder, which only a file edited by hand holds: removed and listed, whether the
                     # folder has a colour of its own or not.
                     folder("lst-f-behind", "Colour behind", "medium", "medium", "expanded", kids("lst-f-behind-k", 2), 0, 0, 6, 4,
                            background={"type": "color", "value": "#0f766e"}),
                     folder("lst-f-own", "Own colour", "medium", "medium", "expanded", kids("lst-f-own-k", 2), 6, 0, 6, 4,
                            color="#9333ea", background={"type": "color", "value": "#ca8a04"}),
                 ]}},
             ]},
        ],
    },
}

v2_listing = {
    "dashboards": [
        {"id": "v2-lst", "name": "V2 listing", "path": "/v2-listing", "order": 0,
         "tabs": [
             {"id": "v2-lst-t1", "name": "Copied", "order": 0, "iconUrl": COPIED_ICON, "groups": [
                 group("v2-lst-g1", "Capitals", [entry("Capitals", "medium", color="#BE123C")], 0),
             ]},
             {"id": "v2-lst-t2", "name": "Removed", "order": 1, "iconUrl": OUTSIDE_ICON, "groups": [
                 group("v2-lst-g2", "Plain", entries(1), 0),
             ]},
         ]},
    ],
}

os.makedirs(OUT, exist_ok=True)
for name, doc in [("v3-layouts.json", v3), ("v2-layouts.json", v2), ("v3-listing.json", v3_listing),
                  ("v2-listing.json", v2_listing), ("listing-pictures.json", pictures)]:
    with open(os.path.join(OUT, name), "w") as f:
        json.dump(doc, f, indent=1)
        f.write("\n")
s = json.dumps([v2, v3, v2_listing, v3_listing])
assert '"statusCheck"' not in s and '"showStatus"' not in s
print("ok")
