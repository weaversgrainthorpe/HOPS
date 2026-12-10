package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
)

// Review 3.6e-g H3: a Download HOPS can't make because it can't open the old folder, or read the file, says it of the
// download ("couldn't download", "nothing was downloaded", click Download again), never of a delete; with HOPS's one
// data-folder sentence.
func TestAnOldPictureHOPSCantOpenForDownloadIsSaidAsADownload(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Log("running as root: permissions can't be tested")
		return
	}
	f := newBackupFixture(t)
	ctx := context.Background()
	putOld(t, f.dir, "icons/mine.png", string(pngBytes("mine")))
	const check = plainerr.DataFolderCheckSentence
	file := filepath.Join(f.dir, "icons", "mine.png")
	if err := os.Chmod(file, 0); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := f.s.OpenOldPicture(ctx, "icons/mine.png")
	if w := plainOf(err); w != "couldn't download the file: HOPS couldn't read it, so nothing was downloaded. "+check+
		", then click the down-arrow button (Download) on its row again" {
		t.Errorf("a file HOPS can't read: %q", w)
	}
	_ = os.Chmod(file, 0o600)
	folder := filepath.Join(f.dir, "icons")
	if err := os.Chmod(folder, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })
	_, _, _, err = f.s.OpenOldPicture(ctx, "icons/mine.png")
	if w := plainOf(err); w != "couldn't download the file: HOPS couldn't open the folder it is in, so nothing was "+
		"downloaded. "+check+", then click the down-arrow button (Download) on its row again" {
		t.Errorf("a folder HOPS can't open: %q", w)
	}
	err = f.s.DeleteOldFile(ctx, "icons/mine.png")
	if w := plainOf(err); w != "couldn't delete the file: HOPS couldn't open the folder it is in, so nothing was "+
		"deleted. "+check+", then click the bin button (Delete) on its row again" {
		t.Errorf("Delete in a folder HOPS can't open: %q", w)
	}
}
