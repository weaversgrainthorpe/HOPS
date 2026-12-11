package api

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// GET /api/discovery/scan/diagnostics (phase 3.7b step b10): Settings › Discovery › Diagnostics reads the latest
// scan, because no other is kept (owner, 2026-12-11), in one read: its counts by detector and its unrecognised
// services are worked out from it. Ports of discovery_diagnostics_test.go's cases (Tasks 114, 116, 119, 161) onto
// the latest scan. Made-up addresses only.

const diagnosticsPath = "/api/discovery/scan/diagnostics"

// No scan: a null scan and empty lists (the page's "no scan yet"); other methods are refused.
func TestTheDiagnosticsOfNoScanAreANullScan(t *testing.T) {
	_, c, _ := latestScanRouter(t, nil)
	code, resp := c.do("GET", diagnosticsPath, nil)
	if code != http.StatusOK {
		t.Fatalf("no scan: %d %v", code, resp)
	}
	if v, ok := resp["scan"]; !ok || v != nil {
		t.Fatalf("no scan: scan = %v (sent: %v), want null", v, ok)
	}
	for _, k := range []string{"unidentified", "summary", "gatewayLines", "slowHostLines"} {
		if l, ok := resp[k].([]any); !ok || len(l) != 0 {
			t.Errorf("no scan: %s = %v, want []", k, resp[k])
		}
	}
	for _, k := range []string{"gatewayMissing", "problems"} {
		if _, ok := resp[k]; ok {
			t.Errorf("no scan, but %s = %v", k, resp[k])
		}
	}
	if code, _ := c.do("POST", diagnosticsPath, nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d, want refused", code)
	}
}

// Task 114's port: the latest scan's addresses left out (answered, but not with a web page) are in its scan, each
// with its reason, and the counts and unrecognised services are worked out from its results. A list that can't be
// read is the can't-load answer, never sent as "none".
func TestTheDiagnosticsAreTheLatestScans(t *testing.T) {
	_, c, sink := latestScanRouter(t, nil)
	ctx := context.Background()
	run := startedInTables(t, sink)
	for _, r := range []store.NewResult{
		{Host: "192.0.2.10", Port: 32400, URL: "http://192.0.2.10:32400/", Detector: "core/plex", Confidence: "high", Name: "Plex"},
		{Host: "192.0.2.11", Port: 32400, URL: "http://192.0.2.11:32400/", Detector: "core/plex", Confidence: "high", Name: "Plex"},
		{Host: "192.0.2.5", Port: 8081, URL: "http://192.0.2.5:8081/", Detector: "core/http-fallback", Confidence: "medium",
			Name: "Printer", Server: "lighttpd", HTTPCode: 200, NameSource: discovery.NameFromTitle},
	} {
		if _, err := store.AddResult(ctx, sink.DB, run, r); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range []store.LeftOut{
		{Host: "192.0.2.12", Port: 9100, Path: "/", Reason: scanfacts.LeftOutData},
		{Host: "192.0.2.13", Port: 8000, Path: "/", Reason: scanfacts.LeftOutStatus, HTTPCode: 405},
	} {
		if err := store.AddLeftOut(ctx, sink.DB, run, l); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := sink.Finish(ctx, run, scanfacts.ScanEnd{State: discovery.StateComplete, At: 2}); err != nil {
		t.Fatal(err)
	}
	code, resp := c.do("GET", diagnosticsPath, nil)
	scan, _ := resp["scan"].(map[string]any)
	if code != http.StatusOK || scan == nil || !strings.HasSuffix(scan["startedAt"].(string), "Z") {
		t.Fatalf("diagnostics: %d %v", code, resp)
	}
	left, _ := scan["leftOut"].([]any)
	if len(left) != 2 {
		t.Fatalf("left out = %v", scan["leftOut"])
	}
	l1, _ := left[1].(map[string]any)
	if l1["port"] != float64(8000) || !strings.Contains(l1["words"].(string), "405") {
		t.Fatalf("left out row = %v", l1)
	}
	summary, _ := resp["summary"].([]any)
	if len(summary) != 2 {
		t.Fatalf("summary = %v", resp["summary"])
	}
	first, _ := summary[0].(map[string]any)
	if first["detector"] != "core/plex" || first["name"] != "Plex" || first["count"] != float64(2) || first["hosts"] != float64(2) {
		t.Fatalf("summary row = %v", first)
	}
	un, _ := resp["unidentified"].([]any)
	if len(un) != 1 {
		t.Fatalf("unidentified = %v", resp["unidentified"])
	}
	if row, _ := un[0].(map[string]any); row["host"] != "192.0.2.5" || row["server"] != "lighttpd" || row["httpCode"] != float64(200) ||
		row["nameSource"] != discovery.NameFromTitle {
		t.Fatalf("unidentified row = %v", row)
	}

	// The list can't be read: the can't-load answer, with no scan and no empty lists sent.
	for _, table := range []string{"scan_left_out", "scan_results"} {
		if _, err := sink.DB.Exec(`PRAGMA foreign_keys = OFF; ALTER TABLE ` + table + ` RENAME TO gone_` + table); err != nil {
			t.Fatal(err)
		}
		code, resp = c.do("GET", diagnosticsPath, nil)
		cantLoad(t, table, code, resp)
		if _, err := sink.DB.Exec(`ALTER TABLE gone_` + table + ` RENAME TO ` + table); err != nil {
			t.Fatal(err)
		}
	}
}

// cantLoad checks a diagnostics answer is the page's can't-load refusal: no scan, no lists, plain words.
func cantLoad(t *testing.T, what string, code int, resp map[string]any) {
	t.Helper()
	if code != http.StatusInternalServerError {
		t.Fatalf("%s unreadable: %d %v, want the can't-load answer", what, code, resp)
	}
	for _, k := range []string{"scan", "unidentified", "summary", "gatewayLines", "slowHostLines"} {
		if _, ok := resp[k]; ok {
			t.Fatalf("%s unreadable, but %s was sent: %v", what, k, resp)
		}
	}
	msg, _ := resp["error"].(string)
	if !strings.HasPrefix(msg, "Couldn't load the diagnostics") || !strings.Contains(msg, "Reload the page") ||
		strings.Contains(msg, "no such table") || strings.Contains(msg, "scan_") {
		t.Fatalf("%s unreadable: error %q", what, msg)
	}
}

// Task 116's port: what the scan did with this computer's gateway, in lines, and the gateway's rows (results and
// Not listed) carry its note. Task 161's: a network scan with no record says why by its state, never blaming an
// older version (every scan in the tables is this HOPS's own). A record that can't be read: the can't-load answer.
func TestTheDiagnosticsSayWhatTheScanDidWithTheGateway(t *testing.T) {
	_, c, sink := latestScanRouter(t, nil)
	ctx := context.Background()
	missing := func(want string) {
		t.Helper()
		code, resp := c.do("GET", diagnosticsPath, nil)
		got, _ := resp["gatewayMissing"].(string)
		if lines, _ := resp["gatewayLines"].([]any); code != http.StatusOK || !strings.HasPrefix(got, want) || len(lines) != 0 ||
			strings.Contains(got, "older") {
			t.Fatalf("gateway missing: %d %q, want %q (%v)", code, got, want, resp)
		}
	}
	// Nothing works on a scan started in the tables only, so the read settles it as stopped (a running scan's
	// words, "hasn't checked … yet", are the store's test: TestTheDiagnosticsSayWhyANetworkScanHasNoGateway).
	startedInTables(t, sink)
	missing("This scan stopped before HOPS saved what it found on this computer's gateway.")
	run := startedInTables(t, sink)
	if _, err := sink.Finish(ctx, run, scanfacts.ScanEnd{State: discovery.StateComplete, At: 2}); err != nil {
		t.Fatal(err)
	}
	missing("HOPS couldn't save what it found on this computer's gateway for this scan. Run the scan again;")

	run = startedInTables(t, sink)
	if _, err := store.AddResult(ctx, sink.DB, run, store.NewResult{Host: "192.168.1.1", Port: 443, URL: "https://192.168.1.1/",
		Detector: "core/http-fallback", Confidence: "medium", Name: "Router"}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddLeftOut(ctx, sink.DB, run, store.LeftOut{Host: "192.168.1.1", Port: 8080, Path: "/",
		Reason: scanfacts.LeftOutData}); err != nil {
		t.Fatal(err)
	}
	notIn := false
	if err := sink.SetGateway(ctx, run, store.Gateway{Address: "192.168.1.1", Kind: discovery.GatewayRouter,
		State: discovery.GatewayChecked, InRange: &notIn, Ports: []int{443, 8080}}); err != nil {
		t.Fatal(err)
	}
	code, resp := c.do("GET", diagnosticsPath, nil)
	lines, _ := resp["gatewayLines"].([]any)
	if code != http.StatusOK || len(lines) == 0 || lines[len(lines)-1] !=
		"Ports that answered: 443 and 8080. Each web page is in the results; anything else is under Not listed, with why." {
		t.Fatalf("gateway: %d %v", code, resp)
	}
	if _, ok := resp["gatewayMissing"]; ok {
		t.Fatalf("a gateway record, but missing = %v", resp["gatewayMissing"])
	}
	const note = "Your router (this computer's gateway)"
	scan, _ := resp["scan"].(map[string]any)
	left, _ := scan["leftOut"].([]any)
	un, _ := resp["unidentified"].([]any)
	l0, _ := left[0].(map[string]any)
	u0, _ := un[0].(map[string]any)
	if len(left) != 1 || l0["gatewayNote"] != note || len(un) != 1 || u0["gatewayNote"] != note {
		t.Fatalf("gateway rows: left out %v, unidentified %v", left, un)
	}

	// The record can't be read: the can't-load answer.
	if _, err := sink.DB.Exec(`PRAGMA foreign_keys = OFF; ALTER TABLE scan_gateway RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	code, resp = c.do("GET", diagnosticsPath, nil)
	cantLoad(t, "scan_gateway", code, resp)
}

// Task 119's port: each machine the scan ran out of time on, or whose ports stopped answering, has its lines;
// unreadable is the can't-load answer, never "none".
func TestTheDiagnosticsNameTheSlowMachines(t *testing.T) {
	_, c, sink := latestScanRouter(t, nil)
	ctx := context.Background()
	run := startedInTables(t, sink)
	for _, h := range []store.SlowHost{
		{Host: "192.0.2.13", HostName: "qnap.example.lan", Stopped: scanfacts.SlowStoppedChecks, Ports: []int{8080}},
		{Host: "192.0.2.8", Stopped: scanfacts.SlowStoppedChecks},
		{Host: "192.0.2.20", Ports: []int{80}},
	} {
		if err := sink.SetSlowHost(ctx, run, h); err != nil {
			t.Fatal(err)
		}
	}
	code, resp := c.do("GET", diagnosticsPath, nil)
	slow, _ := resp["slowHostLines"].([]any)
	if code != http.StatusOK || len(slow) != 3 {
		t.Fatalf("slow machines: %d %v", code, resp)
	}
	lines := func(i int) []any {
		h, _ := slow[i].(map[string]any)
		l, _ := h["lines"].([]any)
		return l
	}
	if h, _ := slow[0].(map[string]any); h["host"] != "192.0.2.8" ||
		lines(1)[0] != "192.0.2.13 (qnap.example.lan): HOPS ran out of time before every app check had run, so an app here may be listed under a general name." ||
		lines(1)[1] != "Port 8080 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name." ||
		lines(2)[0] != "192.0.2.20: Port 80 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name." {
		t.Fatalf("slow machines = %v", slow)
	}
	if _, err := sink.DB.Exec(`PRAGMA foreign_keys = OFF; ALTER TABLE scan_slow_hosts RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	code, resp = c.do("GET", diagnosticsPath, nil)
	cantLoad(t, "scan_slow_hosts", code, resp)
}

// M2, as GET /api/discovery/scan: the read settles a scan left running with nothing working on it, once; a settle
// that fails is said in problems, with the scan sent as the tables hold it.
func TestTheDiagnosticsReadSettlesAScanLeftRunning(t *testing.T) {
	var reads atomic.Int32
	_, c, sink := latestScanRouter(t, func(s store.ScanSink) scanfacts.Sink { return countingSink{ScanSink: s, reads: &reads} })
	startedInTables(t, sink)
	code, resp := c.do("GET", diagnosticsPath, nil)
	scan, _ := resp["scan"].(map[string]any)
	if code != http.StatusOK || scan["state"] != discovery.StateFailed || scan["failure"] != scanfacts.FailStopped {
		t.Fatalf("a scan left running, read: %d %v", code, resp)
	}
	if _, ok := resp["problems"]; ok || reads.Load() != 1 {
		t.Fatalf("settled: problems %v, %d settles, want none and one", resp["problems"], reads.Load())
	}
	if got, _ := resp["gatewayMissing"].(string); !strings.HasPrefix(got, "This scan stopped before HOPS saved") {
		t.Fatalf("settled scan's gateway words: %q", got)
	}

	_, c, sink = latestScanRouter(t, func(s store.ScanSink) scanfacts.Sink {
		return countingSink{ScanSink: s, reads: &reads, failSettle: true}
	})
	startedInTables(t, sink)
	code, resp = c.do("GET", diagnosticsPath, nil)
	scan, _ = resp["scan"].(map[string]any)
	problems, _ := resp["problems"].([]any)
	if code != http.StatusOK || scan["state"] != discovery.StateRunning || len(problems) != 1 || problems[0] != tablesNotStoppedWords {
		t.Fatalf("a settle that failed: %d %v", code, resp)
	}
}
