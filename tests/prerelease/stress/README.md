# Stress test (manual)

Synthetic data and scripts used to stress HOPS 3.0.0 at the
[limits](../../../USER_GUIDE.md#limits) of a dashboard. Not part of the
Playwright suite; run by hand against a **throwaway** HOPS on its own
empty data directory — never dev or prod.

The scripts expect a throwaway on `http://127.0.0.1:18200` whose admin
password is `stress-test-pw-3000` (`client.py` sets it on first sign-in,
in place of the first password). To point elsewhere, change `BASE` in `client.py`
and `browser.cjs`, and `baseURL` in `edit.cjs` and `edit2.cjs`. `reports.cjs` takes
the address when you start it.

| File | What it does |
|------|--------------|
| `gen.py OUT` | The big set: Stress Test (≈4,990 items, 40 tabs), Stress Tabs (200 tabs), Stress Deep (12 levels), as v3 export files |
| `gen_many.py OUT N` | N dashboards of 1,000 items each, one export file per dashboard |
| `gen_v2.py OUT` | 20 v2-format dashboards (80,000 entries) for the v2 → v3 upgrade test |
| `client.py` | Small API client (sign-in, CSRF, uploads) used by the Python steps |
| `step3.py` | Save, stale-revision save, export, re-import, reports, backup and restore on the big dashboard |
| `browser.cjs SHOTS` | Opens every tab, the 200-tab and deep dashboards, edit mode, save, and the Settings reports |
| `edit.cjs SHOTS`, `edit2.cjs SHOTS` | Heavy editing: multi-select, delete, undo/redo, 150 duplicates |
| `reports.cjs ADDRESS SLOWDOWN` | Times the **Duplicates** and **Blocked status checks** pages of Settings. Without an address it uses `http://127.0.0.1:18210` instead; the slowdown (such as `4`, for a processor 4 times slower) can be left out |

Import the generated files with **Settings › Dashboards › Import**, or
`POST /api/config/import` (multipart field `file`, with a real
Content-Type). Run the `.cjs` scripts from this directory so they find
Playwright in `../node_modules`.

Note: the generators write `"transition": "fade"` on backgrounds, the
same unknown value the Sample shipped in 3.0.0 (see the 3.0.1 notes).
