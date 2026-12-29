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
	"strings"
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

// openTo is why others can change a folder or a script: what it is about, and whose that is.
type openTo struct {
	path      string // the folder or file that is the cause
	itself    bool   // that is the folder or script asked about, not a folder above it
	whose     string // the other user it belongs to; "" when it is only its mode that lets others change it
	me        string // the helper's own user
	rootOwned bool   // only root can change its mode
	unknown   bool   // it couldn't be looked at: fail closed
}

// words says it for the UI: what can be changed, the cause, and what puts that right. what is the folder or script asked
// about, and run what the helper doesn't run for it.
func (w openTo) words(what, run string) string {
	if w.unknown {
		return fmt.Sprintf("The HOPS helper can't find out who can change %s, so it won't run %s. Check that the account the helper runs as can open it, and every folder above it.", what, run)
	}
	chmod, chown := "chmod go-w "+shWord(w.path), "sudo chown "+w.me+" "+shWord(w.path)
	if w.rootOwned {
		chmod = "sudo " + chmod
	}
	s := fmt.Sprintf("Other users can change %s, so the helper won't run %s", what, run)
	switch {
	case w.whose != "" && w.itself:
		return s + fmt.Sprintf(": it belongs to %s. Make it yours (for example: %s), or keep your scripts in a folder of your own.", w.whose, chown)
	case w.whose != "":
		return s + fmt.Sprintf(": %s, a folder above it, belongs to %s. Make that folder yours (for example: %s), or keep your scripts in a folder of your own.", w.path, w.whose, chown)
	case w.itself:
		return s + fmt.Sprintf(". Make it yours alone (for example: %s).", chmod)
	}
	return s + fmt.Sprintf(": others can change %s, a folder above it. Stop that (for example: %s).", w.path, chmod)
}

// shWord is a path as it is typed in a terminal: in quotes when it needs them.
func shWord(path string) string {
	if strings.Trim(path, "/._-+,:@%=ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789") == "" {
		return path
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// userName is the name of the user with that number, or the number.
func userName(uid int) string {
	if u, err := user.LookupId(strconv.Itoa(uid)); err == nil {
		return u.Username
	}
	return strconv.Itoa(uid)
}

// openToOthers is why someone other than the helper's user (and root) can
// change what is at path, which info describes: it belongs to another user
// than uid, or its mode (when that counts) lets the group (other than the
// user's own private group) or everyone write. nil: nobody else can.
func openToOthers(path string, info fs.FileInfo, uid int, modeCounts bool, o owner) *openTo {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return &openTo{path: path, unknown: true} // can't tell: fail closed
	}
	w := &openTo{path: path, me: o.name, rootOwned: st.Uid == 0 && uid != 0}
	if w.me == "" {
		w.me = strconv.Itoa(uid)
	}
	if int(st.Uid) != uid && st.Uid != 0 { // first: chmod doesn't help while it is theirs
		w.whose = userName(int(st.Uid))
		return w
	}
	if modeCounts && writableByOthers(info, st, o) {
		return w
	}
	return nil
}

// writableByOthers is the mode half of openToOthers.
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

// dirsOpenTo walks from dir (symlinks resolved) up to /, and answers the
// first folder that others can change, or nil. The folder itself
// may not be changeable by others at all; an ancestor may be, if its sticky
// bit stops others from replacing what is inside it (like /tmp).
func dirsOpenTo(dir string, o owner) *openTo {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return &openTo{path: dir, unknown: true}
	}
	for d, first := real, true; ; first = false {
		info, err := os.Stat(d)
		if err != nil {
			return &openTo{path: d, unknown: true}
		}
		// A folder owned by another user (not root) can be changed by
		// them whatever its mode says. This uses the real user, not the
		// test hook, which models script ownership only.
		if w := openToOthers(d, info, os.Getuid(), first || info.Mode()&os.ModeSticky == 0, o); w != nil {
			w.itself = first
			return w
		}
		parent := filepath.Dir(d)
		if parent == d {
			return nil
		}
		d = parent
	}
}

// lookAgain is what makes HOPS look at a folder that has been put right.
const lookAgain = " Then run the script, open the tile's Edit… again, or reload Settings › HOPS helpers: HOPS looks at the folder again each time."

// FolderTrust is "" when only the helper's user (and root) can change the
// folder, otherwise the sentence for the UI.
func FolderTrust(folder, goos string) string {
	if goos == "windows" {
		return ""
	}
	w := dirsOpenTo(folder, currentOwner())
	if w == nil {
		return ""
	}
	if w.itself {
		w.path = folder // as the admin knows it, when it is a link
	}
	return w.words("the HOPS actions folder "+folder, "anything from it") + lookAgain
}

// FileTrust is "" when only the helper's user (and root) can change the
// script, following a link to what it points at, otherwise the sentence.
func FileTrust(path, goos string) string {
	if goos == "windows" {
		return ""
	}
	if w := fileOpenTo(path, currentOwner()); w != nil {
		return w.words(path, "it")
	}
	return ""
}

func fileOpenTo(path string, o owner) *openTo {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return &openTo{path: path, unknown: true}
	}
	info, err := os.Stat(real)
	if err != nil {
		return &openTo{path: path, unknown: true}
	}
	if w := openToOthers(path, info, o.uid, true, o); w != nil {
		w.itself = true
		return w
	}
	if filepath.Dir(real) != filepath.Dir(path) {
		// A link out of the folder: the place it lives matters too.
		w := dirsOpenTo(filepath.Dir(real), o)
		if w != nil {
			w.itself = false // it is a folder, never the script
		}
		return w
	}
	return nil
}
