package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Task 4.1, item 5 (batch-2 review C8): what is in the pictures folder with no picture of HOPS's for it is told apart.
// HOPS's own leftover pictures are a problem, with where to delete them; HOPS's own temporary file is a problem it
// says plainly; a file HOPS didn't make (the admin's own, which the upgrade leaves there) is never called HOPS's
// leftover, never offered for Delete, and isn't a problem: the page names it and says HOPS leaves it. HOPS's temporary
// file is swept at the next start (Task 4.1b), and its words say so.

func TestCheckDatabaseSaysHOPSsLeftoverPicturesAndWhereToDeleteThem(t *testing.T) {
	f := checkFixture(t)
	writeIn(t, f.p.Dir(), strings.Repeat("c", 64)+".png", strings.Repeat("d", 64)+".jpg") // a sweep that couldn't delete them
	res := runCheck(f, false)
	if res.Outcome != dbcheck.CheckProblems || res.Count != 1 {
		t.Fatalf("outcome %q, %d findings %+v: want 1 problem", res.Outcome, res.Count, res.Findings)
	}
	wantWords(t, res.Findings[0].Text, "HOPS's pictures folder holds 2 picture files that no dashboard, list or backup uses",
		"To delete them, on Settings › Backups, click Delete leftover pictures.")
	if strings.Contains(res.Findings[0].Text, strings.Repeat("c", 64)) {
		t.Fatalf("a fingerprint is shown: %q", res.Findings[0].Text)
	}
}

func TestCheckDatabaseSaysATemporaryFileLeftWhileAddingAPicture(t *testing.T) {
	f := checkFixture(t)
	writeIn(t, f.p.Dir(), addingTempPrefix+"123456") // HOPS stopped (a power cut) while a picture was being added
	res := runCheck(f, false)
	if res.Outcome != dbcheck.CheckProblems || res.Count != 1 {
		t.Fatalf("outcome %q, %d findings %+v: want 1 problem", res.Outcome, res.Count, res.Findings)
	}
	wantWords(t, res.Findings[0].Text, "HOPS's pictures folder holds 1 temporary file left when HOPS stopped while adding a picture.",
		"HOPS removes it the next time it starts. Nothing to do.")
	if strings.Contains(res.Findings[0].Text, "Delete") || strings.Contains(res.Findings[0].Text, ".adding") {
		t.Fatalf("words %q", res.Findings[0].Text)
	}
}

func TestCheckDatabaseNeverCallsTheAdminsOwnFilesALeftover(t *testing.T) {
	f := checkFixture(t)
	writeIn(t, f.p.Dir(), "holiday.jpg", "notes.txt") // kept where they were by the upgrade
	for _, full := range []bool{false, true} {
		res := runCheck(f, full)
		if res.Outcome != dbcheck.CheckOK || res.Count != 0 {
			t.Fatalf("full=%v: outcome %q, findings %+v: the admin's own files are not a problem", full, res.Outcome, res.Findings)
		}
		c := partOf(t, res, dbcheck.PartData).Counts
		if c == nil || c.NotHOPSFiles != 2 || strings.Join(c.NotHOPSNames, ",") != "holiday.jpg,notes.txt" {
			t.Fatalf("counts %+v: want the 2 files HOPS didn't make, by name", c)
		}
	}
}

func writeIn(t *testing.T, dir string, names ...string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// Task 4.1: a healthy fresh install (the Sample's dashboards) checks clean: no problems, every part fine, and nothing on
// Settings › Backups to look at.
func TestCheckDatabaseOnAFreshInstallFindsNoProblems(t *testing.T) {
	dir, db := freshDirect(t, "")
	pics := NewPictures(filepath.Join(dir, "pictures"))
	res := DatabaseCheck{DB: db, Pictures: pics, Backups: NewBackupService(db, dir, pics, nil), Full: true,
		Trigger: dbcheck.CheckByButton}.Run(t.Context())
	if res.Outcome != dbcheck.CheckOK || res.Count != 0 {
		t.Fatalf("outcome %q, findings %+v", res.Outcome, res.Findings)
	}
	for _, p := range res.Parts {
		// A fresh install has no backup yet: the backups part says 0 checked (the page calls that unusual).
		if p.State != dbcheck.PartOK || (p.Files != nil && *p.Files != (dbcheck.BackupFolderFiles{})) {
			t.Fatalf("part %+v (files %+v)", p, p.Files)
		}
	}
	if c := partOf(t, res, dbcheck.PartData).Counts; c == nil || c.DashboardsTotal == 0 || c.NotHOPSFiles != 0 {
		t.Fatalf("counts %+v", c)
	}
}
