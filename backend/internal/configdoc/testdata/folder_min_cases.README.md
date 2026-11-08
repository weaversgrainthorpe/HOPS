# folder_min_cases.json

THE open-folder minimum table, shared by the Go test
(`configdoc/foldermin_test.go`, `FolderMinCells` / `LargestContentSize`) and the
frontend test (`frontend/src/lib/layout/folderMin.test.ts`, `minOpenFolderCells` /
`largestContentSize` / `folderMinCells`). Both implementations must pass every case.

- `minOpen`: the smallest open box, in tab cells `{w, h}`, for one contents size:
  ONE item at that size plus, in height, 4 rows for its bar (40 px), the
  tab-height allowance (24 px: one constant for every shape, Rounded included, so
  there is no shape parameter), border and padding (18 px) and the page bar
  (32 px) — 114 px, which fits 3 reference cells (38 px, a 1920 px screen's
  1856 px canvas over 48 columns, floored) with no slack, so 4 rows are kept:
  3.1's 2 rows doubled. In width, the item plus the padding at the narrowest
  16 px cell (span + 2). Small 4×6, Small+ 5×7, Medium 6×8, Medium+ 8×10,
  Large 10×12: the doubled 3.1 minima for Small, Medium and Large. `null` or an
  unknown size is drawn as Medium.
- `folders`: a folder node; `largest` is the largest item size a level of it must
  hold, over it and every folder inside it: a one-size folder (itemSizing missing or
  "one") its contents size (its items' own sizes do not count); an own-size folder
  (itemSizing "own") its largest item's own size, or its contents size when empty.
  `min` is its minimum (ruling E, `FolderMinCellsOf` / `folderMinCells`): the chrome
  (2 across, 4 down) around one of its largest items each way, where a folder inside
  counts as ONE inner chrome cell each way around its own items' room, recursively — so
  each level of nesting adds one cell each way — and is never narrower than its title
  bar needs (batch D2: 11 cells, `innerBarMinCells` / `NESTED_BAR_MIN_CELLS`: its name's
  readable minimum, the navigator's "‹ current ›", its close and one note at the
  narrowest 16 px cell). So `a sub-folder's size counts` is 11 + 2 across, Medium plus
  one level down: 13×9.
