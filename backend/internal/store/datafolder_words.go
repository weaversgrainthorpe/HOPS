package store

import "fmt"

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
	// ChangeBackupTime: a backup (Old) whose name's time couldn't be read: its file's time is used.
	ChangeBackupTime = "backup-time"
	// ChangeFileNotCarried: a file or folder (Old its name; Field the folder it is in, "" the data folder) that
	// no released HOPS wrote there: not carried. With Count: that many, Old naming the first few.
	ChangeFileNotCarried = "file-not-carried"
	// ChangeNoticeFieldNotCarried: a part of the saved backup notices (Old its name) no released HOPS wrote:
	// not carried.
	ChangeNoticeFieldNotCarried = "notice-field-not-carried"
)

// dataFolderChangeKinds are this file's kinds, for the words test.
var dataFolderChangeKinds = []string{ChangeListPictureMissing, ChangeListPictureMerged, ChangeListPictureUnusable,
	ChangeListOutsideCopied, ChangeListOutsideRemoved, ChangeListOutsideBuiltIn, ChangePictureUseLost,
	ChangeFileNotKept, ChangeOldVersionUnusable, ChangeOldVersionMissing, ChangeOldVersionsDropped,
	ChangeBackupPicturesUnknown, ChangeBackupPictureGone, ChangeBackupNotRecorded, ChangeBackupTime,
	ChangeFileNotCarried, ChangeNoticeFieldNotCarried}

func init() {
	ChangeKinds = append(ChangeKinds, dataFolderChangeKinds...)
	oldEntryWords["background_categories"] = "the background category"
	oldEntryWords["backgrounds"] = "the background"
}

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

// removalWhy words a removal reason (RemovalReasons) for the listing.
func removalWhy(reason string) string {
	switch reason {
	case "site-error":
		return "the website said it isn't there"
	case "not-picture":
		return "what the website sent isn't a picture HOPS can use"
	case "too-big":
		return "it is bigger than HOPS takes"
	case "unreached":
		return "HOPS couldn't reach the website"
	case "timeout":
		return "HOPS ran out of time copying pictures in"
	case "save":
		return "HOPS couldn't save its copy"
	}
	return "HOPS couldn't copy it"
}

// folderWords words this file's kinds; false for a kind that isn't one of them.
func folderWords(c Change) (string, bool) {
	name := quotedText(textOf(c.Old))
	file := refInBrackets(c.New)
	switch c.Kind {
	case ChangeListPictureMissing:
		return listWords(c.Field) + ": " + name + file + " wasn't in HOPS's data folder, so it was removed", true
	case ChangeListPictureMerged:
		return listWords(c.Field) + ": " + name + " was exactly the same picture as " + quotedText(textOf(c.New)) +
			", so they are now one entry, " + quotedText(textOf(c.New)), true
	case ChangeListPictureUnusable:
		why := "isn't a picture HOPS can use"
		if c.Reason == reasonEmptyFile {
			why = "was an empty file"
		}
		return listWords(c.Field) + ": " + name + file + " " + why + ", so it was removed", true
	case ChangeListOutsideCopied:
		return listWords(c.Field) + ": " + name + " came from another website" + file + "; HOPS now uses its own copy", true
	case ChangeListOutsideRemoved:
		return listWords(c.Field) + ": " + name + " came from another website" + file + " and HOPS couldn't copy it (" +
			removalWhy(c.Reason) + "), so it was removed", true
	case ChangeListOutsideBuiltIn:
		return listWords(c.Field) + ": " + name + " came from another website" + file + "; it is one of HOPS's own icons, so " +
			"HOPS uses that", true
	case ChangePictureUseLost:
		return listWords(c.Field) + " " + name + " used a picture" + file + " that was removed, so it shows HOPS's generic icon", true
	case ChangeFileNotKept:
		folder := map[string]string{"icons": "icons", "backgrounds": "backgrounds"}[c.Field]
		why := "nothing used it"
		switch c.Reason {
		case reasonNotAFile:
			why = "it isn't a picture file"
		case reasonNotAPicture:
			why = "it isn't a picture HOPS can use"
		}
		return "The file " + name + " in HOPS's old " + folder + " folder wasn't kept, because " + why, true
	case ChangeOldVersionUnusable:
		return "An older version of a picture kept for your backups was damaged, so it wasn't kept; restoring a " +
			"backup that used it lists that picture as missing", true
	case ChangeOldVersionMissing:
		return "An older version of the picture " + name + " that HOPS kept for your backups wasn't in its data folder; " +
			"restoring a backup that used it lists that picture as missing", true
	case ChangeOldVersionsDropped:
		return fmt.Sprintf("%s of pictures you had deleted %s kept, because no backup needed %s", countOf(c.Count,
			"older version"), map[bool]string{true: "wasn't", false: "weren't"}[c.Count == 1],
			map[bool]string{true: "it", false: "them"}[c.Count == 1]), true
	case ChangeBackupPicturesUnknown:
		why := "HOPS has no record of which pictures it uses"
		if c.Reason == reasonRecordUnreadable {
			why = "HOPS's record of which pictures it uses couldn't be read"
		}
		return "The backup " + name + ": " + why + ", so HOPS keeps every picture it holds, older versions too, while " +
			"that backup is kept", true
	case ChangeBackupPictureGone:
		return "The backup " + name + " uses a picture" + file + " that wasn't in HOPS's data folder; restoring that " +
			"backup lists it as missing", true
	case ChangeBackupNotRecorded:
		return "The file " + name + " in the backups folder is empty, so it isn't listed as a backup; Settings › " +
			"Backups shows it, to delete", true
	case ChangeFileNotCarried:
		where := "HOPS's data folder"
		if c.Field != "" {
			where += " (" + c.Field + ")"
		}
		if c.Count > 1 {
			return fmt.Sprintf("%d files or folders in %s, such as %s, aren't ones HOPS knows, so they weren't carried",
				c.Count, where, textOf(c.Old)), true
		}
		return "The file " + name + " in " + where + " isn't one HOPS knows, so it wasn't carried", true
	case ChangeNoticeFieldNotCarried:
		return "The saved backup notices held " + name + ", which HOPS doesn't know, so it wasn't carried", true
	case ChangeBackupTime:
		return "The time in the backup " + name + "'s name couldn't be read, so the time its file was last changed " +
			"is used", true
	}
	return "", false
}
