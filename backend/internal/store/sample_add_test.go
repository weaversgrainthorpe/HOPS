package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The 3.2 Sample once (R3.6c fix round 2, review S9; CHANGELOG 3.2 "A new Sample": "An upgrade adds both once,
// beside your own (as Sample 3.2 and Admin tools 3.2 if those names are taken)"). The upgrade of a released
// form records that the Sample is due, in its transaction; AddSampleIfDue then adds the Sample and Admin tools
// dashboards in a transaction of their own, records it, and says so: round 29, a line for each in the newest report
// (the upgrade's, or the restore's), a sample-added notice only when there is no report.

// sampleLines are the words of the report lines naming the dashboards added (of reportKind), and how many
// sample-added notices of their own db has.
func sampleLines(t *testing.T, db *sql.DB, reportKind string) ([]string, int) {
	t.Helper()
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	own := 0
	for _, x := range ns {
		if x.Kind == "sample-added" {
			own++
		}
		if x.Kind != reportKind {
			continue
		}
		for _, it := range x.Items {
			if it.Kind == itemSampleDashboard || it.Kind == itemSampleRenamed {
				lines = append(lines, it.Words)
			}
		}
	}
	return lines, own
}

// sampleLine is the report's line for a dashboard added under its own name.
func sampleLine(name string) string {
	return `Dashboards: HOPS added the dashboard "` + name + `", which shows what's new in HOPS 3.2. To change or delete it: ` +
		`Settings › Dashboards. Nothing else to do`
}

func TestTheUpgradeAddsTheSampleOnce(t *testing.T) {
	shortBudget(t)
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.mustUpgrade()
	before := count(t, in.db, `SELECT count(*) FROM dashboards`)
	names, err := AddSampleIfDue(ctx, in.db, in.dir, oldNow+1)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, "|") != "Sample|Admin tools" {
		t.Fatalf("added %q", names)
	}
	wantRows(t, in.db, `SELECT name || ' ' || path || ' ' || admin_only FROM dashboards WHERE position >= `+strconv.Itoa(before)+` ORDER BY position`,
		"Sample /sample 0", "Admin tools /admin-tools 1")
	if n := count(t, in.db, `SELECT count(*) FROM tabs t JOIN dashboards d ON d.id = t.dashboard_id WHERE d.name = 'Sample'`); n != 5 {
		t.Fatalf("the Sample has %d tabs", n)
	}
	lines, own := sampleLines(t, in.db, upgradeNoticeKind)
	if own != 0 || !slices.Equal(lines, []string{sampleLine("Sample"), sampleLine("Admin tools")}) {
		t.Fatalf("%d notices of their own; the upgrade's report says %q", own, lines)
	}

	// A second start adds nothing, and raises nothing again.
	dashboards := dumpDB(t, in.db)
	again, err := AddSampleIfDue(ctx, in.db, in.dir, oldNow+2)
	if err != nil || len(again) != 0 || dumpDB(t, in.db) != dashboards {
		t.Fatalf("second start: %q %v", again, err)
	}
	// Deleted by the admin, it never comes back.
	mustExec(t, in.db, `DELETE FROM dashboards WHERE name IN ('Sample', 'Admin tools')`)
	if again, err := AddSampleIfDue(ctx, in.db, in.dir, oldNow+3); err != nil || len(again) != 0 {
		t.Fatalf("after a delete: %q %v", again, err)
	}
}

// Names and addresses taken: "Sample 3.2" at /sample-3-2 (the old path's one rule), and the notice says why.
func TestTheSampleIsAddedBesideDashboardsWithItsNames(t *testing.T) {
	shortBudget(t)
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.mustUpgrade()
	mustExec(t, in.db, `UPDATE dashboards SET name = 'sample' WHERE position = 0`)
	names, err := AddSampleIfDue(ctx, in.db, in.dir, oldNow+1)
	if err != nil || strings.Join(names, "|") != "Sample 3.2|Admin tools" {
		t.Fatalf("added %q: %v", names, err)
	}
	wantRows(t, in.db, `SELECT path FROM dashboards WHERE name = 'Sample 3.2'`, "/sample-3-2")
	lines, own := sampleLines(t, in.db, upgradeNoticeKind)
	if want := []string{`Dashboards: HOPS added the dashboard "Sample 3.2", which shows what's new in HOPS 3.2. It has "3.2" ` +
		`in its name because you already had a dashboard with its name or address. To change or delete it: Settings › ` +
		`Dashboards. Nothing else to do`, sampleLine("Admin tools")}; own != 0 || !slices.Equal(lines, want) {
		t.Fatalf("%d notices of their own; the upgrade's report says %q", own, lines)
	}
}

// Data a 3.2 build made already has the Sample (a fresh install is seeded with it; a 3.2 build added it once at its
// first start), and a new install's tables have no upgrade: nothing is due, nothing is added.
func TestNoSampleIsAddedWhenNoneIsDue(t *testing.T) {
	shortBudget(t)
	ctx := context.Background()
	in := oldInstall(t, "3.2-dev", "configdoc/testdata/v3_full_fields.json")
	in.mustUpgrade()
	if names, err := AddSampleIfDue(ctx, in.db, in.dir, oldNow+1); err != nil || len(names) != 0 {
		t.Fatalf("3.2-dev data: %q %v", names, err)
	}
	db := created(t)
	if names, err := AddSampleIfDue(ctx, db, t.TempDir(), oldNow+1); err != nil || len(names) != 0 {
		t.Fatalf("new tables: %q %v", names, err)
	}
}

// A failure adds nothing (no dashboard, no record, no notice), says why, and the next start tries again.
func TestASampleThatCantBeAddedIsTriedAgain(t *testing.T) {
	shortBudget(t)
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.mustUpgrade()
	before := dumpDB(t, in.db)
	mustExec(t, in.db, `CREATE TRIGGER refuse_dashboards BEFORE INSERT ON dashboards BEGIN SELECT RAISE(ABORT, 'disk on fire'); END`)
	names, err := AddSampleIfDue(ctx, in.db, in.dir, oldNow+1)
	var f *Failure
	if err == nil || len(names) != 0 || !errors.As(err, &f) || !strings.HasPrefix(f.Plain(), "HOPS couldn't add its Sample dashboards") {
		t.Fatalf("added %q: %v", names, err)
	}
	mustExec(t, in.db, `DROP TRIGGER refuse_dashboards`)
	if dumpDB(t, in.db) != before {
		t.Fatal("a failed add changed something")
	}
	if names, err := AddSampleIfDue(ctx, in.db, in.dir, oldNow+2); err != nil || len(names) != 2 {
		t.Fatalf("the next start: %q %v", names, err)
	}
}

// Review R3 (round 3; USER_GUIDE "Upgrading to 3.2": "If you delete them, they don't come back, unless you restore a
// backup made before 3.2: the first start on that data adds them again"). Today's data had the Sample added and
// deleted; a restore of a 3.1 backup converts it, so the first start on the restored data adds both once, and says so.
func TestRestoringABackupFromBefore32AddsTheSampleAgain(t *testing.T) {
	shortBudget(t)
	f := newBackupFixture(t)
	ctx := context.Background()
	// Today's data: the Sample was added once, then deleted by the admin.
	if _, err := MarkDoneOnce(ctx, f.db, onceSampleDue, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := MarkDoneOnce(ctx, f.db, onceSampleAdded, 2); err != nil {
		t.Fatal(err)
	}
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	_ = in.db.Close()
	raw, err := os.ReadFile(in.path("hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
	if err != nil {
		t.Fatalf("AddFromFile: %v", err)
	}
	if _, err := f.s.StageRestore(ctx, added.Backup.FileName, newHash); err != nil {
		t.Fatal(err)
	}
	if applied, err := ApplyRestore(ctx, f.dir, "3.2.0", unreached); err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	live := openLiveDB(t, f.dir)
	names, err := AddSampleIfDue(ctx, live, f.dir, f.now)
	if err != nil || strings.Join(names, "|") != "Sample|Admin tools" {
		t.Fatalf("the first start on the restored data added %q (%v)", names, err)
	}
	if n := count(t, live, `SELECT count(*) FROM dashboards WHERE name IN ('Sample', 'Admin tools')`); n != 2 {
		t.Fatalf("%d of the two dashboards", n)
	}
	// Said in the restore's one report (round 29).
	if lines, own := sampleLines(t, live, RestoreReportKind); own != 0 || !slices.Equal(lines, []string{sampleLine("Sample"), sampleLine("Admin tools")}) {
		t.Fatalf("%d sample-added notices of their own; the restore's report says %q", own, lines)
	}
	// The next start adds nothing more.
	if again, err := AddSampleIfDue(ctx, live, f.dir, f.now+1); err != nil || len(again) != 0 {
		t.Fatalf("the next start: %q %v", again, err)
	}
}
