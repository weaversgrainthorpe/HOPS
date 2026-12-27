//go:build !windows

package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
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
	if !strings.Contains(errb.String(), "cannot look inside "+blocked+" (permission denied)") || strings.Contains(errb.String(), "no HOPS database") {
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
		"To reset the password there, run it again with that folder:\n  hops reset-password --data <folder>\n\nTemporary password: "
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
