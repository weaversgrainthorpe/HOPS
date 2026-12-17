package store

import (
	"io/fs"
	"os"
	"time"
)

// What an old moment HOPS can't read becomes: the one rule, written here and nowhere else.
//
// Fundamental 6 item 2: a moment comes from HOPS's own clock only, never the database's, a file's date or the
// browser's. So every old moment HOPS can't read (a secret key's, a detector's, a one-time record's and so on,
// phase 2.2) becomes the upgrade's time, and the listing says so: unreadableMoment.
//
// The one NAMED EXCEPTION (owner, 2026-11-30, batch-2 review W7: "File's saved date (Recommended)"): an old
// backup whose time can't be read from its name (a name with no time HOPS can read, or a time in a zone HOPS
// doesn't know) goes by its file's saved date, because a backup's age decides which are cleared first; the
// listing says the time came from the file's saved date (ChangeBackupTime). That is backupSavedDate, and no other
// old moment ever uses a file's date.

// unreadableMoment is an old moment HOPS can't read: the upgrade's time (upgradeAt, HOPS's own clock).
func unreadableMoment(upgradeAt int64) int64 { return upgradeAt }

// backupSavedDate is the named exception: an old backup's file's saved date, in milliseconds (UTC).
func backupSavedDate(info fs.FileInfo) int64 { return info.ModTime().UTC().UnixMilli() }

// backupSavedDateWords ends the listing's line for a backup that goes by its file's saved date.
const backupSavedDateWords = "so Settings › Backups shows it at the time its file was last saved"

// changeMark is a file's saved date used only to tell whether the file changed since HOPS last read it (Settings ›
// Backups' old files, review 3.6e fixes G3): never a moment HOPS shows, stores or compares with its own clock, so the
// rule above holds. Read here, the one file that may read a file's saved date.
func changeMark(info fs.FileInfo) time.Time { return info.ModTime() }

// keepSavedDate gives the file at path the saved date info had: an older backup cleaned at the upgrade
// (cleanOlderBackup) keeps it, so the named exception above, and the release that made it, still read the same
// date. Never a moment HOPS shows, stores or compares; written here, the one file that touches a file's saved date.
func keepSavedDate(path string, info fs.FileInfo) error {
	return os.Chtimes(path, info.ModTime(), info.ModTime())
}
