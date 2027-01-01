package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/plainerr"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Discovery's latest scan (design §2.11; plan phase 1.7; Task 197): one scan at a time, no JSON, "Added"
// worked out live. Made-up addresses only.

var discoveryScanTables = []string{"scan", "scan_hosts", "scan_results", "scan_result_paths", "scan_result_behind",
	"scan_result_up_codes", "scan_left_out", "scan_gateway", "scan_gateway_ports", "scan_slow_hosts",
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
	return &FileFacts{Found: 12, NotRead: 1, NmapOther: 2, NmapSkipped: 0, CaddyUnread: true, ProxyNoAddress: 3,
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
		Description: "Films", Icon: "mdi:home", PageIconURL: "http://192.168.1.10:32400/favicon.ico", HTTPCode: 200,
		Server: "nginx", NameSource: "title", Paths: []ResultPath{{URL: "http://192.168.1.10:32400/web"}},
		Behind: []string{"192.168.1.10:32400"},
		Domain: &DomainCheck{Outcome: "same", URL: "https://nas.example.lan/", AddressURL: "http://192.168.1.10:32400/"}})
	must(t, err)
	must(t, SetResultEdits(ctx, db, id, Edits{Name: "My Plex", Icon: "mdi:server", UpCodes: []CodeRange{{200, 299}}}))
	must(t, AddLeftOut(ctx, db, run, LeftOut{Host: "192.168.1.10", Port: 8080, Path: "/", Reason: "status", HTTPCode: 405}))
	must(t, SetGateway(ctx, db, run, Gateway{Address: "192.168.1.1", Kind: "router", State: "checked", InRange: yes(true),
		Ports: []int{443, 80}}))
	must(t, SetSlowHost(ctx, db, run, SlowHost{Host: "192.168.1.11", Stopped: "ports", Ports: []int{9000}}))
	must(t, AddFileEntries(ctx, db, run, []FileEntry{{Group: "lookup", Address: "http://site.example.com/", Reason: "name-blocked"}}))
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
	if got.Source != "file" || got.State != "running" || !reflect.DeepEqual(&got.File.FileFacts, fileFactsForTest()) || len(got.Results) != 0 {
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

// The stale-data rule: a start that fails after the previous scan was removed leaves no results at all, and
// the tables say the latest scan failed to start (never the previous scan standing as the latest).
func TestAStartThatFailsAfterTheClearLeavesAScanThatDidntStart(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	old := startNetwork(t, db)
	fillScan(t, db, old)
	bad := fileFactsForTest()
	bad.Found = -1 // refused by the database, after the previous scan was removed
	if _, err := StartScan(ctx, db, NewScan{Source: "file", File: bad, At: 200}); err == nil {
		t.Fatal("a start with a negative count went through")
	} else if errors.Is(err, scanfacts.ErrNothingChanged) {
		t.Errorf("a start that failed after the clear says nothing changed: %v", err)
	}
	for _, table := range discoveryScanTables {
		want := 0
		if table == "scan" {
			want = 1
		}
		if n := count(t, db, `SELECT count(*) FROM `+table); n != want {
			t.Errorf("%s: %d rows after a failed start, want %d", table, n, want)
		}
	}
	got, err := ReadScan(ctx, db)
	must(t, err)
	if got.StartedAt != 200 || got.Source != "file" || got.State != "failed" || got.Failure != "not-started" ||
		got.FailureWords != discovery.StartFileFailedText || len(got.Results) != 0 { // a file check's own words (b7)
		t.Errorf("after a failed start: %+v, want this scan failed to start, with no results", got)
	}
	// The old scan's worker can't write into it.
	if _, err := AddResult(ctx, db, old, NewResult{Host: "192.168.1.10", Port: 80, URL: "http://192.168.1.10/",
		Detector: "core/plex", Confidence: "high", Name: "Late"}); !errors.Is(err, ErrScanReplaced) {
		t.Errorf("a write from the old scan: %v, want ErrScanReplaced", err)
	}
}

// A start whose removal of the previous scan fails changes nothing (the scan doesn't run; its route says so).
func TestAStartWhoseClearFailsChangesNothing(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	old := startNetwork(t, db)
	fillScan(t, db, old)
	before := map[string]int{}
	for _, table := range discoveryScanTables {
		before[table] = count(t, db, `SELECT count(*) FROM `+table)
	}
	if _, err := db.Exec(`CREATE TRIGGER no_clear BEFORE DELETE ON scan_warnings BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := StartScan(ctx, db, NewScan{Source: "file", File: fileFactsForTest(), At: 200}); err == nil {
		t.Fatal("a start whose clear failed went through")
	} else if !errors.Is(err, scanfacts.ErrNothingChanged) {
		t.Errorf("a start whose clear failed doesn't say nothing changed: %v", err)
	}
	if _, err := db.Exec(`DROP TRIGGER no_clear`); err != nil {
		t.Fatal(err)
	}
	for _, table := range discoveryScanTables {
		if n := count(t, db, `SELECT count(*) FROM `+table); n != before[table] {
			t.Errorf("%s: %d rows, was %d", table, n, before[table])
		}
	}
	got, err := ReadScan(ctx, db)
	must(t, err)
	if got.StartedAt != 100 || got.Source != "network" || got.State != "running" {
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
		if !errors.As(err, &r) || !errors.Is(err, scanfacts.ErrNothingChanged) {
			t.Errorf("%s: %v, want a refusal, nothing changed", name, err)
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
		!strings.Contains(got.FailureWords, "time limit of 30 minutes") || !strings.Contains(got.FailureWords, "incomplete") {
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
		for _, source := range []string{scanfacts.SourceNetwork, scanfacts.SourceFile} {
			w := scanFailureWords(f, source, 30)
			if w == "" || strings.Contains(w, "x-detail") {
				t.Errorf("%s (%s): %q", f, source, w)
			}
			plainWords(t, w)
		}
	}
	// A file check that couldn't start says so in its own words, never "scan" (b6's carried note).
	if w := scanFailureWords(scanfacts.FailNotStarted, scanfacts.SourceFile, 0); w != discovery.StartFileFailedText {
		t.Errorf("a file check that didn't start: %q", w)
	}
	if w := scanFailureWords(scanfacts.FailNotStarted, scanfacts.SourceNetwork, 0); w != discovery.StartFailedText {
		t.Errorf("a scan that didn't start: %q", w)
	}
	// Every way a file check can fail is said as a check of your file, never as a scan, and says to give HOPS the
	// file again (a check is started only by giving the file). Only a network scan can have addresses HOPS can't
	// scan. The time limit's setting is named as its row shows it, Longest scan (R3.7c c5), the one "scan" allowed.
	for _, f := range ScanFailures {
		if f == scanfacts.FailInvalidTargets {
			continue
		}
		w := scanFailureWords(f, scanfacts.SourceFile, 30)
		said := strings.ReplaceAll(w, SettingLabel(settings.KeyDiscoveryMaxScanMinutes), "")
		if strings.Contains(strings.ToLower(said), "scan") || !strings.Contains(w, "file") {
			t.Errorf("a file check that failed (%s) is said as %q", f, w)
		}
	}
	if w := scanFailureWords(scanfacts.FailTimeLimit, scanfacts.SourceFile, 30); !strings.Contains(w, "time limit of 30 minutes") {
		t.Errorf("a file check's time limit: %q", w)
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
	// An address the admin typed in Edit… that a tile has doesn't make the row Added (a read-only dead end): only the
	// row's own address does. The browser marks it Already a tile, and it can still be changed (controller,
	// 2026-12-12).
	must(t, SetResultEdits(ctx, db, id, Edits{URL: "http://192.168.1.10:8080/"}))
	if added() {
		t.Error("Added though only its edited address is a tile's")
	}
	must(t, SetResultChoice(ctx, db, id, "ticked"))
	must(t, SetResultEdits(ctx, db, id, Edits{URL: "http://192.168.1.10:8080/", Name: "Plex at work"}))
	ticked := "none"
	if _, err := ChangeResult(ctx, db, id, ResultChange{Choice: &ticked}, nil); err != nil {
		t.Errorf("a row whose edited address is a tile's can't be changed: %v", err)
	}
	dc := DomainCheck{Outcome: "same", URL: "https://plex.example.lan/", AddressURL: "http://192.168.1.10/"}
	if changed, _, err := SetResultDomain(ctx, db, run, id, "https://plex.example.lan/", dc); err != nil || !changed {
		t.Errorf("a row whose edited address is a tile's: its domain link wasn't changed (%v, %v)", changed, err)
	}
	mustExec(t, db, `UPDATE scan_results SET url = 'http://192.168.1.10/' WHERE id = ?`, id)
	mustExec(t, db, `UPDATE link_tiles SET url = 'http://192.168.1.10/' WHERE item_id = 'l1'`)
	if !added() {
		t.Error("not Added though a tile has its own address (an edited address beside it)")
	}
	mustExec(t, db, `DELETE FROM items WHERE id = 'l1'`)
	if added() {
		t.Error("still Added after the tile was deleted")
	}
}

// Added follows the one "same address" rule (linkkey.Key; 3.7c review S3), as Already a tile does: a tile whose address
// differs only in capitals, the usual port, a final slash or the part after "?" has the row's address, so the row is
// Added (read-only: a change is refused), never Already a tile with "same address". Another path or port isn't.
func TestAddedUsesTheOneSameAddressRule(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	id, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.10", Port: 443, URL: "HTTPS://NAS.lan:443/",
		Detector: "core/plex", Confidence: "high", Name: "NAS"})
	must(t, err)
	mustExec(t, db, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 1);
INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t1', 'd1', 0, 'Main');
INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('l1', 'link', 't1', 0, 0, 0, 'NAS');
INSERT INTO link_tiles (item_id, url) VALUES ('l1', 'https://nas.lan?x=1');`)
	added := func() bool {
		t.Helper()
		got, err := ReadScan(ctx, db)
		must(t, err)
		return len(got.Results) == 1 && got.Results[0].Added
	}
	if !added() {
		t.Fatal("not Added though a tile has its address (by the same-address rule)")
	}
	var ra *ResultAdded
	if err := SetResultChoice(ctx, db, id, "ticked"); !errors.As(err, &ra) {
		t.Errorf("a change to an Added row: %v, want refused as Added", err)
	}
	for _, other := range []string{"https://nas.lan/admin", "https://nas.lan:8443/", "http://nas.lan/"} {
		mustExec(t, db, `UPDATE link_tiles SET url = ? WHERE item_id = 'l1'`, other)
		if added() {
			t.Errorf("Added with a tile at %s", other)
		}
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
		Confidence: "medium", Name: "Printer", CertNotValid: true, Domain: &DomainCheck{Outcome: "used-by-port", URL: "https://printer.example.lan/",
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
		{Group: "same-page", Address: "http://192.168.1.10/b", Reason: "same-page", Link: "http://192.168.1.10/a"},
	}))
	got, err := ReadScan(ctx, db)
	must(t, err)
	if len(got.Results) != 2 {
		t.Fatalf("%d results", len(got.Results))
	}
	r := got.Results[0]
	if r.ID != id || r.HostName != "nas" || r.Port != 32400 || r.Detector != "core/plex" || r.Category != "media" ||
		r.Icon != "mdi:home" || r.PageIconURL != "http://192.168.1.10:32400/favicon.ico" || r.HTTPCode != 200 ||
		r.Server != "nginx" || r.NameSource != "title" || r.Choice != "none" ||
		!reflect.DeepEqual(r.Paths, []ResultPath{{URL: "http://192.168.1.10:32400/web"}}) ||
		!reflect.DeepEqual(r.Behind, []string{"192.168.1.10:32400"}) ||
		r.Edits.Name != "My Plex" || r.Edits.Icon != "mdi:server" || !reflect.DeepEqual(r.Edits.UpCodes, []CodeRange{{200, 299}}) ||
		r.Domain == nil || r.Domain.Outcome != "same" || r.Domain.Name != "nas.example.lan" || r.CertNotValid {
		t.Errorf("result 1 read back: %+v %+v", r, r.Domain)
	}
	r2 := got.Results[1]
	if r2.Port != 0 || r2.Detector != YoursDetectorRef(mine) || r2.Choice != "ignored" || r2.Domain.Port != 631 || !r2.CertNotValid ||
		!strings.Contains(r2.Domain.Words, "631") {
		t.Errorf("result 2 read back: %+v %+v", r2, r2.Domain)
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
	if len(got.FileEntries) != 5 || got.FileEntries[0].Group != "lookup" ||
		got.FileEntries[0].Words != "Its name leads only to kinds of address HOPS never connects to, for safety. If it is one of your own sites, give it an address on your home network." {
		t.Fatalf("file entries: %+v", got.FileEntries)
	}
	want := map[string]string{
		"192.168.1.10:80":       "films.example.lan",
		"http://192.168.1.12/":  "nothing is listening at that address (its name old.example.lan gave no site, so HOPS checked this address instead)",
		"http://192.168.1.13/":  "Sends visitors to 192.168.1.14, which didn't answer (no answer within 5 seconds)",
		"http://192.168.1.10/b": "Opens the same page as \"http://192.168.1.10/a\", so they share one result.",
	}
	for _, e := range got.FileEntries[1:] {
		if e.Words != want[e.Address] {
			t.Errorf("%s: %q\n want %q", e.Address, e.Words, want[e.Address])
		}
	}
	// The counts of the groups are worked out from the rows.
	if got.FileGroupCounts["lookup"] != 1 || got.FileGroupCounts["behind"] != 1 || got.FileGroupCounts["not-read"] != 0 {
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
		"a left-out reason HOPS doesn't know": func() error { return AddLeftOut(ctx, db, run, LeftOut{Host: "h", Port: 80, Reason: "gremlins"}) },
		"a 405 with no code":                  func() error { return AddLeftOut(ctx, db, run, LeftOut{Host: "h", Port: 80, Reason: "status"}) },
		"a slow machine with nothing stopped": func() error { return SetSlowHost(ctx, db, run, SlowHost{Host: "h"}) },
		"a file entry in the wrong group": func() error {
			return AddFileEntries(ctx, db, run, []FileEntry{{Group: "lookup", Address: "a", Reason: "lookup-failed"}, {Group: "lookup", Address: "b", Reason: "status", HTTPCode: 404}})
		},
		"a warning HOPS doesn't name": func() error { _, err := AddWarning(ctx, db, run, Warning{Kind: "gremlins"}); return err },
		// Refused in HOPS's code first, as the database's rule would (DDL review 2, #7): never clamped to fit.
		"a warning counting more than its total": func() error {
			_, err := AddWarning(ctx, db, run, Warning{Kind: "names-missing", Count: 5, Total: 2})
			return err
		},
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
			fileEntryWords(FileEntry{Reason: unknown}), domainWhyWords(unknown), scanFailureWords(unknown, scanfacts.SourceNetwork, 0)} {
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
	// Automatic text is stored empty, as on a tile (layout review #12, Task 5.A3b): "auto" is no stored form.
	if err := SetResultEdits(ctx, db, id, Edits{TextColour: "auto"}); !errors.As(err, &r) {
		t.Errorf("a text colour of auto: %v", err)
	}
	must(t, SetResultEdits(ctx, db, id, Edits{TextColour: "dark"}))
	must(t, SetResultEdits(ctx, db, id, Edits{}))
	var stored sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT edit_text_colour FROM scan_results WHERE id = ?`, id).Scan(&stored); err != nil || stored.Valid {
		t.Errorf("automatic text stored as %v (%v), want empty", stored, err)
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
	if running, err := ScanUnfinished(ctx, db); err != nil || !running {
		t.Errorf("a running scan: unfinished %v %v", running, err)
	}
	// HOPS restarted while the scan ran: marked failed with why, once.
	ok, err := FailUnfinished(ctx, db, "restarted", 900)
	must(t, err)
	again, err := FailUnfinished(ctx, db, "stopped", 901)
	must(t, err)
	if !ok || again {
		t.Errorf("marked %v then %v; want true then false", ok, again)
	}
	if running, err := ScanUnfinished(ctx, db); err != nil || running {
		t.Errorf("a failed scan: unfinished %v %v", running, err)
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

// A result's id never repeats, across a new scan or Clear (R3): an id the page still shows from an earlier
// scan is refused as not in the latest scan, never taken for a result of the new one.
func TestAResultIdNeverRepeatsAcrossScans(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	seen := map[int64]bool{}
	for i, next := range []func(){
		func() {},
		func() { startNetwork(t, db) },
		func() { must(t, ClearScan(ctx, db)) },
	} {
		next()
		run := startNetwork(t, db)
		id := fillScan(t, db, run)
		if seen[id] {
			t.Fatalf("round %d: result id %d was an earlier scan's", i, id)
		}
		for old := range seen {
			if err := SetResultChoice(ctx, db, old, "ticked"); !errors.Is(err, ErrResultGone) {
				t.Errorf("round %d: ticking an earlier scan's result %d: %v, want ErrResultGone", i, old, err)
			}
			if _, _, err := SetResultDomain(ctx, db, run, old, "", DomainCheck{Outcome: "same", URL: "https://nas.example.lan/",
				AddressURL: "http://192.168.1.10:32400/"}); !errors.Is(err, ErrResultGone) {
				t.Errorf("round %d: an earlier scan's result %d's domain check: %v, want ErrResultGone", i, old, err)
			}
		}
		seen[id] = true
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
		changed, _, err := SetResultDomain(ctx, db, run, c.id, "http://"+c.host+"/", dc)
		must(t, err)
		if changed != c.changed {
			t.Errorf("%s: link changed %v, want %v", c.host, changed, c.changed)
		}
	}
	got, err := ReadScan(ctx, db)
	must(t, err)
	// The Added row keeps its link and its check: never "shared … using the address" with the name's link.
	if got.Results[0].URL != "http://nas/" || got.Results[1].URL != "https://pi.example.lan/" ||
		got.Results[0].Domain.Outcome != "shared" || got.Results[1].Domain.Outcome != "same" {
		t.Errorf("read %+v / %+v", got.Results[0], got.Results[1])
	}
	// The engine then says on the Added row that its name turned out shared. If that write fails, the row
	// still says what the scan first found.
	late := DomainCheck{Outcome: "shared-after-added", URL: "https://pi.example.lan/", AddressURL: "http://pi/"}
	mustExec(t, db, `CREATE TRIGGER no_late BEFORE UPDATE ON scan_results WHEN NEW.domain_check = 'shared-after-added'
BEGIN SELECT RAISE(ABORT, 'refused'); END`)
	if _, _, err := SetResultDomain(ctx, db, run, added, "", late); err == nil {
		t.Fatal("the refused write went through")
	}
	mustExec(t, db, `DROP TRIGGER no_late`)
	got, err = ReadScan(ctx, db)
	must(t, err)
	if r := got.Results[1]; r.URL != "https://pi.example.lan/" || r.Domain.Outcome != "same" {
		t.Errorf("after a failed late mark: %+v %+v", r.URL, r.Domain)
	}
	changed, _, err := SetResultDomain(ctx, db, run, added, "", late)
	must(t, err)
	got, err = ReadScan(ctx, db)
	must(t, err)
	if r := got.Results[1]; changed || r.URL != "https://pi.example.lan/" || r.Domain.Outcome != "shared-after-added" {
		t.Errorf("after the late mark: changed %v, %+v %+v", changed, r.URL, r.Domain)
	}
	if _, _, err := SetResultDomain(ctx, db, run, 99, "", DomainCheck{Outcome: "same", URL: "https://x/", AddressURL: "http://x/"}); !errors.Is(err, ErrResultGone) {
		t.Errorf("a result not there: %v", err)
	}
}

// Review 1, ruling 1: a run never repeats, also across Clear at the same clock value, so an old worker can't
// write into the new scan.
func TestARunNeverRepeatsAcrossClear(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	old := startNetwork(t, db)
	must(t, ClearScan(ctx, db))
	run := startNetwork(t, db) // the same clock value
	if run == old {
		t.Fatal("the new scan has the old one's run")
	}
	if _, err := AddResult(ctx, db, old, NewResult{Host: "192.168.1.10", Port: 80, URL: "http://192.168.1.10/",
		Detector: "core/plex", Confidence: "high", Name: "Late"}); !errors.Is(err, ErrScanReplaced) {
		t.Errorf("a write from the scan before Clear: %v", err)
	}
	// And with the clock stepped back.
	must(t, ClearScan(ctx, db))
	earlier, err := StartScan(ctx, db, NewScan{Source: "network", Ranges: "192.168.1.0/24", Intensity: "light", At: 50})
	must(t, err)
	if _, err := AddWarning(ctx, db, run, Warning{Kind: "result-not-saved"}); !errors.Is(err, ErrScanReplaced) {
		t.Errorf("a write from the scan before (clock stepped back): %v", err)
	}
	if _, err := AddWarning(ctx, db, earlier, Warning{Kind: "result-not-saved"}); err != nil {
		t.Errorf("the new scan's own write: %v", err)
	}
}

// Review 1, ruling 13: a result whose category was deleted while the scan ran is kept, in Other, with
// today's note (never refused, never quietly moved).
func TestAResultWhoseCategoryWentIsKeptInOtherWithANote(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	id, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.10", Port: 80, URL: "http://192.168.1.10/", Detector: "core/plex",
		Confidence: "high", Name: "Plex", Category: "yours:5"})
	must(t, err)
	got, err := ReadScan(ctx, db)
	must(t, err)
	r := got.Results[0]
	if r.ID != id || r.Category != "" || r.CategoryNote != "Its category no longer exists, so it is in Other. Choose another to keep it." {
		t.Errorf("read %+v", r)
	}
	// Choosing a category clears the note.
	must(t, SetResultCategory(ctx, db, id, "media"))
	got, err = ReadScan(ctx, db)
	must(t, err)
	if r := got.Results[0]; r.Category != "media" || r.CategoryNote != "" {
		t.Errorf("after choosing: %+v", r)
	}
}

// Review 1, finding 4: the admin's category change, the Edited mark and Edit…'s page icon have a home.
func TestCategoryEditedMarkAndPageIcon(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	id, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.10", Port: 80, URL: "http://192.168.1.10/", Detector: "core/plex",
		Confidence: "high", Name: "Plex", Category: "media", PageIconURL: "http://192.168.1.10/favicon.ico"})
	must(t, err)
	bare, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.11", Port: 80, URL: "http://192.168.1.11/", Detector: "core/plex",
		Confidence: "high", Name: "Bare"})
	must(t, err)
	must(t, SetResultCategory(ctx, db, id, ""))
	must(t, SetResultEdits(ctx, db, id, Edits{Edited: true, Icon: PageIcon}))
	got, err := ReadScan(ctx, db)
	must(t, err)
	if r := got.Results[0]; r.Category != "" || !r.Edits.Edited || r.Edits.Icon != PageIcon {
		t.Errorf("read %+v", r)
	}
	if n := count(t, db, `SELECT count(*) FROM discovery_categories`); n != 0 {
		t.Errorf("the category nothing uses is still there (%d)", n)
	}
	var r *Refused
	if err := SetResultEdits(ctx, db, bare, Edits{Icon: PageIcon}); !errors.As(err, &r) {
		t.Errorf("the page icon of a page with none: %v", err)
	}
	if err := SetResultCategory(ctx, db, id, "yours:9"); !errors.As(err, &r) {
		t.Errorf("a category not there: %v", err)
	}
	if err := SetResultCategory(ctx, db, 99, ""); !errors.Is(err, ErrResultGone) {
		t.Errorf("a result not there: %v", err)
	}
	// A result already a tile keeps its category, as today.
	mustExec(t, db, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 1);
INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t1', 'd1', 0, 'Main');
INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('l1', 'link', 't1', 0, 0, 0, 'Plex');
INSERT INTO link_tiles (item_id, url) VALUES ('l1', 'http://192.168.1.10/');`)
	var added *ResultAdded
	if err := SetResultCategory(ctx, db, id, "media"); !errors.As(err, &added) {
		t.Errorf("an Added result's category changed: %v", err)
	}
}

// Review 1, finding 7: the same passive answer (no port) once.
func TestThePassiveResultIsKeptOnce(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	r := NewResult{Host: "192.168.1.11", URL: "http://192.168.1.11", Detector: "passive/snmp", Confidence: "medium", Name: "Printer"}
	_, err := AddResult(ctx, db, run, r)
	must(t, err)
	if _, err := AddResult(ctx, db, run, r); err == nil {
		t.Error("the same passive result was stored twice")
	}
	r.Detector = "passive/ssdp" // another source's answer is a row of its own
	_, err = AddResult(ctx, db, run, r)
	must(t, err)
}

// A slow machine saved a second time in one scan is replaced, with its ports, never listed twice (the old store's
// "replaced on a second save", phase 3.7a a9).
func TestASlowMachineSavedAgainIsReplaced(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	must(t, SetSlowHost(ctx, db, run, SlowHost{Host: "192.168.1.8", Ports: []int{80, 8080}}))
	must(t, SetSlowHost(ctx, db, run, SlowHost{Host: "192.168.1.13", HostName: "qnap.lan", Stopped: "checks", Ports: []int{8080}}))
	must(t, SetSlowHost(ctx, db, run, SlowHost{Host: "192.168.1.8", Stopped: "ports", Ports: []int{80}}))
	got, err := ReadScan(ctx, db)
	must(t, err)
	want := []SlowHost{{Host: "192.168.1.8", Stopped: "ports", Ports: []int{80}},
		{Host: "192.168.1.13", HostName: "qnap.lan", Stopped: "checks", Ports: []int{8080}}}
	if len(got.SlowHosts) != len(want) {
		t.Fatalf("slow machines %+v, want %+v", got.SlowHosts, want)
	}
	for i, h := range got.SlowHosts {
		if h.Host != want[i].Host || h.HostName != want[i].HostName || h.Stopped != want[i].Stopped || !reflect.DeepEqual(h.Ports, want[i].Ports) {
			t.Errorf("slow machine %d: %+v, want %+v", i, h, want[i])
		}
	}
}

// Review 1, finding 11: left-out addresses and slow machines in address order, as today (.2 before .10).
func TestLeftOutAndSlowMachinesInAddressOrder(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	for _, h := range []string{"192.168.1.10", "nas.example.lan", "192.168.1.2"} {
		must(t, AddLeftOut(ctx, db, run, LeftOut{Host: h, Port: 80, Reason: "empty"}))
		must(t, SetSlowHost(ctx, db, run, SlowHost{Host: h, Stopped: "checks"}))
	}
	must(t, AddLeftOut(ctx, db, run, LeftOut{Host: "192.168.1.2", Port: 22, Reason: "not-http"}))
	got, err := ReadScan(ctx, db)
	must(t, err)
	var lo, sh []string
	for _, l := range got.LeftOut {
		lo = append(lo, l.Host+":"+strconv.Itoa(l.Port))
	}
	for _, h := range got.SlowHosts {
		sh = append(sh, h.Host)
	}
	if want := []string{"192.168.1.2:22", "192.168.1.2:80", "192.168.1.10:80", "nas.example.lan:80"}; !reflect.DeepEqual(lo, want) {
		t.Errorf("left out %v, want %v", lo, want)
	}
	if want := []string{"192.168.1.2", "192.168.1.10", "nas.example.lan"}; !reflect.DeepEqual(sh, want) {
		t.Errorf("slow machines %v, want %v", sh, want)
	}
}

// Review 1, finding 6: the detector warnings a scan can give have their kinds. (The tables read the
// detectors all or nothing (3.7a), so "partly unreadable" can't happen: none read is detectors-unreadable.)
func TestTheDetectorWarningsAreAllThere(t *testing.T) {
	for _, c := range []struct{ kind, want string }{
		{"detector-nothing-to-match", `Your detector "Old app" has nothing to match any more (site icons are no longer used), so it was skipped. On Settings › Discovery › Detectors, click Edit… on "Old app" and add another thing to match, or click Delete for "Old app" to remove it.`},
		{"detector-bad-pattern", `Your detector "Old app" was skipped: one of its patterns can't be used. On Settings › Discovery › Detectors, click Edit… on "Old app" and fix the pattern.`},
		{"detectors-unreadable", "HOPS couldn't read your detectors (disk error), so it used all its built-in detectors, including any you switched off. " + plainerr.TryAgain},
	} {
		w, known := warningWords(Warning{Kind: c.kind, Subject: "Old app", Detail: "disk error"})
		if !known || w != c.want {
			t.Errorf("%s: %q, %v\nwant %q", c.kind, w, known, c.want)
		}
	}
}

// Review 2, N3: a result already a tile is read-only, as today's promoted rows: its choice and its Edit…
// changes are refused with the words SetResultCategory uses, so it can't be ticked into a second tile.
func TestAnAddedResultIsReadOnly(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	run := startNetwork(t, db)
	id, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.10", Port: 80, URL: "http://192.168.1.10/", Detector: "core/plex",
		Confidence: "high", Name: "Plex"})
	must(t, err)
	mustExec(t, db, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 1);
INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t1', 'd1', 0, 'Main');
INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('l1', 'link', 't1', 0, 0, 0, 'Plex');
INSERT INTO link_tiles (item_id, url) VALUES ('l1', 'http://192.168.1.10/');`)
	for name, err := range map[string]error{
		"choice": SetResultChoice(ctx, db, id, "ticked"),
		"edits":  SetResultEdits(ctx, db, id, Edits{Name: "Twice"}),
	} {
		var r *ResultAdded
		if !errors.As(err, &r) || !strings.Contains(r.Plain(), "already a tile on a dashboard") || r.Name != "Plex" {
			t.Errorf("%s on an Added result: %v, want the refusal SetResultCategory gives, naming its tile", name, err)
		}
	}
	got, err := ReadScan(ctx, db)
	must(t, err)
	if r := got.Results[0]; r.Choice != "none" || r.Edits.Name != "" {
		t.Errorf("an Added result changed: %+v", r)
	}
}

// SetResultChoice ticks, ignores or clears a result.
func SetResultChoice(ctx context.Context, db *sql.DB, id int64, choice string) error {
	if !contains(ResultChoices, choice) {
		return refusedChange(scanBadValue, "choice "+strconv.Quote(choice))
	}
	return inTx(ctx, db, func(q querier) error {
		if err := notAdded(ctx, q, id); err != nil {
			return err
		}
		return setChoice(ctx, q, id, choice)
	})
}

// SetResultCategory moves a result to category (a key or "yours:<id>"; "" = Other). A result already a tile
// is read-only (notAdded).
func SetResultCategory(ctx context.Context, db *sql.DB, id int64, category string) error {
	return inTx(ctx, db, func(q querier) error {
		if err := notAdded(ctx, q, id); err != nil {
			return err
		}
		return setCategory(ctx, q, id, category)
	})
}

// SetResultEdits replaces a result's Edit… changes, whole, in one transaction.
func SetResultEdits(ctx context.Context, db *sql.DB, id int64, e Edits) error {
	if err := editsRefused(e); err != nil {
		return err
	}
	return inTx(ctx, db, func(q querier) error {
		if err := notAdded(ctx, q, id); err != nil {
			return err
		}
		return setEdits(ctx, q, id, e)
	})
}

// Task 9.06 (A06-1): a scan being written while the page reads it is read as it was at one moment. Read a query at a
// time, a slow machine or a result written in between had its ports or its paths without itself, and the read failed.
func TestAScanReadWhileItRunsIsReadAsItWasAtOneMoment(t *testing.T) {
	ctx := context.Background()
	const writes = 150
	for name, write := range map[string]func(db *sql.DB, run Run, i int) error{
		"slow machines": func(db *sql.DB, run Run, i int) error {
			return SetSlowHost(ctx, db, run, SlowHost{Host: fmt.Sprintf("192.168.1.%d", i+1), Stopped: "ports", Ports: []int{80, 443}})
		},
		"results": func(db *sql.DB, run Run, i int) error {
			_, err := AddResult(ctx, db, run, NewResult{Host: "192.168.1.10", Port: 8000 + i, URL: fmt.Sprintf("http://192.168.1.10:%d/", 8000+i),
				Detector: "core/plex", Confidence: "high", Name: "Plex", Paths: []ResultPath{{URL: "http://192.168.1.10/web"}},
				Behind: []string{"192.168.1.11"}})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			db := created(t)
			run := startNetwork(t, db)
			wrote := make(chan error, 1)
			go func() {
				for i := range writes {
					if err := write(db, run, i); err != nil {
						wrote <- err
						return
					}
				}
				wrote <- nil
			}()
			for {
				_, readErr := ReadScan(ctx, db)
				select {
				case err := <-wrote:
					must(t, err)
					got, err := ReadScan(ctx, db)
					must(t, err)
					if n := len(got.SlowHosts) + len(got.Results); n != writes {
						t.Fatalf("read %d of the %d written", n, writes)
					}
					return
				default:
				}
				if readErr != nil {
					werr := <-wrote
					t.Fatalf("a read while the scan was being written: %v (%s); the writes: %v", readErr, detailOf(readErr), werr)
				}
			}
		})
	}
}
