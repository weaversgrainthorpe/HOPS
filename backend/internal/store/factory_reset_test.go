package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Factory reset on the tables (phase 3.9 b9; USER_GUIDE "Factory reset"): every dashboard, tab, folder and tile goes,
// and Sample 3.2 and Admin tools 3.2 come back as a fresh install adds them. A pinned safety backup is taken first; if
// that fails, nothing is reset. The password, Global settings, uploaded icons and backgrounds and their categories,
// backups and HOPS helpers are not touched. Refused while any dashboard is being edited.

// resetFixture is the backup fixture with a dashboard of the admin's (a status result, a remote script tile on a
// helper), a changed setting and the admin.
func resetFixture(t *testing.T) *backupFixture {
	t.Helper()
	f := newBackupFixture(t)
	mustExec(t, f.db, `INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'admin', 'secret-hash', 0)`)
	mustExec(t, f.db, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('h1', 'Desk', x'00', 1, 1)`)
	d := sample()
	d.Tabs[1].Items = append(d.Tabs[1].Items, &Item{ID: "s1", Kind: KindScript, Name: "Back up", Placement: &Placement{X: 0, Y: 0},
		Script: &Script{Computer: "h1", Action: "backup", WhenClicked: "run", ShowOutput: true, SignedInOnly: true}})
	mustSave(t, f.db, d, 0)
	mustExec(t, f.db, `UPDATE dashboards SET revision = 7 WHERE id = 'd'`)
	mustExec(t, f.db, `INSERT INTO tile_status (item_id, checked_at, outcome) VALUES ('a', 5, 'ok')`)
	return f
}

// untouched is what a factory reset leaves as it is.
func untouched(t *testing.T, f *backupFixture) []string {
	t.Helper()
	var out []string
	for _, q := range []string{
		`SELECT * FROM admin`, `SELECT * FROM settings`, `SELECT * FROM helpers`,
		`SELECT * FROM icons WHERE builtin_key IS NULL ORDER BY id`, `SELECT * FROM backgrounds WHERE builtin_key IS NULL ORDER BY id`,
		`SELECT * FROM icon_categories ORDER BY id`, `SELECT * FROM background_categories ORDER BY id`,
		`SELECT * FROM picture_files ORDER BY sha256`, `SELECT * FROM sessions`,
	} {
		out = append(out, q)
		out = append(out, rowsText(t, f.db, q)...)
	}
	return out
}

func TestFactoryResetPutsBackOnlyTheSampleDashboards(t *testing.T) {
	f := resetFixture(t)
	ctx := context.Background()
	mustExec(t, f.db, `INSERT INTO once_done (name, done_at) VALUES (?, 1)`, onceSampleDue) // an upgrade's add still due
	kept := untouched(t, f)
	done, err := f.s.FactoryReset(ctx, FactoryResetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(done.Dashboards, []string{"Sample 3.2", "Admin tools 3.2"}) {
		t.Fatalf("put back %q", done.Dashboards)
	}
	wantRows(t, f.db, `SELECT name || ' ' || path || ' ' || admin_only || ' ' || position FROM dashboards ORDER BY position`,
		"Sample 3.2 /sample-3-2 0 0", "Admin tools 3.2 /admin-tools-3-2 1 1")
	for _, q := range []string{
		`SELECT count(*) FROM tabs WHERE id IN ('t1', 't2')`, `SELECT count(*) FROM items WHERE id IN ('a', 'b', 'f', 'n', 'c', 's1')`,
		`SELECT count(*) FROM tile_status WHERE item_id = 'a'`, `SELECT count(*) FROM script_tiles`,
	} {
		if n := count(t, f.db, q); n != 0 {
			t.Errorf("%s = %d after the reset, want 0", q, n)
		}
	}
	if got := untouched(t, f); !slices.Equal(got, kept) {
		t.Fatalf("a factory reset changed what it must leave:\n got  %q\n want %q", got, kept)
	}
	// The safety backup: made first, pinned, and holding the dashboards as they were.
	if done.SafetyBackup == "" || done.DamagedCopy != "" {
		t.Fatalf("safety backup %q, damaged copy %q", done.SafetyBackup, done.DamagedCopy)
	}
	b, err := f.s.ByName(ctx, done.SafetyBackup)
	if err != nil || !b.Pinned || b.Reason != BackupBeforeReset {
		t.Fatalf("the safety backup: %+v, %v", b, err)
	}
	plain := filepath.Join(t.TempDir(), "plain.db")
	if err := gunzipTo(filepath.Join(f.s.Dir(), b.FileName), plain, 0); err != nil {
		t.Fatal(err)
	}
	copyDB, err := openCopyReadOnly(plain)
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	wantRows(t, copyDB, `SELECT name FROM dashboards`, "Home")
	// The Sample is marked added, so an upgrade's add (still due here) never puts a second pair beside it.
	if _, added, err := DoneOnce(ctx, f.db, onceSampleAdded); err != nil || !added {
		t.Fatalf("sample added %v, %v", added, err)
	}
	if names, err := AddSampleIfDue(ctx, f.db, f.dir, 99); err != nil || len(names) != 0 {
		t.Fatalf("the next start added %q, %v", names, err)
	}
	if n := count(t, f.db, `SELECT count(*) FROM dashboards`); n != 2 {
		t.Fatalf("%d dashboards", n)
	}
}

// Every revision a page can hold is lower than the ones put back, so a page open from before is told the dashboards
// changed, and an editor's old base revision never matches (the "restore ABA" case, configdoc/revisions.go). A second
// reset works the same, over the Sample's own ids.
func TestFactoryResetRaisesRevisionsAndWorksTwice(t *testing.T) {
	f := resetFixture(t)
	ctx := context.Background()
	if _, err := f.s.FactoryReset(ctx, FactoryResetOptions{}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, f.db, `SELECT count(*) FROM dashboards WHERE revision <= 7`); n != 0 {
		t.Fatalf("%d dashboards put back at a revision a page may hold (7 or lower)", n)
	}
	first := rowsText(t, f.db, `SELECT id || ' ' || revision FROM dashboards ORDER BY position`)
	high := count(t, f.db, `SELECT max(revision) FROM dashboards`)
	done, err := f.s.FactoryReset(ctx, FactoryResetOptions{})
	if err != nil {
		t.Fatalf("the second reset: %v", err)
	}
	if !slices.Equal(done.Dashboards, []string{"Sample 3.2", "Admin tools 3.2"}) {
		t.Fatalf("the second reset put back %q (the next free names: the first pair wasn't deleted)", done.Dashboards)
	}
	if n := count(t, f.db, `SELECT count(*) FROM dashboards WHERE revision <= ?`, high); n != 0 {
		t.Fatalf("the second reset left %d dashboards at a revision from before it", n)
	}
	second := rowsText(t, f.db, `SELECT id || ' ' || revision FROM dashboards ORDER BY position`)
	if slices.Equal(first, second) || len(second) != 2 {
		t.Fatalf("the second reset gave %q after %q: a page can't tell", second, first)
	}
	list, err := f.s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	resets := 0
	for _, b := range list.Backups {
		if b.Reason == BackupBeforeReset {
			resets++
		}
	}
	if resets != 2 {
		t.Fatalf("%d before-factory-reset backups, want 2", resets)
	}
}

func TestFactoryResetWithNoSafetyBackupChangesNothing(t *testing.T) {
	f := resetFixture(t)
	before := dumpDB(t, f.db)
	f.s.SetHooks(BackupHooks{Create: func(string) error { return errors.New("disk full") }})
	_, err := f.s.FactoryReset(context.Background(), FactoryResetOptions{})
	var fail *Failure
	if !errors.As(err, &fail) || !strings.HasPrefix(fail.What, "couldn't make the safety backup before the factory reset, so nothing was reset") ||
		!strings.Contains(fail.What, "then try again") {
		t.Fatalf("FactoryReset = %v; want the plain refusal saying nothing was reset and what to do", err)
	}
	if dumpDB(t, f.db) != before {
		t.Fatal("a factory reset whose safety backup failed changed the database")
	}
	if got := backupFilesIn(t, f.s.Dir()); len(got) != 0 {
		t.Fatalf("backups folder holds %v", got)
	}
}

func TestFactoryResetIsRefusedWhileADashboardIsBeingEdited(t *testing.T) {
	f := resetFixture(t)
	before := dumpDB(t, f.db)
	editing := errors.New(`"Home" is being edited in another browser`)
	_, err := f.s.FactoryReset(context.Background(), FactoryResetOptions{BeingEdited: func() error { return editing }})
	if !errors.Is(err, editing) {
		t.Fatalf("FactoryReset = %v; want the edit refusal as it is", err)
	}
	if dumpDB(t, f.db) != before {
		t.Fatal("a refused factory reset changed the database")
	}
	if got := backupFilesIn(t, f.s.Dir()); len(got) != 0 {
		t.Fatalf("a refused factory reset made a backup: %v", got)
	}
}

// A damaged database can't be backed up (tenet 9): it is copied aside as it is, as a restore does, and the reset goes
// on; the answer names the copy so the page can say it.
func TestFactoryResetOfADamagedDatabaseKeepsACopyAside(t *testing.T) {
	f := resetFixture(t)
	mustExec(t, f.db, `INSERT INTO db_health (id, last_full_check_at, last_full_check, damaged_at, damaged_found_by, damage_detail)
  VALUES (1, 50, 'damaged', 55, 'full-check', 'page 7')`)
	done, err := f.s.FactoryReset(context.Background(), FactoryResetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if done.SafetyBackup != "" || done.DamagedCopy == "" || !strings.Contains(done.DamagedCopy, "damaged") || !done.DamagedCopyWhole {
		t.Fatalf("safety backup %q, damaged copy %q, whole %v", done.SafetyBackup, done.DamagedCopy, done.DamagedCopyWhole)
	}
	wantRows(t, f.db, `SELECT name FROM dashboards ORDER BY position`, "Sample 3.2", "Admin tools 3.2")
}

// Task 6.3: a damaged database whose own list of tables can't be read is still copied, and the copy is known to have been
// made without holding it still.
func TestADamagedDatabaseThatCantBeHeldStillIsCopiedAndToldApart(t *testing.T) {
	live := filepath.Join(t.TempDir(), liveDBName)
	broken := []byte("SQLite format 3\x00 and then nothing SQLite can read")
	if err := os.WriteFile(live, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", live)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	name, held, err := keepDamagedCopy(context.Background(), db, live)
	if err != nil || held {
		t.Fatalf("copy %q, held %v, %v", name, held, err)
	}
	if got, err := os.ReadFile(filepath.Join(filepath.Dir(live), name)); err != nil || !bytes.Equal(got, broken) {
		t.Fatalf("the copy: %q, %v", got, err)
	}
}

// Task 9.06 (R06-1): a disk that can't answer whether a name is free (here a file stands where the data folder is) ends
// the copy with that error; HOPS never asks for ever.
func TestADamagedCopyWhoseNameCantBeLookedUpFails(t *testing.T) {
	notAFolder := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notAFolder, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	db := created(t)
	ended := make(chan error, 1)
	go func() {
		_, _, err := keepDamagedCopy(context.Background(), db, filepath.Join(notAFolder, liveDBName))
		ended <- err
	}()
	select {
	case err := <-ended:
		if err == nil {
			t.Fatal("no error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still looking for a free name after 10 seconds")
	}
}

// A removed picture's record whose places were on the dashboards the reset deleted names them as they were then, as
// after deleting a dashboard: never Locate on the Sample put back, whose dashboards, tabs and tiles have the same ids
// as before (phase 3.9 b10).
func TestFactoryResetLeavesRemovalRecordsOnNoSampleThing(t *testing.T) {
	f := resetFixture(t)
	ctx := context.Background()
	if _, err := f.s.FactoryReset(ctx, FactoryResetOptions{}); err != nil {
		t.Fatal(err)
	}
	var dash, tab, item string
	if err := f.db.QueryRow(`SELECT d.id, t.id, i.id FROM dashboards d JOIN tabs t ON t.dashboard_id = d.id
JOIN items i ON i.tab_id = t.id ORDER BY d.position, t.position, i.id LIMIT 1`).Scan(&dash, &tab, &item); err != nil {
		t.Fatal(err)
	}
	if _, err := RecordRemoval(ctx, f.db, Removal{At: 9, Event: "import", FileName: "lab.json", Pictures: []RemovedPicture{
		{Kind: "icon", Address: "http://192.0.2.1/a.png", Reason: "unreached", Uses: []RemovedUse{
			{Dashboard: "Sample 3.2", Place: "the dashboard › background", DashboardID: dash},
			{Dashboard: "Sample 3.2", Place: `tab "Main"`, TabID: tab},
			{Dashboard: "Sample 3.2", Place: `tab "Main" › tile "A"`, ItemID: item}}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.FactoryReset(ctx, FactoryResetOptions{}); err != nil {
		t.Fatal(err)
	}
	list, err := RemovalsNow(ctx, f.db)
	if err != nil || len(list) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	for _, u := range list[0].Pictures[0].Uses {
		if u.Now != nil || u.DashboardID != "" || u.TabID != "" || u.ItemID != "" {
			t.Errorf("%q after the reset: now %+v, ids %q %q %q (want named as it was then)", u.Place, u.Now, u.DashboardID, u.TabID, u.ItemID)
		}
		if u.Dashboard != "Sample 3.2" || u.Place == "" {
			t.Errorf("the record lost its words: %+v", u)
		}
	}
}
