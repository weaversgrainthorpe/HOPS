package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/logbuf"
)

// Tests use IP addresses only (127.0.0.1 and documentation ranges), so the
// background check never asks a real DNS server; nothing listens on the
// loopback ports used, so nothing outside the machine is contacted.

type fileSitesClient struct {
	t       *testing.T
	router  http.Handler
	session string
	csrf    string
}

func newFileSitesClient(t *testing.T) (*fileSitesClient, *Router, *sql.DB) {
	t.Helper()
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	t.Cleanup(r.discoveryOrch.Stop)
	s, c := loginTestUserWithCSRF(t, h)
	return &fileSitesClient{t: t, router: h, session: s, csrf: c}, r, db
}

func (c *fileSitesClient) do(method, path string, body io.Reader) *httptest.ResponseRecorder {
	c.t.Helper()
	req := authedRequest(method, path, body, c.session, c.csrf)
	if body != nil {
		req.Header.Set("Content-Type", "text/plain")
	}
	w := httptest.NewRecorder()
	c.router.ServeHTTP(w, req)
	return w
}

func (c *fileSitesClient) upload(text string) (int, map[string]interface{}) {
	c.t.Helper()
	w := c.do(http.MethodPost, "/api/discovery/file-sites", strings.NewReader(text))
	var out map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// waitIdle waits for every scan to end (the check runs in the background).
func waitIdle(t *testing.T, r *Router) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		running, err := r.discoveryStore.FileCheckRunning()
		if err != nil {
			t.Fatal(err)
		}
		if !running {
			// The slot is freed just after the state is written.
			for !r.discoveryOrch.Reserve() {
				if time.Now().After(deadline) {
					t.Fatal("scan slot still busy")
				}
				time.Sleep(5 * time.Millisecond)
			}
			r.discoveryOrch.Release()
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("file check still running after 30 s")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func hasMessage(out map[string]interface{}, want string) bool {
	msgs, _ := out["messages"].([]interface{})
	for _, m := range msgs {
		if m == want {
			return true
		}
	}
	return false
}

func countRows(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestUploadNoAddresses(t *testing.T) {
	c, _, db := newFileSitesClient(t)
	for _, text := range []string{"", "just some words, no addresses here", "\x89PNG\r\n\x1a\n\x00\x00binary"} {
		code, out := c.upload(text)
		if code != http.StatusOK || out["found"] != float64(0) || out["scanId"] != nil || !hasMessage(out, fileSitesNoneFoundText) {
			t.Errorf("%q: %d %v", text, code, out)
		}
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM scans`); n != 0 {
		t.Errorf("%d scans started", n)
	}
}

func TestUploadTwiceNoDuplicates(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	text := "http://127.0.0.1:9/ and 127.0.0.1:7 and http://192.0.2.10/"
	code, out := c.upload(text)
	// 192.0.2.10 isn't a home address: left out at upload, never stored.
	if code != http.StatusOK || out["found"] != float64(3) || out["newCount"] != float64(2) || out["public"] != float64(1) ||
		out["scanId"] == nil || !hasMessage(out, fileSitesPublicText(1)) {
		t.Fatalf("first: %d %v", code, out)
	}
	waitIdle(t, r)
	code, out = c.upload(text + " http://127.0.0.1:5/")
	if code != http.StatusOK || out["found"] != float64(4) || out["newCount"] != float64(1) {
		t.Fatalf("second: %d %v", code, out)
	}
	waitIdle(t, r)
	if n := countRows(t, db, `SELECT COUNT(*) FROM file_sites`); n != 3 {
		t.Errorf("%d remembered, want 3 (the public address is not kept)", n)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM file_sites WHERE host = '192.0.2.10'`); n != 0 {
		t.Errorf("the public address was stored")
	}
	// One row per address and scan: the second check has no duplicates.
	last, _ := r.discoveryStore.LastFileScanID()
	if n := countRows(t, db, `SELECT COUNT(*) FROM (SELECT suggested_url FROM scan_results WHERE scan_id = ? GROUP BY suggested_url HAVING COUNT(*) > 1)`, last); n != 0 {
		t.Errorf("%d duplicated rows", n)
	}

	// The list says how many are remembered and when.
	w := c.do(http.MethodGet, "/api/discovery/file-sites", nil)
	var list struct {
		Count      int     `json:"count"`
		UploadedAt *string `json:"uploadedAt"`
		LastScanID *string `json:"lastScanId"`
		Addresses  []struct {
			URL       string `json:"url"`
			State     string `json:"state"`
			LastState string `json:"lastState"`
		} `json:"addresses"`
		Ignored map[string]int `json:"ignored"`
		Upload  struct {
			LastCheck *discovery.FileCheckSummary `json:"lastCheck"`
		} `json:"upload"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != http.StatusOK {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	if list.Count != 3 || list.UploadedAt == nil || list.LastScanID == nil || *list.LastScanID != last {
		t.Errorf("list = %+v", list)
	}
	if len(list.Addresses) != 3 || list.Ignored[discovery.FileStatePublic] != 0 {
		t.Errorf("kept %d, ignored %v; want 3 kept (127.0.0.1), and 192.0.2.10 never stored to judge", len(list.Addresses), list.Ignored)
	}
	for _, a := range list.Addresses {
		if a.State != discovery.FileStateKept || a.LastState != discovery.FileCheckNoAnswer {
			t.Errorf("address %+v", a)
		}
	}
	if lc := list.Upload.LastCheck; lc == nil || lc.Kept != 3 || lc.NoAnswer != 3 || lc.Public != 0 {
		t.Errorf("last check = %+v", lc)
	}
}

func TestUploadWhileScanRunning(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	if !r.discoveryOrch.Reserve() {
		t.Fatal("slot busy")
	}
	code, out := c.upload("http://127.0.0.1:9/grafana")
	r.discoveryOrch.Release()
	if code != http.StatusOK || out["scanBusy"] != true || out["scanId"] != nil || !hasMessage(out, fmt.Sprintf(fileSitesSavedBusyText, fileSitesBusyScan, "Check now")) {
		t.Fatalf("%d %v", code, out)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM file_sites WHERE state = 'pending'`); n != 1 {
		t.Errorf("list not saved: %d pending", n)
	}
	// The check can be started later.
	w := c.do(http.MethodPost, "/api/discovery/file-sites/check", nil)
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), "scanId") {
		t.Fatalf("check: %d %s", w.Code, w.Body.String())
	}
	waitIdle(t, r)
	// Check again while a scan runs: 409 in plain words.
	r.discoveryOrch.Reserve()
	w = c.do(http.MethodPost, "/api/discovery/file-sites/check", nil)
	r.discoveryOrch.Release()
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), fileSitesBusyText) {
		t.Errorf("busy check: %d %s", w.Code, w.Body.String())
	}
}

// I3: an upload while the last file's check still runs says so, not "a
// network scan is running".
func TestUploadWhileFileCheckRunning(t *testing.T) {
	c, r, _ := newFileSitesClient(t)
	if !r.discoveryOrch.Reserve() {
		t.Fatal("slot busy")
	}
	defer r.discoveryOrch.Release()
	if _, err := r.discoveryStore.CreateScan("fc1", discovery.FileScanCIDR, discovery.IntensityFile, "From your file", 0); err != nil {
		t.Fatal(err)
	}
	code, out := c.upload("http://127.0.0.1:9/")
	if code != http.StatusOK || out["scanBusy"] != true || !hasMessage(out, fmt.Sprintf(fileSitesSavedBusyText, fileSitesBusyFileCheck, "Check now")) {
		t.Fatalf("%d %v", code, out)
	}
}

// I3, when HOPS can't tell what is running: it says so, without guessing.
func TestUploadBusyReasonUnknown(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	if !r.discoveryOrch.Reserve() {
		t.Fatal("slot busy")
	}
	defer r.discoveryOrch.Release()
	if _, err := db.Exec(`DROP TABLE scans`); err != nil {
		t.Fatal(err)
	}
	code, out := c.upload("http://127.0.0.1:9/")
	if code != http.StatusOK || !hasMessage(out, fmt.Sprintf(fileSitesSavedBusyText, fileSitesBusyUnknown, "Check now")) {
		t.Fatalf("%d %v", code, out)
	}
}

// F3: a deeply nested nmap XML file is refused in plain words, nothing stored.
func TestUploadDeepNmapRefused(t *testing.T) {
	c, _, db := newFileSitesClient(t)
	code, out := c.upload("<nmaprun>" + strings.Repeat("<a>", 100_000) + " http://10.0.0.5/")
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out), "nested more than 64 deep") {
		t.Fatalf("%d %v", code, out)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM file_sites`); n != 0 {
		t.Errorf("%d stored", n)
	}
}

// F2: an upload of public IP addresses only stores nothing and says so.
func TestUploadOnlyPublicStoresNothing(t *testing.T) {
	c, _, db := newFileSitesClient(t)
	code, out := c.upload("http://198.51.100.20/mybank-bookmark 208.67.222.222")
	if code != http.StatusOK || out["public"] != float64(2) || out["scanId"] != nil || !hasMessage(out, fileSitesPublicText(2)) {
		t.Fatalf("%d %v", code, out)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM file_sites`); n != 0 {
		t.Errorf("%d stored", n)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM scans`); n != 0 {
		t.Errorf("%d checks started for nothing", n)
	}
}

func TestUploadStripsSecrets(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	code, _ := c.upload("http://admin:hunter2@127.0.0.1:9/app?token=abc123#frag https://user:pw@127.0.0.1:8/x;jsessionid=SECRET")
	if code != http.StatusOK {
		t.Fatal(code)
	}
	waitIdle(t, r)
	rows, err := db.Query(`SELECT scheme || '|' || host || '|' || port || '|' || path || '|' || last_url FROM file_sites`)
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
	if n != 2 {
		t.Errorf("%d stored, want 2", n)
	}
}

func TestUploadTooBig(t *testing.T) {
	c, _, db := newFileSitesClient(t)
	big := bytes.Repeat([]byte("127.0.0.1 "), int(fileSitesMaxBytes)/10+1)[:fileSitesMaxBytes+1]
	w := c.do(http.MethodPost, "/api/discovery/file-sites", bytes.NewReader(big))
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), "bigger than 5 MB") {
		t.Errorf("%d %s", w.Code, w.Body.String())
	}
	// A stream with no declared length is cut off too.
	req := authedRequest(http.MethodPost, "/api/discovery/file-sites", io.MultiReader(bytes.NewReader(big)), c.session, c.csrf)
	req.ContentLength = -1
	w = httptest.NewRecorder()
	c.router.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("unsized: %d %s", w.Code, w.Body.String())
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM file_sites`); n != 0 {
		t.Errorf("%d remembered from a refused file", n)
	}
	// Exactly 5 MiB is read.
	ok := bytes.Repeat([]byte(" "), int(fileSitesMaxBytes))
	copy(ok, "http://127.0.0.1:9/")
	if w := c.do(http.MethodPost, "/api/discovery/file-sites", bytes.NewReader(ok)); w.Code != http.StatusOK {
		t.Errorf("5 MiB: %d %s", w.Code, w.Body.String())
	}
}

func TestForget(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	c.upload("http://127.0.0.1:9/ http://192.0.2.4/")
	waitIdle(t, r)
	if countRows(t, db, `SELECT COUNT(*) FROM file_sites`) == 0 || countRows(t, db, `SELECT COUNT(*) FROM file_site_upload`) == 0 {
		t.Fatal("nothing remembered")
	}
	// Refused while a file check runs.
	if !r.discoveryOrch.Reserve() {
		t.Fatal("slot busy")
	}
	id := discovery.NewID()
	if _, err := r.discoveryStore.CreateScan(id, discovery.FileScanCIDR, discovery.IntensityFile, "", 0); err != nil {
		t.Fatal(err)
	}
	if w := c.do(http.MethodDelete, "/api/discovery/file-sites", nil); w.Code != http.StatusConflict {
		t.Errorf("forget during a check: %d", w.Code)
	}
	_ = r.discoveryStore.SetScanState(id, discovery.StateCancelled, "")
	r.discoveryOrch.Release()

	if w := c.do(http.MethodDelete, "/api/discovery/file-sites", nil); w.Code != http.StatusNoContent {
		t.Fatalf("forget: %d %s", w.Code, w.Body.String())
	}
	if countRows(t, db, `SELECT COUNT(*) FROM file_sites`) != 0 || countRows(t, db, `SELECT COUNT(*) FROM file_site_upload`) != 0 {
		t.Error("not cleared")
	}
	w := c.do(http.MethodGet, "/api/discovery/file-sites", nil)
	if !strings.Contains(w.Body.String(), `"count":0`) || !strings.Contains(w.Body.String(), `"uploadedAt":null`) {
		t.Errorf("after forget: %s", w.Body.String())
	}
	// Check again with nothing remembered: said.
	if w := c.do(http.MethodPost, "/api/discovery/file-sites/check", nil); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Upload a file first") {
		t.Errorf("empty check: %d %s", w.Code, w.Body.String())
	}
}

func TestFileSitesRoutesProtected(t *testing.T) {
	h, _ := setupTestRouter(t)
	for _, rt := range [][2]string{
		{"GET", "/api/discovery/file-sites"}, {"POST", "/api/discovery/file-sites"},
		{"DELETE", "/api/discovery/file-sites"}, {"POST", "/api/discovery/file-sites/check"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(rt[0], rt[1], strings.NewReader("http://127.0.0.1:9/")))
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a session: %d", rt[0], rt[1], w.Code)
		}
	}
}

func TestFileTextNeverStored(t *testing.T) {
	// Every log line goes to the shared buffer, at debug, while the upload
	// and its check run.
	old := slog.Default()
	lv := &slog.LevelVar{}
	lv.Set(slog.LevelDebug)
	slog.SetDefault(slog.New(logbuf.NewHandler(slog.NewTextHandler(io.Discard, nil), logbuf.Shared(), lv)))
	t.Cleanup(func() { slog.SetDefault(old) })

	c, r, db := newFileSitesClient(t)
	marker := "PrivateNoteZebra42"
	text := "# " + marker + " my homelab notes\nhttp://127.0.0.1:9/app?apikey=" + marker + "Key\nnas at 192.0.2.77 " + marker + "\n"
	if code, _ := c.upload(text); code != http.StatusOK {
		t.Fatal(code)
	}
	waitIdle(t, r)
	// No table holds the text or any part of it beyond the addresses.
	tables, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tables.Next() {
		var n string
		_ = tables.Scan(&n)
		names = append(names, n)
	}
	tables.Close()
	for _, tb := range names {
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
			_ = rows.Scan(ptrs...)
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

// I3: a check that never finished (HOPS restarted) is said, and no older
// check's summary or answers stand in for it.
func TestFileCheckRestartSaid(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	c.upload("http://127.0.0.1:9/")
	waitIdle(t, r)
	// A second check starts; HOPS stops before it ends.
	id := discovery.NewID()
	if _, err := r.discoveryStore.CreateScan(id, discovery.FileScanCIDR, discovery.IntensityFile, "", 0); err != nil {
		t.Fatal(err)
	}
	if err := r.discoveryStore.BeginFileCheck(id); err != nil {
		t.Fatal(err)
	}
	get := func() map[string]interface{} {
		w := c.do(http.MethodGet, "/api/discovery/file-sites", nil)
		var out map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := get()
	check := out["check"].(map[string]interface{})
	if check["state"] != "running" || check["since"] == "" || out["upload"].(map[string]interface{})["lastCheck"] != nil {
		t.Errorf("while checking: %v", out)
	}
	if _, err := r.discoveryStore.MarkOrphanedScans(); err != nil {
		t.Fatal(err)
	}
	out = get()
	check = out["check"].(map[string]interface{})
	if check["state"] != "incomplete" || check["problem"] != fileCheckRestartedText {
		t.Errorf("after a restart: %v", check)
	}
	if out["upload"].(map[string]interface{})["lastCheck"] != nil {
		t.Errorf("an older summary shown: %v", out["upload"])
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM file_sites WHERE last_state != ''`); n != 0 {
		t.Errorf("%d addresses still show the older check's answers", n)
	}
}

// I4: at most 10,000 remembered; an upload over it is said, and the list pages.
func TestFileSitesLimitSaid(t *testing.T) {
	c, r, _ := newFileSitesClient(t)
	var b strings.Builder
	for i := range 10000 {
		fmt.Fprintf(&b, "10.0.2.%d:%d ", i%250+1, i/250+1000) // home addresses: public ones are never stored
	}
	r.discoveryOrch.Reserve() // no check: these are only counted
	code, out := c.upload(b.String())
	if code != http.StatusOK || out["newCount"] != float64(10000) {
		t.Fatalf("first: %d %v", code, out["newCount"])
	}
	code, out = c.upload("10.0.2.1:1000 10.9.9.1 10.9.9.2")
	r.discoveryOrch.Release()
	if code != http.StatusOK || out["newCount"] != float64(0) || out["notSaved"] != float64(2) ||
		!hasMessage(out, "2 addresses weren't added: HOPS remembers at most 10000. To start again, open Addresses HOPS remembers from your file, below, and click Forget these.") {
		t.Errorf("over the limit: %d %v", code, out)
	}
	w := c.do(http.MethodGet, "/api/discovery/file-sites?offset=9900&limit=1000", nil)
	var list struct {
		Count     int               `json:"count"`
		Addresses []json.RawMessage `json:"addresses"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || list.Count != 10000 || len(list.Addresses) != 100 {
		t.Errorf("page: %d %d %v", list.Count, len(list.Addresses), err)
	}
	if w := c.do(http.MethodGet, "/api/discovery/file-sites?limit=5000", nil); w.Code != http.StatusBadRequest {
		t.Errorf("limit 5000: %d", w.Code)
	}
}

// CA3-04: the remembered list is searched on the server (?q=), with how many match.
func TestFileSitesSearch(t *testing.T) {
	c, r, _ := newFileSitesClient(t)
	r.discoveryOrch.Reserve() // no check: only remembered
	code, _ := c.upload("http://nas.example.lan:5001/x http://grafana.example.lan/ 10.0.2.7:8080 http://wiki.example.lan/a_b")
	r.discoveryOrch.Release()
	if code != http.StatusOK {
		t.Fatalf("upload: %d", code)
	}
	get := func(q string) (int, int, int) {
		t.Helper()
		w := c.do(http.MethodGet, "/api/discovery/file-sites?q="+url.QueryEscape(q), nil)
		var list struct {
			ListedTotal int               `json:"listedTotal"`
			Matched     int               `json:"matched"`
			Addresses   []json.RawMessage `json:"addresses"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		return list.ListedTotal, list.Matched, len(list.Addresses)
	}
	if total, m, n := get(""); total != 4 || m != 4 || n != 4 {
		t.Errorf("no search: %d %d %d", total, m, n)
	}
	if total, m, n := get("GRAFANA"); total != 4 || m != 1 || n != 1 {
		t.Errorf("grafana: %d %d %d", total, m, n)
	}
	if _, m, _ := get("nas.example.lan/x"); m != 1 {
		t.Errorf("host and path: %d", m)
	}
	// The address exactly as the list shows it (I4): no ":0" for a port not written, no scheme for one not written.
	if _, m, _ := get("http://grafana.example.lan"); m != 1 {
		t.Errorf("as shown, no port: %d", m)
	}
	if _, m, _ := get("http://grafana.example.lan/"); m != 1 {
		t.Errorf("with the usual trailing slash: %d", m)
	}
	if _, m, _ := get("http://nas.example.lan:5001/x"); m != 1 {
		t.Errorf("as shown, with a port: %d", m)
	}
	if _, m, _ := get("10.0.2.7:8080"); m != 1 {
		t.Errorf("as shown, no scheme: %d", m)
	}
	// % and _ are plain characters, never wildcards.
	if _, m, _ := get("_"); m != 1 {
		t.Errorf("underscore: %d", m)
	}
	if _, m, _ := get("%"); m != 0 {
		t.Errorf("percent: %d", m)
	}
}
