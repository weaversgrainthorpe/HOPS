package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Review 3.6e-j L2 (tenet 12, R29, owner J1 "a"): an old icon or background that changed or appeared during the upgrade
// is one HOPS keeps no picture of, so HOPS never knows its name; the report's line says to rename it after uploading it,
// in the same words as its row's Delete question (written once: renameOldPictureWords), counted for several.
func TestAChangedOrAppearedOldPicturesLineSaysToRenameIt(t *testing.T) {
	place := `Settings › Backups lists it under "` + OldFilesHeading + `", with the bin button (Delete)`
	wantLine(t, Change{Kind: ChangeCopyUnchecked, Old: "icons/c.png", Reason: reasonAppearedSince},
		"HOPS's data folder: a file in HOPS's old icons folder appeared after HOPS read the folder for the upgrade, so HOPS "+
			"left it where it was and doesn't use it. To use it, if it is a picture: on Settings › Backups, under \""+
			OldFilesHeading+"\", first download it (the down-arrow button (Download) on its row), then on Settings › Icons "+
			"click Upload icons and choose the downloaded file. HOPS doesn't know its name, so Upload icons names it after the "+
			"file: rename it with its Edit… on Settings › Icons. If you don't want it back, to delete it: "+place+".")
	several, ok := copyUncheckedWords(Change{Kind: ChangeCopyUnchecked, Old: "backgrounds/a.png", Reason: reasonChangedSince}, some{2})
	want := "HOPS's data folder: 2 files in HOPS's old backgrounds folder changed after HOPS read them for the upgrade, so " +
		"HOPS left them where they were and doesn't use them. To use them, if they are pictures: on Settings › Backups, " +
		"under \"" + OldFilesHeading + "\", first download them (the down-arrow button (Download) on each one's row), then " +
		"on Settings › Backgrounds click Upload backgrounds and choose the downloaded files. HOPS doesn't know their names, " +
		"so Upload backgrounds names them after the files: rename them with their Edit… on Settings › Backgrounds. If you don't " +
		"want them back, to delete them: Settings › Backups lists them under \"" + OldFilesHeading + "\", each with the bin " +
		"button (Delete)"
	if !ok || several != want {
		t.Errorf("several:\n got %q\nwant %q", several, want)
	}
	// The row's Delete question says the same words (the browser's RENAME_OLD_PICTURE).
	if RenameOldPicture["icon"] != renameOldPictureWords("icon", some{1}) ||
		RenameOldPicture["background"] != renameOldPictureWords("background", some{1}) {
		t.Errorf("not written once: %v", RenameOldPicture)
	}
}

// Review 3.6e-j L3 and L6 (tenet 12, R29): an empty old folder whose Delete fails says "folder", in one lead the page
// keeps ("Couldn't delete the folder: …, so the folder is still there"); a file under a linked old folder points at
// "the folder that folder links to", as the row's 409 does.
func TestAnOldFoldersFailedDeleteCallsItAFolder(t *testing.T) {
	ctx := context.Background()
	const button = ", then click the bin button (Delete) on its row again"
	refused := func(string) error { return &fs.PathError{Op: "remove", Path: "x", Err: syscall.EACCES} }
	f := newBackupFixture(t)
	if err := os.MkdirAll(filepath.Join(f.dir, "icons", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.s.SetHooks(BackupHooks{Remove: refused})
	if w := plainOf(f.s.DeleteOldFile(ctx, "icons/sub")); w != "couldn't delete the folder: HOPS wasn't allowed to delete "+
		"it, so the folder is still there. "+plainerr.DataFolderCheckSentence+button {
		t.Errorf("a folder: %q", w)
	}
	g := newBackupFixture(t)
	away := t.TempDir()
	putOld(t, away, "a.png", "a")
	if err := os.Symlink(away, filepath.Join(g.dir, "icons")); err != nil {
		t.Fatal(err)
	}
	g.s.SetHooks(BackupHooks{Remove: refused})
	if w := plainOf(g.s.DeleteOldFile(ctx, "icons/a.png")); w != "couldn't delete the file: HOPS wasn't allowed to delete it, "+
		"so the file is still there. Check that HOPS can use the folder that folder links to"+button {
		t.Errorf("a linked folder's file: %q", w)
	}
}

// Review 3.6e-j L4 (R2): when HOPS can't read its list of icons while finding an old picture's name, the Old files list
// fails with its can't-load words (the page adds Retry) and Download fails with its own words; never a quiet fall-back
// to the file's code name.
func TestAnOldPicturesNameThatCantBeReadIsAFailure(t *testing.T) {
	f := newBackupFixture(t) // the icon "Router", f.sha
	ctx := context.Background()
	putOld(t, f.dir, "icons/3fa9c0e1d2b34f5a6b7c8d9e0f1a2b3c.png", string(pngBytes("router")))
	if err := os.Remove(filepath.Join(f.dir, "pictures", f.sha+".png")); err != nil {
		t.Fatal(err)
	}
	mustExec(t, f.db, `ALTER TABLE icons RENAME TO icons_away`) // the list of icons can't be read
	list, err := f.s.OldFiles(ctx)
	if w := plainOf(err); list != nil || w != oldFilesFailed {
		t.Errorf("the list: %v, %q", list, w)
	}
	file, _, _, name, err := f.s.OpenOldPicture(ctx, "icons/3fa9c0e1d2b34f5a6b7c8d9e0f1a2b3c.png")
	if file != nil {
		_ = file.Close()
	}
	if w := plainOf(err); file != nil || name != "" || w != "couldn't download the file: HOPS couldn't read its list of "+
		"icons. "+plainerr.DataFolderCheckSentence+", then click the down-arrow button (Download) on its row again" {
		t.Errorf("the download: %v %q, %q", file, name, w)
	}
	if errors.Is(err, ErrNoLeftover) {
		t.Errorf("said as gone: %v", err)
	}
}

// Review 3.6e-j L7 (R29, tenet 12): a backup's Download that fails while making its file has one lead, as its sister
// (archiveFileUnreadable) does.
func TestABackupDownloadThatCantBeMadeHasOneLead(t *testing.T) {
	if want := "couldn't download the backup: HOPS couldn't make its download file. " + plainerr.DataFolderCheckSentence +
		", then click the down-arrow button (Download) on its row again"; archiveFailed != want {
		t.Errorf("got %q\nwant %q", archiveFailed, want)
	}
}

// Review 3.6e-j L7: the Download's other failure while making the file says the same lead, never a picture's file name.
func TestABackupDownloadWithAChangedPictureHasOneLead(t *testing.T) {
	f := newBackupFixture(t)
	b := f.make(t, backupByYou)
	if err := os.WriteFile(filepath.Join(f.dir, "pictures", f.sha+".png"), pngBytes("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, done, err := f.s.BuildArchive(context.Background(), b.FileName)
	if done != nil {
		done()
	}
	if w := plainOf(err); w != "couldn't download the backup: one of its pictures isn't the picture HOPS recorded (its "+
		"file was changed). Run Check database on Settings › Database, then click the down-arrow button (Download) on its "+
		"row again" {
		t.Errorf("got %q", w)
	}
}
