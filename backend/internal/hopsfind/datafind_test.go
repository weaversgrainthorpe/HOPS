package hopsfind

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// realTemp is a temporary folder by its real path (a Mac's own is under a link).
func realTemp(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// dataFolder makes dir (and parents) holding a hops.db.
func dataFolder(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hops.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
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

func TestFindDataRunningProcess(t *testing.T) {
	proc := t.TempDir()
	work := realTemp(t)
	want := dataFolder(t, filepath.Join(work, "rel", "data"))
	fakeProc(t, proc, "4321", []string{"/opt/hops/hops", "--data", "rel/data"}, work)
	fakeProc(t, proc, "77", []string{"/usr/bin/python3", "--data", "rel/data"}, work)                       // not HOPS
	fakeProc(t, proc, "88", []string{"/opt/hops/hops", "reset-password", "--data", "rel/data"}, work)       // not a server
	fakeProc(t, proc, "99", []string{"/opt/hops/hops", "--data", filepath.Join(work, "rel", "data")}, work) // this process
	if err := os.MkdirAll(filepath.Join(proc, "self"), 0o755); err != nil {
		t.Fatal(err)
	}
	found := Search{ProcDir: proc, SelfPID: 99}.DataFolders().Found
	if len(found) != 1 || found[0].Dir != want || !strings.Contains(found[0].Found[0], "process 4321") {
		t.Fatalf("found %+v, want %s from process 4321", found, want)
	}
}

func TestFindDataSystemdUnit(t *testing.T) {
	units := t.TempDir()
	plain := dataFolder(t, filepath.Join(realTemp(t), "plain"))
	spaced := dataFolder(t, filepath.Join(realTemp(t), "with spaces", "data"))
	other := dataFolder(t, filepath.Join(t.TempDir(), "other"))
	files := map[string]string{
		"hops.service":      "[Service]\nUser=hops\nExecStart=/opt/hops/hops --data " + plain + "\n",
		"hops-two.service":  "[Service]\nExecStart=\"/opt/my hops/hops\" \"--data=" + spaced + "\"\n",
		"other.service":     "[Service]\nExecStart=/opt/hops/hops --data " + other + "\n", // not a hops*.service
		"hops-cron.service": "[Service]\nExecStart=/usr/bin/curl --data " + other + "\n",  // not HOPS
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(units, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	found := Search{UnitDirs: []string{units}}.DataFolders().Found
	var dirs []string
	for _, c := range found {
		dirs = append(dirs, c.Dir)
	}
	if len(dirs) != 2 || !contains(dirs, plain) || !contains(dirs, spaced) {
		t.Fatalf("found %v, want %s and %s", dirs, plain, spaced)
	}
}

// The HOPS helper isn't HOPS (A17-8): running, or as a service, it is no place to look for the data, and with nothing else
// there the search says that no HOPS is running.
func TestFindDataLeavesOutTheHelper(t *testing.T) {
	proc, units := t.TempDir(), t.TempDir()
	fakeProc(t, proc, "812", []string{"/usr/local/bin/hops-helper", "run"}, "/")
	if err := os.WriteFile(filepath.Join(units, "hops-helper.service"), []byte("[Service]\nExecStart=/usr/local/bin/hops-helper run\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const macHelper = "/Library/Application Support/HOPS helper/hops-helper"
	for on, s := range map[string]Search{
		"Linux": {ProcDir: proc, UnitDirs: []string{units}},
		"a Mac": {PS: func() ([]byte, error) { return []byte("  812 " + macHelper + " run\n"), nil },
			Process: func(int) (MacProcess, bool) {
				return MacProcess{Exe: macHelper, Argv: []string{macHelper, "run"}, Dir: "/"}, true
			}},
	} {
		looked := strings.Join(s.DataFolders().Looked, "\n")
		if !strings.Contains(looked, "no other HOPS is running") || strings.Contains(looked, "data") || strings.Contains(looked, "process 812") {
			t.Errorf("%s: %s", on, looked)
		}
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestFindDataWellKnown(t *testing.T) {
	want := dataFolder(t, filepath.Join(realTemp(t), "var-lib-hops"))
	found := Search{WellKnown: []string{filepath.Join(t.TempDir(), "missing"), want}}.DataFolders().Found
	if len(found) != 1 || found[0].Dir != want {
		t.Fatalf("found %+v, want %s", found, want)
	}
}

func TestSplitCommandLine(t *testing.T) {
	got := splitCommandLine(`/opt/hops/hops --data "/a b/c" '--x=y z' p\ q`)
	want := []string{"/opt/hops/hops", "--data", "/a b/c", "--x=y z", "p q"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("%q", got)
	}
}

// Without systemctl the unit file and its drop-ins are read, with the same
// ExecStart reset; a failing systemctl cat falls back to the files too.
func TestFindDataUnitFileDropInFallback(t *testing.T) {
	for name, ctl := range map[string]func(...string) ([]byte, error){
		"no systemctl": nil,
		"cat fails":    fakeSystemctl("", nil),
	} {
		t.Run(name, func(t *testing.T) {
			etc, lib := t.TempDir(), t.TempDir()
			old := dataFolder(t, filepath.Join(t.TempDir(), "old"))
			edited := dataFolder(t, filepath.Join(realTemp(t), "edited"))
			write := func(path, body string) {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(lib, "hops.service"), "[Service]\nExecStart=/opt/hops/hops --data "+old+"\n")
			write(filepath.Join(etc, "hops.service.d", "override.conf"), "[Service]\nExecStart=\nExecStart=/opt/hops/hops --data "+edited+"\n")
			found := Search{UnitDirs: []string{etc, lib}, Systemctl: ctl}.DataFolders().Found
			if len(found) != 1 || found[0].Dir != edited || found[0].Found[0] != "service hops.service" {
				t.Fatalf("found %+v, want only %s", found, edited)
			}
		})
	}
}

func TestFindDataReportsGaps(t *testing.T) {
	proc := t.TempDir()
	fakeProc(t, proc, "55", []string{"hops", "--host", "127.0.0.1"}, "") // relative program, no --data, no cwd
	looked := strings.Join(Search{ProcDir: proc}.DataFolders().Looked, "\n")
	if !strings.Contains(looked, "process 55: couldn't tell its data folder") {
		t.Errorf("looked: %s", looked)
	}
	looked = strings.Join(Search{ProcDir: filepath.Join(t.TempDir(), "no-proc")}.DataFolders().Looked, "\n")
	if !strings.Contains(looked, "couldn't list running programs") || strings.Contains(looked, "no other HOPS") {
		t.Errorf("looked: %s", looked)
	}
}
