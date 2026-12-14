package store

import (
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Phase 3.9 b12j (R17): an import never stores an address a save would refuse. A file's tile addresses and away
// addresses get the save's own rule (tileAddressRefused, the one checker.link uses), whatever kind of file they came
// in (an export of this HOPS, a 3.x export, HOPS 2's dashboards, and the HOPS 2 dashboards a Homer, Dashy or Heimdall
// file is made into); what it refuses is left out before the save and listed, in the preview and in the result, as
// the old import did (Task 151): a tile whose address HOPS can't open is left out; an away address HOPS can't open is
// taken off its tile, which comes in with its main address. A tile with no address stays so (owner, 2026-11-29), as
// the HOPS the file came from had it (keepNoAddress). Picture addresses are not this file's: an older file's go
// through the door, as an upload's do, and one that isn't a picture is removed and listed (import_pictures.go); an
// export of this HOPS points at pictures by key or by its own lists, never by address (pointHere).

// tileLeftOutForAddress: node, a tile of an older file in the current form, is a tile the import leaves out for its
// address (leaveOutRefusedAddresses, after the conversion, by the same rule). Its pictures are never fetched
// (outsideOfDashboards) and never brought in (the conversion's leavesOutRefusedTiles), so a tile that isn't brought
// in adds nothing to Settings › Icons and nothing to the counts. An address that is blank or only spaces is a tile with
// nothing to open, which released 3.x allows: the conversion makes it no address (converter.link), so
// leaveOutRefusedAddresses keeps the tile, and so its pictures come in with it (phase 3.9 b13f).
func tileLeftOutForAddress(node configdoc.Obj) bool {
	if configdoc.ItemKindOf(node) != KindLink {
		return false
	}
	u, _ := node["url"].(string)
	return strings.TrimSpace(u) != "" && tileAddressRefused(u)
}

// leavesOutRefusedTiles is the OldPictures of an import (and its preview): the conversion brings in no picture for a
// tile tileLeftOutForAddress says is left out. The upgrade's pictures don't have it: it keeps every tile.
type leavesOutRefusedTiles interface{ leavesOutRefusedTiles() }

// ImportAddresses is every tile address and away address an import left out, in the file's order.
type ImportAddresses struct {
	Tiles []AddressLeftOut // tiles left out: their address can't be opened
	Away  []AddressLeftOut // away addresses taken off their tiles
	// Dashboards: how many dashboards the import read (a line names a tile's dashboard only when there is more than
	// one).
	Dashboards int
}

// AddressLeftOut is one tile, or one tile's away address, an import left out.
type AddressLeftOut struct {
	Dashboard string // its dashboard's name in the file
	Tile      string // the tile's name in the file
	Address   string // the address left out, as the file has it
}

// leaveOutRefusedAddresses takes out of d (a dashboard just read from a file) every tile whose address a save would
// refuse, and every away address a save would refuse, adding each to out. It returns the ids of the tiles it left out.
func leaveOutRefusedAddresses(d *Dashboard, out *ImportAddresses) (gone map[string]bool) {
	gone = map[string]bool{}
	out.Dashboards++
	var walk func(items []*Item) []*Item
	walk = func(items []*Item) []*Item {
		kept := items[:0:0]
		for _, it := range items {
			if it == nil {
				kept = append(kept, it) // the save refuses it, in its own words
				continue
			}
			if it.Folder != nil {
				it.Folder.Items = walk(it.Folder.Items)
			}
			if l := it.Link; l != nil {
				if tileAddressRefused(l.URL) {
					out.Tiles = append(out.Tiles, AddressLeftOut{Dashboard: d.Name, Tile: it.Name, Address: l.URL})
					gone[it.ID] = true
					continue
				}
				if tileAddressRefused(l.AwayURL) {
					out.Away = append(out.Away, AddressLeftOut{Dashboard: d.Name, Tile: it.Name, Address: l.AwayURL})
					l.AwayURL = ""
				}
			}
			kept = append(kept, it)
		}
		return kept
	}
	for _, t := range d.Tabs {
		if t != nil {
			t.Items = walk(t.Items)
		}
	}
	return gone
}

// leaveOutConverted leaves out of an older file's converted dashboards every tile whose address a save would refuse
// (leaveOutRefusedAddresses), and takes out of the conversion's changes the lines about those tiles, before any line
// is made from them (phase 3.9 b12o; review 3.6c list r12, R12-2): a tile that isn't brought in has only its own line,
// and a picture only it used is one nothing you imported uses (picturesOnlyLeftOut).
func leaveOutConverted(ds []*Dashboard, out *ImportAddresses, changes []Change) (kept []Change) {
	left := map[string]bool{}
	for _, d := range ds {
		for id := range leaveOutRefusedAddresses(d, out) {
			left[id] = true
		}
	}
	for _, c := range changes {
		switch c.Place.Kind {
		case "", PlaceDashboard, PlaceTab:
		default:
			if left[c.ID] {
				continue
			}
		}
		kept = append(kept, c)
	}
	return kept
}

// picturesOnlyLeftOut is the file names of the file's own pictures (pics) that only tiles the import left out for
// their address showed (left, leftOutTilePictures'): the conversion never asked for them (asked), so nothing imported
// uses them, and they are said as the pictures nothing imported uses are (Imported.PicturesUnused).
func picturesOnlyLeftOut(pics filePictures, left, asked map[string]bool) []string {
	var only []string
	for r := range pics {
		if ref := strings.TrimSpace(r); left[ref] && !asked[ref] {
			only = append(only, r)
		}
	}
	return pictureFileNames(only)
}

// leftOutTilePictures is the icon pictures (trimmed) the tiles of doc (an older file's dashboards, any released form)
// that the import leaves out for their address would show (tileLeftOutForAddress; configdoc.IconHidden, the
// conversion's rule).
func leftOutTilePictures(doc configdoc.Obj) (map[string]bool, error) {
	clone, err := cloneDoc(doc)
	if err != nil {
		return nil, err
	}
	current, _, err := CurrentForm(clone)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	configdoc.Walk(current, func(_, _ configdoc.Obj, _ []configdoc.Obj, node configdoc.Obj) bool {
		if tileLeftOutForAddress(node) && !configdoc.IconHidden(node, true) {
			if s, _ := node["iconUrl"].(string); strings.TrimSpace(s) != "" {
				out[strings.TrimSpace(s)] = true
			}
		}
		return true
	})
	return out, nil
}
