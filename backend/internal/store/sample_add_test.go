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
			if sampleItemKinds[it.Kind] {
				lines = append(lines, it.Words)
			}
		}
	}
	return lines, own
}

// bothAdded is the report's one line for the two dashboards added under their own names (owner, 2026-12-09: "talk
// about them in the same sentence rather than as 2 independent things"; Admin tools described truly).
const bothAdded = `Dashboards: HOPS added 2 dashboards: "Sample 3.2", a tour of what HOPS 3.2.0 can do, and "Admin tools 3.2", ` +
	`which only you see when signed in. To change or delete them: Settings › Dashboards. Nothing else to do`

func TestTheUpgradeAddsTheSampleOnce(t *testing.T) {
	testClock(t)
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.mustUpgrade()
	before := count(t, in.db, `SELECT count(*) FROM dashboards`)
	names, err := AddSampleIfDue(ctx, in.db, in.dir, oldNow+1)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, "|") != "Sample 3.2|Admin tools 3.2" {
		t.Fatalf("added %q", names)
	}
	wantRows(t, in.db, `SELECT name || ' ' || path || ' ' || admin_only FROM dashboards WHERE position >= `+strconv.Itoa(before)+` ORDER BY position`,
		"Sample 3.2 /sample-3-2 0", "Admin tools 3.2 /admin-tools-3-2 1")
	if n := count(t, in.db, `SELECT count(*) FROM tabs t JOIN dashboards d ON d.id = t.dashboard_id WHERE d.name = 'Sample 3.2'`); n != 5 {
		t.Fatalf("the Sample has %d tabs", n)
	}
	lines, own := sampleLines(t, in.db, upgradeNoticeKind)
	if own != 0 || !slices.Equal(lines, []string{bothAdded}) {
		t.Fatalf("%d notices of their own; the upgrade's report says %q", own, lines)
	}

	// A second start adds nothing, and raises nothing again.
	dashboards := dumpDB(t, in.db)
	again, err := AddSampleIfDue(ctx, in.db, in.dir, oldNow+2)
	if err != nil || len(again) != 0 || dumpDB(t, in.db) != dashboards {
		t.Fatalf("second start: %q %v", again, err)
	}
	// Deleted by the admin, it never comes back.
	mustExec(t, in.db, `DELETE FROM dashboards WHERE name IN ('Sample 3.2', 'Admin tools 3.2')`)
	if again, err := AddSampleIfDue(ctx, in.db, in.dir, oldNow+3); err != nil || len(again) != 0 {
		t.Fatalf("after a delete: %q %v", again, err)
	}
}

// Names and addresses taken: the existing next-free rule gives "Sample 3.2 (2)" at /sample-3-2-2, and the one line says
// why (owner, 2026-12-09: the clash rule kept, its words adjusted).
func TestTheSampleIsAddedBesideDashboardsWithItsNames(t *testing.T) {
	testClock(t)
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.mustUpgrade()
	mustExec(t, in.db, `UPDATE dashboards SET name = 'sample 3.2' WHERE position = 0`)
	names, err := AddSampleIfDue(ctx, in.db, in.dir, oldNow+1)
	if err != nil || strings.Join(names, "|") != "Sample 3.2 (2)|Admin tools 3.2" {
		t.Fatalf("added %q: %v", names, err)
	}
	wantRows(t, in.db, `SELECT path FROM dashboards WHERE name = 'Sample 3.2 (2)'`, "/sample-3-2-2")
	wantRows(t, in.db, `SELECT path FROM dashboards WHERE name = 'Admin tools 3.2'`, "/admin-tools-3-2")
	lines, own := sampleLines(t, in.db, upgradeNoticeKind)
	if want := []string{`Dashboards: HOPS added 2 dashboards: "Sample 3.2 (2)", a tour of what HOPS 3.2.0 can do, and "Admin ` +
		`tools 3.2", which only you see when signed in. You already had a dashboard called "Sample 3.2" or at its address, ` +
		`so the new one is "Sample 3.2 (2)". To change or delete them: Settings › Dashboards. Nothing else to do`}; own != 0 ||
		!slices.Equal(lines, want) {
		t.Fatalf("%d notices of their own; the upgrade's report says %q", own, lines)
	}
}

// The line's other forms: one dashboard alone, both renamed, and the notice of its own (no report to say it in).
func TestTheSampleLineForms(t *testing.T) {
	one := []NoticeItem{{Subject: "Admin tools 3.2", Kind: itemAdminTools}}
	if got, want := sampleAddedLine(one), `Dashboards: HOPS added the dashboard "Admin tools 3.2", which only you see when `+
		`signed in. To change or delete it: Settings › Dashboards. Nothing else to do`; got != want {
		t.Errorf("one:\n got %q\nwant %q", got, want)
	}
	both := []NoticeItem{{Subject: "Sample 3.2 (2)", Kind: itemSampleRenamed}, {Subject: "Admin tools 3.2 (3)", Kind: itemAdminToolsRenamed}}
	if got, want := sampleAddedLine(both), `Dashboards: HOPS added 2 dashboards: "Sample 3.2 (2)", a tour of what HOPS 3.2.0 can `+
		`do, and "Admin tools 3.2 (3)", which only you see when signed in. You already had dashboards called "Sample 3.2" `+
		`and "Admin tools 3.2" or at their addresses, so the new ones are "Sample 3.2 (2)" and "Admin tools 3.2 (3)". To `+
		`change or delete them: Settings › Dashboards. Nothing else to do`; got != want {
		t.Errorf("both renamed:\n got %q\nwant %q", got, want)
	}
	n := Shown(NewNotice{Kind: "sample-added", Items: []NoticeItem{{Subject: "Sample 3.2", Kind: itemSampleDashboard},
		{Subject: "Admin tools 3.2", Kind: itemAdminTools}}})
	if want := `HOPS added 2 dashboards: "Sample 3.2", a tour of what HOPS 3.2.0 can do, and "Admin tools 3.2", which only ` +
		`you see when signed in. To change or delete them: Settings › Dashboards. Nothing else to do`; n.Words != want {
		t.Errorf("notice of its own:\n got %q\nwant %q", n.Words, want)
	}
}

// A new install's tables have no upgrade: nothing is due, nothing is added.
func TestNoSampleIsAddedWhenNoneIsDue(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	if names, err := AddSampleIfDue(ctx, db, t.TempDir(), oldNow+1); err != nil || len(names) != 0 {
		t.Fatalf("new tables: %q %v", names, err)
	}
}

// A failure adds nothing (no dashboard, no record, no notice), says why, and the next start tries again.
func TestASampleThatCantBeAddedIsTriedAgain(t *testing.T) {
	testClock(t)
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

// Task 5.B1b, S9 (the controller's ruling, 2026-12-22): "once" is once per HOPS. A restore of a backup made before 3.2
// converts it, and its first start adds the Sample only when this HOPS never had it; the restore's report doesn't
// claim it otherwise.
func TestRestoringABackupFromBefore32AddsTheSampleOnlyToAHOPSThatNeverHadIt(t *testing.T) {
	for _, c := range []struct {
		name       string
		due, added bool
		want       string
	}{
		{"added by the upgrade, and deleted since", true, true, ""},
		{"there from the start (a new install), and deleted since", false, false, ""},
		{"due, and not added yet", true, false, "Sample 3.2|Admin tools 3.2"},
	} {
		t.Run(c.name, func(t *testing.T) { restoreFromBefore32(t, c.due, c.added, c.want) })
	}
}

func restoreFromBefore32(t *testing.T, due, added bool, want string) {
	testClock(t)
	f := newBackupFixture(t)
	ctx := context.Background()
	mustExec(t, f.db, `DELETE FROM once_done WHERE name IN (?, ?)`, onceSampleDue, onceSampleAdded)
	for name, on := range map[string]bool{onceSampleDue: due, onceSampleAdded: added} {
		if on {
			if _, err := MarkDoneOnce(ctx, f.db, name, 2); err != nil {
				t.Fatal(err)
			}
		}
	}
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	_ = in.db.Close()
	raw, err := os.ReadFile(in.path("hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	file, err := f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
	if err != nil {
		t.Fatalf("AddFromFile: %v", err)
	}
	if _, err := f.s.StageRestore(ctx, file.Backup.FileName, newHash); err != nil {
		t.Fatal(err)
	}
	if applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached); err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	live := openLiveDB(t, f.dir)
	names, err := AddSampleIfDue(ctx, live, f.dir, f.now)
	if err != nil || strings.Join(names, "|") != want {
		t.Fatalf("the first start on the restored data added %q (%v), want %q", names, err, want)
	}
	wantN, wantLines := 0, []string(nil)
	if want != "" {
		wantN, wantLines = 2, []string{bothAdded}
	}
	if n := count(t, live, `SELECT count(*) FROM dashboards WHERE name IN ('Sample 3.2', 'Admin tools 3.2')`); n != wantN {
		t.Fatalf("%d of the two dashboards, want %d", n, wantN)
	}
	// Said in the restore's one report (round 29), or not at all.
	if lines, own := sampleLines(t, live, RestoreReportKind); own != 0 || !slices.Equal(lines, wantLines) {
		t.Fatalf("%d sample-added notices of their own; the restore's report says %q", own, lines)
	}
	// The next start adds nothing more.
	if again, err := AddSampleIfDue(ctx, live, f.dir, f.now+1); err != nil || len(again) != 0 {
		t.Fatalf("the next start: %q %v", again, err)
	}
}
