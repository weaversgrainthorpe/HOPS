//go:build !windows

package selfinstall

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// errCut has the command end in the middle of a call, as when its window is closed.
var errCut = errors.New("the window was closed")

// search is how `hops install` finds what is on the pretended computer: by its lists of programs and services.
func (w *pretendWindows) search() hopsfind.Search {
	was := savedPort
	w.t.Cleanup(func() { savedPort = was })
	savedPort = func(dir string) (int, bool, error) {
		db, err := os.ReadFile(filepath.Join(dir, database))
		return 8080, string(db) == "data of 3.2.0", err
	}
	return w.lists()
}

// lists are the computer's lists of programs and services, as Windows gives them.
func (w *pretendWindows) lists() hopsfind.Search {
	return hopsfind.Search{Exe: w.layout.at("/here/hops.exe"), SelfPID: 99,
		IsHOPS: func(program string) (bool, error) {
			b, err := os.ReadFile(program)
			if errors.Is(err, fs.ErrNotExist) {
				return false, nil
			}
			return strings.HasPrefix(string(b), "HOPS "), err
		},
		Running: func() (all []hopsfind.Proc, _ []string, _ error) {
			if w.unread != nil {
				return nil, nil, w.unread
			}
			all = append(all, hopsfind.Proc{PID: 99, Name: "hops.exe", Exe: w.layout.at("/here/hops.exe"), Args: []string{"install"}})
			if w.shut {
				all = append(all, hopsfind.Proc{PID: 664, Name: "csrss.exe", Err: denied})
			}
			for pid, p := range w.programs {
				if p.in.Program == "" {
					continue
				}
				one := hopsfind.Proc{PID: pid, Name: p.name, Exe: p.in.Program, Args: p.in.Args, User: p.in.User}
				if len(one.Args) == 0 {
					one.Args = []string{"--data", p.in.DataDir}
				}
				if s := w.services[p.in.Service]; s != nil {
					if one.Parent = s.pid; s.nssm == nil {
						one.Parent = 0
					}
				}
				if s := w.services[p.in.StartedBy]; s != nil {
					one.Parent = s.pid
				}
				all = append(all, one)
			}
			return all, nil, nil
		},
		Jobs: func() (all []hopsfind.Job, _ []string, _ error) {
			for name, s := range w.services {
				if s.going && s.pid == 0 { // as the real list
					continue
				}
				j := hopsfind.Job{Name: name, Kind: hopsfind.SystemService, User: s.unit.Account, Enabled: s.start == bootStart, TurnedOff: s.start == neverStart, PID: s.pid}
				if s.nssm != nil {
					j.Program, j.Args, j.Dir, j.RunBy = s.nssm.Program, s.nssm.Args, s.nssm.Dir, strings.Trim(s.unit.Line, `"`)
				} else {
					words := strings.Split(s.unit.Line, `"`)
					j.Program, j.Args = words[1], []string{"--data", strings.TrimPrefix(at(words, 3)+at(words, 2), " --data ")}
				}
				all = append(all, j)
			}
			return all, nil, nil
		}}
}

// turnedOff is a service as a run that was cut off leaves it: stopped, and Windows won't start it.
func (w *pretendWindows) turnedOff(service string) {
	s := w.services[service]
	delete(w.programs, s.pid)
	s.start, s.again, s.state, s.pid, w.ports = neverStart, false, svcStopped, 0, nil
}

// restart is the computer that goes off and on: only a service that starts with it runs then.
func (w *pretendWindows) restart() {
	w.programs, w.ports = map[int]*pretendProgram{4: {name: "System"}}, nil
	for _, s := range w.services {
		s.state, s.pid, s.due = svcStopped, 0, time.Time{}
	}
	for _, s := range w.services {
		if s.start == bootStart {
			if err := w.begin(s); err != nil {
				w.t.Errorf("a service couldn't start with the computer: %v", err)
			}
		}
	}
}

// Windows ends a program within seconds when its window is closed. Whichever call it was at, the same command finds what that left, and
// carries on, says what to do, or has nothing to do; the data is never lost, open to others, or used by 2 copies of HOPS.
func TestWinRun_WindowClosedThenAgain(t *testing.T) {
	inLondon(t)
	for name := range winBefore {
		for _, off := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, the computer off: %v", name, off), func(t *testing.T) {
				var ends []string
				for at := 1; ; at++ {
					r := newWinRun(t, name)
					none, old := r.plan.Action == FreshInstall, r.plan.Old
					r.at, r.err = at, errCut
					if r.run(); !r.cutOff {
						break
					}
					r.at, r.onSleep = 0, nil
					call := r.calls[len(r.calls)-1]
					if off {
						r.restart()
					}
					if old != nil && old.Kind == hopsfind.ByHand && len(r.found().Installs) == 0 { // as the screen said, before the work began
						r.programs[4242] = &pretendProgram{name: "hops-windows-amd64.exe", in: *old}
						r.ports = []listener{{8080, 4242}}
					}
					end := r.typedAgain(none)
					if !slices.Contains(ends, end) {
						ends = append(ends, end)
						t.Logf("%d %s: %s", at, strings.ReplaceAll(call, r.layout.Root, ""), end)
					}
					if t.Failed() {
						t.Fatalf("closed at call %d: %s\n%s", at, call, r.out.Text)
					}
				}
				if len(ends) < 2 {
					t.Errorf("it always ended the same: %q", ends)
				}
			})
		}
	}
}

func (r *winRun) typedAgain(none bool) (how string) {
	r.t.Helper()
	r.sleep(time.Hour)
	for range 5 {
		disk := do
		facts, err := Gather(r.sys(), r.search(), r.layout, r.options, "3.2.0")
		do = disk
		if err != nil {
			r.t.Errorf("then %s: %v", how, err)
			return how
		}
		facts.HasTerminal = true
		r.plan = Decide(facts, r.options)
		how += string(r.plan.Action)
		switch {
		case r.plan.Action == Refuse && none && strings.Contains(r.plan.Refusal, "HOPS then starts as a new one."):
			return how
		case r.plan.Action == Choose && r.programs[4242] != nil: // the new one is there, off, and the old one runs: the new one is taken
			r.options.From = r.layout.Data()
			how += ", "
			continue
		case r.plan.Action == Refuse && r.programs[4242] != nil && strings.Contains(oneLine(r.plan.Refusal), "The new HOPS needs port 8080, which that one uses."): // the old one is stopped, as it says
			delete(r.programs, 4242)
			r.ports = nil
			how += ", "
			continue
		case r.plan.Action == Refuse || r.plan.Action == Choose:
			r.t.Errorf("then %s:\n%s", how, planText(r.plan))
			return how
		case r.plan.Action == FreshInstall && !none:
			r.t.Errorf("it would begin with nothing:\n%s", planText(r.plan))
		}
		if r.plan.Action != Nothing {
			if p := r.programs[4242]; p != nil && p.in.Kind == hopsfind.ByHand {
				r.closesWindow(20 * time.Second)
			}
			r.n = 0
			r.run()
		}
		if r.plan.Action != Nothing && r.out.Again {
			how += ", "
			continue
		}
		if r.plan.Action != Nothing && !r.out.OK {
			r.t.Errorf("then %s", how)
		}
		var runs []hopsfind.Install
		for _, in := range r.found().Installs {
			if in.DataDir != "" {
				runs = append(runs, in)
			}
		}
		if s := r.services["HOPSServer"]; s == nil || s.state != svcRunning || s.start != bootStart || !s.again || len(runs) != 1 {
			r.t.Errorf("then %s: the service is %+v, and these run: %+v", how, s, runs)
		}
		if !none && r.plan.Action != FreshInstall && !isThere(filepath.Join(r.layout.Data(), "3.1.0.txt")) {
			r.t.Errorf("then %s: the data isn't the old data", how)
		}
		in, err := os.ReadDir(r.layout.at("/ProgramData"))
		must(r.t, err)
		for _, e := range in {
			if isThere(r.layout.at("/ProgramData/" + e.Name() + "/other.txt")) {
				continue // it was there before, as open as it is now, and was only given another name
			}
			r.closed("at the end", r.layout.at("/ProgramData/"+e.Name()))
		}
		return how
	}
	return how + "without end"
}
