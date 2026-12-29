package hopsfind

import (
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/weaversgrainthorpe/HOPS/internal/counted"
)

// Kind is how a HOPS is started.
type Kind string

// The ways a HOPS is started.
const (
	SystemService Kind = "system service"
	UserService   Kind = "user service" // systemctl --user, or a Mac's LaunchAgent: an account's own
	ByHand        Kind = "by hand"      // in a window, or by something that isn't a service of its own (cron)
	InContainer   Kind = "in a container"
)

// Install is a HOPS on this computer and how it is started. For one that is running, everything here is what its
// running program says; its service file only fills in what that doesn't tell.
type Install struct {
	Program string   // full path, "" if it can't be known
	Args    []string // without the program; for a service that isn't running, words only systemd can fill in (%h) as written
	Dir     string   // working folder, "" if it can't be known
	DataDir string   // "" = couldn't tell (Looked says why); always "" in a container, whose folders are its own
	Host    string   // --host given, "" if none
	PID     int      // 0 = not running
	Service string   // "hops.service", "" if none
	File    string   // the file a Mac's service is written in; "" on other systems, which know it by its name
	Kind    Kind
	User    string // the account it runs as, "" if it can't be known
	Enabled bool   // starts with the computer; for a UserService, known only on a Mac: starts when the person signs in

	TurnedOff bool   // Windows's only: its service can't be started before that is changed
	RunBy     string // Windows's only: the program that runs HOPS as its service, such as NSSM; "" when there is none

	// StartedBy is the service that a ByHand one was started from, without being its main program: a service whose
	// script starts HOPS, cron, or a terminal window's. It may start HOPS again. "" is none.
	StartedBy            string
	StartedByEnabled     bool // it starts with the computer; not known for an account's own
	StartedByUserService bool // it is an account's own service (systemctl --user), not one of the computer's

	How []string
}

// Result is every HOPS found. Blocked has a line for each place that couldn't be looked at, so a HOPS there would be
// missed: with one, no Installs is never "no HOPS here". Looked says what was looked at, and what couldn't be told.
type Result struct {
	Installs []Install
	Blocked  []string
	Looked   []string
	Gone     []Job // on a Mac and Windows, each one that may be a HOPS by its name, but its program isn't there to look at
	// FromError is why the folder given to Installs couldn't be looked at, which is a line in Blocked too. nil = it was, or none was given.
	FromError error
}

// FromFolder is how an Install was found when its data folder is the one given to Installs.
const FromFolder = "the folder given with --from"

// Installs finds every HOPS on this computer by what its program file is, never by a name: every service whose
// program is HOPS, every running one, and the HOPS that keeps its data in from (the --from folder, "" if none). It has
// to run as root: another account isn't let see most programs, and each is a line in Blocked. Linux's /proc and systemd
// are looked at, or else the lists that a Mac and Windows give (running.go).
func (s Search) Installs(from string) Result {
	f := finder{Search: s}
	if s.ProcDir == "" && len(s.UnitDirs) == 0 && s.Systemctl == nil {
		f.fromRunningAndJobs()
	} else {
		f.services()
		f.programs()
	}
	if from != "" {
		f.folder(from)
	}
	for _, in := range f.found {
		if in.template && in.used {
			continue
		}
		if in.DataDir == "" && in.Kind != InContainer {
			line := in.How[0] + ": couldn't tell its data folder"
			if in.why != "" {
				line += ": " + in.why
			}
			f.res.Looked = append(f.res.Looked, line)
		}
		f.res.Installs = append(f.res.Installs, in.Install)
	}
	return f.res
}

// finder is one search under way.
type finder struct {
	Search
	res    Result
	names  map[string]bool   // every service file
	states map[string]string // what systemctl says of each service
	wanted map[string]bool   // see wantedServices
	found  []*candidate
}

// candidate is an Install that may still be joined by its running program.
type candidate struct {
	Install
	why      string // why its data folder couldn't be told
	template bool   // a service file for more than one service (hops@.service)
	used     bool   // a template, with a service of it in the list itself
	setIn    string // what says how its service starts it, "" for its service file
}

func (f *finder) block(format string, a ...any) {
	f.res.Blocked = append(f.res.Blocked, Textf(format, a...))
}

func (f *finder) note(format string, a ...any) {
	f.res.Looked = append(f.res.Looked, Textf(format, a...))
}

// identify is whether a program file is HOPS.
func (s Search) identify(program string) (bool, error) {
	if s.IsHOPS != nil {
		return s.IsHOPS(program)
	}
	return IsHOPS(program)
}

// ---- services ----

// services finds the system services whose program is HOPS.
func (f *finder) services() {
	if len(f.UnitDirs) == 0 && f.Systemctl == nil {
		return
	}
	names, states, unread, notListed := f.unitNames("*.service")
	f.names, f.states = map[string]bool{}, states
	for _, name := range names {
		f.names[name] = true
	}
	f.res.Blocked = append(f.res.Blocked, unread...)
	if notListed != nil {
		f.block("systemd didn't give its list of services, so one kept in an unusual place could be missed (%v)", notListed)
	}
	looked := 0
	for _, name := range names {
		if f.isAlias(name) {
			continue // another name for a service that is in the list itself
		}
		looked++
		f.service(name)
	}
	for _, name := range slices.Sorted(maps.Keys(f.wantedServices())) {
		if !f.names[name] && f.names[templateOf(name)] {
			f.service(name)
		}
	}
	if len(f.found) == 0 {
		f.note("services: looked at %s, none starts HOPS", counted.Text(looked))
	}
	f.note("services of an account's own (systemctl --user): seen only while they run")
}

// service adds each HOPS a service starts. One of a template (hops@home.service) stands in the template's place.
func (f *finder) service(name string) {
	added := f.unitInstalls(name)
	for _, in := range added {
		in.Enabled = f.enabled(name)
	}
	if template := templateOf(name); template != "" && len(added) > 0 {
		for _, in := range f.found {
			in.used = in.used || in.Service == template
		}
	}
	f.found = append(f.found, added...)
}

// isAlias reports whether a service is only another name for one in the list: its file is a link to another service's in
// the unit folders. (systemctl also says "alias" of a link to a file kept elsewhere, which is in no list, so it is only
// asked about a service that is in none of the folders.)
func (f *finder) isAlias(name string) bool {
	for _, d := range f.UnitDirs {
		to, err := os.Readlink(filepath.Join(d, name))
		if err != nil {
			if _, err := os.Lstat(filepath.Join(d, name)); err == nil {
				return false // the file itself
			}
			continue
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(d, to)
		}
		return filepath.Base(to) != name && strings.HasSuffix(to, ".service") &&
			slices.ContainsFunc(f.UnitDirs, func(u string) bool { return sameFolder(u, filepath.Dir(to)) })
	}
	return f.states[name] == "alias"
}

// enabled reports whether a service starts with the computer: systemctl says so, or a link makes it so (which is all
// there is to go by for one whose state is "alias", "static" or "indirect").
func (f *finder) enabled(name string) bool {
	return strings.HasPrefix(f.states[name], "enabled") || f.wantedServices()[name]
}

// wantedServices are the services that something else starts, by the links in the unit folders' .wants and .requires.
func (f *finder) wantedServices() map[string]bool {
	if f.wanted != nil {
		return f.wanted
	}
	f.wanted = map[string]bool{}
	for _, d := range f.UnitDirs {
		entries, _ := os.ReadDir(d) // one that can't be read is in Blocked already
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".wants") && !strings.HasSuffix(e.Name(), ".requires") {
				continue
			}
			links, err := os.ReadDir(filepath.Join(d, e.Name()))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				f.block("%s: couldn't read the folder, so what starts with the computer isn't all known (%s)", filepath.Join(d, e.Name()), ErrReason(err))
			}
			for _, l := range links {
				if strings.HasSuffix(l.Name(), ".service") {
					f.wanted[l.Name()] = true
				}
			}
		}
	}
	return f.wanted
}

// unitInstalls is each HOPS a service starts. Its files are read here first, as asking systemctl about every service
// would take a small computer minutes; systemctl is asked about one that starts HOPS, as it knows of every drop-in,
// and about one whose files can't be read here.
func (f *finder) unitInstalls(name string) []*candidate {
	cat := func() ([]byte, error) { return f.Systemctl("cat", "--", name) }
	text, problems := f.unitFiles(name)
	asked := false
	if (text == nil || len(problems) > 0) && f.Systemctl != nil {
		asked = true
		if out, err := cat(); err == nil {
			text, problems = out, nil
		} else {
			problems = append(problems, Textf("service %s: couldn't read how it starts (%v)", name, err))
		}
	}
	f.res.Blocked = append(f.res.Blocked, problems...)
	if text == nil {
		if len(problems) == 0 {
			f.note("service %s: its file isn't there", name)
		}
		return nil
	}
	found, blocked, looked := f.hopsStarts(name, text)
	if len(found) > 0 && f.Systemctl != nil && !asked {
		if out, err := cat(); err == nil {
			found, blocked, looked = f.hopsStarts(name, out)
		} else {
			f.note("service %s: systemd didn't show how it starts, so its file was read instead (%v)", name, err)
		}
	}
	f.res.Blocked = append(f.res.Blocked, blocked...)
	f.res.Looked = append(f.res.Looked, looked...)
	return found
}

// hopsStarts is each HOPS that a service's file and drop-ins start, with a line for each program that couldn't be
// looked at (blocked) or isn't there (looked).
func (f *finder) hopsStarts(name string, unit []byte) (found []*candidate, blocked, looked []string) {
	u := readUnit(unit)
	dir, dirKnown := "/", true // systemd's own when the file gives none
	if u.dir != "" {
		if dir, dirKnown = filledIn(u.dir, false); !dirKnown || !filepath.IsAbs(dir) {
			dir = ""
		}
	}
	account, accountKnown := filledIn(u.user, false)
	if !accountKnown {
		account = ""
	} else if account == "" && !u.dynamicUser { // that account is made up at each start
		account = "root"
	}
	for _, line := range u.starts {
		argv, asIs := startWords(line)
		if len(argv) == 0 {
			continue
		}
		written, ok := filledIn(argv[0], false)
		if !ok {
			blocked = append(blocked, Textf("service %s: couldn't tell which program it starts (%s)", name, written))
			continue
		}
		program := f.programPath(written)
		if program == "" {
			looked = append(looked, programGone(name, written))
			continue
		}
		hops, err := f.identify(program)
		if err != nil {
			blocked = append(blocked, Textf("%s (service %s): cannot look inside (%s)", program, name, ErrReason(err)))
			continue
		}
		if !hops {
			if _, err := os.Stat(program); errors.Is(err, fs.ErrNotExist) {
				looked = append(looked, programGone(name, program))
			}
			continue
		}
		in := &candidate{template: strings.Contains(name, "@."), Install: Install{Program: program, Dir: dir, Service: name,
			Kind: SystemService, User: account, How: []string{Textf("service %s", name)}}}
		unknown := ""
		for _, a := range argv[1:] {
			word, known := filledIn(a, !asIs)
			if !known {
				unknown = word
			}
			in.Args = append(in.Args, word)
		}
		if !Serves(in.Args) {
			continue
		}
		in.Host = hostGiven(in.Args)
		if unknown == "" {
			real, err := filepath.EvalSymlinks(program)
			if err != nil {
				real = "" // only a HOPS with no --data needs it
			}
			in.DataDir, in.why = dataFolderOf(in.Args, dir, real)
		} else {
			in.why = Textf("part of its start command is only filled in when it starts (%s)", unknown)
		}
		found = append(found, in)
	}
	return found, blocked, looked
}

// helperUnit is the service of the HOPS helper, as its installer calls it (helper/internal/install).
const helperUnit = "hops-helper.service"

// programGone is the line for a service whose program isn't there. The HOPS helper's says so, as that isn't a HOPS that may
// be on a disk that isn't connected.
func programGone(service, program string) string {
	if service == helperUnit {
		return Textf("service %s: the program of the HOPS helper isn't there (%s)", service, program)
	}
	return Textf("service %s: its program isn't there (%s)", service, program)
}

// programPath is the full path of a service's program: one given with no folder is looked for where systemd looks.
// "" is one that isn't there.
func (s Search) programPath(program string) string {
	if filepath.IsAbs(program) {
		return program
	}
	dirs := s.programDirs
	if dirs == nil {
		dirs = []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin"}
	}
	for _, d := range dirs {
		if st, err := os.Stat(filepath.Join(d, program)); err == nil && st.Mode().IsRegular() {
			return filepath.Join(d, program)
		}
	}
	return ""
}

// filledIn is a word of a service file as systemd passes it on: %% is a %, and with variables $$ is a $. ok is false,
// and the word as written, when it holds something only systemd can fill in (%h, $NAME, ${NAME}).
func filledIn(word string, variables bool) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(word); i++ {
		c := word[i]
		next := byte(0)
		if i+1 < len(word) {
			next = word[i+1]
		}
		switch {
		case c == '%' && next == '%', variables && c == '$' && next == '$':
			i++
		case c == '%', variables && c == '$' && (next == '{' || next == '_' || next >= 'a' && next <= 'z' || next >= 'A' && next <= 'Z'):
			return word, false
		}
		b.WriteByte(c)
	}
	return b.String(), true
}

// The standard place on Linux: the HOPS that install.sh puts there runs as this service, from this folder.
const (
	installedService = "hops.service"
	installedFolder  = "/opt/hops"
)

// installedData is the data folder of the HOPS in the standard place, when its service starts with the computer: "" when
// there is none, or its data folder couldn't be told. unread has a line for its program when that can't be read.
func (s Search) installedData() (folder string, unread []string) {
	if s.StandardService != "" {
		return s.installedJobData()
	}
	f := finder{Search: s}
	names, states, _, _ := s.unitNames(installedService) // what couldn't be listed or read is in DataFolders' own lines
	f.states = states
	if len(names) == 0 || !f.enabled(installedService) {
		return "", nil
	}
	for _, in := range f.unitInstalls(installedService) {
		if filepath.Dir(in.Program) == installedFolder || filepath.Dir(realPath(in.Program)) == installedFolder {
			folder = in.DataDir
		}
	}
	for _, line := range f.res.Blocked {
		if strings.HasPrefix(line, installedFolder+"/") {
			unread = append(unread, line)
		}
	}
	return folder, unread
}

// installedJobData is installedData on Windows, by its list of services.
func (s Search) installedJobData() (folder string, unread []string) {
	f := finder{Search: s}
	jobs, problems, err := s.Jobs()
	if err != nil {
		return "", []string{Textf("Windows services: cannot look inside their list (%s)", ErrReason(err))}
	}
	for _, line := range problems { // those of other services don't matter here
		if strings.HasPrefix(line, Textf("service %s:", s.StandardService)) {
			unread = append(unread, line)
		}
	}
	for _, j := range jobs {
		if j.Name != s.StandardService || !j.Enabled {
			continue
		}
		if in := f.jobInstall(j); in != nil && sameFolder(filepath.Dir(in.Program), s.StandardDir) {
			folder = in.DataDir
		}
	}
	return folder, append(unread, f.res.Blocked...)
}

// ---- running programs ----

// programs finds every running HOPS, and joins each to its service when it has one.
func (f *finder) programs() {
	if f.ProcDir == "" {
		return
	}
	entries, err := os.ReadDir(f.ProcDir)
	if err != nil {
		f.block("couldn't list running programs (%s)", ErrReason(err))
		return
	}
	looked, running := 0, 0
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == f.SelfPID {
			continue
		}
		argv, exe, ok := f.program(pid)
		if !ok {
			continue
		}
		looked++
		if exe == "" || !Serves(argv[1:]) {
			continue
		}
		if f.runningHOPS(pid, exe, argv[1:]) {
			running++
		}
	}
	if running == 0 {
		f.note("running programs: looked at %s, none is HOPS", counted.Text(looked))
	}
}

// program reads one running program: how it was started, and its file's path when it is HOPS ("" when it isn't). ok is
// false when there is nothing to look at: it has ended, it is part of Linux itself, or it couldn't be read (Blocked).
func (f *finder) program(pid int) (argv []string, exe string, ok bool) {
	dir := filepath.Join(f.ProcDir, strconv.Itoa(pid))
	raw, err := os.ReadFile(filepath.Join(dir, "cmdline")) // #nosec G304 -- a /proc entry
	if err != nil {
		if !ended(err) {
			f.block("process %d: cannot look inside (%s)", pid, ErrReason(err))
		}
		return nil, "", false
	}
	if len(raw) == 0 {
		return nil, "", false // part of Linux itself, or one that is ending
	}
	argv = strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
	// Read through /proc, a program that was replaced or deleted while it runs is still there to look at.
	link := filepath.Join(dir, "exe")
	exe, err = os.Readlink(link)
	hops := false
	if err == nil {
		hops, err = f.identify(link)
	}
	if err != nil {
		if !ended(err) {
			f.block("%s (process %d): cannot look inside (%s)", argv[0], pid, ErrReason(err))
		}
		return nil, "", false
	}
	if !hops {
		return argv, "", true
	}
	return argv, strings.TrimSuffix(exe, " (deleted)"), true
}

// ended reports whether err only says that the program ended while it was being looked at.
func ended(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH)
}

// runningHOPS adds a running HOPS, to its service when it has one. false: it ended while it was being looked at.
func (f *finder) runningHOPS(pid int, exe string, args []string) bool {
	dir := filepath.Join(f.ProcDir, strconv.Itoa(pid))
	how := Textf("running HOPS, process %d", pid)
	status := statusOf(dir)
	in := &candidate{Install: Install{Program: exe, Args: args, PID: pid, Host: hostGiven(args), Kind: ByHand, User: status.account}}
	if cwd, err := os.Readlink(filepath.Join(dir, "cwd")); err == nil && !strings.HasSuffix(cwd, " (deleted)") {
		in.Dir = cwd
	}
	own, ownErr := os.Readlink(filepath.Join(f.ProcDir, "self", "ns", "pid"))
	its, itsErr := os.Readlink(filepath.Join(dir, "ns", "pid"))
	group, groupErr := cgroupOf(dir)
	parent, parentErr := cgroup{}, error(nil)
	if group.account != "" {
		parent, parentErr = cgroupOf(filepath.Join(f.ProcDir, status.parent))
	}
	ownGroup, ownGroupErr := cgroupOf(filepath.Join(f.ProcDir, "self"))
	if _, err := os.Readlink(filepath.Join(dir, "exe")); err != nil && ended(err) {
		return false // and what couldn't be read of it says nothing
	}

	if err := errors.Join(ownErr, itsErr); err != nil {
		f.block("%s: couldn't tell whether it runs in a container (%s)", how, ErrReason(err))
	}
	// Most containers have process numbers of their own. One that shares the computer's is told by its cgroup's name,
	// unless this program is in that container too.
	if ownErr != nil || itsErr != nil || own != its || group.container != "" && group.container != ownGroup.container {
		in.Kind, in.How = InContainer, []string{how + ", in a container"}
		f.found = append(f.found, in)
		return true
	}
	in.DataDir, in.why = dataFolderOf(args, in.Dir, exe)
	if err := errors.Join(groupErr, parentErr, ownGroupErr); err != nil {
		f.block("%s: couldn't tell whether it runs as a service (%s)", how, ErrReason(err))
	}

	switch {
	case group.service == "":
		in.How = []string{how}
	case group.account != "" && parent.manager && parent.account == group.account && status.leader:
		// Started by the account's own systemd. Its being in a service of the account's isn't enough: so is all that is
		// typed in a terminal window, and what is left running when that is closed (it isn't a leader).
		in.Kind, in.Service = UserService, group.service
		in.How = []string{how + Textf(", a service of the account's own (%s)", group.service)}
	case group.account != "":
		in.StartedBy, in.StartedByUserService = group.service, true
		in.How = []string{how + Textf(", started by the account's own service %s", group.service)}
	default:
		if unit := f.serviceFound(group.service); unit != nil {
			unit.join(in, how)
			return true
		}
		if f.isMainProgram(group.service, pid) { // the service starts HOPS from a script of its own
			in.Kind, in.Service, in.Enabled = SystemService, group.service, f.enabled(group.service)
			in.How = []string{Textf("service %s", group.service), how}
		} else {
			in.StartedBy, in.StartedByEnabled = group.service, f.enabled(group.service)
			in.How = []string{how + Textf(", started by the service %s", group.service)}
		}
	}
	f.found = append(f.found, in)
	return true
}

// serviceFound is the HOPS found by its service file for a running service, that no running program has joined yet:
// nil when there is none. One of a template (hops@home.service) that doesn't start with the computer is only found now.
func (f *finder) serviceFound(service string) *candidate {
	isIt := func(in *candidate) bool { return in.Kind == SystemService && in.Service == service }
	if !slices.ContainsFunc(f.found, isIt) && f.names[templateOf(service)] {
		f.service(service)
	}
	for _, in := range f.found {
		if isIt(in) && in.PID == 0 {
			return in
		}
	}
	return nil
}

// join adds a service's running program to it. What the program was started with is what counts, but when the service
// file has been changed since, its data folder can't be told: this start uses one and the next would use another.
func (c *candidate) join(running *candidate, how string) {
	file := c.Install
	c.Program, c.Args, c.PID, c.How = running.Program, running.Args, running.PID, append(c.How, how)
	if running.Dir != "" {
		c.Dir = running.Dir
	}
	if running.User != "" {
		c.User = running.User
	}
	if running.Host != "" {
		c.Host = running.Host
	}
	switch {
	case running.DataDir == "":
		if c.DataDir == "" {
			c.why = running.why
		}
	case file.DataDir != "" && !sameFolder(file.DataDir, running.DataDir):
		c.DataDir = ""
		c.why = Textf("it is running on %s, but its %s now says %s", running.DataDir, cmp.Or(c.setIn, "service file"), file.DataDir)
	default:
		c.DataDir, c.why = running.DataDir, ""
	}
}

// isMainProgram asks systemd whether a program is the one a service is, rather than one that was started from it (by
// cron, say).
func (f *finder) isMainProgram(service string, pid int) bool {
	if f.Systemctl == nil {
		return false
	}
	out, err := f.Systemctl("show", "-p", "MainPID", "--value", "--", service)
	if err != nil {
		f.block("running HOPS, process %d: couldn't tell whether the service %s runs it (%v)", pid, service, err)
		return false
	}
	return strings.TrimSpace(string(out)) == strconv.Itoa(pid)
}

// cgroup is what the cgroup a program runs in tells of it.
type cgroup struct {
	service   string // the systemd service, "" for none
	account   string // "user@1000.service" when it is under that account's own systemd (systemctl --user)
	manager   bool   // it is that systemd itself
	container string // the Docker or Podman container, "" for none
}

// cgroupOf reads a program's cgroup from its /proc folder.
func cgroupOf(dir string) (cgroup, error) {
	b, err := os.ReadFile(filepath.Join(dir, "cgroup")) // #nosec G304 -- a /proc entry
	if errors.Is(err, fs.ErrNotExist) {
		return cgroup{}, nil // a Linux without them has no systemd services
	}
	if err != nil {
		return cgroup{}, err
	}
	var all cgroup
	for line := range strings.Lines(string(b)) {
		// "0::/system.slice/hops.service", or on an older Linux "1:name=systemd:/system.slice/hops.service".
		f := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(f) != 3 {
			continue
		}
		var g cgroup
		before := ""
		for _, name := range strings.Split(f[2], "/") {
			switch {
			case strings.HasPrefix(name, "user@") && strings.HasSuffix(name, ".service"):
				g.service, g.account = "", name
			case strings.HasSuffix(name, ".service"):
				g.service = name
			case name == "init.scope" && before == g.account:
				g.manager = g.account != ""
			case before == "docker" && name != "", strings.HasPrefix(name, "docker-") && strings.HasSuffix(name, ".scope"), strings.HasPrefix(name, "libpod-"):
				all.container = name
			}
			before = name
		}
		if (f[1] == "" || f[1] == "name=systemd") && all.service == "" && all.account == "" {
			all.service, all.account, all.manager = g.service, g.account, g.manager
		}
	}
	return all, nil
}

// status is what a program's /proc folder says of it.
type status struct {
	account string // that it runs as: its name, or its number when it has none; "" when it can't be known
	parent  string // the process that started it
	leader  bool   // it leads a session of its own, as every service's main program does
}

func statusOf(dir string) status {
	b, err := os.ReadFile(filepath.Join(dir, "status")) // #nosec G304 -- a /proc entry
	if err != nil {
		return status{}
	}
	var s status
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "PPid:":
			s.parent = f[1]
		case "NSsid:":
			s.leader = f[1] == filepath.Base(dir)
		case "Uid:": // its own, then the one it acts as
			if len(f) > 2 {
				s.account = f[2]
				if u, err := user.LookupId(f[2]); err == nil {
					s.account = u.Username
				}
			}
		}
	}
	return s
}

// ---- data folders ----

// folder adds the HOPS whose data is in from: one already found, or one of which only its data is known.
func (f *finder) folder(from string) {
	dir, err := filepath.Abs(from)
	if err != nil {
		f.block("%s (%s): couldn't work out its full path (%v)", from, FromFolder, err)
		f.res.FromError = err
		return
	}
	has, err := hasDatabase(dir)
	if err != nil {
		f.block("%s (%s): cannot look inside (%s)", dir, FromFolder, ErrReason(err))
		f.res.FromError = err
		return
	}
	if !has {
		f.note("%s (%s): no hops.db", dir, FromFolder)
		return
	}
	known := false
	for _, in := range f.found {
		if in.DataDir != "" && sameFolder(in.DataDir, dir) {
			in.How, known = append(in.How, FromFolder), true
		}
	}
	if !known {
		f.found = append(f.found, &candidate{Install: Install{DataDir: dir, Kind: ByHand, How: []string{FromFolder}}})
	}
}

// commands are HOPS's own words that do one thing and end, rather than serve dashboards. A new one is added here too, or
// its running program is taken for another HOPS.
var commands = []string{ResetPasswordCommand, UnpackBackupCommand, LicencesCommand, "install"}

// Serves reports whether HOPS started with args serves dashboards. (HOPS 2 ignores a word it doesn't know.)
func Serves(args []string) bool {
	given, rest := readArgs(args)
	for _, only := range []string{"version", "help", "h"} {
		if _, ok := given[only]; ok {
			return false
		}
	}
	return len(rest) == 0 || !slices.Contains(commands, rest[0])
}

func hostGiven(args []string) string {
	given, _ := readArgs(args)
	return given["host"]
}

// dataFolderOf is the data folder of a HOPS started in dir with args, whose program file is really at program ("" for
// either when it isn't known): its --data, or else where it keeps its data without one. That is "data" beside the
// program for HOPS 3, and ../data from dir for HOPS 2, so it is HOPS 2's place only when there is a hops.db there and
// none beside the program. "" is "couldn't tell", with why when there is more to say.
func dataFolderOf(args []string, dir, program string) (folder, why string) {
	given, _ := readArgs(args)
	if data, ok := given["data"]; ok {
		switch {
		case data == "":
			return "", ""
		case filepath.IsAbs(data):
			return filepath.Clean(data), ""
		case dir == "":
			return "", ""
		}
		return filepath.Join(realPath(dir), data), ""
	}
	if program == "" {
		return "", ""
	}
	beside := filepath.Join(filepath.Dir(program), "data")
	places := []string{beside}
	if dir != "" {
		places = append(places, filepath.Join(realPath(dir), "..", "data"))
	}
	for _, d := range places {
		has, err := hasDatabase(d)
		if err != nil {
			return "", Textf("cannot look inside %s (%s)", d, ErrReason(err))
		}
		if has {
			return d, ""
		}
	}
	if dir == "" {
		return "", "" // it may be HOPS 2's place
	}
	return beside, ""
}

// hasDatabase reports whether there is a hops.db in dir; a folder that can't be looked inside is an error.
func hasDatabase(dir string) (bool, error) {
	st, err := os.Stat(filepath.Join(dir, "hops.db"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return st.Mode().IsRegular(), nil
}

// realPath is path with every link in it followed, or path itself when it isn't there.
func realPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}

func sameFolder(a, b string) bool { return realPath(a) == realPath(b) }
