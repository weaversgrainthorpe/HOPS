// Package actions lists the scripts in a HOPS actions folder and builds the
// command that runs one.
//
// The rules (Fixed decisions, HOPS 3.2):
//   - Windows: .bat and .cmd (via cmd /c), .ps1 (via powershell -NoProfile
//     -ExecutionPolicy Bypass -File) and .exe. cmd and powershell are
//     Windows's own, by their full place (package winsys).
//   - Linux and Unix: an executable regular file (run directly, so its #!
//     line is honoured, .sh or not), or a non-executable .sh (via sh).
//     An executable .sh with no #! line is run via sh too, as a shell does.
//     sh is always the system's own, /bin/sh.
//   - macOS: as Unix, and a non-executable .command (Terminal's script
//     type) is run via sh like a .sh.
//   - Everything else is ignored with "not a script type HOPS runs", and
//     hidden files with "hidden file".
//   - The action name is the file name without its extension. If two files
//     share a name, both are ignored with "two files have this name".
package actions

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/winsys"
)

// The reasons a file is ignored. The UI shows them as they are.
const (
	ReasonNotScript = "not a script type HOPS runs"
	ReasonHidden    = "hidden file"
	reasonSameName  = "%d files have this name" // with how many there are
	// ReasonUnreadable: an entry the helper can't look at (a broken link, a
	// permission error). The OS's own error is in Ignored.Detail, for the
	// helper's log (on macOS its privacy hint follows the reason).
	ReasonUnreadable = "the HOPS helper can't read it. Check that the account the helper runs as can open it"
	// ReasonOthersCanChange: the script, or what it links to, can be
	// changed by other users.
	ReasonOthersCanChange = "other users can change it, so the helper won't run it"
)

// Action is one runnable script in the folder.
type Action struct {
	Name string `json:"name"`
	File string `json:"file"`
}

// Ignored is a file in the folder that is not an action, and why. Reason is
// plain words for the admin (HOPS shows them as they are); Detail is the
// OS's own error, if any, for the helper's log, never sent to HOPS.
type Ignored struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
	Detail string `json:"-"`
}

// Listing is the content of the actions folder. FolderError is set when the
// folder itself can't be read; it is never an empty list that looks fine.
// FolderError is plain words for the admin (HOPS shows them as they are);
// Detail is the OS's own error for the helper's log, never sent to HOPS.
type Listing struct {
	Folder      string    `json:"folder"`
	Actions     []Action  `json:"actions"`
	Ignored     []Ignored `json:"ignored"`
	FolderError string    `json:"folderError,omitempty"`
	Detail      string    `json:"-"`
}

// List reads folder and sorts each entry into an action or an ignored file,
// using the rules for goos ("windows", or any Unix name).
//
// A folder that is missing, not a folder or unreadable gives a Listing with
// FolderError naming the path and what to do (the OS error in Detail).
func List(folder, goos string) Listing {
	l := Listing{Folder: folder, Actions: []Action{}, Ignored: []Ignored{}}
	entries, err := os.ReadDir(folder)
	if err != nil {
		l.FolderError, l.Detail = folderError(folder, err, goos)
		return l
	}
	if why := FolderTrust(folder, goos); why != "" {
		l.FolderError = why
		return l
	}

	type candidate struct {
		file, name string
	}
	var cands []candidate
	byName := map[string]int{}
	for _, e := range entries {
		file := e.Name()
		if strings.HasPrefix(file, ".") || isHiddenAttr(filepath.Join(folder, file), goos) {
			l.Ignored = append(l.Ignored, Ignored{File: file, Reason: ReasonHidden})
			continue
		}
		// Follow links: what matters is what the link points at.
		info, err := os.Stat(filepath.Join(folder, file))
		if err != nil {
			l.Ignored = append(l.Ignored, Ignored{File: file, Reason: ReasonUnreadable + MacPrivacyHint(goos, err), Detail: OSErrText(err)})
			continue
		}
		if !isScript(file, info, goos) {
			l.Ignored = append(l.Ignored, Ignored{File: file, Reason: ReasonNotScript})
			continue
		}
		if FileTrust(filepath.Join(folder, file), goos) != "" {
			l.Ignored = append(l.Ignored, Ignored{File: file, Reason: ReasonOthersCanChange})
			continue
		}
		name := NameOf(file)
		cands = append(cands, candidate{file, name})
		byName[nameKey(name, goos)]++
	}
	for _, c := range cands {
		if n := byName[nameKey(c.name, goos)]; n > 1 {
			l.Ignored = append(l.Ignored, Ignored{File: c.file, Reason: fmt.Sprintf(reasonSameName, n)})
			continue
		}
		l.Actions = append(l.Actions, Action{Name: c.name, File: c.file})
	}
	sort.Slice(l.Actions, func(i, j int) bool {
		a, b := strings.ToLower(l.Actions[i].Name), strings.ToLower(l.Actions[j].Name)
		if a != b {
			return a < b
		}
		return l.Actions[i].Name < l.Actions[j].Name
	})
	sort.Slice(l.Ignored, func(i, j int) bool { return l.Ignored[i].File < l.Ignored[j].File })
	return l
}

// MacPrivacyHint is what to add to a "can't be read" on macOS: its privacy
// protection keeps a service like the helper out of some folders (Desktop,
// Documents, Downloads, iCloud Drive, other disks) with "operation not
// permitted" (EPERM), even though the account itself may read them. ""
// elsewhere, and for any other error: plain file permissions refuse with
// EACCES ("permission denied"), which Full Disk Access doesn't change.
func MacPrivacyHint(goos string, err error) string {
	if goos != "darwin" || !errors.Is(err, syscall.EPERM) {
		return ""
	}
	return " (macOS keeps background services such as the HOPS helper out of Desktop, Documents, Downloads, " +
		"iCloud Drive and other disks: use a folder such as ~/HOPS actions, or give /Library/Application Support/HOPS helper/hops-helper " +
		"Full Disk Access in System Settings › Privacy & Security)"
}

// anotherFolder is where the admin chooses another HOPS actions folder.
const anotherFolder = "install the helper again with another folder (Settings › HOPS helpers › Add a computer › Options)."

// folderError words a folder read failure for the admin, with the path and
// what to do, and returns the OS error apart, for the helper's log.
func folderError(folder string, err error, goos string) (string, string) {
	detail := OSErrText(err)
	if errors.Is(err, fs.ErrNotExist) {
		return FolderMissingWords(folder), detail
	}
	if info, serr := os.Stat(folder); serr == nil && !info.IsDir() {
		return FolderIsAFileWords(folder), detail
	}
	return FolderUnreadableWords(folder, goos, err), detail
}

// The words for a HOPS actions folder that is missing, is a file, or can't
// be read, with what to do: the listing and the runner say them alike.

// FolderMissingWords: the folder doesn't exist.
func FolderMissingWords(folder string) string {
	return fmt.Sprintf("The HOPS actions folder %s doesn't exist. Create it on that computer, or %s", folder, anotherFolder)
}

// FolderIsAFileWords: a file stands where the folder should be.
func FolderIsAFileWords(folder string) string {
	return fmt.Sprintf("%s on that computer is a file, not a folder, so it can't be the HOPS actions folder. Move the file away, or %s", folder, anotherFolder)
}

// FolderUnreadableWords: the helper can't read the folder (err, for macOS's
// privacy hint; the OS error itself is for the log).
func FolderUnreadableWords(folder, goos string, err error) string {
	return fmt.Sprintf("The HOPS helper can't read the HOPS actions folder %s. Check that the account the helper runs as can open it%s.", folder, MacPrivacyHint(goos, err))
}

// FileUnreadableWords: the helper can't look at a script in the folder.
func FileUnreadableWords(file, folder, goos string, err error) string {
	return fmt.Sprintf("The HOPS helper can't read %s in the HOPS actions folder %s. Check that the account the helper runs as can open it%s.", file, folder, MacPrivacyHint(goos, err))
}

// UnreadableError is a script the helper can't look at, or has no way to
// start: Error is the plain words for the admin, Detail the OS's own error
// for the helper's log.
type UnreadableError struct{ Words, Detail string }

func (e *UnreadableError) Error() string { return e.Words }

// OSErrText is the bare OS error ("no such file or directory"), without the
// operation and path a PathError adds.
func OSErrText(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

func ext(file string) string { return strings.ToLower(filepath.Ext(file)) }

// NameOf is the action name a file in the folder would have: its name without
// the extension.
func NameOf(file string) string {
	if e := filepath.Ext(file); e != "" && e != file {
		return strings.TrimSuffix(file, e)
	}
	return file
}

// nameKey compares names case-insensitively where the file system does.
func nameKey(name, goos string) string {
	if goos == "windows" || goos == "darwin" {
		return strings.ToLower(name)
	}
	return name
}

func isScript(file string, info fs.FileInfo, goos string) bool {
	if !info.Mode().IsRegular() {
		return false
	}
	if goos == "windows" {
		switch ext(file) {
		case ".bat", ".cmd", ".ps1", ".exe":
			return true
		}
		return false
	}
	return shFile(file, goos) || info.Mode().Perm()&0o111 != 0
}

// shFile: a file run via sh when it isn't executable: .sh, and on macOS
// .command too.
func shFile(file, goos string) bool {
	return ext(file) == ".sh" || goos == "darwin" && ext(file) == ".command"
}

// validFile refuses anything that is not a plain file name in the folder.
func validFile(file string) error {
	switch {
	case file == "", file == ".", file == "..":
		return fmt.Errorf("%q is not a file name", file)
	case strings.ContainsAny(file, `/\`):
		return fmt.Errorf("%q has a path separator", file)
	case strings.HasPrefix(file, "."):
		return fmt.Errorf("%q is a hidden file", file)
	case strings.ContainsRune(file, 0):
		return fmt.Errorf("%q has a NUL byte", file)
	}
	return nil
}

// Command builds the command that runs a in folder, for goos. It checks only
// what the command needs (the file name, its type and, on Unix, that a file
// without .sh is executable); the caller checks that the file exists first,
// so a missing file can be told apart from one that can't run.
func Command(a Action, folder, goos string) (*exec.Cmd, error) {
	if err := validFile(a.File); err != nil {
		return nil, err
	}
	var args []string
	cmdLine := ""
	if goos == "windows" {
		var err error
		if args, cmdLine, err = windowsArgs(folder, a.File); err != nil {
			return nil, err
		}
	} else {
		path := filepath.Join(folder, a.File)
		info, err := os.Stat(path)
		if err != nil {
			return nil, &UnreadableError{Words: FileUnreadableWords(a.File, folder, goos, err), Detail: OSErrText(err)}
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s isn't a regular file", a.File)
		}
		switch {
		case info.Mode().Perm()&0o111 != 0:
			// Executable, .sh or not: run it directly so its #! line
			// (bash, python, ...) is honoured.
			args = []string{path}
		case shFile(a.File, goos):
			return ShCommand(a, folder, goos), nil
		case goos == "darwin":
			return nil, fmt.Errorf("%s isn't executable and doesn't end in .sh or .command", a.File)
		default:
			return nil, fmt.Errorf("%s isn't executable and doesn't end in .sh", a.File)
		}
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = folder
	applyCmdLine(cmd, cmdLine)
	return cmd, nil
}

// ShCommand runs a with the system's own sh, or is nil when a isn't a file sh may run: a
// script that isn't executable, or one with no #! line, which the system
// itself doesn't start.
func ShCommand(a Action, folder, goos string) *exec.Cmd {
	if goos == "windows" || !shFile(a.File, goos) {
		return nil
	}
	cmd := exec.Command("/bin/sh", filepath.Join(folder, a.File))
	cmd.Dir = folder
	return cmd
}

// systemDir is where Windows's own programs are; a test replaces it.
var systemDir = winsys.Dir

// windowsArgs is the argument list for a Windows script and, for a .bat or
// .cmd, the command line to use as it is (windowsCmdLine; "" for the rest). It
// joins with a backslash itself so it can be tested on any OS.
func windowsArgs(folder, file string) (args []string, cmdLine string, err error) {
	path := strings.TrimRight(folder, `\/`) + `\` + file
	kind := ext(file)
	switch kind {
	case ".exe":
		return []string{path}, "", nil
	case ".bat", ".cmd", ".ps1":
	default:
		return nil, "", fmt.Errorf("%s: %s", file, ReasonNotScript)
	}
	sys, err := systemDir()
	if err != nil {
		return nil, "", &UnreadableError{Words: fmt.Sprintf("The HOPS helper didn't run %s: Windows couldn't say where its own programs are, "+
			"and the helper runs scripts only with those. Restart that computer, then run the script again.", file), Detail: err.Error()}
	}
	if kind == ".ps1" {
		return []string{winsys.PowerShell(sys), "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", path}, "", nil
	}
	return []string{winsys.Cmd(sys), "/d", "/s", "/c", path}, windowsCmdLine(path), nil
}

// windowsCmdLine is the raw command line for a .bat or .cmd. cmd.exe does not
// parse arguments the way Go escapes them, so the line is built by hand: with
// /s, cmd strips the outer pair of quotes and runs what is inside verbatim,
// so a path with spaces or & stays one path. (/d skips AutoRun commands.) The
// "cmd" in it is only what cmd sees as its own name: Windows starts the
// program the command names.
func windowsCmdLine(path string) string {
	return `cmd /d /s /c ""` + path + `""`
}

// CheckFile reports whether file is a plain file name in the folder: not
// empty, not hidden and with no path separators.
func CheckFile(file string) error { return validFile(file) }
