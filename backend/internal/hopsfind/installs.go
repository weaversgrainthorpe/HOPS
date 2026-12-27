package hopsfind

import (
	"errors"
	"io/fs"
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
	UserService   Kind = "user service" // systemctl --user: an account's own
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
	Kind    Kind
	User    string // the account it runs as, "" if it can't be known
	Enabled bool   // starts with the computer; known only for a SystemService
	How     []string
}

// Result is every HOPS found. Blocked has a line for each place that couldn't be looked at, so a HOPS there would be
// missed: with one, no Installs is never "no HOPS here". Looked says what was looked at, and what couldn't be told.
type Result struct {
	Installs []Install
	Blocked  []string
	Looked   []string
}

// FromFolder is how an Install was found when its data folder is the one given to Installs.
const FromFolder = "the folder given with --from"

// Installs finds every HOPS on this computer by what its program file is, never by a name: every service whose
// program is HOPS, every running one, and the HOPS that keeps its data in from (the --from folder, "" if none). It has
// to run as root: another account isn't let see most programs, and each is a line in Blocked. Only Linux's /proc and
// systemd are looked at.
func (s Search) Installs(from string) Result {
	f := finder{Search: s}
	if s.ProcDir == "" && len(s.UnitDirs) == 0 && s.Systemctl == nil {
		f.block("there is no way to look for HOPS on this system")
	}
	f.services()
	f.programs()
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
	states map[string]string // what systemctl says of each service
	found  []*candidate
}

// candidate is an Install that may still be joined by its running program.
type candidate struct {
	Install
	why      string // why its data folder couldn't be told
	template bool   // a service file for more than one service (hops@.service)
	used     bool   // a template with a running service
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
	f.states = states
	f.res.Blocked = append(f.res.Blocked, unread...)
	if notListed != "" {
		f.res.Looked = append(f.res.Looked, notListed)
	}
	looked := 0
	for _, name := range names {
		if states[name] == "alias" || f.isAlias(name) {
			continue // another name for a service that is in the list itself
		}
		looked++
		for _, in := range f.unitInstalls(name) {
			in.Enabled = f.enabled(name)
			f.found = append(f.found, in)
		}
	}
	if len(f.found) == 0 {
		f.note("services: looked at %s, none starts HOPS", counted.Text(looked))
	}
	f.note("services of an account's own (systemctl --user): seen only while they run")
}

// isAlias reports whether a service's file is only a link to another service's in the unit folders.
func (s Search) isAlias(name string) bool {
	for _, d := range s.UnitDirs {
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
			slices.ContainsFunc(s.UnitDirs, func(u string) bool { return sameFolder(u, filepath.Dir(to)) })
	}
	return false
}

// enabled reports whether a service starts with the computer: from systemctl, else by the link that makes it so.
func (f *finder) enabled(name string) bool {
	if state, ok := f.states[name]; ok {
		return strings.HasPrefix(state, "enabled")
	}
	for _, d := range f.UnitDirs {
		entries, _ := os.ReadDir(d) // one that can't be read is in Blocked already
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".wants") && !strings.HasSuffix(e.Name(), ".requires") {
				continue
			}
			link := filepath.Join(d, e.Name(), name)
			if _, err := os.Lstat(link); err == nil {
				return true
			} else if !errors.Is(err, fs.ErrNotExist) {
				f.block("service %s: couldn't tell whether it starts with the computer (%s)", name, ErrReason(err))
			}
		}
	}
	return false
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
			problems = append(problems, Textf("service %s: systemctl cat failed (%v)", name, err))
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
			f.note("service %s: systemctl cat failed (%v); reading its files instead", name, err)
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
	} else if account == "" {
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
			looked = append(looked, Textf("service %s: its program isn't there (%s)", name, written))
			continue
		}
		hops, err := f.identify(program)
		if err != nil {
			blocked = append(blocked, Textf("%s (service %s): cannot look inside (%s)", program, name, ErrReason(err)))
			continue
		}
		if !hops {
			if _, err := os.Stat(program); errors.Is(err, fs.ErrNotExist) {
				looked = append(looked, Textf("service %s: its program isn't there (%s)", name, program))
			}
			continue
		}
		in := &candidate{template: strings.Contains(name, "@."), Install: Install{Program: program, Dir: dir, Service: name,
			Kind: SystemService, User: account, How: []string{Textf("service %s", name)}}}
		allKnown := true
		for _, a := range argv[1:] {
			word, known := filledIn(a, !asIs)
			in.Args, allKnown = append(in.Args, word), allKnown && known
		}
		if !serves(in.Args) {
			continue
		}
		in.Host = hostGiven(in.Args)
		if allKnown {
			real, err := filepath.EvalSymlinks(program)
			if err != nil {
				real = "" // only a HOPS with no --data needs it
			}
			in.DataDir, in.why = dataFolderOf(in.Args, dir, real)
		} else {
			in.why = "its service file leaves part of the command to systemd (% or $)"
		}
		found = append(found, in)
	}
	return found, blocked, looked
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
		if exe == "" || !serves(argv[1:]) {
			continue
		}
		running++
		f.runningHOPS(pid, exe, argv[1:])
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

// runningHOPS adds a running HOPS, to its service when it has one.
func (f *finder) runningHOPS(pid int, exe string, args []string) {
	dir := filepath.Join(f.ProcDir, strconv.Itoa(pid))
	how := Textf("running HOPS, process %d", pid)
	in := &candidate{Install: Install{Program: exe, Args: args, PID: pid, Host: hostGiven(args), Kind: ByHand, User: accountOf(dir)}}
	if cwd, err := os.Readlink(filepath.Join(dir, "cwd")); err == nil && !strings.HasSuffix(cwd, " (deleted)") {
		in.Dir = cwd
	}

	own, err := os.Readlink(filepath.Join(f.ProcDir, "self", "ns", "pid"))
	its, itsErr := os.Readlink(filepath.Join(dir, "ns", "pid"))
	if err = errors.Join(err, itsErr); err != nil {
		f.block("process %d: couldn't tell whether it runs in a container (%s)", pid, ErrReason(err))
	}
	if err != nil || own != its {
		in.Kind, in.How = InContainer, []string{how + ", in a container"}
		f.found = append(f.found, in)
		return
	}
	in.DataDir, in.why = dataFolderOf(args, in.Dir, exe)

	service, ofAccount, err := serviceOf(dir)
	if err != nil {
		f.block("process %d: couldn't tell whether it runs as a service (%s)", pid, ErrReason(err))
	}
	switch {
	case service == "":
		in.How = []string{how}
	case ofAccount:
		in.Kind, in.Service = UserService, service
		in.How = []string{how + Textf(", a service of the account's own (%s)", service)}
	default:
		if unit := f.serviceFound(service); unit != nil {
			unit.join(in, how)
			return
		}
		if f.isMainProgram(service, pid) { // the service starts HOPS from a script of its own
			in.Kind, in.Service, in.Enabled = SystemService, service, f.enabled(service)
			in.How = []string{Textf("service %s", service), how}
		} else {
			in.How = []string{how + Textf(", started by the service %s", service)}
		}
	}
	f.found = append(f.found, in)
}

// serviceFound is the HOPS found by its service file for a running service, that no running program has joined yet:
// nil when there is none. A template's (hops@.service) is a new one for each of its running services.
func (f *finder) serviceFound(service string) *candidate {
	template := ""
	if at := strings.Index(service, "@"); at >= 0 {
		template = service[:at+1] + ".service"
	}
	for _, in := range f.found {
		if in.Kind != SystemService || in.PID != 0 {
			continue
		}
		if in.Service == service {
			return in
		}
		if in.template && in.Service == template {
			in.used = true
			one := &candidate{Install: in.Install, why: in.why}
			one.Service, one.Enabled, one.How = service, f.enabled(service), []string{Textf("service %s", service)}
			f.found = append(f.found, one)
			return one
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
		c.why = Textf("it is running on %s, but its service file now says %s", running.DataDir, file.DataDir)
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
		f.block("process %d: couldn't tell whether the service %s runs it (%v)", pid, service, err)
		return false
	}
	return strings.TrimSpace(string(out)) == strconv.Itoa(pid)
}

// serviceOf is the systemd service a program runs in, from its /proc folder's cgroup: "" when it runs in none.
// ofAccount: a service of the account's own (systemctl --user).
func serviceOf(dir string) (service string, ofAccount bool, err error) {
	b, err := os.ReadFile(filepath.Join(dir, "cgroup")) // #nosec G304 -- a /proc entry
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil // a Linux without them has no systemd services
	}
	if err != nil {
		return "", false, err
	}
	for line := range strings.Lines(string(b)) {
		// "0::/system.slice/hops.service", or on an older Linux "1:name=systemd:/system.slice/hops.service".
		f := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(f) != 3 || (f[1] != "" && f[1] != "name=systemd") {
			continue
		}
		service, ofAccount = "", false
		for _, name := range strings.Split(f[2], "/") {
			switch {
			case strings.HasPrefix(name, "user@") && strings.HasSuffix(name, ".service"):
				service, ofAccount = "", true
			case strings.HasSuffix(name, ".service"):
				service = name
			}
		}
		if service != "" {
			return service, ofAccount, nil
		}
	}
	return "", false, nil
}

// accountOf is the account a program runs as, from its /proc folder: its name, or its number when it has none.
func accountOf(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "status")) // #nosec G304 -- a /proc entry
	if err != nil {
		return "" // "can't be known"
	}
	for line := range strings.Lines(string(b)) {
		if f := strings.Fields(line); len(f) > 2 && f[0] == "Uid:" { // its own, then the one it acts as
			if u, err := user.LookupId(f[2]); err == nil {
				return u.Username
			}
			return f[2]
		}
	}
	return ""
}

// ---- data folders ----

// folder adds the HOPS whose data is in from: one already found, or one of which only its data is known.
func (f *finder) folder(from string) {
	dir, err := filepath.Abs(from)
	if err != nil {
		f.block("%s (%s): cannot make it a full path (%v)", from, FromFolder, err)
		return
	}
	has, err := hasDatabase(dir)
	if err != nil {
		f.block("%s (%s): cannot look inside (%s)", dir, FromFolder, ErrReason(err))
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
var commands = []string{ResetPasswordCommand, "unpack-backup"}

// serves reports whether HOPS started with args serves dashboards. (HOPS 2 ignores a word it doesn't know.)
func serves(args []string) bool {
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
