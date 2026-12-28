package selfinstall

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// fakeSys is a computer inside a temporary folder: service files, data and modes are real files under layout.Root, and
// services, accounts, owners and running programs are only remembered. Its clock moves when something sleeps.
type fakeSys struct {
	layout Layout
	clock  time.Time
	calls  []string // each call that can fail, as "Start hops.service"

	// fail is asked before each of those calls, and its error is the call's: nothing was done then.
	fail func(call string) error
	// tick is told of each Sleep, after the clock has moved.
	tick func()

	notRoot  bool
	noSudo   bool
	noHomes  bool   // the accounts can't be read
	account  bool   // there is an account hops
	person   string // Account's warning when it is there
	owners   map[string]string
	services map[string]*fakeService
	byHand   map[int]hopsfind.Install // running, started by hand
	wontStop map[string]bool          // a service, or a process number, that keeps running
	starts   map[string][]string      // a service, and the units (hops.timer) that start it again
	ports    map[int]string           // the other programs that listen
	holds    map[int]int              // the port of a running HOPS, by its process number
	health   func(host string, port int) (Health, error)
	here     UnitOptions
	log      string
}

type fakeService struct{ Boot, Running bool }

func newFakeSys(t *testing.T) *fakeSys {
	t.Helper()
	f := &fakeSys{layout: Layout{Root: tempDir(t)}, clock: time.Date(2026, 12, 27, 14, 5, 0, 0, time.UTC),
		owners: map[string]string{}, services: map[string]*fakeService{}, byHand: map[int]hopsfind.Install{},
		wontStop: map[string]bool{}, starts: map[string][]string{}, ports: map[int]string{}, holds: map[int]int{}, here: UnitOptions{Group: ourAccount, Native: true}}
	for _, d := range []string{f.layout.Unit(), f.layout.Program(), f.layout.Data()} {
		must(t, os.MkdirAll(filepath.Dir(d), 0o755))
	}
	return f
}

var _ Sys = (*fakeSys)(nil)

func (f *fakeSys) call(words ...string) error {
	c := strings.Join(words, " ")
	f.calls = append(f.calls, c)
	if f.fail != nil {
		return f.fail(c)
	}
	return nil
}

// unitFile is where a service's file is; service is what is known of it, made at the first question.
func (f *fakeSys) unitFile(name string) string {
	if name == f.layout.Service() {
		return f.layout.Unit()
	}
	return filepath.Join(filepath.Dir(f.layout.Unit()), strings.TrimSuffix(name, ".service")+".service")
}

func (f *fakeSys) service(name string) *fakeService {
	name = strings.TrimSuffix(name, ".service") + ".service"
	if f.services[name] == nil {
		f.services[name] = &fakeService{}
	}
	return f.services[name]
}

// hasUnit is systemd's answer about a service with no file.
func (f *fakeSys) hasUnit(name string) error {
	if _, err := os.Stat(f.unitFile(name)); err != nil {
		return couldnt("find the service", name, err)
	}
	return nil
}

func (f *fakeSys) Root() bool { return !f.notRoot }
func (f *fakeSys) Sudo() bool { return !f.noSudo }

func (f *fakeSys) Homes() ([]string, error) {
	if f.noHomes {
		return nil, errors.New("couldn't look for the accounts: this computer has no program \"getent\"")
	}
	return []string{f.layout.at("/root"), f.layout.at("/home/sam")}, nil
}

func (f *fakeSys) Account() (Made, string, error) {
	if err := f.call("Account"); err != nil {
		return Made{}, "", err
	}
	if f.account {
		return Made{}, f.person, nil
	}
	f.account = true
	return Made{Account: true, Group: true}, "", nil
}

func (f *fakeSys) RemoveAccount(made Made) error {
	if err := f.call("RemoveAccount"); err != nil {
		return err
	}
	if made.Account {
		f.account = false
	}
	return nil
}

func (f *fakeSys) give(what, dir, owner string, mode fs.FileMode) error {
	if err := f.call(what, dir); err != nil {
		return err
	}
	if owner == ourAccount && !f.account {
		return errors.New("there is no account hops")
	}
	real, err := realFolder(dir)
	if err != nil {
		return err
	}
	f.owners[dir] = owner
	return os.Chmod(real, mode)
}

func (f *fakeSys) Own(dir string) error     { return f.give("Own", dir, ourAccount, 0o750) }
func (f *fakeSys) Private(dir string) error { return f.give("Private", dir, "root", 0o700) }

// Owners and GiveBack keep to the folder itself: run_test.go's computer has owners for everything in it.
func (f *fakeSys) Owners(dir string, alone bool) (Owners, error) {
	if err := f.call("Owners", dir); err != nil {
		return Owners{}, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return Owners{}, couldnt("find out whose is", dir, err)
	}
	return Owners{Mode: info.Mode().Perm(), Alone: alone}, nil
}

func (f *fakeSys) GiveBack(dir string, was Owners) error {
	return f.give("GiveBack", dir, "root", was.Mode)
}

func (f *fakeSys) Label(path string) error {
	if err := f.call("Label", path); err != nil {
		return err
	}
	if _, err := os.Lstat(path); err != nil {
		return couldnt("find", path, err)
	}
	return nil
}

func (f *fakeSys) Stop(old hopsfind.Install) error {
	name := old.Service
	if old.Kind == hopsfind.ByHand {
		name = strconv.Itoa(old.PID)
	}
	if err := f.call("Stop", name); err != nil {
		return err
	}
	if err := refuseStop(Linux, old, slices.Collect(maps.Values(f.byHand))); err != nil {
		return err
	}
	if units := f.starts[name]; len(units) > 0 {
		return &StartedAgainBy{Service: name, Units: units}
	}
	if f.wontStop[name] {
		return &StillRunning{HOPS: old}
	}
	if old.Kind == hopsfind.ByHand {
		delete(f.byHand, old.PID)
	} else {
		f.service(name).Running = false
	}
	return nil
}

func (f *fakeSys) StartOld(old hopsfind.Install) (bool, error) {
	if err := stoppable(old); err != nil {
		return false, err
	}
	if old.Kind == hopsfind.ByHand {
		return true, f.call("StartOld")
	}
	return false, f.Start(old.Service)
}

func (f *fakeSys) SetBoot(service string, on bool) error {
	if err := f.call("SetBoot", service, strconv.FormatBool(on)); err != nil {
		return err
	}
	if err := f.hasUnit(service); err != nil {
		return err
	}
	f.service(service).Boot = on
	return nil
}

func (f *fakeSys) MoveUnit(from, to string) error {
	if err := f.call("MoveUnit", from, to); err != nil {
		return err
	}
	return moveUnitFiles(from, to)
}

func (f *fakeSys) UnitHere() (UnitOptions, error) { return f.here, f.call("UnitHere") }

func (f *fakeSys) WriteUnit(text string) error {
	if err := f.call("WriteUnit"); err != nil {
		return err
	}
	return writeUnitFile(f.layout.Unit(), text)
}

func (f *fakeSys) Start(service string) error {
	if err := f.call("Start", service); err != nil {
		return err
	}
	if err := f.hasUnit(service); err != nil {
		return err
	}
	f.service(service).Running = true
	return nil
}

func (f *fakeSys) Running(service string) (bool, error) {
	return f.service(service).Running, f.call("Running", service)
}

func (f *fakeSys) PortHolder(port int) (string, error) {
	return f.ports[port], f.call("PortHolder", strconv.Itoa(port))
}

func (f *fakeSys) Holds(pid, port int) (bool, error) {
	return f.holds[pid] == port, f.call("Holds", strconv.Itoa(pid), strconv.Itoa(port))
}

// Listens: a port that no other program has is the running service's own.
func (f *fakeSys) Listens(service string, port int) (bool, error) {
	return f.ports[port] == "" && f.service(service).Running, f.call("Listens", service, strconv.Itoa(port))
}

func (f *fakeSys) Health(host string, port int) (Health, error) {
	if err := f.call("Health", host, strconv.Itoa(port)); err != nil {
		return Health{}, err
	}
	if f.health == nil {
		return Health{}, errors.New("nothing answers")
	}
	return f.health(host, port)
}

func (f *fakeSys) Log(string, time.Time) string { return f.log }
func (f *fakeSys) Now() time.Time               { return f.clock }
func (f *fakeSys) Sleep(d time.Duration) {
	f.clock = f.clock.Add(d)
	if f.tick != nil {
		f.tick()
	}
}

// The steps are tested against the fake, so it mustn't stop or start what the real one refuses to.
func TestFakeSys_Refuses(t *testing.T) {
	f := newFakeSys(t)
	must(t, os.WriteFile(f.unitFile("hops"), nil, 0o600))
	good := hopsfind.Install{Kind: hopsfind.SystemService, Service: "hops.service", DataDir: "/home/sam/HOPS/data"}
	f.service("hops").Running = true
	for name, change := range map[string]func(*hopsfind.Install){
		"container":            func(in *hopsfind.Install) { in.Kind = hopsfind.InContainer },
		"started by a service": func(in *hopsfind.Install) { in.Kind, in.StartedBy = hopsfind.ByHand, "cron.service" },
		"unknown data folder":  func(in *hopsfind.Install) { in.DataDir = "" },
	} {
		in := good
		change(&in)
		if err := f.Stop(in); err == nil || !f.service("hops").Running {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := f.StartOld(in); err == nil && in.DataDir != "" {
			t.Errorf("%s: started", name)
		}
	}
	f.byHand[5000] = hopsfind.Install{Kind: hopsfind.ByHand, PID: 5000, DataDir: good.DataDir}
	var other *StillRunning
	if err := f.Stop(good); !errors.As(err, &other) || !other.Other || other.HOPS.PID != 5000 || !f.service("hops").Running {
		t.Errorf("another HOPS on its data: %v", err)
	}
	must(t, f.Stop(f.byHand[5000]))
	f.starts["hops.service"] = []string{"hops.timer"}
	var again *StartedAgainBy
	if err := f.Stop(good); !errors.As(err, &again) || !f.service("hops").Running {
		t.Errorf("a timer: %v", err)
	}
	f.starts = nil
	must(t, f.Stop(good))
	if f.service("hops").Running {
		t.Error("it wasn't stopped")
	}
}

// saysNot checks that an error doesn't tell of something that didn't happen.
func saysNot(t *testing.T, err error, words ...string) {
	t.Helper()
	for _, w := range words {
		if strings.Contains(err.Error(), w) {
			t.Errorf("%q is in: %v", w, err)
		}
	}
}
