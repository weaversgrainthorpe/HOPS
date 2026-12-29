package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/store"

	"gopkg.in/yaml.v3"
)

// Phase 3.9 b12b: the old import's choice checks (import_choices_test.go, on the old copy) that nothing on the tables
// checked yet, run on the tables.

// exportAllOf is the export file of every dashboard on r, as the tables make it, decoded for a test to change.
func exportAllOf(t *testing.T, r *Router) map[string]any {
	t.Helper()
	ex, err := store.ExportFile(t.Context(), r.storeDB, r.pictureStore(), store.ExportScope{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(ex.File)
	var f map[string]any
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func fileBytes(t *testing.T, f map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fileDashboards is f's dashboards.
func fileDashboards(f map[string]any) []any { d, _ := fileContent(f)["dashboards"].([]any); return d }

// fileContent is the lists of an export of this HOPS (decoded): its "content".
func fileContent(f map[string]any) map[string]any { c, _ := f["content"].(map[string]any); return c }

// One dashboard here replaced twice by one file is refused, nothing changes and no backup is kept (was
// TestImport_TwoReplacesOfOneDashboardRefused and the double-Replace case of TestImport_RefusedChoicesTakeNoBackup).
func TestImportTablesTwoReplacesOfOneDashboardRefused(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	var f map[string]any
	if err := json.Unmarshal(exportOf(t, r, "d1"), &f); err != nil {
		t.Fatal(err)
	}
	ds := fileDashboards(f)
	var dup any
	_ = json.Unmarshal(fileBytes(t, ds[0].(map[string]any)), &dup)
	fileContent(f)["dashboards"] = append(ds, dup)
	before, backups := tablesDump(t, db), backupsMade(t, r)
	code, resp := chooseTables(t, c, fileBytes(t, f), "replace", "replace")
	if code != http.StatusBadRequest || !strings.Contains(errText(resp), "both replace") {
		t.Errorf("double Replace: %d %v, want 400 saying both replace", code, resp)
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a refused import changed something or kept its backup")
	}
}

// The choices must match the file: one for each dashboard, each one HOPS knows, sent with the clashes the admin saw;
// the count is said from the reader's side with what to do (was TestImport_ChoicesMustMatchTheClashes).
func TestImportTablesChoicesMustMatchTheFile(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	file := exportOf(t, r, "d1")
	before, backups := tablesDump(t, db), backupsMade(t, r)
	// Counted words from the reader's side, and what to do (review 3.6c list r4, R4-4).
	const mismatch = "Couldn't import the file, nothing was changed: the choices don't match the file, which has 1 " +
		"dashboard. Click Cancel, then on Settings › Dashboards click Import, choose the file and make your choices again."
	for _, tc := range []struct {
		fields map[string]string
		code   int
		says   string
	}{
		{choicesField(), 400, mismatch},
		{choicesField("keep", "keep"), 400, mismatch},
		{choicesField("merge"), 400, "merge"},
		{map[string]string{"choices": "{"}, 400, "HOPS couldn't read your choices. Nothing was imported."},
		{map[string]string{"choices": `["keep"]`}, 400, mismatch}, // the clashes the admin saw are required
		{map[string]string{"choices": `["keep"]`, "targets": `[]`}, 400, mismatch},
		{map[string]string{"choices": `["keep"]`, "targets": `["someone-else"]`}, 409, "isn't the one it was when the file was checked"},
	} {
		code, resp := c.importFileWith(file, tc.fields)
		if code != tc.code || !strings.Contains(errText(resp), tc.says) {
			t.Errorf("%v: %d %v, want %d naming %q", tc.fields, code, resp, tc.code, tc.says)
		}
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a refused import changed something or kept its backup")
	}
}

// A file with one bad dashboard imports nothing, not even its good ones, and names the bad one (was
// TestImport_MultiWithOneInvalidImportsNothing).
func TestImportTablesOneBadDashboardImportsNothing(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	before := tablesDump(t, db)
	names := indexNames(t, r)
	keeps := func(n int) string {
		cs := make([]string, n)
		for i := range cs {
			cs[i] = "keep"
		}
		b, _ := json.Marshal(cs)
		return string(b)
	}

	// A list entry that is not a dashboard refuses the whole file.
	f := exportAllOf(t, r)
	fileContent(f)["dashboards"] = append(fileDashboards(f), "not a dashboard")
	code, resp := c.importFileWith(fileBytes(t, f), map[string]string{"preview": "true"})
	if code != http.StatusBadRequest {
		t.Errorf("non-dashboard entry: %d %v, want 400", code, resp)
	}
	code, resp = c.importFileWith(fileBytes(t, f), map[string]string{"choices": keeps(len(names) + 1)})
	if code != http.StatusBadRequest {
		t.Errorf("non-dashboard entry, import: %d %v, want 400", code, resp)
	}

	if tablesDump(t, db) != before {
		t.Fatal("a refused import changed the tables")
	}
	// Phase 3.9 b14 (3): a name longer than a save allows (a dashboard the upgrade kept so, then exported) is kept
	// whole and listed, in the preview and the result, as an older file's is: never a refusal of the file.
	// Each case on its own fresh install, in a fixed order: one case's import must not decide the other's numbers.
	for _, tc := range []struct {
		what string
		edit func(f map[string]any) string
	}{
		{"the dashboard", func(f map[string]any) string {
			long := strings.Repeat("x", MaxDashboardNameRunes+1)
			fileDashboards(f)[len(names)-1].(map[string]any)["name"] = long
			return long
		}},
		{"the tab", func(f map[string]any) string {
			long := strings.Repeat("t", MaxDashboardNameRunes+1)
			fileDashboards(f)[0].(map[string]any)["tabs"].([]any)[0].(map[string]any)["name"] = long
			return long
		}},
	} {
		what := tc.what
		r, h, db := tablesInstall(t, "v2_basic.v31.json")
		c := newClient(t, h)
		f := exportAllOf(t, r)
		long := tc.edit(f)
		code, resp := c.importFileWith(fileBytes(t, f), map[string]string{"preview": "true"})
		if code != http.StatusOK || !strings.Contains(fmt.Sprint(resp["notCarried"]), "the import keeps it as it is") {
			t.Errorf("%s: preview %d %v, want the line saying the import keeps it", what, code, resp["notCarried"])
		}
		code, resp = c.importFileWith(fileBytes(t, f), nil)
		if code != http.StatusOK || !strings.Contains(fmt.Sprint(resp), "it was kept as it was") {
			t.Errorf("%s: import %d %v, want it kept and listed", what, code, resp)
		}
		// Its address is taken here, so the clash rule numbers it: the whole name, then its number.
		if n := countRows(t, db, `SELECT count(*) FROM dashboards WHERE name IN (?, ?)`, long, long+" (2)") +
			countRows(t, db, `SELECT count(*) FROM tabs WHERE name = ?`, long); n != 1 {
			t.Errorf("%s: %d kept the whole name, want 1", what, n)
		}
	}
}

// Keep both numbers the copy past every name here and every name the file's Adds take, whatever their order in the
// file (was TestImport_KeepBothNumberIgnoresFileOrder).
func TestImportTablesKeepBothNumberIgnoresFileOrder(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	var f map[string]any
	if err := json.Unmarshal(exportOf(t, r, "d1"), &f); err != nil {
		t.Fatal(err)
	}
	home := fileDashboards(f)[0].(map[string]any)
	var two map[string]any
	_ = json.Unmarshal(fileBytes(t, home), &two)
	two["name"], two["path"] = "Home (2)", "/home-2"
	fileContent(f)["dashboards"] = []any{home, two} // Home (Keep both) first, then an Add of "Home (2)"
	code, resp := chooseTables(t, c, fileBytes(t, f), "keep", "add")
	if code != http.StatusOK {
		t.Fatalf("import: %d %v", code, resp)
	}
	counts := map[string]int{}
	for _, n := range indexNames(t, r) {
		counts[n]++
	}
	if counts["Home (2)"] != 1 || counts["Home (3)"] != 1 {
		t.Errorf("names %v, want one Home (2) (added) and one Home (3) (kept both)", counts)
	}
}

// A Replace keeps the id of the dashboard it replaces even when the file's Add carries that id (was
// TestImport_ReplaceKeepsItsIDAgainstAnEarlierAdd).
func TestImportTablesReplaceKeepsItsIDAgainstAnAdd(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	var f map[string]any
	if err := json.Unmarshal(exportOf(t, r, "d1"), &f); err != nil {
		t.Fatal(err)
	}
	home := fileDashboards(f)[0].(map[string]any)
	var added map[string]any
	_ = json.Unmarshal(fileBytes(t, home), &added)
	added["name"], added["path"] = "Elsewhere", "/elsewhere" // the same id as Home in the file, no clash: Add
	fileContent(f)["dashboards"] = []any{added, home}        // then Home: Replace
	code, resp := chooseTables(t, c, fileBytes(t, f), "add", "replace")
	if code != http.StatusOK {
		t.Fatalf("import: %d %v", code, resp)
	}
	index, err := store.Index(t.Context(), r.storeDB)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	seen := map[string]bool{}
	for _, e := range index {
		ids[e.Name] = e.ID
		if seen[e.ID] {
			t.Errorf("id %q used twice", e.ID)
		}
		seen[e.ID] = true
	}
	if ids["Home"] != "d1" {
		t.Errorf("Replace lost its id: Home is %q, want d1", ids["Home"])
	}
	if ids["Elsewhere"] == "" || ids["Elsewhere"] == "d1" {
		t.Errorf("the Add must get another id: %q", ids["Elsewhere"])
	}
}

// Phase 3.9 b13f (5): a Keep both whose "(2)" would grow the name past the limit is kept, never refused: the file's part
// loses letters from its end so the number fits (store.NameFitting, as Duplicate and Save as a new dashboard do;
// store.TestImportKeepBothNameLimit checks the words), and the dashboard here is untouched.
func TestImportTablesKeepBothLongNameFits(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	long := strings.Repeat("x", MaxDashboardNameRunes-1)
	if _, err := db.Exec(`UPDATE dashboards SET name = ? WHERE id = 'd1'`, long); err != nil {
		t.Fatal(err)
	}
	file := exportOf(t, r, "d1")
	code, resp := chooseTables(t, c, file, "keep")
	if code != http.StatusOK {
		t.Fatalf("keep both: %d %v, want 200", code, resp)
	}
	want := strings.Repeat("x", MaxDashboardNameRunes-4) + " (2)"
	if names := indexNames(t, r); !slices.Contains(names, want) || !slices.Contains(names, long) {
		t.Fatalf("dashboards %q, want %q kept beside the copy %q", names, long, want)
	}
}

// A backup, an archive and an export of something other than dashboards are refused, saying what the file is (was
// TestImport_RefusesWhatIsNotADashboardExport and the YAML half of TestImport_YAMLExportTypeAndEmptyExportAll).
func TestImportTablesRefusesWhatIsNotADashboardExport(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	before, backups := tablesDump(t, db), backupsMade(t, r)
	// The tables read an export's dashboards, whatever kind of export it says it is: one with none is refused as
	// such (the old import named the kind instead), in the one wording for a file with no dashboards (review 3.6c lists
	// r11, R11-7; r12, R12-8; b12k).
	const none = "Not imported: HOPS found no dashboards in this file. Choose a HOPS export, or a Homer, Dashy or Heimdall file, and import that."
	for _, tc := range []struct {
		name string
		file []byte
		says string
	}{
		{"archive", append([]byte{0x1f, 0x8b, 0x08}, make([]byte, 50)...), "a compressed archive, such as a HOPS backup " +
			"download, not a dashboard export. Restore a backup in Settings › Backups."},
		{"json icons", []byte(`{"format":"hops-export","schemaVersion":3,"exportType":"icons","config":{"dashboards":[]}}`), none},
		{"yaml icons", []byte("format: hops-export\nschemaVersion: 3\nexportType: icons\nconfig:\n  dashboards: []\n"), none},
	} {
		for _, fields := range []map[string]string{{"preview": "true"}, nil} {
			if code, resp := c.importFileWith(tc.file, fields); code != http.StatusBadRequest || !strings.Contains(errText(resp), tc.says) {
				t.Errorf("%s %v: %d %v, want 400 saying %q", tc.name, fields, code, resp, tc.says)
			}
		}
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a refused import changed something or kept its backup")
	}
}

// A YAML export whose aliases would grow it past the limit is refused before it is read in full, and nothing changes
// (was TestImport_YAMLExportAliasExpansionRefused).
func TestImportTablesYAMLAliasExpansionRefused(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	var tiles []any
	for i := 0; i < 12; i++ {
		tiles = append(tiles, map[string]any{"kind": "tile", "id": fmt.Sprintf("aliased%d", i), "name": fmt.Sprintf("T%d", i),
			"url": "https://a.example", "description": "ALIASREF", "placement": map[string]any{"x": 0, "y": 4 * i, "w": 4, "h": 4}})
	}
	env := map[string]any{"format": "hops-export", "schemaVersion": 3, "layoutVersion": 3, "exportType": "dashboards",
		"config": map[string]any{"dashboards": []any{map[string]any{"id": "a1", "name": "Aliased", "path": "/aliased",
			"tabs": []any{map[string]any{"id": "t1", "name": "Main", "root": map[string]any{"kind": "folder", "id": "r1",
				"children": tiles}}}}}}}
	y, err := yaml.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	file := strings.Replace(string(y), "ALIASREF", `&s "`+strings.Repeat("x", 3750<<10)+`"`, 1)
	file = strings.ReplaceAll(file, "ALIASREF", "*s")
	before, backups := tablesDump(t, db), backupsMade(t, r)
	for _, fields := range []map[string]string{{"preview": "true"}, nil} {
		if code, resp := c.importFileWith([]byte(file), fields); code != http.StatusBadRequest || !strings.Contains(errText(resp), "aliases") {
			t.Errorf("aliased YAML export %v: %d %v", fields, code, resp)
		}
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a refused import changed something or kept its backup")
	}
}

// A 3.x export of 9 MB of '<' and no dashboards is refused without the server's memory growing past the limit, in
// YAML and JSON (was TestImport_V3ExportOfAngleBracketsBounded; the reviewer's shape).
func TestImportTablesV3ExportOfAngleBracketsBounded(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	const limit = 200 << 20
	t.Run("yaml", func(t *testing.T) {
		line := "    - '" + strings.Repeat("<", 4000) + "'\n"
		var y strings.Builder
		y.WriteString("format: hops-export\nschemaVersion: 3\nlayoutVersion: 3\nexportType: dashboards\nconfig:\n  junk:\n")
		for i := 0; i < 2500; i++ {
			y.WriteString(line)
		}
		file := []byte(y.String())
		y.Reset()
		code, resp, grew := importMeasured(t, c, file)
		if code != http.StatusBadRequest {
			t.Errorf("a YAML export with no dashboards: %d %v", code, resp)
		}
		if grew > limit*raceMemory {
			t.Errorf("peak memory grew by %d MB for a %d MB file (limit %d MB)", grew>>20, len(file)>>20, limit*raceMemory>>20)
		}
	})
	t.Run("json", func(t *testing.T) {
		junk := make([]string, 2500)
		for i := range junk {
			junk[i] = strings.Repeat("<", 4000)
		}
		var fb bytes.Buffer
		enc := json.NewEncoder(&fb)
		enc.SetEscapeHTML(false) // raw '<', one byte each, as a hostile file would have
		if err := enc.Encode(map[string]any{"format": "hops-export", "schemaVersion": 3, "layoutVersion": 3,
			"exportType": "dashboards", "config": map[string]any{"junk": junk}}); err != nil {
			t.Fatal(err)
		}
		junk = nil
		file := fb.Bytes()
		code, resp, grew := importMeasured(t, c, file)
		if code != http.StatusBadRequest {
			t.Errorf("a JSON export with no dashboards: %d %v", code, resp)
		}
		if grew > limit {
			t.Errorf("peak memory grew by %d MB for a %d MB file (limit %d MB)", grew>>20, len(file)>>20, limit>>20)
		}
	})
}

// renameIDs gives every id in x the suffix (a copy of a dashboard with ids of its own).
func renameIDs(x any, suffix string) {
	switch v := x.(type) {
	case map[string]any:
		for k, e := range v {
			if id, ok := e.(string); ok && k == "id" {
				v[k] = id + suffix
				continue
			}
			renameIDs(e, suffix)
		}
	case []any:
		for _, e := range v {
			renameIDs(e, suffix)
		}
	}
}

// A skipped dashboard's pictures are left alone, but a picture it shares with a dashboard that comes in is brought in
// (was TestImport_SkippedDashboardsPicturesAreNotRestored and TestImport_SharedPictureOfASkippedDashboardIsRestored):
// here each picture is damaged, so the one tried is listed.
func TestImportTablesSkippedDashboardsPicturesAreLeftAlone(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	doc := fixtureDocument(t, "v2_basic.v31.json")
	home, _ := json.Marshal(dashList(doc)[0])
	var ds []any
	for i, bg := range []string{"/backgrounds/shared.png", "/backgrounds/shared.png", "/backgrounds/only-skipped.png"} {
		var d map[string]any
		_ = json.Unmarshal(home, &d)
		renameIDs(d, fmt.Sprintf("-%d", i))
		d["name"], d["path"] = fmt.Sprintf("Copy %d", i), fmt.Sprintf("/copy-%d", i)
		d["background"] = map[string]any{"type": "image", "value": bg}
		ds = append(ds, d)
	}
	doc["dashboards"] = ds
	broken := map[string]any{"contentType": "image/png", "data": "!!!not base64!!!"}
	doc["assets"] = map[string]any{"/backgrounds/shared.png": broken, "/backgrounds/only-skipped.png": broken}
	b, _ := json.Marshal(map[string]any{"format": "hops-export", "schemaVersion": 3, "exportType": "dashboards", "config": doc})
	code, resp := chooseTables(t, c, b, "add", "skip", "skip")
	if code != http.StatusOK {
		t.Fatalf("import: %d %v", code, resp)
	}
	// The lead and the summary name the skipped dashboards as skipped; every list says only what came in.
	delete(resp, "message")
	delete(resp, "summary")
	said, _ := json.Marshal(resp)
	if !strings.Contains(string(said), `The background \"shared.png\" couldn't be added: its copy in the file is damaged. Dashboard \"Copy 0\" now shows what's behind it.`) {
		t.Errorf("the shared picture wasn't tried and listed: %s", said)
	}
	for _, left := range []string{"Copy 1", "Copy 2", "only-skipped"} {
		if strings.Contains(string(said), left) {
			t.Errorf("a skipped dashboard's picture was tried (%s): %s", left, said)
		}
	}
}

// Task 7.27: the .zip that Download on Settings › Backups gives, chosen in Import, is called a HOPS backup, with where
// to restore it, in the words its database alone gets; nothing changes. Any other .zip is still only a zip archive.
func TestImportSaysADownloadedBackupIsABackup(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	code, made := c.do(http.MethodPost, "/api/backups", nil)
	if code != http.StatusOK {
		t.Fatalf("make a backup: %d %v", code, made)
	}
	code, archive := c.raw(http.MethodGet, "/api/backups/"+made["name"].(string), nil, "")
	if code != http.StatusOK || !bytes.HasPrefix(archive, []byte("PK\x03\x04")) {
		t.Fatalf("download: %d", code)
	}
	var other bytes.Buffer
	zw := zip.NewWriter(&other)
	for name, text := range map[string]string{"manifest.json": `{"format":"another-app"}`, "hops.db": "x"} {
		w, err := zw.Create(name)
		if err == nil {
			_, err = w.Write([]byte(text))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	const reads = " Import reads a dashboard export (one dashboard or Export all) or a Homer, Dashy or Heimdall file. Nothing was imported."
	before, backups := tablesDump(t, db), backupsMade(t, r)
	for _, tc := range []struct {
		name string
		file []byte
		want string
	}{
		{"the download", archive, "Not imported: this file is a HOPS backup (the whole app), not a dashboard export. " +
			"Restore it in Settings › Backups." + reads},
		{"another app's zip", other.Bytes(), "Not imported: this file is a zip archive, not a dashboard export." + reads},
	} {
		for _, fields := range []map[string]string{{"preview": "true"}, nil} {
			if code, resp := c.importFileWith(tc.file, fields); code != http.StatusBadRequest || errText(resp) != tc.want {
				t.Errorf("%s %v: %d %q, want 400 %q", tc.name, fields, code, errText(resp), tc.want)
			}
		}
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a refused import changed something or kept its backup")
	}
}
