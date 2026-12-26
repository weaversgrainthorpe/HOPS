package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// procArgs2 is a process as macOS answers kern.procargs2 for it: how many arguments, the program's file, padding, the
// arguments, then its environment.
func procArgs2(exe string, argv ...string) []byte {
	b := []byte{byte(len(argv)), 0, 0, 0}
	b = append(b, exe...)
	b = append(b, 0, 0, 0, 0, 0)
	for _, a := range argv {
		b = append(append(b, a...), 0)
	}
	return append(b, "HOME=/Users/someone\x00--data=/not/an/argument\x00"...)
}

func TestMacProcessArgumentsAreReadWhole(t *testing.T) {
	exe, argv, ok := parseProcArgs2(procArgs2("/Users/a/My HOPS/hops", "./hops", "--data", "./my data", ""))
	if !ok || exe != "/Users/a/My HOPS/hops" || !slices.Equal(argv, []string{"./hops", "--data", "./my data", ""}) {
		t.Errorf("got %q %q %v", exe, argv, ok)
	}
	whole := procArgs2("/opt/hops", "hops", "--data", "/d")
	for _, bad := range [][]byte{nil, {1, 0}, {1, 0, 0, 0}, whole[:12], whole[:22], {0, 0, 0, 0, 'h', 0}, {255, 255, 255, 255, 'h', 0, 'h', 0}} {
		if exe, argv, ok := parseProcArgs2(bad); ok {
			t.Errorf("%q was read as %q %q", bad, exe, argv)
		}
	}
}

// On a Mac the data folder of a running HOPS is found however it was started: with a relative --data (as the guide
// starts it) and from a folder with a space in its name; and ps's words are used for a program macOS won't tell more of.
func TestFindDataRunningOnAMac(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir()) // a Mac's own is under a link
	if err != nil {
		t.Fatal(err)
	}
	run := filepath.Join(home, "My HOPS")
	relative := dataFolder(t, filepath.Join(run, "my data"))
	beside := dataFolder(t, filepath.Join(home, "Other one", "data"))
	if err := os.WriteFile(filepath.Join(home, "Other one", "hops"), nil, 0o600); err != nil { // the program itself
		t.Fatal(err)
	}
	other := dataFolder(t, filepath.Join(home, "theirs"))
	ps := "    1 /sbin/launchd\n" +
		"   10 ./hops --data ./my data\n" +
		"   11 " + filepath.Join(home, "Other one", "hops") + "\n" +
		"   12 /opt/hops --data " + other + "\n" +
		"   13 vi hops.txt\n" +
		"   14 ./hops reset-password\n" +
		"   99 ./hops reset-password\n"
	s := dataSearch{selfPID: 99, ps: func() ([]byte, error) { return []byte(ps), nil },
		process: func(pid int) (macProcess, bool) {
			switch pid {
			case 10:
				return macProcess{exe: filepath.Join(run, "hops"), argv: []string{"./hops", "--data", "./my data"}, dir: run}, true
			case 11:
				return macProcess{exe: filepath.Join(home, "Other one", "hops"), argv: []string{filepath.Join(home, "Other one", "hops")}, dir: "/"}, true
			case 13:
				return macProcess{exe: "/usr/bin/vim", argv: []string{"vi", "hops.txt"}, dir: home}, true
			case 14:
				return macProcess{exe: filepath.Join(run, "hops"), argv: []string{"./hops", "reset-password"}, dir: run}, true
			}
			return macProcess{}, false // another account's program
		}}
	r := s.find()
	var got []string
	for _, c := range r.found {
		got = append(got, c.dir+" "+strings.Join(c.found, ","))
	}
	want := []string{relative + " running HOPS, process 10", beside + " running HOPS, process 11", other + " running HOPS, process 12"}
	if !slices.Equal(got, want) {
		t.Errorf("found:\n got %q\nwant %q\nlooked %q", got, want, r.looked)
	}
}

// A program macOS won't tell more of, started with a relative --data, is said, never taken for "no HOPS is running".
func TestFindDataMacCantTell(t *testing.T) {
	s := dataSearch{ps: func() ([]byte, error) { return []byte("  10 ./hops --data ./data\n"), nil },
		process: func(int) (macProcess, bool) { return macProcess{}, false }}
	if looked := strings.Join(s.find().looked, "\n"); looked != "running HOPS, process 10: couldn't tell its data folder" {
		t.Errorf("looked: %q", looked)
	}
}
