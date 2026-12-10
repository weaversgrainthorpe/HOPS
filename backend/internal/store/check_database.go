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
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Check database on the new tables (design §4.7; phase 3.6d): what the database can't know by itself, in the parts
// Settings › Database shows, each with its own state and counts (the answer keeps the page's shape:
// database.CheckResult, one set of wire types and generated lists):
//
//  1. the file: SQLite's quick_check, or integrity_check for the full check, and its size;
//  2. the tables: every table of this HOPS's schema is there;
//  3. the links between records: foreign_key_check;
//  4. your saved data: every dashboard read whole and run through the checks a save of it unchanged uses (a
//     dashboard stored incomplete is a finding, never "couldn't check"), tiles and folders on no dashboard (a folder
//     inside itself), link tiles with no address, and the pictures (missing files, a built-in this HOPS doesn't
//     have, files nothing uses; a changed file on the full check), with the counts of what was walked;
//  5. (Check database only) pictures at an outside address: the new tables can't hold one, so none is ever found;
//  6. (Check database only) every backup's file, unpacked and checked; damage is marked on its row.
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

// maxCheckFindings bounds the findings a result keeps (the rest are counted): a big list is never held in memory.
const maxCheckFindings = 200

// DatabaseCheck is one run of the check on the live database.
type DatabaseCheck struct {
	DB       *sql.DB   // the live database (its file is read through a read-only connection of the check's own)
	Pictures *Pictures // the pictures folder
	// Backups: the backups part runs (Check database); nil leaves it out.
	Backups *BackupService
	Full    bool   // integrity_check rather than quick_check
	Trigger string // one of database.CheckTriggers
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
	res     *database.CheckResult
	busy    bool
}

func (c *checkRun) emit(f database.CheckFinding) {
	c.res.Count++
	if len(c.res.Findings) < maxCheckFindings {
		c.res.Findings = append(c.res.Findings, f)
	}
}

func (c *checkRun) emitFor(p *database.CheckPart) func(database.CheckFinding) {
	return func(f database.CheckFinding) {
		p.Problems++
		if p.State == database.PartOK {
			p.State = database.PartProblems
		}
		c.emit(f)
	}
}

// damaged records the file as damaged, once; SQLite's own report goes to HOPS's log (no Details on screen: owner,
// 2026-12-08).
func (c *checkRun) damaged(reason, detail string) {
	if c.res.Physical == database.PhysicalDamaged {
		return
	}
	c.res.Physical = database.PhysicalDamaged
	c.res.DamagedReason = reason
	slog.Error("database check: what SQLite reports about the damage", "component", "backup", "reason", reason, "detail", detail)
	c.emit(database.CheckFinding{Kind: database.FindingDamaged, Text: sentenceOf(reason)})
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
	if database.MeansDamage(err) {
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
func (c *checkRun) partFailed(p *database.CheckPart, words string, err error) {
	detail := err.Error()
	var f *Failure
	if errors.As(err, &f) { // its Error is its plain words: the technical side is its Detail (review 3.6d-fixes E1)
		detail = f.Detail()
	}
	slog.Warn("database check: a part couldn't run", "component", "backup", "part", words, "error", detail)
	if classifyCheckErr(c.ctx, err) == checkFailDamaged {
		was := c.res.Physical == database.PhysicalDamaged
		c.damaged("part of the database file can't be read", err.Error())
		p.State, p.Damaged, p.Stopped = database.PartProblems, true, true
		if !was {
			p.Problems++
		}
		return
	}
	kind, why := c.couldnt(err)
	c.res.Unchecked = append(c.res.Unchecked, words+": "+why)
	c.res.UncheckedFacts = append(c.res.UncheckedFacts, database.UncheckedFact{Part: p.Part, Why: kind, Detail: detail})
	p.State, p.Reason = database.PartCouldnt, why
}

func checkOutcome(c *checkRun) string {
	switch {
	case c.res.Physical == database.PhysicalDamaged:
		return database.CheckDamaged
	case len(c.res.Unchecked) > 0 && c.busy:
		return database.CheckBusy
	case len(c.res.Unchecked) > 0:
		return database.CheckFailed
	case c.res.Count > 0:
		return database.CheckProblems
	}
	return database.CheckOK
}

// Run runs the check and returns its result. It never returns "no problems" for a part it couldn't run.
func (dc DatabaseCheck) Run(parent context.Context) (res database.CheckResult) {
	start := time.Now()
	res = database.CheckResult{Full: dc.Full, Trigger: dc.Trigger, StartedAt: start.UTC(), Physical: database.PhysicalUnchecked,
		Findings: []database.CheckFinding{}}
	timeout := database.QuickCheckTimeout
	if dc.Full {
		timeout = database.FullCheckTimeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	c := &checkRun{ctx: ctx, parent: parent, timeout: timeout, res: &res}
	of := len(database.CheckParts)
	if dc.Backups != nil {
		of += 2 // the outside pictures, then the backups
	}
	file := &database.CheckPart{Part: database.PartFile, State: database.PartOK}
	tables := &database.CheckPart{Part: database.PartTables, State: database.PartOK}
	links := &database.CheckPart{Part: database.PartLinks, State: database.PartOK}
	data := &database.CheckPart{Part: database.PartData, State: database.PartOK}
	var extra []database.CheckPart
	begin := func(n int, name string) {
		if dc.OnPart != nil {
			dc.OnPart(n, of, name)
		}
	}
	defer func() {
		res.Parts = append([]database.CheckPart{*file, *tables, *links, *data}, extra...)
		res.CheckedAt = time.Now().UTC()
		res.TookMs = time.Since(start).Milliseconds()
		res.Outcome = checkOutcome(c)
		slog.Info("database check", "component", "backup", "trigger", dc.Trigger, "full", dc.Full, "outcome", res.Outcome,
			"problems", res.Count, "took_ms", res.TookMs)
	}()
	notRun := func(why string, parts ...*database.CheckPart) {
		for _, p := range parts {
			p.State, p.Reason = database.PartCouldnt, why
		}
	}
	if dc.NotUpgraded {
		res.Unchecked = append(res.Unchecked, checkPartFile+": "+dataNotUpgraded)
		res.UncheckedFacts = append(res.UncheckedFacts, database.UncheckedFact{Part: database.PartFile, Why: CheckWhyNotUpgraded})
		notRun(dataNotUpgraded, file, tables, links, data)
		if dc.Backups != nil {
			extra = []database.CheckPart{{Part: database.PartOutside, State: database.PartCouldnt, Reason: dataNotUpgraded},
				{Part: database.PartBackups, State: database.PartCouldnt, Reason: dataNotUpgraded}}
		}
		return res
	}

	begin(1, database.PartFile)
	q, closeQ, err := readOnlyConn(ctx, dc.DB)
	if err != nil {
		c.partFailed(file, checkPartFile, err)
		if res.Physical == database.PhysicalDamaged {
			for _, p := range []*database.CheckPart{tables, links, data} {
				p.State = database.PartSkipped
			}
		} else {
			notRun(checkNotTried, tables, links, data)
			res.Unchecked = append(res.Unchecked, checkPartLinks+": not checked", checkPartData+": not checked")
			res.UncheckedFacts = append(res.UncheckedFacts, database.UncheckedFact{Part: database.PartLinks, Why: CheckWhyNotTried},
				database.UncheckedFact{Part: database.PartData, Why: CheckWhyNotTried})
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
		if res.Physical == database.PhysicalDamaged {
			tables.State = database.PartSkipped
		} else {
			notRun(checkNotTried, tables)
		}
	case !sound:
		c.damaged("part of the database file can't be read correctly", strings.Join(detail, "\n"))
		file.State, file.Damaged, file.Problems = database.PartProblems, true, 1
		tables.State = database.PartSkipped
	default:
		// 2. The tables.
		begin(2, database.PartTables)
		dc.checkTables(ctx, c, q, tables)
	}
	// A damaged file: the rest still runs for the full check (the whole list), not for a quick one.
	if res.Physical == database.PhysicalDamaged && !dc.Full {
		res.Skipped = append(res.Skipped, checkPartLinks, checkPartData)
		links.State, data.State = database.PartSkipped, database.PartSkipped
		extra = dc.extraParts(c)
		return res
	}

	// 3. The links between records.
	begin(3, database.PartLinks)
	links.LinkKinds = linkKinds(ctx, q)
	if err := foreignKeyCheck(ctx, q, c.emitFor(links)); err != nil {
		c.partFailed(links, checkPartLinks, err)
	}

	// 4. Your saved data.
	begin(4, database.PartData)
	res.DataChecked = true
	counts := &database.DataCounts{}
	err = dc.checkData(ctx, q, c.emitFor(data), counts)
	if counts.Read {
		data.Counts = counts
	}
	if err != nil {
		res.DataChecked = false
		c.partFailed(data, checkPartData, err)
	}
	if dc.Backups != nil {
		begin(5, database.PartOutside)
	}
	extra = dc.extraParts(c)
	return res
}

// extraParts are Check database's two more parts (none for the start check): the outside pictures, then the
// backups.
func (dc DatabaseCheck) extraParts(c *checkRun) []database.CheckPart {
	if dc.Backups == nil {
		return nil
	}
	// The new tables hold only HOPS's own pictures: an icon or a background is a built-in's key or a picture
	// file of HOPS's own, and there is no column for an address (design §2.13). So none is ever found.
	outside := database.CheckPart{Part: database.PartOutside, State: database.PartOK, Outside: []any{}}
	if dc.OnPart != nil {
		dc.OnPart(len(database.CheckParts)+2, len(database.CheckParts)+2, database.PartBackups)
	}
	return []database.CheckPart{outside, dc.Backups.checkBackupFiles(c.parent)}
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
	uri, err := database.SQLiteFileURI(file, "mode=ro&_pragma=busy_timeout(5000)")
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
func (dc DatabaseCheck) checkTables(ctx context.Context, c *checkRun, q *sql.DB, p *database.CheckPart) {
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
		p.State, p.Damaged, p.Problems = database.PartProblems, true, len(missing)
		return
	}
	c.res.Physical = database.PhysicalSound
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
func foreignKeyCheck(ctx context.Context, q querier, emit func(database.CheckFinding)) error {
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
		emit(database.CheckFinding{Kind: database.FindingLink, Text: brokenLinkText(counts[p])})
	}
	return nil
}

// brokenLinkText says n records point at ones that aren't there, what that does to the reader's things, and what to
// do (review 3.6c list r6, R6-5's words, kept).
func brokenLinkText(n int) string {
	const next = " HOPS changed nothing. If something you made is missing or wrong, restore a backup made before this " +
		"check: on Settings › Backups, click " + database.RestoreButton + " on its row. Otherwise there is nothing to do."
	if n == 1 {
		return "1 record HOPS keeps is linked to one that isn't there, so it may be missing from what HOPS shows." + next
	}
	return counted.Text(n) + " records HOPS keeps are linked to ones that aren't there, so they may be missing from " +
		"what HOPS shows." + next
}

// checkData is the saved-data part: every dashboard, the tiles and folders on none, and the pictures. counts is
// filled in as it goes (Read once the list of dashboards is read). An error: it couldn't finish (never "no
// problems").
func (dc DatabaseCheck) checkData(ctx context.Context, q *sql.DB, emit func(database.CheckFinding), counts *database.DataCounts) error {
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
	inUse := map[string]bool{}
	use := func(ref string) {
		if ref != "" && ref != "none" && !inUse[ref] {
			inUse[ref] = true
			counts.Pictures++
		}
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		tree, _, err := assemble(ctx, q, id)
		var f *Failure
		switch {
		case errors.As(err, &f) && f.Err == nil:
			// Stored incomplete (an item without its kind's row): the dashboard is damaged, and that is the finding.
			slog.Warn("database check: a dashboard can't be read whole", "component", "backup", "detail", f.Technical)
			emit(database.CheckFinding{Kind: database.FindingData, Text: sentenceOf(f.What)})
			counts.Dashboards++
			continue
		case err != nil:
			return err
		}
		d := tree.Dashboard
		dc.dashboard(d, emit, counts, use)
		counts.Dashboards++
	}
	if err := orphans(ctx, q, emit); err != nil {
		return err
	}
	if dc.Pictures == nil {
		return errors.New("no pictures folder to check")
	}
	pc, err := dc.Pictures.Check(ctx, q, dc.Full)
	if err != nil {
		return err
	}
	for _, p := range pc.Missing {
		emit(database.CheckFinding{Kind: database.FindingData, Text: sentenceOf(p.Plain(true))})
	}
	for _, p := range pc.WrongContent {
		emit(database.CheckFinding{Kind: database.FindingData, Text: sentenceOf(p.Plain(false))})
	}
	for _, u := range pc.UnknownKeys {
		emit(database.CheckFinding{Kind: database.FindingData, Text: sentenceOf(u.Plain())})
	}
	for _, name := range pc.NoRow {
		emit(database.CheckFinding{Kind: database.FindingData, Text: fmt.Sprintf("HOPS's pictures folder holds a file nothing "+
			"uses: %q. HOPS couldn't delete it when it stopped being used. It does no harm; to free its room, delete it "+
			"on Settings › Backups.", name)})
	}
	return nil
}

// dashboard runs a save's checks on d as it is stored (what is stored may stay so while unchanged, as a save of it
// unchanged allows), finds its link tiles with no address, and counts what it holds.
func (dc DatabaseCheck) dashboard(d *Dashboard, emit func(database.CheckFinding), counts *database.DataCounts, use func(string)) {
	dash := UsePlace{Kind: UseDashboard, ID: d.ID, Name: d.Name, DashboardID: d.ID, DashboardPath: d.Path, Dashboard: d.Name}
	kept := map[string]Placement{}
	for _, t := range d.Tabs {
		for _, it := range t.Items {
			if it.Folder != nil && it.Placement != nil {
				kept[it.ID] = *it.Placement
			}
		}
	}
	if err := checkDashboardWith(d, kept, keptIn(d)); err != nil {
		var r *Refusal
		if errors.As(err, &r) {
			for _, p := range r.Problems {
				if p.Detail != "" {
					slog.Warn("database check: a dashboard a save would refuse", "component", "backup", "detail", p.Detail)
				}
				place := dash
				emit(database.CheckFinding{Kind: database.FindingData, Place: place, Text: "This dashboard couldn't be saved " +
					"as it is now. A save says: " + strings.TrimSuffix(p.Where+": "+p.Rule, ".") + "."})
			}
		} else {
			slog.Warn("database check: a dashboard's check couldn't run", "component", "backup", "error", err)
			emit(database.CheckFinding{Kind: database.FindingData, Place: dash, Text: "HOPS couldn't check this dashboard as a " +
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
			emit(database.CheckFinding{Kind: database.FindingData, Place: place, Text: "This tile has no address, so " +
				"clicking it opens nothing, and its Edit… dialog won't save it without one. Give it an address (Edit…), or delete it."})
		}
	})
}

// orphans finds the tiles and folders that are on no dashboard: each has a folder for its parent, so only a folder
// inside itself (directly or through others) can leave them there. The database can't refuse that by itself (owner,
// 2026-12-01: "highlight issues if found during check/repair").
func orphans(ctx context.Context, q querier, emit func(database.CheckFinding)) error {
	var n int
	if err := q.QueryRowContext(ctx, `WITH RECURSIVE reach(id) AS (
  SELECT id FROM items WHERE tab_id IS NOT NULL
  UNION
  SELECT i.id FROM items i JOIN reach ON i.parent_folder_id = reach.id)
SELECT COUNT(*) FROM items WHERE id NOT IN (SELECT id FROM reach)`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	var ids []string
	if err := eachRow(ctx, q, `WITH RECURSIVE reach(id) AS (
  SELECT id FROM items WHERE tab_id IS NOT NULL
  UNION
  SELECT i.id FROM items i JOIN reach ON i.parent_folder_id = reach.id)
SELECT id FROM items WHERE id NOT IN (SELECT id FROM reach) ORDER BY id LIMIT 20`, func(s scanner) error {
		var id string
		if err := s.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
		return nil
	}); err != nil {
		return err
	}
	sort.Strings(ids)
	slog.Warn("database check: tiles and folders on no dashboard", "component", "backup", "count", n, "first_ids", strings.Join(ids, ", "))
	what := counted.Text(n) + " tiles and folders HOPS keeps are on no dashboard"
	if n == 1 {
		what = "1 tile or folder HOPS keeps is on no dashboard"
	}
	emit(database.CheckFinding{Kind: database.FindingData, Text: what + ", because a folder is stored inside itself, so " +
		"HOPS can't show " + plural(n, "it", "them") + ". HOPS changed nothing. If something you made is missing, restore a " +
		"backup made before this check: on Settings › Backups, click " + database.RestoreButton + " on its row. Otherwise " +
		"there is nothing to do."})
	return nil
}
