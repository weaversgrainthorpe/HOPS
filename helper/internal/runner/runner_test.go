//go:build !windows

package runner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/helper/internal/actions"
)

// script writes an executable .sh action into a new temp folder.
func script(t *testing.T, name, body string) (actions.Action, string) {
	t.Helper()
	dir := t.TempDir()
	file := name + ".sh"
	if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return actions.Action{Name: name, File: file}, dir
}

func TestRunFinishedFailed(t *testing.T) {
	r := New(testCap)

	a, dir := script(t, "ok", "#!/bin/sh\necho hello\necho oops >&2\nprintf 'crlf\\r\\n'\nprintf 'no newline'\n")
	id, existing, err := r.Start("d/1", a, dir, 0)
	if err != nil || existing {
		t.Fatalf("Start: %v existing=%v", err, existing)
	}
	ev := collect(t, r, id, 10*time.Second)
	end := endOf(t, ev)
	if end.Status != "finished" || end.ExitCode == nil || *end.ExitCode != 0 {
		t.Errorf("end = %+v, want finished exit 0", end)
	}
	if got := lines(ev, "out"); strings.Join(got, "|") != "hello|crlf|no newline" {
		t.Errorf("out lines = %q", got)
	}
	if got := lines(ev, "err"); strings.Join(got, "|") != "oops" {
		t.Errorf("err lines = %q", got)
	}
	for i, e := range ev {
		if e.Seq != uint64(i+1) {
			t.Errorf("event %d has Seq %d, want %d", i, e.Seq, i+1)
		}
	}

	b, dir2 := script(t, "bad", "#!/bin/sh\nexit 3\n")
	id, _, err = r.Start("d/2", b, dir2, 0)
	if err != nil {
		t.Fatal(err)
	}
	end = endOf(t, collect(t, r, id, 10*time.Second))
	if end.Status != "failed" || end.ExitCode == nil || *end.ExitCode != 3 {
		t.Errorf("end = %+v, want failed exit 3", end)
	}
}

func TestShWithoutExecBit(t *testing.T) {
	r := New(testCap)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plain.sh"), []byte("echo via sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, _, err := r.Start("d/1", actions.Action{Name: "plain", File: "plain.sh"}, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	ev := collect(t, r, id, 10*time.Second)
	if end := endOf(t, ev); end.Status != "finished" {
		t.Errorf("end = %+v", end)
	}
	if got := lines(ev, "out"); len(got) != 1 || got[0] != "via sh" {
		t.Errorf("out = %q", got)
	}
}

func trimmedKB(t *testing.T, note Event) int {
	t.Helper()
	if note.Kind != "out" || !strings.HasPrefix(note.Line, "… earlier output trimmed (") || !strings.HasSuffix(note.Line, " KB)") {
		t.Fatalf("first replay event = %+v, want the trimmed note", note)
	}
	kb, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(note.Line, "… earlier output trimmed ("), " KB)"))
	if err != nil {
		t.Fatal(err)
	}
	return kb
}

func TestOutputCapAndLongLines(t *testing.T) {
	r := New(testCap)
	// 70 KiB with no newline, then a newline, then 5 MiB of 1 KiB lines.
	body := `#!/bin/sh
head -c 71680 /dev/zero | tr '\0' 'x'
echo
i=0
line=$(head -c 1023 /dev/zero | tr '\0' 'y')
while [ $i -lt 5120 ]; do echo "$line"; i=$((i+1)); done
`
	a, dir := script(t, "loud", body)
	id, _, err := r.Start("d/1", a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Under heavy load the follower may be cut off and fall more than the cap
	// behind; the lines it then misses are a declared gap, counted in skipped.
	all, skipped := gather(t, r, id, 60*time.Second)
	// The 70 KiB line arrives split at 64 KiB, end to end.
	if len(all) < 3 || all[0].Line != strings.Repeat("x", 65536) || all[1].Line != strings.Repeat("x", 6144) {
		t.Fatalf("first lines are %d and %d bytes, want 65536 and 6144", len(all[0].Line), len(all[1].Line))
	}
	for _, e := range all {
		if len(e.Line) > maxLine {
			t.Fatalf("line of %d bytes, over %d", len(e.Line), maxLine)
		}
	}
	if n := len(lines(all, "out")); n+skipped != 5122 {
		t.Errorf("%d out lines and %d skipped, want 5122 in all", n, skipped)
	}

	// A late subscriber gets at most the cap, plus one trimmed note first.
	replay, live2, cancel2, ok := r.Subscribe(id)
	if !ok {
		t.Fatal("late subscribe failed")
	}
	defer cancel2()
	if _, open := <-live2; open {
		t.Error("live channel of an ended run is not closed")
	}
	if len(replay) < 2 {
		t.Fatalf("replay has %d events", len(replay))
	}
	note := replay[0]
	kb := trimmedKB(t, note)
	if note.Seq != replay[1].Seq-1 {
		t.Errorf("note Seq %d, first kept Seq %d", note.Seq, replay[1].Seq)
	}
	cost := 0
	for _, e := range replay[1:] {
		if strings.Contains(e.Line, "earlier output trimmed") {
			t.Error("an extra trimmed note")
		}
		if e.Kind != "end" {
			cost += len(e.Line) + 1 + eventOverhead
		}
	}
	if cost > testCap {
		t.Errorf("replay costs %d, over the %d cap", cost, testCap)
	}
	if cost < testCap-1024-eventOverhead {
		t.Errorf("replay costs only %d; the cap should keep close to %d", cost, testCap)
	}
	if endOf(t, replay).Status != "finished" {
		t.Errorf("end = %+v", endOf(t, replay))
	}
	// Dropped = all output (newlines included) minus what is kept.
	_, outBytes, _, _ := kept(r, id)
	wantKB := (71680 + 1 + 5120*1024 - outBytes + 1023) / 1024
	if kb != wantKB {
		t.Errorf("trimmed %d KB, want %d", kb, wantKB)
	}
}

// Blank and 1-byte lines must not get round the cap: memory stays bounded.
func TestOutputCapManyShortLines(t *testing.T) {
	for _, c := range []struct{ name, cmd string }{
		{"blank", "yes '' | head -n 3000000"},
		{"one byte", "yes x | head -n 2000000"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := New(testCap)
			a, dir := script(t, "short", "#!/bin/sh\n"+c.cmd+"\n")
			id, _, err := r.Start("d/1", a, dir, 0)
			if err != nil {
				t.Fatal(err)
			}
			_, live, cancel, _ := r.Subscribe(id)
			maxCap := 0
			for range live { // cut off soon; then wait for the end
				_, _, _, c := kept(r, id)
				if c > maxCap {
					maxCap = c
				}
			}
			cancel()
			collect(t, r, id, 60*time.Second)

			events, _, cost, capacity := kept(r, id)
			maxEvents := testCap / (1 + eventOverhead)
			if events > maxEvents+1 {
				t.Errorf("kept %d events, want at most %d", events, maxEvents)
			}
			if events < maxEvents/2 {
				t.Errorf("kept only %d events", events)
			}
			if cost > testCap {
				t.Errorf("cost %d over the cap", cost)
			}
			if capacity > 4*maxEvents+4096 {
				t.Errorf("event array capacity %d; memory is not bounded", capacity)
			}
			replay, _, _, _ := r.Subscribe(id)
			if len(replay) > maxEvents+3 {
				t.Errorf("replay of %d events", len(replay))
			}
			if kb := trimmedKB(t, replay[0]); kb < 1000 {
				t.Errorf("trimmed only %d KB", kb)
			}
		})
	}
}

func TestExecutableShUsesShebang(t *testing.T) {
	if _, err := os.Stat("/bin/bash"); err != nil {
		t.Skip("no bash")
	}
	r := New(testCap)
	a, dir := script(t, "bashy", "#!/bin/bash\nif [[ -n \"$BASH_VERSION\" ]]; then echo bash; fi\n")
	id, _, _ := r.Start("d/1", a, dir, 0)
	ev := collect(t, r, id, 10*time.Second)
	if end := endOf(t, ev); end.Status != "finished" {
		t.Errorf("end = %+v", end)
	}
	if got := lines(ev, "out"); len(got) != 1 || got[0] != "bash" {
		t.Errorf("out = %q", got)
	}
}

func TestSplitLongLine(t *testing.T) {
	var got []string
	w := newLineWriter(func(s string) { got = append(got, s) })
	long := strings.Repeat("a", maxLine+10)
	w.Write([]byte(long[:100]))
	w.Write([]byte(long[100:] + "\r\nend\rbar"))
	w.Flush()
	if len(got) != 3 || len(got[0]) != maxLine || got[1] != strings.Repeat("a", 10) || got[2] != "end\rbar" {
		t.Errorf("got %d lines: lens %v last %q", len(got), lens(got), got[len(got)-1])
	}
}

func TestSplitKeepsRunes(t *testing.T) {
	var got []string
	w := newLineWriter(func(s string) { got = append(got, s) })
	// A 3-byte rune straddling the 64 KiB boundary must not be cut.
	s := strings.Repeat("a", maxLine-1) + "€" + "b\n"
	w.Write([]byte(s))
	w.Flush()
	if len(got) != 2 || got[0] != strings.Repeat("a", maxLine-1) || got[1] != "€b" {
		t.Errorf("got lens %v", lens(got))
	}
}

func lens(s []string) []int {
	var n []int
	for _, x := range s {
		n = append(n, len(x))
	}
	return n
}

func alive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

func TestStopKillsTree(t *testing.T) {
	r := New(testCap)
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")
	// The script and its grandchild both ignore SIGTERM.
	scriptPid := filepath.Join(dir, "script.pid")
	body := fmt.Sprintf(`#!/bin/sh
trap '' TERM
echo $$ > %q
sh -c 'trap "" TERM; echo $$ > %q; while :; do sleep 1; done' &
echo started
while :; do sleep 1; done
`, scriptPid, pidFile)
	if err := os.WriteFile(filepath.Join(dir, "stubborn.sh"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	id, _, err := r.Start("d/1", actions.Action{Name: "stubborn", File: "stubborn.sh"}, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	var gpid int
	for i := 0; i < 100; i++ {
		b, _ := os.ReadFile(pidFile)
		if gpid, _ = strconv.Atoi(strings.TrimSpace(string(b))); gpid > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if gpid == 0 || !alive(gpid) {
		t.Fatal("grandchild did not start")
	}

	t0 := time.Now()
	if err := r.Stop(id); err != nil {
		t.Fatal(err)
	}
	end := endOf(t, collect(t, r, id, 5*time.Second))
	el := time.Since(t0)
	if el > 5*time.Second {
		t.Errorf("stop took %s", el)
	}
	if el < killGrace-100*time.Millisecond {
		t.Errorf("stop took only %s: SIGTERM was not ignored, so SIGKILL was not tested", el)
	}
	if end.Reason != "" {
		t.Errorf("reason = %q", end.Reason)
	}
	b, _ := os.ReadFile(scriptPid)
	if spid, _ := strconv.Atoi(strings.TrimSpace(string(b))); spid == 0 || alive(spid) {
		t.Errorf("script pid %d still alive (or unknown)", spid)
	}
	if end.Status != "stopped" {
		t.Errorf("end = %+v, want stopped", end)
	}
	if end.ExitCode != nil {
		t.Errorf("exitCode = %d, want none", *end.ExitCode)
	}
	// The grandchild is reparented and reaped by init; allow a moment.
	for i := 0; i < 20 && alive(gpid); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if alive(gpid) {
		syscall.Kill(gpid, syscall.SIGKILL)
		t.Fatal("grandchild survived the stop")
	}
	if err := r.Stop(id); err != nil {
		t.Errorf("second Stop of an ended run: %v", err)
	}
	if err := r.Stop("nope"); err == nil {
		t.Error("Stop of an unknown run: no error")
	}
}

func TestPoliteStopIsQuick(t *testing.T) {
	r := New(testCap)
	a, dir := script(t, "sleeper", "#!/bin/sh\nsleep 30\n")
	id, _, err := r.Start("d/1", a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	t0 := time.Now()
	r.Stop(id)
	end := endOf(t, collect(t, r, id, 5*time.Second))
	if end.Status != "stopped" {
		t.Errorf("end = %+v", end)
	}
	if el := time.Since(t0); el > 2*time.Second {
		t.Errorf("a script that obeys SIGTERM took %s to stop", el)
	}
}

// StopAll (the helper quitting on macOS) stops every running script, a
// stubborn one too, and names them; an ended run isn't counted.
func TestStopAllStopsEveryRun(t *testing.T) {
	r := New(testCap)
	a, dir := script(t, "sleeper", "#!/bin/sh\nsleep 30\n")
	b, dir2 := script(t, "stubborn", "#!/bin/sh\ntrap '' TERM\nwhile :; do sleep 1; done\n")
	c, dir3 := script(t, "quick", "#!/bin/sh\nexit 0\n")
	idC, _, err := r.Start("d/3", c, dir3, 0)
	if err != nil {
		t.Fatal(err)
	}
	endOf(t, collect(t, r, idC, 5*time.Second))
	idA, _, err := r.Start("d/1", a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	idB, _, err := r.Start("d/2", b, dir2, 0)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	stopped, left := r.StopAll(10 * time.Second)
	if strings.Join(stopped, ",") != "sleeper,stubborn" || len(left) != 0 {
		t.Errorf("stopped %q, left %q", stopped, left)
	}
	for _, id := range []string{idA, idB} {
		if end := endOf(t, collect(t, r, id, time.Second)); end.Status != StatusStopped {
			t.Errorf("%s ended %+v", id, end)
		}
	}
	if stopped, left := r.StopAll(time.Second); len(stopped)+len(left) != 0 {
		t.Errorf("nothing running, yet stopped %q left %q", stopped, left)
	}
}

func TestTimedOut(t *testing.T) {
	r := New(testCap)
	a, dir := script(t, "slow", "#!/bin/sh\nsleep 30\n")
	t0 := time.Now()
	id, _, err := r.Start("d/1", a, dir, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	end := endOf(t, collect(t, r, id, 10*time.Second))
	if end.Status != "timed-out" {
		t.Errorf("end = %+v, want timed-out", end)
	}
	if el := time.Since(t0); el < time.Second || el > 6*time.Second {
		t.Errorf("timed out after %s", el)
	}
	if end.DurationMs < 1000 {
		t.Errorf("durationMs = %d", end.DurationMs)
	}
}

func TestCouldNotStart(t *testing.T) {
	r := New(testCap)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plain"), []byte("echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, existing, err := r.Start("d/1", actions.Action{Name: "plain", File: "plain"}, dir, 0)
	if err != nil || existing {
		t.Fatalf("Start: %v %v", err, existing)
	}
	end := endOf(t, collect(t, r, id, 5*time.Second))
	if end.Status != "could-not-start" {
		t.Errorf("end = %+v, want could-not-start", end)
	}
	if !strings.Contains(end.Reason, "plain") || !strings.Contains(end.Reason, "isn't executable") {
		t.Errorf("reason = %q", end.Reason)
	}
	if end.ExitCode != nil {
		t.Errorf("exitCode = %d", *end.ExitCode)
	}
	// It is not active: the tile can try again at once.
	id2, existing, _ := r.Start("d/1", actions.Action{Name: "plain", File: "plain"}, dir, 0)
	if existing || id2 == id {
		t.Error("an ended could-not-start run blocked a new run")
	}
}

func TestMissingAction(t *testing.T) {
	r := New(testCap)
	a, dir := script(t, "gone", "#!/bin/sh\necho hi\n")
	if err := os.Remove(filepath.Join(dir, a.File)); err != nil {
		t.Fatal(err)
	}
	id, _, err := r.Start("d/1", a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	end := endOf(t, collect(t, r, id, 5*time.Second))
	if end.Status != "missing-action" {
		t.Errorf("end = %+v, want missing-action", end)
	}
	if !strings.HasPrefix(end.Reason, "The script gone.sh is no longer in the HOPS actions folder (") {
		t.Errorf("reason = %q", end.Reason)
	}

	// No file at all (the name matched nothing in the listing).
	id, _, err = r.Start("d/2", actions.Action{Name: "nothing"}, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if end := endOf(t, collect(t, r, id, 5*time.Second)); end.Status != "missing-action" || !strings.Contains(end.Reason, "nothing") {
		t.Errorf("end = %+v", end)
	}

	// The whole folder gone is also missing-action.
	id, _, err = r.Start("d/3", a, filepath.Join(dir, "no-such-folder"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if end := endOf(t, collect(t, r, id, 5*time.Second)); end.Status != "missing-action" {
		t.Errorf("end = %+v", end)
	}
}

func TestStartRejectsBadInput(t *testing.T) {
	r := New(testCap)
	dir := t.TempDir()
	if _, _, err := r.Start("", actions.Action{Name: "x", File: "x.sh"}, dir, 0); err == nil {
		t.Error("empty tileKey: no error")
	}
	if _, _, err := r.Start("d/1", actions.Action{Name: "x", File: "../x.sh"}, dir, 0); err == nil {
		t.Error("path in file: no error")
	}
}

func TestOneActiveRunPerTileKey(t *testing.T) {
	r := New(testCap)
	a, dir := script(t, "slow", "#!/bin/sh\nsleep 30\n")

	var wg sync.WaitGroup
	ids := make([]string, 10)
	existing := make([]bool, 10)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id, ex, err := r.Start("d/1", a, dir, 0)
			if err != nil {
				t.Error(err)
			}
			ids[i], existing[i] = id, ex
		}(i)
	}
	wg.Wait()
	fresh := 0
	for i := range ids {
		if ids[i] != ids[0] {
			t.Errorf("run %d got id %s, want %s", i, ids[i], ids[0])
		}
		if !existing[i] {
			fresh++
		}
	}
	if fresh != 1 {
		t.Errorf("%d calls started a new run, want 1", fresh)
	}
	active := 0
	for _, ri := range r.Runs() {
		if ri.TileKey == "d/1" && ri.State == "running" {
			active++
		}
	}
	if active != 1 {
		t.Errorf("%d active runs for the tile, want 1", active)
	}

	// Another tile runs separately.
	other, ex, _ := r.Start("d/2", a, dir, 0)
	if ex || other == ids[0] {
		t.Error("a different tileKey reused the run")
	}

	// Once the run ends, the tile starts a new one.
	r.Stop(ids[0])
	collect(t, r, ids[0], 5*time.Second)
	again, ex, _ := r.Start("d/1", a, dir, 0)
	if ex || again == ids[0] {
		t.Error("an ended run was returned as existing")
	}
	r.Stop(again)
	r.Stop(other)
	collect(t, r, again, 5*time.Second)
	collect(t, r, other, 5*time.Second)
}

func TestEndedRunsKept10Min(t *testing.T) {
	r := New(testCap)
	var mu sync.Mutex
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	r.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }

	a, dir := script(t, "quick", "#!/bin/sh\necho done\n")
	id, _, err := r.Start("d/1", a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	collect(t, r, id, 10*time.Second)

	find := func() *RunInfo {
		for _, ri := range r.Runs() {
			if ri.RunID == id {
				ri := ri
				return &ri
			}
		}
		return nil
	}
	ri := find()
	if ri == nil {
		t.Fatal("ended run not listed")
	}
	if ri.State != "finished" || ri.Action != "quick" || ri.TileKey != "d/1" || !ri.StartedAt.Equal(now) {
		t.Errorf("run info = %+v", ri)
	}

	advance(10*time.Minute - time.Second)
	if find() == nil {
		t.Error("run gone before 10 minutes")
	}
	if _, _, _, ok := r.Subscribe(id); !ok {
		t.Error("subscribe failed before 10 minutes")
	}
	advance(2 * time.Second)
	if find() != nil {
		t.Error("run still listed after 10 minutes")
	}
	if _, _, _, ok := r.Subscribe(id); ok {
		t.Error("subscribe still works after 10 minutes")
	}
}

func TestSlowSubscriberIsCutNotBlocking(t *testing.T) {
	r := New(testCap)
	a, dir := script(t, "loud", "#!/bin/sh\ni=0\nwhile [ $i -lt 5000 ]; do echo line$i; i=$((i+1)); done\n")
	id, _, _ := r.Start("d/1", a, dir, 0)
	_, live, cancel, _ := r.Subscribe(id)
	defer cancel()
	// Never read live; the run must still finish promptly.
	collect(t, r, id, 20*time.Second)
	var got []Event
	for e := range live {
		got = append(got, e)
	}
	if len(got) == 0 || got[len(got)-1].Kind == "end" {
		t.Fatalf("lagging subscriber got %d events, ending %+v; want cut off before the end", len(got), got)
	}
	// Resume after the last Seq it has: no repeats, no gaps.
	last := got[len(got)-1].Seq
	replay, _, _, _ := r.Subscribe(id)
	for _, e := range replay {
		if e.Seq <= last {
			continue
		}
		if e.Seq != last+1 {
			t.Fatalf("gap after %d: %d", last, e.Seq)
		}
		last = e.Seq
		got = append(got, e)
	}
	if n := len(lines(got, "out")); n != 5000 || got[len(got)-1].Kind != "end" {
		t.Errorf("resumed stream has %d out lines, want 5000 and an end", n)
	}
}

func TestStopFailureIsReported(t *testing.T) {
	r := New(testCap)
	var logs []string
	var logMu sync.Mutex
	r.LogPath = "/var/lib/hops-helper/helper.log"
	r.Logf = func(format string, args ...any) {
		logMu.Lock()
		logs = append(logs, fmt.Sprintf(format, args...))
		logMu.Unlock()
	}
	a, dir := script(t, "stuck", "#!/bin/sh\nsleep 30\n")
	id, _, _ := r.Start("d/1", a, dir, 0)
	r.mu.Lock()
	pgid := r.runs[id].tree.pgid
	r.mu.Unlock()
	// Pretend the group can't be signalled (e.g. a setuid child).
	deny := func(pid int, sig syscall.Signal) error {
		if pid == -pgid {
			return syscall.EPERM
		}
		return syscall.Kill(pid, sig)
	}
	r.mu.Lock()
	r.runs[id].tree.kill = deny
	r.mu.Unlock()
	r.Stop(id)
	r.mu.Lock()
	done := r.runs[id].killDone
	r.mu.Unlock()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		t.Fatal("the stop attempt did not give up")
	}
	syscall.Kill(-pgid, syscall.SIGKILL) // clean up for real
	end := endOf(t, collect(t, r, id, 5*time.Second))
	want := "Some of the script's processes couldn't be stopped, so they may still be running on that computer. Check that computer and stop them there; the HOPS helper's log, /var/lib/hops-helper/helper.log on that computer, says why."
	if end.Status != "stopped" || end.Reason != want {
		t.Errorf("end = %+v, want reason %q", end, want)
	}
	logMu.Lock()
	defer logMu.Unlock()
	if len(logs) != 1 || !strings.Contains(logs[0], "operation not permitted") || !strings.Contains(logs[0], id) {
		t.Errorf("log = %q, want one line with the run and the OS error", logs)
	}
}

func TestStartNeedsAFullFolderPath(t *testing.T) {
	r := New(testCap)
	for _, folder := range []string{"", "relative/dir"} {
		id, _, err := r.Start("d/"+folder, actions.Action{Name: "x", File: "x.sh"}, folder, 0)
		if err != nil {
			t.Fatal(err)
		}
		end := endOf(t, collect(t, r, id, 5*time.Second))
		if end.Status != "could-not-start" || end.Reason == "" {
			t.Errorf("folder %q: end = %+v", folder, end)
		}
	}
}

func TestStopWhileStarting(t *testing.T) {
	// A stop asked for before the process exists is applied once it does:
	// the run ends stopped, and quickly, not after the script's 30 s.
	r := New(testCap)
	r.beforeLaunch = func(runID string) {
		if err := r.Stop(runID); err != nil {
			t.Errorf("stop while starting: %v", err)
		}
	}
	a, dir := script(t, "slow", "#!/bin/sh\nsleep 30\n")
	start := time.Now()
	id, _, err := r.Start("d/1", a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	end := endOf(t, collect(t, r, id, 10*time.Second))
	if end.Status != "stopped" || end.Reason != "" {
		t.Errorf("end = %+v, want stopped", end)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v to stop", d)
	}
}

func TestCancelSubscription(t *testing.T) {
	r := New(testCap)
	a, dir := script(t, "slow", "#!/bin/sh\necho a\nsleep 30\n")
	id, _, _ := r.Start("d/1", a, dir, 0)
	_, live, cancel, ok := r.Subscribe(id)
	if !ok {
		t.Fatal("subscribe failed")
	}
	cancel()
	cancel() // idempotent
	select {
	case _, open := <-live:
		for open {
			_, open = <-live
		}
	case <-time.After(2 * time.Second):
		t.Error("cancel did not close the live channel")
	}
	r.Stop(id)
	collect(t, r, id, 5*time.Second)
}

// Review Focus 3: when the folder itself has gone, the run says so, not
// just "no script called x".
func TestMissingFolderIsNamed(t *testing.T) {
	r := New(testCap)
	gone := filepath.Join(t.TempDir(), "HOPS actions")
	id, _, err := r.Start("d/1", actions.Action{Name: "backup"}, gone, 0)
	if err != nil {
		t.Fatal(err)
	}
	end := endOf(t, collect(t, r, id, 5*time.Second))
	if end.Status != "missing-action" || !strings.Contains(end.Reason, gone) || !strings.Contains(end.Reason, "doesn't exist") {
		t.Errorf("end = %+v", end)
	}
}

// A folder the helper may see but not list (macOS's privacy protection,
// or plain permissions) isn't "no such action": the run says the folder
// can't be read.
func TestUnreadableFolderIsNotMissingAction(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any folder")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o111); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	r := New(testCap)
	var logs []string
	r.Logf = func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	id, _, err := r.Start("d/1", actions.Action{Name: "backup"}, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	end := endOf(t, collect(t, r, id, 5*time.Second))
	// Plain words with what to do (R29); the OS's own words only in the
	// helper's log.
	want := "The HOPS helper can't read the HOPS actions folder " + dir + ". Check that the account the helper runs as can open it."
	if end.Status != StatusCouldNotStart || end.Reason != want {
		t.Errorf("end = %+v, want reason %q", end, want)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "permission denied") || !strings.Contains(logs[0], dir) {
		t.Errorf("log = %q, want one line with the folder and the OS error", logs)
	}
}

// A script the helper can't look at (here a link that points at itself, so
// looking at it fails, for root too) ends could-not-start in plain words
// with what to do; the OS's own words only in the helper's log (R29).
func TestUnreadableScriptSaysWhatToDo(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("backup.sh", filepath.Join(dir, "backup.sh")); err != nil {
		t.Fatal(err)
	}
	r := New(testCap)
	var logs []string
	r.Logf = func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	id, _, err := r.Start("d/1", actions.Action{Name: "backup", File: "backup.sh"}, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	end := endOf(t, collect(t, r, id, 5*time.Second))
	want := "The HOPS helper can't read backup.sh in the HOPS actions folder " + dir + ". Check that the account the helper runs as can open it."
	if end.Status != StatusCouldNotStart || end.Reason != want {
		t.Errorf("end = %+v, want reason %q", end, want)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "too many levels of symbolic links") || !strings.Contains(logs[0], "backup.sh") {
		t.Errorf("log = %q, want one line with the script and the OS error", logs)
	}
}

// A script whose first line names a program that isn't there can't start:
// the run says so in plain words, the OS error goes to the helper's log.
func TestScriptThatCantStartSaysWhatToDo(t *testing.T) {
	a, dir := script(t, "backup", "#!/nonexistent/interpreter\necho hi\n")
	r := New(testCap)
	var logs []string
	r.LogPath = "/var/lib/hops-helper/helper.log"
	r.Logf = func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	id, _, err := r.Start("d/1", a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	end := endOf(t, collect(t, r, id, 5*time.Second))
	want := "The HOPS helper couldn't start backup.sh. Check that it runs when you start it by hand on that computer; the HOPS helper's log, /var/lib/hops-helper/helper.log on that computer, says why."
	if end.Status != StatusCouldNotStart || end.Reason != want {
		t.Errorf("end = %+v, want reason %q", end, want)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "no such file or directory") || !strings.Contains(logs[0], "backup") {
		t.Errorf("log = %q, want one line with the script and the OS error", logs)
	}
}

// A .sh that isn't executable runs with sh; with no sh to be found the run
// says which program is missing, and the OS error goes to the helper's log.
func TestMissingShellSaysWhatToDo(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "backup.sh"), []byte("echo hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	r := New(testCap)
	var logs []string
	r.Logf = func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	id, _, err := r.Start("d/1", actions.Action{Name: "backup", File: "backup.sh"}, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	end := endOf(t, collect(t, r, id, 5*time.Second))
	want := "The HOPS helper couldn't find the program sh on that computer, which it needs to run backup.sh. Check that sh is installed there."
	if end.Status != StatusCouldNotStart || end.Reason != want {
		t.Errorf("end = %+v, want reason %q", end, want)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "executable file not found") {
		t.Errorf("log = %q, want one line with the OS error", logs)
	}
}

// anyProcs answers for any pid, as a live script.
type anyProcs struct{ fakeProcs }

func (anyProcs) Proc(pid int) (ProcInfo, bool, error) {
	return ProcInfo{Pid: pid, Pgid: pid, Sid: 1, UID: 502, Start: t100}, true, nil
}
func (anyProcs) Boot() (ProcTime, error) { return boot0, nil }

// exitedProcs answers as the kernel does for a script that has already
// exited but isn't reaped: its entry, without a session.
type exitedProcs struct{ anyProcs }

func (exitedProcs) Proc(pid int) (ProcInfo, bool, error) {
	return ProcInfo{Pid: pid, Pgid: pid, Sid: -1, UID: 502, Start: t100}, true, nil
}

// R2: the record takes the session from the helper itself and the start
// and user from the kernel's entry, so a script that has already exited
// (no session of its own any more) is recorded, and runs as usual.
func TestExitedScriptIsRecordedAndFinishes(t *testing.T) {
	l := ledgerWith(t)
	r := New(testCap)
	r.UseLedger(l, &exitedProcs{})
	a, dir := script(t, "quick", "#!/bin/sh\nexit 0\n")
	for i := 0; i < 50; i++ {
		id, _, err := r.Start(fmt.Sprintf("d/%d", i), a, dir, 0)
		if err != nil {
			t.Fatal(err)
		}
		if end := endOf(t, collect(t, r, id, 5*time.Second)); end.Status != StatusFinished {
			t.Fatalf("run %d ended %+v", i, end)
		}
	}
	b, dir2 := script(t, "slow", "#!/bin/sh\nsleep 30\n")
	id, _, err := r.Start("d/slow", b, dir2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if recs := l.Records(); len(recs) != 1 || recs[0].Sid != 400 || recs[0].UID != 502 || recs[0].LeaderStart != t100 {
		t.Errorf("record %+v", recs)
	}
	r.Stop(id)
	endOf(t, collect(t, r, id, 5*time.Second))
	if len(l.Records()) != 0 {
		t.Errorf("records left %+v", l.Records())
	}
}

// With a ledger (macOS), a run is recorded while it runs and its record is
// dropped when it ends.
func TestRunIsRecordedWhileItRuns(t *testing.T) {
	l := ledgerWith(t)
	r := New(testCap)
	r.UseLedger(l, &anyProcs{})
	a, dir := script(t, "sleeper", "#!/bin/sh\nsleep 30\n")
	id, _, err := r.Start("d/1", a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	recs := l.Records()
	if len(recs) != 1 || recs[0].RunID != id || recs[0].Action != "sleeper" || recs[0].Pgid <= 1 || recs[0].Boot != boot0 {
		t.Fatalf("records %+v", recs)
	}
	r.Stop(id)
	endOf(t, collect(t, r, id, 5*time.Second))
	if len(l.Records()) != 0 {
		t.Errorf("record kept after the end: %+v", l.Records())
	}
}

// A run that can't be recorded never runs on unprotected: it is stopped at
// once and ends could-not-start, saying why.
func TestUnrecordedRunIsStopped(t *testing.T) {
	l := ledgerWith(t)
	old := writeLedger
	writeLedger = func(string, []byte) error { return errors.New("disk full") }
	defer func() { writeLedger = old }()
	r := New(testCap)
	var logs []string
	r.LogPath = "/var/lib/hops-helper/helper.log"
	r.Logf = func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }
	r.UseLedger(l, &anyProcs{})
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	body := fmt.Sprintf("#!/bin/sh\necho $$ > %q\nsleep 30\n", pidFile)
	os.WriteFile(filepath.Join(dir, "s.sh"), []byte(body), 0o755)
	t0 := time.Now()
	id, _, err := r.Start("d/1", actions.Action{Name: "s", File: "s.sh"}, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	end := endOf(t, collect(t, r, id, 10*time.Second))
	want := "The HOPS helper couldn't record this run, so it stopped the script at once. Try again; if it keeps happening, the HOPS helper's log, /var/lib/hops-helper/helper.log on that computer, says why."
	if end.Status != StatusCouldNotStart || end.Reason != want {
		t.Errorf("end %+v, want reason %q", end, want)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "disk full") {
		t.Errorf("log = %q, want one line with the OS error", logs)
	}
	if time.Since(t0) > 8*time.Second {
		t.Errorf("took %s", time.Since(t0))
	}
	b, _ := os.ReadFile(pidFile)
	if pid, _ := strconv.Atoi(strings.TrimSpace(string(b))); pid > 0 && alive(pid) {
		t.Errorf("the unrecorded script %d still runs", pid)
	}
}

func TestStartRefusedAtMaxRunning(t *testing.T) {
	r := New(testCap)
	r.MaxRunning = 2
	a1, d1 := script(t, "s1", "#!/bin/sh\nsleep 30\n")
	a2, d2 := script(t, "s2", "#!/bin/sh\nsleep 30\n")
	a3, d3 := script(t, "s3", "#!/bin/sh\necho hi\n")
	id1, _, err := r.Start("d/1", a1, d1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Start("d/2", a2, d2, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.StopAll(time.Second) })
	if _, _, err := r.Start("d/3", a3, d3, 0); !errors.Is(err, ErrTooManyRuns) {
		t.Fatalf("third Start err = %v, want ErrTooManyRuns", err)
	}
	// A tile that already has a run isn't a new run.
	if id, existing, err := r.Start("d/1", a1, d1, 0); err != nil || !existing || id != id1 {
		t.Errorf("same tile: %q %v %v", id, existing, err)
	}
	if err := r.Stop(id1); err != nil {
		t.Fatal(err)
	}
	collect(t, r, id1, 10*time.Second)
	id3, _, err := r.Start("d/3", a3, d3, 0)
	if err != nil {
		t.Fatalf("after one ended: %v", err)
	}
	collect(t, r, id3, 10*time.Second)
}

func TestLaunchRechecksTrust(t *testing.T) {
	r := New(testCap)
	a, dir := script(t, "ok", "#!/bin/sh\necho hi\n")
	p := filepath.Join(dir, a.File)
	if err := os.Chmod(p, 0o666); err != nil {
		t.Fatal(err)
	}
	id, _, err := r.Start("d/1", a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	end := endOf(t, collect(t, r, id, 10*time.Second))
	want := "Other users can change " + p + ", so the helper won't run it. Make it yours alone (for example: chmod go-w " + p + ")."
	if end.Status != StatusCouldNotStart || end.Reason != want {
		t.Errorf("end = %+v, want could-not-start with %q", end, want)
	}
	// The folder too.
	a2, dir2 := script(t, "ok2", "#!/bin/sh\necho hi\n")
	if err := os.Chmod(dir2, 0o777); err != nil {
		t.Fatal(err)
	}
	id, _, _ = r.Start("d/2", a2, dir2, 0)
	end = endOf(t, collect(t, r, id, 10*time.Second))
	if end.Status != StatusCouldNotStart || !strings.Contains(end.Reason, "Other users can change the HOPS actions folder "+dir2) {
		t.Errorf("folder end = %+v", end)
	}
}

// The run's reasons say where the helper's log is on that computer (review
// 3.8 S2): the path the helper writes it to, never just its file name.
func TestLogWordsNameTheLogsPlace(t *testing.T) {
	r := New(testCap)
	r.LogPath = `C:\ProgramData\HOPS helper\state\helper.log`
	if got, want := r.LogWords(), `the HOPS helper's log, C:\ProgramData\HOPS helper\state\helper.log on that computer,`; got != want {
		t.Errorf("LogWords() = %q, want %q", got, want)
	}
}

// Task 7.25: HOPS shows the reason of every end, so each is plain sentences;
// the system's own words go to the helper's log only.
func TestEveryEndsReasonIsPlainWords(t *testing.T) {
	var mu sync.Mutex
	var logs []string
	logged := func(text string) bool {
		mu.Lock()
		defer mu.Unlock()
		for _, l := range logs {
			if strings.Contains(l, text) {
				return true
			}
		}
		return false
	}
	newRunner := func() *Runner {
		r := New(testCap)
		r.LogPath = "/var/lib/hops-helper/helper.log"
		r.Logf = func(format string, args ...any) {
			mu.Lock()
			defer mu.Unlock()
			logs = append(logs, fmt.Sprintf(format, args...))
		}
		return r
	}
	const says = "the HOPS helper's log, /var/lib/hops-helper/helper.log on that computer, says "

	// Ended from outside (a signal).
	r := newRunner()
	a, dir := script(t, "killed", "#!/bin/sh\nkill -KILL $$\n")
	id, _, err := r.Start("d/1", a, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := "The script was ended before it finished (for example, it crashed, that computer ran out of memory, or someone there stopped it). Check on that computer whether it did its job; " + says + "what ended it."
	if end := endOf(t, collect(t, r, id, 5*time.Second)); end.Status != StatusFailed || end.ExitCode != nil || end.Reason != want {
		t.Errorf("killed: end %+v, want reason %q", end, want)
	}
	if !logged("signal: killed") {
		t.Errorf("the signal isn't in the log: %q", logs)
	}

	// No script of that name: the words HOPS's page has for it (runs.ts, missing-action).
	id, _, err = r.Start("d/2", actions.Action{Name: "backup"}, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	want = `This computer's HOPS actions folder has no script called "backup".`
	if end := endOf(t, collect(t, r, id, 5*time.Second)); end.Status != StatusMissingAction || end.Reason != want {
		t.Errorf("missing: end %+v, want reason %q", end, want)
	}

	// The record of the run can't be taken out of the ledger (macOS), after a
	// finish and after a stop that left something: whole sentences.
	r = newRunner()
	r.UseLedger(ledgerWith(t), &anyProcs{})
	b, dir := script(t, "waits", "#!/bin/sh\nread x < \"$0.go\"\n")
	fifo := filepath.Join(dir, "waits.sh.go")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	id, _, err = r.Start("d/3", b, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	old := writeLedger
	writeLedger = func(string, []byte) error { return errors.New("disk full") }
	defer func() { writeLedger = old }()
	if err := os.WriteFile(fifo, []byte("go\n"), 0); err != nil {
		t.Fatal(err)
	}
	want = "The HOPS helper couldn't clear its own note of this run. There's nothing to do: it checks the note again the next time it starts; " + says + "why."
	if end := endOf(t, collect(t, r, id, 5*time.Second)); end.Status != StatusFinished || end.Reason != want {
		t.Errorf("ledger: end %+v, want reason %q", end, want)
	}
	if !logged("disk full") {
		t.Errorf("the disk's error isn't in the log: %q", logs)
	}
}
