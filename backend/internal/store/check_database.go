package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"modernc.org/sqlite"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// Check database on the new tables (design §4.7; phase 3.6d): what the database can't know by itself, in the parts
// Settings › Database shows, each with its own state and counts (the answer keeps the page's shape:
// dbcheck.CheckResult, one set of wire types and generated lists):
//
//  1. the file: SQLite's quick_check, or integrity_check for the full check, and its size;
//  2. the tables: every table of this HOPS's schema is there;
//  3. the links between records: foreign_key_check;
//  4. your saved data: every dashboard read whole and run through the checks a save of it unchanged uses (a
//     dashboard stored incomplete is a finding, never "couldn't check"), tiles and folders on no dashboard (a folder
//     inside itself), link tiles with no address, and the pictures (missing files, a built-in this HOPS doesn't
//     have, files nothing uses; a changed file on the full check), with the counts of what was walked;
//  5. (Check database only) every backup's file, unpacked and checked; damage is marked on its row.
//
// It only reads your data (a backup's damage mark aside). "Couldn't check" (busy, out of time, a read failed) is never
// "no problems": each part that couldn't run says why. Every finding says what is wrong, where, and what to do.

// The check's own words for the parts in a "couldn't check" list (the page's Unchecked).
const (
	checkPartFile  = "the database file"
	checkPartLinks = "the links between records"
	checkPartData  = "your saved data"
)

// checkNotTried is a part's reason when an earlier part's failure stopped it.
const checkNotTried = "not tried, because the database file couldn't be checked"

// maxNotHOPSNames is how many of the files in the pictures folder HOPS didn't make, and of the detectors of built-ins
// HOPS doesn't have, are named (the rest counted).
const maxNotHOPSNames = 10

// maxCheckFindings bounds the findings a result keeps (the rest are counted): a big list is never held in memory.
const maxCheckFindings = 200

// DatabaseCheck is one run of the check on the live database.
type DatabaseCheck struct {
	DB       *sql.DB   // the live database (its file is read through a read-only connection of the check's own)
	Pictures *Pictures // the pictures folder
	// Backups: the backups part runs (Check database); nil leaves it out.
	Backups *BackupService
	// BackupFolder: where backup files HOPS has no details of are looked for, in every check (leftoverPicturesText);
	// nil: Backups' folder, or not looked for.
	BackupFolder *BackupService
	Full         bool   // integrity_check rather than quick_check
	Trigger      string // one of dbcheck.CheckTriggers
	// NotUpgraded: HOPS's data isn't in this version's form (the upgrade at start failed), so nothing is checked and
	// every part says why.
	NotUpgraded bool
	// OnPart is told each part as it starts: its number, of how many, and its name (nil: not told).
	OnPart func(n, of int, name string)
}

// dataNotUpgraded is each part's reason while the upgrade at start has failed.
const dataNotUpgraded = "HOPS couldn't bring your data to this version's form when it started, so it wasn't checked"

// checkRun collects one run's result, streaming: only the first maxCheckFindings are kept.
type checkRun struct {
	ctx     context.Context
	parent  context.Context // the backups part's (it has no time limit of its own, as Check database's always had)
	timeout time.Duration
	res     *dbcheck.CheckResult
	busy    bool
}

func (c *checkRun) emit(f dbcheck.CheckFinding) {
	c.res.Count++
	if len(c.res.Findings) < maxCheckFindings {
		c.res.Findings = append(c.res.Findings, f)
	}
}

func (c *checkRun) emitFor(p *dbcheck.CheckPart) func(dbcheck.CheckFinding) {
	return func(f dbcheck.CheckFinding) {
		p.Problems++
		if p.State == dbcheck.PartOK {
			p.State = dbcheck.PartProblems
		}
		c.emit(f)
	}
}

// damaged records the file as damaged, once; SQLite's own report goes to HOPS's log (no Details on screen: owner,
// 2026-12-08).
func (c *checkRun) damaged(reason, detail string) {
	if c.res.Physical == dbcheck.PhysicalDamaged {
		return
	}
	c.res.Physical = dbcheck.PhysicalDamaged
	c.res.DamagedReason = reason
	slog.Error("database check: what SQLite reports about the damage", "component", "backup", "reason", reason, "detail", detail)
	c.emit(dbcheck.CheckFinding{Kind: dbcheck.FindingDamaged, Text: sentenceOf(reason)})
}

// checkFailure is what an error from reading the database means for the check.
type checkFailure int

const (
	checkFailOther checkFailure = iota
	checkFailBusy
	checkFailTimeout
	checkFailDamaged
)

// classifyCheckErr: busy (or out of time) is "couldn't check", never "damaged"; SQLite's own "corrupt" or "not a
// database" is damage.
func classifyCheckErr(ctx context.Context, err error) checkFailure {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return checkFailTimeout
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		switch se.Code() & 0xff {
		case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED
			return checkFailBusy
		}
	}
	if dbcheck.MeansDamage(err) {
		return checkFailDamaged
	}
	s := strings.ToLower(err.Error())
	if strings.Contains(s, "database is locked") || strings.Contains(s, "sqlite_busy") {
		return checkFailBusy
	}
	return checkFailOther
}

// couldnt is why a part couldn't run, for a failure that isn't damage: as a kind (CheckWhy…, the report's typed fact)
// and in plain words (the page's and the notices' list).
func (c *checkRun) couldnt(err error) (why, words string) {
	switch classifyCheckErr(c.ctx, err) {
	case checkFailBusy:
		c.busy = true
		return CheckWhyBusy, "HOPS's database was busy"
	case checkFailTimeout:
		c.busy = true
		return CheckWhyTimeout, "it didn't finish within " + hopstime.DurationWords(c.timeout) + " (HOPS's database may be busy, or very large)"
	}
	var f *Failure
	var pathErr *fs.PathError
	switch {
	case errors.Is(err, context.Canceled):
		return CheckWhyStopping, "HOPS was stopping"
	case errors.As(err, &f) && f.What == picturesCheckFailed && errors.As(err, &pathErr):
		// The pictures check couldn't look at a picture's file or the folder: nothing in the database failed (review
		// 3.6d-fixes E1).
		return CheckWhyPictureFiles, "HOPS couldn't read the files in its pictures folder (" + plainerr.LogsHaveReason + ")"
	case errors.As(err, &f) && f.Err == nil:
		return CheckWhyReadFailed, strings.TrimSuffix(f.What, ".")
	}
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "unable to open database file") || strings.Contains(s, "no such file"):
		return CheckWhyNotOpened, "HOPS couldn't open its database file (" + plainerr.LogsHaveReason + ")"
	case strings.Contains(s, "permission denied"):
		return CheckWhyNotAllowed, "HOPS isn't allowed to read its database file"
	}
	return CheckWhyReadFailed, "a read failed (" + plainerr.LogsHaveReason + ")"
}

// partFailed records that part p couldn't run (words: its name in the Unchecked list), or, when SQLite calls the
// error damage, that it found the file damaged (it stopped the part's read).
func (c *checkRun) partFailed(p *dbcheck.CheckPart, words string, err error) {
	detail := err.Error()
	var f *Failure
	if errors.As(err, &f) { // its Error is its plain words: the technical side is its Detail (review 3.6d-fixes E1)
		detail = f.Detail()
	}
	slog.Warn("database check: a part couldn't run", "component", "backup", "part", words, "error", detail)
	if classifyCheckErr(c.ctx, err) == checkFailDamaged {
		was := c.res.Physical == dbcheck.PhysicalDamaged
		c.damaged("part of the database file can't be read", err.Error())
		p.State, p.Damaged, p.Stopped = dbcheck.PartProblems, true, true
		if !was {
			p.Problems++
		}
		return
	}
	kind, why := c.couldnt(err)
	c.res.Unchecked = append(c.res.Unchecked, words+": "+why)
	c.res.UncheckedFacts = append(c.res.UncheckedFacts, dbcheck.UncheckedFact{Part: p.Part, Why: kind, Detail: detail})
	p.State, p.Reason = dbcheck.PartCouldnt, why
}

func checkOutcome(c *checkRun) string {
	switch {
	case c.res.Physical == dbcheck.PhysicalDamaged:
		return dbcheck.CheckDamaged
	case len(c.res.Unchecked) > 0 && c.busy:
		return dbcheck.CheckBusy
	case len(c.res.Unchecked) > 0:
		return dbcheck.CheckFailed
	case c.res.Count > 0:
		return dbcheck.CheckProblems
	}
	return dbcheck.CheckOK
}

// Run runs the check and returns its result. It never returns "no problems" for a part it couldn't run.
func (dc DatabaseCheck) Run(parent context.Context) (res dbcheck.CheckResult) {
	start := time.Now()
	res = dbcheck.CheckResult{Full: dc.Full, Trigger: dc.Trigger, StartedAt: start.UTC(), Physical: dbcheck.PhysicalUnchecked,
		Findings: []dbcheck.CheckFinding{}}
	timeout := dbcheck.QuickCheckTimeout
	if dc.Full {
		timeout = dbcheck.FullCheckTimeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	c := &checkRun{ctx: ctx, parent: parent, timeout: timeout, res: &res}
	of := len(dbcheck.CheckParts)
	if dc.Backups != nil {
		of++ // the backups
	}
	file := &dbcheck.CheckPart{Part: dbcheck.PartFile, State: dbcheck.PartOK}
	tables := &dbcheck.CheckPart{Part: dbcheck.PartTables, State: dbcheck.PartOK}
	links := &dbcheck.CheckPart{Part: dbcheck.PartLinks, State: dbcheck.PartOK}
	data := &dbcheck.CheckPart{Part: dbcheck.PartData, State: dbcheck.PartOK}
	var extra []dbcheck.CheckPart
	begin := func(n int, name string) {
		if dc.OnPart != nil {
			dc.OnPart(n, of, name)
		}
	}
	defer func() {
		res.Parts = append([]dbcheck.CheckPart{*file, *tables, *links, *data}, extra...)
		res.CheckedAt = time.Now().UTC()
		res.TookMs = time.Since(start).Milliseconds()
		res.Outcome = checkOutcome(c)
		slog.Info("database check", "component", "backup", "trigger", dc.Trigger, "full", dc.Full, "outcome", res.Outcome,
			"problems", res.Count, "took_ms", res.TookMs)
	}()
	notRun := func(why string, parts ...*dbcheck.CheckPart) {
		for _, p := range parts {
			p.State, p.Reason = dbcheck.PartCouldnt, why
		}
	}
	if dc.NotUpgraded {
		res.Unchecked = append(res.Unchecked, checkPartFile+": "+dataNotUpgraded)
		res.UncheckedFacts = append(res.UncheckedFacts, dbcheck.UncheckedFact{Part: dbcheck.PartFile, Why: CheckWhyNotUpgraded})
		notRun(dataNotUpgraded, file, tables, links, data)
		if dc.Backups != nil {
			extra = []dbcheck.CheckPart{{Part: dbcheck.PartBackups, State: dbcheck.PartCouldnt, Reason: dataNotUpgraded}}
		}
		return res
	}

	begin(1, dbcheck.PartFile)
	q, closeQ, err := readOnlyConn(ctx, dc.DB)
	if err != nil {
		c.partFailed(file, checkPartFile, err)
		if res.Physical == dbcheck.PhysicalDamaged {
			for _, p := range []*dbcheck.CheckPart{tables, links, data} {
				p.State = dbcheck.PartSkipped
			}
		} else {
			notRun(checkNotTried, tables, links, data)
			res.Unchecked = append(res.Unchecked, checkPartLinks+": not checked", checkPartData+": not checked")
			res.UncheckedFacts = append(res.UncheckedFacts, dbcheck.UncheckedFact{Part: dbcheck.PartLinks, Why: CheckWhyNotTried},
				dbcheck.UncheckedFact{Part: dbcheck.PartData, Why: CheckWhyNotTried})
		}
		extra = dc.extraParts(c)
		return res
	}
	defer closeQ()

	// 1. The file itself, and its size (the header's page count: no extra pass).
	file.SizeBytes = databaseSize(ctx, q)
	sound, detail, err := physicalCheck(ctx, q, dc.Full)
	switch {
	case err != nil:
		c.partFailed(file, checkPartFile, err)
		if res.Physical == dbcheck.PhysicalDamaged {
			tables.State = dbcheck.PartSkipped
		} else {
			notRun(checkNotTried, tables)
		}
	case !sound:
		c.damaged("part of the database file can't be read correctly", strings.Join(detail, "\n"))
		file.State, file.Damaged, file.Problems = dbcheck.PartProblems, true, 1
		tables.State = dbcheck.PartSkipped
	default:
		// 2. The tables.
		begin(2, dbcheck.PartTables)
		dc.checkTables(ctx, c, q, tables)
	}
	// A damaged file: the rest still runs for the full check (the whole list), not for a quick one.
	if res.Physical == dbcheck.PhysicalDamaged && !dc.Full {
		res.Skipped = append(res.Skipped, checkPartLinks, checkPartData)
		links.State, data.State = dbcheck.PartSkipped, dbcheck.PartSkipped
		extra = dc.extraParts(c)
		return res
	}

	// 3. The links between records.
	begin(3, dbcheck.PartLinks)
	links.LinkKinds = linkKinds(ctx, q)
	if err := foreignKeyCheck(ctx, q, c.emitFor(links)); err != nil {
		c.partFailed(links, checkPartLinks, err)
	}

	// 4. Your saved data.
	begin(4, dbcheck.PartData)
	res.DataChecked = true
	counts := &dbcheck.DataCounts{}
	err = dc.checkData(ctx, q, c.emitFor(data), counts)
	if counts.Read {
		data.Counts = counts
	}
	if err != nil {
		res.DataChecked = false
		c.partFailed(data, checkPartData, err)
	}
	extra = dc.extraParts(c)
	return res
}

// extraParts is Check database's one more part (none for the start check): the backups. (There is no part looking
// for a picture at another site's address: an icon or a background is a built-in's key or a picture file of HOPS's
// own, and no table has a column for an address.)
func (dc DatabaseCheck) extraParts(c *checkRun) []dbcheck.CheckPart {
	if dc.Backups == nil {
		return nil
	}
	if dc.OnPart != nil {
		dc.OnPart(len(dbcheck.CheckParts)+1, len(dbcheck.CheckParts)+1, dbcheck.PartBackups)
	}
	return []dbcheck.CheckPart{dc.Backups.checkBackupFiles(c.parent)}
}

// readOnlyConn is what the check reads through: a read-only connection of its own to db's file (a long check never
// holds the connection HOPS serves pages with), or db itself for a database in memory.
func readOnlyConn(ctx context.Context, db *sql.DB) (*sql.DB, func(), error) {
	file, err := mainFileOf(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	if file == "" {
		return db, func() {}, nil
	}
	uri, err := sqlitefile.URI(file, "mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, nil, err
	}
	ro, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, nil, err
	}
	ro.SetMaxOpenConns(1)
	if err := ro.PingContext(ctx); err != nil {
		_ = ro.Close() // only read
		return nil, nil, err
	}
	return ro, func() { _ = ro.Close() }, nil // only read
}

// mainFileOf is the file of db's main database ("" in memory).
func mainFileOf(ctx context.Context, db *sql.DB) (string, error) {
	file := ""
	err := eachRow(ctx, db, `PRAGMA database_list`, func(s scanner) error {
		var seq int
		var name, f string
		if err := s.Scan(&seq, &name, &f); err != nil {
			return err
		}
		if name == "main" && f != "" {
			file = filepath.Clean(f)
		}
		return nil
	})
	return file, err
}

// databaseSize is the database's size in bytes, from its header (nil: it couldn't be read; logged, and the page
// says "size unknown").
func databaseSize(ctx context.Context, q querier) *int64 {
	var size int64
	if err := q.QueryRowContext(ctx, `SELECT page_count * page_size FROM pragma_page_count(), pragma_page_size()`).Scan(&size); err != nil {
		slog.Warn("database check: couldn't read the database's size", "component", "backup", "error", err)
		return nil
	}
	return &size
}

// physicalCheck runs quick_check (full: integrity_check). sound only when SQLite answered "ok"; detail is its first
// faults (for the log).
func physicalCheck(ctx context.Context, q querier, full bool) (sound bool, detail []string, err error) {
	pragma := `PRAGMA quick_check(100)`
	if full {
		pragma = `PRAGMA integrity_check(100)`
	}
	sawOK := false
	err = eachRow(ctx, q, pragma, func(s scanner) error {
		var line string
		if err := s.Scan(&line); err != nil {
			return err
		}
		if line == "ok" {
			sawOK = true
		} else if len(detail) < 20 {
			detail = append(detail, line)
		}
		return nil
	})
	if err != nil {
		return false, nil, err
	}
	return sawOK && len(detail) == 0, detail, nil
}

// checkTables: every table of this HOPS's schema is there; one missing is damage.
func (dc DatabaseCheck) checkTables(ctx context.Context, c *checkRun, q *sql.DB, p *dbcheck.CheckPart) {
	schema, err := Schema()
	if err != nil {
		c.partFailed(p, checkPartFile, err)
		return
	}
	have := map[string]bool{}
	inFile := 0
	if err := eachRow(ctx, q, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`,
		func(s scanner) error {
			var n string
			if err := s.Scan(&n); err != nil {
				return err
			}
			have[n] = true
			inFile++
			return nil
		}); err != nil {
		c.partFailed(p, checkPartFile, err)
		return
	}
	required := len(schema)
	var missing []string
	for _, t := range schema {
		if !have[t.Name] {
			missing = append(missing, t.Name)
		}
	}
	found := required - len(missing)
	p.Required, p.RequiredFound, p.InFile = &required, &found, &inFile
	if len(missing) > 0 {
		c.damaged("part of what HOPS keeps in its database is missing", "missing tables: "+strings.Join(missing, ", "))
		p.State, p.Damaged, p.Problems = dbcheck.PartProblems, true, len(missing)
		return
	}
	c.res.Physical = dbcheck.PhysicalSound
}

// linkKinds is how many kinds of link foreign_key_check checks (nil: not counted; logged).
func linkKinds(ctx context.Context, q querier) *int {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT DISTINCT m.name, f."table" FROM sqlite_master m,
  pragma_foreign_key_list(m.name) f WHERE m.type = 'table')`).Scan(&n); err != nil {
		slog.Warn("database check: couldn't count the kinds of link", "component", "backup", "error", err)
		return nil
	}
	return &n
}

// foreignKeyCheck streams foreign_key_check and emits one finding per pair of lists with broken links. The database
// refuses a broken link itself, so one is only there if HOPS's database was changed outside HOPS.
func foreignKeyCheck(ctx context.Context, q querier, emit func(dbcheck.CheckFinding)) error {
	type pair struct{ table, parent string }
	counts := map[pair]int{}
	var order []pair
	err := eachRow(ctx, q, `PRAGMA foreign_key_check`, func(s scanner) error {
		var table, parent string
		var rowid sql.NullInt64
		var fkid int
		if err := s.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return err
		}
		p := pair{table, parent}
		if counts[p] == 0 {
			order = append(order, p)
		}
		counts[p]++
		return nil
	})
	if err != nil {
		return err
	}
	for _, p := range order {
		// HOPS's own names of the two lists go to its log only (no Details on screen: owner, 2026-12-08).
		slog.Warn("database check: records linked to ones that aren't there", "component", "backup",
			"lists", fmt.Sprintf("%q linked to %q", p.table, p.parent), "count", counts[p])
		emit(dbcheck.CheckFinding{Kind: dbcheck.FindingLink, Text: brokenLinkText(counts[p])})
	}
	return nil
}

// brokenLinkText says n records point at ones that aren't there, what that does to the reader's things, and what to
// do (review 3.6c list r6, R6-5's words, kept).
func brokenLinkText(n int) string {
	const next = " HOPS changed nothing. If something you made is missing or wrong, restore a backup made before this " +
		"check: on Settings › Backups, click " + dbcheck.RestoreButton + " on its row. Otherwise there is nothing to do."
	if n == 1 {
		return "1 record HOPS keeps is linked to one that isn't there, so it may be missing from what HOPS shows." + next
	}
	return counted.Text(n) + " records HOPS keeps are linked to ones that aren't there, so they may be missing from " +
		"what HOPS shows." + next
}

// leftoverPicturesText is what Check database says of n picture files of HOPS's own that nothing in HOPS uses: where to
// delete them, or, while backup files HOPS has no details of may need them, that they can't be yet
// (leftoverPicturesWaitWords, which Settings › Backups shows).
func (dc DatabaseCheck) leftoverPicturesText(ctx context.Context, n int) string {
	room := plural(n, "It takes", "They take") + " room but change" + plural(n, "s", "") + " nothing. "
	in := dc.BackupFolder
	if in == nil {
		in = dc.Backups
	}
	if in != nil {
		cmp, err := CompareBackupFiles(ctx, in.db, in.Dir())
		if err != nil {
			// The backups part says the folder can't be read; here, only that the page has what to do.
			slog.Warn("database check: couldn't tell whether a backup file needs the leftover pictures", "component", "backup", "error", err)
			return " that no dashboard, list or backup in HOPS's list uses. " + room + "Settings › Backups says what to do."
		}
		if files := len(cmp.FilesWithNoRow); files > 0 {
			return " that no dashboard, list or backup in HOPS's list uses. " + counted.Words(files, "backup file", "backup files") +
				" HOPS has no details of may need " + plural(n, "it", "them") + ", so don't delete " + plural(n, "it", "them") +
				" yet: Settings › Backups says what to do."
		}
	}
	return " that no dashboard, list or backup uses: HOPS couldn't delete " + plural(n, "it", "them") + " when " +
		plural(n, "it", "they") + " stopped being used. " + room + "To delete " + plural(n, "it", "them") + ", " + leftoverPicturesListed + "."
}

// checkData is the saved-data part: every dashboard, the tiles and folders on none, and the pictures. counts is
// filled in as it goes (Read once the list of dashboards is read). An error: it couldn't finish (never "no
// problems").
func (dc DatabaseCheck) checkData(ctx context.Context, db *sql.DB, emit func(dbcheck.CheckFinding), counts *dbcheck.DataCounts) error {
	inUse := map[string]bool{}
	use := func(ref string) {
		if ref != "" && ref != "none" && !inUse[ref] {
			inUse[ref] = true
			counts.Pictures++
		}
	}
	if err := dc.checkLayout(ctx, db, emit, counts, use); err != nil {
		return err
	}
	return dc.checkPictures(ctx, db, emit, counts)
}

// checkLayout is the saved-data part's dashboards, the tiles and folders on none, and the detectors kept. All are read
// in one read-only transaction, so they are as they were at one moment: a save made while the check runs can't make
// sound data read as faulty. In WAL it holds no save up; it ends before the pictures' files are looked at (the slow
// part), so where SQLite can't use WAL (a network share) a save waits only for this read.
func (dc DatabaseCheck) checkLayout(ctx context.Context, db *sql.DB, emit func(dbcheck.CheckFinding), counts *dbcheck.DataCounts,
	use func(string)) error {
	q, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer func() { _ = q.Rollback() }() // a read: nothing to keep
	var ids []string
	if err := eachRow(ctx, q, `SELECT id FROM dashboards ORDER BY position`, func(s scanner) error {
		var id string
		if err := s.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
		return nil
	}); err != nil {
		return err
	}
	counts.Read = true
	counts.DashboardsTotal = len(ids)
	if len(ids) == 0 {
		slog.Warn("database check: HOPS's saved data has no dashboards", "component", "backup")
	}
	names, err := readLayoutNames(ctx, q)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		tree, st, err := assembleChecking(ctx, q, id)
		if err != nil {
			return err
		}
		d := tree.Dashboard
		for _, it := range st.incomplete {
			// An item without its kind's row (the database holds the kind on the item and on that row, and only an
			// edit outside HOPS takes the row away): the dashboard can't be shown or saved.
			slog.Warn("database check: an item stored incomplete", "component", "backup", "detail",
				fmt.Sprintf("items row %q of kind %s has no row in its kind's table", it.ID, it.Kind))
			emit(dbcheck.CheckFinding{Kind: dbcheck.FindingData, Place: placeOf(names, it.ID, d), Text: "This " + kindWord(it.Kind) +
				" is stored incomplete, so HOPS can't show the dashboard " + fmt.Sprintf("%q", nameOr(d.Name)) +
				" or save a change to it. To put it right, " + restoreBefore + "."})
		}
		dc.dashboard(d, names, st, emit, counts, use)
		counts.Dashboards++
	}
	if err := orphans(ctx, q, names, emit); err != nil {
		return err
	}
	return oldDetectors(ctx, q, counts)
}

// checkPictures is the saved-data part's pictures.
func (dc DatabaseCheck) checkPictures(ctx context.Context, db *sql.DB, emit func(dbcheck.CheckFinding), counts *dbcheck.DataCounts) error {
	if dc.Pictures == nil {
		return errors.New("no pictures folder to check")
	}
	pc, err := dc.Pictures.Check(ctx, db, dc.Full)
	if err != nil {
		return err
	}
	for _, p := range pc.Missing {
		emit(dbcheck.CheckFinding{Kind: dbcheck.FindingData, Text: sentenceOf(p.Plain(true))})
	}
	for _, p := range pc.WrongContent {
		emit(dbcheck.CheckFinding{Kind: dbcheck.FindingData, Text: sentenceOf(p.Plain(false))})
	}
	for _, u := range pc.UnknownKeys {
		emit(dbcheck.CheckFinding{Kind: dbcheck.FindingData, Text: sentenceOf(u.Plain())})
	}
	if n := len(pc.NoRow); n > 0 {
		// HOPS's own picture files that nothing uses (their names are fingerprints: never shown; R4).
		emit(dbcheck.CheckFinding{Kind: dbcheck.FindingData, Text: "HOPS's pictures folder holds " +
			counted.Words(n, "picture file", "picture files") + dc.leftoverPicturesText(ctx, n)})
	}
	if n := len(pc.Temps); n > 0 {
		emit(dbcheck.CheckFinding{Kind: dbcheck.FindingData, Text: "HOPS's pictures folder holds " +
			counted.Words(n, "temporary file", "temporary files") + " left when HOPS stopped while adding a picture. HOPS " +
			"doesn't use " + plural(n, "it", "them") + "; " + plural(n, "it takes", "they take") + " room but change" +
			plural(n, "s", "") + " nothing you made. HOPS removes " + plural(n, "it", "them") + " the next time it starts. " +
			"Nothing to do."})
	}
	counts.NotHOPSFiles = len(pc.NotOurs)
	counts.NotHOPSNames = pc.NotOurs[:min(len(pc.NotOurs), maxNotHOPSNames)]
	return nil
}

// oldDetectors counts the detectors kept for a built-in this release of HOPS doesn't have (owner, 2026-12-18, option
// b: worth knowing, never a problem): your changed copies that are on (they still apply to scans; the Detectors page
// shows each, with Delete) and those switched off, a changed copy or a built-in switched off unchanged (they do
// nothing), each with the first of their names. A thin row that is on is only what a scan's result points at, never a
// detector of yours: not counted. No released HOPS had a built-in this one lacks: such a row comes from a later
// release that drops one (the upgrade keeps your rows), or an edit outside HOPS.
func oldDetectors(ctx context.Context, q querier, counts *dbcheck.DataCounts) error {
	return eachRow(ctx, q, `SELECT builtin_key, coalesce(name, ''), enabled FROM detectors
WHERE builtin_key IS NOT NULL AND (changed = 1 OR enabled = 0) ORDER BY id`, func(s scanner) error {
		var key, name string
		var on bool
		if err := s.Scan(&key, &name, &on); err != nil {
			return err
		}
		if _, ok := builtInDetectorFingerprint(key); ok {
			return nil
		}
		n, names := &counts.OldDetectorsOff, &counts.OldDetectorsOffNames
		if on {
			n, names = &counts.OldDetectorsOn, &counts.OldDetectorsOnNames
		}
		*n++
		if name != "" && len(*names) < maxNotHOPSNames {
			*names = append(*names, name)
		}
		return nil
	})
}

// dashboard runs a save's checks on d as it is stored (what is stored may stay so while unchanged, as a save of it
// unchanged allows), finds its link tiles with no address, and counts what it holds.
func (dc DatabaseCheck) dashboard(d *Dashboard, names *layoutNames, st *stored, emit func(dbcheck.CheckFinding),
	counts *dbcheck.DataCounts, use func(string)) {
	dash := UsePlace{Kind: UseDashboard, ID: d.ID, Name: d.Name, DashboardID: d.ID, DashboardPath: d.Path, Dashboard: d.Name}
	if err := checkDashboardWith(d, TabFolderBoxes(d), keptIn(d)); err != nil {
		var r *Refusal
		if errors.As(err, &r) {
			for _, p := range r.Problems {
				if p.Detail != "" {
					slog.Warn("database check: a dashboard a save would refuse", "component", "backup", "detail", p.Detail)
				}
				place := dash
				switch {
				case p.item != "":
					place = placeOf(names, p.item, d)
				case p.tab != "":
					place = tabPlaceOf(names, p.tab, d)
				}
				emit(dbcheck.CheckFinding{Kind: dbcheck.FindingData, Place: place, Text: saveRefusedWords(p)})
			}
		} else {
			slog.Warn("database check: a dashboard's check couldn't run", "component", "backup", "error", err)
			emit(dbcheck.CheckFinding{Kind: dbcheck.FindingData, Place: dash, Text: "HOPS couldn't check this dashboard as a " +
				"save would. " + plainerr.LogsHaveReason + "."})
		}
	}
	bg := func(b *Background) {
		if b == nil {
			return
		}
		use(b.Picture)
		for _, ref := range b.Images {
			use(ref)
		}
	}
	bg(d.Background)
	for _, t := range d.Tabs {
		counts.Tabs++
		use(t.Icon)
		bg(t.Background)
	}
	d.Walk(func(t *Tab, folders []*Item, it *Item) {
		if st.strays[it.ID] {
			slog.Warn("database check: a box stored on an item inside a folder", "component", "backup", "item", it.ID)
			emit(dbcheck.CheckFinding{Kind: dbcheck.FindingData, Place: placeOf(names, it.ID, d), Text: strayWords(it.Kind)})
		}
		switch it.Kind {
		case KindFolder:
			counts.Folders++
			if it.Folder != nil {
				bg(it.Folder.Background)
			}
		case KindNote:
			counts.Tiles++
			counts.Notes++
		default:
			counts.Tiles++
		}
		if it.Kind != KindNote {
			use(it.Icon)
		}
		if it.Kind == KindLink && it.Link != nil && it.Link.URL == "" {
			// Owner, 2026-11-29: "it should stay as a link with empty address, but should be identified by
			// validation/dbcheck that it is an inconsistency".
			place := UsePlace{Kind: UseTile, ID: it.ID, Name: it.Name, DashboardID: d.ID, DashboardPath: d.Path,
				Dashboard: d.Name, TabID: t.ID, Tab: t.Name}
			for _, f := range folders {
				place.FolderIDs = append(place.FolderIDs, f.ID)
				place.Folders = append(place.Folders, f.Name)
			}
			emit(dbcheck.CheckFinding{Kind: dbcheck.FindingData, Place: place, Text: "This tile has no address, so " +
				"clicking it opens nothing, and its Edit… dialog won't save it without one. Give it an address (Edit…), or delete it."})
		}
	})
}

// restoreBefore is the what-to-do of a problem only a restore puts right (the wording of the links part's, one
// sentence for both).
const restoreBefore = "restore a backup made before this check: on Settings › Backups, click " + dbcheck.RestoreButton + " on its row"

// saveRefusedWords is a problem a save of the dashboard would refuse it for, as Check database says it: where and the
// save's own rule, what it does (no change to that dashboard can be saved until it is put right), and what to do: the
// rule's own step, or, for one the editor can't put right (its rule ends "reload the page …", the editor's words),
// a restore.
func saveRefusedWords(p Problem) string {
	const blocked = " Until it is put right, HOPS can't save a change to this dashboard."
	if p.Where == "and" { // the count of the rest (checker.err)
		return "And " + p.Rule + " on this dashboard." + strings.Replace(blocked, "it is", "they are", 1)
	}
	rule, editorOnly := strings.CutSuffix(p.Rule, "; "+reloadAndRetry)
	s := capitalise(p.Where) + ": " + strings.TrimSuffix(rule, ".") + "." + blocked
	if editorOnly {
		s += " To put it right, " + restoreBefore + "."
	}
	return s
}

// strayWords says that an item inside a folder has a box of its own stored, which HOPS doesn't use (assemble leaves it
// out), and that the next save of its dashboard removes it (writeItem).
func strayWords(kind string) string {
	what := "This folder is inside another folder, but HOPS has an open size stored for it, which only a folder on a tab has."
	if kind == KindNote {
		what = "This note is inside a folder, but HOPS has a width of its own stored for it, which only a note on a tab has."
	}
	return what + " HOPS doesn't use it, so nothing you see is affected. The next save of this dashboard removes it. " +
		"Nothing to do."
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// placeOf is where item id is (its tab, dashboard and folders, by their names), from the tables as they are; the
// dashboard d when the item isn't known.
func placeOf(names *layoutNames, id string, d *Dashboard) UsePlace {
	if p, ok := names.itemPlace(id); ok {
		return p
	}
	return UsePlace{Kind: UseDashboard, ID: d.ID, Name: d.Name, DashboardID: d.ID, DashboardPath: d.Path, Dashboard: d.Name}
}

// tabPlaceOf is tab id's place on dashboard d.
func tabPlaceOf(names *layoutNames, id string, d *Dashboard) UsePlace {
	if _, ok := names.tab[id]; !ok {
		return placeOf(names, "", d)
	}
	p := UsePlace{Kind: UseTab, ID: id, Name: names.tab[id][1]}
	names.fillTab(&p, id)
	return p
}

// orphans finds the tiles and folders that are on no dashboard: each has a folder for its parent, so only a folder
// inside itself (directly or through others), or one that isn't there, can leave them there. The database can't refuse that by itself (owner,
// 2026-12-01: "highlight issues if found during check/repair"). It is bounded: the reach from the tabs is a recursive
// read over a finite list that adds each item once (UNION), and each walk up the parents stops after as many steps as
// there are items, so a loop can't keep the check going.
func orphans(ctx context.Context, q querier, names *layoutNames, emit func(dbcheck.CheckFinding)) error {
	reached := map[string]bool{}
	if err := eachRow(ctx, q, `WITH RECURSIVE reach(id) AS (
  SELECT id FROM items WHERE tab_id IS NOT NULL
  UNION
  SELECT i.id FROM items i JOIN reach ON i.parent_folder_id = reach.id)
SELECT id FROM reach`, func(s scanner) error {
		var id string
		if err := s.Scan(&id); err != nil {
			return err
		}
		reached[id] = true
		return nil
	}); err != nil {
		return err
	}
	var lost []string
	for id := range names.items {
		if !reached[id] {
			lost = append(lost, id)
		}
	}
	n := len(lost)
	if n == 0 {
		return nil
	}
	sort.Strings(lost)
	slog.Warn("database check: tiles and folders on no dashboard", "component", "backup", "count", n,
		"first_ids", strings.Join(lost[:min(n, 20)], ", "))
	what := counted.Text(n) + " tiles and folders HOPS keeps are on no dashboard"
	if n == 1 {
		what = "1 tile or folder HOPS keeps is on no dashboard"
	}
	emit(dbcheck.CheckFinding{Kind: dbcheck.FindingData, Text: what + ", because " + loopsWords(names, lost) + ", so " +
		"HOPS can't show " + plural(n, "it", "them") + ". HOPS changed nothing. If something you made is missing, " +
		restoreBefore + ". Otherwise there is nothing to do."})
	return nil
}

// loopsWords names the loops among the items on no dashboard (lost, sorted): `the folder "Media" is stored inside
// itself and the folders "Inner" and "Outer" are stored inside each other`. Three loops are named, the rest counted.
func loopsWords(names *layoutNames, lost []string) string {
	inLoop := map[string]bool{}
	var loops [][]string
	for _, start := range lost {
		// Walk up the parents (at most as many steps as there are items) until a folder already seen on this walk.
		seen := map[string]int{}
		var path []string
		cur := start
		for steps := 0; steps <= len(names.items); steps++ {
			if inLoop[cur] {
				break // reaches a loop already named
			}
			if i, ok := seen[cur]; ok {
				loop := append([]string{}, path[i:]...)
				for _, id := range loop {
					inLoop[id] = true
				}
				loops = append(loops, loop)
				break
			}
			it, ok := names.items[cur]
			if !ok || !it.parent.Valid {
				break
			}
			seen[cur] = len(path)
			path = append(path, cur)
			cur = it.parent.String
		}
	}
	if len(loops) == 0 {
		// No loop: they are in a folder that isn't there (an edit outside HOPS; the links part counts it too).
		return plural(len(lost), "the folder it was in isn't there", "the folders they were in aren't there")
	}
	var parts []string
	for i, loop := range loops {
		if i == 3 {
			parts = append(parts, counted.Words(len(loops)-3, "more folder", "more folders")+" stored inside "+
				plural(len(loops)-3, "itself", "themselves"))
			break
		}
		var ns []string
		for _, id := range loop {
			ns = append(ns, fmt.Sprintf("%q", nameOr(names.items[id].name)))
		}
		sort.Strings(ns)
		if len(ns) == 1 {
			parts = append(parts, "the folder "+ns[0]+" is stored inside itself")
		} else {
			parts = append(parts, "the folders "+andList(ns)+" are stored inside each other")
		}
	}
	return andList(parts)
}
