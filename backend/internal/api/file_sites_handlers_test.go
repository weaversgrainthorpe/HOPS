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

// Task 159: a file meant as Caddy's JSON config that isn't valid JSON is
// said: in the answer's words when no check starts, and kept with the check
// (for its results page) when one does.
func TestUploadCaddyJSONUnreadableSaid(t *testing.T) {
	c, r, _ := newFileSitesClient(t)
	code, out := c.upload(`{"apps": {"http": {"servers": {"srv0": {"routes": [`)
	if code != http.StatusOK || out["caddyUnreadable"] != true || !hasMessage(out, fileSitesNoneFoundText) || !hasMessage(out, discovery.FileCaddyUnreadableText) {
		t.Fatalf("nothing found: %d %v", code, out)
	}
	code, out = c.upload(`{"apps": {"http": {"servers": {"srv0": {"listen": ["127.0.0.1:9"`)
	if code != http.StatusOK || out["caddyUnreadable"] != true || out["scanId"] == nil || hasMessage(out, discovery.FileCaddyUnreadableText) {
		t.Fatalf("check started: %d %v", code, out)
	}
	waitIdle(t, r)
	notes, err := r.discoveryStore.FileCheckNotes(out["scanId"].(string), false)
	if err != nil || notes.Upload == nil || !notes.Upload.CaddyUnread {
		t.Errorf("not kept with the check: %+v %v", notes, err)
	}
}

// Task 159 follow-up: broken JSON that isn't Caddy's is said as JSON, in the
// same words the results page uses; JSON built to use up memory is refused
// in plain words; what a proxy file held that HOPS can't check or match is
// kept with the check.
func TestUploadJSONWordsAndCounts(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	code, out := c.upload(`{"apps": ["a"], "servers": [{"url": "http://127.0.0.1:9/"}`)
	if code != http.StatusOK || out["jsonUnreadable"] != true || out["caddyUnreadable"] != false || out["scanId"] == nil {
		t.Fatalf("broken JSON: %d %v", code, out)
	}
	waitIdle(t, r)
	notes, err := r.discoveryStore.FileCheckNotes(out["scanId"].(string), false)
	if err != nil || notes.Upload == nil || !notes.Upload.JSONUnread || notes.Upload.CaddyUnread {
		t.Errorf("broken JSON not kept: %+v %v", notes, err)
	}
	code, out = c.upload(`{"url": "nothing here"`)
	if code != http.StatusOK || !hasMessage(out, discovery.FileJSONUnreadableText) {
		t.Errorf("broken JSON, nothing found: %d %v", code, out)
	}

	scans := countRows(t, db, `SELECT COUNT(*) FROM scans`)
	code, out = c.upload(`{"apps":{"http":{"servers":{"s":{"routes":[` + strings.Repeat(`{},`, 300_000) + `{}]}}}}}`)
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), "far more pieces than a real Caddy or Nginx Proxy Manager file") {
		t.Errorf("hostile JSON: %d %v", code, out)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM scans`); n != scans {
		t.Errorf("a refused file started a check")
	}

	code, out = c.upload("http://127.0.0.1:9 {\n\treverse_proxy radarr:7878 localhost:7879 127.0.0.1:7\n}\n")
	if code != http.StatusOK || out["scanId"] == nil {
		t.Fatalf("Caddyfile: %d %v", code, out)
	}
	waitIdle(t, r)
	notes, err = r.discoveryStore.FileCheckNotes(out["scanId"].(string), false)
	// radarr:7878, localhost:7879 and (Task 164) 127.0.0.1:7, the proxy's own machine.
	if err != nil || notes.Upload == nil || notes.Upload.ProxyLocal != 3 {
		t.Errorf("container names and localhost not kept: %+v %v", notes.Upload, err)
	}
}

// Task 164 (controller's addition): an upload that starts no check still
// says what the proxy settings held that HOPS couldn't use. A Caddy JSON
// config whose only route forwards to a container name finds no address; the
// answer says "No addresses found" and carries the counts the page says in
// the results page's words.
func TestUploadNoAddressesStillSaysProxyCounts(t *testing.T) {
	c, _, db := newFileSitesClient(t)
	scans := countRows(t, db, `SELECT COUNT(*) FROM scans`)
	code, out := c.upload(`{"apps":{"http":{"servers":{"s":{"routes":[
 {"handle":[{"handler":"reverse_proxy","upstreams":[{"dial":"sonarr:8989"},{"dial":"radarr:7878"}]}]}]}}}}}`)
	if code != http.StatusOK || out["scanId"] != nil || !hasMessage(out, fileSitesNoneFoundText) {
		t.Fatalf("container names only: %d %v", code, out)
	}
	if out["proxyLocal"] != float64(2) || out["proxyNotPaired"] != float64(0) || out["proxyNoAddress"] != float64(0) || out["proxyTooDeep"] != float64(0) {
		t.Errorf("counts not in the answer: %v", out)
	}
	// (A named site's "not matched" count, proxyNoAddress, is read by the discovery
	// tests: a name here would be looked up in DNS.)
	if n := countRows(t, db, `SELECT COUNT(*) FROM scans`); n != scans {
		t.Errorf("an upload with no addresses started a check")
	}
}

// Task 142: an upload starts a check of this file's addresses only; its
// counts and groups are kept with the check, public sites by host name only,
// and nothing is kept between checks.
func TestUploadChecksOnlyThisFile(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	code, out := c.upload("http://127.0.0.1:9/ and 127.0.0.1:7 and http://192.0.2.10/private-bookmark")
	if code != http.StatusOK || out["found"] != float64(3) || out["scanId"] == nil {
		t.Fatalf("first: %d %v", code, out)
	}
	first := out["scanId"].(string)
	waitIdle(t, r)
	code, out = c.upload("http://127.0.0.1:5/")
	if code != http.StatusOK || out["found"] != float64(1) || out["scanId"] == nil {
		t.Fatalf("second: %d %v", code, out)
	}
	second := out["scanId"].(string)
	waitIdle(t, r)
	notes, err := r.discoveryStore.FileCheckNotes(second, true)
	if err != nil || notes.Summary == nil {
		t.Fatalf("%+v %v", notes, err)
	}
	// Only the second file's one address: nothing from the first file.
	if s := notes.Summary; s.Found != 1 || s.NoAnswer != 1 || s.Accounted() != 1 {
		t.Errorf("second summary = %+v", s)
	}
	n1, _ := r.discoveryStore.FileCheckNotes(first, true)
	if s := n1.Summary; s.Found != 3 || s.Public != 1 || s.NoAnswer != 2 {
		t.Errorf("first summary = %+v", s)
	}
	if g := n1.Groups[discovery.FileGroupPublic]; g.Total != 1 || g.Items[0].Address != "192.0.2.10" {
		t.Errorf("public group = %+v (host name only)", g)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM scan_file_entries WHERE address LIKE '%private-bookmark%' OR reason LIKE '%private-bookmark%'`); n != 0 {
		t.Errorf("a public site's full link was kept")
	}
	for _, table := range []string{"file_sites", "file_site_upload"} {
		if n := countRows(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE name = ?`, table); n != 0 {
			t.Errorf("%s still exists", table)
		}
	}
	// The results page gets the groups on a full read, not on a delta.
	w := c.do(http.MethodGet, "/api/discovery/scans/"+first, nil)
	if !strings.Contains(w.Body.String(), `"groups"`) || !strings.Contains(w.Body.String(), `"no-answer"`) {
		t.Errorf("full read lacks the groups: %s", w.Body.String())
	}
	w = c.do(http.MethodGet, "/api/discovery/scans/"+first+"?resultsSince="+url.QueryEscape("2000-01-01T00:00:00Z"), nil)
	if strings.Contains(w.Body.String(), `"groups"`) {
		t.Errorf("a delta read holds the groups")
	}
}

// The remembered list's routes are gone: said in plain words (410).
func TestFileSitesOldRoutesGone(t *testing.T) {
	c, _, _ := newFileSitesClient(t)
	for _, rt := range [][2]string{{"GET", "/api/discovery/file-sites"}, {"DELETE", "/api/discovery/file-sites"}, {"POST", "/api/discovery/file-sites/check"}} {
		w := c.do(rt[0], rt[1], nil)
		if w.Code != http.StatusGone || !strings.Contains(w.Body.String(), "give it the file again") {
			t.Errorf("%s %s: %d %s", rt[0], rt[1], w.Code, w.Body.String())
		}
	}
}

func TestUploadWhileScanRunning(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	if !r.discoveryOrch.Reserve() {
		t.Fatal("slot busy")
	}
	code, out := c.upload("http://127.0.0.1:9/grafana")
	r.discoveryOrch.Release()
	if code != http.StatusOK || out["scanBusy"] != true || out["scanId"] != nil || !hasMessage(out, fileSitesBusyScan) {
		t.Fatalf("%d %v", code, out)
	}
	// Nothing is kept: the file is checked only when given again.
	if n := countRows(t, db, `SELECT COUNT(*) FROM scans`); n != 0 {
		t.Errorf("%d scans", n)
	}
}

// An upload while another file's check still runs says so, not "a network
// scan is running".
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
	if code != http.StatusOK || out["scanBusy"] != true || !hasMessage(out, fileSitesBusyFileCheck) {
		t.Fatalf("%d %v", code, out)
	}
}

// When HOPS can't tell what is running: it says so, without guessing.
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
	if code != http.StatusOK || !hasMessage(out, fileSitesBusyUnknown) {
		t.Fatalf("%d %v", code, out)
	}
}

func TestUploadDeepNmapRefused(t *testing.T) {
	c, _, db := newFileSitesClient(t)
	code, out := c.upload("<nmaprun>" + strings.Repeat("<a>", 100_000) + " http://10.0.0.5/")
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out), "nested more than 64 deep") {
		t.Fatalf("%d %v", code, out)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM scans`); n != 0 {
		t.Errorf("%d stored", n)
	}
}

// F2: an upload of public IP addresses only stores nothing and says so.

func TestUploadStripsSecrets(t *testing.T) {
	c, r, db := newFileSitesClient(t)
	code, _ := c.upload("http://admin:hunter2@127.0.0.1:9/app?token=abc123#frag https://user:pw@127.0.0.1:8/x;jsessionid=SECRET")
	if code != http.StatusOK {
		t.Fatal(code)
	}
	waitIdle(t, r)
	rows, err := db.Query(`SELECT address || '|' || reason FROM scan_file_entries`)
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
		t.Errorf("%d listed, want 2", n)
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
	if n := countRows(t, db, `SELECT COUNT(*) FROM scans`); n != 0 {
		t.Errorf("%d checks started for a refused file", n)
	}
	// Exactly 5 MiB is read.
	ok := bytes.Repeat([]byte(" "), int(fileSitesMaxBytes))
	copy(ok, "http://127.0.0.1:9/")
	if w := c.do(http.MethodPost, "/api/discovery/file-sites", bytes.NewReader(ok)); w.Code != http.StatusOK {
		t.Errorf("5 MiB: %d %s", w.Code, w.Body.String())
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

// Task 161 (M1, M2): an upload that starts no check says when an Nginx Proxy
// Manager export couldn't be read, and when Caddy's JSON config held no site.
func TestUploadNPMAndCaddyNoSitesSaid(t *testing.T) {
	c, _, _ := newFileSitesClient(t)
	code, out := c.upload(`[{"domain_names":["*.example.com"],"forward_host":"sonarr"`)
	if code != http.StatusOK || !hasMessage(out, discovery.FileNPMUnreadableText) || hasMessage(out, discovery.FileJSONUnreadableText) || out["npmUnreadable"] != true {
		t.Errorf("NPM cut short: %d %v", code, out)
	}
	code, out = c.upload(`{"apps":{"http":{"servers":{"s":{"routes":[{"match":[{"remote_ip":{"ranges":["192.0.2.0/24"]}}],"handle":[{"handler":"static_response"}]}]}}}}}`)
	if code != http.StatusOK || !hasMessage(out, discovery.FileCaddyNoSitesText) || out["caddyNoSites"] != true {
		t.Errorf("Caddy JSON with no site: %d %v", code, out)
	}
	// Fix round (M-b): a pattern site name is counted in the answer.
	code, out = c.upload("server { server_name sonarr.*; location / { proxy_pass http://sonarr:8989; } }\n")
	if code != http.StatusOK || out["proxyPatterns"] != float64(1) || out["proxySites"] != float64(1) {
		t.Errorf("pattern name: %d %v", code, out)
	}
}
