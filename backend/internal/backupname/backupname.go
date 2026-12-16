// Package backupname holds the names a backup file of the older backups folder (backups/) is given: its prefix, its
// endings, and the reason that names the safety backup before an upgrade; and the name of the copy of a damaged
// database kept aside (DamagedCopyPrefix). One copy, for the old database package (its
// backup manager, until it goes), the store (which makes the safety backup of older data, and reads the folder at the
// upgrade) and the start. A leaf: it imports nothing of HOPS's, so every one of them can use it (the store imports the
// old database package, so neither can hold the names for the other).
package backupname

const (
	// Prefix starts every backup file's name.
	Prefix = "hops-backup-"
	// Suffix ends a plain backup file's name.
	Suffix = ".db"
	// CompressedSuffix ends the name of a compressed backup.
	CompressedSuffix = Suffix + ".gz"
	// UpgradeReasonPrefix starts the name of the safety backup taken at the first start of a newer HOPS, before
	// anything is migrated (Task 199): "pre-upgrade-to-3.2.1".
	UpgradeReasonPrefix = "pre-upgrade-to-"
)

// UpgradeReason is the safety backup's reason before the upgrade to version.
func UpgradeReason(version string) string { return UpgradeReasonPrefix + version }

// DamagedCopyPrefix names the copy of a damaged database kept aside before a
// restore or a factory reset: hops.db.damaged-<time> in the data folder.
const DamagedCopyPrefix = ".damaged-"
