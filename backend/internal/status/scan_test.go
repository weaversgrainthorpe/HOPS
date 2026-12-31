package status

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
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
// checks are Disabled (its tile is still probed: settings never stop the scan).
func scanFixture(t *testing.T, base, closed string) configdoc.Obj {
	t.Helper()
	raw := `{"dashboards":[{"id":"d1","name":"Home","path":"/home","tabs":[{"id":"t1","name":"Main","groups":[
		{"id":"g1","name":"Servers","entries":[
			{"id":"up","name":"Up","url":"` + base + `/ok","statusCheck":{"type":"http","enabled":true,"interval":60}},
			{"id":"five","name":"Broken","url":"` + base + `/503"},
			{"id":"gone","name":"Gone","url":"http://` + closed + `/"},
			{"id":"note","type":"note","name":"N"},
			{"id":"ssh","name":"Box","url":"ssh://admin@` + closed + `"},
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
	doc, err := migrateV2(v2)
	if err != nil {
		t.Fatal(err)
	}
	root := doc["dashboards"].([]any)[0].(configdoc.Obj)["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)
	root["children"].([]any)[1].(configdoc.Obj)["statusChecksEnabled"] = false
	return doc
}

// scriptTile adds a remote script tile "script2" (its computer paired) to the fixture's first folder.
func scriptTile(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `INSERT INTO helpers VALUES ('h1', 'NAS', x'01', 1, 2, 3, 3, 1, 'linux', 'amd64', '1.0.0', 'hops', 0, 0, 0, 0, 0, NULL)`)
	mustExec(t, db, `INSERT INTO items (id, kind, parent_folder_id, position, name)
  SELECT 'script2', 'script', parent_folder_id, 100, 'S' FROM items WHERE id = 'up'`)
	mustExec(t, db, `INSERT INTO script_tiles VALUES ('script2', 'script', 'h1', 'backup.sh', 1, 'run', 5, 1)`)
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
	c, db, _ := newTestCheckerDoc(t, scanFixture(t, srv.URL, closedPort(t)))
	scriptTile(t, db) // a remote script tile's computer is paired in HOPS itself; no released HOPS had remote script tiles
	plan, err := c.PlanScan()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range plan.Probe {
		ids = append(ids, p.Entry.ID)
	}
	if want := "up five gone ssh hidden"; strings.Join(ids, " ") != want {
		t.Fatalf("probe ids = %v, want %s", ids, want)
	}
	// Only netguard's refusal (the cloud-metadata address) is blocked.
	want := NotChecked{SSHScripts: 1, Notes: 1, NoAddress: 1, NotWeb: 1, Blocked: 1}
	if plan.NotChecked != want {
		t.Errorf("not checked = %+v, want %+v", plan.NotChecked, want)
	}
	if !plan.Probe[0].Watched || plan.Probe[1].Watched {
		t.Errorf("watched flags: %v %v", plan.Probe[0].Watched, plan.Probe[1].Watched)
	}
	if !plan.Probe[3].SSH || plan.Probe[0].SSH {
		t.Errorf("ssh flags wrong: %+v", plan.Probe[3])
	}
	if h := plan.Probe[4]; h.StoppedBy != "folder" || h.Watched || plan.Probe[1].StoppedBy != "" {
		t.Errorf("stoppedBy: hidden=%q five=%q", h.StoppedBy, plan.Probe[1].StoppedBy)
	}
	p := plan.Probe[1]
	if p.DashboardPath != "/home" || p.TabID != "t1" || len(p.Path) != 3 || p.Path[0] != "Home" || p.Path[2] != "Servers" || len(p.FolderIDs) != 1 {
		t.Errorf("where = %+v", p)
	}
	if p.Entry.TimeoutSeconds <= 0 {
		t.Errorf("timeout not resolved: %d", p.Entry.TimeoutSeconds)
	}
}

// Status checks off in Global settings stop nothing: every tile is probed,
// marked as stopped by the global setting (so not watched).
func TestPlanScan_GlobalOffStillProbes(t *testing.T) {
	srv, _ := scanServer(t)
	c, _, svc := newTestCheckerDoc(t, scanFixture(t, srv.URL, closedPort(t)))
	if err := svc.Set(settings.KeyStatusChecksEnabled, "false"); err != nil {
		t.Fatal(err)
	}
	plan, err := c.PlanScan()
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Probe) != 5 || plan.NotChecked.Blocked != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	for _, p := range plan.Probe {
		if p.StoppedBy != "global" || p.Watched {
			t.Errorf("%s: stoppedBy=%q watched=%v", p.Entry.ID, p.StoppedBy, p.Watched)
		}
	}
}

func TestPlanScan_UnreadableTablesAreAnError(t *testing.T) {
	c, db, _ := newTestCheckerRaw(t, `{"dashboards":[]}`)
	mustExec(t, db, `ALTER TABLE link_tiles RENAME TO link_tiles_gone`)
	if _, err := c.PlanScan(); err == nil {
		t.Fatal("want an error for tiles that can't be read, got a plan")
	}
}

// LocateTiles finds every link tile (the only tiles a scan probes) with its place, reading order and
// watched state; tables that can't be read are an error, never an empty map.
func TestLocateTiles(t *testing.T) {
	srv, _ := scanServer(t)
	c, _, _ := newTestCheckerDoc(t, scanFixture(t, srv.URL, closedPort(t)))
	now, err := c.LocateTiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(now) != 8 || now["note"].ID != "" || now["empty"].ID != "empty" {
		t.Fatalf("tiles = %+v, want the 8 link tiles, the one with no address too", now)
	}
	up, five, hidden := now["up"], now["five"], now["hidden"]
	if !up.Watched || five.Watched || hidden.StoppedBy != "folder" {
		t.Errorf("watched: up=%v five=%v hidden=%q", up.Watched, five.Watched, hidden.StoppedBy)
	}
	if five.DashboardPath != "/home" || five.TabID != "t1" || len(five.FolderIDs) != 1 || five.Path[2] != "Servers" || five.URL != srv.URL+"/503" {
		t.Errorf("five = %+v", five)
	}
	if !(up.Order < five.Order && five.Order < hidden.Order) {
		t.Errorf("order: up=%d five=%d hidden=%d", up.Order, five.Order, hidden.Order)
	}
	bad, db, _ := newTestCheckerRaw(t, `{"dashboards":[]}`)
	mustExec(t, db, `ALTER TABLE tabs RENAME TO tabs_gone`)
	if _, err := bad.LocateTiles(); err == nil {
		t.Fatal("want an error for tiles that can't be read")
	}
}

// The scan reports each probe's outcome in plain words and records nothing:
// no tile_status row (the dead-link clock never starts).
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
	if len(got) != 5 {
		t.Fatalf("outcomes = %+v", got)
	}
	if !got["up"].Up {
		t.Errorf("up: %+v", got["up"])
	}
	if o := got["five"]; o.Up || o.Reason != "Offline: the service says it's unavailable (503); check that the service is working" || o.Kind != "http5" {
		t.Errorf("five: %+v", o)
	}
	if o := got["gone"]; o.Up || o.Reason != "Offline: the site didn't answer, as nothing is listening at that address; check that the service is running, and the port in the tile's address" || o.Kind != "connect" || strings.Contains(o.Reason, "dial tcp") {
		t.Errorf("gone: %+v", o)
	}
	if o := got["ssh"]; o.Up || o.Reason != "Offline: the site didn't answer, as nothing is listening at that address; check that the service is running, and the port in the tile's address" {
		t.Errorf("ssh (TCP connect to a closed port): %+v", o)
	}
	if hidden.Load() != 1 || !got["hidden"].Up {
		t.Errorf("a tile in a Disabled folder was not probed (hits %d, %+v)", hidden.Load(), got["hidden"])
	}
	for _, table := range []string{"tile_status"} {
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

// A name that doesn't exist reads in the shared plain phrase (reasonOf, its old "name not found (DNS)", went unused:
// fix round 28).
func TestShownFail_DNS(t *testing.T) {
	err := &net.DNSError{Err: "no such host", Name: "x.invalid", IsNotFound: true}
	if got, known := shownFail(err, time.Second); !known || got != "the name couldn't be found" {
		t.Errorf("shown = %q (known %v)", got, known)
	}
}

// A name that resolves to an address HOPS never contacts is reported as
// Blocked (nothing contacted), for http(s) and ssh alike, never as a plain
// failure.
func TestRunScan_NameResolvingToRefusedAddressIsBlocked(t *testing.T) {
	c := newBareChecker(t)
	c.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "meta.invalid" {
			return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	c.client = c.buildClient()
	tiles := []ScanTile{
		{Entry: Entry{ID: "web", URL: "http://meta.invalid/latest", TimeoutSeconds: 2}},
		{Entry: Entry{ID: "ssh", URL: "ssh://admin@meta.invalid", TimeoutSeconds: 2}, SSH: true},
		{Entry: Entry{ID: "nx", URL: "http://nothing.invalid/", TimeoutSeconds: 2}},
	}
	var mu sync.Mutex
	got := map[string]ScanOutcome{}
	c.RunScan(context.Background(), tiles, ScanWorkers, func(i int, o ScanOutcome) {
		mu.Lock()
		got[tiles[i].Entry.ID] = o
		mu.Unlock()
	})
	for _, id := range []string{"web", "ssh"} {
		if o := got[id]; !o.Blocked || o.Up {
			t.Errorf("%s: %+v, want Blocked", id, o)
		}
	}
	if o := got["nx"]; o.Blocked || o.Reason != "Offline: the name couldn't be found; edit the tile and check the name in its address" {
		t.Errorf("nx: %+v, want a DNS failure, not blocked", o)
	}
}

// A tile whose own address answers with a redirect to an address HOPS never
// contacts was contacted: it is a failure with its own reason, not
// "blocked, not checked" (the regular check reports it as down too).
func TestRunScan_RedirectToRefusedAddressIsAFailure(t *testing.T) {
	c := newBareChecker(t)
	c.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if host == "meta.invalid" {
			return []netip.Addr{netip.MustParseAddr("169.254.169.254")}, nil
		}
		return net.DefaultResolver.LookupNetIP(context.Background(), "ip", host)
	}
	c.client = c.buildClient()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/literal":
			http.Redirect(w, r, "http://169.254.169.254/latest", http.StatusFound)
		case "/name":
			http.Redirect(w, r, "http://meta.invalid/latest", http.StatusFound)
		}
	}))
	t.Cleanup(srv.Close)
	tiles := []ScanTile{
		{Entry: Entry{ID: "literal", URL: srv.URL + "/literal", TimeoutSeconds: 2}},
		{Entry: Entry{ID: "name", URL: srv.URL + "/name", TimeoutSeconds: 2}},
	}
	var mu sync.Mutex
	got := map[string]ScanOutcome{}
	c.RunScan(context.Background(), tiles, ScanWorkers, func(i int, o ScanOutcome) {
		mu.Lock()
		got[tiles[i].Entry.ID] = o
		mu.Unlock()
	})
	for _, id := range []string{"literal", "name"} {
		o := got[id]
		if o.Blocked || o.Up || o.Reason != "Offline: "+shownRedirectBlock+"; edit the tile and check its address" {
			t.Errorf("%s: %+v, want a failure: redirected to an address HOPS never contacts", id, o)
		}
	}
}

// Task 72 (plain words 3.1, guard 8): Check all links uses the badge's words
// (shown.go), never the raw error or the "HTTP 404" class.
func TestScanReasonUsesTheBadgeWords(t *testing.T) {
	cases := []struct {
		res        statusCheckResult
		tile       store.CheckedTile
		want, kind string
	}{
		{statusCheckResult{status: "error", shown: "page not found (404)", httpCode: 404}, store.CheckedTile{},
			"Answering with an error: page not found (404); edit the tile and check its address", "http4"},
		{statusCheckResult{status: "error", shown: `it answered 404, which isn't in this tile's "Only these answer codes" list`, httpCode: 404},
			store.CheckedTile{Rules: configdoc.StatusRules{UpCodes: []configdoc.CodeRange{{Lo: 200, Hi: 299}}}},
			`Answering with an error: it answered 404, which isn't in this tile's "Only these answer codes" list`, "http4"},
		{statusCheckResult{status: "down", shown: shownTimedOut(10 * time.Second), cause: causeTimeout}, store.CheckedTile{TimeoutSeconds: 10},
			"Offline: no answer within 10 seconds; check that the service is running, or give it longer (edit the tile › Status check › Wait for an answer for)", "timeout"},
		{statusCheckResult{status: "error", shown: shownBadAddress, cause: causeBadAddress}, store.CheckedTile{},
			"Not checked: this tile's address isn't valid. Edit the tile and check its address.", "other"},
		{statusCheckResult{status: "down", detail: "dial tcp: weird", rawLog: "dial tcp: weird"}, store.CheckedTile{},
			"Offline: couldn't connect. Settings › Logs has the technical reason, until HOPS next restarts", "other"},
	}
	for _, c := range cases {
		// The rows' words are made from the fact, as the scan makes them (factOf, DeadLinksWords).
		if got := factOf(c.res).DeadLinksWords(c.tile); got != c.want {
			t.Errorf("words of %+v = %q, want %q", c.res, got, c.want)
		}
		if got := scanKind(c.res); got != c.kind {
			t.Errorf("scanKind(%+v) = %q, want %q", c.res, got, c.kind)
		}
	}
}

// Task 8.74: the Dead links page's Reason filter names 2 answers as examples of each kind of error (linkCheck.ts). Each is one
// that HOPS puts in that group: a 403, which it used to name, counts as up, as a page that asks for a sign-in is there.
func TestTheReasonFiltersExamplesAreInTheirGroup(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "frontend", "src", "lib", "utils", "linkCheck.ts"))
	if err != nil {
		t.Fatal(err)
	}
	labels := regexp.MustCompile(`\['(http[45])', '[^'(]+\((\d{3}), (\d{3})…\)'\]`).FindAllStringSubmatch(string(src), -1)
	if len(labels) != 2 {
		t.Fatalf("%d labels with 2 examples found, want 2: %q", len(labels), labels)
	}
	for _, l := range labels {
		for _, example := range l[2:] {
			code, err := strconv.Atoi(example)
			if err != nil {
				t.Fatal(err)
			}
			if status, _ := judgeHTTP(code); status == "up" {
				t.Errorf("%s names %d, which counts as up, so it is never in that group", l[0], code)
			}
			if got := scanKind(statusCheckResult{httpCode: code}); got != l[1] {
				t.Errorf("%s names %d, which is in %s", l[0], code, got)
			}
		}
	}
}
