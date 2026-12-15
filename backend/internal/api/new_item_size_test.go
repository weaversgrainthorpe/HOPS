package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// New item size (2026-11-08): a dashboard field, one of the known sizes; saves and survives export/import; anything
// else is refused by name. On the tables (phase 3.9 b12u): the export imported as a second dashboard (Keep both), and
// both keep the size.
func TestDashboard_NewItemSizeSavesAndRoundTrips(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	session, csrf := loginTestUserWithCSRF(t, router)
	d := wireOf(t, router, session, "d1")
	d["newItemSize"] = "large"
	code, resp := send(t, router, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf)
	if code != 200 {
		t.Fatalf("save: %d %v", code, resp)
	}
	if got := wireOf(t, router, session, "d1")["newItemSize"]; got != "large" {
		t.Fatalf("stored newItemSize = %v", got)
	}
	code, resp = chooseTables(t, c, c.export("?scope=dashboards"), "keep")
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	got := exportedDashboards(t, c)
	if len(got) != 2 {
		t.Fatalf("want the dashboard and its imported copy, got %d", len(got))
	}
	for _, x := range got {
		if x["newItemSize"] != "large" {
			t.Errorf("a dashboard lost newItemSize: %v", x)
		}
	}
}

// A size for new tiles HOPS doesn't know is refused by name, in the save's words saying what to do, with the
// dashboard and the field in the log (review 3.6c list r17, R17-2); one that isn't text at all is a page HOPS can't
// read, refused saying to reload. Nothing changes. On the tables an empty one is no size of its own, as absent is
// (the wire form leaves an unset one out): it saves, and the read leaves it out.
func TestDashboard_NewItemSizeRefusedWhenNotAKnownSize(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	before := tablesDump(t, db)
	for _, tc := range []struct {
		bad              any
		words, logs, msg string
	}{
		{"huge", `Couldn't save the dashboard, nothing was changed: the dashboard "First": its size for new tiles isn't one HOPS knows; choose another.`,
			"new_item_size", "a dashboard change was refused"},
		{3, "Not saved: HOPS couldn't read what this page sent; reload the page and try again.", "newItemSize",
			"dashboard save: unreadable dashboard"},
		{true, "Not saved: HOPS couldn't read what this page sent; reload the page and try again.", "newItemSize",
			"dashboard save: unreadable dashboard"},
	} {
		d := v3Body(t, c, "d1")
		d["newItemSize"] = tc.bad
		logs := problemLog(t)
		code, resp := v3Put(c, "d1", d, d["revision"])
		if code != 400 || resp["error"] != tc.words {
			t.Fatalf("%v: want 400 %q, got %d %v", tc.bad, tc.words, code, resp)
		}
		noDeveloperWords(t, fmt.Sprint(tc.bad), fmt.Sprint(resp["error"]))
		if !strings.Contains(logs.String(), tc.logs) {
			t.Errorf("%v: the log must name the field: %s", tc.bad, logs)
		}
		loggedLine(t, fmt.Sprint(tc.bad), logs, tc.msg, "dashboard=d1")
		assertNothingChanged(t, db, before, fmt.Sprintf("a new item size of %v", tc.bad))
	}
	d := v3Body(t, c, "d1")
	d["newItemSize"] = ""
	if code, resp := v3Put(c, "d1", d, d["revision"]); code != 200 {
		t.Fatalf("an empty size: %d %v", code, resp)
	}
	if got, has := v3Body(t, c, "d1")["newItemSize"]; has {
		t.Fatalf("an empty size was kept as %q", got)
	}
}
