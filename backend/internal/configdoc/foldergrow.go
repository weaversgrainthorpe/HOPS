package configdoc

import (
	"fmt"
	"math"
	"sort"
)

// FolderGrowth records one tab-level folder whose stored open box was below
// its minimum (FolderMinCellsOf) and was enlarged on import. Never silent:
// the import result lists every one.
type FolderGrowth struct {
	DashboardID string
	TabID       string
	// TabName is the tab's name when the folder grew ("Untitled" for none): an import gives clashing tabs new ids
	// afterwards, so its line names the tab by this, never by a TabID that may be gone.
	TabName    string
	FolderID   string
	FolderName string
	OldW, OldH int
	NewW, NewH int
	// Moved is each neighbour pushed down to make room for the folder, at its new place: never moved
	// without being listed.
	Moved []MovedItem
}

// MovedItem is a tab-level item a folder's growth pushed down, with its new x and y.
type MovedItem struct {
	ID, Name string
	Kind     string // the item's kind (ItemKindOf: "link", "folder", "note", "script")
	X, Y     int
}

// ItemKindOf is the kind of item node n is, as HOPS names it: "folder", "note", "script" (an SSH script tile) or
// "link" (any other tile). A note and a script tile are stored as "kind": "tile" with their "type" (review 3.6c list
// fixes, M3); the store's converter reads an item's kind by this one rule too.
func ItemKindOf(n Obj) string {
	kind, _ := n["kind"].(string)
	typ, _ := n["type"].(string)
	switch {
	case kind == "folder":
		return "folder"
	case typ == "note":
		return "note"
	case typ == "sshScript":
		return "script"
	}
	return "link"
}

// String is g for the log (grid numbers are fine there; no reader sees them).
func (g FolderGrowth) String() string {
	name := g.FolderName
	if name == "" {
		name = "Untitled"
	}
	return fmt.Sprintf("Folder %q was smaller than it can be drawn (%d×%d); it was enlarged to %d×%d", trunc(name), g.OldW, g.OldH, g.NewW, g.NewH)
}

// GrowFolderMinimums enlarges, in place, every tab-level folder of dashboard d
// whose open box is below its minimum (FolderMinCellsOf — which already counts
// every nested folder's contents size), pushing the neighbours it now overlaps
// down by the editor's push rule (pushAside, ruling K: directly below the
// grown folder, what is below pushed down after it). It returns each folder it grew. Placements that are not whole
// numbers, or a minimum wider than the tab, are left as they are for the
// verifier to refuse with the reason.
func GrowFolderMinimums(d Obj) []FolderGrowth {
	var out []FolderGrowth
	dashID, _ := d["id"].(string)
	tabs, _ := d["tabs"].([]any)
	for _, t := range tabs {
		tm, _ := t.(Obj)
		root, _ := tm["root"].(Obj)
		kids, _ := root["children"].([]any)
		for fi, k := range kids {
			f, _ := k.(Obj)
			if f == nil || f["kind"] != "folder" {
				continue
			}
			x, y, w, h, ok := intRect(f["placement"])
			if !ok {
				continue
			}
			mw, mh := FolderMinCellsOf(f)
			if (w >= mw && h >= mh) || mw > RootColumns {
				continue
			}
			nw, nh := max(w, mw), max(h, mh)
			nx := min(x, RootColumns-nw)
			setRect(f, nx, y, nw, nh)
			var moved []MovedItem
			for _, i := range pushAside(kids, fi, [4]int{nx, y, nw, nh}) {
				n := kids[i].(Obj)
				id, _ := n["id"].(string)
				nm, _ := n["name"].(string)
				mx, my, _, _, _ := intRect(n["placement"])
				moved = append(moved, MovedItem{ID: id, Name: nm, Kind: ItemKindOf(n), X: mx, Y: my})
			}
			tabID, _ := tm["id"].(string)
			tabName, _ := tm["name"].(string)
			if tabName == "" {
				tabName = "Untitled"
			}
			fid, _ := f["id"].(string)
			name, _ := f["name"].(string)
			out = append(out, FolderGrowth{DashboardID: dashID, TabID: tabID, TabName: tabName, FolderID: fid, FolderName: name,
				OldW: w, OldH: h, NewW: nw, NewH: nh, Moved: moved})
		}
	}
	return out
}

// intRect is a placement's whole-number x, y, w, h.
func intRect(p any) (x, y, w, h int, ok bool) {
	pm, _ := p.(Obj)
	if pm == nil {
		return 0, 0, 0, 0, false
	}
	var v [4]int
	for i, key := range []string{"x", "y", "w", "h"} {
		n, isNum := numberValue(pm[key])
		if !isNum || n != math.Trunc(n) || math.Abs(n) > 1e6 {
			return 0, 0, 0, 0, false
		}
		v[i] = int(n)
	}
	return v[0], v[1], v[2], v[3], true
}

func setRect(n Obj, x, y, w, h int) {
	p, _ := n["placement"].(Obj)
	np := Obj{}
	for k, v := range p {
		np[k] = v
	}
	np["x"], np["y"], np["w"], np["h"] = x, y, w, h
	n["placement"] = np
}

func rectsOverlap(a, b [4]int) bool {
	return a[0] < b[0]+b[2] && b[0] < a[0]+a[2] && a[1] < b[1]+b[3] && b[1] < a[1]+a[3]
}

// pushAside moves the placed siblings of mover (mover < 0: none) that
// overlap target, by THE tab push rule (ruling K; twin of treeOps.ts
// pushAside; shared cases: backend/internal/configdoc/testdata/push_below_cases.json): each goes
// directly below the target (its top = the target's bottom, its own x, same
// size), and whatever it then overlaps is pushed down below it, and so on
// (cascade). Items settle top-down, ties in reading order (y, x, index); a
// settled item never moves again and a pushed one only moves down, so the
// result never overlaps and the reading order is kept. It answers the index of each sibling it moved, in
// the tab's order.
func pushAside(kids []any, mover int, target [4]int) []int {
	boxes := make([][4]int, len(kids))
	placed := make([]bool, len(kids))
	for i, k := range kids {
		n, _ := k.(Obj)
		if n == nil {
			continue
		}
		x, y, w, h, ok := intRect(n["placement"])
		boxes[i], placed[i] = [4]int{x, y, w, h}, ok
	}
	after := PushBelow(boxes, placed, mover, target)
	var moved []int
	for i, k := range kids {
		if placed[i] && i != mover && after[i] != boxes[i] {
			p := after[i]
			setRect(k.(Obj), p[0], p[1], p[2], p[3])
			moved = append(moved, i)
		}
	}
	return moved
}

// PushBelow is THE tab push rule (pushAside) on plain boxes, for callers that hold the tab's items in another form
// (the store's model): boxes are the tab-level items' x, y, w, h (placed[i] false: not on the grid, left alone),
// mover the one being placed at target (-1: none). The answer is every box after the push, in the same order;
// only pushed ones differ.
func PushBelow(boxes [][4]int, placed []bool, mover int, target [4]int) [][4]int {
	type other struct {
		i     int
		p     [4]int
		order int
	}
	out := append([][4]int(nil), boxes...)
	var others []*other
	for i := range boxes {
		if !placed[i] || i == mover {
			continue
		}
		others = append(others, &other{i: i, p: boxes[i]})
	}
	sort.SliceStable(others, func(a, b int) bool {
		pa, pb := others[a].p, others[b].p
		if pa[1] != pb[1] {
			return pa[1] < pb[1]
		}
		if pa[0] != pb[0] {
			return pa[0] < pb[0]
		}
		return others[a].i < others[b].i
	})
	for k, o := range others {
		o.order = k
	}
	settled := [][4]int{target}
	done := map[*other]bool{}
	pending := map[*other][4]int{}
	pushBelow := func(by [4]int) {
		for _, o := range others {
			if done[o] {
				continue
			}
			cur, ok := pending[o]
			if !ok {
				cur = o.p
			}
			if !rectsOverlap(cur, by) {
				continue
			}
			cur[1] = max(cur[1], by[1]+by[3])
			pending[o] = cur
		}
	}
	pushBelow(target)
	for len(pending) > 0 {
		var next *other
		for o, p := range pending {
			if next == nil {
				next = o
				continue
			}
			q := pending[next]
			if p[1] < q[1] || (p[1] == q[1] && o.order < next.order) {
				next = o
			}
		}
		p := pending[next]
		delete(pending, next)
		for moved := true; moved; {
			moved = false
			for _, s := range settled {
				if rectsOverlap(p, s) {
					p[1] = s[1] + s[3]
					moved = true
					break
				}
			}
		}
		settled = append(settled, p)
		done[next] = true
		out[next.i] = p
		pushBelow(p)
	}
	return out
}

// GrowFolderHolding grows the tab-level folder of tab root `root` that holds folderID (or is it) to its
// minimum when items added to it raised that minimum, pushing the neighbours it now overlaps below it by
// the editor's push rule (pushAside). Used where a refusal for room is not allowed (a discovery promote);
// it never refuses. A placement that is not whole numbers, or a minimum wider than the tab, is left for the
// verifier to refuse with the reason (a visible 400, never stored undersized).
func GrowFolderHolding(root Obj, folderID string) {
	kids, _ := root["children"].([]any)
	for fi, k := range kids {
		f, _ := k.(Obj)
		if f == nil || f["kind"] != "folder" || !folderHolds(f, folderID) {
			continue
		}
		x, y, w, h, ok := intRect(f["placement"])
		if !ok {
			return
		}
		mw, mh := FolderMinCellsOf(f)
		if (w >= mw && h >= mh) || mw > RootColumns {
			return
		}
		nw, nh := max(w, mw), max(h, mh)
		nx := max(0, min(x, RootColumns-nw))
		setRect(f, nx, y, nw, nh)
		pushAside(kids, fi, [4]int{nx, y, nw, nh})
		return
	}
}

func folderHolds(f Obj, folderID string) bool {
	if f["id"] == folderID {
		return true
	}
	content, _ := f["content"].(Obj)
	kids, _ := content["children"].([]any)
	for _, k := range kids {
		if km, ok := k.(Obj); ok && km["kind"] == "folder" && folderHolds(km, folderID) {
			return true
		}
	}
	return false
}
