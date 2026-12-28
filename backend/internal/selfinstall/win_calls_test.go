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

// The folder of the logs is closed to ordinary accounts before anything is written in it, and one that such an account made is refused.
func TestCloseLogs(t *testing.T) {
	w := newPretendWindows(t)
	dir := filepath.Dir(w.layout.LogFile())
	closed := func(what string) {
		t.Helper()
		r, err := readRights(w.text(dir))
		must(t, err)
		if others := r.letIn(^uint32(0), theSystem, theAdmins, ofService); len(others) > 0 || !r.protected {
			t.Errorf("%s: %q can open it: %s", what, others, w.text(dir))
		}
	}
	must(t, closeLogs(w.layout, w, dir))
	closed("there already")
	w.rights[dir] = ofDataDir
	must(t, closeLogs(w.layout, w, dir))
	closed("there, and open")
	must(t, os.Remove(dir))
	delete(w.rights, dir)
	must(t, closeLogs(w.layout, w, dir))
	closed("new")

	w.rights[dir] = ofSamsFolder
	if err := closeLogs(w.layout, w, dir); err == nil || !strings.Contains(err.Error(), `belongs to the account "sam", and not to the administrators`) || w.rights[dir] != ofSamsFolder {
		t.Errorf("sam's own folder: %v, %s", err, w.rights[dir])
	} else {
		screen := (&Command{Layout: w.layout, Version: "3.2.0"}).noLog(couldnt("make the folder", dir, err))
		saysAll(t, "the screen", w.asOnWindows(screen), "HOPS 3.2.0 wasn't installed. Nothing was changed.", `"C:\ProgramData\HOPS logs" belongs to the account "sam", and not to the administrators`,
			`1. Give it to the administrators: icacls 'C:\ProgramData\HOPS logs' /setowner '*S-1-5-32-544' /T /C /Q 2. Run this command again: irm https://`)
	}
	must(t, os.Remove(dir))
	must(t, os.Symlink(w.layout.at("/Users/sam"), dir))
	if err := closeLogs(w.layout, w, dir); err == nil || w.rights[w.layout.at("/Users/sam")] != ofSamsFolder {
		t.Errorf("a link: %v", err)
	}
	w.fail = failing("MakeFolder", denied)
	if err := closeLogs(w.layout, w, dir); !errors.Is(err, winDenied) {
		t.Errorf("it can't be made: %v", err)
	}
}

// What can't be found out is an error with its reason, never "none", "not running" or "free".
func TestWinSys_NeverNone(t *testing.T) {
	r := newWinRun(t, "installed")
	s := r.sys()
	for what, c := range map[string]struct {
		call string
		do   func() error
	}{
		"running":     {"Service", func() error { _, err := s.Running("HOPSServer"); return err }},
		"holder":      {"Listeners", func() error { _, err := s.PortHolder(8080); return err }},
		"holds":       {"Listeners", func() error { _, err := s.Holds(4242, 8080); return err }},
		"listens":     {"Listeners", func() error { _, err := s.Listens("HOPSServer", 8080); return err }},
		"whose it is": {"Service", func() error { _, err := s.Listens("HOPSServer", 8080); return err }},
		"homes":       {"Homes", func() error { _, err := s.Homes(); return err }},
		"rights":      {"Rights", func() error { _, err := s.Owners(r.layout.Data(), true); return err }},
		"stop":        {"Look", func() error { return s.Stop(*r.plan.Old) }},
	} {
		r.fail = failing(c.call, denied)
		if err := c.do(); err == nil || !strings.Contains(err.Error(), "ouldn't ") || !strings.Contains(err.Error(), "this computer doesn't allow it") {
			t.Errorf("%s: %v", what, err)
		}
	}
	r.fail = nil
	if runs, err := s.Running("not there"); runs || err != nil {
		t.Errorf("a service that isn't there: %v, %v", runs, err)
	}
	if holder, err := s.PortHolder(81); holder != "" || err != nil {
		t.Errorf("a free port: %q, %v", holder, err)
	}
	r.fail = failing("ProgramName", denied)
	if holder, err := s.PortHolder(8080); err != nil || holder != "process 4242, whose name Windows doesn't tell" {
		t.Errorf("without its name: %q, %v", holder, err)
	}
	r.fail, r.ports = nil, []listener{{80, 4}}
	if holder, _ := s.PortHolder(80); !strings.HasPrefix(holder, "Windows itself (process 4)") {
		t.Errorf("Windows's own: %q", holder)
	}
}

// Without Windows's list of programs there is no telling whether a HOPS runs.
func TestLookOnce(t *testing.T) {
	list := func(err error) hopsfind.Search {
		return hopsfind.Search{SelfPID: 1, Jobs: func() ([]hopsfind.Job, []string, error) { return nil, nil, nil },
			Running: func() ([]hopsfind.Proc, []string, error) { return []hopsfind.Proc{{PID: 1}}, nil, err }}
	}
	if _, err := lookOnce(list(denied)); !errors.Is(err, winDenied) {
		t.Errorf("%v", err)
	}
	if res, err := lookOnce(list(nil)); err != nil || len(res.Blocked) > 0 {
		t.Errorf("%v, %q", err, res.Blocked)
	}
}

// Windows has a service in its list whether it runs or not. A HOPS that is stopped isn't running; one that didn't end is, and is said with its
// number.
func TestWinSys_StoppedIsNotRunning(t *testing.T) {
	for _, before := range []string{"installed", "NSSM's service"} {
		r := newWinRun(t, before)
		s, old := r.sys(), *r.plan.Old
		if err := s.Stop(old); err != nil {
			t.Errorf("%s: it has stopped, and yet: %v", before, err)
		}
		if res, err := s.look(); err != nil || len(res.Installs) != 0 {
			t.Errorf("%s: it is stopped, and found running: %+v, %v", before, res.Installs, err)
		}
		r.sleep(time.Minute)
		if byService := r.search().Installs(""); len(byService.Installs) != 1 || byService.Installs[0].PID != 0 {
			t.Errorf("%s: a service that is stopped is no longer in Windows's list, so this proves nothing: %+v", before, byService.Installs)
		}

		r = newWinRun(t, before)
		s, old = r.sys(), *r.plan.Old
		r.after = func(string) { r.programs[old.PID].ends = time.Time{} } // it goes on, whatever its service says
		still := (*StillRunning)(nil)
		if err := s.Stop(old); !errors.As(err, &still) || still.HOPS.PID != old.PID || !strings.Contains(err.Error(), "it is still running: process 4242") {
			t.Errorf("%s: it still runs, and yet: %v", before, err)
		}
	}
}

// Windows takes no stop from a service that is still starting. Only the program that this run put in place is ended for that: anybody else's
// gets its time, and the screen says what is waited for.
func TestWinSys_StopsOneThatStillStarts(t *testing.T) {
	const waiting = "Waiting until HOPS has started: Windows can't stop it before that. This can take up to 5 minutes."
	ours := func(r *winRun, putInPlace bool) (*winSys, *[]string, hopsfind.Install) {
		s := r.sys()
		said := []string{}
		s.tell = func(p prose) { said = append(said, string(p)) }
		put(r.t, r.layout.ProgramDir(), "hops.exe", "HOPS 3.2.0", 0o755, longAgo)
		if putInPlace {
			must(r.t, s.Label(r.layout.Program()))
		}
		r.turnedOff("HOPSServer")
		r.hangs = true
		must(r.t, s.Start("HOPSServer"))
		if at := r.services["HOPSServer"]; at.state != svcStarting {
			r.t.Fatalf("it is %+v", at)
		}
		return s, &said, hopsfind.Install{Program: r.layout.Program(), DataDir: r.layout.Data(), Service: "HOPSServer", Kind: hopsfind.SystemService}
	}

	r := newWinRun(t, "installed")
	s, said, new := ours(r, true)
	began := r.clock
	if err := s.Stop(new); err != nil || r.services["HOPSServer"].state != svcStopped || r.clock.Sub(began) > winWatch+5*time.Second {
		t.Errorf("the new one: %v after %v, %+v", err, r.clock.Sub(began), r.services["HOPSServer"])
	}
	if len(*said) != 0 {
		t.Errorf("nothing was waited for, and yet: %q", *said)
	}

	r = newWinRun(t, "installed")
	s, _, new = ours(r, true)
	r.fail = failing("End", denied)
	pid := r.services["HOPSServer"].pid
	err := s.Stop(new)
	if err == nil {
		t.Fatal("it couldn't be ended, and nothing is said")
	}
	saysAll(t, "not ended", err.Error(), fmt.Sprintf("couldn't end the new HOPS, which is still starting (process %d): this computer doesn't allow it. To end it, type Stop-Process -Id %[1]d -Force", pid))

	r = newWinRun(t, "installed")
	s, said, new = ours(r, false)
	pid = r.services["HOPSServer"].pid
	still := (*StillRunning)(nil)
	if err := s.Stop(new); !errors.As(err, &still) || still.HOPS.PID != pid {
		t.Errorf("one that was there before: %v", err)
	}
	if !slices.Equal(*said, []string{waiting}) || slices.ContainsFunc(r.calls, func(c string) bool { return strings.HasPrefix(c, "End") }) {
		t.Errorf("one that was there before: said %q, calls %q", *said, r.calls)
	}
}

// A process number is only shown when there is one.
func TestStillRunning_WithoutItsNumber(t *testing.T) {
	for _, on := range []System{Linux, Mac, Windows} {
		for _, again := range []bool{false, true} {
			still := &StillRunning{On: on, HOPS: hopsfind.Install{Program: "/opt/hops/hops", Service: "hops", Kind: hopsfind.SystemService}, Again: again}
			if text := still.Error() + still.again(); strings.Contains(text, "process") || !strings.Contains(text, `: "/opt/hops/hops"`) {
				t.Errorf("%v: %s", on, text)
			}
		}
	}
}

// The log of a HOPS that didn't work is what it wrote since it was started, after how Windows says that its service is.
func TestWinSys_Log(t *testing.T) {
	r := newWinRun(t, "installed")
	s, file := r.sys(), r.layout.ServiceLog()
	put(t, filepath.Dir(file), filepath.Base(file), "of long ago\n", 0o600, longAgo)
	r.services["HOPSServer"].state = svcStopped
	must(t, s.Start("HOPSServer"))
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o600)
	must(t, err)
	info, err := f.Stat()
	must(t, err)
	s.logAt = info.Size()
	_, err = f.WriteString("it is broken\n")
	must(t, errors.Join(err, f.Close()))
	if text := s.Log("HOPSServer", time.Time{}); !strings.HasSuffix(text, "is running.\n\nit is broken") || strings.Contains(text, "long ago") {
		t.Errorf("%q", text)
	}
	must(t, os.Remove(file))
	r.fail = failing("Service", denied)
	if text := s.Log("HOPSServer", time.Time{}); !strings.Contains(text, "this computer doesn't allow it") || !strings.Contains(text, "HOPS wrote nothing") {
		t.Errorf("%q", text)
	}
}

// A service that has our name and starts something else is never changed or removed.
func TestWinSys_AnothersService(t *testing.T) {
	r := newWinRun(t, "nothing")
	theirs := winUnit{"HOPSServer", "Theirs", "LocalSystem", `C:\theirs\it.exe`}
	r.services["HOPSServer"] = &pretendService{unit: theirs, start: bootStart, state: svcStopped}
	r.run()
	if s := r.services["HOPSServer"]; r.out.OK || s == nil || s.unit != theirs || s.state != svcStopped || s.start != bootStart {
		t.Errorf("OK %v, the service %+v\n%s", r.out.OK, s, r.out.Text)
	}
	saysAll(t, "it", r.out.Text, "There is already a service called", "that isn't HOPS's")
	if _, err := os.Stat(r.layout.Unit()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("service.txt: %v", err)
	}
}
