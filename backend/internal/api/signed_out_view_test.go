package api

import (
	"encoding/json"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
)

// The signed-out view of the dashboards: a signed-in-only script tile's
// computer, script and time limit, and every status check's "page must
// contain" text and up codes, are an admin's alone.

const (
	secretComputer = "c0ffee00c0ffee00c0ffee00c0ffee00"
	secretAction   = "restart.sh"
	secretText     = "hunter2"
	secretCodes    = "200-299"
)

// seedSecrets stores dashboard "home" (revision 1) with a signed-in-only
// script tile, a public script tile and a link tile whose check has rules.
func seedSecrets(t *testing.T, g *helperRig, publicComputer string) {
	t.Helper()
	children := []any{
		configdoc.Obj{"kind": "tile", "id": "sio", "type": "sshScript", "name": "Restart",
			"computer": secretComputer, "action": secretAction, "stopAfterMinutes": float64(5), "signedInOnly": true},
		configdoc.Obj{"kind": "tile", "id": "pub", "type": "sshScript", "name": "Say hello",
			"computer": publicComputer, "action": "say-hello", "signedInOnly": false},
		// No signedInOnly field: signed-in only (safe by default), so redacted too.
		configdoc.Obj{"kind": "tile", "id": "nofield", "type": "sshScript", "name": "Reboot",
			"computer": secretComputer, "action": secretAction},
		configdoc.Obj{"kind": "tile", "id": "lnk", "name": "Plex", "url": "http://plex.example.lan",
			"statusCheck": configdoc.Obj{"enabled": true, "mustContain": secretText, "upCodes": secretCodes}},
	}
	doc := configdoc.Obj{
		"layoutVersion": configdoc.LayoutVersion,
		"dashboards": []any{configdoc.Obj{
			"id": "home", "name": "Home", "path": "/home", "revision": float64(1),
			"tabs": []any{configdoc.Obj{"id": "main", "name": "Main", "root": configdoc.Obj{"columns": 48, "children": children}}},
		}},
	}
	if err := configdoc.Save(g.db, doc); err != nil {
		t.Fatal(err)
	}
}

var configReads = []string{"/api/config", "/api/config?dashboard=home", "/api/config/dashboard/home"}

// tileIn finds a tile by id anywhere in a decoded config answer.
func tileIn(t *testing.T, body []byte, id string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatal(err)
	}
	var dashes []any
	if d, ok := v["dashboard"].(map[string]any); ok {
		dashes = []any{d}
	} else {
		dashes, _ = v["dashboards"].([]any)
	}
	var found map[string]any
	configdoc.Walk(configdoc.Obj{"dashboards": dashes}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["id"] == id {
			found = n
			return false
		}
		return true
	})
	if found == nil {
		t.Fatalf("tile %s not in %s", id, body)
	}
	return found
}

func topLevel(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestSignedOutConfigHidesScriptAndCheckSecrets(t *testing.T) {
	g := newHelperRig(t)
	seedSecrets(t, g, "beef00beef00beef00beef00beef00be")
	for _, path := range configReads {
		w := g.anon("GET", path, "")
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		body := w.Body.String()
		for _, s := range []string{secretAction, "c0ffee", secretText, secretCodes} {
			if strings.Contains(body, s) {
				t.Errorf("%s: signed-out answer carries %q: %s", path, s, body)
			}
		}
		sio := tileIn(t, w.Body.Bytes(), "sio")
		if sio["id"] != "sio" || sio["name"] != "Restart" || sio["type"] != "sshScript" || sio["signedInOnly"] != true {
			t.Errorf("%s: signed-in-only tile %v", path, sio)
		}
		if nf := tileIn(t, w.Body.Bytes(), "nofield"); nf["name"] != "Reboot" || nf["computer"] != nil || nf["action"] != nil {
			t.Errorf("%s: a script tile without signedInOnly isn't hidden: %v", path, nf)
		}
		if _, has := sio["stopAfterMinutes"]; has {
			t.Errorf("%s: stopAfterMinutes kept: %v", path, sio)
		}
		pub := tileIn(t, w.Body.Bytes(), "pub")
		if pub["computer"] == nil || pub["action"] != "say-hello" {
			t.Errorf("%s: public script tile %v", path, pub)
		}
		sc, _ := tileIn(t, w.Body.Bytes(), "lnk")["statusCheck"].(map[string]any)
		if sc["enabled"] != true {
			t.Errorf("%s: statusCheck %v", path, sc)
		}
		if topLevel(t, w.Body.Bytes())["signedOutView"] != true {
			t.Errorf("%s: no signedOutView: %s", path, body)
		}
		if !strings.Contains(w.Header().Get("Vary"), "Cookie") {
			t.Errorf("%s: Vary %q", path, w.Header().Get("Vary"))
		}
	}
}

func TestSignedOutConfigLeavesAdminViewWhole(t *testing.T) {
	g := newHelperRig(t)
	seedSecrets(t, g, "beef00beef00beef00beef00beef00be")
	for _, path := range configReads {
		if w := g.anon("GET", path, ""); w.Code != 200 {
			t.Fatalf("anon %s: %d", path, w.Code)
		}
		w := g.admin("GET", path, "")
		if w.Code != 200 {
			t.Fatalf("admin %s: %d %s", path, w.Code, w.Body)
		}
		body := w.Body.String()
		for _, s := range []string{secretAction, secretComputer, secretText, secretCodes} {
			if !strings.Contains(body, s) {
				t.Errorf("admin %s: %q missing after a signed-out read: %s", path, s, body)
			}
		}
		if sio := tileIn(t, w.Body.Bytes(), "sio"); sio["stopAfterMinutes"] != float64(5) {
			t.Errorf("admin %s: %v", path, sio)
		}
		if _, has := topLevel(t, w.Body.Bytes())["signedOutView"]; has {
			t.Errorf("admin %s: signedOutView set", path)
		}
		if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "private") {
			t.Errorf("admin %s: Cache-Control %q", path, cc)
		}
		if !strings.Contains(w.Header().Get("Vary"), "Cookie") {
			t.Errorf("admin %s: Vary %q", path, w.Header().Get("Vary"))
		}
	}
	// The stored document is untouched.
	stored, err := configdoc.Load(g.db)
	if err != nil {
		t.Fatal(err)
	}
	_, tile, _ := configdoc.FindTile(stored, "sio")
	_, link, _ := configdoc.FindTile(stored, "lnk")
	if tile["computer"] != secretComputer || tile["action"] != secretAction ||
		link["statusCheck"].(configdoc.Obj)["mustContain"] != secretText {
		t.Errorf("stored doc changed: %v %v", tile, link)
	}
}

// mustChange marks the rig's admin as owing a password change (the session
// stays valid).
func mustChange(t *testing.T, g *helperRig) {
	t.Helper()
	if _, err := g.db.Exec("UPDATE users SET must_change_password = 1"); err != nil {
		t.Fatal(err)
	}
}

func TestNoticesOnlyForAdmins(t *testing.T) {
	b, err := os.ReadFile("../configdoc/testdata/v2_dup_ids.json")
	if err != nil {
		t.Fatal(err)
	}
	router, db := setupTestRouterSeeded(t, string(b))
	armOneTimeNotice(t, db)
	session, csrf := loginTestUserWithCSRF(t, router)
	get := func(withSession bool) map[string]any {
		req := httptest.NewRequest("GET", "/api/config", nil)
		if withSession {
			req.Header.Set("Cookie", "hops_session="+session+"; hops_csrf="+csrf)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("GET /api/config: %d %s", w.Code, w.Body)
		}
		return topLevel(t, w.Body.Bytes())
	}
	if v := get(false); v["notices"] != nil || v["migrationNotices"] != nil {
		t.Errorf("signed out: notices %v, migrationNotices %v", v["notices"], v["migrationNotices"])
	}
	if _, err := db.Exec("UPDATE users SET must_change_password = 1"); err != nil {
		t.Fatal(err)
	}
	if v := get(true); v["notices"] != nil || v["migrationNotices"] != nil {
		t.Errorf("must-change session: notices %v, migrationNotices %v", v["notices"], v["migrationNotices"])
	}
	if _, err := db.Exec("UPDATE users SET must_change_password = 0"); err != nil {
		t.Fatal(err)
	}
	v := get(true)
	ns, _ := v["notices"].([]any)
	if len(ns) == 0 || v["migrationNotices"] != nil { // no banner about HOPS 2's mixed-up ids (review 3.6c list r4, R4-1)
		t.Errorf("admin: notices %v, migrationNotices %v", v["notices"], v["migrationNotices"])
	}
	found := false
	for _, n := range ns {
		if m, _ := n.(map[string]any); m["id"] == oneTimeNoticeID {
			found = true
		}
	}
	if !found {
		t.Errorf("admin: no one-time notice in %v", ns)
	}
}

func TestMustChangeSessionIsSignedOutForRuns(t *testing.T) {
	g, f := linked(t)
	sio := scriptTile("sio", f.id)
	sio["signedInOnly"] = true
	g.putTiles(sio, scriptTile("pub", f.id))
	mustChange(t, g)
	g.wantCode(g.startRun(true, "sio"), 401, "sign-in-needed", "Sign in to run this.")
	w := g.admin("GET", "/api/runs/computers?dashboardId=home", "")
	var got struct {
		Tiles map[string]any `json:"tiles"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatalf("computers: %d %s", w.Code, w.Body)
	}
	if _, has := got.Tiles["sio"]; has {
		t.Errorf("must-change session sees the signed-in-only tile: %s", w.Body)
	}
	if _, has := got.Tiles["pub"]; !has {
		t.Errorf("public tile missing: %s", w.Body)
	}
	g.wantCode(g.admin("GET", "/api/runs/tile?dashboardId=home&tileId=sio", ""), 401, "sign-in-needed", "")
}

func TestHiddenOutputNotStreamedToSignedOut(t *testing.T) {
	g, f := linked(t)
	tile := scriptTile("pub", f.id)
	tile["showOutput"] = false
	g.putTiles(tile)
	id, _ := runIDOf(t, g.startRun(false, "pub"))
	f.next()
	f.events(helpers.ReportEvent{RunID: id, Seq: 1, Kind: "out", Line: "secret line"})
	exit := 0
	f.events(helpers.ReportEvent{RunID: id, Seq: 2, Kind: "end", End: &helpers.EndInfo{Status: "finished", ExitCode: &exit, DurationMs: 3}})

	_, anon := g.readSSE(id, "")
	if len(anon) != 1 || anon[0].event != "end" {
		t.Errorf("signed-out stream:\n%s", evText(anon))
	}
	for _, e := range anon {
		if strings.Contains(e.data, "secret line") || e.event == "trimmed" {
			t.Errorf("signed-out stream carries output: %s", evText(anon))
		}
	}

	// A signed-in reader gets the output.
	req, _ := http.NewRequest("GET", g.srv.URL+"/api/runs/"+id+"/events", nil)
	req.Header.Set("Cookie", "hops_session="+g.session)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := new(strings.Builder)
	if _, err := io.Copy(buf, resp.Body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "secret line") {
		t.Errorf("admin stream lacks the output: %s", buf)
	}
}

func TestPublicErrorsCarryNoInternalText(t *testing.T) {
	g := newHelperRig(t)
	seedSecrets(t, g, "beef")
	if _, err := g.db.Exec("ALTER TABLE config RENAME TO config_gone"); err != nil {
		t.Fatal(err)
	}
	const plain = "HOPS couldn't read its dashboards. The details are in HOPS's log."
	for _, path := range configReads {
		w := g.anon("GET", path, "")
		if w.Code != 500 || !strings.Contains(w.Body.String(), plain) || strings.Contains(w.Body.String(), "no such table") {
			t.Errorf("anon %s: %d %s", path, w.Code, w.Body)
		}
		// Signed in too, the Go error goes to the log only (Task 30): the admin gets plain words.
		w = g.admin("GET", path, "")
		if w.Code != 500 || strings.Contains(w.Body.String(), "no such table") || !strings.Contains(w.Body.String(), "with what Settings › Logs shows") {
			t.Errorf("admin %s: %d %s", path, w.Code, w.Body)
		}
	}
}

func TestStatusPrivateAndPlainDownForSignedOut(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	setTileCheck(t, db, "e1", true)
	const detail = status.ShownMustContainMiss
	if _, err := db.Exec(`INSERT INTO status_cache (entry_id, status, detail) VALUES ('e1','down',?)`, detail); err != nil {
		t.Fatal(err)
	}
	for _, signedIn := range []bool{false, true} {
		req := httptest.NewRequest("GET", "/api/status/e1", nil)
		if signedIn {
			req = authedRequest("GET", "/api/status/e1", nil, c.token, c.csrf)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		v := topLevel(t, w.Body.Bytes())
		if w.Code != 200 || v["status"] != "down" {
			t.Fatalf("signedIn=%v: %d %s", signedIn, w.Code, w.Body)
		}
		d, has := v["detail"]
		if signedIn && d != detail {
			t.Errorf("admin detail %v", d)
		}
		if !signedIn && has {
			t.Errorf("signed-out detail %v", d)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "private, no-store" {
			t.Errorf("signedIn=%v: Cache-Control %q", signedIn, cc)
		}
		if !strings.Contains(w.Header().Get("Vary"), "Cookie") {
			t.Errorf("signedIn=%v: Vary %q", signedIn, w.Header().Get("Vary"))
		}
	}
}

// A dashboard taken from the signed-out view is marked, and a save of it is
// refused: it would erase the settings the view leaves out.
func TestSignedOutDashboardIsNeverSaved(t *testing.T) {
	g := newHelperRig(t)
	seedSecrets(t, g, "beef00beef00beef00beef00beef00be")
	w := g.anon("GET", "/api/config/dashboard/home", "")
	var got struct {
		Dashboard map[string]any `json:"dashboard"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Dashboard["signedOutView"] != true {
		t.Fatalf("signed-out dashboard not marked: %d %s", w.Code, w.Body)
	}
	if a := g.admin("GET", "/api/config/dashboard/home", ""); strings.Contains(a.Body.String(), "signedOutView") {
		t.Errorf("admin view marked: %s", a.Body)
	}
	body, _ := json.Marshal(map[string]any{"schema": 3, "dashboard": got.Dashboard, "revision": 1, "layoutVersion": configdoc.LayoutVersion})
	put := g.admin("PUT", "/api/dashboards/home", string(body))
	if put.Code != 400 || !strings.Contains(put.Body.String(), "signed-out view") {
		t.Fatalf("PUT of a signed-out dashboard: %d %s", put.Code, put.Body)
	}
	stored, err := configdoc.Load(g.db)
	if err != nil {
		t.Fatal(err)
	}
	if _, tile, _ := configdoc.FindTile(stored, "sio"); tile["action"] != secretAction {
		t.Errorf("stored tile changed: %v", tile)
	}
}
