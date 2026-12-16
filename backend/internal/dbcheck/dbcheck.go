// Package dbcheck holds what Check database and the backups' problems are named by, written once: the kinds of a
// check's findings, outcomes, triggers, parts and states; the result a check gives (CheckResult and its parts); the
// kinds of the backups' problems; the names of the Restore, Download and Delete buttons on Settings › Backups in an
// instruction; how long each check may take; and whether an error means the database file is damaged (MeansDamage).
// The browser's copies (frontend/src/lib/generated/lists.ts) are generated from them by backend/cmd/twinsgen. A leaf:
// it imports nothing of HOPS's, so the store, the api and the old database package (until it goes) all use it.
package dbcheck

import (
	"context"
	"errors"
	"strings"
	"time"

	"modernc.org/sqlite"
)

// Finding kinds.
const (
	FindingDamaged = "damaged" // the file itself
	FindingLink    = "link"    // a record points at one that isn't there
	FindingData    = "data"    // HOPS's own data fails its checks
)

// Check outcomes.
const (
	CheckOK       = "ok"       // every part ran and found nothing
	CheckProblems = "problems" // the file is sound; links or data have problems
	CheckDamaged  = "damaged"  // the file is damaged
	CheckBusy     = "busy"     // a part couldn't run: the database was busy or it took too long
	CheckFailed   = "failed"   // a part couldn't run: another error
)

// When a check ran.
const (
	CheckAtStart      = "start"
	CheckBeforeBackup = "backup"
	CheckByButton     = "button"
	// CheckAfterSave: after a save, while problems are on record, so a fixed
	// one's notice goes at once (review M3).
	CheckAfterSave = "save"
)

// Problem kinds the check records (shown as notices, like the backup ones).
const (
	// ProblemDatabaseDamaged: the file is damaged. Not dismissible; kept
	// across restarts (backups/.notices.json) until a check finds it sound.
	ProblemDatabaseDamaged = "database-damaged"
	// ProblemDatabaseProblems: links or data have problems (Count of them).
	ProblemDatabaseProblems = "database-problems"
	// ProblemDatabaseUnchecked: the last check couldn't run in full.
	ProblemDatabaseUnchecked = "database-unchecked"
	// ProblemBackupRefused: a backup wasn't made because the file is damaged.
	ProblemBackupRefused = "backup-refused-damaged"
	// ProblemDamagedCopyKept: a damaged database was kept aside before a
	// restore or a factory reset. Dismissible; kept across restarts.
	ProblemDamagedCopyKept = "damaged-copy-kept"
	// ProblemOverNumber: the backups couldn't be counted, so the clean-up
	// deleted none (Task 172; since Task 187 pinned backups don't count, so
	// they can no longer fill the number).
	ProblemOverNumber = "over-number"
	// ProblemMarkUnwritten: a "made without a check" mark couldn't be written. Dismissible.
	ProblemMarkUnwritten = "mark-unwritten"
	// ProblemBackupSkippedBusy: the backup before a save wasn't made because
	// another backup was still running after SaveBackupWait.
	ProblemBackupSkippedBusy = "backup-skipped-busy"
)

// How long each check may take before it is "couldn't finish" (variables so
// tests can shorten them).
var (
	QuickCheckTimeout  = 2 * time.Minute
	FullCheckTimeout   = 10 * time.Minute
	BackupCheckTimeout = 30 * time.Second
)

// CheckFinding is one problem the check found, in plain words.
type CheckFinding struct {
	Kind string `json:"kind"`
	// Text says what is wrong, in plain words.
	Text string `json:"text"`
	// Place is where it is (a dashboard, tab, folder or tile, by name and
	// id), for Locate and Edit…: set by the data checker.
	Place any `json:"place,omitempty"`
}

// CheckResult is one run of the check.
type CheckResult struct {
	Outcome string `json:"outcome"`
	// Full: integrity_check (Check database) rather than quick_check.
	Full    bool   `json:"full"`
	Trigger string `json:"trigger"`
	// StartedAt and CheckedAt are UTC (RFC 3339, ending in Z).
	StartedAt time.Time `json:"startedAt"`
	CheckedAt time.Time `json:"checkedAt"`
	TookMs    int64     `json:"tookMs"`
	// Physical is PhysicalSound, PhysicalDamaged or PhysicalUnchecked.
	Physical string `json:"physical"`
	// DamagedReason is the damage in plain words, for the old manager's health record (HOPS's own; never sent: the page
	// says "HOPS's database is damaged" in its own words, round 29).
	DamagedReason string `json:"-"`
	// Count is every problem found; Findings the first maxKeptFindings.
	Count    int            `json:"count"`
	Findings []CheckFinding `json:"findings"`
	// Unchecked names each part that couldn't run, with why, in plain words.
	Unchecked []string `json:"unchecked,omitempty"`
	// UncheckedFacts are Unchecked as facts, for the report of a start that upgraded the data or applied a restore
	// (review 3.6d D2: typed, worded when shown, the raw words only as the line's technical side): HOPS's own, never
	// sent.
	UncheckedFacts []UncheckedFact `json:"-"`
	// Skipped names the parts not run because the file is damaged: that is
	// "damaged", never "couldn't check" (review I2).
	Skipped []string `json:"skipped,omitempty"`
	// DataChecked: HOPS's own data was checked (it isn't before the data
	// checker is installed, e.g. the backup taken before a start-up conversion).
	DataChecked bool `json:"dataChecked"`
	// Parts is what was checked, part by part, in the order they run: always
	// all four (file, tables, links, data), each with its own state (Task 178).
	Parts []CheckPart `json:"parts"`
}

// UncheckedFact is a part the check couldn't run: which (a CheckPart name), why (a kind the store words), and the raw
// technical words (logged, never shown).
type UncheckedFact struct {
	Part, Why, Detail string
}

// The check's parts (Task 178), as CheckPart.Part names them.
const (
	PartFile   = "file"   // quick_check, or integrity_check for the full check
	PartTables = "tables" // the tables every HOPS database has
	PartLinks  = "links"  // foreign_key_check
	PartData   = "data"   // HOPS's own data (the data checker)
)

// A part's state.
const (
	PartOK       = "ok"       // it ran and found nothing
	PartProblems = "problems" // it ran and found Problems
	PartCouldnt  = "couldnt"  // it couldn't run (Reason says why)
	PartSkipped  = "skipped"  // not run, because the file is damaged
)

// CheckPart is one part of a check: its state and what it counted. A count
// that wasn't taken is absent, never 0.
type CheckPart struct {
	Part  string `json:"part"`
	State string `json:"state"`
	// Reason is why it couldn't run, in plain words (couldnt only).
	Reason string `json:"reason,omitempty"`
	// Problems is how many problems it found (each one is a finding).
	Problems int `json:"problems"`
	// Damaged: what it found is damage to the file (said in the damage box).
	Damaged bool `json:"damaged,omitempty"`
	// Stopped: the damage came as an error that stopped the part's read, so
	// it didn't read to the end (and counted nothing).
	Stopped bool `json:"stopped,omitempty"`
	// SizeBytes is the database's size (file).
	SizeBytes *int64 `json:"sizeBytes,omitempty"`
	// Required is how many tables every HOPS database must have, RequiredFound
	// how many of them are there, InFile how many tables the file holds (tables).
	Required      *int `json:"required,omitempty"`
	RequiredFound *int `json:"requiredFound,omitempty"`
	InFile        *int `json:"inFile,omitempty"`
	// LinkKinds is how many kinds of link (one list's records pointing at
	// another's) were checked (links).
	LinkKinds *int `json:"linkKinds,omitempty"`
	// Counts is what the data checker walked (data), when it read the document.
	Counts *DataCounts `json:"counts,omitempty"`
	// BackupsChecked is how many backup files were checked (backups, Task 187);
	// Problems is how many of them are damaged.
	BackupsChecked *int `json:"backupsChecked,omitempty"`
	// UncheckedBackups are the backup files the backups part couldn't check,
	// each with why (Task 187 review 2): the page names them by their date.
	UncheckedBackups []UncheckedBackup `json:"uncheckedBackups,omitempty"`
	// Outside lists the outside pictures found (outside, Task 195), at most MaxOutsideListed;
	// Problems counts every one.
	Outside []any `json:"outside,omitempty"`
}

// UncheckedBackup is one backup file Check database couldn't check.
type UncheckedBackup struct {
	// CreatedAt is when it was made, UTC with a Z; "" when its details
	// couldn't be read (then it has no date to name it by).
	CreatedAt string `json:"createdAt,omitempty"`
	// Kind is what made it: the backup's stored reason (the new tables), or BackupInfo.Kind (the old manager).
	Kind string `json:"kind,omitempty"`
	// UpgradeTo is the version an upgrade backup was made for (the new tables; "" otherwise).
	UpgradeTo string `json:"upgradeTo,omitempty"`
	// Rest: the check was stopped, and this stands for the backups not reached.
	Rest bool `json:"rest,omitempty"`
	// Why it couldn't be checked, in plain words.
	Why string `json:"why"`
}

// DataCounts is what the data checker walked: filled in as it goes, so a check
// stopped partway says how far it got.
type DataCounts struct {
	// Read: the saved document was read, so the counts mean something.
	Read bool `json:"-"`
	// DashboardsTotal is how many dashboards there are; Dashboards how many
	// were checked.
	DashboardsTotal int `json:"dashboardsTotal"`
	Dashboards      int `json:"dashboards"`
	Tabs            int `json:"tabs"`
	Folders         int `json:"folders"`
	// Tiles is every tile, notes included, and Notes the note tiles: the
	// same way Import counts them.
	Tiles int `json:"tiles"`
	Notes int `json:"notes"`
	// Pictures is how many different icons and background pictures the
	// dashboards, tabs, folders and tiles show (each once, however many
	// places show it).
	Pictures int `json:"pictures"`
}

// Sound reports whether the file was checked and found sound.
func (r CheckResult) Sound() bool { return r.Physical == PhysicalSound }

// CheckStatus is what Settings › Backups shows: the last check, and the one
// running now.
type CheckStatus struct {
	Running        bool   `json:"running"`
	RunningSince   string `json:"runningSince,omitempty"`
	RunningTrigger string `json:"runningTrigger,omitempty"`
	RunningFull    bool   `json:"runningFull,omitempty"`
	// RunningPart is the part the running check is on (1-based) of
	// RunningParts (4, or 3 without the data part), named RunningPartName.
	RunningPart     int          `json:"runningPart,omitempty"`
	RunningParts    int          `json:"runningParts,omitempty"`
	RunningPartName string       `json:"runningPartName,omitempty"`
	Last            *CheckResult `json:"last"`
	// LastFullAt is when the full check last ran, UTC (none: "").
	LastFullAt string `json:"lastFullAt,omitempty"`
	// Damaged is the damage on record, whatever the latest check said (a
	// quick check can pass while damage the full check found is on record):
	// the page shows "damaged" whenever it is set (review I3).
	Damaged *DamageOnRecord `json:"damaged,omitempty"`
	// CleanupHeld: the database is damaged, so no older backup is deleted (not
	// after a backup, nor by the daily clean-up or Clean up now) until a check
	// finds it sound or a backup is restored.
	CleanupHeld bool `json:"cleanupHeld,omitempty"`
	// NotRecorded: what the checks couldn't write to the database's record (when the full check ran; that a sound
	// check took the damage away), in plain words, for Settings › Database ("" none; review 3.6d D10).
	NotRecorded string `json:"notRecorded,omitempty"`
}

// DamageOnRecord is the damage the check has on record.
type DamageOnRecord struct {
	// Reason is the damage in plain words, kept by HOPS; never sent (nothing on the page shows it: round 29).
	Reason string `json:"-"`
	// Since is when it was first found (UTC).
	Since string `json:"since"`
	// ByFull: only the full check found it (a quick check can't see it).
	ByFull bool `json:"byFull,omitempty"`
}

// Failure is why a part of the check couldn't run: busy (or out of time),
// damaged (SQLite says the file is), or another failure.
type Failure int

const (
	FailOther Failure = iota
	FailBusy
	FailTimeout
	FailDamaged
)

// MeansDamage: err, from reading or checking a database, says the file is damaged or not a database at all
// (SQLite's own "corrupt" or "not a database"); any other error (busy, a time limit, the disk) means HOPS couldn't
// check it, never that it is damaged (R2; 3.6b review S11).
func MeansDamage(err error) bool {
	return err != nil && Classify(context.Background(), err) == FailDamaged
}

// Classify says what an error from the check means. A database that
// is busy or took too long is "couldn't check", never "damaged".
func Classify(ctx context.Context, err error) Failure {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return FailTimeout
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		switch se.Code() & 0xff {
		case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED
			return FailBusy
		case 11, 26: // SQLITE_CORRUPT, SQLITE_NOTADB
			return FailDamaged
		}
	}
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "database is locked") || strings.Contains(s, "sqlite_busy"):
		return FailBusy
	case strings.Contains(s, "malformed") || strings.Contains(s, "not a database"):
		return FailDamaged
	}
	return FailOther
}

// RestoreButton is THE name of the Restore button on a backup's row on Settings › Backups in an instruction. The
// button shows only its icon (a circular arrow; "Restore" is its tooltip), so it is named the way HOPS names the
// pencil: by its look, with its name in brackets (review 3.6c list r7, R7-7). The page's own words use the same
// phrase (frontend/src/lib/utils/backupRetention.ts RESTORE_BUTTON).
const RestoreButton = "the circular-arrow button (Restore)"

// DeleteButton is THE name of the Delete button on a backup's row (and on the other rows of Settings › Backups: a
// failed restore's copy, a file that isn't in the list, an old file HOPS no longer uses) in an instruction. It shows
// only its icon (a bin; "Delete" is its tooltip), so it is named as RestoreButton is: by its look, with its name in
// brackets (review 3.6c list r9, R9-8; owner, 2026-12-07: the row's buttons stay icon-only). The page's own words use
// the same phrase (frontend/src/lib/utils/backupRetention.ts DELETE_BUTTON).
const DeleteButton = "the bin button (Delete)"

// DownloadButton is THE name of the Download button on a row of Settings › Backups in an instruction. It shows only its
// icon (a down arrow onto a line; "Download" is its tooltip), so it is named as RestoreButton and DeleteButton are: by
// its look, with its name in brackets (review 3.6c list r10, R10-3; owner O2 applied to its sibling). The page's own
// words use the same phrase (frontend/src/lib/utils/backupRetention.ts DOWNLOAD_BUTTON).
const DownloadButton = "the down-arrow button (Download)"

// PartBackups is Check database's fifth part (Task 187): every backup file is
// opened (unpacked first when compressed), given SQLite's quick check and
// checked for HOPS's tables. A damaged one is marked in the list ("This backup
// is damaged and can't be restored"), never counts towards Number of backups
// kept, and is never deleted by HOPS; a sound one loses any old mark. Only
// Check database runs it (the start check doesn't: it would slow every start).
const PartBackups = "backups"

// PartOutside is Check database's outside-pictures part (Task 195): any icon or background picture
// still at an outside address (put in by hand, say: HOPS copies them in or removes them only when old
// data arrives). It runs with Check database only, before the backups part. "None found" and "couldn't
// check" are different states, never one.
const PartOutside = "outside"

// Problem kinds recorded for the UI (Problems).
const (
	ProblemBackupFailed   = "backup-failed"
	ProblemRotationFailed = "rotation-failed"
	ProblemRestoreFailed  = "restore-failed"
	// ProblemCeilingDeleted: a 3.0/3.1 report, kept from before the upgrade
	// (Task 172 review #5): "HOPS deleted N automatic backups newer than D
	// days …" under the old settings, not yet dismissed. HOPS no longer makes
	// it; it is carried across as a dismissible report until dismissed.
	ProblemCeilingDeleted = "ceiling-deleted"
	// ProblemRestoreRecovered reports what startup did with an interrupted
	// restore (undone, or completed). Dismissible.
	ProblemRestoreRecovered = "restore-recovered"
	// ProblemNoticesUnreadable: the saved notices file couldn't be read
	// (a notice may be missing). Dismissible.
	ProblemNoticesUnreadable = "notices-unreadable"
	// ProblemNoticesUnsaved: notices couldn't be saved and will be lost on
	// restart. Not dismissible; cleared by the next successful save.
	ProblemNoticesUnsaved = "notices-unsaved"
	// ProblemJournalLeft: the restore journal couldn't be removed. Not
	// dismissible; retried before the next restore and at the next start.
	ProblemJournalLeft = "restore-journal-left"
	// ProblemJournalMode: SQLite would not use WAL for the data folder.
	// Not dismissible; it is checked at every start.
	ProblemJournalMode = "journal-mode"
	// ProblemAppIcons: the app icons couldn't be re-sorted, or the built-in Other apps category can't
	// be used (Task 154). Not dismissible; it is checked at every start.
	ProblemAppIcons = "app-icons"
	// ProblemVersionNote (Task 199): HOPS couldn't read which HOPS last ran on
	// the data (so it took the upgrade's safety backup to be safe), or couldn't
	// record itself (so the next start takes another). Dismissible; not kept
	// across restarts (each start says it again if it is still so).
	ProblemVersionNote = "version-note"
	// ProblemUpgradeBackupFailed (Task 199 review 1, I2): the safety backup before this start's upgrade
	// couldn't be made. Its own kind, so its notice never shares an id with a failed start-up backup's.
	// Not dismissible; kept for the whole run.
	ProblemUpgradeBackupFailed = "upgrade-backup-failed"
)

// ProblemTempFilesLeft: the start sweep couldn't remove the temporary files
// an interrupted backup, upload, download or restore left (Task 187 review F19).
const ProblemTempFilesLeft = "temp-files-left"

// Problem kinds for images and the attic.
const (
	// ProblemAtticBlocked: a backup (or the live DB) couldn't be read, so the
	// attic sweep deleted nothing. Sticky; cleared by the next sweep that works.
	ProblemAtticBlocked = "attic-blocked"
	// ProblemAtticDeleteFailed: unreferenced attic files couldn't be removed.
	// Sticky; cleared by the next sweep that removes everything it should.
	ProblemAtticDeleteFailed = "attic-delete-failed"
	// ProblemAtticLarge: the attic is bigger than AtticLargeBytes. Sticky
	// while it is.
	ProblemAtticLarge = "attic-large"
	// ProblemRestoreImages: after a restore, images the restored data uses are
	// missing, or couldn't be installed. Dismissible; kept across restarts.
	ProblemRestoreImages = "restore-images"
	// ProblemAtticIndexRebuilt: the attic index was missing or damaged and was
	// rebuilt from the backups' records. Dismissible; kept across restarts.
	ProblemAtticIndexRebuilt = "attic-index-rebuilt"
)

// ProblemRestoreBackgrounds: a restore didn't put the backgrounds list back
// (an older backup without one, or it couldn't be written). Dismissible.
const ProblemRestoreBackgrounds = "restore-backgrounds"
