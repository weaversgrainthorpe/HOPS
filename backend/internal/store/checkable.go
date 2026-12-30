package store

// Checkable reports whether the checker could ever probe a tile: a link tile with an address. A note, a
// remote script tile (it runs a script on a computer, nothing to probe) and a link with no address never are,
// whatever their setting. The checker runs it on every link tile it reads (checkedTiles). Twin of the browser's
// isCheckableTile (frontend/src/lib/editor/statusChecks.ts); shared cases:
// backend/internal/store/testdata/checkable_tile_cases.json.
func Checkable(it *Item) bool {
	return it != nil && it.Kind == KindLink && it.Link != nil && it.Link.URL != ""
}
