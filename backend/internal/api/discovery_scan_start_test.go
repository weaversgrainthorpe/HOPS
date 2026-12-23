package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// POST /api/discovery/scan (start), POST /api/discovery/scan/cancel and DELETE /api/discovery/scan (Clear), phase
// 3.7b step b7: the latest scan, started, stopped and cleared by its run on the tables, beside the old routes (their
// tests stay until b18). Made-up addresses only; no test scan sends anything onto the LAN (lan_off_test.go).

// finishedInTables puts a finished network scan with one result in the tables (nothing works on it).
func finishedInTables(t *testing.T, sink store.ScanSink) (scanfacts.Run, int64) {
	t.Helper()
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
	return run, id
}

// fileCheckInTables starts a file check in the tables with one address it left out (nothing works on it).
func fileCheckInTables(t *testing.T, sink store.ScanSink) scanfacts.Run {
	t.Helper()
	run, err := sink.Start(context.Background(), scanfacts.NewScan{Source: scanfacts.SourceFile,
		File: &scanfacts.FileFacts{Found: 1}, At: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := sink.AddFileEntries(context.Background(), run, []scanfacts.FileEntry{
		{Group: discovery.FileGroupLookup, Address: "http://flaky.example.com", Reason: scanfacts.FileLookupFailed}}); err != nil {
		t.Fatal(err)
	}
	return run
}

// latestScanOrNil is GET /api/discovery/scan's scan (nil: no scan), which must be read.
func latestScanOrNil(t *testing.T, c *apiClient) map[string]any {
	t.Helper()
	code, resp := c.do(http.MethodGet, "/api/discovery/scan", nil)
	if code != http.StatusOK {
		t.Fatalf("latest scan: %d %v", code, resp)
	}
	scan, _ := resp["scan"].(map[string]any)
	return scan
}

// M1's route half: a scan is started by its run before the answer: 201, the scan as the latest (the previous
// one's results gone at once, R3), no old scan row; its domain is tried and remembered for the next New scan form.
func TestAScanIsStartedByItsRunAndAnswersTheLatestScan(t *testing.T) {
	withOwnNetworks(t, "192.0.2.1/24")
	r, c, tables := latestScanRouter(t, nil)
	t.Cleanup(r.discoveryOrch.Stop)
	_, oldID := finishedInTables(t, tables)
	code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": " 192.0.2.0/30 ",
		"intensity": discovery.IntensityPassive, "domain": "  Example.COM. "})
	scan, _ := resp["scan"].(map[string]any)
	if code != http.StatusCreated || scan == nil {
		t.Fatalf("start: %d %v", code, resp)
	}
	if scan["source"] != scanfacts.SourceNetwork || scan["ranges"] != "192.0.2.0/30" || scan["intensity"] != discovery.IntensityPassive ||
		scan["domainTried"] != "example.com" || !strings.HasSuffix(fmt.Sprint(scan["startedAt"]), "Z") {
		t.Fatalf("the started scan: %v", scan)
	}
	for _, row := range scan["results"].([]any) {
		if row.(map[string]any)["id"] == float64(oldID) {
			t.Fatal("the previous scan's result is still in the answer")
		}
	}
	if _, ok := resp["domainNotRemembered"]; ok {
		t.Fatalf("domainNotRemembered = %v", resp["domainNotRemembered"])
	}
	if got := r.settings.Text(settings.KeyDiscoveryDomain); got != "example.com" {
		t.Errorf("remembered domain %q, want example.com", got)
	}
	waitIdle(t, r)
	if s := latestScanOrNil(t, c); s == nil || s["state"] != discovery.StateComplete || s["domainTried"] != "example.com" {
		t.Fatalf("after it ended: %v", s)
	}
	// An empty domain starts a scan with none, and clears the memory.
	if code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "192.0.2.0/30", "intensity": discovery.IntensityPassive}); code != http.StatusCreated {
		t.Fatalf("start with no domain: %d %v", code, resp)
	}
	waitIdle(t, r)
	if got := r.settings.Text(settings.KeyDiscoveryDomain); got != "" {
		t.Errorf("remembered domain %q after a scan with none, want cleared", got)
	}
}

// Port of TestCreateScan_RefusesForbiddenTargetsAndConcurrentScans and Task 140's TestCreateScan_ChecksItsDomain:
// forbidden or oversized targets, an empty range, a thoroughness HOPS doesn't have and a domain that isn't one are
// refused (400; the domain under its field) and change nothing: the previous scan stays, the remembered domain is
// kept. A start while a scan or check holds the slot is 409, saying which.
func TestAStartIsRefusedForWhatItCantScanAndWhileOneRuns(t *testing.T) {
	withOwnNetworks(t, "192.0.2.1/24")
	r, c, tables := latestScanRouter(t, nil)
	t.Cleanup(r.discoveryOrch.Stop)
	if _, err := r.settings.Set(context.Background(), settings.KeyDiscoveryDomain, "example.org"); err != nil {
		t.Fatal(err)
	}
	finishedInTables(t, tables)
	unchanged := func(what string) {
		t.Helper()
		s := latestScanOrNil(t, c)
		if s == nil || s["ranges"] != "192.0.2.0/24" || len(s["results"].([]any)) != 1 {
			t.Fatalf("%s: the previous scan changed: %v", what, s)
		}
		if got := r.settings.Text(settings.KeyDiscoveryDomain); got != "example.org" {
			t.Fatalf("%s: remembered domain %q, want example.org kept", what, got)
		}
	}
	for _, ranges := range []string{
		"0.0.0.0/0", "10.0.0.0/15", "1.0.0.0-255.255.255.255", "169.254.169.254", "169.253.255.250-169.254.0.5",
		"224.0.0.0/24", "255.255.255.255", "240.0.0.0/24", "100.100.100.0/24", "0xa9fea9fe", "::ffff:169.254.169.254", "  ",
	} {
		if code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": ranges, "intensity": "passive"}); code != http.StatusBadRequest {
			t.Errorf("%q: %d %v, want 400", ranges, code, resp)
		}
	}
	if code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "192.0.2.0/30", "intensity": "extreme"}); code != http.StatusBadRequest ||
		resp["error"] != "Choose how thorough the scan is: Listen only, Light or Thorough." {
		t.Errorf("unknown thoroughness: %d %v", code, resp)
	}
	for _, bad := range []string{"https://example.com", "example.com/x", "192.0.2.5", "example .com", "example.com:443", "ex_ample.com"} {
		code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "192.0.2.0/30", "intensity": "passive", "domain": bad})
		if code != http.StatusBadRequest || resp["field"] != "domain" || !strings.Contains(fmt.Sprint(resp["error"]), "example.com") {
			t.Errorf("%q: %d %v, want 400 on the domain field, saying how to fix it", bad, code, resp)
		}
	}
	unchanged("refused fields")

	// The slot held: by a network scan, by a file check, or by one not in the tables yet.
	if !r.discoveryOrch.Reserve() {
		t.Fatal("reserve")
	}
	code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "192.0.2.0/30", "intensity": "passive", "domain": "lab.example.com"})
	if code != http.StatusConflict || resp["error"] != "HOPS is busy with Discovery for a moment. Try again." {
		t.Fatalf("busy, not in the tables yet: %d %v", code, resp)
	}
	unchanged("busy")
	startedInTables(t, tables)
	if code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "192.0.2.0/30"}); code != http.StatusConflict ||
		resp["error"] != scanBusyScan || !strings.Contains(scanBusyScan, "already running") {
		t.Fatalf("busy with a scan: %d %v", code, resp)
	}
	fileCheckInTables(t, tables)
	if code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "192.0.2.0/30"}); code != http.StatusConflict ||
		resp["error"] != scanBusyFileCheck {
		t.Fatalf("busy with a file check: %d %v", code, resp)
	}
	r.discoveryOrch.Release()
}

// Port of TestCreateScanBody_IgnoresHomeDomain: a page from before Task 110 sending a home domain still starts its
// scan, without it (the body has no field for it); the one domain field is Your domain.
func TestTheStartBodyTakesNoHomeDomain(t *testing.T) {
	withOwnNetworks(t, "192.0.2.1/24")
	var body startScanBody
	if err := json.NewDecoder(strings.NewReader(`{"ranges":"192.0.2.0/30","intensity":"light","internalDomain":"example.lan"}`)).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body != (startScanBody{Ranges: "192.0.2.0/30", Intensity: "light"}) {
		t.Fatalf("body = %+v", body)
	}
	ty := reflect.TypeOf(body)
	for i := 0; i < ty.NumField(); i++ {
		if tag := ty.Field(i).Tag.Get("json"); tag != "domain" && strings.Contains(strings.ToLower(tag), "domain") {
			t.Errorf("the start body takes %q again", tag)
		}
	}
	r, c, _ := latestScanRouter(t, nil)
	t.Cleanup(r.discoveryOrch.Stop)
	code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "192.0.2.0/30", "intensity": "passive",
		"internalDomain": "example.lan"})
	scan, _ := resp["scan"].(map[string]any)
	if code != http.StatusCreated || scan == nil {
		t.Fatalf("start: %d %v", code, resp)
	}
	if _, ok := scan["domainTried"]; ok {
		t.Fatalf("a home domain was taken as the scan's domain: %v", scan)
	}
	waitIdle(t, r)
}

// M1: a start that fails is refused in the engine's words: the clear failed (the last scan still there, the
// domain memory untouched) or it failed after the clear (the tables say it didn't start). The slot is free again.
func TestAScanThatCantStartIsRefusedInItsWords(t *testing.T) {
	withOwnNetworks(t, "192.0.2.1/24")
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("the clear failed: %w", scanfacts.ErrNothingChanged), discovery.StartNothingChangedText},
		{errors.New("the scan row couldn't be written"), discovery.StartFailedAnswerText},
	} {
		r, c, _ := latestScanRouter(t, func(s store.ScanSink) scanfacts.Sink { return startFailsSink{s, tc.err} })
		if _, err := r.settings.Set(context.Background(), settings.KeyDiscoveryDomain, "example.org"); err != nil {
			t.Fatal(err)
		}
		code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "192.0.2.0/30", "intensity": "passive", "domain": "example.com"})
		if code != http.StatusInternalServerError || resp["error"] != tc.want {
			t.Fatalf("%v: %d %v, want 500 %q", tc.err, code, resp, tc.want)
		}
		if got := r.settings.Text(settings.KeyDiscoveryDomain); got != "example.org" {
			t.Errorf("%v: a scan that didn't start changed the remembered domain to %q", tc.err, got)
		}
		if !r.discoveryOrch.Reserve() {
			t.Fatalf("%v: the slot was kept", tc.err)
		}
		r.discoveryOrch.Release()
	}
}

// cancelScan posts Cancel: its status and answer.
func cancelScan(c *apiClient) (int, map[string]any) {
	c.t.Helper()
	return c.do(http.MethodPost, "/api/discovery/scan/cancel", nil)
}

// Port of Task 119's TestCancelSaysWhatHappened: Cancel says what really happened. No scan: 404. A running scan
// with its worker: cancelling, and the tables then say cancelled. One that ended: finished. One left running with
// nothing working on it: marked failed (stopped), with why. One whose worker hasn't started: 409, nothing marked. A
// file check is called a check.
func TestCancelSaysWhatHappenedToTheLatestScan(t *testing.T) {
	r, c, tables := latestScanRouter(t, nil)
	t.Cleanup(r.discoveryOrch.Stop)
	if code, resp := cancelScan(c); code != http.StatusNotFound || resp["error"] != noScanToCancelText {
		t.Fatalf("no scan: %d %v", code, resp)
	}
	if code, _ := c.do(http.MethodGet, "/api/discovery/scan/cancel", nil); code != http.StatusMethodNotAllowed {
		t.Fatalf("GET cancel: %d", code)
	}

	finishedInTables(t, tables)
	if code, resp := cancelScan(c); code != http.StatusOK || resp["result"] != "finished" ||
		resp["message"] != "This scan had already finished, so there was nothing to cancel." {
		t.Fatalf("finished: %d %v", code, resp)
	}

	// Slot reserved, worker not yet started: nothing marked, and said.
	startedInTables(t, tables)
	if !r.discoveryOrch.Reserve() {
		t.Fatal("reserve")
	}
	if code, resp := cancelScan(c); code != http.StatusConflict || resp["error"] != "This scan is just starting. Click Cancel again in a moment." {
		t.Fatalf("starting: %d %v", code, resp)
	}
	if s := latestScanOrNil(t, c); s["state"] != discovery.StateRunning {
		t.Fatalf("a starting scan was marked: %v", s)
	}
	r.discoveryOrch.Release()

	// Left running with nothing working on it: marked failed, with why.
	if code, resp := cancelScan(c); code != http.StatusOK || resp["result"] != "stopped" ||
		resp["message"] != "HOPS had already stopped working on this scan, so it is marked as failed. If you need it, click New scan on Settings › Discovery to scan again." {
		t.Fatalf("stuck: %d %v", code, resp)
	}
	if s := latestScanOrNil(t, c); s["state"] != discovery.StateFailed || s["failure"] != scanfacts.FailStopped ||
		s["failureWords"] != discovery.StuckScanReason {
		t.Fatalf("stuck scan = %v", s)
	}
	fileCheckInTables(t, tables)
	if code, resp := cancelScan(c); code != http.StatusOK || resp["result"] != "stopped" ||
		resp["message"] != "HOPS had already stopped working on this check, so it is marked as failed. Give HOPS the file again on Settings › Discovery › Sites from a file if you need it checked." {
		t.Fatalf("stuck check: %d %v", code, resp)
	}
	if code, resp := cancelScan(c); code != http.StatusOK || resp["message"] != "This check had already finished, so there was nothing to cancel." {
		t.Fatalf("finished check: %d %v", code, resp)
	}
}

// holdMDNS holds a test scan at its first mDNS question until release is closed; asked is closed when it is asked.
func holdMDNS(t *testing.T) (asked, release chan struct{}) {
	t.Helper()
	asked, release = make(chan struct{}), make(chan struct{})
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
	return asked, release
}

// A running scan's worker is stopped by Cancel, found by the scan's run: the tables then say it was cancelled.
func TestCancelStopsTheRunningScan(t *testing.T) {
	withOwnNetworks(t, "192.0.2.1/24")
	r, c, _ := latestScanRouter(t, nil)
	t.Cleanup(r.discoveryOrch.Stop)
	asked, release := holdMDNS(t)
	if code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "192.0.2.0/30", "intensity": "passive"}); code != http.StatusCreated {
		close(release)
		t.Fatalf("start: %d %v", code, resp)
	}
	<-asked
	code, resp := cancelScan(c)
	close(release)
	if code != http.StatusOK || resp["result"] != "cancelling" {
		t.Fatalf("cancel: %d %v", code, resp)
	}
	if _, ok := resp["message"]; ok {
		t.Fatalf("cancelling says %v", resp["message"])
	}
	waitIdle(t, r)
	if s := latestScanOrNil(t, c); s["state"] != discovery.StateCancelled {
		t.Fatalf("after Cancel: %v", s)
	}
}

// A Cancel that can't read the scan, or can't mark one left running, says so; it never says cancelled.
func TestACancelThatCantCheckOrMarkSaysSo(t *testing.T) {
	_, c, sink := latestScanRouter(t, func(s store.ScanSink) scanfacts.Sink {
		return countingSink{ScanSink: s, reads: new(atomic.Int32), failSettle: true}
	})
	startedInTables(t, sink)
	if code, resp := cancelScan(c); code != http.StatusInternalServerError || resp["error"] != tablesNotStoppedWords {
		t.Fatalf("settle failed: %d %v", code, resp)
	}
	if _, err := sink.DB.Exec(`PRAGMA foreign_keys = OFF; ALTER TABLE scan_results RENAME TO gone`); err != nil {
		t.Fatal(err)
	}
	buf := captureLog(t)
	code, resp := cancelScan(c)
	msg, _ := resp["error"].(string)
	if code != http.StatusInternalServerError || msg != cancelUncheckedText || !strings.Contains(msg, "please report it") {
		t.Fatalf("unreadable: %d %v", code, resp)
	}
	// C1's port (TestDiscoveryScanFailureIsLogged): a failure asking for a report has logged its cause.
	if !strings.Contains(buf.String(), "level=ERROR") || !strings.Contains(buf.String(), "no such table") {
		t.Fatalf("no log line with the cause: %s", buf.String())
	}
}

// clearFailsSink can't clear the tables (a backup holding the database, say).
type clearFailsSink struct{ store.ScanSink }

func (clearFailsSink) Clear(context.Context) error { return errors.New("database is locked") }

// Clear (owner 2026-12-11: "Delete scan" becomes Clear): the latest scan is gone, a file check's addresses with it,
// and a read then answers no scan; a second Clear is no failure. Refused while a scan or check runs (409: cancel it
// first, naming which), and a clear that fails changes nothing (500), in words; one left running with nothing
// working on it is cleared.
func TestClearEmptiesTheLatestScan(t *testing.T) {
	r, c, tables := latestScanRouter(t, nil)
	t.Cleanup(r.discoveryOrch.Stop)
	fileCheckInTables(t, tables)
	if n := tableCount(t, tables.DB, `SELECT count(*) FROM scan_file_entries`); n == 0 {
		t.Fatal("the check has no addresses; the test needs one")
	}
	if !r.discoveryOrch.Reserve() {
		t.Fatal("reserve")
	}
	// N9 (review 3.7b): the slot held with no scan running in the tables (a category delete, a start in between):
	// never "a scan or check is still running".
	tables.Clear(context.Background())
	if code, resp := c.do(http.MethodDelete, "/api/discovery/scan", nil); code != http.StatusConflict ||
		resp["error"] != "HOPS is busy with Discovery for a moment. Try again." {
		t.Fatalf("busy, nothing running in the tables: %d %v", code, resp)
	}
	fileCheckInTables(t, tables)
	if code, resp := c.do(http.MethodDelete, "/api/discovery/scan", nil); code != http.StatusConflict ||
		resp["error"] != "This check is still running. Cancel the check first, then clear it." {
		t.Fatalf("busy check: %d %v", code, resp)
	}
	run := startedInTables(t, tables)
	if code, resp := c.do(http.MethodDelete, "/api/discovery/scan", nil); code != http.StatusConflict ||
		resp["error"] != "This scan is still running. Cancel the scan first, then clear it." {
		t.Fatalf("busy scan: %d %v", code, resp)
	}
	r.discoveryOrch.Release()
	if s := latestScanOrNil(t, c); s == nil {
		t.Fatal("a refused clear removed the scan")
	}

	fileCheckInTables(t, tables) // left running with nothing working on it: cleared
	code, resp := c.do(http.MethodDelete, "/api/discovery/scan", nil)
	if code != http.StatusOK || resp["cleared"] != true {
		t.Fatalf("clear: %d %v", code, resp)
	}
	if s := latestScanOrNil(t, c); s != nil {
		t.Fatalf("after Clear the latest scan is %v, want none", s)
	}
	for _, table := range []string{"scan", "scan_results", "scan_file_entries", "scan_warnings"} {
		if n := tableCount(t, tables.DB, `SELECT count(*) FROM `+table); n != 0 {
			t.Errorf("%s: %d rows after Clear", table, n)
		}
	}
	if _, err := store.AddResult(context.Background(), tables.DB, run, store.NewResult{Host: "192.0.2.10", Port: 80,
		URL: "http://192.0.2.10/", Detector: "core/plex", Confidence: "high", Name: "Plex"}); !errors.Is(err, store.ErrScanReplaced) {
		t.Errorf("a write of a cleared scan's run: %v, want refused", err)
	}
	if code, resp := c.do(http.MethodDelete, "/api/discovery/scan", nil); code != http.StatusOK || resp["cleared"] != true {
		t.Fatalf("a second clear: %d %v", code, resp)
	}

	_, c, tables = latestScanRouter(t, func(s store.ScanSink) scanfacts.Sink { return clearFailsSink{s} })
	finishedInTables(t, tables)
	if code, resp := c.do(http.MethodDelete, "/api/discovery/scan", nil); code != http.StatusInternalServerError ||
		resp["error"] != clearFailedText {
		t.Fatalf("a clear that failed: %d %v", code, resp)
	}
	if s := latestScanOrNil(t, c); s == nil || len(s["results"].([]any)) != 1 {
		t.Fatalf("a clear that failed changed the scan: %v", s)
	}
}

// Clear forgets the scan's warnings the tables couldn't take (held in memory), so nothing of it is left.
func TestClearForgetsTheScansUnsavedWarnings(t *testing.T) {
	withOwnNetworks(t, "192.0.2.1/24")
	r, c, _ := latestScanRouter(t, func(s store.ScanSink) scanfacts.Sink { return warningsFailSink{s} })
	t.Cleanup(r.discoveryOrch.Stop)
	if code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "192.0.2.0/30", "intensity": "passive"}); code != http.StatusCreated {
		t.Fatalf("start: %d %v", code, resp)
	}
	waitIdle(t, r)
	s, err := store.ReadScan(context.Background(), r.storeDB)
	if err != nil || s == nil || len(r.discoveryOrch.RunNow(s.RunToken).Unsaved) == 0 {
		t.Fatalf("the scan held no unsaved warning (%v); the test needs one", err)
	}
	if code, resp := c.do(http.MethodDelete, "/api/discovery/scan", nil); code != http.StatusOK {
		t.Fatalf("clear: %d %v", code, resp)
	}
	if u := r.discoveryOrch.RunNow(s.RunToken).Unsaved; len(u) != 0 {
		t.Fatalf("the cleared scan's unsaved warnings are still held: %v", u)
	}
}

// Owner, 2026-12-11: the scan's own working data is not backed up. Starting a scan, a file check, Cancel, Clear and a change to a result (b8) make no
// backup first; a dashboard's save still does (TestBackupsTablesBackupBeforeEachChange).
func TestDiscoveryScanChangesMakeNoBackup(t *testing.T) {
	withOwnNetworks(t, "192.0.2.1/24")
	for _, mp := range [][2]string{{http.MethodPost, "/api/discovery/scan"}, {http.MethodDelete, "/api/discovery/scan"},
		{http.MethodPost, "/api/discovery/scan/cancel"}, {http.MethodPost, "/api/discovery/scan/file"},
		{http.MethodPatch, "/api/discovery/scan/results/12"}} {
		if tablesChange(mp[0], mp[1]) {
			t.Errorf("%s %s takes a backup first", mp[0], mp[1])
		}
	}
	// Add writes tiles, which you made: HOPS backs up first, and the preview lets it through (b9).
	if !tablesChange(http.MethodPost, "/api/discovery/scan/add") {
		t.Error("Add from the latest scan isn't a change HOPS backs up first")
	}
	for _, mp := range [][2]string{{http.MethodGet, "/api/discovery/scan/add"}, {http.MethodPut, "/api/discovery/scan/add"}} {
		if tablesChange(mp[0], mp[1]) {
			t.Errorf("%s %s is a change", mp[0], mp[1])
		}
	}
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	t.Cleanup(r.discoveryOrch.Stop)
	c := newClient(t, h)
	if code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "192.0.2.0/30", "intensity": "passive"}); code != http.StatusCreated {
		t.Fatalf("start: %d %v", code, resp)
	}
	cancelScan(c)
	waitIdle(t, r)
	if code, out := uploadCheck(c, "http://127.0.0.1:9/"); code != http.StatusCreated {
		t.Fatalf("file check: %d %v", code, out)
	}
	waitIdle(t, r)
	_, id := finishedInTables(t, store.ScanSink{DB: r.storeDB})
	if code, resp := c.do(http.MethodPatch, resultPath(id), map[string]any{"choice": "ticked",
		"edits": map[string]any{"name": "Films"}}); code != http.StatusOK {
		t.Fatalf("a change to a result: %d %v", code, resp)
	}
	if code, resp := c.do(http.MethodDelete, "/api/discovery/scan", nil); code != http.StatusOK {
		t.Fatalf("clear: %d %v", code, resp)
	}
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != 0 {
		t.Fatalf("%d backups made by Discovery's scan changes, want none", n)
	}
}

// Port of TestSmokeRoutesNoFiveHundred's Discovery probes onto the latest scan's routes, on a HOPS with its tables:
// none answers a 5xx for a representative request.
func TestSmokeLatestScanRoutesNoFiveHundred(t *testing.T) {
	r, c, _ := latestScanRouter(t, nil)
	t.Cleanup(r.discoveryOrch.Stop)
	for _, p := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/discovery/scan", nil},
		{http.MethodPost, "/api/discovery/scan/cancel", nil},
		{http.MethodDelete, "/api/discovery/scan", nil},
		{http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "172.16.0.0/24", "intensity": "passive"}},
		{http.MethodPost, "/api/discovery/scan/cancel", nil},
		{http.MethodGet, "/api/discovery/scan/diagnostics", nil},
		{http.MethodDelete, "/api/discovery/scan", nil},
	} {
		if code, resp := c.do(p.method, p.path, p.body); code >= 500 {
			t.Fatalf("%s %s: %d %v", p.method, p.path, code, resp)
		}
	}
	waitIdle(t, r)
}

// Phase 3.7c E2 (a): Clear no longer wipes a file check's addresses from the database files on disk, so Settings ›
// Discovery has nothing to say about addresses left there, even when something was still reading the database as
// the check was cleared.
func TestAClearedFileCheckLeavesNoNoticeAboutItsAddresses(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hops.db")
	db, err := sqlitefile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Create(ctx, db); err != nil {
		t.Fatal(err)
	}
	r, h, _ := setupTestRouterCfg(t, "", nil, nil, t.TempDir(), nil, db)
	t.Cleanup(r.discoveryOrch.Stop)
	r.storeDB = db
	c := newClient(t, h)
	tables := store.ScanSink{DB: db}
	fileCheckInTables(t, tables)

	reader, err := sqlitefile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	tx, err := reader.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM scan_file_entries`).Scan(&n); err != nil || n == 0 {
		t.Fatalf("test set-up: the reader sees %d addresses (%v)", n, err)
	}
	if code, resp := c.do(http.MethodDelete, "/api/discovery/scan", nil); code != http.StatusOK || resp["cleared"] != true {
		t.Fatalf("clear: %d %v", code, resp)
	}
	code, resp := c.do(http.MethodGet, "/api/discovery/scan", nil)
	if code != http.StatusOK || resp["scan"] != nil {
		t.Fatalf("latest scan after Clear: %d %v", code, resp)
	}
	if p, has := resp["problems"]; has {
		t.Errorf("Settings › Discovery says %v after a clear, want nothing", p)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
}

// An address on the internet is refused before anything starts (owner, 2026-12-23): in words, naming it, with the
// latest scan left as it was. One HOPS can't tell, as it can't read its own networks, is said as that.
func TestAScanOfTheInternetIsRefused(t *testing.T) {
	r, c, tables := fileCheckRouterNoOld(t)
	run := startedInTables(t, tables)
	if _, err := tables.Finish(context.Background(), run, scanfacts.ScanEnd{State: discovery.StateComplete, At: 2}); err != nil {
		t.Fatal(err)
	}
	before := latestRead(t, c)
	for _, intensity := range []string{discovery.IntensityPassive, discovery.IntensityLight, discovery.IntensityFull} {
		code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "192.168.1.0/30, 203.0.113.0/30", "intensity": intensity})
		if code != http.StatusBadRequest || !strings.HasPrefix(fmt.Sprint(resp["error"]), "203.0.113.0/30 is on the internet, not your home network") {
			t.Errorf("%s: %d %v", intensity, code, resp)
		}
	}
	old := ownNetworksOf
	ownNetworksOf = func() ([]net.Addr, error) { return nil, errors.New("netlink refused") }
	t.Cleanup(func() { ownNetworksOf = old })
	if code, resp := c.do(http.MethodPost, "/api/discovery/scan", map[string]any{"ranges": "203.0.113.0/30", "intensity": "light"}); code != http.StatusInternalServerError ||
		resp["error"] != discovery.OwnNetworksScanText {
		t.Errorf("own networks unreadable: %d %v", code, resp)
	}
	if after := latestRead(t, c); !reflect.DeepEqual(after, before) {
		t.Errorf("the latest scan was touched: %v, was %v", after, before)
	}
	if !r.discoveryOrch.Reserve() {
		t.Fatal("the scan slot is taken")
	}
	r.discoveryOrch.Release()
}
