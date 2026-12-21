package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/converters"
)

// heimdallDatabaseWith is the real Heimdall 2.8.4 app.sqlite, changed by the SQL given (made here, never committed).
func heimdallDatabaseWith(t *testing.T, change string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "converters", "testdata", "heimdall", "heimdall-2.8.4-app.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "app.sqlite")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(change); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// databaseOf is a new SQLite file holding only the tables given.
func databaseOf(t *testing.T, schema string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "other.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Task 5.A6b (O6): every refusal of a file reads as one sentence after "Not imported:": a small letter after the
// colon (a name such as HOPS or Heimdall keeps its capital), "nothing was imported" said once (each refusal says it),
// and no "schema version". A HOPS export from a newer HOPS says so in the own format's words.
func TestImportRefusalsReadAsOneSentence(t *testing.T) {
	heimdall, err := os.ReadFile(filepath.Join("..", "converters", "testdata", "heimdall", "heimdall-2.8.4-app.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"PowerShell lines":            []byte("@'\ntitle: x\nservices: []\n'@\n"),
		"empty":                       []byte(" \n"),
		"zip archive":                 []byte("PK\x03\x04rest of a zip"),
		"compressed archive":          []byte("\x1f\x8b\x08rest of a gzip"),
		"HOPS backup database":        databaseOf(t, "CREATE TABLE config (id INTEGER); CREATE TABLE icon_categories (id INTEGER)"),
		"another database":            databaseOf(t, "CREATE TABLE notes (id INTEGER)"),
		"damaged database":            heimdall[:4096],
		"newer Heimdall database":     heimdallDatabaseWith(t, "ALTER TABLE items ADD COLUMN brand_new TEXT"),
		"Heimdall database, a view":   heimdallDatabaseWith(t, "CREATE VIEW v AS SELECT * FROM items"),
		"newer HOPS export (JSON)":    []byte(`{"format": "hops-export", "schemaVersion": 4, "exportType": "dashboards", "config": {"dashboards": []}}`),
		"newer HOPS export (YAML)":    []byte("format: hops-export\nschemaVersion: 4\nexportType: dashboards\nconfig:\n  dashboards: []\n"),
		"HOPS export with no version": []byte(`{"format": "hops-export", "exportType": "dashboards", "config": {"dashboards": []}}`),
		"HOPS export, an old version": []byte(`{"format": "hops-export", "schemaVersion": 1, "exportType": "dashboards", "config": {"dashboards": []}}`),
	}
	for name, data := range files {
		t.Run(name, func(t *testing.T) {
			body, ct := importBody(t, data)
			msg := importRefused(t, body, ct)
			oneSentence(t, msg)
			if strings.HasPrefix(name, "newer HOPS export") &&
				!strings.Contains(msg, "this file was made by a newer HOPS. Update this HOPS, then import the file again.") {
				t.Errorf("%q, want the own format's words for a newer HOPS", msg)
			}
		})
	}
	// A database HOPS couldn't read for a reason it doesn't know (no file makes this one on purpose).
	oneSentence(t, unreadableWords(&converters.UnreadableError{Format: "heimdall-sqlite", Err: errors.New("disk I/O error")}))
}

var afterColon = regexp.MustCompile(`Not imported: (\S+)`)

func oneSentence(t *testing.T, msg string) {
	t.Helper()
	if m := afterColon.FindStringSubmatch(msg); m == nil {
		t.Errorf("%q doesn't start with Not imported:", msg)
	} else if first := m[1]; first[:1] != strings.ToLower(first[:1]) && !regexp.MustCompile(`^(HOPS|Homer|Dashy|Heimdall)\b`).MatchString(first) {
		t.Errorf("a capital after the colon: %q", msg)
	}
	if n := strings.Count(strings.ToLower(msg), "nothing was imported"); n != 1 {
		t.Errorf("says nothing was imported %d times, want once: %q", n, msg)
	}
	if strings.Contains(msg, "schema") {
		t.Errorf("says schema: %q", msg)
	}
}

// Task 5.A6b (O6): a HOPS 2.2.1 tile that opened in a pop-up says what really happened: HOPS 3 has no pop-up, so it
// now opens in a new tab, and where to choose another way; never "a value HOPS doesn't know".
func TestImport221PopUpSaysWhatHappened(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "imports", "hops-2.2.1.json"))
	if err != nil {
		t.Fatal(err)
	}
	_, res, _ := importAsTheDialog(t, data)
	want := `the tile "In a pop-up" in the folder "Apps" opened in a pop-up, which HOPS 3 doesn't have, so it now opens ` +
		`in a new tab. To open it another way: open the dashboard, click the pencil in the top bar, then the tile's ` +
		`pencil, choose another way under When clicked, open, and click Save.`
	found := false
	for _, l := range importLines(res) {
		if strings.Contains(l, `"In a pop-up"`) && strings.Contains(l, "way of opening") {
			t.Errorf("the pop-up's line is still the general one: %s", l)
		}
		found = found || strings.Contains(l, want)
	}
	if !found {
		t.Errorf("no line says %q:\n%s", want, strings.Join(importLines(res), "\n"))
	}
}

// Two pop-up tiles named alike are said in one line, of each of them.
func TestImport221PopUpsNamedAlikeAreOneLine(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "imports", "hops-2.2.1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	group := srcMap(srcList(srcMap(srcList(srcMap(srcList(doc["dashboards"])[0])["tabs"])[0])["groups"])[0])
	entries := srcList(group["entries"])
	twin := map[string]any{}
	for k, v := range srcMap(entries[4]) {
		twin[k] = v
	}
	twin["id"], twin["order"] = "e5-twin", 99
	group["entries"] = append(entries, twin)
	file, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	_, res, _ := importAsTheDialog(t, file)
	want := `each of the 2 tiles named "In a pop-up" in the folder "Apps" opened in a pop-up, which HOPS 3 doesn't have, so ` +
		`each now opens in a new tab. To open them another way: open the dashboard, click the pencil in the top bar, then ` +
		`each tile's pencil, choose another way under When clicked, open, and click Save.`
	if all := strings.Join(importLines(res), "\n"); !strings.Contains(all, want) {
		t.Errorf("no line says %q:\n%s", want, all)
	}
}
