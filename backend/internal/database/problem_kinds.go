package database

// The kinds and words of the backups' problems and the database check, written once here: the
// browser's copies (frontend/src/lib/generated/lists.ts BACKUP_PROBLEMS, CHECK_TRIGGERS,
// CHECK_PARTS, CHECK_OUTCOMES, PART_STATES) are generated from them by backend/cmd/twinsgen.

// BackupProblemKinds names every BackupProblem kind this package records, by a short name the
// browser uses (Settings › Backups says each in its own words). A new Problem* constant must be
// added here: problem_kinds_test.go fails until it is.
var BackupProblemKinds = map[string]string{
	"atticBlocked":        ProblemAtticBlocked,
	"atticDeleteFailed":   ProblemAtticDeleteFailed,
	"atticLarge":          ProblemAtticLarge,
	"restoreImages":       ProblemRestoreImages,
	"atticIndexRebuilt":   ProblemAtticIndexRebuilt,
	"restoreBackgrounds":  ProblemRestoreBackgrounds,
	"databaseDamaged":     ProblemDatabaseDamaged,
	"databaseProblems":    ProblemDatabaseProblems,
	"databaseUnchecked":   ProblemDatabaseUnchecked,
	"backupRefused":       ProblemBackupRefused,
	"damagedCopyKept":     ProblemDamagedCopyKept,
	"overNumber":          ProblemOverNumber,
	"markUnwritten":       ProblemMarkUnwritten,
	"backupSkippedBusy":   ProblemBackupSkippedBusy,
	"backupFailed":        ProblemBackupFailed,
	"rotationFailed":      ProblemRotationFailed,
	"restoreFailed":       ProblemRestoreFailed,
	"ceilingDeleted":      ProblemCeilingDeleted,
	"restoreRecovered":    ProblemRestoreRecovered,
	"noticesUnreadable":   ProblemNoticesUnreadable,
	"noticesUnsaved":      ProblemNoticesUnsaved,
	"journalLeft":         ProblemJournalLeft,
	"journalMode":         ProblemJournalMode,
	"appIcons":            ProblemAppIcons,
	"versionNote":         ProblemVersionNote,
	"upgradeBackupFailed": ProblemUpgradeBackupFailed,
	"tempFilesLeft":       ProblemTempFilesLeft,
}

// CheckTriggers are when a database check ran (CheckResult.Trigger), by a short name.
var CheckTriggers = map[string]string{
	"atStart":      CheckAtStart,
	"beforeBackup": CheckBeforeBackup,
	"byButton":     CheckByButton,
	"afterSave":    CheckAfterSave,
}

// CheckParts are the check's parts, in the order they run.
var CheckParts = []string{PartFile, PartTables, PartLinks, PartData}

// CheckOutcomes are a check's outcomes (CheckResult.Outcome).
var CheckOutcomes = []string{CheckOK, CheckProblems, CheckDamaged, CheckBusy, CheckFailed}

// PartStates are a part's states (CheckPart.State).
var PartStates = []string{PartOK, PartProblems, PartCouldnt, PartSkipped}

// How the database file itself was found (CheckResult.Physical).
const (
	PhysicalSound     = "sound"
	PhysicalDamaged   = "damaged"
	PhysicalUnchecked = "unchecked"
)

// PhysicalStates are how the database file itself was found.
var PhysicalStates = []string{PhysicalSound, PhysicalDamaged, PhysicalUnchecked}

// FindingKinds are what a check's finding is about (CheckFinding.Kind).
var FindingKinds = []string{FindingDamaged, FindingLink, FindingData}
