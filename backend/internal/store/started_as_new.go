package store

import (
	"path/filepath"
	"strconv"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// A start that makes a new HOPS (FreshInstall) in a data folder that already holds backups from before (Task 8.39;
// owner, 2026-12-29). A database emptied by accident looks the same as a first start, so HOPS starts as new either way;
// the backups are what tells them apart, and the signed-in admin is told of them and where to restore one. The notice
// stays until it is dismissed, a backup is restored (restoreReplaces) or HOPS is factory reset (resetTx).

// StartedAsNewKind is that notice's kind. Its Subject: how many backups there were, or startedAsNewNoLook.
const StartedAsNewKind = "started-as-new"

// startedAsNewNoLook is the Subject when HOPS couldn't look in the backups folder: not known is never "none".
const startedAsNewNoLook = "no-look"

// BackupsFromBefore counts the backup files in the data folder dataDir: the ones Settings › Backups will list as files
// that aren't in its list, as a new HOPS has a list with none of them. Asked before a new install is made, so nothing
// this start writes is counted. No backups folder is none; one that can't be looked in is an error.
func BackupsFromBefore(dataDir string) (int, error) {
	in, err := readBackupsFolder(filepath.Join(dataDir, BackupsFolder))
	return len(in.files), err
}

// StartedAsNewNotice is the notice of a new install made at the moment at, from BackupsFromBefore's answer. ok false:
// a true first install, which has nothing to tell.
func StartedAsNewNotice(found int, lookErr error, at int64) (n NewNotice, ok bool) {
	n = NewNotice{Kind: StartedAsNewKind, Subject: strconv.Itoa(found), At: at}
	if lookErr != nil {
		n.Subject = startedAsNewNoLook
	}
	return n, lookErr != nil || found > 0
}

// startedAsNewWords: what happened, that it may be what the admin wanted, and if not, how to restore a backup, by the
// names Settings › Backups shows. A subject it can't read (only a damaged row could hold one) is said with no count.
func startedAsNewWords(n ShownNotice) string {
	lead := "HOPS started as a new HOPS" + inBrackets(n.When) + ", with only its Sample dashboards: its data folder held "
	restore := func(row string) string {
		return "on Settings › Backups, at the bottom, below \"Files in the backups folder that aren't in the list above\", click " +
			dbcheck.DownloadButton + " on " + row + ". Then click Add a backup from a file, at the top of that page, and choose " +
			"the file you downloaded. Then click " + dbcheck.RestoreButton + " on its row in the list"
	}
	const theOne = "the row of the one you want"
	if n.Subject == startedAsNewNoLook {
		return lead + "no dashboards. HOPS couldn't look in the backups folder there, so it doesn't know whether it holds " +
			"backups from before. " + plainerr.DataFolderCheckSentence + ". If you expected your own dashboards, then see " +
			"whether there is a backup to restore: " + restore(theOne)
	}
	found, which, row := "backups", "one of them", theOne
	if count, err := strconv.Atoi(n.Subject); err == nil && count > 0 {
		found = counted.Words(count, "backup", "backups")
		if count == 1 {
			which, row = "it", "its row"
		}
	}
	return lead + found + " from before, but no dashboards. If you meant to start again, there is nothing to do. If you " +
		"expected your own dashboards, restore " + which + ": " + restore(row)
}
