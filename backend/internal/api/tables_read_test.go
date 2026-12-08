package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/auth"
	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The data rework, phase 3.1: dashboards read from the new tables.

// tablesInstall is a HOPS whose dashboards are read from the tables made by upgrading fixture (a stored
// document of any released form) as start-up does, and whose old code holds the same document in today's form.
func tablesInstall(t *testing.T, fixture string) (*Router, http.Handler, *sql.DB) {
	t.Helper()
	return tablesInstallCfg(t, fixture, nil)
}

// tablesInstallCfg is tablesInstall with the bootstrap config changed by tweak first (when not nil).
func tablesInstallCfg(t *testing.T, fixture string, tweak func(*config.Config)) (*Router, http.Handler, *sql.DB) {
	t.Helper()
	doc := fixtureDocument(t, fixture)
	raw, _ := json.Marshal(doc)
	dir := t.TempDir()
	storeDB := upgradedFrom(t, dir, string(raw))
	current, _, err := store.CurrentForm(fixtureDocument(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	cur, _ := json.Marshal(current)
	r, h, _ := setupTestRouterCfg(t, string(cur), nil, nil, dir, tweak, storeDB)
	r.SetStore(storeDB)
	return r, h, storeDB
}

// fixtureDocument is a stored document from configdoc's fixtures, as HOPS stored it (an export's envelope
// taken off).
func fixtureDocument(t *testing.T, name string) configdoc.Obj {
	t.Helper()
	// The api package's own fixtures first (a 3.2 development build's data), then configdoc's (every released
	// form).
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if errors.Is(err, fs.ErrNotExist) {
		b, err = os.ReadFile(filepath.Join("..", "configdoc", "testdata", name))
	}
	if err != nil {
		t.Fatal(err)
	}
	var doc configdoc.Obj
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if c, ok := doc["config"].(configdoc.Obj); ok {
		if _, has := c["schemaVersion"]; !has {
			c["schemaVersion"] = doc["schemaVersion"]
		}
		return c
	}
	for _, k := range []string{"exportType", "exportedAt", "format"} {
		delete(doc, k)
	}
	return doc
}

// upgradedFrom is the store's database in dir after start-up's upgrade of an old install holding doc.
func upgradedFrom(t *testing.T, dir, doc string) *sql.DB {
	t.Helper()
	db, err := database.Initialize(filepath.Join(dir, "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`UPDATE config SET data = ? WHERE id = 1`, doc); err != nil {
		t.Fatal(err)
	}
	putOldPictures(t, dir, doc)
	const safety = "hops-backup-2026-11-30_06-00-00Z_pre-upgrade-to-3.2.0.db.gz"
	backup := func(context.Context) (string, error) {
		if err := os.MkdirAll(filepath.Join(dir, "backups"), 0o700); err != nil {
			return "", err
		}
		return safety, os.WriteFile(filepath.Join(dir, "backups", safety), []byte("\x1f\x8bthe safety backup"), 0o600)
	}
	fetch := func(context.Context, string, io.Writer) error { return io.ErrUnexpectedEOF } // no network in tests
	if _, err := store.Upgrade(context.Background(), db, dir, "3.2.0", backup, fetch, 1_800_000_000_000); err != nil {
		t.Fatal(err)
	}
	return db
}

func getJSON(t *testing.T, h http.Handler, path, session string) (int, map[string]any, http.Header) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if session != "" {
		req = authedRequest(http.MethodGet, path, nil, session, "")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	return w.Code, body, w.Header()
}

func wireDashboards(body map[string]any) []map[string]any {
	list, _ := body["dashboards"].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		m, _ := d.(map[string]any)
		out = append(out, m)
	}
	return out
}

// Index plus one, from the tables: the chosen dashboard whole, in the §4.1 shape with the pictures it points
// at; every other an index entry; the format number and the set's revision.
func TestTablesReadIndexPlusOne(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_messy.v31.json")
	session := loginTestUser(t, h)
	code, body, _ := getJSON(t, h, "/api/config?dashboard=", session)
	if code != http.StatusOK || body["format"] != float64(store.ReadFormat) || body["configRevision"] == "" {
		t.Fatalf("%d %v", code, body)
	}
	ds := wireDashboards(body)
	if len(ds) < 2 {
		t.Fatalf("%d dashboards", len(ds))
	}
	if _, full := ds[0]["tabs"].([]any); !full || ds[0]["partial"] != nil || ds[0]["icons"] == nil || ds[0]["display"] == nil {
		t.Fatalf("the first isn't whole: %v", ds[0])
	}
	for _, d := range ds[1:] {
		if d["partial"] != true || d["tabs"] != nil || d["display"] == nil {
			t.Fatalf("not an index entry: %v", d)
		}
	}
	// By path, then by id; an unknown one is said, every entry partial.
	second := ds[1]
	for _, key := range []string{second["path"].(string), second["id"].(string)} {
		_, body, _ := getJSON(t, h, "/api/config?dashboard="+key, session)
		for _, d := range wireDashboards(body) {
			if (d["id"] == second["id"]) == (d["partial"] == true) {
				t.Fatalf("%s: %v", key, d)
			}
		}
	}
	_, body, _ = getJSON(t, h, "/api/config?dashboard=no-such-dashboard", session)
	if body["missing"] != "no-such-dashboard" {
		t.Fatalf("missing not said: %v", body["missing"])
	}
	// The whole set: every dashboard whole.
	_, body, _ = getJSON(t, h, "/api/config", session)
	for _, d := range wireDashboards(body) {
		if d["partial"] != nil {
			t.Fatalf("partial in the whole set: %v", d["id"])
		}
	}
	// One by id.
	code, one, _ := getJSON(t, h, "/api/config/dashboard/"+second["id"].(string), session)
	if d, _ := one["dashboard"].(map[string]any); code != http.StatusOK || d["id"] != second["id"] || one["configRevision"] == "" {
		t.Fatalf("%d %v", code, one)
	}
	if code, _, _ := getJSON(t, h, "/api/config/dashboard/no-such", session); code != http.StatusNotFound {
		t.Fatalf("unknown id: %d", code)
	}
}

// A viewer is sent nothing it may not see (R17), enforced by the server: no Admin only dashboard (not even
// its id, by any route), no signed-in-only script tile's computer and script, no check's rules.
func TestTablesReadSignedOutView(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_messy.v31.json")
	index, err := store.Index(context.Background(), db)
	if err != nil || len(index) < 2 {
		t.Fatal(index, err)
	}
	var shown, tab string
	if err := db.QueryRow(`SELECT dashboard_id, id FROM tabs ORDER BY dashboard_id, position LIMIT 1`).Scan(&shown, &tab); err != nil {
		t.Fatal(err)
	}
	hidden := index[0].ID
	if hidden == shown {
		hidden = index[1].ID
	}
	if _, err := db.Exec(`UPDATE dashboards SET admin_only = 1 WHERE id = ?`, hidden); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('h-secret', 'Box', x'00', 1, 1)`,
		`INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('scr-secret', 'script', '` + tab + `', 900, 0, 200, 'Backup')`,
		`INSERT INTO script_tiles (item_id, helper_id, script_name, show_output, when_clicked, stop_after_minutes, signed_in_only)
		  VALUES ('scr-secret', 'h-secret', 'secret-script', 1, 'run', 60, 1)`,
		`INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('chk', 'link', '` + tab + `', 901, 8, 200, 'Checked')`,
		`INSERT INTO link_tiles (item_id, url, status_check, check_must_contain) VALUES ('chk', 'https://box.example.com', 1, 'secret-text')`,
		`INSERT INTO link_tile_up_codes (item_id, from_code, to_code) VALUES ('chk', 418, 418)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for _, path := range []string{"/api/config?dashboard=", "/api/config?dashboard=" + shown, "/api/config", "/api/config/dashboard/" + shown} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		text := w.Body.String()
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, text)
		}
		for _, secret := range []string{hidden, "h-secret", "secret-script", "secret-text", "418"} {
			if strings.Contains(text, secret) {
				t.Fatalf("%s: a viewer was sent %q", path, secret)
			}
		}
		if !strings.Contains(text, `"signedOutView":true`) || !strings.Contains(text, "scr-secret") {
			t.Fatalf("%s: not the signed-out view of the dashboard: %.300s", path, text)
		}
	}
	// Positions are renumbered: a viewer never sees a gap where an Admin only dashboard sits.
	_, body, _ := getJSON(t, h, "/api/config", "")
	if ds := wireDashboards(body); ds[0]["position"] != float64(0) {
		t.Fatalf("first position %v", ds[0]["position"])
	}
	if code, _, _ := getJSON(t, h, "/api/config/dashboard/"+hidden, ""); code != http.StatusNotFound {
		t.Fatalf("an Admin only dashboard by id: %d", code)
	}
	// The admin gets it all.
	session := loginTestUser(t, h)
	req := authedRequest(http.MethodGet, "/api/config", nil, session, "")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	for _, want := range []string{hidden, "h-secret", "secret-script", "secret-text"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("the admin wasn't sent %q", want)
		}
	}
	// The pictures' names and colours in the admin's library reach the admin only (review 1, finding 18).
	for _, q := range []string{
		`INSERT INTO icons (builtin_key, name, colour, added_at) VALUES ('mdi:server', 'Secret-picture-name', '#123456', 1)`,
		`UPDATE items SET icon_choice = 'icon', icon_id = (SELECT id FROM icons WHERE builtin_key = 'mdi:server') WHERE id = 'chk'`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	_, adminView, _ := getJSON(t, h, "/api/config", session)
	if text := jsonText(t, adminView); !strings.Contains(text, "Secret-picture-name") || !strings.Contains(text, "#123456") {
		t.Fatal("no picture with a name and colour to check")
	}
	_, viewerView, _ := getJSON(t, h, "/api/config", "")
	if text := jsonText(t, viewerView); strings.Contains(text, "Secret-picture-name") || strings.Contains(text, "#123456") {
		t.Fatal("a viewer was sent a picture's name or colour")
	}
	// Every dashboard Admin only: the viewer's "/" says so, not "No dashboards yet".
	if _, err := db.Exec(`UPDATE dashboards SET admin_only = 1`); err != nil {
		t.Fatal(err)
	}
	if _, body, _ := getJSON(t, h, "/api/config?dashboard=", ""); body["allAdminOnly"] != true || len(wireDashboards(body)) != 0 {
		t.Fatalf("%v", body)
	}
}

// A dashboard that can't be assembled is that failure, said, never an empty dashboard; a viewer gets no
// internal words.
func TestTablesReadDamagedDashboardIsSaid(t *testing.T) {
	_, h, db := tablesInstall(t, "v3_showcase_export.json")
	var id, item string
	if err := db.QueryRow(`SELECT t.dashboard_id, i.id FROM items i JOIN tabs t ON i.tab_id = t.id WHERE i.kind = 'link' LIMIT 1`).
		Scan(&id, &item); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`PRAGMA foreign_keys = OFF`, `DELETE FROM link_tiles WHERE item_id = '` + item + `'`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	session := loginTestUser(t, h)
	code, body, _ := getJSON(t, h, "/api/config?dashboard="+id, session)
	if code != http.StatusInternalServerError || body["error"] == "" || body["dashboards"] != nil {
		t.Fatalf("%d %v", code, body)
	}
	code, body, _ = getJSON(t, h, "/api/config?dashboard="+id, "")
	if code != http.StatusInternalServerError || !strings.HasPrefix(body["error"].(string), publicLoadErrText) {
		t.Fatalf("viewer: %d %v", code, body)
	}
}

// An upgrade refused or failed: the start-up page's answer to every dashboard read and write. The admin is told
// what happened in the upgrade's own words, with no technical words (owner, 2026-12-08: "failure technical details
// should go"; HOPS's log has them); anyone else only that HOPS isn't available (R2 "Who
// is told why", owner 2026-11-30). And HOPS serves nothing else (review 1, finding 3): signing in, its health,
// and reading the backups the page names, but no other read and no change, so nothing is written to data the
// next start replaces.
func TestTablesUpgradeFailureIsTheStartPage(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	plain := `The upgrade stopped and changed nothing. A copy of your data from before the upgrade is in the backup ` +
		`named "Before the upgrade to 3.2.0" on Settings › Backups`
	r.SetUpgradeOutcome(UpgradeOutcome{Failed: true, Plain: plain, Detail: "/data/folder/hops.db: row 7"})
	session, csrf := loginTestUserWithCSRF(t, h) // signing in still works
	code, body, _ := getJSON(t, h, "/api/config?dashboard=", session)
	if code != http.StatusServiceUnavailable || body["error"] != "migration_failed" || body["kind"] != UpgradeFailedKind ||
		body["backupHint"] != plain+"." || body["detail"] != nil {
		t.Fatalf("admin: %d %v", code, body)
	}
	for _, path := range []string{"/api/config?dashboard=", "/api/config", "/api/settings", "/api/icons", "/api/notices/x"} {
		code, body, _ := getJSON(t, h, path, "")
		if code != http.StatusServiceUnavailable || len(body) != 2 || body["error"] != unavailableCode {
			t.Fatalf("signed out %s: %d %v", path, code, body)
		}
	}
	// Nothing else is served, read or change. (Restore of a backup is: owner's ruling R24-1, 2026-12-08;
	// upgrade_failed_restore_test.go. The page's other backup actions are not.)
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/api/settings"},
		{http.MethodGet, "/api/icons"},
		{http.MethodPut, "/api/settings/display.dateStyle"},
		{http.MethodPost, "/api/backups"},
		{http.MethodPost, "/api/backups/upload"},
		{http.MethodPost, "/api/backups/cleanup"},
		{http.MethodPatch, "/api/backups/some-backup.db.gz"},
		{http.MethodDelete, "/api/backups/some-backup.db.gz"},
		{http.MethodPost, "/api/icon-categories"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, authedRequest(c.method, c.path, strings.NewReader("{}"), session, csrf))
		var got map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &got)
		if w.Code != http.StatusServiceUnavailable || got["error"] != "migration_failed" {
			t.Fatalf("%s %s: %d %s", c.method, c.path, w.Code, w.Body.String())
		}
	}
	for _, path := range []string{"/api/backups", "/api/health", "/api/auth/check"} {
		if code, body, _ := getJSON(t, h, path, session); code != http.StatusOK {
			t.Fatalf("%s: %d %v", path, code, body)
		}
	}
}

// After `hops reset-password` the admin must change the password before being told anything: while the upgrade
// has failed, signing in with the temporary password, changing it, then reading gives the reason (review 2, N2).
func TestTablesUpgradeFailureAfterAPasswordReset(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	temp, err := auth.HashNewPassword("a-temporary-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.db.Exec(`UPDATE users SET password_hash = ?, must_change_password = 1 WHERE username = 'admin'`, temp); err != nil {
		t.Fatal(err)
	}
	r.SetUpgradeOutcome(UpgradeOutcome{Failed: true, Plain: "The upgrade stopped and changed nothing", Detail: "row 7"})
	login := func(password string) (string, string) {
		body, _ := json.Marshal(map[string]string{"username": "admin", "password": password})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body)))
		if w.Code != http.StatusOK {
			t.Fatalf("sign in: %d %s", w.Code, w.Body.String())
		}
		var session, csrf string
		for _, c := range w.Result().Cookies() {
			switch c.Name {
			case "hops_session":
				session = c.Value
			case "hops_csrf":
				csrf = c.Value
			}
		}
		return session, csrf
	}
	session, csrf := login("a-temporary-password")
	if _, body, _ := getJSON(t, h, "/api/config?dashboard=", session); body["error"] != unavailableCode {
		t.Fatalf("before the change: %v", body)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest(http.MethodPost, "/api/auth/change-password",
		strings.NewReader(`{"oldPassword":"a-temporary-password","newPassword":"the-admins-own-password"}`), session, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("change: %d %s", w.Code, w.Body.String())
	}
	session, _ = login("the-admins-own-password")
	if _, body, _ := getJSON(t, h, "/api/config?dashboard=", session); body["error"] != "migration_failed" || body["detail"] != nil {
		t.Fatalf("after the change: %v", body)
	}
}

// What went wrong after a committed conversion: a notice the admin sees after sign-in; never a viewer. It is
// kept until the admin dismisses it, so a restart before the admin signs in doesn't lose it (review 1, finding
// 15): since phase 3.6c a row of the store's notices, worded when shown, its cause never sent (fix round 25); Dismiss
// deletes the row, and nothing goes to the old code's armed or dismissed notices.
func TestTablesUpgradeNoticesForTheAdmin(t *testing.T) {
	r, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{Notices: []store.NewNotice{{Kind: "upgrade-not-recorded", Detail: "disk I/O error"}}})
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", "")
	if body["notices"] != nil {
		t.Fatalf("a viewer was sent notices: %v", body["notices"])
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	_, body, _ = getJSON(t, h, "/api/config?dashboard=", session)
	n := noticeWithText(t, body, "and it is in use, but it couldn't note what went wrong")
	if !strings.HasPrefix(fmt.Sprint(n["id"]), storedNoticePrefix) || n["detail"] != nil || n["sticky"] == true {
		t.Fatalf("%v", n)
	}
	again, h2 := restartRouterInDir(t, r.db, r.config.DataDir)
	again.SetStore(storeDB)
	_, body, _ = getJSON(t, h2, "/api/config?dashboard=", session)
	noticeWithText(t, body, "and it is in use, but it couldn't note what went wrong")
	w := httptest.NewRecorder()
	h2.ServeHTTP(w, authedRequest(http.MethodPost, "/api/notices/"+fmt.Sprint(n["id"])+"/dismiss", nil, session, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("dismiss: %d %s", w.Code, w.Body.String())
	}
	if c := countRows(t, storeDB, `SELECT count(*) FROM notices WHERE kind = 'upgrade-not-recorded'`); c != 0 {
		t.Fatalf("the dismissed notice's row is still there (%d)", c)
	}
	_, body, _ = getJSON(t, h2, "/api/config?dashboard=", session)
	if strings.Contains(jsonText(t, body["notices"]), "HOPS converted your data") {
		t.Fatalf("still shown after Dismiss: %v", body["notices"])
	}
	for _, table := range []string{"armed_notices", "dismissed_notices"} {
		if c := countRows(t, r.db, `SELECT count(*) FROM `+table); c != 0 {
			t.Fatalf("%d rows written to the old code's %s", c, table)
		}
	}
	w = httptest.NewRecorder()
	h2.ServeHTTP(w, authedRequest(http.MethodPost, "/api/notices/"+fmt.Sprint(n["id"])+"/dismiss", nil, session, csrf))
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), noticeGoneText) {
		t.Fatalf("dismissed twice: %d %s", w.Code, w.Body.String())
	}
}

// The upgrade's list is on the admin's screen (phase 3.6c; owner, 2026-12-05: in the notice, behind "Show the
// list"): its lines, each the reader's sentence alone with no Details (owner, 2026-12-08); a notices table that
// can't be read is said, never "no notices".
func TestTablesUpgradeListIsInItsNotice(t *testing.T) {
	_, h, storeDB := tablesInstall(t, "v2_basic.v31.json")
	session := loginTestUser(t, h)
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", session)
	n := noticeWithText(t, body, "changed how it stores your data")
	lines, _ := n["lines"].([]any)
	if len(lines) == 0 || n["level"] != nil {
		t.Fatalf("the upgrade's notice: %v", n)
	}
	for _, l := range lines {
		if text, _ := l.(map[string]any)["text"].(string); text == "" || !strings.HasSuffix(text, ".") ||
			strings.Contains(text, "Details") || l.(map[string]any)["detail"] != nil {
			t.Fatalf("a line: %v", l)
		}
	}
	mustExecT(t, storeDB, `ALTER TABLE notices RENAME TO notices_gone`)
	_, body, _ = getJSON(t, h, "/api/config?dashboard=", session)
	u := noticeWithText(t, body, "HOPS couldn't read its notices, so some may be missing here.")
	if u["sticky"] != true || u["level"] != "warning" {
		t.Fatalf("%v", u)
	}
}

// noticeWithText is the one notice of body whose text holds text.
func noticeWithText(t *testing.T, body map[string]any, text string) map[string]any {
	t.Helper()
	list, _ := body["notices"].([]any)
	for _, raw := range list {
		if n, ok := raw.(map[string]any); ok && strings.Contains(fmt.Sprint(n["text"]), text) {
			return n
		}
	}
	t.Fatalf("no notice says %q: %v", text, body["notices"])
	return nil
}

func mustExecT(t *testing.T, db *sql.DB, q string) {
	t.Helper()
	if _, err := db.Exec(q); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// A picture whose file is missing is named in a notice the admin sees (review 1, finding 11: until Check
// database moves over), never only drawn as the plain icon; every file there, no notice.
func TestTablesMissingPictureIsSaid(t *testing.T) {
	r, h, storeDB := tablesInstall(t, "real_weavers.json")
	session := loginTestUser(t, h)
	if _, body, _ := getJSON(t, h, "/api/config?dashboard=", session); strings.Contains(jsonText(t, body["notices"]), "pictures-missing") {
		t.Fatalf("every file is there: %v", body["notices"])
	}
	files, _ := filepath.Glob(filepath.Join(r.config.DataDir, "pictures", "*"))
	if len(files) == 0 {
		t.Fatal("no picture files")
	}
	if err := os.Remove(files[0]); err != nil {
		t.Fatal(err)
	}
	r.SetStore(storeDB) // the next start
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", session)
	if text := jsonText(t, body["notices"]); !strings.Contains(text, "pictures-missing") || !strings.Contains(text, "its picture file has gone from HOPS's data folder") {
		t.Fatalf("%v", body["notices"])
	}
	if _, body, _ := getJSON(t, h, "/api/config?dashboard=", ""); body["notices"] != nil {
		t.Fatalf("a viewer was sent notices: %v", body["notices"])
	}
}

// /pictures/<sha256>.<ext>: today's headers (the sandbox CSP, nosniff), its type from its name, kept by the
// browser as it never changes; a missing file is a 404 the browser doesn't keep (today's rule: the page shows
// the plain icon, Check database names it); a name HOPS doesn't give is a 404.
func TestServePictures(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	sha := strings.Repeat("ab", 32)
	if err := os.MkdirAll(filepath.Join(r.config.DataDir, "pictures"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.config.DataDir, "pictures", sha+".svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	// A file nothing of yours uses (kept on disk only for a backup) answers not found, as 3.1's deleted pictures did
	// (owner, 2026-12-05: "No, 'not found', as 3.1"); never kept by the browser, as a restore may bring it back.
	if w := get("/pictures/" + sha + ".svg"); w.Code != http.StatusNotFound || strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("a picture no icon or background uses: %d %v", w.Code, w.Header())
	}
	mustExecAPI(t, r.storeDB, `INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES ('`+sha+`', 'image/svg+xml', 41, 1);
INSERT INTO icon_categories (id, name, position) VALUES (900, 'Served', 900);
INSERT INTO icons (picture_sha256, name, category_id, added_by, added_at) VALUES ('`+sha+`', 'Served', 900, 'upload', 1);`)
	w := get("/pictures/" + sha + ".svg")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/svg+xml" ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	w = get("/pictures/" + strings.Repeat("cd", 32) + ".png")
	if w.Code != http.StatusNotFound || strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("missing: %d %v", w.Code, w.Header())
	}
	for _, bad := range []string{"/pictures/" + sha + ".html", "/pictures/../hops.db", "/pictures/" + strings.ToUpper(sha) + ".svg",
		"/pictures/abc.png", "/pictures/" + sha} {
		if w := get(bad); w.Code == http.StatusOK {
			t.Fatalf("%s: %d", bad, w.Code)
		}
	}
}

// A background of yours is served too; deleting it leaves its file for the backup that uses it, and its address
// answers not found again.
func TestServePicturesOnlyWhileAnIconOrBackgroundUsesIt(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	sha := strings.Repeat("ef", 32)
	if err := os.MkdirAll(filepath.Join(r.config.DataDir, "pictures"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.config.DataDir, "pictures", sha+".png"), []byte("png bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	get := func() int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/pictures/"+sha+".png", nil))
		return w.Code
	}
	mustExecAPI(t, r.storeDB, `INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES ('`+sha+`', 'image/png', 9, 1);
INSERT INTO background_categories (id, name, position) VALUES (900, 'Served', 900);
INSERT INTO backgrounds (id, picture_sha256, name, category_id, added_by, added_at) VALUES (900, '`+sha+`', 'Served', 900, 'upload', 1);`)
	if c := get(); c != http.StatusOK {
		t.Fatalf("a background of yours: %d", c)
	}
	mustExecAPI(t, r.storeDB, `DELETE FROM backgrounds WHERE id = 900`)
	if c := get(); c != http.StatusNotFound {
		t.Fatalf("a deleted background's address: %d", c)
	}
}

func mustExecAPI(t *testing.T, db *sql.DB, stmts string) {
	t.Helper()
	if _, err := db.Exec(stmts); err != nil {
		t.Fatalf("%v\n%s", err, stmts)
	}
}

func jsonText(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// oldPictureRef is an uploaded icon's or background's address in an old document.
var oldPictureRef = regexp.MustCompile(`"(/(?:icons|backgrounds)/[A-Za-z0-9._-]+\.(?:png|jpe?g|svg|gif|webp))"`)

// putOldPictures puts a picture of its own (by its name) in dir for every uploaded icon and background doc
// points at, as an old install has them, so the upgrade brings each in and the read cases compare pictures that
// are there.
func putOldPictures(t *testing.T, dir, doc string) {
	t.Helper()
	for _, m := range oldPictureRef.FindAllStringSubmatch(doc, -1) {
		rel := m[1]
		b := oldPictureBytes(t, rel)
		path := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(rel, "/")))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// One backup manager, on the database the old code opens (cfg.DBPath): the router's is main's (review 1,
// finding 1). With the batch-3 switch's copy named, a restore, the start-up backup's failure and every other
// record reach the one manager the pages read; hops.db (the new tables) is never given one.
func TestRouterBackupManagerIsOnTheOldCodesDatabase(t *testing.T) {
	dir := t.TempDir()
	r, _, _ := setupTestRouterCfg(t, "", nil, nil, dir, func(cfg *config.Config) { cfg.DBName = "the-old-codes.db" }, nil)
	if r.backupManager != database.SharedBackupManager(filepath.Join(dir, "the-old-codes.db")) {
		t.Fatal("the router's backup manager isn't the one on the old code's database")
	}
	if r.backupManager == database.SharedBackupManager(filepath.Join(dir, "hops.db")) {
		t.Fatal("the router's backup manager is on hops.db")
	}
}

// oldPictureBytes is the picture putOldPictures puts at rel: each name's own, so no two are the same.
func oldPictureBytes(t *testing.T, rel string) []byte {
	t.Helper()
	sum := sha256.Sum256([]byte(rel))
	if strings.HasSuffix(rel, ".svg") {
		return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><!-- ` + rel + ` --></svg>`)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{sum[0], sum[1], sum[2], 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Review 3.6c list r7, R7-2: the start-up notice of pictures whose files are missing is counted from every missing
// picture (not the capped list), says it once, and each line names the page to fix it on.
func TestTablesMissingPicturesNoticeIsCounted(t *testing.T) {
	r, _, storeDB := tablesInstall(t, "real_weavers.json")
	// The fixture is an export, which carries no names for its uploaded icons, so the upgrade names each by its file
	// (00000000000000000000000000000003). On a real install each has the name it was given on Settings › Icons: give
	// them such names, so the logged line reads as an admin sees it (round 9 of the 3.6c list fixes, item 6).
	for file, name := range map[string]string{"00000000000000000000000000000001": "ntfy", "00000000000000000000000000000002": "warp",
		"00000000000000000000000000000003": "halo", "00000000000000000000000000000004": "hav5", "00000000000000000000000000000005": "vista",
		"00000000000000000000000000000006": "ulanzi clock"} {
		mustExecAPI(t, storeDB, `UPDATE icons SET name = '`+name+`' WHERE name = '`+file+`'`)
	}
	dir := filepath.Join(r.config.DataDir, "pictures")
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(files) < 3 {
		t.Fatalf("want 3 picture files, have %d", len(files))
	}
	if err := os.Remove(files[0]); err != nil {
		t.Fatal(err)
	}
	one := picturesAtStart(storeDB, dir, "")
	// Review 3.6c list r9, R9-9: "missing" once (the line says where the file has gone).
	if one == nil || !strings.HasPrefix(one.Text, "1 picture is missing: ") || strings.Count(one.Text, "missing") != 1 ||
		strings.Count(one.Text, "HOPS's data folder") != 1 || !strings.Contains(one.Text, " on Settings › ") ||
		!strings.Contains(one.Text, "or add the same picture again there with Upload ") || strings.Contains(one.Text, "0000000000") {
		t.Fatalf("one picture: %+v", one)
	}
	t.Logf("NOTICE pictures whose files are missing, one picture: %s", one.Text)
	for _, f := range files[1:3] {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	defer func(n int) { picturesListed = n }(picturesListed)
	picturesListed = 1
	several := picturesAtStart(storeDB, dir, "")
	if several == nil || !strings.HasPrefix(several.Text, "3 pictures are missing: ") || strings.Count(several.Text, "missing") != 1 || !strings.Contains(several.Text, ". And 2 more.") ||
		strings.Contains(several.Text, "0000000000") {
		t.Fatalf("several pictures: %+v", several)
	}
	t.Logf("NOTICE pictures whose files are missing, 3 pictures, 1 listed: %s", several.Text)
}
