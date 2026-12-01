package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

// Check database's finding for link tiles with no address (owner, 2026-11-29, word for word: "it should
// stay as a link with empty address, but should be identified by validation/dbcheck that it is an
// inconsistency"). The Check database screen shows it in a later phase (3.x / 4.1).
//
// "Couldn't check" is never "none found" (R2): a read that fails is an error, not an empty list.

// Checkable reports whether the checker could ever probe a tile: a link tile with an address. A note, a
// script tile (it runs a script on a computer, nothing to probe) and a link with no address never are,
// whatever their setting. Twin of the browser's isCheckableTile (frontend/src/lib/editor/statusChecks.ts);
// shared cases: backend/internal/store/testdata/checkable_tile_cases.json.
func Checkable(it *Item) bool {
	return it != nil && it.Kind == KindLink && it.Link != nil && it.Link.URL != ""
}

// NoAddress is one link tile with no address, and where it is.
type NoAddress struct {
	ItemID    string
	Name      string
	Dashboard string   // the dashboard's name
	Tab       string   // the tab's name
	Folders   []string // the folders it is inside, outermost first
}

// Words is the finding in plain words: the tile and its place, dashboard › tab › folders.
func (n NoAddress) Words() string {
	place := append([]string{nameOr(n.Dashboard), nameOr(n.Tab)}, n.Folders...)
	return fmt.Sprintf("The tile %q (%s) has no address", nameOr(n.Name), strings.Join(place, " › "))
}

// LinksWithNoAddress lists every link tile with no address, in dashboard, tab and tile order.
func LinksWithNoAddress(ctx context.Context, db *sql.DB) ([]NoAddress, error) {
	type node struct {
		name, tab, parent string
		position          int
	}
	nodes := map[string]node{}
	rows, err := db.QueryContext(ctx, `SELECT id, name, coalesce(tab_id, ''), coalesce(parent_folder_id, ''), position FROM items`)
	if err != nil {
		return nil, failure(checkLinksFailed, "reading the tiles and folders", err)
	}
	for rows.Next() {
		var id string
		var n node
		if err := rows.Scan(&id, &n.name, &n.tab, &n.parent, &n.position); err != nil {
			_ = rows.Close() // the scan error is the one returned
			return nil, failure(checkLinksFailed, "reading a tile or folder", err)
		}
		nodes[id] = n
	}
	if err := closeRows(rows); err != nil {
		return nil, failure(checkLinksFailed, "reading the tiles and folders", err)
	}
	type tabInfo struct {
		name, dash string
		pos, dpos  int
	}
	tabs := map[string]tabInfo{}
	rows, err = db.QueryContext(ctx, `SELECT t.id, t.name, d.name, t.position, d.position FROM tabs t JOIN dashboards d ON d.id = t.dashboard_id`)
	if err != nil {
		return nil, failure(checkLinksFailed, "reading the tabs", err)
	}
	for rows.Next() {
		var id string
		var t tabInfo
		if err := rows.Scan(&id, &t.name, &t.dash, &t.pos, &t.dpos); err != nil {
			_ = rows.Close() // the scan error is the one returned
			return nil, failure(checkLinksFailed, "reading a tab", err)
		}
		tabs[id] = t
	}
	if err := closeRows(rows); err != nil {
		return nil, failure(checkLinksFailed, "reading the tabs", err)
	}
	rows, err = db.QueryContext(ctx, `SELECT item_id FROM link_tiles WHERE url IS NULL`)
	if err != nil {
		return nil, failure(checkLinksFailed, "reading the link tiles", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close() // the scan error is the one returned
			return nil, failure(checkLinksFailed, "reading a link tile", err)
		}
		ids = append(ids, id)
	}
	if err := closeRows(rows); err != nil {
		return nil, failure(checkLinksFailed, "reading the link tiles", err)
	}
	type found struct {
		NoAddress
		key []int
	}
	var out []found
	for _, id := range ids {
		n := nodes[id]
		f := found{NoAddress: NoAddress{ItemID: id, Name: n.name}}
		path := []int{n.position}
		for cur, depth := n, 0; ; depth++ {
			if cur.tab != "" {
				t := tabs[cur.tab]
				f.Dashboard, f.Tab = t.dash, t.name
				path = append([]int{t.dpos, t.pos}, path...)
				break
			}
			parent, ok := nodes[cur.parent]
			if !ok || depth > MaxNestingDepth+1 {
				break // a broken chain: Check database's own rules name it; the tile is still listed
			}
			f.Folders = append([]string{nameOr(parent.name)}, f.Folders...)
			path = append([]int{parent.position}, path...)
			cur = parent
		}
		f.key = path
		out = append(out, f)
	}
	sort.SliceStable(out, func(a, b int) bool {
		ka, kb := out[a].key, out[b].key
		for i := 0; i < len(ka) && i < len(kb); i++ {
			if ka[i] != kb[i] {
				return ka[i] < kb[i]
			}
		}
		return len(ka) < len(kb)
	})
	res := make([]NoAddress, len(out))
	for i, f := range out {
		res[i] = f.NoAddress
	}
	return res, nil
}

const checkLinksFailed = "couldn't check the link tiles. Try again; if it keeps happening, restart HOPS from Settings › Global settings"
