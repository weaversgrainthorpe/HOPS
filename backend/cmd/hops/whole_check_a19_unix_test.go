//go:build !windows

package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// R17-1: whoever can write in the backup's folder can't lead a root who unpacks one there into another folder, or into handing
// over a file that only root may read.

// rootThere stands in for root in a folder of account 1001's; given is what it gave away.
func rootThere(given *[]string) accountOps {
	return accountOps{on: selfinstall.Linux, euid: func() int { return 0 }, sudo: func() bool { return true },
		owner: func(fs.FileInfo) fileInfo { return fileInfo{uid: 1001} },
		give:  func(f *os.File, _, _ int) error { *given = append(*given, f.Name()); return nil }}
}

type unpackEnd struct {
	code int
	said string
}

// startUnpack unpacks p meanwhile, as acct.
func startUnpack(p string, acct accountOps) <-chan unpackEnd {
	done := make(chan unpackEnd, 1)
	go func() {
		var out, said bytes.Buffer
		code := unpackBackup([]string{p}, &out, &said, "/srv/hops", acct)
		done <- unpackEnd{code, out.String() + said.String()}
	}()
	return done
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range list {
		names = append(names, e.Name())
	}
	return names
}

const copyTheBackup = " Nothing was changed. Copy the backup itself into the same folder under a new name, then type the line again with that name.\n"

// The backup is a named pipe, and its folder is swapped for a link to another one while root reads it: root made its file in that other
// folder. A pipe is refused before it is read.
func TestUnpackBackup_AFolderSwappedWhileAPipeIsRead(t *testing.T) {
	packed, err := os.ReadFile(packedBackup(t))
	if err != nil {
		t.Fatal(err)
	}
	top, other := t.TempDir(), t.TempDir()
	dir := filepath.Join(top, "theirs")
	p := filepath.Join(dir, "a.db.gz")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	read := make(chan error, 1) // once somebody reads the pipe
	go func() {
		w, err := os.OpenFile(p, os.O_WRONLY, 0) // waits for whoever reads it
		if err == nil {
			err = errors.Join(os.Rename(dir, dir+"-moved"), os.Symlink(other, dir))
			_, _ = w.Write(packed)
			_ = w.Close()
		}
		read <- err
	}()
	var given []string
	end := <-startUnpack(p, rootThere(&given))
	if want := "Couldn't unpack " + p + ": it isn't a plain file." + copyTheBackup; end.code != 1 || end.said != want {
		t.Errorf("exit %d\n got %s\nwant %s", end.code, end.said, want)
	}
	if made := files(t, other); len(made) != 0 || len(given) != 0 {
		t.Errorf("made %v in the other folder, gave %v", made, given)
	}
	select {
	case err := <-read:
		t.Errorf("it read the pipe (%v)", err)
	default: // lets the writer go
		r, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			t.Fatal(err)
		}
		<-read
		_ = r.Close()
	}
}

// A pipe nobody writes to never holds the command up.
func TestUnpackBackup_APipeIsRefusedAtOnce(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.db.gz")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	var given []string
	done := startUnpack(p, rootThere(&given))
	select {
	case end := <-done:
		if want := "Couldn't unpack " + p + ": it isn't a plain file." + copyTheBackup; end.code != 1 || end.said != want {
			t.Errorf("exit %d\n got %s\nwant %s", end.code, end.said, want)
		}
	case <-time.After(5 * time.Second):
		t.Error("it waits on the pipe")
		if w, err := os.OpenFile(p, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = w.Close()
			<-done
		}
	}
}

// The backup is a link to a packed file that only root may read: its content was given to the folder's account.
func TestUnpackBackup_ALinkIsRefused(t *testing.T) {
	secret := packedBackup(t)
	for name, c := range map[string]struct {
		link func(to, at string) error
		to   string
		why  string
	}{
		"a link":                {os.Symlink, secret, "it is a link to another file."},
		"a link to nothing":     {os.Symlink, secret + "-none", "it is a link to another file."},
		"a link in its folder":  {os.Symlink, "b.db.gz", "it is a link to another file."},
		"a folder of that name": {func(_, at string) error { return os.Mkdir(at, 0o700) }, "", "it isn't a plain file."},
	} {
		dir := t.TempDir()
		p := filepath.Join(dir, "a.db.gz")
		if raw, err := os.ReadFile(secret); err != nil || os.WriteFile(filepath.Join(dir, "b.db.gz"), raw, 0o600) != nil {
			t.Fatal("test set-up")
		}
		if err := c.link(c.to, p); err != nil {
			t.Fatal(err)
		}
		var given []string
		end := <-startUnpack(p, rootThere(&given))
		if want := "Couldn't unpack " + p + ": " + c.why + copyTheBackup; end.code != 1 || end.said != want {
			t.Errorf("%s: exit %d\n got %s\nwant %s", name, end.code, end.said, want)
		}
		if len(given) != 0 {
			t.Errorf("%s: gave away %v", name, given)
		}
		if left := files(t, dir); len(left) != 2 {
			t.Errorf("%s: the folder holds %v", name, left)
		}
	}
}

// Its folder is swapped once the file is made: all that follows still happens in the folder it opened, so nothing is made, removed or
// given away in the other one.
func TestUnpackBackup_AFolderSwappedLaterChangesNothingElsewhere(t *testing.T) {
	p, other := packedBackup(t), t.TempDir()
	dir, moved := filepath.Dir(p), filepath.Dir(p)+"-moved"
	unpacked := "unpacked-" + strings.TrimSuffix(filepath.Base(p), ".gz")
	theirs := filepath.Join(other, unpacked+".unpack-tmp")
	if err := os.WriteFile(theirs, []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	var given []string
	acct := rootThere(&given)
	acct.give = func(*os.File, int, int) error {
		if err := os.Rename(dir, moved); err != nil {
			return err
		}
		return os.Symlink(other, dir)
	}
	<-startUnpack(p, acct)
	if raw, err := os.ReadFile(theirs); err != nil || string(raw) != "theirs" || len(files(t, other)) != 1 {
		t.Errorf("the other folder holds %v, its file %q (%v)", files(t, other), raw, err)
	}
	if got := files(t, moved); len(got) != 2 || got[1] != unpacked {
		t.Errorf("the folder it opened holds %v, want the backup and %s", got, unpacked)
	}
}

// A packed file that isn't a backup HOPS can use is given to nobody: it is looked at before the new file is handed over.
func TestUnpackBackup_OnlyABackupIsGivenAway(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.db.gz")
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	_, _ = zw.Write([]byte("a log"))
	if err := errors.Join(zw.Close(), os.WriteFile(p, packed.Bytes(), 0o600)); err != nil {
		t.Fatal(err)
	}
	var given []string
	if end := <-startUnpack(p, rootThere(&given)); end.code != 1 || len(given) != 0 || len(files(t, filepath.Dir(p))) != 1 {
		t.Errorf("exit %d, gave away %v, the folder holds %v: %s", end.code, given, files(t, filepath.Dir(p)), end.said)
	}
}

// ownedByRoot is acct where the system says that root owns the files and folders at paths, and account 1001 any other. to is who the
// unpacked files were given to.
func ownedByRoot(t *testing.T, to *[]int, paths ...string) accountOps {
	t.Helper()
	var roots []fs.FileInfo
	for _, p := range paths {
		is, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		roots = append(roots, is)
	}
	acct := rootThere(nil)
	acct.owner = func(is fs.FileInfo) fileInfo {
		if slices.ContainsFunc(roots, func(r fs.FileInfo) bool { return os.SameFile(r, is) }) {
			return fileInfo{}
		}
		return fileInfo{uid: 1001, gid: 1001}
	}
	acct.give = func(_ *os.File, uid, _ int) error { *to = append(*to, uid); return nil }
	return acct
}

const rootsOwn = ": it belongs to root, and another account can change the folder it is in. Nothing was changed. " +
	"Move it into a folder that only root can change, such as /root (on a Mac /var/root), then type the line again with its new place.\n"

// R19-1: a backup that belongs to root is unpacked only where nobody else can have put it: an account that can write in the folder can
// give a file that only root may read a second name there. Any other backup is unpacked, however many names it has.
func TestUnpackBackup_RootsOwnBackupOnlyInAFolderOnlyRootCanChange(t *testing.T) {
	const root, hops = 0, 1001
	for name, c := range map[string]struct {
		file, folder int
		mode         fs.FileMode
		second       bool // it has another name on the disk
		refused      bool
	}{
		"root's in another account's folder":               {root, hops, 0o700, false, true},
		"root's by a second name, in that folder":          {root, hops, 0o700, true, true},
		"root's in root's folder its group may write in":   {root, root, 0o770, false, true},
		"root's in root's folder others may write in":      {root, root, 0o707, false, true},
		"root's in root's folder everybody may write in":   {root, root, 0o777 | fs.ModeSticky, false, true},
		"root's in root's folder others may only look in":  {root, root, 0o755, false, false},
		"root's in root's folder, with a second name":      {root, root, 0o700, true, false},
		"HOPS's in HOPS's folder":                          {hops, hops, 0o700, false, false},
		"HOPS's in HOPS's folder its group may write in":   {hops, hops, 0o770, false, false},
		"HOPS's in HOPS's folder, with a second name":      {hops, hops, 0o700, true, false},
		"HOPS's in root's folder that everybody can write": {hops, root, 0o777, false, false},
	} {
		p := packedBackup(t)
		dir := filepath.Dir(p)
		if err := os.Chmod(dir, c.mode); err != nil {
			t.Fatal(err)
		}
		if c.second {
			if err := os.Link(p, filepath.Join(t.TempDir(), "other")); err != nil {
				t.Fatal(err)
			}
		}
		var roots []string
		if c.file == root {
			roots = append(roots, p)
		}
		if c.folder == root {
			roots = append(roots, dir)
		}
		var to []int
		end := <-startUnpack(p, ownedByRoot(t, &to, roots...))
		unpacked := "unpacked-" + strings.TrimSuffix(filepath.Base(p), ".gz")
		if !c.refused {
			if end.code != 0 || !slices.Equal(to, []int{c.folder}) || !slices.Equal(files(t, dir), []string{filepath.Base(p), unpacked}) {
				t.Errorf("%s: exit %d, given to %v, the folder holds %v: %s", name, end.code, to, files(t, dir), end.said)
			}
			continue
		}
		if want := "Couldn't unpack " + p + rootsOwn; end.code != 1 || end.said != want {
			t.Errorf("%s: exit %d\n got %s\nwant %s", name, end.code, end.said, want)
		}
		if len(to) != 0 || !slices.Equal(files(t, dir), []string{filepath.Base(p)}) {
			t.Errorf("%s: given to %v, the folder holds %v", name, to, files(t, dir))
		}
	}
}

// noSystem is a file or folder of which the system says no owner.
type noSystem struct{ fs.FileInfo }

func (noSystem) Sys() any { return nil }

// Whose the backup or its folder is couldn't be read: that is said, and never taken for root or for anybody else.
func TestUnpackBackup_AnOwnerThatCantBeReadIsRefused(t *testing.T) {
	const why = ": HOPS couldn't find out which account it or its folder belongs to. Nothing was changed. " +
		"Copy the backup into a folder on this computer's own disk, then type the same line with the copy's name.\n"
	for name, folder := range map[string]bool{"the backup": false, "its folder": true} {
		p := packedBackup(t)
		var to []int
		acct := ownedByRoot(t, &to)
		known := acct.owner
		acct.owner = func(is fs.FileInfo) fileInfo {
			if is.IsDir() == folder {
				return ownerIn(noSystem{is})
			}
			return known(is)
		}
		end := <-startUnpack(p, acct)
		if want := "Couldn't unpack " + p + why; end.code != 1 || end.said != want {
			t.Errorf("%s: exit %d\n got %s\nwant %s", name, end.code, end.said, want)
		}
		if len(to) != 0 || !slices.Equal(files(t, filepath.Dir(p)), []string{filepath.Base(p)}) {
			t.Errorf("%s: given to %v, the folder holds %v", name, to, files(t, filepath.Dir(p)))
		}
	}
}

// The folder's account gives root's packed file a second name there and takes it away again, over and over, while root unpacks that name.
// Once it was taken away just after root opened it, the file had 1 name again, and what is in it was given to that account.
func TestUnpackBackup_ASecondNameTakenAwayGivesNothingAway(t *testing.T) {
	const most = 5000 // tries; with its names counted, it was given away within a few
	secret := packedBackup(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "a.db.gz")
	var to []int
	acct := ownedByRoot(t, &to, secret)
	stop, stopped := make(chan struct{}), make(chan error, 1)
	go func() {
		for {
			select {
			case <-stop:
				stopped <- nil
				return
			default:
			}
			if err := errors.Join(os.Link(secret, p), os.Remove(p)); err != nil {
				stopped <- err
				return
			}
		}
	}()
	tries, met := 0, 0
	for ; tries < most && len(to) == 0; tries++ {
		if end := <-startUnpack(p, acct); strings.HasSuffix(end.said, rootsOwn) {
			met++
		}
	}
	close(stop)
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if len(to) != 0 {
		t.Errorf("root's file was given to %v at try %d", to, tries)
	}
	if met == 0 && len(to) == 0 {
		t.Errorf("in %d tries the file was never there when it was opened, so this shows nothing", tries)
	}
}
