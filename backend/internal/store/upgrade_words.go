package store

import (
	"fmt"
	"strconv"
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

// upgradeWords words this file's kinds; false for a kind that isn't one of them.
func upgradeWords(c Change) (string, bool) {
	switch c.Kind {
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
