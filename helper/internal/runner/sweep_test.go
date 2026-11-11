package runner

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeProcs is a process table in memory. A signalled process dies unless
// it ignores that signal.
type fakeProcs struct {
	procs    map[int]ProcInfo
	ignore   map[int]syscall.Signal // pid -> a signal it survives
	boot     ProcTime
	bootErr  error
	groupErr error
	procErr  error // every Proc lookup fails
	sent     []string
}

func (f *fakeProcs) Proc(pid int) (ProcInfo, bool, error) {
	if f.procErr != nil {
		return ProcInfo{}, false, f.procErr
	}
	p, ok := f.procs[pid]
	return p, ok, nil
}
func (f *fakeProcs) Session() (int, error) { return 400, nil }
func (f *fakeProcs) Group(pgid int) ([]ProcInfo, error) {
	if f.groupErr != nil {
		return nil, f.groupErr
	}
	var out []ProcInfo
	for _, p := range f.procs {
		if p.Pgid == pgid {
			out = append(out, p)
		}
	}
	return out, nil
}
func (f *fakeProcs) Boot() (ProcTime, error) { return f.boot, f.bootErr }
func (f *fakeProcs) Signal(pid int, sig syscall.Signal) error {
	f.sent = append(f.sent, sig.String()+" "+itoa(pid))
	if _, ok := f.procs[pid]; !ok {
		return syscall.ESRCH
	}
	if f.ignore[pid] == sig || f.ignore[pid] == -1 {
		return nil
	}
	delete(f.procs, pid)
	return nil
}

func itoa(n int) string { return strconv.Itoa(n) }

var (
	boot0 = ProcTime{Sec: 1000}
	t100  = ProcTime{Sec: 1100, Usec: 5}
)

// A run left by a killed helper: script 500 (its group), its child 501,
// in session 400 (the dead helper), as uid 502.
func leftRun() (Record, *fakeProcs) {
	r := Record{RunID: "r1", Action: "backup", Pgid: 500, LeaderStart: t100, Sid: 400, UID: 502, Boot: boot0}
	f := &fakeProcs{boot: boot0, ignore: map[int]syscall.Signal{}, procs: map[int]ProcInfo{
		500: {Pid: 500, Pgid: 500, Sid: 400, UID: 502, Start: t100},
		501: {Pid: 501, Pgid: 500, Sid: 400, UID: 502, Start: ProcTime{Sec: 1101}},
		77:  {Pid: 77, Pgid: 77, Sid: 77, UID: 502, Start: ProcTime{Sec: 900}}, // something else of the account's
	}}
	return r, f
}

func ledgerWith(t *testing.T, recs ...Record) *Ledger {
	t.Helper()
	l, err := OpenLedger(filepath.Join(t.TempDir(), LedgerFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if err := l.Put(r); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

func noSleep(time.Duration) {}

func TestSweepStopsTheRunsProcesses(t *testing.T) {
	r, f := leftRun()
	l := ledgerWith(t, r)
	res := Sweep(l, f, nil, noSleep)
	if !reflect.DeepEqual(res.Stopped, []string{"backup"}) || len(res.Left) != 0 {
		t.Errorf("result %+v", res)
	}
	if _, ok := f.procs[500]; ok {
		t.Error("the script is still there")
	}
	if _, ok := f.procs[501]; ok {
		t.Error("its child is still there")
	}
	if _, ok := f.procs[77]; !ok {
		t.Error("another process was stopped")
	}
	for _, s := range f.sent {
		if !strings.HasSuffix(s, " 500") && !strings.HasSuffix(s, " 501") {
			t.Errorf("signalled %s", s)
		}
	}
	if len(l.Records()) != 0 {
		t.Errorf("record kept: %+v", l.Records())
	}
	if !strings.Contains(res.Text(), "stopped 1 script(s) the last helper left running: backup") {
		t.Errorf("text %q", res.Text())
	}
}

// A pid reused since by another process is never signalled: another
// session, an earlier or other start, another user, another group.
func TestSweepNeverTouchesAReusedPid(t *testing.T) {
	for name, p := range map[string]ProcInfo{
		"other start":    {Pid: 500, Pgid: 500, Sid: 400, UID: 502, Start: ProcTime{Sec: 1200}},
		"other session":  {Pid: 500, Pgid: 500, Sid: 650, UID: 502, Start: t100},
		"other user":     {Pid: 500, Pgid: 500, Sid: 400, UID: 0, Start: t100},
		"started before": {Pid: 503, Pgid: 500, Sid: 400, UID: 502, Start: ProcTime{Sec: 1099}},
	} {
		r, f := leftRun()
		delete(f.procs, 500)
		delete(f.procs, 501)
		f.procs[p.Pid] = p
		l := ledgerWith(t, r)
		res := Sweep(l, f, nil, noSleep)
		if len(f.sent) != 0 || len(res.Stopped) != 0 {
			t.Errorf("%s: signalled %q, result %+v", name, f.sent, res)
		}
		if !strings.Contains(res.Text(), "reused process id") {
			t.Errorf("%s: text %q", name, res.Text())
		}
		if len(l.Records()) != 0 {
			t.Errorf("%s: record kept", name)
		}
	}
}

// The script is gone but its child lives on: the child is stopped. In a
// mixed group only the run's own processes are signalled.
func TestSweepMixedGroup(t *testing.T) {
	r, f := leftRun()
	delete(f.procs, 500)
	f.procs[502] = ProcInfo{Pid: 502, Pgid: 500, Sid: 999, UID: 502, Start: ProcTime{Sec: 1102}}
	l := ledgerWith(t, r)
	res := Sweep(l, f, nil, noSleep)
	if !reflect.DeepEqual(f.sent, []string{"terminated 501"}) || len(res.Stopped) != 1 {
		t.Errorf("sent %q, result %+v", f.sent, res)
	}
	if _, ok := f.procs[502]; !ok {
		t.Error("the stranger was stopped")
	}
}

// A process that ignores SIGTERM gets SIGKILL; one that survives that too
// is named, and its record kept for the next start.
func TestSweepKillsAndKeepsWhatSurvives(t *testing.T) {
	r, f := leftRun()
	f.ignore[500] = syscall.SIGTERM
	l := ledgerWith(t, r)
	res := Sweep(l, f, nil, noSleep)
	if len(f.procs) != 1 || len(res.Stopped) != 1 {
		t.Errorf("procs %v result %+v sent %q", f.procs, res, f.sent)
	}
	r, f = leftRun()
	f.ignore[501] = -1
	l = ledgerWith(t, r)
	res = Sweep(l, f, nil, noSleep)
	if len(res.Left) != 1 || !strings.Contains(res.Left[0], "backup (pid 501)") || len(l.Records()) != 1 {
		t.Errorf("result %+v, records %v", res, l.Records())
	}
}

// A record from before the computer last started is dropped untouched; a
// boot time that can't be read leaves every record unchecked and kept; a
// group that can't be listed keeps its record.
func TestSweepBootAndFailures(t *testing.T) {
	r, f := leftRun()
	f.boot = ProcTime{Sec: 5000}
	l := ledgerWith(t, r)
	if res := Sweep(l, f, nil, noSleep); len(f.sent) != 0 || len(res.Stopped) != 0 || len(l.Records()) != 0 {
		t.Errorf("old boot: sent %q result %+v", f.sent, res)
	}
	r, f = leftRun()
	f.bootErr = errors.New("sysctl: no")
	l = ledgerWith(t, r)
	if res := Sweep(l, f, nil, noSleep); len(f.sent) != 0 || len(l.Records()) != 1 || !strings.Contains(res.Text(), "weren't checked") {
		t.Errorf("boot error: %+v", res)
	}
	r, f = leftRun()
	f.groupErr = errors.New("sysctl: no")
	l = ledgerWith(t, r)
	if res := Sweep(l, f, nil, noSleep); len(f.sent) != 0 || len(l.Records()) != 1 || !strings.Contains(res.Text(), "couldn't be checked") {
		t.Errorf("group error: %+v", res)
	}
}

// The uninstall (root) stops only records for the helper's account.
func TestSweepWantUID(t *testing.T) {
	r, f := leftRun()
	l := ledgerWith(t, r)
	res := Sweep(l, f, func(uid uint32) bool { return uid == 501 }, noSleep)
	if len(f.sent) != 0 || !strings.Contains(res.Text(), "another account") {
		t.Errorf("sent %q result %+v", f.sent, res)
	}
	r, f = leftRun()
	l = ledgerWith(t, r)
	if res := Sweep(l, f, func(uid uint32) bool { return uid == 502 }, noSleep); len(res.Stopped) != 1 {
		t.Errorf("result %+v", res)
	}
}

func TestLedgerKeepsAndDamaged(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, LedgerFile)
	l, err := OpenLedger(p)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := leftRun()
	l.Put(r)
	l2, err := OpenLedger(p)
	if err != nil || !reflect.DeepEqual(l2.Records(), []Record{r}) {
		t.Fatalf("reopened %v %v", l2.Records(), err)
	}
	l2.Remove("r1")
	if l3, _ := OpenLedger(p); len(l3.Records()) != 0 {
		t.Error("removed record came back")
	}
	os.WriteFile(p, []byte("{nope"), 0o600)
	l4, err := OpenLedger(p)
	if err == nil || l4 == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("damaged: %v", err)
	}
	if m, _ := filepath.Glob(p + ".unreadable-*"); len(m) != 1 {
		t.Errorf("not moved aside: %v", m)
	}
	// A failed write keeps nothing: Put says so.
	old := writeLedger
	writeLedger = func(string, []byte) error { return errors.New("disk full") }
	defer func() { writeLedger = old }()
	if err := l4.Put(r); err == nil || !strings.Contains(err.Error(), "disk full") || len(l4.Records()) != 0 {
		t.Errorf("failed put: %v %v", err, l4.Records())
	}
}

// R1: a process that can't be looked up again just before a signal is
// never signalled; the record is kept, saying why.
func TestSweepSendsNothingWhenTheLookupFails(t *testing.T) {
	r, f := leftRun()
	f.procErr = errors.New("sysctl: cannot allocate memory")
	l := ledgerWith(t, r)
	res := Sweep(l, f, nil, noSleep)
	if len(f.sent) != 0 {
		t.Errorf("signalled %q", f.sent)
	}
	if len(l.Records()) != 1 || len(res.Stopped) != 0 || len(res.Left) != 1 ||
		!strings.Contains(res.Text(), "couldn't be looked up (sysctl: cannot allocate memory), so it wasn't signalled") {
		t.Errorf("result %q, records %v", res.Text(), l.Records())
	}
}

// A process whose session can't be read (exited, not yet reaped: Sid -1)
// never matches a record.
func TestSweepIgnoresSessionlessProcesses(t *testing.T) {
	r, f := leftRun()
	p := f.procs[501]
	p.Sid = -1
	f.procs[501] = p
	l := ledgerWith(t, r)
	Sweep(l, f, nil, noSleep)
	for _, s := range f.sent {
		if strings.HasSuffix(s, " 501") {
			t.Errorf("signalled a sessionless process: %q", f.sent)
		}
	}
}
