package store

import "fmt"

// The data folder's changes (phase 2.3), as facts like the document's and the old tables' (convert_words.go,
// oldtables_words.go): a kind, the list or folder in Field, the values as data, a reason key; worded when
// shown (R4: a list by the name the admin knows, a picture by its name or file; never a table, a key or a
// fingerprint, which HOPS's log has).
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
	// plain icon (Old its name, New the picture).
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
	// ChangeOldNoticeEnded: an old backup notice (Field which; Old its sentence, for HOPS's log) whose subject HOPS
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

// removalWhyBrackets is why, in brackets after "HOPS couldn't copy it"; nothing when the reason says no more.
func removalWhyBrackets(reason string) string { return removalWhyBracketsOf(reason, some{1}) }

// removalWhyBracketsOf is why, in brackets after "HOPS couldn't copy them", said of how many pictures.
func removalWhyBracketsOf(reason string, s some) string {
	if w := removalWhyOf(reason, s); w != removalWhyOf("", s) {
		return " (" + w + ")"
	}
	return ""
}

// removalWhy words a removal reason (RemovalReasons) for the listing.
func removalWhy(reason string) string { return removalWhyOf(reason, some{1}) }

// removalWhyOf words a removal reason, said of how many pictures (one sentence for one and for several).
func removalWhyOf(reason string, s some) string {
	switch reason {
	case removalSiteError:
		return s.pick("the website said it isn't there", "the websites said they aren't there")
	case removalNotPicture:
		return s.pick("what the website sent isn't a picture HOPS can use", "what the websites sent aren't pictures HOPS can use")
	case removalTooBig:
		return s.pick("it is", "they are") + " bigger than HOPS takes"
	case removalUnreached:
		return "HOPS couldn't reach the " + s.pick("website", "websites")
	case removalTimeout:
		return "HOPS ran out of time copying pictures in"
	case removalSave:
		return "HOPS couldn't save its " + s.pick("copy", "copies")
	case removalRefused:
		return refusedWords
	}
	return "HOPS couldn't copy " + s.it()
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

// removedPicturesPlace keeps each picture from a website HOPS couldn't copy: its old address, why, where it was used.
const removedPicturesPlace = "Settings › Database › Removed pictures"

// oldAddressKept says where a picture from a website HOPS couldn't copy, or copied but couldn't use, can be found
// again (review r30, R30-2; b14): the one place that keeps its old address. A missing file's line doesn't say it (the list adds nothing for one).
const oldAddressKept = "Its old address is on " + removedPicturesPlace + ". "

// folderWords words this file's kinds; false for a kind that isn't one of them.
func folderWords(c Change) (string, bool) {
	name := quotedText(nameOr(textOf(c.Old)))
	area, one, upload := "Icons", "icon", "Settings › Icons, click Upload icons"
	lost := "anything that used it now shows its plain icon"
	if c.Field == "backgrounds" {
		area, one, upload = "Backgrounds", "background", "Settings › Backgrounds, click Upload backgrounds"
		lost = "anything that used it now shows what's behind it"
	}
	// What it did to your things, then what to do: for one nothing used, nothing (review r30, R30-5).
	removed := func(pointer string) string {
		if c.ShowsNow == reasonNothingUsed {
			return "so it was removed. Nothing used it. " + pointer + nothingToDo
		}
		return "so it was removed, and " + lost + ". " + pointer + "To add it again: " + upload
	}
	switch c.Kind {
	case ChangeListPictureMissing:
		return area + ": your " + one + " " + name + " had lost its picture, " + removed(""), true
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
		kept := "" // a picture from a website: its old address is kept, as for one HOPS couldn't copy (b14)
		if isOutside(textOf(c.New)) {
			kept = oldAddressKept
		}
		return area + ": your " + one + " " + name + " " + why + ", " + removed(kept), true
	case ChangeListOutsideCopied:
		return area + ": your " + one + " " + name + " was a picture from a website. HOPS now keeps its own copy, so it " +
			"looks the same and works even when the website is down. " + nothingToDo, true
	case ChangeListOutsideRemoved:
		return area + ": your " + one + " " + name + " was a picture from a website, and HOPS couldn't copy it" +
			removalWhyBrackets(c.Reason) + ", " + removed(oldAddressKept), true
	case ChangeListOutsideBuiltIn:
		return area + ": your " + one + " " + name + " was a picture from a website that is one of HOPS's own built-in " +
			"icons, so HOPS now uses its own. It looks the same. " + nothingToDo, true
	case ChangePictureUseLost:
		if c.Field == "detectors" {
			// Owner, 2026-12-05 (line 3, the fallback when the picture can't be read).
			return "Discovery: your detector " + name + " had its own picture, but HOPS couldn't keep it, so the detector " +
				"now shows the plain icon. To pick another: " + detectorEdit(textOf(c.Old)) + ", choose an icon, and click Save", true
		}
		if c.Field == "scan_results" {
			// A result of the latest scan a restore brought back whose icon's picture was missing (fix round 30).
			return "Discovery: the result " + name + " of your latest scan used a picture HOPS couldn't keep, so it now shows the " +
				"plain icon. To pick another: Settings › Discovery, click Edit… on " + name + ", choose an " +
				"icon, and click Save", true
		}
		return listArea(c.Field) + ": your " + categoryListWords[c.Field] + " category " + name + " used a picture HOPS " +
			"couldn't keep, so it now shows the plain icon. To choose another: " + manageCategories(c.Field) + ", then click Edit… on its row", true
	case ChangeListPictureFromData:
		// Owner, 2026-12-05 (line 3, "ok"): the upgrade keeps a detector's own picture.
		return "Discovery: your detector " + name + " had its own picture. It is now in your uploaded icons (Settings › " +
			"Icons), and the detector still uses it. " + nothingToDo, true
	case ChangeOldVersionsDropped:
		return fmt.Sprintf("Backups: %s of pictures you had deleted %s kept, because no backup needed %s. Nothing you see "+
			"has changed. %s", countOf(c.Count, "older version"), map[bool]string{true: "wasn't", false: "weren't"}[c.Count == 1],
			map[bool]string{true: "it", false: "them"}[c.Count == 1], nothingToDo), true
	case ChangeAtticListDamaged:
		return "Backups: HOPS's list of deleted pictures it kept for your backups was damaged, so HOPS went by the " +
			"pictures themselves; none is lost. " + nothingToDo, true
	case ChangeNoticesDamaged:
		return "Backups: HOPS's old saved notices about backups were damaged, so they weren't kept. Your backups are " +
			"unchanged. " + nothingToDo, true
	case ChangeBackgroundsListDamaged:
		return "Backgrounds: your backgrounds list was damaged, so HOPS kept each picture in your backgrounds folder as " +
			"\"Uploaded Image 1\", \"Uploaded Image 2\" and so on, in Uploads. Their own names, and the background " +
			"categories you had made, were lost. To rename them: Settings › Backgrounds, click Edit… on each one's row", true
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
	}
	return "", false
}
