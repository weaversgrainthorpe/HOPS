// Package store is HOPS's data in tables (the data rework, design §2): every table, column, key,
// rule and index, built in Go from the Go lists below, so each list is written once and the
// database refuses any value outside it.
//
// Phase 1.1: the schema exists and is tested, but nothing in HOPS calls this package yet.
package store

import "github.com/weaversgrainthorpe/HOPS/internal/configdoc"

// The choice lists. A choice column's CHECK rule is built from its list (schema.go), so the
// database, the server and the browser share one list: the browser's copies,
// frontend/src/lib/generated/*.ts, are generated from these by backend/cmd/twinsgen. Lists that HOPS's layout
// code already keeps are used from there, not copied.
var (
	// Sizes of a tile or folder, smallest first.
	Sizes = configdoc.ItemSizes
	// FolderShapes, NoteShapes … are the looks the layout code knows.
	FolderShapes         = configdoc.FolderShapes
	FolderTabPositions   = configdoc.FolderTabPositions
	FolderMinimisedIcons = configdoc.FolderMinimisedIcons
	FolderItemSizings    = configdoc.FolderItemSizings
	NoteShapes           = configdoc.NoteShapes
	NotePins             = configdoc.NotePins
	PinMetals            = configdoc.PinMetals
	NotePinAts           = configdoc.NotePinAts
	NoteTapes            = configdoc.NoteTapes
	NoteTails            = configdoc.NoteTails
	NoteFolds            = configdoc.NoteFolds
	TextColours          = configdoc.TextColors
)

// StoredTextColours are the text colours a look stores: Auto is the default, so it is stored absent (decision 5:
// one spelling for each look). A save that sends "auto" is refused; the one-off upgrade reads an old "auto" as
// absent. TextColours (with Auto) stays the choice the dialogs offer.
var StoredTextColours = []string{"light", "dark"}

// FolderShapesWithTab are the folder shapes that draw a tab above the body, so only these have a tab
// position (decision 4). Every shape but Rounded today. Empty (no shape chosen) is Rounded. The
// browser's copy (FOLDER_SHAPES_WITH_TAB) is generated from this (R28), and its hasTab reads it.
var FolderShapesWithTab = []string{"simple-tab", "folder-flat", "folder-paper", "folder-outline", "folder-cartoon",
	"folder-open"}

// The ways a picture of yours comes in (PictureOrigins): uploaded, From address (or copied from another
// website), or a page's own icon found by Discovery.
const (
	AddedByUpload    = "upload"
	AddedByAddress   = "address"
	AddedByDiscovery = "discovery"
)

// What a status check found (StatusOutcomes), one cause each; the checker's own words for each are in status.Fact.
const (
	OutcomeOK          = "ok"           // it answered with a code that counts as up (the code is kept)
	OutcomeCode        = "code"         // it answered with a code that doesn't count as up (the code is kept)
	OutcomeTimeout     = "timeout"      // no answer, or no whole page, within the tile's wait
	OutcomeRefused     = "refused"      // the connection was refused (plainerr has the words)
	OutcomeTextMissing = "text-missing" // the page lacks the tile's "Page must contain" text
	OutcomeTLS         = "tls"          // a certificate problem; today's checker never stops at one (homelab certificates)
	OutcomeName        = "name"         // the name doesn't exist (plainerr has the words)
	OutcomeNameLookup  = "name-lookup"  // no answer from the name server (plainerr has the words)
	OutcomeNotWeb      = "not-web"      // not a web or SSH address, so not checked
	OutcomeBadAddress  = "bad-address"  // the address isn't valid, so not checked
	OutcomeBlocked     = "blocked"      // an address HOPS never contacts, for safety, so not checked
	// OutcomeRedirectBlocked: it answered, sending HOPS on to an address HOPS never contacts.
	OutcomeRedirectBlocked  = "redirect-blocked"
	OutcomeTooManyRedirects = "too-many-redirects" // it sent HOPS on more than 5 times
	OutcomeRedirectNotWeb   = "redirect-not-web"   // it sent HOPS on to an address that isn't a web address
	OutcomeReadFailed       = "read-failed"        // the page started to load, then the connection broke
	OutcomeReset            = "reset"              // the connection was reset before an answer (plainerr has the words)
	OutcomeUnreachable      = "unreachable"        // no route to the address (plainerr has the words)
	OutcomeUnknown          = "unknown"            // it failed in a way HOPS has no plain words for; the log has why
)

// The lists written here first. Open modes, background fits and background transitions were typed
// out only in the browser's code (frontend/src/lib/types/index.ts); they are now written once,
// here, and the browser's copy is generated from them (design §4.8).
var (
	// IconChoices: empty = nothing chosen (the plain icon), "none" = No icon, "icon" = the icon in
	// icon_id (decision 3).
	IconChoices = []string{"none", "icon"}
	// HeaderLefts: empty = the HOPS logo, "own" = the text in header_left_text, "none" = nothing on the left.
	HeaderLefts = []string{"own", "none"}
	// HeaderTitles: empty = the dashboard's name, "own" = the text in header_title_text, "none".
	HeaderTitles = []string{"own", "none"}
	// ItemKinds: what an item is; each kind but none has its own table.
	ItemKinds = []string{"folder", "link", "note", "script"}
	// OpenModes: how a link tile opens; empty = in a new tab.
	OpenModes = []string{"newtab", "sametab", "iframe", "popup"}
	// WhenClicked: what clicking a script tile does.
	WhenClicked = []string{"run", "confirm"}
	// BackgroundKinds: what a background choice shows.
	BackgroundKinds = []string{"colour", "picture", "slideshow"}
	// BackgroundFits: how a picture fills its place.
	BackgroundFits = []string{"cover", "contain", "fill"}
	// BackgroundTransitions: how a slideshow moves to its next picture.
	BackgroundTransitions = []string{"crossfade", "slide", "slide-up", "slide-down", "zoom", "zoom-out",
		"fade-black", "blur", "flip", "swirl", "wipe", "curtain", "circle", "diamond", "dissolve", "flash",
		"glitch", "kenburns", "none", "random"}
	// PictureOrigins: how a picture of yours came in (owner, 2026-11-29: "it will if we tag it if it is
	// uploaded or discovered"), so a picture moved to another category still shows its tag. Empty exactly
	// on a built-in (icons and backgrounds: "a built-in has no origin; yours always has one").
	PictureOrigins = []string{AddedByUpload, AddedByAddress, AddedByDiscovery}
	// BackgroundOrigins: how a background of yours came in. Discovery only ever brings in an icon (a page's
	// own icon), so a background is uploaded or From address (or copied from another website), never
	// discovered: the database refuses that tag on a background.
	BackgroundOrigins = []string{AddedByUpload, AddedByAddress}
	// PictureMediaTypes: the kinds of file a picture of yours may be.
	PictureMediaTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/svg+xml",
		"video/mp4", "video/webm"}
	// StatusOutcomes: what a status check found, as a fact; up, down or error and the words come from code
	// (status.Fact). Owner, 2026-11-28: ok, timed out, refused, wrong code, text missing, certificate problem, name
	// not found; owner, 2026-12-14 ("yes"): grown to hold every cause the checker tells apart.
	StatusOutcomes = []string{OutcomeOK, OutcomeTimeout, OutcomeRefused, OutcomeCode, OutcomeTextMissing, OutcomeTLS,
		OutcomeName, OutcomeNameLookup, OutcomeNotWeb, OutcomeBadAddress, OutcomeBlocked, OutcomeRedirectBlocked,
		OutcomeTooManyRedirects, OutcomeRedirectNotWeb, OutcomeReadFailed, OutcomeReset, OutcomeUnreachable,
		OutcomeUnknown}
	// BackupReasons: why a backup was made.
	BackupReasons = []string{"startup", "before-save", "by-you", "added", "before-restore",
		"before-factory-reset", "before-upgrade"}
	// HealthChecks: the outcome of the last full Check database.
	HealthChecks = []string{"sound", "damaged", "couldnt-check"}
	// DamageFoundBy: which check found the database damaged.
	DamageFoundBy = []string{"full-check", "start-check", "backup-check", "save-check"}
	// VersionTries: how the last version check went.
	VersionTries = []string{"ok", "failed"}
	// RemovalEvents: what removed outside or missing pictures.
	RemovalEvents = []string{"upgrade", "restore", "import", "check-database"}
	// PictureKinds: an icon or a background.
	PictureKinds = []string{"icon", "background"}
	// RemovalReasons: why a picture couldn't be copied in, or was removed. The same values as the
	// picture copy's why* kinds (api/backgrounds_web_copy.go); a test there reads every why* kind from
	// api's source and fails if they differ, until the phase that moves the picture copy onto this package.
	RemovalReasons = []string{"missing", "site-error", "not-picture", "too-big", "unreached", "timeout",
		"save", "by-check", "refused", "other"}
)
