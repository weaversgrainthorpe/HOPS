package store

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Task 4.1b (owner, 2026-12-18, option b): a detector kept for a built-in this release of HOPS doesn't have is said on
// the saved-data line as worth knowing, never as a problem: your changed copy that still applies to scans (by its
// name, with Delete on Settings › Discovery › Detectors if you no longer want it), and one you switched off, which
// does nothing. No released HOPS (2.0.0 to 3.1.0) had a built-in detector this one lacks, so these rows come from an
// edit of the database outside HOPS, or from a later release that drops a built-in (the upgrade keeps your rows).

// insertOldDetectors makes, as an outside edit with sqlite would, a changed copy that is on, a changed copy that is
// off and a switched-off thin row of built-ins this HOPS doesn't have, and a thin row a scan's result points at (HOPS's
// own pointer, not a detector of the admin's: never said).
func insertOldDetectors(t *testing.T, f *backupFixture) {
	t.Helper()
	mustExec(t, f.db, `INSERT INTO detectors (builtin_key, changed, enabled, name, confidence, created_at, updated_at)
VALUES ('core/gone-app', 1, 1, 'Old App', 'high', 1, 1), ('core/gone-two', 1, 0, 'Old Two', 'medium', 1, 1)`)
	mustExec(t, f.db, `INSERT INTO detectors (builtin_key, changed, enabled, created_at, updated_at)
VALUES ('core/gone-three', 0, 0, 1, 1), ('core/gone-four', 0, 1, 1, 1)`)
}

func TestCheckDatabaseSaysBuiltInDetectorsThisHOPSDoesntHaveAsWorthKnowing(t *testing.T) {
	f := checkFixture(t)
	insertOldDetectors(t, f)
	for _, full := range []bool{false, true} {
		res := runCheck(f, full)
		if res.Outcome != dbcheck.CheckOK || res.Count != 0 {
			t.Fatalf("full=%v: outcome %q, findings %+v: a detector kept for a built-in HOPS doesn't have isn't a problem",
				full, res.Outcome, res.Findings)
		}
		c := partOf(t, res, dbcheck.PartData).Counts
		if c == nil {
			t.Fatal("no counts")
		}
		if c.OldDetectorsOn != 1 || strings.Join(c.OldDetectorsOnNames, ",") != "Old App" {
			t.Errorf("full=%v: working copies %d %v: want 1, Old App", full, c.OldDetectorsOn, c.OldDetectorsOnNames)
		}
		if c.OldDetectorsOff != 2 || strings.Join(c.OldDetectorsOffNames, ",") != "Old Two" {
			t.Errorf("full=%v: switched off %d %v: want 2 (the thin row has no name), Old Two", full, c.OldDetectorsOff,
				c.OldDetectorsOffNames)
		}
	}
}

// Built-ins this HOPS has, changed or switched off, are said nowhere: a healthy HOPS's line has nothing extra.
func TestCheckDatabaseSaysNothingOfBuiltInDetectorsThisHOPSHas(t *testing.T) {
	f := checkFixture(t)
	mustExec(t, f.db, `INSERT INTO detectors (builtin_key, changed, enabled, created_at, updated_at) VALUES ('core/pihole', 0, 0, 1, 1)`)
	mustExec(t, f.db, `INSERT INTO detectors (builtin_key, changed, enabled, name, confidence, created_at, updated_at)
VALUES ('core/proxmox', 1, 1, 'My Proxmox', 'high', 1, 1)`)
	res := runCheck(f, false)
	c := partOf(t, res, dbcheck.PartData).Counts
	if res.Outcome != dbcheck.CheckOK || c == nil || c.OldDetectorsOn != 0 || c.OldDetectorsOff != 0 {
		t.Fatalf("outcome %q, counts %+v", res.Outcome, c)
	}
}
