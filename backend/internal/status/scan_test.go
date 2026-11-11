package status

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// closedPort is a local port with nothing listening (connection refused).
func closedPort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return addr
}

// scanFixture: every kind of tile the scan sorts, plus a folder whose status
// checks are Disabled (its tile is blocked).
func scanFixture(t *testing.T, base, closed string) configdoc.Obj {
	t.Helper()
	raw := `{"dashboards":[{"id":"d1","name":"Home","path":"/home","tabs":[{"id":"t1","name":"Main","groups":[
		{"id":"g1","name":"Servers","entries":[
			{"id":"up","name":"Up","url":"` + base + `/ok","statusCheck":{"type":"http","enabled":true,"interval":60}},
			{"id":"five","name":"Broken","url":"` + base + `/503"},
			{"id":"gone","name":"Gone","url":"http://` + closed + `/"},
			{"id":"note","type":"note","name":"N"},
			{"id":"script","type":"sshScript","name":"S","computer":"c1","action":"a"},
			{"id":"ssh","name":"Box","url":"ssh://admin@127.0.0.1"},
			{"id":"empty","name":"Nothing","url":""},
			{"id":"ftp","name":"Files","url":"ftp://files.example.lan/"},
			{"id":"meta","name":"Meta","url":"http://169.254.169.254/latest"}
		]},
		{"id":"g2","name":"Quiet","entries":[
			{"id":"hidden","name":"Hidden","url":"` + base + `/hidden"}
		]}]}]}]}`
	var v2 configdoc.Obj
	if err := json.Unmarshal([]byte(raw), &v2); err != nil {
		t.Fatal(err)
	}
	doc, err := configdoc.MigrateV2(v2)
	if err != nil {
		t.Fatal(err)
	}
	root := doc["dashboards"].([]any)[0].(configdoc.Obj)["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)
	root["children"].([]any)[1].(configdoc.Obj)["statusChecksEnabled"] = false
	return doc
}

func scanServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hidden atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/503":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/hidden":
			hidden.Add(1)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &hidden
}

func TestPlanScan_SortsEveryTile(t *testing.T) {
	srv, _ := scanServer(t)
	c, _, _ := newTestCheckerDoc(t, scanFixture(t, srv.URL, closedPort(t)))
	plan, err := c.PlanScan()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range plan.Probe {
		ids = append(ids, p.Entry.ID)
	}
	if len(ids) != 3 || ids[0] != "up" || ids[1] != "five" || ids[2] != "gone" {
		t.Fatalf("probe ids = %v", ids)
	}
	want := NotChecked{SSH: 1, SSHScripts: 1, Notes: 1, NoAddress: 1, NotWeb: 1, Blocked: 1, Refused: 1}
	if plan.NotChecked != want {
		t.Errorf("not checked = %+v, want %+v", plan.NotChecked, want)
	}
	if plan.GlobalOff {
		t.Error("GlobalOff set while checks are enabled")
	}
	if !plan.Probe[0].Watched || plan.Probe[1].Watched {
		t.Errorf("watched flags: %v %v", plan.Probe[0].Watched, plan.Probe[1].Watched)
	}
	p := plan.Probe[1]
	if p.DashboardPath != "/home" || p.TabID != "t1" || len(p.Path) != 3 || p.Path[0] != "Home" || p.Path[2] != "Servers" || len(p.FolderIDs) != 1 {
		t.Errorf("where = %+v", p)
	}
	if p.Entry.TimeoutSeconds <= 0 {
		t.Errorf("timeout not resolved: %d", p.Entry.TimeoutSeconds)
	}
}

func TestPlanScan_GlobalOffBlocksEverything(t *testing.T) {
	srv, _ := scanServer(t)
	c, _, svc := newTestCheckerDoc(t, scanFixture(t, srv.URL, closedPort(t)))
	if err := svc.Set(settings.KeyStatusChecksEnabled, "false"); err != nil {
		t.Fatal(err)
	}
	plan, err := c.PlanScan()
	if err != nil {
		t.Fatal(err)
	}
	if !plan.GlobalOff || len(plan.Probe) != 0 || plan.NotChecked.Blocked != 5 {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestPlanScan_UnreadableConfigIsAnError(t *testing.T) {
	c, _, _ := newTestCheckerRaw(t, `not json`)
	if _, err := c.PlanScan(); err == nil {
		t.Fatal("want an error for an unreadable config, got a plan")
	}
}

// The scan reports each probe's outcome in plain words and records nothing:
// no status_cache row, no status_failing row (the dead-link clock never starts).
func TestRunScan_OutcomesAndNoHistory(t *testing.T) {
	srv, hidden := scanServer(t)
	c, db, _ := newTestCheckerDoc(t, scanFixture(t, srv.URL, closedPort(t)))
	plan, err := c.PlanScan()
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	got := map[string]ScanOutcome{}
	c.RunScan(context.Background(), plan.Probe, ScanWorkers, func(i int, o ScanOutcome) {
		mu.Lock()
		got[plan.Probe[i].Entry.ID] = o
		mu.Unlock()
	})
	if len(got) != 3 {
		t.Fatalf("outcomes = %+v", got)
	}
	if !got["up"].Up {
		t.Errorf("up: %+v", got["up"])
	}
	if o := got["five"]; o.Up || o.Reason != "HTTP 503" {
		t.Errorf("five: %+v", o)
	}
	if o := got["gone"]; o.Up || o.Reason != "connection refused" || o.Detail == "" {
		t.Errorf("gone: %+v", o)
	}
	if hidden.Load() != 0 {
		t.Error("a tile in a Disabled folder was probed")
	}
	for _, table := range []string{"status_cache", "status_failing"} {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s has %d rows after a scan; a scan must record nothing", table, n)
		}
	}
}

// Cancelling stops the scan promptly; probes cut short are not reported.
func TestRunScan_CancelStopsPromptly(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(release); srv.Close() })
	c := newBareChecker(t)
	var tiles []ScanTile
	for i := 0; i < 20; i++ {
		tiles = append(tiles, ScanTile{Entry: Entry{ID: "s", URL: srv.URL, TimeoutSeconds: 30}})
	}
	ctx, cancel := context.WithCancel(context.Background())
	var reported atomic.Int32
	done := make(chan struct{})
	go func() {
		c.RunScan(ctx, tiles, ScanWorkers, func(int, ScanOutcome) { reported.Add(1) })
		close(done)
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RunScan did not return after cancel")
	}
	if reported.Load() != 0 {
		t.Errorf("%d cancelled probes were reported", reported.Load())
	}
}

// At most ScanWorkers probes run at once.
func TestRunScan_BoundedConcurrency(t *testing.T) {
	var cur, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := cur.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		cur.Add(-1)
	}))
	t.Cleanup(srv.Close)
	c := newBareChecker(t)
	var tiles []ScanTile
	for i := 0; i < 16; i++ {
		tiles = append(tiles, ScanTile{Entry: Entry{ID: "s", URL: srv.URL, TimeoutSeconds: 5}})
	}
	var n atomic.Int32
	c.RunScan(context.Background(), tiles, ScanWorkers, func(int, ScanOutcome) { n.Add(1) })
	if n.Load() != 16 {
		t.Fatalf("reported %d of 16", n.Load())
	}
	if p := peak.Load(); p > ScanWorkers || p < 2 {
		t.Errorf("peak concurrency = %d, want 2..%d", p, ScanWorkers)
	}
}

func TestReasonOf_DNS(t *testing.T) {
	err := &net.DNSError{Err: "no such host", Name: "x.invalid", IsNotFound: true}
	if got := reasonOf(err, time.Second); got != "name not found (DNS)" {
		t.Errorf("reason = %q", got)
	}
}
