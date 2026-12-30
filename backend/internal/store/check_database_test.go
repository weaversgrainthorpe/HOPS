package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Check database on the new tables (phase 3.6d): sound data says "no problems" with what it walked; each kind of
// problem is one finding that says what and where; what couldn't be checked is said, never "no problems".

// checkFixture is the backup fixture with one dashboard saved (two tabs, a folder holding a note and a link).
func checkFixture(t *testing.T) *backupFixture {
	t.Helper()
	f := newBackupFixture(t)
	d := &Dashboard{ID: "d", Name: "Home", Path: "/home", NewItemSize: "small",
		Tabs: []*Tab{
			{ID: "t1", Name: "One", Items: []*Item{
				{ID: "a", Kind: KindLink, Name: "Router", Placement: &Placement{X: 0, Y: 0}, Look: Look{Icon: fixtureIconRef(t, f)},
					Link: &Link{URL: "https://router.example.com"}},
				{ID: "f", Kind: KindFolder, Name: "Media", Placement: &Placement{X: 8, Y: 0, W: 14, H: 14},
					Folder: &Folder{Open: true, ShowTitle: true, Items: []*Item{
						{ID: "n", Kind: KindNote, Name: "N", Note: &Note{Shape: "pinned", Pin: "round", PinAt: "left"}},
						{ID: "c", Kind: KindLink, Name: "Films", Link: &Link{URL: "https://films.example.com"}},
					}}},
			}},
			{ID: "t2", Name: "Two", Items: []*Item{}},
		}}
	if _, err := SaveDashboard(bg, f.db, d, 0); err != nil {
		t.Fatalf("SaveDashboard: %v", err)
	}
	return f
}

func runCheck(f *backupFixture, full bool) dbcheck.CheckResult {
	return DatabaseCheck{DB: f.db, Pictures: f.p, Backups: f.s, Full: full, Trigger: dbcheck.CheckByButton}.Run(context.Background())
}

func partOf(t *testing.T, res dbcheck.CheckResult, name string) dbcheck.CheckPart {
	t.Helper()
	for _, p := range res.Parts {
		if p.Part == name {
			return p
		}
	}
	t.Fatalf("no %s part in %+v", name, res.Parts)
	return dbcheck.CheckPart{}
}

func TestCheckDatabaseOnSoundDataFindsNoProblemsAndSaysWhatItWalked(t *testing.T) {
	f := checkFixture(t)
	f.make(t, "by-you")
	for _, full := range []bool{false, true} {
		res := runCheck(f, full)
		if res.Outcome != dbcheck.CheckOK || res.Count != 0 || len(res.Unchecked) != 0 || res.Physical != dbcheck.PhysicalSound {
			t.Fatalf("full=%v: sound data: outcome %q, %d findings %+v, unchecked %v, physical %q", full, res.Outcome, res.Count,
				res.Findings, res.Unchecked, res.Physical)
		}
		var names []string
		for _, p := range res.Parts {
			names = append(names, p.Part)
			if p.State != dbcheck.PartOK {
				t.Fatalf("part %s is %q (%s), want ok", p.Part, p.State, p.Reason)
			}
		}
		// Five parts: the four every check runs, then the backups (the tables can't hold a picture at another site's
		// address, so there is no part looking for one).
		want := strings.Join(append(append([]string{}, dbcheck.CheckParts...), dbcheck.PartBackups), ",")
		if got := strings.Join(names, ","); got != want {
			t.Fatalf("parts %s, want %s", got, want)
		}
		c := partOf(t, res, dbcheck.PartData).Counts
		if c == nil || c.DashboardsTotal != 1 || c.Dashboards != 1 || c.Tabs != 2 || c.Folders != 1 || c.Tiles != 3 || c.Notes != 1 ||
			c.Pictures != 1 {
			t.Fatalf("counts %+v, want 1 dashboard, 2 tabs, 1 folder, 3 tiles (1 note), 1 picture in use", c)
		}
		tables := partOf(t, res, dbcheck.PartTables)
		if tables.Required == nil || tables.RequiredFound == nil || *tables.Required != *tables.RequiredFound || *tables.Required < 20 {
			t.Fatalf("tables part %+v: want every table of the schema found", tables)
		}
		if b := partOf(t, res, dbcheck.PartBackups); b.BackupsChecked == nil || *b.BackupsChecked != 1 {
			t.Fatalf("backups part %+v: want 1 checked", b)
		}
		if partOf(t, res, dbcheck.PartFile).SizeBytes == nil {
			t.Fatal("the file part has no size")
		}
	}
}

// The running check says each part as "part n of 5", the backups last: no part is counted that isn't run.
func TestCheckDatabaseSaysEachPartOfFive(t *testing.T) {
	f := checkFixture(t)
	f.make(t, "by-you")
	var told []string
	DatabaseCheck{DB: f.db, Pictures: f.p, Backups: f.s, Trigger: dbcheck.CheckByButton,
		OnPart: func(n, of int, name string) { told = append(told, fmt.Sprintf("%d/%d %s", n, of, name)) }}.Run(context.Background())
	want := "1/5 file,2/5 tables,3/5 links,4/5 data,5/5 backups"
	if got := strings.Join(told, ","); got != want {
		t.Fatalf("told %s, want %s", got, want)
	}
}

func TestCheckDatabaseFindsALinkTileWithNoAddressAndSaysWhere(t *testing.T) {
	f := checkFixture(t)
	mustExec(t, f.db, `UPDATE link_tiles SET url = NULL WHERE item_id = 'c'`)
	res := runCheck(f, false)
	if res.Outcome != dbcheck.CheckProblems || res.Count != 1 {
		t.Fatalf("outcome %q, %d findings %+v; want 1 problem", res.Outcome, res.Count, res.Findings)
	}
	fd := res.Findings[0]
	place, ok := fd.Place.(UsePlace)
	if !ok || place.Kind != UseTile || place.Name != "Films" || place.Dashboard != "Home" || place.Tab != "One" ||
		strings.Join(place.Folders, "/") != "Media" {
		t.Fatalf("place %+v: want the Films tile in folder Media on Home › One", fd.Place)
	}
	if !strings.Contains(fd.Text, "has no address") || !strings.Contains(fd.Text, "Give it an address") {
		t.Fatalf("words %q", fd.Text)
	}
	if p := partOf(t, res, dbcheck.PartData); p.State != dbcheck.PartProblems || p.Problems != 1 {
		t.Fatalf("data part %+v", p)
	}
}

// The layout refuses a folder that is its own parent (layout review #1), so only a database written with its rules off
// can hold one: planted so here.
func TestCheckDatabaseFindsTilesOnNoDashboardWhenAFolderIsInsideItself(t *testing.T) {
	f := checkFixture(t)
	mustExec(t, f.db, `PRAGMA foreign_keys = OFF`)
	mustExec(t, f.db, `PRAGMA ignore_check_constraints = ON`)
	mustExec(t, f.db, `UPDATE items SET tab_id = NULL, parent_folder_id = 'f', position = 99, x = NULL, y = NULL WHERE id = 'f'`)
	mustExec(t, f.db, `PRAGMA ignore_check_constraints = OFF`)
	mustExec(t, f.db, `PRAGMA foreign_keys = ON`)
	res := runCheck(f, false)
	var found bool
	for _, fd := range res.Findings {
		if strings.Contains(fd.Text, "3 tiles and folders HOPS keeps are on no dashboard") && strings.Contains(fd.Text, "Settings › Backups") {
			found = true
		}
	}
	if !found || res.Outcome != dbcheck.CheckProblems {
		t.Fatalf("outcome %q, findings %+v: want the 3 tiles and folders on no dashboard said", res.Outcome, res.Findings)
	}
}

func TestCheckDatabaseFindsRecordsLinkedToOnesThatArentThere(t *testing.T) {
	f := checkFixture(t)
	mustExec(t, f.db, `PRAGMA foreign_keys = OFF`)
	mustExec(t, f.db, `DELETE FROM tabs WHERE id = 't2'`)
	mustExec(t, f.db, `INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t3', 'gone', 0, 'Lost')`)
	mustExec(t, f.db, `PRAGMA foreign_keys = ON`)
	res := runCheck(f, false)
	links := partOf(t, res, dbcheck.PartLinks)
	if links.State != dbcheck.PartProblems || links.Problems != 1 {
		t.Fatalf("links part %+v, findings %+v", links, res.Findings)
	}
	for _, fd := range res.Findings {
		if fd.Kind == dbcheck.FindingLink {
			if fd.Text != brokenLinkText(1) || strings.Contains(fd.Text, "tabs") || strings.Contains(fd.Text, "dashboards") {
				t.Fatalf("link words %q", fd.Text)
			}
			return
		}
	}
	t.Fatalf("no link finding in %+v", res.Findings)
}

func TestCheckDatabaseSaysADashboardStoredIncompleteAsAProblemNotCouldntCheck(t *testing.T) {
	f := checkFixture(t)
	mustExec(t, f.db, `PRAGMA foreign_keys = OFF`)
	mustExec(t, f.db, `DELETE FROM link_tiles WHERE item_id = 'a'`)
	mustExec(t, f.db, `PRAGMA foreign_keys = ON`)
	res := runCheck(f, false)
	if res.Outcome != dbcheck.CheckProblems || len(res.Unchecked) != 0 {
		t.Fatalf("outcome %q, unchecked %v, findings %+v: want a problem, not couldn't check", res.Outcome, res.Unchecked, res.Findings)
	}
	if p := partOf(t, res, dbcheck.PartData); p.State != dbcheck.PartProblems {
		t.Fatalf("data part %+v", p)
	}
}

func TestCheckDatabaseWithAMissingTableSaysTheDatabaseIsDamaged(t *testing.T) {
	f := checkFixture(t)
	mustExec(t, f.db, `DROP TABLE notices`)
	res := runCheck(f, false)
	if res.Outcome != dbcheck.CheckDamaged || res.Physical != dbcheck.PhysicalDamaged {
		t.Fatalf("outcome %q physical %q", res.Outcome, res.Physical)
	}
	if strings.Contains(res.DamagedReason, "notices") {
		t.Fatalf("the reason names a table: %q", res.DamagedReason)
	}
	if p := partOf(t, res, dbcheck.PartData); p.State != dbcheck.PartSkipped {
		t.Fatalf("a quick check on a damaged file ran the data part: %+v", p)
	}
}

// Out of time (the database held by another connection) is "couldn't check", naming what wasn't checked: never
// "no problems", never "damaged".
func TestCheckDatabaseThatRunsOutOfTimeSaysItCouldntCheck(t *testing.T) {
	f := checkFixture(t)
	was := dbcheck.QuickCheckTimeout
	dbcheck.QuickCheckTimeout = 300 * time.Millisecond
	t.Cleanup(func() { dbcheck.QuickCheckTimeout = was })
	// An exclusive lock held by a connection of its own, as a long write would hold it.
	other, err := sql.Open("sqlite", "file:"+filepath.Join(f.dir, "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Close() }()
	conn, err := other.Conn(bg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(bg, `BEGIN EXCLUSIVE`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conn.ExecContext(bg, `ROLLBACK`) }()
	res := DatabaseCheck{DB: f.db, Pictures: f.p, Full: false, Trigger: dbcheck.CheckAtStart}.Run(context.Background())
	if res.Outcome == dbcheck.CheckOK || res.Outcome == dbcheck.CheckDamaged || len(res.Unchecked) == 0 {
		t.Fatalf("outcome %q, unchecked %v", res.Outcome, res.Unchecked)
	}
}

func TestCheckDatabaseBackupsPartMarksADamagedBackupAndNamesOneItCouldntCheck(t *testing.T) {
	f := checkFixture(t)
	good := f.make(t, "by-you")
	bad := f.make(t, "startup")
	gone := f.make(t, "before-restore")
	if err := os.WriteFile(filepath.Join(f.s.Dir(), bad.FileName), []byte("\x1f\x8bnot really compressed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.s.Dir(), gone.FileName)); err != nil {
		t.Fatal(err)
	}
	res := runCheck(f, false)
	p := partOf(t, res, dbcheck.PartBackups)
	// Task 4.1: a backup in the list whose file is gone is found (a problem: it can't be restored), never "couldn't
	// check" (R2: found missing and couldn't look are different states).
	if p.State != dbcheck.PartProblems || p.Problems != 1 || p.BackupsChecked == nil || *p.BackupsChecked != 2 || len(p.UncheckedBackups) != 0 {
		t.Fatalf("backups part %+v", p)
	}
	if p.Files == nil || p.Files.NoFile != 1 || p.Files.NotListed != 0 || p.Files.SetAside != 0 || p.Files.OldFiles != 0 {
		t.Fatalf("files %+v: want the 1 backup with no file", p.Files)
	}
	// The outcome is the database's own, as it always was.
	for _, b := range []Backup{good, bad} {
		got, err := GetBackup(bg, f.db, b.ID)
		if err != nil {
			t.Fatal(err)
		}
		if (got.DamagedAt != 0) != (b.ID == bad.ID) {
			t.Fatalf("backup %s damaged at %d", b.FileName, got.DamagedAt)
		}
	}
	// A sound one loses an old mark.
	if err := MarkBackupDamaged(bg, f.db, good.ID, 5, "an old mark"); err != nil {
		t.Fatal(err)
	}
	runCheck(f, false)
	if got, _ := GetBackup(bg, f.db, good.ID); got.DamagedAt != 0 {
		t.Fatal("a sound backup kept its damaged mark")
	}
	if left := backupFilesIn(t, f.s.Dir()); strings.Contains(strings.Join(left, ","), checkTempPrefix) {
		t.Fatalf("the check left %v", left)
	}
}

func TestCheckDatabaseNotUpgradedChecksNothingAndSaysWhy(t *testing.T) {
	f := checkFixture(t)
	res := DatabaseCheck{DB: f.db, Pictures: f.p, Backups: f.s, NotUpgraded: true, Trigger: dbcheck.CheckAtStart}.Run(context.Background())
	if res.Outcome != dbcheck.CheckFailed || len(res.Unchecked) == 0 {
		t.Fatalf("outcome %q unchecked %v", res.Outcome, res.Unchecked)
	}
	for _, p := range res.Parts {
		if p.State != dbcheck.PartCouldnt || p.Reason == "" {
			t.Fatalf("part %+v", p)
		}
	}
}

// fixtureIconRef is how a dashboard points at the fixture's icon.
func fixtureIconRef(t *testing.T, f *backupFixture) string {
	t.Helper()
	var id int64
	if err := f.db.QueryRow(`SELECT id FROM icons WHERE picture_sha256 = ?`, f.sha).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("yours:%d", id)
}

// A file SQLite's own check finds damaged is damage (said once, in plain words; what SQLite reports goes to the log);
// the quick check stops there, the full check still lists the rest.
func TestCheckDatabaseOnAFileSQLiteFindsDamagedSaysItIsDamaged(t *testing.T) {
	f := checkFixture(t)
	damageForQuickCheck(t, f.db)
	quick := DatabaseCheck{DB: f.db, Pictures: f.p, Trigger: dbcheck.CheckAtStart}.Run(context.Background())
	if quick.Outcome != dbcheck.CheckDamaged || quick.DamagedReason == "" || strings.Contains(quick.DamagedReason, "zz_damaged") {
		t.Fatalf("quick: %q %q", quick.Outcome, quick.DamagedReason)
	}
	if p := partOf(t, quick, dbcheck.PartData); p.State != dbcheck.PartSkipped {
		t.Fatalf("quick: data part %+v", p)
	}
	full := runCheck(f, true)
	if full.Outcome != dbcheck.CheckDamaged || partOf(t, full, dbcheck.PartData).State == dbcheck.PartSkipped {
		t.Fatalf("full: %q, data %+v", full.Outcome, partOf(t, full, dbcheck.PartData))
	}
}

// Task 178 on the tables: with no dashboards saved, the data part says 0, never leaves the count out.
func TestCheckDatabaseWithNoDashboardsCountsThemAsZero(t *testing.T) {
	f := newBackupFixture(t)
	res := runCheck(f, false)
	c := partOf(t, res, dbcheck.PartData).Counts
	if c == nil || c.Dashboards != 0 || c.DashboardsTotal != 0 || !c.Read {
		t.Fatalf("zero dashboards is said as 0, not left out: %+v", c)
	}
}

// A note draws its icon too, so an icon that only a note shows is in use (Task 9.02, A02-7).
func TestCheckDatabaseCountsAnIconOnlyANoteShows(t *testing.T) {
	f := checkFixture(t)
	mustExec(t, f.db, `UPDATE items SET icon_choice = 'icon', icon_id = (SELECT icon_id FROM items WHERE id = 'a') WHERE id = 'n'`)
	mustExec(t, f.db, `UPDATE items SET icon_choice = NULL, icon_id = NULL WHERE id = 'a'`)
	if c := partOf(t, runCheck(f, false), dbcheck.PartData).Counts; c == nil || c.Pictures != 1 {
		t.Fatalf("counts %+v, want 1 picture in use", c)
	}
}
