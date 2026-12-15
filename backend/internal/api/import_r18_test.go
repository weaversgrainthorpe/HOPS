package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Review 3.6c list r17.
// R17-1 (R29 4 + 7, tenet 12): a file refused as more than HOPS can import ends with what to do about THAT limit: a file
// nested too deep, a Heimdall app in too many tags and Heimdall's database each get their own true next step, chosen in
// one place; the size cases keep the one ending (import_r17_test.go).
// R17-2 (R29 1-7, R4): HOPS's own check's developer problems (ids, keys, JSON, "want …") never reach the reader: one
// plain sentence where they were shown, the problems in the log.

const (
	r18DepthNext            = "A dashboard file is never nested this deep, so this one may be damaged or not a dashboard file: check that you chose the right file, or export it again and import the new file."
	r18AppTagsNext          = "To bring it in, take that app out of the tags it doesn't need in Heimdall, then import Heimdall's file again."
	r18HeimdallRowsNext     = "To bring it in, delete the apps and tags you no longer use in Heimdall, then copy app.sqlite again and import the copy."
	r18HeimdallTagLinksNext = "To bring it in, take apps out of the tags they don't need in Heimdall, then copy app.sqlite again and import the copy."
)

// heimdallAppSQLite is Heimdall's app.sqlite (the 2.4.15 fixture) with apps more apps and links more app-in-tag rows.
func heimdallAppSQLite(t *testing.T, apps, links int) []byte {
	t.Helper()
	src, err := os.ReadFile("../converters/testdata/heimdall/heimdall-2.4.15-app.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "app.sqlite")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if apps > 0 {
		if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < ?)
			INSERT INTO items (title, url, pinned, type) SELECT 'App ' || i, 'https://a.example/' || i, 1, 0 FROM n`, apps); err != nil {
			t.Fatal(err)
		}
	}
	if links > 0 {
		if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < ?)
			INSERT INTO item_tag (item_id, tag_id) SELECT 1000000 + i, 0 FROM n`, links); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// logsTo sends the log to a buffer for the test's length.
func logsTo(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&b, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &b
}

// noDeveloperWords fails when what the reader gets has the check's own words in it.
func noDeveloperWords(t *testing.T, where, msg string) {
	t.Helper()
	for _, bad := range []string{"tab[", "child[", "want ", "placement", `{"`, "Invalid dashboard", "configdoc", "verification"} {
		if strings.Contains(msg, bad) {
			t.Errorf("%s: %q shows %q", where, msg, bad)
		}
	}
}

// halfStep puts the first thing on d's first tab (as wireOf read it) half a step across.
func halfStep(d map[string]interface{}) {
	firstTab(d)["items"].([]any)[0].(map[string]any)["placement"].(map[string]any)["x"] = 1.5
}

// R17-2, the editor's save. On the tables a place that isn't a whole number is a page HOPS couldn't read (b5f part
// 8 F5: nothing changed, reload), with the dashboard and the reason in the log.
func TestSaveRefusalOfHOPSsOwnCheckIsPlain(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	d := v3Body(t, c, "d1")
	halfStep(d)
	logs := problemLog(t)
	code, resp := v3Put(c, "d1", d, d["revision"])
	msg, _ := resp["error"].(string)
	t.Logf("SAVE refusal (HOPS's own check): %s", msg)
	const want = "Not saved: HOPS couldn't read what this page sent; reload the page and try again."
	refusedOnTables(t, "save", code, resp, logs, "d1", want, "dashboard save: unreadable dashboard", "placement.x")
	if strings.Contains(logs.String(), "component=editor") {
		t.Errorf("logged as the editor's:\n%s", logs.String())
	}
	assertNothingChanged(t, db, before, "a refused save")
}

// R17-2: a folder too small for what's in it is a refusal in plain words already, and is shown as it is (today's
// words: TestPut_UndersizedFolderBoxRefused).
func TestSaveRefusalInPlainWordsIsShownAsItIs(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := v3Body(t, c, "d1")
	wireItemOfKind(d, "folder")["placement"] = map[string]interface{}{"x": 0, "y": 0, "w": 48, "h": 6}
	_, resp := v3Put(c, "d1", d, d["revision"])
	if msg, _ := resp["error"].(string); msg != tooSmallText("Group", "Tab") {
		t.Errorf("got %q", msg)
	}
}

// R17-2, importing a HOPS file that HOPS's own check refuses (an export of this HOPS, with its first tile put half a
// step across): refused in plain words, the problem in the log, nothing imported.
func TestImportOwnFileRefusedByTheCheckIsPlain(t *testing.T) {
	src, _, _ := tablesInstall(t, "v2_basic.v31.json")
	var file map[string]any
	if err := json.Unmarshal(exportOf(t, src, "d1"), &file); err != nil {
		t.Fatal(err)
	}
	d := file["content"].(map[string]any)["dashboards"].([]any)[0].(map[string]any)
	d["tabs"].([]any)[0].(map[string]any)["items"].([]any)[0].(map[string]any)["placement"].(map[string]any)["x"] = 1.5
	b, _ := json.Marshal(file)

	logs := logsTo(t)
	_, router, db := tablesInstall(t, "v2_basic.v31.json")
	before := tablesDump(t, db)
	code, res := newClient(t, router).importFile(b)
	msg, _ := res["error"].(string)
	t.Logf("IMPORT refusal (a HOPS file HOPS's own check refuses): %s", msg)
	const want = `Not imported: the dashboard "Home" is damaged in this file: it has settings HOPS can't use, which HOPS itself never writes, so the file may have been changed by hand. Export the dashboard again from the HOPS it came from and import the new file. Settings › Logs has the technical reason, until HOPS next restarts. Nothing was imported.`
	if code != 400 || msg != want {
		t.Errorf("got %d %q\nwant %q", code, msg, want)
	}
	noDeveloperWords(t, "import", msg)
	// Where in the dashboard, in the log the refusal points to (the file's own reading of it, on the tables).
	if l := logs.String(); !strings.Contains(l, "placement.x") || !strings.Contains(l, "1.5") {
		t.Errorf("the problem isn't in the log:\n%s", l)
	}
	if tablesDump(t, db) != before {
		t.Error("something was imported")
	}
}
