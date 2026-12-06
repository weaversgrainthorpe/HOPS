package store

import (
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Ruling R29 (owner, 2026-12-05): every line of the upgrade's list is from the reader's side. Each kind, on one
// made-up fixture (and the variants whose words differ by reason): where first, what happened to the reader's
// things, then what to do or "Nothing to do"; its class (look at / nothing to do) agrees with its words; no field
// name, key, id, code, address or file name. `go test -run TestEveryLineAsTheReaderSeesIt -v` prints the list
// (steps-3.6c.md, "Every line, as the reader sees it").

var (
	tilePlace   = Place{Kind: KindLink, Name: "Media server", Dashboard: "Home", Tab: "Apps"}
	folderPlace = Place{Kind: KindFolder, Name: "Tools", Dashboard: "Home", Tab: "Apps"}
	notePlace   = Place{Kind: KindNote, Name: "Shopping", Dashboard: "Home", Tab: "Apps"}
	tabPlace    = Place{Kind: PlaceTab, Name: "Apps", Dashboard: "Home", Tab: "Apps"}
	dashPlace   = Place{Kind: PlaceDashboard, Name: "Home", Dashboard: "Home"}
)

// everyLine is one fixture per kind, then the variants whose words differ, each one a producer really notes (review
// L15: no line no code makes; each producer's (kind, field, reason) is here). The capped backup number is the one
// variant only data no released HOPS wrote can give (3.0 and 3.1 kept at most 100 by number): marked "(never from
// released data)".
var everyLine = []struct {
	name string
	c    Change
}{
	// The document.
	{"hidden", Change{Kind: ChangeHidden, Place: tilePlace, Field: "iconBgColor", Reason: reasonNoIconOn}},
	{"leftovers", Change{Kind: ChangeLeftovers, Count: 3}},
	{"clamped", Change{Kind: ChangeClamped, Place: tilePlace, Field: "opacity", Old: 1.5, New: 1.0}},
	{"clamped (a length of time)", Change{Kind: ChangeClamped, Place: tilePlace, Field: "timeoutSeconds", Old: 900.0, New: 300.0}},
	{"rounded", Change{Kind: ChangeRounded, Place: folderPlace, Field: "cols", Old: 4.5, New: 5.0}},
	{"colour-written", Change{Kind: ChangeColourWritten, Place: tilePlace, Field: "color", Old: "#ABC", New: "#aabbcc"}},
	{"colour-written (filled)", Change{Kind: ChangeColourWritten, Place: folderPlace, Field: "color", Reason: reasonColourFilled}},
	{"colour-dropped", Change{Kind: ChangeColourDropped, Place: tilePlace, Field: "color", Old: "blurple"}},
	{"folder-colour", Change{Kind: ChangeFolderColour, Place: folderPlace, Reason: reasonOpacityCarried, New: 0.6}},
	{"folder-colour-dropped", Change{Kind: ChangeFolderColourDropped, Place: folderPlace, Reason: reasonHasOwnColour}},
	{"folder-colour-dropped (unreadable)", Change{Kind: ChangeFolderColourDropped, Place: folderPlace, Reason: reasonUnreadable}},
	{"picture-merged", Change{Kind: ChangePictureMerged, Place: tilePlace, Field: "icon", New: "media"}},
	{"picture-missing", Change{Kind: ChangePictureMissing, Place: tilePlace, Field: "icon", ShowsNow: reasonGenericIcon}},
	{"picture-unusable", Change{Kind: ChangePictureUnusable, Place: tabPlace, Field: "value", Reason: reasonTooBig, ShowsNow: reasonBehind}},
	{"picture-from-data", Change{Kind: ChangePictureFromData, Place: tilePlace, Field: "icon", New: "Uploaded Image 1"}},
	{"outside-copied", Change{Kind: ChangeOutsideCopied, Place: tilePlace, Field: "icon"}},
	{"outside-removed", Change{Kind: ChangeOutsideRemoved, Place: tilePlace, Field: "icon", Reason: removalUnreached, ShowsNow: reasonGenericIcon}},
	{"outside-built-in", Change{Kind: ChangeOutsideBuiltIn, Place: tilePlace, Field: "icon"}},
	{"built-in-missing", Change{Kind: ChangeBuiltInMissing, Place: tilePlace, Field: "icon", Old: "fa:server", ShowsNow: reasonGenericIcon}},
	{"built-in-missing (an icon of a set HOPS has)", Change{Kind: ChangeBuiltInMissing, Place: tilePlace, Field: "icon", Old: "mdi:not-an-icon", ShowsNow: reasonGenericIcon}},
	{"built-in-missing (background)", Change{Kind: ChangeBuiltInMissing, Place: dashPlace, Field: "value", Old: "/presets/old-sky.jpg", ShowsNow: reasonBehind}},
	{"unknown-value", Change{Kind: ChangeUnknownValue, Place: tilePlace, Field: "openMode", Old: "sideways"}},
	{"unknown-value (read as before)", Change{Kind: ChangeUnknownValue, Place: tilePlace, Field: "openMode", Old: "sideways", Reason: reasonReadOpen}},
	{"script-no-computer (3.2-dev only)", Change{Kind: ChangeScriptNoComputer, Place: Place{Kind: KindScript, Name: "Back up", Dashboard: "Home", Tab: "Apps"}}},
	{"no-address", Change{Kind: ChangeNoAddress, Place: tilePlace, Field: "url"}},
	{"address-has-key", Change{Kind: ChangeAddressHasKey, Place: tilePlace, Field: "url"}},
	{"old-name", Change{Kind: ChangeOldName, Place: tilePlace, Field: "transition"}},
	{"unknown-field", Change{Kind: ChangeUnknownField, Place: tilePlace, Field: "sparkle"}},
	{"address-given", Change{Kind: ChangeAddressGiven, Place: dashPlace, New: "/home", Reason: reasonNoAddress}},
	{"address-given (taken)", Change{Kind: ChangeAddressGiven, Place: dashPlace, New: "/home-2", Reason: reasonAddressTaken}},
	{"address-given (taken again)", Change{Kind: ChangeAddressGiven, Place: dashPlace, New: "/home-2", Reason: reasonAddressTakenAgain}},
	{"no-dashboards", Change{Kind: ChangeNoDashboards}},
	{"renamed", Change{Kind: ChangeRenamed, Place: tilePlace, Field: "id"}},
	{"size-set", Change{Kind: ChangeSizeSet, Place: tilePlace, Field: "size", Old: "huge", New: "medium"}},
	{"v2-setting (theme)", Change{Kind: ChangeV2Setting, Field: configdoc.V2ThemeMode, Old: "light"}},
	{"v2-setting (custom CSS)", Change{Kind: ChangeV2Setting, Field: configdoc.V2CustomCSS, Old: "body{}", New: "3.2.0"}},
	{"v2-setting (custom CSS, a restored backup)", Change{Kind: ChangeV2Setting, Field: configdoc.V2CustomCSS, Old: "body{}"}},
	{"v2-setting (theme, not light or auto)", Change{Kind: ChangeV2Setting, Field: configdoc.V2ThemeMode, Old: "sepia"}},
	{"v2-setting (search hotkey)", Change{Kind: ChangeV2Setting, Field: configdoc.V2SearchHotkey, Old: "k"}},
	{"v2-setting (default view)", Change{Kind: ChangeV2Setting, Field: configdoc.V2DefaultView, Old: "/media", New: "Media"}},
	{"v2-setting (default view, no such dashboard)", Change{Kind: ChangeV2Setting, Field: configdoc.V2DefaultView, Old: "/media"}},
	{"folder-grown", Change{Kind: ChangeFolderGrown, Place: folderPlace, Field: "placement", Old: "4×2", New: "4×3",
		Moved: []MovedItem{{Name: "Router", Kind: KindLink}, {Name: "Printers", Kind: KindFolder}}}},
	{"inner-closed (3.1)", Change{Kind: ChangeInnerClosed, Count: 2, Old: "3.1"}},
	{"inner-closed (release unknown)", Change{Kind: ChangeInnerClosed, Count: 2}},
	{"inner-closed (HOPS 2)", Change{Kind: ChangeInnerClosed, Count: 2, Old: "2"}},
	{"inner-closed (3.2-dev only)", Change{Kind: ChangeInnerClosed, Count: 2, Old: "3.2"}},
	{"text-colour-cleared (3.1)", Change{Kind: ChangeTextColourCleared, Count: 3, Old: "3.1"}},
	{"text-colour-cleared (one folder, 3.0)", Change{Kind: ChangeTextColourCleared, Count: 1, Old: "3.0"}},
	{"text-colour-cleared (3.2-dev only)", Change{Kind: ChangeTextColourCleared, Count: 3, Old: "3.2"}},
	// The old tables.
	{"setting-default", Change{Kind: ChangeSettingDefault, Field: "upload.max_bytes_icon", Old: "8388608", New: "2097152"}},
	{"settings-at-default", Change{Kind: ChangeSettingsAtDefault, Count: 23, New: 2, Old: false}},
	{"settings-at-default (other setting lines)", Change{Kind: ChangeSettingsAtDefault, Count: 23, New: 2, Old: true}},
	{"setting-clamped", Change{Kind: ChangeSettingClamped, Field: "status.check_interval_minutes", Old: "0", New: "1"}},
	{"setting-dropped (unreadable)", Change{Kind: ChangeSettingDropped, Field: "status.check_timeout_seconds", Old: "soon", Reason: reasonUnreadable}},
	{"setting-dropped (out of range)", Change{Kind: ChangeSettingDropped, Field: settings.KeyBackupCount, Old: "5000", Reason: reasonOutOfRange}},
	{"setting-dropped (unknown)", Change{Kind: ChangeSettingDropped, Field: "sparkle.level", Old: "3", Reason: reasonUnknownSetting}},
	{"setting-dropped (same network)", Change{Kind: ChangeSettingDropped, Field: settings.KeyProxyTrustedCIDRs, Old: "10.0.0.0/8", Reason: reasonSameNetwork}},
	{"setting-dropped (syslog unusable, 3.2-dev only)", Change{Kind: ChangeSettingDropped, Field: settings.KeySyslogServer, Old: "x", Reason: reasonSyslogUnusable}},
	{"setting-dropped (syslog off, 3.2-dev only)", Change{Kind: ChangeSettingDropped, Field: settings.KeySyslogServer, Old: "x", Reason: reasonSyslogOff}},
	{"setting-dropped (certificate unreadable, 3.2-dev only)", Change{Kind: ChangeSettingDropped, Field: settings.KeySyslogCertificate, Reason: reasonUnreadable}},
	{"setting-dropped (test build, 3.2-dev only)", Change{Kind: ChangeSettingDropped, Field: testBuildHelpersAddress, Reason: reasonTestBuildAddress}},
	{"backup-number", Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "10", New: "10"}},
	{"backup-number (by age)", Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "10", New: "10", Count: 30}},
	{"backup-number (up to the least)", Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "1", New: "3"}},
	{"backup-number (capped, never from released data)", Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "5000", New: "1000"}},
	{"backup-number (unreadable)", Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "10", New: "10", Reason: reasonUnreadable}},
	{"built-in-kept", Change{Kind: ChangeBuiltInKept, Field: "icon_categories", Old: "Network", New: "My network"}},
	{"category-renamed", Change{Kind: ChangeCategoryRenamed, Field: IconCategories, Old: "Media", New: "Media 3.1", Reason: reasonNameBuiltIn}},
	{"category-renamed (HOPS 2, twice)", Change{Kind: ChangeCategoryRenamed, Field: BackgroundCategories, Old: "Trips", New: "Trips (HOPS 2)", Reason: reasonNameTwice}},
	{"category-renamed (release unknown)", Change{Kind: ChangeCategoryRenamed, Field: IconCategories, Old: "Media", New: "Media (older HOPS)", Reason: reasonNameBuiltIn}},
	{"entry-merged", Change{Kind: ChangeEntryMerged, Field: "icons", Old: "router copy", New: "router"}},
	{"entry-dropped (second admin)", Change{Kind: ChangeEntryDropped, Field: "users", Old: "helper", New: "jon", Reason: reasonSecondAdmin}},
	{"entry-dropped (secret key)", Change{Kind: ChangeEntryDropped, Field: "server_secrets", Reason: reasonUnreadable}},
	{"entry-dropped (detector)", Change{Kind: ChangeEntryDropped, Field: "user_detectors", Old: "Media box", Reason: reasonUnreadable}},
	{"entry-dropped (detector, no name)", Change{Kind: ChangeEntryDropped, Field: "user_detectors", Reason: reasonNoName}},
	{"entry-dropped (too many detectors)", Change{Kind: ChangeEntryDropped, Field: "user_detectors", Old: "Media box", Reason: reasonTooMany}},
	{"entry-dropped (category, no name)", Change{Kind: ChangeEntryDropped, Field: IconCategories, Reason: reasonNoName}},
	{"entry-dropped (icon gone)", Change{Kind: ChangeEntryDropped, Field: "icons", Old: "server", Reason: reasonBuiltInGone}},
	{"entry-dropped (icon unknown)", Change{Kind: ChangeEntryDropped, Field: "icons", Old: "router", Reason: reasonIconUnknown}},
	{"entry-dropped (built-in background gone)", Change{Kind: ChangeEntryDropped, Field: "backgrounds", Old: "Sunset", Reason: reasonBuiltInGone}},
	{"entry-fixed (date)", Change{Kind: ChangeEntryFixed, Field: "icons", Old: "router", Reason: reasonDateUnreadable}},
	{"entry-fixed (detector icon)", Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: "Media box", Reason: reasonIconUnknown}},
	{"entry-fixed (detector confidence)", Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: "Media box", Reason: reasonConfidence}},
	{"entry-fixed (detector category)", Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: "Media box", Reason: reasonCategoryUnknown}},
	{"entry-fixed (detector port)", Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: "Media box", Reason: reasonBadPort}},
	{"entry-fixed (detector page icon)", Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: "Media box", Reason: reasonFaviconGone}},
	{"entry-fixed (detector empty part)", Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: "Media box", Reason: reasonEmptySignature}},
	{"entry-fixed (detector built-in gone)", Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: "Media box", Reason: reasonBuiltInGone}},
	{"entry-fixed (detector base unknown)", Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: "Media box", Reason: reasonBaseUnknown}},
	{"entry-fixed (name shortened)", Change{Kind: ChangeEntryFixed, Field: IconCategories, Old: "Media", Reason: reasonNameShortened}},
	{"entry-fixed (category icon)", Change{Kind: ChangeEntryFixed, Field: IconCategories, Old: "Media", Reason: reasonIconUnknown}},
	{"entry-fixed (built-in category now yours)", Change{Kind: ChangeEntryFixed, Field: "icon_categories", Old: "Media", Reason: reasonBuiltInNowYours}},
	{"entry-fixed (icon colour)", Change{Kind: ChangeEntryFixed, Field: "icons", Old: "router", Reason: reasonColourUnreadable}},
	{"entry-fixed (picture colour)", Change{Kind: ChangeEntryFixed, Field: "icons", Old: "router", Reason: reasonPictureColour}},
	{"entry-fixed (to Uploads)", Change{Kind: ChangeEntryFixed, Field: "icons", Old: "router", Reason: reasonCategoryToUploads}},
	{"entry-fixed (background to Uploads)", Change{Kind: ChangeEntryFixed, Field: "backgrounds", Old: "beach", Reason: reasonCategoryToUploads}},
	{"scans-cleared", Change{Kind: ChangeScansCleared, Count: 4}},
	{"not-carried (sessions)", Change{Kind: ChangeNotCarried, Field: "sessions", Count: 2}},
	{"notice-dropped", Change{Kind: ChangeNoticeDropped, Field: uploadMoveNotice, Old: `"Largest icon" 8 MB → 2 MB`}},
	{"old-table-missing (users)", Change{Kind: ChangeOldTableMissing, Field: "users"}},
	{"old-table-missing (settings)", Change{Kind: ChangeOldTableMissing, Field: "app_settings"}},
	{"old-table-missing (icon categories)", Change{Kind: ChangeOldTableMissing, Field: "icon_categories"}},
	{"old-table-missing (icons)", Change{Kind: ChangeOldTableMissing, Field: "icons"}},
	{"old-table-missing (detectors)", Change{Kind: ChangeOldTableMissing, Field: "user_detectors"}},
	{"old-table-missing (secret keys)", Change{Kind: ChangeOldTableMissing, Field: "server_secrets"}},
	{"old-table-missing (one-time steps)", Change{Kind: ChangeOldTableMissing, Field: "settings_once"}},
	{"old-table-missing (dismissed notices)", Change{Kind: ChangeOldTableMissing, Field: "dismissed_notices"}},
	{"old-table-empty (settings)", Change{Kind: ChangeOldTableEmpty, Field: "app_settings"}},
	{"old-table-empty (icon categories)", Change{Kind: ChangeOldTableEmpty, Field: "icon_categories"}},
	{"no-admin", Change{Kind: ChangeNoAdmin}},
	{"status-fresh", Change{Kind: ChangeStatusFresh}},
	// The data folder.
	{"list-picture-missing", Change{Kind: ChangeListPictureMissing, Field: "icons", Old: "router"}},
	{"list-picture-merged", Change{Kind: ChangeListPictureMerged, Field: "icons", Old: "router 2", New: "router"}},
	{"list-picture-unusable", Change{Kind: ChangeListPictureUnusable, Field: "backgrounds", Old: "beach", Reason: reasonNotAPicture}},
	{"list-outside-copied", Change{Kind: ChangeListOutsideCopied, Field: "icons", Old: "router"}},
	{"list-outside-removed", Change{Kind: ChangeListOutsideRemoved, Field: "icons", Old: "router", Reason: removalUnreached}},
	{"list-outside-built-in", Change{Kind: ChangeListOutsideBuiltIn, Field: "icons", Old: "router"}},
	{"picture-use-lost (detector)", Change{Kind: ChangePictureUseLost, Field: "detectors", Old: "Media box", Reason: reasonUnreadable}},
	{"picture-use-lost (category)", Change{Kind: ChangePictureUseLost, Field: IconCategories, Old: "Media", Reason: reasonUnreadable}},
	{"list-picture-from-data", Change{Kind: ChangeListPictureFromData, Field: "detectors", Old: "Media box", New: "Media box"}},
	{"file-not-kept", Change{Kind: ChangeFileNotKept, Field: oldIconsDir, Old: "notes.txt", Reason: reasonNotAPicture}},
	{"file-not-kept (unused picture)", Change{Kind: ChangeFileNotKept, Field: oldBackgroundsDir, Old: "old.png", Reason: reasonNothingUsed}},
	{"old-version-unusable", Change{Kind: ChangeOldVersionUnusable}},
	{"old-version-missing", Change{Kind: ChangeOldVersionMissing, Old: "router"}},
	{"old-versions-dropped", Change{Kind: ChangeOldVersionsDropped, Count: 3}},
	{"backup-pictures-unknown", Change{Kind: ChangeBackupPicturesUnknown, Old: "hops-backup-a.db", Reason: reasonNoRecord, At: everyLineBackupAt}},
	{"backup-pictures-unknown (record damaged)", Change{Kind: ChangeBackupPicturesUnknown, Old: "hops-backup-a.db", Reason: reasonRecordUnreadable, At: everyLineBackupAt}},
	{"backup-picture-gone", Change{Kind: ChangeBackupPictureGone, Old: "hops-backup-a.db", New: "router", At: everyLineBackupAt}},
	{"backup-not-recorded", Change{Kind: ChangeBackupNotRecorded, Old: "hops-backup-b.db", Reason: reasonEmptyFile, Count: 2}},
	{"backup-time", Change{Kind: ChangeBackupTime, Old: "hops-backup-a.db", Reason: reasonZoneUnknown, At: everyLineBackupAt}},
	{"backup-time (name unreadable)", Change{Kind: ChangeBackupTime, Old: "hops-backup-a.db", Reason: reasonTimeFromFile, At: everyLineBackupAt}},
	{"file-not-carried", Change{Kind: ChangeFileNotCarried, Field: oldBackupsDir, Old: "notes.txt"}},
	{"file-not-carried (several)", Change{Kind: ChangeFileNotCarried, Field: newPicturesDir, Old: "a, b, c", Count: 5}},
	{"notice-field-not-carried", Change{Kind: ChangeNoticeFieldNotCarried, Old: "sparkle"}},
	{"attic-list-damaged", Change{Kind: ChangeAtticListDamaged}},
	{"notices-damaged", Change{Kind: ChangeNoticesDamaged}},
	{"backup-picture-unsure", Change{Kind: ChangeBackupPictureUnsure, Old: "hops-backup-a.db", New: "router", Count: 2, At: everyLineBackupAt}},
	{"category-merged", Change{Kind: ChangeCategoryMerged, Old: "Holidays", New: "Trips"}},
	{"old-notice-ended", Change{Kind: ChangeOldNoticeEnded, Field: noticeCeiling}},
	{"old-notice-ended (pictures list)", Change{Kind: ChangeOldNoticeEnded, Field: noticeIndex}},
	{"backgrounds-list-damaged", Change{Kind: ChangeBackgroundsListDamaged}},
	{"backup-unreadable", Change{Kind: ChangeBackupUnreadable, Old: "hops-backup-a.db", At: everyLineBackupAt}},
	{"backup-unchecked", Change{Kind: ChangeBackupUnchecked, Old: "hops-backup-a.db", At: everyLineBackupAt}},
	// The upgrade.
	{"old-file-not-removed", Change{Kind: ChangeOldFileNotRemoved, Old: "icons/router.png"}},
	{"copy-unchecked (copy missing)", Change{Kind: ChangeCopyUnchecked, Old: "icons/router.png", Reason: reasonCopyMissing}},
	{"copy-unchecked (copy of a kept picture missing)", Change{Kind: ChangeCopyUnchecked, Old: "attic/router.png", Reason: reasonCopyDamaged}},
	{"copy-unchecked (unreadable)", Change{Kind: ChangeCopyUnchecked, Old: "icons/router.png", Reason: reasonOldUnreadable}},
	{"copy-unchecked (changed since)", Change{Kind: ChangeCopyUnchecked, Old: "icons/router.png", Reason: reasonChangedSince}},
	{"copy-unchecked (unsure)", Change{Kind: ChangeCopyUnchecked, Old: "icons/router.png", Reason: reasonUnsure}},
	{"copy-not-removed", Change{Kind: ChangeCopyNotRemoved, Old: "pictures/.tmp-1", Reason: reasonThisStart}},
	{"copy-not-removed (earlier stop)", Change{Kind: ChangeCopyNotRemoved, Old: "pictures/.tmp-1", Reason: reasonEarlierStop}},
	{"space-not-given-back", Change{Kind: ChangeSpaceNotGivenBack, Reason: reasonDiskFull}},
	{"space-not-given-back (other)", Change{Kind: ChangeSpaceNotGivenBack, Reason: reasonVacuumFailed}},
}

// everyLineBackupAt is a made-up backup time (2025-11-30 06:00 UTC); pageLine shows it as the page would.
const everyLineBackupAt = int64(1764482400000)

// pageLine is a line as the page shows it: the moment marks filled as the browser's formatter fills them (in the
// default Date and time style, a backup's time with its seconds).
func pageLine(c Change) string {
	w := shownLine(c)
	w = strings.ReplaceAll(w, BackupMomentMark, "30 Nov 2025, 06:00:00")
	return strings.ReplaceAll(w, MomentMark, "1 Dec 2025, 06:00")
}

// notInALine are what a line never shows (R29, R4): field names and keys, ids, codes, addresses and file names.
var notInALine = []string{"_", "….", "HOPS's data:", ".png", ".jpg", ".txt", "http", "data:image", "/presets", "#", "fa:", "{", "upload.", "status.",
	"backup.", "syslog.", "iconUrl", "openMode", " id "}

// toStep is a line's "To …:" step ("To change it: …", "If it looks different, to change its colour: …").
var toStep = regexp.MustCompile(`[Tt]o [a-z' ]+: `)

func TestEveryLineAsTheReaderSeesIt(t *testing.T) {
	covered := map[string]bool{}
	for _, l := range everyLine {
		covered[l.c.Kind] = true
		w := pageLine(l.c)
		if w == "" || strings.Contains(w, "has no words for here") || strings.Contains(w, "changed ("+l.c.Kind) {
			t.Errorf("%s: no words of its own: %q", l.name, w)
			continue
		}
		for _, bad := range notInALine {
			if strings.Contains(w, bad) {
				t.Errorf("%s: %q shows %q", l.name, w, bad)
			}
		}
		if !strings.Contains(w, ": ") || strings.Index(w, ": ") > 40 {
			t.Errorf("%s: doesn't start with where: %q", l.name, w)
		}
		class := "nothing to do"
		if l.c.LookAt() {
			class = "look at"
			if !toStep.MatchString(w) && !strings.Contains(w, "you may want to look") {
				t.Errorf("%s: a line to look at says nothing to do about it: %q", l.name, w)
			}
			if strings.Contains(w, "Nothing to do.") && l.c.Kind != ChangeFolderGrown {
				t.Errorf("%s: a line to look at says Nothing to do: %q", l.name, w)
			}
		} else if !strings.Contains(w, "Nothing") {
			t.Errorf("%s: a line needing nothing doesn't say so: %q", l.name, w)
		}
		t.Logf("LINE %s [%s]: %s", l.name, class, w)
	}
	for _, k := range ChangeKinds {
		if !covered[k] {
			t.Errorf("kind %s has no fixture here", k)
		}
	}
}

// devOnly says whether a line is about something only the 3.2 development build had (helpers, syslog, script
// tiles): such a line keeps plain words but must never reach a real user, so no released HOPS's data makes one.
func devOnly(kind, reason string) bool {
	if kind == ChangeScriptNoComputer {
		return true
	}
	if kind == ChangeSettingDropped {
		switch reason {
		case reasonSyslogUnusable, reasonSyslogOff, reasonTestBuildAddress:
			return true
		}
	}
	return false
}

// R3.6c item 2: the 3.2-dev-only lines are never shown on released data. Each released HOPS (2.2.1, 3.0.1, 3.1.0),
// with its fixture data, upgrades with none of them; its old settings hold none of the keys they come from. The
// 3.2-dev fixture is the control: the check finds such a line there.
func TestDevOnlyLinesNeverOnReleasedData(t *testing.T) {
	shortBudget(t)
	for _, r := range upgradeReleases {
		t.Run(r.file, func(t *testing.T) {
			in := oldInstall(t, r.file, r.doc)
			if r.form != OldHOPS32Dev {
				if n := count(t, in.db, `SELECT count(*) FROM app_settings WHERE key LIKE 'syslog.%' OR key LIKE 'helpers.%'`); n != 0 {
					t.Fatalf("a released HOPS's settings hold %d 3.2-dev keys", n)
				}
			} else {
				execScript(t, in.db, `INSERT OR REPLACE INTO app_settings (key, value) VALUES ('syslog.server', 'logs.example.lan')`)
			}
			in.mustUpgrade()
			found := 0
			for _, row := range rowsText(t, in.db, `SELECT kind || '|' || coalesce(reason, '') FROM upgrade_changes`) {
				kind, reason, _ := strings.Cut(row, "|")
				if devOnly(kind, reason) {
					found++
				}
			}
			switch {
			case r.form != OldHOPS32Dev && found != 0:
				t.Fatalf("%d 3.2-dev-only lines on %s's data", found, r.file)
			case r.form == OldHOPS32Dev && found == 0:
				t.Fatal("the control found no 3.2-dev-only line: the check would pass on anything")
			}
		})
	}
}
