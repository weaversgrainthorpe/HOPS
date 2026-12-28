//go:build linux

package selfinstall

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
)

// macHopsID is the first number that nobody on the Mac of these tests has.
const macHopsID = 302

// aMac is a Mac on which the real macSys works: only the tools that it asks, the programs that run and the clock are made up. What they
// answer comes from the same things that they change: launchd's jobs from the files in /Library/LaunchDaemons, and the accounts from
// what dscl was told. Every question and every change is a hit of the computer that it is.
type aMac struct {
	*macSys
	c       *computer
	users   map[string]map[string]string
	groups  map[string]map[string]string
	off     map[string]bool                                              // launchd's list of what was turned off (true), or on again
	loaded  map[string]string                                            // the jobs that launchd has, and the file that each was read from
	ending  map[int]time.Time                                            // a program that was told to end, and when it has
	lasts   time.Duration                                                // how long a program takes to end
	keeps   time.Duration                                                // how long the port of a program that has ended is kept from other accounts than its own and root
	kept    map[int]keptPort                                             // the ports that are
	again   map[string]hopsfind.Install                                  // the jobs that launchd starts again, as they ended at once
	nextID  int                                                          // the number of the next program
	jobs    []hopsfind.Job                                               // other jobs, that aren't in a file here
	desk    bool                                                         // sam is signed in at the Mac's screen, where sam's own jobs then run
	others  map[int]string                                               // other programs that listen, by port
	missing map[string]bool                                              // tools that it hasn't got
	says    map[string]said                                              // what a tool answers instead, by how its command begins
	told    func(command string)                                         // before each command
	lists   func() (running []hopsfind.Proc, unread []string, err error) // instead of its list of programs, unless it answers nothing at all
	ran     []string
}

// keptPort is a port with a connection of the program that had it still open.
type keptPort struct {
	user  string
	until time.Time
}

// Root is who the tests say types the command, and not who runs them.
func (m *aMac) Root() bool { return !m.c.notRoot }

func onMac(kind string) bool { return strings.HasPrefix(kind, "mac: ") }

func newMac(t *testing.T) *computer {
	t.Helper()
	c := newComputer(t)
	c.layout.On = Mac
	for _, dir := range []string{"/Library/Application Support", "/Library/LaunchDaemons", "/Library/Logs", "/Users/sam", "/var/root"} {
		must(t, os.MkdirAll(c.path(dir), 0o755))
	}
	m := &aMac{c: c, off: map[string]bool{"com.example.ftp": true}, loaded: map[string]string{}, ending: map[int]time.Time{}, kept: map[int]keptPort{}, again: map[string]hopsfind.Install{}, lasts: 3 * time.Second, nextID: 7000,
		others: map[int]string{}, missing: map[string]bool{}, says: map[string]said{},
		users: map[string]map[string]string{
			"root":   {"UniqueID": "0", "PrimaryGroupID": "0", "UserShell": "/bin/sh", "NFSHomeDirectory": c.path("/var/root") + " " + c.path("/private/var/root")},
			"_www":   {"UniqueID": "70", "PrimaryGroupID": "70", "UserShell": "/usr/bin/false", "NFSHomeDirectory": "/Library/WebServer"},
			"_other": {"UniqueID": "300", "PrimaryGroupID": "300", "UserShell": "/usr/bin/false", "NFSHomeDirectory": "/var/empty"},
			"nobody": {"UniqueID": "-2", "PrimaryGroupID": "-2", "UserShell": "/usr/bin/false", "NFSHomeDirectory": "/var/empty"},
			"sam":    {"UniqueID": "1000", "PrimaryGroupID": "20", "UserShell": "/bin/zsh", "NFSHomeDirectory": c.path("/Users/sam")},
		},
		groups: map[string]map[string]string{"wheel": {"PrimaryGroupID": "0", "GroupMembership": "root"}, "staff": {"PrimaryGroupID": "20", "GroupMembership": "root"},
			"_more": {"PrimaryGroupID": "301"}},
	}
	c.mac = m
	m.macSys = &macSys{layout: c.layout, files: map[string]string{},
		tools: tools{noted: map[string]bool{}, note: func(s string) { t.Errorf("a tool said besides: %s", s) }, run: m.answer, tool: func(name string) (string, error) {
			if m.missing[name] {
				return "", &noToolError{name}
			}
			return map[string]string{"launchctl": "/bin/launchctl", "dscl": "/usr/bin/dscl", "dseditgroup": "/usr/sbin/dseditgroup", "lsof": "/usr/sbin/lsof"}[name], nil
		}},
		look:    func() (hopsfind.Result, error) { return m.running() },
		process: func(pid int) (process, error) { return &macProcess{m, pid}, nil },
		chown: func(in *os.Root, name string, uid, gid int) error {
			if before, _, _ := c.hit("chown"); before != nil {
				return before
			}
			return c.real.chown(in, name, uid, gid)
		},
		health: func(host string, port int) (Health, error) { m.pass(); return c.Health(host, port) },
		now:    func() time.Time { return c.clock },
		sleep:  c.Sleep,
	}
	was := macMounts
	t.Cleanup(func() { macMounts = was })
	macMounts = func() ([]string, error) { return []string{"/"}, nil }
	return c
}

// ---- its tools ----

func (m *aMac) answer(_ time.Duration, program string, args ...string) (out, aside string, err error) {
	name, command := filepath.Base(program), strings.Join(append([]string{filepath.Base(program)}, args...), " ")
	verb := ""
	switch name {
	case "launchctl", "dseditgroup":
		verb = args[slices.IndexFunc(args, func(a string) bool { return a != "-o" })]
	case "dscl":
		verb = args[1]
	}
	fails := func(code int, why string) (string, string, error) {
		return "", why, &toolError{line: program + " " + strings.Join(args, " "), said: why, code: code, cause: fmt.Errorf("exit status %d", code)}
	}
	before, _, after := m.c.hit(strings.TrimSpace(name + " " + verb))
	m.ran = append(m.ran, command)
	if m.told != nil {
		m.told(command)
	}
	if before != nil {
		return fails(5, "Input/output error")
	}
	m.pass()
	for begins, s := range m.says {
		if strings.HasPrefix(command, begins) {
			if s.code != 0 {
				return fails(s.code, s.out)
			}
			return s.out, "", nil
		}
	}
	code := 0
	switch name {
	case "launchctl":
		out, code = m.launchctl(verb, args[1:])
	case "dscl":
		out, code = m.dscl(verb, args[2:])
	case "dseditgroup":
		out, code = m.dseditgroup(verb, args)
	case "lsof":
		out, code = m.lsof(args)
	default:
		m.c.t.Errorf("no answer to %s", command)
	}
	if code != 0 {
		return fails(code, out)
	}
	if after != nil {
		return fails(5, "Input/output error")
	}
	return out, "", nil
}

func (m *aMac) launchctl(verb string, args []string) (string, int) {
	at := args[0]
	job := strings.TrimPrefix(at, "system/")
	if (verb == "bootstrap" || verb == "print-disabled") != (at == "system") {
		m.c.t.Errorf("launchctl %s %q", verb, args)
	}
	const none = "Bad request. Could not find service in domain for system"
	switch verb {
	case "print":
		file, has := m.loaded[job]
		if !has {
			return none, 113
		}
		if p := m.c.runs[job]; p != nil {
			return "system/" + job + " = {\n\tactive count = 1\n\tpath = " + file + "\n\tstate = running\n\truns = 1\n\tpid = " + strconv.Itoa(p.PID) + "\n\tlast exit code = (never exited)\n}\n", 0
		}
		return "system/" + job + " = {\n\tactive count = 0\n\tpath = " + file + "\n\tstate = spawn scheduled\n\truns = 3\n\tlast exit code = 1\n}\n", 0
	case "print-disabled":
		all := "\n\tdisabled services = {\n"
		for _, name := range slices.Sorted(maps.Keys(m.off)) {
			all += "\t\t\"" + name + "\" => " + map[bool]string{true: "disabled", false: "enabled"}[m.off[name]] + "\n"
		}
		return all + "\t}\n", 0
	case "enable", "disable":
		m.off[job] = verb == "disable"
		return "", 0
	case "bootout":
		if _, has := m.loaded[job]; !has {
			return "Boot-out failed: 3: No such process", 3
		}
		if m.c.wontStop[job] {
			return "Boot-out failed: 36: Operation now in progress", 36
		}
		delete(m.loaded, job)
		if p := m.c.runs[job]; p != nil {
			m.ending[p.PID] = m.c.clock.Add(m.lasts)
		}
		return "", 0
	case "bootstrap":
		file := args[1]
		in, err := m.jobIn(file)
		info, noFile := os.Lstat(file)
		if err != nil || noFile != nil || info.Mode().Perm()&0o022 != 0 || m.c.ids[inodeOf(info)][0] != rootID {
			return "Bootstrap failed: 5: Input/output error", 5
		}
		if m.off[in.Service] {
			return "Bootstrap failed: 5: Input/output error", 5 // a real one says no more
		}
		if _, has := m.loaded[in.Service]; has {
			return "Bootstrap failed: 5: Input/output error", 5 // the same
		}
		m.load(in)
		return "", 0
	case "kickstart":
		file, has := m.loaded[job]
		if !has {
			return none, 113
		}
		if in, err := m.jobIn(file); err == nil {
			m.start(in)
		}
		return "", 0
	}
	m.c.t.Errorf("launchctl has no %s here", verb)
	return "", 64
}

// load is launchd reading a job's file. All here say that they start at once.
func (m *aMac) load(in hopsfind.Install) {
	m.loaded[in.Service] = in.File
	m.start(in)
}

func (m *aMac) start(in hopsfind.Install) {
	if filepath.Base(in.Program) != "hops" {
		return
	}
	if m.c.runs[in.Service] != nil {
		return
	}
	if log := m.c.layout.ServiceLog(); in.User == "_hops" {
		info, err := os.Stat(log)
		if err != nil || info.Mode().Perm() != 0o640 || m.c.ids[inodeOf(info)][0] != macHopsID {
			m.c.breach("HOPS can't write its log: %v", err)
		} else if b, err := os.ReadFile(log); err == nil {
			must(m.c.t, os.WriteFile(log, append(b, "HOPS wrote this\n"...), 0o640))
		}
	}
	if k := m.kept[safemode.DefaultPort]; in.User != k.user && in.User != "root" && m.c.clock.Before(k.until) {
		m.again[in.Service] = in
		return
	}
	m.nextID++
	in.PID, in.Enabled = m.nextID, !m.off[in.Service]
	m.c.begin(in.Service, in)
}

var (
	plistWord = regexp.MustCompile(`<key>(\w+)</key>\s*<string>([^<]*)</string>`)
	plistArgs = regexp.MustCompile(`(?s)<key>ProgramArguments</key>\s*<array>(.*?)</array>`)
	plistOne  = regexp.MustCompile(`<string>([^<]*)</string>`)
)

// jobIn is the job that is written in a file.
func (m *aMac) jobIn(file string) (in hopsfind.Install, err error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return in, err
	}
	word := map[string]string{}
	for _, w := range plistWord.FindAllStringSubmatch(string(text), -1) {
		word[w[1]] = w[2]
	}
	args := plistArgs.FindStringSubmatch(string(text))
	if word["Label"] == "" || args == nil {
		return in, fmt.Errorf("%s has no whole job in it: %q", file, text)
	}
	in = hopsfind.Install{Service: word["Label"], File: file, Kind: hopsfind.SystemService, Dir: word["WorkingDirectory"], User: word["UserName"]}
	for _, a := range plistOne.FindAllStringSubmatch(args[1], -1) {
		in.Args = append(in.Args, a[1])
	}
	in.Program, in.Args = in.Args[0], in.Args[1:]
	for i, a := range in.Args[:max(0, len(in.Args)-1)] {
		switch a {
		case "--data":
			in.DataDir = in.Args[i+1]
		case "--host":
			in.Host = in.Args[i+1]
		}
	}
	return in, nil
}

// inFolder is every job that launchd reads when the Mac starts.
func (m *aMac) inFolder() (all []hopsfind.Install) {
	files, err := filepath.Glob(m.c.path("/Library/LaunchDaemons/*.plist"))
	must(m.c.t, err)
	for _, file := range files {
		if in, err := m.jobIn(file); err == nil {
			all = append(all, in)
		} else if m.c.how != "cut" {
			m.c.breach("%v", err)
		}
	}
	return all
}

func (m *aMac) atBoot() (on []hopsfind.Install) {
	for _, in := range m.inFolder() {
		if !m.off[in.Service] && filepath.Base(in.Program) == "hops" && !strings.HasPrefix(in.Program, "/Volumes/") { // a disk that isn't there
			on = append(on, in)
		}
	}
	return on
}

func (m *aMac) reboot() {
	m.c.runs, m.loaded, m.ending, m.jobs = map[string]*proc{}, map[string]string{}, map[int]time.Time{}, nil
	for _, in := range m.inFolder() {
		if !m.off[in.Service] {
			m.load(in)
		}
	}
}

func (m *aMac) dscl(verb string, args []string) (string, int) {
	kind, name, _ := strings.Cut(strings.TrimPrefix(args[0], "/"), "/")
	all := map[string]map[string]map[string]string{"Users": m.users, "Groups": m.groups}[kind]
	const none = "<dscl_cmd> DS Error: -14136 (eDSRecordNotFound)"
	switch has := all[name]; verb {
	case "-read":
		if has == nil {
			return none, 56
		}
		out := ""
		for _, key := range args[1:] {
			if has[key] == "" {
				out += "No such key: " + key + "\n"
			} else {
				out += key + ": " + has[key] + "\n"
			}
		}
		return out, 0
	case "-list":
		out := ""
		for _, name := range slices.Sorted(maps.Keys(all)) {
			if v := all[name][args[1]]; v != "" {
				out += fmt.Sprintf("%-24s %s\n", name, v)
			}
		}
		return out, 0
	case "-create":
		if has == nil {
			has = map[string]string{}
			all[name] = has
		}
		if len(args) == 3 {
			has[args[1]] = args[2]
		}
	case "-delete":
		if has == nil {
			return none, 56
		}
		delete(all, name)
	default:
		m.c.t.Errorf("dscl has no %s here", verb)
	}
	m.c.account = m.whole()
	return "", 0
}

// whole: there is an account _hops that a program can run as.
func (m *aMac) whole() bool {
	u, g := m.users["_hops"], m.groups["_hops"]
	return u != nil && g != nil && u["UniqueID"] != "" && u["PrimaryGroupID"] == g["PrimaryGroupID"]
}

func (m *aMac) dseditgroup(verb string, args []string) (string, int) {
	name := args[len(args)-1]
	switch verb {
	case "create":
		if m.groups[name] != nil {
			return "Group already exists.", 64
		}
		m.groups[name] = map[string]string{"PrimaryGroupID": args[slices.Index(args, "-i")+1]}
	case "delete":
		if m.groups[name] == nil {
			return "Group not found.", 64
		}
		delete(m.groups, name)
	}
	m.c.account = m.whole()
	return "", 0
}

func (m *aMac) lsof(args []string) (string, int) {
	at := slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "-iTCP:") })
	port, err := strconv.Atoi(strings.TrimPrefix(args[at], "-iTCP:"))
	must(m.c.t, err)
	out := ""
	for _, name := range slices.Sorted(maps.Keys(m.c.runs)) {
		if p := m.c.runs[name]; p.port == port {
			out += "p" + strconv.Itoa(p.PID) + "\nchops\nf7\n"
		}
	}
	if other := m.others[port]; other != "" {
		out += "p99\nc" + other + "\nf7\n"
	}
	if out == "" {
		return "", 1
	}
	return out, 0
}

// ---- its programs ----

// pass has the programs end whose time has come.
func (m *aMac) pass() {
	for pid, at := range m.ending {
		if !at.After(m.c.clock) {
			maps.DeleteFunc(m.c.runs, func(_ string, p *proc) bool {
				if p.PID == pid && m.keeps > 0 {
					m.kept[p.port] = keptPort{p.User, at.Add(m.keeps)}
				}
				return p.PID == pid
			})
			delete(m.ending, pid)
		}
	}
	for name, in := range m.again {
		delete(m.again, name)
		if m.loaded[name] != "" {
			m.start(in) // or waits on
		}
	}
}

type macProcess struct {
	m   *aMac
	pid int
}

func (p *macProcess) Release() error { return nil }
func (p *macProcess) Signal(s os.Signal) error {
	if before, _, _ := p.m.c.hit("signal"); before != nil {
		return before
	}
	p.m.pass()
	for _, r := range p.m.c.runs {
		if r.PID != p.pid {
			continue
		}
		if s == syscall.SIGTERM && !p.m.c.wontStop[strconv.Itoa(p.pid)] {
			p.m.ending[p.pid] = p.m.c.clock.Add(p.m.lasts)
		}
		return nil
	}
	return os.ErrProcessDone
}

func (m *aMac) running() (hopsfind.Result, error) {
	if before, _, _ := m.c.hit("look"); before != nil {
		return hopsfind.Result{}, couldntDo("look at the running programs", before)
	}
	return lookOnMac(m.finder(m.c.path("/Users/sam/download/hops")))
}

func (m *aMac) finder(program string) hopsfind.Search {
	return hopsfind.Search{SelfPID: 99, Exe: program,
		IsHOPS: func(program string) (bool, error) {
			if strings.HasPrefix(program, "/sbin/") || strings.HasPrefix(program, "/usr/") { // a Mac's own, which this computer may not have
				return false, nil
			}
			b, err := os.ReadFile(program)
			if errors.Is(err, fs.ErrNotExist) {
				return false, nil
			}
			return strings.HasPrefix(string(b), "HOPS "), err
		},
		Running: func() ([]hopsfind.Proc, []string, error) {
			m.pass()
			if m.lists != nil {
				return m.lists()
			}
			list := []hopsfind.Proc{{PID: 1, Name: "launchd", Exe: "/sbin/launchd", User: "root", Dir: "/"}, {PID: 99, Parent: 1, Name: "hops", Exe: program, Args: []string{"install"}, User: "root", Dir: "/"}}
			for _, name := range slices.Sorted(maps.Keys(m.c.runs)) {
				p := m.c.runs[name]
				parent := 1
				for _, j := range m.jobs {
					if j.Name == p.StartedBy {
						parent = j.PID
						list = append(list, hopsfind.Proc{PID: j.PID, Parent: 1, Name: filepath.Base(j.Program), Exe: j.Program, Args: j.Args, User: j.User, Dir: j.Dir})
					}
				}
				list = append(list, hopsfind.Proc{PID: p.PID, Parent: parent, Name: "hops", Exe: p.Program, Args: p.Args, Dir: p.Dir, User: p.User})
			}
			return list, nil, nil
		},
		Jobs: func() ([]hopsfind.Job, []string, error) {
			all := slices.Clone(m.jobs)
			for _, in := range m.inFolder() {
				j := hopsfind.Job{Name: in.Service, File: in.File, Kind: in.Kind, Program: in.Program, Args: in.Args, Dir: in.Dir, User: in.User, Enabled: !m.off[in.Service]}
				if p := m.c.runs[in.Service]; p != nil {
					j.PID = p.PID
				}
				all = append(all, j)
			}
			return all, nil, nil
		},
	}
}

// search is how `hops install` looks at this Mac.
func (m *aMac) search(program string) hopsfind.Search { return m.finder(program) }

// types does a line that all of is for launchctl, dscl and dseditgroup. false: it is for something else.
func (m *aMac) types(line string) bool {
	if !regexp.MustCompile(`\b(launchctl|dscl|dseditgroup) `).MatchString(line) || regexp.MustCompile(`\bsudo (mv|cp|mkdir|find|rm|chown|chmod|test) `).MatchString(line) {
		return false
	}
	m.shell(line)
	return true
}

// shell does such a line in a real shell, in which sudo and those tools are this Mac's: what it shows, and the code it ends with.
func (m *aMac) shell(line string) (shows string, code int) {
	m.c.t.Helper()
	const its = `sudo() { "$@"; }; id() { echo 1000; }
asks() {
	printf '%s\n' "$#" "$@" >&3
	read -r code <&4; read -r out <&4
	if [ "$code" != 0 ]; then echo "$out" >&2; elif [ -n "$out" ]; then echo "$out"; fi
	return "$code"
}
launchctl() { asks launchctl "$@"; }; dscl() { asks dscl "$@"; }; dseditgroup() { asks dseditgroup "$@"; }
`
	asked, asks, err := os.Pipe()
	must(m.c.t, err)
	told, tells, err := os.Pipe()
	must(m.c.t, err)
	bash := exec.Command("bash", "-c", its+line) // #nosec G204 -- the line under test, which reaches nothing but these tools
	var out strings.Builder
	bash.Stdout, bash.Stderr, bash.ExtraFiles = &out, &out, []*os.File{asks, told}
	must(m.c.t, bash.Start())
	must(m.c.t, errors.Join(asks.Close(), told.Close())) // the shell has its own
	for in := bufio.NewScanner(asked); in.Scan(); {
		n, err := strconv.Atoi(in.Text())
		must(m.c.t, err)
		w := make([]string, n)
		for i := range w {
			in.Scan()
			if w[i] = in.Text(); strings.HasPrefix(w[i], "/Library/") {
				w[i] = m.c.path(w[i])
			}
		}
		says, code := m.does(w)
		_, err = fmt.Fprintf(tells, "%d\n%s\n", code, strings.Join(strings.Fields(says), " "))
		must(m.c.t, err)
	}
	must(m.c.t, errors.Join(asked.Close(), tells.Close()))
	if err := bash.Wait(); err != nil && bash.ProcessState.ExitCode() < 1 {
		m.c.t.Fatal(err)
	}
	m.c.clock = m.c.clock.Add(m.lasts)
	m.pass()
	return out.String(), bash.ProcessState.ExitCode()
}

func (m *aMac) does(w []string) (string, int) {
	for begins, s := range m.says {
		if strings.HasPrefix(strings.Join(w, " "), begins) {
			return s.out, s.code
		}
	}
	switch w[0] {
	case "launchctl":
		if in, label, is := strings.Cut(w[2], "/1000/"); is {
			return m.ofPerson(w[1], in, label)
		}
		return m.launchctl(w[1], w[2:])
	case "dscl":
		return m.dscl(w[2], w[3:])
	}
	return m.dseditgroup(w[2], w[3:])
}

// ---- what is on it ----

// state is everything of the Mac that has to be as it was after a failure.
func (m *aMac) state() map[string]string {
	c, all := m.c, map[string]string{}
	for what, list := range map[string]map[string]map[string]string{"account ": m.users, "group ": m.groups} {
		for name, is := range list {
			all[what+name] = fmt.Sprint(is)
		}
	}
	for _, dir := range []string{"/Library/Application Support", "/Library/LaunchDaemons", "/Users/sam", "/srv"} {
		if !isThere(c.path(dir)) {
			continue
		}
		for name, what := range snapshot(c.t, c.path(dir)) {
			p := filepath.Join(c.path(dir), name)
			info, err := os.Lstat(p)
			must(c.t, err)
			if info.IsDir() || p == c.layout.Unit() { // HOPS's own service file is written again
				kind, rest, _ := strings.Cut(what, " ")
				if what = kind; !info.IsDir() {
					what += rest[strings.LastIndex(rest, " "):]
				}
			}
			all[filepath.Join(dir, name)] = what + " of " + fmt.Sprint(c.ids[inodeOf(info)])
		}
	}
	for _, in := range m.inFolder() {
		_, has := m.loaded[in.Service]
		all["service "+in.Service] = fmt.Sprintf("turned off %v, launchd has it %v", m.off[in.Service], has)
	}
	for name, p := range c.runs {
		all["running "+name] = p.version + " on " + p.DataDir
	}
	return all
}

// plist is a job that somebody wrote.
func (m *aMac) plist(label, program, data, user string) string {
	file := m.c.path("/Library/LaunchDaemons/" + label + ".plist")
	put(m.c.t, filepath.Dir(file), filepath.Base(file), `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>`+label+`</string>
<key>ProgramArguments</key><array><string>`+program+`</string><string>--data</string><string>`+data+`</string></array>
<key>UserName</key><string>`+user+`</string>
<key>WorkingDirectory</key><string>`+filepath.Dir(program)+`</string>
<key>RunAtLoad</key><true/><key>KeepAlive</key><true/>
</dict></plist>
`, 0o644, longAgo)
	m.c.owned(file, rootID)
	return file
}

// up has launchd read a job's file, as when the Mac starts, and is how that HOPS is then found.
func (m *aMac) up(file string) hopsfind.Install {
	in, err := m.jobIn(file)
	must(m.c.t, err)
	m.load(in)
	p := m.c.runs[in.Service]
	if p == nil {
		m.c.t.Fatalf("%s didn't start: %v", file, m.c.breaches)
	}
	return p.Install
}

// withAccount is a Mac on which HOPS was installed: it has its account, and its log.
func (m *aMac) withAccount() {
	n := strconv.Itoa(macHopsID)
	m.users["_hops"] = map[string]string{"IsHidden": "1", "RealName": "HOPS", "Password": "*", "UserShell": "/usr/bin/false", "PrimaryGroupID": n, "UniqueID": n, "NFSHomeDirectory": "/var/empty"}
	m.groups["_hops"] = map[string]string{"PrimaryGroupID": n}
	m.c.account = true
	log := m.c.layout.ServiceLog()
	put(m.c.t, filepath.Dir(log), filepath.Base(log), "HOPS 3.1.0 wrote this before\n", 0o640, longAgo)
	m.c.owned(log, macHopsID)
}

// ours is HOPS in the standard place, as this command puts it there.
func (m *aMac) ours(version string) string {
	m.withAccount()
	m.c.data("/Library/Application Support/HOPS/data", version, macHopsID)
	m.c.program("/Library/Application Support/HOPS/hops", version, rootID)
	text, err := macUnitText(m.c.layout, UnitOptions{Data: m.c.layout.Data()})
	must(m.c.t, err)
	file := m.c.layout.Unit()
	put(m.c.t, filepath.Dir(file), filepath.Base(file), text, 0o644, longAgo)
	m.c.owned(file, rootID)
	return file
}

func (m *aMac) with(from string) With {
	w := m.c.with(from)
	w.Program = m.c.program("/Users/sam/download/hops", "3.2.0", samID)
	return w
}

const samsJob = "com.example.dash"

// samsJob is a job that sam wrote for HOPS, and that is on.
func (m *aMac) sams() hopsfind.Install {
	data := m.c.data("/Users/sam/hops/data", "3.1.0", samID)
	return m.up(m.plist(samsJob, m.c.program("/Users/sam/hops/hops", "3.1.0", samID), data, "sam"))
}

func (m *aMac) byHand() hopsfind.Install {
	in := hopsfind.Install{Program: m.c.program("/Users/sam/hops/hops", "3.1.0", samID), Dir: m.c.path("/Users/sam/hops"),
		DataDir: m.c.data("/Users/sam/hops/data", "3.1.0", samID), PID: 903, Kind: hopsfind.ByHand, User: "sam"}
	m.c.begin("903", in)
	return in
}

// macKinds are the installs on a Mac that are tried with a failure at every point.
func macKinds() []kind {
	return []kind{
		{"mac: fresh", func(c *computer) (Plan, With) { return Plan{Action: FreshInstall}, c.mac.with("") }},
		{"mac: by hand", func(c *computer) (Plan, With) { return upgrading(Move, c.mac.byHand()), c.mac.with("3.1.0") }},
		{"mac: job", func(c *computer) (Plan, With) { return upgrading(Move, c.mac.sams()), c.mac.with("3.1.0") }},
		{"mac: job that is off", func(c *computer) (Plan, With) {
			in := c.mac.sams()
			delete(c.runs, in.Service)
			delete(c.mac.loaded, in.Service)
			c.mac.off[in.Service], in.Enabled, in.PID = true, false, 0
			return upgrading(Move, in), c.mac.with("")
		}},
		{"mac: job, other data in place", func(c *computer) (Plan, With) {
			c.mac.withAccount()
			c.data("/Library/Application Support/HOPS/data", "3.0.0", macHopsID)
			return upgrading(Move, c.mac.sams()), c.mac.with("3.1.0")
		}},
		{"mac: upgrade", func(c *computer) (Plan, With) {
			in := c.mac.up(c.mac.ours("3.1.0"))
			dataFolder(c.t, Previous(c.layout.Data()), "b") // of the upgrade before
			return upgrading(UpgradeInPlace, in), c.mac.with("3.1.0")
		}},
		{"mac: repair", func(c *computer) (Plan, With) {
			in := c.mac.up(c.mac.ours("3.2.0"))
			delete(c.runs, in.Service)
			delete(c.mac.loaded, in.Service)
			in.PID = 0
			return upgrading(Repair, in), c.mac.with("")
		}},
		{"mac: data", func(c *computer) (Plan, With) {
			c.data("/Library/Application Support/HOPS/data", "3.1.0", samID)
			in := hopsfind.Install{DataDir: c.layout.Data(), Kind: hopsfind.ByHand}
			return upgrading(UseDataInPlace, in), c.mac.with("")
		}},
	}
}

// ---- the runs ----

func TestRun_MacForReal(t *testing.T) {
	quick(t)
	for _, k := range macKinds() {
		t.Run(k.name, func(t *testing.T) {
			r := newTrial(t, k)
			r.run(false)
			r.fails("Run")
			if wrong := r.finished(); !r.out.OK || wrong != "" {
				t.Fatalf("%s\n%s\n%q\n%s", wrong, r.out.Text, r.said, strings.Join(r.mac.ran, "\n"))
			}
			if old := r.p.Old; r.p.Action == Move { // the old one is as it was, but off
				now := r.state()
				for name, was := range r.before {
					if strings.HasPrefix(name, strings.TrimPrefix(old.DataDir, r.layout.Root)) && now[name] != was {
						t.Errorf("%s of the old HOPS is %q, was %q", name, now[name], was)
					}
				}
				if old.File != "" && (!isThere(old.File) || !r.mac.off[old.Service] || r.mac.loaded[old.Service] != "") {
					t.Errorf("the old job isn't there any more, or isn't off")
				}
			}
			if u := r.mac.users["_hops"]; u["UniqueID"] != "302" || u["IsHidden"] != "1" || u["UserShell"] != "/usr/bin/false" || u["Password"] != "*" || u["NFSHomeDirectory"] != "/var/empty" {
				t.Errorf("the account is %q", u)
			}
		})
	}
}

// Every question, every change and every owner fails once, before it is done or after it, on every kind of install; or the admin stops it
// there. Either HOPS is installed all the same, or everything is as it was.
func TestRun_MacEveryStageCanFail(t *testing.T) {
	asks := []string{"disk", "chown", "signal", "look", "CopyTree", "Swap", "Settle", "Health", "launchctl print", "launchctl print-disabled", "dscl -read", "dscl -list", "lsof"}
	everyStageCanFail(t, macKinds(), func(t *testing.T, points []string) {
		for _, name := range []string{"disk", "chown", "launchctl print", "launchctl print-disabled", "launchctl enable", "launchctl bootstrap", "dscl -read", "lsof", "Health"} {
			if !slices.Contains(points, name) || len(points) < leastChanges {
				t.Fatalf("no %s, or only %d: %q", name, len(points), points)
			}
		}
	}, func(name, how string) bool {
		return how == "half" || how == "after" && slices.Contains(asks, name) || how == "cancel" && (name == "disk" || name == "chown" || name == "signal")
	})
}

func TestRun_MacCutThenAgain(t *testing.T) { cutThenAgain(t, macKinds()) }

func TestRun_MacUndoFails(t *testing.T) {
	undoFails(t, "mac: fresh", "mac: by hand", "mac: job", "mac: job, other data in place", "mac: upgrade", "mac: repair", "mac: data")
}
