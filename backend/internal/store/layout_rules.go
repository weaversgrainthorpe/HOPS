package store

import (
	"fmt"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The layout rules the database can't hold (design §2.3), checked on the model before a save. Each is
// a COPY of a rule configdoc/verify.go checks on today's JSON document (phase 1.3c): configdoc is
// still in use and is not changed; its copies go with it in phase 3.12. Where each came from:
//   - inside the 48 columns, whole cells           ← verify.go checkTabPlacement
//   - a tile's box is its size's square, unless a
//     note wider than that (a wide note)            ← verify.go checkTabPlacement, IsWideNote
//   - tab-level items never overlap                 ← verify.go checkOverlaps
//   - a tab-level folder has an open box; an item
//     inside a folder has no place of its own       ← verify.go checkContainer (and design §2.3:
//                                                     open_w set exactly when items.tab_id is set)
//   - at most one open folder inside any folder     ← verify.go checkOneOpen
//   - a tab-level folder's open box is at least its
//     minimum, unless it was stored that size and
//     is left that size, with a minimum this save
//     didn't raise (Task 41, Task 32)               ← verify.go checkFolderMinimums, keptSmall;
//                                                     layout.go FolderMinCellsOf
//   - at most 200 backgrounds in a slideshow          ← design §2.5 (slideshow_pictures.position);
//                                                     checked with the background (check.go)
//   - a folder can't be inside itself               ← a tree can't hold that; the same item twice
//                                                     is refused as an id used twice (check.go)
//   - every item's kind row exists                  ← its kind part is set (check.go)
//   - the bounds: tabs, items, nesting              ← verify.go boundsProblem (check.go)

// RootColumns is a tab's grid width, in cells (configdoc.RootColumns).
const RootColumns = configdoc.RootColumns

// sizeSpan is a size's square, in grid cells; empty is Medium. A copy of configdoc's sizeSpans.
func sizeSpan(size string) (int, bool) {
	if size == "" {
		size = "medium"
	}
	s, ok := map[string]int{"small": 2, "smallplus": 3, "medium": 4, "mediumplus": 6, "large": 8}[size]
	return s, ok
}

// spanOf is a size's square as the browser draws it: anything unknown is Medium (configdoc's sizeOf).
func spanOf(size string) int {
	if s, ok := sizeSpan(size); ok {
		return s
	}
	return 4
}

// minWidthPadCells is an open folder's padding in cells at the narrowest grid cell (configdoc's).
const minWidthPadCells = (configdoc.FolderPadPx + configdoc.MinGridCellPx - 1) / configdoc.MinGridCellPx

// folderItemsMin is the room folder f's items need when it is open, in cells: one of its largest
// items each way; a folder inside it the larger of its square and its own open minimum, never narrower
// than its title bar. Empty: one item of its contents size. Twin of geometry.ts itemsMinCells (configdoc's
// itemsMinCells is the old copy's form of the rule, until configdoc goes in phase 3.12); shared cases:
// backend/internal/store/testdata/folder_min_cases.json.
func folderItemsMin(f *Item, depth int) (w, h int) {
	if len(f.Folder.Items) == 0 {
		s := spanOf(f.Folder.ContentSize)
		return s, s
	}
	for _, k := range f.Folder.Items {
		s := spanOf(f.Folder.ContentSize)
		if f.Folder.ItemSizing == "own" {
			s = spanOf(k.Size)
		}
		iw, ih := s, s
		if k.Folder != nil && depth < 64 {
			mw, mh := folderItemsMin(k, depth+1)
			iw, ih = max(s, mw+configdoc.InnerChromeCells, configdoc.InnerBarMinCells), max(s, mh+configdoc.InnerChromeCells)
		}
		w, h = max(w, iw), max(h, ih)
	}
	return w, h
}

// FolderMinCells is the smallest open box of a tab-level folder, in cells: its padding and chrome
// around the room its items need. Twin of geometry.ts folderMinCells (configdoc.FolderMinCellsOf is the old
// copy's form); shared cases: backend/internal/store/testdata/folder_min_cases.json.
func FolderMinCells(f *Item) (w, h int) {
	iw, ih := folderItemsMin(f, 0)
	return iw + minWidthPadCells, ih + configdoc.MinHeightChromeCells
}

// KeptBox is a tab-level folder's stored open box (W×H) and the minimum it was stored with (MinW×MinH,
// FolderMinCells), for the Task 41 rule: a folder stored below its minimum may stay at that box while the save
// doesn't raise that minimum (Task 32; released 3.1's rule, configdoc keptSmall).
type KeptBox struct {
	W, H, MinW, MinH int
}

// KeptBoxOf is tab-level folder f's open box and minimum, as it is now.
func KeptBoxOf(f *Item) KeptBox {
	mw, mh := FolderMinCells(f)
	return KeptBox{W: f.Placement.W, H: f.Placement.H, MinW: mw, MinH: mh}
}

// TabFolderBoxes is every tab-level folder's open box and minimum in d (KeptBoxOf), by id.
func TabFolderBoxes(d *Dashboard) map[string]KeptBox {
	out := map[string]KeptBox{}
	for _, t := range d.Tabs {
		for _, it := range t.Items {
			if it != nil && it.Folder != nil && it.Placement != nil {
				out[it.ID] = KeptBoxOf(it)
			}
		}
	}
	return out
}

// box is a tab-level item's cells.
type box struct {
	it         *Item
	x, y, w, h int
}

// checkLayout checks the layout rules above. kept is the stored open box and minimum of each tab-level
// folder (by id), for the Task 41 rule; nil for a dashboard with nothing stored.
func checkLayout(d *Dashboard, c *checker, kept map[string]KeptBox) {
	for _, t := range d.Tabs {
		if t == nil {
			continue
		}
		var boxes []box
		for _, it := range t.Items {
			if it == nil || it.Placement == nil {
				continue // said by the item check
			}
			if b, ok := checkPlace(t, it, c); ok {
				boxes = append(boxes, b)
			}
			if it.Folder != nil {
				checkFolderMinimum(t, it, c, kept)
			}
		}
		checkOverlaps(t, boxes, c)
	}
	d.Walk(func(t *Tab, _ []*Item, it *Item) {
		if it.Folder != nil {
			checkOneOpen(t, it, c)
		}
	})
}

// checkPlace: a tab-level item's box is whole cells inside the grid; a tile's is its size's square
// unless it is a wide note; a folder's is its open box.
func checkPlace(t *Tab, it *Item, c *checker) (box, bool) {
	w := itemWhere(t, it)
	p := it.Placement
	span := spanOf(it.Size)
	b := box{it, p.X, p.Y, span, span}
	if (p.W == 0) != (p.H == 0) {
		c.add(w, "its size on the tab is incomplete; "+reloadAndRetry, fmt.Sprintf("placement w %d, h %d", p.W, p.H))
		return box{}, false
	}
	switch {
	case it.Folder != nil:
		if p.W == 0 {
			c.add(w, "a folder on a tab needs its open size; "+reloadAndRetry, "no open box")
			return box{}, false
		}
		b.w, b.h = p.W, p.H
	case p.W != 0:
		if it.Note == nil {
			c.add(w, "a tile is always its size's square; only a note can be made wider", fmt.Sprintf("%d×%d cells", p.W, p.H))
			return box{}, false
		}
		if p.W <= span {
			c.add(w, "a note given its own width must be wider than its size", fmt.Sprintf("%d×%d cells; its size is %d", p.W, p.H, span))
			return box{}, false
		}
		b.w, b.h = p.W, p.H
	}
	if b.x < 0 || b.y < 0 || b.w < 1 || b.h < 1 || b.x+b.w > RootColumns {
		c.add(w, "it sticks out past the edge of the tab; move it in, or make it smaller",
			fmt.Sprintf("x %d, y %d, %d×%d cells, on a %d-column grid", b.x, b.y, b.w, b.h, RootColumns))
		return box{}, false
	}
	return b, true
}

// checkOverlaps: tab-level items never overlap. Three overlaps are named; the rest are counted.
func checkOverlaps(t *Tab, boxes []box, c *checker) {
	named := 0
	for i := 0; i < len(boxes); i++ {
		a := boxes[i]
		for j := i + 1; j < len(boxes); j++ {
			b := boxes[j]
			if a.x < b.x+b.w && b.x < a.x+a.w && a.y < b.y+b.h && b.y < a.y+a.h {
				if named < 3 {
					c.add(itemWhere(t, a.it), fmt.Sprintf("it overlaps the %s %q; move one of them", kindWord(b.it.Kind), nameOr(b.it.Name)),
						ruleDetail("tab-level items never overlap", fmt.Sprintf("%s at x %d, y %d, %d×%d and %s at x %d, y %d, %d×%d",
							a.it.ID, a.x, a.y, a.w, a.h, b.it.ID, b.x, b.y, b.w, b.h)))
					named++
				} else {
					c.more++
				}
			}
		}
	}
}

// checkOneOpen: at most one folder open directly inside a folder.
func checkOneOpen(t *Tab, f *Item, c *checker) {
	var first *Item
	for _, k := range f.Folder.Items {
		if k == nil || k.Folder == nil || !k.Folder.Open {
			continue
		}
		if first == nil {
			first = k
			continue
		}
		c.add(itemWhere(t, f), fmt.Sprintf("more than one folder is open inside it (%q and %q); only one can be open, so close one",
			nameOr(first.Name), nameOr(k.Name)), ruleDetail("at most one open folder inside a folder", first.ID+" and "+k.ID+" open"))
		return
	}
}

// checkFolderMinimum: a tab-level folder's open box is at least its minimum, unless it was stored at
// that same box and this save didn't raise its minimum either way (Task 41: refused only when this save made it
// so; Task 32: contents that need more room at the stored box made it so too, as released 3.1 refused it).
func checkFolderMinimum(t *Tab, f *Item, c *checker, kept map[string]KeptBox) {
	p := f.Placement
	if p.W == 0 {
		return
	}
	mw, mh := FolderMinCells(f)
	if p.W >= mw && p.H >= mh {
		return
	}
	if k, ok := kept[f.ID]; ok && k.W == p.W && k.H == p.H && mw <= k.MinW && mh <= k.MinH {
		return
	}
	// One sentence, plain words with no grid sizes (owner K2; controller, 2026-12-01): the sizes are in the detail.
	c.add(itemWhere(t, f), "it is smaller than its contents need; make it bigger (in edit mode, drag its handles, or right-click it and choose Make this folder big enough), then save again", fmt.Sprintf("%d×%d cells; the least is %d×%d", p.W, p.H, mw, mh))
}
