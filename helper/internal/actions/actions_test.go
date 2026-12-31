package actions

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// unixOnly skips a test that needs Unix file permissions (the executable
// bit decides what Linux runs), which files on Windows don't have.
func unixOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs Unix file permissions (the executable bit), which Windows files don't have")
	}
}

// write creates a file in dir with the given mode.
func write(t *testing.T, dir, name string, mode os.FileMode) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("echo hi\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
}

func actionMap(l Listing) map[string]string {
	m := map[string]string{}
	for _, a := range l.Actions {
		m[a.File] = a.Name
	}
	return m
}

func ignoredMap(l Listing) map[string]string {
	m := map[string]string{}
	for _, i := range l.Ignored {
		m[i.File] = i.Reason
	}
	return m
}

func TestListByExtension(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "backup.sh", 0o644)    // .sh runs via sh, executable or not
	write(t, dir, "restart.bat", 0o644)  // Windows only
	write(t, dir, "clean.cmd", 0o644)    // Windows only
	write(t, dir, "update.ps1", 0o644)   // Windows only
	write(t, dir, "tool.exe", 0o644)     // Windows only
	write(t, dir, "deploy", 0o755)       // executable without extension: Unix only
	write(t, dir, "tidy.command", 0o644) // macOS only: runs via sh like .sh
	write(t, dir, "notes.txt", 0o644)    // never
	write(t, dir, ".hidden", 0o755)      // hidden, even if executable
	write(t, dir, ".secret.sh", 0o755)   // hidden beats the .sh rule
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	const notType = "not a script type HOPS runs"
	const hidden = "hidden file"

	cases := []struct {
		goos    string
		actions map[string]string // file -> name
		ignored map[string]string // file -> reason
	}{
		{
			goos: "linux",
			actions: map[string]string{
				"backup.sh": "backup",
				"deploy":    "deploy",
			},
			ignored: map[string]string{
				"restart.bat":  notType,
				"clean.cmd":    notType,
				"update.ps1":   notType,
				"tool.exe":     notType,
				"notes.txt":    notType,
				".hidden":      hidden,
				".secret.sh":   hidden,
				"sub":          notType,
				"tidy.command": notType,
			},
		},
		{
			goos: "darwin",
			actions: map[string]string{
				"backup.sh":    "backup",
				"deploy":       "deploy",
				"tidy.command": "tidy",
			},
			ignored: map[string]string{
				"restart.bat": notType,
				"clean.cmd":   notType,
				"update.ps1":  notType,
				"tool.exe":    notType,
				"notes.txt":   notType,
				".hidden":     hidden,
				".secret.sh":  hidden,
				"sub":         notType,
			},
		},
		{
			goos: "windows",
			actions: map[string]string{
				"restart.bat": "restart",
				"clean.cmd":   "clean",
				"update.ps1":  "update",
				"tool.exe":    "tool",
			},
			ignored: map[string]string{
				"backup.sh":    notType,
				"deploy":       notType,
				"notes.txt":    notType,
				".hidden":      hidden,
				".secret.sh":   hidden,
				"sub":          notType,
				"tidy.command": notType,
			},
		},
	}
	for _, c := range cases {
		t.Run(c.goos, func(t *testing.T) {
			if c.goos != "windows" {
				unixOnly(t)
			}
			l := List(dir, c.goos)
			if l.FolderError != "" {
				t.Fatalf("FolderError = %q", l.FolderError)
			}
			if l.Folder != dir {
				t.Errorf("Folder = %q, want %q", l.Folder, dir)
			}
			if got := actionMap(l); !equalMaps(got, c.actions) {
				t.Errorf("actions = %v, want %v", got, c.actions)
			}
			if got := ignoredMap(l); !equalMaps(got, c.ignored) {
				t.Errorf("ignored = %v, want %v", got, c.ignored)
			}
			for i := 1; i < len(l.Actions); i++ {
				if l.Actions[i-1].Name > l.Actions[i].Name {
					t.Errorf("actions not sorted by name: %v", l.Actions)
				}
			}
		})
	}
}

func TestListWindowsExtensionCase(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Restart.BAT", 0o644)
	l := List(dir, "windows")
	if got := actionMap(l); got["Restart.BAT"] != "Restart" {
		t.Errorf("actions = %v", got)
	}
}

func TestListDuplicateNames(t *testing.T) {
	t.Run("linux", testListDuplicateNamesLinux)
	t.Run("windows", testListDuplicateNamesWindows)
}

func testListDuplicateNamesLinux(t *testing.T) {
	unixOnly(t)
	dir := t.TempDir()
	write(t, dir, "backup.sh", 0o644)
	write(t, dir, "backup", 0o755)
	write(t, dir, "backup.txt", 0o644) // not an action, so not a clash
	write(t, dir, "other.sh", 0o644)

	l := List(dir, "linux")
	wantActions := map[string]string{"other.sh": "other"}
	if got := actionMap(l); !equalMaps(got, wantActions) {
		t.Errorf("actions = %v, want %v", got, wantActions)
	}
	const dup = "2 files have this name"
	ig := ignoredMap(l)
	if ig["backup.sh"] != dup || ig["backup"] != dup {
		t.Errorf("ignored = %v, want both backup files as %q", ig, dup)
	}
	if ig["backup.txt"] != "not a script type HOPS runs" {
		t.Errorf("backup.txt reason = %q", ig["backup.txt"])
	}

}

// Windows names are case-insensitive.
func testListDuplicateNamesWindows(t *testing.T) {
	const dup = "2 files have this name"
	wdir := t.TempDir()
	write(t, wdir, "Backup.bat", 0o644)
	write(t, wdir, "backup.ps1", 0o644)
	wl := List(wdir, "windows")
	if len(wl.Actions) != 0 {
		t.Errorf("windows actions = %v, want none", wl.Actions)
	}
	wig := ignoredMap(wl)
	if wig["Backup.bat"] != dup || wig["backup.ps1"] != dup {
		t.Errorf("windows ignored = %v", wig)
	}
	// The number said is how many there are.
	write(t, wdir, "backup.cmd", 0o644)
	write(t, wdir, "backup.exe", 0o644)
	wig = ignoredMap(List(wdir, "windows"))
	for _, f := range []string{"Backup.bat", "backup.ps1", "backup.cmd", "backup.exe"} {
		if wig[f] != "4 files have this name" {
			t.Errorf("4 files with one name: %s is left out as %q", f, wig[f])
		}
	}
}

func TestListMissingFolder(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "HOPS actions")
	l := List(missing, "linux")
	if l.FolderError == "" {
		t.Fatal("FolderError is empty for a missing folder")
	}
	// Plain words with what to do; the OS's own words ("no such file or
	// directory", "The system cannot find the file specified.") only in
	// Detail, for the helper's log (R29).
	want := "The HOPS actions folder " + missing + " doesn't exist. Create it on that computer, or install the helper again " +
		"with another folder (Settings › HOPS helpers › Add a computer › Options)."
	if l.FolderError != want {
		t.Errorf("FolderError %q, want %q", l.FolderError, want)
	}
	_, statErr := os.Stat(missing)
	var pe *fs.PathError
	if !errors.As(statErr, &pe) {
		t.Fatalf("stat %v", statErr)
	}
	if strings.Contains(l.FolderError, pe.Err.Error()) || l.Detail != pe.Err.Error() {
		t.Errorf("FolderError %q, Detail %q: the OS error belongs in Detail only", l.FolderError, l.Detail)
	}
	if b, _ := json.Marshal(l); strings.Contains(string(b), pe.Err.Error()) {
		t.Errorf("the OS error is sent to HOPS: %s", b)
	}
	if l.Folder != missing {
		t.Errorf("Folder = %q", l.Folder)
	}
	if len(l.Actions) != 0 || len(l.Ignored) != 0 {
		t.Errorf("listing not empty: %+v", l)
	}
}

func TestListFolderIsAFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "notafolder")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l := List(f, "linux")
	want := f + " on that computer is a file, not a folder, so it can't be the HOPS actions folder. Move the file away, " +
		"or install the helper again with another folder (Settings › HOPS helpers › Add a computer › Options)."
	if l.FolderError != want || l.Detail == "" || strings.Contains(l.FolderError, l.Detail) {
		t.Errorf("FolderError %q, Detail %q, want %q", l.FolderError, l.Detail, want)
	}
}

// A folder the helper may not open says so plainly, with what to check;
// the OS error is only in Detail.
func TestListFolderCantBeRead(t *testing.T) {
	perm := &fs.PathError{Op: "open", Path: "/srv/x", Err: syscall.EACCES}
	e, d := folderError("/srv/x", perm, "linux")
	want := "The HOPS helper can't read the HOPS actions folder /srv/x. Check that the account the helper runs as can open it."
	if e != want || d != syscall.EACCES.Error() {
		t.Errorf("%q %q, want %q", e, d, want)
	}
}

func TestListBrokenSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, "gone"), filepath.Join(dir, "link.sh")); err != nil {
		t.Fatal(err)
	}
	l := List(dir, "linux")
	if len(l.Actions) != 0 {
		t.Errorf("actions = %v", l.Actions)
	}
	// Plain words with what to do (R29); the OS's own words only in
	// Detail, for the helper's log, never sent to HOPS.
	r := ignoredMap(l)["link.sh"]
	want := "the HOPS helper can't read it. Check that the account the helper runs as can open it"
	if r != want {
		t.Errorf("broken symlink reason = %q, want %q", r, want)
	}
	if len(l.Ignored) != 1 || !strings.Contains(l.Ignored[0].Detail, "no such file or directory") {
		t.Errorf("ignored = %+v, want the OS error in Detail", l.Ignored)
	}
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "no such file") {
		t.Errorf("the OS error is sent to HOPS: %s", b)
	}
}

func TestCommandUnix(t *testing.T) {
	unixOnly(t)
	dir := t.TempDir()
	write(t, dir, "a.sh", 0o644)
	write(t, dir, "b", 0o755)
	write(t, dir, "c", 0o644)

	cmd, err := Command(Action{Name: "a", File: "a.sh"}, dir, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/bin/sh", filepath.Join(dir, "a.sh")}; !equalSlices(cmd.Args, want) {
		t.Errorf("a.sh args = %v, want %v", cmd.Args, want)
	}
	if cmd.Dir != dir {
		t.Errorf("Dir = %q", cmd.Dir)
	}

	// An executable .sh runs directly, so its #! line is honoured.
	write(t, dir, "x.sh", 0o755)
	cmd, err = Command(Action{Name: "x", File: "x.sh"}, dir, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(dir, "x.sh")}; !equalSlices(cmd.Args, want) {
		t.Errorf("executable x.sh args = %v, want %v", cmd.Args, want)
	}

	cmd, err = Command(Action{Name: "b", File: "b"}, dir, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(dir, "b")}; !equalSlices(cmd.Args, want) {
		t.Errorf("b args = %v, want %v", cmd.Args, want)
	}

	_, err = Command(Action{Name: "c", File: "c"}, dir, "linux")
	if err == nil || !strings.Contains(err.Error(), "isn't executable") {
		t.Errorf("non-executable err = %v", err)
	}

	// macOS: a .command that isn't executable runs via sh, like a .sh; an
	// executable one runs directly. Elsewhere it is just a file.
	write(t, dir, "d.command", 0o644)
	cmd, err = Command(Action{Name: "d", File: "d.command"}, dir, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/bin/sh", filepath.Join(dir, "d.command")}; !equalSlices(cmd.Args, want) {
		t.Errorf("d.command args = %v, want %v", cmd.Args, want)
	}
	write(t, dir, "e.command", 0o755)
	if cmd, err = Command(Action{Name: "e", File: "e.command"}, dir, "darwin"); err != nil || !equalSlices(cmd.Args, []string{filepath.Join(dir, "e.command")}) {
		t.Errorf("executable e.command: %v %v", cmd, err)
	}
	if _, err = Command(Action{Name: "d", File: "d.command"}, dir, "linux"); err == nil {
		t.Error("a non-executable .command ran on Linux")
	}
	if _, err = Command(Action{Name: "c", File: "c"}, dir, "darwin"); err == nil || !strings.Contains(err.Error(), ".command") {
		t.Errorf("darwin non-executable err = %v", err)
	}
}

// Windows's own programs are named by their full place, whatever the search
// path and the environment say.
func TestCommandWindowsArgs(t *testing.T) {
	setSystemDir(t, `C:\Windows\System32`, nil)
	t.Setenv("SystemRoot", `D:\elsewhere`)
	t.Setenv("ComSpec", `D:\elsewhere\cmd.exe`)
	const cmdExe = `C:\Windows\System32\cmd.exe`
	dir := `C:\Users\J\Documents\HOPS actions`
	cases := []struct {
		file string
		want []string
	}{
		{"back up & go.bat", []string{cmdExe, "/d", "/s", "/c", dir + `\back up & go.bat`}},
		{"c.CMD", []string{cmdExe, "/d", "/s", "/c", dir + `\c.CMD`}},
		{"up date.ps1", []string{`C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", dir + `\up date.ps1`}},
		{"t.exe", []string{dir + `\t.exe`}},
	}
	for _, c := range cases {
		args, line, err := windowsArgs(dir, c.file)
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		// Only a .bat or .cmd gets the command line built by hand.
		wantLine := ""
		if c.want[0] == cmdExe {
			wantLine = `cmd /d /s /c ""` + dir + `\` + c.file + `""`
		}
		if line != wantLine {
			t.Errorf("%s: command line %s, want %s", c.file, line, wantLine)
		}
		if !equalSlices(args, c.want) {
			t.Errorf("%s: args = %q, want %q", c.file, args, c.want)
		}
	}
	if _, _, err := windowsArgs(dir, "x.sh"); err == nil {
		t.Error("x.sh: no error")
	}
}

func setSystemDir(t *testing.T, dir string, err error) {
	t.Helper()
	old := systemDir
	systemDir = func() (string, error) { return dir, err }
	t.Cleanup(func() { systemDir = old })
}

// When Windows can't say where its own programs are, a script that needs one
// isn't run, and never with whatever the search path has. An .exe needs none.
func TestCommandWindowsSystemFolderUnknown(t *testing.T) {
	setSystemDir(t, "", errors.New("the system said no"))
	for _, file := range []string{"r.bat", "c.cmd", "u.ps1"} {
		cmd, err := Command(Action{Name: "x", File: file}, `C:\a`, "windows")
		want := "The HOPS helper didn't run " + file + ": Windows couldn't say where its own programs are, and the helper runs scripts only with those. " +
			"Restart that computer, then run the script again."
		var ue *UnreadableError
		if cmd != nil || !errors.As(err, &ue) || ue.Words != want || ue.Detail != "the system said no" {
			t.Errorf("%s: %v, %#v", file, cmd, err)
		}
	}
	if args, _, err := windowsArgs(`C:\a`, "t.exe"); err != nil || !equalSlices(args, []string{`C:\a\t.exe`}) {
		t.Errorf("t.exe: %q, %v", args, err)
	}
}

func TestWindowsCmdLine(t *testing.T) {
	p := `C:\Users\J\Documents\HOPS actions\back up & go.bat`
	got := windowsCmdLine(p)
	want := `cmd /d /s /c ""C:\Users\J\Documents\HOPS actions\back up & go.bat""`
	if got != want {
		t.Errorf("cmd line = %s, want %s", got, want)
	}
}

func TestCommandRejectsBadFile(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"", ".", "..", "../x.sh", "a/b.sh", `a\b.bat`, ".hidden.sh"} {
		for _, goos := range []string{"linux", "windows"} {
			if _, err := Command(Action{Name: "x", File: f}, dir, goos); err == nil {
				t.Errorf("%s %q: no error", goos, f)
			}
		}
	}
}

func equalMaps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

func equalSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// On macOS a folder the service may not read says why and what to do;
// elsewhere, and for other errors, nothing is added.
func TestMacPrivacyHint(t *testing.T) {
	perm := &fs.PathError{Op: "open", Path: "/Users/jo/Desktop/x", Err: syscall.EPERM}
	if h := MacPrivacyHint("darwin", perm); !strings.Contains(h, "Full Disk Access") || !strings.Contains(h, "~/HOPS actions") ||
		!strings.Contains(h, "give /Library/Application Support/HOPS helper/hops-helper Full Disk Access") {
		t.Errorf("darwin hint %q", h)
	}
	if h := MacPrivacyHint("linux", perm); h != "" {
		t.Errorf("linux hint %q", h)
	}
	// Plain permissions (EACCES) aren't macOS's privacy protection.
	if h := MacPrivacyHint("darwin", &fs.PathError{Op: "open", Path: "/Users/shared/x", Err: syscall.EACCES}); h != "" {
		t.Errorf("EACCES hint %q", h)
	}
	if h := MacPrivacyHint("darwin", fs.ErrNotExist); h != "" {
		t.Errorf("not-exist hint %q", h)
	}
	if e, d := folderError("/Users/jo/Desktop/x", perm, "darwin"); !strings.HasPrefix(e, "The HOPS helper can't read the HOPS actions folder /Users/jo/Desktop/x. Check that the account the helper runs as can open it (macOS keeps") ||
		!strings.Contains(e, "Full Disk Access") || !strings.HasSuffix(e, "Privacy & Security).") || strings.Contains(e, d) {
		t.Errorf("folder error %q %q", e, d)
	}
}
