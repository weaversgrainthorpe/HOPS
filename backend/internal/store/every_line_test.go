package store

import (
	"regexp"
	"strings"
	"testing"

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

// everyLine is one fixture per kind, then the variants a reason words differently.
var everyLine = []struct {
	name string
	c    Change
}{
	// The document.
	{"hidden", Change{Kind: ChangeHidden, Place: tilePlace, Field: "iconBgColor", Reason: reasonNoIconOn}},
	{"leftovers", Change{Kind: ChangeLeftovers, Count: 3}},
	{"clamped", Change{Kind: ChangeClamped, Place: tilePlace, Field: "opacity", Old: 1.5, New: 1.0}},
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
	{"outside-removed", Change{Kind: ChangeOutsideRemoved, Place: tilePlace, Field: "icon", Reason: "not-found", ShowsNow: reasonGenericIcon}},
	{"outside-built-in", Change{Kind: ChangeOutsideBuiltIn, Place: tilePlace, Field: "icon"}},
	{"built-in-missing", Change{Kind: ChangeBuiltInMissing, Place: tilePlace, Field: "icon", Old: "fa:server", ShowsNow: reasonGenericIcon}},
	{"built-in-missing (background)", Change{Kind: ChangeBuiltInMissing, Place: dashPlace, Field: "value", Old: "/presets/old-sky.jpg", ShowsNow: reasonBehind}},
	{"unknown-value", Change{Kind: ChangeUnknownValue, Place: tilePlace, Field: "openMode", Old: "sideways"}},
	{"unknown-value (read as before)", Change{Kind: ChangeUnknownValue, Place: tilePlace, Field: "openMode", Old: "sideways", Reason: reasonReadOpen}},
	{"script-no-computer (3.2-dev only)", Change{Kind: ChangeScriptNoComputer, Place: Place{Kind: KindScript, Name: "Back up", Dashboard: "Home", Tab: "Apps"}}},
	{"no-address", Change{Kind: ChangeNoAddress, Place: tilePlace}},
	{"address-has-key", Change{Kind: ChangeAddressHasKey, Place: tilePlace, Field: "url"}},
	{"old-name", Change{Kind: ChangeOldName, Place: tilePlace, Field: "iconUrl"}},
	{"unknown-field", Change{Kind: ChangeUnknownField, Place: tilePlace, Field: "sparkle"}},
	{"address-given", Change{Kind: ChangeAddressGiven, Place: dashPlace, New: "/home"}},
	{"address-given (taken)", Change{Kind: ChangeAddressGiven, Place: dashPlace, New: "/home-2", Reason: reasonAddressTaken}},
	{"address-given (taken again)", Change{Kind: ChangeAddressGiven, Place: dashPlace, New: "/home-2", Reason: reasonAddressTakenAgain}},
	{"no-dashboards", Change{Kind: ChangeNoDashboards}},
	{"renamed", Change{Kind: ChangeRenamed, Place: tilePlace}},
	{"size-set", Change{Kind: ChangeSizeSet, Place: tilePlace, Field: "size", Old: "huge"}},
	{"v2-setting", Change{Kind: ChangeV2Setting, Field: "searchHotkey", Old: "k"}},
	{"folder-grown", Change{Kind: ChangeFolderGrown, Place: folderPlace, Old: "4×2", New: "4×3", Moved: []MovedItem{{Name: "Router"}, {Name: "Printer"}}}},
	{"inner-closed", Change{Kind: ChangeInnerClosed, Count: 2}},
	{"text-colour-cleared", Change{Kind: ChangeTextColourCleared, Count: 3}},
	// The old tables.
	{"setting-default", Change{Kind: ChangeSettingDefault, Field: "upload.max_bytes_icon", Old: "8388608", New: "2097152"}},
	{"settings-at-default", Change{Kind: ChangeSettingsAtDefault, Count: 23, New: 2, Old: true}},
	{"setting-clamped", Change{Kind: ChangeSettingClamped, Field: "status.check_interval_minutes", Old: "0", New: "1"}},
	{"setting-dropped (unreadable)", Change{Kind: ChangeSettingDropped, Field: "status.check_timeout_seconds", Old: "soon", Reason: reasonUnreadable}},
	{"setting-dropped (unknown)", Change{Kind: ChangeSettingDropped, Field: "sparkle.level", Old: "3", Reason: reasonUnknownSetting}},
	{"setting-dropped (same network)", Change{Kind: ChangeSettingDropped, Field: settings.KeyProxyTrustedCIDRs, Old: "10.0.0.0/8", Reason: reasonSameNetwork}},
	{"setting-dropped (syslog unusable, 3.2-dev only)", Change{Kind: ChangeSettingDropped, Field: settings.KeySyslogServer, Old: "x", Reason: reasonSyslogUnusable}},
	{"setting-dropped (syslog off, 3.2-dev only)", Change{Kind: ChangeSettingDropped, Field: settings.KeySyslogServer, Old: "x", Reason: reasonSyslogOff}},
	{"setting-dropped (test build, 3.2-dev only)", Change{Kind: ChangeSettingDropped, Field: testBuildHelpersAddress, Reason: reasonTestBuildAddress}},
	{"backup-number", Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "10", New: "10"}},
	{"backup-number (by age)", Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "10", New: "10", Count: 30}},
	{"backup-number (capped)", Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "5000", New: "1000"}},
	{"backup-number (unreadable)", Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "10", New: "10", Reason: reasonUnreadable}},
	{"built-in-kept", Change{Kind: ChangeBuiltInKept, Field: "icon_categories", Old: "Network", New: "My network"}},
	{"category-renamed", Change{Kind: ChangeCategoryRenamed, Field: IconCategories, Old: "Media", New: "Media (yours)", Reason: reasonNameBuiltIn}},
	{"entry-merged", Change{Kind: ChangeEntryMerged, Field: "icons", Old: "router copy", New: "router"}},
	{"entry-dropped (second admin)", Change{Kind: ChangeEntryDropped, Field: "users", Old: "helper", Reason: reasonSecondAdmin}},
	{"entry-dropped (secret key)", Change{Kind: ChangeEntryDropped, Field: "server_secrets", Reason: reasonUnreadable}},
	{"entry-dropped (detector)", Change{Kind: ChangeEntryDropped, Field: "user_detectors", Old: "Media box", Reason: reasonUnreadable}},
	{"entry-dropped (too many detectors)", Change{Kind: ChangeEntryDropped, Field: "user_detectors", Old: "Media box", Reason: reasonTooMany}},
	{"entry-dropped (category, no name)", Change{Kind: ChangeEntryDropped, Field: "icon_categories", Reason: reasonNoName}},
	{"entry-dropped (icon gone)", Change{Kind: ChangeEntryDropped, Field: "icons", Old: "server", Reason: reasonBuiltInGone}},
	{"entry-dropped (unreadable)", Change{Kind: ChangeEntryDropped, Field: "icon_categories", Old: "Media", Reason: reasonUnreadable}},
	{"entry-fixed (date)", Change{Kind: ChangeEntryFixed, Field: "icons", Old: "router", Reason: reasonDateUnreadable}},
	{"entry-fixed (detector icon)", Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: "Media box", Reason: reasonIconUnknown}},
	{"entry-fixed (detector port)", Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: "Media box", Reason: reasonBadPort}},
	{"entry-fixed (detector built-in gone)", Change{Kind: ChangeEntryFixed, Field: "user_detectors", Old: "Media box", Reason: reasonBuiltInGone}},
	{"entry-fixed (name shortened)", Change{Kind: ChangeEntryFixed, Field: "icon_categories", Old: "Media", Reason: reasonNameShortened}},
	{"entry-fixed (icon colour)", Change{Kind: ChangeEntryFixed, Field: "icons", Old: "router", Reason: reasonColourUnreadable}},
	{"entry-fixed (picture colour)", Change{Kind: ChangeEntryFixed, Field: "icons", Old: "router", Reason: reasonPictureColour}},
	{"entry-fixed (to Uploads)", Change{Kind: ChangeEntryFixed, Field: "icons", Old: "router", Reason: reasonCategoryToUploads}},
	{"scans-cleared", Change{Kind: ChangeScansCleared, Count: 4}},
	{"not-carried (sessions)", Change{Kind: ChangeNotCarried, Field: "sessions", Count: 2}},
	{"not-carried (status)", Change{Kind: ChangeNotCarried, Field: "status_cache"}},
	{"notice-dropped", Change{Kind: ChangeNoticeDropped, Field: "something", Old: "Backups were tidied"}},
	{"old-table-missing", Change{Kind: ChangeOldTableMissing, Field: "icons"}},
	{"old-table-empty", Change{Kind: ChangeOldTableEmpty, Field: "app_settings"}},
	{"old-table-empty (icon categories)", Change{Kind: ChangeOldTableEmpty, Field: "icon_categories"}},
	{"old-table-missing (secret keys)", Change{Kind: ChangeOldTableMissing, Field: "server_secrets"}},
	{"no-admin", Change{Kind: ChangeNoAdmin}},
	{"status-fresh", Change{Kind: ChangeStatusFresh}},
	// The data folder.
	{"list-picture-missing", Change{Kind: ChangeListPictureMissing, Field: "icons", Old: "router"}},
	{"list-picture-merged", Change{Kind: ChangeListPictureMerged, Field: "icons", Old: "router 2", New: "router"}},
	{"list-picture-unusable", Change{Kind: ChangeListPictureUnusable, Field: "backgrounds", Old: "beach", Reason: reasonNotAPicture}},
	{"list-outside-copied", Change{Kind: ChangeListOutsideCopied, Field: "icons", Old: "router"}},
	{"list-outside-removed", Change{Kind: ChangeListOutsideRemoved, Field: "icons", Old: "router", Reason: "not-found"}},
	{"list-outside-built-in", Change{Kind: ChangeListOutsideBuiltIn, Field: "icons", Old: "router"}},
	{"picture-use-lost (detector)", Change{Kind: ChangePictureUseLost, Field: "detectors", Old: "Media box", Reason: reasonUnreadable}},
	{"picture-use-lost (category)", Change{Kind: ChangePictureUseLost, Field: IconCategories, Old: "Media", Reason: reasonUnreadable}},
	{"list-picture-from-data", Change{Kind: ChangeListPictureFromData, Field: "detectors", Old: "Media box", New: "Media box"}},
	{"file-not-kept", Change{Kind: ChangeFileNotKept, Field: "icons", Old: "notes.txt", Reason: reasonNotAPicture}},
	{"old-version-unusable", Change{Kind: ChangeOldVersionUnusable}},
	{"old-version-missing", Change{Kind: ChangeOldVersionMissing, Old: "router"}},
	{"old-versions-dropped", Change{Kind: ChangeOldVersionsDropped, Count: 3}},
	{"backup-pictures-unknown", Change{Kind: ChangeBackupPicturesUnknown, Reason: reasonNoRecord}},
	{"backup-picture-gone", Change{Kind: ChangeBackupPictureGone}},
	{"backup-not-recorded", Change{Kind: ChangeBackupNotRecorded, Count: 2}},
	{"backup-time", Change{Kind: ChangeBackupTime, Reason: reasonZoneUnknown}},
	{"file-not-carried", Change{Kind: ChangeFileNotCarried, Field: "icons", Count: 1}},
	{"notice-field-not-carried", Change{Kind: ChangeNoticeFieldNotCarried}},
	{"attic-list-damaged", Change{Kind: ChangeAtticListDamaged}},
	{"notices-damaged", Change{Kind: ChangeNoticesDamaged}},
	{"backup-picture-unsure", Change{Kind: ChangeBackupPictureUnsure, Count: 2}},
	{"category-merged", Change{Kind: ChangeCategoryMerged, Old: "Holidays", New: "Trips"}},
	{"old-notice-ended", Change{Kind: ChangeOldNoticeEnded, Field: noticeCeiling}},
	{"backgrounds-list-damaged", Change{Kind: ChangeBackgroundsListDamaged}},
	{"backup-unreadable", Change{Kind: ChangeBackupUnreadable}},
	{"backup-unchecked", Change{Kind: ChangeBackupUnchecked}},
	// The upgrade.
	{"old-file-not-removed", Change{Kind: ChangeOldFileNotRemoved, Old: "icons/router.png"}},
	{"copy-unchecked", Change{Kind: ChangeCopyUnchecked, Old: "icons/router.png", Reason: reasonCopyMissing}},
	{"copy-unchecked (changed since)", Change{Kind: ChangeCopyUnchecked, Old: "icons/router.png", Reason: reasonChangedSince}},
	{"copy-not-removed", Change{Kind: ChangeCopyNotRemoved, Old: "pictures/.tmp-1", Reason: reasonThisStart}},
	{"space-not-given-back", Change{Kind: ChangeSpaceNotGivenBack, Reason: reasonDiskFull}},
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
		w := shownLine(l.c)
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
