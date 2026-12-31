package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Phase 3.9 b4: an older file (HOPS 2's dashboards, a 3.0/3.1 "hops-export" file) comes in through the same
// door as an export of this HOPS: converted by ConvertAny, the one-off conversion the upgrade uses, then saved as the
// import saves (fresh ids, the clash rule, after the dashboards here, one transaction). Its dashboards are the rows the
// in-place upgrade of the same data makes, and the conversion's lines come back with the result.

// upgradedRows is what the upgrade's document step (ConvertAndSave, upgrade.go) makes of doc in an empty HOPS (after
// the statements setup): its export, and the conversion's lines.
func upgradedRows(t *testing.T, doc configdoc.Obj, pics OldPictures, setup ...string) (*Export, []Change) {
	t.Helper()
	ctx := context.Background()
	db, p := created(t), newPictures(t)
	for _, s := range setup {
		mustExec(t, db, s)
	}
	var changes []Change
	err := p.WithPictures(ctx, db, func(tx *sql.Tx, add *Adder) error {
		conv, _, err := ConvertAndSave(ctx, tx, add, doc, pics)
		if err == nil {
			changes = conv.Changes
		}
		return err
	})
	if err != nil {
		t.Fatalf("the upgrade's conversion: %v", err)
	}
	e, err := ExportFile(ctx, db, p, ExportScope{}, exportAt)
	if err != nil {
		t.Fatal(err)
	}
	return e.File, changes
}

func importedRows(t *testing.T, b []byte, setup ...string) (*Export, *Imported) {
	t.Helper()
	db, p := created(t), newPictures(t)
	for _, s := range setup {
		mustExec(t, db, s)
	}
	got := importFile(t, db, p, b)
	e, err := ExportFile(context.Background(), db, p, ExportScope{}, exportAt)
	if err != nil {
		t.Fatal(err)
	}
	return e.File, got
}

// envelope is a 3.x "hops-export" file holding doc, as 3.0 and 3.1 wrote it. A doc written in this HOPS's layout (3,
// doc3's) is put in 3.1's first (as31): no release wrote an older-form file at layout 3, and the import refuses one
// (TestImportRefusesAnOldFormFileAtALayoutNoReleaseWrote).
func envelope(t *testing.T, doc configdoc.Obj) []byte {
	t.Helper()
	if n, _ := configdoc.LayoutVersionOf(doc); n == configdoc.LayoutVersion {
		doc = as31(t, doc)
	}
	cfg := configdoc.Obj{}
	for k, v := range doc {
		if k != "schemaVersion" {
			cfg[k] = v
		}
	}
	b, err := json.Marshal(map[string]any{"format": "hops-export", "schemaVersion": 3, "exportedAt": "2026-01-02T03:04:05Z",
		"exportType": "full", "config": cfg})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// as31 is doc, in this HOPS's layout (3), as 3.0 and 3.1 wrote it (layout 2): the exact reverse of the layout
// upgrade's doubling (configdoc.UpgradeLayout), so every tab-level placement's x, y, w and h is halved and each tab's
// grid is 24 columns. A placement that can't be halved exactly fails the test.
func as31(t *testing.T, doc configdoc.Obj) configdoc.Obj {
	t.Helper()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var out configdoc.Obj
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	out[configdoc.LayoutVersionKey] = float64(configdoc.UpgradesFromLayoutVersion)
	dashboards, _ := out["dashboards"].([]any)
	for _, d := range dashboards {
		tabs, _ := d.(map[string]any)["tabs"].([]any)
		for _, tb := range tabs {
			root, _ := tb.(map[string]any)["root"].(map[string]any)
			if root == nil {
				continue
			}
			root["columns"] = float64(24)
			children, _ := root["children"].([]any)
			for _, c := range children {
				pl, _ := c.(map[string]any)["placement"].(map[string]any)
				for _, k := range []string{"x", "y", "w", "h"} {
					v, ok := pl[k].(float64)
					if !ok {
						continue
					}
					if int(v)%2 != 0 {
						t.Fatalf("as31: placement %s = %v can't be halved: %v", k, v, pl)
					}
					pl[k] = v / 2
				}
			}
		}
	}
	return out
}

func fixtureBytes(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// lineKeys is each line as its kind, field, reason and place (ids differ: the import gives fresh ones).
func lineKeys(cs []Change) []string {
	var out []string
	for _, c := range cs {
		p, _ := json.Marshal(c.Place)
		out = append(out, c.Kind+"|"+c.Field+"|"+c.Reason+"|"+string(p))
	}
	return out
}

var revisionRe = regexp.MustCompile(`"revision":\d+`)

func TestImportOldFilesGiveTheUpgradesRows(t *testing.T) {
	// Each released form an older file can be in (an older-form file at a layout no release wrote is refused:
	// TestImportRefusesAnOldFormFileAtALayoutNoReleaseWrote).
	for _, tc := range []struct {
		name  string
		file  []byte
		doc   configdoc.Obj
		setup []string
	}{
		{"HOPS 2 dashboards", fixtureBytes(t, "configdoc/testdata/v2_basic.json"), rawFixture(t, "configdoc/testdata/v2_basic.json"), nil},
		{"HOPS 2, messy", fixtureBytes(t, "configdoc/testdata/v2_messy.json"), rawFixture(t, "configdoc/testdata/v2_messy.json"), nil},
		{"3.1 export", fixtureBytes(t, "configdoc/testdata/v3_showcase_export.json"), rawFixture(t, "configdoc/testdata/v3_showcase_export.json"), nil},
		{"3.0/3.1 export", envelope(t, rawFixture(t, "configdoc/testdata/v2_basic.v31.json")), rawFixture(t, "configdoc/testdata/v2_basic.v31.json"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, wantLines := upgradedRows(t, tc.doc, noOldPictures{}, tc.setup...)
			got, im := importedRows(t, tc.file, tc.setup...)
			if a, b := revisionRe.ReplaceAllString(canonical(t, want), ""), revisionRe.ReplaceAllString(canonical(t, got), ""); a != b {
				t.Fatalf("the import's rows differ from the upgrade's:\n got %s\nwant %s", b, a)
			}
			if len(im.Dashboards) != len(want.Dashboards) {
				t.Fatalf("the result lists %d dashboards, want %d", len(im.Dashboards), len(want.Dashboards))
			}
			// The same lines, but the outline folders' (the file can't tell 3.0 from 3.1; tested below).
			var wl []Change
			for _, c := range wantLines {
				if !c.outline {
					wl = append(wl, c)
				}
			}
			var gl []Change
			for _, c := range im.Changes {
				if !c.outline {
					gl = append(gl, c)
				}
			}
			// The file's own pictures that couldn't be added are the import's own lines (b12l), the same pictures at the
			// same places as the upgrade's lines for them.
			wl, wantPics := filePictureChanges(wl)
			if a, b := lineKeys(gl), lineKeys(wl); !slices.Equal(a, b) {
				t.Fatalf("the import's lines\n%s\nwant the upgrade's\n%s", strings.Join(a, "\n"), strings.Join(b, "\n"))
			}
			if a, b := fmt.Sprintf("%+v", im.FilePictures), fmt.Sprintf("%+v", wantPics); a != b {
				t.Fatalf("the import's file pictures\n%s\nwant the upgrade's\n%s", a, b)
			}
		})
	}
}

// A 3.0/3.1 export's pictures (base64 inside the file) come in through the door: the tile points at the new entry.
func TestImportOldExportPicturesThroughTheDoor(t *testing.T) {
	doc := textColourDoc(t)
	b, _ := json.Marshal(doc)
	b = []byte(strings.Replace(string(b), `"icon":"mdi:lan"`, `"iconUrl":"/icons/mine.png"`, 1))
	var m configdoc.Obj
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	m["assets"] = map[string]any{"/icons/mine.png": map[string]any{"contentType": "image/png",
		"data": base64.StdEncoding.EncodeToString(pngBytes("mine"))}}
	db, p := created(t), newPictures(t)
	importFile(t, db, p, envelope(t, m))
	var name string
	if err := db.QueryRow(`SELECT name FROM icons WHERE picture_sha256 = ?`, fingerprint(pngBytes("mine"))).Scan(&name); err != nil {
		t.Fatalf("the file's picture isn't an icon entry: %v", err)
	}
	if n := count(t, db, `SELECT count(*) FROM items i JOIN icons c ON c.id = i.icon_id WHERE c.picture_sha256 = '`+
		fingerprint(pngBytes("mine"))+`'`); n != 1 {
		t.Fatalf("%d tiles use the file's picture, want 1", n)
	}
}

// Kept text colours are listed: a folder with no colour (as the upgrade says it), and an outline folder, which the
// file can't tell was 3.0's (never shown) or 3.1's (shown): listed as may look different, naming both.
func TestImportOldExportListsKeptTextColours(t *testing.T) {
	doc := textColourDoc(t)
	b, _ := json.Marshal(doc)
	outline := `{"id":"line","kind":"folder","name":"Line","display":"expanded","shape":"folder-outline","showTitle":true,` +
		`"size":"medium","contentSize":"medium","textColor":"dark","placement":{"x":0,"y":6,"w":6,"h":6},"content":{"children":[]}}`
	b = []byte(strings.Replace(string(b), `"children":[{"content"`, `"children":[`+outline+`,{"content"`, 1))
	var m configdoc.Obj
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"name":"Line"`) {
		t.Fatalf("the outline folder wasn't put in: %s", b)
	}
	db, p := created(t), newPictures(t)
	im, err := ImportFile(context.Background(), db, p, envelope(t, m), ImportOptions{})
	if err != nil {
		t.Fatalf("%v (%s)", err, err.(*Refused).Detail())
	}
	var lines []string
	for _, c := range im.Changes {
		if c.Kind == ChangeTextColourShown {
			lines = append(lines, c.Words())
		}
	}
	want := []string{
		`Dashboard "Home", tab "Apps": the folder "Media" had a text colour saved that your older HOPS never showed.`,
		`Dashboard "Home", tab "Apps": the folder "Line" had a text colour saved, which HOPS 3.0.0 and 3.0.1 never showed on an ` +
			`outline folder and HOPS 3.1.0 did. HOPS 3.2.0 shows it, so its text may look different`,
		`Dashboard "Home", tab "Apps": the folder "Inner" in the folder "Outer" had a text colour saved that`,
	}
	if len(lines) != 3 {
		t.Fatalf("text colour lines %q, want 3", lines)
	}
	for _, w := range want {
		found := false
		for _, l := range lines {
			found = found || strings.HasPrefix(l, w)
		}
		if !found {
			t.Errorf("no line starting %q in\n%s", w, strings.Join(lines, "\n"))
		}
	}
	for _, l := range lines {
		plainWords(t, l)
	}
}

// A HOPS 2 file: its group's kept text colour says "your HOPS 2", and its settings HOPS 3 doesn't have are listed.
func TestImportHOPS2ListsSettingsAndTextColour(t *testing.T) {
	file := []byte(`{"theme": {"mode": "light", "customCss": "body{}"}, "settings": {"searchHotkey": "k"},
	"dashboards": [{"id": "d1", "name": "Home", "path": "/home", "tabs": [{"id": "t1", "name": "Main", "groups": [
		{"id": "plain", "name": "Plain", "textColor": "light", "entries": [{"id": "tile", "name": "Tile", "url": "http://a.example.com"}]}]}]}]}`)
	_, im := importedRows(t, file)
	var settings []string
	colour := ""
	// HOPS 2's settings are the import's own list (Imported.V2Settings, b12k), never among the conversion's Changes.
	for _, g := range im.V2Settings {
		settings = append(settings, g.Setting)
	}
	for _, c := range im.Changes {
		switch c.Kind {
		case ChangeV2Setting:
			t.Errorf("a HOPS 2 setting among the Changes: %s", c.Field)
		case ChangeTextColourShown:
			colour = c.Words()
		}
	}
	slices.Sort(settings)
	if want := []string{configdoc.V2CustomCSS, configdoc.V2SearchHotkey, configdoc.V2ThemeMode}; !slices.Equal(settings, want) {
		t.Fatalf("HOPS 2 settings listed %v, want %v", settings, want)
	}
	if !strings.Contains(colour, `the folder "Plain" had a text colour saved that your HOPS 2 never showed`) {
		t.Fatalf("text colour line %q, want it to name your HOPS 2", colour)
	}
}

// A file that is none of HOPS's own is refused, naming what HOPS can import.
func TestImportRefusesAFileOfNoKnownKind(t *testing.T) {
	db, p := created(t), newPictures(t)
	const says = "Choose a HOPS export, or a Homer, Dashy or Heimdall file"
	refusedImport(t, db, p, []byte("services:\n  - name: x\n"), says)
	refusedImport(t, db, p, []byte(`{"format": "something-else", "dashboards": []}`), says)
	refusedImport(t, db, p, []byte(`[1, 2]`), says)
	refusedImport(t, db, p, []byte(`{"format": "hops-export", "schemaVersion": 4, "config": {"dashboards": []}}`), "newer HOPS")
	refusedImport(t, db, p, []byte(`{"format": "hops-export", "schemaVersion": 3}`), "damaged")
	refusedImport(t, db, p, []byte(`{"dashboards": []}`), "HOPS found no dashboards in this file")
}

// Follow-up A: a built-in this HOPS doesn't have doesn't refuse the import: what used it shows the plain icon, and the
// result names it with how many places used it.
func TestImportUnknownBuiltInIsListedNotRefused(t *testing.T) {
	f := newExportFixture(t)
	file := f.export(t, ExportScope{}).File
	const tileIcon = "mdi:plex" // the second tile's icon, HOPS's own (newExportFixture)
	b := strings.ReplaceAll(string(fileBytes(t, file)), `"`+tileIcon+`"`, `"mdi:not-a-real-icon-zz"`)
	db, p := created(t), newPictures(t)
	got := importFile(t, db, p, []byte(b))
	var m *ImportMissing
	for i := range got.Missing {
		if got.Missing[i].Key == "mdi:not-a-real-icon-zz" {
			m = &got.Missing[i]
		}
	}
	if m == nil || m.List != "icons" || m.Uses < 1 {
		t.Fatalf("missing %+v, want the unknown built-in listed with its uses", got.Missing)
	}
	if n := count(t, db, `SELECT count(*) FROM icons WHERE builtin_key = 'mdi:not-a-real-icon-zz'`); n != 0 {
		t.Fatalf("an entry was made for an unknown built-in")
	}
}

// Phase 3.9 b7: the preview counts the tiles Auto-match icons gives an icon as the import does: a remote script tile
// whose computer isn't paired here is left out by the import, so the preview doesn't count it either.
func TestImportPreviewIconCountMatchesTheImport(t *testing.T) {
	// This HOPS's own export (no release had remote script tiles): each tile is named so auto-match finds an icon, with
	// the plain icon.
	from, p := created(t), newPictures(t)
	mustExec(t, from, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at) VALUES ('gone', 'Old box', x'00', 1, 1)`)
	mustSave(t, from, &Dashboard{ID: "d", Name: "Home", Path: "/home", Tabs: []*Tab{{ID: "t", Name: "Main", Items: []*Item{
		{ID: "a", Kind: KindLink, Name: "Plex", Placement: &Placement{}, Link: &Link{URL: "https://plex.example.com"}},
		{ID: "s1", Kind: KindScript, Name: "Plex", Placement: &Placement{X: 4}, Script: &Script{Computer: "gone", Action: "x",
			WhenClicked: "run", ShowOutput: true, SignedInOnly: true}}}}}}, 0)
	e, err := ExportFile(context.Background(), from, p, ExportScope{}, exportAt)
	if err != nil {
		t.Fatal(err)
	}
	b, db := fileBytes(t, e.File), created(t)
	pv, err := ImportFilePreview(context.Background(), db, b)
	if err != nil {
		t.Fatal(err)
	}
	counted := 0
	for _, d := range pv.Dashboards {
		counted += d.IconsMatched
	}
	got, err := ImportFile(context.Background(), db, p, b, ImportOptions{MatchIcons: true})
	if err != nil {
		t.Fatal(err)
	}
	if counted != got.IconsMatched || counted != 1 { // the link; the remote script tiles are left out by both
		t.Fatalf("the preview counted %d tiles for Auto-match icons, the import gave %d an icon, want 1", counted, got.IconsMatched)
	}
}

// Phase 3.9 b14 (3): HOPS 2 had no limit on a dashboard's or a tab's name, so an older file's long name is kept whole
// and listed, as the start-up upgrade keeps it (ChangeNameTooLong), in the preview and the result, never refusing the
// file. A second import of it, numbered by the clash rule, keeps it whole too (its number added).
func TestImportOldFileKeepsANameLongerThanASaveAllows(t *testing.T) {
	long := strings.Repeat("é", MaxDashboardNameRunes+1)
	for what, edit := range map[string]func(d configdoc.Obj){
		"the dashboard": func(d configdoc.Obj) { d["name"] = long },
		"the tab":       func(d configdoc.Obj) { d["tabs"].([]any)[0].(configdoc.Obj)["name"] = long },
	} {
		doc := doc3(t, link("a", "0", ""), "")
		edit(doc["dashboards"].([]any)[0].(configdoc.Obj))
		file := envelope(t, doc)
		db, p := created(t), newPictures(t)
		pre, err := ImportFilePreview(context.Background(), db, file)
		if err != nil {
			t.Fatalf("%s: the preview refused the file: %v", what, err)
		}
		lines := ImportPreviewLines(pre.NamesTooLong)
		if len(lines) != 1 || !strings.Contains(lines[0], "its name is longer than 200 characters, the most HOPS now allows; "+
			"the import keeps it as it is. Before you next change the dashboard") {
			t.Errorf("%s: the preview's lines %q", what, lines)
		}
		for n, want := range []string{long, long + " (2)"} {
			im, err := ImportFile(context.Background(), db, p, file, ImportOptions{FileName: "home.json"})
			if err != nil {
				t.Fatalf("%s: import %d refused the file: %v", what, n+1, err)
			}
			if what == "the tab" {
				if c := count(t, db, `SELECT count(*) FROM tabs WHERE name = ?`, long); c != n+1 {
					t.Errorf("%s: after import %d, %d tabs keep the whole name, want %d", what, n+1, c, n+1)
				}
			} else if got := im.Dashboards[0].Name; got != want {
				t.Errorf("%s: import %d kept the name as %d characters, want %d", what, n+1, utf8.RuneCountInString(got),
					utf8.RuneCountInString(want))
			}
			said := false
			for _, c := range im.Changes {
				if c.Kind == ChangeNameTooLong {
					said = strings.Contains(c.Words(), "it was kept as it was. Before you next change the dashboard")
				}
			}
			if !said {
				t.Errorf("%s: import %d didn't list the long name: %+v", what, n+1, im.Changes)
			}
		}
	}
}
