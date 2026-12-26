package store

// The answers of Settings › Backups' routes (phase 3.6a), sent as they are; the browser's types are generated
// from these (cmd/twinsgen).

// The reasons other packages give Make.
const (
	BackupStartup       = backupStartup
	BackupBeforeSave    = backupBeforeSave
	BackupByYou         = backupByYou
	BackupBeforeRestore = backupBeforeRestore
	BackupBeforeReset   = backupBeforeReset
	BackupBeforeUpgrade = backupBeforeUpgrade
	BackupFromFile      = backupAdded // added from a file (Add a backup from a file)
)

// The kinds of leftover file Delete takes.
const (
	LeftoverBackupFile  = "backup-file"
	LeftoverPictureFile = "picture-file"
	LeftoverOldFile     = "old-file" // an old file HOPS no longer uses (OldFiles), named by its path in the data folder
)

// BackupRow is one backup in the list.
type BackupRow struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	// CreatedAt: when the backup was made (UTC, ending in Z); an added one keeps its own time.
	CreatedAt string `json:"createdAt"`
	// AddedAt: set only for a backup added from a file: when it was added.
	AddedAt string `json:"addedAt,omitempty"`
	// MadeAtUnknown: an added backup whose file didn't say when it was made: CreatedAt is when it was added, and
	// it is counted as the oldest.
	MadeAtUnknown bool `json:"madeAtUnknown,omitempty"`
	// Reason: why it was made (one of BackupReasons, as stored); UpgradeTo: the release a before-upgrade backup
	// was for ("" when not known).
	Reason    string `json:"reason" ts:"BackupReason"`
	UpgradeTo string `json:"upgradeTo,omitempty"`
	// BeforeChange: the change an automatic backup came before, in plain words, shown after "Before " (saving
	// "My Lab"); an added backup's is the one its file carried. "" when not known (made before 3.2).
	BeforeChange string `json:"beforeChange,omitempty"`
	Pinned       bool   `json:"pinned"`
	Damaged      bool   `json:"damaged,omitempty"`
	Unchecked    bool   `json:"unchecked,omitempty"`
	// FileMissing: the backup's file is gone from the backups folder; it can only be deleted.
	FileMissing bool `json:"fileMissing,omitempty"`
}

// BackupLeftover is a file HOPS has no details of.
type BackupLeftover struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	// SizeUnknown: HOPS couldn't read the file's size (Size is then 0).
	SizeUnknown bool `json:"sizeUnknown,omitempty"`
	// SavedAt: a backup file's saved date (UTC, ending in Z), which names its download; "" when it couldn't be read.
	SavedAt string `json:"savedAt,omitempty"`
}

// BackupLeftovers are the leftover files Settings › Backups lists with Delete.
type BackupLeftovers struct {
	// BackupFiles: backup files in the backups folder that HOPS has no details of.
	BackupFiles []BackupLeftover `json:"backupFiles"`
	// NotBackupFiles: things in the backups folder named like a backup that aren't a file (said; not deleted by HOPS).
	NotBackupFiles []string `json:"notBackupFiles,omitempty"`
	// PictureFiles: files in the pictures folder that nothing uses and no backup needs.
	PictureFiles []BackupLeftover `json:"pictureFiles"`
	// PictureFilesError: HOPS couldn't look in the pictures folder (plain words); never shown as none.
	PictureFilesError string `json:"pictureFilesError,omitempty"`
	// PictureFilesWait: why the picture files can't be deleted yet, and what to do first; absent when they can.
	PictureFilesWait string `json:"pictureFilesWait,omitempty"`
	// OldFiles: old files HOPS no longer uses, listed under OldFilesHeading (phase 3.6e).
	OldFiles []OldFile `json:"oldFiles"`
	// OldFilesError: HOPS couldn't look for them (plain words); never shown as none.
	OldFilesError string `json:"oldFilesError,omitempty"`
}

// BackupRetention is Number of backups kept as the clean-up applies it.
type BackupRetention struct {
	Count int `json:"count"`
	// Unusable: when the saved number can't be used (Count is then the default), the sentence that says so, the
	// start-up notice's own words (api backupCountUnusableWords); the page shows it as it is, with no copy of its own.
	// The one field for that fact (review 3.6c list r9, R9-11).
	Unusable         string `json:"unusable,omitempty"`
	CleanupWaitUntil string `json:"cleanupWaitUntil,omitempty"`
	// CleanupWaitUnread: HOPS couldn't read whether an upgrade's wait applies, so CleanupWaitUntil is a day's wait to be
	// safe (not the upgrade's).
	CleanupWaitUnread bool `json:"cleanupWaitUnread,omitempty"`
}

// BackupsAnswer is GET /api/backups.
type BackupsAnswer struct {
	Backups   []BackupRow     `json:"backups"`
	Problems  []BackupProblem `json:"problems"`
	Retention BackupRetention `json:"retention"`
	Leftovers BackupLeftovers `json:"leftovers"`
	// PendingRestore: a restore is staged and waits for HOPS to restart.
	PendingRestore      bool           `json:"pendingRestore"`
	StartupPending      bool           `json:"startupPending"`
	StartupPendingSince string         `json:"startupPendingSince,omitempty"`
	StartupPendingLate  bool           `json:"startupPendingLate,omitempty"`
	Runtime             RestartRuntime `json:"runtime"`
	// CleanupDeletes: how many backups Clean up now would delete; absent when it couldn't be worked out.
	CleanupDeletes     *int          `json:"cleanupDeletes,omitempty"`
	DamagedCopies      []DamagedCopy `json:"damagedCopies,omitempty"`
	DamagedCopiesError string        `json:"damagedCopiesError,omitempty"`
}

// BackupProblem is something about the backups or the database the admin must be told (Settings › Backups shows
// each; phase 3.6c words them as notices from the typed facts).
type BackupProblem struct {
	Kind string `json:"kind"`
	// Trigger: why the backup was made (one of BackupReasons), when the problem is one backup's; when a database
	// check ran (dbcheck.CheckTriggers), when it is a check's.
	Trigger string `json:"trigger,omitempty"`
	// At: when it happened (UTC, ending in Z).
	At     string `json:"at"`
	Reason string `json:"reason"`
	// Count: how many problems (Check database's).
	Count         int  `json:"count,omitempty"`
	FileUnchecked bool `json:"fileUnchecked,omitempty"`
	// Backups: the old backups a clean-up couldn't delete (a rotation-failed problem), each as the page names a
	// backup; Count is then how many others it did delete.
	Backups []BackupNotDeleted `json:"backups,omitempty"`
	// BackupAt: when the backup a failed restore was of was made (UTC, ending in Z), "" when not known.
	BackupAt string `json:"backupAt,omitempty"`
}

// BackupAlreadyHad is Add a backup from a file's refusal (409) of a file whose database a listed backup holds
// (owner 2026-12-05: "Refuse, name the existing one"); the page names Existing as it names a backup.
type BackupAlreadyHad struct {
	Error    string      `json:"error"`
	Status   int         `json:"status"`
	Existing BackupNamed `json:"existing"`
}

// BackupNamed is what the page names a backup by: when it was made (UTC, ending in Z) and what made it.
type BackupNamed struct {
	Name      string `json:"name"` // which row it is; never shown
	CreatedAt string `json:"createdAt"`
	// MadeAtUnknown: an added backup whose file didn't say when it was made: CreatedAt is when it was added.
	MadeAtUnknown bool   `json:"madeAtUnknown,omitempty"`
	Reason        string `json:"reason" ts:"BackupReason"`
	UpgradeTo     string `json:"upgradeTo,omitempty"`
	BeforeChange  string `json:"beforeChange,omitempty"` // as BackupRow's
}

// BackupNotDeleted is a backup HOPS couldn't delete, with what the page names it by (its time, what made it), and
// why, in plain words (owner 2026-12-05: a backup is named by its time to the second, never its file name).
type BackupNotDeleted struct {
	CreatedAt string `json:"createdAt"`
	// MadeAtUnknown: an added backup whose file didn't say when it was made: CreatedAt is when it was added.
	MadeAtUnknown bool   `json:"madeAtUnknown,omitempty"`
	Reason        string `json:"reason" ts:"BackupReason"`
	UpgradeTo     string `json:"upgradeTo,omitempty"`
	BeforeChange  string `json:"beforeChange,omitempty"` // as BackupRow's
	Why           string `json:"why"`
}

// DamagedCopy is a copy of a damaged database HOPS set aside in its data folder.
type DamagedCopy struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"createdAt"`
	// RestoreFailed: the backup's unpacked file a restore that failed at a start set aside, not a damaged database.
	RestoreFailed bool `json:"restoreFailed,omitempty"`
}

// BackupMade is POST /api/backups.
type BackupMade struct {
	Success bool   `json:"success"`
	Name    string `json:"name"`
	// Path: the backup's file name (kept for pages that read it; never a folder on the server).
	Path      string `json:"path"`
	Message   string `json:"message"`
	Unchecked bool   `json:"unchecked,omitempty"`
}

// BackupCount is how the backups stand against Number of backups kept.
type BackupCount struct {
	Total              int    `json:"total"`
	Number             int    `json:"number"`
	KeptUntilDeleted   int    `json:"keptUntilDeleted"`
	NextCleanupDeletes int    `json:"nextCleanupDeletes"`
	Held               bool   `json:"held,omitempty"`
	FirstCleanupFrom   string `json:"firstCleanupFrom,omitempty"`
}

// BackupAdded is POST /api/backups/upload.
type BackupAdded struct {
	Success bool   `json:"success"`
	Name    string `json:"name"`
	Images  int    `json:"images"`
	Message string `json:"message"`
	Warning string `json:"warning,omitempty"`
	// MadeAtUnknown: the file didn't say when the backup was made (said on its row; counted as the oldest).
	MadeAtUnknown bool         `json:"madeAtUnknown,omitempty"`
	Count         *BackupCount `json:"count,omitempty"`
	CountError    string       `json:"countError,omitempty"`
}

// BackupPicturesPlan is GET /api/backups/{name}?images=1: the pictures the download would be without.
type BackupPicturesPlan struct {
	Missing []string `json:"missing"`
}

// BackupDeletion is one backup Clean up now would delete, and why.
type BackupDeletion struct {
	Name string `json:"name"`
	// Why: why the clean-up would delete it, in plain words.
	Why          string `json:"why"`
	Reason       string `json:"reason" ts:"BackupReason"`
	UpgradeTo    string `json:"upgradeTo,omitempty"`
	BeforeChange string `json:"beforeChange,omitempty"` // as BackupRow's
	CreatedAt    string `json:"createdAt"`
	// MadeAtUnknown: an added backup whose file didn't say when it was made: CreatedAt is when it was added.
	MadeAtUnknown bool  `json:"madeAtUnknown,omitempty"`
	Size          int64 `json:"size"`
}

// BackupCleanupPlan is GET /api/backups/cleanup.
type BackupCleanupPlan struct {
	Deletions []BackupDeletion `json:"deletions"`
	Retention BackupRetention  `json:"retention"`
	// Pictures: how many picture files only these backups use (deleted with them), and their size together.
	Pictures      int   `json:"pictures"`
	PicturesBytes int64 `json:"picturesBytes"`
	// PicturesError: HOPS couldn't work those out (plain words); never shown as none.
	PicturesError string `json:"picturesError,omitempty"`
}

// BackupCleanupDone is POST /api/backups/cleanup.
type BackupCleanupDone struct {
	Deleted []string `json:"deleted"`
	// Pictures: how many picture files only those backups needed were deleted with them.
	Pictures int    `json:"pictures"`
	Error    string `json:"error,omitempty"`
	// Failed: each backup it couldn't delete (Error says it in HOPS's words too).
	Failed []BackupNotDeleted `json:"failed,omitempty"`
	// Warning: what the picture sweep after them couldn't do (plain words), "" when it finished.
	Warning string `json:"warning,omitempty"`
}

// LeftoverNotDeleted is a picture file nothing uses that couldn't be deleted, and why (plain words).
type LeftoverNotDeleted struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

// LeftoversDeleted is DELETE /api/backups/leftover for picture files: how many went, how many were already gone
// (or are used now), and each one that couldn't be deleted.
type LeftoversDeleted struct {
	Deleted int                  `json:"deleted"`
	Gone    int                  `json:"gone"`
	Failed  []LeftoverNotDeleted `json:"failed"`
}
