package store

// Phase 3.9 b12j (R17): an import never stores an address a save would refuse. A file's tile addresses and away
// addresses get the save's own rule (tileAddressRefused, the one checker.link uses), whatever kind of file they came
// in (an export of this HOPS, a 3.x export, HOPS 2's dashboards, and the HOPS 2 dashboards a Homer, Dashy or Heimdall
// file is made into); what it refuses is left out before the save and listed, in the preview and in the result, as
// the old import did (Task 151): a tile whose address HOPS can't open is left out; an away address HOPS can't open is
// taken off its tile, which comes in with its main address. A tile with no address stays so (owner, 2026-11-29), as
// the HOPS the file came from had it (keepNoAddress). Picture addresses are not this file's: an older file's go
// through the door, as an upload's do, and one that isn't a picture is removed and listed (import_pictures.go); an
// export of this HOPS points at pictures by key or by its own lists, never by address (pointHere).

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
// refuse, and every away address a save would refuse, adding each to out.
func leaveOutRefusedAddresses(d *Dashboard, out *ImportAddresses) {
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
}
