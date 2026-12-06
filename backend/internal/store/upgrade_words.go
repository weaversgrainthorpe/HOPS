package store

import (
	"fmt"
	"strconv"
	"strings"
)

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

// StartPagePortKind: the "HOPS is updating" page couldn't read the saved port at this start, so it answered on the
// port HOPS last listened on, else HOPS's default; raised once HOPS is up (cmd/hops startPageNotices), its Subject
// both ports (StartPagePortSubject).
const StartPagePortKind = "start-page-port"

// StartPagePortSubject is a StartPagePortKind notice's subject: the port the page answered on and the port HOPS
// answers on once up ("8080 9000"), so its words can say whether they were the same.
func StartPagePortSubject(page, hops int) string { return fmt.Sprintf("%d %d", page, hops) }

// startPagePortWords: what the page's port meant for the reader's browsers, and that there is nothing to do. Ports it
// can't read (a subject an earlier build stored) are said without a port, never a wrong one.
func startPagePortWords(n ShownNotice) string {
	const again = "; if you see this again after an upgrade or a restore, open Details to see why"
	w := "While HOPS was starting" + inBrackets(n.When) + ", it couldn't read the port saved in its settings, so its " +
		"\"HOPS is updating\" page "
	var page, hops int
	if k, err := fmt.Sscanf(n.Subject, "%d %d", &page, &hops); err != nil || k != 2 {
		return w + "may have answered on another port until HOPS was ready. HOPS answers on the port in Settings › Global " +
			"settings › Server › Port HOPS answers on. Nothing to do" + again
	}
	if page == hops {
		return w + "answered on port " + strconv.Itoa(page) + ". That is the port HOPS answers on now, so nothing was different for " +
			"anyone. Nothing to do" + again
	}
	return w + "answered on port " + strconv.Itoa(page) + " instead of " + strconv.Itoa(hops) + ", the port HOPS answers on " +
		"(Settings › Global settings › Server › Port HOPS answers on). Until HOPS was ready, a browser that opened HOPS " +
		"on port " + strconv.Itoa(hops) + " found nothing there. Nothing to do now" + again
}

// OldFilesHeading is the heading Settings › Backups lists an old file under that HOPS couldn't remove after an
// upgrade, each with Delete (controller, 2026-12-06, review L2: the lines below name this exact place; phase 3.6e
// builds that list and must use this heading, with a test that every place a list line names exists).
const OldFilesHeading = "Old files HOPS no longer uses"

// oldFilesPlace is where an old file HOPS couldn't remove is listed, with Delete.
const oldFilesPlace = `Settings › Backups lists it under "` + OldFilesHeading + `", with Delete`

// upgradeWords words this file's kinds; false for a kind that isn't one of them.
func upgradeWords(c Change) (string, bool) {
	what := oldFileWords(textOf(c.Old))
	const del = "To delete it: " + oldFilesPlace
	switch c.Kind {
	case ChangeOldFileNotRemoved:
		return "HOPS's data folder: HOPS couldn't delete " + what + " after the upgrade (Details say where it is and why). " +
			"HOPS never uses it again. " + del, true
	case ChangeCopyUnchecked:
		switch c.Reason {
		case reasonOldUnreadable:
			return "HOPS's data folder: HOPS couldn't read " + what + " to check its own copy, so it left the file where it " +
				"was and doesn't use it (Details say where). Once your pictures show as before, to delete it: " + oldFilesPlace, true
		case reasonChangedSince, reasonAppearedSince:
			how := " changed after HOPS read it for the upgrade"
			if c.Reason == reasonAppearedSince {
				how = " appeared after HOPS read the folder for the upgrade"
			}
			return "HOPS's data folder: " + what + how + ", so HOPS left it where it was and doesn't use it (Details say " +
				"where). To use it: " + uploadWords(textOf(c.Old)) + "; otherwise, to delete it: " + oldFilesPlace, true
		case reasonUnsure:
			return "HOPS's data folder: " + what + " was still there after an upgrade that stopped partway, and HOPS can't " +
				"tell whether it chose not to keep it, so it left it where it was; HOPS doesn't use it. If you don't need " +
				"it, to delete it: " + oldFilesPlace, true
		}
		state := "is missing"
		if c.Reason == reasonCopyDamaged {
			state = "is damaged"
		}
		return "HOPS's data folder: HOPS's own copy of " + what + " " + state + ", so HOPS kept the old file where it was " +
			"(Details say where). " + copyLostWords(textOf(c.Old)), true
	case ChangeCopyNotRemoved:
		when := "at this start, while copying in the pictures your old data had from websites"
		if c.Reason == reasonEarlierStop {
			when = "when it last stopped while copying in pictures from websites"
		}
		return "HOPS's data folder: HOPS couldn't remove a temporary copy of a picture it made " + when + " (Details name " +
			"it). HOPS doesn't use it and tries again each time it starts. Nothing to do; if Settings › Backups still lists " +
			"it under \"" + OldFilesHeading + "\" after the next start, click its Delete there", true
	case ChangeSpaceNotGivenBack:
		if c.Reason == reasonDiskFull {
			return "HOPS's data folder: the disk HOPS keeps its data on hadn't room for HOPS to give back the space its old " +
				"data took. HOPS works as normal; its database is just bigger than it needs to be. " + nothingToDo, true
		}
		return "HOPS's data folder: HOPS couldn't give back the space its old data took in its database (Details say why). " +
			"HOPS works as normal; its database is just bigger than it needs to be. " + nothingToDo, true
	}
	return "", false
}

// oldFileWords names an old file or folder (its path in the data folder) as the admin knows it, never by its name,
// path or a fingerprint (Details show those; R29).
func oldFileWords(rel string) string {
	parts := strings.Split(rel, "/")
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
		return "a file in HOPS's old " + parts[0] + " folder"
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
			return "a picture that came with one of your added backups"
		}
		return "a file that came with one of your added backups"
	case len(parts) == 2 && parts[0] == oldBackupsDir && strings.HasSuffix(parts[1], oldImageRecord):
		return "HOPS's old record of the pictures one of your backups uses"
	}
	return "a file HOPS no longer uses in its data folder"
}

// uploadWords is where a picture from an old folder can be added again.
func uploadWords(rel string) string {
	if strings.HasPrefix(rel, oldBackgroundsDir+"/") {
		return "Settings › Backgrounds, click Upload backgrounds, and choose it"
	}
	return "Settings › Icons, click Upload icons, and choose it"
}

// copyLostWords says what shows now, and what to do, when HOPS's copy of an old picture file is lost.
func copyLostWords(rel string) string {
	switch {
	case strings.HasPrefix(rel, oldIconsDir+"/"):
		return "Anything using that icon shows its plain icon. To get it back: " + uploadWords(rel)
	case strings.HasPrefix(rel, oldBackgroundsDir+"/"):
		return "Anything using that background shows what's behind it. To get it back: " + uploadWords(rel)
	}
	return "It is only needed to restore an older backup, which would then show the picture as missing. Nothing to do " +
		"now; once you no longer need that backup, to delete the old file: " + oldFilesPlace
}
