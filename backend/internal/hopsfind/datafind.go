// Package hopsfind finds HOPS on this computer: the folders that hold its data, and how it is started. It only looks:
// it never runs, stops or changes anything it finds.
package hopsfind

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Search is where HOPS is looked for: DataFolders finds its data (for `hops
// reset-password` when it isn't given --data), Installs each HOPS itself. Every
// root is a field so tests can point it at a fake tree; Default fills it in for
// the platform it runs on.
type Search struct {
	Exe       string                                     // this program ("" when unknown)
	ProcDir   string                                     // Linux /proc; "" skips it
	SelfPID   int                                        // this process, never a candidate
	PS        func() ([]byte, error)                     // macOS `ps -axo pid=,command=`; nil skips it
	Process   func(pid int) (MacProcess, bool)           // macOS: all it tells of one program; false when it won't
	UnitDirs  []string                                   // systemd unit folders, highest priority first
	Systemctl func(args ...string) ([]byte, error)       // nil when there is no systemctl
	Services  func() ([]ServiceCommand, []string, error) // Windows services and problems; nil skips it
	WellKnown []string                                   // the folders the installers use
	IsHOPS    func(program string) (bool, error)         // whether a program file is HOPS; nil is the real IsHOPS

	// On a Mac and Windows, Installs looks at these 2 lists. Each gives what it could read, a line (made with Textf) for
	// each thing it couldn't, so a HOPS there would be missed, and an error when the list isn't whole: an empty list with
	// neither says that there is nothing. nil is a system that has no such list.
	Running func() ([]Proc, []string, error) // every running program, this one too; not the parts of the system without a file
	Jobs    func() ([]Job, []string, error)  // everything that starts a program by itself, turned on or not

	// StandardService and StandardDir are the service and the program folder that `hops install` gives HOPS on Windows. With them
	// DataFolders can tell which of several folders is the installed HOPS's. "" is a system where it knows them, or needs no such
	// thing. Installs doesn't use them.
	StandardService, StandardDir string

	programDirs []string // where systemd looks for a program given with no folder; nil is systemd's own list
}

// ServiceCommand is how a running program or a service starts HOPS: the
// program, its arguments, and the folder a relative --data is taken from.
type ServiceCommand struct {
	Name string // the service's name, for messages
	Exe  string
	Args []string
	Dir  string
}

// DataFolder is a folder holding a hops.db, and every way it was found.
type DataFolder struct {
	Dir   string
	Found []string
}

// DataResult is what a search found: the folders with a hops.db, a
// line for every place it looked, and how many folders it could not look
// inside (so a miss there is not taken for "no data").
type DataResult struct {
	Found   []DataFolder
	Looked  []string
	Blocked int
	// BlockedDirs names each folder it could not look inside, with how it
	// was found.
	BlockedDirs []string
	// Installed is the one of several folders that the installed HOPS uses,
	// "" when none is known to be. It is only looked for when there are
	// several.
	Installed string
}

// DataFolders returns every folder with a hops.db, in search order and each once,
// and a line for every place it looked.
func (s Search) DataFolders() DataResult {
	var res DataResult
	index := map[string]int{}
	checked := map[string]bool{}
	note := func(format string, a ...any) { res.Looked = append(res.Looked, Textf(format, a...)) }
	consider := func(dir, how string) {
		abs, err := filepath.Abs(dir)
		if err != nil {
			note("%s (%s): cannot make it a full path (%v)", dir, how, err)
			return
		}
		key := abs
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			key = real
		}
		if i, ok := index[key]; ok {
			res.Found[i].Found = append(res.Found[i].Found, how)
			return
		}
		if checked[key] {
			return
		}
		checked[key] = true
		st, err := os.Stat(filepath.Join(key, "hops.db"))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			note("%s (%s): no hops.db", abs, how)
		case err != nil:
			res.Blocked++
			res.BlockedDirs = append(res.BlockedDirs, Textf("%s (%s)", abs, how))
			note("%s (%s): cannot look inside (%s)", abs, how, ErrReason(err))
		case !st.Mode().IsRegular():
			note("%s (%s): hops.db is not a regular file", abs, how)
		default:
			index[key] = len(res.Found)
			res.Found = append(res.Found, DataFolder{Dir: key, Found: []string{how}})
		}
	}
	command := func(c ServiceCommand, how string) {
		if d := c.dataDir(); d != "" {
			consider(d, how)
		} else {
			note("%s: couldn't tell its data folder", how)
		}
	}

	if s.Exe != "" {
		if d, err := DataDirBeside(s.Exe); err == nil {
			consider(d, "the default, next to this program")
		} else {
			note("next to this program: cannot find where it is (%v)", err)
		}
	}

	if s.ProcDir != "" {
		cmds, err := runningFromProc(s.ProcDir, s.SelfPID)
		if err != nil {
			note("couldn't list running programs (%s)", ErrReason(err))
		} else if len(cmds) == 0 {
			note("running programs: no other HOPS is running (or none this user may see)")
		}
		for _, c := range cmds {
			command(c.ServiceCommand, Textf("running HOPS, process %d", c.pid))
		}
	}
	if s.PS != nil {
		out, err := s.PS()
		cmds := runningFromPS(out, s.SelfPID, s.Process)
		if err != nil {
			note("couldn't list running programs (%v)", err)
		} else if len(cmds) == 0 {
			note("running programs: no other HOPS is running")
		}
		for _, c := range cmds {
			command(c.ServiceCommand, Textf("running HOPS, process %d", c.pid))
		}
	}

	if len(s.UnitDirs) > 0 || s.Systemctl != nil {
		units, problems := s.systemdUnits()
		res.Looked = append(res.Looked, problems...)
		if len(units) == 0 {
			note("HOPS services (hops*.service): none")
		}
		for _, u := range units {
			if len(u.cmds) == 0 {
				note("service %s: does not start a HOPS program", u.name)
			}
			for _, c := range u.cmds {
				command(c, "service "+u.name)
			}
		}
	}
	if s.Services != nil {
		cmds, problems, err := s.Services()
		res.Looked = append(res.Looked, problems...)
		if err != nil {
			note("Windows services: couldn't list them (%v)", err)
		} else if len(cmds) == 0 {
			note("Windows services: none runs HOPS")
		}
		for _, c := range cmds {
			command(c, "Windows service "+c.Name)
		}
	}

	for _, d := range s.WellKnown {
		consider(d, "usual install location")
	}
	if len(res.Found) > 1 {
		dir, unread := s.installedData()
		res.Looked, res.Blocked = append(res.Looked, unread...), res.Blocked+len(unread)
		for _, c := range res.Found {
			if dir != "" && sameFolder(c.Dir, dir) {
				res.Installed = c.Dir
			}
		}
	}
	return res
}

// ErrReason is the short reason in an error ("permission denied").
func ErrReason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// listUnitFiles is the systemctl word that lists every service.
const listUnitFiles = "list-unit-files"

// systemdUnit is a hops*.service and the HOPS commands it starts.
type systemdUnit struct {
	name string
	cmds []ServiceCommand
}

// unitNames lists the services whose names match pattern, by name in the unit folders and from systemctl, with what
// systemctl says of each ("enabled", "alias", ...; none without it). unread has a line for each folder that couldn't
// be read; notListed is why systemctl couldn't list them.
func (s Search) unitNames(pattern string) (names []string, states map[string]string, unread []string, notListed error) {
	states = map[string]string{}
	seen := map[string]bool{}
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, d := range s.UnitDirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				unread = append(unread, Textf("%s: couldn't read the folder (%s)", d, ErrReason(err)))
			}
			continue
		}
		for _, e := range entries {
			if ok, _ := filepath.Match(pattern, e.Name()); ok {
				add(e.Name())
			}
		}
	}
	if s.Systemctl != nil {
		var out []byte
		out, notListed = s.Systemctl(listUnitFiles, "--no-legend", "--plain", pattern)
		for line := range strings.Lines(string(out)) {
			if f := strings.Fields(line); len(f) > 0 && strings.HasSuffix(f[0], ".service") {
				add(f[0])
				if len(f) > 1 {
					states[f[0]] = f[1]
				}
			}
		}
	}
	sort.Strings(names)
	return names, states, unread, notListed
}

// systemdUnits finds the hops*.service units and reads each one's effective
// ExecStart: from `systemctl cat` (the unit with its drop-ins, quoting kept)
// when there is a systemctl, else from the unit file and its .d/*.conf drop-ins.
func (s Search) systemdUnits() ([]systemdUnit, []string) {
	names, _, problems, notListed := s.unitNames("hops*.service")
	if notListed != nil {
		problems = append(problems, Textf("systemctl: couldn't list units (%v); reading the unit files instead", notListed))
	}

	var units []systemdUnit
	for _, n := range names {
		if s.Systemctl != nil {
			if out, err := s.Systemctl("cat", "--", n); err == nil {
				units = append(units, systemdUnit{name: n, cmds: unitCommands(out)})
				continue
			} else {
				problems = append(problems, Textf("service %s: systemctl cat failed (%v); reading its files instead", n, err))
			}
		}
		b, errs := s.unitFiles(n)
		problems = append(problems, errs...)
		if b == nil {
			continue
		}
		units = append(units, systemdUnit{name: n, cmds: unitCommands(b)})
	}
	return units, problems
}

// unitFiles is a unit's file (from the first unit folder that has it) and
// then its drop-ins (<name>.d/*.conf from every folder, a name in an earlier
// folder hiding the same name in a later one, in name order), joined as
// systemd reads them. One of a template (hops@home.service) with no file of its
// own has the template's, and the drop-ins of both, its own hiding the
// template's. It is nil when no folder has the unit.
func (s Search) unitFiles(name string) ([]byte, []string) {
	var problems []string
	var main []byte
	var places, dropinDirs []string
	for _, n := range []string{name, templateOf(name)} {
		if n == "" {
			continue
		}
		for _, d := range s.UnitDirs {
			places = append(places, filepath.Join(d, n))
			dropinDirs = append(dropinDirs, filepath.Join(d, n+".d"))
		}
	}
	for _, place := range places {
		b, err := readUnitFile(place)
		if err == nil {
			main = b
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			problems = append(problems, Textf("%s: couldn't read it (%s)", place, ErrReason(err)))
		}
	}
	if main == nil {
		return nil, problems
	}
	dropins := map[string]string{}
	for _, dd := range dropinDirs {
		entries, err := os.ReadDir(dd)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				problems = append(problems, Textf("%s: couldn't read the folder (%s)", dd, ErrReason(err)))
			}
			continue
		}
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".conf") {
				if _, ok := dropins[e.Name()]; !ok {
					dropins[e.Name()] = filepath.Join(dd, e.Name())
				}
			}
		}
	}
	keys := make([]string, 0, len(dropins))
	for k := range dropins {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	all := append([]byte{}, main...)
	for _, k := range keys {
		b, err := readUnitFile(dropins[k])
		if err != nil {
			problems = append(problems, Textf("%s: couldn't read it (%s)", dropins[k], ErrReason(err)))
			continue
		}
		all = append(append(all, '\n'), b...)
	}
	return all, problems
}

// templateOf is the service file that hops@home.service is one of (hops@.service), or "" when name isn't one of any.
func templateOf(name string) string {
	before, one, found := strings.Cut(name, "@")
	if !found || strings.HasPrefix(one, ".") {
		return ""
	}
	return before + "@.service"
}

// mostOfUnitFile is the most that is read of a service file: one can be linked from anyone's folder, and be made to fill
// the memory.
const mostOfUnitFile = 1 << 20

// readUnitFile reads a service file or drop-in. One linked to a device (/dev/null: "systemctl mask") is empty, as
// systemd takes it.
func readUnitFile(path string) ([]byte, error) {
	f, err := openAtOnce(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	switch {
	case err != nil:
		return nil, err
	case st.Mode()&fs.ModeDevice != 0:
		return []byte{}, nil
	case !st.Mode().IsRegular() && !st.IsDir(): // reading a folder says that it is one
		return nil, errors.New("not a regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, mostOfUnitFile+1))
	if err == nil && len(b) > mostOfUnitFile {
		return nil, errors.New("it's too big to be a service file")
	}
	return b, err
}

// openAtOnce opens a file to read it, without waiting when it is a pipe that nothing writes to: what it is can only be
// asked of the open file, as it could be swapped in between.
func openAtOnce(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|dontWait, 0) // #nosec G304 -- a program or service file found on this computer, only read
}

// runningHOPS is a running HOPS program and how it was started.
type runningHOPS struct {
	pid int
	ServiceCommand
}

// runningFromProc reads a Linux /proc tree for running HOPS programs:
// processes whose program name starts with "hops", other than this one and
// other reset-password runs. Entries it cannot read are skipped; the error
// is for /proc itself.
func runningFromProc(procDir string, selfPID int) ([]runningHOPS, error) {
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return nil, err
	}
	var out []runningHOPS
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == selfPID {
			continue
		}
		dir := filepath.Join(procDir, e.Name())
		raw, err := os.ReadFile(filepath.Join(dir, "cmdline")) // #nosec G304 -- a /proc entry
		if err != nil || len(raw) == 0 {
			continue
		}
		argv := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		exe, _ := os.Readlink(filepath.Join(dir, "exe"))
		exe = strings.TrimSuffix(exe, " (deleted)")
		if !isHOPSProgram(argv[0]) && (exe == "" || !isHOPSProgram(exe)) {
			continue
		}
		if isResetRun(argv[1:]) {
			continue
		}
		if exe == "" && filepath.IsAbs(argv[0]) {
			exe = argv[0]
		}
		cwd, _ := os.Readlink(filepath.Join(dir, "cwd"))
		out = append(out, runningHOPS{pid: pid, ServiceCommand: ServiceCommand{Exe: exe, Args: argv[1:], Dir: cwd}})
	}
	return out, nil
}

// MacProcess is what macOS tells of a running program: its file, its arguments (the first is the name it was started
// by), and the folder it runs in ("" when it won't say).
type MacProcess struct {
	Exe  string
	Argv []string
	Dir  string
}

// runningFromPS reads `ps -axo pid=,command=` output (macOS) for running HOPS programs, and asks process about each
// line that has "hops" in it, as ps joins the arguments with spaces and doesn't say which folder a program runs in.
// For a program process can't read (another account's, without sudo), ps's words are all there is: a path with a
// space in it is cut at the space, and a relative --data can't be resolved.
func runningFromPS(out []byte, selfPID int, process func(pid int) (MacProcess, bool)) []runningHOPS {
	var res []runningHOPS
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) < 2 || !strings.Contains(strings.ToLower(line), "hops") {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil || pid == selfPID {
			continue
		}
		p, ok := MacProcess{}, false
		if process != nil {
			p, ok = process(pid)
		}
		if !ok || len(p.Argv) == 0 {
			p = MacProcess{Argv: f[1:]}
			if filepath.IsAbs(f[1]) {
				p.Exe = f[1]
			}
		}
		if (!isHOPSProgram(p.Argv[0]) && (p.Exe == "" || !isHOPSProgram(p.Exe))) || isResetRun(p.Argv[1:]) {
			continue
		}
		res = append(res, runningHOPS{pid: pid, ServiceCommand: ServiceCommand{Exe: p.Exe, Args: p.Argv[1:], Dir: p.Dir}})
	}
	return res
}

// parseProcArgs2 reads macOS's answer to kern.procargs2: the number of arguments (4 bytes), the program's file, some
// zero bytes, then each argument ended by one (the environment after them isn't read). ok is false for an answer that
// stops before the last argument.
func parseProcArgs2(b []byte) (exe string, argv []string, ok bool) {
	if len(b) < 4 {
		return "", nil, false
	}
	n := binary.LittleEndian.Uint32(b)
	file, rest, whole := bytes.Cut(b[4:], []byte{0})
	if !whole || n == 0 || int64(n) > int64(len(rest)) {
		return "", nil, false
	}
	rest = bytes.TrimLeft(rest, "\x00")
	for range n {
		a, after, whole := bytes.Cut(rest, []byte{0})
		if !whole {
			return "", nil, false
		}
		argv, rest = append(argv, string(a)), after
	}
	return string(file), argv, true
}

// ResetPasswordCommand is the word after the program's name that makes it reset the password instead of starting.
const ResetPasswordCommand = "reset-password"

// UnpackBackupCommand is the word that makes it unpack a backup instead of starting.
const UnpackBackupCommand = "unpack-backup"

// LicencesCommand is the word that makes it print the licences of what HOPS is built from instead of starting.
const LicencesCommand = "licences"

// isResetRun reports whether a HOPS command line is a reset-password run
// rather than a server.
func isResetRun(args []string) bool {
	for _, a := range args {
		if a == ResetPasswordCommand {
			return true
		}
	}
	return false
}

// isHOPSProgram reports whether a program path names HOPS (hops,
// hops-linux-arm64, hops-windows-amd64.exe, ...), and not the HOPS helper.
func isHOPSProgram(p string) bool {
	return strings.HasPrefix(strings.ToLower(filepath.Base(p)), "hops") && !isHelper(p)
}

// readArgs reads HOPS's arguments as HOPS does: the options given, each by its name without dashes (the last one counts;
// "" for one with no value), and what is left from the first word that isn't one.
func readArgs(args []string) (given map[string]string, rest []string) {
	given = map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return given, args[i+1:]
		}
		if len(a) < 2 || a[0] != '-' {
			return given, args[i:]
		}
		name, value, joined := strings.Cut(strings.TrimPrefix(a[1:], "-"), "=")
		if !joined && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			i++
			value = args[i]
		}
		given[name] = value
	}
	return given, nil
}

// dataDir is the data folder this command uses: its --data made absolute
// against dir, or else the default next to the program. It is "" when that
// cannot be known, and for a reset-password run (not a server).
func (c ServiceCommand) dataDir() string {
	if isResetRun(c.Args) {
		return ""
	}
	given, _ := readArgs(c.Args)
	if data, ok := given["data"]; ok {
		if data == "" {
			return ""
		}
		if filepath.IsAbs(data) {
			return filepath.Clean(data)
		}
		if c.Dir == "" || !filepath.IsAbs(c.Dir) {
			return ""
		}
		return filepath.Join(c.Dir, data)
	}
	if c.Exe == "" || !filepath.IsAbs(c.Exe) {
		return ""
	}
	d, err := DataDirBeside(c.Exe)
	if err != nil {
		return ""
	}
	return d
}

// unitSettings is what a systemd unit (its file, then its drop-ins) says of how it starts, as written: its ExecStart
// lines, its WorkingDirectory, its User ("" when it gives none), and whether systemd makes up an account for it.
type unitSettings struct {
	starts      []string
	dir, user   string
	dynamicUser bool
}

// readUnit reads a unit's lines as systemd does: an empty ExecStart= drops the ones before it, a \ at the end of a line
// carries it on, and a comment in between is skipped.
func readUnit(unit []byte) unitSettings {
	var u unitSettings
	var cont strings.Builder
	for line := range strings.Lines(string(unit) + "\n\n") { // the empty line ends a last one that ends in a \
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasSuffix(line, "\\") {
			cont.WriteString(strings.TrimSuffix(line, "\\") + " ")
			continue
		}
		line = cont.String() + line
		cont.Reset()
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "ExecStart":
			if v == "" {
				u.starts = nil
			} else {
				u.starts = append(u.starts, v)
			}
		case "WorkingDirectory":
			u.dir = strings.TrimPrefix(v, "-")
		case "User":
			u.user = v
		case "DynamicUser":
			u.dynamicUser = slices.Contains([]string{"1", "yes", "y", "true", "t", "on"}, strings.ToLower(v))
		}
	}
	return u
}

// startWords is an ExecStart line's program and arguments, without the marks systemd allows before the program. asIs is
// the ":" mark: $ is an ordinary character in this line.
func startWords(line string) (argv []string, asIs bool) {
	argv = splitCommandLine(line)
	if len(argv) == 0 {
		return nil, false
	}
	program := strings.TrimLeft(argv[0], "-@:+!|")
	marks := strings.TrimSuffix(argv[0], program)
	argv[0] = program
	if strings.Contains(marks, "@") && len(argv) > 1 { // the next word is only the name it runs under
		argv = append(argv[:1], argv[2:]...)
	}
	return argv, strings.Contains(marks, ":")
}

// unitCommands reads the ExecStart lines of a systemd unit (its file, then
// its drop-ins) that start HOPS, with the unit's WorkingDirectory (systemd's
// default is /).
func unitCommands(unit []byte) []ServiceCommand {
	u := readUnit(unit)
	wd := "/"
	if filepath.IsAbs(u.dir) {
		wd = u.dir
	}
	var out []ServiceCommand
	for _, line := range u.starts {
		argv, _ := startWords(line)
		if len(argv) == 0 || !isHOPSProgram(argv[0]) {
			continue
		}
		out = append(out, ServiceCommand{Exe: argv[0], Args: argv[1:], Dir: wd})
	}
	return out
}

// splitCommandLine splits a line of systemd's into words: '...' and "..." quote,
// and a backslash starts one of its escapes (\x20, \s); before any other
// character it is dropped. commandWords is for a line of Windows.
func splitCommandLine(s string) []string {
	var words []string
	var cur []byte
	inWord := false
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			ch, n := unescaped(s[i:])
			cur, inWord = append(cur, ch...), true
			i += n - 1
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur = append(cur, c)
			}
		case c == '"' || c == '\'':
			quote, inWord = c, true
		case c == ' ' || c == '\t':
			if inWord {
				words, cur, inWord = append(words, string(cur)), nil, false
			}
		default:
			cur, inWord = append(cur, c), true
		}
	}
	if inWord {
		words = append(words, string(cur))
	}
	return words
}

// unescaped is what the escape at the start of s stands for, and how many bytes of s it takes.
func unescaped(s string) (string, int) {
	switch s[1] {
	case 's':
		return " ", 2
	case '"', '\'':
		return s[1:2], 2
	}
	ch, multibyte, rest, err := strconv.UnquoteChar(s, 0)
	if err != nil {
		return s[1:2], 2
	}
	if multibyte {
		return string(ch), len(s) - len(rest)
	}
	return string([]byte{byte(ch)}), len(s) - len(rest)
}
