package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Task 4.1b (owner, 2026-12-18: "yes"): the temporary file a picture is written to before it takes its own name
// (".adding-…"), left when HOPS stopped while adding it (a power cut), is swept at start the way the backups folder's
// are: only that name, never another file of the pictures folder.
func TestTheStartSweepRemovesAPictureLeftHalfAddedAndNothingElse(t *testing.T) {
	f := newBackupFixture(t)
	dir := f.p.Dir()
	writeIn(t, dir, addingTempPrefix+"123456", "holiday.jpg", "adding-notes.txt", "x"+addingTempPrefix+"1")
	if err := os.MkdirAll(filepath.Join(dir, addingTempPrefix+"folder"), 0o700); err != nil { // not a file HOPS made
		t.Fatal(err)
	}
	before := backupFilesIn(t, dir)
	if err := f.s.SweepBackupTemps(); err != nil || f.s.Facts().TempsLeft != nil {
		t.Fatalf("the sweep: %v %+v", err, f.s.Facts().TempsLeft)
	}
	if there(filepath.Join(dir, addingTempPrefix+"123456")) {
		t.Fatal("the temporary file of a picture being added is still there after the sweep")
	}
	for _, n := range before {
		if n != addingTempPrefix+"123456" && !there(filepath.Join(dir, n)) {
			t.Errorf("the sweep removed %s, which isn't HOPS's temporary file", n)
		}
	}
	if !there(filepath.Join(dir, f.sha+".png")) {
		t.Error("the sweep removed a picture")
	}
}

// One the sweep can't remove is the backups' fact (Settings › Backups and a notice say it, never only the log), in
// the pictures folder's words; a later sweep that removes it clears it.
func TestAPictureTempTheSweepCantRemoveIsAFact(t *testing.T) {
	f := newBackupFixture(t)
	dir := f.p.Dir()
	writeIn(t, dir, addingTempPrefix+"7")
	if err := os.Chmod(dir, 0o500); err != nil { // nothing in it can be removed
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if err := f.s.SweepBackupTemps(); err == nil {
		t.Fatal("the sweep said nothing about a file it couldn't remove")
	}
	left := f.s.Facts().TempsLeft
	if left == nil || left.Why != "HOPS couldn't remove the temporary files left in its pictures folder by a "+
		"picture HOPS was adding when it stopped (HOPS isn't allowed to use a file in its data folder). They take room but change nothing; HOPS "+
		"tries again when it next starts. If this stays, "+plainerr.DataFolderCheck {
		t.Fatalf("the fact: %+v", left)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SweepBackupTemps(); err != nil || f.s.Facts().TempsLeft != nil || there(filepath.Join(dir, addingTempPrefix+"7")) {
		t.Fatalf("a sweep that worked: %v, %+v", err, f.s.Facts().TempsLeft)
	}
}

// Both folders at once: each is named, with what left it.
func TestTempsTheSweepCantRemoveInTwoFoldersAreBothSaid(t *testing.T) {
	f := newBackupFixture(t)
	writeIn(t, f.p.Dir(), addingTempPrefix+"8")
	writeIn(t, f.s.Dir(), backupTempPrefix+"9")
	for _, d := range []string{f.p.Dir(), f.s.Dir()} {
		if err := os.Chmod(d, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(d, 0o700) })
	}
	if err := f.s.SweepBackupTemps(); err == nil {
		t.Fatal("the sweep said nothing")
	}
	left := f.s.Facts().TempsLeft
	if left == nil || !strings.Contains(left.Why, "left in its backups folder by an interrupted backup, upload or download, and ") ||
		!strings.Contains(left.Why, "in its pictures folder by a picture HOPS was adding when it stopped (") {
		t.Fatalf("the fact: %+v", left)
	}
}
