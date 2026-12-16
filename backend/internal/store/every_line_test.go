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
	{"unknown-value (read as before)", Change{Kind: ChangeUnknownValue, Place: folderPlace, Field: "display", Old: "sideways", Reason: reasonReadOpen}},
	{"script-no-computer (3.2-dev only)", Change{Kind: ChangeScriptNoComputer, Place: Place{Kind: KindScript, Name: "Back up", Dashboard: "Home", Tab: "Apps"}}},
	{"no-address", Change{Kind: ChangeNoAddress, Place: tilePlace, Field: "url"}},
	{"address-has-key", Change{Kind: ChangeAddressHasKey, Place: tilePlace, Field: "url"}},
	{"name-too-long", Change{Kind: ChangeNameTooLong, Place: dashPlace}},
	{"name-too-long (a tab)", Change{Kind: ChangeNameTooLong, Place: tabPlace}},
	{"old-name", Change{Kind: ChangeOldName, Place: tilePlace, Field: "transition"}},
	{"unknown-field", Change{Kind: ChangeUnknownField, Place: tilePlace, Field: "sparkle"}},
	{"address-given", Change{Kind: ChangeAddressGiven, Place: dashPlace, New: "/home", Reason: reasonNoAddress}},
	{"address-given (taken)", Change{Kind: ChangeAddressGiven, Place: dashPlace, New: "/home-2", Reason: reasonAddressTaken}},
	{"address-given (taken again)", Change{Kind: ChangeAddressGiven, Place: dashPlace, New: "/home-2", Reason: reasonAddressTakenAgain}},
	{"address-given (unusable: spaces)", Change{Kind: ChangeAddressGiven, Place: dashPlace, Old: " /x", New: "/home", Reason: reasonAddressUnusable}},
	{"address-given (unusable: HOPS's page)", Change{Kind: ChangeAddressGiven, Place: dashPlace, Old: "/admin", New: "/home", Reason: reasonAddressUnusable}},
	{"address-given (unusable: character)", Change{Kind: ChangeAddressGiven, Place: dashPlace, Old: `/a\b`, New: "/home", Reason: reasonAddressUnusable}},
	{"address-given (unusable: its id too)", Change{Kind: ChangeAddressGiven, Place: dashPlace, New: "/dashboard", Reason: reasonAddressUnusable}},
	{"no-dashboards", Change{Kind: ChangeNoDashboards}},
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
	{"inner-closed (3.1)", Change{Kind: ChangeInnerClosed, Count: 2, Release: "3.1"}},
	{"inner-closed (release unknown)", Change{Kind: ChangeInnerClosed, Count: 2}},
	{"inner-closed (HOPS 2)", Change{Kind: ChangeInnerClosed, Count: 2, Release: "2"}},
	{"inner-closed (3.2-dev only)", Change{Kind: ChangeInnerClosed, Count: 2, Release: "3.2"}},
	{"text-colour-shown (3.1)", Change{Kind: ChangeTextColourShown, Place: folderPlace, Field: "textColor", Release: "3.1"}},
	{"text-colour-shown (HOPS 2)", Change{Kind: ChangeTextColourShown, Place: folderPlace, Field: "textColor", Release: "2"}},
	{"text-colour-shown (3.2-dev only)", Change{Kind: ChangeTextColourShown, Place: folderPlace, Field: "textColor", Release: "3.2"}},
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
	{"backup-number", Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, New: "10", Release: "3.1"}},
	{"backup-number (by age)", Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, New: "10", Count: 30, Release: "3.1"}},
	{"built-in-kept", Change{Kind: ChangeBuiltInKept, Field: "icon_categories", Old: "Network", New: "My network"}},
	{"category-renamed", Change{Kind: ChangeCategoryRenamed, Field: IconCategories, Old: "Media", New: "Media 3.1", Reason: reasonNameBuiltIn}},
	{"category-renamed (HOPS 2, twice)", Change{Kind: ChangeCategoryRenamed, Field: BackgroundCategories, Old: "Trips", New: "Trips (HOPS 2)", Reason: reasonNameTwice}},
	{"category-renamed (twice, other capitals)", Change{Kind: ChangeCategoryRenamed, Field: BackgroundCategories, Old: "trips", New: "trips 3.1", Reason: reasonNameTwiceCase}},
	{"category-renamed (release unknown)", Change{Kind: ChangeCategoryRenamed, Field: IconCategories, Old: "Media", New: "Media (older HOPS)", Reason: reasonNameBuiltIn}},
	{"entry-merged", Change{Kind: ChangeEntryMerged, Field: "icons", Old: "router copy", New: "router"}},
	{"entry-dropped (second admin)", Change{Kind: ChangeEntryDropped, Field: "users", Old: "helper", New: "jon", Reason: reasonSecondAdmin}},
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
	{"copy-not-removed", Change{Kind: ChangeCopyNotRemoved, Old: ".outside-copy-1", Reason: reasonThisStart}},
	{"copy-not-removed (earlier stop)", Change{Kind: ChangeCopyNotRemoved, Old: ".outside-copy-1", Reason: reasonEarlierStop}},
	{"space-not-given-back", Change{Kind: ChangeSpaceNotGivenBack, Reason: reasonDiskFull}},
	{"space-not-given-back (other)", Change{Kind: ChangeSpaceNotGivenBack, Reason: reasonVacuumFailed}},
	// Review 3.6c list r3, P3: every single form N5's one words function per kind makes, so the list shows each.
	{"picture-missing (a tab's slideshow)", Change{Kind: ChangePictureMissing, Place: tabBackground, ID: "t1", Field: "images", ShowsNow: reasonSlideGone, Old: "/backgrounds/a.jpg"}},
	{"picture-missing (a tab's slideshow, none left)", Change{Kind: ChangePictureMissing, Place: tabBackground, ID: "t1", Field: "images", ShowsNow: reasonSlideshowEmpty, Old: "/backgrounds/a.jpg"}},
	{"picture-missing (a folder's slideshow)", Change{Kind: ChangePictureMissing, Place: folderBackground, ID: "f1", Field: "images", ShowsNow: reasonSlideGone, Old: "/backgrounds/a.jpg"}},
	{"picture-missing (a dashboard's slideshow)", Change{Kind: ChangePictureMissing, Place: dashBackground, ID: "d1", Field: "images", ShowsNow: reasonSlideGone, Old: "/backgrounds/a.jpg"}},
	{"picture-unusable (a tab's slideshow, too big)", Change{Kind: ChangePictureUnusable, Place: tabBackground, ID: "t1", Field: "images", Reason: reasonTooBig, ShowsNow: reasonSlideGone}},
	{"picture-unusable (a tab's slideshow, unreadable)", Change{Kind: ChangePictureUnusable, Place: tabBackground, ID: "t1", Field: "images", Reason: reasonUnreadable, ShowsNow: reasonSlideGone}},
	{"picture-unusable (a tab's slideshow, not a picture)", Change{Kind: ChangePictureUnusable, Place: tabBackground, ID: "t1", Field: "images", Reason: reasonNotAPicture, ShowsNow: reasonSlideGone}},
	{"picture-unusable (a tab's slideshow, not at an address)", Change{Kind: ChangePictureUnusable, Place: tabBackground, ID: "t1", Field: "images", Reason: reasonNotAddress, ShowsNow: reasonSlideGone}},
	{"picture-unusable (a tab's slideshow, empty file, none left)", Change{Kind: ChangePictureUnusable, Place: tabBackground, ID: "t1", Field: "images", Reason: reasonEmptyFile, ShowsNow: reasonSlideshowEmpty}},
	{"outside-removed (a tab's slideshow)", Change{Kind: ChangeOutsideRemoved, Place: tabBackground, ID: "t1", Field: "images", Reason: removalUnreached, ShowsNow: reasonSlideGone}},
	{"outside-copied (a tab's slideshow)", Change{Kind: ChangeOutsideCopied, Place: tabBackground, ID: "t1", Field: "images", New: "a"}},
	{"built-in-missing (a tab's slideshow)", Change{Kind: ChangeBuiltInMissing, Place: tabBackground, ID: "t1", Field: "images", Old: "/presets/a.jpg", ShowsNow: reasonSlideGone}},
	{"unknown-value (a tab's slideshow, a picture left blank)", Change{Kind: ChangeUnknownValue, Place: tabBackground, ID: "t1", Field: "images", Old: "", ShowsNow: reasonSlideGone}},
	{"unknown-value (a tab's slideshow, a picture left blank, none left)", Change{Kind: ChangeUnknownValue, Place: tabBackground, ID: "t1", Field: "images", Old: "", ShowsNow: reasonSlideshowEmpty}},
	{"backup-unreadable (no time)", Change{Kind: ChangeBackupUnreadable, Old: "hops-backup-a.db"}},
	{"backup-unchecked (no time)", Change{Kind: ChangeBackupUnchecked, Old: "hops-backup-a.db"}},
	{"backup-time (name unreadable, no time)", Change{Kind: ChangeBackupTime, Old: "hops-backup-a.db", Reason: reasonTimeFromFile}},
	{"backup-time (zone unknown, no time)", Change{Kind: ChangeBackupTime, Old: "hops-backup-a.db", Reason: reasonZoneUnknown}},
	{"backup-pictures-unknown (no time)", Change{Kind: ChangeBackupPicturesUnknown, Old: "hops-backup-a.db", Reason: reasonNoRecord}},
	{"backup-picture-gone (no time)", Change{Kind: ChangeBackupPictureGone, Old: "hops-backup-a.db", New: "router"}},
	{"backup-picture-unsure (one version, no time)", Change{Kind: ChangeBackupPictureUnsure, Old: "hops-backup-a.db", New: "router", Count: 1}},
	{"backup-picture-unsure (3 versions)", Change{Kind: ChangeBackupPictureUnsure, Old: "hops-backup-a.db", New: "router", Count: 3, At: everyLineBackupAt}},
	{"file-not-kept (not a file)", Change{Kind: ChangeFileNotKept, Field: oldIconsDir, Old: "notes", Reason: reasonNotAFile}},
	{"copy-unchecked (appeared since)", Change{Kind: ChangeCopyUnchecked, Old: "icons/router.png", Reason: reasonAppearedSince}},
	{"copy-unchecked (changed since, a background)", Change{Kind: ChangeCopyUnchecked, Old: "backgrounds/beach.jpg", Reason: reasonChangedSince}},
	{"copy-unchecked (copy missing, a background)", Change{Kind: ChangeCopyUnchecked, Old: "backgrounds/beach.jpg", Reason: reasonCopyMissing}},
	{"old-file-not-removed (a background)", Change{Kind: ChangeOldFileNotRemoved, Old: "backgrounds/beach.jpg"}},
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
// "(s)": a count's words agree with it, never "backup(s)" (review 3.6c list r4, R4-4). "Details": a line has none to
// point at (owner, 2026-12-08: "lets drop the technical details - they add no value to admin").
var notInALine = []string{"Details", "_", "….", "HOPS's data:", ".png", ".jpg", ".txt", "http", "data:image", "/presets", "#", "fa:", "{", "upload.", "status.",
	"backup.", "syslog.", "iconUrl", "openMode", " id ", "(s)"}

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

// Review 3.6c list fixes, M1, M2, M7: lines that read the same, as the reader sees them once alikeAsOne makes them one
// (each form the code makes): about one thing, about several things named alike, and about several things with no
// name of their own (each kind's own words for several, then the last resort). Printed with the list above.
var everyMergedLine = []struct {
	name string
	cs   []Change
}{
	{"unknown-field (one tile, 2 settings)", []Change{
		{Kind: ChangeUnknownField, Place: tilePlace, ID: "t1", Field: "sparkle"},
		{Kind: ChangeUnknownField, Place: tilePlace, ID: "t1", Field: "glow"}}},
	{"no-address (2 tiles named alike)", []Change{
		{Kind: ChangeNoAddress, Place: tilePlace, ID: "t1", Field: "url"},
		{Kind: ChangeNoAddress, Place: tilePlace, ID: "t2", Field: "url"}}},
	{"name-too-long (2 dashboards named alike)", []Change{
		{Kind: ChangeNameTooLong, Place: dashPlace, ID: "d1"}, {Kind: ChangeNameTooLong, Place: dashPlace, ID: "d2"}}},
	{"name-too-long (2 tabs named alike)", []Change{
		{Kind: ChangeNameTooLong, Place: tabPlace, ID: "t1"}, {Kind: ChangeNameTooLong, Place: tabPlace, ID: "t2"}}},
	{"unknown-field (2 tiles named alike, one setting each)", []Change{
		{Kind: ChangeUnknownField, Place: tilePlace, ID: "t1", Field: "sparkle"},
		{Kind: ChangeUnknownField, Place: tilePlace, ID: "t2", Field: "sparkle"}}},
	{"picture-missing (one slideshow, 2 pictures)", []Change{
		{Kind: ChangePictureMissing, Place: Place{Kind: PlaceDashboard, Dashboard: "Home", Part: PartBackground}, ID: "d1", Field: "images", ShowsNow: reasonSlideGone, Old: "/backgrounds/a.jpg"},
		{Kind: ChangePictureMissing, Place: Place{Kind: PlaceDashboard, Dashboard: "Home", Part: PartBackground}, ID: "d1", Field: "images", ShowsNow: reasonSlideGone, Old: "/backgrounds/b.jpg"}}},
	{"file-not-kept (2 files)", []Change{
		{Kind: ChangeFileNotKept, Field: oldIconsDir, Old: "a.txt", Reason: reasonNotAPicture},
		{Kind: ChangeFileNotKept, Field: oldIconsDir, Old: "b.txt", Reason: reasonNotAPicture}}},
	{"file-not-kept (2 unused pictures)", []Change{
		{Kind: ChangeFileNotKept, Field: oldBackgroundsDir, Old: "a.png", Reason: reasonNothingUsed},
		{Kind: ChangeFileNotKept, Field: oldBackgroundsDir, Old: "b.png", Reason: reasonNothingUsed}}},
	{"file-not-carried (2 files)", []Change{
		{Kind: ChangeFileNotCarried, Field: oldBackupsDir, Old: "a.txt"}, {Kind: ChangeFileNotCarried, Field: oldBackupsDir, Old: "b.txt"}}},
	{"old-file-not-removed (2 files)", []Change{
		{Kind: ChangeOldFileNotRemoved, Old: "icons/a.png"}, {Kind: ChangeOldFileNotRemoved, Old: "icons/b.png"}}},
	{"copy-unchecked (2 copies missing)", []Change{
		{Kind: ChangeCopyUnchecked, Old: "icons/a.png", Reason: reasonCopyMissing}, {Kind: ChangeCopyUnchecked, Old: "icons/b.png", Reason: reasonCopyMissing}}},
	{"copy-unchecked (2 copies of kept pictures damaged)", []Change{
		{Kind: ChangeCopyUnchecked, Old: "attic/a.png", Reason: reasonCopyDamaged}, {Kind: ChangeCopyUnchecked, Old: "attic/b.png", Reason: reasonCopyDamaged}}},
	{"copy-unchecked (2 unreadable)", []Change{
		{Kind: ChangeCopyUnchecked, Old: "icons/a.png", Reason: reasonOldUnreadable}, {Kind: ChangeCopyUnchecked, Old: "icons/b.png", Reason: reasonOldUnreadable}}},
	{"copy-unchecked (2 changed since)", []Change{
		{Kind: ChangeCopyUnchecked, Old: "backgrounds/a.png", Reason: reasonChangedSince}, {Kind: ChangeCopyUnchecked, Old: "backgrounds/b.png", Reason: reasonChangedSince}}},
	{"copy-unchecked (2 unsure)", []Change{
		{Kind: ChangeCopyUnchecked, Old: "icons/a.png", Reason: reasonUnsure}, {Kind: ChangeCopyUnchecked, Old: "icons/b.png", Reason: reasonUnsure}}},
	{"copy-not-removed (2 copies)", []Change{
		{Kind: ChangeCopyNotRemoved, Old: ".outside-copy-1", Reason: reasonThisStart}, {Kind: ChangeCopyNotRemoved, Old: ".outside-copy-2", Reason: reasonThisStart}}},
	{"old-version-unusable (2)", []Change{
		{Kind: ChangeOldVersionUnusable, Old: "a"}, {Kind: ChangeOldVersionUnusable, Old: "b"}}},
	{"notice-field-not-carried (2)", []Change{
		{Kind: ChangeNoticeFieldNotCarried, Old: "sparkle"}, {Kind: ChangeNoticeFieldNotCarried, Old: "glow"}}},
	{"backup-not-recorded (2 empty files)", []Change{
		{Kind: ChangeBackupNotRecorded, Old: "hops-backup-b.db", Reason: reasonEmptyFile, Count: 2},
		{Kind: ChangeBackupNotRecorded, Old: "hops-backup-c.db", Reason: reasonEmptyFile, Count: 2}}},
	{"setting-dropped (2 unknown)", []Change{
		{Kind: ChangeSettingDropped, Field: "sparkle.level", Old: "3", Reason: reasonUnknownSetting},
		{Kind: ChangeSettingDropped, Field: "glow.level", Old: "1", Reason: reasonUnknownSetting}}},
	{"entry-dropped (2 detectors, no name)", []Change{
		{Kind: ChangeEntryDropped, Field: "user_detectors", Reason: reasonNoName, ID: "u1"},
		{Kind: ChangeEntryDropped, Field: "user_detectors", Reason: reasonNoName, ID: "u2"}}},
	{"entry-dropped (2 categories, no name)", []Change{
		{Kind: ChangeEntryDropped, Field: IconCategories, Reason: reasonNoName, ID: "c1"},
		{Kind: ChangeEntryDropped, Field: IconCategories, Reason: reasonNoName, ID: "c2"}}},
	{"backup-unchecked (2 with no time)", []Change{
		{Kind: ChangeBackupUnchecked, Old: "a.db"}, {Kind: ChangeBackupUnchecked, Old: "b.db"}}},
	// Review 3.6c list r2, N2: each kind the code can make twice with the same words has words for several.
	{"picture-missing (one slideshow, 2 pictures, none left)", []Change{
		{Kind: ChangePictureMissing, Place: tabBackground, ID: "t1", Field: "images", ShowsNow: reasonSlideshowEmpty, Old: "/backgrounds/a.jpg"},
		{Kind: ChangePictureMissing, Place: tabBackground, ID: "t1", Field: "images", ShowsNow: reasonSlideshowEmpty, Old: "/backgrounds/b.jpg"}}},
	{"picture-unusable (one slideshow, 2 pictures too big)", []Change{
		{Kind: ChangePictureUnusable, Place: tabBackground, ID: "t1", Field: "images", Reason: reasonTooBig, ShowsNow: reasonSlideGone},
		{Kind: ChangePictureUnusable, Place: tabBackground, ID: "t1", Field: "images", Reason: reasonTooBig, ShowsNow: reasonSlideGone}}},
	{"outside-removed (one slideshow, 2 pictures)", []Change{
		{Kind: ChangeOutsideRemoved, Place: tabBackground, ID: "t1", Field: "images", Reason: removalUnreached, ShowsNow: reasonSlideGone},
		{Kind: ChangeOutsideRemoved, Place: tabBackground, ID: "t1", Field: "images", Reason: removalUnreached, ShowsNow: reasonSlideGone}}},
	{"outside-copied (one slideshow, 2 pictures)", []Change{
		{Kind: ChangeOutsideCopied, Place: tabBackground, ID: "t1", Field: "images", New: "a"},
		{Kind: ChangeOutsideCopied, Place: tabBackground, ID: "t1", Field: "images", New: "b"}}},
	{"built-in-missing (one slideshow, 2 built-in backgrounds)", []Change{
		{Kind: ChangeBuiltInMissing, Place: tabBackground, ID: "t1", Field: "images", Old: "/presets/a.jpg", ShowsNow: reasonSlideGone},
		{Kind: ChangeBuiltInMissing, Place: tabBackground, ID: "t1", Field: "images", Old: "/presets/b.jpg", ShowsNow: reasonSlideGone}}},
	{"unknown-value (one slideshow, 2 pictures left blank)", []Change{
		{Kind: ChangeUnknownValue, Place: tabBackground, ID: "t1", Field: "images", Old: "", ShowsNow: reasonSlideGone},
		{Kind: ChangeUnknownValue, Place: tabBackground, ID: "t1", Field: "images", Old: "", ShowsNow: reasonSlideGone}}},
	{"picture-missing (2 tabs named alike)", []Change{
		{Kind: ChangePictureMissing, Place: tabPlace, ID: "t1", Field: "value", ShowsNow: reasonBehind},
		{Kind: ChangePictureMissing, Place: tabPlace, ID: "t2", Field: "value", ShowsNow: reasonBehind}}},
	{"picture-missing (2 dashboards named alike)", []Change{
		{Kind: ChangePictureMissing, Place: dashPlace, ID: "d1", Field: "value", ShowsNow: reasonBehind},
		{Kind: ChangePictureMissing, Place: dashPlace, ID: "d2", Field: "value", ShowsNow: reasonBehind}}},
	{"list-picture-missing (2 icons named alike)", []Change{
		{Kind: ChangeListPictureMissing, Field: "icons", Old: "router", ID: "i1"},
		{Kind: ChangeListPictureMissing, Field: "icons", Old: "router", ID: "i2"}}},
	{"old-version-missing (2 of one picture)", []Change{
		{Kind: ChangeOldVersionMissing, Old: "router", Cause: "a"}, {Kind: ChangeOldVersionMissing, Old: "router", Cause: "b"}}},
	{"backup-unreadable (2 with no time)", []Change{
		{Kind: ChangeBackupUnreadable, Old: "a.db"}, {Kind: ChangeBackupUnreadable, Old: "b.db"}}},
	{"backup-time (2 with no time)", []Change{
		{Kind: ChangeBackupTime, Reason: reasonTimeFromFile, Old: "a.db"}, {Kind: ChangeBackupTime, Reason: reasonTimeFromFile, Old: "b.db"}}},
	{"backup-pictures-unknown (2 with no time, records damaged)", []Change{
		{Kind: ChangeBackupPicturesUnknown, Reason: reasonRecordUnreadable, Old: "a.db"},
		{Kind: ChangeBackupPicturesUnknown, Reason: reasonRecordUnreadable, Old: "b.db"}}},
	{"backup-picture-gone (2 with no time)", []Change{
		{Kind: ChangeBackupPictureGone, Old: "a.db", New: "router"}, {Kind: ChangeBackupPictureGone, Old: "b.db", New: "router"}}},
	{"backup-picture-unsure (2 with no time)", []Change{
		{Kind: ChangeBackupPictureUnsure, Old: "a.db", New: "router", Count: 2},
		{Kind: ChangeBackupPictureUnsure, Old: "b.db", New: "router", Count: 2}}},
	{"the last resort (a kind with no words for several: 2 lines about several files in one folder)", []Change{
		{Kind: ChangeFileNotCarried, Field: oldBackupsDir, Count: 5, Old: "a.txt"},
		{Kind: ChangeFileNotCarried, Field: oldBackupsDir, Count: 5, Old: "b.txt"}}},
}

var (
	tabBackground    = Place{Kind: PlaceTab, Name: "Apps", Dashboard: "Home", Tab: "Apps", Part: PartBackground}
	folderBackground = Place{Kind: KindFolder, Name: "Tools", Dashboard: "Home", Tab: "Apps", Part: PartBackground}
	dashBackground   = Place{Kind: PlaceDashboard, Name: "Home", Dashboard: "Home", Part: PartBackground}
)

func TestEveryMergedLineAsTheReaderSeesIt(t *testing.T) {
	for _, l := range everyMergedLine {
		items := alikeAsOne(l.cs)
		if len(items) != 1 {
			t.Errorf("%s: %d lines, want one", l.name, len(items))
			continue
		}
		w := sentenceOf(items[0].Words)
		w = strings.ReplaceAll(strings.ReplaceAll(w, BackupMomentMark, "30 Nov 2025, 06:00:00"), MomentMark, "1 Dec 2025, 06:00")
		for _, bad := range append(notInALine, "Details name it", " here;", "each of the 2 tiles") {
			if strings.Contains(w, bad) && !(bad == "each of the 2 tiles" && strings.Contains(l.name, "named alike")) {
				t.Errorf("%s: %q shows %q", l.name, w, bad)
			}
		}
		if strings.Contains(w, "Nothing to do. This happened") {
			t.Errorf("%s: the count comes after Nothing to do: %q", l.name, w)
		}
		if strings.Contains(w, "This happened") != strings.HasPrefix(l.name, "the last resort") {
			t.Errorf("%s: the last resort where a kind has words for several, or none where it hasn't: %q", l.name, w)
		}
		class := "nothing to do"
		if items[0].LookAt {
			class = "look at"
		}
		t.Logf("LINE %s [%s]: %s", l.name, class, w)
	}
}

// Controller, 2026-12-06 (Q1): the admin's notice when the "HOPS is updating" page couldn't read the saved port.
func TestTheStartPageNoticeAsTheReaderSeesIt(t *testing.T) {
	for _, f := range []struct {
		name       string
		page, hops StartPageWhere
	}{
		{"the page on HOPS's own address", StartPageWhere{9000, "all"}, StartPageWhere{9000, "all"}},
		{"the page on another port", StartPageWhere{8080, "all"}, StartPageWhere{9000, "all"}},
		{"the page for this computer only, HOPS for every device", StartPageWhere{9000, "local"}, StartPageWhere{9000, "all"}},
		{"the page for every device, HOPS for this computer only", StartPageWhere{9000, "all"}, StartPageWhere{9000, "local"}},
		{"the page on another port and Listen on", StartPageWhere{8080, "all"}, StartPageWhere{9000, "local"}},
		{"the page on another port and Listen on, the page for this computer only", StartPageWhere{8080, "local"}, StartPageWhere{9000, "all"}},
	} {
		n := Shown(NewNotice{Kind: StartPagePortKind, Subject: StartPagePortSubject(f.page, f.hops), At: 1764568800000, Detail: "why"})
		if !n.Known || !n.Info {
			t.Fatalf("%+v", n)
		}
		t.Logf("NOTICE start-page-port (%s) [information]: %s", f.name, strings.ReplaceAll(sentenceOf(n.Words), MomentMark, "1 Dec 2025, 06:00"))
	}
	// Review 3.6c list r4, R4-2/R4-8: the form for a subject it can't read (a damaged row) is in the list too.
	n := Shown(NewNotice{Kind: StartPagePortKind, Subject: "9000", At: 1764568800000, Detail: "why"})
	if !n.Known || !n.Info {
		t.Fatalf("%+v", n)
	}
	t.Logf("NOTICE start-page-port (a subject it can't read) [information]: %s", strings.ReplaceAll(sentenceOf(n.Words), MomentMark, "1 Dec 2025, 06:00"))
}
