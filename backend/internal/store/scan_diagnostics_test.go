package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
)

// Phase 3.7b step b10: Settings › Discovery › Diagnostics reads the latest scan, because no other is kept (owner,
// 2026-12-11). Its counts by detector, its unrecognised services and its gateway and slow-machine lines are worked
// out from that one read. Made-up addresses only.

// No scan has been run: no scan, and every list empty (never null), so the page says there is none.
func TestTheDiagnosticsOfNoScanAreEmptyListsAndNoScan(t *testing.T) {
	d, err := ReadDiagnostics(context.Background(), created(t))
	must(t, err)
	if d.Scan != nil || d.Unidentified == nil || len(d.Unidentified) != 0 || d.Summary == nil || len(d.Summary) != 0 ||
		d.GatewayLines == nil || len(d.GatewayLines) != 0 || d.SlowHostLines == nil || len(d.SlowHostLines) != 0 ||
		d.GatewayMissing != "" {
		t.Fatalf("no scan: %+v", d)
	}
}

func TestTheDiagnosticsAreWorkedOutFromTheLatestScan(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	mine, err := SaveDetector(ctx, db, Detector{Name: "My app", Confidence: "high", Enabled: true, Ports: []int{9000},
		Rules: map[string][]string{scanfacts.RuleTitleContains: {"My app"}}}, 1)
	must(t, err)
	_, err = SaveChangedBuiltIn(ctx, db, "core/sonarr", Detector{Name: "My Sonarr", Confidence: "high", Enabled: true,
		Ports: []int{8989}}, 1)
	must(t, err)
	run := startNetwork(t, db)
	add := func(host string, port int, det, name string) {
		t.Helper()
		_, err := AddResult(ctx, db, run, NewResult{Host: host, Port: port, URL: fmt.Sprintf("http://%s:%d/", host, port),
			Detector: det, Confidence: "high", Name: name, NameSource: discovery.NameFromTitle, Server: "nginx", HTTPCode: 200})
		must(t, err)
	}
	add("192.168.1.10", 32400, "core/plex", "Plex")
	add("192.168.1.11", 32400, "core/plex", "Plex")
	add("192.168.1.10", 32401, "core/plex", "Plex")
	add("192.168.1.12", 8989, "core/sonarr", "Sonarr")
	add("192.168.1.13", 9000, YoursDetectorRef(mine), "Mine")
	add("192.168.1.14", 7000, "core/from-a-newer-hops", "Newer")
	add("192.168.1.30", 8081, "core/http-fallback", "Printer")
	add("192.168.1.5", 80, "core/http-fallback", "Camera")
	_, err = FinishScan(ctx, db, run, ScanEnd{State: discovery.StateComplete, At: 200})
	must(t, err)

	d, err := ReadDiagnostics(ctx, db)
	must(t, err)
	if d.Scan == nil || len(d.Scan.Results) != 8 {
		t.Fatalf("scan = %+v", d.Scan)
	}
	// Counts by detector: most first, then by name; each named in words, never by its key.
	want := []DetectorCount{
		{Detector: "core/plex", Name: "Plex", Count: 3, Hosts: 2},
		{Detector: "core/http-fallback", Name: "HTTP service", Count: 2, Hosts: 2},
		{Detector: "core/from-a-newer-hops", Name: "A built-in detector this HOPS doesn't have (\"core/from-a-newer-hops\")", Count: 1, Hosts: 1},
		{Detector: YoursDetectorRef(mine), Name: "My app", Count: 1, Hosts: 1},
		{Detector: "core/sonarr", Name: "My Sonarr", Count: 1, Hosts: 1},
	}
	if !slices.Equal(d.Summary, want) {
		t.Fatalf("summary:\n got %+v\nwant %+v", d.Summary, want)
	}
	// Unrecognised: the fallback detector's rows only, in address order.
	if len(d.Unidentified) != 2 || d.Unidentified[0].Host != "192.168.1.5" || d.Unidentified[1].Host != "192.168.1.30" ||
		d.Unidentified[0].Server != "nginx" || d.Unidentified[0].NameSource != discovery.NameFromTitle {
		t.Fatalf("unidentified = %+v", d.Unidentified)
	}
	// No gateway record on a finished network scan: a save that failed, said as such.
	if !strings.HasPrefix(d.GatewayMissing, "HOPS couldn't save what it found on this computer's gateway for this scan.") ||
		len(d.GatewayLines) != 0 {
		t.Fatalf("gateway missing %q, lines %q", d.GatewayMissing, d.GatewayLines)
	}
}

// A row no detector made is said as what it is (Task 7.26): a device that announced itself or answered HOPS's question,
// or a site of a file check HOPS didn't recognise; never as a built-in detector this HOPS doesn't have. The keys are the
// ones discovery itself saves.
func TestTheDiagnosticsSayWhatARowWithNoDetectorIs(t *testing.T) {
	ctx := context.Background()
	summaryOf := func(source NewScan, keys ...string) *DiagnosticsAnswer {
		t.Helper()
		db := created(t)
		run, err := StartScan(ctx, db, source)
		must(t, err)
		for i, key := range keys {
			_, err := AddResult(ctx, db, run, NewResult{Host: fmt.Sprintf("192.168.1.%d", 10+i), Port: 80,
				URL: fmt.Sprintf("http://192.168.1.%d/", 10+i), Detector: key, Confidence: "medium", Name: "Row"})
			must(t, err)
		}
		_, err = FinishScan(ctx, db, run, ScanEnd{State: discovery.StateComplete, At: 200})
		must(t, err)
		d, err := ReadDiagnostics(ctx, db)
		must(t, err)
		return d
	}
	check := func(d *DiagnosticsAnswer, want []DetectorCount) {
		t.Helper()
		if !slices.Equal(d.Summary, want) {
			t.Fatalf("summary:\n got %+v\nwant %+v", d.Summary, want)
		}
	}

	d := summaryOf(NewScan{Source: "network", Ranges: "192.168.1.0/24", Intensity: "passive", At: 100},
		discovery.MDNSDetectorID, discovery.SSDPDetectorID, discovery.SNMPDetectorID, "core/plex")
	check(d, []DetectorCount{
		{Detector: "passive/mdns", Name: "No detector: devices that announced themselves", Count: 1, Hosts: 1, NoDetector: true},
		{Detector: "passive/snmp", Name: "No detector: devices that said what they are when HOPS asked them", Count: 1, Hosts: 1, NoDetector: true},
		{Detector: "passive/ssdp", Name: "No detector: smart TVs, media players and other devices that answered when HOPS asked the whole network", Count: 1, Hosts: 1, NoDetector: true},
		{Detector: "core/plex", Name: "Plex", Count: 1, Hosts: 1},
	})
	if len(d.Unidentified) != 0 {
		t.Fatalf("a device that announced itself isn't a web page no detector matched: %+v", d.Unidentified)
	}

	d = summaryOf(NewScan{Source: "file", File: fileFactsForTest(), At: 100}, discovery.FileSiteDetectorID, "core/plex")
	check(d, []DetectorCount{
		{Detector: "file/site", Name: "No detector: sites from your file that HOPS didn't recognise", Count: 1, Hosts: 1, NoDetector: true},
		{Detector: "core/plex", Name: "Plex", Count: 1, Hosts: 1},
	})
	// It is a web page no detector matched, so it is under Unrecognised services, never "every web page matched".
	if len(d.Unidentified) != 1 || d.Unidentified[0].Host != "192.168.1.10" {
		t.Fatalf("the file's unrecognised site: %+v", d.Unidentified)
	}
}

// Unrecognised services after a check of a file (Task 7.26): the sites no detector knows are listed, whatever the scan's
// state, so the page never says every web page matched a detector when some didn't.
func TestTheDiagnosticsListAFilesSitesNoDetectorKnows(t *testing.T) {
	ctx := context.Background()
	for _, state := range []string{"", discovery.StateComplete, discovery.StateCancelled} {
		db := created(t)
		run, err := StartScan(ctx, db, NewScan{Source: "file", File: fileFactsForTest(), At: 100})
		must(t, err)
		for _, r := range []NewResult{
			{Host: "wiki.example.lan", Port: 443, URL: "https://wiki.example.lan/", Detector: discovery.FileSiteDetectorID, Confidence: "medium", Name: "Wiki"},
			{Host: "plex.example.lan", Port: 32400, URL: "http://plex.example.lan:32400/", Detector: "core/plex", Confidence: "high", Name: "Plex"},
		} {
			_, err := AddResult(ctx, db, run, r)
			must(t, err)
		}
		if state != "" {
			_, err = FinishScan(ctx, db, run, ScanEnd{State: state, At: 200})
			must(t, err)
		}
		d, err := ReadDiagnostics(ctx, db)
		must(t, err)
		if len(d.Unidentified) != 1 || d.Unidentified[0].Name != "Wiki" {
			t.Errorf("state %q: unrecognised = %+v, want the Wiki site only", state, d.Unidentified)
		}
	}
}

// The gateway's lines and the slow machines' lines, from the facts the scan holds, in today's words.
func TestTheDiagnosticsWordTheGatewayAndTheSlowMachines(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	notIn := false
	must(t, SetGateway(ctx, db, run, Gateway{Address: "192.168.1.1", Name: "router.example.lan", Kind: discovery.GatewayRouter,
		State: discovery.GatewayChecked, InRange: &notIn, Ports: []int{80, 443}}))
	for _, h := range []SlowHost{
		{Host: "192.168.1.13", HostName: "qnap.example.lan", Stopped: scanfacts.SlowStoppedChecks, Ports: []int{8080}},
		{Host: "192.168.1.9", Stopped: scanfacts.SlowStoppedPorts},
		{Host: "192.168.1.20", Ports: []int{80}},
	} {
		must(t, SetSlowHost(ctx, db, run, h))
	}
	d, err := ReadDiagnostics(ctx, db)
	must(t, err)
	wantGateway := []string{
		"This computer's gateway is 192.168.1.1 (router.example.lan), which is usually your router.",
		"It isn't in the scan range, but HOPS checked it anyway. HOPS tried the ports routers use for their pages: 80, 443, 8080, 8443, 4443, 10443, 444, 81, 8000 and 8888.",
		"For https, HOPS asked for router.example.lan by name first, then by its address.",
		"Ports that answered: 80 and 443. Each web page is in the results; anything else is under Not listed, with why.",
	}
	if !slices.Equal(d.GatewayLines, wantGateway) || d.GatewayMissing != "" {
		t.Fatalf("gateway lines:\n got %q\nwant %q (missing %q)", d.GatewayLines, wantGateway, d.GatewayMissing)
	}
	wantSlow := []SlowHostLines{
		{Host: "192.168.1.9", Lines: []string{"192.168.1.9: HOPS ran out of time before it had tried every port, so a page here may be missing, and an app here may be listed under a general name."}},
		{Host: "192.168.1.13", Lines: []string{
			"192.168.1.13 (qnap.example.lan): HOPS ran out of time before every app check had run, so an app here may be listed under a general name.",
			"Port 8080 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name."}},
		{Host: "192.168.1.20", Lines: []string{"192.168.1.20: Port 80 stopped answering, so HOPS stopped asking it for more pages, and an app on it may be listed under a general name."}},
	}
	if len(d.SlowHostLines) != len(wantSlow) {
		t.Fatalf("slow machines = %+v", d.SlowHostLines)
	}
	for i, w := range wantSlow {
		if g := d.SlowHostLines[i]; g.Host != w.Host || !slices.Equal(g.Lines, w.Lines) {
			t.Errorf("slow machine %d:\n got %+v\nwant %+v", i, g, w)
		}
	}

	// A skipped gateway says why, in the problem's words.
	run = startNetwork(t, db)
	must(t, SetGateway(ctx, db, run, Gateway{Kind: discovery.GatewayRouter, State: discovery.GatewaySkipped,
		Problem: scanfacts.GatewayListenOnly}))
	d, err = ReadDiagnostics(ctx, db)
	must(t, err)
	if !slices.Equal(d.GatewayLines, []string{"A Listen only scan tries no web ports, so HOPS didn't check the router for a web page."}) {
		t.Fatalf("skipped: %q", d.GatewayLines)
	}
	// Not found: the problem's words between today's lines.
	run = startNetwork(t, db)
	must(t, SetGateway(ctx, db, run, Gateway{Kind: discovery.GatewayRouter, State: discovery.GatewayNotFound,
		Problem: scanfacts.GatewayNoRoute}))
	d, err = ReadDiagnostics(ctx, db)
	must(t, err)
	if !slices.Equal(d.GatewayLines, []string{"HOPS couldn't find this computer's gateway.",
		"This computer has no IPv4 default route, so HOPS found no gateway to check (HOPS only checks an IPv4 gateway).",
		"To include your router, add its address (for example 192.168.1.1) to the scan range."}) {
		t.Fatalf("not found: %q", d.GatewayLines)
	}
}

// A network scan with no gateway record says why by its state; a file check never checks one, so says nothing.
// No words blame an older version: every scan in the tables is this HOPS's own.
func TestTheDiagnosticsSayWhyANetworkScanHasNoGateway(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		end  *ScanEnd
		want string
	}{
		{nil, "This scan hasn't checked this computer's gateway yet. Reload the page in a moment."},
		{&ScanEnd{State: discovery.StateCancelled, At: 200}, "This scan stopped before HOPS saved what it found on this computer's gateway."},
		{&ScanEnd{State: discovery.StateFailed, Failure: scanfacts.FailStopped, At: 200}, "This scan stopped before HOPS saved what it found on this computer's gateway."},
		{&ScanEnd{State: discovery.StateComplete, At: 200}, "HOPS couldn't save what it found on this computer's gateway for this scan. Run the scan again; if it keeps happening"},
	} {
		db := created(t)
		run := startNetwork(t, db)
		if c.end != nil {
			_, err := FinishScan(ctx, db, run, *c.end)
			must(t, err)
		}
		d, err := ReadDiagnostics(ctx, db)
		must(t, err)
		if !strings.HasPrefix(d.GatewayMissing, c.want) || strings.Contains(d.GatewayMissing, "older") {
			t.Errorf("%+v: %q, want %q", c.end, d.GatewayMissing, c.want)
		}
	}
	db := created(t)
	run, err := StartScan(ctx, db, NewScan{Source: "file", File: fileFactsForTest(), At: 100})
	must(t, err)
	_, err = FinishScan(ctx, db, run, ScanEnd{State: discovery.StateComplete, At: 200})
	must(t, err)
	d, err := ReadDiagnostics(ctx, db)
	must(t, err)
	if d.GatewayMissing != "" || len(d.GatewayLines) != 0 {
		t.Fatalf("file check: missing %q, lines %q", d.GatewayMissing, d.GatewayLines)
	}
}

// One read: a part of the scan that can't be read fails the whole answer (the page's can't-load), never an empty
// list in its place.
func TestDiagnosticsThatCantBeReadFailWhole(t *testing.T) {
	ctx := context.Background()
	for _, table := range []string{"scan_results", "scan_left_out", "scan_gateway", "scan_slow_hosts", "detectors"} {
		db := created(t)
		run := startNetwork(t, db)
		_, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.10", Port: 80, URL: "http://192.168.1.10/",
			Detector: "core/plex", Confidence: "high", Name: "Plex"})
		must(t, err)
		mustExec(t, db, `PRAGMA foreign_keys = OFF; ALTER TABLE `+table+` RENAME TO gone`)
		if d, err := ReadDiagnostics(ctx, db); err == nil {
			t.Errorf("%s unreadable: answered %+v, want a failed read", table, d)
		}
	}
}

// Task 8.50: every row read says whether no app's detector recognised it, by the one list the diagnostics use: the scan
// read whole, the diagnostics' own list, and one row read after a change to it.
func TestEveryRowSaysWhetherAnAppWasRecognised(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	mine, err := SaveDetector(ctx, db, Detector{Name: "My app", Confidence: "high", Enabled: true, Ports: []int{9000},
		Rules: map[string][]string{scanfacts.RuleTitleContains: {"My app"}}}, 1)
	must(t, err)
	want := map[string]bool{"core/plex": false, YoursDetectorRef(mine): false, discovery.MDNSDetectorID: false,
		discovery.SSDPDetectorID: false, discovery.SNMPDetectorID: false, discovery.FileSiteDetectorID: true}
	fallbacks := discovery.NewRegistry(nil).Fallback()
	if len(fallbacks) == 0 {
		t.Fatal("no fallback detector to look at")
	}
	for _, d := range fallbacks {
		want[d.ID()] = true
	}
	run := startNetwork(t, db)
	ids, port := map[string]int64{}, 8000
	for det := range want {
		port++
		ids[det], err = AddResult(ctx, db, run, NewResult{Host: "192.168.1.10", Port: port,
			URL: fmt.Sprintf("http://192.168.1.10:%d/", port), Detector: det, Confidence: "medium", Name: "Row"})
		must(t, err)
	}
	check := func(where string, rows []ShownResult, rowsWanted int) {
		t.Helper()
		if len(rows) != rowsWanted {
			t.Fatalf("%s: %d rows, want %d", where, len(rows), rowsWanted)
		}
		for _, r := range rows {
			if r.NotRecognised != want[r.Detector] {
				t.Errorf("%s: %s: notRecognised %v, want %v", where, r.Detector, r.NotRecognised, want[r.Detector])
			}
		}
	}
	d, err := ReadDiagnostics(ctx, db)
	must(t, err)
	check("the scan", d.Scan.Results, len(want))
	check("the diagnostics' list", d.Unidentified, 1+len(fallbacks))
	ticked := "ticked"
	for det, id := range ids {
		row, err := ChangeResult(ctx, db, id, ResultChange{Choice: &ticked}, nil)
		must(t, err)
		check("a changed row, "+det, []ShownResult{*row}, 1)
	}
}
