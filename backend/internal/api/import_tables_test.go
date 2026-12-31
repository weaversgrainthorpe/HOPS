package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/converters"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.9 b7: POST /api/config/import answers from the tables (converters.Import / converters.Preview): the preview
// writes nothing and takes no backup; the import takes the backup before a change first, makes the admin's choices
// (Add, Replace, Keep both, Skip) on the tables, and is refused while the dashboard it replaces is being edited.

// exportOf is the export file of the dashboard id on r, as the tables make it.
func exportOf(t *testing.T, r *Router, id string) []byte {
	t.Helper()
	ex, err := store.ExportFile(t.Context(), r.storeDB, r.pictureStore(), store.ExportScope{DashboardID: id}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(ex.File)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// previewRows is the preview of file: each row's clash (nil for none), with the answer.
func previewTables(t *testing.T, c *apiClient, file []byte) (map[string]any, []map[string]any) {
	t.Helper()
	code, resp := c.importFileWith(file, map[string]string{"preview": "true"})
	if code != http.StatusOK || resp["preview"] != true {
		t.Fatalf("preview: %d %v", code, resp)
	}
	var clashes []map[string]any
	for _, row := range resp["dashboards"].([]any) {
		cl, _ := row.(map[string]any)["clash"].(map[string]any)
		clashes = append(clashes, cl)
	}
	return resp, clashes
}

// chooseTables previews file, then imports it with cs and the preview's targets and revisions.
func chooseTables(t *testing.T, c *apiClient, file []byte, cs ...string) (int, map[string]any) {
	t.Helper()
	_, clashes := previewTables(t, c, file)
	targets := make([]string, len(clashes))
	revisions := make([]int64, len(clashes))
	for i, cl := range clashes {
		if cl != nil {
			targets[i], _ = cl["id"].(string)
			rev, _ := cl["revision"].(float64)
			revisions[i] = int64(rev)
		}
	}
	b, _ := json.Marshal(cs)
	ts, _ := json.Marshal(targets)
	rs, _ := json.Marshal(revisions)
	return c.importFileWith(file, map[string]string{"choices": string(b), "targets": string(ts), "revisions": string(rs)})
}

func indexNames(t *testing.T, r *Router) []string {
	t.Helper()
	index, err := store.Index(t.Context(), r.storeDB)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range index {
		out = append(out, e.Name)
	}
	return out
}

// The preview reads the file against the tables and writes nothing, not even a backup.
func TestImportTablesPreviewWritesNothing(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	file := exportOf(t, r, "d1")
	before, backups := tablesDump(t, db), backupsMade(t, r)
	resp, clashes := previewTables(t, c, file)
	if len(clashes) != 1 || clashes[0] == nil || clashes[0]["id"] != "d1" || clashes[0]["name"] != "Home" {
		t.Fatalf("the preview's clash: %v", resp)
	}
	if _, ok := clashes[0]["revision"].(float64); !ok {
		t.Fatalf("the clash has no revision for a Replace: %v", clashes[0])
	}
	if resp["kind"] != "A HOPS 3.2.0 export" {
		t.Errorf("kind %v", resp["kind"])
	}
	// The same with preview in the form, after the file, as the page of HOPS 3.1.0 asks for it: one left open while HOPS
	// was upgraded, and signed in again in that browser, still only looks (Task 9.09, A09-6).
	file = bytes.ReplaceAll(bytes.ReplaceAll(file, []byte(`"Home"`), []byte(`"Shed"`)), []byte(`"/home"`), []byte(`"/shed"`))
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	fw, _ := mw.CreateFormFile("file", "import.json")
	_, _ = fw.Write(file)
	_ = mw.WriteField("preview", "true")
	_ = mw.Close()
	code, body := c.raw(http.MethodPost, "/api/config/import", form.Bytes(), mw.FormDataContentType())
	if code != http.StatusOK || !strings.Contains(string(body), `"preview":true`) {
		t.Fatalf("preview in the form: %d %s", code, body)
	}
	if tablesDump(t, db) != before {
		t.Fatal("the preview changed the tables")
	}
	if n := backupsMade(t, r); n != backups {
		t.Fatalf("the preview took %d backups", n-backups)
	}
}

// Add, Keep both, Replace and Skip on the tables, each import taking the backup before the change first.
func TestImportTablesChoices(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	file := exportOf(t, r, "d1")
	start := indexNames(t, r)
	backups := backupsMade(t, r)

	// Add on a name already here is refused as a conflict (409, as HOPS answers every clash with what is stored),
	// in plain words, and keeps no backup.
	before := tablesDump(t, db)
	code, resp := chooseTables(t, c, file, "add")
	if code != http.StatusConflict || !strings.Contains(errText(resp), `"Home" is already here`) {
		t.Fatalf("add on a clash: %d %v", code, resp)
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a refused import changed something or kept its backup")
	}

	// Keep both: "Home (2)" beside it.
	code, resp = chooseTables(t, c, file, "keep")
	if code != http.StatusOK || resp["success"] != true {
		t.Fatalf("keep both: %d %v", code, resp)
	}
	names := indexNames(t, r)
	if len(names) != len(start)+1 || names[len(names)-1] != "Home (2)" {
		t.Fatalf("after keep both: %v", names)
	}
	if !strings.Contains(fmt.Sprint(resp["message"]), `"Home (2)"`) {
		t.Errorf("keep both message: %v", resp["message"])
	}
	sum, _ := resp["summary"].(map[string]any)
	if renamed, _ := sum["renamed"].([]any); len(renamed) != 1 {
		t.Errorf("summary: %v", sum)
	}
	if n := backupsMade(t, r); n != backups+1 {
		t.Fatalf("keep both took %d backups, want 1", n-backups)
	}

	// Replace: the same dashboard (its id and address), the file's content.
	code, resp = chooseTables(t, c, file, "replace")
	if code != http.StatusOK || resp["success"] != true {
		t.Fatalf("replace: %d %v", code, resp)
	}
	if got := indexNames(t, r); len(got) != len(names) {
		t.Fatalf("replace added a dashboard: %v", got)
	}
	if !strings.Contains(fmt.Sprint(resp["message"]), `replaced 1 dashboard, "Home"`) {
		t.Errorf("replace message: %v", resp["message"])
	}
	if n := backupsMade(t, r); n != backups+2 {
		t.Fatalf("2 imports took %d backups, want 2", n-backups)
	}

	// Skip everything: nothing changes.
	before = tablesDump(t, db)
	code, resp = chooseTables(t, c, file, "skip")
	if code != http.StatusOK || !strings.Contains(fmt.Sprint(resp["message"]), "every dashboard was skipped") {
		t.Fatalf("skip all: %d %v", code, resp)
	}
	if tablesDump(t, db) != before {
		t.Fatal("skipping everything changed the tables")
	}
}

// A Replace of a dashboard that changed since the file was checked, or whose name now belongs to another dashboard,
// is refused as a conflict (409, as the old import and every revision check in HOPS answer), and nothing changes.
func TestImportTablesChangedSinceCheckedIs409(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	file := exportOf(t, r, "d1")
	_, clashes := previewTables(t, c, file)
	rev, _ := clashes[0]["revision"].(float64)
	if _, err := db.Exec(`UPDATE dashboards SET revision = revision + 1 WHERE id = 'd1'`); err != nil {
		t.Fatal(err)
	}
	before, backups := tablesDump(t, db), backupsMade(t, r)
	for _, tc := range []struct {
		name, target string
		want         string
	}{
		{"changed since", "d1", "was changed since the file was checked"},
		{"another dashboard now", "someone-else", "isn't the one it was when the file was checked"},
	} {
		code, resp := c.importFileWith(file, map[string]string{"choices": `["replace"]`,
			"targets": `["` + tc.target + `"]`, "revisions": fmt.Sprintf("[%d]", int64(rev))})
		if code != http.StatusConflict || !strings.Contains(errText(resp), tc.want) {
			t.Errorf("%s: %d %v, want 409 saying %q", tc.name, code, resp, tc.want)
		}
	}
	// A choice the page could never send stays a plain refusal (400): it is not a change made elsewhere.
	if code, resp := c.importFileWith(file, map[string]string{"choices": `["paint"]`, "targets": `["d1"]`,
		"revisions": fmt.Sprintf("[%d]", int64(rev)+1)}); code != http.StatusBadRequest {
		t.Errorf("unknown choice: %d %v, want 400", code, resp)
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a refused import changed something or kept its backup")
	}
}

// A Replace of a dashboard being edited in another browser is refused, saying who, and nothing changes.
func TestImportTablesReplaceRefusedWhileEdited(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	editor, csrf := loginTestUserWithCSRF(t, h)
	if code, lease := send(t, h, http.MethodPost, "/api/dashboards/d1/edit-lease", map[string]any{"token": ""}, editor, csrf); code != http.StatusOK {
		t.Fatalf("lease: %d %v", code, lease)
	}
	c := newClient(t, h)
	file := exportOf(t, r, "d1")
	before, backups := tablesDump(t, db), backupsMade(t, r)
	code, resp := chooseTables(t, c, file, "replace")
	if code != http.StatusConflict || resp["editLease"] != true || !strings.Contains(errText(resp), `"Home" is being edited in another browser`) {
		t.Fatalf("replace while edited: %d %v", code, resp)
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a refused import changed something or kept its backup")
	}
}

// The result words what came in from the reader's side: a Homer file's lines name Homer, never "your HOPS 2".
func TestImportTablesHomerResultNamesHomer(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	homer := []byte("title: Lab\nservices:\n  - name: Apps\n    items:\n      - name: Router\n        url: http://192.168.1.1\n")
	resp, _ := previewTables(t, c, homer)
	if resp["kind"] != "A Homer file" {
		t.Fatalf("kind %v", resp["kind"])
	}
	code, out := chooseTables(t, c, homer, "add")
	if code != http.StatusOK || out["success"] != true {
		t.Fatalf("import: %d %v", code, out)
	}
	msg := fmt.Sprint(out)
	if !strings.HasPrefix(fmt.Sprint(out["message"]), "From a Homer file: ") || strings.Contains(msg, "HOPS 2") {
		t.Fatalf("result: %v", out)
	}
}

// The words of a conversion's line name the app a file came from (Homer, Dashy, Heimdall), never "your HOPS 2".
func TestImportChangeLinesNameTheApp(t *testing.T) {
	changes := []store.Change{{Kind: store.ChangeInnerClosed, Count: 2}}
	look, nothing := store.ImportChangeLines(changes, "Dashy")
	all := strings.Join(append(look, nothing...), " ")
	if !strings.Contains(all, "Dashy showed it") || strings.Contains(all, "HOPS 2") {
		t.Fatalf("lines: %v / %v", look, nothing)
	}
}

// multipartOf is file as the import's form, with its content type.
func multipartOf(file []byte) ([]byte, string) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "import.json")
	_, _ = fw.Write(file)
	_ = mw.Close()
	return buf.Bytes(), mw.FormDataContentType()
}

// An older file's pictures at other websites are copied in with the router's guarded
// fetch (here the test's own, which contacts nothing), and one that can't be copied is removed and listed.
func TestImportTablesCopiesOutsidePicturesWithTheFetch(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	var asked []string
	r.importFetch = func(_ context.Context, address string, _ io.Writer) error {
		asked = append(asked, address)
		return &store.FetchFailed{Reason: "missing", Detail: "the test's site"}
	}
	c := newClient(t, h)
	var doc map[string]any
	if err := json.Unmarshal([]byte(outsideDoc(t, outsidePlaces{dashBg: "http://192.0.2.1/sky.png"})), &doc); err != nil {
		t.Fatal(err)
	}
	file, _ := json.Marshal(as31(t, doc)) // a bare 3.1 document (Task 3.12 b9c: no release wrote one in this HOPS's layout)
	resp, _ := previewTables(t, c, file)
	if cp, _ := resp["copyIn"].(map[string]any); cp["backgrounds"] != float64(1) {
		t.Fatalf("the preview's copy count: %v", resp["copyIn"])
	}
	code, out := chooseTables(t, c, file, "add")
	if code != http.StatusOK || len(asked) != 1 || asked[0] != "http://192.0.2.1/sky.png" {
		t.Fatalf("import: %d %v, fetched %v", code, out, asked)
	}
	if !strings.Contains(fmt.Sprint(out["notCarried"]), "HOPS couldn't copy 1 picture the file uses into HOPS (no picture was found there), so it was removed. Where it was used is listed below, under You may want to look at") {
		t.Fatalf("the result doesn't list the removed picture: %v", out)
	}
}

// Task 9.06 (R06-3): why the pictures were removed is said of as many as there were.
func TestImportRemovalLineAgreesInNumber(t *testing.T) {
	line := func(reasons ...string) string {
		rm := &store.Removal{}
		for _, r := range reasons {
			rm.Pictures = append(rm.Pictures, store.RemovedPicture{Kind: "icon", Reason: r})
		}
		return strings.Join(importRemovalLines(rm), "\n")
	}
	for _, c := range []struct{ got, want string }{
		{line("too-big"), "HOPS couldn't copy 1 picture the file uses into HOPS (it is bigger than HOPS takes), so it was removed. "},
		{line("too-big", "too-big"), "HOPS couldn't copy 2 pictures the file uses into HOPS (they are bigger than HOPS takes), so they were removed. "},
		{line("unreached", "unreached"), "(HOPS couldn't reach the websites), so they were removed. "},
		{line("other", "other"), "HOPS couldn't copy 2 pictures the file uses into HOPS (Settings › Logs has the technical reason, until HOPS next restarts), so they were removed. "},
		{line("too-big", "unreached"), "HOPS couldn't copy 2 pictures the file uses into HOPS, so they were removed. "},
	} {
		if !strings.Contains(c.got, c.want) {
			t.Errorf("got %q\nwant %q", c.got, c.want)
		}
	}
}

// Task 9.13s, R13s-3: when only the log has why (a refused certificate), the result's line says so, as the lists do.
func TestImportTablesSaysTheLogHasWhyAPictureWasntCopied(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	r.importFetch = func(context.Context, string, io.Writer) error {
		return &store.FetchFailed{Reason: "other", Detail: "its site's security certificate isn't valid", CertRefused: true}
	}
	c := newClient(t, h)
	var doc map[string]any
	if err := json.Unmarshal([]byte(outsideDoc(t, outsidePlaces{dashBg: "https://192.0.2.1/sky.png"})), &doc); err != nil {
		t.Fatal(err)
	}
	file, _ := json.Marshal(as31(t, doc))
	previewTables(t, c, file)
	code, out := chooseTables(t, c, file, "add")
	if code != http.StatusOK || !strings.Contains(fmt.Sprint(out["notCarried"]), "HOPS couldn't copy 1 picture the file uses into HOPS "+
		"(Settings › Logs has the technical reason, until HOPS next restarts), so it was removed.") {
		t.Fatalf("import: %d %v", code, out)
	}
}

// A database file Import can't read as Heimdall's (a HOPS backup, another database, a damaged one) is refused in
// plain words that say where a backup goes (400, as the old import answered), never a fault to report; at the preview
// (which the page shows as "HOPS can't import this file") and at the import alike. Nothing changes.
func TestImportTablesDatabaseFileRefusedInPlainWords(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	file := append([]byte("SQLite format 3\x00"), make([]byte, 100)...)
	before, backups := tablesDump(t, db), backupsMade(t, r)
	for _, fields := range []map[string]string{{"preview": "true"}, nil} {
		code, resp := c.importFileWith(file, fields)
		if code != http.StatusBadRequest || !strings.Contains(errText(resp), "A HOPS backup is restored in Settings › Backups") ||
			strings.Contains(errText(resp), "Report issue") {
			t.Errorf("%v: %d %v, want 400 saying where a HOPS backup goes", fields, code, resp)
		}
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Fatal("a refused import changed something or kept its backup")
	}
}

// Another app's file its converter couldn't read is refused naming that app's file (400, as the old import answered).
func TestImportTablesUnreadableFileNamesItsApp(t *testing.T) {
	for format, want := range map[string]string{
		"homer":    "This Homer file couldn't be read: it may be damaged, or not Homer's config.yml. Nothing was imported.",
		"dashy":    "This Dashy file couldn't be read: it may be damaged, or not Dashy's conf.yml. Nothing was imported.",
		"heimdall": "This Heimdall file couldn't be read: it may be damaged, or not Heimdall's export file. Nothing was imported.",
		"hops-v3":  "This HOPS export can't be imported: it is damaged or incomplete. Export it again and import the new file. Nothing was imported.",
	} {
		ae := importTablesRefusal(&converters.UnreadableError{Format: format, Err: io.ErrUnexpectedEOF})
		if ae.status != http.StatusBadRequest || ae.body["error"] != want {
			t.Errorf("%s: %d %v, want 400 %q", format, ae.status, ae.body, want)
		}
	}
}
