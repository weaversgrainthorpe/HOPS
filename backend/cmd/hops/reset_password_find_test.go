package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// fakeProgram makes an empty "hops" program file in a new folder and returns
// its path; the default data folder is "data" beside it.
func fakeProgram(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, "hops")
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

// dataFolder makes dir (and parents) holding a hops.db with an admin user.
func dataFolder(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	makeResetDB(t, dir, true)
	return dir
}

// fakeProc adds a process to a fake /proc tree.
func fakeProc(t *testing.T, proc, pid string, argv []string, cwd string) {
	t.Helper()
	d := filepath.Join(proc, pid)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "cmdline"), []byte(strings.Join(argv, "\x00")+"\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cwd != "" {
		if err := os.Symlink(cwd, filepath.Join(d, "cwd")); err != nil {
			t.Fatal(err)
		}
	}
}

// notRoot is an ordinary user who may write anywhere.
var notRoot = accountOps{
	euid:       func() int { return 1000 },
	stat:       func(string, bool) (fileInfo, error) { return fileInfo{uid: 1000, gid: 1000, regular: true}, nil },
	lookupUser: func(int) (string, int, error) { return "me", 1000, nil },
	writable:   func(string) bool { return true },
}

func mustChange(t *testing.T, dir string) int {
	t.Helper()
	if _, must, _ := adminRow(t, dir); must {
		return 1
	}
	return 0
}

func TestFindDataDefaultOnly(t *testing.T) {
	exe := fakeProgram(t)
	want := dataFolder(t, filepath.Join(filepath.Dir(exe), "data"))
	var out, errb bytes.Buffer
	s := hopsfind.Search{Exe: exe, ProcDir: filepath.Join(t.TempDir(), "proc"), UnitDirs: []string{t.TempDir()}, WellKnown: []string{filepath.Join(t.TempDir(), "none")}}
	if code := resetPassword("", nil, &out, &errb, s, notRoot); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if !strings.HasPrefix(out.String(), "Data folder: "+want+" (the default, next to this program)\n") {
		t.Errorf("output should start with the folder: %q", out.String())
	}
	if mustChange(t, want) != 1 {
		t.Error("password not reset")
	}
}

// The same folder found by a running process (through a symlink) and by a
// service is one candidate, not two.
func TestFindDataDedupe(t *testing.T) {
	real := dataFolder(t, filepath.Join(t.TempDir(), "data"))
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	proc, units := t.TempDir(), t.TempDir()
	fakeProc(t, proc, "10", []string{"hops-linux-amd64", "--data=" + link}, "/")
	if err := os.WriteFile(filepath.Join(units, "hops.service"), []byte("ExecStart=/opt/hops/hops --data "+real+"/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	s := hopsfind.Search{ProcDir: proc, UnitDirs: []string{units}, WellKnown: []string{real}}
	if code := resetPassword("", nil, &out, &errb, s, notRoot); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if !strings.HasPrefix(out.String(), "Data folder: "+real+" (running HOPS, process 10; service hops.service; usual install location)\n") {
		t.Errorf("output: %q", out.String())
	}
}

func TestFindDataSeveralChangesNothing(t *testing.T) {
	exe := fakeProgram(t)
	def := dataFolder(t, filepath.Join(filepath.Dir(exe), "data"))
	other := dataFolder(t, filepath.Join(t.TempDir(), "other"))
	var out, errb bytes.Buffer
	s := hopsfind.Search{Exe: exe, WellKnown: []string{other}}
	if code := resetPassword("", nil, &out, &errb, s, notRoot); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	msg := errb.String()
	for _, want := range []string{"Found HOPS data in 2 folders, so nothing was changed", def, other, "--data"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q: %s", want, msg)
		}
	}
	if out.Len() != 0 {
		t.Errorf("unexpected stdout %q", out.String())
	}
	if mustChange(t, def) != 0 || mustChange(t, other) != 0 {
		t.Error("a database was changed")
	}
}

func TestFindDataNoneListsPlaces(t *testing.T) {
	exe := fakeProgram(t)
	units := t.TempDir()
	missing := filepath.Join(t.TempDir(), "var-lib-hops")
	var out, errb bytes.Buffer
	s := hopsfind.Search{Exe: exe, ProcDir: t.TempDir(), UnitDirs: []string{units}, WellKnown: []string{missing}}
	if code := resetPassword("", nil, &out, &errb, s, notRoot); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	msg := errb.String()
	for _, want := range []string{"Found no HOPS database (hops.db), so nothing was changed", filepath.Join(filepath.Dir(exe), "data"), "no other HOPS is running", "HOPS services (hops*.service): none", missing, "--data '<folder>'"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q: %s", want, msg)
		}
	}
	if entries, _ := os.ReadDir(filepath.Dir(exe)); len(entries) != 1 {
		t.Errorf("something was created beside the program: %v", entries)
	}
}

func TestFindDataExplicitSkipsSearch(t *testing.T) {
	dir := dataFolder(t, t.TempDir())
	s := hopsfind.Search{Services: func() ([]hopsfind.ServiceCommand, []string, error) {
		t.Error("searched although --data was given")
		return nil, nil, nil
	}}
	var out, errb bytes.Buffer
	if code := resetPassword("", []string{"--data", dir}, &out, &errb, s, notRoot); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if want := "Data folder: " + dir + " (the folder you gave with --data)\nTemporary password: "; !strings.HasPrefix(out.String(), want) {
		t.Errorf("it should start with the folder it used, as without --data: %q", out.String())
	}
}

// fakeSystemctl answers list-unit-files and cat from fixed text; a unit with
// no cat text fails, as systemctl does for an unknown unit.
func fakeSystemctl(list string, cat map[string]string) func(...string) ([]byte, error) {
	return func(args ...string) ([]byte, error) {
		switch args[0] {
		case "list-unit-files":
			return []byte(list), nil
		case "cat":
			if body, ok := cat[args[len(args)-1]]; ok {
				return []byte(body), nil
			}
			return nil, errors.New("exit status 1")
		}
		return nil, errors.New("unexpected systemctl call")
	}
}

// A drop-in from `systemctl edit` that resets ExecStart wins over the unit
// file, and the found folder is announced with the service's name.
func TestFindDataSystemctlDropIn(t *testing.T) {
	old := dataFolder(t, filepath.Join(t.TempDir(), "old"))
	edited := dataFolder(t, filepath.Join(t.TempDir(), "edited data"))
	cat := "# /etc/systemd/system/hops.service\n[Service]\nExecStart=/opt/hops/hops --data " + old + "\n\n" +
		"# /etc/systemd/system/hops.service.d/override.conf\n[Service]\nExecStart=\nExecStart=/opt/hops/hops --data \"" + edited + "\"\n"
	s := hopsfind.Search{Systemctl: fakeSystemctl("hops.service enabled enabled\n", map[string]string{"hops.service": cat})}
	var out, errb bytes.Buffer
	if code := resetPassword("", nil, &out, &errb, s, notRoot); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if !strings.HasPrefix(out.String(), "Data folder: "+edited+" (service hops.service)\n") {
		t.Errorf("output: %q", out.String())
	}
	if mustChange(t, old) != 0 {
		t.Error("the overridden folder was changed")
	}
}
