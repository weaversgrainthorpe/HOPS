package api

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The import's sentences that the tables import (import_tables.go) says in the old import's words, moved here from
// import_words.go, import_addresses.go and v2_globals.go (phase 3.9 b12m) so they outlive the old copy's import code.
// picturesAddedWords stays in handlers.go: the wording guard (W1) reads it there.

const (
	// assetsUnreadable: the file's whole list of pictures couldn't be read: what shows, and what to do (review 3.6c
	// list r11, R11-4).
	assetsUnreadable = "The pictures in the file couldn't be read, so none were added. Where the file used them, tiles " +
		"show HOPS's plain icon and backgrounds show what's behind them. To use them, export the dashboards again from " +
		"the HOPS that made the file, and import that file."
	// assetsListDamaged: the file's list of the pictures it couldn't include is damaged (review 3.6c list r11, R11-4).
	assetsListDamaged = "The file's list of the pictures it couldn't include is damaged, so HOPS can't say which they " +
		"are. Where they were used, HOPS shows its plain icon, or for a background what's behind it. To find them, open " +
		"each imported dashboard and look for the plain icon; to use one, add it with Upload icons on Settings › Icons " +
		"or Upload backgrounds on Settings › Backgrounds."
	// previewAssetsUnreadable, previewListDamaged: the preview's lines, from the file alone, for its pictures as a whole
	// (review 3.6c list r13, R13-1); the import says assetsUnreadable, assetsListDamaged.
	previewAssetsUnreadable = "The pictures in the file can't be read, so the import will add none of them. To bring " +
		"them in, export the dashboards again from the HOPS that made the file, and import that file instead."
	previewListDamaged = "The file's list of the pictures it couldn't include is damaged, so HOPS can't say which are " +
		"missing. The import lists what to do."
)

// broughtInWords is the import result's sentence for the Font Awesome icons it brought in (review 3.6c list r10,
// R10-6), with its own subject (r11, R11-8). "" for none.
func broughtInWords(n int) string {
	if n == 0 {
		return ""
	}
	return "The import also brought in " + counted.Words(n, "Font Awesome icon (built into HOPS: it shows with no internet)",
		"Font Awesome icons (built into HOPS: they show with no internet)")
}

// addressLeftOut is one tile, or one tile's away address, left out of an import.
type addressLeftOut struct {
	dashboard, tile, why string
}

// addressLines are the result's lines for the tiles and away addresses left out, or none. The
// dashboard is named only when the file has more than one.
func addressLines(tiles, away []addressLeftOut, dashboards int) []string {
	label := func(l addressLeftOut) string {
		// The name in double quotes, "Untitled" for none (review 3.6c list r13, R13-4).
		name := strconv.Quote(untitled(l.tile))
		if dashboards > 1 {
			name = fmt.Sprintf("%s (on %q)", name, l.dashboard)
		}
		return name + ": " + l.why
	}
	list := func(ls []addressLeftOut) string {
		const max = 8
		var parts []string
		for _, l := range ls[:min(len(ls), max)] {
			parts = append(parts, label(l))
		}
		s := strings.Join(parts, "; ")
		if len(ls) > max {
			s += "; and " + counted.Text(len(ls)-max) + " more"
		}
		return s
	}
	var out []string
	if len(tiles) > 0 {
		out = append(out, fmt.Sprintf("Not brought in: %s with an address HOPS can't open: %s. To add one, make a tile in edit mode and give it an address HOPS can open.", countTiles(len(tiles)), list(tiles)))
	}
	if len(away) > 0 {
		out = append(out, fmt.Sprintf("Not brought in: the away address of %s, because HOPS can't open it (each tile is brought in with its main address): %s. To set one, open the tile's dialog in edit mode and use Away address.", countTiles(len(away)), list(away)))
	}
	return out
}

func countTiles(n int) string { return counted.Words(n, "tile", "tiles") }

// v2GlobalLinesByNeed is one sentence per HOPS 2 setting not carried over (store.V2SettingWords), split by what each needs from the reader (store.V2SettingNeedsNothing, from the
// branch that words it): those that need something, then those that need nothing (review 3.6c list r11, R11-3).
func v2GlobalLinesByNeed(globals []configdoc.V2Global, from store.V2SettingsFrom) (need, nothing []string) {
	need, nothing = []string{}, []string{}
	for _, g := range globals {
		line := store.V2SettingWords(g, from) + "."
		if store.V2SettingNeedsNothing(g, from) {
			nothing = append(nothing, line)
		} else {
			need = append(need, line)
		}
	}
	return need, nothing
}

// v2NothingWords is the import result's sentence for n HOPS 2 settings that need nothing (under Nothing to do; review
// 3.6c list r10, R10-2). "" for none.
func v2NothingWords(n int) string {
	if n == 0 {
		return ""
	}
	return ". " + counted.Words(n, "of HOPS 2's settings in the file has no place in HOPS 3 and changes nothing you see",
		"of HOPS 2's settings in the file have no place in HOPS 3 and change nothing you see") + "; " +
		listedBelow(n, groupNothingToDo)
}
