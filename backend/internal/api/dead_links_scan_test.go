package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/status"
)

// Probes in these tests only reach local httptest servers or a closed local
// port; nothing leaves the machine.

func scanFixtureJSON(base, closed string) string {
	return `{"dashboards":[{"id":"dl","name":"Home","path":"/home","tabs":[{"id":"t1","name":"Main","groups":[
	{"id":"g1","name":"Servers","entries":[
		{"id":"ok","name":"Fine","url":"` + base + `/ok","statusCheck":{"type":"http","enabled":true,"interval":60}},
		{"id":"bad","name":"Broken","url":"` + base + `/503"},
		{"id":"gone","name":"Gone","url":"http://` + closed + `/"},
		{"id":"n","type":"note","name":"A note"},
		{"id":"box","name":"Box","url":"ssh://admin@` + closed + `"}
	]}]}]}]}`
}

func scanRouter(t *testing.T, handler http.HandlerFunc) (*Router, http.Handler, *sql.DB) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()
	r, h, db := setupTestRouterCore(t, scanFixtureJSON(srv.URL, closed), nil, nil, t.TempDir())
	r.SetLinkScanner(status.NewChecker(db, r.settings))
	t.Cleanup(r.stopLinkScan)
	return r, h, db
}

func scanCall(t *testing.T, h http.Handler, method, id, tok, csrf string) (int, scanView) {
	t.Helper()
	path := "/api/dead-links/check-all"
	if id != "" {
		path += "?id=" + id
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(method, path, nil, tok, csrf))
	var v scanView
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatalf("%s: %v %s", method, err, w.Body.String())
		}
	}
	return w.Code, v
}

func waitScan(t *testing.T, h http.Handler, id, tok string, until func(scanView) bool) scanView {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		code, v := scanCall(t, h, http.MethodGet, id, tok, "")
		if code != http.StatusOK {
			t.Fatalf("GET scan: %d", code)
		}
		if until(v) {
			return v
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("scan did not reach the expected state in time")
	return scanView{}
}

func TestCheckAll_ReportsFailuresAndWhatWasNotChecked(t *testing.T) {
	_, h, db := scanRouter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/503" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	tok, csrf := loginTestUserWithCSRF(t, h)
	code, v := scanCall(t, h, http.MethodPost, "", tok, csrf)
	if code != http.StatusOK || v.ID == "" || v.Total != 4 || v.SSHTotal != 1 {
		t.Fatalf("start: %d %+v", code, v)
	}
	v = waitScan(t, h, v.ID, tok, func(v scanView) bool { return v.State != scanRunning })
	if v.State != scanDone || v.Checked != 4 || v.Answered != 1 || len(v.Failed) != 3 {
		t.Fatalf("done: %+v", v)
	}
	if f := v.Failed[0]; f.ID != "bad" || f.Reason != "HTTP 503" || f.DashboardPath != "/home" || f.TabID != "t1" ||
		len(f.Path) != 3 || f.Path[2] != "Servers" || f.Watched {
		t.Errorf("first failure = %+v", f)
	}
	if f := v.Failed[1]; f.ID != "gone" || f.Reason != "connection refused" {
		t.Errorf("second failure = %+v", f)
	}
	if f := v.Failed[2]; f.ID != "box" || !f.SSH || f.Reason != "connection refused" {
		t.Errorf("ssh failure = %+v", f)
	}
	if v.NotChecked.Notes != 1 || v.NotChecked.Blocked != 0 || v.FinishedAt == "" {
		t.Errorf("not checked = %+v", v.NotChecked)
	}
	// Nothing went into the failure history or the status cache.
	for _, table := range []string{"status_failing", "status_cache"} {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s has %d rows after a scan", table, n)
		}
	}
}

func TestCheckAll_CancelAndUnknownID(t *testing.T) {
	release := make(chan struct{})
	_, h, _ := scanRouter(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() { close(release) })
	tok, csrf := loginTestUserWithCSRF(t, h)
	_, v := scanCall(t, h, http.MethodPost, "", tok, csrf)
	if code, _ := scanCall(t, h, http.MethodGet, "nope", tok, ""); code != http.StatusNotFound {
		t.Errorf("unknown id: %d, want 404", code)
	}
	code, c := scanCall(t, h, http.MethodDelete, v.ID, tok, csrf)
	if code != http.StatusOK || c.State != scanCancelled {
		t.Fatalf("cancel: %d %+v", code, c)
	}
	scanCall(t, h, http.MethodDelete, v2ID(t, h, tok, csrf), tok, csrf)
}

func v2ID(t *testing.T, h http.Handler, tok, csrf string) string {
	t.Helper()
	_, v := scanCall(t, h, http.MethodPost, "", tok, csrf)
	return v.ID
}

// A new scan replaces a running one: the old one is stopped (its probes
// end) and its page can still read why, instead of a bare 404.
func TestCheckAll_ReplacedScanSaysWhy(t *testing.T) {
	release := make(chan struct{})
	r, h, _ := scanRouter(t, func(w http.ResponseWriter, req *http.Request) {
		select {
		case <-release:
		case <-req.Context().Done():
		}
	})
	t.Cleanup(func() { close(release) })
	tok, csrf := loginTestUserWithCSRF(t, h)
	_, first := scanCall(t, h, http.MethodPost, "", tok, csrf)
	r.linkScanMu.Lock()
	old := r.linkScan
	r.linkScanMu.Unlock()
	_, second := scanCall(t, h, http.MethodPost, "", tok, csrf)
	code, v := scanCall(t, h, http.MethodGet, first.ID, tok, "")
	if code != http.StatusOK || v.State != scanStopped || v.StopReason != "a newer check replaced it" {
		t.Fatalf("replaced scan: %d %+v", code, v)
	}
	select {
	case <-old.done:
	case <-time.After(2 * time.Second):
		t.Fatal("the replaced scan never ended")
	}
	scanCall(t, h, http.MethodDelete, second.ID, tok, csrf)
}

// A cancelled scan's probes cannot touch the new one, and Router.Stop stops
// a running scan.
func TestCheckAll_StopEndsRunningScan(t *testing.T) {
	release := make(chan struct{})
	r, h, _ := scanRouter(t, func(w http.ResponseWriter, req *http.Request) {
		select {
		case <-release:
		case <-req.Context().Done():
		}
	})
	t.Cleanup(func() { close(release) })
	tok, csrf := loginTestUserWithCSRF(t, h)
	_, v := scanCall(t, h, http.MethodPost, "", tok, csrf)
	r.stopLinkScan()
	_, after := scanCall(t, h, http.MethodGet, v.ID, tok, "")
	if after.State != scanStopped || after.StopReason != "the server is stopping" {
		t.Fatalf("after stop: %+v", after)
	}
}

// A finished scan nobody asks about is dropped after the keep time.
func TestCheckAll_FinishedScanIsDropped(t *testing.T) {
	r, h, _ := scanRouter(t, func(w http.ResponseWriter, req *http.Request) {})
	tok, csrf := loginTestUserWithCSRF(t, h)
	_, v := scanCall(t, h, http.MethodPost, "", tok, csrf)
	waitScan(t, h, v.ID, tok, func(v scanView) bool { return v.State != scanRunning })
	r.linkScanMu.Lock()
	s := r.linkScan
	r.linkScanMu.Unlock()
	r.dropLinkScanLater(s, 30*time.Millisecond)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if code, _ := scanCall(t, h, http.MethodGet, v.ID, tok, ""); code == http.StatusNotFound {
			return
		}
		time.Sleep(60 * time.Millisecond) // longer than the keep time, so the poll doesn't keep it alive
	}
	t.Fatal("a finished, unpolled scan was never dropped")
}

// fakeScanner reports fixed outcomes, to test how the api counts them.
type fakeScanner struct {
	plan     status.ScanPlan
	outcomes []status.ScanOutcome
}

func (f *fakeScanner) PlanScan() (status.ScanPlan, error) { return f.plan, nil }
func (f *fakeScanner) RunScan(_ context.Context, tiles []status.ScanTile, _ int, on func(int, status.ScanOutcome)) {
	for i := range tiles {
		on(i, f.outcomes[i])
	}
}

// A tile whose name resolved to an address HOPS never contacts is "blocked,
// not checked": not counted as checked, not listed as didn't answer.
func TestCheckAll_ResolvedToRefusedAddressIsBlocked(t *testing.T) {
	r, h, _ := setupTestRouterCore(t, scanFixtureJSON("http://127.0.0.1:1", "127.0.0.1:1"), nil, nil, t.TempDir())
	t.Cleanup(r.stopLinkScan)
	tile := func(id string) status.ScanTile {
		return status.ScanTile{Entry: status.Entry{ID: id, URL: "http://" + id + ".example.lan/"}}
	}
	r.SetLinkScanner(&fakeScanner{
		plan: status.ScanPlan{Probe: []status.ScanTile{tile("meta"), tile("down")}, NotChecked: status.NotChecked{Blocked: 1}},
		outcomes: []status.ScanOutcome{
			{Blocked: true, Reason: "refused: blocked address"},
			{Reason: "connection refused"},
		},
	})
	tok, csrf := loginTestUserWithCSRF(t, h)
	_, v := scanCall(t, h, http.MethodPost, "", tok, csrf)
	v = waitScan(t, h, v.ID, tok, func(v scanView) bool { return v.State != scanRunning })
	if v.Total != 1 || v.Checked != 1 || v.NotChecked.Blocked != 2 || len(v.Failed) != 1 || v.Failed[0].ID != "down" {
		t.Fatalf("view = %+v", v)
	}
}

// A page that stops asking for progress leaves no scan running.
func TestCheckAll_AbandonedWhenNotPolled(t *testing.T) {
	oldIdle, oldTick := scanIdleLimit, scanWatchTick
	scanIdleLimit, scanWatchTick = 100*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { scanIdleLimit, scanWatchTick = oldIdle, oldTick })
	release := make(chan struct{})
	r, h, _ := scanRouter(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() { close(release) })
	tok, csrf := loginTestUserWithCSRF(t, h)
	scanCall(t, h, http.MethodPost, "", tok, csrf)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.linkScanMu.Lock()
		s := r.linkScan
		r.linkScanMu.Unlock()
		s.mu.Lock()
		st := s.state
		s.mu.Unlock()
		if st == scanAbandoned {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("an unpolled scan kept running")
}

func TestCheckAll_NoScannerAndAuth(t *testing.T) {
	_, h, _ := setupTestRouterCore(t, scanFixtureJSON("http://127.0.0.1:1", "127.0.0.1:1"), nil, nil, t.TempDir())
	tok, csrf := loginTestUserWithCSRF(t, h)
	if code, _ := scanCall(t, h, http.MethodPost, "", tok, csrf); code != http.StatusServiceUnavailable {
		t.Errorf("no scanner: %d, want 503", code)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/dead-links/check-all", nil))
	if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
		t.Errorf("signed out: %d", w.Code)
	}
}

// The SSH count in the headline leaves out SSH tiles found blocked late, so
// it never says more SSH tiles than were checked.
func TestCheckAll_SSHCountLeavesOutBlocked(t *testing.T) {
	r, h, _ := setupTestRouterCore(t, scanFixtureJSON("http://127.0.0.1:1", "127.0.0.1:1"), nil, nil, t.TempDir())
	t.Cleanup(r.stopLinkScan)
	ssh := func(id string) status.ScanTile {
		return status.ScanTile{Entry: status.Entry{ID: id, URL: "ssh://admin@" + id + ".example.lan"}, SSH: true}
	}
	r.SetLinkScanner(&fakeScanner{
		plan:     status.ScanPlan{Probe: []status.ScanTile{ssh("meta"), ssh("box")}},
		outcomes: []status.ScanOutcome{{Blocked: true, Reason: "refused: blocked address"}, {Up: true}},
	})
	tok, csrf := loginTestUserWithCSRF(t, h)
	_, v := scanCall(t, h, http.MethodPost, "", tok, csrf)
	v = waitScan(t, h, v.ID, tok, func(v scanView) bool { return v.State != scanRunning })
	if v.Total != 1 || v.SSHTotal != 1 || v.Checked != 1 || v.NotChecked.Blocked != 1 {
		t.Fatalf("view = %+v, want total 1, sshTotal 1", v)
	}
}
