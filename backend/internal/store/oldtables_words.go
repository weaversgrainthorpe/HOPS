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
	// ChangeSettingsAtDefault: the one settings line (owner, 2026-12-05, line 2): Count how many settings were at a
	// default that hasn't changed and now follow it; New how many the admin had changed, kept as they were; Old
	// whether other lines of the list name settings.
	ChangeSettingsAtDefault = "settings-at-default"
	// ChangeSettingClamped: a number outside today's limits, brought inside them.
	ChangeSettingClamped = "setting-clamped"
	// ChangeSettingDropped: a setting not kept (Reason: why).
	ChangeSettingDropped = "setting-dropped"
	// ChangeBackupNumber: 3.0 and 3.1's three backup settings became one, Number of backups kept (Task 172; owner,
	// 2026-12-05: a line of the upgrade's list, the number "what it actually had"): New the number in effect, Old the
	// number the older HOPS kept, Count the days it also kept backups for (0: none), Reason unreadable when "Always
	// keep the newest" couldn't be read. The first clean-up after it waits a day (OldConverted.BackupSettingsMoved).
	ChangeBackupNumber = "backup-number"
	// ChangeBuiltInKept: a built-in icon or category the admin had changed, kept with the changes (Field the
	// old table, Old HOPS's name, New the name it has).
	ChangeBuiltInKept = "built-in-kept"
	// ChangeCategoryRenamed: a category of yours renamed because a built-in category or another of yours has its
	// name (Field the list, Old its name, New the name it has now; Reason: reasonNameBuiltIn, reasonNameTwice or, when only
	// capital letters differ, reasonNameTwiceCase).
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
	reasonNameTwiceCase    = "name-twice-case" // another of yours has the name with other capital letters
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
// 2026-11-29, F7(d)). Phase 2.2 only says so; 2.4 makes the row in the same transaction. The reader sees the list
// only once signed in, so it says what HOPS did and how to sign in from now on (review L8).
const newAdminWords = "so HOPS made a new one, named admin, and asked you to choose its password when you first signed " +
	"in. To sign in from now on: use the user name admin, with the password you chose"

// missingTableWords: what a missing table that its release always has means now, for the reader (F1; R29).
var missingTableWords = map[string]string{
	"users": "Signing in: your old data had no admin account, " + newAdminWords,
	"app_settings": "Settings: your old data had no settings, so every setting has HOPS's default. To set yours: " +
		"Settings › Global settings",
	"icon_categories": "Icons: your old data had no icon categories, so none of yours were carried. To make them " +
		"again: Settings › Icons, click Manage categories",
	"icons": "Icons: your old data had no icons list, so none of your icons were carried. To add them again: " +
		"Settings › Icons, click Upload icons",
	"user_detectors": "Discovery: your old data had no detectors list, so none of yours were carried. To make them " +
		"again: Settings › Discovery › Detectors, click Add detector",
	"server_secrets": "Signing in: your old data had none of HOPS's own security keys, so HOPS made new ones. You may " +
		"have to sign in again. Nothing else to do",
	"settings_once": "Settings: your old data had no record of HOPS's one-time steps, so HOPS takes them again where " +
		"they still apply. " + nothingToDo,
	"dismissed_notices": "Settings: your old data had no record of the notices you had dismissed, so an earlier one " +
		"may be shown again; dismiss it again. Nothing else to do",
}

// listArea is where a list's entries are, as the reader finds them: the line's first words.
func listArea(table string) string {
	switch table {
	case "icons", IconCategories:
		return "Icons"
	case "backgrounds", BackgroundCategories:
		return "Backgrounds"
	case "user_detectors", "detectors", DiscoveryCategories:
		return "Discovery"
	case "users", "server_secrets", "sessions":
		return "Signing in"
	case "app_settings", "settings_once", "dismissed_notices":
		return "Settings"
	case "status_cache", "status_failing":
		return "Status checks"
	case "scans":
		return "Discovery"
	}
	return "HOPS's data"
}

// detectorEdit is how to open a detector of yours: `Settings › Discovery › Detectors, click Edit… on "Mine"`.
func detectorEdit(name string) string {
	return "Settings › Discovery › Detectors, click Edit… on " + quotedText(nameOr(name))
}

// manageCategories is how to open a category list's Manage categories.
func manageCategories(list string) string {
	return categoryPage(list) + ", click Manage categories"
}

// globalSetting is how to change a setting: "on Settings › Global settings, find "Largest icon", change it, and click
// Save".
func globalSetting(key string) string {
	return "on Settings › Global settings, find " + settingLabel(key) + ", change it, and click Save"
}

// backupNumberHow is how to change Number of backups kept (owner, 2026-12-05, line 1).
const backupNumberHow = "Settings › Global settings › Backups › Number of backups kept, change it, and click Save"

// backupNumberWords is the backups line (owner, 2026-12-05, line 1: "much better"; the number "what it actually had"):
// New the number now, Old what the older HOPS kept by number, Count the days "Also keep every backup newer than" kept
// as well (0: none), Reason unreadable when "Always keep the newest" couldn't be read.
func backupNumberWords(c Change) string {
	n := numberOf(c.New)
	before := numberOf(c.Old)
	w := "Backups: HOPS 3.2 has one setting for how many backups it keeps, instead of three. "
	if c.Reason == reasonUnreadable {
		return w + "Your old " + settingLabel(oldKeyBackupKeepCount) + " couldn't be read, so yours is now " + CountText(n) +
			", the old default: HOPS keeps your newest " + CountText(n) + " backups, plus every one you pin. To keep more or " +
			"fewer: " + backupNumberHow
	}
	w += "Yours is now " + CountText(n) + ": HOPS keeps your newest " + CountText(n) + " backups, plus every one you pin. "
	switch {
	case c.Count > 0:
		// Review L12: when the deleting starts (the first clean-up waits a day: once_done first-cleanup-wait), and
		// that pinned ones are kept.
		return w + "Before, it kept your newest " + CountText(before) + " and also every backup newer than " +
			hopstime.DurationWords(time.Duration(c.Count)*24*time.Hour) + "; HOPS 3.2 doesn't keep backups by age, so from " +
			"a day after the upgrade its automatic clean-ups delete the older ones that aren't pinned, beyond your newest " +
			CountText(n) + ". To keep a backup: Settings › Backups, click its pin. To keep more: " + backupNumberHow
	case before > n:
		// Only from data no released HOPS wrote: 3.0 and 3.1 kept at most 100 by number.
		return w + "Before, it kept your newest " + CountText(before) + ". To keep more: " + backupNumberHow
	case before < n:
		// Brought up to the setting's least (review L11): "To keep fewer" can't be done, so the line asks nothing.
		was := "your newest " + CountText(before)
		if before == 0 {
			was = "none by number"
		}
		return w + "Before, it kept " + was + "; HOPS keeps at least " + CountText(n) + ". " + nothingToDo + ". To keep more: " +
			backupNumberHow
	}
	return w + "That is what it kept before. " + nothingToDo + ". To keep more or fewer: " + backupNumberHow
}

// numberOf is a stored number (text or number) as an int; 0 for none.
func numberOf(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case float64:
		return int(t)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(t))
		return n
	}
	return 0
}

// settingsLineWords is the one settings line (owner, 2026-12-05, line 2: "just as long as it is clear it is just
// informational and no action needs to be taken"): Count the settings at a default that hasn't changed, New how many
// the admin had changed and were kept as set, Old whether other lines of the list name settings.
func settingsLineWords(c Change) string {
	w := "Settings: nothing changed."
	if b, _ := c.Old.(bool); b {
		w = "Settings: apart from the settings named in other lines of this list, nothing changed."
	}
	switch {
	case c.Count == 1:
		w += " The 1 setting you had never changed keeps its value, and a later HOPS can now improve it for you."
	case c.Count > 1:
		w += " The " + CountText(c.Count) + " settings you had never changed keep their values, and a later HOPS can now " +
			"improve them for you."
	}
	if numberOf(c.New) > 0 {
		w += " The settings you had changed are kept as you set them."
	}
	return w + " " + nothingToDo
}

// oldWords words this file's kinds; false for a kind that isn't one of them.
func oldWords(c Change) (string, bool) {
	entry := oldEntryWords[c.Field]
	if entry == "" {
		entry = "an entry"
	}
	area := listArea(c.Field)
	name := quotedText(nameOr(textOf(c.Old)))
	named := func() string {
		if w := releasedOnceIDs[textOf(c.Old)]; c.Field == "settings_once" && w != "" {
			return "the record of " + w // a one-time step by what it did, never its id (R4)
		}
		if c.Field == "server_secrets" {
			return "one of HOPS's own security keys" // never its name (R29)
		}
		if n := textOf(c.Old); n != "" {
			return entry + " " + quotedText(n)
		}
		return entry
	}
	switch c.Kind {
	case ChangeSettingDefault:
		return "Settings: " + settingLabel(c.Field) + " was at the old default, " + settingValueWords(c.Field, c.Old) +
			", so it now has HOPS 3.2's default, " + settingValueWords(c.Field, c.New) + ". To change it: " +
			globalSetting(c.Field), true
	case ChangeSettingsAtDefault:
		return settingsLineWords(c), true
	case ChangeSettingClamped:
		return "Settings: " + settingLabel(c.Field) + " was " + settingValueWords(c.Field, c.Old) + ", outside what HOPS 3.2 " +
			"allows, so it is now " + settingValueWords(c.Field, c.New) + ". To change it: " + globalSetting(c.Field), true
	case ChangeBackupNumber:
		return backupNumberWords(c), true
	case ChangeSettingDropped:
		def := ""
		if d, ok := definitionFor(c.Field); ok {
			def = settingValueWords(c.Field, d.Default)
		}
		switch c.Reason {
		case reasonSyslogUnusable:
			return "Settings: logs were sent to a syslog server HOPS 3.2 can't use, so they are no longer sent, and the " +
				"other syslog settings went back to their defaults. To send them again: " + globalSetting(settings.KeySyslogServer), true
		case reasonTestBuildAddress:
			return "Settings: the address computers use to reach HOPS came from a test build, so it wasn't kept; HOPS sets " +
				"it again when you add a computer on Settings › Helpers. " + nothingToDo, true
		case reasonSyslogOff:
			return "Settings: " + settingLabel(c.Field) + " for sending logs was filled in, but sending logs was off, so it " +
				"wasn't kept. Logs still aren't sent anywhere. " + nothingToDo, true
		case reasonUnknownSetting:
			return "Settings: your old data held a setting HOPS 3.2 doesn't know, so it wasn't kept. Nothing you see has " +
				"changed. " + nothingToDo, true
		case reasonOutOfRange:
			return "Settings: " + settingLabel(c.Field) + " was outside what HOPS 3.2 allows, so it now has HOPS's default, " +
				def + ". To change it: " + globalSetting(c.Field), true
		case reasonSameNetwork:
			return "Settings: " + settingLabel(c.Field) + " named the same network twice, so it is kept once. Nothing you " +
				"see has changed. " + nothingToDo, true
		}
		if c.Field == settings.KeySyslogCertificate || def == "" {
			return "Settings: " + settingLabel(c.Field) + " held something HOPS couldn't read, so it wasn't kept. To set it " +
				"again: " + globalSetting(c.Field), true
		}
		return "Settings: " + settingLabel(c.Field) + " held a value HOPS couldn't read, so it now has HOPS's default, " + def +
			". To change it: " + globalSetting(c.Field), true
	case ChangeBuiltInKept:
		w := map[string]string{"icons": "HOPS's built-in icon ", "icon_categories": "HOPS's built-in icon category ",
			"background_categories": "HOPS's built-in background category "}[c.Field]
		if w == "" {
			w = "a built-in "
		}
		w = area + ": " + w + name + " was one you had changed, so HOPS keeps your changed copy"
		if n := textOf(c.New); n != "" && n != textOf(c.Old) {
			w += " (you named it " + quotedText(n) + ")"
		}
		return w + ". " + nothingToDo, true
	case ChangeCategoryRenamed:
		// The name it clashed with, named (review 3.6c list r2, N3: "that name" could be read as the new one).
		what := categoryListWords[c.Field] + " category"
		why := "HOPS has a built-in " + what + " named " + quotedText(builtInCategoryName(c.Field, textOf(c.Old)))
		switch c.Reason {
		case reasonNameTwice:
			why = "another of your " + categoryListWords[c.Field] + " categories already has the name " + name
		case reasonNameTwiceCase:
			why = "another of your " + categoryListWords[c.Field] + " categories already has the name " + name +
				" with other capital letters"
		}
		return listArea(c.Field) + ": your " + what + " " + name + " is now called " + quotedText(textOf(c.New)) + ", because " +
			why + ". Everything in it stays in it. To rename it: " + manageCategories(c.Field) + ", then click Edit… beside it", true
	case ChangeEntryMerged:
		return area + ": your icon " + name + " was a second copy of the built-in icon " + quotedText(textOf(c.New)) +
			", so HOPS keeps one, " + quotedText(textOf(c.New)) + ". " + nothingToDo, true
	case ChangeEntryDropped:
		return entryDroppedWords(c, area, name, named), true
	case ChangeEntryFixed:
		return entryFixedWords(c, area, name, named), true
	case ChangeScansCleared:
		// Owner, 2026-12-05 (line 4, "yes, ok").
		scans := "the results of your " + CountText(c.Count) + " earlier scans were"
		if c.Count == 1 {
			scans = "the results of your earlier scan were"
		}
		return "Discovery: " + scans + " cleared, because HOPS 3.2 keeps scans differently. Your detectors, and the tiles " +
			"you added from scans, are unchanged. To see what's on your network again: Settings › Discovery, click New scan", true
	case ChangeNotCarried:
		if c.Field == "sessions" {
			// Owner, 2026-12-05 (line 5, "yes").
			return "Signing in: the upgrade signed everyone out once, which is why you had to sign in again. Your password " +
				"is unchanged. Any other browser or phone that was signed in to HOPS will ask you to sign in again too. " +
				"Nothing else to do", true
		}
		return listArea(c.Field) + ": HOPS's old record of " + oldTableWords[c.Field] + " wasn't kept; HOPS works it out " +
			"again by itself. " + nothingToDo, true
	case ChangeNoticeDropped:
		if c.Field == uploadMoveNotice {
			return "Settings: a notice you hadn't dismissed said that HOPS 3.0 moved your upload size limits to its new " +
				"defaults (" + trunc(textOf(c.Old)) + "), and left the limits you had changed yourself as they were. That " +
				"is still so; only the notice itself isn't kept. " + nothingToDo, true
		}
		return "Settings: a notice you hadn't dismissed wasn't kept: " + quotedText(textOf(c.Old)) + ". " + nothingToDo, true
	case ChangeOldTableMissing:
		if w := missingTableWords[c.Field]; w != "" {
			return w, true
		}
		return listArea(c.Field) + ": your old data had no " + oldTableWords[c.Field] + " at all, so none were carried. " +
			nothingToDo, true
	case ChangeOldTableEmpty:
		next := emptyTableNext[c.Field]
		if next == "" {
			next = nothingToDo
		}
		return listArea(c.Field) + ": your old data had no " + oldTableWords[c.Field] + ", which it normally always has, so " +
			"HOPS's defaults apply instead. " + next, true
	case ChangeStatusFresh:
		return "Status checks: HOPS 3.2 starts its status checks afresh, so each tile shows its state again after its first " +
			"check, and Dead links counts from the upgrade. " + nothingToDo, true
	case ChangeNoAdmin:
		return "Signing in: your old data had no admin account HOPS could keep, " + newAdminWords, true
	}
	return "", false
}

// emptyTableNext is what to do about a normally filled old table that was empty.
var emptyTableNext = map[string]string{
	"app_settings": "To set yours: Settings › Global settings",
}

// entryDroppedWords: an old entry that couldn't be kept.
func entryDroppedWords(c Change, area, name string, named func() string) string {
	switch {
	case c.Reason == reasonSecondAdmin:
		// Review L8: names the admin that was kept (New); an older stored line without it says "the first user name".
		admin := "the first user name"
		if a := textOf(c.New); a != "" {
			admin = "the user name " + quotedText(a)
			return "Signing in: your old data had a second user name, " + name + ", but HOPS has one admin, " + quotedText(a) +
				", so " + name + " wasn't kept. To sign in: use " + admin + ", with its password"
		}
		return "Signing in: your old data had a second user name, " + name + ", but HOPS has one admin, so it wasn't kept. " +
			"To sign in: use " + admin + ", with its password"
	case c.Field == "server_secrets":
		return "Signing in: HOPS couldn't read one of its own security keys from your old data, so it made a new one. " +
			"You may have to sign in again. Nothing else to do"
	case c.Field == "user_detectors" && c.Reason == reasonTooMany:
		return fmt.Sprintf("Discovery: your detector %s wasn't kept, because HOPS keeps at most %d detectors of your own. "+
			"To add it again after deleting another: Settings › Discovery › Detectors, click Add detector", name, maxDetectorsOfYours)
	case c.Field == "user_detectors" && c.Reason == reasonNoName:
		return "Discovery: one of your detectors had no name, so it wasn't kept. To make it again: Settings › Discovery › " +
			"Detectors, click Add detector"
	case c.Field == "user_detectors":
		return "Discovery: your detector " + name + " couldn't be read, so it wasn't kept. To make it again: Settings › " +
			"Discovery › Detectors, click Add detector"
	case c.Field == "icons" && c.Reason == reasonBuiltInGone:
		return "Icons: your changed copy of the built-in icon " + name + " is of one HOPS 3.2 no longer has, so it wasn't " +
			"kept. " + iconUsesWords
	case c.Field == "icons" && c.Reason == reasonIconUnknown:
		return "Icons: your icon " + name + " was a copy of an icon HOPS 3.2 doesn't have, so it wasn't kept. " + iconUsesWords
	case c.Field == "backgrounds" && c.Reason == reasonBuiltInGone:
		// Review L3: an entry of the old backgrounds list that was a built-in HOPS 3.2 doesn't have.
		return "Backgrounds: the built-in background " + name + " is one HOPS 3.2 no longer has, so it was removed from " +
			"your backgrounds. Anything that used it has its own line in this list. " + nothingToDo
	case c.Reason == reasonNoName:
		return area + ": " + entry(named()) + " with no name couldn't be kept. To make it again: " + manageCategories(listOf(c.Field))
	}
	return area + ": " + named() + " couldn't be read, so it wasn't kept. " + nothingToDo
}

// iconUsesWords: an icon that wasn't kept. Each tile, folder or tab that used it has its own line in this list,
// saying where it is and how to choose another (the document's conversion lists every built-in HOPS doesn't have,
// convert.go), so this line points there (review L17).
const iconUsesWords = "Anything that used it now shows its plain icon, and has its own line in this list saying where " +
	"it is. Nothing to do here"

// entry is "an icon category" for "the icon category".
func entry(w string) string { return "an " + strings.TrimPrefix(w, "the ") }

// listOf is the category list of an old table.
func listOf(table string) string {
	switch table {
	case BackgroundCategories:
		return BackgroundCategories
	case "user_detectors", DiscoveryCategories:
		return DiscoveryCategories
	}
	return IconCategories
}

// entryFixedWords: an old entry kept with a value left out or changed.
func entryFixedWords(c Change, area, name string, named func() string) string {
	switch c.Reason {
	case reasonDateUnreadable:
		return area + ": the date of " + named() + " couldn't be read, so it now shows the date of the upgrade. " + nothingToDo
	}
	if c.Field == "user_detectors" {
		edit := detectorEdit(textOf(c.Old))
		switch c.Reason {
		case reasonIconUnknown:
			return "Discovery: your detector " + name + " had an icon HOPS 3.2 doesn't have, so it now shows the plain icon. " +
				"To pick another: " + edit + ", choose an icon, and click Save"
		case reasonConfidence:
			return "Discovery: your detector " + name + " had a confidence HOPS doesn't know, so it is now Medium. To change " +
				"it: " + edit + ", choose a confidence, and click Save"
		case reasonCategoryUnknown:
			return "Discovery: your detector " + name + " was in a category that isn't there any more, so it is in Other. " +
				"To choose another: " + edit + ", choose a category, and click Save"
		case reasonBadPort:
			return "Discovery: your detector " + name + " listed a port that isn't a port (1 to 65535), or one twice, so " +
				"that one was left out. To check its ports: " + edit
		case reasonFaviconGone:
			return "Discovery: your detector " + name + " matched by a page's own icon, which HOPS no longer does, so those " +
				"parts were left out; it still matches by its other parts. To check it: " + edit
		case reasonEmptySignature:
			return "Discovery: your detector " + name + " had an empty part, which was left out; it finds the same things " +
				"as before. " + nothingToDo
		case reasonBuiltInGone:
			return "Discovery: your changed copy of the built-in detector " + name + " is of one HOPS 3.2 no longer has; it " +
				"is kept, marked out of date, and still finds what it found. " + nothingToDo
		case reasonBaseUnknown:
			return "Discovery: your changed copy of the built-in detector " + name + " doesn't say which version of the " +
				"built-in you changed, so it is marked out of date. To check it: " + edit
		}
	}
	list := listOf(c.Field)
	switch c.Reason {
	case reasonNameShortened:
		return area + ": " + named() + " had a name longer than HOPS takes, so it was shortened. To rename it: " +
			manageCategories(list) + ", then click Edit… beside it"
	case reasonIconUnknown:
		return area + ": your " + strings.TrimPrefix(named(), "the ") + " had an icon HOPS 3.2 doesn't have, so it now shows " +
			"none. To choose another: " + manageCategories(list) + ", then click Edit… beside it"
	case reasonBuiltInNowYours:
		return area + ": " + named() + " was a built-in one HOPS 3.2 no longer has, so it is now one of yours, with " +
			"everything in it. " + nothingToDo
	case reasonColourUnreadable:
		return area + ": your icon " + name + " had a colour HOPS couldn't read, so it now shows in its own colours. To " +
			"colour it: Settings › Icons, click Edit… beside it"
	case reasonPictureColour:
		return area + ": your icon " + name + " is a picture, and a colour applies only to HOPS's built-in icons, so its " +
			"colour wasn't kept. It looks the same. " + nothingToDo
	case reasonCategoryToUploads:
		page := "Settings › Icons"
		if c.Field == "backgrounds" {
			page = "Settings › Backgrounds"
		}
		return area + ": your " + strings.TrimPrefix(entryOf(c.Field), "the ") + " " + name + " was in a category that " +
			"isn't there any more, so it is now in Uploads. To move it: " + page + ", click Edit… beside it"
	}
	return area + ": " + named() + " held a value HOPS couldn't read, so it was left out. " + nothingToDo
}

// entryOf names an entry of an old list: "the icon", "the background".
func entryOf(table string) string {
	if w := oldEntryWords[table]; w != "" {
		return w
	}
	return "the " + strings.TrimSuffix(table, "s")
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

// builtInCategoryName is HOPS's own name for list's built-in category named name ignoring case, as its lists show it;
// name itself when none is (a built-in you had renamed: its name is the one you gave it).
func builtInCategoryName(list, name string) string {
	for _, b := range BuiltInCategories(list) {
		if strings.EqualFold(b.Name, name) {
			return b.Name
		}
	}
	return name
}
