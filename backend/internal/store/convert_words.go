package store

import (
	"fmt"
	"math"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/iconsets"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// The upgrade's listing (design §5.3; owner: "the user should be informed of this change"): every
// value the conversion dropped, clamped, converted or couldn't find is one Change. A Change is a FACT
// (owner, item 5a: "Store the fact, word it when shown"; design §2.9): its kind, the place as names, the
// old data's field, a reason key and the values as data. It holds no sentence: WordsFor words it when it
// is shown, so a wording fix (or, later, another language) reaches a listing already stored. Detail is
// the technical side (the inner reference, the field and the values), for Details only.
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
	// ChangeColourWritten: a colour written another way (capitals, spaces), now in HOPS's one way; or (reason
	// colour-filled) a colour background's empty colour filled with the colour it showed.
	ChangeColourWritten = "colour-written"
	// ChangeColourDropped: a colour HOPS can't read, removed.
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
	// reasonAddressTakenAgain).
	ChangeAddressGiven = "address-given"
	// ChangeNoDashboards: the data held no dashboards (normally it holds some, R2).
	ChangeNoDashboards = "no-dashboards"
	// ChangeRenamed: a repeated inner reference given a new one (configdoc.MigrateV2WithLayout).
	ChangeRenamed = "renamed"
	// ChangeSizeSet: a HOPS 2 tile size HOPS doesn't know, set to Medium (configdoc.MigrateV2WithLayout).
	ChangeSizeSet = "size-set"
	// ChangeV2Setting: a HOPS 2 setting HOPS 3 doesn't use (configdoc.V2GlobalsNotCarried).
	ChangeV2Setting = "v2-setting"
	// ChangeFolderGrown: a folder made bigger to its 3.2 minimum (configdoc's layout upgrade).
	ChangeFolderGrown = "folder-grown"
	// ChangeInnerClosed: folders inside folders closed (configdoc's layout upgrade; a count).
	ChangeInnerClosed = "inner-folders-closed"
	// ChangeScriptNoComputer: a script tile whose computer HOPS hasn't paired, removed (owner, 2026-11-29:
	// helpers aren't carried from a 3.2 build's data).
	ChangeScriptNoComputer = "script-no-computer"
	// ChangeTextColourCleared: folders with no colour of their own whose text colour had no effect
	// (configdoc's layout upgrade; a count).
	ChangeTextColourCleared = "text-colours-cleared"
	// ChangeAddressHasKey: a tile's address or away address (Field) holds a password or key an older import brought
	// in (Task 166's one-time check, a line of the upgrade's list since phase 3.6c); kept as it was. Never the key.
	ChangeAddressHasKey = "address-has-key"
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
	// ID is the inner reference of the dashboard, tab, tile or folder (technical: Details, the tests).
	ID string `json:"id,omitempty"`
	// Cause is the raw technical cause of something that went wrong (an error's own words): Details only.
	Cause string `json:"cause,omitempty"`
	// ShowsNow is what shows in place of a picture that was removed (one of ShowsNowChoices; "" when nothing
	// was removed): one column for it, beside the reason why (batch-2 review, W4).
	ShowsNow string `json:"showsNow,omitempty"`
	// Shortened: a value was too long to keep whole, so HOPS kept its start (read back from a stored listing).
	Shortened bool `json:"shortened,omitempty"`
	// Moved is what a folder's growth pushed down to make room (ChangeFolderGrown), each at its new place:
	// named on the folder's line, never moved without being listed (upgrade_change_moved).
	Moved []MovedItem `json:"moved,omitempty"`
}

// MovedItem is an item on the same tab moved down to make room for a folder made bigger: its inner
// reference (Details), its name as it was, and its new place (Details).
type MovedItem struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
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

// Detail is the technical side: the inner reference, the field and the values, for Details.
func (c Change) Detail() string {
	if d, ok := upgradeDetail(c); ok {
		return d
	}
	var parts []string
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

// detailValue is a value for Details: short, and a picture's data never in full.
func detailValue(v any) string {
	if s, ok := v.(string); ok {
		return trunc(refShort(s))
	}
	return trunc(plainValue(v))
}

// plainValue is a value as plain, language-free text for Details (never JSON, never Go's own formatting): a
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
	reasonNoIconOn         = "no-icon-on"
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
)

var changeReasonWords = map[string]string{
	reasonNoIconOn:         `"No icon" was on`,
	reasonPictureIconShown: "its picture icon was shown instead",
	reasonLeftOff:          "the left text was switched off",
	reasonTitleOff:         "the title was switched off",
	reasonNoteOpensNothing: "a note doesn't open anything",
	reasonScriptRuns:       "a script tile runs its script",
	reasonNoteShowsIcon:    "a note shows its icon when it has one",
	reasonTileSquare:       "a tile is always its size's square",
	reasonInnerMaxTiles:    "only a folder inside a folder has one",
	reasonShapeNoTab:       "its shape has no tab",
	reasonFolderIconHidden: "its title is hidden, and closed it shows what's inside",
	reasonItemsOwnSize:     "its items each keep their own size",
	reasonUseBehind:        `it was set to "Use what's behind"`,
	reasonColourNoPictures: "a colour background shows no pictures",
	reasonPictureOne:       "a picture background shows one picture",
	reasonSlideshowOwn:     "a slideshow shows its own pictures",
	reasonUnknownKind:      "the background's kind isn't one HOPS knows",
	reasonColourNoFit:      "a colour background has no fit",
	reasonColourFilled:     "it had no colour, so HOPS showed dark slate",
	reasonNotSlideshow:     "only a slideshow moves from picture to picture",
	reasonNoPictureChosen:  "it had no picture chosen",
	reasonCheckOff:         "its status check was off",
	reasonPinnedOnly:       "only a pinned note has a pin",
	reasonDroopCentre:      "a note droops only when its pin is at the left or the right",
	reasonTapedOnly:        "only a taped note has tape",
	reasonBubbleOnly:       "only a speech or thought bubble has a tail",
	reasonStickyOnly:       "only a sticky note has a fold",
	reasonWentWithColour:   "it went with the old colour background, which couldn't be used",
	reasonGenericIcon:      "it now shows HOPS's generic icon",
	reasonBehind:           "it now shows what's behind it",
	reasonSlideGone:        "the slideshow goes on without it",
	reasonSlideshowEmpty:   "with none of its slideshow's pictures left, it now shows what's behind it",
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
	"contentSize": "its one size for its items", "itemSizing": "its item sizing", "tabPosition": "its tab position",
	"minimisedIcon": "its closed look", "showTitle": `its "Show title" switch`, "statusChecksEnabled": `its "Status checks" setting`,
	"maxTiles": "its most tiles per page", "cols": "its most tiles across a page", "rows": "its most tiles down a page",
	"placement": "its own width and height", "x": "its place across the tab", "y": "its place down the tab",
	"w": "its open width", "h": "its open height", "path": "its address", "adminOnly": `its "Admin only" switch`,
	"newItemSize": "its size for new tiles", "leftText": "its header's left text", "centerTitle": "its header's title text",
	"showLeft": "its header's left text switch", "showCenter": "its header's title switch",
	"type": "its kind", "value": "its picture or colour", "images": "its slideshow pictures", "fit": "its fit",
	"interval": "its time per picture", "transition": "its transition", "transitionDuration": "its transition time",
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
	return fmt.Sprintf("its setting %q", trunc(field))
}

// pictureWhat names the picture a field held.
func pictureWhat(field string) string {
	switch field {
	case "value":
		return "its background picture"
	case "images":
		return "one of its slideshow's pictures"
	}
	return "its icon"
}

// placeWords names a place: "the tile "Plex" in the folder "Media" on the "Home" tab of the dashboard
// "Main"", "the background of …".
func placeWords(p Place) string {
	dash := fmt.Sprintf("the dashboard %q", nameOr(p.Dashboard))
	var w string
	switch p.Kind {
	case "":
		return ""
	case PlaceDashboard:
		w = dash
	case PlaceTab:
		w = fmt.Sprintf("the %q tab of %s", nameOr(p.Tab), dash)
	default:
		w = fmt.Sprintf("the %s %q", kindWord(p.Kind), nameOr(p.Name))
		if p.Folder != "" {
			w += fmt.Sprintf(" in the folder %q", nameOr(p.Folder))
		}
		w += fmt.Sprintf(" on the %q tab of %s", nameOr(p.Tab), dash)
	}
	if p.Part == PartBackground || p.Part == PartColourBackground {
		w = "the background of " + w
	}
	return w
}

// WordsFor is the plain words of c, made when it is shown.
func WordsFor(c Change) string {
	if w, ok := oldWords(c); ok {
		return w
	}
	if w, ok := folderWords(c); ok {
		return w
	}
	if w, ok := upgradeWords(c); ok {
		return w
	}
	at := placeWords(c.Place)
	if at != "" {
		at = upperFirst(at) + ": "
	}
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
		return at + what + " wasn't kept, because nothing showed it" + reason
	case ChangeLeftovers:
		return fmt.Sprintf("%s that nothing used, left over from HOPS 2, %s removed", countOf(c.Count, "setting"), wasWere(c.Count))
	case ChangeClamped:
		return at + what + " was " + valueWords(c.Field, c.Old) + ", outside what HOPS allows, so it is now " + valueWords(c.Field, c.New)
	case ChangeRounded:
		return at + what + " was " + valueWords(c.Field, c.Old) + "; it must be a whole number, so it is now " + valueWords(c.Field, c.New)
	case ChangeColourWritten:
		if c.Reason == reasonColourFilled {
			return at + what + " was empty, so HOPS showed dark slate; that colour is now chosen, so it looks the same"
		}
		return at + what + " was written in a form HOPS tidies; it looks the same"
	case ChangeColourDropped:
		return at + what + " couldn't be read, so it was removed (the default is used)"
	case ChangeFolderColour:
		w := at + "its old colour background is now the folder's own colour"
		switch c.Reason {
		case reasonOpacityCarried:
			w += ", at " + valueWords("opacity", c.New) + " opacity, as the background showed it"
		case reasonOwnOpacityKept:
			w += "; the folder keeps its own opacity (" + valueWords("opacity", c.New) + ")"
		}
		return w
	case ChangeFolderColourDropped:
		if c.Reason == reasonUnreadable {
			return at + "its old colour background was removed, because its colour couldn't be read"
		}
		return at + "its old colour background was removed, because the folder has a colour of its own"
	case ChangePictureMerged:
		return at + pictureWhat(c.Field) + " was the same picture as " + quotedText(textOf(c.New)) + ", so HOPS uses that one"
	case ChangePictureMissing:
		return at + pictureWhat(c.Field) + missingWords(c.Old) + ", so it was removed; " + showsNow(c)
	case ChangePictureUnusable:
		why := "isn't a picture HOPS can use"
		switch c.Reason {
		case reasonUnreadable:
			why = "couldn't be read"
		case reasonTooBig:
			why = "is bigger than HOPS takes"
		case reasonNotAddress:
			why = notAddressWords
		case reasonEmptyFile:
			why = emptyFileWords
		}
		return at + pictureWhat(c.Field) + refInBrackets(c.Old) + " " + why + ", so it was removed; " + showsNow(c)
	case ChangePictureFromData:
		return at + pictureWhat(c.Field) + " was kept inside the old data; it is now " + quotedText(textOf(c.New)) +
			" in Your " + map[bool]string{true: "backgrounds", false: "icons"}[c.Field == "value" || c.Field == "images"]
	case ChangeOutsideCopied:
		return at + pictureWhat(c.Field) + " came from another website" + refInBrackets(c.Old) + "; HOPS now uses its own copy, " + quotedText(textOf(c.New))
	case ChangeOutsideRemoved:
		// One wording with the lists' (batch-2 review, W3): why it couldn't be copied, then what shows now.
		return at + pictureWhat(c.Field) + " came from another website" + refInBrackets(c.Old) + " and HOPS couldn't copy it" +
			removalBracket(c.Reason) + ", so it was removed; " + showsNow(c)
	case ChangeOutsideBuiltIn:
		return at + pictureWhat(c.Field) + " came from another website" + refInBrackets(c.Old) + "; it is one of HOPS's own icons, so HOPS uses that"
	case ChangeBuiltInMissing:
		// By its set's words, never its key (R4; review r2, N3): the key is in Details.
		if c.Field == "images" {
			return at + pictureWhat(c.Field) + " (the " + builtInWords(textOf(c.Old)) + ") isn't one this HOPS has, so it was removed; " + showsNow(c)
		}
		return at + "its " + builtInWords(textOf(c.Old)) + " isn't one this HOPS has, so it was removed; " + showsNow(c)
	case ChangeUnknownValue:
		w := at + what + " held a value HOPS doesn't know"
		if v := sizeWords(c.Old); v != "" {
			w += " (" + v + ")"
		} else if v := scalarWords(c.Field, c.Old); v != "" {
			w += " (" + v + ")"
		}
		if reason != "" {
			return w + "; " + reason
		}
		return w + ", so it was removed (the default is used)"
	case ChangeScriptNoComputer:
		return at + "it was removed: its computer wasn't carried; pair the computer again and remake the tile"
	case ChangeNoAddress:
		return at + "it is a link with no address, kept as it was; give it an address in Edit tile (Check database lists every such tile)"
	case ChangeAddressHasKey:
		which := "address"
		if c.Field == configdoc.AwayURLKey {
			which = "away address"
		}
		return at + "its " + which + " holds a password or key, which everyone who can see the dashboard can read. HOPS " +
			"hasn't changed it. To take it out: open the dashboard, click the pencil in the top bar, then the tile's own " +
			"pencil, remove the password (the name:password@ part) or the key (the part after \"?\" that holds it) from " +
			"Address or Away address, and click Save"
	case ChangeOldName:
		return at + what + " " + quotedText(textOf(c.Old)) + " is an old name; it is now " + quotedText(textOf(c.New)) + ", the same"
	case ChangeUnknownField:
		return at + "a setting HOPS doesn't know (" + quotedText(c.Field) + ") wasn't kept"
	case ChangeAddressGiven:
		why := map[string]string{reasonNoAddress: "it had no address", reasonAddressTaken: "another dashboard had its address too",
			reasonAddressTakenAgain: "it had no address of its own, and the one it opened at is another dashboard's"}[c.Reason]
		where := ", where it already opened"
		if c.Reason == reasonAddressTakenAgain {
			where = ""
		}
		return at + why + ", so its address is now " + textOf(c.New) + where
	case ChangeNoDashboards:
		return "There were no dashboards in this data"
	case ChangeRenamed:
		return at + "it shared its inner reference with another, so HOPS gave it its own"
	case ChangeSizeSet:
		w := at + "its size"
		if v := scalarWords("size", c.Old); v != "" {
			w += " (" + v + ")"
		}
		return w + " isn't one HOPS knows, so it is Medium"
	case ChangeV2Setting:
		w := "HOPS 2's setting " + v2SettingWords[c.Field]
		if c.Field != v2CustomCSSKey {
			w += " (" + quotedText(textOf(c.Old))
			if d := textOf(c.New); d != "" {
				w += fmt.Sprintf(", the dashboard %q", trunc(d))
			}
			w += ")"
		} else {
			w += " (your own style sheet)"
		}
		return w + " isn't used by HOPS 3, so it was removed"
	case ChangeFolderGrown:
		w := at + "it was smaller than it can be drawn (" + textOf(c.Old) + "), so it was made " + textOf(c.New)
		if len(c.Moved) > 0 {
			names := make([]string, len(c.Moved))
			for i, m := range c.Moved {
				names[i] = quotedText(nameOr(m.Name))
			}
			w += "; to make room, moved down: " + strings.Join(names, ", ")
		}
		return w
	case ChangeInnerClosed:
		return fmt.Sprintf("%s inside folders %s closed, as HOPS 3.2 opens them in place", countOf(c.Count, "folder"), wasWere(c.Count))
	case ChangeTextColourCleared:
		return fmt.Sprintf("%s with no colour of their own no longer %s a text colour (it had no effect)",
			countOf(c.Count, "folder"), map[bool]string{true: "keeps", false: "keep"}[c.Count == 1])
	}
	// A kind with no words is a bug; it is still said, never dropped.
	return at + what + " changed (" + c.Kind + ")"
}

func textOf(v any) string { s, _ := v.(string); return s }

// builtInWords names a built-in icon or background by its key (or an old preset address) as the icon lists do: its
// set's name and the icon's own ("Material Design icon "home"", "app icon "plex"", "built-in background "beach""),
// never the key's code (R4; batch-2 review r2, N3). The one wording for a built-in HOPS doesn't have.
func builtInWords(key string) string {
	k := strings.TrimSpace(key)
	if f, ok := strings.CutPrefix(k, "/presets/"); ok {
		k = presetPrefix + f
	}
	set, name, found := strings.Cut(k, ":")
	if !found {
		return "built-in icon " + quotedText(k)
	}
	switch {
	case set+":" == presetPrefix:
		return "built-in background " + quotedText(strings.TrimSuffix(name, path.Ext(name)))
	case set+":" == appPrefix:
		return "app icon " + quotedText(name)
	case iconsets.IsPrefix(set):
		return iconsets.Label(set) + " icon " + quotedText(name)
	}
	return "built-in icon " + quotedText(name)
}

// showsNow words what shows in place of a removed picture (HOPS's generic icon when it isn't said).
func showsNow(c Change) string {
	if w := changeReasonWords[c.ShowsNow]; w != "" {
		return w
	}
	return changeReasonWords[reasonGenericIcon]
}

// noteHides are the reasons a note's own shape hides a value.
var noteHides = map[string]bool{reasonPinnedOnly: true, reasonTapedOnly: true, reasonBubbleOnly: true, reasonStickyOnly: true}

// sizeWords words most-per-page columns and rows ("2 across, none down") or a width and height, stored
// as data; "" for any other value.
func sizeWords(v any) string {
	if sv, ok := v.(shownValue); ok && sv.kind == valueKindSize {
		return sv.text // stored as its words (upgrade_changes)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	n := func(k string) string {
		switch x := m[k].(type) {
		case int:
			return strconv.Itoa(x)
		case float64:
			return strconv.FormatFloat(x, 'f', -1, 64)
		}
		return "none"
	}
	if _, cols := m["cols"]; cols {
		return n("cols") + " across, " + n("rows") + " down"
	}
	if _, w := m["w"]; w {
		return n("w") + " wide, " + n("h") + " high"
	}
	return ""
}

// refShort is a picture reference as the words can show it: a picture's own data never (only "a
// picture kept inside the data"), anything else shortened.
func refShort(s string) string {
	if isDataAddress(s) {
		return "a picture kept inside the data"
	}
	return trunc(s)
}

// refInBrackets is a picture's address in brackets as the admin knows it: a file of HOPS's old icons or
// backgrounds folder in the one wording of the upgrade's file lines (oldFileWords, tenet 12), another address as
// written, and nothing for a picture kept inside the data. The raw address is in Details only (R4).
func refInBrackets(v any) string {
	s := textOf(v)
	if s == "" || isDataAddress(s) {
		return ""
	}
	if rel, ok := oldFolderFile(s); ok {
		return " (" + oldFileWords(rel) + ")"
	}
	return " (" + trunc(s) + ")"
}

// missingWords is a picture that wasn't found, in brackets as refInBrackets names it: a file of HOPS's old
// folders "wasn't there"; any other address "wasn't in HOPS's data folder".
func missingWords(v any) string {
	if _, ok := oldFolderFile(textOf(v)); ok {
		return refInBrackets(v) + " wasn't there"
	}
	return refInBrackets(v) + " wasn't in HOPS's data folder"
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
	switch {
	case opacityFields[field]:
		return strconv.FormatFloat(math.Round(f*100), 'f', -1, 64) + "%"
	case secondsFields[field] && f == math.Trunc(f) && f >= 0:
		return hopstime.DurationWords(time.Duration(f) * time.Second)
	case secondsFields[field]:
		return strconv.FormatFloat(f, 'f', -1, 64) + " seconds"
	case minutesFields[field] && f == math.Trunc(f) && f >= 0:
		return hopstime.DurationWords(time.Duration(f) * time.Minute)
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// scalarWords is a single value as the words may show it, or "" when they shouldn't: a colour, a
// picture's data, a group or list of values (shown in Details only).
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

func quotedText(s string) string { return fmt.Sprintf("%q", trunc(s)) }

func countOf(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func wasWere(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}
