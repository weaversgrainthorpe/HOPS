package database

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

const (
	// BackupPrefix is the prefix for backup files
	BackupPrefix = "hops-backup-"
	// BackupSuffix is the suffix for backup files
	BackupSuffix = ".db"
	// PreV3MigrationReason names the synchronous backup taken just before the
	// one-way v2→v3 config migration. It is the only whole-DB copy of the v2
	// data (the rollback path to v2.2.1), so rotation never deletes it.
	PreV3MigrationReason = configdoc.BackupReasonPreV3Migration
	// PreLayoutUpgradeReason names the synchronous backup taken just before
	// the one-way 3.0/3.1 → 3.2 layout upgrade (layoutVersion 2 → 3). It is
	// the rollback path to 3.1.0, so rotation never deletes it either.
	PreLayoutUpgradeReason = configdoc.BackupReasonPreLayoutUpgrade
	// UpgradeReasonPrefix starts the name of the safety backup taken at the
	// first start of a newer HOPS, before anything is migrated (Task 199):
	// "pre-upgrade-to-3.2.1". When the data also needs a conversion, that
	// backup takes the conversion's name instead (PreV3MigrationReason,
	// PreLayoutUpgradeReason), so one upgrade never makes two.
	UpgradeReasonPrefix = "pre-upgrade-to-"
	// UploadedReason names a backup the admin uploaded (never restored
	// automatically; it is restored like any other backup).
	UploadedReason = "uploaded"
	// StartupReason names the automatic backup taken when HOPS starts.
	StartupReason = "startup"
	// ConfigUpdateReason names the automatic backup taken before a save.
	ConfigUpdateReason = "pre-config-update"
	// ManualReason names a backup the admin asked for (Create backup).
	ManualReason = "manual"
	// RestoreReason names the safety backup taken before a restore.
	RestoreReason = "pre-restore"
	// FactoryResetReason names the safety backup taken before a factory reset.
	FactoryResetReason = "pre-factory-reset"
	// PendingRestoreSuffix is appended to the DB path for a restore staged
	// to be applied on the next start (see RestoreBackup).
	PendingRestoreSuffix = ".restore-pending"
	// FailedRestoreSuffix is where a stage that could not be applied is set
	// aside (so it is not retried on every start), for the admin to inspect.
	FailedRestoreSuffix = ".restore-failed"
	// preApplySuffix: the current database (and its -wal/-shm) is moved
	// aside to this while a staged restore is put in place.
	preApplySuffix = ".pre-apply"
	// noticesFile (in the backups dir) keeps the dismissible backup notices
	// across restarts.
	noticesFile = ".notices.json"
	// maxBackupNameLen bounds a backup name taken from a request.
	maxBackupNameLen = 200
)

// UpgradeReason is the safety backup's reason before the upgrade to version.
func UpgradeReason(version string) string { return UpgradeReasonPrefix + version }

// IsUpgradeReason reports whether reason names a safety backup taken before an
// upgrade (the move from HOPS 2, the 3.2 upgrade, or any later one).
func IsUpgradeReason(reason string) bool {
	return reason == PreV3MigrationReason || reason == PreLayoutUpgradeReason || strings.HasPrefix(reason, UpgradeReasonPrefix)
}

// requiredTables are the tables every HOPS database has had since the
// oldest schema HOPS still migrates (see migration_safety_test.go). A file
// without them is not a HOPS database.
var requiredTables = []string{"users", "config", "app_settings"}

// backupNamePattern is the strict shape of a backup name: our prefix, then
// only letters, digits, '.', '_' and '-', then ".db" or ".db.gz" (compressed,
// Task 187). No separators, so a name can never leave the backups directory.
var backupNamePattern = regexp.MustCompile(`^` + regexp.QuoteMeta(BackupPrefix) + `[A-Za-z0-9._-]+(?:` + regexp.QuoteMeta(CompressedSuffix) + `|` + regexp.QuoteMeta(BackupSuffix) + `)$`)

// ValidateBackupName refuses anything that is not a plain backup file name
// (used for every name taken from a request: restore, delete, download).
func ValidateBackupName(name string) error {
	if len(name) > maxBackupNameLen || !backupNamePattern.MatchString(name) ||
		strings.Contains(name, "..") || filepath.Base(name) != name {
		return fmt.Errorf("invalid backup name: %q", name)
	}
	return nil
}

// Problem kinds recorded for the UI (Problems).
// BackupReasons are the reasons HOPS itself puts in a backup's name, written once here; the
// browser's words for each (Settings › Backups) use the generated copy,
// frontend/src/lib/generated/lists.ts BACKUP_REASONS (backend/cmd/twinsgen). The safety backup
// before a later upgrade is UpgradeReasonPrefix and its version; any other reason is one typed when
// the backup was asked for.
var BackupReasons = map[string]string{
	"startup":       StartupReason,
	"beforeChange":  ConfigUpdateReason,
	"uploaded":      UploadedReason,
	"beforeRestore": RestoreReason,
	"beforeReset":   FactoryResetReason,
	"beforeV3":      PreV3MigrationReason,
	"before32":      PreLayoutUpgradeReason,
	"manual":        ManualReason,
	"upgradePrefix": UpgradeReasonPrefix,
}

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

// BackupProblem is a backup failure the admin must see: what failed, when,
// and why. It stays until the condition is cleared (a later backup, rotation
// or restore that works).
type BackupProblem struct {
	Kind    string    `json:"kind"`
	Trigger string    `json:"trigger,omitempty"` // the backup's reason, e.g. "startup"
	At      time.Time `json:"at"`
	Reason  string    `json:"reason"`
	// Count is how many problems (the database check's links and data).
	Count int `json:"count,omitempty"`
	// FileUnchecked: the database check couldn't check the file itself (not
	// only the links or data). Backups and their clean-up go on as usual
	// (owner, Task 172: "Same rule, always"); the backup is marked.
	FileUnchecked bool `json:"fileUnchecked,omitempty"`
	// BackupAt: when the backup a failed restore was of was made (UTC, ending in Z), "" when not known.
	BackupAt string `json:"backupAt,omitempty"`
}

// SafetyBackupError means the backup taken before a destructive action
// failed, so the action was not done.
type SafetyBackupError struct{ Err error }

func (e *SafetyBackupError) Error() string { return "safety backup failed: " + e.Err.Error() }
func (e *SafetyBackupError) Unwrap() error { return e.Err }

// InvalidBackupError means a file is not a usable HOPS database.
type InvalidBackupError struct {
	// Reason is shown to the user: plain words, never a Go error or a path.
	Reason string
	// Err is the technical cause, for the log only (nil when Reason says it all).
	Err error
}

func (e *InvalidBackupError) Error() string {
	if e.Err != nil {
		return e.Reason + ": " + e.Err.Error()
	}
	return e.Reason
}

func (e *InvalidBackupError) Unwrap() error { return e.Err }

// ErrCleanupWhileDamaged refuses Clean up now while the database is damaged.
var ErrCleanupWhileDamaged = errors.New("HOPS's database is damaged, so it keeps every older backup until you restore one")

// ErrRestoreNeedsPassword: a restore was asked for without a new admin
// password (Task 187): nothing is restored.
var ErrRestoreNeedsPassword = errors.New("a restore needs a new admin password")

// ErrBackupNotFound is returned for a well-formed name with no such backup.
var ErrBackupNotFound = errors.New("backup not found")

// ErrInvalidBackupName is returned for a name ValidateBackupName refuses.
var ErrInvalidBackupName = errors.New("invalid backup name")

// FailureHooks inject failures for tests (a nil hook does nothing). Create
// runs before a backup is written; Remove replaces os.Remove in rotation.
type FailureHooks struct {
	Create func(reason string) error
	Remove func(path string) error
	// AfterGate runs between a backup's check and its copy (tests).
	AfterGate func(reason string)
	// Count fails CountAgainstNumber (tests: the count after an add can't be made).
	Count func() error
}

// BackupManager handles database backup operations
type BackupManager struct {
	dbPath    string
	backupDir string
	// restoreApplied: a restore was applied at this start (AfterRestore), so the outside pictures'
	// one-time pass runs (Task 195).
	restoreApplied bool

	mu sync.Mutex
	// pinMu orders a pin change against the clean-up's delete (SetPinned,
	// deletePlanned): never held with mu.
	pinMu sync.Mutex
	// failedLogged is the leftover-files list last logged (failedProblem logs
	// once per change; "" after a sweep with none). Guarded by mu.
	failedLogged string

	retention func() RetentionPolicy
	hooks     FailureHooks
	backupErr *BackupProblem // the latest failed backup, until one succeeds
	// upgradeErr: the safety backup before this start's upgrade failed (Task
	// 199). Kept for the whole run (a later backup doesn't make up for it); the
	// next start tries again.
	upgradeErr  *BackupProblem
	versionNote *BackupProblem // ProblemVersionNote, until dismissed
	// startupPending: the start-up backup has been started (asynchronously)
	// and hasn't finished yet, so an empty list means "the first backup is
	// being made", not "there are no backups" (Task 162, Q2). Guarded by mu.
	startupPending      bool
	startupPendingSince time.Time
	rotateErr           *BackupProblem // the latest cleanup that could not delete, until one works
	restore             *BackupProblem // a staged restore that could not be applied at startup
	recovered           *BackupProblem // an interrupted restore was undone / completed at startup, until dismissed
	oldCeiling          *BackupProblem // a 3.0/3.1 "deleted for the ceiling" report, carried across until dismissed
	// The notices file itself: unreadable/damaged at load (dismissible;
	// also cleared by the next successful save), and a save that failed
	// (not dismissible; cleared by the next successful save).
	noticesLoadErr *BackupProblem
	noticesSaveErr *BackupProblem
	journalErr     *BackupProblem // the restore journal couldn't be removed (retried before the next restore)
	journalMode    *BackupProblem // SQLite is not in WAL mode (set at startup)
	appIcons       *BackupProblem // the app icons' re-sort failed, or Other apps can't be used (set at startup)

	// The database check (dbcheck.go): the file is damaged (kept across
	// restarts), problems in the links or data, a check that couldn't run.
	dbDamaged   *BackupProblem
	dbProblems  *BackupProblem
	dbUnchecked *BackupProblem
	damagedKept *BackupProblem // a damaged database kept aside (dismissible, kept across restarts)
	overNumber  *BackupProblem // the backups couldn't be counted, so the clean-up deleted none
	// cleanupWait: the automatic clean-ups (after a backup, daily) delete
	// nothing before this moment (until the settings are read at start; for
	// good in the look-only preview). Clean up now is the admin's own choice
	// and doesn't wait. Guarded by mu.
	cleanupWait time.Time
	markErr     *BackupProblem // a "made without a check" mark couldn't be written (dismissible)
	createMu    sync.Mutex     // one backup at a time, check to clean-up (lock order: before mu and atticMu)
	chk         checkState

	// Uploaded images: the attic sweep's notices, and the restore's
	// image report (dismissible, kept across restarts).
	atticBlocked  *BackupProblem
	atticFailed   *BackupProblem
	atticLargeP   *BackupProblem
	restoreImages *BackupProblem
	// restoreBackgrounds: a restore didn't put the backgrounds list back (Task 187).
	restoreBackgrounds *BackupProblem
	// tempLeft: the start sweep couldn't remove leftover temporary files (Task 187).
	tempLeft     *BackupProblem
	liveDB       *sql.DB
	refCache     map[string]cachedRefs
	indexRebuilt *BackupProblem       // the attic index was rebuilt (dismissible, kept across restarts)
	hashCache    map[string]hashEntry // image hashes by path, valid while the file's fingerprint matches
	// atticMu serialises moves into and out of the attic with its sweep.
	atticMu sync.Mutex
}

// NewBackupManager creates a new backup manager
func NewBackupManager(dbPath string) *BackupManager {
	backupDir := filepath.Join(filepath.Dir(dbPath), "backups")
	bm := &BackupManager{
		dbPath:    dbPath,
		backupDir: backupDir,
	}
	bm.loadNotices()
	return bm
}

// persistedNotices is backups/.notices.json: the dismissible notices
// (restore-failed and the others below), kept until the admin dismisses them.
// An older file's "ceiling" notice (backups deleted for "Never keep more
// than", 3.0/3.1) is still read and kept until dismissed (Task 172 review #5).
type persistedNotices struct {
	Restore   *BackupProblem `json:"restore,omitempty"`
	Ceiling   *BackupProblem `json:"ceiling,omitempty"`
	Recovered *BackupProblem `json:"recovered,omitempty"`
	Images    *BackupProblem `json:"images,omitempty"`
	// Backgrounds: a restore didn't put the backgrounds list back (Task 187).
	Backgrounds *BackupProblem `json:"backgrounds,omitempty"`
	Index       *BackupProblem `json:"index,omitempty"`
	// Damaged: the database check found the file damaged (Task 169), kept so a
	// restart that can't check still says so, with when it was first found.
	Damaged *BackupProblem `json:"damaged,omitempty"`
	// DamagedByFull: that damage was found by the full check only, so the next
	// start runs the full check (Task 169 Q3).
	DamagedByFull bool `json:"damagedByFull,omitempty"`
	// LastFullCheck: when the full check (Check database) last ran (UTC).
	LastFullCheck *time.Time `json:"lastFullCheck,omitempty"`
	// DamagedKept: a damaged database was kept aside (dismissible).
	DamagedKept *BackupProblem `json:"damagedKept,omitempty"`
	// MarkUnwritten: a "made without a check" mark couldn't be written
	// (dismissible; kept, as the row stays unmarked).
	MarkUnwritten *BackupProblem `json:"markUnwritten,omitempty"`
}

// loadNotices reads the persisted notices. An unreadable file is itself
// shown (as a restore-failed-kind notice would be silent otherwise).
func (bm *BackupManager) loadNotices() {
	raw, err := os.ReadFile(filepath.Join(bm.backupDir, noticesFile))
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Error("cannot read the saved backup notices", "component", "backup", "error", err)
			bm.noticesLoadErr = &BackupProblem{Kind: ProblemNoticesUnreadable, At: time.Now(),
				Reason: "the saved backup notices could not be read (" + plainerr.Reason(err) + "); a notice may be missing"}
		}
		return
	}
	var pn persistedNotices
	if err := json.Unmarshal(raw, &pn); err != nil {
		slog.Error("the saved backup notices are damaged", "component", "backup", "error", err)
		bm.noticesLoadErr = &BackupProblem{Kind: ProblemNoticesUnreadable, At: time.Now(),
			Reason: "the saved backup notices are damaged (" + plainerr.LogsHaveReason + "); a notice may be missing"}
		return
	}
	bm.restore, bm.recovered, bm.restoreImages, bm.indexRebuilt = pn.Restore, pn.Recovered, pn.Images, pn.Index
	bm.restoreBackgrounds = pn.Backgrounds
	if pn.Ceiling != nil {
		c := *pn.Ceiling
		c.Kind = ProblemCeilingDeleted
		bm.oldCeiling = &c
	}
	bm.dbDamaged = pn.Damaged
	bm.damagedKept = pn.DamagedKept
	bm.markErr = pn.MarkUnwritten
	bm.chk.damagedByFull = pn.Damaged != nil && pn.DamagedByFull
	if pn.LastFullCheck != nil {
		bm.chk.lastFullAt = pn.LastFullCheck.UTC()
	}
}

// saveNoticesLocked writes the dismissible notices (bm.mu held). A failure
// becomes a non-dismissible notice (they would be lost on restart), cleared
// by the next successful save, which also clears a load error.
func (bm *BackupManager) saveNoticesLocked() {
	path := filepath.Join(bm.backupDir, noticesFile)
	err := func() error {
		if bm.restore == nil && bm.oldCeiling == nil && bm.recovered == nil && bm.restoreImages == nil && bm.restoreBackgrounds == nil && bm.indexRebuilt == nil && bm.dbDamaged == nil && bm.damagedKept == nil && bm.markErr == nil &&
			bm.chk.lastFullAt.IsZero() {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
			return nil
		}
		pn := persistedNotices{Restore: bm.restore, Ceiling: bm.oldCeiling, Recovered: bm.recovered, Images: bm.restoreImages, Backgrounds: bm.restoreBackgrounds, Index: bm.indexRebuilt,
			Damaged: bm.dbDamaged, DamagedByFull: bm.dbDamaged != nil && bm.chk.damagedByFull, DamagedKept: bm.damagedKept, MarkUnwritten: bm.markErr}
		if !bm.chk.lastFullAt.IsZero() {
			t := bm.chk.lastFullAt
			pn.LastFullCheck = &t
		}
		raw, _ := json.Marshal(pn)
		if err := os.MkdirAll(bm.backupDir, 0700); err != nil {
			return err
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, raw, 0600); err != nil {
			os.Remove(tmp) // #nosec G104 -- best-effort cleanup on an error path; the primary error is returned (logged), a leftover temp is swept at start
			return err
		}
		return os.Rename(tmp, path)
	}()
	if err != nil {
		slog.Error("cannot save the backup notices; they will be lost on restart", "component", "backup", "error", err)
		bm.noticesSaveErr = &BackupProblem{Kind: ProblemNoticesUnsaved, At: time.Now(),
			Reason: "backup notices couldn't be saved and will be lost on restart: " + plainerr.Reason(err)}
		return
	}
	bm.noticesSaveErr = nil // the load error stays until dismissed
}

var (
	sharedMu       sync.Mutex
	sharedManagers = map[string]*BackupManager{}
)

// SharedBackupManager returns the one manager for dbPath in this process, so
// that the startup backup (main) and the API see the same failure record.
func SharedBackupManager(dbPath string) *BackupManager {
	key := filepath.Clean(dbPath)
	if abs, err := filepath.Abs(key); err == nil {
		key = abs
	}
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if bm, ok := sharedManagers[key]; ok {
		return bm
	}
	bm := NewBackupManager(dbPath)
	sharedManagers[key] = bm
	return bm
}

// SetRetention sets where the retention policy comes from (the "Number of
// backups kept" setting). The policy is normalized (RetentionPolicy.Normalized).
func (bm *BackupManager) SetRetention(fn func() RetentionPolicy) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.retention = fn
}

// SetFailureHooks installs test failure hooks.
func (bm *BackupManager) SetFailureHooks(h FailureHooks) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.hooks = h
}

// Retention is the policy cleanup applies now.
func (bm *BackupManager) Retention() RetentionPolicy {
	bm.mu.Lock()
	fn := bm.retention
	bm.mu.Unlock()
	p := DefaultRetention
	if fn != nil {
		p = fn()
	}
	if w := bm.CleanupWait(); !w.IsZero() {
		p.CleanupWaitUntil = hopstime.Stamp(w)
	}
	return p.Normalized()
}

// Problems returns the backup failures the admin must see, oldest first.
func (bm *BackupManager) Problems() []BackupProblem {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	var out []BackupProblem
	for _, p := range []*BackupProblem{bm.restore, bm.upgradeErr, bm.versionNote, bm.backupErr, bm.rotateErr, bm.oldCeiling, bm.recovered, bm.noticesLoadErr, bm.noticesSaveErr, bm.journalErr, bm.journalMode, bm.appIcons,
		bm.atticBlocked, bm.atticFailed, bm.atticLargeP, bm.restoreImages, bm.restoreBackgrounds, bm.tempLeft, bm.indexRebuilt, bm.dbDamaged, bm.dbProblems, bm.dbUnchecked, bm.damagedKept, bm.overNumber, bm.markErr} {
		if p != nil {
			out = append(out, *p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// DismissProblem drops a dismissible notice (restore-failed and the other
// reports of what happened) and forgets it across restarts. It reports whether there
// was one; failures (backup, cleanup) are not dismissible.
func (bm *BackupManager) DismissProblem(kind string) bool {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	var had bool
	switch kind {
	case ProblemCeilingDeleted:
		had, bm.oldCeiling = bm.oldCeiling != nil, nil
	case ProblemRestoreFailed:
		had, bm.restore = bm.restore != nil, nil
	case ProblemRestoreRecovered:
		had, bm.recovered = bm.recovered != nil, nil
	case ProblemRestoreImages:
		had, bm.restoreImages = bm.restoreImages != nil, nil
	case ProblemRestoreBackgrounds:
		had, bm.restoreBackgrounds = bm.restoreBackgrounds != nil, nil
	case ProblemAtticIndexRebuilt:
		had, bm.indexRebuilt = bm.indexRebuilt != nil, nil
	case ProblemDamagedCopyKept:
		had, bm.damagedKept = bm.damagedKept != nil, nil
	case ProblemMarkUnwritten:
		had, bm.markErr = bm.markErr != nil, nil
	case ProblemVersionNote:
		had, bm.versionNote = bm.versionNote != nil, nil
		return had // not kept in the notices file
	case ProblemNoticesUnreadable:
		had, bm.noticesLoadErr = bm.noticesLoadErr != nil, nil
		return had // nothing in the file changes
	default:
		return false
	}
	if had {
		bm.saveNoticesLocked()
	}
	return had
}

// UpgradeBackupFailed reports whether the safety backup before this start's
// upgrade couldn't be made: the start then changes no data (review 1, I1).
func (bm *BackupManager) UpgradeBackupFailed() bool {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	return bm.upgradeErr != nil
}

// RecordVersionNote says what HOPS couldn't read or record about which HOPS
// last ran on the data (reason: whole sentences, plain words).
func (bm *BackupManager) RecordVersionNote(reason string) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.versionNote = &BackupProblem{Kind: ProblemVersionNote, At: time.Now().UTC(), Reason: reason}
}

// RecordJournalMode records that SQLite is not in WAL mode.
func (bm *BackupManager) RecordJournalMode(reason string) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.journalMode = &BackupProblem{Kind: ProblemJournalMode, At: time.Now(), Reason: reason}
}

// RecordAppIcons records what the app icons' start-up step couldn't do (ImportDashboardIcons' notice).
func (bm *BackupManager) RecordAppIcons(reason string) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.appIcons = &BackupProblem{Kind: ProblemAppIcons, At: time.Now(), Reason: reason}
}

// RecordJournalLeft records that the restore journal couldn't be removed.
func (bm *BackupManager) RecordJournalLeft(reason string) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	slog.Error("the restore journal couldn't be removed", "component", "backup",
		"file", bm.dbPath+restoreJournalSuffix, "error", reason)
	bm.journalErr = &BackupProblem{Kind: ProblemJournalLeft, At: time.Now(),
		Reason: "HOPS couldn't tidy up after the last restore (" + plainerr.LogsHaveReason + "). A new restore may be refused " +
			"until it can; HOPS tries again before the next restore and at each start"}
}

// RecordRestoreRecovery records what startup did with an interrupted
// restore, as a dismissible notice kept across restarts. detail (optional)
// is appended.
func (bm *BackupManager) RecordRestoreRecovery(o Outcome, detail ...string) {
	var reason string
	switch o {
	case OutcomeUndone:
		reason = "An interrupted restore was undone: HOPS is running on the data it had before the restore. Try the restore again from Settings › Backups"
	case OutcomeRecoveredApplied:
		reason = "The restore was applied (HOPS had stopped part-way through putting it in place, and finished it at this start)"
	default:
		return
	}
	for _, d := range detail {
		if d != "" {
			reason += ". " + d
		}
	}
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.recovered = &BackupProblem{Kind: ProblemRestoreRecovered, At: time.Now(), Reason: reason}
	bm.saveNoticesLocked()
}

// RecordRevisionFloorFailure records that ApplyRevisionFloor failed at start,
// as the same dismissible restore notice (added to one already there).
func (bm *BackupManager) RecordRevisionFloorFailure(err error) {
	retry := ". HOPS tries again at the next start"
	if errors.Is(err, ErrFloorUnknown) {
		retry = ""
	}
	reason := "HOPS couldn't raise the restored dashboards' revisions (" + err.Error() + "). A dashboard left open in edit mode " +
		"in another browser since before the restore could save over the restored one: reload that browser before you save there" + retry
	bm.mu.Lock()
	defer bm.mu.Unlock()
	if bm.recovered != nil {
		reason = bm.recovered.Reason + ". " + reason
	}
	bm.recovered = &BackupProblem{Kind: ProblemRestoreRecovered, At: time.Now(), Reason: reason}
	bm.saveNoticesLocked()
}

// RecordSignInScrubFailure records that the sign-ins couldn't be removed
// from the data just restored (ScrubLiveSignIns at start), as the same
// dismissible restore notice (added to one already there), with what to do.
func (bm *BackupManager) RecordSignInScrubFailure(err error) {
	reason := "HOPS couldn't remove the sign-ins that came with the restored backup (" + plainerr.Reason(err) + "), so a browser " +
		"signed in when that backup was made may still be signed in. To end every sign-in, change the password in Settings › Password"
	bm.mu.Lock()
	defer bm.mu.Unlock()
	if bm.recovered != nil {
		reason = bm.recovered.Reason + ". " + reason
	}
	bm.recovered = &BackupProblem{Kind: ProblemRestoreRecovered, At: time.Now(), Reason: reason}
	bm.saveNoticesLocked()
}

// RecordRestoreFailureWords records a restore the start couldn't apply, in the words given (the store's restore,
// phase 3.6b: store.RestoreFailedWords), with its technical detail and when its backup was made (ms, 0 when not
// known), as the same notice. Its technical side is the caller's to log (no screen shows it).
func (bm *BackupManager) RecordRestoreFailureWords(words string, backupMadeAt int64) {
	p := &BackupProblem{Kind: ProblemRestoreFailed, At: time.Now().UTC(), Reason: words}
	if backupMadeAt > 0 {
		p.BackupAt = hopstime.Stamp(time.UnixMilli(backupMadeAt))
	}
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.restore = p
	bm.saveNoticesLocked()
}

// RecordRestoreFailure records that a staged restore could not be applied
// at startup (main calls it with ApplyPendingRestore's error).
func (bm *BackupManager) RecordRestoreFailure(err error) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	slog.Error("restore could not be applied at start-up", "component", "backup", "error", err)
	bm.restore = &BackupProblem{Kind: ProblemRestoreFailed, At: time.Now(), Reason: plainerr.Reason(err)}
	bm.saveNoticesLocked()
}

// MarkStartupBackupPending records that the start-up backup is about to be
// made in the background; it ends when that backup succeeds or fails.
func (bm *BackupManager) MarkStartupBackupPending() {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.startupPending = true
	bm.startupPendingSince = time.Now()
}

// StartupBackupPending reports whether the start-up backup is still being
// made, and since when (so a backup that never finishes is said, with its start).
func (bm *BackupManager) StartupBackupPending() (bool, time.Time) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	return bm.startupPending, bm.startupPendingSince
}

func (bm *BackupManager) noteBackup(reason string, err error) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	if reason == StartupReason {
		bm.startupPending = false // finished: a failure is said by backupErr below
	}
	// The safety backup before an upgrade has its own place (Task 199): a later
	// backup at this start doesn't make up for it, so it isn't cleared by one.
	slot := &bm.backupErr
	if IsUpgradeReason(reason) {
		// Its own kind (review 1, I2): its notice id never matches a failed start-up backup's.
		bm.upgradeErr = nil
		if err != nil {
			why := plainerr.Reason(err)
			var de *DamagedError
			if errors.As(err, &de) {
				why = "HOPS's database is damaged (" + de.Reason + ")"
			}
			slog.Error("the safety backup before the upgrade failed", "component", "backup", "trigger", reason, "error", err)
			bm.upgradeErr = &BackupProblem{Kind: ProblemUpgradeBackupFailed, Trigger: reason, At: time.Now().UTC(), Reason: why}
		}
		return
	}
	var be *BackupBusyError
	if errors.As(err, &be) {
		*slot = &BackupProblem{Kind: ProblemBackupSkippedBusy, Trigger: reason, At: time.Now().UTC(), Reason: be.Error()}
		return
	}
	var de *DamagedError
	if errors.As(err, &de) {
		// Not made on purpose (the database check): its own words, not "check the disk space".
		*slot = &BackupProblem{Kind: ProblemBackupRefused, Trigger: reason, At: time.Now().UTC(), Reason: de.Reason}
		return
	}
	if err != nil {
		slog.Error("backup failed", "component", "backup", "trigger", reason, "error", err)
		*slot = &BackupProblem{Kind: ProblemBackupFailed, Trigger: reason, At: time.Now(), Reason: plainerr.Reason(err)}
		return
	}
	*slot = nil
}

func (bm *BackupManager) createHook(reason string) error {
	bm.mu.Lock()
	h := bm.hooks.Create
	bm.mu.Unlock()
	if h != nil {
		return h(reason)
	}
	return nil
}

func (bm *BackupManager) remove(path string) error {
	bm.mu.Lock()
	h := bm.hooks.Remove
	bm.mu.Unlock()
	if h != nil {
		return h(path)
	}
	return os.Remove(path)
}

// newBackupPath names a new backup "hops-backup-<timestamp>[-n]_<reason>.db.gz"
// (stored compressed since Task 187),
// the timestamp in UTC marked with a Z ("2026-11-25_04-20-57Z", tenet 13).
// Names from before 3.2 have no Z: they were in the server's own clock, and
// are still read (BackupReason); a backup's age comes from its file, never its
// name, so nothing about them changes. Timestamps have one-second resolution, so a second backup within the same
// second gets a "-2", "-3"... suffix instead of clashing with (or, on the
// file-copy path, overwriting) the first.
func (bm *BackupManager) newBackupPath(reason string) (string, string) {
	timestamp := hopstime.FileStamp(time.Now())
	safeReason := strings.ReplaceAll(reason, " ", "-")
	safeReason = strings.ReplaceAll(safeReason, "/", "-")
	stamp := timestamp
	for n := 2; ; n++ {
		stem := fmt.Sprintf("%s%s_%s", BackupPrefix, stamp, safeReason)
		name := stem + CompressedSuffix
		path := filepath.Join(bm.backupDir, name)
		_, errGz := os.Lstat(path)
		_, errDB := os.Lstat(filepath.Join(bm.backupDir, stem+BackupSuffix))
		if os.IsNotExist(errGz) && os.IsNotExist(errDB) {
			return name, path
		}
		stamp = fmt.Sprintf("%s-%d", timestamp, n)
	}
}

// manualReasonPattern is what is kept of a reason typed for a manual backup.
var manualReasonPattern = regexp.MustCompile(`[^a-z0-9-]`)

// SanitizeManualReason makes a requested backup reason safe for a file name
// (lower-case letters, digits and '-', at most 40) and refuses the reasons
// with a special meaning (the pinned pre-v3-migration and pre-3.2-upgrade
// ones, "uploaded"), and their look-alikes once sanitised: a typed
// "pre-3.2-upgrade" becomes "pre-3-2-upgrade", which would pass for HOPS's
// own copy in the Backups list.
func SanitizeManualReason(reason string) (string, error) {
	r := manualReasonPattern.ReplaceAllString(strings.ToLower(strings.TrimSpace(reason)), "-")
	if len(r) > 40 {
		r = r[:40]
	}
	if strings.Trim(r, "-") == "" {
		return ManualReason, nil
	}
	for _, reserved := range []string{PreV3MigrationReason, PreLayoutUpgradeReason, UploadedReason} {
		if r == reserved || r == manualReasonPattern.ReplaceAllString(reserved, "-") {
			return "", fmt.Errorf("%q is reserved for backups HOPS takes itself", r)
		}
	}
	// The safety backups before an upgrade (Task 199): "pre-upgrade-to-…".
	if strings.HasPrefix(r, UpgradeReasonPrefix) {
		return "", fmt.Errorf("%q is reserved for backups HOPS takes itself", r)
	}
	return r, nil
}

// CreateBackup creates a backup by copying the database file. Use
// CreateBackupWithDB while the database is open (WAL mode: a plain copy
// misses what is still in the WAL).
func (bm *BackupManager) CreateBackup(reason string) (string, error) {
	res, err := bm.createBackup(reason, nil)
	bm.noteBackup(reason, err)
	return res.Path, err
}

// BackupResult is a backup just made: where it is, and whether it was made
// while the file couldn't be checked (from that backup's own check, never
// read back from its mark: re-review T2).
type BackupResult struct {
	Path      string
	Unchecked bool
}

// CreateBackupResult is CreateBackupWithDB, also saying whether the backup was
// made while the file couldn't be checked (Create backup's answer).
func (bm *BackupManager) CreateBackupResult(db *sql.DB, reason string) (BackupResult, error) {
	res, err := bm.createBackup(reason, db)
	bm.noteBackup(reason, err)
	return res, err
}

// CreateBackupWithDB creates a backup using an open database connection
// (VACUUM INTO), so it is a consistent copy including the WAL. A failure is
// recorded (Problems) until a later backup succeeds.
func (bm *BackupManager) CreateBackupWithDB(db *sql.DB, reason string) (string, error) {
	res, err := bm.createBackup(reason, db)
	bm.noteBackup(reason, err)
	return res.Path, err
}

// CreateBackupUnlessCurrent is CreateBackupWithDB for the protected copies
// taken before a start-up conversion. If the newest existing copy of that
// reason already holds the live dashboards (the config row) and the live
// settings (every app_settings key and value), no new copy is taken and that
// copy's path is returned (existing=true). Without this, a start-up that dies
// after the copy would take another protected copy (never rotated away) on
// every restart until the disk was full. Any trouble reading the existing copy
// is logged at WARN and means "not the same": a new copy is taken, never
// skipped.
func (bm *BackupManager) CreateBackupUnlessCurrent(db *sql.DB, reason string) (path string, existing bool, err error) {
	if p := bm.newestHoldingCurrentData(db, reason); p != "" {
		return p, true, nil
	}
	path, err = bm.CreateBackupWithDB(db, reason)
	return path, false, err
}

// reuseSnapshot is what a protected copy must hold to stand in for a new one:
// the config row and the settings, key by key.
func reuseSnapshot(db *sql.DB) (string, error) {
	var config string
	if err := db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&config); err != nil {
		return "", fmt.Errorf("reading the config row: %w", err)
	}
	rows, err := db.Query("SELECT key, value FROM app_settings ORDER BY key")
	if err != nil {
		return "", fmt.Errorf("reading the settings: %w", err)
	}
	defer rows.Close() // #nosec G104 -- read-only query; nothing to lose on close
	var b strings.Builder
	b.WriteString(config)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return "", fmt.Errorf("reading the settings: %w", err)
		}
		fmt.Fprintf(&b, "\x00%q=%q", k, v)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("reading the settings: %w", err)
	}
	return b.String(), nil
}

func (bm *BackupManager) newestHoldingCurrentData(db *sql.DB, reason string) string {
	if db == nil {
		return ""
	}
	list, err := bm.ListBackups()
	if err != nil {
		slog.Warn("cannot list backups to look for a current protected copy; taking a new one", "component", "backup", "reason", reason, "error", err)
		return ""
	}
	suffix := "_" + strings.NewReplacer(" ", "-", "/", "-").Replace(reason)
	live, err := reuseSnapshot(db)
	if err != nil {
		slog.Warn("cannot read the live data to compare with the protected copy; taking a new one", "component", "backup", "reason", reason, "error", err)
		return ""
	}
	for _, b := range list { // newest first
		if !strings.HasSuffix(backupStem(b.Name), suffix) {
			continue
		}
		got, err := bm.readBackupReuseSnapshot(b.Path)
		if err != nil {
			slog.Warn("cannot read the existing protected copy; taking a new one", "component", "backup", "name", b.Name, "error", err)
			return ""
		}
		if got == live {
			return b.Path
		}
		return "" // only the newest copy of this reason counts
	}
	return ""
}

// readBackupReuseSnapshot is readReuseSnapshot of a backup, unpacked first
// when it is compressed.
func (bm *BackupManager) readBackupReuseSnapshot(path string) (string, error) {
	plain, done, err := bm.openBackupPlain(path)
	if err != nil {
		return "", err
	}
	defer done()
	return readReuseSnapshot(plain)
}

// readReuseSnapshot is reuseSnapshot of the backup file at path, opened
// read-only. A copy that still holds sign-ins or server secrets (made
// before 3.2) never stands in for a new one: it is an error, so a new,
// scrubbed copy is taken.
func readReuseSnapshot(path string) (string, error) {
	bdb, err := openReadOnly(path)
	if err != nil {
		return "", err
	}
	defer bdb.Close() // #nosec G104 -- read-only handle on a copy; nothing to lose on close
	n, err := countSignIns(bdb)
	if err != nil {
		return "", err
	}
	if n > 0 {
		return "", errors.New("it was made before backups left out sign-ins")
	}
	if n, err := countPasswords(bdb); err != nil {
		return "", err
	} else if n > 0 {
		return "", errors.New("it was made before backups left out the password")
	}
	return reuseSnapshot(bdb)
}

func (bm *BackupManager) createBackup(reason string, db *sql.DB) (BackupResult, error) {
	path, unchecked, err := bm.createBackupLocked(reason, db)
	return BackupResult{Path: path, Unchecked: unchecked}, err
}

// SaveBackupWait is how long the backup before a save waits for another
// backup to finish (re-review T3): past it, that backup is skipped and the
// save goes ahead, saying so, rather than waiting with only a spinner.
var SaveBackupWait = 10 * time.Second

// BackupBusyError: the backup before a save wasn't made because another
// backup was still running after SaveBackupWait.
type BackupBusyError struct{ Waited time.Duration }

func (e *BackupBusyError) Error() string {
	return "another backup was still running after " + hopstime.DurationWords(e.Waited)
}

// lockCreate takes createMu: at once for every backup except the one before a
// save, which waits at most SaveBackupWait.
func (bm *BackupManager) lockCreate(reason string) error {
	if reason != ConfigUpdateReason {
		bm.createMu.Lock()
		return nil
	}
	deadline := time.Now().Add(SaveBackupWait)
	for !bm.createMu.TryLock() {
		if time.Now().After(deadline) {
			return &BackupBusyError{Waited: SaveBackupWait}
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}

func (bm *BackupManager) createBackupLocked(reason string, db *sql.DB) (string, bool, error) {
	if err := bm.createHook(reason); err != nil {
		return "", false, err
	}
	// One backup at a time, from its check to its clean-up (re-review S1), so
	// two clean-ups never plan from the same list. Lock order: the
	// callers hold no transaction (and bgMu or iconFilesMu, if ever, before
	// this); bm.mu and atticMu are only taken inside it.
	if err := bm.lockCreate(reason); err != nil {
		return "", false, err
	}
	defer bm.createMu.Unlock()
	// The database check first (Task 169): a damaged file is never backed up
	// (and nothing older is deleted), so good backups are never rotated away
	// for damaged ones. A check that couldn't run still backs up and cleans up
	// as usual, and marks the backup (owner, Task 172: "Same rule, always").
	g, err := bm.backupGate(db, reason)
	if err != nil {
		return "", false, err
	}
	if g == gateSetAside {
		p, err := bm.setAsideDamaged(reason)
		return p, false, err
	}
	bm.afterGateHook(reason)
	unchecked := g == gateUnchecked
	if err := os.MkdirAll(bm.backupDir, 0700); err != nil {
		return "", false, fmt.Errorf("failed to create backup directory: %w", err)
	}

	backupName, backupPath := bm.newBackupPath(reason)

	// The copy is written under a temporary name (never listed as a backup),
	// scrubbed of sign-ins and server secrets, and only then given its
	// backup name: a copy that can't be scrubbed is a failed backup, never a
	// half-scrubbed one in the list. A temp a crash leaves is swept at start.
	tmpPath := filepath.Join(bm.backupDir, scrubTempPrefix+backupName+".tmp")
	dropTmp := func() {
		if err := os.Remove(tmpPath); err != nil && !os.IsNotExist(err) {
			slog.Error("could not remove a backup's temporary copy; it is removed at the next start", "component", "backup", "file", tmpPath, "error", err)
		}
	}
	if db != nil {
		// SQLite's VACUUM INTO (3.27+). Quotes doubled against SQL injection.
		sanitizedPath := strings.ReplaceAll(tmpPath, "'", "''")
		if _, err := db.Exec(fmt.Sprintf("VACUUM INTO '%s'", sanitizedPath)); err != nil {
			dropTmp()
			return "", false, fmt.Errorf("failed to write backup: %w", err)
		}
		if err := os.Chmod(tmpPath, 0o600); err != nil { // VACUUM INTO honours the umask (0644)
			dropTmp()
			return "", false, fmt.Errorf("failed to restrict backup permissions: %w", err)
		}
	} else if err := copyFile(bm.dbPath, tmpPath); err != nil {
		dropTmp()
		return "", false, fmt.Errorf("failed to copy database: %w", err)
	}
	// The backgrounds list, kept beside the database, goes in too (Task 187).
	if err := bm.addBackgroundsToCopy(tmpPath); err != nil {
		dropTmp()
		return "", false, fmt.Errorf("%w, so no backup was kept", err)
	}
	if err := scrubSignIns(tmpPath); err != nil {
		dropTmp()
		return "", false, fmt.Errorf("failed to remove the sign-ins from the backup, so no backup was kept: %w", err)
	}
	// Checked before it is kept (Task 187): a copy that isn't a sound HOPS
	// database is a failed backup, never a damaged one in the list.
	if err := checkBackupFile(tmpPath); err != nil {
		dropTmp()
		return "", false, fmt.Errorf("the new backup failed its check, so no backup was kept: %w", err)
	}

	// Which version of each image it uses: part of the backup (read from the
	// plain copy, before it is compressed).
	if err := bm.recordBackup(backupName, tmpPath); err != nil {
		dropTmp()
		os.Remove(bm.recordPath(backupName)) // #nosec G104 -- best-effort cleanup on an error path; the primary error is returned (logged), a leftover temp is swept at start
		return "", false, fmt.Errorf("failed to record the backup's images: %w", err)
	}
	// Stored compressed (Task 187), under a temporary name until it is whole.
	gzTmp := tmpPath + ".gz"
	if err := gzipFile(tmpPath, gzTmp); err != nil {
		dropTmp()
		os.Remove(gzTmp)                     // #nosec G104 -- best-effort cleanup on an error path; a leftover temp is swept at start
		os.Remove(bm.recordPath(backupName)) // #nosec G104 -- best-effort cleanup on an error path
		return "", false, fmt.Errorf("failed to compress the backup, so no backup was kept: %w", err)
	}
	dropTmp()
	if err := os.Rename(gzTmp, backupPath); err != nil {
		os.Remove(gzTmp)                     // #nosec G104 -- best-effort cleanup on an error path; a leftover temp is swept at start
		os.Remove(bm.recordPath(backupName)) // #nosec G104 -- best-effort cleanup on an error path
		return "", false, fmt.Errorf("failed to write backup: %w", err)
	}

	slog.Info("created backup", "component", "backup", "name", backupName)

	if unchecked {
		// Made while the file couldn't be checked: said on its row (and by a
		// manual backup's answer), as it may hold the same damage.
		bm.writeUncheckedMark(backupName)
	}
	if err := bm.cleanupOldBackups(); err != nil {
		slog.Warn("failed to cleanup old backups", "component", "backup", "error", err)
	}
	bm.noteOverNumber()
	return backupPath, unchecked, nil
}

// uncheckedMarkPath marks a backup made while the file couldn't be checked.
func (bm *BackupManager) uncheckedMarkPath(name string) string {
	return filepath.Join(bm.backupDir, name+uncheckedMarkSuffix)
}

// uncheckedMarkSuffix names that mark beside the backup.
const uncheckedMarkSuffix = ".unchecked"

// afterGateHook runs the test hook between a backup's check and its copy.
func (bm *BackupManager) afterGateHook(reason string) {
	bm.mu.Lock()
	h := bm.hooks.AfterGate
	bm.mu.Unlock()
	if h != nil {
		h(reason)
	}
}

// writeMark writes a "made without a check" mark (a variable so tests can make it fail).
var writeMark = func(path string) error { return os.WriteFile(path, nil, 0o600) }

// writeUncheckedMark marks the backup name as made while the file couldn't be
// checked. A mark that can't be written is a notice (re-review T2): its row
// would otherwise look like any other backup.
func (bm *BackupManager) writeUncheckedMark(name string) {
	if err := writeMark(bm.uncheckedMarkPath(name)); err != nil {
		slog.Error("couldn't mark a backup as made without a check", "component", "backup", "name", name, "error", err)
		bm.mu.Lock()
		bm.markErr = &BackupProblem{Kind: ProblemMarkUnwritten, At: time.Now().UTC(), Reason: fmt.Sprintf(
			"HOPS couldn't mark the backup %s as made while it couldn't check its database (%s), so its row in Settings › Backups doesn't say that it "+
				"may hold the same damage. Keep that in mind if you restore it", name, plainerr.Reason(err))}
		bm.saveNoticesLocked() // kept across restarts: the row stays unmarked
		bm.mu.Unlock()
	}
}

// NoteOverNumber says when HOPS couldn't count its backups (nothing is
// deleted then). Pinned backups no longer count towards the number (Task
// 187), so they can never fill it. It runs after every backup, Delete,
// clean-up, a change of the number and at start, so it is never stale.
func (bm *BackupManager) NoteOverNumber() { bm.noteOverNumber() }

func (bm *BackupManager) noteOverNumber() {
	_, err := bm.ListBackups()
	bm.mu.Lock()
	defer bm.mu.Unlock()
	if err != nil {
		bm.overNumber = &BackupProblem{Kind: ProblemOverNumber, At: time.Now().UTC(), Reason: "HOPS couldn't count its backups (" + plainerr.Reason(err) +
			"), so it deleted none. Reload Settings › Backups; " + plainerr.IfItKeepsHappening + "."}
		return
	}
	bm.overNumber = nil
}

// The marks beside a backup (Task 187): a pin the admin set, either way. With
// neither, the backup is pinned as its kind says (IsProtectedBackup).
const (
	pinnedSuffix   = ".pinned"
	unpinnedSuffix = ".unpinned"
	// damagedMarkSuffix marks a backup file a check found damaged.
	damagedMarkSuffix = ".damaged"
)

// backupMarkSuffixes are every mark that lives and goes with its backup.
var backupMarkSuffixes = []string{uncheckedMarkSuffix, pinnedSuffix, unpinnedSuffix, damagedMarkSuffix}

// lstatPinMark reads a pin mark (a variable so tests can make it unreadable).
var lstatPinMark = os.Lstat

// isPinned is whether the backup name is pinned (pinState).
func (bm *BackupManager) isPinned(name string) bool {
	pinned, _ := bm.pinState(name)
	return pinned
}

// pinState is whether the backup name is pinned: its pin mark, else its kind.
// A mark that can't be read reads as pinned (never deleted by mistake), and
// unreadable says so, for the list to show (review F10), not only the log.
func (bm *BackupManager) pinState(name string) (pinned, unreadable bool) {
	p := filepath.Join(bm.backupDir, name)
	for _, m := range []struct {
		suffix string
		pinned bool
	}{{pinnedSuffix, true}, {unpinnedSuffix, false}} {
		_, err := lstatPinMark(p + m.suffix)
		if err == nil {
			return m.pinned, false
		}
		if !os.IsNotExist(err) {
			slog.Warn("a backup's pin couldn't be read, so it is kept as pinned", "component", "backup", "name", name, "error", err)
			return true, true
		}
	}
	return IsProtectedBackup(name), false
}

// writePinMark writes a pin mark (a variable so tests can make it fail).
var writePinMark = func(path string) error { return os.WriteFile(path, nil, 0o600) }

// SetPinned pins or unpins the backup name (Task 187). A pinned backup is
// kept until the admin deletes it and doesn't count towards Number of
// backups kept; an unpinned one takes its turn with the others. The new mark
// is written before the old one is removed, so a failure part-way leaves the
// backup pinned (never deleted by mistake), and is returned.
func (bm *BackupManager) SetPinned(name string, pinned bool) error {
	// The clean-up checks each pin again under this lock before it deletes
	// (deletePlanned), so a pin never loses to a clean-up in flight (review F9).
	bm.pinMu.Lock()
	defer bm.pinMu.Unlock()
	if _, _, err := bm.backupFile(name); err != nil {
		return err
	}
	p := filepath.Join(bm.backupDir, name)
	want, other := p+unpinnedSuffix, p+pinnedSuffix
	if pinned {
		want, other = p+pinnedSuffix, p+unpinnedSuffix
	}
	if err := writePinMark(want); err != nil {
		return fmt.Errorf("couldn't save the pin: %w", err)
	}
	if err := os.Remove(other); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("couldn't save the pin: %w", err)
	}
	slog.Info("backup pin changed", "component", "backup", "name", name, "pinned", pinned)
	return nil
}

// ListBackups returns a list of available backups sorted by date (newest first)
func (bm *BackupManager) ListBackups() ([]BackupInfo, error) {
	list, _, err := bm.ListBackupsChecked()
	return list, err
}

// BackupListing is what ListBackupsChecked found besides the list: what the
// Backups page must say rather than show a short or empty list as complete
// (Task 162, L1/L2).
type BackupListing struct {
	// Unreadable names the backup files whose details couldn't be read, so
	// they aren't in the list.
	Unreadable []string
	// FolderMissing: the backups folder isn't there at all.
	FolderMissing bool
}

// ListBackupsChecked is ListBackups that also says which backup files it
// left out because they couldn't be read, and whether the folder is missing.
func (bm *BackupManager) ListBackupsChecked() ([]BackupInfo, BackupListing, error) {
	var listing BackupListing
	entries, err := os.ReadDir(bm.backupDir)
	if err != nil {
		if os.IsNotExist(err) {
			listing.FolderMissing = true
			return []BackupInfo{}, listing, nil
		}
		return nil, listing, fmt.Errorf("failed to read backup directory: %w", err)
	}

	backups := []BackupInfo{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, BackupPrefix) || !isBackupFileName(name) {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			slog.Warn("a backup file couldn't be read, so it isn't listed", "component", "backup", "name", name, "error", err)
			listing.Unreadable = append(listing.Unreadable, name)
			continue
		}

		pinned, pinUnreadable := bm.pinState(name)
		backups = append(backups, BackupInfo{
			Name:          name,
			Path:          filepath.Join(bm.backupDir, name),
			Size:          info.Size(),
			CreatedAt:     info.ModTime(),
			Kind:          BackupReason(name),
			Pinned:        pinned,
			PinUnreadable: pinUnreadable,
			Damaged:       isRegular(filepath.Join(bm.backupDir, name+damagedMarkSuffix)),
			Unchecked:     isRegular(bm.uncheckedMarkPath(name)),
		})
	}

	// Sort by creation time (newest first)
	sort.Slice(backups, func(i, j int) bool {
		return backups[i].CreatedAt.After(backups[j].CreatedAt)
	})

	return backups, listing, nil
}

// backupFile validates name and returns the path of that backup, which must
// be a regular file (not a symlink) in the backups directory.
func (bm *BackupManager) backupFile(name string) (string, os.FileInfo, error) {
	if err := ValidateBackupName(name); err != nil {
		return "", nil, fmt.Errorf("%w: %q", ErrInvalidBackupName, name)
	}
	path := filepath.Join(bm.backupDir, name)
	fi, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil, fmt.Errorf("%w: %s", ErrBackupNotFound, name)
		}
		return "", nil, fmt.Errorf("cannot read backup %s: %w", name, err)
	}
	if !fi.Mode().IsRegular() {
		return "", nil, fmt.Errorf("%w: %s is not a regular file", ErrInvalidBackupName, name)
	}
	return path, fi, nil
}

// PendingRestorePath is where a restore is staged until the next start.
func PendingRestorePath(dbPath string) string { return dbPath + PendingRestoreSuffix }

// RestoreBackup stages a restore from the named backup.
//
// Order, each step refusing the restore when it fails (nothing changed):
//  1. the name is valid and the backup is a regular file here;
//  2. the backup is copied to a temporary stage, and that copy is checked
//     to be a real HOPS database (ValidateHOPSDatabase) — copied FIRST, so
//     the safety backup's cleanup can never delete the target (e.g. the
//     oldest backup kept);
//  3. a "pre-restore" safety backup of the current data is taken (with db,
//     through VACUUM INTO so the WAL is included) — a failure is a
//     *SafetyBackupError and the restore is refused;
//  4. the stage is renamed to PendingRestorePath.
//
// The database file is never replaced under the open connection: in WAL mode
// the old WAL would be checkpointed into the new file and corrupt it. The
// caller restarts the process, and ApplyPendingRestore swaps the file in
// before the database is opened. Writes made between the safety backup and
// the restart are not in either copy (the confirmation says so).
//
// adminHash is the new admin password's bcrypt hash, from the Restore dialog
// (Task 187): the stage takes it, so the restored HOPS has it from its first
// moment, and the backup's own hash (an older backup can hold one) is never
// used. Without one the restore is refused, with nothing changed.
func (bm *BackupManager) RestoreBackup(db *sql.DB, backupName, adminHash string) error {
	backupPath, _, err := bm.backupFile(backupName)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(adminHash, "$2") {
		return ErrRestoreNeedsPassword
	}
	if err := ClearLeftoverJournal(bm.dbPath); err != nil {
		return err
	}
	bm.mu.Lock()
	bm.journalErr = nil
	bm.mu.Unlock()
	pending := PendingRestorePath(bm.dbPath)
	tmp := pending + ".tmp"
	if err := unpackBackupTo(backupPath, tmp); err != nil {
		os.Remove(tmp) // #nosec G104 -- best-effort cleanup on an error path; the primary error is returned (logged), a leftover temp is swept at start
		if derr := bm.asDamaged(backupName, err); derr != err {
			return derr
		}
		return fmt.Errorf("failed to stage the restore: %w", err)
	}
	staged := false
	defer func() {
		if !staged {
			os.Remove(tmp) // #nosec G104 -- best-effort cleanup on an error path; the primary error is returned (logged), a leftover temp is swept at start
		}
	}()
	if err := ValidateHOPSDatabase(tmp); err != nil {
		return err
	}
	// A backup from before 3.2 can still hold sign-ins and server secrets:
	// they are removed from the copy being restored, so restoring an old
	// backup never brings a sign-in back. (Everyone signs in again after any
	// restore; the server secrets are made afresh on first use.)
	if err := scrubSignIns(tmp); err != nil {
		return fmt.Errorf("failed to stage the restore: could not remove the sign-ins from the copy being restored: %w", err)
	}
	if err := setStagedPassword(tmp, adminHash); err != nil {
		return fmt.Errorf("failed to stage the restore: could not set the new admin password in the copy being restored: %w", err)
	}
	// Its image record, read now: the safety backup's cleanup may delete the
	// backup (and its record) before the restore is staged.
	rec, err := bm.readRecord(backupName)
	if err != nil {
		return fmt.Errorf("the backup %s: %w", backupName, err)
	}

	var safetyErr error
	if db != nil {
		_, safetyErr = bm.CreateBackupWithDB(db, RestoreReason)
	} else {
		_, safetyErr = bm.CreateBackup(RestoreReason)
	}
	if safetyErr != nil {
		slog.Error("restore refused: pre-restore backup failed", "component", "backup", "name", backupName, "error", safetyErr)
		return &SafetyBackupError{Err: safetyErr}
	}

	// Which backup is restored: its own images (an uploaded archive's) are
	// installed at the next start, after the restore is applied.
	if err := bm.writeRestoreMarker(backupName, rec); err != nil {
		return fmt.Errorf("failed to stage the restore: %w", err)
	}
	// The current data's highest revision: the restored dashboards' revisions
	// are raised past it at the next start (revision_floor.go).
	if err := writeRevisionFloor(db, bm.dbPath); err != nil {
		os.Remove(restoreImagesMarkerPath(bm.dbPath)) // #nosec G104 -- best-effort cleanup on an error path; the primary error is returned (logged)
		return fmt.Errorf("failed to stage the restore: %w", err)
	}
	if err := os.Rename(tmp, pending); err != nil {
		os.Remove(restoreImagesMarkerPath(bm.dbPath)) // #nosec G104 -- best-effort cleanup on an error path; the primary error is returned (logged), a leftover temp is swept at start
		removeRevisionFloor(bm.dbPath)                // #nosec G104 -- best-effort cleanup on an error path; a leftover floor only raises revisions (harmless)
		return fmt.Errorf("failed to stage the restore: %w", err)
	}
	staged = true
	slog.Info("restore staged; applied on the next start", "component", "backup", "name", backupName)
	return nil
}

// setStagedPassword gives the copy at path the new admin password's hash, with
// must-change off: on the admin user (the one named "admin", else the oldest,
// as `hops reset-password` picks), or on a new "admin" row when the copy has no
// user at all. Every other user row keeps the scrub's empty hash.
func setStagedPassword(path, hash string) error {
	uri, err := sqliteFileURI(path, "")
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return err
	}
	defer db.Close() // #nosec G104 -- the success path closes explicitly and checks the error
	db.SetMaxOpenConns(1)
	var id int64
	err = db.QueryRow("SELECT id FROM users ORDER BY (username = 'admin') DESC, id LIMIT 1").Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := db.Exec("INSERT INTO users (username, password_hash, must_change_password) VALUES ('admin', ?, 0)", hash); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		if _, err := db.Exec("UPDATE users SET password_hash = ?, must_change_password = 0 WHERE id = ?", hash, id); err != nil {
			return err
		}
	}
	return db.Close()
}

// PendingRestore reports whether a restore is staged (applied on the next start).
func (bm *BackupManager) PendingRestore() bool {
	_, err := os.Lstat(PendingRestorePath(bm.dbPath))
	return err == nil
}

// DiscardPendingRestore removes a staged restore (os.ErrNotExist if none).
func (bm *BackupManager) DiscardPendingRestore() error {
	err := os.Remove(PendingRestorePath(bm.dbPath))
	if err == nil {
		slog.Info("staged restore discarded", "component", "backup")
		if rerr := os.Remove(restoreImagesMarkerPath(bm.dbPath)); rerr != nil && !os.IsNotExist(rerr) {
			slog.Warn("could not remove the discarded restore's image marker", "component", "backup", "error", rerr)
		}
		if rerr := removeRevisionFloor(bm.dbPath); rerr != nil {
			slog.Warn("could not remove the discarded restore's revision floor; it only raises revisions at the next start", "component", "backup", "error", rerr)
		}
	}
	return err
}

// renameFile is os.Rename; tests inject failures.
var renameFile = os.Rename

// crashAfter, when set (tests), makes RecoverAndApplyRestore stop dead after
// the named step, as a power cut would, so the next start's recovery is tested.
var crashAfter func(step string) bool

// SetRestoreCrashAfter sets crashAfter for another package's tests (the store's restore tests stop a start in the
// middle of its swap); a test seam that does nothing unless a test sets it (tenet 2). nil: no stop.
func SetRestoreCrashAfter(f func(step string) bool) { crashAfter = f }

var errSimulatedCrash = errors.New("simulated crash")

func crashed(step string) bool { return crashAfter != nil && crashAfter(step) }

// dbFileSuffixes are the database file and its WAL-mode companions, in the
// order they are moved aside.
var dbFileSuffixes = []string{"", "-wal", "-shm"}

// restoreJournalSuffix names the journal an apply writes before it moves
// anything, so an interrupted apply can be resolved with certainty.
const restoreJournalSuffix = ".restore-journal"

// RestoreJournalPath is the journal a restore's apply writes beside the database at dbPath (gone once the restore
// is finished and tidied up).
func RestoreJournalPath(dbPath string) string { return dbPath + restoreJournalSuffix }

type restoreJournal struct {
	StageSHA256 string `json:"stageSha256"` // the staged file: proves hops.db IS the restored file
	State       string `json:"state"`       // "moving" until the stage is in place, then "applied"
}

// UnsafeStartError means the files are in a state HOPS can't resolve with
// certainty after an interrupted or half-failed restore. HOPS must NOT start
// (opening the database would create an empty one and serve it as real
// data); the message names the files and what to do.
type UnsafeStartError struct {
	Msg   string
	Lead  string   // the recovery page's opening sentence; empty means an interrupted restore (What)
	What  string   // what went wrong
	Files []string // the files present (full paths)
	Steps []string // numbered recovery steps for exactly those files
	// DB is the database safe mode checks the admin's password in, read-only (safemode.CheckAdmin); empty:
	// there is none, so no one can sign in and only HOPS's log says why.
	DB string
}

func (e *UnsafeStartError) Error() string { return e.Msg }

func unsafeStart(dbPath, what string) error {
	exists := func(f string) bool { _, err := os.Lstat(f); return err == nil }
	var present []string
	for _, f := range []string{dbPath, PendingRestorePath(dbPath), dbPath + restoreJournalSuffix} {
		if exists(f) {
			present = append(present, f)
		}
	}
	var asides []string
	for _, suf := range dbFileSuffixes {
		if exists(dbPath + preApplySuffix + suf) {
			present = append(present, dbPath+preApplySuffix+suf)
			asides = append(asides, suf)
		}
	}
	// Steps for exactly the files present, after stopping HOPS (the page adds no "stop" of its own; review R26-8), each
	// starting with a capital as every can't-start page's steps do (review R27-6).
	steps := []string{"Stop HOPS"}
	if len(asides) > 0 {
		for _, suf := range asides {
			if exists(dbPath + suf) {
				steps = append(steps, fmt.Sprintf("Move %s out of the way (e.g. rename it to %s.unknown)", dbPath+suf, dbPath+suf))
			}
		}
		for _, suf := range asides {
			steps = append(steps, fmt.Sprintf("Rename %s to %s (this is the data you had before the restore)", dbPath+preApplySuffix+suf, dbPath+suf))
		}
	} else if exists(dbPath) {
		steps = append(steps, fmt.Sprintf("Check that %s is the data you want HOPS to use (keep a copy of it first)", dbPath))
	}
	if exists(PendingRestorePath(dbPath)) {
		steps = append(steps, fmt.Sprintf("Rename %s to %s to keep it (you can restore again later)", PendingRestorePath(dbPath), dbPath+FailedRestoreSuffix))
	}
	if exists(dbPath + restoreJournalSuffix) {
		steps = append(steps, fmt.Sprintf("Delete %s", dbPath+restoreJournalSuffix))
	}
	steps = append(steps, "Start HOPS again")
	for n := range steps {
		steps[n] = fmt.Sprintf("%d. %s", n+1, steps[n])
	}
	return &UnsafeStartError{
		Msg: fmt.Sprintf("HOPS will not start: a restore was interrupted and %s. Nothing was deleted. Files present: %s. "+
			"To recover: %s.", what, strings.Join(present, ", "), strings.Join(steps, "; ")),
		Files: present,
		Steps: steps,
		What:  what,
	}
}

// Outcome is what RecoverAndApplyRestore did.
type Outcome int

const (
	OutcomeNone             Outcome = iota // nothing staged, nothing to recover
	OutcomeApplied                         // the staged restore was applied
	OutcomeRecoveredApplied                // an interrupted apply had put the restore in place; it was completed
	OutcomeUndone                          // an interrupted apply was undone: the data is as before the restore
)

// RestoreResult reports RecoverAndApplyRestore's outcome. Detail adds what
// the admin must know about it (e.g. the stage couldn't be set aside);
// JournalLeft is set when the restore journal couldn't be removed.
type RestoreResult struct {
	Outcome     Outcome
	Detail      string
	JournalLeft string
}

// ApplyPendingRestore is RecoverAndApplyRestore reporting only whether the
// staged restore is now in place.
func ApplyPendingRestore(dbPath string) (bool, error) {
	r, err := RecoverAndApplyRestore(dbPath)
	return r.Outcome == OutcomeApplied || r.Outcome == OutcomeRecoveredApplied, err
}

// RecoverAndApplyRestore runs before the database is opened. It first
// resolves an apply that was interrupted (journal present), then applies a
// staged restore:
//
//  1. write the journal (the stage's SHA-256, state "moving");
//  2. move hops.db, -wal and -shm aside to hops.db.pre-apply*;
//  3. rename the stage to hops.db;
//  4. mark the journal "applied";
//  5. delete the aside files, then the journal.
//
// The aside files are deleted only once the restored file is provably in
// place (journal "applied", or the stage gone and hops.db's hash equal to
// the stage's). On a failure the aside files are moved back and the stage
// is kept as .restore-failed (an ordinary error: HOPS runs on its data). If
// moving back fails, or the state is ambiguous, an *UnsafeStartError is
// returned: the caller must exit without opening the database.
func RecoverAndApplyRestore(dbPath string) (RestoreResult, error) {
	return RecoverAndApplyRestoreWith(dbPath, ValidateHOPSDatabase)
}

// RecoverAndApplyRestoreWith is RecoverAndApplyRestore with prepare in place of the check of the staged file:
// it runs on the staged file before the journal is written (the new storage converts an older backup there and
// carries today's facts into it, phase 3.6b), and a failure sets the staged file aside, with everything SQLite
// keeps beside it, and HOPS runs on its data.
func RecoverAndApplyRestoreWith(dbPath string, prepare func(pending string) error) (RestoreResult, error) {
	if r, done, err := recoverInterrupted(dbPath); done || err != nil {
		return r, err
	}
	pending := PendingRestorePath(dbPath)
	if _, err := os.Lstat(pending); err != nil {
		if os.IsNotExist(err) {
			return RestoreResult{}, nil
		}
		return RestoreResult{}, fmt.Errorf("cannot read the staged restore: %w", err)
	}
	setAside := func(err error) error {
		if rerr := MoveWithCompanions(pending, dbPath+FailedRestoreSuffix); rerr != nil {
			return &StagedNotUsable{Err: err, SetAsideErr: rerr}
		}
		return &StagedNotUsable{Err: err, KeptAs: filepath.Base(dbPath + FailedRestoreSuffix)}
	}
	if err := prepare(pending); err != nil {
		return RestoreResult{}, setAside(err)
	}
	// Made ready, the staged file stands alone: a journal or write-ahead log still beside it holds changes that
	// belong to it, and the swap moves only the file, so it is never put in place apart from them (3.6b review
	// S1: the orphan would sit at the name the next restore is staged under). The file is set aside with them.
	for _, suf := range []string{"-journal", "-wal"} {
		if _, err := os.Lstat(pending + suf); err == nil {
			return RestoreResult{}, setAside(fmt.Errorf("the staged restore still had its %s beside it after it was made ready", strings.TrimPrefix(suf, "-")))
		} else if !os.IsNotExist(err) {
			return RestoreResult{}, setAside(fmt.Errorf("cannot check beside the staged restore: %w", err))
		}
	}
	if err := os.Remove(pending + "-shm"); err != nil && !os.IsNotExist(err) {
		return RestoreResult{}, setAside(fmt.Errorf("cannot remove the staged restore's shared-memory file: %w", err))
	}
	sum, err := fileSHA256(pending)
	if err != nil {
		return RestoreResult{}, setAside(fmt.Errorf("cannot read the staged restore: %w", err))
	}
	if err := writeJournal(dbPath, restoreJournal{StageSHA256: sum, State: "moving"}); err != nil {
		os.Remove(dbPath + restoreJournalSuffix) // #nosec G104 -- best-effort cleanup on an error path; the primary error is returned (logged), a leftover temp is swept at start
		return RestoreResult{}, setAside(fmt.Errorf("cannot start the restore: %w", err))
	}
	if crashed("journal") {
		return RestoreResult{}, errSimulatedCrash
	}

	// undo moves the aside files back. Any failure is unsafe: the stage and
	// journal stay, so the next start resolves it (or a person does).
	undo := func(cause error) error {
		if err := moveAsideBack(dbPath); err != nil {
			return unsafeStart(dbPath, fmt.Sprintf("it failed (%v) and moving the current database back failed too (%v)", cause, err))
		}
		if err := removeJournal(dbPath); err != nil {
			slog.Error("could not remove the restore journal", "component", "backup", "error", err)
		}
		return setAside(cause)
	}
	for _, suf := range dbFileSuffixes {
		if err := renameFile(dbPath+suf, dbPath+preApplySuffix+suf); err != nil && !os.IsNotExist(err) {
			return RestoreResult{}, undo(fmt.Errorf("cannot move the current database aside: %w", err))
		}
		if err := syncDir(filepath.Dir(dbPath)); err != nil {
			slog.Warn("could not sync the data directory", "component", "backup", "error", err)
		}
		if crashed("aside" + suf) {
			return RestoreResult{}, errSimulatedCrash
		}
	}
	if err := syncFile(pending); err != nil {
		return RestoreResult{}, undo(fmt.Errorf("cannot flush the staged restore to disk: %w", err))
	}
	if err := renameFile(pending, dbPath); err != nil {
		return RestoreResult{}, undo(fmt.Errorf("cannot put the restored database in place: %w", err))
	}
	if err := syncDir(filepath.Dir(dbPath)); err != nil {
		slog.Warn("could not sync the data directory", "component", "backup", "error", err)
	}
	if crashed("rename-in") {
		return RestoreResult{}, errSimulatedCrash
	}
	left, err := finishApplied(dbPath, sum)
	if err != nil {
		return RestoreResult{}, err
	}
	return RestoreResult{Outcome: OutcomeApplied, JournalLeft: left}, nil
}

// finishApplied marks the journal applied, then removes the aside files and
// the journal. If the journal can't be marked, HOPS must not start: opening
// the restored DB would change it, and the next start could no longer prove
// it is the restored file, leaving the originals unresolvable.
func finishApplied(dbPath, sum string) (string, error) {
	if err := writeJournal(dbPath, restoreJournal{StageSHA256: sum, State: "applied"}); err != nil {
		return "", unsafeStart(dbPath, "the restored database is in place but the restore journal could not be updated ("+err.Error()+")")
	}
	if crashed("mark-applied") {
		return "", errSimulatedCrash
	}
	for _, suf := range dbFileSuffixes {
		if err := os.Remove(dbPath + preApplySuffix + suf); err != nil && !os.IsNotExist(err) {
			// Journal stays "applied": the next start removes them.
			slog.Warn("could not remove the replaced database file; retried at the next start", "component", "backup", "file", dbPath+preApplySuffix+suf, "error", err)
			return "", nil
		}
	}
	if crashed("cleanup") {
		return "", errSimulatedCrash
	}
	if err := removeJournal(dbPath); err != nil {
		slog.Warn("could not remove the restore journal; retried before the next restore and at the next start", "component", "backup", "error", err)
		return err.Error(), nil
	}
	return "", nil
}

// sqliteCompanions are the files SQLite keeps beside a database file: its rollback journal (a hot one holds
// what an interrupted transaction must undo), its WAL and the WAL's index. They move with the file, never apart
// (the 1.6 review: a staged restore moved apart from its -journal would keep a half-written transaction).
var sqliteCompanions = []string{"-journal", "-wal", "-shm"}

// MoveWithCompanions renames the database file from to to, with each SQLite file beside it (the companions
// first, so the file never stands at its new name without them). A companion that isn't there is fine; one
// already at the new name that the file doesn't have (an older file's, set aside there before) is removed, so the
// file never pairs with another file's journal (3.6b review S1).
func MoveWithCompanions(from, to string) error {
	for _, suf := range sqliteCompanions {
		err := renameFile(from+suf, to+suf)
		if os.IsNotExist(err) {
			err = os.Remove(to + suf)
		}
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return renameFile(from, to)
}

// StagedNotUsable: the staged restore couldn't be made ready (its check, or the new storage's conversion or
// carry, failed), so nothing was swapped and HOPS runs on its data. KeptAs is the name the staged file was set
// aside as ("" when even that failed: SetAsideErr says why).
type StagedNotUsable struct {
	Err         error
	KeptAs      string
	SetAsideErr error
}

func (e *StagedNotUsable) Error() string {
	if e.SetAsideErr != nil {
		return fmt.Sprintf("the staged restore is not usable: %v (and the staged file could not be set aside: %v)", e.Err, e.SetAsideErr)
	}
	return fmt.Sprintf("the staged restore is not usable: %v; the staged file was kept as %s", e.Err, e.KeptAs)
}
func (e *StagedNotUsable) Unwrap() error { return e.Err }

// removeJournal deletes the restore journal (fine if absent).
func removeJournal(dbPath string) error {
	if err := removeFile(dbPath + restoreJournalSuffix); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// removeFile is os.Remove; tests inject failures.
var removeFile = os.Remove

// lstatFile is os.Lstat, a test seam (nil-free: tests swap it for a failing one) so the "can't look"
// errors, as opposed to "isn't there", can be proven to reach the caller.
var lstatFile = os.Lstat

// ClearLeftoverJournal removes a journal left by a completed restore (state
// "applied", nothing moved aside, nothing staged). RestoreBackup calls it
// before staging; a journal it can't remove refuses the new restore.
func ClearLeftoverJournal(dbPath string) error {
	raw, err := os.ReadFile(dbPath + restoreJournalSuffix) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if os.IsNotExist(err) {
		return nil
	}
	var j restoreJournal
	if err != nil || json.Unmarshal(raw, &j) != nil || j.State != "applied" {
		return fmt.Errorf("an earlier restore's journal (%s) is still there and isn't from a finished restore; restart HOPS (Settings › Global settings › Restart HOPS) to resolve it first", dbPath+restoreJournalSuffix)
	}
	for _, suf := range dbFileSuffixes {
		if _, err := os.Lstat(dbPath + preApplySuffix + suf); err == nil {
			return fmt.Errorf("an earlier restore isn't finished (%s exists); restart HOPS (Settings › Global settings › Restart HOPS) to resolve it first", dbPath+preApplySuffix+suf)
		}
	}
	if err := removeJournal(dbPath); err != nil {
		return fmt.Errorf("an earlier restore's journal couldn't be removed: %w", err)
	}
	return nil
}

// syncDir fsyncs a directory so renames in it are durable. Filesystems that
// can't sync a directory (EINVAL) are tolerated.
func syncDir(dir string) error {
	d, err := os.Open(dir) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTSUP) {
		return err
	}
	return nil
}

// syncFile fsyncs a file's contents.
func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// moveAsideBack renames each hops.db.pre-apply* file back, refusing to
// overwrite anything at the target name.
func moveAsideBack(dbPath string) error {
	var errs []string
	for _, suf := range dbFileSuffixes {
		from := dbPath + preApplySuffix + suf
		if _, err := lstatFile(from); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, fmt.Sprintf("can't check %s: %v", from, err))
			}
			continue
		}
		if _, err := os.Lstat(dbPath + suf); err == nil {
			errs = append(errs, fmt.Sprintf("%s already exists", dbPath+suf))
			continue
		}
		if err := renameFile(from, dbPath+suf); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// recoverInterrupted resolves what an interrupted apply left. done is true
// when it decided the outcome (the caller stops there).
func recoverInterrupted(dbPath string) (RestoreResult, bool, error) {
	journalPath := dbPath + restoreJournalSuffix
	raw, jerr := os.ReadFile(journalPath) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	asides := false
	for _, suf := range dbFileSuffixes {
		if _, err := os.Lstat(dbPath + preApplySuffix + suf); err == nil {
			asides = true
		}
	}
	if jerr != nil {
		if !os.IsNotExist(jerr) {
			return RestoreResult{}, true, unsafeStart(dbPath, "its journal can't be read ("+jerr.Error()+")")
		}
		if asides {
			return RestoreResult{}, true, unsafeStart(dbPath, "files it moved aside are present without its journal")
		}
		return RestoreResult{}, false, nil
	}
	var j restoreJournal
	if err := json.Unmarshal(raw, &j); err != nil || j.StageSHA256 == "" {
		return RestoreResult{}, true, unsafeStart(dbPath, "its journal is damaged")
	}
	pending := PendingRestorePath(dbPath)
	_, stageErr := os.Lstat(pending)
	stageThere := stageErr == nil
	_, dbErr := os.Lstat(dbPath)
	dbThere := dbErr == nil

	if j.State == "applied" {
		if stageThere {
			return RestoreResult{}, true, unsafeStart(dbPath, "the journal says it was applied but the staged file is still there")
		}
		if !dbThere {
			return RestoreResult{}, true, unsafeStart(dbPath, "the journal says it was applied but there is no database")
		}
		hadAsides := asides
		left, err := finishApplied(dbPath, j.StageSHA256)
		if err != nil {
			return RestoreResult{}, true, err
		}
		if !hadAsides {
			// Only the journal was left (its removal failed last time): no news.
			return RestoreResult{JournalLeft: left}, true, nil
		}
		slog.Warn("completed a restore that was interrupted after the restored database was put in place", "component", "backup")
		return RestoreResult{Outcome: OutcomeRecoveredApplied, JournalLeft: left}, true, nil
	}

	if stageThere {
		// The rename-in never happened (it is atomic): hops.db, if present,
		// is the original — unless the original is ALSO aside (ambiguous).
		if _, err := os.Lstat(dbPath + preApplySuffix); err == nil && dbThere {
			return RestoreResult{}, true, unsafeStart(dbPath, "both the original database (moved aside) and another "+dbPath+" exist")
		}
		if err := moveAsideBack(dbPath); err != nil {
			return RestoreResult{}, true, unsafeStart(dbPath, "moving the current database back failed ("+err.Error()+")")
		}
		if _, err := os.Lstat(dbPath); err != nil {
			return RestoreResult{}, true, unsafeStart(dbPath, "there is no database to go back to")
		}
		res := RestoreResult{Outcome: OutcomeUndone}
		if err := removeJournal(dbPath); err != nil {
			res.JournalLeft = err.Error()
		}
		if err := MoveWithCompanions(pending, dbPath+FailedRestoreSuffix); err != nil {
			slog.Error("could not set the undone restore aside", "component", "backup", "error", err)
			if rerr := os.Remove(pending); rerr != nil { // never retried silently
				slog.Error("could not remove the undone restore either", "component", "backup", "file", pending, "error", rerr)
				res.Detail = fmt.Sprintf("The restore that was undone couldn't be put aside or deleted: delete %s from HOPS's data "+
					"folder (About HOPS, %s, shows where it is)", filepath.Base(pending), plainerr.AboutButtonWhere)
			} else {
				res.Detail = "The restore that was undone couldn't be put aside, so it was deleted"
			}
		}
		slog.Warn("undid an interrupted restore; running on the data from before it", "component", "backup")
		return res, true, nil
	}

	// The stage is gone: the rename-in happened if hops.db is the staged file.
	if !dbThere {
		return RestoreResult{}, true, unsafeStart(dbPath, "neither the staged file nor a database is in place")
	}
	sum, err := fileSHA256(dbPath)
	if err != nil || sum != j.StageSHA256 {
		return RestoreResult{}, true, unsafeStart(dbPath, "the database in place can't be proven to be the restored file")
	}
	left, err := finishApplied(dbPath, j.StageSHA256)
	if err != nil {
		return RestoreResult{}, true, err
	}
	slog.Warn("completed a restore that was interrupted after the restored database was put in place", "component", "backup")
	return RestoreResult{Outcome: OutcomeRecoveredApplied, JournalLeft: left}, true, nil
}

func writeJournal(dbPath string, j restoreJournal) error {
	raw, _ := json.Marshal(j)
	tmp := dbPath + restoreJournalSuffix + ".tmp"
	f, err := os.Create(tmp) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		f.Close() // #nosec G104 -- Close on an error path or after a read-only/bounded read; the primary error is already surfaced and nothing was written
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close() // #nosec G104 -- Close on an error path or after a read-only/bounded read; the primary error is already surfaced and nothing was written
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, dbPath+restoreJournalSuffix); err != nil {
		return err
	}
	return syncDir(filepath.Dir(dbPath))
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// SweepStaleTempFiles removes temp files an interrupted stage or upload left
// behind (hops.db.restore-pending.tmp, backups/.upload-*.tmp). Run at start.
func SweepStaleTempFiles(dbPath string) error {
	var errs []error
	stale := []string{PendingRestorePath(dbPath) + ".tmp"}
	// ".upload-*.tmp" and what a compressed upload makes beside it (".tmp.db",
	// ".tmp.gz", ".tmp.db.gz", Task 187).
	if m, err := filepath.Glob(filepath.Join(filepath.Dir(dbPath), "backups", ".upload-*.tmp*")); err == nil {
		stale = append(stale, m...)
	}
	// A mark ("made without a check", a pin, damaged) whose backup is gone
	// (deleted by hand).
	for _, suffix := range backupMarkSuffixes {
		marks, _ := filepath.Glob(filepath.Join(filepath.Dir(dbPath), "backups", BackupPrefix+"*"+suffix)) // only a malformed pattern errors, and these are fixed
		for _, m := range marks {
			if _, err := os.Lstat(strings.TrimSuffix(m, suffix)); os.IsNotExist(err) {
				stale = append(stale, m)
			}
		}
	}
	for _, pat := range []string{
		filepath.Join(filepath.Dir(dbPath), "backups", ".download-*.tmp"),
		filepath.Join(filepath.Dir(dbPath), "backups", scrubTempPrefix+"*"),
		filepath.Join(filepath.Dir(dbPath), "backups", ".*"+imageRecordSuffix+"-*.tmp"),
		filepath.Join(filepath.Dir(dbPath), "icons", ".install-*.tmp"),
		filepath.Join(filepath.Dir(dbPath), "backgrounds", ".install-*.tmp"),
		filepath.Join(filepath.Dir(dbPath), AtticDirName, "."+atticIndexName+"-*.tmp"),
	} {
		if m, err := filepath.Glob(pat); err == nil {
			stale = append(stale, m...)
		}
	}
	for _, f := range stale {
		if err := os.RemoveAll(f); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("could not remove stale temporary files: %w", errors.Join(errs...))
	}
	return nil
}

// ProblemTempFilesLeft: the start sweep couldn't remove the temporary files
// an interrupted backup, upload, download or restore left (Task 187 review F19).
const ProblemTempFilesLeft = "temp-files-left"

// RecordTempFilesLeft says that the start sweep (SweepStaleTempFiles) failed:
// a notice, never only a log line. Gone at the next start that sweeps.
func (bm *BackupManager) RecordTempFilesLeft(err error) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.tempLeft = &BackupProblem{Kind: ProblemTempFilesLeft, At: time.Now().UTC(),
		Reason: "HOPS couldn't remove the temporary files an interrupted backup, upload, download or restore left in its data folder (" + plainerr.Reason(err) +
			"). They take room but change nothing; HOPS tries again when it next starts. If this stays, check that HOPS can use its data folder; " +
			"About HOPS (" + plainerr.AboutButtonWhere + ") shows where it is"}
}

// unreadableReason: a backup file that can't be opened (as against damaged).
const unreadableReason = "this file can't be read"

// sqliteMagic starts every SQLite 3 database file.
var sqliteMagic = []byte("SQLite format 3\x00")

// ValidateHOPSDatabase checks that path is a SQLite database with HOPS's
// tables, opening it read-only (immutable: nothing is written, not even a
// journal). The error says why it is refused, for the user.
func ValidateHOPSDatabase(path string) error { return validateHOPSFile(path, true) }

// checkBackupFile is the check every backup file gets (Task 187): right after
// it is made, and from Check database: it opens, passes SQLite's quick check,
// and has HOPS's required tables. (A restore checks its dashboards too.)
func checkBackupFile(path string) error { return validateHOPSFile(path, false) }

func validateHOPSFile(path string, dashboards bool) error {
	f, err := os.Open(path) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if err != nil {
		return &InvalidBackupError{Reason: unreadableReason, Err: err}
	}
	head := make([]byte, len(sqliteMagic))
	_, rerr := io.ReadFull(f, head)
	f.Close() // #nosec G104 -- Close on an error path or after a read-only/bounded read; the primary error is already surfaced and nothing was written
	if rerr != nil || !bytes.Equal(head, sqliteMagic) {
		return &InvalidBackupError{Reason: "this file is not a HOPS backup"}
	}

	uri, err := sqliteFileURI(path, "mode=ro&immutable=1")
	if err != nil {
		return &InvalidBackupError{Reason: "this file can't be read", Err: err}
	}
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return &InvalidBackupError{Reason: "this file is not a HOPS backup, or it is damaged", Err: err}
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	// The same file check as the live database's (dbcheck.go).
	ctx := context.Background()
	first := ""
	sound, err := physicalCheck(ctx, db, false, func(row string) {
		if first == "" {
			first = row
		}
	})
	if err != nil {
		return &InvalidBackupError{Reason: "this file is not a HOPS backup, or it is damaged", Err: err}
	}
	if !sound {
		return &InvalidBackupError{Reason: "this backup is damaged", Err: errors.New("quick_check: " + first)}
	}
	missing, err := missingTables(ctx, db)
	if err != nil {
		return &InvalidBackupError{Reason: "this file is not a HOPS backup, or it is damaged", Err: err}
	}
	if len(missing) > 0 {
		return &InvalidBackupError{Reason: "this file is not a HOPS backup", Err: errors.New("no " + strings.Join(missing, ", ") + " table")}
	}
	if !dashboards {
		return nil
	}
	return checkWholeDashboards(db)
}

// checkWholeDashboards refuses a database whose dashboards a write would have
// refused (configdoc's checkWhole): restored, a partial one blocks every full
// read. One with no config row has no document to check: start-up handles that.
func checkWholeDashboards(db *sql.DB) error {
	var raw string
	if err := db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return &InvalidBackupError{Reason: "its dashboards are damaged", Err: err}
	}
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return &InvalidBackupError{Reason: "its dashboards are damaged", Err: err}
	}
	var ve *configdoc.VerifyError
	if err := configdoc.VerifyWholeDocument(doc); errors.As(err, &ve) {
		// The check's own problems (ids, keys) never reach the screen: they stay on the error, for the one log line of the
		// restore or upload that refuses it (review 3.6c list r17, R17-2; r18, R18-3 and R18-4; R29, R4).
		return &InvalidBackupError{Reason: "its dashboards don't pass HOPS's own check", Err: ve}
	}
	return nil
}

// DeleteBackup removes a specific backup file
func (bm *BackupManager) DeleteBackup(backupName string) error {
	backupPath, _, err := bm.backupFile(backupName)
	if err != nil {
		return err
	}
	if err := os.Remove(backupPath); err != nil {
		return fmt.Errorf("failed to delete backup: %w", err)
	}
	// Then its image record and staged images (leftovers: the next sweep).
	bm.removeBackupExtras(backupName)

	slog.Info("deleted backup", "component", "backup", "name", backupName)
	bm.sweepAfterCleanup()
	bm.noteOverNumber()
	return nil
}

// CleanupOldBackups deletes what the retention policy says (PlanRetention):
// the daily clean-up. A backup it cannot delete is recorded (Problems) until
// a later cleanup works, and returned as an error.
func (bm *BackupManager) CleanupOldBackups() error {
	err := bm.cleanupOldBackups()
	bm.noteOverNumber() // the daily clean-up: the count is said again (T1)
	return err
}

// SetCleanupWait makes the automatic clean-ups (after a backup, daily) delete
// nothing before until (zero: no wait). Start-up sets it to "until the
// settings are read" before its first backups, and the router then lets the
// clean-ups go (a normal start) or holds them for good (the look-only
// preview).
func (bm *BackupManager) SetCleanupWait(until time.Time) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.cleanupWait = until
}

// waitsForGood: a wait this far off is a hold with no end (start-up's until the settings are read, the look-only
// preview's for good), never a real moment.
const waitsForGood = 50 * 365 * 24 * time.Hour

// cleanupWaitLog is the log line for clean-ups that wait until w: a hold with no end is said in words, never as a
// far-off date (R3.6c: "until=2126-…" read as a real moment).
func cleanupWaitLog(w, now time.Time) (string, []any) {
	if w.Sub(now) > waitsForGood {
		return "old backups not cleaned up: the automatic clean-ups are held until HOPS has read its settings at start, " +
			"and never run in the look-only preview", []any{"component", "backup", "until", "never (held)"}
	}
	return "old backups not cleaned up yet: the automatic clean-ups wait", []any{"component", "backup", "until", hopstime.Stamp(w)}
}

// CleanupWait is the moment the automatic clean-ups wait for (zero: none, or past).
func (bm *BackupManager) CleanupWait() time.Time {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	if !bm.cleanupWait.After(time.Now()) {
		return time.Time{}
	}
	return bm.cleanupWait
}

// cleanupOldBackups is CleanupOldBackups and the clean-up after a backup
// (Clean up now, CleanupConfirmed, is the admin's own choice and doesn't wait).
func (bm *BackupManager) cleanupOldBackups() error {
	// While the database is damaged no backup is deleted by itself: the older
	// ones may be the only good copies (the damage notice says so).
	if err := bm.CleanupHeld(); err != nil {
		slog.Warn("old backups not cleaned up: every older backup is kept", "component", "backup", "why", err)
		return nil
	}
	if w := bm.CleanupWait(); !w.IsZero() {
		msg, args := cleanupWaitLog(w, time.Now())
		slog.Info(msg, args...)
		return nil
	}
	plan, err := bm.PlanCleanup()
	if err != nil {
		bm.noteCleanup(err)
		return err
	}
	_, err = bm.deletePlanned(plan)
	bm.sweepAfterCleanup()
	return err
}

// PlanCleanup is what a cleanup would delete now, and why ("Clean up now"
// shows it before anything is deleted).
func (bm *BackupManager) PlanCleanup() ([]RetentionDeletion, error) {
	all, err := bm.ListBackups()
	if err != nil {
		return nil, err
	}
	return PlanRetention(all, bm.Retention()), nil
}

// BackupCount is how the backups stand against "Number of backups kept"
// now (Task 174): what the Backups page says after "Add a backup from a
// file". Every number is HOPS's own count, never a guess.
type BackupCount struct {
	// Total is every backup listed, of every kind.
	Total int `json:"total"`
	// Number is Number of backups kept.
	Number int `json:"number"`
	// KeptUntilDeleted is how many of them are pinned (never deleted by HOPS,
	// and not counted towards Number).
	KeptUntilDeleted int `json:"keptUntilDeleted"`
	// NextCleanupDeletes is how many of the oldest automatic backups the next
	// clean-up deletes: PlanCleanup, exactly what Clean up now would list.
	NextCleanupDeletes int `json:"nextCleanupDeletes"`
	// Held: HOPS's database is damaged, so no clean-up deletes anything.
	Held bool `json:"held,omitempty"`
	// FirstCleanupFrom: the automatic clean-ups wait until this moment (UTC,
	// with a Z). "" when they don't wait.
	FirstCleanupFrom string `json:"firstCleanupFrom,omitempty"`
}

// CountAgainstNumber counts the backups against Number of backups kept, with
// the planner every clean-up uses. A list that couldn't be read whole (a
// file whose details couldn't be read, the folder missing) is an error, never
// a smaller count.
func (bm *BackupManager) CountAgainstNumber() (BackupCount, error) {
	bm.mu.Lock()
	hook := bm.hooks.Count
	bm.mu.Unlock()
	if hook != nil {
		if err := hook(); err != nil {
			return BackupCount{}, err
		}
	}
	list, listing, err := bm.ListBackupsChecked()
	if err != nil {
		return BackupCount{}, err
	}
	if listing.FolderMissing {
		return BackupCount{}, errors.New("the backups folder isn't there")
	}
	if n := len(listing.Unreadable); n > 0 {
		return BackupCount{}, unreadableBackupsErr(n)
	}
	p := bm.Retention()
	out := BackupCount{Total: len(list), Number: p.Count, FirstCleanupFrom: p.CleanupWaitUntil}
	for _, b := range list {
		if b.Pinned {
			out.KeptUntilDeleted++
		}
	}
	out.NextCleanupDeletes = len(PlanRetention(list, p))
	out.Held = bm.CleanupHeld() != nil
	return out, nil
}

// unreadableBackupsErr is why a count was refused: n backup files whose
// details couldn't be read ("a backup file" for one).
func unreadableBackupsErr(n int) error {
	if n == 1 {
		return errors.New("the details of a backup file couldn't be read")
	}
	return fmt.Errorf("the details of %s backup files couldn't be read", groupedCount(n))
}

// CleanupConfirmed deletes those of names that the policy still deletes now
// (re-planned, so nothing outside the rules is ever deleted, even if the
// list the user confirmed is stale). It returns what was deleted.
func (bm *BackupManager) CleanupConfirmed(names []string) ([]string, error) {
	if err := bm.CleanupHeld(); err != nil {
		return nil, err
	}
	plan, err := bm.PlanCleanup()
	if err != nil {
		bm.noteCleanup(err)
		return nil, err
	}
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	var chosen []RetentionDeletion
	for _, d := range plan {
		if want[d.Name] {
			chosen = append(chosen, d)
		}
	}
	deleted, err := bm.deletePlanned(chosen)
	bm.sweepAfterCleanup()
	bm.noteOverNumber() // Clean up now: the count is said again (T1)
	return deleted, err
}

// deletePlanned deletes the planned backups. One that can't be deleted is
// named, with why, in the clean-up notice; the rest carry on.
func (bm *BackupManager) deletePlanned(plan []RetentionDeletion) ([]string, error) {
	var deleted, failed, words []string
	// A pin set since the plan was made wins (review F9): each backup's pin
	// is read again, under the lock SetPinned takes, just before it goes.
	bm.pinMu.Lock()
	defer bm.pinMu.Unlock()
	for _, d := range plan {
		if pinned, _ := bm.pinState(d.Name); pinned {
			slog.Info("old backup kept: it was pinned after the clean-up was planned", "component", "backup", "name", d.Name)
			continue
		}
		if err := bm.remove(filepath.Join(bm.backupDir, d.Name)); err != nil {
			slog.Warn("failed to remove old backup", "component", "backup", "name", d.Name, "error", err)
			failed = append(failed, d.Name+" ("+errText(err)+")")
			words = append(words, d.Name+" ("+plainerr.Reason(err)+")")
			continue // the rest carry on
		}
		slog.Info("removed old backup", "component", "backup", "name", d.Name, "reason", d.Reason)
		bm.removeBackupExtras(d.Name)
		deleted = append(deleted, d.Name)
	}
	if len(failed) == 0 {
		bm.noteCleanup(nil)
		return deleted, nil
	}
	err := fmt.Errorf("couldn't delete %d old backups: %s", len(failed), strings.Join(failed, "; "))
	slog.Error("old backups could not be deleted", "component", "backup", "error", err)
	// The notice names each backup and why, in plain words (Task 172 §5).
	bm.mu.Lock()
	bm.rotateErr = &BackupProblem{Kind: ProblemRotationFailed, At: time.Now(), Reason: rotationFailedReason(words, len(deleted))}
	bm.mu.Unlock()
	return deleted, err
}

func (bm *BackupManager) noteCleanup(err error) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	if err != nil {
		slog.Error("old backups could not be deleted", "component", "backup", "error", err)
		bm.rotateErr = &BackupProblem{Kind: ProblemRotationFailed, At: time.Now(), Reason: plainerr.Reason(err)}
	} else {
		bm.rotateErr = nil
	}
}

// errText is an error's text without the path os errors repeat.
func errText(err error) string {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// BackupInfo contains information about a backup file
type BackupInfo struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
	// Kind is what made it: the reason in its name ("startup", "manual",
	// "uploaded" …; "" for a name HOPS doesn't recognise). The page words it.
	Kind string `json:"kind"`
	// Pinned: kept until the admin deletes it, and not counted towards Number
	// of backups kept (Task 187). It starts as the kind says
	// (IsProtectedBackup); the admin can change it (SetPinned).
	Pinned bool `json:"pinned"`
	// PinUnreadable: HOPS couldn't read its pin, so it keeps it as pinned
	// (never deleted by HOPS) and the row says so (review F10).
	PinUnreadable bool `json:"pinUnreadable,omitempty"`
	// Damaged: Check database (or the check right after it was made) found
	// this backup file damaged: it can't be restored or downloaded, never
	// counts, and is never deleted by HOPS (Task 187).
	Damaged bool `json:"damaged,omitempty"`
	// Unchecked: made while HOPS couldn't check its database file, so it may
	// hold the same damage (Task 169).
	Unchecked bool `json:"unchecked,omitempty"`
}

// copyFile copies a file from src to dst
func copyFile(src, dst string) error {
	sourceFile, err := os.Open(src) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if err != nil {
		return err
	}
	defer sourceFile.Close()

	destFile, err := os.OpenFile(dst, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600) // #nosec G304 -- path is built from a validated name under the data dir or a server-chosen temp/backup path, never raw user input
	if err != nil {
		return err
	}
	defer destFile.Close()

	_, err = io.Copy(destFile, sourceFile)
	if err != nil {
		return err
	}

	return destFile.Sync()
}

// rotationFailedReason names each old backup a clean-up couldn't delete (words, each with why), and how many others it
// did delete: counted words that agree with each count, in the one number style (review 3.6c list r5, R5-5).
func rotationFailedReason(words []string, deleted int) string {
	reason := "the old backup " + words[0] + " couldn't be deleted"
	if len(words) > 1 {
		reason = counted.Text(len(words)) + " old backups couldn't be deleted: " + strings.Join(words, "; ")
	}
	switch {
	case deleted == 1:
		reason += "; the other one was deleted"
	case deleted > 1:
		reason += "; the other " + counted.Text(deleted) + " were deleted"
	}
	return reason
}
