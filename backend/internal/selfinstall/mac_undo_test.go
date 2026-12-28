//go:build !windows

package selfinstall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// ---- on a Mac the data folder is in the program folder ----

// ofMac is a HOPS as this command puts it on a Mac.
func ofMac() hopsfind.Install {
	return hopsfind.Install{Program: macProgram, Args: []string{"--data", macData}, Dir: macData, DataDir: macData, PID: 640,
		Service: "lan.hops.server", Kind: hopsfind.SystemService, User: "_hops", Enabled: true, How: []string{"service lan.hops.server"}}
}

func macFacts(found ...hopsfind.Install) Facts {
	f := facts(found...)
	f.Layout.On = Mac
	if len(found) == 0 || found[0].DataDir != macData {
		f.HasDatabase[macData] = false
	}
	for _, dir := range []string{filepath.Dir(macProgram), macData, "/Users/sam"} {
		f.Free[dir] = 9000 * mb
	}
	f.Homes = []string{"/var/root", "/Users/sam"}
	for name := range f.Units {
		f.Units[name] = "<?xml?>\n<!-- Written by HOPS -->\n"
	}
	return f
}

func TestDecide_MacInPlace(t *testing.T) {
	inLondon(t)
	other := func(program, data string) hopsfind.Install {
		return with(ofMac(), func(in *hopsfind.Install) { in.Program, in.DataDir, in.Service = program, data, "com.example.dash" })
	}
	for _, c := range []struct {
		what string
		f    Facts
		want Action
	}{
		{"an earlier version", macFacts(ofMac()), UpgradeInPlace},
		{"this version, and it works", change(macFacts(ofMac()), version(macData, "3.2.0"), func(f *Facts) { f.Healthy = true }), Nothing},
		{"this version, and it doesn't work", change(macFacts(ofMac()), version(macData, "3.2.0")), Repair},
		{"its data folder is a link to another disk", change(macFacts(ofMac()), func(f *Facts) { f.Real[macData] = "/Volumes/big/hops" }), UpgradeInPlace},
		{"its data folder couldn't be told", macFacts(with(ofMac(), func(in *hopsfind.Install) { in.DataDir = "" })), Refuse},
		{"its data is beside the standard one, in the program folder", macFacts(other(macProgram, "/Library/Application Support/HOPS/old")), Move},
		{"in a window", macFacts(with(byHand(), func(in *hopsfind.Install) { in.Program, in.DataDir = "/Users/sam/hops/hops", "/Users/sam/hops/data" })), Move},
	} {
		p := Decide(c.f, Options{})
		if p.Action != c.want {
			t.Errorf("%s: %q, want %q\n%s", c.what, p.Action, c.want, shown(p))
		}
	}
	d := &decider{Facts: macFacts(ofMac())}
	d.sort()
	if in := ofMac(); d.std == nil || !d.inPlace(&in) {
		t.Errorf("the HOPS that this command installed isn't in place: %+v", d.std)
	}
	if g := (&gatherer{Facts: &d.Facts}); !g.inPlace(ofMac()) {
		t.Error("the same, when its version is asked")
	}
}

// Only data in a folder inside the standard one can't be copied there: what is beside it, in the program folder, can.
func TestDecide_MacInsideStandard(t *testing.T) {
	inLondon(t)
	for data, inside := range map[string]bool{
		macData + "/mine":                        true,
		"/Library/Application Support/HOPS/mine": false,
		macData + "-old":                         false,
		Layout{On: Mac}.OldData():                false, // where insideStandard says to move it
	} {
		in := onlyFolder(data)
		p := Decide(macFacts(in), Options{From: data})
		if refused := p.Action == Refuse; refused != inside || !inside && p.Action != Move {
			t.Errorf("%s: %q\n%s", data, p.Action, shown(p))
		}
		if inside && !strings.Contains(p.Refusal, "is in a folder inside that") {
			t.Errorf("%s: %s", data, p.Refusal)
		}
	}
}

// macRun is a Mac on which an install can be tried.
type macRun struct {
	*fakeSys
	t     *testing.T
	plan  Plan
	works bool // the new HOPS
	n, at int  // the call that fails, 0 for none
	out   Outcome
}

const macUnit = "<?xml?>\n<!-- Written by HOPS -->\n"

func newMacRun(t *testing.T) *macRun {
	t.Helper()
	r := &macRun{fakeSys: newFakeSys(t), t: t, works: true}
	r.layout.On = Mac
	for _, dir := range []string{"/Library/Application Support", "/Library/LaunchDaemons", "/Library/Logs"} {
		must(t, os.MkdirAll(r.layout.at(dir), 0o755))
	}
	put(t, r.layout.Root, "here/hops", "HOPS 3.2.0", 0o755, longAgo)
	was := unitTexts[Mac]
	t.Cleanup(func() { unitTexts[Mac] = was })
	unitTexts[Mac] = func(l Layout, o UnitOptions) (string, error) {
		return macUnit + l.Program() + "\n" + o.Data + "\n", nil
	}
	r.fail = func(call string) error {
		if r.n++; r.n == r.at {
			return errStep
		}
		if b, _ := os.ReadFile(r.layout.Program()); call == "Start "+r.layout.Service() && string(b) == "HOPS 3.2.0" { // it changes its data at once
			put(t, r.layout.Data(), database, "data of 3.2.0", 0o600, longAgo)
			put(t, r.layout.Data(), "backups/new.gz", "a backup", 0o600, longAgo)
		}
		return nil
	}
	r.health = func(string, int) (Health, error) {
		if !r.works {
			return Health{}, errors.New("connection refused")
		}
		return Health{Status: "ok", Version: "3.2.0"}, nil
	}
	return r
}

func (r *macRun) run() {
	r.out = Run(context.Background(), r, r.layout, r.plan, With{Program: r.layout.at("/here/hops"), Version: "3.2.0", FromVersion: "3.1.0"}, func(string) {})
}

// is is everything in the Mac's Library, but for what a HOPS that didn't start wrote: that is kept on purpose, in its folder. The
// service file is written back, so its time is another.
func (r *macRun) is() map[string]string {
	if log := r.layout.FailedLog(); isThere(log) {
		must(r.t, os.Remove(log))
		if in, err := os.ReadDir(r.layout.ProgramDir()); err == nil && len(in) == 0 {
			must(r.t, os.Remove(r.layout.ProgramDir()))
		}
	}
	all := withoutFolderTimes(snapshot(r.t, r.layout.at("/Library")))
	if b, err := os.ReadFile(r.layout.Unit()); err == nil {
		all[filepath.Join("LaunchDaemons", filepath.Base(r.layout.Unit()))] = string(b)
	}
	return all
}

// The ways that a Mac is before.
var macBefore = map[string]func(r *macRun){
	"nothing": func(r *macRun) { r.plan = Plan{Action: FreshInstall} },
	"an empty data folder": func(r *macRun) {
		must(r.t, os.MkdirAll(r.layout.Data(), 0o750))
		r.plan = Plan{Action: FreshInstall}
	},
	"other things in the program folder": func(r *macRun) {
		put(r.t, r.layout.ProgramDir(), "notes/sam.txt", "sam's", 0o600, longAgo)
		r.plan = Plan{Action: FreshInstall}
	},
	"data without a HOPS": func(r *macRun) {
		dataFolder(r.t, r.layout.Data(), "3.1.0")
		r.plan = Plan{Action: UseDataInPlace}
	},
	"in a window, and other data in place": func(r *macRun) {
		dataFolder(r.t, r.layout.Data(), "other")
		old := r.layout.at("/Users/sam/hops")
		dataFolder(r.t, filepath.Join(old, "data"), "3.1.0")
		in := hopsfind.Install{Program: filepath.Join(old, "hops"), DataDir: filepath.Join(old, "data"), PID: 903, Kind: hopsfind.ByHand}
		r.byHand[in.PID] = in
		r.plan = Plan{Action: Move, Old: &in}
	},
	"installed": func(r *macRun) {
		dataFolder(r.t, r.layout.Data(), "3.1.0")
		put(r.t, r.layout.ProgramDir(), "hops", "HOPS 3.1.0", 0o755, longAgo)
		put(r.t, filepath.Dir(r.layout.Unit()), filepath.Base(r.layout.Unit()), macUnit+"3.1.0", 0o644, longAgo)
		in := ofMac()
		in.Program, in.DataDir = r.layout.Program(), r.layout.Data()
		*r.service(in.Service) = fakeService{Boot: true, Running: true}
		r.account = true
		r.plan = Plan{Action: UpgradeInPlace, Old: &in}
	},
}

func TestRun_MacWorks(t *testing.T) {
	for name, before := range macBefore {
		t.Run(name, func(t *testing.T) {
			quick(t)
			r := newMacRun(t)
			before(r)
			if r.run(); !r.out.OK {
				t.Fatalf("%s", r.out.Text)
			}
			for file, want := range map[string]string{r.layout.Program(): "HOPS 3.2.0", filepath.Join(r.layout.Data(), database): "data of 3.2.0",
				r.layout.Unit(): macUnit + r.layout.Program() + "\n" + r.layout.Data() + "\n"} {
				if b, err := os.ReadFile(file); err != nil || string(b) != want {
					t.Errorf("%s: %q, %v", file, b, err)
				}
			}
			if s := r.service("lan.hops.server"); !s.Boot || !s.Running {
				t.Errorf("the service: %+v", s)
			}
			if name != "installed" {
				return
			}
			for file, want := range map[string]string{"hops": "HOPS 3.1.0", "lan.hops.server.plist": macUnit + "3.1.0"} {
				if b, err := os.ReadFile(filepath.Join(r.layout.Kept(), file)); err != nil || string(b) != want {
					t.Errorf("kept, %s: %q, %v", file, b, err)
				}
			}
		})
	}
}

// Whichever call fails, and when the new HOPS doesn't work, everything in the Mac's Library is as it was: nothing of the new HOPS
// is left, its data in the program folder neither, and nothing that was there is gone.
func TestRun_MacUndone(t *testing.T) {
	for name, before := range macBefore {
		t.Run(name, func(t *testing.T) {
			for at := 0; ; at++ {
				if at > 200 {
					t.Fatal("it never came to its end")
				}
				quick(t)
				r := newMacRun(t)
				before(r)
				was, account := r.is(), r.account
				r.at, r.works = at, at > 0
				r.run()
				if at > 0 && (r.out.OK || r.n < at) { // this one is after the check, or there are no more
					break
				}
				sameTree(t, fmt.Sprintf("call %d failed (%s)", at, r.calls[max(0, min(at, len(r.calls))-1)]), r.is(), was, false)
				if t.Failed() {
					t.Fatalf("%s", r.out.Text)
				}
				if s := r.service("lan.hops.server"); s.Boot != (name == "installed") || s.Running != s.Boot || r.account != account {
					t.Fatalf("call %d: the service: %+v, the account: %v", at, s, r.account)
				}
			}
		})
	}
}

// A HOPS that an account's own service runs is refused with the lines that turn that off. When those were typed, it goes on: with --from, as
// they say, and without. On Linux nothing tells that such a service is off, and hopsfind then only finds its folder.
func TestDecide_AccountsOwnService(t *testing.T) {
	inLondon(t)
	agent := func(on bool, pid int) hopsfind.Install {
		return hopsfind.Install{Program: "/Users/sam/hops/hops", Dir: "/Users/sam/hops", DataDir: "/Users/sam/hops/data", PID: pid, Service: "com.example.hops",
			File: "/Users/sam/Library/LaunchAgents/com.example.hops.plist", Kind: hopsfind.UserService, User: "sam", Enabled: on, How: []string{"service com.example.hops of the account sam"}}
	}
	for _, from := range []string{"", "/Users/sam/hops/data"} {
		for _, c := range []struct {
			on   bool
			pid  int
			want Action
		}{{true, 903, Refuse}, {true, 0, Refuse}, {false, 903, Refuse}, {false, 0, Move}} {
			in := agent(c.on, c.pid)
			if from != "" {
				in.How = append(in.How, hopsfind.FromFolder)
			}
			p := Decide(macFacts(in), Options{From: from})
			if p.Action != c.want {
				t.Fatalf("%+v, --from %q: %s\n%s", c, from, p.Action, shown(p))
			}
			if c.want == Refuse {
				if !strings.Contains(p.Refusal, `launchctl disable "user/$(id -u)/"com.example.hops && if launchctl print "gui/$(id -u)/"com.example.hops >/dev/null 2>&1; then launchctl bootout "gui/$(id -u)/"com.example.hops; elif launchctl print "user/$(id -u)/"com.example.hops >/dev/null 2>&1; then launchctl bootout "user/$(id -u)/"com.example.hops; fi`) ||
					!strings.Contains(p.Refusal, "--from /Users/sam/hops/data") {
					t.Errorf("%+v: %s", c, p.Refusal)
				}
				is := "It runs as the service com.example.hops of the account sam"
				if c.pid == 0 {
					is = "It is the service com.example.hops of the account sam, which isn't running"
				}
				if !strings.Contains(oneLine(p.Screen), is+", and its data is in") {
					t.Errorf("%+v: %q isn't in %s", c, is, p.Screen)
				}
				continue
			}
			if !strings.Contains(oneLine(p.Screen), "It is the service com.example.hops of the account sam, which is turned off") || strings.Contains(p.Screen, "Also found") {
				t.Error(p.Screen)
			}
			if err := stoppable(*p.Old); err != nil || p.Old.Service != "" {
				t.Errorf("the work can't be done on it: %+v, %v", p.Old, err)
			}
		}
	}
	linux := with(agent(false, 0), func(in *hopsfind.Install) { in.Service = "hops.service" })
	if p := Decide(facts(linux), Options{}); p.Action != Refuse || !strings.Contains(oneLine(p.Screen), "It is the service hops of the account sam, which isn't running") {
		t.Errorf("Linux: %s\n%s", p.Action, p.Screen)
	}
}
