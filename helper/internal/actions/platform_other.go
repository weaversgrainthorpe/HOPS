//go:build !windows

package actions

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
)

// applyPlatform needs nothing outside Windows.
func applyPlatform(cmd *exec.Cmd, args []string, goos string) {}

// isHiddenAttr: outside Windows, hidden means a leading dot only.
func isHiddenAttr(path, goos string) bool { return false }

// owner is who the helper runs as, for judging who owns and may change
// what it runs.
type owner struct {
	uid, gid        int
	name, groupName string
}

// currentOwner is a test hook. A failed lookup leaves a name empty, which
// gives no group exemption: it fails closed and isn't an error.
var currentOwner = func() owner {
	o := owner{uid: os.Getuid(), gid: os.Getgid()}
	if u, err := user.LookupId(strconv.Itoa(o.uid)); err == nil {
		o.name = u.Username
	}
	if g, err := user.LookupGroupId(strconv.Itoa(o.gid)); err == nil {
		o.groupName = g.Name
	}
	return o
}

// othersCanChange reports whether someone other than the helper's user (and
// root) can change what info describes: it belongs to another user, or its
// mode lets the group (other than the user's own private group) or everyone
// write.
func othersCanChange(info fs.FileInfo, o owner) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return true // can't tell: fail closed
	}
	if int(st.Uid) != o.uid && st.Uid != 0 {
		return true
	}
	return writableByOthers(info, st, o)
}

// writableByOthers is the mode half of othersCanChange.
func writableByOthers(info fs.FileInfo, st *syscall.Stat_t, o owner) bool {
	perm := info.Mode().Perm()
	if perm&0o002 != 0 {
		return true
	}
	if perm&0o020 != 0 && !(o.name != "" && o.groupName == o.name && int(st.Gid) == o.gid) {
		return true
	}
	return false
}

// dirsTrusted walks from dir (symlinks resolved) up to /. The folder itself
// may not be changeable by others at all; an ancestor may be, if its sticky
// bit stops others from replacing what is inside it (like /tmp).
func dirsTrusted(dir string, o owner) bool {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	for d, first := real, true; ; first = false {
		info, err := os.Stat(d)
		if err != nil {
			return false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return false
		}
		if (first || info.Mode()&os.ModeSticky == 0) && writableByOthers(info, st, o) {
			return false
		}
		// A folder owned by another user (not root) can be changed by
		// them whatever its mode says. This uses the real user, not the
		// test hook, which models script ownership only.
		if int(st.Uid) != os.Getuid() && st.Uid != 0 {
			return false
		}
		parent := filepath.Dir(d)
		if parent == d {
			return true
		}
		d = parent
	}
}

// FolderTrust is "" when only the helper's user (and root) can change the
// folder, otherwise the sentence for the UI.
func FolderTrust(folder, goos string) string {
	if goos == "windows" || dirsTrusted(folder, currentOwner()) {
		return ""
	}
	return fmt.Sprintf(folderUntrusted, folder, folder)
}

// FileTrust is "" when only the helper's user (and root) can change the
// script, following a link to what it points at, otherwise the sentence.
func FileTrust(path, goos string) string {
	if goos == "windows" {
		return ""
	}
	o := currentOwner()
	if fileTrusted(path, o) {
		return ""
	}
	return fmt.Sprintf(fileUntrusted, path, path)
}

func fileTrusted(path string, o owner) bool {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	info, err := os.Stat(real)
	if err != nil || othersCanChange(info, o) {
		return false
	}
	if filepath.Dir(real) != filepath.Dir(path) {
		// A link out of the folder: the place it lives matters too.
		return dirsTrusted(filepath.Dir(real), o)
	}
	return true
}
