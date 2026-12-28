//go:build !windows

package selfinstall

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
	if err := closeLogs(w.layout, w, dir); err == nil || !strings.Contains(err.Error(), "belongs to an ordinary account") || w.rights[dir] != ofSamsFolder {
		t.Errorf("sam's own folder: %v, %s", err, w.rights[dir])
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
