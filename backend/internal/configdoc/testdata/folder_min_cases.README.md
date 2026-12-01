# folder_min_cases.json (the old copy's own cases, until 3.12)

The open-folder minimum cases of the OLD layout copy (`configdoc`), in its old form:
run only by `configdoc/foldermin_test.go` (`FolderMinCellsOf`), and kept until phase
3.12 removes that copy. They hold one case the wire form can't express (a folder
whose content is malformed).

THE shared table, run by both the model's Go copy and the browser, is the wire-form
`backend/internal/store/testdata/folder_min_cases.json`; its conventions and the rule
in words are in `backend/internal/store/testdata/folder_min_cases.README.md`.
