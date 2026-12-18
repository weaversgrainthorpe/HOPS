package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.9 b11: the conflict banner's "Save as a new dashboard" sends the whole draft to POST /api/dashboards
// ({format, dashboard}), which saves it as a new dashboard on the tables: fresh ids for it and everything on it, the
// clash rule's name and address ("Home (2)" at /d1-2 for the fixture's /d1) when its own are taken, last in the order, at revision 1,
// with a backup first like every other change.

// saveAsNewBody is the request the banner sends: the draft, at the wire's format number.
func saveAsNewBody(d map[string]any) map[string]any {
	return map[string]any{"format": store.ReadFormat, "dashboard": d}
}

// treeIDs is every id of the wire tree: the dashboard's, its tabs' and every tile's and folder's.
func treeIDs(d *store.Dashboard) map[string]bool {
	out := map[string]bool{d.ID: true}
	for _, t := range d.Tabs {
		out[t.ID] = true
	}
	d.Walk(func(_ *store.Tab, _ []*store.Item, it *store.Item) { out[it.ID] = true })
	return out
}

// Changed somewhere else: the stored dashboard is left alone, and the draft becomes "Home (2)" at /d1-2, with
// fresh ids, last, at revision 1, with a backup before it. The draft's answer-only fields are dropped, not refused.
func TestTablesSaveAsNewChangedElsewhere(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	before, _ := store.Assemble(t.Context(), db, "d1")
	d := wireOf(t, h, session, "d1")
	tabs, _ := d["tabs"].([]any)
	tabs[0].(map[string]any)["name"] = "My tab"
	code, body := send(t, h, http.MethodPost, "/api/dashboards", saveAsNewBody(d), session, csrf)
	if code != http.StatusOK || body["name"] != "Home (2)" || body["path"] != "/d1-2" || body["revision"] != float64(1) {
		t.Fatalf("save as new: %d %v", code, body)
	}
	id, _ := body["id"].(string)
	if id == "" || id == "d1" {
		t.Fatalf("id %q", id)
	}
	if layout, _ := body["layout"].(map[string]any); len(wireDashboards(layout)) != 2 {
		t.Fatalf("layout: %v", body["layout"])
	}
	index, _ := store.Index(t.Context(), db)
	if len(index) != 2 || index[0].ID != "d1" || index[1].ID != id {
		t.Fatalf("not last: %+v", index)
	}
	made, err := store.Assemble(t.Context(), db, id)
	if err != nil {
		t.Fatal(err)
	}
	if made.Dashboard.Tabs[0].Name != "My tab" || countItems(made.Dashboard) != countItems(before.Dashboard) {
		t.Fatalf("the new dashboard isn't the draft: %+v", made.Dashboard.Tabs[0])
	}
	old := treeIDs(before.Dashboard)
	for k := range treeIDs(made.Dashboard) {
		if old[k] {
			t.Fatalf("id %q kept from the stored dashboard", k)
		}
	}
	after, _ := store.Assemble(t.Context(), db, "d1")
	if after.Dashboard.Revision != before.Dashboard.Revision || after.Dashboard.Tabs[0].Name != before.Dashboard.Tabs[0].Name {
		t.Fatal("the stored dashboard was changed")
	}
	if rows := backupRows(backupsListed(t, h, session)); len(rows) != 1 || rows[0]["reason"] != "before-save" {
		t.Fatalf("backups: %v", rows)
	}
	// Again: the next free pair.
	if code, body := send(t, h, http.MethodPost, "/api/dashboards", saveAsNewBody(d), session, csrf); code != http.StatusOK ||
		body["name"] != "Home (3)" || body["path"] != "/d1-3" {
		t.Fatalf("again: %d %v", code, body)
	}
}

// Deleted somewhere else: its name and address are free again, so the draft keeps them.
func TestTablesSaveAsNewDeletedElsewhere(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	d := wireOf(t, h, session, "d1")
	// Its tiles with no address (the old data's) stay so: there is nothing to check.
	if code, body := send(t, h, http.MethodDelete, "/api/dashboards/d1?revision="+strconv.Itoa(int(d["revision"].(float64))), nil, session, csrf); code != http.StatusOK {
		t.Fatalf("delete: %d %v", code, body)
	}
	code, body := send(t, h, http.MethodPost, "/api/dashboards", saveAsNewBody(d), session, csrf)
	if code != http.StatusOK || body["name"] != "Home" || body["path"] != "/d1" || body["id"] == "d1" {
		t.Fatalf("save as new: %d %v", code, body)
	}
}

// A refused draft changes nothing and adds no dashboard: a picture this HOPS doesn't have, a setting HOPS doesn't
// know, another wire form, and a request that is both kinds of create.
func TestTablesSaveAsNewRefusals(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	fresh := func() map[string]any { return wireOf(t, h, session, "d1") }
	noPicture := fresh()
	itemByID(noPicture, "e1")["icon"] = "yours:999999"
	unknown := fresh()
	unknown["sparkle"] = true
	both := saveAsNewBody(fresh())
	longName := fresh()
	longName["name"] = strings.Repeat("é", MaxDashboardNameRunes+1)
	longTab := fresh()
	longTab["tabs"].([]any)[0].(map[string]any)["name"] = strings.Repeat("é", MaxDashboardNameRunes+1)
	both["name"], both["path"] = "Other", "/other"
	for _, c := range []struct {
		what   string
		body   any
		status int
		words  string
	}{
		{"a picture HOPS doesn't have", saveAsNewBody(noPicture), http.StatusBadRequest, `the tile "A" in the folder "Full" on the "Main" tab: its icon is no longer in Your icons`},
		{"a setting HOPS doesn't know", saveAsNewBody(unknown), http.StatusBadRequest, `this page sent a setting HOPS doesn't know ("sparkle")`},
		{"another wire form", map[string]any{"format": store.ReadFormat + 1, "dashboard": fresh()}, http.StatusConflict, "page_out_of_date"},
		{"both kinds of create", both, http.StatusBadRequest, "not both"},
		// Phase 3.9 b13c: Save as new bounds the names as the editor's save does.
		{"a dashboard name over the limit", saveAsNewBody(longName), http.StatusBadRequest,
			`Dashboard "` + strings.Repeat("é", 57) + "…" + `": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 characters or fewer (in edit mode on that dashboard, click Dashboard in the bar at the bottom), then try again.`},
		{"a tab name over the limit", saveAsNewBody(longTab), http.StatusBadRequest,
			`Dashboard "Home", tab "` + strings.Repeat("é", 57) + "…" + `": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 characters or fewer (in edit mode on that dashboard, click the pencil next to the tab's name), then try again.`},
	} {
		code, body := send(t, h, http.MethodPost, "/api/dashboards", c.body, session, csrf)
		msg, _ := body["error"].(string)
		if code != c.status || !strings.Contains(msg, c.words) {
			t.Errorf("%s: %d %v", c.what, code, body)
		}
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused draft changed the dashboards")
	}
	if rows := backupRows(backupsListed(t, h, session)); len(rows) != 0 {
		t.Fatalf("a refusal made a backup: %v", rows)
	}
}

// Phase 3.9 b13d (controller): Save as a new dashboard keeps the name the reader gave when it fits, shortening the
// original's part only as Duplicate does (nameFitting), so the number HOPS adds never pushes it past the limit.
// Save as a new dashboard from a dashboard named with the most characters HOPS allows: the draft's name clashes with
// its original's, so the new one is numbered, and the original's part loses letters from its end so the numbered name
// fits (Duplicate's rule): saved, not refused.
func TestSaveAsNewFromANameOfTheMostAllowed(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	full := strings.Repeat("é", MaxDashboardNameRunes-3) + "end" // exactly 200 characters
	d := wireOf(t, h, session, "d1")
	d["name"] = full
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf); code != http.StatusOK {
		t.Fatalf("rename to 200 characters: %d %v", code, body)
	}
	draft := wireOf(t, h, session, "d1")
	code, body := send(t, h, http.MethodPost, "/api/dashboards", saveAsNewBody(draft), session, csrf)
	want := strings.Repeat("é", MaxDashboardNameRunes-4) + " (2)"
	if code != http.StatusOK || body["name"] != want || body["path"] != "/d1-2" {
		t.Fatalf("save as new: %d %v\nwant the name %q", code, body, want)
	}
	if n := utf8.RuneCountInString(fmt.Sprint(body["name"])); n != MaxDashboardNameRunes {
		t.Fatalf("%d characters", n)
	}
	// Again: the next free one, still within the limit.
	code, body = send(t, h, http.MethodPost, "/api/dashboards", saveAsNewBody(draft), session, csrf)
	if want := strings.Repeat("é", MaxDashboardNameRunes-4) + " (3)"; code != http.StatusOK || body["name"] != want || body["path"] != "/d1-3" {
		t.Fatalf("again: %d %v", code, body)
	}
	// A name of 196 characters fits with its number whole: kept as given ("(4)": the addresses /d1-2 and /d1-3 are
	// the copies').
	d = wireOf(t, h, session, "d1")
	short := strings.Repeat("a", MaxDashboardNameRunes-4)
	d["name"] = short
	if code, body := send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf); code != http.StatusOK {
		t.Fatalf("rename to 196 characters: %d %v", code, body)
	}
	code, body = send(t, h, http.MethodPost, "/api/dashboards", saveAsNewBody(wireOf(t, h, session, "d1")), session, csrf)
	if code != http.StatusOK || body["name"] != short+" (4)" || body["path"] != "/d1-4" {
		t.Fatalf("196 characters: %d %v", code, body)
	}
}
