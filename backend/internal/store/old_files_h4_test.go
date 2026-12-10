package store

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Review 3.6e-g H4 (owner, 2026-12-10): what a restore of an older backup really does with a picture only an old
// folder still holds (the folder of deleted pictures HOPS kept for backups): it never reads that folder. It takes the
// backup's pictures only from HOPS's own copies, so with HOPS's copy gone, what used the picture is shown plain and the
// restore's report says where, whether the old file is there or not. The Delete question and the report line say this.
func TestARestoreNeverTakesAPictureFromTheOldFolders(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json")
	mustExec(t, in.db, `UPDATE config SET data = json_set(data, '$.dashboards[0].tabs[0].root.children[0].iconUrl', '/icons/a.png')`)
	_ = in.db.Close()
	dbRaw, err := os.ReadFile(in.path("hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	man := ArchiveManifest{Format: archiveFormat, FormatVersion: 1, HOPSVersion: "3.1.0", CreatedAt: "2026-10-01T10:00:00Z",
		Backup: "hops-backup-2026-10-01_09-00-00Z_manual.db", BackupCreatedAt: "2026-10-01T09:00:00Z", Missing: []string{},
		Files: []ArchiveFile{{Path: "hops.db", Size: int64(len(dbRaw)), SHA256: fingerprint(dbRaw)},
			{Path: "icons/a.png", Size: int64(len(mineIcon)), SHA256: fingerprint(mineIcon)}}}
	manRaw, _ := json.Marshal(man)
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(rezip(t, map[string][]byte{"hops.db": dbRaw, "icons/a.png": mineIcon,
		"manifest.json": manRaw})), testLimits)
	if err != nil {
		t.Fatalf("AddFromFile: %v", err)
	}
	// HOPS's own copy is lost; the picture's bytes are only in the old folder of deleted pictures (and the old icons
	// folder), as after an upgrade that kept them because HOPS's copy was missing.
	own := filepath.Join(f.dir, newPicturesDir, fileName(fingerprint(mineIcon), "image/png"))
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	putOld(t, f.dir, "attic/icons/"+fingerprint(mineIcon), string(mineIcon))
	putOld(t, f.dir, "icons/a.png", string(mineIcon))
	if _, err := f.s.StageRestore(ctx, added.Backup.FileName, newHash); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyRestore(ctx, f.dir, "3.2.0", unreached); err != nil {
		t.Fatal(err)
	}
	live := openLiveDB(t, f.dir)
	if n := count(t, live, `SELECT count(*) FROM removed_pictures r JOIN picture_removals p ON p.id = r.removal_id
WHERE p.event = 'restore' AND r.address LIKE '%icons/a.png'`); n != 1 {
		t.Fatal("the restore took the picture from an old folder: it isn't listed as removed")
	}
	if _, err := os.Stat(own); err == nil {
		t.Fatal("the restore copied the picture back from an old folder")
	}
}

// Review 3.6e-g H4, H5: a picture only an older backup used (in the folder of deleted pictures HOPS kept for backups,
// or with an added backup) has no Download and no upload advice: its report line says what a restore really does,
// and the list's Delete question says the same (OldBackupPictureRestore, the browser's OLD_BACKUP_PICTURE_RESTORE).
func TestAPictureOnlyAnOlderBackupUsedIsSaidAsARestoreSeesIt(t *testing.T) {
	const restore = "A restore doesn't use the file: HOPS restores an older backup's pictures only from its own copies, so " +
		"keeping or deleting it changes nothing for a restore; what used a picture HOPS has no copy of shows the plain " +
		"icon or background, and the restore's report says where"
	if OldBackupPictureRestore != restore {
		t.Fatalf("OldBackupPictureRestore:\n got %q\nwant %q", OldBackupPictureRestore, restore)
	}
	if _, ok := KeepOldPicture["picture"]; ok {
		t.Fatal("a picture only an older backup used has words for keeping it by Download")
	}
	next := ". Nothing to do; if you don't need it, to delete it: Settings › Backups lists it under \"Old files HOPS no " +
		"longer uses\", with the bin button (Delete)"
	attic := "a file in the folder of deleted pictures HOPS kept for backups"
	for _, c := range []struct {
		c    Change
		want string
	}{
		{Change{Kind: ChangeCopyUnchecked, Old: "attic/icons/x", Reason: reasonCopyMissing}, "HOPS's data folder: HOPS's own " +
			"copy of " + attic + " is missing, so HOPS kept the old file where it was. " + restore + next},
		{Change{Kind: ChangeCopyUnchecked, Old: "attic/icons/x", Reason: reasonCopyDamaged}, "HOPS's data folder: HOPS's own " +
			"copy of " + attic + " is damaged, so HOPS kept the old file where it was. " + restore + next},
		{Change{Kind: ChangeCopyUnchecked, Old: "attic/icons/x", Reason: reasonChangedSince}, "HOPS's data folder: " + attic +
			" changed after HOPS read it for the upgrade, so HOPS left it where it was and doesn't use it. " + restore + next},
		{Change{Kind: ChangeCopyUnchecked, Old: "attic/backgrounds/y", Reason: reasonAppearedSince}, "HOPS's data folder: a " +
			"file in the folder of deleted pictures HOPS kept for backups appeared after HOPS read the folder for the upgrade, " +
			"so HOPS left it where it was and doesn't use it. " + restore + next},
		{Change{Kind: ChangeCopyUnchecked, Old: "attic/icons/x", Reason: reasonOldUnreadable}, "HOPS's data folder: HOPS " +
			"couldn't read " + attic + " to check its own copy, so it left the file where it was and doesn't use it. " +
			restore + next},
		{Change{Kind: ChangeCopyUnchecked, Old: "backups/.images/b/icons/z.png", Reason: reasonCopyMissing}, "HOPS's data " +
			"folder: HOPS's own copy of a picture that came with one of your added backups is missing, so HOPS kept the old " +
			"file where it was. " + restore + next},
	} {
		if got := WordsFor(c.c); got != c.want {
			t.Errorf("%s %s:\n got %q\nwant %q", c.c.Old, c.c.Reason, got, c.want)
		}
	}
}
