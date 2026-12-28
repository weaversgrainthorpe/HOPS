//go:build !windows

package hopsfind

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// fakeMac is a made-up Mac, in a folder of its own: its tools' answers are the ones kept in testdata/mac, with every folder
// in them moved into that folder.
type fakeMac struct {
	t       *testing.T
	home    string // where its "/" is
	hops    map[string]bool
	answers map[string]macAnswer // by a tool's name and what it is asked
	args    map[int][]byte       // kern.procargs2
}

type macAnswer struct {
	out string
	err error
}

const (
	askPS       = "ps -axww -o pid= -o ppid= -o stat= -o user= -o comm="
	askLsof     = "lsof -d cwd -Fn"
	askAccounts = "dscacheutil -q user"
)

var errExit = errors.New("exit status 1")

func newMac(t *testing.T) *fakeMac {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir()) // a Mac's own is under a link
	if err != nil {
		t.Fatal(err)
	}
	m := &fakeMac{t: t, home: home, hops: map[string]bool{}, args: map[int][]byte{}, answers: map[string]macAnswer{}}
	for _, d := range []string{"/Library/LaunchDaemons", "/Library/LaunchAgents", "/Users/sam", "/Users/kim"} {
		if err := os.MkdirAll(m.at(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	m.answers[askPS] = m.stored("ps.txt")
	m.answers[askLsof] = m.stored("lsof.txt")
	m.answers[askAccounts] = m.stored("accounts.txt")
	for _, db := range []string{"system", "user/501", "user/502"} {
		m.answers["launchctl print-disabled "+db] = m.stored("disabled-none.txt")
	}
	for pid, argv := range map[int][]string{1: {"/sbin/launchd"}, 88: {"/usr/libexec/logd"}, 99: {"hops", "install"}, 412: {m.at("/usr/local/hops/hops"), "--data", m.at("/usr/local/hops/data")},
		500: {"/System/Library/CoreServices/Finder.app/Contents/MacOS/Finder"}, 610: {"-zsh"}, 611: {"./hops-darwin-amd64", "--data", "./data"}} {
		m.args[pid] = procArgs2(argv[0], argv...)
	}
	m.args[610] = procArgs2("/bin/zsh", "-zsh")
	m.args[101] = append([]byte{4, 0, 0, 0}, "/usr/sbin/sshd\x00\x00sshd: sam [priv]"...) // it wrote its own title over its arguments
	m.program(true, "/usr/local/hops/hops")
	m.program(true, "/Users/sam/My café/hops-darwin-amd64")
	return m
}

// at is where a folder of the Mac's is here.
func (m *fakeMac) at(path string) string { return m.home + path }

func (m *fakeMac) moved(s string) string {
	return strings.NewReplacer("/System/Library/", "/System/Library/", "/Users/", m.home+"/Users/", "/usr/local/", m.home+"/usr/local/", "/Library/", m.home+"/Library/").Replace(s)
}

// stored is an answer kept in testdata/mac.
func (m *fakeMac) stored(name string) macAnswer {
	m.t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "mac", name))
	if err != nil {
		m.t.Fatal(err)
	}
	return macAnswer{out: m.moved(string(b))}
}

func (m *fakeMac) failing(name string) macAnswer {
	m.t.Helper()
	return macAnswer{m.stored(name).out, errExit}
}

func (m *fakeMac) write(path, text string) string {
	m.t.Helper()
	p := m.at(path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		m.t.Fatal(err)
	}
	return p
}

func (m *fakeMac) program(hops bool, path string) string {
	p := m.write(path, "a program")
	m.hops[p] = hops
	return p
}

// plist puts a stored .plist in a folder. What is on the disk is what macOS makes of one: only plutil can read it.
func (m *fakeMac) plist(folder, name string) string {
	m.t.Helper()
	p := m.write(folder+"/"+name, "bplist00")
	m.answers["plutil -convert xml1 -o - "+p] = m.stored(name)
	return p
}

// withoutLabels puts files there that have no Label: with nothing in them, as an updater leaves them on many Macs, and with a program.
func (m *fakeMac) withoutLabels() {
	m.t.Helper()
	for _, folder := range []string{"/Library/LaunchDaemons", "/Users/sam/Library/LaunchAgents"} {
		for name, dict := range map[string]string{"com.example.updater": "<dict/>", "com.example.updater.wake": "<dict><key>Program</key><string>/usr/local/hops/hops</string></dict>"} {
			file := m.write(folder+"/"+name+".plist", "bplist00")
			m.answers["plutil -convert xml1 -o - "+file] = macAnswer{out: `<?xml version="1.0" encoding="UTF-8"?>` + "\n<plist version=\"1.0\">\n" + dict + "\n</plist>\n"}
		}
	}
}

// MacWithoutLabels is what is found on a Mac with no HOPS on it, and with those files. unreadable has 1 of them not be read.
func MacWithoutLabels(t *testing.T, unreadable bool) Result {
	t.Helper()
	m := newMac(t)
	m.without("611")
	m.without("412")
	m.withoutLabels()
	if unreadable {
		m.answers["plutil -convert xml1 -o - "+m.at("/Library/LaunchDaemons/com.example.updater.plist")] = macAnswer{err: errExit}
	}
	return m.search().Installs("")
}

// runs makes a job one that runs, in launchctl's answer.
func (m *fakeMac) runs(target, file string, pid int) {
	m.t.Helper()
	_, label, _ := strings.Cut(strings.TrimPrefix(target, "gui/"), "/")
	out := m.stored("print-running.txt").out
	out = strings.ReplaceAll(out, m.at("/Library/LaunchDaemons/lan.example.hops.plist"), file)
	out = strings.ReplaceAll(out, "system/lan.example.hops", target)
	out = strings.ReplaceAll(out, "lan.example.hops", label)
	m.answers["launchctl print "+target] = macAnswer{out: strings.ReplaceAll(out, "pid = 412", "pid = "+strconv.Itoa(pid))}
}

func (m *fakeMac) mac() mac {
	looked := false
	return mac{library: m.at("/Library"),
		run: func(tool string, args ...string) ([]byte, error) {
			call := strings.Join(append([]string{filepath.Base(tool)}, args...), " ")
			a, ok := m.answers[call]
			switch {
			case ok && call == askPS && looked: // 701 and ps itself have ended by the second look
				a.out = withoutLines(a.out, "701", "702")
			case ok:
				looked = looked || call == askPS
			case strings.HasPrefix(call, "launchctl print gui/502/"), strings.HasPrefix(call, "launchctl print user/502/"):
				a = m.failing("print-nodomain.txt") // kim isn't signed in
			case strings.HasPrefix(call, "launchctl print "):
				a = m.failing("print-notfound.txt")
			default:
				m.t.Errorf("asked %q", call)
			}
			return []byte(a.out), a.err
		},
		args: func(pid int) ([]byte, error) {
			if b, ok := m.args[pid]; ok {
				return b, nil
			}
			return nil, syscall.EINVAL
		}}
}

func (m *fakeMac) search() Search {
	on := m.mac()
	return Search{SelfPID: 99, IsHOPS: func(p string) (bool, error) { return m.hops[p], nil }, Running: on.running, Jobs: on.jobs}
}

// finds fails unless exactly these are found, and nothing was in the way of looking.
func (m *fakeMac) finds(want ...Install) Result {
	m.t.Helper()
	r := m.search().Installs("")
	if len(r.Blocked) != 0 {
		m.t.Errorf("blocked: %q", r.Blocked)
	}
	if !slices.EqualFunc(r.Installs, want, func(a, b Install) bool { return reflect.DeepEqual(a, b) }) {
		m.t.Errorf("found\n got %+v\nwant %+v\nlooked %q", r.Installs, want, r.Looked)
	}
	return r
}

// without takes 1 program out of what ps lists.
func (m *fakeMac) without(pid string) {
	m.answers[askPS] = macAnswer{out: withoutLines(m.answers[askPS].out, pid)}
}

func withoutLines(ps string, pids ...string) string {
	var left strings.Builder
	for line := range strings.Lines(ps) {
		if !slices.Contains(pids, strings.Fields(line)[0]) {
			left.WriteString(line)
		}
	}
	return left.String()
}

func (m *fakeMac) inTerminal() Install {
	dir := m.at("/Users/sam/My café")
	return Install{Program: filepath.Join(dir, "hops-darwin-amd64"), Args: []string{"--data", "./data"}, Dir: dir, DataDir: filepath.Join(dir, "data"),
		PID: 611, Kind: ByHand, User: "sam", How: []string{"running HOPS, process 611"}}
}

func (m *fakeMac) service() Install {
	return Install{Program: m.at("/usr/local/hops/hops"), Args: []string{"--data", m.at("/usr/local/hops/data")}, Dir: "/", DataDir: m.at("/usr/local/hops/data"), PID: 412,
		Service: "lan.example.hops", File: m.at("/Library/LaunchDaemons/lan.example.hops.plist"), Kind: SystemService, User: "sam", Enabled: true,
		How: []string{"service lan.example.hops", "running HOPS, process 412"}}
}

// Started by hand in Terminal as the guide says it: the program and its data by the folder it was started in, whose name
// lsof spells out byte by byte.
func TestMac_InTerminal(t *testing.T) {
	m := newMac(t)
	m.without("412")
	r := m.finds(m.inTerminal())
	if want := "services: looked at 0, none starts HOPS"; !contains(r.Looked, want) {
		t.Errorf("looked lacks %q: %q", want, r.Looked)
	}
}

// Every program that runs is listed with all that macOS tells of it; one that has ended isn't.
func TestMac_Running(t *testing.T) {
	m := newMac(t)
	list, unread, err := m.mac().running()
	if err != nil || len(unread) != 0 {
		t.Errorf("couldn't look: %q, %v", unread, err)
	}
	var pids []int
	for _, p := range list {
		pids = append(pids, p.PID)
		switch p.PID {
		case 101: // what it wrote over its arguments isn't taken for them
			if p.Exe != "/usr/sbin/sshd" || p.Err == nil {
				t.Errorf("sshd: %+v", p)
			}
		case 611:
			want := Proc{PID: 611, Parent: 610, Name: "./hops-darwin-amd64", Exe: m.at("/Users/sam/My café/hops-darwin-amd64"), Args: []string{"--data", "./data"},
				Dir: m.at("/Users/sam/My café"), User: "sam"}
			if !reflect.DeepEqual(p, want) {
				t.Errorf("got %+v\nwant %+v", p, want)
			}
		default:
			if p.Err != nil {
				t.Errorf("%+v", p)
			}
		}
	}
	if want := []int{1, 88, 99, 101, 412, 500, 610, 611}; !slices.Equal(pids, want) {
		t.Errorf("listed %v, want %v", pids, want)
	}
}

// The launchd job a person wrote: running, stopped but on, and turned off, in each way launchctl has of saying it.
func TestMac_Service(t *testing.T) {
	m := newMac(t)
	m.without("611")
	file := m.plist("/Library/LaunchDaemons", "lan.example.hops.plist")
	m.plist("/Library/LaunchDaemons", "lan.example.updater.plist")
	m.write("/Library/LaunchDaemons/lan.example.hops.plist.bak", "an old one that launchd doesn't read")
	m.program(false, "/usr/local/updater/updater")
	jobs, _, _ := m.mac().jobs()
	if want := (Job{Name: "lan.example.updater", File: m.at("/Library/LaunchDaemons/lan.example.updater.plist"), Kind: SystemService,
		Program: m.at("/usr/local/updater/updater"), Args: []string{}, Dir: "/", User: "root", Enabled: true}); len(jobs) != 2 || !reflect.DeepEqual(jobs[1], want) {
		t.Errorf("a job that says no account and no folder:\n got %+v\nwant %+v", jobs, want)
	}
	want := m.service()
	m.answers["launchctl print system/lan.example.hops"] = m.stored("print-running.txt")
	m.finds(want)

	// A copy of its file with the same name inside: it isn't the one that runs.
	m.answers["plutil -convert xml1 -o - "+m.plist("/Library/LaunchDaemons", "lan.example.updater.plist")] = m.stored("lan.example.hops.plist")
	second := want
	second.File, second.PID, second.How = m.at("/Library/LaunchDaemons/lan.example.updater.plist"), 0, want.How[:1]
	m.finds(want, second)
	if err := os.Remove(second.File); err != nil {
		t.Fatal(err)
	}

	m.without("412")
	want.PID, want.How = 0, want.How[:1]
	for _, answer := range []macAnswer{m.stored("print-waiting.txt"), m.failing("print-notfound.txt")} {
		m.answers["launchctl print system/lan.example.hops"] = answer
		m.finds(want)
	}
	want.Enabled = false
	for _, stored := range []string{"disabled-hops.txt", "disabled-older.txt"} {
		m.answers["launchctl print-disabled system"] = m.stored(stored)
		m.finds(want)
	}
	if want.File != file {
		t.Errorf("the file is %s", file)
	}
}

// A person's own LaunchAgent, and one in the folder for everyone: whose it is, and whether it is on for them.
func TestMac_Agent(t *testing.T) {
	m := newMac(t)
	m.without("611")
	m.without("412")
	program := m.program(true, "/Users/sam/Pages & more/hops")
	dir := filepath.Dir(program)
	want := Install{Program: program, Args: []string{"--data", "data"}, Dir: dir, DataDir: filepath.Join(dir, "data"), Service: "lan.example.pages", Kind: UserService}
	in := func(folder, person string, on bool, pid int) Install {
		w := want
		w.File, w.User, w.Enabled, w.PID = m.at(folder+"/lan.example.pages.plist"), person, on, pid
		w.How = []string{"service lan.example.pages of the account " + person}
		if person == "" {
			w.How = []string{"service lan.example.pages of an account's own"}
		}
		return w
	}
	const samOwn, kimOwn, everyone = "/Users/sam/Library/LaunchAgents", "/Users/kim/Library/LaunchAgents", "/Library/LaunchAgents"

	file := m.plist(samOwn, "lan.example.pages.plist")
	m.finds(in(samOwn, "sam", false, 0)) // its file says Disabled
	m.answers["launchctl print-disabled user/501"] = m.stored("disabled-hops.txt")
	m.finds(in(samOwn, "sam", true, 0)) // turned on since, which counts for more
	for _, target := range []string{"gui/501/lan.example.pages", "user/501/lan.example.pages"} {
		m.runs(target, file, 88)
		m.finds(in(samOwn, "sam", true, 88))
		delete(m.answers, "launchctl print "+target)
	}

	// Someone who isn't signed in: macOS may tell nothing of what they turned off, so their file is what there is.
	m.plist(kimOwn, "lan.example.pages.plist")
	m.answers["launchctl print-disabled user/502"] = m.failing("print-nodomain.txt")
	m.finds(in(kimOwn, "kim", false, 0), in(samOwn, "sam", true, 0))
	for _, folder := range []string{kimOwn, samOwn} {
		if err := os.RemoveAll(m.at(folder)); err != nil {
			t.Fatal(err)
		}
	}

	file = m.plist(everyone, "lan.example.pages.plist")
	m.finds(in(everyone, "", true, 0))
	m.runs("gui/501/lan.example.pages", file, 88)
	m.finds(in(everyone, "sam", true, 88))
}

// A job whose program isn't there is told of, and one that starts no program is nothing to tell.
func TestMac_ProgramGone(t *testing.T) {
	m := newMac(t)
	m.without("611")
	m.without("412")
	file := m.plist("/Library/LaunchDaemons", "lan.example.hops.plist")
	if err := os.Remove(m.at("/usr/local/hops/hops")); err != nil {
		t.Fatal(err)
	}
	delete(m.hops, m.at("/usr/local/hops/hops"))
	other := m.write("/Library/LaunchDaemons/other.plist", "")
	m.answers["plutil -convert xml1 -o - "+other] = macAnswer{out: "<plist><dict><key>Label</key><string>other</string><key>KeepAlive</key><dict/></dict></plist>"}
	r := m.finds()
	if len(r.Gone) != 1 || r.Gone[0].File != file || r.Gone[0].Name != "lan.example.hops" {
		t.Errorf("gone %+v", r.Gone)
	}
	if want := "service lan.example.hops: its program isn't there (" + m.at("/usr/local/hops/hops") + ")"; !contains(r.Looked, want) {
		t.Errorf("looked lacks %q: %q", want, r.Looked)
	}
}

// What couldn't be looked at is said with where and why, and never "none". The rest is still found.
func TestMac_CouldntLook(t *testing.T) {
	const cantRun = "/bin/tool: no such file or directory"
	for what, c := range map[string]struct {
		change  func(m *fakeMac)
		blocked []string // HOME is the folder the Mac is in
		found   int
	}{
		"nothing wrong": {func(*fakeMac) {}, nil, 2},
		"ps can't be run": {func(m *fakeMac) { m.answers[askPS] = macAnswer{err: errors.New(cantRun)} },
			[]string{"couldn't list the running programs (" + cantRun + ")"}, 1},
		"ps says something else": {func(m *fakeMac) { m.answers[askPS] = macAnswer{out: m.answers[askPS].out + "what is this\n"} },
			[]string{`couldn't list the running programs (ps answered with a line that can't be read: "what is this")`}, 2},
		"ps says nothing": {func(m *fakeMac) { m.answers[askPS] = macAnswer{} },
			[]string{"the list of running programs came back empty, so it can't be right"}, 1},
		"a program macOS doesn't tell of": {func(m *fakeMac) { delete(m.args, 500) },
			[]string{"/System/Library/CoreServices/Finder.app/Contents/MacOS/Finder (process 500): cannot look inside (macOS didn't tell how it was started: invalid argument)"}, 2},
		"lsof can't be run": {func(m *fakeMac) { m.answers[askLsof] = macAnswer{err: errors.New(cantRun)} },
			[]string{"./hops-darwin-amd64 (process 611): cannot look inside (macOS didn't tell the folder it runs in: " + cantRun + ")"}, 1},
		"lsof leaves the HOPS out": {func(m *fakeMac) {
			m.args[611] = procArgs2(m.at("/Users/sam/My café/hops-darwin-amd64"), "hops", "--data", "./data")
			m.answers[askLsof] = macAnswer{out: "p1\nfcwd\nn/\n"}
		}, []string{"running HOPS, process 611: couldn't read how it was started (macOS didn't tell the folder it runs in)"}, 1},
		"plutil can't read it": {func(m *fakeMac) {
			bad := m.write("/Library/LaunchDaemons/bad.plist", "")
			m.answers["plutil -convert xml1 -o - "+bad] = macAnswer{bad + ": Property List error: Unexpected character b at line 1\n", errExit}
		}, []string{"HOME/Library/LaunchDaemons/bad.plist: couldn't read it (Property List error: Unexpected character b at line 1)"}, 2},
		"plutil says something else": {func(m *fakeMac) {
			m.answers["plutil -convert xml1 -o - "+m.at("/Library/LaunchDaemons/lan.example.hops.plist")] = macAnswer{out: "OK\n"}
		}, []string{"HOME/Library/LaunchDaemons/lan.example.hops.plist: couldn't read it (it isn't written as a launchd job is)"}, 2},
		"files without a Label, which launchd starts nothing from": {func(m *fakeMac) { m.withoutLabels() }, nil, 2},
		"one of those that can't be read": {func(m *fakeMac) {
			m.withoutLabels()
			m.answers["plutil -convert xml1 -o - "+m.at("/Library/LaunchDaemons/com.example.updater.plist")] = macAnswer{err: errors.New(cantRun)}
		}, []string{"HOME/Library/LaunchDaemons/com.example.updater.plist: couldn't read it (" + cantRun + ")"}, 2},
		"a folder": {func(m *fakeMac) { m.write("/Users/kim/Library/LaunchAgents", "not a folder") },
			[]string{"HOME/Users/kim/Library/LaunchAgents: couldn't read the folder (not a directory)"}, 2},
		"the accounts": {func(m *fakeMac) { m.answers[askAccounts] = macAnswer{err: errors.New(cantRun)} },
			[]string{"couldn't list the accounts on this Mac, so a service of a person's own could be missed (" + cantRun + ")"}, 2},
		"no accounts": {func(m *fakeMac) { m.answers[askAccounts] = macAnswer{} },
			[]string{"couldn't list the accounts on this Mac, so a service of a person's own could be missed (the list came back empty, so it can't be right)"}, 2},
		"what is turned off": {func(m *fakeMac) { m.answers["launchctl print-disabled system"] = macAnswer{out: "Usage: launchctl\n"} },
			[]string{"couldn't tell which of the computer's services are turned off (launchctl gave an answer that can't be read)"}, 2},
		"what is turned off, in new words": {func(m *fakeMac) {
			m.answers["launchctl print-disabled system"] = macAnswer{out: "disabled services = {\n\t\"lan.example.hops\" => resting\n}\n"}
		}, []string{"couldn't tell which of the computer's services are turned off (launchctl gave an answer that can't be read)"}, 2},
		"whether it runs": {func(m *fakeMac) {
			m.answers["launchctl print system/lan.example.hops"] = macAnswer{"Bad request.\nNot privileged to do that.\n", errExit}
		}, []string{"service lan.example.hops: couldn't tell whether it runs (Not privileged to do that.)"}, 3},
		"whether it runs, in new words": {func(m *fakeMac) { m.answers["launchctl print system/lan.example.hops"] = macAnswer{out: "fine\n"} },
			[]string{"service lan.example.hops: couldn't tell whether it runs (launchctl gave an answer that can't be read)"}, 3},
		"which process it is": {func(m *fakeMac) {
			a := m.stored("print-running.txt")
			a.out = strings.ReplaceAll(a.out, "\tpid = 412\n", "")
			m.answers["launchctl print system/lan.example.hops"] = a
		}, []string{"service lan.example.hops: couldn't tell whether it runs (launchctl says it does, but not as which process)"}, 3},
	} {
		m := newMac(t)
		m.plist("/Library/LaunchDaemons", "lan.example.hops.plist")
		m.answers["launchctl print system/lan.example.hops"] = m.stored("print-running.txt")
		c.change(m)
		r := m.search().Installs("")
		var want []string
		for _, line := range c.blocked {
			want = append(want, strings.ReplaceAll(line, "HOME", m.home))
		}
		if !slices.Equal(r.Blocked, want) || len(r.Installs) != c.found {
			t.Errorf("%s:\n got %q\nwant %q\nfound %+v, want %d", what, r.Blocked, want, r.Installs, c.found)
		}
		if len(want) > 0 && strings.Contains(strings.Join(r.Looked, "\n"), "none ") {
			t.Errorf("%s: said there is none: %q", what, r.Looked)
		}
	}
}

// A folder that macOS keeps even from root is said in words that tell where to allow it.
func TestMac_PrivateFolder(t *testing.T) {
	err := macReason(&fs.PathError{Op: "open", Path: "/Users/sam/Documents/hops", Err: syscall.EPERM})
	if want := "macOS keeps it private until Terminal is turned on in System Settings › Privacy & Security › Full Disk Access; over SSH, " +
		`until "Allow full disk access for remote users" is on, in System Settings › General › Sharing, with the i beside Remote Login`; err == nil || ErrReason(err) != want {
		t.Errorf("got %v", err)
	}
	denied := &fs.PathError{Op: "open", Path: "/x", Err: syscall.EACCES}
	if got := macReason(denied); !errors.Is(got, denied) || macReason(nil) != nil {
		t.Errorf("another reason: %v", got)
	}
	if hops, err := macIsHOPS(filepath.Join(t.TempDir(), "gone")); hops || err != nil {
		t.Errorf("one that isn't there: %v, %v", hops, err)
	}
}
