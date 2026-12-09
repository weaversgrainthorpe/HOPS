package store

import (
	"context"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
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

func mustRun(t *testing.T, c *DatabaseChecks, full bool, trigger string) database.CheckResult {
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
	if res := mustRun(t, c, false, database.CheckAtStart); res.Outcome != database.CheckDamaged {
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
	mustRun(t, c, false, database.CheckAfterSave)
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
	mustRun(t, c, false, database.CheckAtStart)
	if st, _ := c.Status(bg); st.Damaged == nil || !st.Damaged.ByFull {
		t.Fatalf("a quick check cleared damage only the full check can see: %+v", st)
	}
	mustRun(t, c, true, database.CheckByButton)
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
	mustRun(t, c, false, database.CheckAtStart)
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
	mustRun(t, c, false, database.CheckAtStart)
	if !c.HasDataProblems() {
		t.Fatal("a problem found isn't on record")
	}
	mustExec(t, f.db, `UPDATE link_tiles SET url = 'https://films.example.com' WHERE item_id = 'c'`)
	mustRun(t, c, false, database.CheckAfterSave)
	if c.HasDataProblems() || c.Last().Outcome != database.CheckOK {
		t.Fatalf("last %+v", c.Last())
	}
}

func TestOnlyOneCheckRunsAtATime(t *testing.T) {
	f := checkFixture(t)
	c := f.s.Checks()
	started, done := c.Start(true, database.CheckByButton)
	again, done2 := c.Start(false, database.CheckAtStart)
	if !started || again || done != done2 {
		t.Fatalf("started %v, again %v: the second start must join the first", started, again)
	}
	<-done
	if last := c.Last(); last == nil || last.Trigger != database.CheckByButton || len(last.Parts) != len(database.CheckParts)+2 {
		t.Fatalf("last %+v", last)
	}
	if st, _ := c.Status(bg); st.Running {
		t.Fatal("still running after it ended")
	}
}
