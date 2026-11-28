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
	FolderID    string
	FolderName  string
	OldW, OldH  int
	NewW, NewH  int
}

// String is the import result's line for g.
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
			pushAside(kids, fi, [4]int{nx, y, nw, nh})
			tabID, _ := tm["id"].(string)
			fid, _ := f["id"].(string)
			name, _ := f["name"].(string)
			out = append(out, FolderGrowth{DashboardID: dashID, TabID: tabID, FolderID: fid, FolderName: name,
				OldW: w, OldH: h, NewW: nw, NewH: nh})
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
// result never overlaps and the reading order is kept.
func pushAside(kids []any, mover int, target [4]int) {
	type other struct {
		n     Obj
		i     int
		p     [4]int
		order int
	}
	var others []*other
	for i, k := range kids {
		n, _ := k.(Obj)
		if n == nil || i == mover {
			continue
		}
		x, y, w, h, ok := intRect(n["placement"])
		if !ok {
			continue
		}
		others = append(others, &other{n: n, i: i, p: [4]int{x, y, w, h}})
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
		setRect(next.n, p[0], p[1], p[2], p[3])
		pushBelow(p)
	}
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
