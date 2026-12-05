package store

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// The old tables' changes (phase 2.2), as facts like the document's (convert_words.go): a kind, the old
// table or setting in Field, the values as data, a reason key; worded when shown (R4: a setting by its
// row's name, sizes in MB, lengths of time in the one wording, choices by their words; never a key or a
// table's name).
const (
	// ChangeSettingDefault: a setting at its old default now follows HOPS's (decision 6): Old the old
	// default, New today's (they differ: the ones that don't are counted in ChangeSettingsAtDefault).
	ChangeSettingDefault = "setting-default"
	// ChangeSettingsAtDefault: how many settings were at a default that hasn't changed, and now follow it.
	ChangeSettingsAtDefault = "settings-at-default"
	// ChangeSettingsKept: after settings moved to new defaults (ChangeSettingDefault), the ones the admin had changed
	// were kept (Count how many; owner, 2026-12-05: one line, only when there was such a setting).
	ChangeSettingsKept = "settings-kept"
	// ChangeSettingClamped: a number outside today's limits, brought inside them.
	ChangeSettingClamped = "setting-clamped"
	// ChangeSettingDropped: a setting not kept (Reason: why).
	ChangeSettingDropped = "setting-dropped"
	// ChangeSettingMoved: an old setting now kept as another (Field the old key, New the new key).
	ChangeSettingMoved = "setting-moved"
	// ChangeBackupNumber: 3.0 and 3.1's three backup settings became one, Number of backups kept (Task 172; owner,
	// 2026-12-05: a line of the upgrade's list); New the number in effect. The first clean-up after it waits a day
	// (OldConverted.BackupSettingsMoved).
	ChangeBackupNumber = "backup-number"
	// ChangeBuiltInKept: a built-in icon or category the admin had changed, kept with the changes (Field the
	// old table, Old HOPS's name, New the name it has).
	ChangeBuiltInKept = "built-in-kept"
	// ChangeCategoryRenamed: a category of yours renamed because a built-in category or another of yours has its
	// name (Field the list, Old its name, New the name it has now; Reason: reasonNameBuiltIn or reasonNameTwice).
	ChangeCategoryRenamed = "category-renamed"
	// ChangeEntryMerged: a second old entry for the same built-in icon, merged into the first (Old its
	// name, New the first's).
	ChangeEntryMerged = "entry-merged"
	// ChangeEntryDropped: an old entry (Field its table) that couldn't be kept (Reason: why).
	ChangeEntryDropped = "entry-dropped"
	// ChangeEntryFixed: an old entry kept with a value it held left out or changed (Reason: which).
	ChangeEntryFixed = "entry-fixed"
	// ChangeScansCleared: Discovery's earlier scans cleared (decision 8; Count how many).
	ChangeScansCleared = "scans-cleared"
	// ChangeNotCarried: what an old table held and HOPS works out again (Field the table, Count its rows).
	ChangeNotCarried = "not-carried"
	// ChangeNoticeDropped: a notice still showing, not carried (Field which; Old what it said).
	ChangeNoticeDropped = "notice-dropped"
	// ChangeOldTableMissing: a table that release always has wasn't there (Field the table).
	ChangeOldTableMissing = "old-table-missing"
	// ChangeOldTableEmpty: a table HOPS always fills was empty (Field the table).
	ChangeOldTableEmpty = "old-table-empty"
	// ChangeNoAdmin: no admin sign-in could be kept.
	ChangeNoAdmin = "no-admin"
	// ChangeStatusFresh: the old status results aren't carried; checks start again (owner, 2026-11-29, NC1).
	ChangeStatusFresh = "status-fresh"
)

// The reasons of this file's changes.
const (
	reasonSyslogOff        = "syslog-off"
	reasonUnknownSetting   = "unknown-setting"
	reasonOutOfRange       = "out-of-range"
	reasonNoLongerUsed     = "no-longer-used"
	reasonSameNetwork      = "same-network"
	reasonSecondAdmin      = "second-admin"
	reasonNoName           = "no-name"
	reasonNameShortened    = "name-shortened"
	reasonIconUnknown      = "icon-unknown"
	reasonBuiltInGone      = "built-in-gone"
	reasonBuiltInNowYours  = "built-in-now-yours"
	reasonColourUnreadable = "colour-unreadable"
	reasonTooMany          = "too-many"
	reasonConfidence       = "confidence"
	reasonCategoryUnknown  = "category-unknown"
	reasonBadPort          = "bad-port"
	reasonFaviconGone      = "favicon-gone"
	reasonBaseUnknown      = "base-unknown"
	reasonEmptySignature   = "empty-signature"
	reasonSyslogUnusable   = "syslog-unusable"
	reasonTestBuildAddress = "test-build-address"
	reasonDateUnreadable   = "date-unreadable"
	reasonNameBuiltIn      = "name-built-in"
	reasonNameTwice        = "name-twice"
)

// oldEntryWords names an old table's entry: "the icon", "the detector".
var oldEntryWords = map[string]string{
	"users": "the user name", "server_secrets": "HOPS's secret key", "icon_categories": "the icon category",
	"icons": "the icon", "user_detectors": "the detector",
	"background_categories": "the background category", "backgrounds": "the background",
}

// settingLabel is a setting as its row names it, in quotes; a key HOPS doesn't know reads as itself.
func settingLabel(key string) string {
	if l := settingLabels[key]; l != "" {
		return `"` + l + `"`
	}
	if l := retiredSettingLabels[key]; l != "" {
		return `"` + l + `"`
	}
	return quotedText(key)
}

// mbWords is a byte count as the Settings page shows it.
func mbWords(b int) string {
	if b%settings.MB == 0 {
		return strconv.Itoa(b/settings.MB) + " MB"
	}
	return strconv.FormatFloat(float64(b)/float64(settings.MB), 'f', 1, 64) + " MB"
}

// settingValueWords is a setting's stored value as its row shows it.
func settingValueWords(key string, v any) string {
	s := strings.TrimSpace(textOf(v))
	if s == "" {
		if key == settings.KeyTimeZone {
			return "the zone of the computer HOPS runs on"
		}
		return "none"
	}
	d, known := definitionFor(key)
	if !known {
		if _, retired := retiredSettingLabels[key]; retired {
			d = settings.Definition{Type: "int"}
		} else {
			return quotedText(s)
		}
	}
	n, numErr := strconv.Atoi(s)
	switch d.Type {
	case "bytes":
		if numErr == nil {
			return mbWords(n)
		}
	case "duration_seconds", "duration_minutes", "duration_hours":
		if numErr == nil && n == 0 && d.ZeroOff {
			return "Off"
		}
		unit := map[string]time.Duration{"duration_seconds": time.Second, "duration_minutes": time.Minute,
			"duration_hours": time.Hour}[d.Type]
		if numErr == nil && n >= 0 {
			return hopstime.DurationWords(time.Duration(n) * unit)
		}
	case "bool":
		switch strings.ToLower(s) {
		case "true":
			return "On"
		case "false":
			return "Off"
		}
	case "enum", "log_level":
		if w := settingChoiceWords[key][strings.ToLower(s)]; w != "" {
			return w
		}
	case "int":
		if numErr == nil {
			return strconv.Itoa(n)
		}
	}
	return quotedText(s)
}

// newAdminWords: with no admin account kept, the start-up upgrade (phase 2.4) makes one as a fresh install does
// today (database.go's runMigrations: admin/admin, a new password asked for at the first sign-in; controller,
// 2026-11-29, F7(d)). Phase 2.2 only says so; 2.4 makes the row in the same transaction.
const newAdminWords = "sign in with the user name admin and the password admin, and HOPS asks you to choose a new password"

// missingTableWords: what a missing table that its release always has means now (F1).
var missingTableWords = map[string]string{
	"users":             "The admin account's table wasn't in the old data, so HOPS made a new admin account: " + newAdminWords,
	"app_settings":      "The settings table wasn't in the old data, so every setting follows HOPS's default",
	"icon_categories":   "The icon categories' table wasn't in the old data, so none of yours were carried",
	"icons":             "The icons' table wasn't in the old data, so none of your icons were carried",
	"user_detectors":    "Your Discovery detectors' table wasn't in the old data, so none were carried",
	"server_secrets":    "HOPS's secret keys weren't in the old data, so HOPS makes new ones",
	"settings_once":     "The record of HOPS's one-time steps wasn't in the old data, so none were carried",
	"dismissed_notices": "The list of notices you had dismissed wasn't in the old data, so an earlier notice may be listed here",
}

// oldWords words this file's kinds; false for a kind that isn't one of them.
func oldWords(c Change) (string, bool) {
	entry := oldEntryWords[c.Field]
	if entry == "" {
		entry = "an entry"
	}
	named := func() string {
		if w := releasedOnceIDs[textOf(c.Old)]; c.Field == "settings_once" && w != "" {
			return "the record of " + w // a one-time step by what it did, never its id (R4)
		}
		if n := textOf(c.Old); n != "" {
			return entry + " " + quotedText(n)
		}
		return entry
	}
	switch c.Kind {
	case ChangeSettingDefault:
		return settingLabel(c.Field) + " was at its old default (" + settingValueWords(c.Field, c.Old) +
			"), so it now follows HOPS's default, " + settingValueWords(c.Field, c.New), true
	case ChangeSettingsAtDefault:
		return fmt.Sprintf("%s at HOPS's default now %s it, so a later release's better default reaches %s",
			countOf(c.Count, "setting"), map[bool]string{true: "follows", false: "follow"}[c.Count == 1],
			map[bool]string{true: "it", false: "them"}[c.Count == 1]), true
	case ChangeSettingsKept:
		return "Settings you had changed yourself were left as they were", true
	case ChangeSettingClamped:
		return settingLabel(c.Field) + " was " + settingValueWords(c.Field, c.Old) + ", outside what HOPS allows, so it is now " +
			settingValueWords(c.Field, c.New), true
	case ChangeBackupNumber:
		n := settingValueWords(settings.KeyBackupCount, c.New)
		return "HOPS now keeps one number for backups, " + settingLabel(settings.KeyBackupCount) + " (" + n + "), instead of " +
			"the three backup settings it had: it keeps every backup you pin, plus your newest " + n + " others. Change it " +
			"in Settings › Global settings › Backups", true
	case ChangeSettingMoved:
		return settingLabel(c.Field) + " (" + settingValueWords(c.Field, c.Old) + ") is now " + settingLabel(textOf(c.New)), true
	case ChangeSettingDropped:
		what := settingLabel(c.Field)
		if c.Old != nil && textOf(c.Old) != "" && c.Field != settings.KeySyslogCertificate {
			what += " (" + settingValueWords(c.Field, c.Old) + ")"
		}
		switch c.Reason {
		case reasonSyslogUnusable:
			return "The syslog server " + quotedText(textOf(c.Old)) + " couldn't be used, so logs are no longer sent to a syslog server; its other syslog " +
				"settings weren't kept either. Set it again in Settings › Global settings to send them", true
		case reasonTestBuildAddress:
			return "The address computers use to reach HOPS, from a test build, wasn't kept; it is set again when you add a computer", true
		case reasonSyslogOff:
			return what + " wasn't kept, because sending logs was off (it is on exactly when a server is set)", true
		case reasonUnknownSetting:
			return "a setting HOPS doesn't know, " + what + ", wasn't kept", true
		case reasonOutOfRange:
			return what + " was outside what HOPS allows, so it now follows HOPS's default", true
		case reasonNoLongerUsed:
			return what + " isn't a setting any more (\"Number of backups kept\" took its place), so it wasn't kept", true
		case reasonSameNetwork:
			return what + " is the same network as " + quotedText(textOf(c.New)) + ", so it wasn't kept twice", true
		}
		return what + " couldn't be read, so it now follows HOPS's default", true
	case ChangeBuiltInKept:
		w := map[string]string{"icons": "HOPS's icon ", "icon_categories": "HOPS's icon category ",
			"background_categories": "HOPS's background category "}[c.Field]
		if w == "" {
			w = "HOPS's own entry "
		}
		w += quotedText(textOf(c.Old)) + " was one you had changed, so your changes are kept"
		if n := textOf(c.New); n != "" && n != textOf(c.Old) {
			w += " (you named it " + quotedText(n) + ")"
		}
		return w, true
	case ChangeCategoryRenamed:
		what, where := categoryListWords[c.Field]+" category", categoryPage(c.Field)
		why := "HOPS has a built-in " + what + " with that name"
		if c.Reason == reasonNameTwice {
			why = "another of your " + categoryListWords[c.Field] + " categories has that name"
		}
		return "Your " + what + " " + quotedText(textOf(c.Old)) + " is now called " + quotedText(textOf(c.New)) + ", because " + why +
			". To rename it, click Manage categories on " + where + ", then its Edit…", true
	case ChangeEntryMerged:
		return named() + " was a second entry for the same built-in icon as " + quotedText(textOf(c.New)) +
			", so HOPS keeps that one", true
	case ChangeEntryDropped:
		if c.Reason == reasonSecondAdmin {
			return "The second user name " + quotedText(textOf(c.Old)) + " wasn't kept: HOPS has one admin", true
		}
		why := map[string]string{
			reasonNoName:      "it had no name",
			reasonIconUnknown: "its icon isn't one this HOPS has",
			reasonBuiltInGone: "it is a built-in this HOPS no longer has",
			reasonTooMany:     fmt.Sprintf("HOPS keeps at most %d detectors of your own", maxDetectorsOfYours),
		}[c.Reason]
		if why == "" {
			why = "it couldn't be read"
		}
		return upperFirst(named()) + " wasn't kept, because " + why, true
	case ChangeEntryFixed:
		why := map[string]string{
			reasonNameShortened:     "its name was too long, so it was shortened",
			reasonIconUnknown:       "its icon isn't one this HOPS has, so it shows HOPS's generic icon",
			reasonBuiltInNowYours:   "it was a built-in this HOPS no longer has, so it is now one of yours",
			reasonColourUnreadable:  "its colour couldn't be read, so it was removed",
			reasonConfidence:        "its confidence isn't one HOPS knows, so it is Medium",
			reasonCategoryUnknown:   "its category isn't there any more, so it is in Other",
			reasonBadPort:           "one of its ports isn't a port (1 to 65535) or is listed twice, so it was left out",
			reasonFaviconGone:       "HOPS no longer matches by a page's own icon, so those signatures were left out",
			reasonBuiltInGone:       "it is your copy of a built-in this HOPS no longer has; it is kept, marked out of date",
			reasonEmptySignature:    "one of its signatures was empty, so it was left out",
			reasonDateUnreadable:    "its date couldn't be read, so it is the date of the upgrade",
			reasonPictureColour:     "its colour wasn't kept: a colour applies only to HOPS's own icons, not a picture",
			reasonCategoryToUploads: "its category isn't there any more, so it is in Uploads",
			reasonBaseUnknown:       "HOPS doesn't know which version of the built-in you changed, so it is marked out of date: compare it with HOPS's own",
		}[c.Reason]
		if why == "" {
			why = "a value it held couldn't be read, so it was left out"
		}
		return upperFirst(named()) + ": " + why, true
	case ChangeScansCleared:
		return "Discovery's earlier scans were cleared; scan again", true
	case ChangeNotCarried:
		switch c.Field {
		case "sessions":
			if c.Count == 1 {
				return "1 signed-in browser was signed out by the upgrade; sign in again on it", true
			}
			return fmt.Sprintf("%d signed-in browsers were signed out by the upgrade; sign in again on each one", c.Count), true
		}
		return "HOPS's old record of " + oldTableWords[c.Field] + " wasn't kept; HOPS works it out again", true
	case ChangeNoticeDropped:
		if c.Field == uploadMoveNotice {
			return "A notice you hadn't dismissed: HOPS 3.0 moved your upload limits to its new defaults (" +
				trunc(textOf(c.Old)) + "). Limits you had changed yourself were left as they were", true
		}
		return "A notice you hadn't dismissed wasn't kept: " + quotedText(textOf(c.Old)), true
	case ChangeOldTableMissing:
		if w := missingTableWords[c.Field]; w != "" {
			return w, true
		}
		return "HOPS's old table of " + oldTableWords[c.Field] + " wasn't in the old data, so nothing from it was carried", true
	case ChangeOldTableEmpty:
		return "HOPS's old table of " + oldTableWords[c.Field] + " was empty, which it never normally is; " +
			"what it would hold now follows HOPS's defaults", true
	case ChangeStatusFresh:
		return "Status checks start again after the upgrade; Dead links counts from now", true
	case ChangeNoAdmin:
		return "There was no admin account in the old data that HOPS could keep, so HOPS made a new one: " + newAdminWords, true
	}
	return "", false
}

// categoryPage is the Settings page whose Manage categories holds list's categories.
func categoryPage(list string) string {
	switch list {
	case IconCategories:
		return "Settings › Icons"
	case BackgroundCategories:
		return "Settings › Backgrounds"
	case DiscoveryCategories:
		return "Settings › Discovery › Detectors"
	}
	return "its Settings page"
}
