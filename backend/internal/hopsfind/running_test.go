package hopsfind

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// These tests are of what a Mac and Windows tell, and pass on every system: the paths are the system's own, so on
// Windows they are Windows's.

// listed is a made-up Mac or Windows computer: its 2 lists, and the programs on it that are HOPS.
type listed struct {
	t     *testing.T
	home  string
	hops  map[string]bool
	procs []Proc
	jobs  []Job
}

func newListed(t *testing.T) *listed {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir()) // a Mac's own is under a link
	if err != nil {
		t.Fatal(err)
	}
	return &listed{t: t, home: home, hops: map[string]bool{}, procs: []Proc{{PID: 99, Exe: filepath.Join(home, "self", "hops"), Args: []string{"install"}}}}
}

// program puts a program file on the computer.
func (l *listed) program(hops bool, path ...string) string {
	l.t.Helper()
	p := filepath.Join(append([]string{l.home}, path...)...)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		l.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("a program"), 0o600); err != nil {
		l.t.Fatal(err)
	}
	l.hops[p] = hops
	return p
}

func (l *listed) search() Search {
	return Search{SelfPID: 99, IsHOPS: func(p string) (bool, error) { return l.hops[p], nil },
		Running: func() ([]Proc, []string, error) { return l.procs, nil, nil },
		Jobs:    func() ([]Job, []string, error) { return l.jobs, nil, nil }}
}

// finds fails unless exactly these are found, and nothing was in the way of looking.
func (l *listed) finds(from string, want ...Install) Result {
	l.t.Helper()
	r := l.search().Installs(from)
	if len(r.Blocked) != 0 {
		l.t.Errorf("blocked: %q", r.Blocked)
	}
	if !slices.EqualFunc(r.Installs, want, func(a, b Install) bool { return reflect.DeepEqual(a, b) }) {
		l.t.Errorf("found\n got %+v\nwant %+v\nlooked %q", r.Installs, want, r.Looked)
	}
	return r
}

// besideIt is a relative --data as the guide has it typed: .\data on Windows, ./data on a Mac.
var besideIt = "." + string(filepath.Separator) + "data"

// Windows, in a window: it doesn't tell the folder that HOPS was started in.
func TestListed_InAWindow(t *testing.T) {
	l := newListed(t)
	program := l.program(true, "hops", "hops-windows-amd64.exe")
	data := filepath.Join(l.home, "hops", "data")
	elsewhere := filepath.Join(l.home, "my data")
	run := func(folder string, args ...string) Install {
		l.procs = append(l.procs[:1], Proc{PID: 7, Parent: 6, Exe: program, Args: args, User: "sam"})
		return Install{Program: program, Args: args, DataDir: folder, PID: 7, Kind: ByHand, User: "sam", How: []string{"running HOPS, process 7"}}
	}

	// Nothing in the folder beside the program: it was started from another one, so its data isn't guessed at.
	for _, args := range [][]string{{"--data", besideIt}, nil} {
		r := l.finds("", run("", args...))
		if want := Textf("running HOPS, process 7: couldn't tell its data folder: the folder it was started in isn't known, and there is no hops.db in %s", data); !contains(r.Looked, want) {
			t.Errorf("%q: looked lacks %q: %q", args, want, r.Looked)
		}
	}
	l.finds("", run(elsewhere, "--data", elsewhere))
	dataFolder(t, data)
	l.finds("", run(data, "--data", besideIt))
	l.finds("", run(data))
	in := run(elsewhere, "--host", "192.0.2.10", "--data", elsewhere)
	in.Host = "192.0.2.10"
	l.finds("", in)
}

// A Mac tells the folder, and that is what a relative --data is taken from: a hops.db beside the program is another's.
func TestListed_InTerminal(t *testing.T) {
	l := newListed(t)
	program := l.program(true, "Downloads", "hops-darwin-arm64")
	dataFolder(t, filepath.Join(l.home, "Downloads", "data"))
	dir := filepath.Join(l.home, "sam")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	args := []string{"--data", besideIt}
	l.procs = append(l.procs, Proc{PID: 7, Parent: 6, Exe: program, Args: args, Dir: dir, User: "sam"})
	l.finds("", Install{Program: program, Args: args, Dir: dir, DataDir: filepath.Join(dir, "data"), PID: 7, Kind: ByHand, User: "sam",
		How: []string{"running HOPS, process 7"}})
}

// The service of the guide, which NSSM runs: HOPS is NSSM's child. Turned off and not running, it is still a HOPS.
func TestListed_NSSM(t *testing.T) {
	l := newListed(t)
	program, dir := l.program(true, "hops", "hops-windows-amd64.exe"), filepath.Join(l.home, "hops")
	data := filepath.Join(dir, "data")
	args := []string{"--data", data}
	job := Job{Name: "HOPS", Kind: SystemService, Program: program, Args: args, Dir: dir, User: "LocalSystem"}
	other := Job{Name: "Backup", Kind: SystemService, Program: l.program(false, "backup", "hops.exe"), Enabled: true, PID: 300}
	want := Install{Program: program, Args: args, Dir: dir, DataDir: data, Service: "HOPS", Kind: SystemService, User: "LocalSystem", How: []string{"service HOPS"}}

	l.jobs = []Job{other, job}
	l.finds("", want)

	job.Enabled, want.Enabled = true, true
	l.jobs = []Job{other, job}
	l.finds("", want)

	job.PID = 40
	l.jobs = []Job{other, job}
	l.procs = append(l.procs, Proc{PID: 40, Parent: 2, Exe: l.program(false, "hops", "nssm.exe")}, Proc{PID: 41, Parent: 40, Exe: program, Args: args})
	want.PID, want.How = 41, []string{"service HOPS", "running HOPS, process 41"}
	l.finds("", want)

	// A second one that the service has running is a HOPS too, not taken for the first.
	l.procs = append(l.procs, Proc{PID: 42, Parent: 40, Exe: program, Args: args})
	l.finds("", want, Install{Program: program, Args: args, DataDir: data, Dir: dir, PID: 42, Kind: ByHand, StartedBy: "HOPS", StartedByEnabled: true,
		How: []string{"running HOPS, process 42, started by the service HOPS"}})

	// Between 2 starts there is only NSSM: the service runs all the same.
	l.procs = l.procs[:2]
	want.PID, want.How = 40, []string{"service HOPS"}
	l.finds("", want)
}

// A service's own folder is what a relative --data of its running program is taken from, as Windows doesn't tell that one.
func TestListed_NSSMFolder(t *testing.T) {
	l := newListed(t)
	program, dir := l.program(true, "hops", "hops.exe"), filepath.Join(l.home, "elsewhere")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dataFolder(t, filepath.Join(l.home, "hops", "data")) // another's
	args := []string{"--data", "data"}
	l.jobs = []Job{{Name: "HOPS", Kind: SystemService, Program: program, Args: args, Dir: dir, PID: 40}}
	l.procs = append(l.procs, Proc{PID: 41, Parent: 40, Exe: program, Args: args})
	l.finds("", Install{Program: program, Args: args, Dir: dir, DataDir: filepath.Join(dir, "data"), PID: 41, Service: "HOPS", Kind: SystemService,
		How: []string{"service HOPS", "running HOPS, process 41"}})
}

// A service that was set to another folder since it started: neither is taken for its data.
func TestListed_ChangedSinceItStarted(t *testing.T) {
	l := newListed(t)
	program := l.program(true, "hops", "hops.exe")
	before, after := filepath.Join(l.home, "before"), filepath.Join(l.home, "after")
	l.jobs = []Job{{Name: "HOPS", Kind: SystemService, Program: program, Args: []string{"--data", after}, Dir: l.home, PID: 40}}
	l.procs = append(l.procs, Proc{PID: 41, Parent: 40, Exe: program, Args: []string{"--data", before}})
	r := l.search().Installs("")
	if len(r.Installs) != 1 || r.Installs[0].DataDir != "" {
		t.Errorf("found %+v", r.Installs)
	}
	if want := Textf("service HOPS: couldn't tell its data folder: it is running on %s, but its service now says %s", before, after); !contains(r.Looked, want) {
		t.Errorf("looked lacks %q: %q", want, r.Looked)
	}
}

// The launchd jobs a person wrote on a Mac: launchd runs HOPS itself.
func TestListed_Launchd(t *testing.T) {
	for kind, how := range map[Kind]string{SystemService: "service com.example.pages", UserService: "service com.example.pages of the account sam"} {
		l := newListed(t)
		program, data := l.program(true, "Applications", "start page"), filepath.Join(l.home, "Pages")
		args := []string{"--data", data}
		job := Job{Name: "com.example.pages", File: filepath.Join(l.home, "pages.plist"), Kind: kind, Program: program, Args: args, Dir: l.home, User: "sam", Enabled: true, PID: 7}
		want := Install{Program: program, Args: args, Dir: l.home, DataDir: data, PID: 7, Service: job.Name, File: job.File, Kind: kind, User: "sam",
			Enabled: true, How: []string{how, "running HOPS, process 7"}}
		l.jobs = []Job{job}
		l.procs = append(l.procs, Proc{PID: 7, Parent: 1, Exe: program, Args: args, Dir: l.home, User: "sam"})
		l.finds("", want)

		l.procs = l.procs[:1]
		job.PID, job.Enabled = 0, false
		l.jobs = []Job{job}
		want.PID, want.Enabled, want.How = 0, false, want.How[:1]
		l.finds("", want)
	}
}

// A job that starts HOPS from a script of its own.
func TestListed_JobWithAScript(t *testing.T) {
	l := newListed(t)
	program, data := l.program(true, "hops", "hops"), filepath.Join(l.home, "hops", "data")
	args := []string{"--data", data}
	job := Job{Name: "com.example.pages", File: "pages.plist", Kind: SystemService, Program: l.program(false, "start.sh"), Dir: "/", Enabled: true, PID: 7}
	l.jobs = []Job{job}
	hops := Proc{PID: 7, Parent: 1, Exe: program, Args: args, Dir: l.home}
	want := Install{Program: program, Args: args, Dir: l.home, DataDir: data, PID: 7, Service: job.Name, File: job.File, Kind: SystemService, Enabled: true,
		How: []string{"service com.example.pages", "running HOPS, process 7"}}
	l.procs = append(l.procs, hops) // "exec hops": it is the job's own process
	l.finds("", want)

	hops.PID, hops.Parent = 8, 7 // the script waits for it
	l.procs[1] = hops
	want.PID, want.Service, want.File, want.Kind, want.Enabled = 8, "", "", ByHand, false
	want.StartedBy, want.StartedByEnabled, want.How = job.Name, true, []string{"running HOPS, process 8, started by the service com.example.pages"}
	l.finds("", want)
}

func TestListed_TwoAtOnce(t *testing.T) {
	l := newListed(t)
	a, b := l.program(true, "a", "hops.exe"), l.program(true, "b", "hops.exe")
	dataA, dataB, dataC := filepath.Join(l.home, "a", "data"), filepath.Join(l.home, "b", "data"), filepath.Join(l.home, "c")
	in := func(program, data string, pid int, how ...string) Install {
		return Install{Program: program, Args: []string{"--data", data}, DataDir: data, PID: pid, Kind: ByHand, How: how}
	}
	l.jobs = []Job{{Name: "HOPS", Kind: SystemService, Program: a, Args: []string{"--data", dataA}, PID: 40}}
	l.procs = append(l.procs, Proc{PID: 50, Parent: 6, Exe: a, Args: []string{"--data", dataC}},
		Proc{PID: 41, Parent: 40, Exe: a, Args: []string{"--data", dataA}}, Proc{PID: 51, Parent: 6, Exe: b, Args: []string{"--data", dataB}})
	service := in(a, dataA, 41, "service HOPS", "running HOPS, process 41")
	service.Kind, service.Service = SystemService, "HOPS"
	l.finds("", service, in(a, dataC, 50, "running HOPS, process 50"), in(b, dataB, 51, "running HOPS, process 51"))
}

// Only a HOPS that serves dashboards is one: never a program for its name, nor this one, nor a command of HOPS's own.
func TestListed_NotHOPS(t *testing.T) {
	l := newListed(t)
	named, real := l.program(false, "other", "hops.exe"), l.program(true, "hops", "hops.exe")
	l.jobs = []Job{{Name: "HOPS", Kind: SystemService, Program: named, Args: []string{"--data", l.home}, PID: 40},
		{Name: "Reset", Kind: SystemService, Program: real, Args: []string{"reset-password"}}}
	l.procs = append(l.procs, Proc{PID: 40, Exe: named, Args: []string{"--data", l.home}}, Proc{PID: 41, Exe: real, Args: []string{"install"}},
		Proc{PID: 42, Exe: named, Err: fs.ErrPermission}) // what isn't HOPS needn't tell more
	r := l.finds("")
	for _, want := range []string{"services: looked at 2, none starts HOPS", "running programs: looked at 3, none is HOPS"} {
		if !contains(r.Looked, want) {
			t.Errorf("looked lacks %q: %q", want, r.Looked)
		}
	}

	s := l.search()
	s.IsHOPS = nil
	if r := s.Installs(""); len(r.Installs) != 0 || len(r.Blocked) != 0 {
		t.Errorf("by what is in the files: found %+v, blocked %q", r.Installs, r.Blocked)
	}
}

// A HOPS on disk that nothing starts is only found by the folder given.
func TestListed_NothingStartsIt(t *testing.T) {
	l := newListed(t)
	l.program(true, "hops", "hops.exe")
	data := dataFolder(t, filepath.Join(l.home, "hops", "data"))
	l.finds("")
	l.finds(data, Install{DataDir: data, Kind: ByHand, How: []string{FromFolder}})

	args := []string{"--data", data}
	program := filepath.Join(l.home, "hops", "hops.exe")
	l.jobs = []Job{{Name: "HOPS", Kind: SystemService, Program: program, Args: args}}
	l.finds(data, Install{Program: program, Args: args, DataDir: data, Service: "HOPS", Kind: SystemService, How: []string{"service HOPS", FromFolder}})
}

// A job whose program isn't there is named, and one that may be a HOPS is given whole: it could be on a disk that isn't
// connected.
func TestListed_ProgramGone(t *testing.T) {
	l := newListed(t)
	at := func(name string) string { return filepath.Join(l.home, "gone", name) }
	hops := Job{Name: "HOPS", Kind: SystemService, Program: at("start.exe"), Args: []string{"--data", l.home}, Enabled: true}
	pages := Job{Name: "com.example.pages", Kind: SystemService, Program: at("hops-darwin-arm64")}
	l.jobs = []Job{hops, pages, {Name: "Updater", Program: at("updater.exe")}, {Name: "lan.hops.helper", Program: at("hops-helper")}}
	r := l.finds("")
	if !reflect.DeepEqual(r.Gone, []Job{hops, pages}) {
		t.Errorf("gone: %+v", r.Gone)
	}
	for _, j := range l.jobs {
		if want := Textf("service %s: its program isn't there (%s)", j.Name, j.Program); !contains(r.Looked, want) {
			t.Errorf("looked lacks %q: %q", want, r.Looked)
		}
	}
}

// What couldn't be looked at is said with where, and is never "no HOPS here". What could be is still found.
func TestListed_CouldntLook(t *testing.T) {
	denied := &fs.PathError{Op: "open", Path: "x", Err: errors.New("access is denied")}
	l := newListed(t)
	program, args := l.program(true, "hops", "hops.exe"), []string{"--data", l.home}
	gone := filepath.Join(l.home, "gone", "hops")
	other := l.program(false, "other", "other.exe")
	l.jobs = []Job{{Name: "HOPS", Kind: SystemService, Program: program, Args: args}}
	l.procs = append(l.procs, Proc{PID: 7, Exe: program, Args: []string{"--data", l.home}})
	for what, c := range map[string]struct {
		change  func(s *Search)
		blocked []string
		found   int
	}{
		"no list at all": {func(s *Search) { s.Running, s.Jobs = nil, nil }, []string{"there is no way to look for HOPS on this system"}, 0},
		"no list of running programs": {func(s *Search) { s.Running = nil },
			[]string{"there is no way to look at the running programs on this system"}, 1},
		"no list of services": {func(s *Search) { s.Jobs = nil },
			[]string{"there is no way to look at the services on this system"}, 1},
		"the running programs": {func(s *Search) { s.Running = func() ([]Proc, []string, error) { return nil, nil, denied } },
			[]string{"couldn't list the running programs (access is denied)"}, 1},
		"the services": {func(s *Search) { s.Jobs = func() ([]Job, []string, error) { return nil, nil, denied } },
			[]string{"couldn't list the services (access is denied)"}, 1},
		"a list cut short": {func(s *Search) { s.Running = func() ([]Proc, []string, error) { return l.procs, nil, denied } },
			[]string{"couldn't list the running programs (access is denied)"}, 2},
		"no running programs, not even this one": {func(s *Search) { s.Running = func() ([]Proc, []string, error) { return nil, nil, nil } },
			[]string{"the list of running programs came back empty, so it can't be right"}, 1},
		"what the lists say themselves": {func(s *Search) {
			s.Jobs = func() ([]Job, []string, error) { return nil, []string{"one job"}, nil }
			s.Running = func() ([]Proc, []string, error) { return l.procs[:1], []string{"one program"}, nil }
		}, []string{"one job", "one program"}, 0},
		"one program": {func(s *Search) {
			s.Jobs = func() ([]Job, []string, error) { return []Job{{Name: "Odd"}}, nil, nil }
			s.Running = func() ([]Proc, []string, error) {
				return []Proc{{PID: 8, Name: "odd.exe", Err: denied}, {PID: 9, Exe: program, Err: denied}, {PID: 10, Exe: gone}}, nil, nil
			}
		}, []string{"service Odd: couldn't tell which program it starts", "odd.exe (process 8): cannot look inside (access is denied)",
			"running HOPS, process 9: couldn't read how it was started (access is denied)",
			gone + " (process 10): its program file isn't there any more, so it can't be told whether it is HOPS"}, 0},
		"a program file": {func(s *Search) {
			s.IsHOPS = func(string) (bool, error) { return false, denied }
			s.Running = func() ([]Proc, []string, error) { return []Proc{{PID: 8, Exe: other}, {PID: 9, Exe: other}}, nil, nil }
		}, []string{program + " (service HOPS): cannot look inside (access is denied)", other + " (process 8): cannot look inside (access is denied)"}, 0},
	} {
		s := l.search()
		c.change(&s)
		r := s.Installs("")
		if !slices.Equal(r.Blocked, c.blocked) || len(r.Installs) != c.found {
			t.Errorf("%s:\n got %q\nwant %q\nfound %+v, want %d", what, r.Blocked, c.blocked, r.Installs, c.found)
		}
		if s := strings.Join(r.Looked, "\n"); strings.Contains(s, "none ") {
			t.Errorf("%s: said there is none: %q", what, s)
		}
	}
}
