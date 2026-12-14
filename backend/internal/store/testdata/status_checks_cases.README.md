# status_checks_cases.json

The status-check gate matrix, in the form the tables hold. Run by the server's
`store.CheckedTiles` test (`store/status_tiles_test.go`), the old copy's resolver
(`configdoc/statuschecks_test.go`) and the browser's `gatesAbove`
(`frontend/src/lib/editor/statusChecks.test.ts`).

A tile is checked only when the tile is On and every gate on its path is
Enabled (global, dashboard, tab, folders outermost first).

Each case: `{name, global, dashboard, tab, folders, tile, want: {on, source, sourceIdx?}}`.

- `global`: the global setting; `true` = Enabled, `false` = Disabled.
- `dashboard`: `false` = the dashboard turns checks off (`dashboards.status_checks_enabled` 0);
  `true` = it follows the global setting (empty).
- `tab`, each `folders[i]`: `false` = it stops checks (`stops_status_checks` 1); `true` = it doesn't (0).
- `folders` is outermost first: `folders[0]` is on the tab, each next one inside the one before.
- `tile`: the tile's own setting (`link_tiles.status_check`): `true` = On, `false` = Off.
- `want.source` is the level that decided: the OUTERMOST Disabled gate (`global`, `dashboard`, `tab`, `folder`)
  when one blocks the tile, otherwise `tile` (On or Off by its own setting).
- Fixed ids: dashboard `d`, tab `t`, folders `f0`..`fN` (index = position in `folders`), tile `x`.
- Expected `sourceId`: `""` for `global`, `d` / `t` / `x` for dashboard / tab / tile, and `f<sourceIdx>` for `folder`.

A wrong-typed value can't be held by the tables, so there is no "invalid" case here; the old copy's own forms
(an absent or null tile setting, a wrong type) are in `configdoc/testdata/status_checks_old_copy_cases.json`.
