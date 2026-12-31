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
	if _, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached); err != nil {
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
	// Shortened (owner, 2026-12-10, review 3.6e-h): whether HOPS has its own copy doesn't change what the admin does.
	if want := "Only an older backup used this picture. A restore never uses this file, so deleting it changes nothing: " +
		"if you restore that backup, what used this picture goes without it (a tile shows HOPS's plain icon, anything else has no icon, and a lost background shows what's behind it), and the restore's report says " +
		"where, whether you delete it or not"; OldBackupPictureRestore[OwnCopyNone] != want {
		t.Fatalf("OldBackupPictureRestore none:\n got %q\nwant %q", OldBackupPictureRestore[OwnCopyNone], want)
	}
	if want := "Only an older backup used this picture. A restore never uses this file, so deleting it changes nothing " +
		"for a restore"; OldBackupPictureRestore[OwnCopyUnread] != want {
		t.Fatalf("OldBackupPictureRestore unread:\n got %q\nwant %q", OldBackupPictureRestore[OwnCopyUnread], want)
	}
	if _, ok := KeepOldPicture["picture"]; ok {
		t.Fatal("a picture only an older backup used has words for keeping it by Download")
	}
	const free = "Nothing to do; to free the space, delete it on Settings › Backups under \"Old files HOPS no longer uses\""
	const unused = "HOPS and its restores don't use it. " + free
	lost := func(state string) string {
		return "HOPS's data folder: HOPS's copy of a picture an older backup used is " + state + ". If you restore that backup, " +
			"what used that picture goes without it (a tile shows HOPS's plain icon, anything else has no icon, and a lost background shows what's behind it), and the restore's report says where. Nothing to do. The old " +
			"file left behind isn't used; to free the space, delete it on Settings › Backups under \"Old files HOPS no longer uses\""
	}
	for _, c := range []struct {
		c    Change
		want string
	}{
		{Change{Kind: ChangeCopyUnchecked, Old: "attic/icons/x", Reason: reasonCopyMissing}, lost("missing")},
		{Change{Kind: ChangeCopyUnchecked, Old: "attic/icons/x", Reason: reasonCopyDamaged}, lost("damaged")},
		{Change{Kind: ChangeCopyUnchecked, Old: "attic/icons/x", Reason: reasonChangedSince}, "HOPS's data folder: a picture " +
			"file an older backup used changed during the upgrade, so HOPS left it where it was. " + unused},
		{Change{Kind: ChangeCopyUnchecked, Old: "attic/backgrounds/y", Reason: reasonAppearedSince}, "HOPS's data folder: a " +
			"picture file an older backup used appeared during the upgrade, so HOPS left it where it was. " + unused},
		{Change{Kind: ChangeCopyUnchecked, Old: "attic/icons/x", Reason: reasonOldUnreadable}, "HOPS's data folder: HOPS " +
			"couldn't read a picture file an older backup used, so it left it where it was. " + unused},
		{Change{Kind: ChangeCopyUnchecked, Old: "backups/.images/b/icons/z.png", Reason: reasonCopyMissing}, lost("missing")},
	} {
		if got := WordsFor(c.c); got != c.want {
			t.Errorf("%s %s:\n got %q\nwant %q", c.c.Old, c.c.Reason, got, c.want)
		}
		// Its level agrees with its words: nothing to do (review 3.6e-h, R29 5).
		if c.c.LookAt() {
			t.Errorf("%s %s: a line to look at, but it says Nothing to do", c.c.Old, c.c.Reason)
		}
	}
}
