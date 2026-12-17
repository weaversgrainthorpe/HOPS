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
// in px. The browser's copies (frontend/src/lib/generated/layout.ts, used by
// geometry.ts FOLDER_CHROME, PAGE_BAR_PX, MIN_GRID_CELL_PX, REFERENCE_CELL_PX)
// are generated from these (backend/cmd/twinsgen). The minimum rules that use
// them (FolderMinCells, and the browser's geometry.ts folderMinCells) pass the shared cases,
// backend/internal/store/testdata/folder_min_cases.json.
const (
	// FolderTitlePx is an open folder's title bar.
	FolderTitlePx = 40
	// FolderTabPx is the tab-height allowance: a tab shape draws
	// its tab above the body. ONE constant for every shape (Rounded too), so
	// the minimum has no shape parameter and a shape change never needs a
	// different minimum table.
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

// MinWidthPadCells is the padding in cells at the narrowest grid cell
// (MinGridCellPx): a width that holds an item at the narrowest cell, so the
// minimum never clips there. 18 px at 16 px a cell is 2.
const MinWidthPadCells = (FolderPadPx + MinGridCellPx - 1) / MinGridCellPx

// folderChromeYPx is an open folder's height that is not items: its bar, the
// tab allowance, border and padding (the page bar is added where it counts).
const folderChromeYPx = FolderTitlePx + FolderTabPx + FolderPadPx

// MinHeightChromeCells is the rows an open folder's minimum keeps for its bar,
// the tab allowance, border, padding and the page bar (114 px): 3.1's two rows
// doubled. At the reference cell that is 152 px, so the minimum has slack
// (114 px is exactly 3 reference cells, which would leave none), still shows one
// row of items at a 1280 px screen as 3.1's did, and every converted 3.1
// minimum box is exactly at the new minimum. Generated for the browser as
// MIN_HEIGHT_CHROME_CELLS (frontend/src/lib/generated/layout.ts).
const MinHeightChromeCells = 4

// InnerChromeCells is a folder open in place inside a folder: ONE cell
// across (its border and side padding) and ONE cell down (its bar, border
// and padding) around its items, at every screen width — its chrome scales
// with the cells (ruling E). Generated for the browser as NESTED_CHROME_CELLS.
const InnerChromeCells = 1

// InnerBarMinCells is the fewest cells across a folder open in place can be
// for its title bar: its name's readable minimum, the page
// navigator's "‹ current ›", its close and one note (169 px) at the narrowest
// grid cell (MinGridCellPx, 16 px), so its bar never overflows and its name
// never falls to "…" at any desktop width. Generated for the browser as
// NESTED_BAR_MIN_CELLS (pinned there to pageNav.innerBarMinPx).
const InnerBarMinCells = 11

// MinFolder is what an open folder's minimum reads of a folder: its contents size, whether each item
// keeps its own size, and its items. The store's model (store.FolderMinCells) and an older file's
// folder (FolderMinCellsOf) are each read into it, so the rule below is written once in Go; the
// browser's twin is geometry.ts folderMinCells. Shared cases:
// backend/internal/store/testdata/folder_min_cases.json.
type MinFolder struct {
	ContentSize string
	OwnSizing   bool
	Items       []MinItem
}

// MinItem is one item of a MinFolder: its size and, when it is a folder, what the minimum reads of it.
type MinItem struct {
	Size   string
	Folder *MinFolder
}

// DrawnSpan is a size's square as the browser draws it, in cells: one of ItemSizes as given,
// anything else Medium (geometry.ts sizeSpan).
func DrawnSpan(size string) int { return sizeSpans[sizeOf(size)] }

// itemsMin is the room the items of folder f need when it is open, in its own cells: one of its
// largest items each way — a tile its size (its own, or f's one size); a folder inside it the larger
// of its square and its own open minimum (InnerChromeCells around ITS items' room, recursively, and
// never narrower than its title bar needs, InnerBarMinCells), so a folder open inside always has room
// for one row of its tiles at their size and its bar. Empty: one item of its contents size. depth
// bounds a malformed tree (a saved tree is bounded by MaxNestingDepth before this runs). Twin of
// geometry.ts itemsMinCells; shared cases: backend/internal/store/testdata/folder_min_cases.json.
func (f MinFolder) itemsMin(depth int) (w, h int) {
	if len(f.Items) == 0 {
		s := DrawnSpan(f.ContentSize)
		return s, s
	}
	for _, k := range f.Items {
		s := DrawnSpan(f.ContentSize)
		if f.OwnSizing {
			s = DrawnSpan(k.Size)
		}
		iw, ih := s, s
		if k.Folder != nil && depth < 64 {
			mw, mh := k.Folder.itemsMin(depth + 1)
			iw, ih = max(s, mw+InnerChromeCells, InnerBarMinCells), max(s, mh+InnerChromeCells)
		}
		w, h = max(w, iw), max(h, ih)
	}
	return w, h
}

// FolderMinCells is the smallest open box of folder f on a tab: its bar, tab allowance, border,
// padding and page bar (MinWidthPadCells across, MinHeightChromeCells down) around the room its items
// need (one of its largest, and a folder inside open with one row of its tiles, at every depth —
// ruling E). An empty folder's is one item of its contents size: Small 4×6, Small+ 5×7, Medium 6×8,
// Medium+ 8×10, Large 10×12, for every shape. Twin of geometry.ts folderMinCells; shared cases:
// backend/internal/store/testdata/folder_min_cases.json.
func FolderMinCells(f MinFolder) (w, h int) {
	iw, ih := f.itemsMin(0)
	return iw + MinWidthPadCells, ih + MinHeightChromeCells
}

// FolderMinCellsOf is FolderMinCells of a folder in an older file's document form. A size that is not
// text is drawn Medium, and a folder inside whose content is not an object counts as a plain item.
func FolderMinCellsOf(folder Obj) (w, h int) {
	return FolderMinCells(minFolderOf(folder, 0))
}

// minFolderOf reads document-form folder f into a MinFolder, no deeper than itemsMin looks.
func minFolderOf(f Obj, depth int) MinFolder {
	cs, _ := f["contentSize"].(string)
	m := MinFolder{ContentSize: cs, OwnSizing: f["itemSizing"] == "own"}
	content, _ := f["content"].(Obj)
	kids, _ := content["children"].([]any)
	for _, k := range kids {
		km, _ := k.(Obj)
		sz, _ := km["size"].(string)
		it := MinItem{Size: sz}
		if km != nil && km["kind"] == "folder" && depth < 64 {
			if _, ok := km["content"].(Obj); ok {
				sub := minFolderOf(km, depth+1)
				it.Folder = &sub
			}
		}
		m.Items = append(m.Items, it)
	}
	return m
}

// The choice lists below are written once, here: the browser's copies
// (frontend/src/lib/generated/lists.ts) are generated from them by
// backend/cmd/twinsgen (`npm run twins`), and the store's CHECK rules are
// built from them (store/lists.go).

// FolderShapes is the fixed list of folder shapes: Rounded,
// Simple tab and the five real-folder looks. A shape is only ever one of
// these names, never user-supplied markup; anything else is refused on save
// and import.
var FolderShapes = []string{"rounded", "simple-tab", "folder-flat", "folder-paper", "folder-outline", "folder-cartoon", "folder-open"}

// NoteShapes is the fixed list of note tile shapes (Task 108): "plain",
// labelled Rounded (Task 134; the default; absent means plain), Speech bubble, Thought bubble,
// Sticky note, Pinned note, Taped note and Index card. Only a note tile may
// have a shape; anything else is refused on save and import.
var NoteShapes = []string{"plain", "speech", "thought", "sticky", "pinned", "taped", "index-card"}

// NotePins is the fixed list of a Pinned note's pins (Task 111): Push pin
// (the default; absent = push), Round pin, Flat pin and Thumbtack.
var NotePins = []string{"push", "round", "flat", "tack"}

// PinMetals is a Thumbtack's metal (Task 111): Brass (the default) or
// Silver.
var PinMetals = []string{"brass", "silver"}

// NoteTapes is where a Taped note's tape goes (Task 111): Top (the default),
// Top corners or All corners.
var NoteTapes = []string{"top", "top-corners", "corners"}

// NoteTails is where a Speech bubble's tail, or a Thought bubble's trailing
// bubbles, sit (Task 139): Left (the default; absent = left), Centre or
// Right.
var NoteTails = []string{"left", "centre", "right"}

// NotePinAts is where a Pinned note's pin goes along its top (Task 139):
// Centre (the default; absent = centre), Left or Right.
var NotePinAts = []string{"centre", "left", "right"}

// NoteFolds is which bottom corner of a Sticky note is folded over (Task
// 139): Right (the default; absent = right) or Left.
var NoteFolds = []string{"right", "left"}

// FolderTabPositions is where a tab shape's tab sits. Absent means
// left.
var FolderTabPositions = []string{"left", "centre", "right"}

// FolderMinimisedIcons is what a closed folder shows: "contents" (its items'
// icons, 2 × 2), "contents9" (3 × 3) or "own" (a folder icon: the folder's own
// icon, else a plain folder icon). Absent means "contents".
var FolderMinimisedIcons = []string{"contents", "contents9", "own"}

// FolderItemSizings is how an open folder sizes its items: "one" (all at its
// contentSize, as 3.1) or "own" (each at its own size). Absent means "one", so
// a 3.1 folder draws as before; a folder made in HOPS is written "own".
var FolderItemSizings = []string{"one", "own"}

// TextColors is a tab's, tile's or folder's text colour: "auto" (the more readable
// of white and black on its colour), "light" or "dark". Absent means "auto".
var TextColors = []string{"auto", "light", "dark"}

// Default shapes: folders made in HOPS (new, merge, Discovery
// promote) start Flat; converted folders (v2, Homer, Dashy, Heimdall) are
// Rounded, except v2 folder-style groups, which are Flat.
const (
	ShapeCreated   = "folder-flat"
	ShapeConverted = "rounded"
)

// ShapeOutline is the see-through outline shape (one of FolderShapes), whose
// text colour 3.0 and 3.1 drew differently (textColorOutline).
const ShapeOutline = "folder-outline"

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

// NewItemSize is the dashboard's "New item size": the size of tiles and folders added from now on
// (newItemSize; absent or unknown = Medium). Save and import refuse an unknown value (checkNewItemSize).
func NewItemSize(dash Obj) string { return sizeOf(dash["newItemSize"]) }
