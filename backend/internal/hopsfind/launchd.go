package hopsfind

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// jobs is Search.Jobs on a Mac: every launchd job but macOS's own. Those of the computer are in /Library/LaunchDaemons;
// those that run for a person who signs in are in the person's own Library, or in /Library/LaunchAgents for everyone.
func (m mac) jobs() ([]Job, []string, error) {
	l := &launchd{mac: m}
	computer := &domain{of: "the computer's services", db: "system", in: []string{"system/"}}
	for _, j := range l.folder(filepath.Join(m.library, "LaunchDaemons"), SystemService) {
		if j.User == "" {
			j.User = "root"
		}
		j.Enabled, j.PID = l.state(j, computer)
		l.list = append(l.list, j.Job)
	}

	people, err := m.people()
	if err != nil {
		l.block("couldn't list the accounts on this Mac, so a service of a person's own could be missed (%v)", err)
	}
	for _, p := range people {
		for _, j := range l.folder(filepath.Join(p.home, "Library", "LaunchAgents"), UserService) {
			j.User = p.name
			j.Enabled, j.PID = l.state(j, p.domain)
			l.list = append(l.list, j.Job)
		}
	}
	for _, j := range l.folder(filepath.Join(m.library, "LaunchAgents"), UserService) {
		j.User = "" // everyone's, until it runs for one of them
		j.Enabled = len(people) == 0 && !j.disabled
		for _, p := range people {
			enabled, pid := l.state(j, p.domain)
			j.Enabled = j.Enabled || enabled
			if pid != 0 {
				j.User, j.PID = p.name, pid
				break
			}
		}
		l.list = append(l.list, j.Job)
	}
	return l.list, l.unread, nil
}

// launchd is one look at the jobs, under way.
type launchd struct {
	mac
	list   []Job
	unread []string
}

func (l *launchd) block(format string, a ...any) {
	l.unread = append(l.unread, Textf(format, a...))
}

// plistJob is a job as its file has it. disabled is what the file says of being turned off: launchd's own list, which
// "launchctl enable" and "disable" write in, counts for more.
type plistJob struct {
	Job
	disabled bool
}

// folder is each job in a folder that starts a program.
func (l *launchd) folder(dir string, kind Kind) []plistJob {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) { // most people have none
			l.block("%s: couldn't read the folder (%s)", dir, ErrReason(macReason(err)))
		}
		return nil
	}
	var jobs []plistJob
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".plist") {
			continue
		}
		file := filepath.Join(dir, e.Name())
		j, err := l.plist(file)
		if err != nil {
			l.block("%s: couldn't read it (%v)", file, err)
			continue
		}
		if j.Program != "" {
			j.File, j.Kind = file, kind
			jobs = append(jobs, j)
		}
	}
	return jobs
}

// plist reads a job's file through plutil, as it may be in a form that only macOS reads. One without a Label is no job, and gives an empty one.
func (l *launchd) plist(file string) (plistJob, error) {
	out, err := l.run("/usr/bin/plutil", "-convert", "xml1", "-o", "-", file)
	if err != nil {
		return plistJob{}, toldWhy(bytes.TrimPrefix(out, []byte(file+": ")), err)
	}
	keys, err := readPlist(out)
	if err != nil {
		return plistJob{}, errors.New("it isn't written as a launchd job is")
	}
	word := func(key string) string { s, _ := keys[key].(string); return s }
	j := plistJob{Job: Job{Name: word("Label"), Program: word("Program"), Dir: word("WorkingDirectory"), User: word("UserName")}}
	j.disabled, _ = keys["Disabled"].(bool)
	if j.Name == "" { // launchd starts nothing from it. Google's updater leaves such files on many Macs
		return plistJob{}, nil
	}
	if j.Dir == "" {
		j.Dir = "/" // launchd's own
	}
	if argv, _ := keys["ProgramArguments"].([]any); len(argv) > 0 { // the first is the program, or with a Program only its name
		for _, a := range argv {
			s, _ := a.(string)
			j.Args = append(j.Args, s)
		}
		if j.Program == "" {
			j.Program = j.Args[0]
		}
		j.Args = j.Args[1:]
	}
	return j, nil
}

// readPlist is what is in a .plist that plutil wrote out as XML.
func readPlist(text []byte) (map[string]any, error) {
	d := xml.NewDecoder(bytes.NewReader(text))
	for {
		t, err := d.Token()
		if err != nil {
			return nil, err // the end: there is no dict in it
		}
		if start, ok := t.(xml.StartElement); ok && start.Name.Local != "plist" {
			v, err := plistValue(d, start)
			if err != nil {
				return nil, err
			}
			keys, ok := v.(map[string]any)
			if !ok {
				return nil, errors.New("not a dict")
			}
			return keys, nil
		}
	}
}

// plistValue is a value of a .plist: a map, a list, true or false, or for every other kind its text.
func plistValue(d *xml.Decoder, start xml.StartElement) (any, error) {
	switch start.Name.Local {
	case "true", "false":
		return start.Name.Local == "true", d.Skip()
	case "dict", "array":
	default:
		var s string
		err := d.DecodeElement(&s, &start)
		return s, err
	}
	keys, list, key := map[string]any{}, []any{}, ""
	for {
		t, err := d.Token()
		if err != nil {
			return nil, err
		}
		switch t := t.(type) {
		case xml.EndElement:
			if start.Name.Local == "dict" {
				return keys, nil
			}
			return list, nil
		case xml.StartElement:
			v, err := plistValue(d, t)
			if err != nil {
				return nil, err
			}
			if s, ok := v.(string); ok && t.Name.Local == "key" {
				key = s
			} else {
				keys[key], list = v, append(list, v)
			}
		}
	}
}

// ---- on or off, running or not ----

// domain is where launchd keeps jobs: the computer's, or those of a person.
type domain struct {
	of string   // whose, for messages
	db string   // what launchctl calls it for what is turned off
	in []string // and for the jobs in it: a person's may run in the desktop's, or without one (over SSH)

	asked bool
	off   map[string]bool // each job that was turned on (false) or off by launchctl
}

// state is whether a job is turned on, and its process now, 0 when it doesn't run.
func (l *launchd) state(j plistJob, d *domain) (enabled bool, pid int) {
	if !d.asked {
		d.asked = true
		var err error
		if d.off, err = l.turnedOff(d.db); err != nil {
			l.block("couldn't tell which of %s are turned off (%v)", d.of, err)
		}
	}
	off, known := d.off[j.Name]
	if !known {
		off = j.disabled
	}
	for _, in := range d.in {
		pid, err := l.process(in+j.Name, j.File)
		if err != nil {
			l.block("%s: couldn't tell whether it runs (%v)", j.how(), err)
			break
		}
		if pid != 0 {
			return !off, pid
		}
	}
	return !off, 0
}

var errUnreadable = errors.New("launchctl gave an answer that can't be read")

// turnedOff is what was turned off and on again in a domain. For a person who isn't signed in macOS may have no answer: a
// job's own file is then all there is to go by.
func (l *launchd) turnedOff(db string) (map[string]bool, error) {
	out, err := l.run("/bin/launchctl", "print-disabled", db)
	if err != nil {
		if NotLoaded(out) {
			return nil, nil
		}
		return nil, toldWhy(out, err)
	}
	return TurnedOff(out)
}

// TurnedOff is what "launchctl print-disabled" printed: each job that was turned on (false) or off.
func TurnedOff(printed []byte) (map[string]bool, error) {
	_, list, found := strings.Cut(string(printed), "disabled services = {")
	list, _, whole := strings.Cut(list, "}")
	if !found || !whole {
		return nil, errUnreadable
	}
	off := map[string]bool{}
	for line := range strings.Lines(list) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, is, _ := strings.Cut(strings.TrimSpace(line), " => ")
		switch name = strings.Trim(name, `"`); is {
		case "disabled", "true": // the second on older versions of macOS
			off[name] = true
		case "enabled", "false":
			off[name] = false
		default:
			return nil, errUnreadable
		}
	}
	return off, nil
}

// process is a job's process, 0 when it doesn't run. One with the same name that launchd read from another file is
// another job.
func (l *launchd) process(target, file string) (int, error) {
	out, err := l.run("/bin/launchctl", "print", target)
	if err != nil {
		if NotLoaded(out) {
			return 0, nil
		}
		return 0, toldWhy(out, err)
	}
	told, err := JobNow(out)
	if err != nil {
		return 0, err
	}
	if from := told["path"]; from != "" && !sameFolder(from, file) {
		return 0, nil
	}
	pid, err := strconv.Atoi(told["pid"])
	if err != nil && told["state"] == "running" {
		return 0, errors.New("launchctl says it does, but not as which process")
	}
	return pid, nil
}

// JobNow is what "launchctl print" printed of a job: its state, and its pid, path and so on when it has them.
func JobNow(printed []byte) (map[string]string, error) {
	told := map[string]string{} // the job's own lines have 1 tab before them; ones further in belong to something in it
	for line := range strings.Lines(string(printed)) {
		if key, value, ok := strings.Cut(strings.TrimRight(line, "\n"), " = "); ok && strings.HasPrefix(key, "\t") {
			told[key[1:]] = value
		}
	}
	if told["state"] == "" {
		return nil, errUnreadable
	}
	return told, nil
}

// NotLoaded is launchctl's answer for a job that launchd hasn't got, or for a person who isn't signed in.
func NotLoaded(printed []byte) bool {
	for _, words := range []string{"Could not find service", "No such process", "Could not find domain", "Domain does not support specified action"} {
		if bytes.Contains(printed, []byte(words)) {
			return true
		}
	}
	return false
}

// ---- people ----

// person is an account that someone signs in to the Mac with.
type person struct {
	name, home string
	*domain
}

// people is each account of a person: macOS gives them numbers from 501, its own have lower ones.
func (m mac) people() ([]person, error) {
	out, err := m.run("/usr/bin/dscacheutil", "-q", "user")
	if err != nil {
		return nil, toldWhy(out, err)
	}
	var people []person
	for account := range strings.SplitSeq(string(out), "\n\n") {
		is := map[string]string{}
		for line := range strings.Lines(account) {
			key, value, _ := strings.Cut(strings.TrimSpace(line), ": ")
			is[key] = value
		}
		if uid, err := strconv.Atoi(is["uid"]); err == nil && uid > 500 && filepath.IsAbs(is["dir"]) {
			id := strconv.Itoa(uid)
			people = append(people, person{name: is["name"], home: is["dir"],
				domain: &domain{of: "the services of the account " + is["name"], db: "user/" + id, in: []string{"gui/" + id + "/", "user/" + id + "/"}}})
		}
	}
	if len(people) == 0 {
		return nil, errors.New("the list came back empty, so it can't be right")
	}
	return people, nil
}
