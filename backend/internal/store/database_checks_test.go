package store

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// The database check's runner (phase 3.6d): what a check finds about the file is written to db_health, cleared by a
// later sound check (damage only the full check found: only by a full one), and damage that couldn't be recorded is
// still said.

// dropTable takes a table out of the fixture's database (damage a check finds); the answer puts it back.
func dropTable(t *testing.T, f *backupFixture, name string) func() {
	t.Helper()
	tables, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	for _, tb := range tables {
		if tb.Name == name {
			mustExec(t, f.db, `DROP TABLE `+name)
			return func() {
				for _, s := range tb.DDL() {
					mustExec(t, f.db, s)
				}
			}
		}
	}
	t.Fatalf("no table %s", name)
	return nil
}

func health(t *testing.T, f *backupFixture) *Health {
	t.Helper()
	h, err := ReadHealth(bg, f.db)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func mustRun(t *testing.T, c *DatabaseChecks, full bool, trigger string) dbcheck.CheckResult {
	t.Helper()
	res, err := c.Run(context.Background(), full, trigger)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestDatabaseChecksRecordDamageAndASoundCheckClearsIt(t *testing.T) {
	f := checkFixture(t)
	c := f.s.Checks()
	put := dropTable(t, f, "trusted_proxies")
	if res := mustRun(t, c, false, dbcheck.CheckAtStart); res.Outcome != dbcheck.CheckDamaged {
		t.Fatalf("outcome %q", res.Outcome)
	}
	if h := health(t, f); h.DamagedAt == 0 || h.DamagedFoundBy != "start-check" {
		t.Fatalf("health %+v: want damage found by the start check", h)
	}
	st, err := c.Status(bg)
	if err != nil || st.Damaged == nil || !st.CleanupHeld || st.Damaged.ByFull {
		t.Fatalf("status %+v, %v: want damaged, clean-ups held", st, err)
	}
	if c.StartNeedsFull(bg) {
		t.Fatal("damage a quick check found makes the start run the full check")
	}
	put()
	mustRun(t, c, false, dbcheck.CheckAfterSave)
	if h := health(t, f); h.DamagedAt != 0 {
		t.Fatalf("a sound check left the damage on record: %+v", h)
	}
	if st, _ := c.Status(bg); st.Damaged != nil || st.CleanupHeld {
		t.Fatalf("status %+v", st)
	}
}

func TestDamageOnlyTheFullCheckFoundIsClearedOnlyByAFullCheck(t *testing.T) {
	f := checkFixture(t)
	c := f.s.Checks()
	if err := RecordDatabaseDamage(bg, f.db, 5, "full-check", "integrity_check: a page is wrong"); err != nil {
		t.Fatal(err)
	}
	if !c.StartNeedsFull(bg) {
		t.Fatal("damage the full check found doesn't make the start run the full check")
	}
	mustRun(t, c, false, dbcheck.CheckAtStart)
	if st, _ := c.Status(bg); st.Damaged == nil || !st.Damaged.ByFull {
		t.Fatalf("a quick check cleared damage only the full check can see: %+v", st)
	}
	mustRun(t, c, true, dbcheck.CheckByButton)
	h := health(t, f)
	if h.DamagedAt != 0 || h.LastFullCheckAt == 0 || h.LastFullCheck != "sound" {
		t.Fatalf("health %+v: want damage cleared and the full check recorded", h)
	}
	if st, _ := c.Status(bg); st.LastFullAt == "" {
		t.Fatal("the status doesn't say when the full check ran")
	}
}

func TestDamageThatCantBeRecordedIsStillSaid(t *testing.T) {
	f := checkFixture(t)
	c := f.s.Checks()
	mustExec(t, f.db, `CREATE TRIGGER no_health BEFORE INSERT ON db_health BEGIN SELECT RAISE(ABORT, 'refused'); END`)
	dropTable(t, f, "trusted_proxies")
	mustRun(t, c, false, dbcheck.CheckAtStart)
	if h := health(t, f); h.DamagedAt != 0 {
		t.Fatalf("the fixture recorded the damage: %+v", h)
	}
	st, err := c.Status(bg)
	if err != nil || st.Damaged == nil || c.Unrecorded() == "" {
		t.Fatalf("status %+v, %v: damage that couldn't be recorded isn't said", st, err)
	}
}

func TestASaveThatPutsTheProblemRightClearsItAtTheNextCheck(t *testing.T) {
	f := checkFixture(t)
	c := f.s.Checks()
	mustExec(t, f.db, `UPDATE link_tiles SET url = NULL WHERE item_id = 'c'`)
	mustRun(t, c, false, dbcheck.CheckAtStart)
	if !c.HasDataProblems() {
		t.Fatal("a problem found isn't on record")
	}
	mustExec(t, f.db, `UPDATE link_tiles SET url = 'https://films.example.com' WHERE item_id = 'c'`)
	mustRun(t, c, false, dbcheck.CheckAfterSave)
	if c.HasDataProblems() || c.Last().Outcome != dbcheck.CheckOK {
		t.Fatalf("last %+v", c.Last())
	}
}

func TestOnlyOneCheckRunsAtATime(t *testing.T) {
	f := checkFixture(t)
	c := f.s.Checks()
	started, done := c.Start(true, dbcheck.CheckByButton)
	again, done2 := c.Start(false, dbcheck.CheckAtStart)
	if !started || again || done != done2 {
		t.Fatalf("started %v, again %v: the second start must join the first", started, again)
	}
	<-done
	if last := c.Last(); last == nil || last.Trigger != dbcheck.CheckByButton || len(last.Parts) != len(dbcheck.CheckParts)+1 {
		t.Fatalf("last %+v", last)
	}
	if st, _ := c.Status(bg); st.Running {
		t.Fatal("still running after it ended")
	}
}

// Damage the quick check after a save finds is recorded as found then, and worded so, never "when
// HOPS started".
func TestDamageTheCheckAfterASaveFindsIsRecordedAsFoundThen(t *testing.T) {
	f := checkFixture(t)
	c := f.s.Checks()
	dropTable(t, f, "trusted_proxies")
	mustRun(t, c, false, dbcheck.CheckAfterSave)
	h := health(t, f)
	if h.DamagedAt == 0 || h.DamagedFoundBy != "save-check" {
		t.Fatalf("health %+v: want damage found by the check after a save", h)
	}
	if got := foundByWords(h.DamagedFoundBy); got != "found by the check after a save" {
		t.Fatalf("%q", got)
	}
}

// What a check couldn't write to the database's record is said on Settings › Database (the status),
// never only logged, and goes once a later check records it.
func TestWhatACheckCouldntRecordIsSaid(t *testing.T) {
	f := checkFixture(t)
	c := f.s.Checks()
	// (a) The full check's time can't be written. Review 3.6d-fixes E3: on the first Check database ever no "Last full
	// check" time is shown, so the words never point at an earlier one; the advice is HOPS's one wording for it (tenet 12).
	const dataFolder = "HOPS records it at the next Check database; if this keeps happening, check that HOPS can use " +
		"its data folder (About HOPS, ⓘ in the top bar, shows where)."
	noTime := "HOPS couldn't record when the latest Check database ran, so no \"Last full check\" time is shown. " +
		"Nothing else is affected. " + dataFolder
	earlier := "HOPS couldn't record when the latest Check database ran, so the \"Last full check\" time shown is an " +
		"earlier one. Nothing else is affected. " + dataFolder
	noFullWrites := func() {
		mustExec(t, f.db, `CREATE TRIGGER no_full_i BEFORE INSERT ON db_health BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
		mustExec(t, f.db, `CREATE TRIGGER no_full_u BEFORE UPDATE ON db_health BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	}
	fullWrites := func() {
		mustExec(t, f.db, `DROP TRIGGER no_full_i`)
		mustExec(t, f.db, `DROP TRIGGER no_full_u`)
	}
	noFullWrites()
	mustRun(t, c, true, dbcheck.CheckByButton)
	st, err := c.Status(bg)
	if err != nil || st.LastFullAt != "" || st.NotRecorded != noTime {
		t.Fatalf("status %+v, %v: first check ever: want %q", st, err, noTime)
	}
	fullWrites()
	mustRun(t, c, true, dbcheck.CheckByButton)
	if st, _ := c.Status(bg); st.NotRecorded != "" || st.LastFullAt == "" {
		t.Fatalf("status %+v: recorded now, so nothing to say", st)
	}
	noFullWrites()
	mustRun(t, c, true, dbcheck.CheckByButton)
	if st, err := c.Status(bg); err != nil || st.LastFullAt == "" || st.NotRecorded != earlier {
		t.Fatalf("status %+v, %v: an earlier time is shown: want %q", st, err, earlier)
	}
	fullWrites()
	mustRun(t, c, true, dbcheck.CheckByButton)
	if st, _ := c.Status(bg); st.NotRecorded != "" {
		t.Fatalf("status %+v: recorded again, so nothing to say", st)
	}
	// (b) A sound check can't take the damage on record away: the red notice may stay, and the page says why.
	if err := RecordDatabaseDamage(bg, f.db, 5, "start-check", "page 3"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, f.db, `CREATE TRIGGER no_clear BEFORE UPDATE ON db_health BEGIN SELECT RAISE(ABORT, 'disk full'); END`)
	mustRun(t, c, false, dbcheck.CheckAfterSave)
	st, _ = c.Status(bg)
	if st.Damaged == nil || st.NotRecorded != clearNotRecordedText {
		t.Fatalf("status %+v: want the damage still on record and why", st)
	}
	mustExec(t, f.db, `DROP TRIGGER no_clear`)
	mustRun(t, c, false, dbcheck.CheckAfterSave)
	if st, _ := c.Status(bg); st.Damaged != nil || st.NotRecorded != "" {
		t.Fatalf("status %+v: cleared now, so nothing to say", st)
	}
	// (c) The record can't be read while clearing: said the same way (the notice may stay).
	f2 := checkFixture(t)
	c2 := f2.s.Checks()
	mustExec(t, f2.db, `ALTER TABLE db_health RENAME COLUMN damage_detail TO detail_gone`) // the record can't be read; every table is there
	mustRun(t, c2, false, dbcheck.CheckAfterSave)
	c2.mu.Lock()
	got := c2.notRecordedLocked(false)
	c2.mu.Unlock()
	if got != clearNotRecordedText {
		t.Fatalf("%q", got)
	}
}

// Review 3.6d-fixes E2: once the checks are stopped (HOPS stopping or restarting), no check starts, not even the one a
// save left waiting for the running check to end; a refused start is nothing to do, never an error.
func TestNoCheckStartsOnceTheChecksAreStopped(t *testing.T) {
	f := checkFixture(t)
	c := f.s.Checks()
	held := make(chan struct{})
	var starts atomic.Int32
	var once sync.Once
	c.SetPartHook(func(ctx context.Context, part string) {
		switch part {
		case dbcheck.PartFile:
			starts.Add(1)
		case dbcheck.PartData:
			once.Do(func() {
				close(held)
				<-ctx.Done() // held until Stop cancels it
			})
		}
	})
	if started, _ := c.Start(true, dbcheck.CheckByButton); !started {
		t.Fatal("the first check didn't start")
	}
	<-held
	c.StartAfter(false, dbcheck.CheckAfterSave) // a save while it runs: the quick check waits for it to end
	c.Stop()
	if n := starts.Load(); n != 1 {
		t.Fatalf("%d checks started: want only the one Stop stopped", n)
	}
	if started, done := c.Start(false, dbcheck.CheckAfterSave); started {
		t.Fatal("a check started after Stop")
	} else {
		<-done // answered at once: nothing to wait for
	}
	c.StartAfter(false, dbcheck.CheckAfterSave)
	if _, err := c.Run(bg, false, dbcheck.CheckAfterSave); err != nil {
		t.Fatalf("Run after Stop: %v, want nothing to do", err)
	}
	if n := starts.Load(); n != 1 {
		t.Fatalf("%d checks started: want none after Stop", n)
	}
	if last := c.Last(); last == nil || last.Trigger != dbcheck.CheckByButton {
		t.Fatalf("last %+v: want the stopped check's result kept", last)
	}
}

// Unrecorded is the damage a check found that db_health couldn't record ("" none).
func (h *DatabaseChecks) Unrecorded() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.unrecorded
}

// A running check says how many parts it has from its first moment: Check database five (the four, then the backups),
// the start and after-save checks four. Never one more than it runs.
func TestARunningCheckCountsTheParts(t *testing.T) {
	if got, want := partsOf(dbcheck.CheckByButton), len(dbcheck.CheckParts)+1; got != want {
		t.Errorf("Check database: %d parts, want %d", got, want)
	}
	for _, trigger := range []string{dbcheck.CheckAtStart, dbcheck.CheckAfterSave} {
		if got, want := partsOf(trigger), len(dbcheck.CheckParts); got != want {
			t.Errorf("%s: %d parts, want %d", trigger, got, want)
		}
	}
}
