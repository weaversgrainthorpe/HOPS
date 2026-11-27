package database

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Task 178: each check says what it checked, part by part: the database file
// (its size, and whether the whole file was read), HOPS's tables, the links
// between records and the saved data (its counts), each with its own result.
// A part that didn't run is "couldn't check" with its reason, never "ok" and
// never left out.

func partOf(t *testing.T, res CheckResult, name string) CheckPart {
	t.Helper()
	for _, p := range res.Parts {
		if p.Part == name {
			return p
		}
	}
	t.Fatalf("no %q part in %+v", name, res.Parts)
	return CheckPart{}
}

// countingChecker is a data checker that reports the counts it was given.
func countingChecker(c DataCounts, err error) DataChecker {
	return func(_ context.Context, _ CheckQuerier, _ func(CheckFinding), counts *DataCounts) error {
		*counts = c
		return err
	}
}

func TestCheckParts_SoundFullCheckSaysEveryPartWithItsCounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	bm.SetDataChecker(countingChecker(DataCounts{Read: true, DashboardsTotal: 3, Dashboards: 3, Tabs: 14, Folders: 38, Tiles: 139, Notes: 11, Pictures: 240}, nil))
	res := bm.CheckDatabase(context.Background(), db, true, CheckByButton)
	if res.Outcome != CheckOK {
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
		if p.State != PartOK || p.Problems != 0 || p.Reason != "" {
			t.Errorf("%s: want ok with no reason: %+v", p.Part, p)
		}
	}
	file := partOf(t, res, PartFile)
	if file.SizeBytes == nil || *file.SizeBytes <= 0 {
		t.Errorf("the file's size: %+v", file)
	}
	tables := partOf(t, res, PartTables)
	if tables.Required == nil || *tables.Required != len(requiredTables) || tables.RequiredFound == nil || *tables.RequiredFound != len(requiredTables) ||
		tables.InFile == nil || *tables.InFile < len(requiredTables) {
		t.Errorf("tables: %+v", tables)
	}
	links := partOf(t, res, PartLinks)
	if links.LinkKinds == nil || *links.LinkKinds < 1 {
		t.Errorf("links: the kinds of link checked must be counted (icons → icon categories is one): %+v", links)
	}
	data := partOf(t, res, PartData)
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
	bm.SetDataChecker(countingChecker(DataCounts{Read: true, DashboardsTotal: 1, Dashboards: 1}, nil))
	res := bm.CheckDatabase(context.Background(), db, false, CheckAtStart)
	if l := partOf(t, res, PartLinks); l.State != PartProblems || l.Problems != 1 {
		t.Fatalf("links: %+v", l)
	}
	for _, name := range []string{PartFile, PartTables, PartData} {
		if p := partOf(t, res, name); p.State != PartOK {
			t.Errorf("%s: %+v", name, p)
		}
	}
}

func TestCheckParts_DamagedFileSkipsTheRestOrRunsThemInFull(t *testing.T) {
	dir := t.TempDir()
	path := damagedCopy(t, dir)
	db := openPlain(t, path)
	bm := NewBackupManager(path)
	bm.SetDataChecker(countingChecker(DataCounts{Read: true}, nil))
	quick := bm.CheckDatabase(context.Background(), db, false, CheckAtStart)
	if f := partOf(t, quick, PartFile); f.State != PartProblems || !f.Damaged || f.Problems != 1 {
		t.Fatalf("file: %+v", f)
	}
	for _, name := range []string{PartTables, PartLinks, PartData} {
		if p := partOf(t, quick, name); p.State != PartSkipped {
			t.Errorf("quick, %s: not checked because the file is damaged: %+v", name, p)
		}
	}
	full := bm.CheckDatabase(context.Background(), db, true, CheckByButton)
	if f := partOf(t, full, PartFile); f.State != PartProblems || !f.Damaged {
		t.Fatalf("full, file: %+v", f)
	}
	if p := partOf(t, full, PartTables); p.State != PartSkipped {
		t.Errorf("full, tables: not checked because the file is damaged: %+v", p)
	}
	for _, name := range []string{PartLinks, PartData} {
		if p := partOf(t, full, name); p.State == PartSkipped || p.State == "" {
			t.Errorf("full, %s: the full check runs it: %+v", name, p)
		}
	}
}

func TestCheckParts_TimeoutIsCouldntCheckWithItsReason(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	bm.SetDataChecker(countingChecker(DataCounts{Read: true}, nil))
	old := BackupCheckTimeout
	BackupCheckTimeout = time.Nanosecond
	t.Cleanup(func() { BackupCheckTimeout = old })
	res := bm.CheckDatabase(context.Background(), db, false, CheckBeforeBackup)
	if f := partOf(t, res, PartFile); f.State != PartCouldnt || !strings.Contains(f.Reason, "didn't finish within") {
		t.Fatalf("file: %+v", f)
	}
	for _, p := range res.Parts {
		if p.State == PartOK {
			t.Errorf("%s: never ok when it didn't run: %+v", p.Part, p)
		}
		if p.State == PartCouldnt && p.Reason == "" {
			t.Errorf("%s: couldn't check always says why: %+v", p.Part, p)
		}
	}
}

func TestCheckParts_DataStoppedPartwaySaysHowFarItGot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	bm.SetDataChecker(countingChecker(DataCounts{Read: true, DashboardsTotal: 3, Dashboards: 2, Tabs: 5},
		&PlainCheckError{Words: "HOPS couldn't read its list of backgrounds"}))
	res := bm.CheckDatabase(context.Background(), db, false, CheckAtStart)
	d := partOf(t, res, PartData)
	if d.State != PartCouldnt || d.Reason != "HOPS couldn't read its list of backgrounds" || d.Counts == nil || d.Counts.Dashboards != 2 || d.Counts.DashboardsTotal != 3 {
		t.Fatalf("data: %+v %+v", d, d.Counts)
	}
	if f := partOf(t, res, PartFile); f.State != PartOK {
		t.Errorf("the other parts as they were: %+v", f)
	}
}

func TestCheckParts_NoDataCheckerIsCouldntCheckNeverLeftOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	res := bm.CheckDatabase(context.Background(), db, false, CheckBeforeBackup)
	d := partOf(t, res, PartData)
	if d.State != PartCouldnt || d.Reason != "HOPS was still starting" {
		t.Fatalf("data: %+v", d)
	}
}

func TestCheckParts_UnreadDocumentHasNoCounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	bm.SetDataChecker(func(_ context.Context, _ CheckQuerier, emit func(CheckFinding), _ *DataCounts) error {
		emit(CheckFinding{Kind: FindingData, Text: "HOPS's saved dashboards can't be read."})
		return nil
	})
	res := bm.CheckDatabase(context.Background(), db, false, CheckAtStart)
	d := partOf(t, res, PartData)
	if d.State != PartProblems || d.Problems != 1 || d.Counts != nil {
		t.Fatalf("data: counts only when the document was read: %+v", d)
	}
}

// While Check database runs, its status says which part it is on, and of how many.
func TestCheckStatus_RunningSaysThePart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hops.db")
	db := openDB(t, path)
	bm := NewBackupManager(path)
	reached, release := make(chan struct{}), make(chan struct{})
	bm.SetDataChecker(func(_ context.Context, _ CheckQuerier, _ func(CheckFinding), counts *DataCounts) error {
		close(reached)
		<-release
		counts.Read = true
		return nil
	})
	started, done := bm.StartCheck(db, true, CheckByButton)
	if !started {
		t.Fatal("not started")
	}
	<-reached
	st := bm.CheckStatus()
	if !st.Running || st.RunningPart != 4 || st.RunningParts != 6 || st.RunningPartName != PartData { // Check database checks the outside pictures and the backups too: a fifth and sixth part (Tasks 195, 187)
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
	_, done2 := bm2.StartCheck(db, false, CheckAtStart)
	if st := bm2.CheckStatus(); st.Running && (st.RunningParts != 3 || st.RunningPart < 1) {
		t.Fatalf("three parts without the data checker: %+v", st)
	}
	<-done2
	bm2.StopChecks()
}

// Review 1, finding 1: a read of the table list that fails with an error SQLite calls damage is damage
// found by an error: no count of missing tables is made up.
func TestCheckParts_TablesDamageByErrorHasNoMissingCount(t *testing.T) {
	var res CheckResult
	c := &checkRun{ctx: context.Background(), res: &res}
	tables := &CheckPart{Part: PartTables, State: PartOK}
	c.partFailed(tables, partFile, errors.New("database disk image is malformed"))
	if tables.State != PartProblems || !tables.Damaged || !tables.Stopped || tables.RequiredFound != nil {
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
	res := bm.CheckDatabase(context.Background(), db, true, CheckByButton)
	f := partOf(t, res, PartFile)
	if res.Physical != "damaged" || f.State != PartProblems || !f.Damaged || !f.Stopped {
		t.Fatalf("the read stopped at the damage: %+v (physical %q)", f, res.Physical)
	}
	// A page of junk over a table: SQLite stops there too, with the quick check and the full one.
	dpath := damagedCopy(t, t.TempDir())
	for _, full := range []bool{false, true} {
		dres := bm.CheckDatabase(context.Background(), openPlain(t, dpath), full, CheckByButton)
		if df := partOf(t, dres, PartFile); !df.Damaged || !df.Stopped {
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
	bm.RecordCheck(CheckResult{Outcome: CheckOK, Physical: "sound", Trigger: CheckAtStart, CheckedAt: time.Now().UTC()})
	previous := bm.CheckStatus().Last
	var seen CheckStatus
	calls := 0
	checkFinishedHook = func() {
		calls++
		seen = bm.CheckStatus()
	}
	t.Cleanup(func() { checkFinishedHook = nil })
	_, done := bm.StartCheck(db, false, CheckByButton)
	<-done
	if calls != 1 {
		t.Fatalf("the hook runs once, as the check finishes: %d", calls)
	}
	if seen.Running {
		t.Fatalf("the hook runs once the status says finished: %+v", seen)
	}
	if seen.Last == nil || seen.Last == previous || seen.Last.Trigger != CheckByButton {
		t.Fatalf("finished, but the status still holds the previous result: %+v", seen.Last)
	}
	bm.StopChecks()
}
