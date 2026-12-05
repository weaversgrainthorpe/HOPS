package store

import "strings"

// The start-up upgrade's own listing lines and notices (phase 2.4), as facts like the rest of the listing
// (convert_words.go): a kind, the old file in Old, the cause in Field (shown only behind Details), a reason key.

// The kinds of what can go wrong after the commit (design §5.2 step 7, §5.3 "old files that couldn't be
// removed"): the data is converted and in use either way.
const (
	// ChangeOldFileNotRemoved: an old file or folder (Old, its path in the data folder) HOPS couldn't delete.
	// HOPS never reads it again.
	ChangeOldFileNotRemoved = "old-file-not-removed"
	// ChangeCopyUnchecked: an old picture file (Old) HOPS kept where it was (Reason why): its copy in pictures/
	// (New) missing or damaged, the file unreadable or changed since it was read, or a resumed tidy unsure.
	ChangeCopyUnchecked = "copy-unchecked"
	// ChangeCopyNotRemoved: a temporary copy of a picture from another website (Old, its file) HOPS couldn't
	// remove: made at this start, or left by a start that stopped while copying (Reason which; batch-2 review W9).
	ChangeCopyNotRemoved = "copy-not-removed"
	// ChangeSpaceNotGivenBack: the old data's space in the database wasn't given back (Reason why).
	ChangeSpaceNotGivenBack = "space-not-given-back"
)

// The reasons of ChangeSpaceNotGivenBack.
const (
	reasonDiskFull     = "disk-full"
	reasonVacuumFailed = "vacuum-failed"
)

// The reasons of ChangeCopyUnchecked: HOPS's copy is missing or damaged; the old file couldn't be read; it
// changed, or appeared, after HOPS read the folder; a start that stopped partway can't tell it was not kept.
const (
	reasonCopyMissing   = "copy-missing"
	reasonCopyDamaged   = "copy-damaged"
	reasonOldUnreadable = "old-unreadable"
	reasonChangedSince  = "changed-since"
	reasonAppearedSince = "appeared-since"
	reasonUnsure        = "unsure"
)

// The reasons of ChangeCopyNotRemoved: which start made the copy.
const (
	reasonThisStart   = "this-start"
	reasonEarlierStop = "earlier-stop"
)

// The upgrade's notices.
const (
	// upgradeNoticeKind: the listing (design §5.3), one per release upgraded to (its subject).
	upgradeNoticeKind = "upgrade-changes"
	// filesNotRemovedKind: what a start on the new form couldn't tidy (review 2, N3): HOPS's own temporary
	// copies a stopped start left, and, after a start stopped after the commit, old files and the space not given
	// back; each a listing line.
	filesNotRemovedKind = "files-not-removed"
)

// UpgradeNoticeKind is the upgrade's listing's notice kind (the admin's notices add its worked-out lines).
const UpgradeNoticeKind = upgradeNoticeKind

// upgradeWords words this file's kinds; false for a kind that isn't one of them.
func upgradeWords(c Change) (string, bool) {
	what := oldFileWords(textOf(c.Old))
	switch c.Kind {
	case ChangeOldFileNotRemoved:
		return "HOPS couldn't delete " + what + " after the upgrade. HOPS never uses it again; delete it on Settings › " +
			"Backups (Details say where it is and why it couldn't be deleted)", true
	case ChangeCopyUnchecked:
		switch c.Reason {
		case reasonOldUnreadable:
			return "HOPS couldn't read " + what + " to check its own copy, so it left the file where it was. HOPS doesn't " +
				"use it; once your pictures show as before, delete it on Settings › Backups", true
		case reasonChangedSince, reasonAppearedSince:
			how := " changed after HOPS read it for the upgrade"
			if c.Reason == reasonAppearedSince {
				how = " appeared after HOPS read the folder for the upgrade"
			}
			return upperFirst(what) + how + ", so HOPS left it where it was and doesn't use it. To use it, " +
				uploadWords(textOf(c.Old)) + "; otherwise delete it on Settings › Backups", true
		case reasonUnsure:
			return upperFirst(what) + " was still there after an upgrade that stopped partway, and HOPS can't tell " +
				"whether it is a file it chose not to keep, so it left it where it was. HOPS doesn't use it; delete it " +
				"on Settings › Backups if you don't need it", true
		}
		state := "is missing"
		if c.Reason == reasonCopyDamaged {
			state = "is damaged"
		}
		return "HOPS's own copy of " + what + " " + state + ", so HOPS kept the old file where it was. " +
			copyLostWords(textOf(c.Old)), true
	case ChangeCopyNotRemoved:
		when := "at this start, while copying in the pictures your old data held at other websites"
		if c.Reason == reasonEarlierStop {
			when = "when it last stopped while copying pictures in from other websites"
		}
		return "HOPS couldn't remove a temporary copy of a picture it made " + when + ". HOPS doesn't use it, and " +
			"tries again each time it starts; if it stays, delete it on Settings › Backups (Details name it)", true
	case ChangeSpaceNotGivenBack:
		if c.Reason == reasonDiskFull {
			return "The disk HOPS keeps its data on hadn't room for HOPS to give back the space its old data took. " +
				"HOPS works as normal; its database is just bigger than it needs to be", true
		}
		return "HOPS couldn't give back the space its old data took in its database (Details say why). HOPS works " +
			"as normal; its database is just bigger than it needs to be", true
	}
	return "", false
}

// oldFileWords names an old file or folder (its path in the data folder) as the admin knows it, never by its
// path or a fingerprint (Details show those).
func oldFileWords(rel string) string {
	parts := strings.Split(rel, "/")
	last := quotedText(parts[len(parts)-1])
	switch {
	case rel == "":
		return "some old files it no longer uses in its data folder"
	case rel == newPicturesDir:
		return "the unused earlier copies of pictures in HOPS's pictures folder"
	case parts[0] == newPicturesDir && len(parts) == 2 && pictureFileName.MatchString(parts[1]):
		return "an unused earlier copy of a picture in HOPS's pictures folder"
	case rel == oldBackgroundsList:
		return "your old backgrounds list"
	case rel == oldIconsDir || rel == oldBackgroundsDir:
		return "HOPS's old " + rel + " folder"
	case parts[0] == oldIconsDir || parts[0] == oldBackgroundsDir:
		return "the file " + last + " in HOPS's old " + parts[0] + " folder"
	case rel == oldAtticDir:
		return "the folder of deleted pictures HOPS kept for backups"
	case parts[0] == oldAtticDir:
		return "a file in the folder of deleted pictures HOPS kept for backups"
	case rel == oldBackupsDir+"/"+oldNoticesFile:
		return "HOPS's old saved backup notices"
	case rel == oldBackupsDir+"/"+oldStagedImages:
		return "the folder of pictures that came with added backups"
	case len(parts) >= 3 && parts[0] == oldBackupsDir && parts[1] == oldStagedImages:
		if len(parts) >= 5 {
			return "the picture " + last + " that came with the backup " + quotedText(parts[2])
		}
		return "a file that came with the backup " + quotedText(parts[2])
	case len(parts) == 2 && parts[0] == oldBackupsDir && strings.HasSuffix(parts[1], oldImageRecord):
		return "HOPS's old record of the pictures the backup " + quotedText(strings.TrimSuffix(parts[1], oldImageRecord)) + " uses"
	}
	return "a file HOPS no longer uses in its data folder"
}

// uploadWords is where a picture from an old folder can be added again.
func uploadWords(rel string) string {
	if strings.HasPrefix(rel, oldBackgroundsDir+"/") {
		return "upload it on Settings › Backgrounds (Details say where it is)"
	}
	return "upload it on Settings › Icons (Details say where it is)"
}

// copyLostWords says what shows now, and what to do, when HOPS's copy of an old picture file is lost.
func copyLostWords(rel string) string {
	switch {
	case strings.HasPrefix(rel, oldIconsDir+"/"):
		return "Anything using that icon shows HOPS's generic icon; to get it back, " + uploadWords(rel)
	case strings.HasPrefix(rel, oldBackgroundsDir+"/"):
		return "Anything using that background shows what's behind it; to get it back, " + uploadWords(rel)
	}
	return "It is only needed to restore an older backup, which then lists the picture as missing; nothing needs " +
		"doing now, and you can delete the old file on Settings › Backups once you no longer need that backup"
}
