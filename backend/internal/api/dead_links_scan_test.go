package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/status"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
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
	fixture := scanFixtureJSON(srv.URL, closed)
	r, h, _ := setupTestRouterCore(t, fixture, nil, nil, t.TempDir())
	storeDB := settingsDBOf(t, r)
	r.SetLinkScanner(status.NewChecker(storeDB, r.settings))
	t.Cleanup(r.stopLinkScan)
	return r, h, storeDB
}

// seedTables saves the dashboards of doc (a stored document of any released form) into the tables of storeDB,
// after those already there, converted as an upgrade would (store.ConvertAndSave): the one way a test puts
// dashboards in after its HOPS has started.
func seedTables(t *testing.T, storeDB *sql.DB, doc configdoc.Obj) {
	t.Helper()
	pics := store.NewPictures(filepath.Join(t.TempDir(), "pictures"))
	if err := pics.WithPictures(t.Context(), storeDB, func(tx *sql.Tx, add *store.Adder) error {
		_, _, err := store.ConvertAndSave(t.Context(), tx, add, doc, noScanPictures{})
		return err
	}); err != nil {
		t.Fatalf("ConvertAndSave: %v", err)
	}
}

// noScanPictures is a conversion's old pictures when the fixture has none.
type noScanPictures struct{}

func (noScanPictures) Picture(string, string) (store.OldPicture, bool, error) {
	return store.OldPicture{}, false, nil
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
	if f := v.Failed[0]; f.ID != "bad" || f.Reason != "Offline: the service says it's unavailable (503); check that the service is working" || f.Kind != "http5" || f.DashboardPath != "/home" || f.TabID != "t1" ||
		len(f.Path) != 3 || f.Path[2] != "Servers" || f.Watched {
		t.Errorf("first failure = %+v", f)
	}
	if f := v.Failed[1]; f.ID != "gone" || f.Reason != "Offline: the site didn't answer, as nothing is listening at that address; check that the service is running, and the port in the tile's address" || f.Kind != "connect" {
		t.Errorf("second failure = %+v", f)
	}
	if f := v.Failed[2]; f.ID != "box" || !f.SSH || f.Reason != "Offline: the site didn't answer, as nothing is listening at that address; check that the service is running, and the port in the tile's address" {
		t.Errorf("ssh failure = %+v", f)
	}
	if v.NotChecked.Notes != 1 || v.NotChecked.Blocked != 0 || v.FinishedAt == "" {
		t.Errorf("not checked = %+v", v.NotChecked)
	}
	// Nothing went into the tiles' status results (or their failure history).
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM tile_status").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("tile_status has %d rows after a scan", n)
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
	if after.State != scanStopped || after.StopReason != "HOPS was restarting or stopping" {
		t.Fatalf("after stop: %+v", after)
	}
}

// fakeScanner reports fixed outcomes, to test how the api counts them.
type fakeScanner struct {
	plan     status.ScanPlan
	outcomes []status.ScanOutcome
	mu       sync.Mutex
	now      map[string]status.TileNow
	nowErr   error
}

func (f *fakeScanner) PlanScan() (status.ScanPlan, error) { return f.plan, nil }
func (f *fakeScanner) LocateTiles() (map[string]status.TileNow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now, f.nowErr
}
func (f *fakeScanner) CheckFrame(context.Context, string, string) status.FrameVerdict {
	return status.FrameVerdict{State: status.FrameUnknown, Reason: "not asked in this test"}
}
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

func lastCall(t *testing.T, h http.Handler, tok string) (int, *scanView) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodGet, "/api/dead-links/check-all", nil, tok, ""))
	var body struct {
		Last *scanView `json:"last"`
	}
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("last: %v %s", err, w.Body.String())
		}
	}
	return w.Code, body.Last
}

// No check since HOPS started is its own answer (null), never an error and
// never an empty result; a finished scan is then kept, unpolled, until a new
// check replaces it.
func TestCheckAll_LastScanIsKept(t *testing.T) {
	_, h, _ := scanRouter(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/503" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	tok, csrf := loginTestUserWithCSRF(t, h)
	if code, last := lastCall(t, h, tok); code != http.StatusOK || last != nil {
		t.Fatalf("before any check: %d %+v, want 200 and null", code, last)
	}
	_, v := scanCall(t, h, http.MethodPost, "", tok, csrf)
	v = waitScan(t, h, v.ID, tok, func(v scanView) bool { return v.State != scanRunning })
	code, last := lastCall(t, h, tok)
	if code != http.StatusOK || last == nil || last.ID != v.ID || last.State != scanDone || len(last.Failed) != 3 || last.FinishedAt == "" {
		t.Fatalf("last: %d %+v", code, last)
	}
	for _, f := range last.Failed {
		if f.Gone || f.Moved || f.NowURL != nil {
			t.Errorf("unchanged tile reads as changed: %+v", f)
		}
	}
	_, v2 := scanCall(t, h, http.MethodPost, "", tok, csrf)
	if _, last = lastCall(t, h, tok); last == nil || last.ID != v2.ID {
		t.Fatalf("a new check didn't replace the kept one: %+v", last)
	}
}

// A kept scan's rows are compared with the config as it is now: a deleted
// tile is gone, a moved one says where it is, a changed address says so, and
// a failed compare is said, never silently skipped.
func TestCheckAll_ComparesKeptResultsWithNow(t *testing.T) {
	r, h, _ := setupTestRouterCore(t, scanFixtureJSON("http://127.0.0.1:1", "127.0.0.1:1"), nil, nil, t.TempDir())
	t.Cleanup(r.stopLinkScan)
	tile := func(id string, folders ...string) status.ScanTile {
		return status.ScanTile{Entry: status.Entry{ID: id, URL: "http://" + id + ".example.lan/"}, Name: id,
			DashboardID: "d1", TabID: "t1", FolderIDs: folders, Path: []string{"D", "T"}}
	}
	f := &fakeScanner{
		plan:     status.ScanPlan{Probe: []status.ScanTile{tile("same"), tile("moved", "f1"), tile("deleted"), tile("readdressed")}},
		outcomes: []status.ScanOutcome{{Reason: "connection refused"}, {Reason: "HTTP 503"}, {Reason: "timed out after 10 s"}, {Reason: "HTTP 404"}},
		now: map[string]status.TileNow{
			"same":        {ID: "same", Name: "same", URL: "http://same.example.lan/", DashboardID: "d1", TabID: "t1", FolderIDs: []string{}, Order: 5, Watched: true},
			"moved":       {ID: "moved", Name: "moved", URL: "http://moved.example.lan/", DashboardID: "d2", DashboardPath: "/two", TabID: "t9", FolderIDs: []string{}, Path: []string{"Two", "Nine"}, Order: 1},
			"readdressed": {ID: "readdressed", Name: "readdressed", URL: "http://new.example.lan/", DashboardID: "d1", TabID: "t1", FolderIDs: []string{}, Order: 2},
		},
	}
	r.SetLinkScanner(f)
	tok, csrf := loginTestUserWithCSRF(t, h)
	_, v := scanCall(t, h, http.MethodPost, "", tok, csrf)
	v = waitScan(t, h, v.ID, tok, func(v scanView) bool { return v.State != scanRunning })
	byID := map[string]scanFailure{}
	for _, x := range v.Failed {
		byID[x.ID] = x
	}
	if x := byID["same"]; x.Gone || x.Moved || x.NowURL != nil || !x.Watched {
		t.Errorf("same = %+v (watched should be current)", x)
	}
	if x := byID["moved"]; !x.Moved || x.DashboardPath != "/two" || x.TabID != "t9" || len(x.Path) != 2 || x.Path[0] != "Two" {
		t.Errorf("moved = %+v", x)
	}
	if x := byID["deleted"]; !x.Gone {
		t.Errorf("deleted = %+v", x)
	}
	if x := byID["readdressed"]; x.NowURL == nil || *x.NowURL != "http://new.example.lan/" || x.Moved {
		t.Errorf("readdressed = %+v", x)
	}
	// Reading order is the order now: moved (1), readdressed (2), same (5), the deleted tile last.
	order := []string{}
	for _, x := range v.Failed {
		order = append(order, x.ID)
	}
	if len(order) != 4 || order[0] != "moved" || order[1] != "readdressed" || order[2] != "same" || order[3] != "deleted" {
		t.Errorf("order = %v", order)
	}
	f.mu.Lock()
	f.nowErr = context.DeadlineExceeded
	f.mu.Unlock()
	_, last := lastCall(t, h, tok)
	if last == nil || last.CompareError == "" {
		t.Fatalf("a failed compare wasn't said: %+v", last)
	}
}
