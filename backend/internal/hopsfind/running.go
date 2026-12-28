package hopsfind

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
)

// Proc is a running program, as a Mac or Windows tells of it.
type Proc struct {
	PID    int
	Parent int      // the process that started it, 0 if it isn't known
	Name   string   // what the system's list calls it: only for the line about one whose Exe isn't known
	Exe    string   // its program file, full path; "" if it couldn't be told
	Args   []string // its command line, without the program
	Dir    string   // the folder it runs in, "" if it isn't known (Windows never tells)
	User   string   // the account it runs as, "" if it isn't known
	Err    error    // why Exe or Args couldn't be read, nil when both are right
}

// Job is something that starts a program with the computer, or for a person who signs in: a Windows service, or a
// launchd job on a Mac.
type Job struct {
	Name    string   // as it is typed: "HOPS", "lan.hops.server"
	File    string   // the file it is written in (a Mac's .plist), "" when it has none
	Kind    Kind     // SystemService, or UserService for a person's own (a Mac's LaunchAgent)
	Program string   // what it starts, as it is set: with NSSM, the program that NSSM starts; "" if it couldn't be told
	Args    []string // its command line, without the program
	Dir     string   // the folder it starts it in: the one it is given, or the system's own when it is given none
	User    string   // the account it runs as, the person for a UserService; "" if it isn't known
	Enabled bool     // turned on: it starts with the computer, or for a UserService when the person signs in
	PID     int      // its process now (with NSSM, NSSM's own), 0 = not running

	TurnedOff bool   // Windows's only: it can't be started before that is changed
	RunBy     string // Windows's only: the program that runs the other one as this service, such as NSSM; "" when there is none
}

// listedJob is a Job, and the HOPS it starts, nil when it starts none.
type listedJob struct {
	Job
	in     *candidate
	joined bool // by its running program
}

// how is what a line calls it.
func (j Job) how() string {
	switch {
	case j.Kind != UserService:
		return Textf("service %s", j.Name)
	case j.User == "":
		return Textf("service %s of an account's own", j.Name)
	}
	return Textf("service %s of the account %s", j.Name, j.User)
}

// fromRunningAndJobs finds every HOPS in the 2 lists that a Mac and Windows give. A list that couldn't be made is a line in
// Blocked, never "none".
func (f *finder) fromRunningAndJobs() {
	if f.Running == nil && f.Jobs == nil {
		f.block("there is no way to look for HOPS on this system")
		return
	}
	jobs := f.listJobs()
	f.listRunning(jobs)
}

// listJobs finds the HOPS that a job starts, whether it is turned on or not.
func (f *finder) listJobs() []*listedJob {
	if f.Jobs == nil {
		f.block("there is no way to look at the services on this system")
		return nil
	}
	before := len(f.res.Blocked)
	list, unread, err := f.Jobs()
	f.res.Blocked = append(f.res.Blocked, unread...)
	if err != nil {
		f.block("couldn't list the services (%s)", ErrReason(err))
	}
	var jobs []*listedJob
	for _, j := range list {
		in := f.jobInstall(j)
		if in != nil {
			f.found = append(f.found, in)
		}
		jobs = append(jobs, &listedJob{Job: j, in: in})
	}
	if len(f.found) == 0 && len(f.res.Blocked) == before {
		f.note("services: looked at %s, none starts HOPS", counted.Text(len(list)))
	}
	return jobs
}

// jobInstall is the HOPS that a job starts, nil when it starts none.
func (f *finder) jobInstall(j Job) *candidate {
	if j.Program == "" {
		f.block("%s: couldn't tell which program it starts", j.how())
		return nil
	}
	program := f.programPath(j.Program)
	hops, err := false, error(nil)
	if program != "" {
		hops, err = f.identify(program)
	}
	if err != nil {
		f.block("%s (%s): cannot look inside (%s)", program, j.how(), ErrReason(err))
		return nil
	}
	if !hops {
		if program == "" || !isThere(program) {
			f.res.Looked = append(f.res.Looked, programGone(j.Name, j.Program))
			if !isHelper(j.Program) && (isHOPSProgram(j.Program) || strings.Contains(strings.ToLower(j.Name), "hops")) {
				f.res.Gone = append(f.res.Gone, j)
			}
		}
		return nil
	}
	if !Serves(j.Args) {
		return nil
	}
	in := &candidate{setIn: "service", Install: Install{Program: program, Args: j.Args, Dir: j.Dir, Host: hostGiven(j.Args), PID: j.PID, Service: j.Name,
		File: j.File, Kind: j.Kind, User: j.User, Enabled: j.Enabled, TurnedOff: j.TurnedOff, RunBy: j.RunBy, How: []string{j.how()}}}
	in.DataDir, in.why = listedDataFolder(j.Args, j.Dir, program)
	return in
}

// listRunning finds the HOPS that run, and joins each to its job when it has one.
func (f *finder) listRunning(jobs []*listedJob) {
	if f.Running == nil {
		f.block("there is no way to look at the running programs on this system")
		return
	}
	before := len(f.res.Blocked)
	list, unread, err := f.Running()
	f.res.Blocked = append(f.res.Blocked, unread...)
	switch {
	case err != nil:
		f.block("couldn't list the running programs (%s)", ErrReason(err))
	case len(list) == 0: // this one runs
		f.block("the list of running programs came back empty, so it can't be right")
	}
	looked, running := 0, 0
	files := map[string]bool{} // whether each program file is HOPS: many programs run from one
	for _, p := range list {
		if p.PID == f.SelfPID {
			continue
		}
		looked++
		hops, known := files[p.Exe]
		if !known || p.Exe == "" {
			hops = f.isHOPSRunning(p)
			files[p.Exe] = hops
		}
		if hops && f.listedHOPS(p, jobs) {
			running++
		}
	}
	if running == 0 && len(f.res.Blocked) == before {
		f.note("running programs: looked at %s, none is HOPS", counted.Text(looked))
	}
}

// isHOPSRunning reports whether a running program's file is HOPS. One that can't be told is a line in Blocked.
func (f *finder) isHOPSRunning(p Proc) bool {
	if p.Exe == "" {
		err := p.Err
		if err == nil {
			err = errors.New("its program file isn't known")
		}
		f.block("%s (process %d): cannot look inside (%s)", p.Name, p.PID, ErrReason(err))
		return false
	}
	hops, err := f.identify(p.Exe)
	switch {
	case err != nil:
		f.block("%s (process %d): cannot look inside (%s)", p.Exe, p.PID, ErrReason(err))
	case !hops && isHOPSProgram(p.Exe) && !isHelper(p.Exe) && !isThere(p.Exe): // deleted or moved while it runs: its name is all there is to ask by
		f.block("%s (process %d): its program file isn't there any more, so it can't be told whether it is HOPS", p.Exe, p.PID)
	}
	return hops
}

// listedHOPS adds a running HOPS, to its job when it has one. false: it isn't one that serves dashboards, or that can't be
// told (Blocked).
func (f *finder) listedHOPS(p Proc, jobs []*listedJob) bool {
	how := Textf("running HOPS, process %d", p.PID)
	if p.Err != nil {
		f.block("%s: couldn't read how it was started (%s)", how, ErrReason(p.Err))
		return false
	}
	if !Serves(p.Args) {
		return false
	}
	j := jobOf(p, jobs)
	dir := p.Dir
	if dir == "" && j != nil && j.in != nil {
		dir = j.Dir
	}
	in := &candidate{Install: Install{Program: p.Exe, Args: p.Args, Dir: dir, Host: hostGiven(p.Args), PID: p.PID, Kind: ByHand, User: p.User, How: []string{how}}}
	in.DataDir, in.why = listedDataFolder(p.Args, dir, p.Exe)
	switch {
	case j == nil:
	case j.in != nil && !j.joined:
		j.in.join(in, how)
		j.joined = true
		return true
	case j.PID == p.PID: // the job starts HOPS from a script of its own
		in.Kind, in.Service, in.File, in.Enabled = j.Kind, j.Name, j.File, j.Enabled
		in.How = []string{j.how(), how}
	default:
		in.StartedBy, in.StartedByEnabled, in.StartedByUserService = j.Name, j.Enabled, j.Kind == UserService
		in.How = []string{how + ", started by the " + j.how()}
	}
	f.found = append(f.found, in)
	return true
}

// jobOf is the job that a running program is the process of, or that started it (NSSM starts HOPS as a program of its own):
// nil when there is none.
func jobOf(p Proc, jobs []*listedJob) *listedJob {
	var from *listedJob
	for _, j := range jobs {
		switch {
		case j.PID == 0:
		case j.PID == p.PID:
			return j
		case j.PID == p.Parent:
			from = j
		}
	}
	return from
}

// listedDataFolder is dataFolderOf for a program that may not tell the folder it was started in (dir ""), as on Windows. Its
// data is then looked for from the program's own folder, where the guide has HOPS started, and only believed when there is a
// hops.db there.
func listedDataFolder(args []string, dir, program string) (folder, why string) {
	real, err := filepath.EvalSymlinks(program)
	if err != nil {
		real = "" // only a HOPS whose --data isn't a full path needs it
	}
	given, _ := readArgs(args)
	data, ok := given["data"]
	if dir != "" || real == "" || ok && data == "" || filepath.IsAbs(data) {
		return dataFolderOf(args, dir, real)
	}
	at := filepath.Join(filepath.Dir(real), cmp.Or(data, "data"))
	has, err := hasDatabase(at)
	switch {
	case err != nil:
		return "", Textf("cannot look inside %s (%s)", at, ErrReason(err))
	case !has:
		return "", Textf("the folder it was started in isn't known, and there is no hops.db in %s", at)
	}
	return at, ""
}

// isHelper reports whether a program has the name of the HOPS helper.
func isHelper(program string) bool {
	return strings.HasPrefix(strings.ToLower(filepath.Base(program)), "hops-helper")
}

// isThere is false only for a file that surely isn't there.
func isThere(file string) bool {
	_, err := os.Stat(file)
	return !errors.Is(err, fs.ErrNotExist)
}
