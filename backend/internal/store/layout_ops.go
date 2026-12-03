package store

import "github.com/weaversgrainthorpe/HOPS/internal/configdoc"

// Layout operations on the model, for the changes the server makes itself (Move to, Copy to, Discovery's Add):
// where an item lands on a tab, and a folder growing to hold what was added. The push rule itself is configdoc's
// one Go copy (configdoc.PushBelow, with its shared cases there), called with the model's boxes, never copied here.

// SizeSpan is a size's square in grid cells (empty is Medium); false for a size HOPS doesn't know.
func SizeSpan(size string) (int, bool) { return sizeSpan(size) }

// TabSpan is the w×h cells item it takes when it lands on a tab: a tile its size's square; a wide note its own
// box; a folder its open box when it has one, else (coming out of a folder) its size × 3 wide and × 2 high, raised
// each way to its minimum. false: its size is one HOPS doesn't know (the save's check refuses it). Twin of geometry.ts
// tabSpan and defaultFolderBox; shared cases: backend/internal/store/testdata/tab_span_cases.json.
func TabSpan(it *Item) (w, h int, ok bool) {
	s, ok := sizeSpan(it.Size)
	if !ok {
		return 0, 0, false
	}
	p := it.Placement
	switch {
	case it.Folder != nil:
		if p != nil && p.W >= 1 && p.H >= 1 {
			return p.W, p.H, true
		}
		mw, mh := FolderMinCells(it)
		return max(3*s, mw), max(2*s, mh), true
	case it.Note != nil && p != nil && p.W > s && p.H >= 1: // a wide note (Task 108): wider than its size's square
		return p.W, p.H, true
	}
	return s, s, true
}

// GrowFolderHolding grows the tab-level folder of tab t that holds folderID (or is it) to its minimum when what
// was added to it raised that minimum, pushing the items it now overlaps directly below it (the editor's push
// rule). It never refuses for room: a minimum wider than the tab is left for the save's check to refuse with its
// reason, never stored undersized.
func GrowFolderHolding(t *Tab, folderID string) {
	for fi, f := range t.Items {
		if f == nil || f.Folder == nil || f.Placement == nil || f.Placement.W == 0 || !folderHolds(f, folderID) {
			continue
		}
		p := f.Placement
		mw, mh := FolderMinCells(f)
		if (p.W >= mw && p.H >= mh) || mw > RootColumns {
			return
		}
		nw, nh := max(p.W, mw), max(p.H, mh)
		nx := max(0, min(p.X, RootColumns-nw))
		boxes := make([][4]int, len(t.Items))
		placed := make([]bool, len(t.Items))
		for i, it := range t.Items {
			if it == nil || it.Placement == nil {
				continue
			}
			w, h, ok := TabSpan(it)
			if !ok {
				continue
			}
			boxes[i], placed[i] = [4]int{it.Placement.X, it.Placement.Y, w, h}, true
		}
		target := [4]int{nx, p.Y, nw, nh}
		p.X, p.W, p.H = nx, nw, nh
		for i, b := range configdoc.PushBelow(boxes, placed, fi, target) {
			if placed[i] && i != fi && b != boxes[i] {
				t.Items[i].Placement.Y = b[1]
			}
		}
		return
	}
}

// folderHolds: folder f is folderID or holds it, at any depth.
func folderHolds(f *Item, folderID string) bool {
	if f.ID == folderID {
		return true
	}
	for _, k := range f.Folder.Items {
		if k != nil && k.Folder != nil && folderHolds(k, folderID) {
			return true
		}
	}
	return false
}

// FolderBoxFor is the open box, in cells, of a new folder f holding its n items all on page 1 at the reference
// cell, perRow of its contents size a row: raised to its minimum and capped at the tab's width, the items filling
// it row by row, as high as they need plus the bar, the tab allowance and the padding (no page bar: they are all
// on one page). A copy of configdoc.FolderBoxFor (with FolderWidthFor) for the model, as layout_rules.go's are,
// until configdoc goes in phase 3.12.
func FolderBoxFor(f *Item, n, perRow int) (w, h int) {
	span := spanOf(f.Folder.ContentSize)
	mw, mh := FolderMinCells(f)
	w = min(RootColumns, max(max(1, perRow)*span+minWidthPadCells, mw))
	fit := max(1, (w*configdoc.ReferenceCellPx-configdoc.FolderPadPx)/(span*configdoc.ReferenceCellPx))
	rows := max(1, (n+fit-1)/fit)
	chrome := configdoc.FolderTitlePx + configdoc.FolderTabPx + configdoc.FolderPadPx
	h = rows*span + (chrome+configdoc.ReferenceCellPx-1)/configdoc.ReferenceCellPx
	return w, max(h, mh)
}
