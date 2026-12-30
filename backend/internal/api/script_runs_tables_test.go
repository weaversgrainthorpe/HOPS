package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.8 a3: script runs read their tiles from the tables, never the old copy.

// putLab saves, through the store, the dashboard "lab" (Admin only when adminOnly) with the remote script tile
// "lab-run" set to Anyone on computer, inside a folder "box" with a signed-in-only remote script tile "lab-gated"
// beside it.
func (g *helperRig) putLab(computer string, adminOnly bool) {
	g.t.Helper()
	box := &store.Item{ID: "box", Kind: store.KindFolder, Name: "Tools", Folder: &store.Folder{Open: true, ShowTitle: true,
		Items: []*store.Item{
			{ID: "lab-run", Kind: store.KindScript, Name: "Back up",
				Script: &store.Script{Computer: computer, Action: "backup.sh", ShowOutput: true, WhenClicked: "run"}},
			{ID: "lab-gated", Kind: store.KindScript, Name: "Wipe",
				Script: &store.Script{Computer: computer, Action: "wipe.sh", ShowOutput: true, WhenClicked: "run", SignedInOnly: true}},
		}}}
	w, h := store.FolderMinCells(box)
	box.Placement = &store.Placement{X: 0, Y: 0, W: w, H: h}
	lab := &store.Dashboard{ID: "lab", Name: "Lab", Path: "/lab", AdminOnly: adminOnly,
		Tabs: []*store.Tab{{ID: "lab-main", Name: "Main", Items: []*store.Item{box}}}}
	if _, err := store.SaveDashboard(g.t.Context(), g.sdb, lab, 0); err != nil {
		g.t.Fatalf("save lab: %v", err)
	}
}

// A tile saved through the tables runs, even inside a folder; the tile check and the dots read the same tile.
func TestRunsReadTheTablesTile(t *testing.T) {
	g, f := linked(t)
	g.putLab(f.id, false)
	w := g.anon("POST", "/api/runs", `{"dashboardId":"lab","tileId":"lab-run"}`)
	id, _ := runIDOf(t, w)
	if c := f.next(); c.Type != "run" || c.RunID != id || c.Action != "backup.sh" {
		t.Errorf("command %+v", c)
	}
	if w := g.anon("GET", "/api/runs/tile?dashboardId=lab&tileId=lab-run", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"computerName":"pgdev"`) {
		t.Errorf("check: %d %s", w.Code, w.Body)
	}
	g.wantCode(g.anon("GET", "/api/runs/tile?dashboardId=lab&tileId=lab-gated", ""), 401, "sign-in-needed", "")
	g.wantCode(g.anon("GET", "/api/runs/tile?dashboardId=lab&tileId=box", ""), 400, "not-a-script-tile", "")
}

// One ask covers the whole dashboard's dots, folders included; a signed-in-only tile is absent for a signed-out
// caller.
func TestRunsDotsReadTheTables(t *testing.T) {
	g, f := linked(t)
	g.putLab(f.id, false)
	dots := func(w *httptest.ResponseRecorder) map[string]helpers.ComputerState {
		t.Helper()
		var got struct {
			Tiles map[string]helpers.ComputerState `json:"tiles"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Tiles == nil {
			t.Fatalf("dots: %d %s", w.Code, w.Body)
		}
		return got.Tiles
	}
	online := helpers.ComputerState{State: "online", Computer: f.id, ComputerName: "pgdev"}
	anon := dots(g.anon("GET", "/api/runs/computers?dashboardId=lab", ""))
	if len(anon) != 1 || anon["lab-run"] != online {
		t.Errorf("signed out: %+v", anon)
	}
	if in := dots(g.admin("GET", "/api/runs/computers?dashboardId=lab", "")); len(in) != 2 || in["lab-run"] != online || in["lab-gated"] != online {
		t.Errorf("signed in: %+v", in)
	}
}

// An Admin only dashboard's tile is unknown to a viewer: start, check and dots answer exactly as a made-up
// dashboard does. The admin still runs it.
func TestRunsAdminOnlyTableTileUnknownToViewer(t *testing.T) {
	g, f := linked(t)
	g.putLab(f.id, true)
	sameAsMadeUp(t, "start", g.anon("POST", "/api/runs", `{"dashboardId":"lab","tileId":"lab-run"}`),
		g.anon("POST", "/api/runs", `{"dashboardId":"nosuchdash9","tileId":"lab-run"}`))
	sameAsMadeUp(t, "check", g.anon("GET", "/api/runs/tile?dashboardId=lab&tileId=lab-run", ""),
		g.anon("GET", "/api/runs/tile?dashboardId=nosuchdash9&tileId=lab-run", ""))
	sameAsMadeUp(t, "dots", g.anon("GET", "/api/runs/computers?dashboardId=lab", ""),
		g.anon("GET", "/api/runs/computers?dashboardId=nosuchdash9", ""))
	if w := g.admin("GET", "/api/runs/computers?dashboardId=lab", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "lab-run") {
		t.Errorf("admin dots: %d %s", w.Code, w.Body)
	}
	id, _ := runIDOf(t, g.admin("POST", "/api/runs", `{"dashboardId":"lab","tileId":"lab-run"}`))
	if c := f.next(); c.RunID != id {
		t.Errorf("admin run: %+v", c)
	}
}

// Tables that can't be read: start, check and dots say HOPS can't read its dashboards, never "no such tile" or an
// empty dot list.
func TestRunsTablesUnreadableAreSaid(t *testing.T) {
	g, f := linked(t)
	g.putLab(f.id, false)
	if _, err := g.sdb.Exec(`ALTER TABLE dashboards RENAME TO dashboards_gone`); err != nil {
		t.Fatal(err)
	}
	const run = "HOPS can't read its dashboards right now, so it can't run this. Try again in a moment."
	const dots = "HOPS can't read its dashboards right now. Reload the page in a moment."
	for _, signedIn := range []bool{false, true} {
		send := g.anon
		if signedIn {
			send = g.admin
		}
		g.wantCode(send("POST", "/api/runs", `{"dashboardId":"lab","tileId":"lab-run"}`), 503, "config-unreadable", run)
		g.wantCode(send("GET", "/api/runs/tile?dashboardId=lab&tileId=lab-run", ""), 503, "config-unreadable", run)
		g.wantCode(send("GET", "/api/runs/computers?dashboardId=lab", ""), 503, "config-unreadable", dots)
	}
}
