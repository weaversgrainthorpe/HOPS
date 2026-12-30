package store

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/iconsets"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// The upgrade's listing (design §5.3; owner: "the user should be informed of this change"): every
// value the conversion dropped, clamped, converted or couldn't find is one Change. A Change is a FACT
// (owner, item 5a: "Store the fact, word it when shown"; design §2.9): its kind, the place as names, the
// old data's field, a reason key and the values as data. It holds no sentence: WordsFor words it when it
// is shown, so a wording fix (or, later, another language) reaches a listing already stored. Detail is
// the technical side (the inner reference, the field and the values), for HOPS's log only (logListed; the screen
// shows no Details on a list of what changed: owner, 2026-12-08).
//
// R4 in the words: no colour code, no picture's data, no raw fraction (an opacity reads as a percent),
// no Go formatting, a long reference shortened.
//
// The start-up upgrade (upgrade.go) keeps each as an upgrade_changes row of its upgrade-changes notice
// (upgrade_changes.go), worded by WordsFor each time it is shown.

// The kinds of change, one per group of design §5.3 (and the groups the middle step, configdoc's
// MigrateV2WithLayout and UpgradeLayout, reports).
const (
	// ChangeHidden: a value another choice hides, not kept (decision 4: "Dropped when saved"). Reason
	// says what hid it.
	ChangeHidden = "hidden-value"
	// ChangeLeftovers: HOPS 2's leftovers removed (a count only: no detail is useful there).
	ChangeLeftovers = "leftovers"
	// ChangeClamped: a number outside what HOPS allows, brought inside it.
	ChangeClamped = "clamped"
	// ChangeRounded: a number that must be whole, rounded.
	ChangeRounded = "rounded"
	// ChangeColourWritten (reason colour-filled): a colour background's empty colour, filled with the colour it showed.
	// A colour only written another way (capitals, spaces) looks the same, so it isn't listed (Task 5.B1b, S1).
	ChangeColourWritten = "colour-written"
	// ChangeColourDropped: a colour HOPS can't read, removed; or (reasonSeeThrough) the see-through part of one it keeps.
	ChangeColourDropped = "colour-dropped"
	// ChangeFolderColour: an old colour background turned into the folder's own colour. Reason says
	// what happened to its opacity (reasonOpacityCarried, reasonOwnOpacityKept, or none).
	ChangeFolderColour = "folder-colour"
	// ChangeFolderColourDropped: an old colour background dropped (reasonHasOwnColour,
	// reasonUnreadable).
	ChangeFolderColourDropped = "folder-colour-dropped"
	// ChangePictureMerged: a picture identical to one already in the list; that entry (New) is used.
	ChangePictureMerged = "picture-merged"
	// ChangePictureMissing: a picture of yours that isn't in the data folder; removed. Reason says what
	// shows now.
	ChangePictureMissing = "picture-missing"
	// ChangePictureUnusable: a picture HOPS can't use (not a picture, unreadable, too big); removed.
	ChangePictureUnusable = "picture-unusable"
	// ChangePictureFromData: a picture written inside the old data (a data: address), now one of yours (New).
	ChangePictureFromData = "picture-from-data"
	// ChangeOutsideCopied: a picture at another website, copied into HOPS by the one-time pass.
	ChangeOutsideCopied = "outside-copied"
	// ChangeOutsideRemoved: a picture at another website the one-time pass couldn't copy; removed.
	ChangeOutsideRemoved = "outside-removed"
	// ChangeOutsideBuiltIn: a picture at another website that is one of HOPS's own built-in icons.
	ChangeOutsideBuiltIn = "outside-built-in"
	// ChangeBuiltInMissing: a built-in icon or background this HOPS doesn't have.
	ChangeBuiltInMissing = "built-in-missing"
	// ChangeUnknownValue: a value HOPS doesn't know (or of the wrong type). With a reasonReadAs…
	// reason it is still read as it did; otherwise it is removed.
	ChangeUnknownValue = "unknown-value"
	// ChangeNoAddress: a link tile with no address, kept so (owner, 2026-11-29); Check database finds it.
	ChangeNoAddress = "no-address"
	// ChangeOldName: a value under an old name HOPS once stored, now under its name.
	ChangeOldName = "old-name"
	// ChangeUnknownField: a setting HOPS doesn't know, not kept.
	ChangeUnknownField = "unknown-field"
	// ChangeAddressGiven: a dashboard given an address (reasonNoAddress, reasonAddressTaken,
	// reasonAddressTakenAgain, reasonAddressUnusable, reasonAddressOnePart).
	ChangeAddressGiven = "address-given"
	// ChangeNameGiven: a dashboard with no name (every release let Rename save none) given one (dashboardNames); its
	// name now is the place's.
	ChangeNameGiven = "name-given"
	// ChangeNoDashboards: the data held no dashboards (normally it holds some, R2).
	ChangeNoDashboards = "no-dashboards"
	// ChangeSizeSet: a HOPS 2 tile size HOPS doesn't know, set to Medium (configdoc.MigrateV2WithLayout).
	ChangeSizeSet = "size-set"
	// ChangeV2Setting: a HOPS 2 setting HOPS 3 doesn't use (configdoc.V2GlobalsNotCarried).
	ChangeV2Setting = "v2-setting"
	// ChangeFolderGrown: a folder made bigger to its 3.2 minimum (configdoc's layout upgrade).
	ChangeFolderGrown = "folder-grown"
	// ChangeInnerClosed: folders inside folders closed (configdoc's layout upgrade; a count).
	ChangeInnerClosed = "inner-folders-closed"
	// ChangeScriptNoComputer: a remote script tile of an imported file whose computer this HOPS hasn't paired, or that
	// names none, removed (owner, 2026-11-29: helpers are new in 3.2, and a file doesn't carry them; dropUnpairedScripts).
	ChangeScriptNoComputer = "script-no-computer"
	// ChangeScriptSignedInOnly: a remote script tile of an imported file that let anyone who can see its dashboard run it,
	// brought in for Only people signed in to HOPS, as every imported remote script tile is (Task 5.A5b, pen test B7: a
	// file must not make a public tile that runs a script on a computer paired here). An import's line only, never in a
	// stored list (the upgrade and a restore bring in no file), so not in ChangeKinds, whose kinds the stored list's
	// CHECK holds.
	ChangeScriptSignedInOnly = "script-signed-in-only"
	// ChangeTextColourShown: a folder whose saved Light or Dark text colour the older HOPS never showed, kept so HOPS
	// 3.2 shows it (configdoc's layout upgrade; one per folder; owner, 2026-12-09): one with no colour of its own, not
	// an outline; and, for 3.0's data only, an outline folder, coloured or not (review L3).
	ChangeTextColourShown = "text-colour-shown"
	// ChangeAddressHasKey: a tile's address or away address (Field) holds a password or key an older import brought
	// in (Task 166's one-time check, a line of the upgrade's list since phase 3.6c); kept as it was. Never the key.
	ChangeAddressHasKey = "address-has-key"
	// ChangeNameTooLong: a dashboard's or a tab's name (Place) longer than HOPS now allows (MaxDashboardNameRunes), kept
	// whole (phase 3.9 b13d: HOPS 2 had no limit, and 3.0's and 3.1's upgrades from it kept such a name); a save of its
	// dashboard asks for a shorter one.
	ChangeNameTooLong = "name-too-long"
)

// Place is where a change is, as the names the admin knows (values, not a sentence).
type Place struct {
	// Kind: PlaceDashboard, PlaceTab, or an item kind (KindLink, KindFolder…); "" = the whole data.
	Kind string `json:"kind,omitempty"`
	// Name is the thing's own name; Dashboard, Tab and Folder the names of what it is in.
	Name      string `json:"name,omitempty"`
	Dashboard string `json:"dashboard,omitempty"`
	Tab       string `json:"tab,omitempty"`
	Folder    string `json:"folder,omitempty"`
	// Part: PartBackground for the thing's background; "" the thing itself.
	Part string `json:"part,omitempty"`
}

// The places that aren't an item kind, and the parts.
const (
	PlaceDashboard = "dashboard"
	PlaceTab       = "tab"
	PartBackground = "background"
	// PartColourBackground: a colour background (its value is its colour).
	PartColourBackground = "colour-background"
)

// thing is the name of the place's own thing: the dashboard's for a dashboard, the tab's for a tab,
// the tile's or folder's otherwise.
func (p Place) thing() string {
	switch p.Kind {
	case PlaceDashboard:
		return p.Dashboard
	case PlaceTab:
		return p.Tab
	}
	return p.Name
}

// A Change is one thing the conversion changed, as a fact.
type Change struct {
	Kind  string `json:"kind"`
	Place Place  `json:"place,omitzero"`
	// Field is the old data's name for the value ("color", "noteTail"); WordsFor names it.
	Field string `json:"field,omitempty"`
	// Reason is a key (the reason… constants) WordsFor words: what hid a value, what shows now.
	Reason string `json:"reason,omitempty"`
	// Old and New are the values as data (text, a number, yes/no; nil for none). Words show only what
	// R4 allows (never a colour code or a picture's data); Detail shows them.
	Old any `json:"old,omitempty"`
	New any `json:"new,omitempty"`
	// Count is how many, for a counted kind (leftovers, folders closed).
	Count int `json:"count,omitempty"`
	// ID is the inner reference of the dashboard, tab, tile or folder (technical: HOPS's log, the tests).
	ID string `json:"id,omitempty"`
	// Cause is the raw technical cause of something that went wrong (an error's own words): HOPS's log only.
	Cause string `json:"cause,omitempty"`
	// ShowsNow is what shows in place of a picture that was removed (one of ShowsNowChoices; "" when nothing
	// was removed): one column for it, beside the reason why (batch-2 review, W4).
	ShowsNow string `json:"showsNow,omitempty"`
	// Shortened: a value was too long to keep whole, so HOPS kept its start (read back from a stored listing).
	Shortened bool `json:"shortened,omitempty"`
	// Moved is what a folder's growth pushed down to make room (ChangeFolderGrown), each at its new place:
	// named on the folder's line, never moved without being listed (upgrade_change_moved).
	Moved []MovedItem `json:"moved,omitempty"`
	// At is a moment the line names (ms UTC; 0 for none): a backup's made-at, so the line names the backup as
	// Settings › Backups shows it (review L16). Its words carry BackupMomentMark where the page puts it.
	At int64 `json:"at,omitempty"`
	// Release is the release line the old data came from (OldConverted.Release: "3.0", "3.1", "2"; "" when HOPS
	// can't tell), for the lines that name it: the backups line, folders closed, a folder's text colour, an icon of a
	// set HOPS doesn't include. Never stored on a line: the report keeps it once (ItemUpgradedFrom), and readChanges
	// fills it in (review L1).
	Release string `json:"release,omitempty"`
	// outline marks, in memory only, a text-colour line about an outline folder (configdoc's TextColorsShownOutline):
	// 3.1 showed its text colour and 3.0 didn't, so the upgrade keeps the line only for 3.0's data (outlineLines;
	// review L3). Never stored: a line that reaches the report is true for its release. An import of a 3.0 or 3.1
	// file, which can't tell which, keeps it, and its line names both (import_old.go).
	outline bool
	// reused marks, in memory only, a picture copied from another website (ChangeOutsideCopied) that was already an
	// entry of the list, so the door added nothing: neither an import nor the upgrade counts it as copied in (copiedIn).
	reused bool
	// beforeImport marks, in memory only, a line of an import's preview (ImportPreviewLines): worded for what the
	// import will do, not what it did. Never stored.
	beforeImport bool
	// refusal, in memory only, is why an upload's checks refused an imported picture (ChangePictureUnusable), in the
	// upload's words (upload_checks.go). Never stored.
	refusal string
	// pictureRef is, in memory only, the picture address an old file named a built-in HOPS doesn't have by (a
	// ChangeBuiltInMissing from an icon's /api/icons/dashboard/x.svg, or a background's /presets/x.jpg), so an import
	// can name it by its file name, as the old import did (import_file_pictures.go). "" for a built-in named by its
	// key. Never stored.
	pictureRef string
}

// MovedItem is an item on the same tab moved down to make room for a folder made bigger: its inner
// reference (HOPS's log), its name as it was, its kind (one of ItemKinds: the line says "the tile", "the folder"; review
// L9) and its new place (HOPS's log).
type MovedItem struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
}

// Words is the change in plain words for the admin.
func (c Change) Words() string {
	if c.Shortened {
		return WordsFor(c) + " (a value was too long to keep whole, so HOPS kept its start)"
	}
	return WordsFor(c)
}

// Detail is the technical side: the inner reference, the field and the values, for HOPS's log (logListed).
func (c Change) Detail() string {
	if d, ok := upgradeDetail(c); ok {
		return d
	}
	var parts []string
	if !slices.Contains(ChangeKinds, c.Kind) {
		parts = append(parts, "kind "+trunc(c.Kind)) // a kind with no words is still said (WordsFor)
	}
	if c.ID != "" {
		parts = append(parts, "id "+trunc(c.ID))
	}
	if c.Field != "" {
		parts = append(parts, "field "+c.Field)
	}
	if c.Old != nil {
		parts = append(parts, "was "+detailValue(c.Old))
	}
	if c.New != nil {
		parts = append(parts, "now "+detailValue(c.New))
	}
	if c.Cause != "" {
		parts = append(parts, c.Cause)
	}
	for _, m := range c.Moved {
		parts = append(parts, fmt.Sprintf("moved %s to x %d, y %d", trunc(m.ID), m.X, m.Y))
	}
	return strings.Join(parts, ", ")
}

// detailValue is a value for HOPS's log: short, and a picture's data never in full.
func detailValue(v any) string {
	if s, ok := v.(string); ok {
		return trunc(refShort(s))
	}
	return trunc(plainValue(v))
}

// plainValue is a value as plain, language-free text for HOPS's log (never JSON, never Go's own formatting): a
// group as its names and values ("(cols 2, rows -)"), a list as its items, yes/no as true or false.
func plainValue(v any) string {
	switch t := v.(type) {
	case nil:
		return "-"
	case string:
		if isDataAddress(t) {
			return "data:…" // a picture's data, never shown or kept
		}
		return t
	case bool:
		return strconv.FormatBool(t)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case shownValue:
		return t.text
	case DataPictureMark:
		return refShort("data:") // its words, as a data: address is shown
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = k + " " + plainValue(t[k])
		}
		return "(" + strings.Join(parts, ", ") + ")"
	case []any:
		parts := make([]string, len(t))
		for i, x := range t {
			parts[i] = plainValue(x)
		}
		return "(" + strings.Join(parts, ", ") + ")"
	}
	return "a value HOPS couldn't show"
}

// The reasons.
const (
	// What hid a value (ChangeHidden).
	reasonNoIconOn = "no-icon-on"
	// reasonNoIconToShow: a tab or a note with no icon chosen draws none, so its icon background and icon opacity
	// showed on nothing (Task 5.A3c, owner 2026-12-20).
	reasonNoIconToShow     = "no-icon-to-show"
	reasonPictureIconShown = "picture-icon-shown"
	reasonLeftOff          = "left-text-off"
	reasonTitleOff         = "title-off"
	reasonNoteOpensNothing = "note-opens-nothing"
	reasonScriptRuns       = "script-runs"
	reasonNoteShowsIcon    = "note-shows-icon"
	reasonTileSquare       = "tile-square"
	reasonInnerMaxTiles    = "inner-folder-only"
	reasonShapeNoTab       = "shape-no-tab"
	reasonFolderIconHidden = "folder-icon-hidden"
	reasonItemsOwnSize     = "items-own-size"
	reasonUseBehind        = "use-behind"
	reasonColourNoPictures = "colour-no-pictures"
	reasonPictureOne       = "picture-one"
	reasonSlideshowOwn     = "slideshow-own"
	reasonUnknownKind      = "unknown-background-kind"
	reasonColourNoFit      = "colour-no-fit"
	reasonColourFilled     = "colour-filled"
	reasonSeeThrough       = "colour-see-through"
	reasonNotSlideshow     = "not-slideshow"
	reasonNoPictureChosen  = "no-picture-chosen"
	reasonCheckOff         = "check-off"
	reasonPinnedOnly       = "pinned-only"
	reasonDroopCentre      = "droop-centre"
	reasonTapedOnly        = "taped-only"
	reasonBubbleOnly       = "bubble-only"
	reasonStickyOnly       = "sticky-only"
	reasonWentWithColour   = "went-with-colour"
	// What shows now (pictures removed).
	reasonGenericIcon    = "generic-icon"
	reasonBehind         = "behind"
	reasonSlideGone      = "slide-gone"
	reasonSlideshowEmpty = "slideshow-empty"
	// An unknown value still read as it did (ChangeUnknownValue).
	reasonReadStopped   = "read-stopped"
	reasonReadOpen      = "read-open"
	reasonReadLink      = "read-link"
	reasonReadCheckOff  = "read-check-off"
	reasonReadCrossfade = "read-crossfade"
	reasonReadBehind    = "read-behind"
	reasonReadGlobal    = "read-global"
	// A picture HOPS can't use (ChangePictureUnusable).
	reasonNotAPicture = "not-picture" // one spelling with the removed-pictures reason (batch-2 review, W4)
	reasonUnreadable  = "unreadable"
	reasonTooBig      = "too-big"
	// The folder colour ruling.
	reasonOpacityCarried = "opacity-carried"
	reasonOwnOpacityKept = "own-opacity-kept"
	reasonHasOwnColour   = "has-own-colour"
	// A dashboard's address.
	reasonNoAddress         = "no-address"
	reasonAddressTaken      = "address-taken"
	reasonAddressTakenAgain = "address-taken-again"
	// reasonAddressUnusable: its address breaks the address rule (DashboardAddressProblem): a released HOPS 2 kept any
	// address typed, and HOPS 3.0 and 3.1 carried it on. Old is the address, New the one it has now.
	reasonAddressUnusable = "address-unusable"
	// reasonAddressOnePart: its address had several parts ("/home/media"), which the route never opens (Task 5.A3c,
	// owner 2026-12-20): it now has the same address in one part, each "/" inside it made "-" (then the next free one).
	// Old is the address, New the one it has now.
	reasonAddressOnePart = "address-one-part"
)

var changeReasonWords = map[string]string{
	reasonNoIconOn:         `"No icon" was on`,
	reasonNoIconToShow:     "it has no icon",
	reasonPictureIconShown: "its picture icon was shown instead",
	reasonLeftOff:          "the left text was switched off",
	reasonTitleOff:         "the title was switched off",
	reasonNoteOpensNothing: "a note doesn't open anything",
	reasonScriptRuns:       "a remote script tile runs its script",
	reasonNoteShowsIcon:    "a note shows its icon when it has one",
	reasonTileSquare:       "a tile is always its size's square",
	reasonInnerMaxTiles:    "only a folder inside a folder has one",
	reasonShapeNoTab:       "its shape has no tab",
	reasonFolderIconHidden: "its title is hidden, and closed it shows what's inside",
	reasonItemsOwnSize:     "when open, its tiles are each at their own size",
	reasonUseBehind:        `it was set to "Use what's behind"`,
	reasonColourNoPictures: "a colour background shows only its colour",
	reasonPictureOne:       "an image background shows just one",
	reasonSlideshowOwn:     "a slideshow shows its own backgrounds",
	reasonUnknownKind:      "the background's kind isn't one HOPS knows",
	reasonColourNoFit:      "a colour background has no fit",
	reasonColourFilled:     "it had no colour, so HOPS showed dark slate",
	reasonNotSlideshow:     "only a slideshow moves from background to background",
	reasonNoPictureChosen:  "it had no background chosen",
	reasonCheckOff:         "its status check was off",
	reasonPinnedOnly:       "only a pinned note has a pin",
	reasonDroopCentre:      "a note droops only when its pin is at the left or the right",
	reasonTapedOnly:        "only a taped note has tape",
	reasonBubbleOnly:       "only a speech or thought bubble has a tail",
	reasonStickyOnly:       "only a sticky note has a fold",
	reasonWentWithColour:   "it went with the old colour background, which couldn't be used",
	reasonGenericIcon:      "HOPS now shows its plain icon",
	reasonBehind:           "it now shows what's behind it",
	reasonSlideGone:        "its slideshow goes on without it",
	reasonSlideshowEmpty:   "with none of its slideshow's backgrounds left, it now shows what's behind it",
	reasonReadStopped:      "the checks stay stopped here, as they were",
	reasonReadOpen:         "it is open, as it was drawn",
	reasonReadLink:         "it is a link tile, as it was drawn",
	reasonReadCheckOff:     "its status check stays off, as it was",
	reasonReadCrossfade:    "it moves as Crossfade, the default, as it did",
	reasonReadBehind:       "it uses what's behind, as it did",
	reasonReadGlobal:       "it follows the global setting, as it did",
}

// fieldWords names an old field ("its …").
var fieldWords = map[string]string{
	"name": "its name", "description": "its description", "size": "its size", "color": "its colour",
	"iconBgColor": "its icon's backing colour", "opacity": "its opacity", "textOpacity": "its text opacity",
	"iconOpacity": "its icon opacity", "textColor": "its text colour", "icon": "its icon", "iconUrl": "its icon",
	"noIcon": `its "No icon" switch`, "url": "its address", "awayUrl": "its away address", "openMode": "its way of opening",
	"statusCheck": "its status check", "enabled": "its status check switch", "timeoutSeconds": "its check's wait",
	"mustContain": `its "must contain" text`, "upCodes": "its status codes", "shape": "its shape", "pin": "its pin",
	"pinColor": "its pin's colour", "pinMetal": "its pin's metal", "notePinAt": "its pin's place", "noteDroop": "its droop",
	"tape": "its tape", "noteTail": "its tail", "noteFold": "its fold", "computer": "its computer", "action": "its script",
	"showOutput": `its "Show the output" switch`, "whenClicked": "its click choice", "stopAfterMinutes": "its stop-after time",
	"signedInOnly": `its "Signed-in only" switch`, "display": "its open or closed setting",
	"contentSize": "its contents size", "itemSizing": `its "When open, its tiles are" choice`, "tabPosition": "its tab position",
	"minimisedIcon": "its closed look", "showTitle": `its "Show title" switch`, "statusChecksEnabled": `its "Status checks" setting`,
	"maxTiles": "its most tiles per page", "cols": "its most tiles across a page", "rows": "its most tiles down a page",
	"placement": "its own width and height", "x": "its place across the tab", "y": "its place down the tab",
	"w": "its open width", "h": "its open height", "path": "its address", "adminOnly": `its "Admin only" switch`,
	"newItemSize": "its size for new tiles", "leftText": "its header's left text", "centerTitle": "its header's title text",
	"showLeft": "its header's left text switch", "showCenter": "its header's title switch",
	"type": "its kind", "value": "its image or colour", "images": "its slideshow backgrounds", "fit": "its fit",
	"interval": "its time per background", "transition": "its transition", "transitionDuration": "its transition time",
	"overlayOpacity": "its overlay", "overlayBlur": "its overlay's blur", "inherit": `its "Use what's behind" switch`,
	"background": "its background", "id": "its inner reference", "root": "its tiles and folders",
	"content": "its tiles and folders", "children": "its tiles and folders", "header": "its header", "settings": "its own settings",
}

// dashboardOverrideKeys are a dashboard's own settings, by the global setting each overrides: their labels are
// the settings' own (settingLabels), never a copy (batch-2 review W6).
var dashboardOverrideKeys = map[string]string{
	"statusCheckIntervalMinutes": settings.KeyStatusCheckIntervalMinutes,
	"statusCheckTimeoutSeconds":  settings.KeyStatusCheckTimeoutSeconds,
	"editIdleTimeoutMinutes":     settings.KeyEditModeIdleTimeoutMinutes,
	"animatedFolderBackgrounds":  settings.KeyFoldersAnimatedBackgrounds,
}

// colourFields hold colours: their values never reach the words (R4).
var colourFields = map[string]bool{"color": true, "iconBgColor": true, "pinColor": true}

func whatField(field string) string {
	if w, ok := fieldWords[field]; ok {
		return w
	}
	if key, ok := dashboardOverrideKeys[field]; ok {
		return "its " + quotedText(settingLabels[key]) + " setting"
	}
	return "its setting " + quotedText(field)
}

// pictureWhat names what a picture was to the thing: a background is a "background" (owner, 2026-11-21, Task 112).
func pictureWhat(field string) string {
	switch field {
	case "value":
		return "its background"
	case "images":
		return "one of its slideshow's backgrounds"
	}
	return "its icon"
}

// usedWhat is what the thing used, for a line about the file behind it: "a background", "a slideshow background", or
// "a picture as its icon".
func usedWhat(field string) string {
	switch field {
	case "value":
		return "a background"
	case "images":
		return "a slideshow background"
	}
	return "a picture as its icon"
}

// placeWords names a place: "the tile "Plex" in the folder "Media" on the "Home" tab of the dashboard
// "Main"", "the background of …".
func placeWords(p Place) string {
	dash := "the dashboard " + quotedText(nameOr(p.Dashboard))
	var w string
	switch p.Kind {
	case "":
		return ""
	case PlaceDashboard:
		w = dash
	case PlaceTab:
		w = "the " + quotedText(nameOr(p.Tab)) + " tab of " + dash
	default:
		w = "the " + kindWord(p.Kind) + " " + quotedText(nameOr(p.Name))
		if p.Folder != "" {
			w += " in the folder " + quotedText(nameOr(p.Folder))
		}
		w += " on the " + quotedText(nameOr(p.Tab)) + " tab of " + dash
	}
	if p.Part == PartBackground || p.Part == PartColourBackground {
		w = "the background of " + w
	}
	return w
}

// The reader's side (Ruling R29; owner, 2026-12-05: "is it important, what effect has it had on my dashboard(s), what
// (if anything) do I need to do?"). Every line starts with where the reader finds what it is about (Dashboard "d", tab
// "t"; or the screen or part of HOPS: Settings, Icons, Backgrounds, Discovery, Backups, Signing in, Status checks,
// Tidy-up, HOPS's data folder), says what happened to their things in their words, then what to do with the exact
// clicks, or "Nothing to do". No field name, key, inner reference, code, address or file name is in a line: HOPS's
// log has them (logListed). A line that asks something of the reader is a "look at" line (Change.LookAt), shown first.

// nothingToDo ends a line that asks nothing of the reader.
const nothingToDo = "Nothing to do"

// whereWords is where a place is, as the reader finds it: `Dashboard "Home", tab "Apps"`; "" for the whole data.
func whereWords(p Place) string {
	switch p.Kind {
	case "":
		return ""
	case PlaceDashboard:
		return "Dashboard " + quotedText(nameOr(p.Dashboard))
	}
	return "Dashboard " + quotedText(nameOr(p.Dashboard)) + ", tab " + quotedText(nameOr(p.Tab))
}

// thingWords names the place's own thing: `the folder "Media"`, `the tile "Plex" in the folder "Media"`, "the
// dashboard", "the tab"; its background when the line is about that.
func thingWords(p Place) string {
	var w string
	switch p.Kind {
	case PlaceDashboard:
		w = "the dashboard"
	case PlaceTab:
		w = "the tab"
	case "":
		w = "your old data"
	default:
		w = "the " + kindWord(p.Kind) + " " + quotedText(nameOr(p.Name))
		if p.Folder != "" {
			w += " in the folder " + quotedText(nameOr(p.Folder))
		}
	}
	if p.Part == PartBackground || p.Part == PartColourBackground {
		switch p.Kind {
		case PlaceDashboard, PlaceTab:
			return w + "'s background"
		}
		return "the background of " + w
	}
	return w
}

// thingAlone is the thing again, short ("the folder", "the tile", "the dashboard"), for the line's second sentence.
func thingAlone(p Place) string {
	switch p.Kind {
	case PlaceDashboard:
		return "the dashboard"
	case PlaceTab:
		return "the tab"
	case "":
		return "your dashboards"
	}
	return "the " + kindWord(p.Kind)
}

// editWords are the clicks that open the thing's own dialog.
func editWords(p Place) string {
	kind := p.Kind
	if kind == "" {
		kind = PlaceDashboard
	}
	return "open the dashboard, click the pencil in the top bar, then " + placePencil(kind, false)
}

// placePencil is where to click, once in edit mode, to open a kind of place's own dialog: for one ("the tile's
// pencil") or for each of several ("each tile's pencil"). The one wording of it: editWords, eachPlaceSteps and the
// import's picture lines (pictureClicks) take it (review 3.6c list r12, R12-6).
func placePencil(kind string, several bool) string {
	switch kind {
	case PlaceDashboard:
		return "Dashboard in the bar at the bottom"
	case PlaceTab:
		if several {
			return "the pencil next to each tab's name"
		}
		return "the pencil next to the tab's name"
	}
	if several {
		return "each " + kindWord(kind) + "'s pencil"
	}
	return "the " + kindWord(kind) + "'s pencil"
}

// scriptTileBack is the step of a remote script tile an import left out (ChangeScriptNoComputer): pair its computer
// here, then add the tile; severalSteps has its words for several.
const scriptTileBack = "To add it: on Settings › HOPS helpers, click Add a computer to pair that computer with this " +
	"HOPS; then open the dashboard, click the pencil in the top bar, then Add tile in the bar at the bottom, and choose " +
	"Remote script under Tile type"

// scriptSignedInWords is the remote script tile dialog's choice under Who can run it that keeps signed-out viewers from
// running the script (EntryEditModal.svelte).
const scriptSignedInWords = "Only people signed in to HOPS"

// lineAt is a line about a place: where, then what.
func lineAt(p Place, what string) string {
	where := whereWords(p)
	if where == "" {
		where = "Your dashboards"
	}
	return where + ": " + what
}

// isBackgroundField: the field holds a background's picture or colour (a line about it says "background").
func isBackgroundField(c Change) bool {
	return c.Field == "value" || c.Field == "images" || c.Place.Part == PartBackground || c.Place.Part == PartColourBackground
}

// chooseAnother is the "To choose another" step for a picture that was removed: an icon, or a background.
func chooseAnother(c Change) string {
	if isBackgroundField(c) {
		return "To choose another: " + editWords(c.Place) + ", and choose a background"
	}
	return "To choose another: " + editWords(c.Place) + ", and pick an icon"
}

// yourPictureWords names the icon or background of yours a removed picture was (New, its name: `your icon "Router"`);
// "" when it wasn't one of yours with a name.
func yourPictureWords(c Change) string {
	name := textOf(c.New)
	if name == "" {
		return ""
	}
	if isBackgroundField(c) {
		return "your background " + quotedText(name)
	}
	return "your icon " + quotedText(name)
}

// ownBackground: the line is about a tab's or a dashboard's own background, said as "the tab's background …"
// (review 3.6c list r5, R5-3), so a line for several says "each tab's background …".
func ownBackground(c Change) bool {
	return c.Field == "value" && (c.Place.Kind == PlaceTab || c.Place.Kind == PlaceDashboard)
}

// changeIt is the "To change it" step for a value of the thing.
func changeIt(c Change) string { return "To change it: " + editWords(c.Place) }

// looksTheSame: the thing looks as it did.
func looksTheSame(c Change) string {
	return upperFirst(thingAlone(c.Place)) + " looks exactly as before"
}

// WordsFor is the plain words of c, made when it is shown.
func WordsFor(c Change) string {
	if w, ok := countedWords(c, 1); ok { // the kinds whose lines can repeat: one function for one and for several
		return w
	}
	if w, ok := oldWords(c); ok {
		return w
	}
	if w, ok := folderWords(c); ok {
		return w
	}
	if w, ok := upgradeWords(c); ok {
		return w
	}
	thing := thingWords(c.Place)
	owner := c.Place // the thing a picture line is about, never "the background of …": its field says which picture
	owner.Part = ""
	pic := thingWords(owner)
	what := whatField(c.Field)
	if c.Place.Part == PartColourBackground && c.Field == "value" {
		what = "its colour"
	}
	reason := changeReasonWords[c.Reason]
	if s, isShape := c.New.(string); c.Kind == ChangeHidden && isShape && c.Place.Kind == KindNote && noteHides[c.Reason] {
		reason += ", and this note is " + noteWords[s]
	}
	switch c.Kind {
	case ChangeHidden:
		if reason != "" {
			reason = " (" + reason + ")"
		}
		return lineAt(c.Place, thing+" had "+what+" saved, though it never showed"+reason+", so it was removed. "+
			looksTheSame(c)+". "+nothingToDo)
	case ChangeLeftovers:
		return fmt.Sprintf("Tidy-up: %s left over from HOPS 2, which HOPS 3 never used, %s removed from your dashboards. "+
			"Nothing you see has changed. %s", countOf(c.Count, "setting"), wasWere(c.Count), nothingToDo)
	case ChangeClamped:
		looks := ", and may look a little different" // what shows; a length of time says no more than its new value (L13)
		if secondsFields[c.Field] || minutesFields[c.Field] {
			looks = ""
		}
		return lineAt(c.Place, thing+" had "+what+" set to "+valueWords(c.Field, c.Old)+", outside what HOPS allows, so it is now "+
			valueWords(c.Field, c.New)+looks+". "+changeIt(c))
	case ChangeRounded:
		return lineAt(c.Place, thing+" had "+what+" set to "+valueWords(c.Field, c.Old)+", which must be a whole number, so it is now "+
			valueWords(c.Field, c.New)+". "+nothingToDo)
	case ChangeColourWritten:
		return lineAt(c.Place, thing+" had no colour chosen, so HOPS showed dark slate. That colour is now chosen, so "+
			thingAlone(c.Place)+" looks exactly as before. "+nothingToDo)
	case ChangeColourDropped:
		background := c.Place.Part == PartColourBackground
		if c.Reason == reasonSeeThrough {
			had, step := "had "+what+" set to a see-through colour", "To choose a colour: "+editWords(c.Place)
			if background {
				had, step = "had a see-through colour", chooseAnother(c)
			}
			return lineAt(c.Place, thing+" "+had+". HOPS 3.2.0 keeps the colour, but not how see-through it was, so "+
				thingAlone(c.Place)+" may look a little different. "+step)
		}
		if background {
			return lineAt(c.Place, thing+" was a colour HOPS couldn't read, so it was removed and "+showsNow(c)+". "+chooseAnother(c))
		}
		return lineAt(c.Place, thing+" had "+what+" set to a colour HOPS couldn't read, so it was removed and the default "+
			"colour shows instead. To choose a colour: "+editWords(c.Place))
	case ChangeFolderColour:
		w := thing + " had an old colour background, which is now its own colour"
		switch c.Reason {
		case reasonOpacityCarried:
			w += ", at " + valueWords("opacity", c.New) + " opacity, as the background showed it"
		case reasonOwnOpacityKept:
			w += ", at its own opacity (" + valueWords("opacity", c.New) + ")"
		}
		return lineAt(c.Place, w+". "+looksTheSame(c)+". "+nothingToDo)
	case ChangeFolderColourDropped:
		if c.Reason == reasonUnreadable {
			return lineAt(c.Place, thing+" had an old colour background whose colour HOPS couldn't read, so it was removed. "+
				"To give it a colour: "+editWords(c.Place)+", and choose Colour")
		}
		return lineAt(c.Place, thing+" had both a colour of its own and an old colour background. HOPS 3.2.0 keeps its own "+
			"colour, so the old background was removed. If it looks different, to change its colour: "+editWords(c.Place)+
			", and choose Colour")
	case ChangePictureMerged:
		return lineAt(c.Place, pic+" used a picture that is the same as "+quotedText(textOf(c.New))+" in "+yoursList(c)+
			", so HOPS keeps one copy and uses it here too. "+looksTheSame(c)+". "+nothingToDo)
	case ChangePictureMissing:
		// Which of your icons or backgrounds it was, when it was one of yours with a name (review r30, R30-6).
		if yours := yourPictureWords(c); yours != "" {
			if ownBackground(c) {
				return lineAt(c.Place, thingAlone(c.Place)+"'s background was "+yours+", whose picture HOPS couldn't find among "+
					"its files, so it was removed and "+showsNow(c)+". "+chooseAnother(c))
			}
			as := ""
			if c.Field == "value" {
				as = " as its background"
			}
			return lineAt(c.Place, pic+" used "+yours+as+", whose picture HOPS couldn't find among its files, so it was removed "+
				"and "+showsNow(c)+". "+chooseAnother(c))
		}
		if ownBackground(c) {
			return lineAt(c.Place, thingAlone(c.Place)+"'s background was one HOPS couldn't find among its files, so it "+
				"was removed and "+showsNow(c)+". "+chooseAnother(c))
		}
		return lineAt(c.Place, pic+" used "+usedWhat(c.Field)+" that HOPS couldn't find among its files, so it "+
			"was removed and "+showsNow(c)+". "+chooseAnother(c))
	case ChangePictureUnusable:
		if c.beforeImport { // an import's preview: a picture kept inside the file's address (data:), told before it
			now := "can't be read"
			if c.Reason == reasonTooBig {
				now = "is bigger than HOPS takes"
			}
			return lineAt(c.Place, pic+" uses "+usedWhat(c.Field)+" kept inside the file that "+now+". If you bring in "+
				"its dashboard, the import removes it and lists what shows instead and what to do")
		}
		why := "wasn't a picture HOPS can use"
		switch c.Reason {
		case reasonUnreadable:
			why = "couldn't be read"
		case reasonTooBig:
			why = "was bigger than HOPS takes"
		case reasonNotAddress:
			why = "wasn't at an address HOPS can use"
		case reasonEmptyFile:
			why = emptyFileWords
		}
		if c.refusal != "" {
			why = "HOPS can't use: " + c.refusal // its reason may hold brackets of its own, so never in brackets
		}
		kept := "" // a picture from a website: its old address is kept, as for one HOPS couldn't copy (b14)
		if isOutside(textOf(c.Old)) {
			kept = oldAddressKept
		}
		if ownBackground(c) {
			bg := thingAlone(c.Place) + "'s background " + why
			if why == "wasn't a picture HOPS can use" { // never "a picture that wasn't a picture" (review 3.6c list r3, P3)
				bg = thingAlone(c.Place) + "'s background was a file that wasn't a picture HOPS can use"
			}
			if c.refusal != "" {
				bg = thingAlone(c.Place) + "'s background was a picture HOPS can't use: " + c.refusal
			}
			return lineAt(c.Place, bg+", so it was removed and "+showsNow(c)+". "+kept+chooseAnother(c))
		}
		return lineAt(c.Place, pic+" used "+usedWhat(c.Field)+" that "+why+", so it was removed and "+
			showsNow(c)+". "+kept+chooseAnother(c))
	case ChangePictureFromData:
		return lineAt(c.Place, pic+" had its own picture as "+pictureWhat(c.Field)+". It is now "+quotedText(textOf(c.New))+
			" in "+yoursList(c)+", and "+thingAlone(c.Place)+" still uses it. "+nothingToDo)
	case ChangeOutsideCopied:
		// Owner, 2026-12-05 (line 9, "yes").
		from := "a website"
		if c.Place.Kind == KindLink && !isBackgroundField(c) {
			from = "its website"
		}
		keeps := "keeps " + pictureWhat(c.Field)
		if c.Field == "images" {
			keeps = "keeps it"
		}
		return lineAt(c.Place, pic+" used a picture from "+from+" as "+pictureWhat(c.Field)+". HOPS now keeps its own copy "+
			"of that picture, so "+thingAlone(c.Place)+" looks the same and "+keeps+" even when the website is down. "+nothingToDo)
	case ChangeOutsideRemoved:
		return lineAt(c.Place, pic+" used a picture from a website as "+pictureWhat(c.Field)+", and HOPS couldn't copy it"+
			removalWhyBrackets(c.Reason)+", so it was removed and "+showsNow(c)+". "+oldAddressKept+chooseAnother(c))
	case ChangeOutsideBuiltIn:
		return lineAt(c.Place, pic+" used a picture from a website as "+pictureWhat(c.Field)+" that is one of HOPS's own "+
			"built-in icons, so HOPS now uses its own. "+looksTheSame(c)+". "+nothingToDo)
	case ChangeBuiltInMissing:
		// Owner, 2026-12-05 (line 10, "yes"), for an icon from a collection HOPS no longer has.
		key := textOf(c.Old)
		if isBackgroundField(c) || strings.HasPrefix(strings.TrimSpace(key), "/presets/") || strings.HasPrefix(strings.TrimSpace(key), presetPrefix) {
			what := "had a built-in background"
			if c.Field == "images" {
				what = "had a built-in background in its slideshow"
			}
			return lineAt(c.Place, pic+" "+what+" that HOPS 3.2.0 doesn't have, so it was removed and "+showsNow(c)+". "+chooseAnother(c))
		}
		if !builtInSet(key) {
			// A set HOPS doesn't include: every released HOPS fetched such an icon from the internet (Task R3.6c-IC,
			// owner 2026-12-09); "your older HOPS" when HOPS couldn't tell the release.
			now := iconNow(c)
			if now == changeReasonWords[reasonGenericIcon] {
				now = "it shows its plain icon" // HOPS is named just before
			}
			return lineAt(c.Place, pic+" used an icon that "+olderHOPS(c)+" fetched from the "+
				"internet, which HOPS never does now, so "+now+". "+chooseAnother(c))
		}
		return lineAt(c.Place, pic+" has an icon HOPS 3.2.0 doesn't have, so it couldn't be shown and "+iconNow(c)+
			". "+chooseAnother(c))
	case ChangeUnknownValue:
		if c.Field == "openMode" && textOf(c.Old) == hops2PopUp {
			// HOPS 2's pop-up, a way of opening HOPS 2 knew (Task 5.A6b): said as what it was, and what it does now.
			return lineAt(c.Place, thing+" opened in a pop-up, which HOPS 3 doesn't have, so it now opens in a new tab. "+
				"To open it another way: "+editWords(c.Place)+", choose another way under When clicked, open, and click Save")
		}
		w := thing + " had " + what + " set to a value HOPS doesn't know"
		if reason != "" {
			return lineAt(c.Place, w+"; "+reason+". "+nothingToDo)
		}
		return lineAt(c.Place, w+", so it was removed and HOPS uses the default. To check it: "+editWords(c.Place))
	case ChangeScriptSignedInOnly:
		brought := "was brought in"
		if c.beforeImport {
			brought = "will be brought in"
		}
		return lineAt(c.Place, thing+" "+brought+" for "+scriptSignedInWords+" under Who can run it, as every remote "+
			"script tile an import brings in is, so signed-out viewers can't run the script. Nothing to do, unless you want "+
			"anyone who can see the dashboard to run the script: then "+editWords(c.Place)+", choose Anyone who can "+
			"see this dashboard under Who can run it, and click Save")
	case ChangeScriptNoComputer:
		// The file names the tile's computer only by HOPS's inner reference, never by its name, so the line can't name
		// it; it names the script (New), which the reader knows the computer by. "Again" only of a step the reader
		// once took: the file may be another HOPS's.
		why := "the computer it runs its script on isn't paired with this HOPS, and the file doesn't name that computer"
		if textOf(c.Old) == "" {
			why = "the file doesn't say which computer it runs its script on"
		}
		if script := textOf(c.New); script != "" {
			why += " (its script is " + quotedText(script) + ")"
		}
		brought := "wasn't brought in"
		if c.beforeImport {
			brought = "won't be brought in"
		}
		return lineAt(c.Place, thing+" "+brought+", because "+why+". "+scriptTileBack)
	case ChangeNoAddress:
		return lineAt(c.Place, thing+" has no address, so clicking it opens nothing; it was kept as it was. To give it "+
			"one: "+editWords(c.Place)+", and fill in Address")
	case ChangeAddressHasKey:
		which := "Address"
		if c.Field == configdoc.AwayURLKey {
			which = "Away address"
		}
		return lineAt(c.Place, thing+" has a password or key in its "+strings.ToLower(which)+", which everyone who can see "+
			"the dashboard can read. HOPS hasn't changed it. To take it out: "+editWords(c.Place)+", remove the password "+
			"(the name:password@ part) or the key (the part after \"?\" that holds it) from "+which+", and click Save")
	case ChangeNameTooLong:
		// Phase 3.9 b13d (controller): kept whole, never shortened; a save of its dashboard asks for a shorter name.
		field := "Dashboard name"
		if c.Place.Kind == PlaceTab {
			field = "Name"
		}
		limit := counted.Text(MaxDashboardNameRunes)
		kept := "it was kept as it was"
		if c.beforeImport { // an import's preview: what the import will do (b14)
			kept = "the import keeps it as it is"
		}
		return lineAt(c.Place, "its name is longer than "+limit+" characters, the most HOPS now allows; "+kept+". "+
			"Before you next change the dashboard, shorten "+thingAlone(c.Place)+"'s name, or HOPS won't save the change. "+
			"To shorten it: "+editWords(c.Place)+", and change "+field+" to "+limit+" characters or fewer")
	case ChangeOldName:
		return lineAt(c.Place, thing+" had "+what+" saved under an old name HOPS once used. It now has today's name and "+
			"works the same. "+nothingToDo)
	case ChangeAddressGiven:
		switch c.Reason {
		case reasonAddressTaken:
			return lineAt(c.Place, "another dashboard had the same address, so this one now has the address it already "+
				"opened at, "+textOf(c.New)+". Your bookmarks still work. "+nothingToDo)
		case reasonAddressUnusable:
			return lineAt(c.Place, unusableAddressWords(textOf(c.Old), c.ID)+", so it now has "+textOf(c.New)+
				". Bookmarks to its old address don't open it: change them to "+textOf(c.New)+". To choose another "+
				"address: "+editWords(c.Place)+", then Settings, and change Address")
		case reasonAddressOnePart:
			return lineAt(c.Place, "its address, "+textOf(c.Old)+`, has a "/" in the middle, which HOPS can't open, so it now has `+
				textOf(c.New)+". Bookmarks to its old address don't open it: change them to "+textOf(c.New)+". To choose "+
				"another address: "+editWords(c.Place)+", then Settings, and change Address")
		case reasonAddressTakenAgain:
			return lineAt(c.Place, "it had no address of its own, and the one it opened at is another dashboard's, so it now "+
				"has "+textOf(c.New)+". A bookmark to it opens the other dashboard. To choose another address: "+
				editWords(c.Place)+", then Settings, and change Address")
		}
		return lineAt(c.Place, "it had no address of its own, so it now has the address it already opened at, "+
			textOf(c.New)+". Your bookmarks still work. "+nothingToDo)
	case ChangeNameGiven:
		return lineAt(c.Place, "it had no name, so it is now called "+quotedText(nameOr(c.Place.Dashboard))+". To choose another name: "+
			editWords(c.Place)+", and change Dashboard name")
	case ChangeNoDashboards:
		return "Your dashboards: there were no dashboards in your old data, so HOPS starts with none of yours. If you " +
			"expected some, to restore an earlier backup: on Settings › Backups, click " + dbcheck.RestoreButton + " on the row of the backup you want"
	case ChangeSizeSet:
		w := thing + " had a size HOPS doesn't know"
		if v := scalarWords("size", c.Old); v != "" {
			w += " (" + v + ")"
		}
		return lineAt(c.Place, w+", so it is now Medium. To change it: "+editWords(c.Place)+", and choose a size")
	case ChangeV2Setting:
		return v2SettingLine(c)
	case ChangeFolderGrown:
		// Owner, 2026-12-05 (line 7, "yes"); no grid units.
		short, bigger := grownWords(textOf(c.Old), textOf(c.New))
		w := thing + " was too " + short + " for HOPS 3.2.0, so it is now " + bigger
		if len(c.Moved) > 0 {
			w += ", and " + movedWords(c.Moved) + " moved down to make room"
		}
		return lineAt(c.Place, w+". Nothing was lost. Nothing to do, but you may want to look at the tab and tidy it")
	case ChangeInnerClosed:
		return fmt.Sprintf("Your dashboards: %s inside other folders %s closed, because HOPS 3.2.0 opens a folder inside a "+
			"folder in place when you click it (%s showed it as its folder tile anyway). %s", countOf(c.Count, "folder"),
			wasWere(c.Count), olderHOPS(c), nothingToDo)
	case ChangeTextColourShown:
		if c.outline { // an imported 3.0 or 3.1 file, which doesn't say which (phase 3.9 b4); the upgrade clears the mark
			return lineAt(c.Place, thing+" had a text colour saved, which HOPS 3.0.0 and 3.0.1 never showed on an outline folder and "+
				"HOPS 3.1.0 did. HOPS 3.2.0 shows it, so its text may look different. To check or change it: "+
				editWords(c.Place)+", and look at Text colour")
		}
		// Owner, 2026-12-09 ("Folder text colour kept"): kept, so it is shown, with a note to check.
		return lineAt(c.Place, thing+" had a text colour saved that "+olderHOPS(c)+" never showed. HOPS 3.2.0 shows it, so "+
			"its text may look different. To check or change it: "+editWords(c.Place)+", and look at Text colour")
	}
	// A kind with no words is a bug; it is still said, never dropped, with where to report it (the R20 report pattern;
	// no promise of Settings › Logs, which keeps lines only until HOPS next restarts: review r22, R22-2).
	return lineAt(c.Place, "HOPS changed something it has no words for here. "+plainerr.FaultInHOPS+": "+
		"please report it in "+plainerr.ReportWhere+". Nothing else to do")
}

// unknownFieldWords: n settings HOPS doesn't know, saved on the one thing c is about, not kept (one line for them all;
// review 3.6c list fixes, M1).
// An import's preview (beforeImport) says the same of what the import will do.
func unknownFieldWords(c Change, n int) string {
	if c.beforeImport {
		has := "a setting saved that HOPS doesn't know, which nothing shows, so it won't be kept"
		if n > 1 {
			has = counted.Text(n) + " settings saved that HOPS doesn't know, which nothing shows, so they won't be kept"
		}
		return lineAt(c.Place, thingWords(c.Place)+" has "+has+". Nothing you see will change. "+nothingToDo)
	}
	had := "a setting saved that HOPS doesn't know, which nothing showed, so it wasn't kept"
	if n > 1 {
		had = counted.Text(n) + " settings saved that HOPS doesn't know, which nothing showed, so they weren't kept"
	}
	return lineAt(c.Place, thingWords(c.Place)+" had "+had+". Nothing you see has changed. "+nothingToDo)
}

// olderHOPS names the release the old data came from (Release; controller, 2026-12-06, review L14 and Q2): "HOPS
// 3.1.0"; "your HOPS 2"; "your older HOPS" when HOPS couldn't tell which.
func olderHOPS(c Change) string {
	if app := otherApp(c); app != "" {
		return app // a Homer, Dashy or Heimdall file you imported (ImportChangeLines)
	}
	switch r := c.Release; r {
	case "":
		return "your older HOPS"
	case releaseHOPS2:
		return "your HOPS 2" // its 2.x release can't be told, but it is HOPS 2 (controller, 2026-12-06, Q2)
	default:
		return "HOPS " + releaseNumbers(r)
	}
}

// releaseNumbers writes a release line (oldRelease) as the release numbers a reader knows (owner, 2026-12-27: "its
// 3.2.0"): "3.1" is 3.1.0; "3.0" is 3.0.0 or 3.0.1, which keep their data alike and can't be told apart.
func releaseNumbers(line string) string {
	switch line {
	case "3.1":
		return "3.1.0"
	case release30:
		return "3.0.0 or 3.0.1"
	}
	return line
}

// movedWords names what a folder made bigger pushed down, each by its kind (owner, 2026-12-05, line 7: "the
// folders/tiles "<a>" and "<b>""; review L9): `the tiles "a" and "b"` when all are one kind, else `the tile "a" and
// the folder "b"`.
func movedWords(moved []MovedItem) string {
	same := true
	for _, m := range moved {
		same = same && kindWord(m.Kind) == kindWord(moved[0].Kind)
	}
	names := make([]string, len(moved))
	for i, m := range moved {
		names[i] = quotedText(nameOr(m.Name))
		if !same {
			names[i] = "the " + kindWord(m.Kind) + " " + names[i]
		}
	}
	if !same {
		return andList(names)
	}
	kind := "the " + kindWord(moved[0].Kind)
	if len(moved) > 1 {
		kind += "s"
	}
	return kind + " " + andList(names)
}

// themeSettings is how HOPS names the top bar's Theme settings button, which shows only an icon (HelpModal's words;
// review M4): the one wording for it, wherever HOPS sends the reader there (review 3.6c list r2, N4: tenet 12).
const themeSettings = "click Theme settings (the sun, moon or half-and-half button in the top bar)"

// eachBrowser ends a step on Theme settings: the choice is this browser's.
const eachBrowser = ", and click Save; each browser keeps its own choice"

// ChooseThemePreset is the step that changes the colours (a Theme preset), as every list and note that sends the
// reader there words it: the HOPS 2 settings lines here, and an import from another dashboard app (converters).
const ChooseThemePreset = themeSettings + ", choose a Theme preset" + eachBrowser

// V2SettingsFrom is where HOPS 2's settings came from, which says what HOPS did with them and where HOPS 2's style
// sheet still is.
type V2SettingsFrom struct {
	// UpgradeTo: the release HOPS upgraded to (its safety backup "Before the upgrade to <release>" holds the old
	// data); "" for data from a backup you restored.
	UpgradeTo string
	// Imported: a HOPS 2 file you imported (nothing changed in this HOPS's own look; the file holds the style sheet).
	Imported bool
	// DefaultView, for an import once the admin's choices are made: what became of the dashboard HOPS 2's "Default
	// view" opened (nil: the preview, before any choice).
	DefaultView *ImportedDashboard
}

// ImportedDashboard is what an import did with one of the file's dashboards: its name in HOPS now ("" when it wasn't
// imported: Skip, or left out).
type ImportedDashboard struct {
	Name string
}

// V2SettingWords is a HOPS 2 setting HOPS 3 doesn't have, as the reader sees it: in the upgrade's list, and in what an
// import of a HOPS 2 file couldn't carry over (api), so the two read the same (review 3.6c list r2, N4: tenet 12).
func V2SettingWords(g configdoc.V2Global, from V2SettingsFrom) string {
	w, _ := v2SettingSaid(g, from)
	return w
}

// V2SettingNeedsNothing reports whether that line needs nothing from the reader (it ends "Nothing to do"): the Search
// hotkey, a Default view that isn't one of the file's dashboards or whose dashboard wasn't imported, and a setting HOPS
// 3 doesn't have. Told by the branch that words it, never by matching the words: an import files these under Nothing
// to do (review 3.6c list r10, R10-2).
func V2SettingNeedsNothing(g configdoc.V2Global, from V2SettingsFrom) bool {
	_, nothing := v2SettingSaid(g, from)
	return nothing
}

func v2SettingSaid(g configdoc.V2Global, from V2SettingsFrom) (string, bool) {
	old := g.Value
	if g.Setting == configdoc.V2CustomCSS {
		old = "" // never the CSS itself
	}
	return v2SettingWordsNeeds(g.Setting, old, g.Dashboard, from)
}

// v2SettingLine is a HOPS 2 setting HOPS 3 doesn't have, from the upgrade's list (New: the release upgraded to for
// the style sheet, the dashboard for the default view).
func v2SettingLine(c Change) string {
	from := V2SettingsFrom{}
	dashboard := ""
	switch c.Field {
	case v2CustomCSSKey:
		from.UpgradeTo = textOf(c.New)
	case configdoc.V2DefaultView:
		dashboard = textOf(c.New)
	}
	return v2SettingWords(c.Field, textOf(c.Old), dashboard, from)
}

// v2SettingWords: what that setting changed for the reader and HOPS 3's way, with the real labels (review L5, M4;
// USER_GUIDE: "The same list names each one and what to do instead"). The look is chosen in each browser (Theme
// settings: "Your theme is saved in this browser, so each device can have its own").
func v2SettingWords(setting, old, dashboard string, from V2SettingsFrom) string {
	w, _ := v2SettingWordsNeeds(setting, old, dashboard, from)
	return w
}

// v2SettingWordsNeeds is v2SettingWords and whether the line needs nothing from the reader (it ends nothingToDo).
func v2SettingWordsNeeds(setting, old, dashboard string, from V2SettingsFrom) (string, bool) {
	w := "Settings: HOPS 2's " + v2SettingLabels[setting]
	switch setting {
	case v2CustomCSSKey:
		did, kept := "so your dashboards no longer use it and may look different",
			"Your style sheet is still in the backup you restored, on Settings › Backups"
		switch {
		case from.Imported:
			did, kept = "so it wasn't imported, and the dashboards may look different from how HOPS 2 showed them",
				"Your style sheet is still in the file you imported"
		case from.UpgradeTo != "":
			kept = "Your style sheet is still in the backup HOPS made before the upgrade, " + backupPlace(from.UpgradeTo)
		}
		return w + " (your own style sheet) can't be used by HOPS 3, " + did + ". " + kept + ". To change the colours in " +
			"this browser: " + ChooseThemePreset, false
	case configdoc.V2ThemeMode:
		w += " was " + quotedText(old) + ". HOPS 3 keeps the brightness in each browser instead, "
		back := "To go back to "
		if from.Imported {
			w, back = w+"so the file's choice wasn't imported. ", "To use "
		} else {
			w += "starting at Dark, so HOPS now shows dark. "
		}
		if mode := map[string]string{"light": "Light", "auto": "Auto"}[strings.ToLower(strings.TrimSpace(old))]; mode != "" {
			return w + back + strings.ToLower(mode) + " in this browser: " + themeSettings + ", choose " + mode +
				" under Brightness mode" + eachBrowser, false
		}
		return w + "To choose another in this browser: " + themeSettings + ", choose a Brightness mode" + eachBrowser, false
	case configdoc.V2SearchHotkey:
		return w + " was " + quotedText(old) + ". HOPS 3 always opens Search with the / key, so " + quotedText(old) +
			" no longer does. " + nothingToDo, true
	case configdoc.V2DefaultView:
		const order = "HOPS 3 opens the top dashboard on Settings › Dashboards instead. "
		if from.Imported {
			words, nothing := v2ImportedDefaultView(old, dashboard, from.DefaultView)
			return w + words, nothing
		}
		if dashboard != "" {
			return w + " made HOPS's address open the dashboard " + quotedText(dashboard) + ". " + order + "To change " +
				"which: on Settings › Dashboards, click To the top on the row of " + quotedText(dashboard) + ", then click Save", false
		}
		return w + " made HOPS's address open " + quotedText(old) + ". " + order + "To choose which: on Settings › " +
			"Dashboards, click To the top on that dashboard's row, then click Save", false
	}
	return w + " (" + quotedText(old) + ") isn't one HOPS 3 has, so it was removed. " + nothingToDo, true
}

// v2ImportedDefaultView: an imported file's HOPS 2 "Default view", from the file's side (it opened a dashboard of the
// file, not of this HOPS), naming the dashboard as it is in HOPS after the admin's choice (review 3.6c list r3, P4).
func v2ImportedDefaultView(old, dashboard string, now *ImportedDashboard) (string, bool) {
	const order = " HOPS 3 opens the top dashboard on Settings › Dashboards instead. "
	inFile := " in the file you imported opened "
	if now == nil {
		inFile = " in the file opened "
	}
	if dashboard == "" {
		return inFile + quotedText(old) + ", which isn't one of the file's dashboards." + order + nothingToDo, true
	}
	w := inFile + "the dashboard " + quotedText(dashboard)
	switch {
	case now == nil:
		return w + "." + order + "If you import " + quotedText(dashboard) + ", to open it first: on Settings › Dashboards, " +
			"click To the top on its row, then click Save", false
	case now.Name == "":
		return w + ", which wasn't imported. " + nothingToDo, true
	case now.Name != dashboard:
		w += ", imported as " + quotedText(now.Name)
	}
	return w + "." + order + "To open " + quotedText(now.Name) + " first: on Settings › Dashboards, click To the top on " +
		"the row of " + quotedText(now.Name) + ", then click Save", false
}

// yoursList is the list a picture of the line's field is in: "your uploaded icons (Settings › Icons)".
func yoursList(c Change) string {
	if c.Field == "value" || c.Field == "images" {
		return "your uploaded backgrounds (Settings › Backgrounds)"
	}
	return "your uploaded icons (Settings › Icons)"
}

// grownWords says how a folder grew ("short"/"taller", "narrow"/"wider", "small"/"bigger"), from its old and new
// sizes ("w×h"); no grid units reach the words.
func grownWords(old, now string) (short, bigger string) {
	var ow, oh, nw, nh int
	_, e1 := fmt.Sscanf(old, "%d×%d", &ow, &oh)
	_, e2 := fmt.Sscanf(now, "%d×%d", &nw, &nh)
	if e1 != nil || e2 != nil {
		return "small", "bigger"
	}
	return GrownWords(ow, oh, nw, nh)
}

// GrownWords says how a folder grew from its old size to its new one ("short"/"taller", "narrow"/"wider",
// "small"/"bigger"): the one wording for a folder made bigger, in the upgrade's list and an import's result (review
// 3.6c list r5, R5-4: tenet 12); no grid units reach the words.
func GrownWords(ow, oh, nw, nh int) (short, bigger string) {
	switch {
	case nw > ow && nh > oh:
		return "small", "bigger"
	case nw > ow:
		return "narrow", "wider"
	}
	return "short", "taller"
}

// unusableAddressWords says why a dashboard's old address, old, can't be used (reasonAddressUnusable), without
// showing it: it may hold a character that can't be shown. old "" is a dashboard with no address that couldn't
// have the address it opened at (/<id>) either. Only one of HOPS's own pages is named, never the address itself.
func unusableAddressWords(old, id string) string {
	if old == "" { // no address of its own: the one it opened at, /<its id>, is the one the rule refuses
		return "it had no address of its own, and the one it opened at " + addressFault("/"+id, "has")
	}
	return "its address " + addressFault(old, "had")
}

// addressFault is what is wrong with an address the address rule refuses, after "its address" (b4w B5: the reader's
// side, the fact first, never "can't be used, as"): had is the verb of a fault it carried ("had" or "has").
func addressFault(addr, had string) string {
	switch {
	case DashboardAddressSpaces(addr) != "":
		return had + " spaces at its start or end, which an address can't have"
	case configdoc.HOPSPageOf(addr) != "":
		page := configdoc.HOPSPageOf(addr)
		return "starts with " + page + ", " + configdoc.HOPSOwnWords(page)
	}
	return had + " a backslash or another character an address can't have"
}

func textOf(v any) string { s, _ := v.(string); return s }

// hops2PopUp is how HOPS 2 kept a tile that opened in a pop-up (its "modal" way of opening), which HOPS 3 doesn't have.
const hops2PopUp = "modal"

// builtInSet reports whether an icon key is of a set HOPS includes (an app icon, or one of iconsets.Prefixes): a key of
// any other set is one an older HOPS fetched from the internet.
func builtInSet(key string) bool {
	set, _, _ := strings.Cut(strings.TrimSpace(key), ":")
	return set+":" == appPrefix || iconsets.IsPrefix(set)
}

// showsNow words what shows in place of a removed picture (iconNow when it isn't said). What's behind
// shows on the thing itself, named ("the tab now shows what's behind it"), never a second "it" after "it was removed"
// (review 3.6c list r5, R5-3), so a line for several says "each tab now shows".
func showsNow(c Change) string {
	switch c.ShowsNow {
	case reasonBehind:
		return thingAlone(c.Place) + " now shows what's behind it"
	case reasonSlideshowEmpty:
		return "with none of its slideshow's backgrounds left, " + thingAlone(c.Place) + " now shows what's behind it"
	}
	if w := changeReasonWords[c.ShowsNow]; w != "" && c.ShowsNow != reasonGenericIcon {
		return w
	}
	return iconNow(c)
}

// iconNow is what the thing shows now that its icon is gone: HOPS's plain icon on a tile, none on anything else
// (lostIconNow; Task 6.1, R5-2).
func iconNow(c Change) string {
	if c.Place.Kind == "" || showsPlainIcon(c.Place.Kind) {
		return changeReasonWords[reasonGenericIcon]
	}
	return thingAlone(c.Place) + " " + lostIconNow(c.Place.Kind, false)
}

// noteHides are the reasons a note's own shape hides a value.
var noteHides = map[string]bool{reasonPinnedOnly: true, reasonTapedOnly: true, reasonBubbleOnly: true, reasonStickyOnly: true}

// refShort is a picture reference as the words can show it: a picture's own data never (only "a
// picture kept inside the data"), anything else shortened.
func refShort(s string) string {
	if isDataAddress(s) {
		return "a picture kept inside the data"
	}
	return trunc(s)
}

// opacityFields read as percents (one number style, tenet 12).
var opacityFields = map[string]bool{"opacity": true, "textOpacity": true, "iconOpacity": true, "overlayOpacity": true}

// secondsFields and minutesFields are lengths of time (one shared wording, hopstime.DurationWords).
var (
	secondsFields = map[string]bool{"interval": true, "transitionDuration": true, "timeoutSeconds": true, "statusCheckTimeoutSeconds": true}
	minutesFields = map[string]bool{"stopAfterMinutes": true, "statusCheckIntervalMinutes": true, "editIdleTimeoutMinutes": true}
)

// valueWords is a number as the screen shows it: an opacity as a percent, a length of time in the one
// wording, anything else as a plain number.
func valueWords(field string, v any) string {
	f, ok := v.(float64)
	if !ok {
		if i, isInt := v.(int); isInt {
			f, ok = float64(i), true
		}
	}
	if !ok {
		return scalarWords(field, v)
	}
	kind := plainAmount
	switch {
	case opacityFields[field]:
		kind = percentAmount
	case secondsFields[field]:
		kind = secondsAmount
	case minutesFields[field]:
		kind = minutesAmount
	}
	return amountWords(kind, f)
}

// amountKind is how a number is shown: plain, an opacity as a percent, or a length of time in seconds or minutes.
type amountKind int

const (
	plainAmount amountKind = iota
	percentAmount
	secondsAmount
	minutesAmount
)

// amountWords is f as the screen shows a number of kind (one number style and one wording for a length of time,
// tenet 12): the values a model check refuses (check.go) and those a conversion changed (valueWords) alike.
func amountWords(kind amountKind, f float64) string {
	switch {
	case kind == percentAmount:
		return strconv.FormatFloat(math.Round(f*100), 'f', -1, 64) + "%"
	case kind == secondsAmount && f == math.Trunc(f) && f >= 0:
		return hopstime.DurationWords(time.Duration(f) * time.Second)
	case kind == secondsAmount:
		return strconv.FormatFloat(f, 'f', -1, 64) + " seconds"
	case kind == minutesAmount && f == math.Trunc(f) && f >= 0:
		return hopstime.DurationWords(time.Duration(f) * time.Minute)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// columnAmounts are the columns a model check reads whose numbers aren't plain (amountWords), by column name.
var columnAmounts = map[string]amountKind{
	"opacity": percentAmount, "text_opacity": percentAmount, "icon_opacity": percentAmount, "overlay_opacity": percentAmount,
	"check_timeout_seconds": secondsAmount, "status_timeout_seconds": secondsAmount, "slide_seconds": secondsAmount,
	"transition_seconds": secondsAmount,
	"stop_after_minutes": minutesAmount, "status_interval_minutes": minutesAmount, "edit_idle_minutes": minutesAmount,
}

// scalarWords is a single value as the words may show it, or "" when they shouldn't: a colour, a
// picture's data, a group or list of values (in HOPS's log only).
func scalarWords(field string, v any) string {
	switch t := v.(type) {
	case string:
		if colourFields[field] || isDataAddress(t) || t == "" {
			return ""
		}
		return quotedText(t)
	case float64, int:
		return valueWords(field, t)
	case bool:
		if t {
			return "on"
		}
		return "off"
	}
	return ""
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// quotedText is a name or value in quotes in a message (plainerr.Quoted: as it was typed), cut short when it is long.
func quotedText(s string) string { return plainerr.Quoted(trunc(s)) }

func countOf(n int, what string) string { return counted.Words(n, what, what+"s") }

func wasWere(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}
