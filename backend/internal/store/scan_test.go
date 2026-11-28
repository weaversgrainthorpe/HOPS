package store

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// Discovery's latest scan (design §2.11; plan phase 1.7; Task 197): one scan at a time, no JSON, "Added"
// worked out live. Made-up addresses only.

var discoveryScanTables = []string{"scan", "scan_hosts", "scan_results", "scan_result_paths", "scan_result_behind",
	"scan_result_up_codes", "scan_replaced", "scan_left_out", "scan_gateway", "scan_gateway_ports", "scan_slow_hosts",
	"scan_slow_host_ports", "scan_file_entries", "scan_warnings"}

func startNetwork(t *testing.T, db *sql.DB) Run {
	t.Helper()
	run, err := StartScan(context.Background(), db, NewScan{Source: "network", Ranges: "192.168.1.0/24",
		Intensity: "light", DomainTried: "example.lan", At: 100})
	if err != nil {
		t.Fatalf("%v (%s)", err, detailOf(err))
	}
	return run
}

func fileFactsForTest() *FileFacts {
	return &FileFacts{Found: 12, NotRead: 1, NmapOther: 2, NmapSkipped: 0, CaddyUnreadable: true, ProxyLocal: 3,
		ProxySites: 4, ProxyPatterns: 1}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%v (%s)", err, detailOf(err))
	}
}

// fillScan puts a row in every scan table, through the store's own functions.
func fillScan(t *testing.T, db *sql.DB, run Run) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.10", HostName: "nas", Port: 32400,
		URL: "http://192.168.1.10:32400/", Detector: "core/plex", Confidence: "high", Category: "media", Name: "Plex",
		Description: "Films", Icon: "mdi:home", PageIconURL: "http://192.168.1.10:32400/favicon.ico", HTTPStatus: 200,
		Server: "nginx", NameSource: "title", Paths: []ResultPath{{URL: "http://192.168.1.10:32400/web", Checked: true}},
		Behind: []string{"192.168.1.10:32400"},
		Domain: &DomainCheck{Outcome: "same", URL: "https://nas.example.lan/", AddressURL: "http://192.168.1.10:32400/"}})
	must(t, err)
	must(t, SetResultEdits(ctx, db, id, Edits{Name: "My Plex", Icon: "mdi:server", UpCodes: [][2]int{{200, 299}}}))
	must(t, AddReplaced(ctx, db, run, "Old Plex", "http://192.168.1.10:32400/old", id))
	must(t, AddLeftOut(ctx, db, run, LeftOut{Host: "192.168.1.10", Port: 8080, Path: "/", Reason: "status", HTTPCode: 405}))
	must(t, SetGateway(ctx, db, run, Gateway{Address: "192.168.1.1", Kind: "router", State: "checked", InRange: yes(true),
		Ports: []int{443, 80}}))
	must(t, SetSlowHost(ctx, db, run, SlowHost{Host: "192.168.1.11", Stopped: "ports", Ports: []int{9000}}))
	must(t, AddFileEntries(ctx, db, run, []FileEntry{{Group: "public", Address: "site.example.com"}}))
	_, err = AddWarning(ctx, db, run, Warning{Kind: "names-missing", Count: 3, Total: 10})
	must(t, err)
	return id
}

func yes(b bool) *bool { return &b }

func TestStartingAScanRemovesThePreviousOneFirst(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	old := startNetwork(t, db)
	fillScan(t, db, old)
	for _, table := range discoveryScanTables {
		if count(t, db, `SELECT count(*) FROM `+table) == 0 {
			t.Fatalf("the test left %s empty", table)
		}
	}
	run, err := StartScan(ctx, db, NewScan{Source: "file", File: fileFactsForTest(), At: 100})
	must(t, err)
	if run == old {
		t.Fatal("the new scan has the old one's run")
	}
	for _, table := range discoveryScanTables {
		want := 0
		if table == "scan" {
			want = 1
		}
		if n := count(t, db, `SELECT count(*) FROM `+table); n != want {
			t.Errorf("%s holds %d rows after a new start, want %d", table, n, want)
		}
	}
	// The built-ins the old results used went with them (decision 2): their thin rows aren't left behind.
	for _, table := range []string{"detectors", "icons", "discovery_categories"} {
		if n := count(t, db, `SELECT count(*) FROM `+table); n != 0 {
			t.Errorf("%d thin rows left in %s", n, table)
		}
	}
	got, err := ReadScan(ctx, db)
	must(t, err)
	if got.Source != "file" || got.State != "running" || !reflect.DeepEqual(got.File, fileFactsForTest()) || len(got.Results) != 0 {
		t.Errorf("read %+v", got)
	}
	// The old scan's worker, still running, can't write into the new scan: refused, never written quietly.
	_, err = AddResult(ctx, db, old, NewResult{Host: "192.168.1.10", Port: 80, URL: "http://192.168.1.10/",
		Detector: "core/plex", Confidence: "high", Name: "Late"})
	if !errors.Is(err, ErrScanReplaced) {
		t.Errorf("a write from the old scan: %v, want ErrScanReplaced", err)
	}
	if _, err := AddWarning(ctx, db, old, Warning{Kind: "result-not-saved"}); !errors.Is(err, ErrScanReplaced) {
		t.Errorf("a warning from the old scan: %v", err)
	}
	if n := count(t, db, `SELECT count(*) FROM scan_results`) + count(t, db, `SELECT count(*) FROM scan_warnings`); n != 0 {
		t.Errorf("%d rows written by the old scan", n)
	}
}

// One transaction: a start whose new row is refused leaves the old scan whole and as old as it was.
func TestAStartThatFailsChangesNothing(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	old := startNetwork(t, db)
	fillScan(t, db, old)
	before := map[string]int{}
	for _, table := range discoveryScanTables {
		before[table] = count(t, db, `SELECT count(*) FROM `+table)
	}
	bad := fileFactsForTest()
	bad.Found = -1 // refused by the database, after the delete
	if _, err := StartScan(ctx, db, NewScan{Source: "file", File: bad, At: 200}); err == nil {
		t.Fatal("a start with a negative count went through")
	}
	for _, table := range discoveryScanTables {
		if n := count(t, db, `SELECT count(*) FROM `+table); n != before[table] {
			t.Errorf("%s: %d rows, was %d", table, n, before[table])
		}
	}
	got, err := ReadScan(ctx, db)
	must(t, err)
	if got.StartedAt != 100 || got.Source != "network" {
		t.Errorf("the old scan changed: %+v", got)
	}
	// A start refused before anything is written says so plainly.
	for name, ns := range map[string]NewScan{
		"a network scan with no range": {Source: "network", Intensity: "light", At: 1},
		"a file check with no facts":   {Source: "file", At: 1},
		"a file check with a domain":   {Source: "file", File: fileFactsForTest(), DomainTried: "example.lan", At: 1},
		"no time":                      {Source: "network", Ranges: "192.168.1.0/24", Intensity: "light"},
	} {
		_, err := StartScan(ctx, db, ns)
		var r *Refused
		if !errors.As(err, &r) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
}

func TestAFailedScanSaysWhyAndItsResultsDontLookCurrent(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	fillScan(t, db, run)
	ok, err := FinishScan(ctx, db, run, ScanEnd{State: "failed", Failure: "time-limit", TimeLimitMinutes: 30, At: 500})
	must(t, err)
	if !ok {
		t.Fatal("the finish wasn't written")
	}
	got, err := ReadScan(ctx, db)
	must(t, err)
	if got.State != "failed" || got.Failure != "time-limit" || got.FinishedAt != 500 ||
		!strings.Contains(got.FailureWords, "30-minute limit") || !strings.Contains(got.FailureWords, "incomplete") {
		t.Errorf("read %+v", got)
	}
	plainWords(t, got.FailureWords)
	// Finished: it is never overwritten (a later finish from a stopped worker changes nothing), and nothing
	// more is added to it.
	ok, err = FinishScan(ctx, db, run, ScanEnd{State: "complete", At: 600})
	must(t, err)
	if ok {
		t.Error("a finished scan was finished again")
	}
	if _, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.12", Port: 80, URL: "http://192.168.1.12/",
		Detector: "core/plex", Confidence: "high", Name: "Late"}); !errors.Is(err, ErrScanFinished) {
		t.Errorf("a result after the end: %v", err)
	}
	// A finish the database would refuse is refused before it is written, in plain words.
	run2 := startNetwork(t, db)
	for name, end := range map[string]ScanEnd{
		"failed with no failure":       {State: "failed", At: 1},
		"a failure on a complete scan": {State: "complete", Failure: "shutdown", At: 1},
		"a time limit with no minutes": {State: "failed", Failure: "time-limit", At: 1},
		"running is not an end":        {State: "running", At: 1},
		"a failure HOPS doesn't know":  {State: "failed", Failure: "gremlins", At: 1},
	} {
		_, err := FinishScan(ctx, db, run2, end)
		var r *Refused
		if !errors.As(err, &r) {
			t.Errorf("%s: %v, want a refusal", name, err)
		}
	}
	// Every failure kind has its words; the technical detail is never in them.
	for _, f := range ScanFailures {
		w := scanFailureWords(f, 30)
		if w == "" || strings.Contains(w, "x-detail") {
			t.Errorf("%s: %q", f, w)
		}
		plainWords(t, w)
	}
}

func TestAddedIsWorkedOutFromTheTilesAddress(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	id, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.10", Port: 80, URL: "http://192.168.1.10/",
		Detector: "core/plex", Confidence: "high", Name: "Plex"})
	must(t, err)
	added := func() bool {
		t.Helper()
		got, err := ReadScan(ctx, db)
		must(t, err)
		for _, r := range got.Results {
			if r.ID == id {
				return r.Added
			}
		}
		t.Fatal("the result is gone")
		return false
	}
	if added() {
		t.Fatal("Added with no tile")
	}
	mustExec(t, db, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 1);
INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t1', 'd1', 0, 'Main');
INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('l1', 'link', 't1', 0, 0, 0, 'Plex');
INSERT INTO link_tiles (item_id, url) VALUES ('l1', 'http://192.168.1.10/');`)
	if !added() {
		t.Error("not Added though a tile has its address")
	}
	mustExec(t, db, `UPDATE link_tiles SET url = 'http://192.168.1.10:8080/' WHERE item_id = 'l1'`)
	if added() {
		t.Error("still Added after the tile's address changed")
	}
	// The address the admin typed in Edit… is the one a tile made from it has.
	must(t, SetResultEdits(ctx, db, id, Edits{URL: "http://192.168.1.10:8080/"}))
	if !added() {
		t.Error("not Added though a tile has its edited address")
	}
	mustExec(t, db, `DELETE FROM items WHERE id = 'l1'`)
	if added() {
		t.Error("still Added after the tile was deleted")
	}
}

func TestTheScansListsRoundTripAsRows(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	id := fillScan(t, db, run)
	mine, err := SaveDetector(ctx, db, fullDetector(), 1)
	must(t, err)
	id2, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.11", URL: "http://192.168.1.11", Detector: YoursDetectorRef(mine),
		Confidence: "medium", Name: "Printer", Domain: &DomainCheck{Outcome: "used-by-port", URL: "https://printer.example.lan/",
			AddressURL: "http://192.168.1.11", Port: 631}})
	must(t, err)
	must(t, SetResultChoice(ctx, db, id2, "ignored"))
	must(t, AddLeftOut(ctx, db, run, LeftOut{Host: "192.168.1.11", Port: 80, Reason: "redirect-same-host",
		Target: "https://192.168.1.11", TargetPort: 443}))
	must(t, AddLeftOut(ctx, db, run, LeftOut{Host: "192.168.1.11", Port: 9000, Reason: "unfinished", FetchFailure: "closed"}))
	must(t, AddFileEntries(ctx, db, run, []FileEntry{
		{Group: "behind", Address: "192.168.1.10:80", Name: "films.example.lan"},
		{Group: "no-answer", Address: "http://192.168.1.12/", NoAnswer: "refused", NoSiteName: "old.example.lan"},
		{Group: "not-page", Address: "http://192.168.1.13/", Reason: "redirect-no-answer", Target: "192.168.1.14", NoAnswer: "timeout"},
		{Group: "other-path", Address: "http://192.168.1.10/b", Reason: "other-path", Link: "http://192.168.1.10/a"},
	}))
	got, err := ReadScan(ctx, db)
	must(t, err)
	if len(got.Results) != 2 {
		t.Fatalf("%d results", len(got.Results))
	}
	r := got.Results[0]
	if r.ID != id || r.HostName != "nas" || r.Port != 32400 || r.Detector != "core/plex" || r.Category != "media" ||
		r.Icon != "mdi:home" || r.PageIconURL != "http://192.168.1.10:32400/favicon.ico" || r.HTTPStatus != 200 ||
		r.Server != "nginx" || r.NameSource != "title" || r.Choice != "none" ||
		!reflect.DeepEqual(r.Paths, []ResultPath{{URL: "http://192.168.1.10:32400/web", Checked: true}}) ||
		!reflect.DeepEqual(r.Behind, []string{"192.168.1.10:32400"}) ||
		r.Edits.Name != "My Plex" || r.Edits.Icon != "mdi:server" || !reflect.DeepEqual(r.Edits.UpCodes, [][2]int{{200, 299}}) ||
		r.Domain == nil || r.Domain.Outcome != "same" || r.Domain.Name != "nas.example.lan" {
		t.Errorf("result 1 read back: %+v %+v", r, r.Domain)
	}
	r2 := got.Results[1]
	if r2.Port != 0 || r2.Detector != YoursDetectorRef(mine) || r2.Choice != "ignored" || r2.Domain.Port != 631 ||
		!strings.Contains(r2.Domain.Words, "631") {
		t.Errorf("result 2 read back: %+v %+v", r2, r2.Domain)
	}
	if len(got.Replaced) != 1 || got.Replaced[0].ByResult != id || got.Replaced[0].OldName != "Old Plex" {
		t.Errorf("replaced: %+v", got.Replaced)
	}
	if got.Gateway == nil || !reflect.DeepEqual(got.Gateway.Ports, []int{443, 80}) || got.Gateway.InRange == nil || !*got.Gateway.InRange {
		t.Errorf("gateway: %+v", got.Gateway)
	}
	if len(got.SlowHosts) != 1 || got.SlowHosts[0].Stopped != "ports" || !reflect.DeepEqual(got.SlowHosts[0].Ports, []int{9000}) {
		t.Errorf("slow hosts: %+v", got.SlowHosts)
	}
	if len(got.LeftOut) != 3 {
		t.Fatalf("left out: %+v", got.LeftOut)
	}
	for _, l := range got.LeftOut {
		plainWords(t, l.Words)
		switch l.Port {
		case 8080:
			if l.Words != "Answered, but not with a web page (405 Method Not Allowed)" {
				t.Errorf("405: %q", l.Words)
			}
		case 80:
			if l.Words != "Sends visitors to https://192.168.1.11 (port 443), which HOPS checks on its own." {
				t.Errorf("same host: %q", l.Words)
			}
		case 9000:
			if l.Words != "The page didn't finish loading: the server closed the connection" {
				t.Errorf("unfinished: %q", l.Words)
			}
		}
	}
	if len(got.FileEntries) != 5 || got.FileEntries[0].Group != "public" {
		t.Fatalf("file entries: %+v", got.FileEntries)
	}
	want := map[string]string{
		"192.168.1.10:80":       "films.example.lan",
		"http://192.168.1.12/":  "nothing answered on that port (connection refused) (its name old.example.lan gave no site, so HOPS checked this address instead)",
		"http://192.168.1.13/":  "Sends visitors to 192.168.1.14, which didn't answer (no answer within 5 seconds)",
		"http://192.168.1.10/b": "Not checked: offered in the address box of http://192.168.1.10/a",
	}
	for _, e := range got.FileEntries[1:] {
		if e.Words != want[e.Address] {
			t.Errorf("%s: %q\n want %q", e.Address, e.Words, want[e.Address])
		}
	}
	// The counts of the groups are worked out from the rows.
	if got.FileGroupCounts["public"] != 1 || got.FileGroupCounts["behind"] != 1 || got.FileGroupCounts["not-read"] != 0 {
		t.Errorf("counts: %v", got.FileGroupCounts)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Words != "Some device names may be missing: 3 of 10 addresses couldn't be looked up." {
		t.Errorf("warnings: %+v", got.Warnings)
	}
}

func TestAWriteTheDatabaseWouldRefuseIsRefusedInPlainWords(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	before := func() map[string]int {
		m := map[string]int{}
		for _, table := range discoveryScanTables {
			m[table] = count(t, db, `SELECT count(*) FROM `+table)
		}
		return m
	}
	start := before()
	for name, f := range map[string]func() error{
		"a result with no detector": func() error {
			_, err := AddResult(ctx, db, run, NewResult{Host: "h", URL: "http://h/", Confidence: "high", Name: "x"})
			return err
		},
		"a result from a detector not there": func() error {
			_, err := AddResult(ctx, db, run, NewResult{Host: "h", URL: "http://h/", Detector: "yours:9", Confidence: "high", Name: "x"})
			return err
		},
		"a result whose category is gone": func() error {
			_, err := AddResult(ctx, db, run, NewResult{Host: "h", URL: "http://h/", Detector: "core/plex", Confidence: "high",
				Name: "x", Category: "yours:5"})
			return err
		},
		"a left-out reason HOPS doesn't know": func() error { return AddLeftOut(ctx, db, run, LeftOut{Host: "h", Port: 80, Reason: "gremlins"}) },
		"a 405 with no code":                  func() error { return AddLeftOut(ctx, db, run, LeftOut{Host: "h", Port: 80, Reason: "status"}) },
		"a slow machine with nothing stopped": func() error { return SetSlowHost(ctx, db, run, SlowHost{Host: "h"}) },
		"a file entry in the wrong group": func() error {
			return AddFileEntries(ctx, db, run, []FileEntry{{Group: "public", Address: "a"}, {Group: "lookup", Address: "b", Reason: "status", HTTPCode: 404}})
		},
		"a warning HOPS doesn't name": func() error { _, err := AddWarning(ctx, db, run, Warning{Kind: "gremlins"}); return err },
		"a gateway problem on a checked gateway": func() error {
			return SetGateway(ctx, db, run, Gateway{Address: "192.168.1.1", State: "checked", Problem: "no-route"})
		},
	} {
		err := f()
		var r *Refused
		if !errors.As(err, &r) {
			t.Errorf("%s: %v, want a refusal", name, err)
			continue
		}
		plainWords(t, r.Plain())
		if got := before(); !reflect.DeepEqual(got, start) {
			t.Errorf("%s: rows written: %v, was %v", name, got, start)
		}
	}
}

// Decision 12: a warning kind this HOPS doesn't know (a newer release wrote it) is shown, never dropped.
func TestAnUnknownWarningKindIsShownNeverDropped(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	_, err := AddWarning(ctx, db, run, Warning{Kind: "names-missing", Count: 1, Total: 2})
	must(t, err)
	mustExec(t, db, `INSERT INTO scan_warnings (position, kind, subject, count, detail) VALUES (7, 'from-the-future', 'x', 4, 'raw')`)
	got, err := ReadScan(ctx, db)
	must(t, err)
	if len(got.Warnings) != 2 {
		t.Fatalf("warnings read: %+v", got.Warnings)
	}
	u := got.Warnings[1]
	if u.Known || u.Kind != "from-the-future" || u.Detail != "raw" || !strings.Contains(u.Words, "doesn't recognise") {
		t.Errorf("unknown kind read as %+v", u)
	}
	plainWords(t, u.Words)
}

func TestAWarningIsKeptOnce(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	w := Warning{Kind: "tile-not-marked", Subject: "Plex"}
	first, err := AddWarning(ctx, db, run, w)
	must(t, err)
	again, err := AddWarning(ctx, db, run, w)
	must(t, err)
	if !first || again {
		t.Errorf("added %v then %v; want true then false", first, again)
	}
	_, err = AddWarning(ctx, db, run, Warning{Kind: "tile-not-marked", Subject: "Sonarr"})
	must(t, err)
	if n := count(t, db, `SELECT count(*) FROM scan_warnings`); n != 2 {
		t.Errorf("%d warnings, want 2", n)
	}
	must(t, MarkWarningsLost(ctx, db, run))
	got, err := ReadScan(ctx, db)
	must(t, err)
	if !got.WarningsLost {
		t.Error("warnings_lost not kept")
	}
}

// Every kind in every list has its own words, plain, and a kind not in the list is still worded (shown,
// never dropped).
func TestEveryKindHasItsWords(t *testing.T) {
	for _, r := range LeftOutReasons {
		w := leftOutWords(LeftOut{Reason: r, HTTPCode: 404, Target: "nas.example.lan:8443", TargetPort: 8443, FetchFailure: "tls"})
		if w == "" || strings.Contains(w, "doesn't recognise") {
			t.Errorf("left out %s: %q", r, w)
		}
		plainWords(t, w)
	}
	for _, p := range GatewayProblems {
		plainWords(t, gatewayProblemWords(p, "192.0.2.1"))
	}
	for _, g := range fileGroupReasons {
		for _, r := range g.reasons {
			w := fileEntryWords(FileEntry{Group: g.group, Reason: r, HTTPCode: 404, Target: "192.0.2.4", FetchFailure: "closed",
				NoAnswer: "refused", Link: "http://192.0.2.5/"})
			if w == "" {
				t.Errorf("file entry %s: no words", r)
			}
			plainWords(t, w)
		}
	}
	for _, c := range DomainWhys {
		plainWords(t, domainWhyWords(c))
	}
	for _, o := range DomainChecks {
		dc := DomainCheck{Outcome: o, Name: "nas.example.lan", AddressURL: "http://192.0.2.4/", App: "Grafana", Why: "dns-timeout",
			Target: "other.example.lan", Port: 8080}
		w := domainWords(dc, "http://192.0.2.4/")
		if strings.Contains(w, "doesn't recognise") {
			t.Errorf("domain %s: %q", o, w)
		}
		plainWords(t, w)
	}
	for _, k := range sortedWarningKinds() {
		for _, n := range []int{1, 2} {
			w, known := warningWords(Warning{Kind: k, Subject: "Plex", Count: n, Total: 5, Detail: "x"})
			if !known || w == "" {
				t.Errorf("warning %s: %q", k, w)
			}
			plainWords(t, w)
		}
	}
	for _, unknown := range []string{"gremlins"} {
		for _, w := range []string{leftOutWords(LeftOut{Reason: unknown}), gatewayProblemWords(unknown, ""),
			fileEntryWords(FileEntry{Reason: unknown}), domainWhyWords(unknown), scanFailureWords(unknown, 0)} {
			if !strings.Contains(w, "doesn't recognise") || !strings.Contains(w, unknown) {
				t.Errorf("an unknown kind's words: %q", w)
			}
		}
	}
}

func TestClearEmptiesTheScan(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	fillScan(t, db, run)
	must(t, ClearScan(ctx, db))
	for _, table := range append(discoveryScanTables, "detectors", "icons", "discovery_categories") {
		if n := count(t, db, `SELECT count(*) FROM `+table); n != 0 {
			t.Errorf("%s holds %d rows after Clear", table, n)
		}
	}
	got, err := ReadScan(ctx, db)
	must(t, err)
	if got != nil {
		t.Errorf("a cleared scan read as %+v", got)
	}
	if _, err := AddWarning(ctx, db, run, Warning{Kind: "result-not-saved"}); !errors.Is(err, ErrScanReplaced) {
		t.Errorf("a write after Clear: %v", err)
	}
}

func TestChoicesAndEditsOnAResultThatIsGone(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	startNetwork(t, db)
	if err := SetResultChoice(ctx, db, 42, "ticked"); !errors.Is(err, ErrResultGone) {
		t.Errorf("choice on a result not there: %v", err)
	}
	if err := SetResultEdits(ctx, db, 42, Edits{Name: "x"}); !errors.Is(err, ErrResultGone) {
		t.Errorf("edits on a result not there: %v", err)
	}
	var r *Refused
	run := startNetwork(t, db)
	id, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.10", Port: 80, URL: "http://192.168.1.10/", Detector: "core/plex",
		Confidence: "high", Name: "Plex"})
	must(t, err)
	if err := SetResultChoice(ctx, db, id, "maybe"); !errors.As(err, &r) {
		t.Errorf("a choice HOPS doesn't know: %v", err)
	}
	if err := SetResultEdits(ctx, db, id, Edits{Opacity: ptr(1.5)}); !errors.As(err, &r) {
		t.Errorf("an opacity over 1: %v", err)
	}
	if err := SetResultEdits(ctx, db, id, Edits{Icon: "yours:77"}); !errors.As(err, &r) {
		t.Errorf("an icon not there: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestProgressAndAnUnfinishedScan(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	must(t, SetScanProgress(ctx, db, run, 3, 10))
	var r *Refused
	if err := SetScanProgress(ctx, db, run, 11, 10); !errors.As(err, &r) {
		t.Errorf("progress past its total: %v", err)
	}
	// HOPS restarted while the scan ran: marked failed with why, once.
	ok, err := FailUnfinished(ctx, db, "restarted", 900)
	must(t, err)
	again, err := FailUnfinished(ctx, db, "stopped", 901)
	must(t, err)
	if !ok || again {
		t.Errorf("marked %v then %v; want true then false", ok, again)
	}
	got, err := ReadScan(ctx, db)
	must(t, err)
	if got.State != "failed" || got.Failure != "restarted" || got.ProgressDone != 3 || got.FailureWords == "" {
		t.Errorf("read %+v", got)
	}
	if err := SetScanProgress(ctx, db, run, 4, 10); !errors.Is(err, ErrScanFinished) {
		t.Errorf("progress after the end: %v", err)
	}
}

// A name found shared after a result was saved: the result goes back to its address, unless a tile already
// has its link (it is left as it is, as today).
func TestARevisedDomainLinkLeavesAnAddedResultAlone(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	add := func(host string) int64 {
		id, err := AddResult(ctx, db, run, NewResult{Host: host, Port: 443, URL: "https://" + host + ".example.lan/",
			Detector: "core/plex", Confidence: "high", Name: host,
			Domain: &DomainCheck{Outcome: "same", URL: "https://" + host + ".example.lan/", AddressURL: "http://" + host + "/"}})
		must(t, err)
		return id
	}
	free, added := add("nas"), add("pi")
	mustExec(t, db, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 1);
INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t1', 'd1', 0, 'Main');
INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('l1', 'link', 't1', 0, 0, 0, 'Pi');
INSERT INTO link_tiles (item_id, url) VALUES ('l1', 'https://pi.example.lan/');`)
	for _, c := range []struct {
		id      int64
		host    string
		changed bool
	}{{free, "nas", true}, {added, "pi", false}} {
		dc := DomainCheck{Outcome: "shared", URL: "https://" + c.host + ".example.lan/", AddressURL: "http://" + c.host + "/"}
		changed, err := SetResultDomain(ctx, db, run, c.id, "http://"+c.host+"/", dc)
		must(t, err)
		if changed != c.changed {
			t.Errorf("%s: link changed %v, want %v", c.host, changed, c.changed)
		}
	}
	got, err := ReadScan(ctx, db)
	must(t, err)
	if got.Results[0].URL != "http://nas/" || got.Results[1].URL != "https://pi.example.lan/" ||
		got.Results[0].Domain.Outcome != "shared" || got.Results[1].Domain.Outcome != "shared" {
		t.Errorf("read %+v / %+v", got.Results[0], got.Results[1])
	}
	if _, err := SetResultDomain(ctx, db, run, 99, "", DomainCheck{Outcome: "same", URL: "https://x/", AddressURL: "http://x/"}); !errors.Is(err, ErrResultGone) {
		t.Errorf("a result not there: %v", err)
	}
}
