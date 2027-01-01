package store

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

// Round 29 (owner, 2026-12-08, "One report, not many banners"): "if upgrading all upgrade issues are reported on one
// post upgrade and written to a file. similar with imports - too much information means none will be looked at!" A
// restore says what it did in ONE notice, its report: what was converted, changed or lost and where, and the pictures
// made plain (owner "a": "those pictures become the plain icon/background, and HOPS lists which tiles/dashboards were
// affected and logs it").

// reportOf is the one notice of kind in db, and how many there are.
func reportOf(t *testing.T, ns []ShownNotice, kind string) (ShownNotice, int) {
	t.Helper()
	var found ShownNotice
	n := 0
	for _, x := range ns {
		if x.Kind == kind {
			found, n = x, n+1
		}
	}
	return found, n
}

func TestARestoreSaysWhatItDidInOneReport(t *testing.T) {
	f := newCarryFiles(t)
	// The backup's tile uses the icon whose picture isn't there (sha3, "Gone icon").
	staged := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	mustExec(t, staged, `UPDATE items SET icon_choice = 'icon', icon_id = 2 WHERE id = 'l1'`)
	closeDB(t, staged)
	mustCarry(t, f)
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	r, n := reportOf(t, ns, RestoreReportKind)
	if n != 1 {
		t.Fatalf("%d restore reports, want 1", n)
	}
	// Folded into it, never notices of their own: the damage the database before had, the pictures.
	for _, k := range []string{"damaged-before-restore", "pictures-missing", "restore-facts-lost", "pictures-removed", "restore-backgrounds-kept"} {
		if _, c := reportOf(t, ns, k); c != 0 {
			t.Errorf("a %s notice of its own beside the report", k)
		}
	}
	var lines []string
	for _, it := range r.Items {
		lines = append(lines, it.Words)
	}
	all := strings.Join(lines, "\n")
	// Fix round 30 (R29-1): in the upgrade's words; review r30, R30-6: naming which of your icons it used.
	want := `Dashboard "Home", tab "Home": the tile "Plex" used your icon "Gone icon", whose picture HOPS couldn't find among its ` +
		`files, so it was removed and HOPS now shows its plain icon`
	if !strings.Contains(all, want) {
		t.Errorf("the report doesn't name the tile made plain:\n%s", all)
	}
	if !strings.Contains(all, "The database HOPS had before the restore was damaged") {
		t.Errorf("the report doesn't hold the damage the database before had:\n%s", all)
	}
	if r.LookAt != 4 {
		t.Errorf("%d lines to look at, want 4 (the tile, the icon removed from Settings › Icons, and the 2 computers)", r.LookAt)
	}
	// The tile shows the plain icon now: its icon is cleared, and the icon whose picture was missing is gone.
	wantRows(t, db, `SELECT coalesce(icon_id, 0) FROM items WHERE id = 'l1'`, "0")
	wantRows(t, db, `SELECT name FROM icons ORDER BY id`, "Old icon")
}

func TestARestoreWithNothingToSayStillHasItsReport(t *testing.T) {
	f := newCarryFiles(t)
	live := openFile(t, f.live, "")
	mustExec(t, live, `DELETE FROM db_health; DELETE FROM helpers`)
	closeDB(t, live)
	staged := openFile(t, f.staged, "")
	mustExec(t, staged, `DELETE FROM icons WHERE id = 2; DELETE FROM helper_move_keys; DELETE FROM helpers`)
	closeDB(t, staged)
	mustCarry(t, f)
	db := openFile(t, f.staged, "")
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	r, n := reportOf(t, ns, RestoreReportKind)
	if n != 1 || len(r.Items) != 0 {
		t.Fatalf("%d reports, items %+v; want one with nothing in it", n, r.Items)
	}
	if !strings.Contains(r.Words, "nothing for you to do") {
		t.Errorf("words %q", r.Words)
	}
}

// Task 5.A8c (U3): the restore's report names the backup that came back, by when it was made (as Settings › Backups
// names it, with its seconds) and the change it was made before, never only the moment of the restore.
func TestARestoresReportNamesTheBackupThatCameBack(t *testing.T) {
	for _, c := range []struct {
		name   string
		madeAt int64
		want   string
	}{
		{"before a save", 200, `HOPS restored the backup from ` + BackupMomentMark + ` (Before saving "Home") on ` + MomentMark + `: `},
		{"no label", 100, `HOPS restored the backup from ` + BackupMomentMark + ` on ` + MomentMark + `: `},
		{"time not known", 0, `HOPS restored a backup (` + MomentMark + `): `},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newCarryFiles(t)
			if c.madeAt != 0 {
				live := openFile(t, f.live, "")
				mustExec(t, live, `INSERT INTO once_done (name, done_at) VALUES ('`+onceRestoreStaged+`', `+strconv.FormatInt(c.madeAt, 10)+`)`)
				closeDB(t, live)
			}
			mustCarry(t, f)
			db := openFile(t, f.staged, "")
			ns, err := ListNotices(context.Background(), db)
			if err != nil {
				t.Fatal(err)
			}
			r, n := reportOf(t, ns, RestoreReportKind)
			if n != 1 {
				t.Fatalf("%d restore reports, want 1", n)
			}
			if !strings.HasPrefix(r.Words, c.want) {
				t.Errorf("words %q, want them to start %q", r.Words, c.want)
			}
			if c.madeAt != 0 && r.AboutAt != c.madeAt {
				t.Errorf("about %d, want the backup's made-at %d", r.AboutAt, c.madeAt)
			}
		})
	}
}

// The upgrade's words (the brief's example): "HOPS upgraded your data to 3.2.0 (7 Dec 2026, 17:53): 3 things to look
// at."; and nothing to look at is said, never an empty count.
func TestTheReportsLeadSaysHowManyThingsToLookAt(t *testing.T) {
	for _, c := range []struct {
		kind, subject string
		lookAt        int
		want          string
	}{
		{UpgradeNoticeKind, "3.2.0", 3, "HOPS upgraded your data to 3.2.0 ({when}): 3 things to look at"},
		{UpgradeNoticeKind, "3.2.0", 1, "HOPS upgraded your data to 3.2.0 ({when}): 1 thing to look at"},
		{UpgradeNoticeKind, "3.2.0", 0, "HOPS upgraded your data to 3.2.0 ({when}): nothing for you to do"},
		{RestoreReportKind, "", 2, "HOPS restored a backup ({when}): 2 things to look at"},
		{RestoreReportKind, "", 0, "HOPS restored a backup ({when}): nothing for you to do"},
	} {
		if got := ReportWords(RestoreReportKind, `saving "Home"`, MomentMark, BackupMomentMark, 0); got !=
			`HOPS restored the backup from {backup made} (Before saving "Home") on {when}: nothing for you to do` {
			t.Errorf("a restore naming its backup: %q", got)
		}
		if got := ReportWords(c.kind, c.subject, MomentMark, "", c.lookAt); got != c.want {
			t.Errorf("%s %d: %q, want %q", c.kind, c.lookAt, got, c.want)
		}
	}
}

// The reports folder is HOPS's own (round 29): a data folder that holds it (an earlier upgrade's report, HOPS 3.1's
// data put back under it) never lists it as a file HOPS doesn't know.
func TestTheReportsFolderIsOneHOPSKnows(t *testing.T) {
	o := newOldFolder(t)
	o.put(ReportsFolder+"/hops-upgrade-report-2026-12-08-175302.txt", []byte("HOPS upgraded your data to 3.2.0"))
	run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
	if got := run.of(ChangeFileNotCarried); len(got) != 0 {
		t.Fatalf("listed: %s", run.words(ChangeFileNotCarried))
	}
}
