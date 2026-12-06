package store

import (
	"fmt"
	"strings"
)

// The data folder's changes (phase 2.3), as facts like the document's and the old tables' (convert_words.go,
// oldtables_words.go): a kind, the list or folder in Field, the values as data, a reason key; worded when
// shown (R4: a list by the name the admin knows, a picture by its name or file; never a table, a key or a
// fingerprint, which Details show).
const (
	// ChangeListPictureMissing: an entry of Your icons or Your backgrounds (Field the list) whose file wasn't in
	// the data folder: removed (Old its name, New its file).
	ChangeListPictureMissing = "list-picture-missing"
	// ChangeListPictureMerged: an entry whose picture was exactly the same file as an earlier entry's: one entry
	// (Old its name, New the one kept).
	ChangeListPictureMerged = "list-picture-merged"
	// ChangeListPictureUnusable: an entry whose file isn't a picture HOPS can use: removed (Reason why).
	ChangeListPictureUnusable = "list-picture-unusable"
	// ChangeListOutsideCopied: an entry at another website, copied in once (New the address).
	ChangeListOutsideCopied = "list-outside-copied"
	// ChangeListOutsideRemoved: an entry at another website HOPS couldn't copy: removed (Reason why, one of
	// RemovalReasons).
	ChangeListOutsideRemoved = "list-outside-removed"
	// ChangeListOutsideBuiltIn: an icon of yours at an address that is one of HOPS's own icons: HOPS uses its own.
	ChangeListOutsideBuiltIn = "list-outside-built-in"
	// ChangeListPictureFromData: a detector of yours (Field "detectors", Old its name) whose own picture was kept inside
	// the old data (a data: address): now one of your uploaded icons (New its name), and the detector uses it (owner,
	// 2026-12-05, line 3).
	ChangeListPictureFromData = "list-picture-from-data"
	// ChangePictureUseLost: a category or detector (Field which list) whose picture was removed now shows HOPS's
	// generic icon (Old its name, New the picture).
	ChangePictureUseLost = "picture-use-lost"
	// ChangeFileNotKept: a file in the old icons or backgrounds folder (Field the folder, Old its name) that wasn't
	// kept (Reason why).
	ChangeFileNotKept = "file-not-kept"
	// ChangeOldVersionUnusable: an older version of a picture whose file isn't what its name says: not used.
	ChangeOldVersionUnusable = "old-version-unusable"
	// ChangeOldVersionMissing: HOPS's record of older versions names one of Old (a picture's name) that wasn't
	// in the data folder.
	ChangeOldVersionMissing = "old-version-missing"
	// ChangeOldVersionsDropped: older versions of pictures that no backup needed (Count): not kept.
	ChangeOldVersionsDropped = "old-versions-dropped"
	// ChangeBackupPicturesUnknown: a backup (Old its file) with no readable record of the pictures it uses: it
	// keeps every older version (Reason which).
	ChangeBackupPicturesUnknown = "backup-pictures-unknown"
	// ChangeBackupPictureGone: a picture (New its name) a backup (Old) uses that isn't in the data folder.
	ChangeBackupPictureGone = "backup-picture-gone"
	// ChangeBackupNotRecorded: a backup file (Old) HOPS couldn't list as a backup (Reason why); it stays in
	// the backups folder.
	ChangeBackupNotRecorded = "backup-not-recorded"
	// ChangeBackupTime: a backup (Old) whose name's time couldn't be read: its file's saved date is used (the owner's
	// named exception, old_moments.go).
	ChangeBackupTime = "backup-time"
	// ChangeFileNotCarried: a file or folder (Old its name; Field the folder it is in, "" the data folder) that
	// no released HOPS wrote there: not carried. With Count: that many, Old naming the first few.
	ChangeFileNotCarried = "file-not-carried"
	// ChangeNoticeFieldNotCarried: a part of the saved backup notices (Old its name) no released HOPS wrote:
	// not carried.
	ChangeNoticeFieldNotCarried = "notice-field-not-carried"
	// ChangeAtticListDamaged: the list of deleted pictures kept for backups couldn't be used; HOPS went by the
	// pictures themselves.
	ChangeAtticListDamaged = "attic-list-damaged"
	// ChangeBackgroundsListDamaged: the backgrounds list was damaged: its pictures kept by file, names and
	// categories lost.
	ChangeBackgroundsListDamaged = "backgrounds-list-damaged"
	// ChangeNoticesDamaged: the saved backup notices were damaged, so none were kept.
	ChangeNoticesDamaged = "notices-damaged"
	// ChangeBackupPictureUnsure: a backup (Old) used a picture (New) whose version its release couldn't tell:
	// HOPS keeps every version it has (Count).
	ChangeBackupPictureUnsure = "backup-picture-unsure"
	// ChangeCategoryMerged: a second background category with the same key as New's (Old its name): its
	// backgrounds are in New.
	ChangeCategoryMerged = "category-merged"
	// ChangeOldNoticeEnded: an old backup notice (Field which; Old its sentence, for Details) whose subject HOPS
	// no longer has.
	ChangeOldNoticeEnded = "old-notice-ended"
)

// The two old backup notices whose subject is gone (ChangeOldNoticeEnded's Field).
const (
	noticeCeiling = "ceiling"
	noticeIndex   = "index"
)

// One wording for each reason a picture can't be kept, in the lists and in the dashboards alike (tenet 12).
const (
	notAddressWords = "isn't a picture address HOPS can use"
	emptyFileWords  = "was an empty file"
)

// The reasons of this file's changes.
const (
	reasonNotAFile          = "not-a-file"
	reasonNothingUsed       = "nothing-used"
	reasonNoRecord          = "no-record"
	reasonRecordUnreadable  = "record-unreadable"
	reasonTimeFromFile      = "time-from-file"
	reasonPictureColour     = "picture-colour"
	reasonCategoryToUploads = "category-to-uploads"
	reasonEmptyFile         = "empty-file"
	reasonNotAddress        = "not-address"
	reasonZoneUnknown       = "zone-unknown"
)

// notCarriedWhere names a folder of the old data folder as the admin knows it, and what happens to a file in
// it that no released HOPS wrote: left where it is, or removed with the old folder after the upgrade (phase
// 2.4 removes attic/ and the added backups' pictures whole, and leaves anything else it doesn't know).
func notCarriedWhere(rel string) (where, fate string) {
	switch {
	case rel == "":
		return "HOPS's data folder", "HOPS left it where it is"
	case rel == oldBackupsDir:
		return "the backups folder", "HOPS left it where it is"
	case rel == newPicturesDir:
		return "the pictures folder", "HOPS left it where it is"
	case strings.HasPrefix(rel, oldAtticDir):
		return "the folder of deleted pictures HOPS kept for backups", "HOPS removes it with that folder"
	case strings.HasPrefix(rel, oldBackupsDir+"/"+oldStagedImages):
		return "the pictures that came with added backups", "HOPS removes it along with those pictures"
	}
	return "HOPS's data folder", "HOPS left it where it is"
}

// listWords names a list as the admin knows it.
func listWords(list string) string {
	switch list {
	case "icons":
		return "Your icons"
	case "backgrounds":
		return "Your backgrounds"
	case IconCategories:
		return "The icon category"
	case BackgroundCategories:
		return "The background category"
	case "detectors":
		return "The detector"
	}
	return "Your pictures"
}

// removalWhy words a removal reason (RemovalReasons) for the listing.
// removalWhyBrackets is why, in brackets after "HOPS couldn't copy it"; nothing when the reason says no more.
func removalWhyBrackets(reason string) string {
	if w := removalWhy(reason); w != removalWhy("") {
		return " (" + w + ")"
	}
	return ""
}

func removalWhy(reason string) string {
	switch reason {
	case removalSiteError:
		return "the website said it isn't there"
	case removalNotPicture:
		return "what the website sent isn't a picture HOPS can use"
	case removalTooBig:
		return "it is bigger than HOPS takes"
	case removalUnreached:
		return "HOPS couldn't reach the website"
	case removalTimeout:
		return "HOPS ran out of time copying pictures in"
	case removalSave:
		return "HOPS couldn't save its copy"
	}
	return "HOPS couldn't copy it"
}

// removalBracket is why a picture couldn't be copied, in brackets, after "HOPS couldn't copy it"; nothing when
// there is no more to say than that (one wording for the lists and the dashboards, batch-2 review W3).
func removalBracket(reason string) string {
	why := removalWhy(reason)
	if why == removalWhy(removalOther) {
		return ""
	}
	return " (" + why + ")"
}

// folderWords words this file's kinds; false for a kind that isn't one of them.
func folderWords(c Change) (string, bool) {
	name := quotedText(nameOr(textOf(c.Old)))
	area, one, upload := "Icons", "icon", "Settings › Icons, click Upload icons"
	lost := "anything that used it now shows its plain icon"
	if c.Field == "backgrounds" {
		area, one, upload = "Backgrounds", "background", "Settings › Backgrounds, click Upload backgrounds"
		lost = "anything that used it now shows what's behind it"
	}
	switch c.Kind {
	case ChangeListPictureMissing:
		return area + ": your " + one + " " + name + " had lost its picture, so it was removed, and " + lost + ". To add it " +
			"again: " + upload, true
	case ChangeListPictureMerged:
		return area + ": your " + one + "s " + name + " and " + quotedText(textOf(c.New)) + " were exactly the same picture, so " +
			"they are now one, " + quotedText(textOf(c.New)) + ", and anything that used " + name + " uses it. " + nothingToDo, true
	case ChangeListPictureUnusable:
		why := "wasn't a picture HOPS can use"
		switch c.Reason {
		case reasonEmptyFile:
			why = emptyFileWords
		case reasonNotAddress:
			why = "wasn't at an address HOPS can use"
		}
		return area + ": your " + one + " " + name + " " + why + ", so it was removed, and " + lost + ". To add it again: " +
			upload, true
	case ChangeListOutsideCopied:
		return area + ": your " + one + " " + name + " was a picture from a website. HOPS now keeps its own copy, so it " +
			"looks the same and works even when the website is down. " + nothingToDo, true
	case ChangeListOutsideRemoved:
		return area + ": your " + one + " " + name + " was a picture from a website, and HOPS couldn't copy it" +
			removalWhyBrackets(c.Reason) + ", so it was removed, and " + lost + ". To add it again: " + upload, true
	case ChangeListOutsideBuiltIn:
		return area + ": your " + one + " " + name + " was a picture from a website that is one of HOPS's own built-in " +
			"icons, so HOPS now uses its own. It looks the same. " + nothingToDo, true
	case ChangePictureUseLost:
		if c.Field == "detectors" {
			// Owner, 2026-12-05 (line 3, the fallback when the picture can't be read).
			return "Discovery: your detector " + name + " had its own picture, but HOPS couldn't keep it, so the detector " +
				"now shows the plain icon. To pick another: " + detectorEdit(textOf(c.Old)) + ", choose an icon, and click Save", true
		}
		return listArea(c.Field) + ": your " + categoryListWords[c.Field] + " category " + name + " used a picture HOPS " +
			"couldn't keep, so it now shows the plain icon. To choose another: " + manageCategories(c.Field) + ", then click Edit… beside it", true
	case ChangeListPictureFromData:
		// Owner, 2026-12-05 (line 3, "ok"): the upgrade keeps a detector's own picture.
		return "Discovery: your detector " + name + " had its own picture. It is now in your uploaded icons (Settings › " +
			"Icons), and the detector still uses it. " + nothingToDo, true
	case ChangeFileNotKept:
		what := "a picture file that nothing used"
		switch c.Reason {
		case reasonNotAFile, reasonNotAPicture:
			what = "a file that isn't a picture"
		}
		folder := "icons"
		if c.Field == oldBackgroundsDir {
			folder = "backgrounds"
		}
		return "HOPS's data folder: " + what + " in HOPS's old " + folder + " folder wasn't kept (Details name it). " +
			"Nothing you see has changed. " + nothingToDo, true
	case ChangeOldVersionUnusable:
		return "Backups: an older version of a picture HOPS kept for your backups was damaged, so it wasn't kept. Restoring a " +
			"backup that used it would show that picture as missing. Nothing to do now", true
	case ChangeOldVersionMissing:
		return "Backups: an older version of the picture " + name + " that HOPS kept for your backups wasn't there, so " +
			"restoring a backup that used it would show that picture as missing. Nothing to do now", true
	case ChangeOldVersionsDropped:
		return fmt.Sprintf("Backups: %s of pictures you had deleted %s kept, because no backup needed %s. Nothing you see "+
			"has changed. %s", countOf(c.Count, "older version"), map[bool]string{true: "wasn't", false: "weren't"}[c.Count == 1],
			map[bool]string{true: "it", false: "them"}[c.Count == 1], nothingToDo), true
	case ChangeBackupPicturesUnknown:
		why := "HOPS has no record of which pictures " + yourBackup(c) + " uses"
		if c.Reason == reasonRecordUnreadable {
			why = "HOPS's record of which pictures " + yourBackup(c) + " uses was damaged"
		}
		return "Backups: " + why + named(c, " (Details name it)") + ", so HOPS keeps every picture it might need while that " +
			"backup is kept; this only takes some disk space. " + nothingToDo, true
	case ChangeBackupPictureGone:
		return "Backups: " + yourBackup(c) + " uses the picture " + quotedText(nameOr(textOf(c.New))) + ", which HOPS " +
			"couldn't find" + named(c, " (Details name the backup)") + ", so restoring that backup would show it as missing. " +
			"Nothing to do now", true
	case ChangeBackupUnreadable:
		return "Backups: " + yourBackup(c) + " couldn't be read (Details say " + whichAnd(c) + "why), so it is marked " +
			"damaged and can't be restored. To delete it: Settings › Backups, click its Delete", true
	case ChangeBackupUnchecked:
		return "Backups: HOPS couldn't check " + yourBackup(c) + " during the upgrade (Details say " + whichAnd(c) +
			"why), so it is listed as usual, not marked damaged; HOPS checks it again if you restore it. " + nothingToDo, true
	case ChangeBackupNotRecorded:
		w := "Backups: a file in the backups folder is empty, so it isn't a backup (Details name it)"
		if c.Count > 0 {
			w += fmt.Sprintf(", and the %s that came with it %s kept", countOf(c.Count, "picture"),
				map[bool]string{true: "wasn't", false: "weren't"}[c.Count == 1])
		}
		return w + ". To delete it: Settings › Backups lists it below your backups, as a file that isn't in the list, with " +
			"Delete", true
	case ChangeFileNotCarried:
		where, fate := notCarriedWhere(c.Field)
		if c.Count > 1 {
			return fmt.Sprintf("HOPS's data folder: %s files or folders in %s aren't ones HOPS knows, so HOPS doesn't use "+
				"them; %s (Details name some). %s", CountText(c.Count), where, strings.Replace(strings.Replace(fate, "it where it is", "them where they are", 1), " it ", " them ", 1),
				nothingToDo), true
		}
		return "HOPS's data folder: a file in " + where + " isn't one HOPS knows, so HOPS doesn't use it; " + fate +
			" (Details name it). " + nothingToDo, true
	case ChangeNoticeFieldNotCarried:
		return "Backups: HOPS's old saved notices about backups held something HOPS doesn't know, so it wasn't kept. " +
			"Nothing you see has changed. " + nothingToDo, true
	case ChangeAtticListDamaged:
		return "Backups: HOPS's list of deleted pictures it kept for your backups was damaged, so HOPS went by the " +
			"pictures themselves; none is lost. " + nothingToDo, true
	case ChangeNoticesDamaged:
		return "Backups: HOPS's old saved notices about backups were damaged, so they weren't kept. Your backups are " +
			"unchanged. " + nothingToDo, true
	case ChangeBackgroundsListDamaged:
		return "Backgrounds: your backgrounds list was damaged, so HOPS kept each picture in your backgrounds folder as " +
			"\"Uploaded Image 1\", \"Uploaded Image 2\" and so on, in Uploads. Their own names, and the background " +
			"categories you had made, were lost. To rename them: Settings › Backgrounds, click Edit… beside each one", true
	case ChangeBackupPictureUnsure:
		versions := "the 1 version it has of it"
		if c.Count != 1 {
			versions = "all " + CountText(c.Count) + " versions it has of it"
		}
		return "Backups: " + yourBackup(c) + " uses the picture " + quotedText(nameOr(textOf(c.New))) + ", whose version " +
			"HOPS couldn't tell when it made the backup" + named(c, " (Details name the backup)") + ", so HOPS keeps " +
			versions + "; this only takes some disk space. " + nothingToDo, true
	case ChangeCategoryMerged:
		return "Backgrounds: the background category " + name + " was a second copy of " + quotedText(textOf(c.New)) + ", so all its backgrounds are now in " +
			quotedText(textOf(c.New)) + ". " + nothingToDo, true
	case ChangeOldNoticeEnded:
		if c.Field == noticeCeiling {
			return "Backups: an earlier notice said HOPS had deleted backups to stay under its old most-backups limit; HOPS " +
				"3.2 has no such limit, so that notice no longer applies. " + nothingToDo, true
		}
		return "Backups: an earlier notice said HOPS had rebuilt its list of deleted pictures kept for your backups; that " +
			"list is now part of HOPS's database, so the notice no longer applies. " + nothingToDo, true
	case ChangeBackupTime:
		saved := backupSavedDateWords
		if c.At != 0 {
			saved += ", " + BackupMomentMark
		}
		if c.Reason == reasonZoneUnknown {
			return "Backups: HOPS doesn't know which time zone this computer was in when the older HOPS named one of your " +
				"backups" + named(c, " (Details name it)") + ", " + saved + ". " + nothingToDo, true
		}
		return "Backups: HOPS couldn't read the time in the name of one of your backups" + named(c, " (Details name it)") +
			", " + saved + ". " + nothingToDo, true
	}
	return "", false
}

// yourBackup names one backup as Settings › Backups shows it (review L16): by when it was made, the page putting that
// time at the mark with its seconds, as every backup's time is; "one of your backups" when the line has no time (its
// file's name is in Details either way).
func yourBackup(c Change) string {
	if c.At != 0 {
		return "your backup from " + BackupMomentMark
	}
	return "one of your backups"
}

// named is what a line about a backup with no time adds to say where its name is (Details); nothing when the line
// names it by its time.
func named(c Change, words string) string {
	if c.At != 0 {
		return ""
	}
	return words
}

// whichAnd is "which and " when a line about a backup doesn't name it by its time (Details then say which).
func whichAnd(c Change) string {
	if c.At != 0 {
		return ""
	}
	return "which and "
}
