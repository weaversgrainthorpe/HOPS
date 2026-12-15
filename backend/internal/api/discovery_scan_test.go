package api

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// GET /api/discovery/scan (phase 3.7b step b4): the latest scan from the tables, beside the old routes. Made-up
// addresses only; no test scan sends anything onto the LAN (lan_off_test.go).

// latestScanRouter is a test HOPS whose discovery runs on sink, over the tables its routes read.
func latestScanRouter(t *testing.T, sink func(store.ScanSink) scanfacts.Sink) (*Router, *apiClient, store.ScanSink) {
	t.Helper()
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	tables := testScanSink(t, r.settings)
	r.storeDB = tables.DB
	if sink != nil {
		o := discovery.NewOrchestrator(sink(tables), r.settings)
		o.LookUpGatewayWith(discovery.NoGateway)
		r.discoveryOrch = o
	}
	return r, newClient(t, h), tables
}

// startedInTables starts a network scan in the tables only (nothing works on it).
func startedInTables(t *testing.T, sink store.ScanSink) scanfacts.Run {
	t.Helper()
	run, err := sink.Start(context.Background(), scanfacts.NewScan{Source: scanfacts.SourceNetwork,
		Ranges: "192.0.2.0/24", Intensity: discovery.IntensityLight, At: 1})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestTheLatestScanIsNullOnlyWhenNoScanHasBeenRun(t *testing.T) {
	_, c, sink := latestScanRouter(t, nil)
	code, resp := c.do("GET", "/api/discovery/scan", nil)
	if code != http.StatusOK {
		t.Fatalf("no scan: %d %v", code, resp)
	}
	if v, ok := resp["scan"]; !ok || v != nil {
		t.Fatalf("no scan: scan = %v (sent: %v), want null", v, ok)
	}
	for _, k := range []string{"live", "unsavedWarnings", "problems"} {
		if _, ok := resp[k]; ok {
			t.Errorf("no scan, but %s = %v", k, resp[k])
		}
	}
	if code, _ := c.do("PUT", "/api/discovery/scan", nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("PUT: %d, want refused", code)
	}

	ctx := context.Background()
	run := startedInTables(t, sink)
	id, err := store.AddResult(ctx, sink.DB, run, store.NewResult{Host: "192.0.2.10", Port: 80, URL: "http://192.0.2.10/",
		Detector: "core/plex", Confidence: "high", Name: "Plex"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sink.Finish(ctx, run, scanfacts.ScanEnd{State: discovery.StateComplete, At: 2}); err != nil {
		t.Fatal(err)
	}
	added := func() bool {
		t.Helper()
		code, resp := c.do("GET", "/api/discovery/scan", nil)
		scan, _ := resp["scan"].(map[string]any)
		results, _ := scan["results"].([]any)
		if code != http.StatusOK || scan["state"] != discovery.StateComplete || len(results) != 1 {
			t.Fatalf("finished scan: %d %v", code, resp)
		}
		row, _ := results[0].(map[string]any)
		if row["id"] != float64(id) || !strings.HasSuffix(scan["startedAt"].(string), "Z") {
			t.Fatalf("row %v, startedAt %v", row, scan["startedAt"])
		}
		return row["added"] == true
	}
	if added() {
		t.Fatal("Added with no tile")
	}
	// "Added" follows the tiles: a tile with the row's address makes it Added; deleting it makes it not.
	deleteFreshDashboards(t, sink.DB, "this test") // its Home is the only dashboard
	if _, err := sink.DB.Exec(`INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 1);
INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t1', 'd1', 0, 'Main');
INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('l1', 'link', 't1', 0, 0, 0, 'Plex');
INSERT INTO link_tiles (item_id, url) VALUES ('l1', 'http://192.0.2.10/');`); err != nil {
		t.Fatal(err)
	}
	if !added() {
		t.Error("not Added though a tile has its address")
	}
	if _, err := sink.DB.Exec(`DELETE FROM items WHERE id = 'l1'`); err != nil {
		t.Fatal(err)
	}
	if added() {
		t.Error("still Added after its tile was deleted")
	}
}

// A read that fails is the page's can't-load answer, never "no scan has been run"; an unreadable tiles table
// fails it too, never every row "not added" (old step 1's test).
func TestALatestScanThatCantBeReadIsTheCantLoadAnswer(t *testing.T) {
	for _, table := range []string{"scan_results", "link_tiles"} {
		_, c, sink := latestScanRouter(t, nil)
		run := startedInTables(t, sink)
		if _, err := store.AddResult(context.Background(), sink.DB, run, store.NewResult{Host: "192.0.2.10", Port: 80,
			URL: "http://192.0.2.10/", Detector: "core/plex", Confidence: "high", Name: "Plex"}); err != nil {
			t.Fatal(err)
		}
		if _, err := sink.DB.Exec(`PRAGMA foreign_keys = OFF; ALTER TABLE ` + table + ` RENAME TO gone`); err != nil {
			t.Fatal(err)
		}
		code, resp := c.do("GET", "/api/discovery/scan", nil)
		if code != http.StatusInternalServerError {
			t.Fatalf("%s unreadable: %d %v, want the can't-load answer", table, code, resp)
		}
		if _, ok := resp["scan"]; ok {
			t.Fatalf("%s unreadable: a scan was sent: %v", table, resp)
		}
		msg, _ := resp["error"].(string)
		if !strings.HasPrefix(msg, "Couldn't load the latest scan") || !strings.Contains(msg, "Reload the page") ||
			strings.Contains(msg, "no such table") || strings.Contains(msg, table) {
			t.Fatalf("%s unreadable: error %q", table, msg)
		}
	}
}

// countingSink counts the reads of whether the latest scan still runs (one per settle), and can fail the write
// that marks it stopped.
type countingSink struct {
	store.ScanSink
	reads      *atomic.Int32
	failSettle bool
}

func (s countingSink) Unfinished(ctx context.Context) (bool, error) {
	s.reads.Add(1)
	return s.ScanSink.Unfinished(ctx)
}

func (s countingSink) FailUnfinished(ctx context.Context, kind string, at int64) (bool, error) {
	if s.failSettle {
		return false, errors.New("database is locked")
	}
	return s.ScanSink.FailUnfinished(ctx, kind, at)
}

// M2: each read settles a scan left running with nothing working on it, once: it is then said as stopped. A
// settle that fails is said in problems, with the scan still sent as the tables hold it.
func TestTheReadSettlesAScanLeftRunningOncePerRead(t *testing.T) {
	var reads atomic.Int32
	_, c, sink := latestScanRouter(t, func(s store.ScanSink) scanfacts.Sink { return countingSink{ScanSink: s, reads: &reads} })
	startedInTables(t, sink)
	code, resp := c.do("GET", "/api/discovery/scan", nil)
	scan, _ := resp["scan"].(map[string]any)
	if code != http.StatusOK || scan["state"] != discovery.StateFailed || scan["failure"] != scanfacts.FailStopped ||
		scan["failureWords"] != discovery.StuckScanReason {
		t.Fatalf("a scan left running, read: %d %v", code, resp)
	}
	if _, ok := resp["problems"]; ok {
		t.Fatalf("settled, but problems = %v", resp["problems"])
	}
	if _, ok := resp["live"]; ok {
		t.Fatalf("nothing works on it, but live = %v", resp["live"])
	}
	if n := reads.Load(); n != 1 {
		t.Fatalf("one read settled %d times, want once", n)
	}
	c.do("GET", "/api/discovery/scan", nil)
	if n := reads.Load(); n != 2 {
		t.Fatalf("two reads settled %d times, want once each", n)
	}

	_, c, sink = latestScanRouter(t, func(s store.ScanSink) scanfacts.Sink {
		return countingSink{ScanSink: s, reads: &reads, failSettle: true}
	})
	startedInTables(t, sink)
	code, resp = c.do("GET", "/api/discovery/scan", nil)
	scan, _ = resp["scan"].(map[string]any)
	if code != http.StatusOK || scan["state"] != discovery.StateRunning {
		t.Fatalf("a settle that failed: %d %v", code, resp)
	}
	if p := asStrings(resp["problems"]); len(p) != 1 || p[0] != tablesNotStoppedWords {
		t.Fatalf("problems = %q, want only %q", p, tablesNotStoppedWords)
	}
}

// warningsFailSink can't take a warning (the tables refuse it): the scan holds it in memory.
type warningsFailSink struct{ store.ScanSink }

func (warningsFailSink) AddWarning(context.Context, scanfacts.Run, scanfacts.Warning) (bool, error) {
	return false, errors.New("database is locked")
}

// The live part comes from memory, only while this HOPS works on the scan; the warnings the tables couldn't take
// come from memory too, worded, after it ends as well.
func TestTheLiveScanAndItsUnsavedWarningsComeFromMemory(t *testing.T) {
	r, c, _ := latestScanRouter(t, func(s store.ScanSink) scanfacts.Sink { return warningsFailSink{s} })
	asked, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	was := lanSendMDNS
	lanSendMDNS = func(conn *net.UDPConn, dst *net.UDPAddr, name string, typ dnsmessage.Type) error {
		held := false
		once.Do(func() { held = true })
		if held {
			close(asked)
			<-release
		}
		return was(conn, dst, name, typ)
	}
	t.Cleanup(func() { lanSendMDNS = was })
	if _, err := r.discoveryOrch.StartScan(discovery.ScanParams{Ranges: "192.0.2.0/30", Intensity: discovery.IntensityPassive}); err != nil {
		t.Fatal(err)
	}
	<-asked
	code, resp := c.do("GET", "/api/discovery/scan", nil)
	live, _ := resp["live"].(map[string]any)
	scan, _ := resp["scan"].(map[string]any)
	if code != http.StatusOK || scan["state"] != discovery.StateRunning || live == nil || live["phase"] == "" {
		close(release)
		t.Fatalf("while it runs: %d %v", code, resp)
	}
	if hosts, ok := live["recentHosts"].([]any); !ok || hosts == nil {
		close(release)
		t.Fatalf("recentHosts = %v, want a list", live["recentHosts"])
	}
	close(release)
	waitIdle(t, r)

	code, resp = c.do("GET", "/api/discovery/scan", nil)
	scan, _ = resp["scan"].(map[string]any)
	if code != http.StatusOK || scan["state"] != discovery.StateComplete {
		t.Fatalf("after it ended: %d %v", code, resp)
	}
	if _, ok := resp["live"]; ok {
		t.Fatalf("it ended, but live = %v", resp["live"])
	}
	unsaved, _ := resp["unsavedWarnings"].([]any)
	if len(unsaved) == 0 || scan["warningsLost"] != true {
		t.Fatalf("the tables took no warning, but unsavedWarnings = %v, warningsLost = %v", resp["unsavedWarnings"], scan["warningsLost"])
	}
	for _, u := range unsaved {
		w, _ := u.(map[string]any)
		if words, _ := w["words"].(string); words == "" || w["known"] != true {
			t.Errorf("an unsaved warning not worded: %v", w)
		}
	}

	// A newer scan's read never carries an older run's warnings.
	if _, err := r.discoveryOrch.StartScan(discovery.ScanParams{Ranges: "192.0.2.0/30", Intensity: discovery.IntensityPassive}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, r)
	_, resp = c.do("GET", "/api/discovery/scan", nil)
	for _, u := range resp["unsavedWarnings"].([]any) {
		if strings.Contains(u.(map[string]any)["words"].(string), "doesn't recognise") {
			t.Errorf("an unsaved warning not worded: %v", u)
		}
	}
	if n := len(resp["unsavedWarnings"].([]any)); n != len(unsaved) {
		t.Errorf("the second scan's read has %d unsaved warnings, the first had %d: an older run's were added", n, len(unsaved))
	}
}
