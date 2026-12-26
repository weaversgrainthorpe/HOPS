//go:build !windows

package main

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// What a hostile program on this computer could put on an admin's screen through its --data: a line of its own, and
// codes that move the cursor or clear the screen.
const tricky = "data\n  sudo rm -rf /\x1b[2J\x1b]0;HOPS\a\u202ed"

// noTricks fails when out has a line starting with the command, or any control or hidden character but a new line.
func noTricks(t *testing.T, what, out string) {
	t.Helper()
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "sudo rm") {
			t.Errorf("%s: a line made by the folder's name: %q", what, l)
		}
	}
	if strings.ContainsAny(out, "\x1b\a\r\u202e") {
		t.Errorf("%s: codes reached the screen: %q", what, out)
	}
}

// Everything reset-password prints that came from outside HOPS is shown as text: a folder, how it was found, a
// database path or a line to paste never starts a line of its own nor sends the terminal a code.
func TestResetPasswordShowsOutsideWordsAsText(t *testing.T) {
	run := func(what string, want int, s dataSearch, acct accountOps, args ...string) string {
		t.Helper()
		var out, errb bytes.Buffer
		if code := resetPassword("", args, &out, &errb, s, acct); code != want {
			t.Fatalf("%s: exit %d: %s", what, code, errb.String())
		}
		all := out.String() + errb.String()
		noTricks(t, what, all)
		if !strings.Contains(all, `sudo rm`) {
			t.Errorf("%s: the folder isn't named: %q", what, all)
		}
		return all
	}
	readOnly := notRoot
	readOnly.writable = func(string) bool { return false }
	notAllowed := notRoot
	notAllowed.stat = func(p string, _ bool) (fileInfo, error) {
		return fileInfo{}, &fs.PathError{Op: "stat", Path: p, Err: fs.ErrPermission}
	}
	root := notRoot
	root.euid = func() int { return 0 }
	root.stat = func(string, bool) (fileInfo, error) { return fileInfo{uid: 7, symlink: true}, nil }

	bad := filepath.Join(t.TempDir(), tricky)
	proc := t.TempDir()
	fakeProc(t, proc, "10", []string{"/opt/hops/hops", "--data", bad}, "")
	one := dataSearch{procDir: proc}
	run("no hops.db there", 1, one, notRoot)
	dataFolder(t, bad)
	run("found and reset", 0, one, notRoot)
	run("not this user's", 1, one, readOnly)
	run("can't be checked", 1, one, notAllowed)
	run("a link, as root", 1, one, root)
	run("typed", 1, one, readOnly, "--data", bad)
	run("typed, none there", 1, one, notRoot, "--data", bad+"x")

	other := dataFolder(t, filepath.Join(t.TempDir(), "other"))
	fakeProc(t, proc, "11", []string{"/opt/hops/hops", "--data", other}, "")
	run("two folders", 1, one, notRoot)

	// A program of that name, in the line to paste.
	exeDir := filepath.Join(t.TempDir(), tricky)
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(exeDir, "hops")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	run("the program's own folder", 1, dataSearch{exe: exe}, notRoot)

	// A service's name, and its folder.
	units := t.TempDir()
	unit := "hops" + strings.ReplaceAll(tricky, "/", "") + ".service"
	if err := os.WriteFile(filepath.Join(units, unit), []byte("[Service]\nExecStart=/opt/hops/hops --data "+other+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("a service", 0, dataSearch{unitDirs: []string{units}}, notRoot)

	if os.Geteuid() != 0 {
		// Folders this user can't look inside.
		if err := os.Chmod(filepath.Dir(bad), 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(filepath.Dir(bad), 0o755) })
		onlyBad := t.TempDir()
		fakeProc(t, onlyBad, "10", []string{"/opt/hops/hops", "--data", bad}, "")
		run("can't look inside", 1, dataSearch{procDir: onlyBad}, notRoot)
		run("typed, can't look inside", 1, one, notRoot, "--data", bad)
	}
}

// A folder with nothing hidden in it is shown as it is, and one with a space, a quote or a hidden character still
// makes a line that can be pasted: the shell reads back exactly the folder.
func TestLinesToPasteStayRight(t *testing.T) {
	for in, want := range map[string]string{
		"/srv/HOPS data":     "/srv/HOPS data",
		"/srv/It's \"ours\"": "/srv/It's \"ours\"",
		"/srv/Büro/日本":       "/srv/Büro/日本",
		"/srv/a\nb":          `"/srv/a\nb"`,
		"/srv/\x1b[2J":       `"/srv/\x1b[2J"`,
	} {
		if got := shown(in); got != want {
			t.Errorf("shown(%q) = %s, want %s", in, got, want)
		}
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal("this test reads the lines back with bash, and there is none here:", err)
	}
	for _, in := range []string{"", "/srv/hops", "/srv/HOPS data", "/srv/It's \"ours\"", "/srv/$HOME`x`\\n", "/srv/Büro", "/srv/a\nb'c\\d é", "/srv/\x1b[2J1", tricky, "/srv/\xff9"} {
		q := shellQuote(in)
		if shown(q) != q {
			t.Errorf("shellQuote(%q) = %q has hidden characters", in, q)
		}
		out, err := exec.Command(bash, "-c", "printf '%s' "+q).Output() // #nosec G204 -- the quoting under test
		if err != nil || string(out) != in {
			t.Errorf("shellQuote(%q) = %s, read back as %q (%v)", in, q, out, err)
		}
	}
}
