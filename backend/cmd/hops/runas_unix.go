//go:build !windows

package main

import (
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"slices"
	"strconv"
	"syscall"

	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// defaultAccountOps are the real user lookups and switch for Linux and macOS.
func defaultAccountOps() accountOps {
	return accountOps{
		on:         selfinstall.ThisSystem(),
		euid:       os.Geteuid,
		stat:       statFile,
		lookupUser: lookupUser,
		switchTo:   switchUser,
		writable:   func(path string) bool { return syscall.Access(path, 2) == nil }, // 2 = W_OK
		owner:      ownerIn,
		give:       (*os.File).Chown,
		sudo: func() bool {
			_, err := exec.LookPath("sudo")
			return err == nil
		},
	}
}

// statFile is os.Stat (follow) or os.Lstat with the owner and identity.
func statFile(path string, follow bool) (fileInfo, error) {
	st, err := os.Lstat(path)
	if follow {
		st, err = os.Stat(path)
	}
	if err != nil {
		return fileInfo{}, err
	}
	return ownerIn(st), nil
}

// ownerIn is the owner and identity in what the system said of a file.
func ownerIn(st fs.FileInfo) fileInfo {
	fi := fileInfo{symlink: st.Mode()&os.ModeSymlink != 0, regular: st.Mode().IsRegular()}
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		fi.uid, fi.gid = int(sys.Uid), int(sys.Gid)
		fi.dev, fi.ino = uint64(sys.Dev), uint64(sys.Ino) // #nosec G115 -- device numbers are not negative
	} else {
		fi.unknown = true
	}
	return fi
}

// lookupUser is the account's name and primary group.
func lookupUser(uid int) (string, int, error) {
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return "", 0, err
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return "", 0, err
	}
	return u.Username, gid, nil
}

// macMaxGroups is how many groups macOS lets a program be given (NGROUPS_MAX). An admin account on a Mac is normally in
// more (17 on a new macOS 14), and macOS then refuses them all, not only the ones too many (Task 5.B4: sudo hops
// reset-password always stopped there). The helper has the same limit (helper/internal/install/sys_unix.go).
const macMaxGroups = 16

// groupsToSet is the account's groups to switch to, its own group first so that a Mac's limit never cuts it off.
func groupsToSet(goos string, gid int, more []int) []int {
	groups := []int{gid}
	for _, g := range more {
		if !slices.Contains(groups, g) {
			groups = append(groups, g)
		}
	}
	if goos == "darwin" && len(groups) > macMaxGroups {
		groups = groups[:macMaxGroups]
	}
	return groups
}

// switchUser makes this process run as uid: its groups, then gid, then uid
// (once the uid is dropped the others can no longer be changed). Go applies
// each to every thread of the process.
func switchUser(uid, gid int) error {
	var more []int
	if u, err := user.LookupId(strconv.Itoa(uid)); err == nil {
		if ids, err := u.GroupIds(); err == nil {
			for _, s := range ids {
				if g, err := strconv.Atoi(s); err == nil {
					more = append(more, g)
				}
			}
		}
	}
	groups := groupsToSet(runtime.GOOS, gid, more)
	if err := syscall.Setgroups(groups); err != nil {
		return err
	}
	if err := syscall.Setgid(gid); err != nil {
		return err
	}
	return syscall.Setuid(uid)
}
