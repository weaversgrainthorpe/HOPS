//go:build linux

package selfinstall

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// `hops install` as it is typed in Terminal on a Mac, from its first line to its last. Each of these screens is in testdata/screens-mac, to
// be read as the person does.

// The service was taken away by hand, and its program wasn't: that isn't "no HOPS program", and the program is kept, as the screen says.
func TestCommand_ProgramWithoutService(t *testing.T) {
	for _, c := range []struct{ kind, place, name string }{
		{"mac: upgrade", "/Library/Application Support/HOPS", "data-and-program"},
		{"upgrade", "/opt/hops", ""},
	} {
		w := newWindow(t, c.kind, "y")
		if w.mac != nil {
			w.mac.types("sudo launchctl disable system/lan.hops.server && sudo launchctl bootout system/lan.hops.server")
		} else {
			clear(w.runs)
			clear(w.ports)
		}
		must(t, os.Remove(w.layout.Unit()))
		w.ends(c.kind, exitOK, true, "and a HOPS program in "+c.place+", but no service that starts it. This installs HOPS 3.2.0 and uses that data.",
			"The HOPS program that is in "+c.place+" now is kept in "+c.place+"/previous.", "HOPS 3.2.0 is installed and running, with all your data.",
			"The program that was in "+c.place+"/hops before is now "+c.place+"/previous/hops.")
		if b, err := os.ReadFile(w.path(c.place + "/previous/hops")); err != nil || !strings.HasPrefix(string(b), "HOPS 3.1.0") {
			t.Errorf("%s: the program that is kept is %q, %v", c.kind, b, err)
		}
		if c.name != "" {
			w.shownAs("command-"+c.name+".txt", w.clean(w.screen.String()))
		}
	}
}

// types has the Mac do a line that the last screen gives to type.
func (w *window) types(line string) {
	w.t.Helper()
	if text := flat(w.clean(w.screen.String())); !strings.Contains(text, line) {
		w.t.Fatalf("%q isn't in:\n%s", line, text)
	}
	from, to, moves := strings.Cut(strings.TrimPrefix(line, "sudo mv -i "), " ")
	if strings.HasPrefix(line, "sudo mv -i ") && moves {
		must(w.t, os.Rename(w.path(from), w.path(to)))
	} else if !w.mac.types(line) {
		w.t.Fatalf("nothing here does %q", line)
	}
}

// ofPerson is launchctl for a job of sam's own: in "gui", which is only there while sam is signed in at the screen, or in "user". What was turned
// off is 1 list for both.
func (m *aMac) ofPerson(verb, in, label string) (string, int) {
	fails := map[string]string{"print": "Could not print domain", "disable": "Could not disable service", "bootout": "Boot-out failed"}[verb]
	if in == "gui" && !m.desk {
		return fails + ": 125: Domain does not support specified action", 125
	}
	i := slices.IndexFunc(m.jobs, func(j hopsfind.Job) bool { return j.Name == label })
	here := m.jobs[i].PID != 0 && (in == "gui") == m.desk
	switch {
	case verb == "disable":
		m.jobs[i].Enabled = false
	case !here && verb == "print":
		return "Bad request. Could not find service in domain for " + in, 113
	case !here:
		return fails + ": 3: No such process", 3
	case verb == "bootout":
		delete(m.c.runs, label)
		m.jobs[i].PID = 0
	}
	return "", 0
}

// agent has sam's HOPS run by a job of sam's own.
func (m *aMac) agent() {
	in := m.byHand()
	delete(m.c.runs, "903")
	in.Kind, in.Service, in.PID, in.Args = hopsfind.UserService, "com.example.hops", 903, []string{"--data", in.DataDir}
	m.c.runs[in.Service] = &proc{in, "3.1.0", 8080}
	file := m.c.path("/Users/sam/Library/LaunchAgents/com.example.hops.plist")
	put(m.c.t, filepath.Dir(file), filepath.Base(file), "sam's own", 0o644, longAgo)
	m.c.owned(file, samID)
	m.jobs = []hopsfind.Job{{Name: in.Service, File: file, Kind: hopsfind.UserService, Program: in.Program,
		Args: in.Args, Dir: in.Dir, User: "sam", Enabled: true, PID: 903}}
}

func TestCommand_MacWorks(t *testing.T) {
	w := newWindow(t, "mac: fresh", "y")
	w.ends("new-install", exitOK, true)
	info, err := os.Stat(w.layout.LogFile())
	if must(t, err); info.Mode().Perm() != 0o644 {
		t.Errorf("its log is %v", info.Mode())
	}
	w.ends("nothing-to-do", exitOK, false)
	newWindow(t, "mac: job", "y").ends("move-job", exitOK, true)
	newWindow(t, "mac: by hand", "y").ends("move-by-hand", exitOK, true)
	newWindow(t, "mac: job that is off", "y").ends("move-job-that-is-off", exitOK, true)
	newWindow(t, "mac: job, other data in place", "y").ends("move-other-data-in-place", exitOK, true)
	newWindow(t, "mac: upgrade", "y").ends("upgrade", exitOK, true)
	newWindow(t, "mac: repair", "y").ends("repair", exitOK, true)
	newWindow(t, "mac: data", "y").ends("data-in-place", exitOK, true)
	w = newWindow(t, "mac: fresh", "y") // not running: only its folder can be given
	w.with.Options.From = w.data("/Users/sam/hops/data", "3.1.0", samID)
	w.ends("move-only-a-folder", exitOK, true)
	w = newWindow(t, "mac: job", "1", "y")
	other := w.mac.up(w.mac.plist("com.example.kids", w.program("/Users/kim/hops/hops", "3.1.0", samID), w.data("/Users/kim/hops/data", "3.1.0", samID), "sam"))
	w.runs[other.Service].port, w.mac.off[other.Service] = 8081, true
	w.ends("choose", exitOK, true)
}

const agentOff = `launchctl disable "user/$(id -u)/"com.example.hops && if launchctl print "gui/$(id -u)/"com.example.hops >/dev/null 2>&1; then launchctl bootout "gui/$(id -u)/"com.example.hops; elif launchctl print "user/$(id -u)/"com.example.hops >/dev/null 2>&1; then launchctl bootout "user/$(id -u)/"com.example.hops; fi`

// A HOPS of sam's own job isn't touched; when sam has turned that off as the screen says, the line it gives goes on. sam is signed in at the
// screen, or only over SSH.
func TestCommand_MacAgent(t *testing.T) {
	for _, desk := range []bool{true, false} {
		w := newWindow(t, "mac: fresh", "y")
		w.mac.agent()
		w.mac.desk = desk
		w.ends("agent", exitNot, false)
		w.types(agentOff)
		if text := flat(w.clean(w.screen.String())); !strings.Contains(text, "install.sh | sudo bash -s -- --from /Users/sam/hops/data") {
			t.Errorf("no line that goes on:\n%s", text)
		}
		w.with.Options.From = w.path("/Users/sam/hops/data")
		w.ends("agent-turned-off", exitOK, true)
		text := flat(w.clean(w.screen.String()))
		for _, never := range []string{"If something starts", "Otherwise 2 of them will run", "You don't have to start HOPS yourself"} { // what started it is turned off, as the screen says
			if !strings.Contains(text, "which is turned off") || strings.Contains(text, never) {
				t.Errorf("%q is in:\n%s", never, text)
			}
		}
	}
}

// The line that turns off sam's own job: it ends well and shows nothing when the job is off, wherever it ran, or didn't. When launchctl refuses,
// its words are shown and the line fails.
func TestMac_AgentLine(t *testing.T) {
	for _, c := range []struct {
		name       string
		desk, runs bool
		says       map[string]said
		shows      string
		on, still  bool // after it
	}{
		{name: "at the screen", desk: true, runs: true},
		{name: "at the screen, and it doesn't run", desk: true},
		{name: "over SSH", runs: true},
		{name: "over SSH, and it doesn't run"},
		{"it may not be turned off", true, true, map[string]said{"launchctl disable": {"Could not disable service: 150: Operation not permitted", 150}},
			"Could not disable service: 150: Operation not permitted\n", true, true},
		{"it may not be stopped, at the screen", true, true, map[string]said{"launchctl bootout": {"Boot-out failed: 150: Operation not permitted", 150}},
			"Boot-out failed: 150: Operation not permitted\n", false, true},
		{"it may not be stopped, over SSH", false, true, map[string]said{"launchctl bootout": {"Boot-out failed: 150: Operation not permitted", 150}},
			"Boot-out failed: 150: Operation not permitted\n", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMac(t).mac
			m.agent()
			if m.desk, m.says = c.desk, c.says; !c.runs {
				m.jobs[0].PID = 0
			}
			shows, code := m.shell(string(macWords{}.service(bootOffNow, aService{name: "com.example.hops", own: true})))
			if shows != c.shows || (code != 0) != (c.shows != "") || m.jobs[0].Enabled != c.on || (m.jobs[0].PID != 0) != c.still {
				t.Errorf("shows %q and ends with %d; the job is now %+v", shows, code, m.jobs[0])
			}
		})
	}
}

// What can start a HOPS by itself on a Mac is said where the Mac has it, before the work and after it.
func TestCommand_MacSaysWhatStartsIt(t *testing.T) {
	newWindow(t, "mac: by hand", "y").ends("what starts it", exitOK, true,
		"If something starts that HOPS for you, such as a login item (System Settings › General › Login Items) or a job of launchd, take that out before you go ahead.",
		"If something starts the old one for you, such as a login item (System Settings › General › Login Items) or a job of launchd, take that out. Otherwise 2 of them will run.")
}

// What is in the way is refused, with lines that lead on.
func TestCommand_MacRefused(t *testing.T) {
	w := newWindow(t, "mac: job")
	w.notRoot = true
	w.ends("not-root", exitNot, false)

	w = newWindow(t, "mac: fresh", "y")
	w.mac.groups["_hops"] = map[string]string{"PrimaryGroupID": "302", "GroupMembership": "sam"}
	w.ends("group-taken", exitNot, false)
	w.types("sudo dseditgroup -o delete _hops")
	w.answers = []string{"y"}
	w.ends("group removed", exitOK, true, "HOPS 3.2.0 is installed and running.")

	w = newWindow(t, "mac: upgrade") // another HOPS is given, and this one is in its way
	w.with.Options.From = w.data("/Users/sam/hops/data", "3.1.0", samID)
	w.ends("in-the-way", exitNot, false)
	w.types("sudo launchctl disable system/lan.hops.server && sudo launchctl bootout system/lan.hops.server")
	w.types("sudo mv -i /Library/LaunchDaemons/lan.hops.server.plist /Library/LaunchDaemons/lan.hops.server.plist.old")
	w.answers = []string{"y"}
	const old = "The service that was moved out of the way by hand is still in /Library/LaunchDaemons/lan.hops.server.plist.old. Nothing uses it now. If you don't need it, you can delete it."
	w.ends("out of the way", exitOK, true, "HOPS 3.2.0 is installed and running, with all your data.", old)

	w = newWindow(t, "mac: fresh") // a job of another program has the name
	put(t, w.path("/usr/local/bin"), "backup", "another program", 0o755, longAgo)
	w.mac.loaded[oursJob] = w.mac.plist(oursJob, w.path("/usr/local/bin/backup"), "/srv/backup", "root")
	w.ends("service-taken", exitNot, false)
	w.types("sudo launchctl disable system/lan.hops.server && sudo launchctl bootout system/lan.hops.server")
	w.types("sudo mv -i /Library/LaunchDaemons/lan.hops.server.plist /Library/LaunchDaemons/lan.hops.server.plist.old")
	w.answers = []string{"y"}
	w.ends("the name is free", exitOK, true, "HOPS 3.2.0 is installed and running.", old)

	w = newWindow(t, "mac: fresh", "n") // a job whose program is on a disk that isn't there, say
	w.mac.plist("com.example.hops", "/Volumes/big/hops/hops", "/Volumes/big/hops/data", "sam")
	w.ends("program-gone", exitNot, false)
}

// A tool that is missing, that fails, or that says something else: it is never taken for "there is none".
func TestCommand_MacCantTell(t *testing.T) {
	w := newWindow(t, "mac: job")
	w.mac.missing["lsof"] = true
	w.ends("no-lsof", exitNot, false)
	w = newWindow(t, "mac: job", "y")
	w.mac.says["launchctl print-disabled"] = said{"Not privileged to print service list.", 1}
	w.ends("launchctl-answers-something-else", exitNot, true) // even whether it is back can't be told
	w = newWindow(t, "mac: job", "y")
	w.mac.says["dscl . -read"] = said{"Operation failed with error: eServerNotRunning", 1}
	w.ends("accounts-not-readable", exitNot, false)
	w = newWindow(t, "mac: job")
	w.mac.lists = func() ([]hopsfind.Proc, []string, error) { return nil, nil, errors.New("ps: Operation not permitted") }
	w.ends("programs-not-listed", exitNot, false)
}

func TestCommand_MacUndone(t *testing.T) {
	const unit = "launchctl bootstrap system "
	for _, c := range []struct {
		name, kind string
		do         func(w *window)
	}{
		{"failed-account", "mac: job", func(w *window) {
			w.mac.says["dscl . -create /Users/_hops UniqueID"] = said{"attribute status: eDSPermissionError", 40}
		}},
		{"failed-new-account", "mac: fresh", func(w *window) {
			w.mac.says["dscl . -create /Users/_hops UniqueID"] = said{"attribute status: eDSPermissionError", 40}
		}},
		{"failed-bootstrap", "mac: job", func(w *window) { w.mac.says[unit+w.layout.Unit()] = said{"Bootstrap failed: 5: Input/output error", 5} }},
		{"failed-enable", "mac: by hand", func(w *window) {
			w.mac.says["launchctl enable system/lan.hops.server"] = said{"Could not enable service: 150: Operation not permitted", 150}
		}},
		{"failed-doesnt-start", "mac: job", func(w *window) { w.bad["3.2.0"] = "dies" }},
		{"failed-doesnt-answer", "mac: upgrade", func(w *window) { w.bad["3.2.0"] = "silent" }},
		{"failed-new-install", "mac: fresh", func(w *window) { w.bad["3.2.0"] = "dies" }},
		{"failed-by-hand", "mac: by hand", func(w *window) { w.bad["3.2.0"] = "dies" }},
		{"failed-old-doesnt-stop", "mac: job", func(w *window) {
			w.mac.says["launchctl bootout system/com.example.dash"] = said{"Boot-out failed: 150: Operation not permitted", 150}
		}},
		{"failed-old-goes-on", "mac: job", func(w *window) { w.wontStop[samsJob] = true }},
		{"failed-disk-full", "mac: job", func(w *window) {
			create := do.Create
			do.Create = func(file string) (*os.File, error) {
				if strings.Contains(file, "data.incoming") {
					return nil, &fs.PathError{Op: "open", Path: file, Err: syscall.ENOSPC}
				}
				return create(file)
			}
		}},
		{"failed-copy-not-readable", "mac: job", func(w *window) {
			icon := w.path("/Users/sam/hops/data/icons/one.png")
			w.onHit = func(name string) {
				if name == "CopyTree" {
					must(w.t, os.Chmod(icon, 0))
				} else if name != "disk" && name != "chown" {
					must(w.t, os.Chmod(icon, 0o644))
				}
			}
		}},
		{"failed-port-taken", "mac: job", func(w *window) {
			w.onHit = func(string) {
				if w.runs[samsJob] == nil {
					w.mac.others[8080] = "nginx"
				} else {
					delete(w.mac.others, 8080)
				}
			}
		}},
		{"ctrl-c-during", "mac: job", func(w *window) {
			w.onHit = func(name string) {
				if name == "CopyTree" {
					w.signals <- os.Interrupt
					w.signals <- syscall.SIGHUP // has arrived when what the one before does is done
				}
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWindow(t, c.kind, "y")
			c.do(w)
			before := w.state()
			changed := c.name == "failed-doesnt-start" || c.name == "failed-doesnt-answer" || c.name == "failed-new-install" || c.kind == "mac: by hand"
			w.ends(c.name, exitNot, changed) // changed: what the new HOPS wrote is kept
			now := w.state()
			for _, dir := range []string{"/Library/Application Support/HOPS", "/Library/Application Support/HOPS/failed-start.log"} {
				if before[dir] == "" {
					delete(now, dir)
				}
			}
			if c.name == "failed-doesnt-answer" { // what it wrote, and how launchd had it
				if log := w.log(w.layout.FailedLog()); !strings.Contains(log, "lan.hops.server\n  state = running\n") || !strings.Contains(log, "\n\nHOPS wrote this\n") {
					t.Errorf("the log that is kept is:\n%s", log)
				}
			}
			if c.kind == "mac: by hand" && strings.Contains(flat(w.screen.String()), "but it isn't running") { // only sam can start it
				now["running 903"] = before["running 903"]
			}
			if d := difference(now, before, true); d != "" {
				t.Errorf("not as before: %s", d)
			}
		})
	}
}

// The old job comes back by itself: something else on the Mac starts it. Nothing is copied from data that is in use.
func TestCommand_MacComesBack(t *testing.T) {
	w := newWindow(t, "mac: job", "y")
	old := *w.p.Old
	w.tick = func() {
		if w.mac.loaded[samsJob] == "" && w.runs[samsJob] == nil {
			w.mac.load(old)
		}
	}
	w.ends("failed-old-comes-back", exitNot, false)
}

// macOS keeps the port from the account of the new HOPS while a connection of the old one is still being closed: for 90 seconds at most. HOPS gets
// it then, and isn't taken out before. When both have the same account, or there was no HOPS, there is nothing to wait for.
func TestCommand_MacPortKept(t *testing.T) {
	const why = "Checking that it opens. macOS can keep the port of your old HOPS from the new one for a while, so this can take up to 2 minutes 30 seconds, and there is nothing you have to do."
	for _, kind := range []string{"mac: by hand", "mac: job"} {
		w := newWindow(t, kind, "y")
		w.mac.keeps = 90 * time.Second
		began := w.clock
		w.ends(kind, exitOK, true, why, "HOPS 3.2.0 is installed and running, with all your data.")
		if took := w.clock.Sub(began); took < w.mac.keeps {
			t.Errorf("%s: it took %v, so nothing was kept", kind, took)
		}
	}
	for _, kind := range []string{"mac: fresh", "mac: upgrade", "mac: repair", "mac: data"} {
		w := newWindow(t, kind, "y")
		w.mac.keeps = 90 * time.Second
		w.ends(kind, exitOK, true, "Checking that it opens. HOPS 3.2.0 ")
	}
}

// The HOPS in the standard place is put right after another one was stopped by hand, as the screen says: that one's port is kept as long.
func TestCommand_MacPortKeptOfAnother(t *testing.T) {
	stopped := func() *window {
		w := newWindow(t, "mac: job", "y")
		old := *w.p.Old
		w.ends("the upgrade", exitOK, true, "HOPS 3.2.0 is installed and running, with all your data.")
		w.goBack(old)
		w.with.Options.From = w.layout.Data()
		w.ends("in the way", exitNot, false, "Another HOPS is in the way: HOPS 3.1.0 in /Users/sam/hops", "--from '/Library/Application Support/HOPS/data'")
		w.mac.keeps = 90 * time.Second
		w.types("sudo launchctl disable system/com.example.dash && sudo launchctl bootout system/com.example.dash")
		w.answers = []string{"y"}
		return w
	}
	w := stopped()
	began := w.clock
	w.ends("right after it", exitOK, true, "Checking that it opens. macOS can keep the port of your old HOPS from the new one for a while, so this can take up to 2 minutes 30 seconds, and "+
		"there is nothing you have to do.", "HOPS 3.2.0 works again, with all your data.")
	if took := w.clock.Sub(began); took < 80*time.Second {
		t.Errorf("it took %v, so nothing was kept", took)
	}

	w = stopped()
	w.bad["3.2.0"] = "dies"
	w.ends("failed-repair-after-another", exitNot, true)
	w.mac.keeps, w.bad["3.2.0"] = 0, ""
	w.types("sudo launchctl enable system/lan.hops.server && { sudo launchctl print system/lan.hops.server >/dev/null 2>&1 || sudo launchctl bootstrap system /Library/LaunchDaemons/lan.hops.server.plist; } && " +
		"sudo launchctl kickstart system/lan.hops.server && sudo launchctl disable system/lan.hops.server || { sudo launchctl disable system/lan.hops.server; false; }")
	if w.runs[oursJob] == nil || !w.mac.off[oursJob] {
		t.Error("the line doesn't start it, or it isn't off as before")
	}
	const on = "sudo launchctl enable system/lan.hops.server"
	if text := flat(w.screen.String()); !strings.Contains(text, "; false; } It doesn't start with this computer. If you want it to, type: "+on+" ") {
		t.Errorf("it isn't said that it stays off:\n%s", text)
	}
	w.types(on)
	if w.runs[oursJob] == nil || w.mac.off[oursJob] {
		t.Error("the line after it doesn't have it start with the Mac")
	}
}

// Not everything can be put back: the lines that do it are given, and they do.
func TestCommand_MacNotBack(t *testing.T) {
	w := newWindow(t, "mac: job", "y")
	w.bad["3.2.0"] = "dies"
	w.mac.says["launchctl bootstrap system "+w.path("/Library/LaunchDaemons/com.example.dash.plist")] = said{"Bootstrap failed: 5: Input/output error", 5}
	w.ends("not-back-not-started", exitNot, true)
	clear(w.mac.says)
	w.types("sudo launchctl enable system/com.example.dash && { sudo launchctl print system/com.example.dash >/dev/null 2>&1 || sudo launchctl bootstrap system /Library/LaunchDaemons/com.example.dash.plist; } && sudo launchctl kickstart system/com.example.dash")
	if w.runs[samsJob] == nil || w.mac.off[samsJob] {
		t.Error("the lines don't bring the old one back")
	}

	w = newWindow(t, "mac: upgrade", "y")
	w.bad["3.2.0"] = "silent"
	w.mac.told = func(command string) {
		if w.changedBy("3.2.0") {
			w.mac.says["launchctl bootout"] = said{"Boot-out failed: 150: Operation not permitted", 150}
		}
	}
	w.ends("not-back-new-one-stays", exitNot, true)
}

// The data can't be put back, as its folder can't be renamed any more. The screen says once where the data is as it was before, and not that it is
// in the folder that the new HOPS has used. The line then puts it back.
func TestCommand_DataNotBack(t *testing.T) {
	for _, c := range []struct{ kind, name, before string }{
		{"mac: upgrade", "not-back-data", "/Library/Application Support/HOPS/data.previous.incoming"},
		{"upgrade", "not-back-data-cant-be-renamed", "/var/lib/hops.previous.incoming"},
		{"other data in place", "not-back-other-data", "/home/sam/HOPS/data"},
	} {
		t.Run(c.kind, func(t *testing.T) {
			w := newWindow(t, c.kind, "y")
			w.bad["3.2.0"] = "silent"
			rename := do.Rename
			do.Rename = func(from, to string) error {
				if from == w.layout.Data() && w.changedBy("3.2.0") {
					return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EPERM}
				}
				return rename(from, to)
			}
			w.ends(c.name, exitNot, true)
			text := flat(w.clean(w.screen.String()))
			if !strings.Contains(text, "Your data isn't lost: as it was before, it is in "+c.before+".") || strings.Contains(text, "Nothing is lost") {
				t.Errorf("where the data is:\n%s", text)
			}
			if db := w.database(w.path(c.before)); db != "data of 3.1.0:dashboards" {
				t.Errorf("there it is %q", db)
			}
		})
	}
}

// The line that starts a service says nothing when it worked, however launchd had the service before. When launchd refuses, its words are
// shown and the line fails.
func TestMac_StartLine(t *testing.T) {
	const refused = "Bootstrap failed: 5: Input/output error\n"
	for _, c := range []struct {
		name  string
		do    serviceVerb
		state func(m *aMac, in *hopsfind.Install) // it runs, and is on
		shows string
		runs  bool
	}{
		{"launchd has it, and it ended by itself", startNow, func(m *aMac, in *hopsfind.Install) { delete(m.c.runs, samsJob) }, "", true},
		{"launchd has it, and it is to start with the computer again", bootOnNow, func(m *aMac, in *hopsfind.Install) { delete(m.c.runs, samsJob); m.off[samsJob] = true }, "", true},
		{"it runs", startNow, func(*aMac, *hopsfind.Install) {}, "", true},
		{"launchd hasn't got it", startNow, func(m *aMac, in *hopsfind.Install) { delete(m.c.runs, samsJob); delete(m.loaded, samsJob) }, "", true},
		{"it is off", bootOnNow, func(m *aMac, in *hopsfind.Install) {
			delete(m.c.runs, samsJob)
			delete(m.loaded, samsJob)
			m.off[samsJob] = true
		}, "", true},
		{"it is off, and stays so", startNow, func(m *aMac, in *hopsfind.Install) {
			delete(m.c.runs, samsJob)
			delete(m.loaded, samsJob)
			m.off[samsJob], in.Enabled = true, false
		}, "", true},
		{"its file is everyone's to change", startNow, func(m *aMac, in *hopsfind.Install) {
			delete(m.c.runs, samsJob)
			delete(m.loaded, samsJob)
			must(m.c.t, os.Chmod(in.File, 0o666)) // #nosec G302 -- what launchd refuses
		}, refused, false},
		{"the same, and it stays off", startNow, func(m *aMac, in *hopsfind.Install) {
			delete(m.c.runs, samsJob)
			delete(m.loaded, samsJob)
			m.off[samsJob], in.Enabled = true, false
			must(m.c.t, os.Chmod(in.File, 0o666)) // #nosec G302 -- what launchd refuses
		}, refused, false},
		{"the same, and it is to start with the computer again", bootOnNow, func(m *aMac, in *hopsfind.Install) {
			delete(m.c.runs, samsJob)
			delete(m.loaded, samsJob)
			m.off[samsJob] = true
			must(m.c.t, os.Chmod(in.File, 0o666)) // #nosec G302 -- what launchd refuses
		}, refused, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMac(t).mac
			in := m.sams()
			c.state(m, &in)
			off := c.do == startNow && m.off[samsJob]
			line := string(macWords{}.service(c.do, serviceIn(&in)))
			shows, code := m.shell(line)
			if shows != c.shows || (code == 0) != c.runs || (m.c.runs[samsJob] != nil) != c.runs || m.off[samsJob] != off {
				t.Errorf("%s\nshows %q and ends with %d; it runs: %v, and is off: %v", line, shows, code, m.c.runs[samsJob] != nil, m.off[samsJob])
			}
		})
	}
}

// changedBy: the data in the standard place is of this version.
func (w *window) changedBy(version string) bool {
	return strings.HasPrefix(w.database(w.layout.Data()), "data of "+version)
}

// Terminal is closed, or the connection lost: the work goes on to its end, and its log says how that was.
func TestCommand_MacWindowGone(t *testing.T) {
	w := newWindow(t, "mac: job", "y")
	w.onHit = func(name string) {
		if name == "launchctl bootout" && !w.closed {
			w.closed = true
			w.signals <- syscall.SIGHUP
			w.signals <- syscall.SIGPIPE
		}
	}
	w.ends("window gone", exitOK, true, "If this window is closed or the connection is lost, it goes on to its end.")
	if log := w.log(w.layout.LogFile()); !strings.Contains(log, "HOPS 3.2.0 is installed and running") || w.finished() != "" {
		t.Errorf("%s; the log is:\n%s", w.finished(), log)
	}
}

// The firewall of a Mac: the last screen says what the guide says. On a real Mac whose firewall was on when it started, the 2 lines
// let HOPS through only after a restart of the Mac; a restart of HOPS didn't do it. The firewall's own list is no check: it says
// "Allow incoming connections" while it keeps HOPS out. Adding HOPS with + in System Settings was never tried.
func TestCommand_MacFirewall(t *testing.T) {
	w := newWindow(t, "mac: upgrade", "y")
	w.ends("the firewall of a Mac", exitOK, true,
		"If it opens on this Mac but not on another computer, the firewall of this Mac may be keeping the others out. To let HOPS through, "+
			"type these 2 lines in Terminal, one after the other:",
		"sudo /usr/libexec/ApplicationFirewall/socketfilterfw --add '/Library/Application Support/HOPS/hops' "+
			"sudo /usr/libexec/ApplicationFirewall/socketfilterfw --unblockapp '/Library/Application Support/HOPS/hops' "+
			"Then try again on the other computer. If it still doesn't open there, restart this Mac (click the Apple menu, then Restart) and try once more.")
	for _, not := range []string{"Allow incoming connections", "System Settings", "Shift and G"} {
		if text := w.screen.String(); strings.Contains(text, not) {
			t.Errorf("%q is still in:\n%s", not, text)
		}
	}
}

// Every file there is the screen of a test, and no line of it is for another system.
func TestMacScreens(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "screens-mac", "*.txt"))
	must(t, err)
	if len(files) < 35 {
		t.Errorf("only %d screens", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		must(t, err)
		if found := foreign[Mac].FindString(string(b)); found != "" {
			t.Errorf("%s: %q in\n%s", f, found, b)
		}
	}
}

// A folder that macOS keeps private, even from root: where that is allowed is said, for Terminal and for SSH.
func TestDecide_MacPrivateFolder(t *testing.T) {
	inLondon(t)
	in := with(byHand(), func(in *hopsfind.Install) {
		in.Program, in.Dir, in.DataDir = "/Users/sam/Documents/hops/hops", "/Users/sam/Documents/hops", "/Users/sam/Documents/hops/data"
	})
	for name, f := range map[string]Facts{
		"private-data": change(macFacts(in), func(f *Facts) {
			f.Unfit[in.DataDir] = couldnt("read the folder", in.DataDir, &fs.PathError{Op: "open", Path: in.DataDir, Err: syscall.EPERM})
			delete(f.Sizes, in.DataDir)
			delete(f.HasDatabase, in.DataDir)
		}),
		"private-program": change(macFacts(), func(f *Facts) {
			f.Found.Blocked = []string{"/Users/sam/Documents/hops/hops (service com.example.dash): cannot look inside (macOS keeps it private until Terminal is turned on in System Settings › Privacy & Security › " +
				`Full Disk Access; over SSH, until "Allow full disk access for remote users" is on, in System Settings › General › Sharing, with the i beside Remote Login)`}
		}),
	} {
		text := shown(Decide(f, Options{}))
		for _, says := range []string{"Full Disk Access", "Terminal", "SSH", "remote users"} {
			if !strings.Contains(flat(text), says) {
				t.Errorf("%s: %q isn't in:\n%s", name, says, text)
			}
		}
		(&trial{computer: &computer{t: t, mac: &aMac{}}}).shownAs(name+".txt", text)
	}
}
