package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Review 3.6c list r18.
// R18-1 (R29 7, R5, tenet 12): every "please report it" says where: About HOPS (the ⓘ in the top bar) › Report issue.
// R18-2 (R29 4 + 7, R27): Discovery's fault sentence ends with no "change it" when nothing the admin can change caused it.
// R18-3 (R2, R29 4): HOPS's own check's problems are logged exactly once for each refusal.
// R18-4 (R29 2, 3, 7): the restore and upload refusals in plain words with a next step.
// R18-5 (R29 4, R27): HOPS's own conversion of a HOPS 2 file failing its check is HOPS's fault, never the file's.
// R18-6 (no internal id reaches a reader): the three old-document places say one plain sentence.

const r19Where = "About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue"

// loggedOnce fails unless problem is in the log exactly once.
func loggedOnce(t *testing.T, what string, logs *bytes.Buffer, problem string) {
	t.Helper()
	if n := strings.Count(logs.String(), problem); n != 1 {
		t.Errorf("%s: %q is in the log %d times, want once:\n%s", what, problem, n, logs.String())
	}
}

// faultLogged fails unless the answer is a 400 with HOPS's own check's fault sentence (fault), with no developer words,
// and the problem (want, as the log writes it) is in the log since it was last reset: the tests that once found an id in
// the refusal find it in the log (review 3.6c list r18, R18-6).
func faultLogged(t *testing.T, what string, code int, resp map[string]interface{}, fault string, logs *bytes.Buffer, want string) {
	t.Helper()
	msg, _ := resp["error"].(string)
	if code != 400 || msg != fault {
		t.Errorf("%s: got %d %q\nwant %q", what, code, msg, fault)
	}
	noDeveloperWords(t, what, msg)
	if !strings.Contains(logs.String(), want) {
		t.Errorf("%s: the log doesn't have %q:\n%s", what, want, logs.String())
	}
	logs.Reset()
}

// halfStepStored stores d1 with its first thing half a step across (as HOPS never writes it).
func halfStepStored(t *testing.T, db *sql.DB) {
	t.Helper()
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	d := storedDashboards(doc)["d1"]
	g := d["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj)
	g["placement"].(configdoc.Obj)["x"] = 1.5
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
}

// R18-4 + R18-3: a restore of a backup whose dashboards fail HOPS's own check.
func TestRestoreRefusalOfHOPSsOwnCheckSaysWhatNext(t *testing.T) {
	router, db := setupTestRouter(t)
	seed(t, db)
	c := newClient(t, router)
	dir, _, name := backupsOf(t, c)
	raw := plainBackupBytes(t, filepath.Join(dir, name))
	crafted := "hops-backup-2026-01-01_00-00-00_manual.db"
	if err := os.WriteFile(filepath.Join(dir, crafted), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	markPartial(t, filepath.Join(dir, crafted))
	before := storedDocJSON(t, db)
	logs := logsTo(t)
	code, resp := c.do("POST", "/api/backups/"+crafted, restoreBody)
	msg, _ := resp["error"].(string)
	t.Logf("RESTORE refusal (HOPS's own check): %s", msg)
	const want = "This backup can't be restored (its dashboards don't pass HOPS's own check), so nothing was restored. Choose another backup to restore, and please report this one in " + r19Where + ". Settings › Logs has the technical reason, until HOPS next restarts."
	if code != http.StatusUnprocessableEntity || msg != want {
		t.Errorf("got %d %q\nwant %q", code, msg, want)
	}
	noDeveloperWords(t, "restore", msg)
	for _, bad := range []string{`"d1"`, `"x"`, "partial"} {
		if strings.Contains(msg, bad) {
			t.Errorf("the refusal shows %q", bad)
		}
	}
	loggedOnce(t, "restore", logs, "marked partial")
	if storedDocJSON(t, db) != before {
		t.Error("something was restored")
	}
}

// markPartial marks the backup database at path's only dashboard as an index entry (HOPS's own check refuses it).
func markPartial(t *testing.T, path string) {
	t.Helper()
	cdb, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer cdb.Close()
	if _, err := cdb.Exec(`UPDATE config SET data = '{"schemaVersion":3,"dashboards":[{"id":"x","path":"/x","partial":true}]}' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
}

// R18-4 + R18-3: an uploaded backup whose dashboards fail HOPS's own check.
func TestUploadRefusalOfHOPSsOwnCheckSaysWhatNext(t *testing.T) {
	router, db := setupTestRouter(t)
	seed(t, db)
	c := newClient(t, router)
	dir, _, name := backupsOf(t, c)
	path := filepath.Join(t.TempDir(), "mine.db")
	if err := os.WriteFile(path, plainBackupBytes(t, filepath.Join(dir, name)), 0o600); err != nil {
		t.Fatal(err)
	}
	markPartial(t, path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	n := backupCount(t, c)
	logs := logsTo(t)
	body, ct := backupMultipart(t, "mine.db", data)
	w := c.rawReq("POST", "/api/backups/upload", body, ct)
	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	msg, _ := resp["error"].(string)
	t.Logf("UPLOAD refusal (HOPS's own check): %s", msg)
	const want = "This file can't be used as a backup: its dashboards don't pass HOPS's own check. Nothing was stored. Please report it in " + r19Where + ". Settings › Logs has the technical reason, until HOPS next restarts."
	if w.Code != http.StatusUnprocessableEntity || msg != want {
		t.Errorf("got %d %q\nwant %q", w.Code, msg, want)
	}
	noDeveloperWords(t, "upload", msg)
	loggedOnce(t, "upload", logs, "marked partial")
	if backupCount(t, c) != n {
		t.Error("something was stored")
	}
}

// r19Fault is a problem of HOPS's own check that no field of the tile dialog holds.
func r19Fault(configdoc.Obj) error {
	return &configdoc.VerifyError{Problems: []string{`tile "Proxmox" ("` + rowCheckID + `"): kind is "box", want "tile"`}}
}

const r19DiscoveryFault = `The settings for "Proxmox" at https://192.0.2.30:8006/ were refused: HOPS's own check found something in them that HOPS can't put right. This is a fault in HOPS, not something you did: please report it in ` + r19Where + `. Settings › Logs has the technical reason, until HOPS next restarts.`

// R18-2: Edit… › Save on a Discovery row, and Add, with a fault in HOPS: no "change it"; a field problem keeps its hint.
func TestDiscoveryFaultHasNoChangeIt(t *testing.T) {
	rowCheckForTest = r19Fault
	t.Cleanup(func() { rowCheckForTest = nil })
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	scanID, rid := seedScan(t, db)
	ov := map[string]any{"name": "Proxmox", "url": "https://192.0.2.30:8006/"}
	logs := logsTo(t)
	code, resp := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+rid, map[string]any{"curateState": "selected", "overrides": ov})
	msg, _ := resp["error"].(string)
	t.Logf("DISCOVERY refusal at Save (HOPS's own check): %s", msg)
	if code != 400 || msg != r19DiscoveryFault {
		t.Errorf("Save: got %d %q\nwant %q", code, msg, r19DiscoveryFault)
	}
	loggedOnce(t, "Save", logs, `kind is \"box\"`)

	// Add, the row saved with those settings first.
	rowCheckForTest = nil
	if code, resp := c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+rid, map[string]any{"curateState": "selected", "overrides": ov}); code != 200 {
		t.Fatalf("saving the row: %d %v", code, resp)
	}
	rowCheckForTest = r19Fault
	before := storedDashJSON(t, db, "d1")
	code, resp = c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(rid))
	msg, _ = resp["error"].(string)
	if code != 400 || msg != r19DiscoveryFault {
		t.Errorf("Add: got %d %q\nwant %q", code, msg, r19DiscoveryFault)
	}
	if storedDashJSON(t, db, "d1") != before {
		t.Error("Add: a tile was added")
	}

	// A field of the dialog: the admin can change it, so each place keeps its hint.
	rowCheckForTest = nil
	code, resp = c.do("PATCH", "/api/discovery/scans/"+scanID+"/results/"+rid, map[string]any{"curateState": "selected", "overrides": map[string]any{"size": "huge"}})
	msg, _ = resp["error"].(string)
	if code != 400 || !strings.HasPrefix(msg, `The settings for "Thing" at http://10.0.0.5 were refused: Size is "huge"`) || !strings.HasSuffix(msg, " Change it and click Save.") {
		t.Errorf("a field at Save: got %d %q", code, msg)
	}
}

// R18-5: HOPS's own conversion of a HOPS 2 file failing its check is HOPS's fault.
func TestHOPS2ConversionCheckFailureIsHOPSsFault(t *testing.T) {
	importMigrationCheckForTest = func(_, _ configdoc.Obj) error {
		return &configdoc.VerifyError{Problems: []string{`tab "Main" ("t1"): folder count 3, want 4`}}
	}
	t.Cleanup(func() { importMigrationCheckForTest = nil })
	data, err := os.ReadFile("../configdoc/testdata/real_sample.json")
	if err != nil {
		t.Fatal(err)
	}
	router, db := setupTestRouter(t)
	before := storedDocJSON(t, db)
	logs := logsTo(t)
	code, res := newClient(t, router).importFile(data)
	msg, _ := res["error"].(string)
	t.Logf("IMPORT refusal (HOPS's own conversion of a HOPS 2 file fails its check): %s", msg)
	const want = `Not imported: the dashboard "Sample (Imported)" didn't come through unchanged: HOPS's own check of the converted dashboard found a problem HOPS can't put right. This is a fault in HOPS, not in your file: please report it in ` + r19Where + `. Settings › Logs has the technical reason, until HOPS next restarts. Nothing was imported.`
	if code != 400 || msg != want {
		t.Errorf("got %d %q\nwant %q", code, msg, want)
	}
	loggedOnce(t, "import", logs, "folder count 3")
	if storedDocJSON(t, db) != before {
		t.Error("something was imported")
	}
}

// R18-6 + R18-3: the one write path's check of every id (computeDoc).
func TestOldDocumentSaveFaultIsPlain(t *testing.T) {
	r, _, db := setupTestRouterInDir(t, t.TempDir())
	seed(t, db)
	before := storedDocJSON(t, db)
	logs := logsTo(t)
	w := httptest.NewRecorder()
	r.updateDocTx(w, loadErr, func(stored configdoc.Obj) (configdoc.Obj, interface{}, error) {
		list := stored["dashboards"].([]any)
		stored["dashboards"] = append(list, list[0]) // the same ids twice
		return stored, map[string]interface{}{}, nil
	}, nil, nil)
	var resp map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	msg, _ := resp["error"].(string)
	t.Logf("SAVE refusal (the old document, HOPS's own check of every id): %s", msg)
	const want = "Couldn't save the change, nothing was changed: HOPS's own check found something in your dashboards that HOPS can't put right. This is a fault in HOPS, not something you did: reload the page and try again, and if it happens again, please report it in " + r19Where + ". Settings › Logs has the technical reason, until HOPS next restarts."
	if w.Code != 400 || msg != want {
		t.Errorf("got %d %q\nwant %q", w.Code, msg, want)
	}
	noDeveloperWords(t, "save", msg)
	loggedOnce(t, "save", logs, `(at dashboard[0] and dashboard[1])`)
	if storedDocJSON(t, db) != before {
		t.Error("something was saved")
	}
}

// R18-6 + R18-3: Duplicate of a dashboard whose copy fails HOPS's own check.
func TestDuplicateFaultIsPlain(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	halfStepStored(t, db)
	before := storedDocJSON(t, db)
	logs := logsTo(t)
	code, resp := c.do("POST", "/api/dashboards/d1/duplicate", nil)
	msg, _ := resp["error"].(string)
	t.Logf("DUPLICATE refusal (HOPS's own check): %s", msg)
	const want = "Not duplicated: HOPS's own check found something in the copy that HOPS can't put right, so no copy was made. This is a fault in HOPS, not something you did: please report it in " + r19Where + ". Settings › Logs has the technical reason, until HOPS next restarts."
	if code != 400 || msg != want {
		t.Errorf("got %d %q\nwant %q", code, msg, want)
	}
	noDeveloperWords(t, "duplicate", msg)
	loggedOnce(t, "duplicate", logs, r18Problem)
	if storedDocJSON(t, db) != before {
		t.Error("a copy was made")
	}
}

// R18-6 + R18-3: Discovery's Add to a dashboard that, with the tiles, fails HOPS's own check.
func TestAddTilesFaultIsPlain(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	halfStepStored(t, db)
	scanID, rid := seedScan(t, db)
	before := storedDocJSON(t, db)
	logs := logsTo(t)
	code, resp := c.do("POST", "/api/discovery/scans/"+scanID+"/promote", promoteBody(rid))
	msg, _ := resp["error"].(string)
	t.Logf("DISCOVERY refusal, adding the tiles (HOPS's own check): %s", msg)
	const want = "Adding the tiles stopped, nothing was added: HOPS's own check found something in the dashboard with these tiles that HOPS can't put right. This is a fault in HOPS, not something you did: please report it in " + r19Where + ". Settings › Logs has the technical reason, until HOPS next restarts."
	if code != 400 || msg != want {
		t.Errorf("got %d %q\nwant %q", code, msg, want)
	}
	noDeveloperWords(t, "add tiles", msg)
	loggedOnce(t, "add tiles", logs, r18Problem)
	if storedDocJSON(t, db) != before {
		t.Error("something was added")
	}
}

// R18-1: Factory reset refused for a damaged Sample says where to report it.
func TestFactoryResetSampleRefusalSaysWhere(t *testing.T) {
	got := factoryResetSampleRefusal
	t.Logf("FACTORY RESET refusal (the Sample fails HOPS's own check): %s", got)
	const want = "Factory reset didn't run (nothing was changed): HOPS's starting Sample dashboard is damaged in this version. Please report it in " + r19Where + ", with what Settings › Logs shows (until HOPS next restarts)."
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// R18-1: the icon sets' notices say where to report, in the one wording.
func TestIconSetNoticesSayWhereToReport(t *testing.T) {
	r, _, _ := setupTestRouterInDir(t, t.TempDir())
	r.iconSetsBad.add("mdi")
	r.iconSetsBad.mu.Lock()
	r.iconSetsBad.cats = true
	r.iconSetsBad.mu.Unlock()
	for _, n := range []func() (notice, bool){r.iconSetsNotice, r.iconSetCategoriesNotice} {
		got, ok := n()
		t.Logf("NOTICE (an icon set can't be read): %s", got.Text)
		if !ok || !strings.HasSuffix(got.Text, "if that doesn't fix it, please report it in "+r19Where+". Settings › Logs has the technical reason, until HOPS next restarts.") {
			t.Errorf("got %v %q", ok, got.Text)
		}
	}
}
