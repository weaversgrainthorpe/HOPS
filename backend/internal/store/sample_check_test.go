package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/sampleplace"
)

// The one Sample check (SampleProblem) is the Sample's own put (putSampleTx) into an empty database in
// memory; the factory reset and the fresh install run it first, so a Sample this build can't put back is refused
// before anything is changed or a backup made, with words saying what is wrong and what to do.

// brokenSample makes the built-in Sample one the save rules refuse (a dashboard name over the longest a save takes:
// the Sample's own checks, sampleplace.SampleDoc, don't look at it) until the test ends.
func brokenSample(t *testing.T) {
	t.Helper()
	old := sampleplace.SampleConfig
	sampleplace.SampleConfig = strings.Replace(old, `"name": "Sample 3.2"`, `"name": "`+strings.Repeat("x", 300)+`"`, 1)
	if sampleplace.SampleConfig == old {
		t.Fatal("the Sample has no dashboard named Sample 3.2 to break")
	}
	t.Cleanup(func() { sampleplace.SampleConfig = old })
	if _, err := sampleplace.SampleDoc(); err != nil {
		t.Fatalf("the broken Sample must still read as a Sample: %v", err)
	}
}

func TestShippedSamplePassesTheOneSampleCheck(t *testing.T) {
	if err := SampleProblem(context.Background(), t.TempDir()); err != nil {
		t.Fatalf("SampleProblem = %v", err)
	}
}

func TestABrokenSampleFailsTheOneSampleCheck(t *testing.T) {
	brokenSample(t)
	err := SampleProblem(context.Background(), t.TempDir())
	if !errors.Is(err, ErrSampleBroken) {
		t.Fatalf("SampleProblem = %v; want ErrSampleBroken", err)
	}
}

// Before b5g the reset made its pinned safety backup and then failed with "Try again; … restart HOPS", which can never
// help: the Sample is the build's.
func TestFactoryResetRefusesABrokenSampleBeforeAnything(t *testing.T) {
	f := resetFixture(t)
	brokenSample(t)
	before := dumpDB(t, f.db)
	_, err := f.s.FactoryReset(context.Background(), FactoryResetOptions{})
	var fail *Failure
	want := "couldn't factory reset: the built-in Sample dashboards in this build can't be put back, so nothing was " +
		"reset. Your own dashboards are unchanged. This is a fault in HOPS, not something you did: please report it in " +
		"About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts)"
	if !errors.As(err, &fail) || fail.What != want {
		t.Fatalf("FactoryReset = %v\nwant %q", err, want)
	}
	if dumpDB(t, f.db) != before {
		t.Fatal("a reset refused for the Sample changed the database")
	}
	if got := backupFilesIn(t, f.s.Dir()); len(got) != 0 {
		t.Fatalf("a reset refused for the Sample made a backup: %v", got)
	}
}

func TestFreshInstallRefusesABrokenSample(t *testing.T) {
	dir, db := freshFolder(t, "")
	brokenSample(t)
	err := FreshInstall(context.Background(), db, dir, "3.2.0", freshNow)
	// What failed and the step said apart, for the can't-start page (review 3.12 W10).
	var fail *UpgradeFailure
	if !errors.As(err, &fail) || fail.What != "HOPS couldn't make its database for a new install: the built-in "+
		"Sample dashboards in this build can't be put in, so nothing was made. This is a fault in HOPS, not something you did" ||
		!strings.HasPrefix(fail.ToDo, "Please report it at ") || fail.Plain() != fail.What+". "+fail.ToDo {
		t.Fatalf("FreshInstall = %#v", err)
	}
	if n := rowsText(t, db, `SELECT name FROM sqlite_master WHERE type = 'table'`); len(n) != 0 {
		t.Fatalf("a refused fresh install made tables: %v", n)
	}
}
