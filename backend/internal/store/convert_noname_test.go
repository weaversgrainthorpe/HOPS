package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Every release let Rename save a dashboard with no name (its page sent the box as typed, and its server checked only
// the length). One such dashboard never stops an upgrade or an import (Task 9.02, A02-1): it is given a name and listed.

// namelessDoc is a document of HOPS 2 (v2) or 3.1 with a good dashboard, called Home, and 3 with no name: one with an
// address, one whose address gives a name another has, and one with no address either (the 4th in the order).
func namelessDoc(t *testing.T, v2 bool, blank string) configdoc.Obj {
	t.Helper()
	form, tab := `"schemaVersion": 3, "layoutVersion": 2, `, `{"id": "%", "name": "Main", "root": {"columns": 24, "children": []}}`
	if v2 {
		form, tab = "", `{"id": "%", "name": "Main", "groups": []}`
	}
	b, _ := json.Marshal(blank)
	name := `"name": ` + string(b)
	d := func(id, fields, order string) string {
		return `{"id": "` + id + `", ` + fields + `, "order": ` + order + `, "tabs": [` + strings.Replace(tab, "%", id+"-t", 1) + `]}`
	}
	src := `{` + form + `"dashboards": [` + strings.Join([]string{
		d("d-last", name+`, "path": ""`, "3"),
		d("d-good", `"name": "Home", "path": "/start"`, "0"),
		d("d-media", name+`, "path": "/media"`, "1"),
		d("d-home", name+`, "path": "/home"`, "2")}, ", ") + `]}`
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

var namelessWant = []string{"Home at /start", "media at /media", "home (2) at /home", "Dashboard 4 at /d-last"}

func eachNameless(t *testing.T, f func(t *testing.T, doc configdoc.Obj)) {
	for form, v2 := range map[string]bool{"HOPS 2": true, "HOPS 3.1.0": false} {
		for what, blank := range map[string]string{"empty": "", "spaces": "  "} {
			t.Run(form+", "+what, func(t *testing.T) { f(t, namelessDoc(t, v2, blank)) })
		}
	}
}

func TestUpgradeNamesADashboardWithNoName(t *testing.T) {
	eachNameless(t, func(t *testing.T, doc configdoc.Obj) {
		got := mustConvert(t, doc, nil)
		var have []string
		for _, d := range got.conv.Dashboards {
			have = append(have, d.Name+" at "+d.Path)
		}
		if !slices.Equal(have, namelessWant) {
			t.Fatalf("dashboards %q, want %q", have, namelessWant)
		}
		for id, name := range map[string]string{"d-media": "media", "d-home": "home (2)", "d-last": "Dashboard 4"} {
			c := changeOf(t, got, id, "name")
			want := `Dashboard "` + name + `": it had no name, so it is now called "` + name + `". To choose another name: open the ` +
				"dashboard, click the pencil in the top bar, then Dashboard in the bar at the bottom, and change Dashboard name"
			if c.Kind != ChangeAddressGiven || c.Reason != reasonNoName || c.Words() != want || !c.LookAt() {
				t.Errorf("%s: %s %q (look at: %v), want %q", id, c.Kind, c.Words(), c.LookAt(), want)
			}
		}
		noChangeFor(t, got, "d-good")
	})
}

func TestImportNamesADashboardWithNoName(t *testing.T) {
	eachNameless(t, func(t *testing.T, doc configdoc.Obj) {
		b, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		_, im := importedRows(t, b)
		var have, lines []string
		for _, d := range im.Dashboards {
			have = append(have, d.Name+" at "+d.Path)
		}
		if !slices.Equal(have, namelessWant) {
			t.Fatalf("dashboards %q, want %q", have, namelessWant)
		}
		for _, c := range im.Changes {
			if c.Kind == ChangeAddressGiven && c.Reason == reasonNoName {
				lines = append(lines, c.Words())
			}
		}
		if len(lines) != 3 || !strings.Contains(strings.Join(lines, "\n"), `it had no name, so it is now called "Dashboard 4". To`) {
			t.Fatalf("lines %q", lines)
		}
	})
}

// The preview shows each by the name the import gives it, a choice made there fits it whichever others are skipped, and
// the result's line says the name it has in the end.
func TestImportChoicesForADashboardWithNoName(t *testing.T) {
	ctx := context.Background()
	b, err := json.Marshal(namelessDoc(t, false, ""))
	if err != nil {
		t.Fatal(err)
	}
	db, p := created(t), newPictures(t)
	mustExec(t, db, `INSERT INTO dashboards (id, name, path, position, revision) VALUES ('x', 'Other', '/media', 0, 1)`)
	pre, err := ImportFilePreview(ctx, db, b)
	if err != nil {
		t.Fatal(err)
	}
	var opts ImportOptions
	var names []string
	for _, r := range pre.Dashboards {
		names = append(names, r.Name)
		do := ImportAdd
		if r.Name == "Home" || r.Name == "home (2)" {
			do = ImportSkip
		}
		opts.Choices = append(opts.Choices, ImportChoice{Do: do, Name: r.Name})
	}
	if want := []string{"Dashboard 4", "Home", "media", "home (2)"}; !slices.Equal(names, want) {
		t.Fatalf("the preview shows %q, want %q", names, want)
	}
	im, err := ImportFile(ctx, db, p, b, opts)
	if err != nil {
		var d interface{ Detail() string }
		errors.As(err, &d)
		t.Fatalf("%v (%v)", err, d)
	}
	if want := []string{"Home", "home (2)"}; !slices.Equal(im.Skipped, want) {
		t.Errorf("skipped %q, want %q", im.Skipped, want)
	}
	var lines []string
	for _, c := range im.Changes {
		if c.Kind == ChangeAddressGiven && c.Reason == reasonNoName {
			lines = append(lines, c.Words())
		}
	}
	if len(lines) != 2 || !strings.Contains(lines[0]+lines[1], `Dashboard "media (2)": it had no name, so it is now called "media (2)".`) ||
		!strings.Contains(lines[0]+lines[1], `now called "Dashboard 4"`) {
		t.Errorf("lines %q", lines)
	}
}
