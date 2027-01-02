package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
)

// anon sends a signed-out request (JSON for POSTs).
func (g *helperRig) anon(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	return g.do(req)
}

func (g *helperRig) startRun(signedIn bool, tile string) *httptest.ResponseRecorder {
	body := `{"dashboardId":"home","tileId":"` + tile + `"}`
	if signedIn {
		return g.admin("POST", "/api/runs", body)
	}
	return g.anon("POST", "/api/runs", body)
}

func runIDOf(t *testing.T, w *httptest.ResponseRecorder) (string, bool) {
	t.Helper()
	var got struct {
		RunID    string `json:"runId"`
		Existing bool   `json:"existing"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.RunID == "" {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	return got.RunID, got.Existing
}

func (g *helperRig) list(signedIn bool) []helpers.RunInfo {
	g.t.Helper()
	var w *httptest.ResponseRecorder
	if signedIn {
		w = g.admin("GET", "/api/runs?dashboardId=home", "")
	} else {
		w = g.anon("GET", "/api/runs?dashboardId=home", "")
	}
	var out []helpers.RunInfo
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		g.t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	return out
}

func linked(t *testing.T) (*helperRig, *fakeHelper) {
	g := newHelperRig(t)
	f := g.newHelper()
	f.link(1)
	return g, f
}

// Runs are asked for by tile id only: an action in the body is ignored; a
// tile that isn't a remote script tile is refused.
func TestRunsStartByTileIDOnly(t *testing.T) {
	g, f := linked(t)
	tile := scriptTile("t1", f.id)
	tile["stopAfterMinutes"] = float64(3)
	g.putTiles(tile, configdoc.Obj{"id": "link1", "name": "Plex", "url": "http://plex.example.lan"})

	w := g.anon("POST", "/api/runs", `{"dashboardId":"home","tileId":"t1","action":"rm-everything","computer":"other"}`)
	id, existing := runIDOf(t, w)
	if existing {
		t.Error("existing on the first start")
	}
	c := f.next()
	if c.Type != "run" || c.RunID != id || c.Action != "say-hello" || c.StopAfterSeconds == nil || *c.StopAfterSeconds != 180 {
		t.Errorf("command %+v", c)
	}
	// A second start while it runs: the same run, nothing new.
	again, existing := runIDOf(t, g.startRun(false, "t1"))
	if again != id || !existing {
		t.Errorf("second start %q %v", again, existing)
	}
	g.wantCode(g.startRun(false, "link1"), 400, "not-a-script-tile", "")
	g.wantCode(g.startRun(false, "nope"), 404, "tile-unknown", "")
	g.wantCode(g.anon("POST", "/api/runs", `{"tileId":"t1"}`), 400, "bad-request", "")
	l := g.list(false)
	if len(l) != 1 || l[0].RunID != id || l[0].TileID != "t1" || l[0].Action != "say-hello" || l[0].Computer != f.id || l[0].State != "running" {
		t.Errorf("list %+v", l)
	}
}

func TestRunsSignedInOnlyTile(t *testing.T) {
	g, f := linked(t)
	tile := scriptTile("t1", f.id)
	tile["signedInOnly"] = true
	g.putTiles(tile)
	g.wantCode(g.startRun(false, "t1"), 401, "sign-in-needed", "Sign in to run this.")
	id, _ := runIDOf(t, g.startRun(true, "t1"))
	f.next()
	g.wantCode(g.startRun(false, "t1"), 401, "sign-in-needed", "Sign in to run this.")
	g.wantCode(g.anon("POST", "/api/runs/"+id+"/stop", `{}`), 401, "sign-in-needed", "")
	g.wantCode(g.anon("GET", "/api/runs/"+id+"/events", ""), 401, "sign-in-needed", "")
	if l := g.list(false); len(l) != 0 {
		t.Errorf("signed-out list shows %+v", l)
	}
	if l := g.list(true); len(l) != 1 || l[0].RunID != id {
		t.Errorf("signed-in list %+v", l)
	}
	if w := g.admin("POST", "/api/runs/"+id+"/stop", `{}`); w.Code != http.StatusNoContent {
		t.Errorf("signed-in stop: %d %s", w.Code, w.Body)
	}
	if c := f.next(); c.Type != "stop" || c.RunID != id {
		t.Errorf("command %+v", c)
	}
}

// A signed-out start of a tile set to Only people signed in to HOPS is refused by the SERVER (not
// only hidden by the page): nothing is sent to the helper, no run is listed, and the "can it run?"
// ask gives the same refusal. The browser's own ask is not trusted (Task 76).
func TestRunsSignedInOnlyRefusedOnServer(t *testing.T) {
	g, f := linked(t)
	tile := scriptTile("t1", f.id)
	tile["signedInOnly"] = true
	g.putTiles(tile)
	g.wantCode(g.startRun(false, "t1"), 401, "sign-in-needed", "Sign in to run this.")
	g.wantCode(g.anon("GET", "/api/runs/tile?dashboardId=home&tileId=t1", ""), 401, "sign-in-needed", "")
	deadline := time.After(300 * time.Millisecond)
	for waiting := true; waiting; {
		select {
		case c := <-f.cmds:
			if c.Type != "ping" {
				t.Fatalf("a refused start sent the helper %+v", c)
			}
		case <-deadline:
			waiting = false
		}
	}
	if l := g.list(true); len(l) != 0 {
		t.Errorf("a refused start is listed: %+v", l)
	}
}

// Safe by default: a tile with NO signedInOnly field (an import, a PUT, a
// hand-written file) is signed-in only. A signed-out run is refused, nothing
// reaches the helper (its computer and script are hidden from a signed-out
// viewer: TestSignedOutConfigHidesScriptAndCheckSecrets). Only an explicit
// false lets visitors run it.
func TestRunsSignedInOnlyWhenFieldAbsent(t *testing.T) {
	g, f := linked(t)
	absent := scriptTile("t-absent", f.id)
	delete(absent, "signedInOnly")
	g.putTiles(absent, scriptTile("t-open", f.id))
	g.wantCode(g.startRun(false, "t-absent"), 401, "sign-in-needed", "Sign in to run this.")
	g.wantCode(g.anon("GET", "/api/runs/tile?dashboardId=home&tileId=t-absent", ""), 401, "sign-in-needed", "")
	deadline := time.After(300 * time.Millisecond)
	for waiting := true; waiting; {
		select {
		case c := <-f.cmds:
			if c.Type != "ping" {
				t.Fatalf("a refused start sent the helper %+v", c)
			}
		case <-deadline:
			waiting = false
		}
	}
	if l := g.list(true); len(l) != 0 {
		t.Errorf("a refused start is listed: %+v", l)
	}
	// Explicit false: visitors may run it.
	id, _ := runIDOf(t, g.startRun(false, "t-open"))
	if c := f.next(); c.Type != "run" || c.RunID != id {
		t.Errorf("command %+v", c)
	}
}

// A signed-in caller's POSTs need the CSRF token; any POST must be JSON.
func TestRunsPostsNeedJSONAndCSRF(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	req := httptest.NewRequest("POST", "/api/runs", strings.NewReader(`{"dashboardId":"home","tileId":"t1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "hops_session="+g.session+"; hops_csrf="+g.csrf)
	if w := g.do(req); w.Code != http.StatusForbidden {
		t.Errorf("signed in without CSRF: %d %s", w.Code, w.Body)
	}
	req = httptest.NewRequest("POST", "/api/runs", strings.NewReader(`{"dashboardId":"home","tileId":"t1"}`))
	req.Header.Set("Content-Type", "text/plain")
	g.wantCode(g.do(req), http.StatusUnsupportedMediaType, "json-only", "")
	if len(g.list(true)) != 0 {
		t.Error("a refused POST started a run")
	}
}

// unknownComputerAnswer is the answer to a refusal for a computer HOPS doesn't have. The tables can't hold such a
// tile (a remote script tile's computer must be paired: phase 3.8), so helpers.Runs' refusal is answered directly.
func unknownComputerAnswer(signedIn bool) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	writeRunError(w, &helpers.Error{Code: helpers.CodeUnknown}, signedIn)
	return w
}

func TestRunsRefusalWording(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	g.wantCode(unknownComputerAnswer(false), 409, "computer-unknown", visitorCantRun)
	g.wantCode(unknownComputerAnswer(true), 409, "computer-unknown", "This tile's computer isn't set up on this HOPS.")

	// Offline: refused at once.
	f.cancel()
	<-f.ended
	deadline := time.Now().Add(5 * time.Second)
	for g.rt.helperReg.Online(f.id) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	start := time.Now()
	g.wantCode(g.startRun(false, "t1"), 409, "computer-offline", "\"pgdev\" isn't connected to HOPS right now. Check it is switched on and the HOPS helper is running.")
	if time.Since(start) > 2*time.Second {
		t.Error("an offline start waited")
	}

	// A helper whose link protocol isn't 1.
	f.link(2)
	g.wantCode(g.startRun(false, "t1"), 409, "helper-outdated", visitorCantRun)
	g.wantCode(g.startRun(true, "t1"), 409, "helper-outdated", "The helper on \"pgdev\" is too old for this HOPS. Update it (Settings › HOPS helpers).")
}

func TestRunsBusyOutput(t *testing.T) {
	g, f := linked(t)
	g.rt.helperRuns.RunCap, g.rt.helperRuns.TotalCap = 1000, 2000
	g.putTiles(scriptTile("a", f.id), scriptTile("b", f.id), scriptTile("c", f.id))
	runIDOf(t, g.startRun(false, "a"))
	runIDOf(t, g.startRun(false, "b"))
	g.wantCode(g.startRun(false, "c"), 503, "busy-output", "HOPS is holding as much script output as it can (8 MB). Try again when a run ends.")
}

// Review Focus 4: 30 new runs a minute per client, then 429.
func TestRunsRateLimitedPerClient(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	for i := 0; i < runsPerMinute; i++ {
		id, existing := runIDOf(t, g.startRun(false, "t1"))
		if existing {
			t.Fatalf("start %d reused a run", i)
		}
		// Reopening it doesn't count.
		runIDOf(t, g.startRun(false, "t1"))
		f.next()
		f.events(helpers.ReportEvent{RunID: id, Seq: 1, Kind: "end", End: &helpers.EndInfo{Status: "finished"}})
	}
	g.wantCode(g.startRun(false, "t1"), 429, "rate-limited", "Too many runs started from here in the last minute. Wait a moment.")
}

// Ruling C: events for a run HOPS doesn't have (it restarted) are taken
// (2xx) and the run never shows.
func TestRunsUnknownRunEventsAcknowledged(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	w := f.report(map[string]any{"events": []helpers.ReportEvent{
		{RunID: "from-before-restart", Seq: 4, Kind: "out", Line: "x"},
		{RunID: "from-before-restart", Seq: 5, Kind: "end", End: &helpers.EndInfo{Status: "finished"}},
	}})
	if w.Code/100 != 2 {
		t.Errorf("report: %d %s", w.Code, w.Body)
	}
	if l := g.list(true); len(l) != 0 {
		t.Errorf("list %+v", l)
	}
	g.wantCode(g.anon("GET", "/api/runs/from-before-restart/events", ""), 404, "run-unknown", "")
}

// Ruling E over the wire: a hello without a run HOPS holds ends it lost.
func TestRunsHelloWithoutRunEndsItLost(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	id, _ := runIDOf(t, g.startRun(false, "t1"))
	f.next()
	f.events(helpers.ReportEvent{RunID: id, Seq: 1, Kind: "out", Line: "x"})
	f.link(1) // the helper restarted: its hello lists no runs
	l := g.list(false)
	if len(l) != 1 || l[0].RunID != id || l[0].State != "lost" || l[0].End == nil ||
		l[0].End.Reason != "The helper on \"pgdev\" restarted, which stops a running script, so this run ended early." {
		t.Errorf("list %+v", l)
	}
}

// The same on a Mac, where the script may run on: HOPS knows the system from the helper's hello (A21-07b).
func TestRunsHelloWithoutRunOnAMacSaysItCantTell(t *testing.T) {
	g, f := linked(t)
	f.os = "darwin"
	f.link(1)
	g.putTiles(scriptTile("t1", f.id))
	id, _ := runIDOf(t, g.startRun(false, "t1"))
	f.next()
	f.events(helpers.ReportEvent{RunID: id, Seq: 1, Kind: "out", Line: "x"})
	f.link(1)
	l := g.list(false)
	if len(l) != 1 || l[0].State != "no-answer" || l[0].End == nil ||
		l[0].End.Reason != "The helper on \"pgdev\" restarted during this run, so HOPS can't tell whether the script finished. It may still be running: look on that computer." {
		t.Errorf("list %+v", l)
	}
}

// Task 6.2, R3-4: a restart, a restore or a factory reset loses sight of the scripts running now, so what those
// questions ask first (GET /api/also-affected) names them.
func TestAlsoAffectedNamesTheRunningScripts(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	read := func() string {
		w := g.admin("GET", "/api/also-affected", "")
		var out map[string]json.RawMessage
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("also affected: %d %s", w.Code, w.Body)
		}
		return string(out["runningScripts"])
	}
	if got := read(); got != "[]" {
		t.Fatalf("nothing runs: %s", got)
	}
	id, _ := runIDOf(t, g.startRun(false, "t1"))
	cmd := f.next()
	if got := read(); got != `[{"action":"`+cmd.Action+`","computerName":"pgdev"}]` {
		t.Fatalf("run %s: %s", id, got)
	}
}

type sseEvent struct {
	id, event, data string
}

// readSSE reads a run's event stream until it ends.
func (g *helperRig) readSSE(runID string, lastID string, on ...chan<- struct{}) (int, []sseEvent) {
	g.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", g.srv.URL+"/api/runs/"+runID+"/events", nil)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		g.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 200 {
		for _, c := range on {
			close(c)
		}
	}
	if ct := resp.Header.Get("Content-Type"); resp.StatusCode == 200 && ct != "text/event-stream" {
		g.t.Errorf("Content-Type %q", ct)
	}
	var out []sseEvent
	var cur sseEvent
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if cur.event != "" {
				out = append(out, cur)
			}
			cur = sseEvent{}
		case strings.HasPrefix(line, "id: "):
			cur.id = line[4:]
		case strings.HasPrefix(line, "event: "):
			cur.event = line[7:]
		case strings.HasPrefix(line, "data: "):
			cur.data = line[6:]
		}
	}
	return resp.StatusCode, out
}

func evText(evs []sseEvent) string {
	var b []string
	for _, e := range evs {
		b = append(b, e.id+":"+e.event+":"+e.data)
	}
	return strings.Join(b, "\n")
}

// The stream: id is the seq, out/err/end (and trimmed when output was
// dropped), resumable with Last-Event-ID; a resent duplicate is never shown
// twice (Review Focus 1).
func TestRunsEventStream(t *testing.T) {
	g, f := linked(t)
	g.rt.helperRuns.RunCap = 3 * (49 + 2) // three 2-byte lines
	g.putTiles(scriptTile("t1", f.id))
	id, _ := runIDOf(t, g.startRun(false, "t1"))
	f.next()

	// Live: a viewer following from the start.
	got := make(chan []sseEvent)
	on := make(chan struct{})
	go func() { _, evs := g.readSSE(id, "", on); got <- evs }()
	g.following(on) // following live before any output comes
	f.events(helpers.ReportEvent{RunID: id, Seq: 1, Kind: "out", Line: "a1"}, helpers.ReportEvent{RunID: id, Seq: 2, Kind: "err", Line: "b2"})
	// The helper reconnects and resends from 1.
	f.events(helpers.ReportEvent{RunID: id, Seq: 1, Kind: "out", Line: "a1"}, helpers.ReportEvent{RunID: id, Seq: 2, Kind: "err", Line: "b2"},
		helpers.ReportEvent{RunID: id, Seq: 3, Kind: "out", Line: "c3"}, helpers.ReportEvent{RunID: id, Seq: 4, Kind: "out", Line: "d4"})
	exit := 0
	f.events(helpers.ReportEvent{RunID: id, Seq: 5, Kind: "end", End: &helpers.EndInfo{Status: "finished", ExitCode: &exit, DurationMs: 12}})
	var live []sseEvent
	select {
	case live = <-got:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream didn't end with the run")
	}
	want := `1:out:{"line":"a1"}
2:err:{"line":"b2"}
3:out:{"line":"c3"}
4:out:{"line":"d4"}
5:end:{"status":"finished","exitCode":0,"durationMs":12}`
	if evText(live) != want {
		t.Errorf("live stream:\n%s\nwant:\n%s", evText(live), want)
	}

	// Late: line 1 was trimmed (the cap holds three lines).
	_, late := g.readSSE(id, "")
	wantLate := `1:trimmed:{"droppedBytes":3,"line":"… earlier output trimmed (1 KB)"}
2:err:{"line":"b2"}
3:out:{"line":"c3"}
4:out:{"line":"d4"}
5:end:{"status":"finished","exitCode":0,"durationMs":12}`
	if evText(late) != wantLate {
		t.Errorf("late stream:\n%s\nwant:\n%s", evText(late), wantLate)
	}
	// Resumed after 3: the rest only.
	_, resumed := g.readSSE(id, "3")
	if evText(resumed) != "4:out:{\"line\":\"d4\"}\n5:end:{\"status\":\"finished\",\"exitCode\":0,\"durationMs\":12}" {
		t.Errorf("resumed:\n%s", evText(resumed))
	}
	if code, _ := g.readSSE("nope", ""); code != http.StatusNotFound {
		t.Errorf("unknown run: %d", code)
	}
}

// An ended run is kept 10 minutes, then gone; the tile's next run replaces it.
func TestRunsEndedRunKeptThenReplaced(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	now := time.Now()
	g.rt.helperRuns.Now = func() time.Time { return now }
	id, _ := runIDOf(t, g.startRun(false, "t1"))
	f.next()
	f.events(helpers.ReportEvent{RunID: id, Seq: 1, Kind: "end", End: &helpers.EndInfo{Status: "failed"}})
	if l := g.list(false); len(l) != 1 || l[0].State != "failed" {
		t.Fatalf("list %+v", l)
	}
	next, existing := runIDOf(t, g.startRun(false, "t1"))
	f.next()
	if next == id || existing {
		t.Fatal("the ended run was reused")
	}
	if l := g.list(false); len(l) != 1 || l[0].RunID != next {
		t.Errorf("after the next run %+v", l)
	}
	f.events(helpers.ReportEvent{RunID: next, Seq: 1, Kind: "end", End: &helpers.EndInfo{Status: "finished"}})
	now = now.Add(10 * time.Minute)
	if l := g.list(false); len(l) != 0 {
		t.Errorf("kept past 10 minutes: %+v", l)
	}
}

// followSignedIn opens a run's stream with the session's cookie and hands over what it gets, line by line; closed when
// the stream ends.
func (g *helperRig) followSignedIn(runID string) <-chan string {
	g.t.Helper()
	return g.follow(runID, "hops_session="+g.session)
}

// follow is followSignedIn for any browser: cookie is what it sends ("": a visitor's).
func (g *helperRig) follow(runID, cookie string) <-chan string {
	g.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	g.t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", g.srv.URL+"/api/runs/"+runID+"/events", nil)
	req.Header.Set("Cookie", cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		g.t.Fatal(err)
	}
	g.t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != 200 {
		g.t.Fatalf("stream answered %d", resp.StatusCode)
	}
	lines := make(chan string, 1000)
	go func() {
		defer close(lines)
		for sc := bufio.NewScanner(resp.Body); sc.Scan(); {
			lines <- sc.Text()
		}
	}()
	return lines
}

// untilLine reads lines until one holds want: false when the stream ended first.
func (g *helperRig) untilLine(lines <-chan string, want string) bool {
	g.t.Helper()
	for {
		select {
		case l, on := <-lines:
			if !on {
				return false
			}
			if strings.Contains(l, want) {
				return true
			}
		case <-time.After(5 * time.Second):
			g.t.Fatalf("neither %q nor the stream's end after 5 seconds", want)
		}
	}
}

// following waits until the viewer that closes on (readSSE) follows its run live: HOPS answers a viewer only once it
// follows.
func (g *helperRig) following(on <-chan struct{}) {
	g.t.Helper()
	select {
	case <-on:
	case <-time.After(5 * time.Second):
		g.t.Fatal("the viewer isn't following the run after 5 seconds")
	}
}

// R37-1: a sign-in that has ended ends what it had open. A browser that follows a run while signed in is asked about again
// at every heartbeat, as a new stream is: after the sign-in ended, a signed-in-only tile's output stops and the stream
// closes, and a run visitors may see goes on, as a visitor's.
func TestAnOpenStreamEndsWithItsSignIn(t *testing.T) {
	g, f := linked(t)
	old := sseHeartbeat
	sseHeartbeat = 50 * time.Millisecond
	t.Cleanup(func() { sseHeartbeat = old })
	secret, open := scriptTile("secret", f.id), scriptTile("open", f.id)
	secret["signedInOnly"] = true
	g.putTiles(secret, open)

	say := func(run string, seq uint64, line string) {
		f.events(helpers.ReportEvent{RunID: run, Seq: seq, Kind: "out", Line: line})
	}

	secretRun, _ := runIDOf(t, g.startRun(true, "secret"))
	f.next()
	openRun, _ := runIDOf(t, g.startRun(true, "open"))
	f.next()
	onSecret, onOpen := g.followSignedIn(secretRun), g.followSignedIn(openRun)
	say(secretRun, 1, "signed in")
	say(openRun, 1, "signed in")
	if !g.untilLine(onSecret, "signed in") || !g.untilLine(onOpen, "signed in") || !g.untilLine(onSecret, ": ping") {
		t.Fatal("a stream opened signed in ended while the sign-in was good")
	}

	if w := g.admin("POST", "/api/auth/logout", ""); w.Code != 200 {
		t.Fatalf("sign out: %d %s", w.Code, w.Body)
	}
	// Within a heartbeat or 2 the stream is closed: 40 more are waited for, so the line below comes after them.
	for range 40 {
		if !g.untilLine(onSecret, ": ping") {
			break
		}
	}
	say(secretRun, 2, "after the sign-in ended")
	say(openRun, 2, "for visitors")
	if g.untilLine(onSecret, "after the sign-in ended") {
		t.Error("a signed-in-only tile's output was sent to a browser that is no longer signed in")
	}
	if !g.untilLine(onOpen, "for visitors") {
		t.Error("the stream of a run visitors may see ended with the sign-in")
	}
	// Asking again: the answer the page already knows as a sign-in that ended.
	g.wantCode(g.anon("GET", "/api/runs/"+secretRun+"/events", ""), http.StatusUnauthorized, "sign-in-needed", "")
}

// The sign-in of an open stream can't be checked (HOPS can't read its database): the stream ends, whoever may see the run,
// and asking again says why.
func TestAnOpenStreamEndsWhenItsSignInCantBeChecked(t *testing.T) {
	g, f := linked(t)
	old := sseHeartbeat
	sseHeartbeat = 50 * time.Millisecond
	t.Cleanup(func() { sseHeartbeat = old })
	g.putTiles(scriptTile("open", f.id))
	id, _ := runIDOf(t, g.startRun(true, "open"))
	f.next()
	lines := g.followSignedIn(id)
	if !g.untilLine(lines, ": ping") {
		t.Fatal("the stream ended while the sign-in was good")
	}
	if _, err := signInDB(t).Exec("ALTER TABLE sessions RENAME TO sessions_gone"); err != nil {
		t.Fatal(err)
	}
	for n := 0; g.untilLine(lines, ": ping"); n++ {
		if n == 40 {
			t.Fatal("the stream goes on though its sign-in can't be checked")
		}
	}
	g.wantCode(g.admin("GET", "/api/runs/"+id+"/events", ""), http.StatusServiceUnavailable, "sign-in-unreadable", "")
}

func TestRunsSignedInStopNeedsCSRF(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	id, _ := runIDOf(t, g.startRun(true, "t1"))
	f.next()
	req := httptest.NewRequest("POST", "/api/runs/"+id+"/stop", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "hops_session="+g.session+"; hops_csrf="+g.csrf)
	if w := g.do(req); w.Code != http.StatusForbidden {
		t.Errorf("signed-in stop without CSRF: %d %s", w.Code, w.Body)
	}
	select {
	case c := <-f.cmds:
		if c.Type == "stop" {
			t.Error("a refused stop was sent")
		}
	case <-time.After(50 * time.Millisecond):
	}
}

// M2: one client may hold at most 8 event streams open at once.
func TestRunsEventStreamsPerClient(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	id, _ := runIDOf(t, g.startRun(false, "t1"))
	f.next()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < streamsPerClientMax; i++ {
		req, _ := http.NewRequestWithContext(ctx, "GET", g.srv.URL+"/api/runs/"+id+"/events", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("stream %d: %v %v", i, err, resp)
		}
		defer resp.Body.Close()
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", g.srv.URL+"/api/runs/"+id+"/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("ninth stream: %d", resp.StatusCode)
	}
}

// I2: a re-pair kicks the old link; if the helper never links again its
// run ends (HOPS can't tell how) after the countdown and the tile is free again.
func TestRunsRepairWithoutReconnectEndsTheRun(t *testing.T) {
	g, f := linked(t)
	g.rt.helperReg.OfflineGrace = 20 * time.Millisecond
	g.putTiles(scriptTile("t1", f.id))
	id, _ := runIDOf(t, g.startRun(false, "t1"))
	f.next()
	code := g.mintCode()
	if w := g.pair(code, f.repair(code)); w.Code != 200 {
		t.Fatalf("re-pair: %d %s", w.Code, w.Body)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		l := g.list(false)
		if len(l) == 1 && l[0].RunID == id && l[0].State == helpers.StatusNoAnswer {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run never ended: %+v", l)
		}
		time.Sleep(5 * time.Millisecond)
	}
	// The tile isn't held by a run that will never end.
	g.wantCode(g.startRun(false, "t1"), 409, "computer-offline", "\"pgdev\" isn't connected to HOPS right now. Check it is switched on and the HOPS helper is running.")
}

// I1: a graceful shutdown with a linked helper and a browser following a
// run finishes at once, not after its timeout.
func TestShutdownEndsLinksAndStreams(t *testing.T) {
	g := newHelperRig(t)
	srv := httptest.NewUnstartedServer(g.h)
	srv.Config.RegisterOnShutdown(g.rt.CloseStreams)
	srv.Start()
	t.Cleanup(srv.Close)
	g.srv = srv
	f := g.newHelper()
	f.link(1)
	g.putTiles(scriptTile("t1", f.id))
	id, _ := runIDOf(t, g.startRun(false, "t1"))
	f.next()
	streamDone := make(chan struct{})
	on := make(chan struct{})
	go func() { g.readSSE(id, "", on); close(streamDone) }()
	g.following(on)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	began := time.Now()
	if err := srv.Config.Shutdown(ctx); err != nil {
		t.Fatalf("graceful shutdown failed: %v", err)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("shutdown took %s", took)
	}
	for _, ch := range []chan struct{}{f.ended, streamDone} {
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal("a stream stayed open after shutdown")
		}
	}
}

// Task 5: a refusal about a known computer names it ("computer"), so the
// page can word it with the tile's own action.
func TestRunsRefusalNamesTheComputer(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	f.cancel()
	<-f.ended
	deadline := time.Now().Add(5 * time.Second)
	for g.rt.helperReg.Online(f.id) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	var body map[string]string
	w := g.startRun(false, "t1")
	if json.Unmarshal(w.Body.Bytes(), &body) != nil || body["computer"] != "pgdev" || body["error"] != "computer-offline" {
		t.Errorf("offline refusal %d %s", w.Code, w.Body)
	}
	body = nil
	w = unknownComputerAnswer(false)
	if json.Unmarshal(w.Body.Bytes(), &body) != nil || body["error"] != "computer-unknown" {
		t.Errorf("unknown refusal %d %s", w.Code, w.Body)
	}
	if _, has := body["computer"]; has {
		t.Errorf("an unknown computer has no name to give: %s", w.Body)
	}
}

// Task 5: GET /api/runs/tile says which computer a tile runs on (for the
// "Run '<name>' on <computer>?" question), or the refusal a start would
// get, and starts nothing.
func TestRunsTileCheck(t *testing.T) {
	g, f := linked(t)
	gated := scriptTile("gated", f.id)
	gated["signedInOnly"] = true
	g.putTiles(scriptTile("t1", f.id), gated,
		configdoc.Obj{"id": "link1", "name": "Plex", "url": "http://plex.example.lan"})

	w := g.anon("GET", "/api/runs/tile?dashboardId=home&tileId=t1", "")
	var got map[string]string
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got["computerName"] != "pgdev" || got["computer"] != f.id {
		t.Errorf("check: %d %s", w.Code, w.Body)
	}
	if len(g.list(true)) != 0 {
		t.Error("a check started a run")
	}
	g.wantCode(unknownComputerAnswer(false), 409, "computer-unknown", "")
	g.wantCode(g.anon("GET", "/api/runs/tile?dashboardId=home&tileId=gated", ""), 401, "sign-in-needed", "")
	if w := g.admin("GET", "/api/runs/tile?dashboardId=home&tileId=gated", ""); w.Code != 200 {
		t.Errorf("signed-in check of a signed-in-only tile: %d %s", w.Code, w.Body)
	}
	g.wantCode(g.anon("GET", "/api/runs/tile?dashboardId=home&tileId=link1", ""), 400, "not-a-script-tile", "")
	g.wantCode(g.anon("GET", "/api/runs/tile?dashboardId=home&tileId=nope", ""), 404, "tile-unknown", "")
	g.wantCode(g.anon("GET", "/api/runs/tile?dashboardId=home", ""), 400, "bad-request", "")
	if w := g.anon("POST", "/api/runs/tile", "{}"); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", w.Code)
	}

	f.cancel()
	<-f.ended
	deadline := time.Now().Add(5 * time.Second)
	for g.rt.helperReg.Online(f.id) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	g.wantCode(g.anon("GET", "/api/runs/tile?dashboardId=home&tileId=t1", ""), 409, "computer-offline", "")
}

// Fix round 1 (m5): GET /api/runs/tile is held to tileChecksPerMinute per client.
func TestRunsTileCheckRateLimited(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	for i := 0; i < tileChecksPerMinute; i++ {
		if w := g.anon("GET", "/api/runs/tile?dashboardId=home&tileId=t1", ""); w.Code != 200 {
			t.Fatalf("check %d: %d %s", i, w.Code, w.Body)
		}
	}
	g.wantCode(g.anon("GET", "/api/runs/tile?dashboardId=home&tileId=t1", ""), 429, "rate-limited",
		"Too many tile checks from here in the last minute. Wait a moment.")
	if len(g.list(false)) != 0 {
		t.Error("a check started a run")
	}
}

// Fix round 1 (m2/m3): every /api/runs answer names this start of HOPS, so a
// page can tell a restart from a run that ended long ago.
func TestRunsAnswersCarryTheBootID(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	want := g.rt.bootID
	if want == "" {
		t.Fatal("no boot id")
	}
	for _, w := range []*httptest.ResponseRecorder{
		g.startRun(false, "t1"),
		g.anon("GET", "/api/runs?dashboardId=home", ""),
		g.anon("GET", "/api/runs/0123456789abcdef0123456789abcdef/events", ""),
		g.anon("GET", "/api/runs/tile?dashboardId=home&tileId=t1", ""),
	} {
		if got := w.Header().Get("X-HOPS-Boot-Id"); got != want {
			t.Errorf("%d %s: boot id %q, want %q", w.Code, w.Body, got, want)
		}
	}
}

// The remote script tiles' dots: GET /api/runs/computers says, for each remote script
// tile on a dashboard, whether its computer is connected now, from the live
// link (never a probe). A signed-in-only tile is absent for a signed-out
// caller: nothing of its computer reaches them.
func TestRunsComputerStates(t *testing.T) {
	g, f := linked(t)
	gated := scriptTile("gated", f.id)
	gated["signedInOnly"] = true
	g.putTiles(scriptTile("t1", f.id), gated,
		configdoc.Obj{"id": "link1", "name": "Plex", "url": "http://plex.example.lan"})

	states := func(signedIn bool) map[string]helpers.ComputerState {
		t.Helper()
		var w *httptest.ResponseRecorder
		if signedIn {
			w = g.admin("GET", "/api/runs/computers?dashboardId=home", "")
		} else {
			w = g.anon("GET", "/api/runs/computers?dashboardId=home", "")
		}
		var got struct {
			Tiles map[string]helpers.ComputerState `json:"tiles"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Tiles == nil {
			t.Fatalf("computers: %d %s", w.Code, w.Body)
		}
		if strings.Contains(w.Body.String(), "link1") {
			t.Errorf("a link tile is not a remote script tile: %s", w.Body)
		}
		return got.Tiles
	}

	anon := states(false)
	if anon["t1"] != (helpers.ComputerState{State: "online", Computer: f.id, ComputerName: "pgdev"}) {
		t.Errorf("online tile: %+v", anon["t1"])
	}
	// A computer HOPS doesn't have: helpers' TestComputerStatesUnknownAndNoComputer (the tables can't hold one).
	if _, has := anon["gated"]; has || len(anon) != 1 {
		t.Errorf("a signed-out caller is told about a signed-in-only tile: %+v", anon)
	}
	if w := g.anon("GET", "/api/runs/computers?dashboardId=home", ""); strings.Contains(w.Body.String(), "gated") {
		t.Errorf("signed-out answer names the signed-in-only tile: %s", w.Body)
	}
	if in := states(true); in["gated"] != (helpers.ComputerState{State: "online", Computer: f.id, ComputerName: "pgdev"}) || len(in) != 2 {
		t.Errorf("signed in: %+v", in)
	}
	if len(g.list(true)) != 0 {
		t.Error("asking started a run")
	}

	// Offline: said as soon as the link is gone.
	f.cancel()
	<-f.ended
	deadline := time.Now().Add(5 * time.Second)
	for g.rt.helperReg.Online(f.id) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := states(false)["t1"]; got != (helpers.ComputerState{State: "offline", Computer: f.id, ComputerName: "pgdev"}) {
		t.Errorf("offline tile: %+v", got)
	}
	// A helper whose link protocol isn't this HOPS's: outdated, linked or not.
	f.link(2)
	if got := states(true)["t1"]; got != (helpers.ComputerState{State: "outdated", Computer: f.id, ComputerName: "pgdev"}) {
		t.Errorf("outdated helper: %+v", got)
	}

	// The answer differs signed in and out: never cached or shared (as /api/runs/tile).
	for _, path := range []string{"/api/runs/computers?dashboardId=home", "/api/runs/tile?dashboardId=home&tileId=t1"} {
		w := g.anon("GET", path, "")
		if w.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(w.Header().Get("Vary"), "Cookie") {
			t.Errorf("%s: Cache-Control %q Vary %q", path, w.Header().Get("Cache-Control"), w.Header().Get("Vary"))
		}
	}
	g.wantCode(g.anon("GET", "/api/runs/computers", ""), 400, "bad-request", "")
	g.wantCode(g.anon("GET", "/api/runs/computers?dashboardId=nope", ""), 404, "dashboard-unknown", "")
	if w := g.anon("POST", "/api/runs/computers", "{}"); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", w.Code)
	}
}

// A dashboard with no remote script tiles answers an empty list (it is one), and
// a broken helpers table is an error, never an empty list.
func TestRunsComputerStatesEmptyAndFailure(t *testing.T) {
	g := newHelperRig(t)
	g.putTiles(configdoc.Obj{"id": "link1", "name": "Plex", "url": "http://plex.example.lan"})
	if w := g.anon("GET", "/api/runs/computers?dashboardId=home", ""); w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"tiles":{}}` {
		t.Errorf("no remote script tiles: %d %s", w.Code, w.Body)
	}
	g.putTiles(scriptTile("t1", g.newHelper().id))
	if _, err := g.sdb.Exec(`ALTER TABLE helpers RENAME TO helpers_gone`); err != nil {
		t.Fatal(err)
	}
	g.wantCode(g.anon("GET", "/api/runs/computers?dashboardId=home", ""), 500, "server-error", "")
}
