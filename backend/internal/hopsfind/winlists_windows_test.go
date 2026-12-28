package hopsfind

import (
	"os"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// These tests ask the Windows computer they run on, and change nothing there. -test.v shows what it wouldn't tell.

func TestWindows_RunningPrograms(t *testing.T) {
	list, unread, err := runningPrograms()
	if err != nil || len(unread) != 0 {
		t.Fatalf("unread %q, %v", unread, err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range list {
		if p.Err != nil {
			t.Logf("not told: process %d %s %s: %v", p.PID, p.Name, p.Exe, p.Err)
		}
		if p.PID == os.Getpid() {
			found = true
			if !strings.EqualFold(p.Exe, exe) || !slices.Equal(p.Args, os.Args[1:]) || p.Parent != os.Getppid() || p.Err != nil {
				t.Errorf("this program: got %+v, want %s %q from process %d", p, exe, os.Args[1:], os.Getppid())
			}
		}
	}
	if !found {
		t.Errorf("this program isn't in the list of %d", len(list))
	}
}

func TestWindows_CommandWords(t *testing.T) {
	for _, words := range [][]string{
		{"hops.exe", "--data", `C:\hops test\data`},
		{"hops.exe", "--data", `C:\hops test\data\`, "--host", ""},
		{"hops.exe", `a"b`, `c\"d`, `e\\f g`},
	} {
		if got := commandWords(windows.ComposeCommandLine(words)); !slices.Equal(got, words) {
			t.Errorf("got %q, want %q", got, words)
		}
	}
}

func TestWindows_Services(t *testing.T) {
	jobs, unread, err := startedByWindows()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range unread {
		t.Log(line)
	}
	log := slices.IndexFunc(jobs, func(j Job) bool { return strings.EqualFold(j.Name, "EventLog") }) // every Windows has it, turned on
	if log < 0 || !jobs[log].Enabled || jobs[log].PID == 0 || !strings.EqualFold(winFolder(jobs[log].Program), jobs[log].Dir) || len(jobs[log].Args) == 0 {
		t.Errorf("the event log's service isn't right in the list of %d: %+v", len(jobs), jobs[max(log, 0):min(max(log, 0)+1, len(jobs))])
	}
	for _, j := range jobs {
		if !isProgramFile(j.Program) {
			t.Logf("no such program: service %s: %s %q", j.Name, j.Program, j.Args)
		}
	}
}
