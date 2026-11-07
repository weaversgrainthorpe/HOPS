# push_below_cases.json

THE tab push rule (ruling K, 2026-11-07), shared by the Go test
(`configdoc/foldergrow_test.go`, `pushAside` — used by `GrowFolderMinimums`, the
upgrade's B3 and the import fallback) and the frontend test
(`frontend/src/lib/editor/treeOps.test.ts`, `pushAside` — every editor push).
Both implementations must pass every case.

Each case: a 48-column tab's placed `kids` (`{id, x, y, w, h}`), the `mover`
(its own cells are vacated; `null` = nothing is moving, e.g. an insert), the
`target` placement, and `want`: exactly the items that move and where they go.
Rule: each item the target overlaps goes directly below it (its top = the
target's bottom, its own x, same size); whatever it then overlaps is pushed down
below it (cascade); items settle top-down, ties in reading order.
