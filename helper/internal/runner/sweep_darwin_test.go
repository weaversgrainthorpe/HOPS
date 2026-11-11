//go:build darwin

package runner

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/actions"
)

// TestSweepChildHelper is the "helper" TestSweepAfterSIGKILL kills: a
// session leader that records a run of a script (with a child of its own)
// and waits to be killed. It does nothing in a normal test run.
func TestSweepChildHelper(t *testing.T) {
	dir := os.Getenv("HOPS_SWEEP_CHILD")
	if dir == "" {
		t.Skip("only run by TestSweepAfterSIGKILL")
	}
	LeadSession()
	l, err := OpenLedger(filepath.Join(dir, LedgerFile))
	if err != nil {
		t.Fatal(err)
	}
	r := New(testCap)
	r.UseLedger(l, SystemProcs())
	body := "#!/bin/sh\necho $$ > \"$1\"\nsleep 300 &\necho $! > \"$1.child\"\nwait\n"
	os.WriteFile(filepath.Join(dir, "long.sh"), []byte(body), 0o755)
	// The script gets its pid file's name from a wrapper, as actions take no arguments.
	wrap := "#!/bin/sh\nexec \"" + filepath.Join(dir, "long.sh") + "\" \"" + filepath.Join(dir, "script.pid") + "\"\n"
	os.WriteFile(filepath.Join(dir, "long-run.sh"), []byte(wrap), 0o755)
	if _, _, err := r.Start("d/1", actions.Action{Name: "long-run", File: "long-run.sh"}, dir, 0); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Hour)
}

func readPid(t *testing.T, p string) int {
	t.Helper()
	for i := 0; i < 100; i++ {
		b, _ := os.ReadFile(p)
		if n, _ := strconv.Atoi(strings.TrimSpace(string(b))); n > 0 {
			return n
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no pid in %s", p)
	return 0
}

// A helper killed outright leaves its script (and the script's child)
// running; the next helper's sweep stops them, and never a process that
// merely has a recorded pid: not one in another session, not one that
// started later than recorded.
func TestSweepAfterSIGKILL(t *testing.T) {
	dir := t.TempDir()
	child := exec.Command(os.Args[0], "-test.run=^TestSweepChildHelper$", "-test.timeout=2h")
	child.Env = append(os.Environ(), "HOPS_SWEEP_CHILD="+dir)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	script := readPid(t, filepath.Join(dir, "script.pid"))
	grandchild := readPid(t, filepath.Join(dir, "script.pid.child"))
	child.Process.Signal(syscall.SIGKILL)
	child.Wait()
	time.Sleep(200 * time.Millisecond)
	if !alive(script) || !alive(grandchild) {
		t.Fatalf("the script didn't outlive the killed helper (%v %v): nothing to test", alive(script), alive(grandchild))
	}
	defer syscall.Kill(script, syscall.SIGKILL)
	defer syscall.Kill(grandchild, syscall.SIGKILL)

	// A decoy: one of this account's processes, in this test's session.
	decoy := exec.Command("sleep", "300")
	decoy.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := decoy.Start(); err != nil {
		t.Fatal(err)
	}
	defer decoy.Process.Kill()
	procs := SystemProcs()
	dp, ok, err := procs.Proc(decoy.Process.Pid)
	if err != nil || !ok {
		t.Fatalf("decoy %v %v", ok, err)
	}
	boot, _ := procs.Boot()
	l, err := OpenLedger(filepath.Join(dir, LedgerFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Records()) != 1 {
		t.Fatalf("records %+v", l.Records())
	}
	dead := l.Records()[0]
	// The decoy's pid as if reused: recorded with the dead helper's session,
	// or with a start later than its own.
	l.Put(Record{RunID: "reused-1", Action: "decoy", Pgid: dp.Pid, LeaderStart: dp.Start, Sid: dead.Sid, UID: dp.UID, Boot: boot})
	later := dp.Start
	later.Sec++
	l.Put(Record{RunID: "reused-2", Action: "decoy", Pgid: dp.Pid, LeaderStart: later, Sid: dp.Sid, UID: dp.UID, Boot: boot})

	res := Sweep(l, procs, nil, time.Sleep)
	t.Logf("sweep: %s", res.Text())
	if strings.Join(res.Stopped, ",") != "long-run" || len(res.Left) != 0 {
		t.Errorf("result %+v", res)
	}
	time.Sleep(200 * time.Millisecond)
	if alive(script) || alive(grandchild) {
		t.Errorf("left running: script %v, its child %v", alive(script), alive(grandchild))
	}
	if !alive(decoy.Process.Pid) {
		t.Error("the decoy (a reused pid) was stopped")
	}
	if len(l.Records()) != 0 {
		t.Errorf("records left %+v", l.Records())
	}
}

// R2 on a real Mac: 200 scripts that only "exit 0", each recorded through
// the real process table, all end finished (none could-not-start because
// the script was gone before its record was written).
func TestQuickScriptsFinishWithARecord(t *testing.T) {
	l, err := OpenLedger(filepath.Join(t.TempDir(), LedgerFile))
	if err != nil {
		t.Fatal(err)
	}
	r := New(testCap)
	r.UseLedger(l, SystemProcs())
	a, dir := script(t, "quick", "#!/bin/sh\nexit 0\n")
	bad := 0
	for i := 0; i < 200; i++ {
		id, _, err := r.Start("d/"+strconv.Itoa(i), a, dir, 0)
		if err != nil {
			t.Fatal(err)
		}
		if end := endOf(t, collect(t, r, id, 10*time.Second)); end.Status != StatusFinished {
			bad++
			if bad <= 3 {
				t.Errorf("run %d ended %+v", i, end)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of 200 runs didn't end finished", bad)
	}
	if len(l.Records()) != 0 {
		t.Errorf("records left %+v", l.Records())
	}
}
