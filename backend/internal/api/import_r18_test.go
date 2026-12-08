package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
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

func TestImportTooBigEndsByWhichLimit(t *testing.T) {
	tags := make([]string, 101)
	for i := range tags {
		tags[i] = fmt.Sprintf("tag%d", i)
	}
	heimdall, _ := json.Marshal([]map[string]any{{"title": "Plex", "url": "https://plex.example", "tags": tags}})
	for _, c := range []struct {
		name string
		file []byte
		want string
	}{
		{"nested too deep", []byte(`{"dashboards":` + strings.Repeat("[", 65) + strings.Repeat("]", 65) + `}`),
			"Not imported: the file is more than HOPS can import: it is nested more than 64 levels deep. Nothing was imported. " + r18DepthNext},
		{"YAML nested too deep", []byte("a: " + strings.Repeat("[", 65) + strings.Repeat("]", 65) + "\n"),
			"Not imported: the file is more than HOPS can import: it is nested more than 64 levels deep, or one of its repeated parts (YAML aliases) refers to itself. Nothing was imported. " + r18DepthNext},
		{"Heimdall, an app in too many tags", heimdall,
			`Not imported: the file is more than HOPS can import: the app "Plex" is in 101 tags (HOPS takes at most 100 tags for one app). Nothing was imported. ` + r18AppTagsNext},
		{"Heimdall's database, too many apps and tags", heimdallAppSQLite(t, 20001, 0),
			"Not imported: the file is more than HOPS can import: it has more than 20,000 apps and tags. Nothing was imported. " + r18HeimdallRowsNext},
		{"Heimdall's database, apps in tags too many times", heimdallAppSQLite(t, 2, 80001),
			"Not imported: the file is more than HOPS can import: its apps are in tags more than 80,000 times. Nothing was imported. " + r18HeimdallTagLinksNext},
	} {
		router, _ := setupTestRouter(t)
		code, res := newClient(t, router).importFile(c.file)
		t.Logf("IMPORT refusal (%s): %v", c.name, res["error"])
		if code != 400 || res["error"] != c.want {
			t.Errorf("%s: got %d %v\nwant %q", c.name, code, res["error"], c.want)
		}
	}
}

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

// r18Problem is the check's own words for the half-step placement, as they go to the log.
const r18Problem = "placement.x is 1.5, want a whole number"

// halfStep puts the first thing on d's first tab half a step across.
func halfStep(d map[string]interface{}) {
	g := rootOf(d)["children"].([]interface{})[0].(map[string]interface{})
	g["placement"].(map[string]interface{})["x"] = 1.5
}

// R17-2, the editor's save.
func TestSaveRefusalOfHOPSsOwnCheckIsPlain(t *testing.T) {
	logs := logsTo(t)
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := storedDashJSON(t, db, "d1")
	d := v3Body(t, c, "d1")
	halfStep(d)
	code, resp := v3Put(c, "d1", d, 1)
	msg, _ := resp["error"].(string)
	t.Logf("SAVE refusal (HOPS's own check): %s", msg)
	const want = "Couldn't save the dashboard, nothing was changed: HOPS's own check found something in it that HOPS can't put right. This is a fault in HOPS, not something you did: reload the page and make the change again, and if it happens again, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue. Settings › Logs has the technical reason, until HOPS next restarts."
	if code != 400 || msg != want {
		t.Errorf("got %d %q\nwant %q", code, msg, want)
	}
	noDeveloperWords(t, "save", msg)
	loggedOnce(t, "save", logs, r18Problem)
	if strings.Contains(logs.String(), "component=editor") {
		t.Errorf("logged as the editor's:\n%s", logs.String())
	}
	if after := storedDashJSON(t, db, "d1"); after != before {
		t.Error("something was saved")
	}
}

// R17-2: a folder too small for what's in it is a refusal in plain words already, and is shown as it is.
func TestSaveRefusalInPlainWordsIsShownAsItIs(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	d := v3Body(t, c, "d1")
	g := rootOf(d)["children"].([]interface{})[0].(map[string]interface{})
	g["placement"] = map[string]interface{}{"x": 0, "y": 0, "w": 48, "h": 6}
	_, resp := v3Put(c, "d1", d, 1)
	msg, _ := resp["error"].(string)
	if !strings.HasPrefix(msg, `the folder "Group" on the "Tab" tab is too small for what's in it.`) {
		t.Errorf("got %q", msg)
	}
}

// R17-2, importing a HOPS file that HOPS's own check refuses.
func TestImportOwnFileRefusedByTheCheckIsPlain(t *testing.T) {
	src, sdb := setupTestRouter(t)
	seed(t, sdb)
	var env map[string]interface{}
	if err := json.Unmarshal(newClient(t, src).export(""), &env); err != nil {
		t.Fatal(err)
	}
	halfStep(env["config"].(map[string]interface{})["dashboards"].([]interface{})[0].(map[string]interface{}))
	file, _ := json.Marshal(env)

	logs := logsTo(t)
	router, db := setupTestRouter(t)
	before := storedDoc(t, db)
	code, res := newClient(t, router).importFile(file)
	msg, _ := res["error"].(string)
	t.Logf("IMPORT refusal (a HOPS file HOPS's own check refuses): %s", msg)
	const want = `Not imported: the dashboard "First" is damaged in this file: it has settings HOPS can't use, which HOPS itself never writes, so the file may have been changed by hand. Export the dashboard again from the HOPS it came from and import the new file. Settings › Logs has the technical reason, until HOPS next restarts. Nothing was imported.`
	if code != 400 || msg != want {
		t.Errorf("got %d %q\nwant %q", code, msg, want)
	}
	noDeveloperWords(t, "import", msg)
	if !strings.Contains(logs.String(), r18Problem) {
		t.Errorf("the problem isn't in the log:\n%s", logs.String())
	}
	if after := storedDoc(t, db); fmt.Sprint(after["dashboards"]) != fmt.Sprint(before["dashboards"]) {
		t.Error("something was imported")
	}
}

// R17-2, Settings › Database check: one sentence, the problems behind its Details and in the log.
func TestDatabaseCheckOfHOPSsOwnCheckIsPlain(t *testing.T) {
	logs := logsTo(t)
	r, _, db := setupTestRouterInDir(t, t.TempDir())
	seed(t, db)
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(doc)
	var m map[string]interface{}
	_ = json.Unmarshal(b, &m)
	d := m["dashboards"].([]interface{})[0].(map[string]interface{})
	halfStep(d)
	var found []database.CheckFinding
	ck := &docCheck{r: r, emit: func(f database.CheckFinding) { found = append(found, f) }, dataDir: r.config.DataDir,
		pictures: map[string]string{}, counts: &database.DataCounts{}}
	ck.dashboard(configdoc.Obj(m), configdoc.Obj(d))
	const want = "This dashboard couldn't be saved as it is now: HOPS's own check found something in it that HOPS can't put right, so any change you make to it will be refused. This is a fault in HOPS, not something you did: please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue. Settings › Logs has the technical reason, until HOPS next restarts."
	var got *database.CheckFinding
	for i := range found {
		if strings.Contains(found[i].Text, "couldn't be saved") {
			got = &found[i]
		}
	}
	if got == nil {
		t.Fatalf("no finding: %+v", found)
	}
	t.Logf("FINDING (a dashboard HOPS's own check refuses): %s", got.Text)
	if got.Text != want {
		t.Errorf("got %q\nwant %q", got.Text, want)
	}
	noDeveloperWords(t, "check", got.Text)
	loggedOnce(t, "check", logs, r18Problem)
	if strings.Contains(logs.String(), "component=editor") {
		t.Errorf("logged as the editor's:\n%s", logs.String())
	}
}

// R17-2, Discovery's check of a row's tile: a problem the tile dialog has no field for is HOPS's own fault; a problem
// with a field of the dialog is still named by that field (the admin can change it).
func TestDiscoveryRowCheckOfHOPSsOwnCheckIsPlain(t *testing.T) {
	logs := logsTo(t)
	tile := configdoc.Obj{"kind": "box", "type": "link", "url": "http://a.example.lan", "size": "medium"}
	got := rowTileProblem(tile)
	full := rowTileRefusal("Proxmox", "https://192.0.2.30:8006/", got).body["error"].(string)
	t.Logf("DISCOVERY refusal (HOPS's own check): %s", full)
	const want = `The settings for "Proxmox" at https://192.0.2.30:8006/ were refused: HOPS's own check found something in them that HOPS can't put right. This is a fault in HOPS, not something you did: please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue. Settings › Logs has the technical reason, until HOPS next restarts.`
	if full != want {
		t.Errorf("got %q\nwant %q", full, want)
	}
	if !strings.Contains(logs.String(), `kind is \"box\"`) {
		t.Errorf("the problem isn't in the log:\n%s", logs.String())
	}
	tile = configdoc.Obj{"kind": "tile", "type": "link", "url": "http://a.example.lan", "size": "huge"}
	if got := rowTileProblem(tile); !strings.HasPrefix(got, `Size is "huge"`) {
		t.Errorf("a field of the dialog: %q", got)
	} else if full := rowTileRefusal("Proxmox", "", got).body["error"].(string); !strings.HasSuffix(full, rowAddHint) {
		t.Errorf("a field of the dialog keeps its hint: %q", full)
	}
}

// R17-2, the import's check of every dashboard with the new ones added.
func TestImportMergeCheckIsPlain(t *testing.T) {
	logs := logsTo(t)
	err := &configdoc.VerifyError{Problems: []string{`duplicate id "t1" (tab[0] "Main" child[0] and tab[1] "Lab" child[2])`}}
	msg := mergeCheckRefusal(fmt.Errorf("wrapped: %w", err)).body["error"].(string)
	t.Logf("IMPORT refusal (the check of every dashboard with these added): %s", msg)
	const want = "Not imported: HOPS's own check of your dashboards with these added found something HOPS can't put right. This is a fault in HOPS, not in your file: please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue. Settings › Logs has the technical reason, until HOPS next restarts. Nothing was imported."
	if msg != want {
		t.Errorf("got %q\nwant %q", msg, want)
	}
	noDeveloperWords(t, "merge", msg)
	if !strings.Contains(logs.String(), `duplicate id`) {
		t.Errorf("the problem isn't in the log:\n%s", logs.String())
	}
}
