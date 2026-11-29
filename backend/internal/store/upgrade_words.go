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
	// ChangeCopyUnchecked: a picture's copy in pictures/ (New) that was missing or different after the commit,
	// so its old file (Old) was kept.
	ChangeCopyUnchecked = "copy-unchecked"
	// ChangeSpaceNotGivenBack: the old data's space in the database wasn't given back (Reason why).
	ChangeSpaceNotGivenBack = "space-not-given-back"
)

// The reasons of ChangeSpaceNotGivenBack.
const (
	reasonDiskFull     = "disk-full"
	reasonVacuumFailed = "vacuum-failed"
)

// The upgrade's notices.
const (
	// upgradeNoticeKind: the listing (design §5.3), one per release upgraded to (its subject).
	upgradeNoticeKind = "upgrade-changes"
	// filesNotRemovedKind: files a start on the new form couldn't tidy (review 2, N3): HOPS's own temporary
	// copies a stopped start left, and old files a start stopped after the commit left; each a listing line.
	filesNotRemovedKind = "files-not-removed"
)

func init() {
	ChangeKinds = append(ChangeKinds, ChangeOldFileNotRemoved, ChangeCopyUnchecked, ChangeSpaceNotGivenBack)
	noticeKinds[upgradeNoticeKind] = NoticeKind{AboutInstall, func(n ShownNotice) string {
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
		return "HOPS couldn't tidy some files in its data folder that it no longer uses. Each one is listed, with " +
			"what to do"
	}}
}

// upgradeWords words this file's kinds; false for a kind that isn't one of them.
func upgradeWords(c Change) (string, bool) {
	name := quotedText(textOf(c.Old))
	switch c.Kind {
	case ChangeOldFileNotRemoved:
		if textOf(c.Old) == "" {
			return "HOPS couldn't delete the old files it no longer uses from its data folder after the upgrade (Details " +
				"say why). HOPS never uses them again; delete them on Settings › Backups", true
		}
		return "HOPS couldn't delete the old file or folder " + name + " from its data folder after the upgrade. HOPS " +
			"never uses it again; delete it on Settings › Backups (Details say why it couldn't be deleted)", true
	case ChangeCopyUnchecked:
		return "HOPS's copy of the picture " + name + " wasn't as it should be after the upgrade, so HOPS kept the old " +
			"file where it was; the picture shows as missing. Settings › Database › Check database lists it", true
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

// listingItems are the listing's lines as notice items: each line's words, as they were at the upgrade (names
// as they were then, so a later rename doesn't change history), and its technical side (the ids kept).
//
// PROVISIONAL (phase 2.4, NEEDS_CONTEXT): notice_items has only subject and detail, so a Change's fact (its
// kind, place, field, reason and values) can't be kept as a fact without JSON (fundamental 5) or a new table;
// until that is ruled, each line is kept as its words (design §2.9 wants words from code when shown).
func listingItems(changes []Change) []NoticeItem {
	out := make([]NoticeItem, 0, len(changes))
	for _, c := range changes {
		detail := c.Detail()
		switch c.Kind {
		case ChangeOldFileNotRemoved, ChangeCopyUnchecked:
			detail = strings.TrimPrefix(textOf(c.Old)+": "+c.Field, ": ") // the whole path and the cause, behind Details only
		case ChangeSpaceNotGivenBack:
			detail = c.Field
		case ChangeFileNotCarried:
			if c.Reason == reasonLeftHere && c.Field != "" {
				detail = textOf(c.Old) + ": " + c.Field
			}
		}
		out = append(out, NoticeItem{Subject: c.Words(), Detail: detail})
	}
	return out
}
