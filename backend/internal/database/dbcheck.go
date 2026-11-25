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
)

// The database check (Task 169). HOPS checks its own live database in three
// ways, always through CheckDatabase:
//
//  1. the file itself: SQLite's quick_check (or the full integrity_check for
//     Check database on Settings › Backups), plus the tables every HOPS
//     database has (the same check as a backup about to be restored:
//     ValidateHOPSDatabase);
//  2. the links between records: foreign_key_check;
//  3. HOPS's own data: the saved dashboards re-run through the checks a save
//     uses, and what a save can't see across the whole document (the api
//     package installs that part: SetDataChecker).
//
// It runs at every start, before every backup, and from Check database. It
// only reads and never fixes anything. A check that couldn't run (the
// database was busy, it took too long, a read failed) says so: it is never
// "no problems". Physical damage stops new backups and the deleting of old
// ones, so good backups are never rotated away for damaged ones.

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
	// Detail is SQLite's own report (damage only), for a "Details" fold.
	Detail string `json:"detail,omitempty"`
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
	// Physical is "sound", "damaged" or "unchecked".
	Physical string `json:"physical"`
	// DamagedReason is the damage in plain words, for the notice.
	DamagedReason string `json:"damagedReason,omitempty"`
	// Count is every problem found; Findings the first maxKeptFindings.
	Count    int            `json:"count"`
	Findings []CheckFinding `json:"findings"`
	// Unchecked names each part that couldn't run, with why, in plain words.
	Unchecked []string `json:"unchecked,omitempty"`
	// DataChecked: HOPS's own data was checked (it isn't before the data
	// checker is installed, e.g. the backup taken before a start-up conversion).
	DataChecked bool `json:"dataChecked"`
}

// Sound reports whether the file was checked and found sound.
func (r CheckResult) Sound() bool { return r.Physical == "sound" }

// DataChecker checks HOPS's own data through q, calling emit for each
// problem. An error means it couldn't finish (never "no problems").
type DataChecker func(ctx context.Context, q CheckQuerier, emit func(CheckFinding)) error

// CheckQuerier is what the check reads through (*sql.DB).
type CheckQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// checkState is the manager's record of checks (guarded by bm.mu).
type checkState struct {
	data DataChecker
	// The start check or Check database, while one runs (one at a time).
	running        bool
	runningSince   time.Time
	runningTrigger string
	runningFull    bool
	done           chan struct{}
	cancel         context.CancelFunc
	wg             sync.WaitGroup
	last           *CheckResult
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
	Running        bool         `json:"running"`
	RunningSince   string       `json:"runningSince,omitempty"`
	RunningTrigger string       `json:"runningTrigger,omitempty"`
	RunningFull    bool         `json:"runningFull,omitempty"`
	Last           *CheckResult `json:"last"`
	// LastFullAt is when the full check (Check database) last ran, UTC (none: "").
	LastFullAt string `json:"lastFullAt,omitempty"`
}

// CheckStatus returns the last check and the one running now, if any.
func (bm *BackupManager) CheckStatus() CheckStatus {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	s := CheckStatus{Running: bm.chk.running, Last: bm.chk.last}
	if !bm.chk.lastFullAt.IsZero() {
		s.LastFullAt = bm.chk.lastFullAt.UTC().Format(time.RFC3339)
	}
	if bm.chk.running {
		s.RunningSince = bm.chk.runningSince.UTC().Format(time.RFC3339)
		s.RunningTrigger = bm.chk.runningTrigger
		s.RunningFull = bm.chk.runningFull
	}
	return s
}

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
	bm.chk.done, bm.chk.cancel = done, cancel
	bm.chk.wg.Add(1)
	bm.mu.Unlock()
	go func() {
		defer bm.chk.wg.Done()
		defer close(done)
		defer cancel()
		res := bm.CheckDatabase(ctx, db, full, trigger)
		bm.mu.Lock()
		bm.chk.running, bm.chk.done, bm.chk.cancel = false, nil, nil
		bm.mu.Unlock()
		bm.RecordCheck(res)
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

// damaged records the file as damaged, in plain words, with SQLite's report.
func (c *checkRun) damaged(reason, detail string) {
	if c.res.Physical == "damaged" {
		return // said once: the first part that found it
	}
	c.res.Physical = "damaged"
	if c.res.DamagedReason == "" {
		c.res.DamagedReason = reason
	}
	c.emit(CheckFinding{Kind: FindingDamaged, Text: capitalizeFirst(reason) + ".", Detail: detail})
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
		c.res.Unchecked = append(c.res.Unchecked, fmt.Sprintf("%s: it didn't finish within %s (HOPS's database may be busy, or very large)", part, durationWords(c.timeout)))
	default:
		if errors.Is(err, context.Canceled) {
			err = errCheckStopped
		}
		c.res.Unchecked = append(c.res.Unchecked, part+": "+checkErrWords(err))
	}
	slog.Warn("database check: a part couldn't run", "component", "backup", "part", part, "error", err)
}

// checkErrWords is a plain reason for a failure that is neither busy nor damage.
func checkErrWords(err error) string {
	if errors.Is(err, errCheckStopped) {
		return "HOPS was stopping"
	}
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "unable to open database file") || strings.Contains(s, "no such file"):
		return "HOPS couldn't open its database file (details in Settings › Logs)"
	case strings.Contains(s, "permission denied"):
		return "HOPS isn't allowed to read its database file"
	}
	return "a read failed (details in Settings › Logs)"
}

// Check parts, as the page names them.
const (
	partFile  = "the database file"
	partLinks = "the links between records"
	partData  = "HOPS's own data"
)

// CheckDatabase runs the three checks on db (the live database) and returns
// the result; RecordCheck keeps it. It reads only. With a file behind db, it
// reads through a connection of its own (read-only), so a long check never
// holds the one connection HOPS serves pages with; an in-memory database is
// read through db itself.
func (bm *BackupManager) CheckDatabase(parent context.Context, db *sql.DB, full bool, trigger string) (res CheckResult) {
	start := time.Now()
	res = CheckResult{Full: full, Trigger: trigger, StartedAt: start.UTC(), Physical: "unchecked", Findings: []CheckFinding{}}
	timeout := QuickCheckTimeout
	switch {
	case full:
		timeout = FullCheckTimeout
	case trigger == CheckBeforeBackup:
		timeout = BackupCheckTimeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	c := &checkRun{ctx: ctx, timeout: timeout, res: &res}
	defer func() {
		res.CheckedAt = time.Now().UTC()
		res.TookMs = time.Since(start).Milliseconds()
		res.Outcome = outcomeOf(c)
		slog.Info("database check", "component", "backup", "trigger", trigger, "full", full, "outcome", res.Outcome,
			"problems", res.Count, "took_ms", res.TookMs)
	}()

	q, closeQ, err := bm.checkConn(ctx, db)
	if err != nil {
		c.couldnt(partFile, err)
		c.res.Unchecked = append(c.res.Unchecked, partLinks+": not checked", partData+": not checked")
		return res
	}
	defer closeQ()

	// 1. The file itself.
	var detail []string
	sound, err := physicalCheck(ctx, q, full, func(row string) {
		if len(detail) < maxDetailRows {
			detail = append(detail, row)
		}
	})
	switch {
	case err != nil:
		c.couldnt(partFile, err)
	case !sound:
		c.damaged("part of the database file can't be read correctly", strings.Join(detail, "\n"))
	default:
		if missing, err := missingTables(ctx, q); err != nil {
			c.couldnt(partFile, err)
		} else if len(missing) > 0 {
			c.damaged("part of what HOPS keeps in its database is missing", "missing tables: "+strings.Join(missing, ", "))
		} else {
			res.Physical = "sound"
		}
	}
	// A damaged file: the rest still runs for Check database (the whole
	// list), not before a backup (which is refused anyway).
	if res.Physical == "damaged" && !full {
		c.res.Unchecked = append(c.res.Unchecked, partLinks+": not checked (the file is damaged)", partData+": not checked (the file is damaged)")
		return res
	}

	// 2. The links between records.
	if err := foreignKeyCheck(ctx, q, c.emit); err != nil {
		c.couldnt(partLinks, err)
	}

	// 3. HOPS's own data.
	bm.mu.Lock()
	data := bm.chk.data
	bm.mu.Unlock()
	if data != nil {
		res.DataChecked = true
		if err := data(ctx, q, c.emit); err != nil {
			res.DataChecked = false
			c.couldnt(partData, err)
		}
	}
	return res
}

func outcomeOf(c *checkRun) string {
	switch {
	case c.res.Physical == "damaged":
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
	"icons\x00icon_categories":    {"1 icon in Settings › Icons is in a category that no longer exists", "%d icons in Settings › Icons are in a category that no longer exists"},
	"sessions\x00users":           {"1 sign-in belongs to a user that no longer exists", "%d sign-ins belong to a user that no longer exists"},
	"helper_move_keys\x00helpers": {"1 saved key belongs to a HOPS helper that no longer exists (Settings › HOPS helpers)", "%d saved keys belong to a HOPS helper that no longer exists (Settings › HOPS helpers)"},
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
		emit(CheckFinding{Kind: FindingLink, Text: linkText(p.table, p.parent, counts[p])})
	}
	return nil
}

// linkText says n records of table point at missing records of parent.
func linkText(table, parent string, n int) string {
	w, ok := linkWords[table+"\x00"+parent]
	if !ok && parent == "scans" && scanTables[table] {
		w, ok = [2]string{"1 saved Discovery result belongs to a scan that no longer exists (Settings › Discovery)",
			"%d saved Discovery results belong to a scan that no longer exists (Settings › Discovery)"}, true
	}
	if ok {
		if n == 1 {
			return w[0] + ". Nothing was changed."
		}
		return fmt.Sprintf(w[1], n) + ". Nothing was changed."
	}
	if n == 1 {
		return fmt.Sprintf("1 record in HOPS's %q list is linked to a record in its %q list that isn't there. Nothing was changed.", table, parent)
	}
	return fmt.Sprintf("%d records in HOPS's %q list are linked to a record in its %q list that isn't there. Nothing was changed.", n, table, parent)
}

func capitalizeFirst(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return string(s[0]-32) + s[1:]
}

// durationWords is d in plain words ("30 seconds", "2 minutes").
func durationWords(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		if d == time.Minute {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", int(d/time.Minute))
	}
	s := int(d.Round(time.Second) / time.Second)
	if s == 1 {
		return "1 second"
	}
	return fmt.Sprintf("%d seconds", s)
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
	r := res
	bm.chk.last = &r
	at := res.CheckedAt
	if at.IsZero() {
		at = time.Now().UTC()
	}
	saveDamage := false
	if res.Full && res.Physical != "unchecked" {
		bm.chk.lastFullAt = at.UTC()
		saveDamage = true
	}
	switch res.Physical {
	case "damaged":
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
	case "sound":
		if bm.dbDamaged != nil && !(bm.chk.damagedByFull && !res.Full) {
			bm.dbDamaged = nil
			bm.chk.damagedByFull = false
			saveDamage = true
		}
	}
	// Links and data: only when both parts ran (a part that couldn't run
	// leaves what an earlier check found).
	ranAll := len(res.Unchecked) == 0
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
			Reason: fmt.Sprintf("%d %s", others, map[bool]string{true: "problem", false: "problems"}[others == 1])}
	case ranAll:
		bm.dbProblems = nil
	}
	if len(res.Unchecked) > 0 {
		bm.dbUnchecked = &BackupProblem{Kind: ProblemDatabaseUnchecked, Trigger: res.Trigger, At: at, Reason: strings.Join(res.Unchecked, "; ")}
	} else {
		bm.dbUnchecked = nil
	}
	if saveDamage {
		bm.saveNoticesLocked()
	}
}

// DatabaseDamaged reports whether the file is known to be damaged.
func (bm *BackupManager) DatabaseDamaged() bool {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	return bm.dbDamaged != nil
}

// DamagedSince is when the damage on record was first found (zero if none).
func (bm *BackupManager) DamagedSince() time.Time {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	if bm.dbDamaged == nil {
		return time.Time{}
	}
	return bm.dbDamaged.At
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
	gateBackup   gate = iota // sound: back up, then clean up as usual
	gateKeepOld              // the check couldn't run in full: back up, delete nothing older
	gateRefuse               // damaged: no backup, nothing older deleted
	gateSetAside             // damaged, before a restore or a factory reset: keep a raw copy aside
)

// backupGate runs the check before a backup and says what to do. A damaged
// file is never backed up and nothing older is deleted (*DamagedError). The
// safety copy before a restore or a factory reset is the exception: refusing
// it would stop the very restore that mends the damage, and a backup of a
// damaged file may not even be possible (VACUUM INTO reads every page), so
// the file is kept aside as it is instead (setAsideDamaged), outside the
// backups. A check that couldn't run in full still backs up, but deletes
// nothing older.
func (bm *BackupManager) backupGate(db *sql.DB, reason string) (gate, error) {
	res := bm.CheckDatabase(context.Background(), db, false, CheckBeforeBackup)
	bm.RecordCheck(res)
	bm.mu.Lock()
	damaged := bm.dbDamaged
	bm.mu.Unlock()
	if damaged != nil {
		if reason == "pre-restore" || reason == "pre-factory-reset" {
			slog.Warn("database check: the file is damaged; it is kept aside as it is instead of a safety backup, and no older backup is deleted", "component", "backup", "trigger", reason)
			return gateSetAside, nil
		}
		slog.Error("database check: the file is damaged; no backup made, no older backup deleted", "component", "backup", "trigger", reason, "reason", damaged.Reason)
		return gateRefuse, &DamagedError{Reason: damaged.Reason, Since: damaged.At}
	}
	if !res.Sound() || len(res.Unchecked) > 0 {
		slog.Warn("database check couldn't run in full before a backup; the backup is made, and no older backup is deleted this time", "component", "backup", "trigger", reason)
		return gateKeepOld, nil
	}
	return gateBackup, nil
}

// DamagedCopyPrefix names the copy of a damaged database kept aside before a
// restore or a factory reset: hops.db.damaged-<time> in the data folder.
const DamagedCopyPrefix = ".damaged-"

// setAsideDamaged copies the damaged database file (and its WAL) as it is to
// hops.db.damaged-<time> in the data folder, so the data being replaced is
// never lost, and says so in a notice kept until dismissed. It is not a
// backup: it isn't listed, downloaded or deleted by HOPS.
func (bm *BackupManager) setAsideDamaged(reason string) (string, error) {
	base := bm.dbPath + DamagedCopyPrefix + time.Now().UTC().Format("2006-01-02_15-04-05")
	dst := base
	for n := 2; ; n++ {
		if _, err := os.Lstat(dst); os.IsNotExist(err) {
			break
		}
		dst = fmt.Sprintf("%s-%d", base, n)
	}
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
	what := "the restore"
	if reason == "pre-factory-reset" {
		what = "the factory reset"
	}
	bm.mu.Lock()
	defer bm.mu.Unlock()
	text := fmt.Sprintf("Before %s, HOPS kept a copy of its damaged database as %s in its data folder, in place of a safety backup, which can't be made "+
		"of a damaged database. It is listed in Settings › Backups as \"Damaged copy kept from\" the time it was made, with Download and Delete. "+
		"HOPS never deletes it by itself: delete it there once you no longer need it",
		what, filepath.Base(dst))
	if bm.recovered != nil {
		text = bm.recovered.Reason + ". " + text
	}
	bm.recovered = &BackupProblem{Kind: ProblemRestoreRecovered, At: time.Now().UTC(), Reason: text}
	bm.saveNoticesLocked()
	return dst, nil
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
	return regexp.MustCompile(`^` + regexp.QuoteMeta(filepath.Base(bm.dbPath)+DamagedCopyPrefix) + `\d{4}-\d{2}-\d{2}_\d{2}-\d{2}-\d{2}(-\d+)?$`)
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
