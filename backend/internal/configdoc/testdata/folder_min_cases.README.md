# folder_min_cases.json

THE open-folder minimum table, shared by the Go test
(`configdoc/foldermin_test.go`, `FolderMinCells` / `LargestContentSize`) and the
frontend test (`frontend/src/lib/layout/folderMin.test.ts`, `minOpenFolderCells` /
`largestContentSize` / `folderMinCells`). Both implementations must pass every case.

- `minOpen`: the smallest open box, in tab cells `{w, h}`, for one contents size: its
  bar (40 px), the tab-height allowance (24 px: one constant for every
  shape, Rounded included, so there is no shape parameter), border and padding
  (18 px), ONE item at that size and the page bar (32 px), counted at the reference
  cell (38 px, a 1920 px screen's 1856 px canvas over 48 columns, floored).
  Small 4×5, Small+ 5×6, Medium 6×7, Medium+ 8×9, Large 10×11 (widths count the padding at the narrowest 16 px cell: span + 2). `null` or an unknown size is
  drawn as Medium.
- `folders`: a folder node; `largest` is the largest contents size of it and every
  folder inside it (tiles' sizes do not count), `min` is the minimum at that size.
