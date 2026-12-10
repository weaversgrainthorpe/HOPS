package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Review 3.6e-g H7: an old folder at the top of the data folder that is a link HOPS can't follow is said by why: the
// place it names isn't there (a disk that isn't connected), HOPS isn't allowed to open it, or anything else (a link
// that loops). The list's row and Delete and Download carry the reason.
func TestALinkedOldFolderHOPSCantFollowSaysWhy(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Log("running as root: permissions can't be tested")
		return
	}
	ctx := context.Background()
	rowOf := func(f *backupFixture) OldFile {
		t.Helper()
		got, err := f.s.OldFiles(ctx)
		if err != nil {
			t.Fatalf("OldFiles: %v", err)
		}
		for _, o := range got {
			if o.Path == "icons" {
				return o
			}
		}
		t.Fatalf("no row for the icons link: %+v", got)
		return OldFile{}
	}
	whyOf := func(err error) string {
		var u *OldFolderUnreachableError
		if !errors.As(err, &u) || !errors.Is(err, ErrOldFolderUnreachable) {
			t.Fatalf("not unreachable: %v", err)
		}
		return u.Why
	}
	cases := []struct {
		name, want string
		make       func(t *testing.T, link string)
	}{
		{"away", FolderAway, func(t *testing.T, link string) {
			if err := os.Symlink(filepath.Join(t.TempDir(), "not-there"), link); err != nil {
				t.Fatal(err)
			}
		}},
		{"a folder above it HOPS may not open", FolderDenied, func(t *testing.T, link string) {
			private := filepath.Join(t.TempDir(), "private")
			if err := os.MkdirAll(filepath.Join(private, "icons"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(private, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(private, 0o755) })
			if err := os.Symlink(filepath.Join(private, "icons"), link); err != nil {
				t.Fatal(err)
			}
		}},
		{"the folder itself HOPS may not open", FolderDenied, func(t *testing.T, link string) {
			icons := filepath.Join(t.TempDir(), "icons")
			if err := os.MkdirAll(icons, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(icons, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(icons, 0o755) })
			if err := os.Symlink(icons, link); err != nil {
				t.Fatal(err)
			}
		}},
		{"a link that loops", FolderUnopened, func(t *testing.T, link string) {
			if err := os.Symlink(link, link); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newBackupFixture(t)
			c.make(t, filepath.Join(f.dir, "icons"))
			if row := rowOf(f); row.Unreachable != c.want || row.UnreachableWords != oldFolderRowWords[c.want] {
				t.Errorf("row: unreachable = %q %q, want %q", row.Unreachable, row.UnreachableWords, c.want)
			}
			if got := whyOf(f.s.DeleteOldFile(ctx, "icons/a.png")); got != c.want {
				t.Errorf("Delete: why = %q, want %q", got, c.want)
			}
			_, _, _, _, err := f.s.OpenOldPicture(ctx, "icons/a.png")
			if got := whyOf(err); got != c.want {
				t.Errorf("Download: why = %q, want %q", got, c.want)
			}
		})
	}
}

// The words for each reason, exact (review 3.6e-g H7): "connect the disk" only when the place isn't there.
func TestALinkedOldFolderHOPSCantFollowIsSaidByWhy(t *testing.T) {
	// Review 3.6e-h J3: a link HOPS can't open for another reason is the link's fault: check where it points.
	rows := map[string]string{
		FolderAway:     "HOPS can't list the old files in it: check that the disk it is on is connected, then reload the page",
		FolderDenied:   "HOPS isn't allowed to open the folder this links to, so its old files can't be listed: let HOPS read that folder, then reload the page",
		FolderUnopened: "HOPS can't open the folder this links to (a link to itself, say), so its old files can't be listed: check where the link points, then reload the page",
	}
	for why, w := range rows {
		if oldFolderRowWords[why] != w {
			t.Errorf("row %s:\n got %q\nwant %q", why, oldFolderRowWords[why], w)
		}
	}
	answers := map[string][2]string{
		FolderAway: {"Couldn't delete the file: that folder links to a disk HOPS can't reach, so the file is still there. Check that the disk is connected, then click the bin button (Delete) on its row again.",
			"Couldn't download the file: that folder links to a disk HOPS can't reach. Check that the disk is connected, then click the down-arrow button (Download) on its row again."},
		FolderDenied: {"Couldn't delete the file: HOPS isn't allowed to open the folder that folder links to, so the file is still there. Let HOPS change it, then click the bin button (Delete) on its row again.",
			"Couldn't download the file: HOPS isn't allowed to open the folder that folder links to. Let HOPS read it, then click the down-arrow button (Download) on its row again."},
		FolderUnopened: {"Couldn't delete the file: HOPS can't open the folder that folder links to, so the file is still there. Check where the link points, then click the bin button (Delete) on its row again.",
			"Couldn't download the file: HOPS can't open the folder that folder links to. Check where the link points, then click the down-arrow button (Download) on its row again."},
	}
	for why, w := range answers {
		err := &Failure{Err: &OldFolderUnreachableError{Why: why}}
		if got := OldFolderUnreachableAnswer(err, false); got != w[0] {
			t.Errorf("Delete %s:\n got %q\nwant %q", why, got, w[0])
		}
		if got := OldFolderUnreachableAnswer(err, true); got != w[1] {
			t.Errorf("Download %s:\n got %q\nwant %q", why, got, w[1])
		}
	}
}
