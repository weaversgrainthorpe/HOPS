package store

import (
	"fmt"
	"strconv"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// The start-up upgrade's own listing lines and notices (phase 2.4), as facts like the rest of the listing
// (convert_words.go): a kind, the old file in Old, the cause in Cause (for HOPS's log only: logListed), a reason key.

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
// address HOPS last listened on, else HOPS's default; raised once HOPS is up (cmd/hops startPageNotices), its Subject
// both addresses (StartPagePortSubject).
const StartPagePortKind = "start-page-port"

// AddressNotNotedKind: HOPS couldn't note in its data folder the address it answers on (the last address that
// worked), which a later start falls back on when it can't read its data or can't use the saved port; raised once
// HOPS is up (cmd/hops addressNoteNotices), its Detail why (f1 ruling 2: never only logged).
const AddressNotNotedKind = "address-not-noted"

// StartPageWhere is where the page or HOPS answered: the port, and the Listen on choice (settings.ListenAll or
// settings.ListenLocal), or StartPageHostGiven for both when --host decides the host (then only the port can differ).
type StartPageWhere struct {
	Port   int
	Listen string
}

// StartPageHostGiven is StartPageWhere's Listen when --host decides the host.
const StartPageHostGiven = "host"

// StartPagePortSubject is a StartPagePortKind notice's subject: where the page answered and where HOPS answers once up
// ("8080 all 9000 local"), so its words can say whether they were the same (review 3.6c list r3, P7: the whole
// address, not only the port).
func StartPagePortSubject(page, hops StartPageWhere) string {
	return fmt.Sprintf("%d %s %d %s", page.Port, page.Listen, hops.Port, hops.Listen)
}

// startPageFor is how the notice says a Listen on choice: who could reach that address. The reader often reads it in a
// browser on another device, so it names the computer HOPS runs on, never "this computer" (review 3.6c list r4, R4-3);
// startPageForThat is the second mention, once that computer is named.
var startPageFor = map[string]string{settings.ListenAll: "for every device that can reach the computer HOPS runs on",
	settings.ListenLocal: "only for the computer HOPS runs on"}

var startPageForThat = map[string]string{settings.ListenAll: "for every device that can reach that computer",
	settings.ListenLocal: "only for that computer"}

// startPagePortWords: what the page's address meant for the reader's browsers, and that there is nothing to do. A
// subject it can't read (only a damaged row could hold one) is said without an address, never a wrong one.
func startPagePortWords(n ShownNotice) string {
	const again = "; if you see this again after an upgrade or a restore, please report it" + plainerr.ReportWithLogs // a step to take (review R24-10)
	const server = "Settings › Global settings › Server › "
	portLabel, listenLabel := SettingLabel(settings.KeyServerPort), SettingLabel(settings.KeyServerListen)
	choice := func(c string) string { return settingChoiceWords[settings.KeyServerListen][c] }
	w := "While HOPS was starting" + inBrackets(n.When) + ", it couldn't read the port saved in its settings, so its " +
		"\"HOPS is updating\" page "
	var page, hops StartPageWhere
	k, err := fmt.Sscanf(n.Subject, "%d %s %d %s", &page.Port, &page.Listen, &hops.Port, &hops.Listen)
	sameListen := page.Listen == hops.Listen && (page.Listen == StartPageHostGiven || startPageFor[page.Listen] != "")
	if err != nil || k != 4 || !sameListen && (startPageFor[page.Listen] == "" || startPageFor[hops.Listen] == "") {
		return w + "may have answered somewhere other than HOPS does now, until HOPS was ready. Where HOPS answers is set " +
			"on Settings › Global settings › Server, under " + portLabel + " and " + listenLabel + ". Nothing to do" + again
	}
	pp, hp := strconv.Itoa(page.Port), strconv.Itoa(hops.Port)
	switch {
	case sameListen && page.Port == hops.Port:
		return w + "answered on port " + pp + ". That is the port HOPS answers on now, so nothing was different for " +
			"anyone. Nothing to do" + again
	case sameListen:
		return w + "answered on port " + pp + " instead of " + hp + ", the port HOPS answers on (" + server + portLabel + "). Until HOPS " +
			"was ready, a browser that opened HOPS on port " + hp + " found nothing there. Nothing to do now" + again
	case page.Port != hops.Port:
		return w + "answered on port " + pp + " " + startPageFor[page.Listen] + ", instead of port " + hp + " " +
			startPageForThat[hops.Listen] + ", where HOPS answers (" + server + portLabel + " and " + listenLabel + "). " +
			"Until HOPS was ready, a browser that opened HOPS on port " + hp + " found nothing there. Nothing to do now" + again
	case page.Listen == settings.ListenLocal:
		return w + "answered on port " + pp + " " + startPageFor[settings.ListenLocal] + ", while HOPS answers on port " + hp +
			" " + startPageForThat[settings.ListenAll] + " (" + server + listenLabel + ": \"" + choice(settings.ListenAll) + "\"). " +
			"Until HOPS was ready, a browser on any other device that opened HOPS found nothing there. Nothing to do now" + again
	default:
		return w + "answered on port " + pp + " " + startPageFor[settings.ListenAll] + ", while HOPS answers on port " + hp +
			" " + startPageForThat[settings.ListenLocal] + " (" + server + listenLabel + ": \"" + choice(settings.ListenLocal) + "\"). " +
			"Until HOPS was ready, other devices could open that page, which says only that HOPS is updating. Nothing to do now" + again
	}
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
		return "HOPS's data folder: HOPS couldn't give back the space its old data took in its database. " +
			"HOPS works as normal; its database is just bigger than it needs to be. " + nothingToDo, true
	}
	return "", false
}
