package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/status"
)

// Probes in these tests only reach local httptest servers or a closed local
// port; nothing leaves the machine.

// insideServer answers like sites that do and don't let other pages show
// them, and counts the requests each path gets.
func insideServer(t *testing.T) (*httptest.Server, func(string) int) {
	t.Helper()
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.Method+" "+r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/deny":
			w.Header().Set("X-Frame-Options", "DENY")
		case "/same":
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		case "/garbled":
			w.Header().Set("Content-Security-Policy", "frame-ancestors http://[::1")
		case "/503":
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func(k string) int {
		mu.Lock()
		defer mu.Unlock()
		return hits[k]
	}
}

func frameCall(t *testing.T, h http.Handler, tok, csrf, origin, url string) (int, status.FrameVerdict) {
	t.Helper()
	req := authedRequest(http.MethodPost, "/api/frame-check", strings.NewReader(`{"url":"`+url+`"}`), tok, csrf)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var v status.FrameVerdict
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatalf("%v %s", err, w.Body.String())
		}
	}
	return w.Code, v
}

// The tile dialog's check: one of three answers, judged against the address
// the admin's browser uses for HOPS (its Origin).
func TestFrameCheck_SaysWhetherASiteOpensInsideHOPS(t *testing.T) {
	srv, _ := insideServer(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()
	r, h, _ := setupTestRouterCore(t, scanFixtureJSON(srv.URL, closed), nil, nil, t.TempDir())
	r.SetLinkScanner(status.NewChecker(settingsDBOf(t, r), r.settings))
	tok, csrf := loginTestUserWithCSRF(t, h)

	if code, v := frameCall(t, h, tok, csrf, "http://192.168.1.5:8080", srv.URL+"/deny"); code != 200 || v.State != status.FrameRefuses {
		t.Errorf("DENY: %d %+v", code, v)
	}
	if code, v := frameCall(t, h, tok, csrf, "http://192.168.1.5:8080", srv.URL+"/fine"); code != 200 || v.State != status.FrameOpens {
		t.Errorf("no headers: %d %+v", code, v)
	}
	// SAMEORIGIN: refused for another origin, let in when HOPS is on the site's own.
	if _, v := frameCall(t, h, tok, csrf, "http://192.168.1.5:8080", srv.URL+"/same"); v.State != status.FrameRefuses {
		t.Errorf("SAMEORIGIN, other origin: %+v", v)
	}
	if _, v := frameCall(t, h, tok, csrf, srv.URL, srv.URL+"/same"); v.State != status.FrameOpens {
		t.Errorf("SAMEORIGIN, same origin: %+v", v)
	}
	if _, v := frameCall(t, h, tok, csrf, "", "http://"+closed+"/"); v.State != status.FrameUnknown ||
		v.Reason != "the site didn't answer, as nothing is listening at that address" {
		t.Errorf("can't reach: %+v", v)
	}
	// Signed out: refused, nothing asked.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/frame-check", strings.NewReader(`{"url":"`+srv.URL+`/deny"}`)))
	if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
		t.Errorf("signed out: %d", w.Code)
	}
}

func TestHopsOrigin(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "http://hops.example.lan:8080/api/frame-check", nil)
	if got := hopsOrigin(req, false); got != "http://hops.example.lan:8080" {
		t.Errorf("from Host: %s", got)
	}
	if got := hopsOrigin(req, true); got != "https://hops.example.lan:8080" {
		t.Errorf("secure: %s", got)
	}
	req.Header.Set("Origin", "https://hops.example.lan")
	if got := hopsOrigin(req, false); got != "https://hops.example.lan" {
		t.Errorf("from Origin: %s", got)
	}
	req.Header.Set("Origin", "null")
	if got := hopsOrigin(req, false); got != "http://hops.example.lan:8080" {
		t.Errorf("Origin null: %s", got)
	}
}

func insideFixtureJSON(base, closed string) string {
	return `{"dashboards":[{"id":"dl","name":"Home","path":"/home","tabs":[{"id":"t1","name":"Main","groups":[
	{"id":"g1","name":"Apps","entries":[
		{"id":"refuser","name":"Refuser","url":"` + base + `/deny","openMode":"iframe"},
		{"id":"fine","name":"Fine","url":"` + base + `/fine","openMode":"iframe"},
		{"id":"garbled","name":"Garbled","url":"` + base + `/garbled","openMode":"iframe"},
		{"id":"down","name":"Down","url":"` + base + `/503","openMode":"iframe"},
		{"id":"tab","name":"Tab","url":"` + base + `/deny-too","openMode":"newtab"},
		{"id":"box","name":"Box","url":"ssh://admin@` + closed + `"}
	]}]}]}]}`
}

// Check all links now: tiles set to Inside HOPS whose site refuses are
// listed in their own group, those whose answer couldn't be read in another,
// and those that didn't answer are counted (they're in the didn't-answer
// list). One request each, as before.
func TestCheckAll_ListsInsideHOPSTilesThatWontOpen(t *testing.T) {
	srv, hits := insideServer(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()
	fixture := insideFixtureJSON(srv.URL, closed)
	r, h, _ := setupTestRouterCore(t, fixture, nil, nil, t.TempDir())
	storeDB := settingsDBOf(t, r)
	r.SetLinkScanner(status.NewChecker(storeDB, r.settings))
	t.Cleanup(r.stopLinkScan)
	tok, csrf := loginTestUserWithCSRF(t, h)
	_, v := scanCall(t, h, http.MethodPost, "", tok, csrf)
	v = waitScan(t, h, v.ID, tok, func(v scanView) bool { return v.State != scanRunning })
	in := v.InsideHOPS
	if in.Checked != 3 || in.Unanswered != 1 || len(in.Refused) != 1 || len(in.Unknown) != 1 {
		t.Fatalf("inside = %+v", in)
	}
	if f := in.Refused[0]; f.ID != "refuser" || f.Name != "Refuser" || f.DashboardPath != "/home" || len(f.Path) != 3 {
		t.Errorf("refused row = %+v", f)
	}
	if f := in.Unknown[0]; f.ID != "garbled" || f.Reason != "the site's answer couldn't be read" {
		t.Errorf("unknown row = %+v", f)
	}
	if len(v.Failed) != 2 || v.Failed[0].ID != "down" {
		t.Errorf("failed = %+v", v.Failed)
	}
	for _, k := range []string{"GET /deny", "GET /fine", "GET /garbled", "GET /503", "HEAD /deny-too"} {
		if n := hits(k); n != 1 {
			t.Errorf("%s asked %d times, want once", k, n)
		}
	}
	if n := hits("HEAD /deny") + hits("GET /deny-too"); n != 0 {
		t.Errorf("an extra request was made (%d)", n)
	}
}

// With no Inside HOPS tiles the group is empty, never null.
func TestCheckAll_NoInsideHOPSTilesIsEmpty(t *testing.T) {
	_, h, _ := scanRouter(t, func(w http.ResponseWriter, r *http.Request) {})
	tok, csrf := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodPost, "/api/dead-links/check-all", nil, tok, csrf))
	if !strings.Contains(w.Body.String(), `"insideHops":{"checked":0,"refused":[],"unknown":[],"unanswered":0}`) {
		t.Fatalf("body = %s", w.Body.String())
	}
}

// A kept check's Inside HOPS rows follow the tiles: one set to open another
// way since says so; one deleted is marked gone.
func TestCheckAll_InsideHOPSRowsFollowTheTiles(t *testing.T) {
	r, h, _ := setupTestRouterCore(t, scanFixtureJSON("http://127.0.0.1:1", "127.0.0.1:1"), nil, nil, t.TempDir())
	t.Cleanup(r.stopLinkScan)
	tile := func(id string) status.ScanTile {
		return status.ScanTile{Entry: status.Entry{ID: id, URL: "http://" + id + ".example.lan/"}, Name: id, InsideHOPS: true}
	}
	refuses := &status.FrameVerdict{State: status.FrameRefuses}
	overHTTPS := &status.FrameVerdict{State: status.FrameRefuses, Reason: "a reason"}
	f := &fakeScanner{
		plan:     status.ScanPlan{Probe: []status.ScanTile{tile("changed"), tile("gone"), tile("same")}},
		outcomes: []status.ScanOutcome{{Up: true, Frame: refuses}, {Up: true, Frame: refuses}, {Up: true, Frame: overHTTPS}},
		now: map[string]status.TileNow{
			"changed": {ID: "changed", URL: "http://changed.example.lan/", InsideHOPS: false},
			"same":    {ID: "same", URL: "http://same.example.lan/", InsideHOPS: true},
		},
	}
	r.SetLinkScanner(f)
	tok, csrf := loginTestUserWithCSRF(t, h)
	_, v := scanCall(t, h, http.MethodPost, "", tok, csrf)
	v = waitScan(t, h, v.ID, tok, func(v scanView) bool { return v.State != scanRunning })
	got := map[string]scanFailure{}
	for _, row := range v.InsideHOPS.Refused {
		got[row.ID] = row
	}
	if len(got) != 3 || !got["changed"].NotInside || got["same"].NotInside || !got["gone"].Gone || got["gone"].NotInside {
		t.Fatalf("rows = %+v", v.InsideHOPS.Refused)
	}
	// The reason a site won't open, when it isn't the site's own refusal, goes with its row (A19-5).
	if got["same"].Reason != "a reason" || got["changed"].Reason != "" {
		t.Errorf("reasons = %q, %q; want the row's own, and none", got["same"].Reason, got["changed"].Reason)
	}
}
