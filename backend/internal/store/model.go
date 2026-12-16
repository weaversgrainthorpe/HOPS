package store

import (
	"strconv"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// The dashboard model (design §4.1): one typed Go model, and the one JSON tree the browser gets and
// sends is this model written out. Phase 1.3: nothing in HOPS calls it yet (phase 3.1 switches reading
// over, 3.2 saving).
//
// How the tree is written (the wire rules):
//   - A value that may be empty in its table (NULL = the default, decision 5) is absent from the tree
//     when it is at the default, so there is one spelling for "the default". A behaviour or safety
//     switch (admin only, show title, a script tile's switches, a link's status check, the
//     stops-status-checks switches, a folder's open, a note's droop) is always written, and so are
//     the ids, names, places and lists.
//   - Every field the read always writes (no omitempty) is `wire:"required"`: a save that leaves it
//     out is refused by name (MissingField), never read as empty or false. A field written only when
//     set is optional, absent meaning its default (controller's ruling, 2026-12-01;
//     api's TestWireRequiredAgrees keeps Go's tags, the read and the generated types in step).
//   - Order is the order of the lists: tabs in order, each tab's items in order, a folder's items in
//     order. Positions are not written; they are the place in the list.
//   - Today's field names are kept wherever the meaning is unchanged (controller's ruling, 2026-11-28);
//     a field whose meaning changed has a new name (kind, open, stopsStatusChecks, header.title).
//   - ONE field per pointer to a picture (decision 2; fundamental 3, never two fields for one choice):
//     an icon is "none" (No icon), a built-in's key ("mdi:home", "app:plex"), or "yours:<id>" (an icon
//     of yours, by its row id); absent means nothing chosen (the plain icon). A background picture
//     and each slideshow picture is a built-in key ("preset:<file>") or "yours:<id>". Storage keeps the
//     design §2 shape (icon_choice + icon_id with real keys): Save turns a built-in key into its thin
//     row's id, adding the row on first use and sweeping it when its last use goes (decision 2), and
//     Assemble writes keys for built-ins and "yours:<id>" for the admin's own.

// Dashboard is one dashboard with everything on it.
type Dashboard struct {
	ID       string `json:"id" wire:"required"`
	Name     string `json:"name" wire:"required"`
	Path     string `json:"path" wire:"required"`
	Position int    `json:"position" wire:"required"` // its place in the dashboards list; Save keeps the stored one
	Revision int64  `json:"revision" wire:"required"`
	// AdminOnly is a safety switch: always stored (decision 5).
	AdminOnly   bool         `json:"adminOnly" wire:"required"`
	NewItemSize string       `json:"newItemSize,omitempty" ts:"ItemSize"` // empty = Medium
	Header      Header       `json:"header,omitzero"`
	Settings    DashSettings `json:"settings,omitzero"`
	Background  *Background  `json:"background,omitempty"` // nil = the global background
	Tabs        []*Tab       `json:"tabs" wire:"required"`
}

// Header is the dashboard's header texts.
type Header struct {
	// Left: empty = the HOPS logo, "own" = LeftText, "none" = nothing on the left.
	Left     string `json:"left,omitempty" ts:"HeaderLeft"`
	LeftText string `json:"leftText,omitempty"` // only with Left "own"
	// Title: empty = the dashboard's name, "own" = TitleText, "none" = no title.
	Title     string `json:"title,omitempty" ts:"HeaderTitle"`
	TitleText string `json:"titleText,omitempty"` // only with Title "own"
}

// DashSettings are the dashboard's own settings; each absent = follow the global setting. The keys
// are today's (configdoc.SettingKeys).
type DashSettings struct {
	// StatusChecksEnabled is absent (follow the global) or false (checks off here): decision 7.
	StatusChecksEnabled        *bool `json:"statusChecksEnabled,omitempty"`
	StatusCheckIntervalMinutes *int  `json:"statusCheckIntervalMinutes,omitempty"`
	StatusCheckTimeoutSeconds  *int  `json:"statusCheckTimeoutSeconds,omitempty"`
	EditIdleTimeoutMinutes     *int  `json:"editIdleTimeoutMinutes,omitempty"`
	AnimatedFolderBackgrounds  *bool `json:"animatedFolderBackgrounds,omitempty"`
}

// Look is what a tab, a tile and a folder share; each absent = the default.
type Look struct {
	Icon        string   `json:"icon,omitempty"` // "" | "none" | a built-in key | "yours:<id>"
	IconBgColor string   `json:"iconBgColor,omitempty"`
	Color       string   `json:"color,omitempty"`
	Opacity     *float64 `json:"opacity,omitempty"`
	TextOpacity *float64 `json:"textOpacity,omitempty"`
	IconOpacity *float64 `json:"iconOpacity,omitempty"`
	TextColor   string   `json:"textColor,omitempty" ts:"TextColorMode"`
}

// Tab is one tab and its tiles and folders.
type Tab struct {
	ID   string `json:"id" wire:"required"`
	Name string `json:"name" wire:"required"`
	Look
	StopsStatusChecks bool        `json:"stopsStatusChecks" wire:"required"` // decision 7
	Background        *Background `json:"background,omitempty"`
	Items             []*Item     `json:"items" wire:"required"`
}

// The kinds of item (ItemKinds).
const (
	KindFolder = "folder"
	KindLink   = "link"
	KindNote   = "note"
	KindScript = "script"
)

// Item is a tile or a folder. Exactly the part for its Kind is set.
type Item struct {
	ID   string `json:"id" wire:"required"`
	Kind string `json:"kind" ts:"ItemKind" wire:"required"`
	// Placement is set exactly for an item on a tab (not inside a folder).
	Placement   *Placement `json:"placement,omitempty"`
	Size        string     `json:"size,omitempty" ts:"ItemSize"` // empty = Medium
	Name        string     `json:"name" wire:"required"`
	Description string     `json:"description,omitempty"`
	Look
	Folder *Folder `json:"folder,omitempty"`
	Link   *Link   `json:"link,omitempty"`
	Note   *Note   `json:"note,omitempty"`
	Script *Script `json:"script,omitempty"`
}

// Placement is a tab-level item's place on the tab's 48-column grid. W and H are a tab-level folder's
// open box (always) and a wide note's own box; every other tile's box is its size's square, so not
// written.
type Placement struct {
	X int `json:"x" wire:"required"` // 0 is a place: left out is refused, never read as 0
	Y int `json:"y" wire:"required"`
	W int `json:"w,omitempty"`
	H int `json:"h,omitempty"`
}

// Folder is a folder's own part.
type Folder struct {
	Open        bool      `json:"open" wire:"required"` // no table default: left out is refused
	ContentSize string    `json:"contentSize,omitempty" ts:"ItemSize"`
	ItemSizing  string    `json:"itemSizing,omitempty" ts:"ItemSizing"`
	MaxTiles    *MaxTiles `json:"maxTiles,omitempty"` // a folder inside a folder only
	Shape       string    `json:"shape,omitempty" ts:"FolderShape"`
	TabPosition string    `json:"tabPosition,omitempty" ts:"TabPosition"`
	// MinimisedIcon is the closed folder's picture.
	MinimisedIcon     string      `json:"minimisedIcon,omitempty" ts:"FolderMinimisedIcon"`
	ShowTitle         bool        `json:"showTitle" wire:"required"` // always stored (decision 5): absent is refused, never read as false
	StopsStatusChecks bool        `json:"stopsStatusChecks" wire:"required"`
	Background        *Background `json:"background,omitempty"`
	Items             []*Item     `json:"items" wire:"required"`
}

// MaxTiles is the most of a folder's own tiles it shows per page when open inside a folder.
type MaxTiles struct {
	Cols int `json:"cols" wire:"required"`
	Rows int `json:"rows" wire:"required"`
}

// Link is a link tile's own part.
type Link struct {
	// URL empty: no address (stored NULL, its one spelling; owner 2026-11-29: "it should stay as a
	// link with empty address, but should be identified by validation/dbcheck that it is an
	// inconsistency"). Only a tile stored that way may stay so (Save), and LinksWithNoAddress finds it.
	URL         string `json:"url,omitempty"`
	AwayURL     string `json:"awayUrl,omitempty"`
	OpenMode    string `json:"openMode,omitempty" ts:"OpenMode"` // empty = a new tab
	StatusCheck bool   `json:"statusCheck" wire:"required"`
	// The check's rules: only while StatusCheck is on (decision 4).
	TimeoutSeconds *int        `json:"timeoutSeconds,omitempty"` // empty = the global
	MustContain    string      `json:"mustContain,omitempty"`
	UpCodes        []CodeRange `json:"upCodes,omitempty"` // empty = the default codes
}

// CodeRange is one run of status codes that count as up: From to To (one code: From = To).
type CodeRange struct {
	From int `json:"from" wire:"required"`
	To   int `json:"to" wire:"required"`
}

// Note is a note tile's own part. Each value only where the shape uses it (decision 4).
type Note struct {
	Shape    string `json:"shape,omitempty" ts:"NoteShape"` // empty = Rounded
	Pin      string `json:"pin,omitempty" ts:"NotePin"`
	PinColor string `json:"pinColor,omitempty"`
	PinMetal string `json:"pinMetal,omitempty" ts:"PinMetal"`
	PinAt    string `json:"notePinAt,omitempty" ts:"NotePinAt"` // empty = centre
	Droop    bool   `json:"noteDroop" wire:"required"`
	Tape     string `json:"tape,omitempty" ts:"NoteTape"`
	Tail     string `json:"noteTail,omitempty" ts:"NoteTail"`
	Fold     string `json:"noteFold,omitempty" ts:"NoteFold"`
}

// Script is a script tile's own part.
type Script struct {
	Computer         string `json:"computer" wire:"required"`   // the helper's id
	Action           string `json:"action" wire:"required"`     // the script's name on that helper
	ShowOutput       bool   `json:"showOutput" wire:"required"` // table default yes: left out is refused, never read as no
	WhenClicked      string `json:"whenClicked" ts:"WhenClicked" wire:"required"`
	StopAfterMinutes *int   `json:"stopAfterMinutes,omitempty"`   // empty = never
	SignedInOnly     bool   `json:"signedInOnly" wire:"required"` // table default yes: left out is refused, never read as no
}

// The kinds of background (BackgroundKinds).
const (
	BackgroundColour    = "colour"
	BackgroundPicture   = "picture"
	BackgroundSlideshow = "slideshow"
)

// Background is a dashboard's, tab's or folder's own background; none = what's behind.
type Background struct {
	Kind    string   `json:"kind" ts:"BackgroundKind" wire:"required"`
	Color   string   `json:"color,omitempty"`   // a colour background's colour
	Picture string   `json:"picture,omitempty"` // a picture background's: a built-in key or "yours:<id>"
	Images  []string `json:"images,omitempty"`  // a slideshow's pictures, in order
	Opacity *float64 `json:"opacity,omitempty"`
	Fit     string   `json:"fit,omitempty" ts:"BackgroundFit"`
	// The overlay: not on a colour background.
	OverlayOpacity *float64 `json:"overlayOpacity,omitempty"`
	OverlayBlur    *int     `json:"overlayBlur,omitempty"`
	// A slideshow's own: seconds per picture, how it moves on, and how long that takes.
	Interval           *int     `json:"interval,omitempty"`
	Transition         string   `json:"transition,omitempty" ts:"TransitionName"`
	TransitionDuration *float64 `json:"transitionDuration,omitempty"`
}

// Tree is what Assemble gives and Save answers with: the dashboard, and the icons and background
// pictures it points at, so the browser can draw them (design §4.2 step 6).
type Tree struct {
	Dashboard   *Dashboard     `json:"dashboard"`
	Icons       []PictureEntry `json:"icons"`
	Backgrounds []PictureEntry `json:"backgrounds"`
}

// PictureEntry is one icon or background the dashboard uses. A built-in's name and address come
// from the running HOPS (phase 1.4); its entry here carries only what the admin changed.
type PictureEntry struct {
	Ref     string `json:"ref"`               // as the tree points at it
	Name    string `json:"name,omitempty"`    // yours always; a built-in's only if changed
	Colour  string `json:"color,omitempty"`   // a built-in set icon's colour, if changed
	Address string `json:"address,omitempty"` // yours: /pictures/<sha256>.<ext>
}

// yoursPrefix starts a pointer at a picture of the admin's own.
const yoursPrefix = scanfacts.YoursPrefix

// YoursRef is the tree's pointer at the admin's own icon or background with row id id.
func YoursRef(id int64) string { return yoursPrefix + strconv.FormatInt(id, 10) }

// ParseYours is the row id in a "yours:<id>" pointer; false for any other pointer (a built-in's key).
func ParseYours(ref string) (int64, bool) { return parseYours(ref) }

// parseYours is the row id in a "yours:<id>" pointer.
func parseYours(ref string) (int64, bool) {
	s, ok := strings.CutPrefix(ref, yoursPrefix)
	if !ok || s == "" || s[0] == '0' || s[0] == '+' || s[0] == '-' {
		return 0, false
	}
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0
}

// Whether a built-in key names a built-in this HOPS actually has is checked against the built-in
// catalogue (catalogue.go, phase 1.4; design §4.3 step 1: "every icon and background id exists or is a
// known built-in"): CheckDashboard refuses a key the running HOPS doesn't have. isIconKey below only
// says whether a pointer is shaped like an icon's key.

// isIconKey: a built-in icon's key is a set and a name (the icons table's rule: '?*:?*', with no slash or
// backslash): the set in lower-case letters, digits and dashes, the name with no slash or space (so an address
// is never taken for a key).
func isIconKey(ref string) bool {
	set, name, ok := strings.Cut(ref, ":")
	if !ok || set == "" || name == "" || set == "yours" || strings.ContainsAny(name, "/\\ \t") {
		return false
	}
	for _, r := range set {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// Walk calls fn for every item of the dashboard, tab by tab, depth first, in order, with the tab it
// is on and the folders it is inside (outermost first).
func (d *Dashboard) Walk(fn func(tab *Tab, folders []*Item, it *Item)) {
	var walk func(tab *Tab, folders []*Item, items []*Item)
	walk = func(tab *Tab, folders []*Item, items []*Item) {
		for _, it := range items {
			if it == nil {
				continue
			}
			fn(tab, folders, it)
			if it.Folder != nil {
				walk(tab, append(folders[:len(folders):len(folders)], it), it.Folder.Items)
			}
		}
	}
	for _, t := range d.Tabs {
		if t != nil {
			walk(t, nil, t.Items)
		}
	}
}
