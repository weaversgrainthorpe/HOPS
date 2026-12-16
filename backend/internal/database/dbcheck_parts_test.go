package database

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Task 178: each check says what it checked, part by part: the database file
// (its size, and whether the whole file was read), HOPS's tables, the links
// between records and the saved data (its counts), each with its own result.
// A part that didn't run is "couldn't check" with its reason, never "ok" and
// never left out.

func partOf(t *testing.T, res dbcheck.CheckResult, name string) dbcheck.CheckPart {
	t.Helper()
	for _, p := range res.Parts {
		if p.Part == name {
			return p
		}
	}
	t.Fatalf("no %q part in %+v", name, res.Parts)
	return dbcheck.CheckPart{}
}

// countingChecker is a data checker that reports the counts it was given.
func countingChecker(c dbcheck.DataCounts, err error) DataChecker {
	return func(_ context.Context, _ CheckQuerier, _ func(dbcheck.CheckFinding), counts *dbcheck.DataCounts) error {
		*counts = c
		return err
	}
}

func TestCheckParts_SoundFullCheckSaysEveryPartWithItsCounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	bm.SetDataChecker(countingChecker(dbcheck.DataCounts{Read: true, DashboardsTotal: 3, Dashboards: 3, Tabs: 14, Folders: 38, Tiles: 139, Notes: 11, Pictures: 240}, nil))
	res := bm.CheckDatabase(context.Background(), db, true, dbcheck.CheckByButton)
	if res.Outcome != dbcheck.CheckOK {
		t.Fatalf("want ok: %+v", res)
	}
	var order []string
	for _, p := range res.Parts {
		order = append(order, p.Part)
	}
	if strings.Join(order, ",") != "file,tables,links,data" {
		t.Fatalf("the four parts, in the order they run: %v", order)
	}
	for _, p := range res.Parts {
		if p.State != dbcheck.PartOK || p.Problems != 0 || p.Reason != "" {
			t.Errorf("%s: want ok with no reason: %+v", p.Part, p)
		}
	}
	file := partOf(t, res, dbcheck.PartFile)
	if file.SizeBytes == nil || *file.SizeBytes <= 0 {
		t.Errorf("the file's size: %+v", file)
	}
	tables := partOf(t, res, dbcheck.PartTables)
	if tables.Required == nil || *tables.Required != len(requiredTables) || tables.RequiredFound == nil || *tables.RequiredFound != len(requiredTables) ||
		tables.InFile == nil || *tables.InFile < len(requiredTables) {
		t.Errorf("tables: %+v", tables)
	}
	links := partOf(t, res, dbcheck.PartLinks)
	if links.LinkKinds == nil || *links.LinkKinds < 1 {
		t.Errorf("links: the kinds of link checked must be counted (icons → icon categories is one): %+v", links)
	}
	data := partOf(t, res, dbcheck.PartData)
	if data.Counts == nil || data.Counts.Dashboards != 3 || data.Counts.Tabs != 14 || data.Counts.Folders != 38 || data.Counts.Tiles != 139 || data.Counts.Notes != 11 || data.Counts.Pictures != 240 {
		t.Errorf("data counts: %+v", data.Counts)
	}
}

func TestCheckParts_BrokenLinkIsThatPartsProblem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	if _, err := db.Exec(`PRAGMA foreign_keys=OFF`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO icons (id, name, icon, category_id) VALUES ('t178', 'Lost', 'mdi:help', 'no-such-category')`); err != nil {
		t.Fatal(err)
	}
	bm := NewBackupManager(path)
	bm.SetDataChecker(countingChecker(dbcheck.DataCounts{Read: true, DashboardsTotal: 1, Dashboards: 1}, nil))
	res := bm.CheckDatabase(context.Background(), db, false, dbcheck.CheckAtStart)
	if l := partOf(t, res, dbcheck.PartLinks); l.State != dbcheck.PartProblems || l.Problems != 1 {
		t.Fatalf("links: %+v", l)
	}
	for _, name := range []string{dbcheck.PartFile, dbcheck.PartTables, dbcheck.PartData} {
		if p := partOf(t, res, name); p.State != dbcheck.PartOK {
			t.Errorf("%s: %+v", name, p)
		}
	}
}

func TestCheckParts_DamagedFileSkipsTheRestOrRunsThemInFull(t *testing.T) {
	dir := t.TempDir()
	path := damagedCopy(t, dir)
	db := openPlain(t, path)
	bm := NewBackupManager(path)
	bm.SetDataChecker(countingChecker(dbcheck.DataCounts{Read: true}, nil))
	quick := bm.CheckDatabase(context.Background(), db, false, dbcheck.CheckAtStart)
	if f := partOf(t, quick, dbcheck.PartFile); f.State != dbcheck.PartProblems || !f.Damaged || f.Problems != 1 {
		t.Fatalf("file: %+v", f)
	}
	for _, name := range []string{dbcheck.PartTables, dbcheck.PartLinks, dbcheck.PartData} {
		if p := partOf(t, quick, name); p.State != dbcheck.PartSkipped {
			t.Errorf("quick, %s: not checked because the file is damaged: %+v", name, p)
		}
	}
	full := bm.CheckDatabase(context.Background(), db, true, dbcheck.CheckByButton)
	if f := partOf(t, full, dbcheck.PartFile); f.State != dbcheck.PartProblems || !f.Damaged {
		t.Fatalf("full, file: %+v", f)
	}
	if p := partOf(t, full, dbcheck.PartTables); p.State != dbcheck.PartSkipped {
		t.Errorf("full, tables: not checked because the file is damaged: %+v", p)
	}
	for _, name := range []string{dbcheck.PartLinks, dbcheck.PartData} {
		if p := partOf(t, full, name); p.State == dbcheck.PartSkipped || p.State == "" {
			t.Errorf("full, %s: the full check runs it: %+v", name, p)
		}
	}
}

func TestCheckParts_TimeoutIsCouldntCheckWithItsReason(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	bm.SetDataChecker(countingChecker(dbcheck.DataCounts{Read: true}, nil))
	old := dbcheck.BackupCheckTimeout
	dbcheck.BackupCheckTimeout = time.Nanosecond
	t.Cleanup(func() { dbcheck.BackupCheckTimeout = old })
	res := bm.CheckDatabase(context.Background(), db, false, dbcheck.CheckBeforeBackup)
	if f := partOf(t, res, dbcheck.PartFile); f.State != dbcheck.PartCouldnt || !strings.Contains(f.Reason, "didn't finish within") {
		t.Fatalf("file: %+v", f)
	}
	for _, p := range res.Parts {
		if p.State == dbcheck.PartOK {
			t.Errorf("%s: never ok when it didn't run: %+v", p.Part, p)
		}
		if p.State == dbcheck.PartCouldnt && p.Reason == "" {
			t.Errorf("%s: couldn't check always says why: %+v", p.Part, p)
		}
	}
}

func TestCheckParts_DataStoppedPartwaySaysHowFarItGot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	bm.SetDataChecker(countingChecker(dbcheck.DataCounts{Read: true, DashboardsTotal: 3, Dashboards: 2, Tabs: 5},
		&PlainCheckError{Words: "HOPS couldn't read its list of backgrounds"}))
	res := bm.CheckDatabase(context.Background(), db, false, dbcheck.CheckAtStart)
	d := partOf(t, res, dbcheck.PartData)
	if d.State != dbcheck.PartCouldnt || d.Reason != "HOPS couldn't read its list of backgrounds" || d.Counts == nil || d.Counts.Dashboards != 2 || d.Counts.DashboardsTotal != 3 {
		t.Fatalf("data: %+v %+v", d, d.Counts)
	}
	if f := partOf(t, res, dbcheck.PartFile); f.State != dbcheck.PartOK {
		t.Errorf("the other parts as they were: %+v", f)
	}
}

func TestCheckParts_NoDataCheckerIsCouldntCheckNeverLeftOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	res := bm.CheckDatabase(context.Background(), db, false, dbcheck.CheckBeforeBackup)
	d := partOf(t, res, dbcheck.PartData)
	if d.State != dbcheck.PartCouldnt || d.Reason != "HOPS was still starting" {
		t.Fatalf("data: %+v", d)
	}
}

func TestCheckParts_UnreadDocumentHasNoCounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	bm.SetDataChecker(func(_ context.Context, _ CheckQuerier, emit func(dbcheck.CheckFinding), _ *dbcheck.DataCounts) error {
		emit(dbcheck.CheckFinding{Kind: dbcheck.FindingData, Text: "HOPS's saved dashboards can't be read."})
		return nil
	})
	res := bm.CheckDatabase(context.Background(), db, false, dbcheck.CheckAtStart)
	d := partOf(t, res, dbcheck.PartData)
	if d.State != dbcheck.PartProblems || d.Problems != 1 || d.Counts != nil {
		t.Fatalf("data: counts only when the document was read: %+v", d)
	}
}

// While Check database runs, its status says which part it is on, and of how many.
func TestCheckStatus_RunningSaysThePart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	reached, release := make(chan struct{}), make(chan struct{})
	bm.SetDataChecker(func(_ context.Context, _ CheckQuerier, _ func(dbcheck.CheckFinding), counts *dbcheck.DataCounts) error {
		close(reached)
		<-release
		counts.Read = true
		return nil
	})
	started, done := bm.StartCheck(db, true, dbcheck.CheckByButton)
	if !started {
		t.Fatal("not started")
	}
	<-reached
	st := bm.CheckStatus()
	if !st.Running || st.RunningPart != 4 || st.RunningParts != 6 || st.RunningPartName != dbcheck.PartData { // Check database checks the outside pictures and the backups too: a fifth and sixth part (Tasks 195, 187)
		t.Fatalf("while on the data: %+v", st)
	}
	close(release)
	<-done
	st = bm.CheckStatus()
	if st.Running || st.RunningPart != 0 || st.RunningPartName != "" {
		t.Fatalf("after: no part: %+v", st)
	}
	bm.StopChecks()

	// Without the data part, there are three.
	bm2 := NewBackupManager(path)
	_, done2 := bm2.StartCheck(db, false, dbcheck.CheckAtStart)
	if st := bm2.CheckStatus(); st.Running && (st.RunningParts != 3 || st.RunningPart < 1) {
		t.Fatalf("three parts without the data checker: %+v", st)
	}
	<-done2
	bm2.StopChecks()
}

// Review 1, finding 1: a read of the table list that fails with an error SQLite calls damage is damage
// found by an error: no count of missing tables is made up.
func TestCheckParts_TablesDamageByErrorHasNoMissingCount(t *testing.T) {
	var res dbcheck.CheckResult
	c := &checkRun{ctx: context.Background(), res: &res}
	tables := &dbcheck.CheckPart{Part: dbcheck.PartTables, State: dbcheck.PartOK}
	c.partFailed(tables, partFile, errors.New("database disk image is malformed"))
	if tables.State != dbcheck.PartProblems || !tables.Damaged || !tables.Stopped || tables.RequiredFound != nil {
		t.Fatalf("damage by an error, with no missing count: %+v", tables)
	}
}

// Review 1, finding 2: a file that SQLite stops reading (it isn't a database at all) is not "the whole
// file read": the file part says the read stopped.
func TestCheckParts_FileReadStoppedByDamageSaysSo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	if err := os.WriteFile(path, []byte(strings.Repeat("not a database ", 400)), 0o600); err != nil {
		t.Fatal(err)
	}
	db := openPlain(t, path)
	bm := NewBackupManager(path)
	res := bm.CheckDatabase(context.Background(), db, true, dbcheck.CheckByButton)
	f := partOf(t, res, dbcheck.PartFile)
	if res.Physical != "damaged" || f.State != dbcheck.PartProblems || !f.Damaged || !f.Stopped {
		t.Fatalf("the read stopped at the damage: %+v (physical %q)", f, res.Physical)
	}
	// A page of junk over a table: SQLite stops there too, with the quick check and the full one.
	dpath := damagedCopy(t, t.TempDir())
	for _, full := range []bool{false, true} {
		dres := bm.CheckDatabase(context.Background(), openPlain(t, dpath), full, dbcheck.CheckByButton)
		if df := partOf(t, dres, dbcheck.PartFile); !df.Damaged || !df.Stopped {
			t.Fatalf("full=%v: the read stopped at the damage: %+v", full, df)
		}
	}
}

// Review 1, finding 4 (made deterministic in re-review finding 9): the status never says a check has
// finished while it still holds the previous result. checkFinishedHook runs the moment the running
// check's status says it has finished; the status read there must already hold this check's result.
func TestCheckStatus_FinishedNeverShowsThePreviousResult(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	bm.RecordCheck(dbcheck.CheckResult{Outcome: dbcheck.CheckOK, Physical: "sound", Trigger: dbcheck.CheckAtStart, CheckedAt: time.Now().UTC()})
	previous := bm.CheckStatus().Last
	var seen dbcheck.CheckStatus
	calls := 0
	checkFinishedHook = func() {
		calls++
		seen = bm.CheckStatus()
	}
	t.Cleanup(func() { checkFinishedHook = nil })
	_, done := bm.StartCheck(db, false, dbcheck.CheckByButton)
	<-done
	if calls != 1 {
		t.Fatalf("the hook runs once, as the check finishes: %d", calls)
	}
	if seen.Running {
		t.Fatalf("the hook runs once the status says finished: %+v", seen)
	}
	if seen.Last == nil || seen.Last == previous || seen.Last.Trigger != dbcheck.CheckByButton {
		t.Fatalf("finished, but the status still holds the previous result: %+v", seen.Last)
	}
	bm.StopChecks()
}
