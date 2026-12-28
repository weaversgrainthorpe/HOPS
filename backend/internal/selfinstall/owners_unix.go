//go:build !windows

package selfinstall

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// keptBits is the part of a mode that chmod sets.
const keptBits = fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky

// owning sets the owner of a file in an open folder: (*os.Root).Lchown, or what a test has for it. All the changes of owners go through it.
type owning func(in *os.Root, name string, uid, gid int) error

// ownerOf is who a file belongs to. The tests, which aren't root, have owners of their own.
var ownerOf = func(info fs.FileInfo) (uid, gid int, err error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, errors.New("its owner isn't known")
	}
	return int(st.Uid), int(st.Gid), nil
}

// ownersOf is Sys.Owners.
func ownersOf(dir string, alone bool) (Owners, error) {
	f, err := openFolder(dir)
	if err != nil {
		return Owners{}, err
	}
	defer f.close()
	was := Owners{Alone: alone}
	info, err := f.root.Lstat(".")
	if err == nil {
		was.UID, was.GID, err = ownerOf(info)
	}
	if err != nil {
		return Owners{}, couldnt("find out whose is", dir, err)
	}
	was.Mode = info.Mode() & keptBits
	if alone {
		return was, nil
	}
	err = f.each(".", func(rel string, info fs.FileInfo) error {
		uid, gid, err := ownerOf(info)
		if err != nil {
			return couldnt("find out whose is", f.path(rel), err)
		}
		if one := (Owned{Name: []byte(rel), UID: uid, GID: gid, Mode: info.Mode() & keptBits, Link: info.Mode()&fs.ModeSymlink != 0}); one.isOdd(was, info.IsDir()) {
			was.Others = append(was.Others, one)
		}
		return nil
	})
	return was, err
}

// isOdd: GiveBack couldn't tell by itself how this one was.
func (o Owned) isOdd(top Owners, folder bool) bool {
	if o.UID != top.UID || o.GID != top.GID {
		return true
	}
	need := fs.FileMode(0o600)
	if folder {
		need = 0o700
	}
	return !o.Link && (o.Mode&need != need || o.Mode&^fs.ModePerm != 0)
}

// each calls do for all that is in the folder in, each folder before what is in it. The disk's own lost+found isn't data.
func (f *folder) each(in string, do func(rel string, info fs.FileInfo) error) error {
	was, err := f.root.Lstat(in)
	if err != nil {
		return couldnt("look at", f.path(in), err)
	}
	names, err := f.names(in, was)
	if err != nil {
		return couldnt("read the folder", f.path(in), err)
	}
	for _, name := range names {
		rel := filepath.Join(in, name)
		info, err := f.root.Lstat(rel)
		if err != nil {
			return couldnt("look at", f.path(rel), err)
		}
		if rel == lostFound && info.IsDir() {
			continue
		}
		if err := do(rel, info); err != nil {
			return err
		}
		if info.IsDir() {
			if err := f.each(rel, do); err != nil {
				return err
			}
		}
	}
	return nil
}

// giveBack is Sys.GiveBack. It closes the folder to all but root until it is done, as give does and for the same reason.
func (chown owning) giveBack(dir string, was Owners, placed func(dir string) error) error {
	f, err := openFolder(dir)
	if err != nil {
		return err
	}
	defer f.close()
	if !was.Alone {
		if closed, err := chown.giveBackAll(f, was, placed); err != nil && !closed {
			return err
		} else if err != nil {
			return &problem{err.Error() + ". Until this is put right, only root can use the folder " + named(f.name), err}
		}
	}
	if err := chmodIn(f, ".", was.Mode); err != nil {
		return err
	}
	return chown.chownIn(f, ".", was.UID, was.GID)
}

// giveBackAll is giveBack but for the folder itself. closed: that is root's now.
func (chown owning) giveBackAll(f *folder, was Owners, placed func(dir string) error) (closed bool, err error) {
	if err := chown.chownIn(f, ".", 0, 0); err != nil {
		return false, err
	}
	if err := chmodIn(f, ".", 0o700); err != nil {
		return true, err
	}
	others := make(map[string]Owned, len(was.Others))
	for _, o := range was.Others {
		others[string(o.Name)] = o
	}
	err = f.each(".", func(rel string, info fs.FileInfo) error {
		o, odd := others[rel]
		if !odd {
			return chown.chownIn(f, rel, was.UID, was.GID)
		}
		if err := chown.chownIn(f, rel, o.UID, o.GID); err != nil || info.Mode()&fs.ModeSymlink != 0 || o.Link {
			return err
		}
		return chmodIn(f, rel, o.Mode)
	})
	if err != nil {
		return true, err
	}
	return true, placed(f.real)
}

// toAccount is Sys.Own, for the numbers of the account that HOPS runs as. placed is called when all in the folder has its new owner.
func (chown owning) toAccount(dir string, uid, gid int, placed func(dir string) error) error {
	f, err := openFolder(dir)
	if err != nil {
		return err
	}
	defer f.close()
	closed, err := chown.give(f, uid, gid)
	if err == nil {
		err = placed(f.real)
	}
	if err == nil { // its owner last: until then the error below is true
		err = chmodIn(f, ".", 0o750)
	}
	if err == nil {
		err = chown.chownIn(f, ".", uid, gid)
	}
	if err != nil && closed {
		return &problem{err.Error() + ". Until this is put right, HOPS can't use the folder " + named(f.name) + ": only root can", err}
	}
	return err
}

// toRoot is Sys.Private.
func (chown owning) toRoot(dir string) error {
	f, err := openFolder(dir)
	if err != nil {
		return err
	}
	defer f.close()
	_, err = chown.give(f, 0, 0) // closed to HOPS is what it is meant to be
	return err
}

// give closes a folder to all but root, and gives everything in it to an account, which can then change it: a file or folder
// that its owner couldn't change was only open to root. The disk's own lost+found stays root's. A program that has the
// folder open could still swap something in it for a link, so all of it goes by the open folder, which no link leads out of.
// closed: the folder itself is root's now, also after an error.
func (chown owning) give(f *folder, uid, gid int) (closed bool, err error) {
	if err := chown.chownIn(f, ".", 0, 0); err != nil {
		return false, err
	}
	if err := chmodIn(f, ".", 0o700); err != nil {
		return true, err
	}
	return true, chown.giveAll(f, ".", uid, gid)
}

// giveAll gives what is in the folder in.
func (chown owning) giveAll(f *folder, in string, uid, gid int) error {
	was, err := f.root.Lstat(in)
	if err != nil {
		return couldnt("look at", f.path(in), err)
	}
	names, err := f.names(in, was)
	if err != nil {
		return couldnt("read the folder", f.path(in), err)
	}
	for _, name := range names {
		rel := filepath.Join(in, name)
		info, err := f.root.Lstat(rel)
		if err != nil {
			return couldnt("look at", f.path(rel), err)
		}
		mode := info.Mode().Perm() | 0o600
		switch {
		case rel == lostFound && info.IsDir():
			continue
		case info.Mode()&fs.ModeSymlink != 0: // which has no permissions of its own
			if err := chown.chownIn(f, rel, uid, gid); err != nil {
				return err
			}
			continue
		case info.IsDir():
			mode |= 0o700
		}
		if err := chown.chownIn(f, rel, uid, gid); err != nil {
			return err
		}
		if err := chmodIn(f, rel, mode); err != nil {
			return err
		}
		if info.IsDir() {
			if err := chown.giveAll(f, rel, uid, gid); err != nil {
				return err
			}
		}
	}
	return nil
}

func (chown owning) chownIn(f *folder, rel string, uid, gid int) error {
	if err := chown(f.root, rel, uid, gid); err != nil {
		return couldnt("set the owner of", f.path(rel), err)
	}
	return nil
}

func chmodIn(f *folder, rel string, mode fs.FileMode) error {
	if err := f.root.Chmod(rel, mode); err != nil {
		return couldnt("set the permissions of", f.path(rel), err)
	}
	return nil
}
