package store

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// A backup put back by hand doesn't know HOPS's other backups, nor the pictures only they use: their files stay in the
// backups and pictures folders with no details. The other backup can be added again with its own pictures, and they
// aren't offered for Delete until that is done.

// putBackByHand is a HOPS whose hops.db doesn't know the 1 backup file (its name answered) in its backups folder, nor
// the picture that backup uses (f.sha), whose file is still in the pictures folder.
func putBackByHand(t *testing.T) (*backupFixture, string) {
	t.Helper()
	f := newBackupFixture(t)
	b := f.make(t, backupByYou)
	for _, q := range []string{`DELETE FROM backups`, `DELETE FROM backup_set_pictures`, `DELETE FROM backup_picture_sets`,
		`DELETE FROM icons WHERE picture_sha256 IS NOT NULL`, `DELETE FROM picture_files`} {
		mustExec(t, f.db, q)
	}
	return f, b.FileName
}

func addStray(t *testing.T, f *backupFixture, name string) *AddedBackup {
	t.Helper()
	gz, err := os.ReadFile(filepath.Join(f.s.Dir(), name))
	if err != nil {
		t.Fatal(err)
	}
	added, err := f.s.AddFromFile(context.Background(), bytes.NewReader(gz), testLimits)
	if err != nil {
		t.Fatal(err)
	}
	return added
}

func TestABackupAddedAgainTakesItsPicturesFromHOPSsOwnFolder(t *testing.T) {
	f, stray := putBackByHand(t)
	added := addStray(t, f, stray)
	pics, err := BackupPictures(context.Background(), f.db, added.Backup.ID)
	if err != nil || !slices.Equal(pics, []string{f.sha}) || added.PicturesLeftOut != 0 {
		t.Fatalf("the backup's pictures: %v (%d left out), %v; want its own icon, from HOPS's pictures folder", pics, added.PicturesLeftOut, err)
	}
	var media string
	var size int64
	if err := f.db.QueryRow(`SELECT media_type, bytes FROM picture_files WHERE sha256 = ?`, f.sha).Scan(&media, &size); err != nil ||
		media != "image/png" || size != int64(len(pngBytes("router"))) {
		t.Fatalf("the picture's details: %s, %d bytes, %v", media, size, err)
	}
	// It is the backup's now: no longer a leftover, and never deleted as one.
	list, err := f.s.List(context.Background())
	if err != nil || len(list.PictureFiles) != 0 {
		t.Fatalf("leftover pictures after the add: %+v, %v", list.PictureFiles, err)
	}
	if err := f.s.DeletePictureFileWithNoRow(context.Background(), f.sha+".png"); !errors.Is(err, ErrNoLeftover) {
		t.Fatalf("deleting it as a leftover = %v", err)
	}
	// The backup downloads whole.
	if missing, err := f.s.MissingPictures(context.Background(), added.Backup.FileName); err != nil || len(missing) != 0 {
		t.Fatalf("missing from its download: %v, %v", missing, err)
	}
}

// A file in the pictures folder is taken only when it is that picture: never one changed since, a link, or nothing.
func TestABackupAddedAgainTakesOnlyItsOwnPictures(t *testing.T) {
	for what, spoil := range map[string]func(t *testing.T, path string) error{
		"changed": func(_ *testing.T, path string) error { return os.WriteFile(path, pngBytes("another"), 0o600) },
		"gone":    func(_ *testing.T, path string) error { return os.Remove(path) },
		"a link": func(t *testing.T, path string) error {
			away := filepath.Join(t.TempDir(), "p.png")
			if err := os.Rename(path, away); err != nil {
				return err
			}
			return os.Symlink(away, path)
		},
	} {
		t.Run(what, func(t *testing.T) {
			f, stray := putBackByHand(t)
			if err := spoil(t, filepath.Join(f.p.Dir(), f.sha+".png")); err != nil {
				t.Fatal(err)
			}
			added := addStray(t, f, stray)
			if pics, err := BackupPictures(context.Background(), f.db, added.Backup.ID); err != nil || len(pics) != 0 || added.PicturesLeftOut != 1 {
				t.Fatalf("pictures %v, %d left out, %v; want the backup added without it, and said", pics, added.PicturesLeftOut, err)
			}
		})
	}
}

// Task 9.07: a backup from an older HOPS restored while another backup isn't in the list yet (the steps to put a backup
// back by hand lead there): the start after the restore tidies the old files, and keeps the pictures only that other
// backup uses, so it is added again with them.
func TestAStartAfterAnOlderBackupsRestoreKeepsThePicturesOfABackupNotInTheList(t *testing.T) {
	ctx := context.Background()
	f, stray := putBackByHand(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	closeDB(t, in.db)
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(mustRead(t, in.dir, "hops.db")), testLimits)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.StageRestore(ctx, added.Backup.FileName, newHash); err != nil {
		t.Fatal(err)
	}
	applied, err := ApplyRestore(ctx, f.stopped(), "3.2.0", unreached)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	wantConverted(t, f.dir)
	live := openLiveDB(t, f.dir)
	if res, err := Upgrade(ctx, live, f.dir, "3.2.0", nil, nil, oldNow); err != nil || res.Form != FormNew || res.NotRecorded != nil {
		t.Fatalf("the start after the restore: %+v, %v", res, err)
	}
	if !there(filepath.Join(f.p.Dir(), f.sha+".png")) {
		t.Error("the start deleted the picture only the other backup uses")
	}
	after := &backupFixture{db: live, dir: f.dir, p: f.p, s: NewBackupService(live, f.dir, f.p, func() BackupKeep { return BackupKeep{Count: 100} })}
	if again := addStray(t, after, stray); again.PicturesLeftOut != 0 {
		t.Errorf("the other backup came back without %d of its pictures", again.PicturesLeftOut)
	}
}

// While HOPS has no details of a backup file, the leftover pictures may be its: they can't be deleted yet, and the
// words say which files are in the way and what to do with them. Then all is as it was.
func TestLeftoverPicturesWaitForTheBackupFilesThatMayNeedThem(t *testing.T) {
	ctx := context.Background()
	f, stray := putBackByHand(t)
	list, err := f.s.List(ctx)
	if err != nil || len(list.PictureFiles) != 1 {
		t.Fatalf("leftover pictures: %+v, %v", list.PictureFiles, err)
	}
	const one = "1 leftover picture, which no dashboard or backup in the list uses. You can't delete it yet: the backup file " +
		"below the list, which HOPS has no details of, may need it. If you want that backup, click the down-arrow button " +
		"(Download) on the file's row, then add it with Add a backup from a file. Then click the bin button (Delete) on the " +
		"file's row, and you can delete the leftover picture here."
	if list.PictureFilesWait != one {
		t.Fatalf("words:\n%s\nwant:\n%s", list.PictureFilesWait, one)
	}
	wait, err := f.s.LeftoverPicturesWait(ctx, 1)
	if err != nil || wait != one {
		t.Fatalf("the server's own answer: %q, %v", wait, err)
	}
	// Check database sends the admin there too, and doesn't name a button that isn't offered.
	res := DatabaseCheck{DB: f.db, Pictures: f.p, Backups: f.s, Trigger: dbcheck.CheckByButton}.Run(ctx)
	found := false
	for _, c := range res.Findings {
		if strings.Contains(c.Text, "pictures folder holds 1 picture file") {
			found = true
			wantWords(t, c.Text, "that no dashboard, list or backup in HOPS's list uses", "1 backup file HOPS has no details of may need it",
				"Settings › Backups says what to do")
			if strings.Contains(c.Text, "click Delete leftover pictures") {
				t.Errorf("names a button that isn't there: %q", c.Text)
			}
		}
	}
	if !found {
		t.Errorf("Check database says nothing of the picture: %+v", res.Findings)
	}

	// Many of each, and the files' own row names.
	if got := leftoverPicturesWaitWords(1500, 2); !strings.HasPrefix(got, "1,500 leftover pictures, which no dashboard or backup in the list "+
		"uses. You can't delete them yet: the 2 backup files below the list, which HOPS has no details of, may need them. For each of those "+
		"backups you want, ") || !strings.HasSuffix(got, "Then click the bin button (Delete) on each file's row, and you can delete the leftover pictures here.") {
		t.Errorf("many: %s", got)
	}

	// The backup added again, then its file deleted: nothing is left over, and nothing waits.
	addStray(t, f, stray)
	extra := strings.Repeat("ab", 32) + ".png"
	if err := os.WriteFile(filepath.Join(f.p.Dir(), extra), pngBytes("extra"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.s.DeleteBackupFileWithNoRow(ctx, stray); err != nil {
		t.Fatal(err)
	}
	list, err = f.s.List(ctx)
	if err != nil || list.PictureFilesWait != "" || len(list.PictureFiles) != 1 || list.PictureFiles[0].Name != extra {
		t.Fatalf("after: %+v, %q, %v", list.PictureFiles, list.PictureFilesWait, err)
	}
	if wait, err := f.s.LeftoverPicturesWait(ctx, 1); err != nil || wait != "" {
		t.Fatalf("still waits: %q, %v", wait, err)
	}
}

// Every backup file the list shows can be downloaded and deleted, whatever its name: a copy put there by hand is often
// called "… (1)", and while it is there the leftover pictures wait for it.
func TestABackupFileOfAnyNameCanBeDownloadedAndDeleted(t *testing.T) {
	ctx := context.Background()
	f := newBackupFixture(t)
	f.make(t, backupByYou)
	name := "hops-backup-2026-01-01_00-00-00Z_manual (1), été.db.gz"
	if err := os.WriteFile(filepath.Join(f.s.Dir(), name), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := f.s.List(ctx)
	if err != nil || len(list.FilesWithNoRow) != 1 || list.FilesWithNoRow[0].Name != name {
		t.Fatalf("listed: %+v, %v", list, err)
	}
	if path, _, err := f.s.BackupFileWithNoRow(ctx, name); err != nil || path != filepath.Join(f.s.Dir(), name) {
		t.Fatalf("Download: %q, %v", path, err)
	}
	if err := f.s.DeleteBackupFileWithNoRow(ctx, name); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	for _, bad := range []string{"../hops-backup-x.db", "hops-backup-x/../../hops.db", `..\hops-backup-x.db`, "hops.db", ""} {
		if err := f.s.DeleteBackupFileWithNoRow(ctx, bad); !errors.Is(err, ErrNotABackupName) && !errors.Is(err, ErrNoLeftover) {
			t.Errorf("Delete %q = %v", bad, err)
		}
	}
}
