package store

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ownTempsLeft are HOPS's own temporary files a stopped HOPS (3.1, or this one) can leave in the backups folder of a
// data folder an upgrade reads: the start's sweep removes every one (ownTemps).
var ownTempsLeft = []string{
	".upload-1.tmp", ".download-2.tmp", // 3.1's (and this HOPS's) upload and download
	".b.db.images.json-3.tmp",          // 3.1's record of a backup's pictures, being written
	".notices.json.tmp",                // 3.1's backup notices, being written
	".making-4.tmp", ".checking-5.tmp", // this HOPS's backup being made, Check database's unpacked backup
	".scrub-6.tmp", // the safety backup before an upgrade, being made
}

// notCarriedDetails are the Details of every "isn't one HOPS knows" line the upgrade stored.
func notCarriedDetails(t *testing.T, in *oldInst) string {
	t.Helper()
	var d []string
	for _, c := range storedChanges(t, in.db) {
		if c.Kind == ChangeFileNotCarried {
			d = append(d, c.Detail())
		}
	}
	return strings.Join(d, " | ")
}

// Phase 3.12 b6c (R29 accuracy, R2): the upgrade's list never names a temporary file of HOPS's own that the same start
// then deletes (it would name a file that is gone). The sweep removes each one; a file that isn't HOPS's (readme.txt)
// is listed as before, and left where it is.
func TestTheUpgradeNeverListsATemporaryFileTheStartDeletes(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	for _, n := range ownTempsLeft {
		in.put("backups/"+n, []byte("left"))
	}
	in.put("backups/.upload-7.tmp/part", []byte("left")) // 3.1's upload of a compressed backup unpacks into a folder
	in.put("backups/readme.txt", []byte("mine"))
	staging := LiveDBPath(in.dir) + ".restore-pending.tmp" // what a stopped restore's staging leaves, and SQLite's files
	for _, p := range []string{staging, staging + "-journal", staging + "-wal", staging + "-shm"} {
		in.put(filepath.Base(p), []byte("left"))
	}
	in.mustUpgrade()
	details := notCarriedDetails(t, in)
	for _, n := range append(slices.Clone(ownTempsLeft), ".upload-7.tmp", "restore-pending") {
		if strings.Contains(details, n) {
			t.Errorf("the list names %s, which this start deletes: %s", n, details)
		}
	}
	if !listedWith(t, in.db, "HOPS's data folder: a file in the backups folder isn't one HOPS knows, so HOPS doesn't use it; "+
		"HOPS left it where it is. Nothing to do", "readme.txt") {
		t.Fatalf("readme.txt isn't listed: %q", listing(t, in.db))
	}
	s := SharedBackups(in.db, in.dir)
	if err := s.SweepBackupTemps(); err != nil || s.Facts().TempsLeft != nil {
		t.Fatalf("the sweep: %v %+v", err, s.Facts().TempsLeft)
	}
	for _, n := range append(slices.Clone(ownTempsLeft), ".upload-7.tmp") {
		if there(in.path("backups/" + n)) {
			t.Errorf("backups/%s is still there after the sweep", n)
		}
	}
	for _, p := range []string{staging, staging + "-journal", staging + "-wal", staging + "-shm"} {
		if there(p) {
			t.Errorf("%s is still there after the sweep", filepath.Base(p))
		}
	}
	if !there(in.path("backups/readme.txt")) {
		t.Fatal("the sweep removed the admin's own file")
	}
}

// A temporary file the sweep can't remove isn't on the upgrade's list either, but it never drops out of sight: it is
// the backups' fact (TempsLeft: Settings › Backups and a notice say it), as for any start.
func TestATemporaryFileTheSweepCantRemoveIsSaidNotListed(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.put("backups/.upload-8.tmp/inside", []byte("left"))
	stuck := in.path("backups/.upload-8.tmp")
	if err := os.Chmod(stuck, 0o500); err != nil { // its contents can't be removed
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o700) })
	in.mustUpgrade()
	if d := notCarriedDetails(t, in); strings.Contains(d, ".upload-8.tmp") {
		t.Errorf("the list names a temporary file: %s", d)
	}
	s := SharedBackups(in.db, in.dir)
	if err := s.SweepBackupTemps(); err == nil {
		t.Fatal("the sweep said nothing about a file it couldn't remove")
	}
	if left := s.Facts().TempsLeft; left == nil || !strings.Contains(left.Why, "left in its backups folder") {
		t.Fatalf("the fact: %+v", left)
	}
}

// While a restore waits (hops.db.restore-pending), the sweep never touches its staging files, so the upgrade's list
// doesn't treat them as swept: one HOPS doesn't know is listed, never hidden.
func TestStagingFilesBesideARestoreThatWaitsAreNotHidden(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	pending := LiveDBPath(in.dir) + ".restore-pending"
	in.put(filepath.Base(pending), []byte("SQLite format 3\x00"))
	in.put(filepath.Base(pending)+".tmp-journal", []byte("left"))
	in.mustUpgrade()
	if d := notCarriedDetails(t, in); !strings.Contains(d, "restore-pending.tmp-journal") {
		t.Fatalf("a file the sweep leaves isn't listed: %s", d)
	}
}

// Every name of HOPS's own temporary files is a pattern path.Match can use (a bad one would match nothing); those
// in the data folder itself are plain names (the sweep removes them by name: sweptRestoreTemps).
func TestOwnBackupTempPatternsAreValid(t *testing.T) {
	for folder, patterns := range ownTemps {
		for _, p := range patterns {
			if _, err := path.Match(p, ""); errors.Is(err, path.ErrBadPattern) {
				t.Errorf("%s: %q: %v", folder, p, err)
			}
		}
	}
	for _, rel := range releasedFolderTemps {
		if !isOwnTemp(folderOf(rel), path.Base(rel)) {
			t.Errorf("%s isn't one of HOPS's own temporary files", rel)
		}
	}
	for _, rel := range []string{"icons/notes.txt", "icons/.install.png", "attic/index.json", "attic/icons/.index.json-1.tmp",
		"hops.db.restore-journal", "hops.db"} {
		if isOwnTemp(folderOf(rel), path.Base(rel)) {
			t.Errorf("%s is taken for a temporary file", rel)
		}
	}
	for _, n := range ownTempsLeft {
		if !isOwnBackupTemp(n) {
			t.Errorf("%s isn't one of HOPS's own temporary files", n)
		}
	}
	for _, n := range []string{"readme.txt", "hops-backup-2026-01-02_03-04-05_startup.db", ".notices.json", ".images"} {
		if isOwnBackupTemp(n) {
			t.Errorf("%s is taken for a temporary file", n)
		}
	}
}

// releasedFolderTemps are the temporary files 3.0 and 3.1 made in their pictures folders and the attic (a picture
// being put in place, the attic's list being written), and the restore journal's at the top of the data folder: a
// stopped 3.x left them, and they are HOPS's own.
var releasedFolderTemps = []string{"icons/.install-1.tmp", "backgrounds/.install-2.tmp", "attic/.index.json-3.tmp",
	"hops.db.restore-journal.tmp", ".hops.db.restore-pending.restore-images-4.tmp"}

// releasedTopTemps are releasedFolderTemps' files at the top of the data folder: the start's sweep removes them.
var releasedTopTemps = releasedFolderTemps[3:]

// Phase 3.12 b6d (R29 accuracy): the upgrade never lists a temporary file HOPS itself made (it would call HOPS's own
// file unknown, or a picture not kept): those in the old pictures folders and the attic go with their folder, and the
// restore journal's is removed by the start's sweep. A file there that isn't HOPS's is listed exactly as before.
func TestTheUpgradeNeverListsReleasedHOPSsOwnTemporaryFiles(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	for _, rel := range releasedFolderTemps {
		in.put(rel, []byte("left"))
	}
	in.put("icons/notes.txt", []byte("mine"))
	in.put("attic/junk", []byte("mine"))
	in.mustUpgrade()
	var all []string
	for _, c := range storedChanges(t, in.db) {
		all = append(all, c.Kind+": "+c.Words()+" ("+c.Detail()+")")
	}
	got := strings.Join(all, "\n")
	for _, rel := range releasedFolderTemps {
		if strings.Contains(got, path.Base(rel)) {
			t.Errorf("the list names %s, HOPS's own temporary file:\n%s", rel, got)
		}
	}
	if !listedWith(t, in.db, "HOPS's data folder: a file that isn't a picture in HOPS's old icons folder wasn't kept", "notes.txt") ||
		!listedWith(t, in.db, "a file in the folder of deleted pictures HOPS kept for backups isn't one HOPS knows, so HOPS "+
			"doesn't use it; HOPS removes it with that folder", "junk") {
		t.Fatalf("a file that isn't HOPS's isn't listed as before:\n%s", got)
	}
	for _, rel := range releasedFolderTemps[:3] {
		if in.exists(rel) {
			t.Errorf("%s wasn't removed with its folder", rel)
		}
	}
	s := SharedBackups(in.db, in.dir)
	if err := s.SweepBackupTemps(); err != nil || s.Facts().TempsLeft != nil {
		t.Fatalf("the sweep: %v %+v", err, s.Facts().TempsLeft)
	}
	for _, rel := range releasedTopTemps {
		if in.exists(rel) {
			t.Errorf("%s is still there after the sweep", rel)
		}
	}
}

// An upgrade stopped after its commit tidies the old folders at a later start (tidyOldFiles with nothing read): a 3.x
// temporary file still there goes with its folder unsaid, while a file HOPS can't be sure of is kept and listed.
func TestAResumedTidyRemovesReleasedHOPSsOwnTemporaryFilesUnsaid(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	upgradeStepForTest = func(s string, _ querier) error {
		if s == stepCommit {
			return errors.New("stopped")
		}
		return nil
	}
	t.Cleanup(func() { upgradeStepForTest = nil })
	in.mustUpgrade()
	upgradeStepForTest = nil
	for _, rel := range releasedFolderTemps[:3] {
		in.put(rel, []byte("left"))
	}
	in.mustUpgrade()
	ns, err := ListNotices(context.Background(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range ns {
		for _, it := range n.Items {
			if strings.Contains(it.Words, "can't tell whether it chose not to keep it") {
				t.Errorf("a temporary file of HOPS's own is listed: %+v", it)
			}
		}
	}
	for _, rel := range releasedFolderTemps[:3] {
		if in.exists(rel) {
			t.Errorf("%s wasn't removed with its folder", rel)
		}
	}
}

// folderOf is the folder of the data folder rel is in ("" the data folder itself).
func folderOf(rel string) string {
	if d := path.Dir(rel); d != "." {
		return d
	}
	return ""
}
