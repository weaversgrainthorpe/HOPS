package store

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Fix round 23 (review r22, R22-1, R22-3d, R22-6): each line of a list of what changed is written to HOPS's log once,
// only when the change it tells of has really happened: a restore's lines when the restore is in place (never from a
// transaction that can still roll back, never twice when a start stops and the next start finishes it), the
// upgrade's after its commit, the tidy-up's after it tidied. The log line says which list in plain words.

// listedLogged counts each logged line of a list of what changed, by its words and technical side, and fails the test
// on a line logged under another component or list than want.
func listedLogged(t *testing.T, records []map[string]any, component, list string) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, r := range records {
		if r["msg"] != listedLineLog {
			continue
		}
		if r["component"] != component || r["list"] != list {
			t.Errorf("a line logged as component %v, list %v; want %q, %q: %v", r["component"], r["list"], component, list, r["line"])
		}
		line, _ := r["line"].(string)
		detail, _ := r["detail"].(string)
		out[line+"\x00"+detail]++
	}
	return out
}

// wantEachLoggedOnce: every fact in cs is in logged exactly once, and nothing else is.
func wantEachLoggedOnce(t *testing.T, logged map[string]int, cs []Change) {
	t.Helper()
	if len(cs) == 0 {
		t.Fatal("nothing listed: the check would pass on anything")
	}
	want := map[string]int{}
	for _, c := range cs {
		want[c.Words()+"\x00"+c.Detail()]++
	}
	for k, n := range want {
		if logged[k] != n {
			t.Errorf("logged %d times, want %d: %q", logged[k], n, strings.ReplaceAll(k, "\x00", " | "))
		}
	}
	for k, n := range logged {
		if want[k] == 0 {
			t.Errorf("logged %d times, never listed: %q", n, strings.ReplaceAll(k, "\x00", " | "))
		}
	}
}

// pictureFileNamed finds a picture file's name in the pictures folder (its fingerprint, then its type).
var pictureFileNamed = regexp.MustCompile(`[0-9a-f]{64}\.[a-z]+`)

// missingLogged counts the logged lines of a restore's missing pictures (any component; component checked).
func missingLogged(t *testing.T, records []map[string]any) int {
	t.Helper()
	n := 0
	for _, r := range records {
		// Round 30: a restore removes each icon or background whose picture file is missing, a line of its listing in
		// the upgrade's words ("had lost its picture"), logged with its technical side: the missing file, by its name in
		// the pictures folder (a conversion's own line of that kind names the old address instead).
		line, _ := r["line"].(string)
		detail, _ := r["detail"].(string)
		listed := r["msg"] == listedLineLog && strings.Contains(line, "had lost its picture") && pictureFileNamed.MatchString(detail)
		switch {
		case listed, r["kind"] == ItemIconMissing, r["kind"] == ItemBackgroundMissing, r["kind"] == ItemIconUnchecked,
			r["kind"] == ItemBackgroundUnchecked:
			n++
			if r["component"] != "restore" {
				t.Errorf("a missing picture logged under component %v, want restore", r["component"])
			}
		}
	}
	return n
}

// A carry that stops (or is refused) after it found a missing picture keeps nothing, so nothing of it is logged.
func TestARolledBackCarryLogsNoMissingPictureLine(t *testing.T) {
	for _, step := range []string{"missing-pictures", "keys"} {
		t.Run(step, func(t *testing.T) {
			records := logRecords(t)
			f := newCarryFiles(t)
			carryCrashAfter = func(s string) bool { return s == step }
			t.Cleanup(func() { carryCrashAfter = nil })
			if _, err := Carry(context.Background(), f.staged, f.live, f.pictures); err == nil {
				t.Fatal("the carry didn't stop")
			}
			if n := missingLogged(t, records()); n != 0 {
				t.Errorf("a carry that rolled back logged %d missing pictures", n)
			}
		})
	}
}

// stageOldBackup stages the restore of a 3.1 backup (converted at its restore) in a backup fixture's data folder.
func stageOldBackup(t *testing.T) *backupFixture {
	t.Helper()
	f := newBackupFixture(t)
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	mustExec(t, in.db, `UPDATE config SET data = json_set(data, '$.dashboards[0].tabs[0].root.children[0].iconUrl', '/icons/a.png')`)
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
	return f
}

// Doubt 2 of the whole check's area 01: a pictures folder HOPS can't look in is not a folder without the pictures: the
// restore of an older backup stops, says so with what to do, and takes nothing out. A folder that isn't there, or is
// empty, still means the pictures are gone, and the restore goes on.
func TestAnOlderBackupsRestoreStopsWhenThePicturesFolderCantBeLookedIn(t *testing.T) {
	for _, c := range []struct {
		name  string
		make  func(folder string) error
		stops bool
	}{
		{"can't be looked in", func(folder string) error { return os.WriteFile(folder, []byte("not a folder"), 0o600) }, true},
		{"not there", func(string) error { return nil }, false},
		{"empty", func(folder string) error { return os.Mkdir(folder, 0o700) }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := stageOldBackup(t)
			ctx := context.Background()
			pdb := openRW(t, f.s.PendingRestorePath())
			mustExec(t, pdb, `CREATE TABLE IF NOT EXISTS `+oldPictureNamesTable+` (path TEXT PRIMARY KEY, sha256 TEXT NOT NULL)`)
			mustExec(t, pdb, `INSERT OR REPLACE INTO `+oldPictureNamesTable+` VALUES ('icons/a.png', ?)`, strings.Repeat("a", 64))
			_ = pdb.Close()
			folder := filepath.Join(f.dir, newPicturesDir)
			if err := os.RemoveAll(folder); err != nil {
				t.Fatal(err)
			}
			if err := c.make(folder); err != nil {
				t.Fatal(err)
			}
			before := fileSum(t, filepath.Join(f.dir, "hops.db"))
			applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
			if !c.stops {
				if err != nil || !applied.Applied() {
					t.Fatalf("applied %v: %v; want the restore done, its missing picture listed", applied.Applied(), err)
				}
				return
			}
			if err == nil || applied.Applied() {
				t.Fatal("the restore went on without the pictures it couldn't look for")
			}
			if fileSum(t, filepath.Join(f.dir, "hops.db")) != before {
				t.Error("today's database changed")
			}
			w := RestoreFailedReason(Shown(RestoreFailedNotice(err, 0, 1)))
			want := "HOPS couldn't look in its pictures folder. HOPS is still running on the data it had before. " +
				"Check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where), then restart HOPS from " +
				"Settings › Global settings, and on Settings › Backups click the circular-arrow button (Restore) on the backup's row again"
			if !strings.HasPrefix(w, want) {
				t.Errorf("words: %q", w)
			}
		})
	}
}

// The restore's list as it stands in the restored data.
func restoreListed(t *testing.T, dir string) []Change {
	t.Helper()
	return storedChanges(t, openLiveDB(t, dir))
}

// A converted backup whose carry then fails is not restored: none of its conversion's lines is logged.
func TestAConvertedRestoreWhoseCarryFailsLogsNoListLine(t *testing.T) {
	records := logRecords(t)
	f := stageOldBackup(t)
	carryCrashAfter = func(s string) bool { return s == "keys" }
	t.Cleanup(func() { carryCrashAfter = nil })
	applied, err := ApplyRestore(context.Background(), f.stopped(), "3.2.0", unreached)
	if err == nil || applied.Applied() {
		t.Fatalf("the restore went ahead: %+v", applied)
	}
	for _, r := range records() {
		if r["msg"] == listedLineLog {
			t.Errorf("a line of a restore that didn't happen is logged: %v", r["line"])
		}
	}
}

// An applied converted restore logs each line of its list once, as the restore's.
func TestAnAppliedConvertedRestoreLogsEachLineOnce(t *testing.T) {
	records := logRecords(t)
	f := stageOldBackup(t)
	applied, err := ApplyRestore(context.Background(), f.stopped(), "3.2.0", unreached)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	wantConverted(t, f.dir)
	wantEachLoggedOnce(t, listedLogged(t, records(), "restore", restoreListName), restoreListed(t, f.dir))
}

// A start that stops after the conversion (before the carry was kept): the next start finishes the restore, and
// the conversion's lines are logged once over both starts, when the restore is in place.
func TestARestoreRecoveredAtTheNextStartLogsEachLineOnce(t *testing.T) {
	records := logRecords(t)
	f := stageOldBackup(t)
	ctx := context.Background()
	if err := ConvertRestored(ctx, f.s.PendingRestorePath(), f.dir, "3.2.0", unreached, 1_700_000_000_000); err != nil {
		t.Fatal(err)
	}
	carryCrashAfter = func(s string) bool { return s == "missing-pictures" }
	if _, err := Carry(ctx, f.s.PendingRestorePath(), LiveDBPath(f.dir), filepath.Join(f.dir, newPicturesDir)); err == nil {
		t.Fatal("the carry didn't stop")
	}
	carryCrashAfter = nil
	applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	wantConverted(t, f.dir)
	wantEachLoggedOnce(t, listedLogged(t, records(), "restore", restoreListName), restoreListed(t, f.dir))
}

// An applied restore logs each missing picture once; one whose carry was kept at a start that then stopped logs it
// once over both starts.
func TestAnAppliedRestoreLogsEachMissingPictureOnce(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		name := "one start"
		if stopped {
			name = "stopped after the carry"
		}
		t.Run(name, func(t *testing.T) {
			records := logRecords(t)
			dir := t.TempDir()
			f := newCarryFilesIn(t, dir)
			if stopped {
				mustCarry(t, f)
			}
			applied, err := ApplyRestore(context.Background(), dir, "3.2.0", unreached)
			// Round 29: the carry kept at the start that stopped already made the missing picture plain, so the
			// carry again finds none missing; its report line is kept, and logged once.
			if err != nil || !applied.Applied() {
				t.Fatalf("ApplyRestore: %+v, %v", applied, err)
			}
			if n := missingLogged(t, records()); n != 1 {
				t.Errorf("the missing picture is logged %d times, want once", n)
			}
		})
	}
}

// The lines made after the upgrade's commit are logged once each, as the upgrade's.
func TestTheUpgradesAfterCommitLinesAreLoggedOnce(t *testing.T) {
	testClock(t)
	records := logRecords(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	locked := in.path("attic/icons/" + fingerprint(oldVer))
	removeForTest = func(p string) error {
		if p == locked {
			return &os.PathError{Op: "remove", Path: p, Err: os.ErrPermission}
		}
		return os.Remove(p)
	}
	t.Cleanup(func() { removeForTest = nil })
	in.mustUpgrade()
	stored := storedChanges(t, in.db)
	logged := listedLogged(t, records(), "upgrade", upgradeListName)
	wantEachLoggedOnce(t, logged, stored)
	after := 0
	for _, c := range stored {
		if c.Kind == ChangeOldFileNotRemoved {
			after++
		}
	}
	if after == 0 {
		t.Fatal("no line made after the commit: the check would pass on anything")
	}
}

// The tidy-up at a start logs each of its lines once, as the tidy-up's.
func TestTheTidyUpLinesAreLoggedOnce(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.mustUpgrade()
	in.put(outsideTempPrefix+"456/inside", []byte("x")) // a folder, which can't be removed as a file
	records := logRecords(t)
	if _, err := in.upgrade(); err != nil {
		t.Fatal(err)
	}
	byNotice, err := readChanges(context.Background(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := in.db.QueryRow(`SELECT id FROM notices WHERE kind = ?`, filesNotRemovedKind).Scan(&id); err != nil {
		t.Fatal(err)
	}
	wantEachLoggedOnce(t, listedLogged(t, records(), "tidy-up", tidyUpListName), byNotice[id])
}

// The line for a kind with no words says it is a fault in HOPS and where to report it; it promises nothing in
// Settings › Logs, which keeps lines only until HOPS next restarts (R22-2).
func TestTheLineWithNoWordsSaysToReportIt(t *testing.T) {
	got := WordsFor(Change{Kind: "no-such-kind"})
	want := "Your dashboards: HOPS changed something it has no words for here. This is a fault in HOPS, not something you did: please report it in " +
		"About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue. Nothing else to do"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// A backup's missing picture with no time names what Settings › Backups shows for such a backup (R22-4).
func TestABackupPictureGoneWithNoTimeSaysWhereItIs(t *testing.T) {
	one := alikeAsOne([]Change{{Kind: ChangeBackupPictureGone, Old: "hops-backup-a.db", New: "router"}})
	want := `Backups: one of your backups uses the picture "router", which HOPS couldn't find. If you restore it, what used ` +
		`that picture goes without it (a tile shows HOPS's plain icon, anything else has no icon, and a lost background shows what's behind it), and the restore's report says where (Settings › Backups shows a backup with no time in its name at the time its file was last ` +
		`saved). Nothing to do now`
	if len(one) != 1 || one[0].Words != want {
		t.Errorf("one:\ngot  %+v\nwant %q", one, want)
	}
	several := alikeAsOne([]Change{{Kind: ChangeBackupPictureGone, Old: "a.db", New: "router"}, {Kind: ChangeBackupPictureGone, Old: "b.db", New: "router"}})
	want = `Backups: 2 of your backups use the picture "router", which HOPS couldn't find. If you restore one of them, ` +
		`what used that picture goes without it (a tile shows HOPS's plain icon, anything else has no icon, and a lost background shows what's behind it), and the restore's report says where (Settings › Backups shows a backup with no time in its name at the time its file ` +
		`was last saved). Nothing to do now`
	if len(several) != 1 || several[0].Words != want {
		t.Errorf("several:\ngot  %+v\nwant %q", several, want)
	}
}
