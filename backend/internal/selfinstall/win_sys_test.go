//go:build !windows

// These pretend to be Windows with the files of another system: on Windows itself its own rights would be in the way.

package selfinstall

import (
	"cmp"
	"context"
	"errors"
	"fmt"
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

const (
	samsNumber   = "S-1-5-21-1-2-3-1001"
	ofProgramDir = "O:SYD:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)" // C:\Program Files, in short
	ofDataDir    = "O:SYD:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;CI;DCLCRPCR;;;BU)(A;OICI;0x1200a9;;;BU)"
	ofSamsFolder = "O:" + samsNumber + "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + samsNumber + ")"
)

// pretendWindows is a Windows computer as far as winSys can tell: real files under layout.Root, and services, rights, programs and the
// firewall that are only remembered. The real winSys runs on it.
type pretendWindows struct {
	t      *testing.T
	layout Layout
	clock  time.Time
	calls  []string
	fail   func(call string) error // asked before each call that can fail, and its error is the call's

	services map[string]*pretendService
	programs map[int]*pretendProgram // running
	rights   map[string]string
	ruled    bool // the firewall has HOPS's rule
	ports    []listener
	nextPID  int
	works    bool // HOPS 3.2.0, when it runs
	hangs    bool // HOPS 3.2.0 goes on starting for ever
	restarts int  // how often Windows started a service again by itself
	notes    []string
	onSleep  func()
	after    func(call string) // what happens right after a call
	unread   error             // why Windows doesn't give the list of running programs
	shut     bool              // one of Windows's own programs can't be looked into before SeeAll
	started  int               // how often HOPSServer was started
}

type pretendService struct {
	unit  winUnit
	start uint32
	again bool // Windows starts it again when it fails
	state uint32
	exit  uint32
	pid   int // of the service, which for NSSM's is nssm.exe
	nssm  *hopsfind.Install
	due   time.Time // when Windows starts it again by itself; zero: it won't
	going bool      // it was deleted, but a window still shows it
}

type pretendProgram struct {
	in    hopsfind.Install // HOPS, if DataDir isn't ""
	name  string
	ends  time.Time // when it has ended by itself; zero: it doesn't
	child bool
}

func newPretendWindows(t *testing.T) *pretendWindows {
	t.Helper()
	w := &pretendWindows{t: t, layout: Layout{Root: tempDir(t), On: Windows}, clock: time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC), works: true, nextPID: 5000,
		services: map[string]*pretendService{}, programs: map[int]*pretendProgram{4: {name: "System"}}, rights: map[string]string{}}
	for dir, text := range map[string]string{"/Program Files": ofProgramDir, "/ProgramData": ofDataDir, "/Users/sam": ofSamsFolder, "/here": ofSamsFolder, "": ofDataDir} {
		must(t, os.MkdirAll(w.layout.at(dir), 0o755))
		w.rights[w.layout.at(dir)] = text
	}
	put(t, w.layout.Root, "here/hops.exe", "HOPS 3.2.0", 0o755, longAgo)
	must(t, os.Mkdir(filepath.Dir(w.layout.LogFile()), 0o700)) // startLog's work
	w.rights[filepath.Dir(w.layout.LogFile())] = sharedWith(ofService).top
	return w
}

// sys is the computer for the steps. What is made, renamed and removed keeps its rights, as on a disk of Windows.
func (w *pretendWindows) sys() *winSys {
	s := newWinSys(w.layout, w, func(n string) { w.notes = append(w.notes, n) })
	s.now, s.sleep = func() time.Time { return w.clock }, w.sleep
	s.health = w.health
	for _, one := range []struct {
		change *func(string) error
		name   string
	}{{&do.RemoveAll, "remove "}, {&do.Remove, "remove "}} {
		real := *one.change
		*one.change = func(path string) error {
			if err := w.call(one.name + path); err != nil {
				return err
			}
			return real(path)
		}
	}
	rename, create := do.Rename, do.Create
	do.Rename = func(from, to string) error {
		if err := w.call("rename " + from + " to " + to); err != nil {
			return err
		}
		w.settle(from)
		if err := rename(from, to); err != nil {
			return err
		}
		moved := map[string]string{}
		for path, text := range w.rights {
			if path == from || strings.HasPrefix(path, from+"/") {
				moved[to+strings.TrimPrefix(path, from)] = text
				delete(w.rights, path)
			}
		}
		for path, text := range moved {
			w.rights[path] = text
		}
		return nil
	}
	do.Create = func(file string) (*os.File, error) {
		if err := w.call("create " + file); err != nil {
			return nil, err
		}
		delete(w.rights, file)
		w.text(file)
		return create(file)
	}
	s.takeOver()
	return s
}

func (w *pretendWindows) call(name string) error {
	if w.after != nil && len(w.calls) > 0 {
		w.after(w.calls[len(w.calls)-1])
	}
	w.calls = append(w.calls, name)
	if w.fail != nil {
		return w.fail(name)
	}
	return nil
}

func (w *pretendWindows) sleep(d time.Duration) {
	w.clock = w.clock.Add(d)
	w.happen()
	if w.onSleep != nil {
		w.onSleep()
	}
}

// happen is what went on meanwhile: programs that ended, and services that Windows starts again.
func (w *pretendWindows) happen() {
	for pid, p := range w.programs {
		if !p.ends.IsZero() && !w.clock.Before(p.ends) {
			delete(w.programs, pid)
		}
	}
	for _, s := range w.services {
		if !s.due.IsZero() && !w.clock.Before(s.due) && s.start != neverStart {
			s.due = time.Time{}
			w.restarts++
			w.begin(s)
		}
	}
}

// text is who may do what with a file or folder: what it was given, or what it got from its folder when it was made.
func (w *pretendWindows) text(path string) string {
	if text, ok := w.rights[path]; ok {
		return text
	}
	if !strings.HasPrefix(path, w.layout.Root+"/") {
		panic(path + " isn't on this computer")
	}
	above, err := readRights(w.text(filepath.Dir(path)))
	must(w.t, err)
	all := []grant{}
	for _, l := range above.lets {
		if l.who == theUsers && l.may == rightCodes["DC"]|rightCodes["LC"]|rightCodes["RP"]|rightCodes["CR"] {
			continue // for folders only
		}
		all = append(all, grant{l.who, fmt.Sprintf("0x%x", l.may)})
	}
	flags := "ID"
	if info, err := os.Lstat(path); err == nil && info.IsDir() {
		flags = "OICIID"
	}
	text := "O:BAD:AI"
	for _, g := range all {
		text += "(A;" + flags + ";" + g.may + ";;;" + g.who + ")"
	}
	w.rights[path] = text
	return text
}

// settle notes the rights of everything in a folder.
func (w *pretendWindows) settle(dir string) {
	must(w.t, filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err == nil {
			w.text(path)
		}
		return err
	}))
}

// ---- what winSys asks for ----

func (w *pretendWindows) Admin() bool { return true }
func (w *pretendWindows) Homes() ([]string, error) {
	return []string{w.layout.at("/Users/sam")}, w.call("Homes")
}

// Look finds what the real one does, in the same lists: a service that is stopped is in them too.
func (w *pretendWindows) Look() (hopsfind.Result, error) {
	if err := w.call("Look"); err != nil {
		return hopsfind.Result{}, err
	}
	return lookOnce(w.lists())
}

// found is every HOPS that runs.
func (w *pretendWindows) found() (res hopsfind.Result) {
	for pid, p := range w.programs {
		if p.in.DataDir == "" {
			continue
		}
		in := p.in
		in.PID = pid
		res.Installs = append(res.Installs, in)
	}
	slices.SortFunc(res.Installs, func(a, b hopsfind.Install) int { return cmp.Compare(a.PID, b.PID) })
	return res
}

func (w *pretendWindows) health(string, int) (Health, error) {
	if err := w.call("Health"); err != nil {
		return Health{}, err
	}
	s := w.services["HOPSServer"]
	if s == nil || s.state != svcRunning {
		s = w.services["HOPS"]
	}
	if s == nil || s.state != svcRunning {
		for _, p := range w.programs {
			if p.in.Kind == hopsfind.ByHand && p.in.DataDir != "" && len(w.ports) > 0 {
				return Health{Status: "ok", Version: strings.TrimPrefix(w.versionOf(`"`+p.in.Program+`"`), "HOPS ")}, nil
			}
		}
		return Health{}, errors.New("nothing answers")
	}
	program := s.unit.Line
	if s.nssm != nil {
		program = s.nssm.Program
	}
	return Health{Status: "ok", Version: strings.TrimPrefix(w.versionOf(program), "HOPS ")}, nil
}

func (w *pretendWindows) versionOf(line string) string {
	program, _, _ := strings.Cut(strings.TrimPrefix(line, `"`), `"`)
	b, _ := os.ReadFile(program)
	return string(b)
}

func (w *pretendWindows) SeeAll() error {
	err := w.call("SeeAll")
	w.shut = w.shut && err != nil
	return err
}

func (w *pretendWindows) AccountName(number string) (string, error) {
	if err := w.call("AccountName"); err != nil || number != samsNumber {
		return "", errors.Join(err, fs.ErrNotExist)
	}
	return "sam", nil
}

func (w *pretendWindows) Service(name string) (windowsState, error) {
	if err := w.call("Service " + name); err != nil {
		return windowsState{}, err
	}
	s := w.services[name]
	if s == nil {
		return windowsState{}, fs.ErrNotExist
	}
	return windowsState{State: s.state, PID: s.pid, Start: s.start, Line: s.unit.Line, Account: s.unit.Account, Shown: s.unit.Shown, Exit: s.exit, Going: s.going}, nil
}

func (w *pretendWindows) MakeService(u winUnit) error {
	if err := w.call("MakeService " + u.Name); err != nil {
		return err
	}
	if s := w.services[u.Name]; s != nil && s.going {
		return winGoesAway
	} else if s != nil {
		return syscall.Errno(1073)
	}
	w.services[u.Name] = &pretendService{unit: u, start: askedStart, state: svcStopped}
	return nil
}

func (w *pretendWindows) of(call, name string) (*pretendService, error) {
	if err := w.call(call + " " + name); err != nil {
		return nil, err
	}
	if s := w.services[name]; s != nil && s.going {
		return nil, winGoesAway
	} else if s != nil {
		return s, nil
	}
	return nil, fs.ErrNotExist
}

func (w *pretendWindows) ChangeService(u winUnit) error {
	s, err := w.of("ChangeService", u.Name)
	if err == nil {
		s.unit = u
	}
	return err
}

func (w *pretendWindows) DeleteService(name string) error {
	s, err := w.of("DeleteService", name)
	if err == nil && s.state != svcStopped {
		w.t.Errorf("the service %s was deleted while it ran", name)
	}
	if err == nil {
		delete(w.services, name)
	}
	return err
}

func (w *pretendWindows) StartType(name string, to uint32) error {
	s, err := w.of(fmt.Sprint("StartType ", to), name)
	if err == nil {
		s.start = to
	}
	return err
}

func (w *pretendWindows) StartAgain(name string, on bool) error {
	s, err := w.of(fmt.Sprint("StartAgain ", on), name)
	if err == nil {
		s.again = on
	}
	return err
}

func (w *pretendWindows) StartService(name string) error {
	s, err := w.of("StartService", name)
	switch {
	case err != nil:
		return err
	case s.start == neverStart:
		return winServiceDisabled
	case s.state == svcRunning:
		return syscall.Errno(1056)
	}
	if name == "HOPSServer" {
		w.started++
	}
	return w.begin(s)
}

// begin starts a service: HOPS can only run when its account may run the program and change the data.
func (w *pretendWindows) begin(s *pretendService) error {
	w.nextPID++
	in := hopsfind.Install{Service: s.unit.Name, Kind: hopsfind.SystemService}
	if s.nssm != nil {
		in = *s.nssm
	} else {
		words := strings.Split(s.unit.Line, `"`)
		in.Program, in.DataDir = words[1], strings.TrimPrefix(cmp.Or(at(words, 3), at(words, 2)), " --data ")
		if in.Program != w.layout.Program() || in.DataDir == "" {
			w.t.Fatalf("the service starts %q", s.unit.Line)
		}
		for path, may := range map[string]uint32{in.Program: 0x20, in.DataDir: 0x2, filepath.Join(in.DataDir, database): 0x2, filepath.Dir(w.layout.LogFile()): 0x2} {
			r, err := readRights(w.text(path))
			must(w.t, err)
			if others := r.letIn(may); isThere(path) && !slices.Contains(others, theUsers) && !slices.Contains(others, ofService) {
				w.t.Errorf("the service can't use %s: %s", path, w.text(path))
				return winDenied
			}
		}
		put(w.t, filepath.Dir(w.layout.ServiceLog()), filepath.Base(w.layout.ServiceLog()), "HOPS wrote this\n", 0o600, longAgo)
	}
	version := w.versionOf(`"` + in.Program + `"`)
	if version == "HOPS 3.2.0" { // it changes its data at once
		put(w.t, in.DataDir, database, "data of 3.2.0", 0o600, longAgo)
		put(w.t, in.DataDir, "backups/new.gz", "a backup", 0o600, longAgo)
		if !w.works {
			s.state, s.exit = svcStopped, 1067
			if s.again { // it is planned now, and turning that off doesn't take it back
				s.due = w.clock.Add(5 * time.Second)
			}
			return nil
		}
	}
	s.state, s.pid, s.exit = svcRunning, w.nextPID, 0
	if version == "HOPS 3.2.0" && w.hangs {
		s.state = svcStarting
	}
	if s.nssm != nil {
		w.programs[s.pid] = &pretendProgram{name: "nssm.exe"}
		w.nextPID++
	}
	w.programs[w.nextPID] = &pretendProgram{name: filepath.Base(in.Program), in: in}
	if s.state == svcRunning {
		w.ports = []listener{{8080, w.nextPID}}
	}
	return nil
}

func at(all []string, i int) string {
	if i < len(all) {
		return all[i]
	}
	return ""
}

// StopService: the service says that it has stopped a moment before its program has ended.
func (w *pretendWindows) StopService(name string) error {
	s, err := w.of("StopService", name)
	switch {
	case err != nil:
		return err
	case s.state == svcStopped:
		return syscall.Errno(1062)
	case s.state == svcStarting:
		return syscall.Errno(1061) // Windows takes no stop from it
	}
	s.state, s.pid = svcStopped, 0
	for _, p := range w.programs {
		if p.in.Service == name {
			p.ends = w.clock.Add(2 * time.Second)
		}
	}
	w.ports = nil
	return nil
}

func (w *pretendWindows) Rights(path string) (string, error) {
	if err := w.call("Rights " + path); err != nil {
		return "", err
	}
	if !isThere(path) {
		return "", winNoFile
	}
	return w.text(path), nil
}

func (w *pretendWindows) SetRights(path, text string) error {
	if err := w.call("SetRights " + path); err != nil {
		return err
	}
	w.rights[path] = strings.Replace(text, "AR", "", 1)
	return nil
}

func (w *pretendWindows) MakeFolder(dir, text string) error {
	if err := w.call("MakeFolder " + dir); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	delete(w.rights, dir)
	if text != "" {
		w.rights[dir] = text
	}
	w.text(dir)
	return nil
}

func (w *pretendWindows) Listeners() ([]listener, error) { return w.ports, w.call("Listeners") }

func (w *pretendWindows) ProgramName(pid int) (string, error) {
	if err := w.call("ProgramName"); err != nil {
		return "", err
	}
	if p := w.programs[pid]; p != nil {
		return p.name, nil
	}
	return "", fs.ErrNotExist
}

func (w *pretendWindows) Hold(pid int) (heldProgram, error) {
	if err := w.call("Hold"); err != nil {
		return nil, err
	}
	if w.programs[pid] == nil {
		return nil, fs.ErrNotExist
	}
	return &pretendHeld{w, pid}, nil
}

type pretendHeld struct {
	w   *pretendWindows
	pid int
}

func (h *pretendHeld) Release() {}

// End: Windows then says that the program's service has stopped.
func (h *pretendHeld) End() error {
	if err := h.w.call(fmt.Sprint("End ", h.pid)); err != nil {
		return err
	}
	delete(h.w.programs, h.pid)
	for _, s := range h.w.services {
		if s.pid == h.pid {
			s.state, s.pid, s.exit = svcStopped, 0, 1067
		}
	}
	return nil
}

func (h *pretendHeld) Wait(limit time.Duration) (bool, error) {
	if err := h.w.call("Wait"); err != nil {
		return false, err
	}
	for until := h.w.clock.Add(limit); h.w.clock.Before(until); h.w.sleep(time.Second) {
		if h.w.programs[h.pid] == nil {
			return true, nil
		}
	}
	return h.w.programs[h.pid] == nil, nil
}

func (w *pretendWindows) Netsh(words ...string) error {
	if err := w.call("Netsh " + words[2]); err != nil {
		return err
	}
	none := errors.New("netsh ended with the number 1")
	switch words[2] {
	case "add":
		w.ruled = true
	case "delete", "show":
		if !w.ruled {
			return none
		}
		w.ruled = words[2] == "show"
	}
	return nil
}

// ---- a run on it ----

type winRun struct {
	*pretendWindows
	plan    Plan
	options Options
	n, at   int   // the call that fails, 0 for none
	err     error // what it fails with
	cancel  int   // the call at which Ctrl+C is pressed, 0 for never
	out     Outcome
	said    []string
	program string // where the old one is
	held    string // the call that failed, which fails so many times more
	tries   int
	cutOff  bool // it ended in the middle of a call (errCut)
}

func (r *winRun) run() {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	disk := do
	before := r.fail
	defer func() {
		do, r.fail = disk, before // the next computer has another
		if at := recover(); at != nil {
			if err, ok := at.(error); !ok || !errors.Is(err, errCut) {
				panic(at)
			}
			r.cutOff = true
		}
	}()
	r.fail = func(call string) error {
		r.n++
		if r.n == r.cancel {
			stop()
		}
		for _, dir := range []string{Incoming(r.layout.Data()) + ".new", Incoming(r.layout.Data()), Incoming(Previous(r.layout.Data())) + ".new", Incoming(Previous(r.layout.Data())),
			filepath.Dir(r.layout.LogFile())} {
			if isThere(dir) {
				r.closed(call, dir)
			}
		}
		if s := r.services["HOPSServer"]; s != nil && (s.state == svcRunning || !s.due.IsZero()) && strings.HasPrefix(call, "re") && (strings.HasSuffix(call, " "+r.layout.Data()) || strings.Contains(call, " "+r.layout.Data()+" to ")) {
			r.t.Errorf("%s: Windows may start HOPS again while its data changes", call)
		}
		if r.n == r.at && errors.Is(r.err, errCut) {
			panic(errCut)
		}
		if r.n == r.at { // what is held stays so, however often it is tried now
			r.held, r.tries = call, holdTries-1
			return r.err
		}
		if r.tries--; r.tries >= 0 && call == r.held && strings.HasPrefix(call, "re") {
			return r.err
		}
		if before != nil {
			return before(call)
		}
		return nil
	}
	r.out = Run(ctx, r.sys(), r.layout, r.plan, With{Program: r.layout.at("/here/hops.exe"), Version: "3.2.0", FromVersion: "3.1.0", Ports: []int{8080}, Address: "192.0.2.4", Options: r.options},
		func(s string) { r.said = append(r.said, s) })
}

// guideHOPS is the HOPS of the guide for 3.1.0, in C:\hops.
func (r *winRun) guideHOPS() hopsfind.Install {
	old := r.layout.at("/hops")
	must(r.t, os.MkdirAll(old, 0o755))
	r.rights[old] = ofSamsFolder
	dataFolder(r.t, filepath.Join(old, "data"), "3.1.0")
	put(r.t, old, "hops-windows-amd64.exe", "HOPS 3.1.0", 0o755, longAgo)
	return hopsfind.Install{Program: filepath.Join(old, "hops-windows-amd64.exe"), Args: []string{"--data", filepath.Join(old, "data")}, Dir: old, DataDir: filepath.Join(old, "data"), PID: 4242}
}

// winBefore are the ways that a Windows computer is before.
var winBefore = map[string]func(r *winRun){
	"nothing": func(r *winRun) { r.plan = Plan{Action: FreshInstall} },
	"in a window, and other data in place": func(r *winRun) {
		in := r.guideHOPS()
		in.Kind = hopsfind.ByHand
		r.programs[in.PID] = &pretendProgram{name: "hops-windows-amd64.exe", in: in}
		r.ports = []listener{{8080, in.PID}}
		r.closesWindow(20 * time.Second)
		dataFolder(r.t, r.layout.Data(), "other")
		r.plan = Plan{Action: Move, Old: &in}
	},
	"NSSM's service": func(r *winRun) {
		in := r.guideHOPS()
		in.Kind, in.Service, in.Enabled = hopsfind.SystemService, "HOPS", true
		r.nssm(in)
		r.plan = Plan{Action: Move, Old: &in}
	},
	"NSSM's service that doesn't start with the computer": func(r *winRun) {
		in := r.guideHOPS()
		in.Kind, in.Service = hopsfind.SystemService, "HOPS"
		r.nssm(in)
		r.services["HOPS"].start = askedStart
		r.plan = Plan{Action: Move, Old: &in}
	},
	"data without a HOPS": func(r *winRun) {
		dataFolder(r.t, r.layout.Data(), "3.1.0")
		r.plan = Plan{Action: UseDataInPlace}
	},
	"installed": func(r *winRun) {
		dataFolder(r.t, r.layout.Data(), "3.1.0")
		put(r.t, r.layout.ProgramDir(), "hops.exe", "HOPS 3.1.0", 0o755, longAgo)
		text, err := winUnitText(r.layout, UnitOptions{Data: r.layout.Data()})
		must(r.t, err)
		put(r.t, r.layout.ProgramDir(), "service.txt", text, 0o644, longAgo)
		u, err := readWinUnit(text)
		must(r.t, err)
		r.settle(r.layout.at("/ProgramData"))
		for path := range r.rights { // as an install leaves it
			if info, err := os.Stat(path); err == nil && (path == r.layout.Data() || strings.HasPrefix(path, r.layout.Data()+"/")) {
				r.rights[path] = strings.Replace(pick(sharedWith(ofService), path == r.layout.Data(), info.IsDir()), "AR", "", 1)
			}
		}
		s := &pretendService{unit: u, start: bootStart, again: true, state: svcRunning, pid: 4242}
		r.services["HOPSServer"], r.ruled = s, true
		in := hopsfind.Install{Program: r.layout.Program(), Args: []string{"--data", r.layout.Data()}, DataDir: r.layout.Data(), PID: 4242, Service: "HOPSServer", Kind: hopsfind.SystemService, Enabled: true}
		r.programs[4242] = &pretendProgram{name: "hops.exe", in: in}
		r.ports = []listener{{8080, 4242}}
		r.plan = Plan{Action: UpgradeInPlace, Old: &in}
	},
}

func (r *winRun) nssm(in hopsfind.Install) {
	put(r.t, r.layout.at("/hops"), "nssm.exe", "NSSM", 0o755, longAgo)
	r.programs[4241] = &pretendProgram{name: "nssm.exe"}
	r.programs[in.PID] = &pretendProgram{name: "hops-windows-amd64.exe", in: in}
	r.services["HOPS"] = &pretendService{unit: winUnit{"HOPS", "HOPS", "LocalSystem", `"` + r.layout.at("/hops/nssm.exe") + `"`}, start: bootStart, state: svcRunning, pid: 4241, nssm: &in}
	r.ports = []listener{{8080, in.PID}}
}

// closesWindow: whoever sits there closes HOPS's window a while after being asked to.
func (r *winRun) closesWindow(after time.Duration) {
	was := r.clock
	r.onSleep = func() {
		if r.clock.Sub(was) >= after && r.programs[4242] != nil {
			delete(r.programs, 4242)
			r.ports = nil
		}
	}
}

func newWinRun(t *testing.T, before string) *winRun {
	t.Helper()
	quick(t)
	r := &winRun{pretendWindows: newPretendWindows(t), err: winDenied}
	winBefore[before](r)
	r.settle(r.layout.Root)
	return r
}

// is is all that can be seen of the computer, but for the logs, and for the time and the rights of what is made again.
func (r *winRun) is() map[string]string {
	r.settle(r.layout.Root)
	all := map[string]string{}
	for path, what := range withoutFolderTimes(snapshot(r.t, r.layout.Root)) {
		full := filepath.Join(r.layout.Root, path)
		if strings.HasPrefix(full, filepath.Dir(r.layout.LogFile())) || path == "." {
			continue
		}
		if full == r.layout.Unit() {
			b, err := os.ReadFile(full)
			must(r.t, err)
			what = string(b)
		}
		all[path] = what + " " + r.text(full)
	}
	for name, s := range r.services {
		all["service "+name] = fmt.Sprintf("%+v start %d again %v state %d", s.unit, s.start, s.again, s.state)
	}
	all["rule"] = fmt.Sprint(r.ruled)
	for _, in := range r.found().Installs {
		all["running "+in.Service] = in.Program
	}
	return all
}

// closed sees that nothing in a folder that the installer made can be opened by an ordinary account.
func (r *winRun) closed(what, dir string) {
	r.t.Helper()
	must(r.t, filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		about, err := readRights(r.text(path))
		must(r.t, err)
		if others := about.letIn(^uint32(0), theSystem, theAdmins, ofService); len(others) > 0 {
			r.t.Errorf("%s: %s can be opened by %q: %s", what, strings.TrimPrefix(path, r.layout.Root), others, r.text(path))
		}
		return nil
	}))
}

func TestWinRun_Works(t *testing.T) {
	for name := range winBefore {
		t.Run(name, func(t *testing.T) {
			r := newWinRun(t, name)
			if r.run(); !r.out.OK {
				t.Fatalf("%s", r.out.Text)
			}
			if b, err := os.ReadFile(r.layout.Program()); err != nil || string(b) != "HOPS 3.2.0" {
				t.Errorf("the program: %q, %v", b, err)
			}
			text, err := os.ReadFile(r.layout.Unit())
			must(t, err)
			u, err := readWinUnit(string(text))
			must(t, err)
			s := r.services["HOPSServer"]
			if s == nil || s.unit != u || s.start != bootStart || !s.again || s.state != svcRunning {
				t.Errorf("the service: %+v, and service.txt says %+v", s, u)
			}
			if !r.ruled {
				t.Error("the firewall doesn't let anybody in")
			}
			if old := r.services["HOPS"]; old != nil && (old.start == bootStart || old.state != svcStopped) {
				t.Errorf("the old service: %+v", old)
			}
			in, err := os.ReadDir(r.layout.at("/ProgramData"))
			must(t, err)
			for _, e := range in {
				r.closed("at the end", r.layout.at("/ProgramData/"+e.Name()))
			}
			if r.program, err = realFolder(r.layout.ProgramDir()); err != nil {
				t.Fatal(err)
			}
			about, err := readRights(r.text(r.layout.Program()))
			must(t, err)
			if others := about.letIn(changes, theSystem, theAdmins); len(others) > 0 {
				t.Errorf("the program can be changed by %q", others)
			}
		})
	}
}

// Whichever call fails, whatever Windows says to it, and when the new HOPS doesn't work or ends at once: everything is as it was, the rights on
// each file too, and nothing starts the new HOPS again meanwhile.
func TestWinRun_Undone(t *testing.T) {
	for name := range winBefore {
		for _, how := range []string{"fails", "Ctrl+C"} {
			t.Run(name+", "+how, func(t *testing.T) {
				for at := 0; ; at++ {
					if at > 3000 {
						t.Fatal("it never came to its end")
					}
					r := newWinRun(t, name)
					was := r.is()
					if r.works = at > 0; how == "fails" {
						r.at = at
					} else {
						r.cancel = at
					}
					r.run()
					if at > 0 && r.n < at { // there are no more
						if at < 40 {
							t.Errorf("only %d calls failed", at)
						}
						break
					}
					call := r.calls[max(0, min(at, len(r.calls))-1)]
					if r.out.OK { // the call was after the check, or its failure stops nothing
						continue
					}
					if again := strings.HasPrefix(name, "in a window") && r.programs[4242] == nil; again {
						if text := oneLine(r.out.Text); !strings.Contains(text, "only you can start it again") {
							t.Fatalf("call %d (%s): %s", at, call, text)
						}
						was["running "] = ""
						delete(was, "running ")
					}
					now := r.is()
					for path := range now {
						if strings.HasSuffix(path, "failed-start.log") {
							delete(now, path)
						}
					}
					for path, want := range was {
						if now[path] != want {
							t.Errorf("call %d (%s): %s is\n%q\nand was\n%q", at, call, path, now[path], want)
						}
					}
					for path := range now {
						if _, there := was[path]; !there {
							t.Errorf("call %d (%s): %s is left", at, call, path)
						}
					}
					if r.restarts > 0 && at > 0 {
						t.Errorf("call %d (%s): Windows started a service again", at, call)
					}
					if t.Failed() {
						t.Fatalf("%s\n%s", strings.Join(r.said, "\n"), r.out.Text)
					}
				}
			})
		}
	}
}
