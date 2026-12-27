package selfinstall

import (
	"errors"
	"io/fs"
	"path/filepath"
	"syscall"
)

// keptBits is the part of a mode that chmod sets.
const keptBits = fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky

// ownerOf is who a file belongs to. The tests, which aren't root, have owners of their own.
var ownerOf = func(info fs.FileInfo) (uid, gid int, err error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, errors.New("its owner isn't known")
	}
	return int(st.Uid), int(st.Gid), nil
}

func (s *linuxSys) Owners(dir string, alone bool) (Owners, error) {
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

// GiveBack closes the folder to all but root until it is done, as give does and for the same reason.
func (s *linuxSys) GiveBack(dir string, was Owners) error {
	f, err := openFolder(dir)
	if err != nil {
		return err
	}
	defer f.close()
	if !was.Alone {
		if closed, err := s.giveBackAll(f, was); err != nil && !closed {
			return err
		} else if err != nil {
			return &problem{err.Error() + ". Until this is put right, only root can use the folder " + named(f.name), err}
		}
	}
	if err := chmodIn(f, ".", was.Mode); err != nil {
		return err
	}
	return s.chownIn(f, ".", was.UID, was.GID)
}

// giveBackAll is GiveBack but for the folder itself. closed: that is root's now.
func (s *linuxSys) giveBackAll(f *folder, was Owners) (closed bool, err error) {
	if err := s.chownIn(f, ".", 0, 0); err != nil {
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
			return s.chownIn(f, rel, was.UID, was.GID)
		}
		if err := s.chownIn(f, rel, o.UID, o.GID); err != nil || info.Mode()&fs.ModeSymlink != 0 || o.Link {
			return err
		}
		return chmodIn(f, rel, o.Mode)
	})
	if err != nil {
		return true, err
	}
	return true, s.relabel(f.real)
}
