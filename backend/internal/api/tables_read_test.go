package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"image"
	"image/color"
	"image/png"
	"regexp"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// The data rework, phase 3.1: dashboards read from the new tables.

// tablesInstall is a HOPS whose dashboards are read from the tables made by upgrading fixture (a stored
// document of any released form) as start-up does, and whose old code holds the same document in today's form.
func tablesInstall(t *testing.T, fixture string) (*Router, http.Handler, *sql.DB) {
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
	r, h, _ := setupTestRouterCore(t, string(cur), nil, nil, dir)
	r.SetStore(storeDB)
	return r, h, storeDB
}

// fixtureDocument is a stored document from configdoc's fixtures, as HOPS stored it (an export's envelope
// taken off).
func fixtureDocument(t *testing.T, name string) configdoc.Obj {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "configdoc", "testdata", name))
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

// An upgrade refused or failed: the start-up page's answer to every dashboard read and write, the upgrade's
// own words (what, the safety backup, what to do) to everyone, the technical words to the admin only.
func TestTablesUpgradeFailureIsTheStartPage(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{Failed: true, Plain: `The upgrade stopped and changed nothing. A copy of your data ` +
		`from before the upgrade is in the backup named "Before the upgrade to 3.2.0" on Settings › Backups`,
		Detail: "/data/folder/hops.db: row 7"})
	session := loginTestUser(t, h)
	for _, who := range []string{"", session} {
		code, body, _ := getJSON(t, h, "/api/config?dashboard=", who)
		if code != http.StatusServiceUnavailable || body["error"] != "migration_failed" || body["kind"] != UpgradeFailedKind ||
			!strings.Contains(body["backupHint"].(string), "Before the upgrade to 3.2.0") {
			t.Fatalf("%q: %d %v", who, code, body)
		}
		wantDetail := migrationViewerText
		if who != "" {
			wantDetail = "/data/folder/hops.db: row 7"
		}
		if body["detail"] != wantDetail {
			t.Fatalf("%q: detail %v", who, body["detail"])
		}
	}
}

// What went wrong after a committed conversion: a notice the admin sees after sign-in; never a viewer.
func TestTablesUpgradeNoticesForTheAdmin(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	r.SetUpgradeOutcome(UpgradeOutcome{Notices: []UpgradeNotice{{ID: "upgrade-not-recorded", Text: "HOPS converted your data and it is in use, but"}}})
	_, body, _ := getJSON(t, h, "/api/config?dashboard=", "")
	if body["notices"] != nil {
		t.Fatalf("a viewer was sent notices: %v", body["notices"])
	}
	_, body, hdr := getJSON(t, h, "/api/config?dashboard=", loginTestUser(t, h))
	if !strings.Contains(jsonText(t, body["notices"]), "upgrade-not-recorded") || !strings.Contains(hdr.Get("Cache-Control"), "no-store") {
		t.Fatalf("%v %v", body["notices"], hdr)
	}
}

// While reads come from the tables and saving doesn't yet (phase 3.2), every write that changes dashboards is
// refused visibly, changing nothing; reads go on.
func TestTablesUnswitchedWritesRefused(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	index, _ := store.Index(context.Background(), db)
	session, csrf := loginTestUserWithCSRF(t, h)
	for _, c := range []struct{ method, path string }{
		{http.MethodPut, "/api/dashboards/" + index[0].ID},
		{http.MethodPost, "/api/dashboards"},
		{http.MethodDelete, "/api/dashboards/" + index[0].ID},
		{http.MethodPut, "/api/dashboards/order"},
		{http.MethodPost, "/api/dashboards/transfer/undo"},
		{http.MethodPost, "/api/config/import"},
		{http.MethodPost, "/api/config/reset"},
		{http.MethodPost, "/api/discovery/scans/1/promote"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, authedRequest(c.method, c.path, strings.NewReader("{}"), session, csrf))
		var body map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if w.Code != http.StatusConflict || body["detail"] != notSwitchedText {
			t.Fatalf("%s %s: %d %s", c.method, c.path, w.Code, w.Body.String())
		}
	}
	if code, _, _ := getJSON(t, h, "/api/config?dashboard=", session); code != http.StatusOK {
		t.Fatalf("a read was refused: %d", code)
	}
}

// /pictures/<sha256>.<ext>: today's headers (the sandbox CSP, nosniff), its type from its name, kept by the
// browser as it never changes; a missing file is a 404 the browser doesn't keep (today's rule: the page shows
// the generic icon, Check database names it); a name HOPS doesn't give is a 404.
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
		sum := sha256.Sum256([]byte(rel))
		var b []byte
		if strings.HasSuffix(rel, ".svg") {
			b = []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><!-- ` + rel + ` --></svg>`)
		} else {
			img := image.NewRGBA(image.Rect(0, 0, 1, 1))
			img.Set(0, 0, color.RGBA{sum[0], sum[1], sum[2], 255})
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				t.Fatal(err)
			}
			b = buf.Bytes()
		}
		path := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(rel, "/")))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
