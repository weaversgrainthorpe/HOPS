package hopsfind

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// These tests are of the words and values that Windows gives, and pass on every system.

func TestCommandWords(t *testing.T) {
	for line, want := range map[string][]string{
		``:                             nil,
		`  `:                           nil,
		`--data C:\hops\data`:          {"--data", `C:\hops\data`},
		"  --data\t C:\\hops\\data  ":  {"--data", `C:\hops\data`},
		`--data "C:\hops test\data"`:   {"--data", `C:\hops test\data`},
		`"--data=C:\hops test\data"`:   {`--data=C:\hops test\data`},
		`--data=C:\"hops test"\data`:   {`--data=C:"hops`, `test\data`},
		`--data "C:\hops test\data\"`:  {"--data", `C:\hops test\data"`}, // the guide warns of it: HOPS gets the quote mark too
		`--data "C:\hops test\data\\"`: {"--data", `C:\hops test\data\`},
		`--data "C:\hops test\\\" --host 127.0.0.1`: {"--data", `C:\hops test\" --host 127.0.0.1`},
		`--data C:\hops\data\ --host 127.0.0.1`:     {"--data", `C:\hops\data\`, "--host", "127.0.0.1"},
		`--host "" --data x`:                        {"--host", "", "--data", "x"},
		`"a ""b"" c" d`:                             {`a "b`, "c d"},                 // as every HOPS, a Go program, reads it
		`--data 'C:\hops test'`:                     {"--data", `'C:\hops`, `test'`}, // only "..." quotes
		`"C:\hops\hops.exe" --data "C:\höps\dåta"`:  {`C:\hops\hops.exe`, "--data", `C:\höps\dåta`},
	} {
		if got := commandWords(line); !slices.Equal(got, want) {
			t.Errorf("%s\n got %q\nwant %q", line, got, want)
		}
	}
}

func TestStartLine(t *testing.T) {
	there := []string{`C:\Program Files\HOPS\hops.exe`, `C:\Program Files\Some App\app.exe`, `C:\hops\hops.exe`, `C:\Windows\system32\svchost.exe`}
	isFile := func(p string) bool { return slices.Contains(there, p) }
	for _, c := range []struct {
		line, program string
		args          []string
	}{
		{`"C:\Program Files\HOPS\hops.exe" --data C:\ProgramData\HOPS`, `C:\Program Files\HOPS\hops.exe`, []string{"--data", `C:\ProgramData\HOPS`}},
		{`C:\hops\hops.exe --data "C:\hops test"`, `C:\hops\hops.exe`, []string{"--data", `C:\hops test`}},
		{`C:\hops\hops.exe`, `C:\hops\hops.exe`, nil},
		{`C:\Program Files\Some App\app.exe -run`, `C:\Program Files\Some App\app.exe`, []string{"-run"}}, // no quote marks: the first that is there
		{`C:\Windows\system32\svchost -k netsvcs -p`, `C:\Windows\system32\svchost.exe`, []string{"-k", "netsvcs", "-p"}},
		{`"C:\hops\hops"`, `C:\hops\hops.exe`, nil},
		// Not there any more: the name is as good as it can be told.
		{`"D:\old hops\hops.exe" --data D:\data`, `D:\old hops\hops.exe`, []string{"--data", `D:\data`}},
		{`D:\old hops\HOPS.EXE --data D:\data`, `D:\old hops\HOPS.EXE`, []string{"--data", `D:\data`}},
		{`D:\my.exe.files\hops.exe`, `D:\my.exe.files\hops.exe`, nil},
		{`D:\hops --data D:\data`, `D:\hops`, []string{"--data", `D:\data`}},
		{``, ``, nil},
	} {
		program, args := startLine(c.line, isFile)
		if program != c.program || !slices.Equal(args, c.args) {
			t.Errorf("%s\n got %s %q\nwant %s %q", c.line, program, args, c.program, c.args)
		}
	}
}

func TestWinService_Job(t *testing.T) {
	isFile := func(p string) bool {
		return p == `C:\hops\nssm.exe` || p == `C:\hops\hops-windows-amd64.exe` || p == `C:\Program Files\HOPS\hops.exe`
	}
	guide := &nssmSettings{application: `C:\hops\hops-windows-amd64.exe`, parameters: `--data C:\hops\data`, directory: `C:\hops`}
	const system = `C:\Windows\system32`
	for name, c := range map[string]struct {
		service winService
		want    Job
	}{
		"the guide's, running": {
			winService{name: "HOPS", line: `C:\hops\nssm.exe`, start: startAutomatic, account: "LocalSystem", pid: 40, nssm: guide},
			Job{Name: "HOPS", Kind: SystemService, Program: `C:\hops\hops-windows-amd64.exe`, Args: []string{"--data", `C:\hops\data`}, Dir: `C:\hops`, User: "LocalSystem", Enabled: true, PID: 40, RunBy: `C:\hops\nssm.exe`}},
		"the guide's, turned off and stopped": {
			winService{name: "HOPS", line: `C:\hops\nssm.exe`, start: 4, account: "LocalSystem", nssm: guide},
			Job{Name: "HOPS", Kind: SystemService, Program: `C:\hops\hops-windows-amd64.exe`, Args: []string{"--data", `C:\hops\data`}, Dir: `C:\hops`, User: "LocalSystem", TurnedOff: true, RunBy: `C:\hops\nssm.exe`}},
		"NSSM with no folder or words given": {
			winService{name: "HOPS", line: `C:\hops\nssm.exe`, start: 3, nssm: &nssmSettings{application: `C:\hops\hops-windows-amd64.exe`}},
			Job{Name: "HOPS", Kind: SystemService, Program: `C:\hops\hops-windows-amd64.exe`, Dir: `C:\hops`, RunBy: `C:\hops\nssm.exe`}},
		"NSSM, a program at the top of a disk": {
			winService{name: "HOPS", line: `C:\hops\nssm.exe`, start: 3, nssm: &nssmSettings{application: `D:\hops.exe`}},
			Job{Name: "HOPS", Kind: SystemService, Program: `D:\hops.exe`, Dir: `D:\`, RunBy: `C:\hops\nssm.exe`}},
		"the one hops install makes": {
			winService{name: "HOPSServer", line: `"C:\Program Files\HOPS\hops.exe" --data C:\ProgramData\HOPS`, start: startAutomatic, account: `NT SERVICE\HOPSServer`, pid: 50},
			Job{Name: "HOPSServer", Kind: SystemService, Program: `C:\Program Files\HOPS\hops.exe`, Args: []string{"--data", `C:\ProgramData\HOPS`}, Dir: system, User: `NT SERVICE\HOPSServer`, Enabled: true, PID: 50}},
		"NSSM's settings couldn't be read": { // it is still the service that started what runs under it
			winService{name: "HOPS", line: `C:\hops\nssm.exe`, start: startAutomatic, pid: 40},
			Job{Name: "HOPS", Kind: SystemService, Program: `C:\hops\nssm.exe`, Dir: system, Enabled: true, PID: 40}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := c.service.job(system, isFile); !reflect.DeepEqual(got, c.want) {
				t.Errorf("\n got %+v\nwant %+v", got, c.want)
			}
		})
	}
}

// A run that was cut off after it had stopped the guide's service and turned it off: the next one finds that HOPS.
func TestWinService_TurnedOffIsFound(t *testing.T) {
	l := newListed(t)
	program, dir := l.program(true, "hops files", "hops-windows-amd64.exe"), filepath.Join(l.home, "hops files")
	data := filepath.Join(dir, "data")
	s := winService{name: "HOPS", line: filepath.Join(dir, "nssm.exe"), start: 4, account: "LocalSystem",
		nssm: &nssmSettings{application: program, parameters: `--data "` + data + `"`, directory: dir}}
	l.jobs = []Job{s.job(l.home, isThere)}
	l.finds("", Install{Program: program, Args: []string{"--data", data}, Dir: dir, DataDir: data, Service: "HOPS", Kind: SystemService,
		User: "LocalSystem", TurnedOff: true, RunBy: filepath.Join(dir, "nssm.exe"), How: []string{"service HOPS"}})

	s.nssm.application = filepath.Join(dir, "gone", "hops-windows-amd64.exe")
	l.jobs = []Job{s.job(l.home, isThere)}
	if r := l.finds(""); len(r.Gone) != 1 || r.Gone[0].Name != "HOPS" || !strings.Contains(strings.Join(r.Looked, "\n"), "service HOPS: its program isn't there") {
		t.Errorf("gone %+v, looked %q", r.Gone, r.Looked)
	}
}

func TestPartOfWindows(t *testing.T) {
	for _, name := range []string{"System", "Secure System", "Registry", "Memory Compression", "vmmem", "[System Process]"} {
		if !partOfWindows(name) {
			t.Errorf("%s has no program file", name)
		}
	}
	for _, name := range []string{"hops.exe", "hops-windows-amd64.exe", "csrss.exe", "HOPS.EXE"} {
		if partOfWindows(name) {
			t.Errorf("%s has a program file: not being able to look at it has to be said", name)
		}
	}
}

// reset-password looks in the folder that HOPS itself uses. The guide warns of the \ before the last quote mark: with it, HOPS takes that
// quote mark, and what comes after, into the folder's name.
func TestNSSMCommand_ReadsAsHOPSDoes(t *testing.T) {
	for parameters, want := range map[string][]string{
		`--data C:\hops\data`:                          {"--data", `C:\hops\data`},
		`--data "C:\hops test\data"`:                   {"--data", `C:\hops test\data`},
		`--data "C:\hops test\data\" --host 192.0.2.4`: {"--data", `C:\hops test\data" --host 192.0.2.4`},
		`--data "C:\hops test\data\\"`:                 {"--data", `C:\hops test\data\`},
	} {
		got := nssmCommand("HOPS", `C:\hops\hops.exe`, parameters, `C:\hops`)
		if !slices.Equal(got.Args, want) || got.Name != "HOPS" || got.Exe != `C:\hops\hops.exe` || got.Dir != `C:\hops` {
			t.Errorf("%s: %+v, want %q", parameters, got, want)
		}
	}
}

// A real Windows computer has services whose description can't be read, because the program that it comes from is gone. HOPS doesn't need it,
// and the whole search said that a HOPS could have been missed.
func TestServices_WithoutTheirDescription(t *testing.T) {
	for _, file := range []string{"winjobs_windows.go", "../selfinstall/win_service_windows.go"} {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(text), ".Config()") {
			t.Errorf("%s reads everything that Windows has of a service, its description too", file)
		}
	}
}

// A service whose start line can't be read is said: it may be HOPS's. One that was removed meanwhile isn't there.
func TestJobsOf(t *testing.T) {
	closed := errors.New("Access is denied.")
	jobs, unread := jobsOf([]string{"HOPSServer", "Closed", "Gone", "Going", "GoingButRuns", "HOPS"}, `C:\Windows\system32`, func(string) bool { return true },
		func(name string) (winService, error) {
			switch name {
			case "Closed":
				return winService{}, closed
			case "Gone":
				return winService{}, errServiceGone
			case "Going": // it was deleted, and some window still shows it
				return winService{name: name, line: `C:\hops\hops.exe`, going: true}, nil
			case "GoingButRuns":
				return winService{name: name, line: `C:\hops\hops.exe`, going: true, pid: 8}, nil
			}
			return winService{name: name, line: `"C:\hops\` + name + `.exe" --data x`, pid: 7}, nil
		},
		func(name string) (*nssmSettings, error) {
			if name == "HOPS" {
				return nil, closed
			}
			return nil, nil
		})
	if len(jobs) != 3 || jobs[1].Name != "GoingButRuns" {
		t.Fatalf("got %+v", jobs)
	}
	if jobs = slices.Delete(jobs, 1, 2); jobs[0].Name != "HOPSServer" || jobs[0].Program != `C:\hops\HOPSServer.exe` || jobs[1].Name != "HOPS" || jobs[1].PID != 7 {
		t.Errorf("got %+v", jobs)
	}
	if want := []string{"service Closed: couldn't read its settings (Access is denied.)", "service HOPS: couldn't read its settings (Access is denied.)"}; !slices.Equal(unread, want) {
		t.Errorf("got %q\nwant %q", unread, want)
	}
}
