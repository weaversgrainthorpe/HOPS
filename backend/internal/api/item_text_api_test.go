package api

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// A tile's textColor and a folder's description go through the REAL export and
// import handlers unchanged, and a save with a textColor HOPS doesn't know is
// refused with a 400 naming the field.

func textNode(doc configdoc.Obj, dashIdx int, kind string) configdoc.Obj {
	var out configdoc.Obj
	d := dashList(doc)[dashIdx]
	configdoc.Walk(configdoc.Obj{"dashboards": []any{d}}, func(_, _ configdoc.Obj, _ []configdoc.Obj, n configdoc.Obj) bool {
		if out == nil && n["kind"] == kind {
			out = n
		}
		return true
	})
	return out
}

func TestExportImport_KeepsTextColourAndFolderDescription(t *testing.T) {
	// On the tables (phase 3.9 b12u): saved through the tables' save, the export imported as Keep both.
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	session, csrf := loginTestUserWithCSRF(t, router)
	d := wireOf(t, router, session, "d1")
	wireItemOfKind(d, "folder")["description"] = "Films and TV"
	wireItemOfKind(d, "folder")["textColor"] = "light"
	wireItemOfKind(d, "link")["textColor"] = "dark"
	saveWire(t, router, session, csrf, d)
	if code, resp := chooseTables(t, c, c.export("?scope=dashboards"), "keep"); code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	ds := exportedDashboards(t, c)
	if len(ds) != 2 {
		t.Fatalf("dashboards %d, want 2 (the original and the import)", len(ds))
	}
	f, tile := wireItemOfKind(ds[1], "folder"), wireItemOfKind(ds[1], "link")
	if f["description"] != "Films and TV" || f["textColor"] != "light" {
		t.Errorf("imported folder lost its fields: %v", f)
	}
	if tile["textColor"] != "dark" {
		t.Errorf("imported tile textColor = %v, want dark", tile["textColor"])
	}
}

// A text colour HOPS doesn't know is refused by name, in the save's words saying what to do, with the dashboard and
// the field in the log. Nothing changes.
func TestSave_RefusesUnknownTextColour(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	d := v3Body(t, c, "d1")
	wireItemOfKind(d, "link")["textColor"] = "white"
	logs := problemLog(t)
	code, resp := v3Put(c, "d1", d, d["revision"])
	want := `Couldn't save the dashboard, nothing was changed: the tile "Example" in the folder "Group" on the "Tab" tab: its text colour isn't one HOPS knows; choose another.`
	if code != 400 || resp["error"] != want {
		t.Fatalf("save with textColor white: %d %v, want 400 %q", code, resp, want)
	}
	noDeveloperWords(t, "textColor white", want)
	if !strings.Contains(logs.String(), "text_colour") {
		t.Errorf("the log must name the field: %s", logs)
	}
	loggedLine(t, "textColor white", logs, "a dashboard change was refused", "dashboard=d1")
	assertNothingChanged(t, db, before, "a text colour HOPS doesn't know")
}
