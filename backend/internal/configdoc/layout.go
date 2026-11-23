package configdoc

import (
	"fmt"
	"math"
)

// The stored layout form. One integer, layoutVersion, at the
// top of the document marks the form the stored layout is in; it is bumped
// whenever that form changes. Two kinds of data are converted: v2 (and
// Homer, Dashy and Heimdall imports), which the converter writes in 3.1's
// layout 2 form, and layoutVersion 2 itself (3.0.x and 3.1.x data, and that
// converter's output), which UpgradeLayout brings to the current form exactly
// (upgrade.go). Anything at another layoutVersion (a pre-release 3.0 build's,
// or a newer HOPS's) is refused visibly, never guessed at.
//
// The current form (layoutVersion 3: the one folder model on a 48-column grid
// with five square sizes, and inner folders' open size):
//   - every tab is a grid tab: its root has RootColumns columns and no
//     `layout` or `designWidth`; a dashboard has no `defaultLayout`;
//   - a tab-level tile is exactly a square of its `size`'s span: Small 2×2,
//     Small+ 3×3, Medium 4×4, Medium+ 6×6 or Large 8×8 cells (a missing size
//     is Medium), except a wide note (Task 108): a note tile wider than its
//     size's span, of any whole height; tab-level items never overlap and sit
//     on whole cells inside the RootColumns columns;
//   - a note tile's `shape`, when present, is one of NoteShapes; no other
//     tile has a shape; likewise its `pin` (NotePins), `pinMetal`
//     (PinMetals), `tape` (NoteTapes) and `pinColor` (a #rgb or #rrggbb
//     colour), Task 111; and its `noteTail` (NoteTails), `notePinAt`
//     (NotePinAts), `noteFold` (NoteFolds) and `noteDroop` (true or
//     false), Task 139;
//   - a folder has `size` and `contentSize` (one of ItemSizes), no
//     `layout`, and its content has no `columns`: its children are an
//     ordered list with no placements;
//   - at most one folder inside any one folder is open (display "expanded");
//   - a folder's `shape`, when present, is one of FolderShapes and its
//     `tabPosition`, when present, one of FolderTabPositions; its
//     `minimisedIcon`, when present, one of FolderMinimisedIcons; its
//     `itemSizing`, when present, one of FolderItemSizings;
//   - a tab's, tile's or folder's `textColor`, when present, is one of
//     TextColors, and a tile's or folder's `description`, when present, is text;
//   - a tab-level folder's open box is at least FolderMinCellsOf, which
//     counts a tab-height allowance for every shape.
//
// In an export envelope the marker travels inside "config" (the document, or
// {dashboards: [one]} for a single-dashboard export).
const (
	// LayoutVersion is the layout form this build reads and writes.
	LayoutVersion = 3
	// LayoutVersionKey is the document key of the layout-form marker.
	LayoutVersionKey = "layoutVersion"
)

// The open folder's chrome, the narrowest grid cell and the reference cell,
// in px: the exact twin of frontend/src/lib/layout/geometry.ts (FOLDER_CHROME,
// PAGE_BAR_PX, MIN_GRID_CELL_PX, REFERENCE_CELL_PX). testdata/folder_min_cases.json is run by both suites
// so the two minimum tables cannot drift.
const (
	// FolderTitlePx is an open folder's title bar.
	FolderTitlePx = 40
	// FolderTabPx is the tab-height allowance: a tab shape draws
	// its tab above the body. ONE constant for every shape (Rounded too), so
	// the minimum has no shape parameter and a shape change never needs a
	// different minimum table. Twin of geometry.ts FOLDER_CHROME.tabPx.
	FolderTabPx = 24
	// FolderPadPx is an open folder's body padding plus border, each way.
	FolderPadPx = 2*8 + 2*1
	// PageBarPx is the page bar, drawn when a folder has more than one page.
	PageBarPx = 32
	// PhoneBreakpointPx is the width below which a tab stacks (no grid).
	PhoneBreakpointPx = 768
	// MinGridCellPx is the narrowest a tab's grid cell gets.
	MinGridCellPx = PhoneBreakpointPx / RootColumns
	// ReferenceCellPx is the desktop cell the minimum is counted at: a 1920 px
	// screen's tab canvas is 1856 px (32 px page gutter each side), so a cell
	// is 1856/48 = 38.67, floored. Narrower grids draw every folder at its
	// stored size too (what does not fit pages); phones never page.
	ReferenceCellPx = 38
)

// sizeOf is a contents size as the client draws it: one of ItemSizes as
// given, anything else Medium (geometry.ts sizeOf).
func sizeOf(size any) string {
	if s, _ := size.(string); sizeSpans[s] != 0 {
		return s
	}
	return "medium"
}

// minWidthPadCells is the padding in cells at the narrowest grid cell
// (MinGridCellPx): a width that holds an item at the narrowest cell, so the
// minimum never clips there. 18 px at 16 px a cell is 2.
const minWidthPadCells = (FolderPadPx + MinGridCellPx - 1) / MinGridCellPx

func ceilCells(px int) int { return (px + ReferenceCellPx - 1) / ReferenceCellPx }

// folderChromeYPx is an open folder's height that is not items: its bar, the
// tab allowance, border and padding (the page bar is added where it counts).
const folderChromeYPx = FolderTitlePx + FolderTabPx + FolderPadPx

// minHeightChromeCells is the rows an open folder's minimum keeps for its bar,
// the tab allowance, border, padding and the page bar (114 px): 3.1's two rows
// doubled. At the reference cell that is 152 px, so the minimum has slack
// (114 px is exactly 3 reference cells, which would leave none), still shows one
// row of items at a 1280 px screen as 3.1's did, and every converted 3.1
// minimum box is exactly at the new minimum. Twin of geometry.ts
// MIN_HEIGHT_CHROME_CELLS.
const minHeightChromeCells = 4

// FolderMinCells is THE smallest open folder box on a tab, in cells, for
// items of contentSize: its bar, the tab allowance, border and padding
// (minHeightChromeCells), ONE item and the page bar; its width holds one item
// and the padding at the narrowest cell. Small 4×6, Small+ 5×7, Medium 6×8,
// Medium+ 8×10, Large 10×12, for every shape. Twin of geometry.ts
// minOpenFolderCells.
func FolderMinCells(contentSize any) (w, h int) {
	span := sizeSpans[sizeOf(contentSize)]
	return span + minWidthPadCells, span + minHeightChromeCells
}

// levelItemSize is the largest item one level of folder f shows (its page
// holds at least one of it): a one-size folder (itemSizing absent or "one")
// its contentSize; an own-size folder its largest item's own size, or its
// contentSize when it is empty. Twin of geometry.ts levelItemSize.
func levelItemSize(f Obj) string {
	content, _ := f["content"].(Obj)
	kids, _ := content["children"].([]any)
	if f["itemSizing"] != "own" || len(kids) == 0 {
		return sizeOf(f["contentSize"])
	}
	best := "small"
	for _, k := range kids {
		km, _ := k.(Obj)
		if s := sizeOf(km["size"]); sizeSpans[s] > sizeSpans[best] {
			best = s
		}
	}
	return best
}

// LargestContentSize is the largest item size any level of folder shows
// (levelItemSize), over it and every folder inside it, however deep (a
// drilled-into sub-folder is drawn in the same open box). A one-size folder's
// tiles do not count; an own-size folder's do. Twin of geometry.ts
// largestContentSize.
func LargestContentSize(folder Obj) string {
	best := levelItemSize(folder)
	var walk func(f Obj)
	walk = func(f Obj) {
		content, _ := f["content"].(Obj)
		kids, _ := content["children"].([]any)
		for _, k := range kids {
			sub, _ := k.(Obj)
			if sub == nil || sub["kind"] != "folder" {
				continue
			}
			if s := levelItemSize(sub); sizeSpans[s] > sizeSpans[best] {
				best = s
			}
			walk(sub)
		}
	}
	walk(folder)
	return best
}

// innerChromeCells is a folder open in place inside a folder: ONE cell
// across (its border and side padding) and ONE cell down (its bar, border
// and padding) around its items, at every screen width — its chrome scales
// with the cells (ruling E). Twin of geometry.ts NESTED_CHROME_CELLS.
const innerChromeCells = 1

// innerBarMinCells is the fewest cells across a folder open in place can be
// for its title bar (batch D2): its name's readable minimum, the page
// navigator's "‹ current ›", its close and one note (169 px) at the narrowest
// grid cell (MinGridCellPx, 16 px), so its bar never overflows and its name
// never falls to "…" at any desktop width. Twin of geometry.ts
// NESTED_BAR_MIN_CELLS (pinned there to pageNav.innerBarMinPx).
const innerBarMinCells = 11

// itemsMinCells is the room the items of folder f need when it is open, in
// its own cells: one of its largest items each way — a tile its size (its own,
// or f's one size); a folder inside it the larger of its square and its own
// open minimum (innerChromeCells around ITS items' room, recursively, and
// never narrower than its title bar needs, innerBarMinCells), so a folder open
// inside always has room for one row of its tiles at their size and its bar.
// Empty: one item of its contents size. depth bounds a malformed tree (a
// saved tree is bounded by MaxNestingDepth before this runs). Twin of
// geometry.ts itemsMinCells.
func itemsMinCells(f Obj, depth int) (w, h int) {
	content, _ := f["content"].(Obj)
	kids, _ := content["children"].([]any)
	if len(kids) == 0 {
		s := sizeSpans[sizeOf(f["contentSize"])]
		return s, s
	}
	for _, k := range kids {
		km, _ := k.(Obj)
		var s int
		if f["itemSizing"] == "own" {
			s = sizeSpans[sizeOf(km["size"])]
		} else {
			s = sizeSpans[sizeOf(f["contentSize"])]
		}
		iw, ih := s, s
		if km != nil && km["kind"] == "folder" && depth < 64 {
			if _, ok := km["content"].(Obj); ok {
				mw, mh := itemsMinCells(km, depth+1)
				iw, ih = max(s, mw+innerChromeCells, innerBarMinCells), max(s, mh+innerChromeCells)
			}
		}
		w, h = max(w, iw), max(h, ih)
	}
	return w, h
}

// HoldsFolder reports whether folder f has a folder directly inside it.
func HoldsFolder(f Obj) bool {
	content, _ := f["content"].(Obj)
	kids, _ := content["children"].([]any)
	for _, k := range kids {
		if km, _ := k.(Obj); km != nil && km["kind"] == "folder" {
			return true
		}
	}
	return false
}

// FolderMinCellsOf is the smallest open box of folder on a tab: its bar, tab
// allowance, border, padding and page bar (FolderMinCells' chrome) around the
// room its items need (itemsMinCells: one of its largest, and a folder inside
// open with one row of its tiles, at every depth — ruling E). Twin of
// geometry.ts folderMinCells.
func FolderMinCellsOf(folder Obj) (w, h int) {
	iw, ih := itemsMinCells(folder, 0)
	return iw + minWidthPadCells, ih + minHeightChromeCells
}

// FolderWidthFor is the open box width, in cells, that holds perRow items of
// contentSize to a row at the reference cell: the items and the padding.
func FolderWidthFor(contentSize any, perRow int) int {
	return max(1, perRow)*sizeSpans[sizeOf(contentSize)] + minWidthPadCells
}

// FolderBoxFor is the open box, in cells, of folder holding its n items all on
// page 1 at the reference cell, given a wanted width w: w is
// raised to the minimum and capped at RootColumns, the items fill it row by
// row, and the height takes as many rows as they need plus the chrome rows (no
// page bar: they are all on one page). Never below FolderMinCellsOf(folder).
func FolderBoxFor(folder Obj, n, w int) (int, int) {
	span := sizeSpans[sizeOf(folder["contentSize"])]
	mw, mh := FolderMinCellsOf(folder)
	w = min(RootColumns, max(w, mw))
	fit := max(1, (w*ReferenceCellPx-FolderPadPx)/(span*ReferenceCellPx))
	rows := max(1, (n+fit-1)/fit)
	// All n on one page at the reference, so no page bar.
	h := rows*span + ceilCells(folderChromeYPx)
	return w, max(h, mh)
}

// FolderShapes is the fixed list of folder shapes: Rounded,
// Simple tab and the five real-folder looks. A shape is only ever one of
// these names, never user-supplied markup; anything else is refused on save
// and import. Twin of the frontend's FolderShape union.
var FolderShapes = []string{"rounded", "simple-tab", "folder-flat", "folder-paper", "folder-outline", "folder-cartoon", "folder-open"}

// NoteShapes is the fixed list of note tile shapes (Task 108): "plain",
// labelled Rounded (Task 134; the default; absent means plain), Speech bubble, Thought bubble,
// Sticky note, Pinned note, Taped note and Index card. Only a note tile may
// have a shape; anything else is refused on save and import. Twin of the
// frontend's NoteShape union (geometry.ts NOTE_SHAPES).
var NoteShapes = []string{"plain", "speech", "thought", "sticky", "pinned", "taped", "index-card"}

// NotePins is the fixed list of a Pinned note's pins (Task 111): Push pin
// (the default; absent = push), Round pin, Flat pin and Thumbtack. Twin of
// the frontend's geometry.ts NOTE_PINS.
var NotePins = []string{"push", "round", "flat", "tack"}

// PinMetals is a Thumbtack's metal (Task 111): Brass (the default) or
// Silver. Twin of geometry.ts PIN_METALS.
var PinMetals = []string{"brass", "silver"}

// NoteTapes is where a Taped note's tape goes (Task 111): Top (the default),
// Top corners or All corners. Twin of geometry.ts NOTE_TAPES.
var NoteTapes = []string{"top", "top-corners", "corners"}

// NoteTails is where a Speech bubble's tail, or a Thought bubble's trailing
// bubbles, sit (Task 139): Left (the default; absent = left), Centre or
// Right. Twin of geometry.ts NOTE_TAILS.
var NoteTails = []string{"left", "centre", "right"}

// NotePinAts is where a Pinned note's pin goes along its top (Task 139):
// Centre (the default; absent = centre), Left or Right. Twin of geometry.ts
// NOTE_PIN_ATS.
var NotePinAts = []string{"centre", "left", "right"}

// NoteFolds is which bottom corner of a Sticky note is folded over (Task
// 139): Right (the default; absent = right) or Left. Twin of geometry.ts
// NOTE_FOLDS.
var NoteFolds = []string{"right", "left"}

// FolderTabPositions is where a tab shape's tab sits. Absent means
// left.
var FolderTabPositions = []string{"left", "centre", "right"}

// FolderMinimisedIcons is what a closed folder shows: "contents" (its items'
// icons, 2 × 2), "contents9" (3 × 3) or "own" (a folder icon: the folder's own
// icon, else a plain folder icon). Absent means "contents". Twin of the frontend's FolderNode field.
var FolderMinimisedIcons = []string{"contents", "contents9", "own"}

// FolderItemSizings is how an open folder sizes its items: "one" (all at its
// contentSize, as 3.1) or "own" (each at its own size). Absent means "one", so
// a 3.1 folder draws as before; a folder made in HOPS is written "own". Twin of
// the frontend's inPlace.ItemSizing.
var FolderItemSizings = []string{"one", "own"}

// TextColors is a tab's, tile's or folder's text colour: "auto" (the more readable
// of white and black on its colour), "light" or "dark". Absent means "auto".
// Twin of the frontend's TextColorMode.
var TextColors = []string{"auto", "light", "dark"}

// Default shapes: folders made in HOPS (new, merge, Discovery
// promote) start Flat; converted folders (v2, Homer, Dashy, Heimdall) are
// Rounded, except v2 folder-style groups, which are Flat.
const (
	ShapeCreated   = "folder-flat"
	ShapeConverted = "rounded"
)

// ItemSizes is the fixed list of tile and folder sizes, smallest first.
var ItemSizes = []string{"small", "smallplus", "medium", "mediumplus", "large"}

// sizeSpans is the side, in grid cells, of each standard size.
var sizeSpans = map[string]int{"small": 2, "smallplus": 3, "medium": 4, "mediumplus": 6, "large": 8}

// SizeSpan returns the side in grid cells of a tile size: Small 2, Small+ 3,
// Medium 4, Medium+ 6, Large 8. A missing (nil) or empty size is Medium (v2's
// Entry.size has no omitempty, so "" is its zero value). Any other value is
// not a size.
func SizeSpan(size any) (int, bool) {
	if size == nil || size == "" {
		return sizeSpans["medium"], true
	}
	s, _ := size.(string)
	n, ok := sizeSpans[s]
	return n, ok
}

// LayoutVersionOf returns the document's layoutVersion when it is a whole
// number; ok is false when it is missing or not a whole number.
func LayoutVersionOf(doc Obj) (int, bool) {
	f, ok := numberValue(doc[LayoutVersionKey])
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return 0, false
	}
	return int(f), true
}

// CheckLayoutVersion returns nil when doc carries this build's layoutVersion,
// else an error that names both versions (or says the marker is missing).
func CheckLayoutVersion(doc Obj) error {
	raw, has := doc[LayoutVersionKey]
	if !has {
		return fmt.Errorf("it has no %s (it comes from a pre-release HOPS v3 build); this HOPS reads layout version %d", LayoutVersionKey, LayoutVersion)
	}
	if n, ok := LayoutVersionOf(doc); !ok || n != LayoutVersion {
		return fmt.Errorf("it is at layout version %s; this HOPS reads layout version %d", trunc(show(raw)), LayoutVersion)
	}
	return nil
}

// SizeLabel is the name a size key goes by in the editor ("mediumplus" is
// "Medium+"). Twin of SIZE_LABELS in the client; an unknown key is returned as is.
func SizeLabel(size string) string {
	switch size {
	case "small":
		return "Small"
	case "smallplus":
		return "Small+"
	case "medium":
		return "Medium"
	case "mediumplus":
		return "Medium+"
	case "large":
		return "Large"
	}
	return size
}

// NewItemSize is the dashboard's "New item size": the size of tiles and folders added from now on
// (newItemSize; absent or unknown = Medium). Save and import refuse an unknown value (checkNewItemSize).
func NewItemSize(dash Obj) string { return sizeOf(dash["newItemSize"]) }
