package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// The database check (Task 169). HOPS checks its own live database in three
// ways, always through CheckDatabase:
//
//  1. the file itself: SQLite's quick_check (or the full integrity_check for
//     Check database on Settings › Database), plus the tables every HOPS
//     database has (the same check as a backup about to be restored:
//     ValidateHOPSDatabase);
//  2. the links between records: foreign_key_check;
//  3. HOPS's own data: the saved dashboards re-run through the checks a save
//     uses, and what a save can't see across the whole document (the api
//     package installs that part: SetDataChecker).
//
// Each result says what it checked, part by part (Task 178): the file (its
// size, and whether the whole file was read), the tables every HOPS database
// has, the links between records, and the saved data (its dashboards, tabs,
// folders, tiles and notes), each with its own state. The counts come from the
// reads the check already does: there is no second pass over the data.
//
// It runs at every start, before every backup, and from Check database. It
// only reads and never fixes anything. A check that couldn't run (the
// database was busy, it took too long, a read failed) says so: it is never
// "no problems". Physical damage stops new backups and the deleting of old
// ones, so good backups are never rotated away for damaged ones. A check that
// couldn't run changes nothing about backups: they are made and cleaned up as
// usual, and marked (owner, Task 172: "Same rule, always").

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

// maxKeptFindings bounds the findings a result keeps (the rest are counted):
// a big list is never held in memory (Pi Zero).
const maxKeptFindings = 200

// maxDetailRows bounds how much of SQLite's own report a damaged finding keeps.
const maxDetailRows = 20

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

// DataChecker checks HOPS's own data through q, calling emit for each
// problem, and counts what it walks in counts as it goes (Read once the saved
// document is read). An error means it couldn't finish (never "no problems").
type DataChecker func(ctx context.Context, q CheckQuerier, emit func(CheckFinding), counts *DataCounts) error

// CheckQuerier is what the check reads through (*sql.DB).
type CheckQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// checkState is the manager's record of checks (guarded by bm.mu).
type checkState struct {
	data DataChecker
	// outside is Check database's outside-pictures part (Task 195), nil until the router installs it.
	outside OutsideChecker
	// The start check or Check database, while one runs (one at a time).
	running        bool
	runningSince   time.Time
	runningTrigger string
	runningFull    bool
	// The part the running check is on (1-based), of how many, and its name.
	runningPart, runningParts int
	runningPartName           string
	done                      chan struct{}
	cancel                    context.CancelFunc
	wg                        sync.WaitGroup
	last                      *CheckResult
	// damagedByFull: the damage on record was found by integrity_check, which
	// a later quick_check that passes can't clear (it checks less); the next
	// start then runs the full check (kept across restarts).
	damagedByFull bool
	// lastFullAt: when the full check last ran (UTC; kept across restarts).
	lastFullAt time.Time
}

// SetDataChecker installs the HOPS-data part of the check (the api package).
func (bm *BackupManager) SetDataChecker(fn DataChecker) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.chk.data = fn
}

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

// CheckStatus returns the last check and the one running now, if any.
func (bm *BackupManager) CheckStatus() CheckStatus {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	s := CheckStatus{Running: bm.chk.running, Last: bm.chk.last}
	if !bm.chk.lastFullAt.IsZero() {
		s.LastFullAt = hopstime.Stamp(bm.chk.lastFullAt)
	}
	if bm.dbDamaged != nil {
		s.Damaged = &DamageOnRecord{Reason: bm.dbDamaged.Reason, Since: hopstime.Stamp(bm.dbDamaged.At), ByFull: bm.chk.damagedByFull}
	}
	s.CleanupHeld = bm.dbDamaged != nil
	if bm.chk.running {
		s.RunningSince = hopstime.Stamp(bm.chk.runningSince)
		s.RunningTrigger = bm.chk.runningTrigger
		s.RunningFull = bm.chk.runningFull
		s.RunningPart, s.RunningParts, s.RunningPartName = bm.chk.runningPart, bm.chk.runningParts, bm.chk.runningPartName
	}
	return s
}

// checkFinishedHook, when set (tests only; nil in the product, so it does
// nothing), runs the moment a check StartCheck began says it has finished: the
// status read from inside it must already hold that check's result.
var checkFinishedHook func()

// StartCheck starts the start check or Check database in the background on
// db (the live database), unless one is already running. It returns whether
// this call started it, and a channel closed when the running one ends.
func (bm *BackupManager) StartCheck(db *sql.DB, full bool, trigger string) (bool, <-chan struct{}) {
	bm.mu.Lock()
	if bm.chk.running {
		done := bm.chk.done
		bm.mu.Unlock()
		return false, done
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	bm.chk.running, bm.chk.runningSince, bm.chk.runningTrigger, bm.chk.runningFull = true, time.Now(), trigger, full
	// Check database also checks every backup file: one part more (Task 187).
	extra := 0
	if trigger == CheckByButton {
		extra = 2 // the outside pictures (Task 195), then the backups
	}
	bm.chk.runningPart, bm.chk.runningParts, bm.chk.runningPartName = 1, partsToRun(bm.chk.data)+extra, PartFile
	bm.chk.done, bm.chk.cancel = done, cancel
	bm.chk.wg.Add(1)
	bm.mu.Unlock()
	onPart := func(n, of int, name string) {
		bm.mu.Lock()
		bm.chk.runningPart, bm.chk.runningParts, bm.chk.runningPartName = n, of+extra, name
		bm.mu.Unlock()
	}
	go func() {
		defer bm.chk.wg.Done()
		defer close(done)
		defer cancel()
		res := bm.checkDatabase(ctx, db, full, trigger, onPart)
		if extra > 0 {
			of := len(res.Parts)
			onPart(of+1, of, PartOutside)
			res.Parts = append(res.Parts, checkOutsidePictures(ctx, bm.outsideChecker()))
			onPart(of+2, of, PartBackups)
			res.Parts = append(res.Parts, bm.checkBackupFiles(ctx))
		}
		// The result is kept and "running" cleared in one step, so the status
		// never says the check has finished while it still holds the previous
		// result (Task 178 review: old data never passes as new).
		bm.mu.Lock()
		bm.recordCheckLocked(res)
		bm.chk.running, bm.chk.done, bm.chk.cancel = false, nil, nil
		bm.chk.runningPart, bm.chk.runningParts, bm.chk.runningPartName = 0, 0, ""
		bm.mu.Unlock()
		if checkFinishedHook != nil {
			checkFinishedHook()
		}
	}()
	return true, done
}

// StartNeedsFullCheck: damage only the full check finds is on record, so the
// start check must be the full one (a quick one would pass and say nothing).
func (bm *BackupManager) StartNeedsFullCheck() bool {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	return bm.dbDamaged != nil && bm.chk.damagedByFull
}

// StopChecks stops a running start check or Check database and waits for it
// (before the database is closed).
func (bm *BackupManager) StopChecks() {
	bm.mu.Lock()
	if bm.chk.cancel != nil {
		bm.chk.cancel()
	}
	bm.mu.Unlock()
	bm.chk.wg.Wait()
}

// errCheckStopped: the check was stopped (HOPS is stopping).
var errCheckStopped = errors.New("HOPS was stopping")

// failure is why a part of the check couldn't run: busy (or out of time),
// damaged (SQLite says the file is), or another failure.
type failure int

const (
	failOther failure = iota
	failBusy
	failTimeout
	failDamaged
)

// MeansDamage: err, from reading or checking a database, says the file is damaged or not a database at all
// (SQLite's own "corrupt" or "not a database"); any other error (busy, a time limit, the disk) means HOPS couldn't
// check it, never that it is damaged (R2; 3.6b review S11).
func MeansDamage(err error) bool {
	return err != nil && classifyCheckErr(context.Background(), err) == failDamaged
}

// classifyCheckErr says what an error from the check means. A database that
// is busy or took too long is "couldn't check", never "damaged".
func classifyCheckErr(ctx context.Context, err error) failure {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return failTimeout
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		switch se.Code() & 0xff {
		case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED
			return failBusy
		case 11, 26: // SQLITE_CORRUPT, SQLITE_NOTADB
			return failDamaged
		}
	}
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "database is locked") || strings.Contains(s, "sqlite_busy"):
		return failBusy
	case strings.Contains(s, "malformed") || strings.Contains(s, "not a database"):
		return failDamaged
	}
	return failOther
}

// checkRun collects one run's result, streaming: only the first
// maxKeptFindings are kept.
type checkRun struct {
	ctx     context.Context
	timeout time.Duration
	res     *CheckResult
	busy    bool
}

func (c *checkRun) emit(f CheckFinding) {
	c.res.Count++
	if len(c.res.Findings) < maxKeptFindings {
		c.res.Findings = append(c.res.Findings, f)
	}
}

// damaged records the file as damaged, in plain words; SQLite's report goes to HOPS's log, once, as the check finds
// it (Settings › Database shows no Details: owner, 2026-12-08, "failure technical details should go").
func (c *checkRun) damaged(reason, detail string) {
	if c.res.Physical == PhysicalDamaged {
		return // said once: the first part that found it
	}
	c.res.Physical = PhysicalDamaged
	if c.res.DamagedReason == "" {
		c.res.DamagedReason = reason
	}
	slog.Error("database check: what SQLite reports about the damage", "component", "backup", "reason", reason, "detail", detail)
	c.emit(CheckFinding{Kind: FindingDamaged, Text: capitalizeFirst(reason) + "."})
}

// couldnt records that part couldn't run. An error SQLite calls damage is
// damage, never "couldn't check".
func (c *checkRun) couldnt(part string, err error) {
	switch classifyCheckErr(c.ctx, err) {
	case failDamaged:
		c.damaged("part of the database file can't be read", err.Error())
		return
	case failBusy:
		c.busy = true
		c.res.Unchecked = append(c.res.Unchecked, part+": HOPS's database was busy")
	case failTimeout:
		c.busy = true
		c.res.Unchecked = append(c.res.Unchecked, fmt.Sprintf("%s: it didn't finish within %s (HOPS's database may be busy, or very large)", part, hopstime.DurationWords(c.timeout)))
	default:
		if errors.Is(err, context.Canceled) {
			err = errCheckStopped
		}
		c.res.Unchecked = append(c.res.Unchecked, part+": "+checkErrWords(err))
	}
	slog.Warn("database check: a part couldn't run", "component", "backup", "part", part, "error", err)
}

// PlainCheckError is a part that couldn't be checked, already in plain words
// (the data checker's: e.g. the dashboards weren't in this version's form).
type PlainCheckError struct{ Words string }

func (e *PlainCheckError) Error() string { return e.Words }

// checkErrWords is a plain reason for a failure that is neither busy nor damage.
func checkErrWords(err error) string {
	var pe *PlainCheckError
	if errors.As(err, &pe) {
		return pe.Words
	}
	if errors.Is(err, errCheckStopped) {
		return "HOPS was stopping"
	}
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "unable to open database file") || strings.Contains(s, "no such file"):
		return "HOPS couldn't open its database file (" + plainerr.LogsHaveReason + ")"
	case strings.Contains(s, "permission denied"):
		return "HOPS isn't allowed to read its database file"
	}
	return "a read failed (" + plainerr.LogsHaveReason + ")"
}

// Check parts, as the page names them.
const (
	partFile  = "the database file"
	partLinks = "the links between records"
	partData  = "HOPS's own data"
)

// CheckDatabase runs the checks on db (the live database) and returns the
// result; RecordCheck keeps it. It reads only. With a file behind db, it
// reads through a connection of its own (read-only), so a long check never
// holds the one connection HOPS serves pages with; an in-memory database is
// read through db itself.
func (bm *BackupManager) CheckDatabase(parent context.Context, db *sql.DB, full bool, trigger string) CheckResult {
	return bm.checkDatabase(parent, db, full, trigger, nil)
}

// partsToRun is how many parts a check runs: 4, or 3 without the data part.
func partsToRun(data DataChecker) int {
	if data == nil {
		return 3
	}
	return 4
}

// notTried is a part's reason when an earlier part's failure stopped it.
const notTried = "not tried, because the database file couldn't be checked"

// checkDatabase is CheckDatabase, saying each part as it starts (onPart: the
// part's number, of how many, and its name; nil: not said).
func (bm *BackupManager) checkDatabase(parent context.Context, db *sql.DB, full bool, trigger string, onPart func(n, of int, name string)) (res CheckResult) {
	start := time.Now()
	res = CheckResult{Full: full, Trigger: trigger, StartedAt: start.UTC(), Physical: PhysicalUnchecked, Findings: []CheckFinding{}}
	timeout := QuickCheckTimeout
	switch {
	case full:
		timeout = FullCheckTimeout
	case trigger == CheckBeforeBackup || trigger == CheckAfterSave:
		timeout = BackupCheckTimeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	c := &checkRun{ctx: ctx, timeout: timeout, res: &res}
	bm.mu.Lock()
	data := bm.chk.data
	bm.mu.Unlock()
	of := partsToRun(data)
	// The four parts, always all said: one that doesn't run says why.
	file := &CheckPart{Part: PartFile, State: PartOK}
	tables := &CheckPart{Part: PartTables, State: PartOK}
	links := &CheckPart{Part: PartLinks, State: PartOK}
	dataPart := &CheckPart{Part: PartData, State: PartOK}
	begin := func(n int, name string) {
		if onPart != nil {
			onPart(n, of, name)
		}
	}
	defer func() {
		res.Parts = []CheckPart{*file, *tables, *links, *dataPart}
		res.CheckedAt = time.Now().UTC()
		res.TookMs = time.Since(start).Milliseconds()
		res.Outcome = outcomeOf(c)
		slog.Info("database check", "component", "backup", "trigger", trigger, "full", full, "outcome", res.Outcome,
			"problems", res.Count, "took_ms", res.TookMs)
	}()
	// skipRest marks the parts after a damaged file as not run.
	skipRest := func(parts ...*CheckPart) {
		for _, p := range parts {
			p.State = PartSkipped
		}
	}

	begin(1, PartFile)
	q, closeQ, err := bm.checkConn(ctx, db)
	if err != nil {
		c.partFailed(file, partFile, err)
		c.res.Unchecked = append(c.res.Unchecked, partLinks+": not checked", partData+": not checked")
		if res.Physical == PhysicalDamaged {
			skipRest(tables, links, dataPart)
		} else {
			for _, p := range []*CheckPart{tables, links, dataPart} {
				p.State, p.Reason = PartCouldnt, notTried
			}
		}
		return res
	}
	defer closeQ()

	// 1. The file itself (and its size: the header's page count, no extra pass).
	file.SizeBytes = databaseSize(ctx, q)
	var detail []string
	sound, err := physicalCheck(ctx, q, full, func(row string) {
		if len(detail) < maxDetailRows {
			detail = append(detail, row)
		}
	})
	switch {
	case err != nil:
		c.partFailed(file, partFile, err)
		if res.Physical == PhysicalDamaged {
			skipRest(tables)
		} else {
			tables.State, tables.Reason = PartCouldnt, notTried
		}
	case !sound:
		c.damaged("part of the database file can't be read correctly", strings.Join(detail, "\n"))
		file.State, file.Damaged, file.Problems = PartProblems, true, 1
		skipRest(tables)
	default:
		// 2. The tables every HOPS database has.
		begin(2, PartTables)
		required := len(requiredTables)
		tables.Required = &required
		if missing, err := missingTables(ctx, q); err != nil {
			c.partFailed(tables, partFile, err)
		} else {
			found := required - len(missing)
			tables.RequiredFound = &found
			tables.InFile = tablesInFile(ctx, q)
			if len(missing) > 0 {
				c.damaged("part of what HOPS keeps in its database is missing", "missing tables: "+strings.Join(missing, ", "))
				tables.State, tables.Damaged, tables.Problems = PartProblems, true, len(missing)
			} else {
				res.Physical = PhysicalSound
			}
		}
	}
	// A damaged file: the rest still runs for Check database (the whole
	// list), not before a backup (which is refused anyway).
	if res.Physical == PhysicalDamaged && !full {
		c.res.Skipped = append(c.res.Skipped, partLinks, partData)
		skipRest(links, dataPart)
		return res
	}

	// 3. The links between records.
	begin(3, PartLinks)
	links.LinkKinds = linkKinds(ctx, q)
	if err := foreignKeyCheck(ctx, q, c.emitFor(links)); err != nil {
		c.partFailed(links, partLinks, err)
	}

	// 4. HOPS's own data.
	if data == nil {
		// Not installed yet (the backup taken before a start-up conversion).
		dataPart.State, dataPart.Reason = PartCouldnt, "HOPS was still starting"
		return res
	}
	begin(4, PartData)
	res.DataChecked = true
	counts := &DataCounts{}
	err = data(ctx, q, c.emitFor(dataPart), counts)
	if counts.Read {
		dataPart.Counts = counts
	}
	if err != nil {
		res.DataChecked = false
		c.partFailed(dataPart, partData, err)
	}
	return res
}

// emitFor is emit, counting each problem as p's.
func (c *checkRun) emitFor(p *CheckPart) func(CheckFinding) {
	return func(f CheckFinding) {
		p.Problems++
		if p.State == PartOK {
			p.State = PartProblems
		}
		c.emit(f)
	}
}

// partFailed records that part p couldn't run (words: its name in the
// Unchecked list), or, when SQLite calls the error damage, that it found the
// file damaged.
func (c *checkRun) partFailed(p *CheckPart, words string, err error) {
	n, wasDamaged := len(c.res.Unchecked), c.res.Physical == PhysicalDamaged
	c.couldnt(words, err)
	if len(c.res.Unchecked) > n {
		p.State, p.Reason = PartCouldnt, strings.TrimPrefix(c.res.Unchecked[n], words+": ")
		return
	}
	p.State, p.Damaged, p.Stopped = PartProblems, true, true
	if !wasDamaged {
		p.Problems++
	}
}

// databaseSize is the database's size in bytes, from its header (nil: it
// couldn't be read, which the page says; logged).
func databaseSize(ctx context.Context, q CheckQuerier) *int64 {
	var size int64
	if err := q.QueryRowContext(ctx, "SELECT page_count * page_size FROM pragma_page_count(), pragma_page_size()").Scan(&size); err != nil {
		slog.Warn("database check: couldn't read the database's size", "component", "backup", "error", err)
		return nil
	}
	return &size
}

// tablesInFile is how many tables the file holds (nil: not counted; logged).
func tablesInFile(ctx context.Context, q CheckQuerier) *int {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`).Scan(&n); err != nil {
		slog.Warn("database check: couldn't count the tables", "component", "backup", "error", err)
		return nil
	}
	return &n
}

// linkKinds is how many kinds of link foreign_key_check checks: each pair of
// a list and the list its records point at, as its findings are grouped (nil:
// not counted; logged). It reads only the schema.
func linkKinds(ctx context.Context, q CheckQuerier) *int {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT DISTINCT m.name, f."table" FROM sqlite_master m, pragma_foreign_key_list(m.name) f WHERE m.type = 'table')`).Scan(&n); err != nil {
		slog.Warn("database check: couldn't count the kinds of link", "component", "backup", "error", err)
		return nil
	}
	return &n
}

func outcomeOf(c *checkRun) string {
	switch {
	case c.res.Physical == PhysicalDamaged:
		return CheckDamaged
	case len(c.res.Unchecked) > 0 && c.busy:
		return CheckBusy
	case len(c.res.Unchecked) > 0:
		return CheckFailed
	case c.res.Count > 0:
		return CheckProblems
	}
	return CheckOK
}

// checkConn is what the check reads through: a read-only connection of its
// own. In WAL mode a reader blocks neither the serving connection's writes nor
// VACUUM INTO. Two harmless waits remain (review N10): when SQLite is not in
// WAL mode (the journal-mode notice says so), the reader's shared lock during
// a long integrity_check holds the serving connection's commits up to its
// busy wait; and a wal_checkpoint(TRUNCATE) (Discovery's) waits for the
// reader to finish. Both are milliseconds at today's sizes.
//
// checkConn: a read-only connection of its
// own to db's file, or db itself for an in-memory database (or none: the
// manager's live one, then its file).
func (bm *BackupManager) checkConn(ctx context.Context, db *sql.DB) (CheckQuerier, func(), error) {
	if db == nil {
		bm.mu.Lock()
		db = bm.liveDB
		bm.mu.Unlock()
	}
	file := ""
	if db != nil {
		f, err := mainFileOf(ctx, db)
		if err != nil {
			return nil, nil, err
		}
		if f == "" {
			return db, func() {}, nil // in memory: read through db itself
		}
		file = f
	} else {
		file = bm.dbPath
	}
	uri, err := sqliteFileURI(file, "mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, nil, err
	}
	ro, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, nil, err
	}
	ro.SetMaxOpenConns(1)
	return ro, func() { ro.Close() }, nil // #nosec G104 -- a read-only handle; nothing to lose on close
}

// mainFileOf is the file of db's main database ("" in memory).
func mainFileOf(ctx context.Context, db *sql.DB) (string, error) {
	rows, err := db.QueryContext(ctx, "PRAGMA database_list")
	if err != nil {
		return "", err
	}
	defer rows.Close() // #nosec G104 -- read-only query; nothing to lose on close
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return "", err
		}
		if name == "main" {
			if file == "" {
				return "", rows.Err()
			}
			return filepath.Clean(file), rows.Err()
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return "", nil
}

// physicalCheck runs quick_check (full: integrity_check) through q, streaming
// each fault to each. sound is true only when SQLite answered "ok". Shared by
// the live check and the check of a backup about to be restored.
func physicalCheck(ctx context.Context, q CheckQuerier, full bool, each func(string)) (sound bool, err error) {
	pragma := "PRAGMA quick_check(100)"
	if full {
		pragma = "PRAGMA integrity_check(100)"
	}
	rows, err := q.QueryContext(ctx, pragma)
	if err != nil {
		return false, err
	}
	defer rows.Close() // #nosec G104 -- read-only query; nothing to lose on close
	sawOK, faults := false, 0
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return false, err
		}
		if s == "ok" {
			sawOK = true
			continue
		}
		faults++
		each(s)
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	return sawOK && faults == 0, nil
}

// missingTables lists the required tables q's database lacks.
func missingTables(ctx context.Context, q CheckQuerier) ([]string, error) {
	var missing []string
	for _, t := range requiredTables {
		var n int
		if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, t).Scan(&n); err != nil {
			return nil, err
		}
		if n == 0 {
			missing = append(missing, t)
		}
	}
	return missing, nil
}

// linkWords says, in plain words, that records of a table point at a missing
// record of another, and where they are seen: one record, then n.
var linkWords = map[string][2]string{
	"icons\x00icon_categories":    {"1 icon in Settings › Icons is in a category that no longer exists", "%s icons in Settings › Icons are in a category that no longer exists"},
	"sessions\x00users":           {"1 sign-in belongs to a user that no longer exists", "%s sign-ins belong to a user that no longer exists"},
	"helper_move_keys\x00helpers": {"1 saved key belongs to a HOPS helper that no longer exists (Settings › HOPS helpers)", "%s saved keys belong to a HOPS helper that no longer exists (Settings › HOPS helpers)"},
}

// scanTables are Discovery's tables that belong to a scan.
var scanTables = map[string]bool{"scan_replaced_results": true, "scan_left_out": true, "scan_gateway": true,
	"scan_slow_hosts": true, "scan_file_check": true, "scan_file_entries": true, "scan_warnings": true, "scan_results": true}

// foreignKeyCheck streams foreign_key_check, counting the broken links of
// each table→parent pair, and emits one finding per pair.
func foreignKeyCheck(ctx context.Context, q CheckQuerier, emit func(CheckFinding)) error {
	rows, err := q.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer rows.Close() // #nosec G104 -- read-only query; nothing to lose on close
	type pair struct{ table, parent string }
	counts := map[pair]int{}
	var order []pair
	for rows.Next() {
		var table, parent string
		var rowid sql.NullInt64
		var fkid int
		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return err
		}
		p := pair{table, parent}
		if counts[p] == 0 {
			order = append(order, p)
		}
		counts[p]++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range order {
		text, detail := linkText(p.table, p.parent, counts[p])
		if detail != "" {
			// HOPS's own names of the two lists: in HOPS's log, once, as the check finds them (no Details on screen).
			slog.Warn("database check: records linked to ones that aren't there", "component", "backup", "lists", detail,
				"count", counts[p])
		}
		emit(CheckFinding{Kind: FindingLink, Text: text})
	}
	return nil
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

// linkText says n records of table point at missing records of parent, in the admin's words and the one number style;
// for lists the admin never sees by name, HOPS's own names for them (detail) go only to HOPS's log (review 3.6c list r5,
// R5-5b; fix round 25).
func linkText(table, parent string, n int) (text, detail string) {
	w, ok := linkWords[table+"\x00"+parent]
	if !ok && parent == "scans" && scanTables[table] {
		w, ok = [2]string{"1 saved Discovery result belongs to a scan that no longer exists (Settings › Discovery)",
			"%s saved Discovery results belong to a scan that no longer exists (Settings › Discovery)"}, true
	}
	if ok {
		if n == 1 {
			return w[0] + ". Nothing was changed.", ""
		}
		return fmt.Sprintf(w[1], counted.Text(n)) + ". Nothing was changed.", ""
	}
	detail = fmt.Sprintf("HOPS's %q list, linked to its %q list", table, parent)
	// What it does to the admin's things and what to do (review 3.6c list r6, R6-5): this covers every list without
	// words of its own, the dashboards' included.
	const next = " Nothing was changed. If something you made is missing or wrong, restore a backup made before this " +
		"check: on Settings › Backups, click " + RestoreButton + " on its row. Otherwise there is nothing to do."
	if n == 1 {
		return "1 record HOPS keeps is linked to one that isn't there, so it may be missing from what HOPS shows." + next, detail
	}
	return counted.Text(n) + " records HOPS keeps are linked to ones that aren't there, so they may be missing from what " +
		"HOPS shows." + next, detail
}

func capitalizeFirst(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return string(s[0]-32) + s[1:]
}

// RecordCheck keeps a check's result: the last check Settings › Backups
// shows, and the notices. Damage is kept until a check finds the file sound
// (a quick_check that passes can't clear what integrity_check found); it is
// saved with the backup notices, so a restart that can't check still says it.
// Problems in the links or data are replaced by the next check that ran
// those parts. "Couldn't check" is said until a check runs in full.
func (bm *BackupManager) RecordCheck(res CheckResult) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bm.recordCheckLocked(res)
}

// recordCheckLocked is RecordCheck with bm.mu held.
func (bm *BackupManager) recordCheckLocked(res CheckResult) {
	r := res
	bm.chk.last = &r
	at := res.CheckedAt
	if at.IsZero() {
		at = time.Now().UTC()
	}
	saveDamage := false
	if res.Full && res.Physical != PhysicalUnchecked {
		bm.chk.lastFullAt = at.UTC()
		saveDamage = true
	}
	switch res.Physical {
	case PhysicalDamaged:
		reason := res.DamagedReason
		if bm.dbDamaged == nil {
			bm.dbDamaged = &BackupProblem{Kind: ProblemDatabaseDamaged, At: at, Reason: reason}
			saveDamage = true
		} else if bm.dbDamaged.Reason != reason {
			bm.dbDamaged.Reason = reason // still damaged since the first time it was found
			saveDamage = true
		}
		if res.Full && !bm.chk.damagedByFull {
			bm.chk.damagedByFull = true
			saveDamage = true
		}
	case PhysicalSound:
		if bm.dbDamaged != nil && !(bm.chk.damagedByFull && !res.Full) {
			bm.dbDamaged = nil
			bm.chk.damagedByFull = false
			saveDamage = true
		}
	}
	// Links and data: only when both parts ran (a part that couldn't run
	// leaves what an earlier check found).
	// A check without HOPS's own data (before the data check is installed, at
	// the very start) didn't run in full: it keeps what an earlier one found (N2).
	ranAll := len(res.Unchecked) == 0 && len(res.Skipped) == 0 && res.DataChecked
	others := 0
	for _, f := range res.Findings {
		if f.Kind != FindingDamaged {
			others++
		}
	}
	if res.Count > len(res.Findings) { // the rest weren't kept: count them as links/data
		others += res.Count - len(res.Findings)
	}
	switch {
	case others > 0:
		bm.dbProblems = &BackupProblem{Kind: ProblemDatabaseProblems, Trigger: res.Trigger, At: at, Count: others,
			Reason: counted.Words(others, "problem", "problems")}
	case ranAll:
		bm.dbProblems = nil
	}
	switch {
	case res.Physical == PhysicalDamaged:
		// Damaged is said as damaged, never also as "couldn't check" (I2).
		bm.dbUnchecked = nil
	case len(res.Unchecked) > 0:
		// FileUnchecked: the file part itself didn't run, so a new backup may be
		// damaged (it is marked). Only HOPS's data or the links not checked
		// says nothing about the backups (re-review R1).
		bm.dbUnchecked = &BackupProblem{Kind: ProblemDatabaseUnchecked, Trigger: res.Trigger, At: at, Reason: strings.Join(res.Unchecked, "; "),
			FileUnchecked: res.Physical == PhysicalUnchecked}
	default:
		bm.dbUnchecked = nil
	}
	if saveDamage {
		bm.saveNoticesLocked()
	}
}

// CleanupHeld is why no older backup may be deleted now (nil: it may): the
// file is damaged. It holds the clean-up after a backup, the daily one and
// Clean up now alike. A check that couldn't run holds nothing (Task 172).
func (bm *BackupManager) CleanupHeld() error {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	if bm.dbDamaged != nil {
		return ErrCleanupWhileDamaged
	}
	return nil
}

// HasDataProblems reports whether problems in the links or data are on record.
func (bm *BackupManager) HasDataProblems() bool {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	return bm.dbProblems != nil
}

// DamagedError refuses a backup (or a cleanup) while the file is damaged.
type DamagedError struct {
	Reason string
	Since  time.Time
}

func (e *DamagedError) Error() string {
	return "HOPS's database is damaged (" + e.Reason + "), so no backup was made and no older backup was deleted"
}

// gate is what the check before a backup decided.
type gate int

const (
	gateBackup    gate = iota // sound: back up, then clean up as usual
	gateUnchecked             // the check couldn't run in full: back up and clean up as usual, mark the backup
	gateRefuse                // damaged: no backup, nothing older deleted
	gateSetAside              // damaged, before a restore or a factory reset: keep a raw copy aside
)

// backupGate runs the check before a backup and says what to do. A damaged
// file is never backed up and nothing older is deleted (*DamagedError). The
// safety copy before a restore or a factory reset is the exception: refusing
// it would stop the very restore that mends the damage, and a backup of a
// damaged file may not even be possible (VACUUM INTO reads every page), so
// the file is kept aside as it is instead (setAsideDamaged), outside the
// backups. A check that couldn't run in full backs up and cleans up as usual
// (Task 172), and the backup is marked as made without a check.
func (bm *BackupManager) backupGate(db *sql.DB, reason string) (gate, error) {
	res := bm.CheckDatabase(context.Background(), db, false, CheckBeforeBackup)
	bm.RecordCheck(res)
	bm.mu.Lock()
	damaged := bm.dbDamaged
	bm.mu.Unlock()
	if damaged != nil {
		if reason == RestoreReason || reason == FactoryResetReason {
			slog.Warn("database check: the file is damaged; it is kept aside as it is instead of a safety backup, and no older backup is deleted", "component", "backup", "trigger", reason)
			return gateSetAside, nil
		}
		slog.Error("database check: the file is damaged; no backup made, no older backup deleted", "component", "backup", "trigger", reason, "reason", damaged.Reason)
		return gateRefuse, &DamagedError{Reason: damaged.Reason, Since: damaged.At}
	}
	if !res.Sound() {
		slog.Warn("database check couldn't check the file before a backup; the backup is made, and marked as made without a check", "component", "backup", "trigger", reason)
		return gateUnchecked, nil
	}
	return gateBackup, nil
}

// DamagedCopyPrefix names the copy of a damaged database kept aside before a
// restore or a factory reset: hops.db.damaged-<time> in the data folder.
const DamagedCopyPrefix = ".damaged-"

// IsDamagedCopy reports whether path is a damaged copy kept aside.
func IsDamagedCopy(path string) bool { return strings.Contains(filepath.Base(path), DamagedCopyPrefix) }

// setAsideDamaged copies the damaged database file (and its WAL) as it is to
// hops.db.damaged-<time> in the data folder, so the data being replaced is
// never lost, and says so in a notice kept until dismissed. It is not a
// backup HOPS can restore: Settings › Backups lists it on its own, with
// Download and Delete (ListDamagedCopies), and HOPS never deletes it by itself.
func (bm *BackupManager) setAsideDamaged(reason string) (string, error) {
	base := bm.dbPath + DamagedCopyPrefix + hopstime.FileStamp(time.Now())
	dst := base
	for n := 2; ; n++ {
		if _, err := os.Lstat(dst); os.IsNotExist(err) {
			break
		}
		dst = fmt.Sprintf("%s-%d", base, n)
	}
	// The file and its WAL are copied while a read transaction is held on a
	// connection of the copy's own (review M4): while a reader holds its
	// snapshot, SQLite never resets the WAL, so every page a checkpoint writes
	// into the main file meanwhile is still in the copied WAL, and the copy is
	// whole. (VACUUM INTO, the backups' consistent copy, reads every page and
	// fails on the damage.) If the damage stops even that read, the copy is
	// made without it, and the log says so.
	release, held := bm.holdReadSnapshot()
	defer release()
	if err := copyFile(bm.dbPath, dst); err != nil {
		os.Remove(dst) // #nosec G104 -- best-effort cleanup on an error path; the primary error is returned (logged)
		return "", fmt.Errorf("failed to keep a copy of the damaged database: %w", err)
	}
	if _, err := os.Lstat(bm.dbPath + "-wal"); err == nil {
		if err := copyFile(bm.dbPath+"-wal", dst+"-wal"); err != nil {
			os.Remove(dst)          // #nosec G104 -- best-effort cleanup on an error path; the primary error is returned (logged)
			os.Remove(dst + "-wal") // #nosec G104 -- best-effort cleanup on an error path; the primary error is returned (logged)
			return "", fmt.Errorf("failed to keep a copy of the damaged database: %w", err)
		}
	}
	slog.Warn("kept a copy of the damaged database aside instead of a safety backup", "component", "backup", "trigger", reason, "file", dst)
	bm.NoteDamagedCopyKept(reason, held)
	return dst, nil
}

// NoteDamagedCopyKept records the notice that a copy of the damaged database was kept aside before reason (a
// restore or a factory reset), held: whether it was held still while copied. The store's restore keeps its copy
// itself (phase 3.6b) and says it here, the one notice for it.
func (bm *BackupManager) NoteDamagedCopyKept(reason string, held bool) {
	what := "the restore"
	after := " The sign-ins and secret keys it holds stop working once the restore is applied (the restored HOPS makes new ones); if you cancel the restore instead, they still work, so don't share the copy."
	if reason == FactoryResetReason {
		what, after = "the factory reset", ""
	}
	bm.mu.Lock()
	defer bm.mu.Unlock()
	// Its own notice (review N8), dismissible and kept across restarts. No file
	// name (its time is UTC without a Z, review N9): the page lists the copy
	// with its time in this browser's style.
	why, label := "of its damaged database in its data folder, in place of a safety backup, which can't be made of a damaged database", "Damaged copy kept from"
	bm.damagedKept = &BackupProblem{Kind: ProblemDamagedCopyKept, Trigger: reason, At: time.Now().UTC(), Reason: fmt.Sprintf(
		"Before %s, HOPS kept a copy %s. "+
			"It is listed on Settings › Backups as \"%s\" and the time at the end of this notice, with "+DownloadButton+" and "+DeleteButton+". "+
			"HOPS never deletes it by itself: once you no longer need it, click "+DeleteButton+" on its row.%s%s", what, why, label, after, notHeld(held))}
	bm.saveNoticesLocked()
}

// notHeld is the kept-copy notice's words when the WAL couldn't be held still
// while copying (re-review R3): never only a log line.
func notHeld(held bool) string {
	if held {
		return ""
	}
	return " HOPS couldn't hold its database still while copying it (the damage stopped it), so this copy may be missing changes made in the last moments before it."
}

// NoteKeysRenewed adds to the kept-copy notice that the live sign-ins and
// keys were replaced, so the copy's no longer work (a factory reset over a
// damaged database, review M2).
func (bm *BackupManager) NoteKeysRenewed(words string) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	if bm.damagedKept == nil {
		return
	}
	bm.damagedKept.Reason += " " + words
	bm.saveNoticesLocked()
}

// holdReadSnapshot opens a read transaction on a read-only connection of its
// own and returns what ends it, and whether it held. A failure (the damage, a
// busy file) holds nothing; the caller says so in the notice.
func (bm *BackupManager) holdReadSnapshot() (release func(), held bool) {
	uri, err := sqliteFileURI(bm.dbPath, "mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		slog.Warn("damaged copy: couldn't hold the WAL in place while copying", "component", "backup", "error", err)
		return func() {}, false
	}
	ro, err := sql.Open("sqlite", uri)
	if err != nil {
		slog.Warn("damaged copy: couldn't hold the WAL in place while copying", "component", "backup", "error", err)
		return func() {}, false
	}
	ctx := context.Background()
	conn, err := ro.Conn(ctx)
	if err == nil {
		if _, err = conn.ExecContext(ctx, "BEGIN"); err == nil {
			var n int
			if err = conn.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master").Scan(&n); err == nil {
				return func() {
					conn.ExecContext(ctx, "ROLLBACK") // #nosec G104 -- a read-only transaction; nothing to lose
					conn.Close()                      // #nosec G104 -- a read-only handle; nothing to lose on close
					ro.Close()                        // #nosec G104 -- a read-only handle; nothing to lose on close
				}, true
			}
		}
		conn.Close() // #nosec G104 -- a read-only handle on an error path
	}
	ro.Close() // #nosec G104 -- a read-only handle on an error path
	slog.Warn("damaged copy: couldn't hold the WAL in place while copying (the damage may stop it); copying as it is", "component", "backup", "error", err)
	return func() {}, false
}

// DamagedCopy is a damaged database kept aside before a restore or a factory
// reset (setAsideDamaged), as Settings › Backups lists it.
type DamagedCopy struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
}

// ErrDamagedCopyNotFound: no damaged copy by that name (or not a valid name).
var ErrDamagedCopyNotFound = errors.New("damaged copy not found")

// damagedCopyPattern is a damaged copy's name for the database file base.
func (bm *BackupManager) damagedCopyPattern() *regexp.Regexp {
	return regexp.MustCompile(`^` + regexp.QuoteMeta(filepath.Base(bm.dbPath)+DamagedCopyPrefix) + `\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}Z?(-\d+)?$`)
}

// ListDamagedCopies lists the damaged copies kept aside, newest first. They
// are never hidden (each uses disk space) and never deleted by HOPS itself.
// An unreadable data folder is an error, never "none".
func (bm *BackupManager) ListDamagedCopies() ([]DamagedCopy, error) {
	entries, err := os.ReadDir(filepath.Dir(bm.dbPath))
	if err != nil {
		return nil, err
	}
	pat := bm.damagedCopyPattern()
	out := []DamagedCopy{}
	for _, e := range entries {
		if !pat.MatchString(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			return nil, err
		}
		size := fi.Size()
		if wi, err := os.Lstat(filepath.Join(filepath.Dir(bm.dbPath), e.Name()+"-wal")); err == nil {
			size += wi.Size()
		}
		out = append(out, DamagedCopy{Name: e.Name(), Size: size, CreatedAt: fi.ModTime().UTC()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

// DamagedCopyFiles is the files of the damaged copy name (the copy, and its
// WAL when there is one), for its download.
func (bm *BackupManager) DamagedCopyFiles(name string) ([]string, error) {
	if !bm.damagedCopyPattern().MatchString(name) {
		return nil, ErrDamagedCopyNotFound
	}
	p := filepath.Join(filepath.Dir(bm.dbPath), name)
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, ErrDamagedCopyNotFound
	}
	files := []string{p}
	if wi, err := os.Lstat(p + "-wal"); err == nil && wi.Mode().IsRegular() {
		files = append(files, p+"-wal")
	}
	return files, nil
}

// DeleteDamagedCopy deletes the damaged copy name (and its WAL).
func (bm *BackupManager) DeleteDamagedCopy(name string) error {
	files, err := bm.DamagedCopyFiles(name)
	if err != nil {
		return err
	}
	for i := len(files) - 1; i >= 0; i-- { // the WAL first, so a failure never leaves a WAL without its copy
		if err := os.Remove(files[i]); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("failed to delete the damaged copy: %w", err)
		}
	}
	slog.Info("deleted a damaged copy", "component", "backup", "name", name)
	return nil
}

// ScrubbedDamagedCopy makes a temporary copy of the damaged copy name (with
// its WAL) and gives it the scrub every backup gets (no sign-ins, no secret
// keys, no unchecked file names). It returns the scrubbed file and what
// removes it. An error means the damage stopped the scrub (or a copy failed):
// the caller may then offer the raw file only after a plain warning.
func (bm *BackupManager) ScrubbedDamagedCopy(name string) (string, func(), error) {
	files, err := bm.DamagedCopyFiles(name)
	if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(bm.backupDir, 0o700); err != nil {
		return "", nil, err
	}
	// Its own temporary file each time (re-review R4): two downloads at once never share one.
	tf, err := os.CreateTemp(bm.backupDir, scrubTempPrefix+"damaged-*.tmp")
	if err != nil {
		return "", nil, err
	}
	tmp := tf.Name()
	tf.Close() // #nosec G104 -- an empty temp file, overwritten below
	drop := func() {
		for _, f := range []string{tmp, tmp + "-wal", tmp + "-shm", tmp + "-journal"} {
			if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
				slog.Error("could not remove a damaged copy's scrubbed temporary file; it is removed at the next start", "component", "backup", "file", f, "error", err)
			}
		}
	}
	for i, f := range files {
		dst := tmp
		if i > 0 {
			dst = tmp + "-wal"
		}
		if err := copyFile(f, dst); err != nil {
			drop()
			return "", nil, err
		}
	}
	if err := scrubSignIns(tmp); err != nil {
		drop()
		return "", nil, err
	}
	for _, f := range []string{tmp + "-wal", tmp + "-shm"} {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			drop()
			return "", nil, err
		}
	}
	return tmp, drop, nil
}

// RenewSecretsAndSignOut deletes the live server keys (the CSRF key and the
// helper-update key, made afresh on first use) and every sign-in, in one
// transaction: after a factory reset over a damaged database, the copy kept
// aside then holds only keys and sign-ins that no longer work (review M2).
// The caller drops any key it has loaded.
func RenewSecretsAndSignOut(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("failed to replace the server keys: %w", err)
	}
	defer tx.Rollback() // #nosec G104 -- no-op after Commit; on an error path the primary error is returned
	for _, table := range signInTables {
		if _, err := tx.Exec("DELETE FROM " + table); err != nil { // #nosec G202 -- table is one of the fixed names in signInTables
			return fmt.Errorf("failed to replace the server keys: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to replace the server keys: %w", err)
	}
	slog.Warn("replaced the server keys and ended every sign-in, so the damaged copy kept aside holds only ones that no longer work", "component", "auth")
	return nil
}
