package api

import (
	"context"
	"encoding/json"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The signed-out view of the dashboards: a signed-in-only remote script tile's
// computer, script and time limit, and every status check's own rules (the
// "page must contain" text, the up codes and the wait), are an admin's alone.

const (
	secretAction = "restart.sh"
	secretText   = "hunter2"
	// secretCodes are the link tile's up codes as the tables' wire sends them ([{from, to}]).
	secretCodes = `"upCodes":[{"from":203,"to":206}]`
	// secretWait is the link tile's own wait for an answer, as the wire sends it.
	secretWait = `"timeoutSeconds":37`
)

// seedSecrets stores, in the tables through the store's own save, dashboard "home" with a signed-in-only
// remote script tile "sio" (on computer secret, with a time limit), a public remote script tile "pub" (on computer
// public) and a link tile "lnk" whose check has rules; then "nofield", a remote script tile written without saying who
// may run it, so it is what the table's own default makes it (signed in only, safe by default; as putTableTile
// writes one). secret and public are computers paired for the test.
func seedSecrets(t *testing.T, g *helperRig) (secret, public string) {
	t.Helper()
	secret, public = g.newHelper().id, g.newHelper().id
	stop, wait := 5, 37
	home := &store.Dashboard{ID: "home", Name: "Home", Path: "/home", Tabs: []*store.Tab{{ID: "main", Name: "Main", Items: []*store.Item{
		{ID: "sio", Kind: store.KindScript, Name: "Restart", Placement: &store.Placement{X: 0, Y: 0},
			Script: &store.Script{Computer: secret, Action: secretAction, ShowOutput: true, WhenClicked: "run", StopAfterMinutes: &stop, SignedInOnly: true}},
		{ID: "pub", Kind: store.KindScript, Name: "Say hello", Placement: &store.Placement{X: 4, Y: 0},
			Script: &store.Script{Computer: public, Action: "say-hello", ShowOutput: true, WhenClicked: "run", SignedInOnly: false}},
		{ID: "lnk", Kind: store.KindLink, Name: "Plex", Placement: &store.Placement{X: 8, Y: 0},
			Link: &store.Link{URL: "http://plex.example.lan", StatusCheck: true, TimeoutSeconds: &wait, MustContain: secretText, UpCodes: []store.CodeRange{{From: 203, To: 206}}}},
	}}}}
	if _, err := store.SaveDashboard(context.Background(), g.sdb, home, 0); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('nofield', 'script', 'main', 3, 12, 0, 'Reboot')`,
		`INSERT INTO script_tiles (item_id, helper_id, script_name) VALUES ('nofield', '` + secret + `', '` + secretAction + `')`,
	} {
		if _, err := g.sdb.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return secret, public
}

var configReads = []string{"/api/config", "/api/config?dashboard=home", "/api/config/dashboard/home"}

// tileIn finds a tile by id anywhere in a decoded config answer (the tables' wire: each dashboard's tabs' items,
// and the items inside folders).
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
	for _, d := range dashes {
		if dm, ok := d.(map[string]any); ok {
			if found := itemByID(dm, id); found != nil {
				return found
			}
		}
	}
	t.Fatalf("tile %s not in %s", id, body)
	return nil
}

// part is a tile's own part of the wire (script, link): fails when it has none.
func part(t *testing.T, tile map[string]any, name string) map[string]any {
	t.Helper()
	p, ok := tile[name].(map[string]any)
	if !ok {
		t.Fatalf("tile %v has no %s part", tile["id"], name)
	}
	return p
}

func topLevel(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// configRevisionPart is the dashboards' fingerprint in a config answer: 16 hex digits.
var configRevisionPart = regexp.MustCompile(`"configRevision":"[0-9a-f]{16}"`)

// withoutChanceParts is body with the parts made by chance taken out: the public computer's id (made at random when it
// pairs; the test checks it is exactly that id) and the dashboards' fingerprint, each where it must be, once. What is
// left is the same on every run, so a check of it can't fail by chance (a random id once held "206").
func withoutChanceParts(t *testing.T, body, publicComputer string) string {
	t.Helper()
	if n := strings.Count(body, `"computer":"`+publicComputer+`"`); n != 1 || strings.Count(body, publicComputer) != 1 {
		t.Fatalf("the public computer's id isn't once, where it belongs: %s", body)
	}
	if n := len(configRevisionPart.FindAllString(body, -1)); n != 1 {
		t.Fatalf("the dashboards' fingerprint isn't once, as 16 hex digits (%d): %s", n, body)
	}
	body = strings.Replace(body, `"computer":"`+publicComputer+`"`, `"computer":"<public computer>"`, 1)
	return configRevisionPart.ReplaceAllString(body, `"configRevision":"<fingerprint>"`)
}

func TestSignedOutConfigHidesScriptAndCheckSecrets(t *testing.T) {
	g := newHelperRig(t)
	secretComputer, publicComputer := seedSecrets(t, g)
	for _, path := range configReads {
		w := g.anon("GET", path, "")
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		body := w.Body.String()
		for _, s := range []string{secretAction, secretComputer, secretText, `"upCodes"`, `"timeoutSeconds"`} {
			if strings.Contains(body, s) {
				t.Errorf("%s: signed-out answer carries %q: %s", path, s, body)
			}
		}
		// The up codes in any form: everywhere but the two parts made by chance (the public computer's id and the
		// fingerprint of the dashboards), which may hold these digits by chance and can carry nothing else.
		for _, s := range []string{"203", "206"} {
			if rest := withoutChanceParts(t, body, publicComputer); strings.Contains(rest, s) {
				t.Errorf("%s: signed-out answer carries %q: %s", path, s, rest)
			}
		}
		sio := tileIn(t, w.Body.Bytes(), "sio")
		ss := part(t, sio, "script")
		if sio["id"] != "sio" || sio["name"] != "Restart" || sio["kind"] != "script" || ss["signedInOnly"] != true {
			t.Errorf("%s: signed-in-only tile %v", path, sio)
		}
		if ss["computer"] != "" || ss["action"] != "" {
			t.Errorf("%s: signed-in-only tile keeps its computer or script: %v", path, ss)
		}
		if nf := tileIn(t, w.Body.Bytes(), "nofield"); nf["name"] != "Reboot" || part(t, nf, "script")["signedInOnly"] != true ||
			part(t, nf, "script")["computer"] != "" || part(t, nf, "script")["action"] != "" {
			t.Errorf("%s: a remote script tile saved without saying who may run it isn't hidden: %v", path, nf)
		}
		if _, has := ss["stopAfterMinutes"]; has {
			t.Errorf("%s: stopAfterMinutes kept: %v", path, ss)
		}
		ps := part(t, tileIn(t, w.Body.Bytes(), "pub"), "script")
		if ps["computer"] != publicComputer || ps["action"] != "say-hello" {
			t.Errorf("%s: public remote script tile %v", path, ps)
		}
		lk := part(t, tileIn(t, w.Body.Bytes(), "lnk"), "link")
		if lk["statusCheck"] != true {
			t.Errorf("%s: status check %v", path, lk)
		}
		if _, has := lk["mustContain"]; has {
			t.Errorf("%s: mustContain kept: %v", path, lk)
		}
		if _, has := lk["upCodes"]; has {
			t.Errorf("%s: upCodes kept: %v", path, lk)
		}
		if _, has := lk["timeoutSeconds"]; has {
			t.Errorf("%s: timeoutSeconds kept: %v", path, lk)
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
	secretComputer, _ := seedSecrets(t, g)
	for _, path := range configReads {
		if w := g.anon("GET", path, ""); w.Code != 200 {
			t.Fatalf("anon %s: %d", path, w.Code)
		}
		w := g.admin("GET", path, "")
		if w.Code != 200 {
			t.Fatalf("admin %s: %d %s", path, w.Code, w.Body)
		}
		body := w.Body.String()
		for _, s := range []string{secretAction, secretComputer, secretText, secretCodes, secretWait} {
			if !strings.Contains(body, s) {
				t.Errorf("admin %s: %q missing after a signed-out read: %s", path, s, body)
			}
		}
		if ss := part(t, tileIn(t, w.Body.Bytes(), "sio"), "script"); ss["stopAfterMinutes"] != float64(5) || ss["computer"] != secretComputer {
			t.Errorf("admin %s: %v", path, ss)
		}
		if ns := part(t, tileIn(t, w.Body.Bytes(), "nofield"), "script"); ns["computer"] != secretComputer || ns["action"] != secretAction {
			t.Errorf("admin %s: %v", path, ns)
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
	// What the tables hold is untouched.
	stored, err := store.Assemble(context.Background(), g.sdb, "home")
	if err != nil {
		t.Fatal(err)
	}
	var tile *store.Script
	var link *store.Link
	stored.Dashboard.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
		switch it.ID {
		case "sio":
			tile = it.Script
		case "lnk":
			link = it.Link
		}
	})
	if tile == nil || link == nil || tile.Computer != secretComputer || tile.Action != secretAction || tile.StopAfterMinutes == nil ||
		*tile.StopAfterMinutes != 5 || link.TimeoutSeconds == nil || *link.TimeoutSeconds != 37 || link.MustContain != secretText || len(link.UpCodes) != 1 || link.UpCodes[0] != (store.CodeRange{From: 203, To: 206}) {
		t.Errorf("stored tiles changed: %+v %+v", tile, link)
	}
}

// mustChange marks the rig's admin as owing a password change (the session
// stays valid).
func mustChange(t *testing.T, g *helperRig) {
	t.Helper()
	if _, err := signInDB(t).Exec("UPDATE admin SET must_change_password = 1"); err != nil {
		t.Fatal(err)
	}
}

// Notices are for a signed-in admin only, on the tables: a signed-out caller and a session that still owes a
// password change get none (nor the old banner's list); the admin gets the stored one.
func TestNoticesOnlyForAdmins(t *testing.T) {
	r, router, _ := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{Notices: []store.NewNotice{{Kind: "upgrade-not-recorded", Detail: "disk I/O error"}}})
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
	if _, err := signInDB(t).Exec("UPDATE admin SET must_change_password = 1"); err != nil {
		t.Fatal(err)
	}
	if v := get(true); v["notices"] != nil || v["migrationNotices"] != nil {
		t.Errorf("must-change session: notices %v, migrationNotices %v", v["notices"], v["migrationNotices"])
	}
	if _, err := signInDB(t).Exec("UPDATE admin SET must_change_password = 0"); err != nil {
		t.Fatal(err)
	}
	v := get(true)
	if v["migrationNotices"] != nil {
		t.Errorf("admin: migrationNotices %v", v["migrationNotices"])
	}
	noticeWithText(t, v, "and it is in use, but it couldn't note what went wrong")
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
	seedSecrets(t, g)
	// The dashboards are read from the tables: one of them gone is a read that fails.
	if _, err := g.sdb.Exec("ALTER TABLE items RENAME TO items_gone"); err != nil {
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
	_, router, storeDB := statusRouter(t)
	c := newClient(t, router)
	const detail = status.ShownMustContainMiss
	putResult(t, storeDB, "e1", store.OutcomeTextMissing, 0, nil)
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
	seedSecrets(t, g)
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
	before := tablesDump(t, g.sdb)
	body, _ := json.Marshal(saveBody(got.Dashboard, got.Dashboard["revision"]))
	put := g.admin("PUT", "/api/dashboards/home", string(body))
	if put.Code != 400 || !strings.Contains(put.Body.String(), "signed-out view") {
		t.Fatalf("PUT of a signed-out dashboard: %d %s", put.Code, put.Body)
	}
	if tablesDump(t, g.sdb) != before {
		t.Error("the refused save changed the tables")
	}
	stored, err := store.Assemble(context.Background(), g.sdb, "home")
	if err != nil {
		t.Fatal(err)
	}
	stored.Dashboard.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) {
		if it.ID == "sio" && (it.Script == nil || it.Script.Action != secretAction) {
			t.Errorf("stored tile changed: %+v", it.Script)
		}
	})
}
