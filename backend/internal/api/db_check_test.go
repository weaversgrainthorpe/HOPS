package api

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Task 169: HOPS's own data, checked from the stored document: a duplicated
// internal name, a background that isn't there and a tile with no address are
// each said, in plain words, at their place (by name, with the ids Locate and
// Edit… need). Nothing is changed.
func TestDatabaseCheck_StoredDataProblems(t *testing.T) {
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	var dash, tab configdoc.Obj
	var tile configdoc.Obj
	configdoc.Walk(doc, func(d, tb configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if n["kind"] == "tile" && tile == nil {
			dash, tab, tile = d, tb, n
		}
		return true
	})
	if tile == nil {
		t.Fatal("the test document has no tile")
	}
	// A dangling background on the tab, and a second tile with the first one's id
	// and no address, in the same container.
	tab["background"] = configdoc.Obj{"type": "image", "image": "/backgrounds/gone.png"}
	dup := configdoc.Obj{}
	for k, v := range tile {
		dup[k] = v
	}
	delete(dup, "url")
	dup["name"] = "Copy with no address"
	if p, ok := dup["placement"].(configdoc.Obj); ok {
		dup["placement"] = configdoc.Obj{"x": p["x"], "y": 999, "w": p["w"], "h": p["h"]}
	}
	parent := findContainerOf(tab, tile["id"].(string))
	if parent == nil {
		t.Fatal("no container")
	}
	parent["children"] = append(parent["children"].([]any), dup)
	raw, _ := json.Marshal(doc)
	if _, err := db.Exec("UPDATE config SET data = ? WHERE id = 1", string(raw)); err != nil {
		t.Fatal(err)
	}

	res := r.backupManager.CheckDatabase(context.Background(), db, true, database.CheckByButton)
	if res.Outcome != database.CheckProblems || !res.DataChecked {
		t.Fatalf("want problems in the data: %+v", res)
	}
	var sawDup, sawBg, sawNoAddr bool
	for _, f := range res.Findings {
		t.Logf("%s: %s (%s)", f.Kind, f.Text, func() string {
			if u, ok := f.Place.(*iconUse); ok {
				return placeWords(*u)
			}
			return "no place"
		}())
		u, _ := f.Place.(*iconUse)
		switch {
		case strings.Contains(f.Text, "same internal name"):
			sawDup = u != nil && u.Kind == "tile" && u.Name == "Copy with no address" && u.Dashboard == dashboardLabel(dash) &&
				strings.Contains(f.Text, tile["name"].(string))
		case strings.Contains(f.Text, "Its background is an uploaded picture (gone.png) that is no longer in HOPS"):
			sawBg = u != nil && u.Kind == "tab" && u.TabID == tab["id"]
		case strings.Contains(f.Text, "This tile has no address"):
			sawNoAddr = u != nil && u.Kind == "tile" && u.TabID != "" && u.DashboardPath != ""
		}
	}
	if !sawDup || !sawBg || !sawNoAddr {
		t.Fatalf("dup=%v background=%v no-address=%v: %+v", sawDup, sawBg, sawNoAddr, res.Findings)
	}
	// Nothing was fixed.
	var after string
	if err := db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&after); err != nil || after != string(raw) {
		t.Fatal("the check changed the stored document")
	}

	// The notice: amber, counted, says backups still run and where the list is.
	r.backupManager.RecordCheck(res)
	session, _ := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("GET", "/api/config", nil, session, ""))
	var cfg struct {
		Notices []notice `json:"notices"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range cfg.Notices {
		if strings.HasPrefix(n.ID, "backup-"+database.ProblemDatabaseProblems) {
			// Task 172: the problem list is on Settings › Database, and the notice links there.
			// Task R3.6d: the owner's words (2026-12-08).
			found = n.Level == "warning" && strings.HasPrefix(n.Text, "HOPS found 3 problems in your saved data on ") &&
				strings.HasSuffix(n.Text, ". HOPS changed nothing and keeps making backups. To see the problems and what to do: Settings › Database.") &&
				n.Link != nil && n.Link.Href == "/settings/database"
		}
	}
	if !found {
		t.Fatalf("want the amber problems notice: %+v", cfg.Notices)
	}
}

func findContainerOf(tab configdoc.Obj, id string) configdoc.Obj {
	var walk func(c configdoc.Obj) configdoc.Obj
	walk = func(c configdoc.Obj) configdoc.Obj {
		ch, _ := c["children"].([]any)
		for _, x := range ch {
			n, _ := x.(configdoc.Obj)
			if n["id"] == id {
				return c
			}
			if content, ok := n["content"].(configdoc.Obj); ok {
				if got := walk(content); got != nil {
					return got
				}
			}
		}
		return nil
	}
	root, _ := tab["root"].(configdoc.Obj)
	return walk(root)
}

// Check database: POST starts the full check (a second click while it runs
// starts none), GET says the last one; both need a signed-in admin.
func TestDatabaseCheck_Endpoint(t *testing.T) {
	_, h, _ := setupTestRouterInDir(t, t.TempDir())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/backups/check", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", w.Code)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("POST", "/api/backups/check", nil, session, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("POST: %d %s", w.Code, w.Body.String())
	}
	var started struct {
		Started bool                 `json:"started"`
		Status  database.CheckStatus `json:"status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &started); err != nil {
		t.Fatal(err)
	}
	if !started.Started && !started.Status.Running {
		t.Fatalf("the click starts a check (or one already runs): %+v", started)
	}
	// Wait for it, then read the result.
	var st database.CheckStatus
	for i := 0; i < 200; i++ {
		w = httptest.NewRecorder()
		h.ServeHTTP(w, authedRequest("GET", "/api/backups/check", nil, session, ""))
		st = database.CheckStatus{}
		if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
			t.Fatal(err)
		}
		if !st.Running && st.Last != nil && st.Last.Trigger == database.CheckByButton {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st.Last == nil || st.Last.Trigger != database.CheckByButton || !st.Last.Full || st.Last.Outcome == "" {
		t.Fatalf("last check: %+v", st)
	}
	if !strings.Contains(w.Body.String(), `"checkedAt":"`) || st.Last.CheckedAt.Location() != time.UTC {
		t.Fatalf("times are sent in UTC (ending Z): %s", w.Body.String())
	}
}

// A manual backup is refused while the database is damaged, with the reason
// and what to do in the dialog's words; the red notice says it too.
func TestDatabaseCheck_ManualBackupRefusedWhileDamaged(t *testing.T) {
	r, h, _ := setupTestRouterInDir(t, t.TempDir())
	// Damage found by Check database (integrity_check): a quick check that passes doesn't clear it.
	r.backupManager.RecordCheck(database.CheckResult{Outcome: database.CheckDamaged, Physical: "damaged", Full: true,
		DamagedReason: "part of the database file can't be read correctly", CheckedAt: time.Now().UTC(), Count: 1,
		Findings: []database.CheckFinding{{Kind: database.FindingDamaged, Text: "Part of the database file can't be read correctly."}}})
	t.Cleanup(func() {
		r.backupManager.RecordCheck(database.CheckResult{Outcome: database.CheckOK, Physical: "sound", Full: true, CheckedAt: time.Now().UTC()})
	})
	session, csrf := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("POST", "/api/backups", strings.NewReader(`{"reason":"manual"}`), session, csrf))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "No backup was made: HOPS's database is damaged") {
		t.Fatalf("want the refusal: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("GET", "/api/config", nil, session, ""))
	var cfg struct {
		Notices []notice `json:"notices"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	var red, refused bool
	for _, n := range cfg.Notices {
		if strings.HasPrefix(n.ID, "backup-"+database.ProblemDatabaseDamaged) {
			red = n.Level == "error" && n.Sticky && strings.Contains(n.Text, "Restore a recent backup: on Settings › Backups, click the circular-arrow button (Restore) on the row of one from before") &&
				n.At != "" && strings.Contains(n.Text, n.AtText) && strings.Contains(n.Text, "Settings › Database") &&
				len(n.Links) == 2 && n.Links[0].Href == "/settings/backups" && n.Links[1].Href == "/settings/database"
		}
		if strings.HasPrefix(n.ID, "backup-"+database.ProblemBackupRefused) {
			refused = strings.Contains(n.Text, "The backup you asked for wasn't made")
		}
	}
	if !red || !refused {
		t.Fatalf("red=%v refused=%v: %+v", red, refused, cfg.Notices)
	}
}

// Task 169 Q5: the advice for a duplicated internal name must be true. Across two
// dashboards: while both are there a save of either is refused, and deleting the one on
// one dashboard (a save of it without that tile) leaves the other dashboard's tile alone.
// (On one dashboard, the editor's Delete removes both: treeOps.test.ts.)
func TestDatabaseCheck_DuplicateAcrossDashboards_DeleteOneKeepsOther(t *testing.T) {
	_, h, db := setupTestRouterInDir(t, t.TempDir())
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	dashes := doc["dashboards"].([]any)
	if len(dashes) < 2 {
		t.Fatal("want two dashboards in the test document")
	}
	a, b := dashes[0].(configdoc.Obj), dashes[1].(configdoc.Obj)
	var orig configdoc.Obj
	configdoc.Walk(configdoc.Obj{"dashboards": []any{a}}, func(_, _ configdoc.Obj, path []configdoc.Obj, n configdoc.Obj) bool {
		if orig == nil && n["kind"] == "tile" && len(path) == 0 {
			orig = n
		}
		return true
	})
	if orig == nil {
		t.Fatal("no tab-level tile on the first dashboard")
	}
	copyTile := configdoc.Obj{}
	for k, v := range orig {
		copyTile[k] = v
	}
	pl := orig["placement"].(configdoc.Obj)
	copyTile["placement"] = configdoc.Obj{"x": 0.0, "y": 400.0, "w": pl["w"], "h": pl["h"]}
	bTab := b["tabs"].([]any)[0].(configdoc.Obj)
	root := bTab["root"].(configdoc.Obj)
	before, _ := root["children"].([]any)
	root["children"] = append(append([]any{}, before...), copyTile)
	raw, _ := json.Marshal(doc)
	if _, err := db.Exec("UPDATE config SET data = ? WHERE id = 1", string(raw)); err != nil {
		t.Fatal(err)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	put := func(d configdoc.Obj) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"schema": 3, "dashboard": d, "revision": d["revision"], "layoutVersion": configdoc.LayoutVersion})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, authedRequest("PUT", "/api/dashboards/"+d["id"].(string), strings.NewReader(string(body)), session, csrf))
		return w
	}
	logs := logsTo(t)
	if w := put(a); w.Code == http.StatusOK || !strings.Contains(logs.String(), `duplicate id \"`+orig["id"].(string)+`\"`) {
		t.Fatalf("a save must be refused while the same internal name is on two dashboards, for that name (in the log): %d %s\n%s", w.Code, w.Body.String(), logs.String())
	}
	root["children"] = before // delete the copy on the second dashboard
	if w := put(b); w.Code != http.StatusOK {
		t.Fatalf("deleting the copy must save: %d %s", w.Code, w.Body.String())
	}
	after, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	if _, tile, ok := configdoc.FindTile(after, orig["id"].(string)); !ok || tile["name"] != orig["name"] {
		t.Fatal("the other dashboard's tile must be left alone")
	}
}

// Task 169 Q6: a Discovery detector's category must exist: a built-in one (known in
// code) or one of yours. Only a category that is neither is a problem.
func TestDatabaseCheck_DetectorCategories(t *testing.T) {
	r, _, db := setupTestRouterInDir(t, t.TempDir())
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS discovery_categories (slug TEXT PRIMARY KEY, name TEXT NOT NULL, icon TEXT NOT NULL DEFAULT '', created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE IF NOT EXISTS user_detectors (id TEXT PRIMARY KEY, name TEXT NOT NULL, category TEXT NOT NULL DEFAULT 'other')`,
		`INSERT INTO discovery_categories (slug, name) VALUES ('mine-1', 'Mine')`,
		`INSERT INTO user_detectors (id, name, category) VALUES ('user/a', 'Built-in category', 'ai'), ('user/b', 'My category', 'mine-1'),
			('user/c', 'No category', ''), ('user/d', 'Lost category', 'deleted-long-ago')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	res := r.backupManager.CheckDatabase(context.Background(), db, false, database.CheckByButton)
	var got []string
	for _, f := range res.Findings {
		if u, ok := f.Place.(*iconUse); ok && u.Kind == "detector" {
			got = append(got, u.Name)
			if !strings.Contains(f.Text, "category that no longer exists") {
				t.Errorf("words: %q", f.Text)
			}
		}
	}
	if len(got) != 1 || got[0] != "Lost category" {
		t.Fatalf("only the detector whose category is neither built-in nor yours: %v (%+v)", got, res)
	}
}

// Q1: a damaged copy kept aside is never hidden: Settings › Backups lists it, downloads
// it (with its WAL) and deletes it when asked.
func TestDatabaseCheck_DamagedCopyListedDownloadedDeleted(t *testing.T) {
	dir := t.TempDir()
	_, h, _ := setupTestRouterInDir(t, dir)
	name := "hops.db" + database.DamagedCopyPrefix + "2026-11-25_05-00-00"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+"-wal"), []byte("wal"), 0o600); err != nil {
		t.Fatal(err)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("GET", "/api/backups", nil, session, ""))
	var list struct {
		DamagedCopies []database.DamagedCopy `json:"damagedCopies"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.DamagedCopies) != 1 || list.DamagedCopies[0].Name != name || list.DamagedCopies[0].Size != int64(len("damaged")+len("wal")) {
		t.Fatalf("listed: %+v (%s)", list.DamagedCopies, w.Body.String())
	}
	// Junk can't be scrubbed: the plain download refuses (the page's cue to ask), and only ?raw=1 (after
	// the page's warning) gives it as it is (review M2).
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("GET", "/api/backups/damaged-copy?name="+name, nil, session, ""))
	if w.Code != http.StatusConflict {
		t.Fatalf("an unscrubbable copy must not download without the warning: %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("GET", "/api/backups/damaged-copy?name="+name+"&raw=1", nil, session, ""))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("download: %d %s", w.Code, w.Header())
	}
	// The one namer, with when the copy was kept (the time the page lists), in the HOPS time zone (owner 2026-12-05).
	if cd, want := w.Header().Get("Content-Disposition"), `attachment; filename="`+hopstime.DownloadName("damaged copy as it is", "zip",
		list.DamagedCopies[0].CreatedAt, true, "")+`"`; cd != want {
		t.Fatalf("Content-Disposition %q, want %q", cd, want)
	}
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(zr.File) != 2 {
		t.Fatalf("want the copy and its WAL in the download: %v", err)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("GET", "/api/backups/damaged-copy?name=../hops.db", nil, session, ""))
	if w.Code != http.StatusNotFound {
		t.Fatalf("a name outside the pattern: %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("DELETE", "/api/backups/damaged-copy?name="+name, nil, session, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	for _, f := range []string{name, name + "-wal"} {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Fatalf("%s not deleted", f)
		}
	}
}

// Review M3: the save that fixes the last problem clears its notice at once.
func TestDatabaseCheck_SaveThatFixesClearsNotice(t *testing.T) {
	r, h, db := setupTestRouterInDir(t, t.TempDir())
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	var dash, tile configdoc.Obj
	configdoc.Walk(doc, func(d, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if tile == nil && n["kind"] == "tile" && n["type"] != "note" && n["type"] != "sshScript" {
			dash, tile = d, n
		}
		return true
	})
	url := tile["url"]
	delete(tile, "url")
	raw, _ := json.Marshal(doc)
	if _, err := db.Exec("UPDATE config SET data = ? WHERE id = 1", string(raw)); err != nil {
		t.Fatal(err)
	}
	r.backupManager.RecordCheck(r.backupManager.CheckDatabase(context.Background(), db, false, database.CheckByButton))
	if !r.backupManager.HasDataProblems() {
		t.Fatal("setup: a tile with no address is a problem")
	}
	tile["url"] = url
	session, csrf := loginTestUserWithCSRF(t, h)
	body, _ := json.Marshal(map[string]any{"schema": 3, "dashboard": dash, "revision": dash["revision"], "layoutVersion": configdoc.LayoutVersion})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("PUT", "/api/dashboards/"+dash["id"].(string), strings.NewReader(string(body)), session, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	if r.backupManager.HasDataProblems() {
		t.Fatalf("the notice must go with the save that fixed it: %+v", r.backupManager.CheckStatus().Last)
	}
}

// Review M2: after a factory reset over a damaged database, the live keys and sign-ins
// are replaced, and the router's loaded keys dropped.
func TestRenewKeysAfterDamagedCopy(t *testing.T) {
	r, _, db := setupTestRouterInDir(t, t.TempDir())
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS server_secrets (name TEXT PRIMARY KEY, value BLOB NOT NULL)`,
		`INSERT INTO server_secrets (name, value) VALUES ('csrf_hmac', randomblob(32)), ('helper_update_hmac', randomblob(32))`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	r.csrfKey, r.helperKey = []byte("old"), []byte("old")
	r.renewKeysAfterDamagedCopy()
	var n int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM server_secrets) + (SELECT COUNT(*) FROM sessions)`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("keys and sign-ins must be gone: %d %v", n, err)
	}
	if r.csrfKey != nil || r.helperKey != nil {
		t.Fatal("the loaded keys must be dropped")
	}
}

// Re-review R2: a factory reset over a damaged database renews the keys and signs everyone
// out only once the reset has succeeded, and its answer says so; a refused reset changes nothing.
func damagedResetRig(t *testing.T) (*Router, http.Handler, *sql.DB, string, string) {
	t.Helper()
	dir := t.TempDir()
	r, h, db := setupTestRouterInDir(t, dir)
	// The file the damaged copy is taken from (the test database itself is in memory).
	if err := os.WriteFile(filepath.Join(dir, "hops.db"), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.backupManager.RecordCheck(database.CheckResult{Outcome: database.CheckDamaged, Physical: "damaged", Full: true,
		DamagedReason: "part of the database file can't be read correctly", CheckedAt: time.Now().UTC(), Count: 1,
		Findings: []database.CheckFinding{{Kind: database.FindingDamaged, Text: "X."}}})
	t.Cleanup(func() {
		r.backupManager.RecordCheck(database.CheckResult{Outcome: database.CheckOK, Physical: "sound", Full: true, DataChecked: true, CheckedAt: time.Now().UTC()})
	})
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS server_secrets (name TEXT PRIMARY KEY, value BLOB NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	if _, err := db.Exec(`INSERT OR REPLACE INTO server_secrets (name, value) VALUES ('helper_update_hmac', randomblob(32))`); err != nil {
		t.Fatal(err)
	}
	return r, h, db, session, csrf
}

func countKeysAndSignIns(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM server_secrets) + (SELECT COUNT(*) FROM sessions)`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFactoryResetOverDamaged_RenewsAfterSuccessAndSaysSo(t *testing.T) {
	_, h, db, session, csrf := damagedResetRig(t)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("POST", "/api/config/reset", nil, session, csrf))
	if w.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", w.Code, w.Body.String())
	}
	var ans map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &ans); err != nil {
		t.Fatal(err)
	}
	warn, _ := ans["resetWarning"].(string)
	if !strings.HasPrefix(warn, "Factory reset done. Everyone was signed out and HOPS made new secret keys, because the old database was damaged") ||
		!strings.Contains(warn, "Sign in again") || ans["dashboards"] == nil {
		t.Fatalf("the answer must carry the sample and the sign-out warning: %v", warn)
	}
	if n := countKeysAndSignIns(t, db); n != 0 {
		t.Fatalf("keys and sign-ins must be renewed after the reset: %d", n)
	}
}

func TestFactoryResetOverDamaged_RefusedChangesNothing(t *testing.T) {
	_, h, db, session, csrf := damagedResetRig(t)
	before := countKeysAndSignIns(t, db)
	if before == 0 {
		t.Fatal("setup: there must be keys and a sign-in")
	}
	// The reset itself fails (the layout can't be written).
	if _, err := db.Exec(`CREATE TRIGGER t169_no_reset BEFORE UPDATE ON config BEGIN SELECT RAISE(ABORT, 'test: no reset'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER t169_no_reset_ins BEFORE INSERT ON config BEGIN SELECT RAISE(ABORT, 'test: no reset'); END`); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("POST", "/api/config/reset", nil, session, csrf))
	if w.Code == http.StatusOK || !strings.Contains(w.Body.String(), "nothing was changed") {
		t.Fatalf("the reset must fail and say nothing was changed: %d %s", w.Code, w.Body.String())
	}
	if after := countKeysAndSignIns(t, db); after != before {
		t.Fatalf("a refused reset must change nothing (keys and sign-ins %d → %d)", before, after)
	}
}

// Owner (Task 172, "Same rule, always"): while the file can't be checked, a manual Create is
// made, and its answer and row say it was made without a check; the backup before a save is
// made too (never skipped), so the save carries no backup warning; the oldest automatic backup
// over the number goes.
func TestDatabaseCheck_CouldntCheck_BackupsMadeAndMarked(t *testing.T) {
	dir := t.TempDir()
	r, h, db := setupTestRouterInDir(t, dir)
	r.backupManager.SetRetention(func() database.RetentionPolicy { return database.RetentionPolicy{Count: 3} })
	if err := os.MkdirAll(filepath.Join(dir, "backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		p := filepath.Join(dir, "backups", fmt.Sprintf("hops-backup-2026-01-01_00-00-0%d_startup.db", i))
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		mt := time.Now().Add(-time.Hour).Add(time.Duration(i) * time.Second)
		os.Chtimes(p, mt, mt)
	}
	old := database.BackupCheckTimeout
	database.BackupCheckTimeout = time.Nanosecond
	t.Cleanup(func() { database.BackupCheckTimeout = old })
	session, csrf := loginTestUserWithCSRF(t, h)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("POST", "/api/backups", strings.NewReader(`{"reason":"manual"}`), session, csrf))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"unchecked":true`) {
		t.Fatalf("manual while HOPS can't check must be made, and say so: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("GET", "/api/backups", nil, session, ""))
	if !strings.Contains(w.Body.String(), `"unchecked":true`) {
		t.Fatalf("its row must say it: %s", w.Body.String())
	}
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	d := doc["dashboards"].([]any)[0].(configdoc.Obj)
	body, _ := json.Marshal(map[string]any{"schema": 3, "dashboard": d, "revision": d["revision"], "layoutVersion": configdoc.LayoutVersion})
	w = httptest.NewRecorder()
	h.ServeHTTP(w, authedRequest("PUT", "/api/dashboards/"+d["id"].(string), strings.NewReader(string(body)), session, csrf))
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "didn't make a backup") {
		t.Fatalf("the save goes ahead with its backup: %d %s", w.Code, w.Body.String())
	}
	// 3 unpinned kept (the oldest start-up one went), plus the pinned manual one (Task 187).
	if list, _ := r.backupManager.ListBackups(); len(list) != 4 {
		t.Fatalf("the oldest automatic backups over the number go, as always: %d", len(list))
	}
}

// Re-review 4, U1, after Task 187: a change to Number of backups kept counts the backups again
// at once; pinned backups don't count, so lowering it below them shows no notice.
func TestRetentionChange_CountsAgain(t *testing.T) {
	dir := t.TempDir()
	r, _, _ := setupTestRouterInDir(t, dir)
	if err := os.MkdirAll(filepath.Join(dir, "backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if err := os.WriteFile(filepath.Join(dir, "backups", fmt.Sprintf("hops-backup-2026-01-01_00-00-0%d_manual.db", i)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	over := func() *database.BackupProblem {
		for _, p := range r.backupManager.Problems() {
			if p.Kind == database.ProblemOverNumber {
				p := p
				return &p
			}
		}
		return nil
	}
	if _, err := r.settings.Set(context.Background(), settings.KeyBackupCount, "3"); err != nil {
		t.Fatal(err)
	}
	if p := over(); p != nil {
		t.Fatalf("pinned backups never fill the number: %+v", p)
	}
	if _, err := r.settings.Set(context.Background(), settings.KeyBackupCount, "10"); err != nil {
		t.Fatal(err)
	}
	if p := over(); p != nil {
		t.Fatalf("no notice after raising the number: %+v", p)
	}
}

// Review M1 (owner, 2026-11-21, Task 112): Check database names a background as a background, never "background
// picture".
func TestDBCheckBackgroundInAGoneCategorySaysBackground(t *testing.T) {
	var found []database.CheckFinding
	ck := &docCheck{emit: func(f database.CheckFinding) { found = append(found, f) }}
	ck.backgroundCategories(&BackgroundData{Images: []BackgroundImage{{Name: "Sky", URL: "/backgrounds/sky.jpg", Category: "gone"}}})
	want := `The background "Sky" is in a category that no longer exists. In Settings › Backgrounds, click Edit… on it ` +
		`and pick another category.`
	if len(found) != 1 || found[0].Text != want {
		t.Fatalf("%+v\nwant %q", found, want)
	}
}
