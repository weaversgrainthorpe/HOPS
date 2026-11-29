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
	// ChangeSpaceNotGivenBack: the old data's space in the database wasn't given back (Reason why).
	ChangeSpaceNotGivenBack = "space-not-given-back"
)

// The reasons of ChangeSpaceNotGivenBack.
const (
	reasonDiskFull     = "disk-full"
	reasonVacuumFailed = "vacuum-failed"
)

// The reasons of ChangeCopyUnchecked: HOPS's copy is missing or damaged; the old file couldn't be read; it
// changed (or appeared) after HOPS read the folder; a start that stopped partway can't tell it was not kept.
const (
	reasonCopyMissing   = "copy-missing"
	reasonCopyDamaged   = "copy-damaged"
	reasonOldUnreadable = "old-unreadable"
	reasonChangedSince  = "changed-since"
	reasonUnsure        = "unsure"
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

func init() {
	ChangeKinds = append(ChangeKinds, ChangeOldFileNotRemoved, ChangeCopyUnchecked, ChangeSpaceNotGivenBack)
	// About the data (decision 10; controller, review 1, #4): the listing travels with the data it describes, so a
	// restore brings the restored data's listing and drops the replaced one.
	noticeKinds[upgradeNoticeKind] = NoticeKind{AboutData, func(n ShownNotice) string {
		w := "HOPS " + n.Subject + " changed how it stores your data"
		if n.Subject == "" {
			w = "HOPS changed how it stores your data"
		}
		if len(n.Items) > 0 {
			w += ". Here is everything that changed, and anything it couldn't keep"
		}
		return w
	}}
	noticeKinds[filesNotRemovedKind] = NoticeKind{AboutInstall, func(n ShownNotice) string {
		return "HOPS couldn't finish tidying up some old files. Each one is listed, with what to do"
	}}
}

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
		case reasonChangedSince:
			return upperFirst(what) + " changed after HOPS read it for the upgrade, so HOPS left it where it was and " +
				"doesn't use it. To use it, " + uploadWords(textOf(c.Old)) + "; otherwise delete it on Settings › Backups", true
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
