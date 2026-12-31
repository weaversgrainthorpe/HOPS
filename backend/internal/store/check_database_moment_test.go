package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Check database reads your saved data as it was at one moment: a save made while it runs never makes sound data read
// as faulty, or as something it couldn't check (Task 9.02, A02-4).

// checkDataWith runs the saved-data part through the check's own connection, and does during() at its first finding
// (the tile with no address on the first dashboard), as a save made in another window at that moment would.
func checkDataWith(t *testing.T, f *backupFixture, during func()) (found []dbcheck.CheckFinding) {
	t.Helper()
	mustExec(t, f.db, `PRAGMA journal_mode = WAL`) // as HOPS's own database is (sqlitefile.Open)
	mustExec(t, f.db, `UPDATE link_tiles SET url = NULL WHERE item_id = 'c'`)
	q, closeQ, err := readOnlyConn(bg, f.db)
	if err != nil {
		t.Fatal(err)
	}
	defer closeQ()
	dc := DatabaseCheck{DB: f.db, Pictures: f.p, Trigger: dbcheck.CheckByButton}
	err = dc.checkData(bg, q, func(fd dbcheck.CheckFinding) {
		if found = append(found, fd); len(found) == 1 {
			during()
		}
	}, &dbcheck.DataCounts{})
	if err != nil {
		t.Fatalf("the check couldn't read sound data that was saved while it ran: %v", err)
	}
	return found
}

func onlyTheTileWithNoAddress(t *testing.T, found []dbcheck.CheckFinding) {
	t.Helper()
	if len(found) != 1 || !strings.Contains(found[0].Text, "has no address") {
		t.Fatalf("findings %+v: want only the tile with no address, which is true", found)
	}
}

func TestATileDeletedDuringCheckDatabaseIsntToldAsOnNoDashboard(t *testing.T) {
	f := checkFixture(t)
	onlyTheTileWithNoAddress(t, checkDataWith(t, f, func() {
		if _, err := f.db.Exec(`DELETE FROM items WHERE id = 'a'`); err != nil {
			t.Fatalf("a save had to wait for the check: %v", err)
		}
	}))
}

func TestADashboardDeletedDuringCheckDatabaseIsntToldAsNotChecked(t *testing.T) {
	f := checkFixture(t)
	if _, err := SaveDashboard(bg, f.db, &Dashboard{ID: "d2", Name: "Second", Path: "/second", NewItemSize: "small",
		Tabs: []*Tab{{ID: "s1", Name: "One", Items: []*Item{}}}}, 0); err != nil {
		t.Fatal(err)
	}
	onlyTheTileWithNoAddress(t, checkDataWith(t, f, func() {
		if _, err := f.db.Exec(`DELETE FROM dashboards WHERE id = 'd2'`); err != nil {
			t.Fatalf("a save had to wait for the check: %v", err)
		}
	}))
}

// The picture files are looked at with no read of the database open, so on a data folder where SQLite can't use WAL (a
// network share), where a read holds every save up, a long look at them holds none: this fixture isn't in WAL.
func TestAPictureUploadedOrDeletedDuringCheckDatabaseIsntToldAsAProblem(t *testing.T) {
	f := newBackupFixture(t)
	stat, done := f.p.ops.stat, false
	f.p.ops.stat = func(path string) (os.FileInfo, error) {
		if !done {
			done = true
			if _, err := f.p.AddIcon(bg, f.db, NewPicture{AddedBy: AddedByUpload, Bytes: pngBytes("new"), Name: "New"}); err != nil {
				t.Errorf("an upload during the check: %v", err)
			}
			for _, s := range []string{`DELETE FROM icons WHERE picture_sha256 = '` + f.sha + `'`,
				`DELETE FROM picture_files WHERE sha256 = '` + f.sha + `'`} {
				if _, err := f.db.Exec(s); err != nil {
					t.Errorf("a delete during the check: %v", err)
				}
			}
			if err := os.Remove(filepath.Join(f.dir, "pictures", fileName(f.sha, "image/png"))); err != nil {
				t.Error(err)
			}
		}
		return stat(path)
	}
	q, closeQ, err := readOnlyConn(bg, f.db)
	if err != nil {
		t.Fatal(err)
	}
	defer closeQ()
	c, err := f.p.Check(bg, q, true)
	if err != nil {
		t.Fatal(err)
	}
	if !done || !c.Clean() {
		t.Fatalf("asked for a file: %v; found %+v, want nothing: every picture is sound", done, c)
	}
}

// An item whose folder isn't there (only an edit outside HOPS leaves one) isn't said to be there because a folder is
// inside itself.
func TestATileWhoseFolderIsntThereSaysSo(t *testing.T) {
	f := checkFixture(t)
	mustExec(t, f.db, `PRAGMA foreign_keys = OFF`)
	mustExec(t, f.db, `UPDATE items SET parent_folder_id = 'gone' WHERE id = 'c'`)
	mustExec(t, f.db, `PRAGMA foreign_keys = ON`)
	for _, fd := range runCheck(f, false).Findings {
		if strings.Contains(fd.Text, "on no dashboard") {
			if !strings.Contains(fd.Text, "because the folder it was in isn't there, so HOPS can't show it") {
				t.Fatalf("words %q", fd.Text)
			}
			return
		}
	}
	t.Fatal("the tile on no dashboard isn't told")
}
