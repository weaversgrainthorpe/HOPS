package store

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
)

// The 3.2 Sample once (R3.6c fix round 2, review S9; CHANGELOG 3.2 "A new Sample": "An upgrade adds both once,
// beside your own (as Sample 3.2 and Admin tools 3.2 if those names are taken)"). The upgrade of a released
// form records that the Sample is due, in its transaction; AddSampleIfDue then adds the Sample and Admin tools
// dashboards in a transaction of their own, records it, and raises the sample-added notice naming them.

func sampleNotice(t *testing.T, in *oldInst) (ShownNotice, int) {
	t.Helper()
	ns, err := ListNotices(context.Background(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	var found ShownNotice
	n := 0
	for _, x := range ns {
		if x.Kind == "sample-added" {
			found, n = x, n+1
		}
	}
	return found, n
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
	n, shown := sampleNotice(t, in)
	if shown != 1 || n.Words != `HOPS 3.2 added 2 dashboards that show what's new (`+n.When+`): "Sample" and "Admin tools". `+
		`Change them or delete them on Settings › Dashboards` {
		t.Fatalf("%d notices: %q", shown, n.Words)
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
	n, _ := sampleNotice(t, in)
	if n.Words != `HOPS 3.2 added 2 dashboards that show what's new (`+n.When+`): "Sample 3.2" and "Admin tools". `+
		`"Sample 3.2" has "3.2" in its name because you already had a dashboard with its name or address. `+
		`Change them or delete them on Settings › Dashboards` {
		t.Fatalf("%q", n.Words)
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
