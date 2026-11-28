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
//     is left that size (Task 41)                   ← verify.go checkFolderMinimums, keptSmall;
//                                                     layout.go FolderMinCellsOf
//   - at most 200 pictures in a slideshow           ← design §2.5 (slideshow_pictures.position);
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
// than its title bar. Empty: one item of its contents size. Twin of configdoc's itemsMinCells (a Go
// copy for the model, until configdoc goes in phase 3.12) and of geometry.ts itemsMinCells; shared
// cases: backend/internal/configdoc/testdata/folder_min_cases.json.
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
// around the room its items need. Twin of configdoc.FolderMinCellsOf; shared cases:
// backend/internal/configdoc/testdata/folder_min_cases.json.
func FolderMinCells(f *Item) (w, h int) {
	iw, ih := folderItemsMin(f, 0)
	return iw + minWidthPadCells, ih + configdoc.MinHeightChromeCells
}

// box is a tab-level item's cells.
type box struct {
	it         *Item
	x, y, w, h int
}

// checkLayout checks the layout rules above. kept is the stored open box of each tab-level folder (by
// id), for the Task 41 rule; nil for a dashboard with nothing stored.
func checkLayout(d *Dashboard, c *checker, kept map[string]Placement) {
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
		c.add(w, "its box needs both a width and a height")
		return box{}, false
	}
	switch {
	case it.Folder != nil:
		if p.W == 0 {
			c.add(w, "a folder on a tab needs its open box (a width and a height)")
			return box{}, false
		}
		b.w, b.h = p.W, p.H
	case p.W != 0:
		if it.Note == nil {
			c.add(w, "a tile's box is its size's square (%d×%d); only a note may be wider", span, span)
			return box{}, false
		}
		if p.W <= span {
			c.add(w, "a note with its own box must be wider than its size's square (%d×%d)", span, span)
			return box{}, false
		}
		b.w, b.h = p.W, p.H
	}
	if b.x < 0 || b.y < 0 || b.w < 1 || b.h < 1 || b.x+b.w > RootColumns {
		c.add(w, "it doesn't fit inside the tab's %d columns (it starts at column %d and is %d wide)", RootColumns, b.x+1, b.w)
		return box{}, false
	}
	return b, true
}

// checkOverlaps: tab-level items never overlap (at most three overlaps are named).
func checkOverlaps(t *Tab, boxes []box, c *checker) {
	reported := 0
	for i := 0; i < len(boxes) && reported < 3; i++ {
		a := boxes[i]
		for j := i + 1; j < len(boxes) && reported < 3; j++ {
			b := boxes[j]
			if a.x < b.x+b.w && b.x < a.x+a.w && a.y < b.y+b.h && b.y < a.y+a.h {
				c.add(itemWhere(t, a.it), "it overlaps the %s %q; move one of them", kindWord(b.it.Kind), nameOr(b.it.Name))
				reported++
			}
		}
	}
}

// checkOneOpen: at most one folder open directly inside a folder.
func checkOneOpen(t *Tab, f *Item, c *checker) {
	first := ""
	for _, k := range f.Folder.Items {
		if k == nil || k.Folder == nil || !k.Folder.Open {
			continue
		}
		if first == "" {
			first = nameOr(k.Name)
			continue
		}
		c.add(itemWhere(t, f), "it has more than one folder open inside it (%q and %q); only one can be open", first, nameOr(k.Name))
		return
	}
}

// checkFolderMinimum: a tab-level folder's open box is at least its minimum, in configdoc's words,
// unless it was stored at that same box (Task 41: refused only when this save made it so).
func checkFolderMinimum(t *Tab, f *Item, c *checker, kept map[string]Placement) {
	p := f.Placement
	if p.W == 0 {
		return
	}
	mw, mh := FolderMinCells(f)
	if p.W >= mw && p.H >= mh {
		return
	}
	if k, ok := kept[f.ID]; ok && k.W == p.W && k.H == p.H {
		return
	}
	c.add(itemWhere(t, f), "%s", fmt.Sprintf("it is too small for what's in it (%d×%d; it needs at least %d×%d). Make it bigger, "+
		"or open the dashboard, click the pencil (top right), then right-click the folder's title and choose Fit to contents",
		p.W, p.H, mw, mh))
}
