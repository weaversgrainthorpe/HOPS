//go:build !windows

package main

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/selfinstall"
)

// asRoot is root with the real file checks, but hops.db shown as owned by
// uid 1234 (account "hops", primary group 4321) and no real user switch.
func asRoot(t *testing.T, switched *[][2]int) accountOps {
	t.Helper()
	return accountOps{
		euid: func() int { return 0 },
		stat: func(p string, follow bool) (fileInfo, error) {
			fi, err := statFile(p, follow)
			if filepath.Base(p) == "hops.db" {
				fi.uid, fi.gid = 1234, 999
			}
			return fi, err
		},
		lookupUser: func(uid int) (string, int, error) {
			if uid == 1234 {
				return "hops", 4321, nil
			}
			return "", 0, errors.New("unknown user")
		},
		switchTo: func(uid, gid int) error {
			*switched = append(*switched, [2]int{uid, gid})
			return nil
		},
	}
}

// unreadable makes dir unreadable for the test's run and restores it after.
func unreadable(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root can read any folder")
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

func TestResetPasswordRootSwitchesToOwner(t *testing.T) {
	dir := dataFolder(t, t.TempDir())
	var calls [][2]int
	acct := asRoot(t, &calls)
	inner := acct.switchTo
	acct.switchTo = func(uid, gid int) error {
		if mustChange(t, dir) != 0 {
			t.Error("database changed before switching user")
		}
		return inner(uid, gid)
	}
	var out, errb bytes.Buffer
	if code := resetPassword("", []string{"--data", dir}, &out, &errb, hopsfind.Search{}, acct); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	// The account's primary group, not the file's group.
	if len(calls) != 1 || calls[0] != [2]int{1234, 4321} {
		t.Errorf("switch calls %v, want one to 1234/4321", calls)
	}
	if !strings.HasPrefix(out.String(), "Running as hops\n") {
		t.Errorf("output: %q", out.String())
	}
	if mustChange(t, dir) != 1 {
		t.Error("password not reset")
	}
}

func TestResetPasswordSwitchFailureChangesNothing(t *testing.T) {
	exe := fakeProgram(t)
	dir := dataFolder(t, t.TempDir())
	var calls [][2]int
	acct := asRoot(t, &calls)
	acct.switchTo = func(int, int) error { return errors.New("operation not permitted") }
	var out, errb bytes.Buffer
	if code := resetPassword("", []string{"--data", dir}, &out, &errb, hopsfind.Search{Exe: exe}, acct); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	want := "sudo -u hops " + exe + " reset-password --data " + dir
	if !strings.Contains(errb.String(), want) {
		t.Errorf("message lacks %q: %s", want, errb.String())
	}
	if mustChange(t, dir) != 0 {
		t.Error("database was changed")
	}
}

func TestResetPasswordOwnerLookupFailureChangesNothing(t *testing.T) {
	exe := fakeProgram(t)
	dir := dataFolder(t, t.TempDir())
	var calls [][2]int
	acct := asRoot(t, &calls)
	acct.lookupUser = func(int) (string, int, error) { return "", 0, errors.New("no such user") }
	var out, errb bytes.Buffer
	if code := resetPassword("", []string{"--data", dir}, &out, &errb, hopsfind.Search{Exe: exe}, acct); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	want := "sudo -u '#1234' " + exe + " reset-password --data " + dir
	if !strings.Contains(errb.String(), want) || len(calls) != 0 {
		t.Errorf("calls %v; message lacks %q: %s", calls, want, errb.String())
	}
	if mustChange(t, dir) != 0 {
		t.Error("database was changed")
	}
}

func TestResetPasswordRootRefusesSymlink(t *testing.T) {
	real := dataFolder(t, t.TempDir())
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(real, "hops.db"), filepath.Join(dir, "hops.db")); err != nil {
		t.Fatal(err)
	}
	var calls [][2]int
	var out, errb bytes.Buffer
	if code := resetPassword("", []string{"--data", dir}, &out, &errb, hopsfind.Search{}, asRoot(t, &calls)); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(errb.String(), "is a symbolic link") || len(calls) != 0 {
		t.Errorf("calls %v, message: %s", calls, errb.String())
	}
	if mustChange(t, real) != 0 {
		t.Error("database was changed")
	}
}

func TestResetPasswordRootRefusesRootFileInUsersFolder(t *testing.T) {
	dir := dataFolder(t, t.TempDir())
	var calls [][2]int
	acct := asRoot(t, &calls)
	acct.stat = func(p string, follow bool) (fileInfo, error) {
		fi, err := statFile(p, follow)
		fi.uid = 1234 // the folder
		if filepath.Base(p) == "hops.db" {
			fi.uid = 0
		}
		return fi, err
	}
	var out, errb bytes.Buffer
	if code := resetPassword("", []string{"--data", dir}, &out, &errb, hopsfind.Search{}, acct); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(errb.String(), "belongs to root, but its folder") || len(calls) != 0 {
		t.Errorf("calls %v, message: %s", calls, errb.String())
	}
	if mustChange(t, dir) != 0 {
		t.Error("database was changed")
	}
}

// The command given to hand hops.db back works when pasted: by the folder's owner's name, or by its number when the
// account has no name (sudo chown takes a bare number, never "user id 1234").
func TestResetPasswordGivesHopsDBBackWithACommandThatWorks(t *testing.T) {
	dir := dataFolder(t, t.TempDir())
	db := filepath.Join(dir, "hops.db")
	for name, want := range map[string]string{"": "sudo chown 1234 " + hopsfind.ShellQuote(db), "pi": "sudo chown pi " + hopsfind.ShellQuote(db)} {
		var calls [][2]int
		acct := asRoot(t, &calls)
		acct.lookupUser = func(uid int) (string, int, error) {
			if uid == 1234 && name == "" {
				return "", 0, errors.New("unknown user")
			}
			return name, 5, nil
		}
		acct.stat = func(p string, follow bool) (fileInfo, error) {
			fi, err := statFile(p, follow)
			fi.uid = 1234 // the folder
			if filepath.Base(p) == "hops.db" {
				fi.uid = 0
			}
			return fi, err
		}
		var out, errb bytes.Buffer
		if code := resetPassword("", []string{"--data", dir}, &out, &errb, hopsfind.Search{}, acct); code != 1 {
			t.Fatalf("exit %d, want 1", code)
		}
		if !strings.Contains(errb.String(), "(for example "+want+")") {
			t.Errorf("owner %q: want the command %q, got: %s", name, want, errb.String())
		}
	}
}

// A hops.db swapped for another file between the check and the open is
// refused before anything is written.
func TestResetPasswordRootRefusesSwappedFile(t *testing.T) {
	dir := dataFolder(t, t.TempDir())
	var calls [][2]int
	acct := asRoot(t, &calls)
	inner := acct.stat
	n := 0
	acct.stat = func(p string, follow bool) (fileInfo, error) {
		fi, err := inner(p, follow)
		if filepath.Base(p) == "hops.db" {
			if n++; n > 1 {
				fi.ino++
			}
		}
		return fi, err
	}
	var out, errb bytes.Buffer
	if code := resetPassword("", []string{"--data", dir}, &out, &errb, hopsfind.Search{}, acct); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(errb.String(), "changed while it was being checked") {
		t.Errorf("message: %s", errb.String())
	}
	if mustChange(t, dir) != 0 {
		t.Error("database was changed")
	}
}

// Task 9.18 (A18-6): hops.db, or its folder, gone or closed just as it is checked: said as the others, with what to do.
func TestResetPasswordCouldntCheckSaysWhatToDo(t *testing.T) {
	dir := dataFolder(t, t.TempDir())
	for _, gone := range []string{filepath.Join(dir, "hops.db"), dir} {
		var calls [][2]int
		acct := asRoot(t, &calls)
		acct.stat = func(p string, follow bool) (fileInfo, error) {
			if p == gone {
				return fileInfo{}, &fs.PathError{Op: "lstat", Path: p, Err: fs.ErrPermission}
			}
			fi, err := statFile(p, follow)
			fi.uid = 0
			return fi, err
		}
		var out, errb bytes.Buffer
		code := resetPassword("", []string{"--data", dir}, &out, &errb, hopsfind.Search{}, acct)
		if want := "Couldn't check " + gone + " (permission denied), so nothing was changed. Type the same line again.\n"; code != 1 || errb.String() != want {
			t.Errorf("exit %d\n got %s\nwant %s", code, errb.String(), want)
		}
	}
}

func TestResetPasswordNotWritableNamesOwner(t *testing.T) {
	exe := fakeProgram(t)
	dir := dataFolder(t, t.TempDir())
	acct := notRoot
	acct.stat = func(string, bool) (fileInfo, error) { return fileInfo{uid: 999, gid: 999, regular: true}, nil }
	acct.lookupUser = func(int) (string, int, error) { return "hops", 999, nil }
	acct.writable = func(string) bool { return false }
	var out, errb bytes.Buffer
	if code := resetPassword("", []string{"--data", dir}, &out, &errb, hopsfind.Search{Exe: exe}, acct); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	for _, want := range []string{"belongs to hops", "sudo -u hops " + exe + " reset-password --data " + dir} {
		if !strings.Contains(errb.String(), want) {
			t.Errorf("message lacks %q: %s", want, errb.String())
		}
	}
	if mustChange(t, dir) != 0 {
		t.Error("database was changed")
	}
}

// A folder that cannot be looked inside (install.sh's /var/lib/hops is 0750
// hops:hops) is never reported as having no hops.db.
func TestFindDataPermissionDeniedIsNotAMiss(t *testing.T) {
	blocked := dataFolder(t, filepath.Join(t.TempDir(), "var-lib-hops"))
	unreadable(t, blocked)

	var out, errb bytes.Buffer
	if code := resetPassword("", nil, &out, &errb, hopsfind.Search{WellKnown: []string{blocked}}, notRoot); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	msg := errb.String()
	if strings.Contains(msg, "Found no HOPS database") || strings.Contains(msg, "no hops.db") ||
		!strings.Contains(msg, "isn't allowed to look inside") ||
		!strings.Contains(msg, "  "+blocked+" (usual install location)\n") ||
		!strings.Contains(msg, "Run it with sudo:\n  sudo ") {
		t.Errorf("message: %s", msg)
	}

	// One readable folder plus one it cannot see into is not "exactly one".
	other := dataFolder(t, filepath.Join(t.TempDir(), "other"))
	out.Reset()
	errb.Reset()
	if code := resetPassword("", nil, &out, &errb, hopsfind.Search{WellKnown: []string{other, blocked}}, notRoot); code != 1 {
		t.Fatalf("one found + one blocked: exit %d, want 1", code)
	}
	if mustChange(t, other) != 0 || out.Len() != 0 {
		t.Errorf("chose %s although another folder could not be checked: %q", other, out.String())
	}

	// Two found and one it can't look inside: the line for that one says what to do.
	third := dataFolder(t, filepath.Join(t.TempDir(), "third"))
	errb.Reset()
	if code := resetPassword("", nil, &out, &errb, hopsfind.Search{WellKnown: []string{other, third, blocked}}, notRoot); code != 1 {
		t.Fatalf("two found + one blocked: exit %d, want 1", code)
	}
	if want := "  " + blocked + " (usual install location): cannot look inside (permission denied) — run it with sudo\n"; !strings.Contains(errb.String(), want) {
		t.Errorf("message lacks %q: %s", want, errb.String())
	}

	// The same rule for an explicit --data.
	errb.Reset()
	if code := resetPassword("", []string{"--data", blocked}, &out, &errb, hopsfind.Search{}, notRoot); code != 1 {
		t.Fatalf("explicit: exit %d, want 1", code)
	}
	if !strings.HasPrefix(errb.String(), "Couldn't look inside "+blocked+" (permission denied), so nothing was changed.\nRun it with sudo:\n") || strings.Contains(errb.String(), "no HOPS database") {
		t.Errorf("explicit message: %s", errb.String())
	}
}

// macOS refuses more than 16 groups, and an admin account there is normally in more: the account's own is always kept.
func TestSwitchingUserFitsAMacsGroupLimit(t *testing.T) {
	var many []int
	for g := 100; g < 117; g++ {
		many = append(many, g)
	}
	many = append(many, 20, 100) // the account's own group last, and one twice
	if got := groupsToSet("darwin", 20, many); len(got) != 16 || got[0] != 20 || got[15] != 114 {
		t.Errorf("on a Mac: %v", got)
	}
	if got := groupsToSet("linux", 20, many); len(got) != 18 || got[0] != 20 {
		t.Errorf("on Linux: %v", got)
	}
	if got := groupsToSet("darwin", 20, nil); len(got) != 1 || got[0] != 20 {
		t.Errorf("no other groups: %v", got)
	}
}

// After HOPS was moved to its standard place there are 2 data folders, the old one kept: the one the installed service
// uses is the one whose password is reset, it is named, and the other is said to be left alone.
func TestResetPassword_InstalledServiceFirst(t *testing.T) {
	now := dataFolder(t, filepath.Join(t.TempDir(), "var-lib-hops"))
	old := dataFolder(t, filepath.Join(t.TempDir(), "old data"))
	proc := t.TempDir()
	fakeProc(t, proc, "10", []string{"/home/sam/HOPS/hops", "--data", old}, "/")
	const installed = "/opt/hops/hops"
	search := func(program, state string) hopsfind.Search {
		text := "[Service]\nExecStart=" + program + " --data " + now + "\n"
		return hopsfind.Search{ProcDir: proc, WellKnown: []string{now},
			Systemctl: fakeSystemctl("hops.service "+state+" enabled\n", map[string]string{"hops.service": text}),
			IsHOPS:    func(p string) (bool, error) { return p == program, nil }}
	}
	run := func(s hopsfind.Search) (code int, out, errs string) {
		var o, e bytes.Buffer
		code = resetPassword("", nil, &o, &e, s, notRoot)
		return code, o.String(), e.String()
	}

	// Anything less certain is asked about, as before.
	notHOPS, unread := search(installed, "enabled"), search(installed, "enabled")
	notHOPS.IsHOPS = func(string) (bool, error) { return false, nil }
	unread.IsHOPS = func(p string) (bool, error) {
		return false, &fs.PathError{Op: "open", Path: p, Err: fs.ErrPermission}
	}
	for what, s := range map[string]hopsfind.Search{
		"a service that is off":        search(installed, "disabled"),
		"a service in another folder":  search("/home/sam/new/hops", "enabled"),
		"a service that isn't HOPS":    notHOPS,
		"a program that can't be read": unread,
	} {
		code, out, errs := run(s)
		if code != 1 || out != "" || !strings.Contains(errs, "Found HOPS data in 2 folders, so nothing was changed:\n") {
			t.Errorf("%s: exit %d, %q, %q", what, code, out, errs)
		}
		wantSudo := "and could not look inside 1 more (run it with sudo to see them):\n" +
			"  /opt/hops/hops (service hops.service): cannot look inside (permission denied) — run it with sudo\n"
		if strings.Contains(errs, wantSudo) != (what == "a program that can't be read") {
			t.Errorf("%s: %s", what, errs)
		}
	}
	if mustChange(t, now) != 0 || mustChange(t, old) != 0 {
		t.Fatal("a database was changed")
	}

	code, out, errs := run(search(installed, "enabled"))
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	want := "Data folder: " + now + " (service hops.service; usual install location)\n" +
		"This is the data of the HOPS installed on this computer (the service hops). There is HOPS data in 1 other folder too, which won't be changed:\n" +
		"  " + old + " (running HOPS, process 10)\n" +
		"To reset the password there, type this with that folder in place of <folder>, and keep the quotes:\n  hops reset-password --data '<folder>'\n\nTemporary password: "
	if !strings.HasPrefix(out, want) {
		t.Errorf("output:\n%s\nwant it to start:\n%s", out, want)
	}
	if mustChange(t, now) != 1 || mustChange(t, old) != 0 {
		t.Error("the wrong password was reset")
	}

	// A folder it can't look inside doesn't change which one is the installed HOPS's, but it is said.
	loop := filepath.Join(t.TempDir(), "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	more := search(installed, "enabled")
	more.WellKnown = append(more.WellKnown, loop)
	code, out, errs = run(more)
	if want := "and could not look inside 1 more (run it with sudo to see them):\n  " + loop + " (usual install location): cannot look inside ("; code != 0 || !strings.Contains(out, want) {
		t.Errorf("exit %d, output lacks %q:\n%s%s", code, want, out, errs)
	}
}

// realTemp is a temporary folder by its real name: a Mac's own is under a link.
func realTemp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// installedOnWindows is a Windows computer with an installed HOPS, all under a temporary folder: its data is in the standard
// folder when has says so, and its service starts with the computer. nssm is what an older service of NSSM's starts, if any.
func installedOnWindows(t *testing.T, has bool, nssm ...hopsfind.ServiceCommand) (selfinstall.Layout, hopsfind.Job, hopsfind.Search) {
	t.Helper()
	l := selfinstall.Layout{Root: realTemp(t), On: selfinstall.Windows}
	for _, dir := range []string{l.ProgramDir(), l.Data()} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(l.Program(), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if has {
		dataFolder(t, l.Data())
	}
	job := hopsfind.Job{Name: l.Service(), Kind: hopsfind.SystemService, Program: l.Program(), Args: []string{"--data", l.Data()}, Enabled: true}
	s := resetSearch(hopsfind.Search{Exe: l.Program(),
		Services: func() ([]hopsfind.ServiceCommand, []string, error) { return nssm, nil, nil },
		Jobs: func() ([]hopsfind.Job, []string, error) {
			return []hopsfind.Job{{Name: "Spooler", Program: l.Data()}, job}, nil, nil
		},
		IsHOPS: func(p string) (bool, error) { return p == l.Program(), nil }}, l)
	return l, job, s
}

// windowsAccount is an account on Windows, where HOPS never switches to another.
func windowsAccount(administrator bool) accountOps {
	return accountOps{on: selfinstall.Windows, euid: func() int { return -1 }, limited: func() bool { return !administrator }}
}

// again is the line to run it again on Windows, as PowerShell takes it: a path in quotes alone would only be printed.
func again(l selfinstall.Layout) string { return "\n  & '" + l.Program() + "' reset-password" }

// The standard place is looked at on Windows too, by the same names that the install command puts HOPS there with.
func TestResetPassword_LooksInTheStandardPlaceOfWindows(t *testing.T) {
	s := resetSearch(hopsfind.Search{}, selfinstall.Layout{On: selfinstall.Windows})
	if !slices.Equal(s.WellKnown, []string{`C:\ProgramData\HOPS`}) || s.StandardService != "HOPSServer" || s.StandardDir != `C:\Program Files\HOPS` {
		t.Errorf("Windows: %q, %q, %q", s.WellKnown, s.StandardService, s.StandardDir)
	}
	for _, on := range []selfinstall.System{selfinstall.Linux, selfinstall.Mac} { // these find it without
		if s := resetSearch(hopsfind.Search{}, selfinstall.Layout{On: on}); s.WellKnown != nil || s.StandardService != "" {
			t.Errorf("system %d: %q, %q", on, s.WellKnown, s.StandardService)
		}
	}
}

func TestResetPassword_InstalledOnWindows(t *testing.T) {
	run := func(s hopsfind.Search, acct accountOps) (code int, out, errs string) {
		var o, e bytes.Buffer
		code = resetPassword("", nil, &o, &e, s, acct)
		return code, o.String(), e.String()
	}
	admin := windowsAccount(true)

	t.Run("a new install", func(t *testing.T) {
		l, _, s := installedOnWindows(t, true)
		code, out, errs := run(s, admin)
		if want := "Data folder: " + l.Data() + " (usual install location)\nTemporary password: "; code != 0 || !strings.HasPrefix(out, want) {
			t.Errorf("exit %d\n%s%s", code, out, errs)
		}
		if mustChange(t, l.Data()) != 1 {
			t.Error("password not reset")
		}
	})

	old := func(t *testing.T) (string, hopsfind.ServiceCommand) {
		dir := dataFolder(t, filepath.Join(realTemp(t), "hops", "data"))
		return dir, hopsfind.ServiceCommand{Name: "HOPS", Exe: filepath.Join(filepath.Dir(dir), "hops.exe"), Args: []string{"--data", dir}}
	}

	t.Run("after an upgrade from a service of NSSM's", func(t *testing.T) {
		was, service := old(t)
		l, _, s := installedOnWindows(t, true, service)
		code, out, errs := run(s, admin)
		want := "Data folder: " + l.Data() + " (usual install location)\n" +
			"This is the data of the HOPS installed on this computer (the service HOPS server). There is HOPS data in 1 other folder too, which won't be changed:\n" +
			"  " + was + " (Windows service HOPS)\n" +
			"To reset the password there, type this with that folder in place of <folder>, and keep the quotes:" + again(l) + " --data '<folder>'\n\nTemporary password: "
		if code != 0 || !strings.HasPrefix(out, want) {
			t.Errorf("exit %d\n%s%s\nwant it to start:\n%s", code, out, errs, want)
		}
		if mustChange(t, l.Data()) != 1 || mustChange(t, was) != 0 {
			t.Error("the wrong password was reset")
		}
	})

	// Anything less certain is asked about.
	t.Run("not known which one is used", func(t *testing.T) {
		was, service := old(t)
		l, job, s := installedOnWindows(t, true, service)
		with := func(change func(*hopsfind.Job)) hopsfind.Search {
			s, j := s, job
			change(&j)
			s.Jobs = func() ([]hopsfind.Job, []string, error) { return []hopsfind.Job{j}, nil, nil }
			return s
		}
		refused, unread := s, s
		refused.Jobs = func() ([]hopsfind.Job, []string, error) { return nil, nil, fs.ErrPermission }
		unread.Jobs = func() ([]hopsfind.Job, []string, error) {
			return nil, []string{"service Spooler: couldn't read its settings (no)", "service HOPSServer: couldn't read its settings (no)"}, nil
		}
		const blocked = "and could not look inside 1 more (run it as administrator to see them):\n  "
		for what, c := range map[string]struct {
			s    hopsfind.Search
			line string
		}{
			"its service is off":       {with(func(j *hopsfind.Job) { j.Enabled = false }), ""},
			"it has no service":        {with(func(j *hopsfind.Job) { j.Name = "Other" }), ""},
			"its program isn't HOPS":   {with(func(j *hopsfind.Job) { j.Program = l.Data() }), ""},
			"the services are refused": {refused, blocked + "Windows services: cannot look inside their list (permission denied) — run it as administrator\n"},
			"its service is refused":   {unread, blocked + "service HOPSServer: couldn't read its settings (no) — run it as administrator\n"},
		} {
			code, out, errs := run(c.s, admin)
			want := "Found HOPS data in 2 folders, so nothing was changed:\n  " + was + " (Windows service HOPS)\n  " + l.Data() + " (usual install location)\n" + c.line +
				"Choose one, and type this with it in place of <folder>, and keep the quotes:" + again(l) + " --data '<folder>'\n"
			if code != 1 || out != "" || errs != want {
				t.Errorf("%s: exit %d, %q\n%s\nwant:\n%s", what, code, out, errs, want)
			}
		}
		if mustChange(t, l.Data()) != 0 || mustChange(t, was) != 0 {
			t.Error("a password was reset")
		}
	})

	t.Run("nothing there", func(t *testing.T) {
		l, _, s := installedOnWindows(t, false)
		code, out, errs := run(s, admin)
		if code != 1 || out != "" || !strings.HasPrefix(errs, "Found no HOPS database (hops.db), so nothing was changed. Looked at:\n") ||
			!strings.Contains(errs, "  "+l.Data()+" (usual install location): no hops.db\n") ||
			!strings.HasSuffix(errs, "If your data is in another folder, type this with that folder in place of <folder>, and keep the quotes:"+again(l)+" --data '<folder>'\n") {
			t.Errorf("exit %d, %q\n%s", code, out, errs)
		}
	})

	t.Run("not as administrator", func(t *testing.T) {
		was, service := old(t)
		l, _, s := installedOnWindows(t, false, service)
		// A link to itself: nobody can look inside, root neither.
		if err := os.Remove(l.Data()); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(l.Data(), l.Data()); err != nil {
			t.Fatal(err)
		}
		const open = `Open PowerShell as administrator (click Start, type powershell, click "Run as administrator" on the right, then click Yes, or enter an administrator's name and password if it asks) and type:`
		code, out, errs := run(s, windowsAccount(false))
		want := "This user isn't allowed to look inside the folder HOPS keeps its data in:\n  " + l.Data() + " (usual install location)\n" +
			"(It also found HOPS data in " + was + ", so it can't tell which is yours.)\nNothing was changed. " + open + again(l) + "\n"
		if code != 1 || out != "" || errs != want {
			t.Errorf("exit %d, %q\n%s\nwant:\n%s", code, out, errs, want)
		}
		if mustChange(t, was) != 0 {
			t.Error("the old password was reset")
		}

		var o, e bytes.Buffer
		code = resetPassword("", []string{"--data", l.Data()}, &o, &e, s, windowsAccount(false))
		want = "Couldn't look inside " + l.Data() + " (" + syscall.ELOOP.Error() + "), so nothing was changed.\n" + open + again(l) + " --data " + l.Data() + "\n"
		if code != 1 || e.String() != want {
			t.Errorf("--data: exit %d\n%s\nwant:\n%s", code, e.String(), want)
		}
	})
}

// On a Mac the installed HOPS's data is beside its program, so its own program finds it first, and the HOPS it was upgraded
// from, which is off, isn't in the way. With both running it can't be known which one is meant, and nothing is changed.
func TestResetPassword_InstalledOnAMac(t *testing.T) {
	l := selfinstall.Layout{Root: realTemp(t), On: selfinstall.Mac}
	now, was := dataFolder(t, l.Data()), dataFolder(t, filepath.Join(realTemp(t), "hops", "data"))
	if err := os.WriteFile(l.Program(), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	acct := notRoot
	acct.on = selfinstall.Mac
	ps := ""
	s := resetSearch(hopsfind.Search{Exe: l.Program(), PS: func() ([]byte, error) { return []byte(ps), nil }}, l)
	var out, errb bytes.Buffer
	if code := resetPassword("", nil, &out, &errb, s, acct); code != 0 || !strings.HasPrefix(out.String(), "Data folder: "+now+" (the default, next to this program)\n") {
		t.Errorf("exit %d\n%s%s", code, out.String(), errb.String())
	}
	if mustChange(t, now) != 1 || mustChange(t, was) != 0 {
		t.Error("the wrong password was reset")
	}
	ps = "   77 /usr/local/hops/hops --data " + was + "\n"
	if code := resetPassword("", nil, &out, &errb, s, acct); code != 1 || !strings.Contains(errb.String(), "Found HOPS data in 2 folders, so nothing was changed:\n") {
		t.Errorf("both run: exit %d\n%s", code, errb.String())
	}
}

// The folder is said in plain words, with --data and without it, and no line of a log is shown.
func TestResetPassword_SaysTheFolderAndNoLogLine(t *testing.T) {
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(was) })
	exe := fakeProgram(t)
	dir := dataFolder(t, filepath.Join(filepath.Dir(exe), "data"))
	for how, args := range map[string][]string{"the default, next to this program": nil, "the folder you gave with --data": {"--data", dir}} {
		var out, errb bytes.Buffer
		if code := resetPassword("", args, &out, &errb, hopsfind.Search{Exe: exe}, notRoot); code != 0 || errb.Len() != 0 {
			t.Fatalf("%s: exit %d: %s", how, code, errb.String())
		}
		if want := "Data folder: " + dir + " (" + how + ")\nTemporary password: "; !strings.HasPrefix(out.String(), want) {
			t.Errorf("%q doesn't start with %q", out.String(), want)
		}
	}
	if log.Len() != 0 {
		t.Errorf("a log line is shown: %s", log.String())
	}
}

// typedInAShell is what a shell gives to sudo, or to the program itself, when line is typed.
func typedInAShell(t *testing.T, line string) []string {
	t.Helper()
	script := line
	if after, ok := strings.CutPrefix(line, "sudo "); ok {
		script = "printf '%s\\n' " + after
	} else {
		script = "printf '%s\\n' " + line
	}
	out, err := exec.Command("sh", "-c", script).Output()
	if err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
}

// The line under the list of folders works with each of them in it: it has sudo where it was typed with that, or HOPS's data
// opens only so (a Mac), and quotes for a folder with a space in its name.
func TestResetPassword_TheLineUnderTheListWorks(t *testing.T) {
	yes, no := func() bool { return true }, func() bool { return false }
	root, sam := func() int { return 0 }, func() int { return 1000 }
	for what, c := range map[string]struct {
		on   selfinstall.System
		euid func() int
		sudo func() bool
		has  string
	}{
		"a Mac, with sudo":                   {selfinstall.Mac, root, yes, "sudo "},
		"a Mac, without":                     {selfinstall.Mac, sam, yes, "sudo "},
		"Linux, with sudo":                   {selfinstall.Linux, root, yes, "sudo "},
		"Linux, root where there is no sudo": {selfinstall.Linux, root, no, ""},
		"Linux, somebody's own HOPS":         {selfinstall.Linux, sam, yes, ""},
	} {
		t.Run(what, func(t *testing.T) {
			l := selfinstall.Layout{Root: realTemp(t), On: c.on}
			now, was := dataFolder(t, l.Data()), dataFolder(t, filepath.Join(realTemp(t), "my hops", "data"))
			program := l.Program()
			if err := os.MkdirAll(l.ProgramDir(), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(program, nil, 0o755); err != nil {
				t.Fatal(err)
			}
			acct := notRoot
			acct.on, acct.euid, acct.sudo = c.on, c.euid, c.sudo
			s := hopsfind.Search{Exe: program, WellKnown: []string{now, was}}
			var out, errb bytes.Buffer
			if code := resetPassword("", nil, &out, &errb, s, acct); code != 1 || out.Len() != 0 {
				t.Fatalf("exit %d\n%s%s", code, out.String(), errb.String())
			}
			line := c.has + hopsfind.ShellQuote(program) + " reset-password --data '<folder>'"
			if want := "\nChoose one, and type this with it in place of <folder>, and keep the quotes:\n  " + line + "\n"; !strings.HasSuffix(errb.String(), want) {
				t.Fatalf("got\n%s\nwant it to end with%s", errb.String(), want)
			}
			for _, folder := range []string{now, was} {
				if !strings.Contains(errb.String(), "  "+folder+" (") {
					t.Errorf("%s isn't listed", folder)
				}
				if got, want := typedInAShell(t, strings.Replace(line, "<folder>", folder, 1)), []string{program, "reset-password", "--data", folder}; !slices.Equal(got, want) {
					t.Errorf("a shell takes it as %q, not %q", got, want)
				}
			}
		})
	}
}
