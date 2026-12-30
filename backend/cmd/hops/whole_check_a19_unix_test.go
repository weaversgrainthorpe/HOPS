//go:build !windows

package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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

// The backup is a link to a packed file that only root may read: its content was given to the folder's account. A second name of the same
// file (a hard link) is no different.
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
		"a second name of it":   {os.Link, secret, "it is a link: the same file has another name on this disk."},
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

// Only a backup that HOPS can use is given to an account: what is in another packed file isn't handed over before that is known.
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
