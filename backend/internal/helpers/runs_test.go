package helpers

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type rig struct {
	comps *fakeComputers
	reg   *Registry
	runs  *Runs
	clk   *clock
	now   map[string]TileRef // tiles set otherwise now than open to everyone, by tile id
	id    string             // pgdev's helper id
	conn  *Conn
}

// fakeComputers are the paired computers as the tables would answer (store/helpers.go).
type fakeComputers struct {
	mu  sync.Mutex
	m   map[string]Computer
	err error // a failed read
}

func (f *fakeComputers) set(c Computer) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.m[c.ID] = c
}

func (f *fakeComputers) Computer(id string) (Computer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return Computer{}, f.err
	}
	c, ok := f.m[id]
	if !ok {
		return Computer{}, ErrNotFound
	}
	return c, nil
}

func (f *fakeComputers) Computers() ([]Computer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	out := make([]Computer, 0, len(f.m))
	for _, c := range f.m {
		out = append(out, c)
	}
	return out, nil
}

func newRig(t *testing.T) *rig {
	t.Helper()
	const id = "h-pgdev"
	comps := &fakeComputers{m: map[string]Computer{id: {ID: id, Name: "pgdev"}}}
	reg := NewRegistry()
	g := &rig{comps: comps, reg: reg, clk: &clock{t: t0}, now: map[string]TileRef{}, id: id}
	g.runs = NewRuns(comps, reg, g.tilesNow)
	g.runs.Now = g.clk.now
	g.conn = reg.Connect(id)
	return g
}

// tilesNow answers as the tables would: every run's tile is there and open to everyone, unless g.now says otherwise. It
// takes the runs' lock, so a read made while it is held would hang the test.
func (g *rig) tilesNow(dashboardID string) (map[string]TileRef, error) {
	g.runs.mu.Lock()
	defer g.runs.mu.Unlock()
	out := map[string]TileRef{}
	for _, ru := range g.runs.runs {
		if ru.dashboardID == dashboardID {
			out[ru.tileID] = TileRef{ShowOutput: true}
			if t, set := g.now[ru.tileID]; set {
				out[ru.tileID] = t
			}
		}
	}
	return out, nil
}

// visible is Visible, its tiles read.
func (g *rig) visible(dashboardID string, by Caller) []RunInfo {
	l, err := g.runs.Visible(dashboardID, by)
	if err != nil {
		panic(err)
	}
	return l
}

func (g *rig) tile(n string) TileRef {
	return TileRef{DashboardID: "home", TileID: n, Computer: g.id, Action: "say-hello", ShowOutput: true}
}

// next takes the next command queued on the rig's link.
func (g *rig) next(t *testing.T) Command {
	t.Helper()
	select {
	case c := <-g.conn.Commands():
		return c
	default:
		t.Fatal("no command queued")
		return Command{}
	}
}

func (g *rig) start(t *testing.T, tile TileRef) string {
	t.Helper()
	id, existing, err := g.runs.Start(tile, Caller{SignedIn: true})
	if err != nil || existing {
		t.Fatalf("Start = %q %v %v", id, existing, err)
	}
	g.next(t)
	return id
}

func out(run string, seq uint64, line string) ReportEvent {
	return ReportEvent{RunID: run, Seq: seq, Kind: "out", Line: line}
}

func end(run string, seq uint64, status string) ReportEvent {
	return ReportEvent{RunID: run, Seq: seq, Kind: "end", End: &EndInfo{Status: status, DurationMs: 5}}
}

func lines(evs []Event) string {
	var b []string
	for _, e := range evs {
		switch e.Kind {
		case "end":
			b = append(b, "end:"+e.End.Status)
		default:
			b = append(b, e.Kind+":"+e.Line)
		}
	}
	return strings.Join(b, "|")
}

func replay(t *testing.T, g *rig, run string, after uint64) []Event {
	t.Helper()
	evs, _, cancel, err := g.runs.Subscribe(run, Caller{SignedIn: true}, after)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	return evs
}

func TestRunsStartByTileSendsTheTilesAction(t *testing.T) {
	g := newRig(t)
	tile := g.tile("t1")
	tile.StopAfterMinutes = 2
	id, existing, err := g.runs.Start(tile, Caller{})
	if err != nil || existing || id == "" {
		t.Fatalf("Start = %q %v %v", id, existing, err)
	}
	cmd := g.next(t)
	if cmd.Type != "run" || cmd.RunID != id || cmd.Action != "say-hello" || cmd.StopAfterSeconds == nil || *cmd.StopAfterSeconds != 120 {
		t.Errorf("command %+v", cmd)
	}
	// The tile's run is going: a second start gets it, starts nothing.
	again, existing, err := g.runs.Start(tile, Caller{Admit: func() bool { t.Error("a reopen counted as a start"); return true }})
	if err != nil || !existing || again != id {
		t.Errorf("second Start = %q %v %v", again, existing, err)
	}
	select {
	case c := <-g.conn.Commands():
		t.Errorf("second start queued %+v", c)
	default:
	}
	v := g.visible("home", Caller{})
	if len(v) != 1 || v[0].RunID != id || v[0].TileID != "t1" || v[0].State != StateRunning || v[0].Computer != g.id || v[0].ComputerName != "pgdev" {
		t.Errorf("Visible = %+v", v)
	}
	if len(g.visible("other", Caller{})) != 0 {
		t.Error("another dashboard sees it")
	}
}

func TestRunsRefusals(t *testing.T) {
	g := newRig(t)
	if _, _, err := g.runs.Start(TileRef{DashboardID: "home", TileID: "x", Computer: "gone", Action: "a"}, Caller{}); Code(err) != CodeUnknown {
		t.Errorf("unknown computer: %v", err)
	}
	if _, _, err := g.runs.Start(TileRef{DashboardID: "home", TileID: "x", Action: "a"}, Caller{}); Code(err) != CodeUnknown {
		t.Errorf("no computer: %v", err)
	}
	if _, _, err := g.runs.Start(g.tile("t1"), Caller{Admit: func() bool { return false }}); Code(err) != CodeRateLimited {
		t.Errorf("rate limited: %v", err)
	}

	// Offline: refused at once, never a wait, and nothing is left behind.
	g.reg.Disconnect(g.conn)
	done := make(chan error)
	go func() { _, _, err := g.runs.Start(g.tile("t1"), Caller{}); done <- err }()
	select {
	case err := <-done:
		e, _ := err.(*Error)
		if Code(err) != CodeOffline || e.Computer != "pgdev" {
			t.Errorf("offline: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Start waited for an offline computer")
	}
	if len(g.visible("home", Caller{SignedIn: true})) != 0 {
		t.Error("a refused run is listed")
	}

	// A helper speaking another link protocol.
	g.comps.set(Computer{ID: g.id, Name: "pgdev", Protocol: 2})
	g.conn = g.reg.Connect(g.id)
	if _, _, err := g.runs.Start(g.tile("t1"), Caller{}); Code(err) != CodeOutdated {
		t.Errorf("outdated: %v", err)
	}
}

func TestRunsSignedInOnlyGate(t *testing.T) {
	g := newRig(t)
	tile := g.tile("t1")
	tile.SignedInOnly = true
	anon := Caller{}
	if _, _, err := g.runs.Start(tile, anon); Code(err) != CodeSignIn {
		t.Fatalf("signed-out start: %v", err)
	}
	id := g.start(t, tile)
	if _, _, err := g.runs.Start(tile, anon); Code(err) != CodeSignIn {
		t.Errorf("signed-out start of a going run: %v", err)
	}
	if err := g.runs.Stop(id, anon); Code(err) != CodeSignIn {
		t.Errorf("signed-out stop: %v", err)
	}
	if _, _, _, err := g.runs.Subscribe(id, anon, 0); Code(err) != CodeSignIn {
		t.Errorf("signed-out events: %v", err)
	}
	if v := g.visible("home", anon); len(v) != 0 {
		t.Errorf("signed-out list shows %+v", v)
	}
	if v := g.visible("home", Caller{SignedIn: true}); len(v) != 1 {
		t.Errorf("signed-in list %+v", v)
	}
}

func TestRunsTrimToRunCap(t *testing.T) {
	g := newRig(t)
	g.runs.RunCap = 1000
	id := g.start(t, g.tile("t1"))
	line := strings.Repeat("x", 51) // costs 51 + 1 + 48 = 100
	var evs []ReportEvent
	for i := uint64(1); i <= 15; i++ {
		evs = append(evs, out(id, i, line))
	}
	g.runs.Accept(g.id, evs)
	got := replay(t, g, id, 0)
	if len(got) != 11 || got[0].Kind != "trimmed" || got[0].Seq != 5 || got[0].DroppedBytes != 5*52 || got[1].Seq != 6 {
		t.Fatalf("replay %d events, first %+v", len(got), got[0])
	}
	if got[0].Line != "… earlier output trimmed (1 KB)" {
		t.Errorf("note %q", got[0].Line)
	}
	// A viewer that already has line 5 or later sees no marker.
	if got := replay(t, g, id, 5); len(got) != 10 || got[0].Seq != 6 {
		t.Errorf("resume after 5: %d, first %+v", len(got), got[0])
	}
	if got := replay(t, g, id, 12); len(got) != 3 || got[0].Seq != 13 {
		t.Errorf("resume after 12: %+v", got)
	}
}

func TestRunsTotalCapBusy(t *testing.T) {
	g := newRig(t)
	g.runs.RunCap, g.runs.TotalCap = 1000, 3000
	a := g.start(t, g.tile("a"))
	g.start(t, g.tile("b"))
	g.start(t, g.tile("c"))
	_, _, err := g.runs.Start(g.tile("d"), Caller{})
	if e, _ := err.(*Error); e == nil || e.Code != CodeBusy {
		t.Fatalf("fourth run: %v", err)
	}
	// An ended run counts only what it holds, and goes first when room is
	// needed.
	g.runs.Accept(g.id, []ReportEvent{out(a, 1, "hi"), end(a, 2, "finished")})
	g.clk.add(time.Minute)
	d := g.start(t, g.tile("d"))
	if d == "" {
		t.Fatal("no room after a run ended")
	}
	for _, v := range g.visible("home", Caller{}) {
		if v.RunID == a {
			t.Error("the ended run wasn't made room for")
		}
	}
}

func TestRunsEndedKeptTenMinutesThenGoneAndReplaced(t *testing.T) {
	g := newRig(t)
	id := g.start(t, g.tile("t1"))
	g.runs.Accept(g.id, []ReportEvent{out(id, 1, "hello"), end(id, 2, "finished")})
	v := g.visible("home", Caller{})
	if len(v) != 1 || v[0].State != "finished" || v[0].End == nil || v[0].End.DurationMs != 5 {
		t.Fatalf("Visible %+v", v)
	}
	if got := lines(replay(t, g, id, 0)); got != "out:hello|end:finished" {
		t.Errorf("replay %s", got)
	}
	// The end is given again to a viewer already past it.
	if got := lines(replay(t, g, id, 2)); got != "end:finished" {
		t.Errorf("replay past the end %s", got)
	}
	g.clk.add(10*time.Minute - time.Second)
	if len(g.visible("home", Caller{})) != 1 {
		t.Fatal("gone before 10 minutes")
	}
	g.clk.add(time.Second)
	if len(g.visible("home", Caller{})) != 0 {
		t.Fatal("kept past 10 minutes")
	}
	if _, _, _, err := g.runs.Subscribe(id, Caller{}, 0); Code(err) != CodeNoRun {
		t.Errorf("gone run: %v", err)
	}

	// Replaced by the tile's next run.
	first := g.start(t, g.tile("t2"))
	g.runs.Accept(g.id, []ReportEvent{end(first, 1, "failed")})
	second := g.start(t, g.tile("t2"))
	v = g.visible("home", Caller{})
	if len(v) != 1 || v[0].RunID != second {
		t.Errorf("after the next run %+v", v)
	}
}

// Review Focus 1: a helper that reconnects re-sends from the last seq HOPS
// acknowledged; HOPS keeps one continuous output.
func TestRunsResendDropsDuplicates(t *testing.T) {
	g := newRig(t)
	id := g.start(t, g.tile("t1"))
	g.runs.Accept(g.id, []ReportEvent{out(id, 1, "a"), out(id, 2, "b")})
	g.runs.Accept(g.id, []ReportEvent{out(id, 1, "a"), out(id, 2, "b"), out(id, 3, "c"), end(id, 4, "finished")})
	g.runs.Accept(g.id, []ReportEvent{out(id, 3, "c"), end(id, 4, "finished")})
	if got := lines(replay(t, g, id, 0)); got != "out:a|out:b|out:c|end:finished" {
		t.Errorf("replay %s", got)
	}
}

// Ruling C: events for a run HOPS doesn't have (it restarted) are taken
// without a fuss and the run never shows; another helper can't add output
// to a run that isn't its own.
func TestRunsUnknownAndForeignEvents(t *testing.T) {
	g := newRig(t)
	g.runs.Accept(g.id, []ReportEvent{out("from-before-restart", 7, "x"), end("from-before-restart", 8, "finished")})
	if v := g.visible("home", Caller{SignedIn: true}); len(v) != 0 {
		t.Errorf("unknown run listed %+v", v)
	}
	id := g.start(t, g.tile("t1"))
	g.runs.Accept("someone-else", []ReportEvent{out(id, 1, "injected")})
	if got := lines(replay(t, g, id, 0)); got != "" {
		t.Errorf("foreign output kept: %s", got)
	}
}

// Ruling E: a hello that doesn't list a run queued on an earlier link ends
// it lost; one queued on the hello's own link is left alone.
func TestRunsHelloEndsMissingRunsLost(t *testing.T) {
	g := newRig(t)
	gen1 := g.reg.Hello(g.id, 1)
	kept := g.start(t, g.tile("kept"))
	lost := g.start(t, g.tile("lost"))
	g.runs.Accept(g.id, []ReportEvent{out(lost, 1, "half way")}) // it did run
	g.runs.Hello(g.id, nil, gen1)                                // same link: neither judged
	if v := g.visible("home", Caller{}); v[0].State != StateRunning || v[1].State != StateRunning {
		t.Fatalf("judged on its own link: %+v", v)
	}

	g.conn = g.reg.Connect(g.id) // the helper reconnects (it restarted)
	gen2 := g.reg.Hello(g.id, 1)
	fresh := g.start(t, g.tile("fresh")) // queued on the new link before the hello came
	g.runs.Hello(g.id, []string{kept}, gen2)
	states := map[string]RunInfo{}
	for _, v := range g.visible("home", Caller{}) {
		states[v.RunID] = v
	}
	if states[kept].State != StateRunning || states[fresh].State != StateRunning {
		t.Errorf("kept/fresh %+v %+v", states[kept], states[fresh])
	}
	l := states[lost]
	if l.State != StatusLost || l.End == nil || l.End.Reason != "The helper on \"pgdev\" restarted, which stops a running script, so this run ended early." {
		t.Errorf("lost %+v", l)
	}
	if got := lines(replay(t, g, lost, 0)); got != "out:half way|end:lost" {
		t.Errorf("lost replay %s", got)
	}
	// Its late output is dropped.
	g.runs.Accept(g.id, []ReportEvent{out(lost, 2, "late")})
	if got := lines(replay(t, g, lost, 0)); got != "out:half way|end:lost" {
		t.Errorf("late output kept: %s", got)
	}
}

// On a Mac a script ends with its helper only when the helper stops it itself: one killed outright leaves its script
// running (nothing there ends it, as systemd and Windows do), and HOPS can't tell which it was (A21-07b).
func TestRunsHelloAfterAMacsHelperRestartedSaysItCantTell(t *testing.T) {
	g := newRig(t)
	g.comps.set(Computer{ID: g.id, Name: "imac", OS: "darwin"})
	g.reg.Hello(g.id, 1)
	id := g.start(t, g.tile("t1"))
	g.runs.Accept(g.id, []ReportEvent{out(id, 1, "half way")})
	g.conn = g.reg.Connect(g.id)
	g.runs.Hello(g.id, nil, g.reg.Hello(g.id, 1))
	v := g.visible("home", Caller{})[0]
	want := "The helper on \"imac\" restarted during this run, so HOPS can't tell whether the script finished. " +
		"It may still be running: look on that computer."
	if v.State != StatusNoAnswer || v.End == nil || v.End.Reason != want {
		t.Errorf("state %q, end %+v; want %s, %q", v.State, v.End, StatusNoAnswer, want)
	}
}

// A run nothing ever came back from may never have started: the link was dropping as HOPS sent it, and the helper that
// comes back, with no restart, knows nothing of it. HOPS says it can't tell, never that the helper restarted or that the
// run ended early (A19-1).
func TestRunsHelloWithoutARunThatSentNothingSaysItCantTell(t *testing.T) {
	g := newRig(t)
	g.reg.Hello(g.id, 1)
	g.start(t, g.tile("t1")) // queued on the dying link
	g.conn = g.reg.Connect(g.id)
	g.runs.Hello(g.id, nil, g.reg.Hello(g.id, 1))
	v := g.visible("home", Caller{})[0]
	if want := "\"pgdev\" sent nothing back during this run, so HOPS can't tell whether the script started. Look on that computer."; v.State != StatusNoAnswer || v.End == nil || v.End.Reason != want {
		t.Errorf("state %q, end %+v; want %s, %q", v.State, v.End, StatusNoAnswer, want)
	}
}

func TestRunsStopWithNoWordSaysItCantTell(t *testing.T) {
	g := newRig(t)
	g.runs.StopLost = 30 * time.Millisecond
	id := g.start(t, g.tile("t1"))
	if err := g.runs.Stop(id, Caller{}); err != nil {
		t.Fatal(err)
	}
	if c := g.next(t); c.Type != "stop" || c.RunID != id {
		t.Errorf("command %+v", c)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		v := g.visible("home", Caller{})
		if v[0].State == StatusNoAnswer {
			// HOPS doesn't know why there was no answer, so it says neither that the helper restarted nor that the script
			// stopped (Task 6.2, R3-5): a computer that dropped off the network runs it on.
			if v[0].End.Reason != "\"pgdev\" didn't answer Stop, so HOPS can't tell whether the script stopped. Look on that computer." {
				t.Errorf("reason %q", v[0].End.Reason)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("never lost")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// A stop the helper answers ends as the helper says.
	g.runs.StopLost = time.Hour
	id2 := g.start(t, g.tile("t2"))
	g.runs.Stop(id2, Caller{})
	g.runs.Accept(g.id, []ReportEvent{end(id2, 1, "stopped")})
	for _, v := range g.visible("home", Caller{}) {
		if v.RunID == id2 && v.State != "stopped" {
			t.Errorf("state %s", v.State)
		}
	}
	// Stopping an ended run is fine; an offline computer says so.
	if err := g.runs.Stop(id2, Caller{}); err != nil {
		t.Errorf("stop ended: %v", err)
	}
	id3 := g.start(t, g.tile("t3"))
	g.reg.Disconnect(g.conn)
	if err := g.runs.Stop(id3, Caller{}); Code(err) != CodeOffline {
		t.Errorf("stop offline: %v", err)
	}
	if err := g.runs.Stop("nope", Caller{}); Code(err) != CodeNoRun {
		t.Errorf("stop unknown: %v", err)
	}
}

// A computer off the network for OfflineGrace: its script probably runs on (the helper stops none when its link goes), so
// the run ends with HOPS saying it can't tell, never as one that ended early (A19-2).
func TestRunsHelperGoneSaysItCantTell(t *testing.T) {
	g := newRig(t)
	g.reg.OfflineGrace = 10 * time.Millisecond
	id := g.start(t, g.tile("t1"))
	g.reg.Disconnect(g.conn)
	deadline := time.Now().Add(5 * time.Second)
	for g.visible("home", Caller{})[0].State == StateRunning {
		if time.Now().After(deadline) {
			t.Fatal("never ended")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := lines(replay(t, g, id, 0)); got != "end:no-answer" {
		t.Errorf("replay %s", got)
	}
	ri := g.visible("home", Caller{})[0]
	if want := fmt.Sprintf("\"%s\" stopped answering while \"%s\" ran, so HOPS can't tell whether the script finished. Look on that computer.", ri.ComputerName, ri.Action); ri.End == nil || ri.End.Reason != want {
		t.Errorf("reason %+v, want %q", ri.End, want)
	}
}

// The same when the computer is removed from HOPS during the run: nothing stopped its script.
func TestRunsHelperRemovedSaysItCantTell(t *testing.T) {
	g := newRig(t)
	g.start(t, g.tile("t1"))
	g.runs.HelperRemoved(g.id)
	ri := g.visible("home", Caller{})[0]
	if want := "\"pgdev\" was removed from HOPS during this run, so HOPS can't tell whether the script finished. Look on that computer."; ri.State != StatusNoAnswer || ri.End == nil || ri.End.Reason != want {
		t.Errorf("state %q, end %+v; want %s, %q", ri.State, ri.End, StatusNoAnswer, want)
	}
}

func TestRunsLiveAndCutOff(t *testing.T) {
	g := newRig(t)
	id := g.start(t, g.tile("t1"))
	_, live, cancel, err := g.runs.Subscribe(id, Caller{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	g.runs.Accept(g.id, []ReportEvent{out(id, 1, "a")})
	if e := <-live; e.Seq != 1 || e.Line != "a" {
		t.Errorf("live %+v", e)
	}
	// A viewer that falls behind is cut off (never blocks the broker) and
	// picks up again from its last seq.
	var evs []ReportEvent
	for i := uint64(2); i < 2+subQueue+10; i++ {
		evs = append(evs, out(id, i, "x"))
	}
	g.runs.Accept(g.id, evs)
	n := 0
	for range live {
		n++
	}
	if n != subQueue {
		t.Errorf("queued %d before the cut, want %d", n, subQueue)
	}
	rest := replay(t, g, id, uint64(1+n))
	if len(rest) != 10 || rest[0].Seq != uint64(2+n) {
		t.Errorf("resume: %d, first %+v", len(rest), rest[0])
	}
	// The end closes a live viewer.
	_, live2, cancel2, _ := g.runs.Subscribe(id, Caller{}, 1000)
	defer cancel2()
	g.runs.Accept(g.id, []ReportEvent{end(id, 1000, "finished")})
	if e := <-live2; e.Kind != "end" {
		t.Errorf("got %+v", e)
	}
	if _, open := <-live2; open {
		t.Error("still open after the end")
	}
}

// Two starts of one tile at once: one run, the other gets it as existing.
func TestRunsConcurrentStartOneRun(t *testing.T) {
	g := newRig(t)
	type res struct {
		id       string
		existing bool
		err      error
	}
	out := make(chan res, 2)
	for i := 0; i < 2; i++ {
		go func() {
			id, ex, err := g.runs.Start(g.tile("t1"), Caller{})
			out <- res{id, ex, err}
		}()
	}
	a, b := <-out, <-out
	if a.err != nil || b.err != nil || a.id != b.id || a.existing == b.existing {
		t.Errorf("starts %+v %+v", a, b)
	}
	if len(g.visible("home", Caller{})) != 1 {
		t.Error("two runs")
	}
}

// M1: a viewer that doesn't read is cut off once its queue holds more than
// a run's cap of output, never holding trimmed output alive.
func TestRunsSlowViewerCutOffByBytes(t *testing.T) {
	g := newRig(t)
	g.runs.RunCap = 1000
	id := g.start(t, g.tile("t1"))
	_, live, cancel, _ := g.runs.Subscribe(id, Caller{}, 0)
	defer cancel()
	for i := uint64(1); i <= 20; i++ {
		g.runs.Accept(g.id, []ReportEvent{out(id, i, strings.Repeat("x", 100))})
	}
	n := 0
	for range live {
		n++
	}
	if n == 0 || n*(100+eventOverhead) > 1000+100+eventOverhead {
		t.Errorf("%d events queued before the cut", n)
	}
}

func TestRunsStopAfterMinutesHeldToSevenDays(t *testing.T) {
	g := newRig(t)
	tile := g.tile("t1")
	tile.StopAfterMinutes = 1 << 62
	g.runs.Start(tile, Caller{})
	if c := g.next(t); c.StopAfterSeconds == nil || *c.StopAfterSeconds != MaxStopAfterMinutes*60 {
		t.Errorf("command %+v", c)
	}
}

// recordHandler keeps every slog record it is given.
type recordHandler struct {
	mu   sync.Mutex
	recs []slog.Record
}

func (h *recordHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *recordHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.recs = append(h.recs, r.Clone())
	return nil
}
func (h *recordHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *recordHandler) WithGroup(string) slog.Handler      { return h }

// take returns the Warn records since the last take, as attr maps.
func (h *recordHandler) take() []map[string]slog.Value {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []map[string]slog.Value
	for _, r := range h.recs {
		if r.Level != slog.LevelWarn {
			continue
		}
		m := map[string]slog.Value{"msg": slog.StringValue(r.Message)}
		r.Attrs(func(a slog.Attr) bool { m[a.Key] = a.Value; return true })
		out = append(out, m)
	}
	h.recs = nil
	return out
}

// Task 6.2, R3-4: a hello that lists runs HOPS doesn't have (HOPS restarted while they ran) is one log line with how
// many, never dropped without a word; the ids are the helper's own, so they aren't named. One with none is quiet.
func TestHelloWithRunsHOPSDoesntHaveIsLoggedOnce(t *testing.T) {
	h := &recordHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(h))
	defer slog.SetDefault(prev)
	g := newRig(t)
	id := g.start(t, g.tile("t1"))
	g.runs.Hello(g.id, []string{id}, 0)
	if recs := h.take(); len(recs) != 0 {
		t.Fatalf("a hello with the run HOPS has: %v", recs)
	}
	g.runs.Hello(g.id, []string{"old-1", id, "old-2"}, 0)
	recs := h.take()
	if len(recs) != 1 || recs[0]["count"].Int64() != 2 || recs[0]["helper"].String() != g.id || strings.Contains(fmt.Sprint(recs[0]), "old-1") {
		t.Fatalf("2 runs HOPS doesn't have: %v, want 1 record with count 2 and the helper", recs)
	}
}

// The runs going on now, for the questions before a restart, a restore or a factory reset: whatever dashboard they are
// on, oldest first, none that ended.
func TestRunning(t *testing.T) {
	g := newRig(t)
	if got := g.runs.Running(); len(got) != 0 {
		t.Fatalf("nothing runs: %+v", got)
	}
	first := g.start(t, g.tile("t1"))
	g.clk.add(time.Second)
	other := g.tile("t2")
	other.DashboardID, other.Action, other.SignedInOnly = "work", "backup", true
	g.start(t, other)
	got := g.runs.Running()
	if len(got) != 2 || got[0] != (RunningScript{Action: "say-hello", ComputerName: "pgdev"}) ||
		got[1] != (RunningScript{Action: "backup", ComputerName: "pgdev"}) {
		t.Fatalf("running: %+v", got)
	}
	g.runs.Accept(g.id, []ReportEvent{end(first, 1, "finished")})
	if got := g.runs.Running(); len(got) != 1 || got[0].Action != "backup" {
		t.Fatalf("after the first ended: %+v", got)
	}
}

// Ruling C, L5: output HOPS can't place is logged as one summary line per
// helper at most once a minute, carrying how many events were dropped, so
// a flood of made-up run ids can't flood the log.
func TestAcceptUnknownFloodLogsOncePerMinute(t *testing.T) {
	h := &recordHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(h))
	defer slog.SetDefault(prev)
	g := newRig(t)

	flood := func(n int, tag string) []ReportEvent {
		evs := make([]ReportEvent, n)
		for i := range evs {
			evs[i] = out(fmt.Sprintf("%s-%d", tag, i), 1, "x")
		}
		return evs
	}
	g.runs.Accept(g.id, flood(12000, "a"))
	recs := h.take()
	if len(recs) != 1 {
		t.Fatalf("%d Warn records, want 1: %v", len(recs), recs)
	}
	if c := recs[0]["count"]; c.Int64() != 12000 {
		t.Errorf("count = %v, want 12000", c)
	}
	if recs[0]["helper"].String() != g.id || !strings.Contains(recs[0]["why"].String(), "no such run") {
		t.Errorf("record %v", recs[0])
	}
	if strings.Contains(fmt.Sprint(recs[0]), "a-0") {
		t.Errorf("the summary names a helper-sent run id: %v", recs[0])
	}

	g.clk.add(30 * time.Second)
	g.runs.Accept(g.id, flood(500, "b"))
	if recs := h.take(); len(recs) != 0 {
		t.Fatalf("logged again within the minute: %v", recs)
	}
	g.clk.add(31 * time.Second) // t0+61s
	g.runs.Accept(g.id, flood(7, "c"))
	recs = h.take()
	if len(recs) != 1 || recs[0]["count"].Int64() != 507 {
		t.Fatalf("after the minute: %v, want 1 record with count 507 (500 held over + 7)", recs)
	}
}

func kinds(evs []Event) []string {
	var out []string
	for _, e := range evs {
		out = append(out, e.Kind)
	}
	return out
}

// A tile with "Show what the script prints" Off: a signed-out viewer gets
// only the end, in the replay and live; a signed-in one gets everything.
func TestSubscribeShowOutputOffSignedOutGetsEndOnly(t *testing.T) {
	g := newRig(t)
	g.runs.RunCap = 3 * (49 + 2) // three 2-byte lines, so a trimmed marker is due
	tile := g.tile("t1")
	tile.ShowOutput = false
	id := g.start(t, tile)

	anon := Caller{SignedIn: false}
	admin := Caller{SignedIn: true}
	_, liveAnon, cancelAnon, err := g.runs.Subscribe(id, anon, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer cancelAnon()
	_, liveAdmin, cancelAdmin, err := g.runs.Subscribe(id, admin, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer cancelAdmin()

	// One line at a time, the signed-in viewer reading each as it comes (a
	// viewer holding more than the run's cap is cut off).
	var gotAdmin []Event
	for i, l := range []string{"a1", "b2", "c3", "d4"} {
		g.runs.Accept(g.id, []ReportEvent{out(id, uint64(i+1), l)})
		gotAdmin = append(gotAdmin, <-liveAdmin)
	}
	// Mid-run replay for a late signed-out viewer: nothing (no end yet), no trimmed marker.
	if evs, _, cancel, err := g.runs.Subscribe(id, anon, 0); err != nil || len(evs) != 0 {
		t.Errorf("mid-run signed-out replay %v %v", kinds(evs), err)
	} else {
		cancel()
	}
	g.runs.Accept(g.id, []ReportEvent{end(id, 5, "finished")})

	var gotAnon []Event
	for e := range liveAnon {
		gotAnon = append(gotAnon, e)
	}
	for e := range liveAdmin {
		gotAdmin = append(gotAdmin, e)
	}
	if k := strings.Join(kinds(gotAnon), ","); k != "end" {
		t.Errorf("signed-out live kinds %s", k)
	}
	if k := strings.Join(kinds(gotAdmin), ","); k != "out,out,out,out,end" {
		t.Errorf("signed-in live kinds %s", k)
	}

	evs, _, cancel, err := g.runs.Subscribe(id, anon, 0)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if k := strings.Join(kinds(evs), ","); k != "end" {
		t.Errorf("signed-out replay kinds %s", k)
	}
	if k := strings.Join(kinds(replay(t, g, id, 0)), ","); k != "trimmed,out,out,out,end" {
		t.Errorf("signed-in replay kinds %s", k)
	}
}

// Minor 1 (review): when a helper's link goes, the dropped-output count
// held since the last summary line is written out with when it started,
// and the helper's tally is forgotten.
func TestHelperGoneFlushesDroppedCount(t *testing.T) {
	h := &recordHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(h))
	defer slog.SetDefault(prev)
	g := newRig(t)
	g.runs.Accept(g.id, []ReportEvent{out("gone-1", 1, "x")})
	if recs := h.take(); len(recs) != 1 {
		t.Fatalf("first drop: %v", recs)
	}
	g.clk.add(10 * time.Second)
	held := g.clk.now()
	g.runs.Accept(g.id, []ReportEvent{out("gone-2", 1, "x"), out("gone-3", 1, "x")})
	if recs := h.take(); len(recs) != 0 {
		t.Fatalf("logged within the minute: %v", recs)
	}
	g.runs.helperGone(g.id)
	recs := h.take()
	if len(recs) != 1 || recs[0]["count"].Int64() != 2 || !recs[0]["since"].Time().Equal(held) {
		t.Fatalf("on link gone: %v, want 1 record, count 2, since %v", recs, held)
	}
	g.runs.mu.Lock()
	_, kept := g.runs.unknownByHelper[g.id]
	g.runs.mu.Unlock()
	if kept {
		t.Error("the helper's tally was kept")
	}
	g.runs.helperGone(g.id)
	if recs := h.take(); len(recs) != 0 {
		t.Errorf("nothing held, still logged: %v", recs)
	}
}

// Ruling R30 (owner, 2026-12-09): the trimmed note's size is a count in the one number style.
func TestTrimNoteCountsInTheOneNumberStyle(t *testing.T) {
	if got := TrimNote(2048 * 1024); got != "… earlier output trimmed (2,048 KB)" {
		t.Errorf("TrimNote = %q", got)
	}
}

// The computers can't be read: Check, Start and ComputerStates fail with that, never "not set up on this HOPS".
func TestRunsComputersUnreadableIsAnError(t *testing.T) {
	g := newRig(t)
	g.comps.err = fmt.Errorf("the tables can't be read")
	if _, err := g.runs.Check(g.tile("t1"), Caller{}); err == nil || Code(err) == CodeUnknown {
		t.Errorf("Check: %v", err)
	}
	if _, _, err := g.runs.Start(g.tile("t1"), Caller{}); err == nil || Code(err) == CodeUnknown {
		t.Errorf("Start: %v", err)
	}
	if states, err := g.runs.ComputerStates([]TileRef{g.tile("t1")}, Caller{}); err == nil || states != nil {
		t.Errorf("ComputerStates: %v %v", states, err)
	}
}

// A tile naming a computer HOPS doesn't have, or none, has the dot "unknown" and names that computer ("" for none).
// The tables can't hold such a tile (a remote script tile's computer must be paired: phase 3.8), so this is checked
// here.
func TestComputerStatesUnknownAndNoComputer(t *testing.T) {
	g := newRig(t)
	ghost := TileRef{DashboardID: "home", TileID: "ghost", Computer: "no-such-helper"}
	bare := TileRef{DashboardID: "home", TileID: "bare"}
	states, err := g.runs.ComputerStates([]TileRef{ghost, bare}, Caller{})
	if err != nil || len(states) != 2 || states["ghost"] != (ComputerState{State: StateUnknown, Computer: "no-such-helper"}) ||
		states["bare"] != (ComputerState{State: StateUnknown, Computer: ""}) {
		t.Errorf("states %+v %v", states, err)
	}
	if b, _ := json.Marshal(states["bare"]); string(b) != `{"state":"unknown","computer":""}` {
		t.Errorf("no computer is written %s", b)
	}
}

// Task 9.95, H1: a change of the tile while a viewer's ask is reading it is never missed: the tile is read again, and the
// lines a signed-out viewer hadn't taken go with the cut. A signed-in viewer is left alone, and nothing is read for it.
func TestATileChangedWhileItIsReadIsReadAgain(t *testing.T) {
	g := newRig(t)
	id := g.start(t, g.tile("t1"))
	admin := Caller{SignedIn: true}
	_, live, cancel, err := g.runs.Subscribe(id, Caller{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	_, liveAdmin, cancelAdmin, err := g.runs.Subscribe(id, admin, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer cancelAdmin()
	g.runs.Accept(g.id, []ReportEvent{out(id, 1, "not taken yet")})

	reads := 0
	g.runs.tilesNow = func(dashboardID string) (map[string]TileRef, error) {
		reads++
		tiles, err := g.tilesNow(dashboardID)
		if reads == 1 { // saved just after this read
			g.now["t1"] = TileRef{SignedInOnly: true, ShowOutput: true}
			g.runs.TilesChanged()
		}
		return tiles, err
	}
	if _, _, _, err := g.runs.Subscribe(id, Caller{}, 0); Code(err) != CodeSignIn || reads != 2 {
		t.Errorf("signed out: %v after %d reads, want %s after 2", err, reads, CodeSignIn)
	}
	if e, open := <-live; open {
		t.Errorf("the open viewer was sent %+v after the change", e)
	}
	g.runs.Accept(g.id, []ReportEvent{out(id, 2, "after")})
	if a, b := <-liveAdmin, <-liveAdmin; a.Seq != 1 || b.Seq != 2 {
		t.Errorf("the signed-in viewer got %+v, %+v", a, b)
	}
	if l := g.visible("home", admin); len(l) != 1 || g.runs.Stop(id, admin) != nil || reads != 2 {
		t.Errorf("signed in: list %+v, %d reads, want 2 still", l, reads)
	}
}
