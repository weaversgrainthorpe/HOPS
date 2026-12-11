package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// POST /api/discovery/scan/file (phase 3.7b step b6): a check of the addresses in one file, started by its run, on
// the latest-scan tables. Tests use IP addresses only (127.0.0.1 and documentation ranges), so the check never asks
// a real DNS server; nothing listens on the loopback ports used, and no test scan sends anything onto the LAN
// (lan_off_test.go).

// fileCheckRouter is latestScanRouter's test HOPS with its discovery engine as made, and the old discovery database.
func fileCheckRouter(t *testing.T) (*Router, *apiClient, store.ScanSink, *sql.DB) {
	t.Helper()
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	t.Cleanup(r.discoveryOrch.Stop)
	tables := testScanSink(t, r.settings)
	r.storeDB = tables.DB
	return r, newClient(t, h), tables, db
}

func fileCheckRouterNoOld(t *testing.T) (*Router, *apiClient, store.ScanSink) {
	t.Helper()
	r, c, tables, _ := fileCheckRouter(t)
	return r, c, tables
}

// uploadCheck sends text as a file's text to the new route: its status and answer.
func uploadCheck(c *apiClient, text string) (int, map[string]any) {
	c.t.Helper()
	w := c.rawReq(http.MethodPost, "/api/discovery/scan/file", []byte(text), "text/plain")
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// latestRead is GET /api/discovery/scan's answer, which must be a scan.
func latestRead(t *testing.T, c *apiClient) map[string]any {
	t.Helper()
	code, resp := c.do(http.MethodGet, "/api/discovery/scan", nil)
	scan, _ := resp["scan"].(map[string]any)
	if code != http.StatusOK || scan == nil {
		t.Fatalf("latest scan: %d %v", code, resp)
	}
	return scan
}

// waitCheckEnded waits until the check's worker has ended and freed the scan slot (waitIdle, the file tests' one
// wait), then requires the tables to say the check ended.
func waitCheckEnded(t *testing.T, r *Router, tables *store.ScanSink) {
	t.Helper()
	waitIdle(t, r)
	s, err := store.ReadScan(context.Background(), tables.DB)
	if err != nil {
		t.Fatal(err)
	}
	if s == nil || s.State == discovery.StateRunning || r.discoveryOrch.RunNow(s.RunToken).Working {
		t.Fatalf("the check's worker ended, but the latest scan is %+v", s)
	}
}

// A check started: 201, what the upload read from the file, and the check as the latest scan (a file check, running
// or already ended), read whole from the tables.
func TestAFileCheckIsStartedByItsRunAndAnswersTheLatestScan(t *testing.T) {
	r, c, tables, old := fileCheckRouter(t)
	code, out := uploadCheck(c, "http://127.0.0.1:9/ and http://192.0.2.10/")
	if code != http.StatusCreated {
		t.Fatalf("upload: %d %v", code, out)
	}
	upload, _ := out["upload"].(map[string]any)
	scan, _ := out["scan"].(map[string]any)
	if upload["found"] != float64(2) || scan == nil || scan["source"] != "file" {
		t.Fatalf("answer: %v", out)
	}
	if file, _ := scan["file"].(map[string]any); file["found"] != float64(2) {
		t.Errorf("the check's own facts: %v", scan["file"])
	}
	if _, ok := out["messages"]; ok {
		t.Errorf("a started check has words of its own: %v", out["messages"])
	}
	waitCheckEnded(t, r, &tables)
	if latestRead(t, c)["source"] != "file" {
		t.Error("the latest scan isn't the check")
	}
	// No old scan row: the check is the run's only.
	if n := countRows(t, old, `SELECT COUNT(*) FROM scans`); n != 0 {
		t.Errorf("%d old scan rows written", n)
	}
	// Only POST.
	if w := c.rawReq(http.MethodGet, "/api/discovery/scan/file", nil, ""); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d", w.Code)
	}
}

// A file with nothing to check starts nothing: 200, what it held, the words (nothing found; a JSON file that
// couldn't be read) and no scan; the previous scan is left as it was.
func TestAFileWithNothingToCheckStartsNothing(t *testing.T) {
	_, c, tables := fileCheckRouterNoOld(t)
	run := startedInTables(t, tables)
	if _, err := tables.Finish(context.Background(), run, scanfacts.ScanEnd{State: discovery.StateComplete, At: 2}); err != nil {
		t.Fatal(err)
	}
	code, out := uploadCheck(c, `{"apps":{"http":`)
	if code != http.StatusOK {
		t.Fatalf("upload: %d %v", code, out)
	}
	if _, ok := out["scan"]; ok {
		t.Fatalf("a scan was sent for a file with nothing to check: %v", out)
	}
	msgs := fmt.Sprint(out["messages"])
	if !strings.Contains(msgs, fileSitesNoneFoundText) || !strings.Contains(msgs, discovery.FileJSONUnreadableText) {
		t.Errorf("messages: %v", out["messages"])
	}
	if upload, _ := out["upload"].(map[string]any); upload["jsonUnreadable"] != true || upload["found"] != float64(0) {
		t.Errorf("upload: %v", out["upload"])
	}
	if latestRead(t, c)["source"] != "network" {
		t.Error("the previous scan was touched")
	}
}

// Refused while a scan or check runs (the one slot), in words that say which, and nothing is kept: the file is
// checked only when given again. When HOPS can't tell which, it says so without guessing.
func TestAFileCheckIsRefusedWhileAScanOrCheckRuns(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start func(t *testing.T, s store.ScanSink)
		want  string
	}{
		{"network scan", func(t *testing.T, s store.ScanSink) { startedInTables(t, s) }, fileSitesBusyScan},
		{"file check", func(t *testing.T, s store.ScanSink) {
			if _, err := s.Start(context.Background(), scanfacts.NewScan{Source: scanfacts.SourceFile,
				File: &scanfacts.FileFacts{Found: 1}, At: 1}); err != nil {
				t.Fatal(err)
			}
		}, fileSitesBusyFileCheck},
		{"can't tell", func(t *testing.T, s store.ScanSink) {
			startedInTables(t, s)
			if _, err := s.DB.Exec(`PRAGMA foreign_keys = OFF; ALTER TABLE scan_results RENAME TO gone`); err != nil {
				t.Fatal(err)
			}
		}, fileSitesBusyUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, c, tables := fileCheckRouterNoOld(t)
			tc.start(t, tables)
			if !r.discoveryOrch.Reserve() {
				t.Fatal("slot busy")
			}
			defer r.discoveryOrch.Release()
			code, out := uploadCheck(c, "http://127.0.0.1:9/grafana")
			if code != http.StatusConflict || out["error"] != tc.want {
				t.Fatalf("%d %v, want 409 %q", code, out, tc.want)
			}
			if tc.name == "can't tell" {
				return
			}
			if s, err := store.ReadScan(context.Background(), tables.DB); err != nil || s.State != discovery.StateRunning || s.File != nil && s.File.Found != 1 {
				t.Errorf("the running one was touched: %+v, %v", s, err)
			}
		})
	}
}

// startFailsSink fails every start: before its clear (nothing changed) or after it.
type startFailsSink struct {
	store.ScanSink
	err error
}

func (s startFailsSink) Start(context.Context, scanfacts.NewScan) (scanfacts.Run, error) {
	return scanfacts.Run{}, s.err
}

// A start that fails is the route's refusal, in the engine's words (StartError.Words): the clear failed, so the
// last scan is still there; or it failed after the clear. Nothing runs and the slot is free again.
func TestAFileCheckThatCantStartIsRefusedInItsWords(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("the clear failed: %w", scanfacts.ErrNothingChanged), discovery.StartFileNothingChangedText},
		{errors.New("the scan row couldn't be written"), discovery.StartFileFailedText},
	} {
		r, c, _ := latestScanRouter(t, func(s store.ScanSink) scanfacts.Sink { return startFailsSink{s, tc.err} })
		code, out := uploadCheck(c, "http://127.0.0.1:9/")
		if code != http.StatusInternalServerError || out["error"] != tc.want {
			t.Fatalf("%v: %d %v, want 500 %q", tc.err, code, out, tc.want)
		}
		// A file check's own words: about checking the file, never "this scan" (b6's carried note); "your last scan
		// or check" is the one before it.
		if w := strings.ReplaceAll(tc.want, "last scan or check", ""); strings.Contains(w, "scan") ||
			!strings.Contains(w, "checking the addresses in your file") || !strings.Contains(w, "Give HOPS the file again") {
			t.Fatalf("a file check's start-failure words: %q", tc.want)
		}
		if !r.discoveryOrch.Reserve() {
			t.Fatalf("%v: the slot was kept", tc.err)
		}
		r.discoveryOrch.Release()
	}
}

// The upload limits the old route has: at most 5 MiB (said, also for a body of no declared length), one upload read
// at a time, a file built to use up memory refused in plain words; nothing starts for a refused file.
func TestAFileCheckKeepsTheUploadLimits(t *testing.T) {
	r, c, tables := fileCheckRouterNoOld(t)
	big := bytes.Repeat([]byte("127.0.0.1 "), int(FileSitesMaxBytes)/10+1)[:FileSitesMaxBytes+1]
	if w := c.rawReq(http.MethodPost, "/api/discovery/scan/file", big, "text/plain"); w.Code != http.StatusRequestEntityTooLarge ||
		!strings.Contains(w.Body.String(), "bigger than 5 MB") {
		t.Errorf("too big: %d %s", w.Code, w.Body.String())
	}
	req := authedRequest(http.MethodPost, "/api/discovery/scan/file", io.MultiReader(bytes.NewReader(big)), c.token, c.csrf)
	req.ContentLength = -1
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("unsized: %d %s", w.Code, w.Body.String())
	}
	if code, out := uploadCheck(c, "<nmaprun>"+strings.Repeat("<a>", 100_000)+" http://192.0.2.5/"); code != http.StatusBadRequest ||
		!strings.Contains(fmt.Sprint(out), "nested more than 64 deep") {
		t.Errorf("deep nmap: %d %v", code, out)
	}
	r.fileUploadSlot <- struct{}{}
	if code, out := uploadCheck(c, "http://127.0.0.1:9/"); code != http.StatusConflict || out["error"] != fileSitesUploadBusy {
		t.Errorf("another upload being read: %d %v", code, out)
	}
	<-r.fileUploadSlot
	if s, err := store.ReadScan(context.Background(), tables.DB); err != nil || s != nil {
		t.Errorf("a check started for a refused file: %+v, %v", s, err)
	}
	// Exactly 5 MiB is read.
	ok := bytes.Repeat([]byte(" "), int(FileSitesMaxBytes))
	copy(ok, "http://127.0.0.1:9/")
	if w := c.rawReq(http.MethodPost, "/api/discovery/scan/file", ok, "text/plain"); w.Code != http.StatusCreated {
		t.Errorf("5 MiB: %d %s", w.Code, w.Body.String())
	}
	waitCheckEnded(t, r, &tables)
}

// Port of TestUploadChecksOnlyThisFile: a check covers the file just given and nothing else; a public site is kept by
// its host name only, never its full link.
func TestAFileCheckOnTheScanRouteChecksOnlyThisFile(t *testing.T) {
	r, c, tables, old := fileCheckRouter(t)
	code, out := uploadCheck(c, "http://127.0.0.1:9/ and 127.0.0.1:7 and http://192.0.2.10/private-bookmark")
	if code != http.StatusCreated || out["upload"].(map[string]any)["found"] != float64(3) {
		t.Fatalf("first: %d %v", code, out)
	}
	waitCheckEnded(t, r, &tables)
	first := latestRead(t, c)
	g, _ := first["fileGroupCounts"].(map[string]any)
	if first["file"].(map[string]any)["found"] != float64(3) || g[discovery.FileGroupPublic] != float64(1) || g[discovery.FileGroupNoAnswer] != float64(2) {
		t.Errorf("first check: file %v, groups %v", first["file"], g)
	}
	for _, e := range first["fileEntries"].([]any) {
		e := e.(map[string]any)
		if e["group"] == discovery.FileGroupPublic && e["address"] != "192.0.2.10" {
			t.Errorf("public site kept as %v (host name only)", e)
		}
	}
	for _, d := range []*sql.DB{old, tables.DB} {
		if n := countRows(t, d, `SELECT COUNT(*) FROM scan_file_entries WHERE address LIKE '%private-bookmark%' OR reason LIKE '%private-bookmark%'`); n != 0 {
			t.Errorf("a public site's full link was kept")
		}
	}
	code, out = uploadCheck(c, "http://127.0.0.1:5/")
	if code != http.StatusCreated || out["upload"].(map[string]any)["found"] != float64(1) {
		t.Fatalf("second: %d %v", code, out)
	}
	waitCheckEnded(t, r, &tables)
	// Only the second file's one address: nothing from the first file.
	second := latestRead(t, c)
	g, _ = second["fileGroupCounts"].(map[string]any)
	if second["file"].(map[string]any)["found"] != float64(1) || g[discovery.FileGroupNoAnswer] != float64(1) || len(second["fileEntries"].([]any)) != 1 {
		t.Errorf("second check: file %v, groups %v, entries %v", second["file"], g, second["fileEntries"])
	}
}

// Port of TestUploadStripsSecrets: no user name, password, query, fragment or session part of an address is kept.
func TestAFileCheckOnTheScanRouteStripsSecrets(t *testing.T) {
	r, c, tables := fileCheckRouterNoOld(t)
	if code, out := uploadCheck(c, "http://admin:hunter2@127.0.0.1:9/app?token=abc123#frag https://user:pw@127.0.0.1:8/x;jsessionid=SECRET"); code != http.StatusCreated {
		t.Fatalf("%d %v", code, out)
	}
	waitCheckEnded(t, r, &tables)
	rows, err := tables.DB.Query(`SELECT address || '|' || coalesce(reason, '') || '|' || coalesce(target, '') || '|' ||
  coalesce(name, '') || '|' || coalesce(link, '') || '|' || coalesce(no_site_name, '') FROM scan_file_entries`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		n++
		for _, bad := range []string{"token", "abc123", "admin", "hunter2", "user:", "pw@", "SECRET", "frag", "?"} {
			if strings.Contains(s, bad) {
				t.Errorf("stored %q holds %q", s, bad)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("%d listed, want 2", n)
	}
	// Nor is any of it sent back on the read.
	body, _ := json.Marshal(latestRead(t, c))
	for _, bad := range []string{"abc123", "hunter2", "SECRET", "jsessionid"} {
		if strings.Contains(string(body), bad) {
			t.Errorf("the read sends %q", bad)
		}
	}
}

// Port of TestFileCheckNotesOnResults, with the old route's checks put back (a8 FOR 3.7b (3)): the groups are on
// every read of the latest scan (no delta: a second read has them all again); the next check clears the last one
// before it starts; entries that can't be read are the page's can't-load answer, never shown as none.
func TestAFileChecksGroupsAreOnEveryReadAndUnreadableEntriesAreSaid(t *testing.T) {
	r, c, tables := fileCheckRouterNoOld(t)
	// 127.0.0.1 is this computer (home); the two documentation addresses aren't on a home network. Nothing
	// listens on port 1.
	if code, out := uploadCheck(c, "http://127.0.0.1:1/\nhttp://192.0.2.7/\n198.51.100.9\n"); code != http.StatusCreated {
		t.Fatalf("upload = %d %v", code, out)
	}
	waitCheckEnded(t, r, &tables)
	for read := 1; read <= 2; read++ {
		got := latestRead(t, c)
		g, _ := got["fileGroupCounts"].(map[string]any)
		entries, _ := got["fileEntries"].([]any)
		if got["file"].(map[string]any)["found"] != float64(3) || g[discovery.FileGroupPublic] != float64(2) ||
			g[discovery.FileGroupNoAnswer] != float64(1) || len(entries) != 3 {
			t.Fatalf("read %d: file %v, groups %v, entries %v; want 3 found: 2 public, 1 didn't answer", read, got["file"], g, entries)
		}
		// Each says why, but a public site: listed by host name only, its group says it.
		for _, e := range entries {
			e := e.(map[string]any)
			if (e["words"] == nil || e["words"] == "") != (e["group"] == discovery.FileGroupPublic) {
				t.Errorf("read %d: an entry's words: %v", read, e)
			}
		}
		if w, _ := got["file"].(map[string]any)["countsWords"].(string); !strings.Contains(w, "2 are public sites") {
			t.Errorf("read %d: counts line %q", read, w)
		}
	}

	// The next check clears it before it starts: only its own address is there.
	if code, out := uploadCheck(c, "http://127.0.0.1:1/"); code != http.StatusCreated {
		t.Fatalf("second upload = %d %v", code, out)
	}
	waitCheckEnded(t, r, &tables)
	if got := latestRead(t, c); len(got["fileEntries"].([]any)) != 1 || got["file"].(map[string]any)["found"] != float64(1) {
		t.Fatalf("after the next check: %v", got)
	}

	// Unreadable: said, never as none.
	if _, err := tables.DB.Exec(`DROP TABLE scan_file_entries`); err != nil {
		t.Fatal(err)
	}
	code, resp := c.do(http.MethodGet, "/api/discovery/scan", nil)
	if _, sent := resp["scan"]; code != http.StatusInternalServerError || sent {
		t.Fatalf("unreadable entries: %d %v, want the can't-load answer", code, resp)
	}
	if msg, _ := resp["error"].(string); !strings.HasPrefix(msg, "Couldn't load the latest scan") || strings.Contains(msg, "scan_file_entries") {
		t.Errorf("unreadable entries: %q", msg)
	}
}
