package api

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review 3.6c list r14 (R14-4, R14-5, R14-6).

// R14-4 (R29 4, R27): the preview counts only a picture something imported shows, as the import's Check these does; one
// held only where it doesn't show (a tile with No icon on) is left out of the preview, whether the file lists it as
// missing or doesn't carry it at all.
// On the tables since phase 3.9 b12b3 (the preview had lost the line for a picture the file lacks).
func TestPreviewLeavesOutAPictureOnlyHeldWhereItDoesntShow(t *testing.T) {
	for _, c := range []struct {
		name   string
		noIcon bool
		listed bool
		want   []string
	}{
		{"listed as missing, No icon on", true, true, nil},
		{"listed as missing, No icon off", false, true, []string{`1 picture the dashboards use isn't in the file: "held-r15.png". If you bring in a dashboard that uses it, the import lists where it is used and what to do.`}},
		{"in neither list, No icon on", true, false, nil},
		{"in neither list, No icon off", false, false, []string{`1 picture the dashboards use isn't in the file: "held-r15.png". If you bring in a dashboard that uses it, the import lists where it is used and what to do.`}},
	} {
		got := tablesPreviewOf(t, tablesV3FileOf(t, func(cfg, tile map[string]interface{}) {
			tile["iconUrl"] = "/icons/held-r15.png"
			tile["noIcon"] = c.noIcon
			if c.listed {
				cfg["missingAssets"] = []interface{}{map[string]interface{}{"path": "/icons/held-r15.png", "reason": "x"}}
			}
		}))
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// R14-5 (R29 4): when HOPS doesn't know the dashboard's name (no stored copy: TestEditLeaseRefusalNeverNamesADashboardByItsID;
// or the names can't be read, here), the refusal says "this dashboard" / "a dashboard" and sends no name, so the
// browser's own name for it is used; never "Untitled", never its id. A stored dashboard with a blank name is "Untitled".
func TestEditLeaseRefusalWhenTheNameIsntKnown(t *testing.T) {
	now := time.Now()
	clock := leaseClock(now)
	r := &Router{leases: newEditLeases()}
	r.leases.m["dash-inner-9"] = &editLease{token: strings.Repeat("a", 32), since: now, lastSeen: now, lastActive: now, holder: "Chrome on Windows", session: "s1"}
	r.leases.revoked["tok"] = revokedLease{at: now, by: "Firefox on Linux", dashboardID: "dash-inner-8"}
	for _, c := range []struct {
		name, want, wantName string
		e                    *apiError
	}{
		{"being edited, a blank name", `"Untitled" is being edited in another browser (Chrome on Windows, since ` + clock + "). Save or discard there first.", "Untitled",
			r.editLeaseRefusal("dash-inner-9", configdoc.Obj{"id": "dash-inner-9", "name": "  "}, leaseWriter{token: "b", session: "s2"})},
		{"taken over, named", `Editing "Home" was taken over in another browser (Firefox on Linux, at ` + clock + "). Your changes here were not saved there.", "Home",
			r.editLeaseRefusal("dash-inner-8", configdoc.Obj{"id": "dash-inner-8", "name": "Home"}, leaseWriter{token: "tok", session: "s2"})},
	} {
		if c.e == nil {
			t.Fatalf("%s: not refused", c.name)
		}
		t.Logf("EDIT refusal (%s): %v", c.name, c.e.body["error"])
		if c.e.body["error"] != c.want || c.e.body["detail"] != c.want || c.e.body["dashboardName"] != c.wantName {
			t.Errorf("%s:\n got %q / %q\nwant %q / %q", c.name, c.e.body["error"], c.e.body["dashboardName"], c.want, c.wantName)
		}
	}

	// A restore while a lease is live, and the stored names can't be read (a closed database).
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	r.db = db
	for _, c := range []struct {
		name, want string
		more       bool
	}{
		{"one", "Nothing was restored: a dashboard is being edited in another browser (Chrome on Windows, since " + clock + "). Save or discard there first.", false},
		{"two", "Nothing was restored: a dashboard is being edited in another browser (Chrome on Windows, since " + clock + "), and so is 1 other dashboard. Save or discard there first.", true},
	} {
		if c.more {
			later := now.Add(time.Second)
			r.leases.m["dash-inner-7"] = &editLease{token: strings.Repeat("c", 32), since: later, lastSeen: later, lastActive: later, holder: "Safari on macOS", session: "s3"}
		}
		e := r.anyEditLeaseRefusal("Nothing was restored: ", leaseWriter{token: "b", session: "s2"})
		if e == nil {
			t.Fatalf("%s: not refused", c.name)
		}
		t.Logf("EDIT refusal (a restore, the names can't be read, %s): %v", c.name, e.body["error"])
		shown := fmt.Sprint(e.body["error"], e.body["dashboardName"])
		if e.body["error"] != c.want || e.body["dashboardName"] != "" || strings.Contains(shown, "dash-inner") {
			t.Errorf("%s:\n got %q / %q\nwant %q", c.name, e.body["error"], e.body["dashboardName"], c.want)
		}
	}
}

// R14-6 (tenet 12): the api's names for a blank name come from the one source, configdoc.Untitled.
func TestAPINamesABlankNameUntitled(t *testing.T) {
	d := configdoc.Obj{"tabs": []any{configdoc.Obj{"id": "t1", "name": "   "}}}
	if got := tabNameOf(d, "t1"); got != "Untitled" {
		t.Errorf("tabNameOf: %q", got)
	}
	if got := itemLabel(&store.Item{Name: " "}); got != "Untitled" {
		t.Errorf("itemLabel: %q", got)
	}
	if got := quotedName("\t"); got != `"Untitled"` {
		t.Errorf("quotedName: %q", got)
	}
	if got := dashboardLabel(configdoc.Obj{"name": " "}); got != "Untitled" {
		t.Errorf("dashboardLabel: %q", got)
	}
}
