package api

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
)

// Task 9.95, H1: a run already started follows its tile as it is set NOW as well as it was at the start, the stricter of
// the two, for everyone who isn't signed in: in the list of runs, for its output (a stream already open included) and for
// Stop. Every change is made as the admin's page makes it, so what tells the open streams is tested too; the heartbeat
// stays at its 15 seconds, so nothing here passes by waiting for it.

// editTile changes tile id of home as the editor's Save does (change gets its script part); remove takes it away.
func (g *helperRig) editTile(id string, change func(script map[string]any)) {
	g.t.Helper()
	d := wireOf(g.t, g.h, g.session, "home")
	tab := d["tabs"].([]any)[0].(map[string]any)
	var left []any
	for _, raw := range tab["items"].([]any) {
		it := raw.(map[string]any)
		if it["id"] == id {
			if change == nil {
				continue
			}
			change(it["script"].(map[string]any))
		}
		left = append(left, it)
	}
	tab["items"] = left
	if code, body := send(g.t, g.h, http.MethodPut, "/api/dashboards/home", saveBody(d, d["revision"]), g.session, g.csrf); code != http.StatusOK {
		g.t.Fatalf("save home: %d %v", code, body)
	}
}

func setScript(key string, value any) func(map[string]any) {
	return func(s map[string]any) { s[key] = value }
}

func (f *fakeHelper) says(run string, seq uint64, line string) {
	f.events(helpers.ReportEvent{RunID: run, Seq: seq, Kind: "out", Line: line})
}

func (f *fakeHelper) ends(run string, seq uint64) {
	f.events(helpers.ReportEvent{RunID: run, Seq: seq, Kind: "end", End: &helpers.EndInfo{Status: "finished"}})
}

// askEvents asks, signed out, for a run's output, and hangs up after 2 seconds when HOPS follows the run instead of
// refusing.
func (g *helperRig) askEvents(id string) *httptest.ResponseRecorder {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return g.do(httptest.NewRequest("GET", "/api/runs/"+id+"/events", nil).WithContext(ctx))
}

// wantClosed: a signed-out caller is sent nothing of run id, and can't stop it; code is the refusal they get.
func (g *helperRig) wantClosed(what, id string, status int, code string) {
	g.t.Helper()
	if l := g.list(false); len(l) != 0 {
		g.t.Errorf("%s: a visitor's list shows %+v", what, l)
	}
	g.wantCode(g.askEvents(id), status, code, "")
	g.wantCode(g.anon("POST", "/api/runs/"+id+"/stop", `{}`), status, code, "")
	if l := g.list(true); len(l) != 1 || l[0].RunID != id {
		g.t.Errorf("%s: the admin's list shows %+v", what, l)
	}
}

func TestATileSetToSignedInOnlyClosesItsRunsAtOnce(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id), scriptTile("t2", f.id))
	id, _ := runIDOf(t, g.startRun(false, "t1"))
	f.next()
	visitor, admin := g.follow(id, ""), g.followSignedIn(id)
	f.says(id, 1, "before")
	if !g.untilLine(visitor, "before") || !g.untilLine(admin, "before") {
		t.Fatal("a stream ended before the change")
	}

	g.editTile("t1", setScript("signedInOnly", true))
	f.says(id, 2, "after")
	if g.untilLine(visitor, "after") {
		t.Error("a visitor's open stream was sent a line printed after the tile was set to signed in only")
	}
	if !g.untilLine(admin, "after") {
		t.Error("the admin's stream ended with the change")
	}
	g.wantClosed("running", id, http.StatusUnauthorized, "sign-in-needed")

	f.ends(id, 3)
	g.wantClosed("just ended", id, http.StatusUnauthorized, "sign-in-needed")
}

func TestATileThatHidesItsOutputHidesItAtOnce(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	id, _ := runIDOf(t, g.startRun(false, "t1"))
	f.next()
	visitor := g.follow(id, "")
	f.says(id, 1, "before")
	if !g.untilLine(visitor, "before") {
		t.Fatal("the stream ended before the change")
	}

	g.editTile("t1", setScript("showOutput", false))
	f.says(id, 2, "after")
	f.ends(id, 3)
	sawEnd := false
	for l := range visitor {
		if strings.Contains(l, "after") {
			t.Error("a visitor's open stream was sent a line printed after the output was hidden")
		}
		sawEnd = sawEnd || l == "event: end"
	}
	if !sawEnd {
		t.Error("the visitor's stream wasn't told the run's end")
	}
	if _, evs := g.readSSE(id, ""); len(evs) != 1 || evs[0].event != "end" {
		t.Errorf("a visitor asking again is sent %s, want the end only", evText(evs))
	}
	if l := g.list(false); len(l) != 1 {
		t.Errorf("the run is still a visitor's to see: %+v", l)
	}
}

func TestLooseningATileNeverOpensAnOlderRun(t *testing.T) {
	g, f := linked(t)
	closed, hidden := scriptTile("closed", f.id), scriptTile("hidden", f.id)
	closed["signedInOnly"], hidden["showOutput"] = true, false
	g.putTiles(closed, hidden)
	closedRun, _ := runIDOf(t, g.startRun(true, "closed"))
	f.next()
	hiddenRun, _ := runIDOf(t, g.startRun(true, "hidden"))
	f.next()
	f.says(closedRun, 1, "secret")
	f.says(hiddenRun, 1, "secret")

	g.editTile("closed", setScript("signedInOnly", false))
	g.editTile("hidden", setScript("showOutput", true))
	f.ends(hiddenRun, 2)
	g.wantCode(g.askEvents(closedRun), http.StatusUnauthorized, "sign-in-needed", "")
	g.wantCode(g.anon("POST", "/api/runs/"+closedRun+"/stop", `{}`), http.StatusUnauthorized, "sign-in-needed", "")
	if _, evs := g.readSSE(hiddenRun, ""); len(evs) != 1 || evs[0].event != "end" {
		t.Errorf("a visitor is sent %s of a run whose output was hidden, want the end only", evText(evs))
	}
	if l := g.list(false); len(l) != 1 || l[0].RunID != hiddenRun {
		t.Errorf("a visitor's list shows %+v, want the one that was open to them", l)
	}
}

// Every way a tile goes: taken away in the editor, its dashboard deleted or replaced by an import, a factory reset. A
// visitor's open stream ends at once, and the run is one HOPS doesn't have (the answer a made-up run gets).
func TestADeletedTileClosesItsRunsToVisitors(t *testing.T) {
	admin := func(method, path, body string) func(*testing.T, *helperRig) {
		return func(t *testing.T, g *helperRig) {
			if w := g.admin(method, path, body); w.Code != http.StatusOK {
				t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
			}
		}
	}
	for name, remove := range map[string]func(*testing.T, *helperRig){
		"the tile deleted":      func(_ *testing.T, g *helperRig) { g.editTile("t1", nil) },
		"its dashboard deleted": admin("DELETE", "/api/dashboards/home?revision=1", ""),
		"a factory reset":       admin("POST", "/api/config/reset", ""),
		"its dashboard replaced by an import": func(t *testing.T, g *helperRig) {
			c := &apiClient{t: t, h: g.h, token: g.session, csrf: g.csrf}
			code, file := c.raw("GET", "/api/config/export?dashboardId=home", nil, "")
			if code != http.StatusOK {
				t.Fatalf("export: %d %s", code, file)
			}
			file = bytes.ReplaceAll(file, []byte(`"t1"`), []byte(`"t9"`))
			if code, body := c.importFileWith(file, map[string]string{"choices": `["replace"]`, "targets": `["home"]`, "revisions": `[1]`}); code != http.StatusOK {
				t.Fatalf("import: %d %v", code, body)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			g, f := linked(t)
			g.putTiles(scriptTile("t1", f.id), scriptTile("t2", f.id))
			id, _ := runIDOf(t, g.startRun(false, "t1"))
			f.next()
			visitor := g.follow(id, "")
			f.says(id, 1, "before")
			if !g.untilLine(visitor, "before") {
				t.Fatal("the stream ended before the change")
			}
			remove(t, g)
			f.says(id, 2, "after")
			if g.untilLine(visitor, "after") {
				t.Error("a visitor's open stream was sent a line printed after the tile went")
			}
			g.wantClosed(name, id, http.StatusNotFound, "run-unknown")
			if _, held := g.rt.helperRuns.DashboardOf(id); !held {
				t.Error("the run itself went: nothing was tested")
			}
		})
	}
}

// The tile's settings can't be read: a fault, said and logged, never an open run or an empty list.
func TestRunsCloseToVisitorsWhenTheTileCantBeRead(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id))
	id, _ := runIDOf(t, g.startRun(false, "t1"))
	f.next()
	f.says(id, 1, "secret")
	if _, err := g.sdb.ExecContext(context.Background(), "ALTER TABLE script_tiles RENAME TO script_tiles_gone"); err != nil {
		t.Fatal(err)
	}
	logged := 0
	old := slog.Default()
	slog.SetDefault(slog.New(handlerFunc(func(r slog.Record) {
		if r.Level == slog.LevelError && r.Message == "script run request failed" {
			logged++
		}
	})))
	t.Cleanup(func() { slog.SetDefault(old) })
	const words = "HOPS can't do that right now. Try again in a minute."
	g.wantCode(g.anon("GET", "/api/runs?dashboardId=home", ""), http.StatusInternalServerError, "server-error", words)
	g.wantCode(g.askEvents(id), http.StatusInternalServerError, "server-error", words)
	g.wantCode(g.anon("POST", "/api/runs/"+id+"/stop", `{}`), http.StatusInternalServerError, "server-error", words)
	if logged != 3 {
		t.Errorf("logged %d times, want once for each of the 3", logged)
	}
	if l := g.list(true); len(l) != 1 {
		t.Errorf("the admin's list shows %+v", l)
	}
	if w := g.admin("POST", "/api/runs/"+id+"/stop", `{}`); w.Code != http.StatusNoContent {
		t.Errorf("the admin's Stop: %d %s", w.Code, w.Body)
	}
}

// A save that changes nothing of the tile a visitor follows: their stream goes on, each line sent once.
func TestAnotherTilesChangeLeavesAVisitorsStream(t *testing.T) {
	g, f := linked(t)
	g.putTiles(scriptTile("t1", f.id), scriptTile("t2", f.id))
	id, _ := runIDOf(t, g.startRun(false, "t1"))
	f.next()
	visitor := g.follow(id, "")
	f.says(id, 1, "line 1")
	g.editTile("t2", setScript("signedInOnly", true))
	f.says(id, 2, "line 2")
	g.editTile("t2", nil)
	f.ends(id, 3)
	var got []string
	for l := range visitor {
		if strings.HasPrefix(l, "id: ") {
			got = append(got, l)
		}
	}
	if strings.Join(got, ",") != "id: 1,id: 2,id: 3" {
		t.Errorf("the visitor was sent %v, want 1, 2 and the end, once each", got)
	}
}
