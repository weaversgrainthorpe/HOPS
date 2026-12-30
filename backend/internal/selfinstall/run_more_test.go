//go:build linux

package selfinstall

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/safemode"
)

func kindOf(t *testing.T, name string) kind {
	t.Helper()
	for _, k := range slices.Concat(kinds(), mounted(), macKinds()) {
		if k.name == name {
			return k
		}
	}
	t.Fatalf("there is no %q", name)
	return kind{}
}

// flat is a text without its line breaks.
func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

func (r *trial) says(what string, all ...string) {
	r.t.Helper()
	for _, s := range all {
		if !strings.Contains(flat(r.out.Text), s) {
			r.t.Errorf("%s: %q isn't in:\n%s", what, s, r.out.Text)
		}
	}
}

func (r *trial) database(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, database))
	if err != nil {
		return err.Error()
	}
	return string(b)
}

// ---- when putting back fails too ----

// Every call and every change of the undo fails once, or from there on. Nothing is said to be back that isn't; and the lines
// that put it back by hand work, also when each is typed twice.
func TestRun_UndoFails(t *testing.T) {
	undoFails(t, "move", "upgrade", "data", "repair", "fresh", "other data in place", "another service hops", "upgrade, mounted")
}

func undoFails(t *testing.T, kinds ...string) {
	quick(t)
	for _, name := range kinds {
		t.Run(name, func(t *testing.T) {
			k := kindOf(t, name)
			broken := func() (*trial, *int) {
				r := newTrial(t, k)
				r.bad["3.2.0"] = "dies"
				first := new(int)
				return r, first
			}
			undoing := func(r *trial, first *int) {
				r.doing(onMount(name), func(ctx context.Context) Outcome {
					return Run(ctx, r.sys(), r.layout, r.p, r.with, func(s string) {
						if strings.HasPrefix(s, "Putting everything back") {
							*first = r.n
						}
						r.say(s)
					})
				})
			}
			count, first := broken()
			undoing(count, first)
			if wrong := count.asBefore(); wrong != "" || *first == 0 {
				t.Fatalf("not as before: %s", wrong)
			}
			if count.n-*first < 20 {
				t.Fatalf("only %d changes: %q", count.n-*first, count.points[*first:])
			}
			bad := 0
			for at := *first + 1; at <= count.n; at++ {
				call := count.points[at-1]
				for _, how := range []string{"before", "half", "onward"} {
					if how == "half" && call != "GiveBack" || how == "onward" && call == "disk" {
						continue
					}
					what := fmt.Sprintf("%s: %d of %d (%s), %s", name, at, count.n, call, how)
					fail := func() *trial {
						r, first := broken()
						r.at, r.how = at, how
						if how == "onward" {
							r.how, r.onward = "before", true
							r.only = func(name string) bool { return name == call }
						}
						undoing(r, first)
						r.how, r.onward, r.only = "", false, nil
						r.fails(what)
						return r
					}
					r := fail()
					if strings.Contains(r.out.Text, "wasn't installed") || strings.Contains(r.out.Text, "taken out again") {
						if wrong := r.asBefore(); wrong != "" && !r.saidLeft() {
							t.Errorf("%s: it says that all is back, but %s\n%s", what, wrong, r.out.Text)
						}
						continue
					}
					bad++
					r.says(what, "puts it back by hand")
					if r.p.Action != FreshInstall {
						r.says(what, "Your data isn't lost: as it was before, it is in ")
					}
					r.typeLines(what)
					if t.Failed() {
						t.Fatalf("%s\n%s", what, r.out.Text)
					}
				}
			}
			t.Logf("%d of %d weren't put back at once", bad, count.n-*first)
			if bad < 5 {
				t.Errorf("only %d weren't put back", bad)
			}
		})
	}
}

// saidLeft: the last lines name something that is left over.
func (r *trial) saidLeft() bool {
	text := flat(r.out.Text)
	return strings.Contains(text, "which does no harm") || strings.Contains(text, "can delete")
}

// typeLines does what an admin does who types the lines that put HOPS back by hand, in a real shell. What would reach
// outside the temporary folder is only made up.
func (r *trial) typeLines(what string) {
	r.t.Helper()
	_, steps, ok := strings.Cut(r.out.Text, "puts it back by hand")
	if !ok {
		r.t.Fatalf("%s: there are no lines:\n%s", what, r.out.Text)
	}
	typedLines := 0
	for _, l := range strings.Split(steps, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(strings.TrimPrefix(l, "{ "), "sudo ") {
			continue
		}
		typedLines++
		if r.mac != nil && r.mac.types(l) {
			continue
		}
		if !strings.Contains(l, r.layout.Root) && !strings.HasPrefix(l, "sudo systemctl ") && l != "sudo userdel hops" {
			r.t.Fatalf("%s: this would reach outside the test: %s", what, l)
		}
		w := strings.Fields(l)
		switch w[1] {
		case "systemctl":
			r.systemctl(what, w[2:])
		case "chown":
			uid, _ := strconv.Atoi(strings.Split(w[3], ":")[0])
			r.owned(strings.Trim(strings.Join(w[4:], " "), "'"), uid)
		case "userdel":
			r.account = false
		case "mv", "cp", "mkdir", "chmod", "find", "rm", "test":
			for i := range 2 { // typed again, it does no harm, whether it works or not
				out, err := exec.Command("bash", "-c", `sudo() { "$@"; }; `+l).CombinedOutput() // #nosec G204 -- the line under test, in a temporary folder
				if err != nil && i == 0 {
					r.t.Fatalf("%s: %s: %v, %s\n%s", what, l, err, out, r.out.Text)
				}
			}
		default:
			r.t.Fatalf("%s: %s", what, l)
		}
	}
	r.look("after the lines")
	r.fails(what + ", typed by hand")
	if typedLines == 0 && !(r.mac != nil && strings.Count(steps, "needs nothing") == 2) { // what follows checks that this is so
		r.t.Errorf("%s: nothing to type:\n%s", what, r.out.Text)
	}
	old := r.p.Old
	if r.p.Action == FreshInstall {
		return
	}
	version := "3.1.0"
	if r.p.Action == Repair {
		version = "3.2.0"
	}
	if db := r.database(old.DataDir); db != "data of "+version+":dashboards" {
		r.t.Errorf("%s: typed by hand, the data is %q\n%s", what, db, r.out.Text)
	}
	if old.Kind != hopsfind.SystemService {
		return
	}
	if p := r.runs[old.Service]; old.PID != 0 && (p == nil || p.version != version || p.DataDir != old.DataDir) || slices.ContainsFunc(r.atBoot(), func(in hopsfind.Install) bool { return in.Service == old.Service }) != old.Enabled {
		r.t.Errorf("%s: typed by hand, %+v runs\n%s", what, p, r.out.Text)
	}
}

func (r *trial) systemctl(what string, w []string) {
	r.t.Helper()
	service := w[len(w)-1]
	now := slices.Contains(w, "--now")
	if w[0] != "daemon-reload" && r.hasUnit(service) != nil {
		r.t.Fatalf("%s: systemctl %q: there is no such service", what, w)
	}
	in, _ := r.effective(service)
	switch w[0] {
	case "daemon-reload":
	case "disable":
		r.service(service).Boot = false
		if now {
			delete(r.runs, in.Service)
		}
	case "enable":
		r.service(service).Boot = true
		if now {
			r.begin(in.Service, in)
		}
	case "start":
		r.begin(in.Service, in)
	default:
		r.t.Fatalf("%s: systemctl %q", what, w)
	}
}

// ---- 1 thing each ----

func TestRun_KeptVersionReplacedOnlyAfterCheck(t *testing.T) {
	r := newTrial(t, kindOf(t, "upgrade"))
	asked := false
	r.onHit = func(name string) {
		if name == "Health" {
			asked = true
			if b, _ := os.ReadFile(r.path("/opt/hops/previous/hops")); string(b) != "HOPS 3.0.0" || r.database(Previous(r.layout.Data())) != "database b" {
				t.Errorf("what was kept is gone before the check: %q", b)
			}
		}
	}
	r.run(false)
	if b, _ := os.ReadFile(r.path("/opt/hops/previous/hops")); !asked || string(b) != "HOPS 3.1.0" || r.database(Previous(r.layout.Data())) != "data of 3.1.0:dashboards" {
		t.Errorf("kept now: %q, %q", b, r.database(Previous(r.layout.Data())))
	}
}

func TestRun_V2InsideOptHops(t *testing.T) {
	r := newTrial(t, kindOf(t, "inside /opt/hops"))
	was := snapshot(t, r.path("/opt/hops/data"))
	r.run(false)
	sameTree(t, "the old data", snapshot(t, r.path("/opt/hops/data")), was, true)
	if b, _ := os.ReadFile(r.path("/opt/hops/previous/hops")); string(b) != "HOPS 2.2.0" || r.finished() != "" {
		t.Errorf("kept: %q, %s", b, r.finished())
	}
	if strings.Contains(r.out.Text, "delete the file") {
		t.Errorf("it says that the new program can be deleted:\n%s", r.out.Text)
	}
}

func TestRun_ForeignUnitAndDropInsMovedTogether(t *testing.T) {
	for _, name := range []string{"another service hops", "fresh, with a service that is off", "data, with an installer's service that is off", "move, with an installer's service that is off", "move"} {
		r := newTrial(t, kindOf(t, name))
		was := unitAt(t, r.layout.Unit())
		r.run(false)
		kept := r.path("/opt/hops/previous/hops.service")
		if d := difference(unitAt(t, kept), was, true); d != "" || r.finished() != "" {
			t.Errorf("%s: the service that is kept: %s; %s", name, d, r.finished())
		}
		absent(t, r.layout.UnitDropIns())
		if said := strings.Contains(flat(r.out.Text), kept); said != (name != "move") {
			t.Errorf("%s: said where it is: %v\n%s", name, said, r.out.Text)
		}
	}
}

// Only on a Mac, and only after a HOPS of another account or with another HOPS on it, does the new one get more time to open. Those may have been
// stopped by hand, a moment before the command was typed.
func TestWork_HowLongItMayTake(t *testing.T) {
	for _, c := range []struct {
		on      System
		old     hopsfind.Install
		another bool
		want    time.Duration
	}{
		{Mac, hopsfind.Install{DataDir: "/Users/sam/hops/data", User: "sam"}, false, 150 * time.Second},
		{Mac, hopsfind.Install{DataDir: "/Users/sam/hops/data", User: "root"}, false, 150 * time.Second},
		{Mac, hopsfind.Install{DataDir: "/Users/sam/hops/data"}, false, 150 * time.Second}, // it couldn't be told
		{Mac, hopsfind.Install{DataDir: "/Users/sam/hops/data", User: "_hops"}, false, time.Minute},
		{Mac, hopsfind.Install{DataDir: "/Users/sam/hops/data", User: "_hops"}, true, 150 * time.Second},
		{Mac, hopsfind.Install{}, false, time.Minute},
		{Mac, hopsfind.Install{}, true, 150 * time.Second}, // only data in the standard place
		{Linux, hopsfind.Install{DataDir: "/srv/hops/data", User: "sam"}, true, time.Minute},
		{Windows, hopsfind.Install{DataDir: `C:\HOPS\data`, User: "sam"}, true, time.Minute},
	} {
		w := &work{l: Layout{On: c.on}, old: c.old, p: Plan{Another: c.another}}
		if got := w.mayTake(); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// The line that starts HOPS leaves its start with the computer as it was. Where that is off, this is said, with the line that turns it on: in
// the same words as when there was nothing to do. Windows's line for a service that is turned off turns it on already.
func TestWork_SaysThatItStaysOff(t *testing.T) {
	const says = "It doesn't start with this computer. If you want it to, type: "
	for _, c := range []struct {
		name              string
		on                System
		enabled, disabled bool
		start, then       string // then is "" when nothing is to be said
	}{
		{"Linux", Linux, false, false, "sudo systemctl start hops", "sudo systemctl enable hops"},
		{"Linux, on", Linux, true, false, "sudo systemctl start hops", ""},
		{"Mac", Mac, false, false, "|| { sudo launchctl disable system/lan.hops.server; false; }", "sudo launchctl enable system/lan.hops.server"},
		{"Mac, on", Mac, true, false, "sudo launchctl kickstart system/lan.hops.server", ""},
		{"Windows, only started by hand", Windows, false, false, "Start-Service HOPSServer", "Set-Service HOPSServer -StartupType Automatic"},
		{"Windows, turned off", Windows, false, true, "Set-Service HOPSServer -StartupType Automatic; Start-Service HOPSServer", ""},
		{"Windows, on", Windows, true, false, "Start-Service HOPSServer", ""},
	} {
		l := Layout{Root: t.TempDir(), On: c.on}
		old := hopsfind.Install{Program: l.Program(), DataDir: l.Data(), Service: l.Service(), File: l.Unit(), Kind: hopsfind.SystemService, Enabled: c.enabled, TurnedOff: c.disabled}
		w := &work{sys: &trialClock{}, l: l, p: Plan{Action: Repair, Settle: l.Data()}, with: With{Version: "3.2.0", FromVersion: "3.2.0"}, old: old, data: l.Data(), wasEnabled: c.enabled}
		var now page
		w.howItIsNow(&now, &undone{})
		broken := errors.New("it is broken")
		screens := map[string]string{"it wasn't running": now.done(), "the data is complete": w.settledButOff(broken)}
		if !c.enabled { // otherwise the step turns that on again too
			w.wasRunning = true
			var steps page
			steps.steps(w.startByHand(&undone{failed: map[string]error{stepStop: broken}})...)
			screens["it couldn't be started again"] = steps.done()
		}
		for name, text := range screens {
			text = strings.ReplaceAll(flat(text), l.Root, "")
			if !strings.Contains(text, c.start) || strings.Contains(text, says) != (c.then != "") || !strings.Contains(text, says+c.then) && c.then != "" {
				t.Errorf("%s, %s:\n%s", c.name, name, text)
			}
		}
	}
}

// The file of the old service stays where it was, so it is named among what can be deleted: not when it isn't there, or is the new one's now,
// and not when nobody says that anything can be deleted.
func TestWork_NamesTheOldServicesFile(t *testing.T) {
	for _, on := range []System{Linux, Mac, Windows} {
		l := Layout{Root: t.TempDir(), On: on}
		dash := map[System]string{Linux: "dash.service", Mac: "com.example.dash", Windows: "dash"}[on]
		file := inFolderOf(l.Unit(), map[System]string{Linux: dash, Mac: dash + ".plist", Windows: "dash.txt"}[on])
		put(t, filepath.Dir(file), filepath.Base(file), "a service", 0o644, longAgo)
		put(t, filepath.Dir(l.Unit()), filepath.Base(l.Unit()), "HOPS's", 0o644, longAgo)
		gone := inFolderOf(l.Unit(), "gone.plist")
		for _, c := range []struct {
			name          string
			service, file string // file is only known on a Mac
			more, names   bool   // the data folder may hold other things; the file is named
		}{
			{"it is there", dash, file, false, on != Windows},
			{"it isn't there", "gone", gone, false, false},
			{"it is the new one's", l.Service(), l.Unit(), false, false},
			{"the folder may hold more", dash, file, true, false},
		} {
			w := &work{l: l, p: Plan{Action: Move, OnlyHOPS: !c.more}, old: hopsfind.Install{Program: "/srv/dash/hops", DataDir: "/srv/dash/data", Kind: hopsfind.SystemService, Service: c.service}}
			if on == Mac {
				w.old.File = c.file
			}
			want := " Once you are sure that you won't go back, you can delete the file /srv/dash/hops and the folder /srv/dash/data."
			if c.names {
				want = " Once you are sure that you won't go back, you can delete the file /srv/dash/hops, the file " + file + " and the folder /srv/dash/data."
			}
			if c.more {
				want = ""
			}
			if got := plainText(w.deletable()); got != strings.TrimSpace(want) {
				t.Errorf("system %d, %s:\n%s\nwant\n%s", on, c.name, got, want)
			}
		}
	}
}

// What the lines of an "in the way" screen moved is still there after the install.
func TestRun_NamesWhatWasMovedByHand(t *testing.T) {
	r := newTrial(t, kindOf(t, "by hand"))
	put(t, r.path("/etc/systemd/system"), "hops.service.old", "a service", 0o644, longAgo)
	put(t, r.path("/etc/systemd/system/hops.service.d.old"), "override.conf", "a change", 0o644, longAgo)
	r.run(false)
	r.says("both", "The service that was moved out of the way by hand is still in "+r.layout.Unit()+".old and "+r.layout.Unit()+".d.old. Nothing uses it now. If you don't need it, you can delete it.")
}

func TestRun_OwnDropInKept(t *testing.T) {
	r := newTrial(t, kindOf(t, "own drop-in"))
	drop, err := os.ReadFile(r.layout.UnitDropIns() + "/override.conf")
	must(t, err)
	r.run(false)
	now, _ := os.ReadFile(r.layout.UnitDropIns() + "/override.conf")
	if string(now) != string(drop) || r.runs[ourService].DataDir != r.path("/srv/dashboards") || r.finished() != "" {
		t.Errorf("the change is %q now; %s", now, r.finished())
	}
	if db := r.database(r.path("/srv/dashboards.previous")); db != "data of 3.1.0:dashboards" {
		t.Errorf("the copy beside it: %q", db)
	}
	absent(t, r.layout.Data())
}

func TestRun_ByHandNotRestarted(t *testing.T) {
	r := newTrial(t, kindOf(t, "by hand"))
	r.bad["3.2.0"] = "dies"
	r.run(false)
	line := "cd " + r.path("/home/sam/hops") + " && " + r.path("/home/sam/hops/hops") + " --host 192.0.2.7"
	if len(r.runs) != 0 || !strings.Contains(r.out.Text, "\n  "+line+"\n") {
		t.Errorf("%d run, and the line isn't there:\n%s", len(r.runs), r.out.Text)
	}
	r.says("by hand", "it isn't running", "sign in as sam")
}

func TestRun_OtherDataInPlaceSetAside(t *testing.T) {
	r := newTrial(t, kindOf(t, "other data in place"))
	r.run(false)
	aside := SetAside(r.layout.Data(), hopstime.FileStamp(r.clockAt()))
	if db := r.database(aside); db != "data of 3.0.0:dashboards" {
		t.Errorf("the other data: %q", db)
	}
	r.says("other data", "is now in "+aside)
	info, err := os.Stat(aside)
	must(t, err)
	if info.Mode().Perm() != 0o700 {
		t.Errorf("it is open: %v", info.Mode())
	}
}

// install.sh left these of the upgrade before.
func TestRun_OldScriptLeftovers(t *testing.T) {
	left := []string{"/opt/hops/hops.prev", "/opt/hops/hops.failed", "/etc/systemd/system/hops.service.prev"}
	for _, bad := range []string{"", "dies"} {
		r := newTrial(t, kindOf(t, "upgrade"))
		for _, p := range left {
			put(t, r.path("/"), p, "old", 0o600, longAgo)
		}
		r.bad["3.2.0"] = bad
		r.run(false)
		for _, p := range left {
			if there := isThere(r.path(p)); there != (bad != "") {
				t.Errorf("%q: %s is there: %v", bad, p, there)
			}
		}
	}
}

// Cron starts the old HOPS again after it had stayed stopped for 10 seconds.
func TestRun_StartedAgainByCron(t *testing.T) {
	r := newTrial(t, kindOf(t, "by hand"))
	r.onHit = func(name string) {
		if name == "WriteUnit" && r.runs["4242"] == nil {
			in := *r.p.Old
			in.PID, in.StartedBy = 4242, "cron.service"
			r.begin("4242", in)
		}
	}
	r.run(false)
	r.fails("cron")
	delete(r.before, "running 903")
	r.before["running 4242"] = "3.1.0 on " + r.p.Old.DataDir
	if wrong := r.asBefore(); wrong != "" || r.out.OK {
		t.Errorf("not as before: %s", wrong)
	}
	r.says("cron", "something started it again: process 4242", "cron.service", "It is running now, so you can open it")
}

// Something started the old HOPS again, and that has ended by the time everything is back: "it is running now" would rest on a look of
// minutes ago. The old one is started as after any other failure. When that last look can't be done, nothing is said to run either.
func TestRun_StartedAgainAndEnded(t *testing.T) {
	for _, one := range []struct {
		kind string
		how  string
		says []string
	}{
		{"move", "", []string{"is back as it was, with all your data, and it is running"}},
		{"by hand", "", []string{"but it isn't running. It was started by hand"}},
		{"move", "before", []string{"couldn't be put back", "is off. Start it, now and whenever this computer starts"}},
	} {
		r := newTrial(t, kindOf(t, one.kind))
		undoing := func() bool { return slices.Contains(r.said, "Putting everything back as it was.") }
		r.how, r.onward, r.only = one.how, true, func(name string) bool { return name == "Stop" && undoing() }
		r.onHit = func(name string) {
			if undoing() {
				delete(r.runs, "4242")
			} else if name == "WriteUnit" {
				r.begin("4242", hopsfind.Install{Program: r.p.Old.Program, DataDir: r.p.Old.DataDir, User: r.p.Old.User, Kind: hopsfind.ByHand, PID: 4242})
			}
		}
		r.run(false)
		r.fails(one.kind)
		if wrong := r.asBefore(); one.how == "" && wrong != "" || r.out.OK {
			t.Errorf("%s: not as before: %s", one.kind, wrong)
		}
		if strings.Contains(flat(r.out.Text), "It is running now") || strings.Contains(r.out.Text, "sudo kill 4242") {
			t.Errorf("%s: it speaks of a HOPS that has ended:\n%s", one.kind, r.out.Text)
		}
		says := append(one.says, "something started it again: process 4242")
		if one.how == "" {
			says = append(says, "It has ended since.")
		}
		r.says(one.kind, says...)
	}
}

// What install.sh told, and this still does.
func TestRun_AnotherPort(t *testing.T) {
	r := newTrial(t, kindOf(t, "upgrade"))
	r.with.Ports = []int{8080}
	r.onHit = func(name string) {
		if name == "SetBoot true" {
			r.lands = 8081
		}
	}
	r.run(false)
	r.says("port", "HOPS came up on port 8081, and not on port 8080", "http://192.0.2.10:8081")

	r = newTrial(t, kindOf(t, "upgrade"))
	r.ports[8080] = `"nginx" (process 99)`
	r.run(false)
	r.fails("taken")
	if wrong := r.asBefore(); wrong != "" {
		t.Errorf("taken: %s", wrong)
	}
	r.says("taken", `Another program is using port 8080, which HOPS needs: "nginx" (process 99)`)

	r = newTrial(t, kindOf(t, "fresh"))
	r.here.Container = "lxc"
	r.run(false)
	if !slices.ContainsFunc(r.said, func(s string) bool { return strings.Contains(flat(s), "This computer is a container (lxc)") }) {
		t.Errorf("nothing about the container: %q", r.said)
	}
}

// Neither the settings nor .last-port say which port HOPS is set to, and another program has the usual one: that is no reason to stop.
func TestRun_PortNotKnown(t *testing.T) {
	r := newTrial(t, kindOf(t, "upgrade"))
	file := filepath.Join(r.layout.Data(), safemode.LastPortFile)
	must(t, os.WriteFile(file, []byte("?"), 0o600))
	r.with.Ports, r.ports[8080] = nil, `"nginx" (process 99)`
	r.run(false)
	r.fails("port")
	if wrong := r.finished(); wrong != "" || !r.out.OK {
		t.Errorf("%s\n%s", wrong, r.out.Text)
	}
	if !strings.Contains(flat(strings.Join(r.said, "\n")), "Couldn't find out which port HOPS is set to, so this looks for it on port 8080, the usual one.") {
		t.Errorf("it isn't said: %q", r.said)
	}
}

func TestRun_HostThatWouldDoNothing(t *testing.T) {
	r := newTrial(t, kindOf(t, "own drop-in"))
	r.with.Options.Host, r.p.Host = "192.0.2.10", "192.0.2.10"
	r.run(false)
	if wrong := r.asBefore(); wrong != "" || r.out.OK {
		t.Errorf("not as before: %s", wrong)
	}
	r.says("host", "Nothing was changed", "--host 192.0.2.10 would have no effect", "sudo systemctl edit hops")
}

// An earlier run was cut off and left copies: they may be the only ones.
func TestRun_LeftoversOfACut(t *testing.T) {
	left := []string{"/opt/hops/previous.incoming", "/var/lib/hops.incoming", "/var/lib/hops.previous.incoming"}
	for _, bad := range []string{"", "dies"} {
		r := newTrial(t, kindOf(t, "upgrade"))
		for _, dir := range left {
			put(t, r.path(dir), "x", "only copy", 0o600, longAgo)
		}
		r.before = r.state()
		r.bad["3.2.0"] = bad
		r.run(false)
		r.fails("leftovers")
		if bad != "" {
			if wrong := r.asBefore(); wrong != "" {
				t.Errorf("not as before: %s", wrong)
			}
			continue
		}
		for _, dir := range left {
			aside := SetAside(r.path(dir), hopstime.FileStamp(r.clockAt()))
			if b, _ := os.ReadFile(filepath.Join(aside, "x")); string(b) != "only copy" {
				t.Errorf("%s is gone", dir)
			}
			r.says("leftovers", "It is now called "+aside)
		}
	}
}

// One that has nothing in it just goes.
func TestRun_EmptyLeftover(t *testing.T) {
	r := newTrial(t, kindOf(t, "move"))
	must(t, os.Mkdir(r.path("/opt/hops/previous.incoming"), 0o700))
	r.run(false)
	r.fails("empty")
	if wrong := r.finished(); wrong != "" || strings.Contains(r.out.Text, "was cut off") || isThere(SetAside(r.path("/opt/hops/previous.incoming"), hopstime.FileStamp(r.clockAt()))) {
		t.Errorf("%s\n%s", wrong, r.out.Text)
	}
}

// clockAt is when the run began.
func (r *trial) clockAt() time.Time { return time.Date(2026, 12, 27, 14, 5, 0, 0, time.UTC) }

// A second stop, while everything is put back, does nothing: it is put back.
func TestRun_StoppedTwice(t *testing.T) {
	r := newTrial(t, kindOf(t, "upgrade"))
	r.onHit = func(name string) {
		if name == "Health" || name == "Stop" {
			r.cancel()
		}
	}
	r.run(false)
	r.fails("twice")
	if wrong := r.asBefore(); wrong != "" {
		t.Errorf("not as before: %s", wrong)
	}
	r.says("twice", "Stopped, as you asked")
}

// A copy into the folder of a HOPS that runs was never finished. It is made complete, all of it belongs to the folder's owner again,
// and HOPS is on as before; when it can't be, HOPS stays off, and doesn't start with the computer.
func TestRun_FinishCopy(t *testing.T) {
	r := newTrial(t, kindOf(t, "upgrade"))
	data := r.layout.Data()
	unfinishedIn := func() {
		put(t, filepath.Join(data, workFilling, "new"), "later.txt", "new", 0o600, longAgo) // the last of the new data, made by root
	}
	unfinishedIn()
	r.p = Plan{Action: FinishCopy, Old: r.p.Old, Settle: data}
	r.run(false)
	r.breaches = slices.DeleteFunc(r.breaches, func(b string) bool { return strings.Contains(b, "starts with the computer, but: the data has") }) // until it is made
	r.fails("complete")
	if at, err := unfinished(data); at != "" || err != nil || !r.out.Again || r.runs[ourService] == nil || !r.service(ourService).Boot {
		t.Errorf("%q, %v, %+v", at, err, r.out)
	}
	must(t, filepath.WalkDir(data, func(p string, _ fs.DirEntry, _ error) error {
		if info, err := os.Lstat(p); err != nil || r.ids[inodeOf(info)] != [2]int{hopsID, hopsID} {
			t.Errorf("%s belongs to %v (%v)", p, r.ids[inodeOf(info)], err)
		}
		return nil
	}))
	unfinishedIn()
	r.at, r.how, r.onward, r.only = 1, "before", true, func(name string) bool { return name == "Settle" }
	r.run(false)
	if r.runs[ourService] != nil || r.service(ourService).Boot || r.out.Again {
		t.Errorf("HOPS is on, with data that isn't complete: %+v", r.out)
	}
	r.says("still incomplete", "HOPS is off now, and doesn't start with this computer any more", "sudo systemctl enable --now hops", theLine)
}

func TestOwners(t *testing.T) {
	c := newComputer(t)
	c.account = true
	data := c.data("/var/lib/hops", "3.1.0", samID)
	link(t, "own", filepath.Join(data, "mine"))
	must(t, os.Chmod(filepath.Join(data, "own"), 0o500|fs.ModeSetgid))
	must(t, os.Chmod(data, 0o755))
	defer c.plug()()
	defer func() { must(t, os.Chmod(filepath.Join(data, "own"), 0o700)) }()
	was := c.state()
	owners, err := c.Owners(data, false)
	must(t, err)
	must(t, c.Own(data))
	if d := difference(c.state(), was, true); d == "" {
		t.Error("Own changed nothing")
	}
	put(t, data, "later.txt", "", 0o600, longAgo)
	c.at, c.how = c.n+1, "half"
	names(t, c.GiveBack(data, owners), "only root can use the folder "+named(data))
	must(t, c.GiveBack(data, owners))
	info, err := os.Lstat(filepath.Join(data, "later.txt"))
	must(t, err)
	if c.ids[inodeOf(info)] != [2]int{samID, samID} {
		t.Errorf("a file that is new belongs to %v", c.ids[inodeOf(info)])
	}
	must(t, os.Remove(filepath.Join(data, "later.txt")))
	if d := difference(c.state(), was, true); d != "" {
		t.Errorf("not given back: %s", d)
	}
}

// The disk gets full at any file that is written, and stays so until something is removed.
func TestRun_DiskFull(t *testing.T) {
	quick(t)
	for _, name := range []string{"move", "upgrade", "data", "fresh", "another service hops"} {
		k := kindOf(t, name)
		written := 0
		for at := 1; ; at++ {
			r := newTrial(t, k)
			n, full := 0, false
			was := do
			do.Create = func(file string) (*os.File, error) {
				if n++; n == at {
					full = true
				}
				if full {
					return nil, &fs.PathError{Op: "open", Path: file, Err: syscall.ENOSPC}
				}
				return was.Create(file)
			}
			do.RemoveAll = func(p string) error {
				full = full && !isThere(p)
				return was.RemoveAll(p)
			}
			do.Rename = func(from, to string) error {
				full = full && !isThere(to)
				return was.Rename(from, to)
			}
			r.run(false)
			do = was
			if n < at {
				break
			}
			written = max(written, n)
			what := fmt.Sprintf("%s: full at file %d of %d", name, at, written)
			r.fails(what)
			if r.out.OK { // it worked, and only the tidying up couldn't be done
				r.says(what, "there is nothing you have to do", "the disk is full")
				if p := r.runs[ourService]; p == nil || p.version != "3.2.0" {
					t.Errorf("%s: %+v runs", what, p)
				}
				continue
			}
			if wrong := r.asBefore(); wrong != "" {
				t.Fatalf("%s: %s\n%s", what, wrong, r.out.Text)
			}
			r.says(what, "the disk is full", "df -h")
		}
		if least := map[string]int{"data": 7, "fresh": 2}[name]; written < cmp.Or(least, 10) {
			t.Errorf("%s: only %d files were written", name, written)
		}
	}
}

// How the old HOPS was started is said word for word as the guide has it, and not at all when only its data is known.
func TestRun_HowItWasStarted(t *testing.T) {
	byService, byHand := "It was started by the service ", "You started it yourself."
	for name, want := range map[string]string{"move": "any more. " + byService + "hops. It is still in ", "another service hops": "any more. " + byService + "dashboards. ",
		"by hand": "is off now. " + byHand + " It is still in ", "only its data": "", "upgrade": "", "data": ""} {
		t.Run(name, func(t *testing.T) {
			k := name
			if name == "only its data" {
				k = "by hand"
			}
			r := newTrial(t, kindOf(t, k))
			if name == "only its data" {
				r.p.Old = &hopsfind.Install{DataDir: r.p.Old.DataDir, Kind: hopsfind.ByHand}
				delete(r.runs, "903")
			}
			r.run(false)
			text := flat(r.out.Text)
			if !r.out.OK || !strings.Contains(text, want) || want == "" && (strings.Contains(text, byService) || strings.Contains(text, byHand)) {
				t.Errorf("%q isn't right in:\n%s", want, r.out.Text)
			}
		})
	}
}

// After an upgrade where HOPS stays where it was, what is kept needn't be deleted: the next upgrade replaces it
// (TestRun_KeptVersionReplacedOnlyAfterCheck). An old program outside the standard place isn't touched, then or now.
func TestRun_WhatIsKeptNeedNotBeDeleted(t *testing.T) {
	const both = "You don't have to delete the old program or that copy: the next upgrade replaces both."
	const copyOnly = "You don't have to delete the old program or that copy: the next upgrade replaces the copy, and leaves the old program where it is."
	for name, want := range map[string]string{"upgrade": both, "own drop-in": both, "program elsewhere": copyOnly, "move": "", "data": "", "repair": ""} {
		t.Run(name, func(t *testing.T) {
			r := newTrial(t, kindOf(t, name))
			old := r.p.Old
			r.run(false)
			text := flat(r.out.Text)
			if !r.out.OK || !strings.Contains(text, "What you change in HOPS from now on isn't in that copy. "+want) && want != "" || want == "" && strings.Contains(text, "You don't have to delete") {
				t.Errorf("%q isn't right in:\n%s", want, r.out.Text)
			}
			if want == copyOnly && !isThere(old.Program) {
				t.Errorf("%s is gone", old.Program)
			}
		})
	}
}

// The guide has no steps for going back to an old program outside the standard place: that is asked about, on every system.
func TestWork_GoingBackToAProgramElsewhere(t *testing.T) {
	const ask = " To go back to it, ask for help here, and say where both of them are: https://github.com/weaversgrainthorpe/HOPS/issues What you change in HOPS from now on"
	const steps = "The guide says how to go back to it, under Rolling back:"
	for _, on := range []System{Linux, Mac, Windows} {
		l := Layout{Root: t.TempDir(), On: on}
		for program, elsewhere := range map[string]bool{l.Program(): false, l.at("/hops/hops"): true} {
			w := &work{sys: &trialClock{}, l: l, p: Plan{Action: UpgradeInPlace}, with: With{Version: "3.2.0", FromVersion: "3.1.0"},
				old: hopsfind.Install{Program: program, DataDir: l.Data(), Kind: hopsfind.ByHand}, data: l.Data()}
			var p page
			w.aboutGoingBack(&p)
			if text := flat(p.done()); strings.Contains(text, ask) != elsewhere || strings.Contains(text, steps) == elsewhere {
				t.Errorf("system %d, program elsewhere %v:\n%s", on, elsewhere, p.done())
			}
		}
	}
}

// Task 8.35: what went wrong may have come before the old HOPS was stopped, and then it was never started again either. So
// what is said of it is how it is now: running, or not answering.
func TestWork_SaysHowTheOldHOPSIsNow(t *testing.T) {
	l := Layout{Root: t.TempDir(), On: Linux}
	old := hopsfind.Install{Program: l.Program(), DataDir: l.Data(), Service: l.Service(), File: l.Unit(), Kind: hopsfind.SystemService, Enabled: true}
	silent, broken := errors.New("it doesn't answer"), errors.New("it is broken")
	for _, c := range []struct {
		name, from  string
		silent      error
		back, notBk string // everything is back, and not everything is
	}{
		{"it runs", "3.1.0", nil, "Your HOPS 3.1.0 is back as it was, with all your data, and it is running.",
			"HOPS 3.2.0 didn't get in place. Your HOPS 3.1.0 is running, but not everything is as it was before."},
		{"it doesn't answer", "3.1.0", silent, "Your HOPS 3.1.0 is back as it was, with all your data, but it isn't answering yet.",
			"HOPS 3.2.0 didn't get in place. Your HOPS 3.1.0 isn't answering, and not everything is as it was before."},
		{"it never answered", "", silent, "Your HOPS is back as it was, with all your data, but it isn't answering, just as before this command. To see why, type:",
			"HOPS 3.2.0 didn't get in place. Your HOPS isn't answering, and not everything is as it was before."},
	} {
		w := &work{sys: &trialClock{}, l: l, p: Plan{Action: UpgradeInPlace, Old: &old}, with: With{Version: "3.2.0", FromVersion: c.from}, old: old, data: l.Data(), wasRunning: true, wasEnabled: true}
		var now page
		w.howItIsNow(&now, &undone{silent: c.silent})
		if got := flat(now.done()); !strings.Contains(got, c.back) || strings.Contains(got, "started again") {
			t.Errorf("%s, all is back:\n%s", c.name, got)
		}
		if got := flat(w.notUndone(broken, &undone{failed: map[string]error{stepUnit: broken}, silent: c.silent})); !strings.Contains(got, c.notBk) || strings.Contains(got, "started again") {
			t.Errorf("%s, not all is back:\n%s", c.name, got)
		}
	}
}
