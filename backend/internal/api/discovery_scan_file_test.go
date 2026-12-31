package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
	"github.com/weaversgrainthorpe/HOPS/internal/scanfacts"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// POST /api/discovery/scan/file (phase 3.7b step b6): a check of the addresses in one file, started by its run, on
// the latest-scan tables. Tests use IP addresses only (127.0.0.1 and documentation ranges), so the check never asks
// a real DNS server; nothing listens on the loopback ports used, and no test scan sends anything onto the LAN
// (lan_off_test.go).

// fileCheckRouter is latestScanRouter's test HOPS with its discovery engine as made, and the harness's own
// database (hops.db as start-up hands it to the router), where no old scan may be written.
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
	// No old scan table, so no old scan row: the check is the run's only, kept where the tables keep scans.
	if n := countRows(t, old, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'scans'`); n != 0 {
		t.Errorf("the old scans table was made in hops.db (%d)", n)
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
		// N9 (review 3.7b): the slot held with nothing running in the tables (a category delete, a start in between).
		{"nothing running", func(t *testing.T, s store.ScanSink) {},
			"HOPS is busy with Discovery for a moment. Click Check file again."},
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
			if tc.name == "can't tell" || tc.name == "nothing running" {
				return
			}
			if s, err := store.ReadScan(context.Background(), tables.DB); err != nil || s.State != discovery.StateRunning || s.File != nil && s.File.Found != 1 {
				t.Errorf("the running one was touched: %+v, %v", s, err)
			}
		})
	}
}

// When HOPS can't read its own computer's network addresses, Check file is refused in words that say so (3.7c
// review M1): nothing is checked, the latest scan is left as it was, and the slot is free again.
func TestAFileCheckIsRefusedWhenHOPSCantReadItsOwnNetworks(t *testing.T) {
	r, c, tables := fileCheckRouterNoOld(t)
	run := startedInTables(t, tables)
	if _, err := tables.Finish(context.Background(), run, scanfacts.ScanEnd{State: discovery.StateComplete, At: 2}); err != nil {
		t.Fatal(err)
	}
	old := ownNetworksOf
	ownNetworksOf = func() ([]net.Addr, error) { return nil, errors.New("netlink refused") }
	t.Cleanup(func() { ownNetworksOf = old })
	code, out := uploadCheck(c, "http://192.0.2.10:8080/")
	if code != http.StatusInternalServerError || out["error"] != discovery.OwnNetworksText {
		t.Fatalf("%d %v", code, out)
	}
	if latestRead(t, c)["source"] != "network" {
		t.Error("the latest scan was touched")
	}
	if !r.discoveryOrch.Reserve() {
		t.Fatal("the scan slot wasn't freed")
	}
	r.discoveryOrch.Release()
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
		{errors.New("the scan row couldn't be written"), discovery.StartFileFailedAnswerText},
	} {
		r, c, _ := latestScanRouter(t, func(s store.ScanSink) scanfacts.Sink { return startFailsSink{s, tc.err} })
		code, out := uploadCheck(c, "http://127.0.0.1:9/")
		if code != http.StatusInternalServerError || out["error"] != tc.want {
			t.Fatalf("%v: %d %v, want 500 %q", tc.err, code, out, tc.want)
		}
		// A file check's own words: about checking the file, never "this scan" (b6's carried note); "your latest
		// scan or check" is the one before it. Read on Sites from a file, with the file still chosen: Try again (c9).
		if w := strings.ReplaceAll(tc.want, "latest scan or check", ""); strings.Contains(w, "scan") ||
			!strings.Contains(w, "checking the addresses in your file") || !strings.Contains(w, "Try again; ") {
			t.Fatalf("a file check's start-failure words: %q", tc.want)
		}
		if !r.discoveryOrch.Reserve() {
			t.Fatalf("%v: the slot was kept", tc.err)
		}
		r.discoveryOrch.Release()
	}
}

// The upload limits: at most the Largest import file setting (owner 2026-12-12, phase 3.7c c2b; was a fixed 5 MiB),
// said with the setting's value and where to change it, also for a body of no declared length; one upload read at a
// time; a file built to use up memory refused in plain words; nothing starts for a refused file.
func TestAFileCheckKeepsTheUploadLimits(t *testing.T) {
	r, c, tables := fileCheckRouterNoOld(t)
	if _, err := r.settings.Set(context.Background(), settings.KeyUploadMaxBytesImport, strconv.Itoa(settings.MB)); err != nil {
		t.Fatal(err)
	}
	limit := int64(settings.MB)
	big := bytes.Repeat([]byte("127.0.0.1 "), int(limit)/10+1)[:limit+1]
	const tooBig = "This file is just over 1 MB, but the largest file HOPS reads is 1 MB. Choose a smaller file, paste only the " +
		"part with the addresses, or raise Largest import file on Settings › Global settings › Uploads."
	if code, out := uploadCheck(c, string(big)); code != http.StatusRequestEntityTooLarge || out["error"] != tooBig {
		t.Errorf("too big: %d %v", code, out)
	}
	req := authedRequest(http.MethodPost, "/api/discovery/scan/file", io.MultiReader(bytes.NewReader(big)), c.token, c.csrf)
	req.ContentLength = -1
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	const unsized = "This file is larger than 1 MB, but the largest file HOPS reads is 1 MB. Choose a smaller file, paste only " +
		"the part with the addresses, or raise Largest import file on Settings › Global settings › Uploads."
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), unsized) {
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
	// Exactly the limit is read.
	ok := bytes.Repeat([]byte(" "), int(limit))
	copy(ok, "http://127.0.0.1:9/")
	if w := c.rawReq(http.MethodPost, "/api/discovery/scan/file", ok, "text/plain"); w.Code != http.StatusCreated {
		t.Errorf("at the limit: %d %s", w.Code, w.Body.String())
	}
	waitCheckEnded(t, r, &tables)
}

// At the setting's default (50 MB) a file bigger than the old fixed 5 MiB is read, and a bookmark's picture
// (ICON="data:…") is never read as an address.
func TestAFileCheckReadsUpToTheImportSetting(t *testing.T) {
	r, c, tables := fileCheckRouterNoOld(t)
	icon := `ICON="data:image/png;base64,` + strings.Repeat("iVBORw0KGgoAAAANSUhEUgAAAB", 4000) + `"`
	var b strings.Builder
	lines := 0
	for lines == 0 || b.Len() < 6<<20 {
		b.WriteString(`<DT><A HREF="http://127.0.0.1:9/" ` + icon + `>Site</A>` + "\n")
		lines++
	}
	code, out := uploadCheck(c, b.String())
	if code != http.StatusCreated {
		t.Fatalf("6 MB at the default limit: %d %v", code, out)
	}
	// Each bookmark's address is counted (the same one each time: owner 2026-12-13, a copy is counted and checked
	// once), and nothing of its picture.
	if found := out["upload"].(map[string]any)["found"]; found != float64(lines) {
		t.Errorf("found %v addresses, want %d, one for each bookmark (the pictures are not read)", found, lines)
	}
	waitCheckEnded(t, r, &tables)
}

// Port of TestUploadChecksOnlyThisFile: a check covers the file just given and nothing else. (Every address is
// checked since phase 3.7c; these tests open nothing outside this computer, so the documentation address is one
// HOPS never opens here, lan_off_test.go.)
func TestAFileCheckOnTheScanRouteChecksOnlyThisFile(t *testing.T) {
	r, c, tables, _ := fileCheckRouter(t)
	code, out := uploadCheck(c, "http://127.0.0.1:9/ and 127.0.0.1:7 and http://192.0.2.10/private-bookmark")
	if code != http.StatusCreated || out["upload"].(map[string]any)["found"] != float64(3) {
		t.Fatalf("first: %d %v", code, out)
	}
	waitCheckEnded(t, r, &tables)
	first := latestRead(t, c)
	g, _ := first["fileGroupCounts"].(map[string]any)
	if first["file"].(map[string]any)["found"] != float64(3) || g[discovery.FileGroupNoAnswer] != float64(3) {
		t.Errorf("first check: file %v, groups %v", first["file"], g)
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
	// 127.0.0.1 is this computer (home), and nothing listens on its port 1; the two documentation addresses
	// are internet ones, never opened in these tests (lan_off_test.go).
	if code, out := uploadCheck(c, "http://127.0.0.1:1/\nhttp://192.0.2.7/\n198.51.100.9\n"); code != http.StatusCreated {
		t.Fatalf("upload = %d %v", code, out)
	}
	waitCheckEnded(t, r, &tables)
	for read := 1; read <= 2; read++ {
		got := latestRead(t, c)
		g, _ := got["fileGroupCounts"].(map[string]any)
		entries, _ := got["fileEntries"].([]any)
		if got["file"].(map[string]any)["found"] != float64(3) || g[discovery.FileGroupNoAnswer] != float64(3) || len(entries) != 3 {
			t.Fatalf("read %d: file %v, groups %v, entries %v; want 3 found, 3 didn't answer", read, got["file"], g, entries)
		}
		// Each says why.
		for _, e := range entries {
			e := e.(map[string]any)
			if e["words"] == nil || e["words"] == "" {
				t.Errorf("read %d: an entry's words: %v", read, e)
			}
		}
		if w, _ := got["file"].(map[string]any)["countsWords"].(string); !strings.Contains(w, "3 didn't answer") {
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

// noScanStarted requires the tables to hold no scan: nothing was started for the file.
func noScanStarted(t *testing.T, tables store.ScanSink) {
	t.Helper()
	if s, err := store.ReadScan(context.Background(), tables.DB); err != nil || s != nil {
		t.Errorf("a check was started: %+v, %v", s, err)
	}
}

// Port of TestUploadNoAddresses (phase 3.7b b18): a file with no address in it (empty, words, a picture) starts
// nothing and says so.
func TestAFileWithNoAddressesSaysSo(t *testing.T) {
	_, c, tables := fileCheckRouterNoOld(t)
	for _, text := range []string{"", "just some words, no addresses here", "\x89PNG\r\n\x1a\n\x00\x00binary"} {
		code, out := uploadCheck(c, text)
		upload, _ := out["upload"].(map[string]any)
		if _, sent := out["scan"]; code != http.StatusOK || sent || upload["found"] != float64(0) || !hasMessage(out, fileSitesNoneFoundText) {
			t.Errorf("%q: %d %v", text, code, out)
		}
	}
	noScanStarted(t, tables)
}

// Port of TestUploadCaddyJSONUnreadableSaid (Task 159): a file meant as Caddy's JSON config that isn't valid JSON is
// said: in the answer's words when no check starts, and kept with the check (for its page) when one does.
func TestAFileCheckSaysCaddysJSONCouldntBeRead(t *testing.T) {
	r, c, tables := fileCheckRouterNoOld(t)
	code, out := uploadCheck(c, `{"apps": {"http": {"servers": {"srv0": {"routes": [`)
	if code != http.StatusOK || out["upload"].(map[string]any)["caddyUnreadable"] != true ||
		!hasMessage(out, fileSitesNoneFoundText) || !hasMessage(out, discovery.FileCaddyUnreadableText) {
		t.Fatalf("nothing found: %d %v", code, out)
	}
	code, out = uploadCheck(c, `{"apps": {"http": {"servers": {"srv0": {"listen": ["127.0.0.1:9"`)
	if code != http.StatusCreated || out["upload"].(map[string]any)["caddyUnreadable"] != true || hasMessage(out, discovery.FileCaddyUnreadableText) {
		t.Fatalf("check started: %d %v", code, out)
	}
	waitCheckEnded(t, r, &tables)
	if file, _ := latestRead(t, c)["file"].(map[string]any); file["caddyUnreadable"] != true {
		t.Errorf("not kept with the check: %v", file)
	}
}

// Port of TestUploadJSONWordsAndCounts (Task 159 follow-up): broken JSON that isn't Caddy's is said as JSON, in the
// words the check's page uses; JSON built to use up memory is refused in plain words and starts nothing; what a
// proxy file held that HOPS can't check or match is kept with the check.
func TestAFileCheckSaysBrokenJSONAndKeepsTheProxyCounts(t *testing.T) {
	r, c, tables := fileCheckRouterNoOld(t)
	code, out := uploadCheck(c, `{"apps": ["a"], "servers": [{"url": "http://127.0.0.1:9/"}`)
	if upload := out["upload"].(map[string]any); code != http.StatusCreated || upload["jsonUnreadable"] != true || upload["caddyUnreadable"] != false {
		t.Fatalf("broken JSON: %d %v", code, out)
	}
	waitCheckEnded(t, r, &tables)
	if file, _ := latestRead(t, c)["file"].(map[string]any); file["jsonUnreadable"] != true || file["caddyUnreadable"] != false {
		t.Errorf("broken JSON not kept: %v", file)
	}
	code, out = uploadCheck(c, `{"url": "nothing here"`)
	if code != http.StatusOK || !hasMessage(out, discovery.FileJSONUnreadableText) {
		t.Errorf("broken JSON, nothing found: %d %v", code, out)
	}

	before := latestRead(t, c)["startedAt"]
	code, out = uploadCheck(c, `{"apps":{"http":{"servers":{"s":{"routes":[`+strings.Repeat(`{},`, 300_000)+`{}]}}}}}`)
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), "far more pieces than a real Caddy or Nginx Proxy Manager file") {
		t.Errorf("hostile JSON: %d %v", code, out)
	}
	if latestRead(t, c)["startedAt"] != before {
		t.Errorf("a refused file started a check")
	}

	// Two site names forwarded only to a container name, localhost or (Task 164) 127.0.0.1, the proxy's own
	// computer: checked by their names only, and counted. The names are looked up here, as names no site has.
	oldQuery := certFileQuery
	t.Cleanup(func() { certFileQuery = oldQuery })
	certFileQuery = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	code, out = uploadCheck(c, "sonarr.example.com {\n\treverse_proxy radarr:7878 localhost:7879\n}\n"+
		"films.example.com {\n\treverse_proxy 127.0.0.1:7\n}\n")
	if code != http.StatusCreated {
		t.Fatalf("Caddyfile: %d %v", code, out)
	}
	waitCheckEnded(t, r, &tables)
	if file, _ := latestRead(t, c)["file"].(map[string]any); file["proxyNoAddress"] != float64(2) {
		t.Errorf("names checked by their names only not kept: %v", file)
	}
}

// Port of TestUploadNoAddressesStillSaysProxyCounts (Task 164): a file that starts no check still says what its proxy
// settings held that HOPS couldn't use. A Caddy JSON config whose only route forwards to container names, with no
// site name, finds no address: "No addresses found", and that none of its routes names a site, with the counts.
func TestAFileWithNoAddressesStillSaysTheProxyCounts(t *testing.T) {
	_, c, tables := fileCheckRouterNoOld(t)
	code, out := uploadCheck(c, `{"apps":{"http":{"servers":{"s":{"routes":[
 {"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"sonarr:8989"},{"dial":"radarr:7878"}]}]}]}}}}}`)
	if _, sent := out["scan"]; code != http.StatusOK || sent || !hasMessage(out, fileSitesNoneFoundText) {
		t.Fatalf("container names only: %d %v", code, out)
	}
	upload := out["upload"].(map[string]any)
	if upload["caddyNoSites"] != true || !hasMessage(out, discovery.FileCaddyNoSitesText) || upload["proxyNotPaired"] != float64(0) ||
		upload["proxyNoAddress"] != float64(0) || upload["proxyTooDeep"] != float64(0) {
		t.Errorf("counts not in the answer: %v %v", upload, out["messages"])
	}
	// (A named site's "not matched" count, proxyNoAddress, is read by the discovery tests: a name here would be
	// looked up in DNS.)
	noScanStarted(t, tables)
}

// Port of TestUploadNPMAndCaddyNoSitesSaid (Task 161 M1, M2): a file that starts no check says when an Nginx Proxy
// Manager export couldn't be read, and when Caddy's JSON config held no site; a pattern site name is counted.
func TestAFileSaysAnUnreadableNPMExportAndACaddyConfigWithNoSite(t *testing.T) {
	_, c, _ := fileCheckRouterNoOld(t)
	code, out := uploadCheck(c, `[{"domain_names":["*.example.com"],"forward_host":"sonarr"`)
	if code != http.StatusOK || !hasMessage(out, discovery.FileNPMUnreadableText) || hasMessage(out, discovery.FileJSONUnreadableText) ||
		out["upload"].(map[string]any)["npmUnreadable"] != true {
		t.Errorf("NPM cut short: %d %v", code, out)
	}
	code, out = uploadCheck(c, `{"apps":{"http":{"servers":{"s":{"routes":[{"match":[{"remote_ip":{"ranges":["192.0.2.0/24"]}}],"handle":[{"handler":"static_response"}]}]}}}}}`)
	if code != http.StatusOK || !hasMessage(out, discovery.FileCaddyNoSitesText) || out["upload"].(map[string]any)["caddyNoSites"] != true {
		t.Errorf("Caddy JSON with no site: %d %v", code, out)
	}
	code, out = uploadCheck(c, "server { server_name sonarr.*; location / { proxy_pass http://127.0.0.1:8989; } }\n")
	if upload := out["upload"].(map[string]any); code != http.StatusOK || upload["proxyPatterns"] != float64(1) || upload["proxySites"] != float64(1) {
		t.Errorf("pattern name: %d %v", code, out)
	}
}

// Port of TestFileTextNeverStored: the file's text is never kept: no table of either database holds any of it beyond
// the addresses, and no log line (at debug, while the upload and its check run) does.
func TestAFileChecksTextIsNeverStored(t *testing.T) {
	old := slog.Default()
	lv := &slog.LevelVar{}
	lv.Set(slog.LevelDebug)
	slog.SetDefault(slog.New(logbuf.NewHandler(slog.NewTextHandler(io.Discard, nil), logbuf.Shared(), lv)))
	t.Cleanup(func() { slog.SetDefault(old) })

	r, c, tables, oldDB := fileCheckRouter(t)
	marker := "PrivateNoteZebra42"
	text := "# " + marker + " my homelab notes\nhttp://127.0.0.1:9/app?apikey=" + marker + "Key\nnas at 192.0.2.77 " + marker + "\n"
	if code, out := uploadCheck(c, text); code != http.StatusCreated {
		t.Fatalf("%d %v", code, out)
	}
	waitCheckEnded(t, r, &tables)
	for _, db := range []*sql.DB{oldDB, tables.DB} {
		names, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
		if err != nil {
			t.Fatal(err)
		}
		var tbs []string
		for names.Next() {
			var n string
			if err := names.Scan(&n); err != nil {
				t.Fatal(err)
			}
			tbs = append(tbs, n)
		}
		names.Close()
		if len(tbs) == 0 {
			t.Fatal("no tables read")
		}
		for _, tb := range tbs {
			rows, err := db.Query(`SELECT * FROM "` + tb + `"`)
			if err != nil {
				t.Fatal(err)
			}
			cols, _ := rows.Columns()
			for rows.Next() {
				vals := make([]any, len(cols))
				ptrs := make([]any, len(cols))
				for i := range vals {
					ptrs[i] = &vals[i]
				}
				if err := rows.Scan(ptrs...); err != nil {
					t.Fatal(err)
				}
				for _, v := range vals {
					s := ""
					switch x := v.(type) {
					case string:
						s = x
					case []byte:
						s = string(x)
					}
					if strings.Contains(s, marker) || strings.Contains(s, "homelab notes") {
						t.Errorf("table %s holds the file's text: %.80q", tb, s)
					}
				}
			}
			rows.Close()
		}
	}
	for _, rec := range logbuf.Shared().Snapshot().Records {
		line := rec.Message
		for _, a := range rec.Attrs {
			line += " " + a.Key + "=" + a.Value
		}
		if strings.Contains(line, marker) || strings.Contains(line, "homelab notes") {
			t.Errorf("log line holds the file's text: %q", line)
		}
	}
}
