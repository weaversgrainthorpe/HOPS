package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Phase 3.9 b13d (controller): a name longer than HOPS allows is refused on every path in one set of words (tenet 12),
// naming the dashboard or tab, the limit and what to do (Ruling R29).

// A new dashboard (Settings › Dashboards › New dashboard): the name typed in the dialog is named, and nothing is made.
func TestNewDashboardNameTooLongSaysWhatToDo(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	long := strings.Repeat("Garage ", 30) // 210 characters; kept without its last space
	code, body := send(t, h, http.MethodPost, "/api/dashboards", map[string]any{"name": long, "path": "/garage"}, session, csrf)
	want := `Dashboard "` + long[:57] + `…": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 ` +
		`characters or fewer, then try again.`
	if code != http.StatusBadRequest || fmt.Sprint(body["error"]) != want {
		t.Fatalf("%d %v\nwant %q", code, body, want)
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused new dashboard changed something")
	}
}

// Undo of a move to a dashboard whose stored name is longer than HOPS allows (one an upgrade kept whole): refused,
// naming that dashboard and where its name is changed; nothing is written.
func TestUndoMoveToADashboardWithANameTooLong(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	long := strings.Repeat("Lab ", 60) + "end" // 243 characters
	session, csrf := loginTestUserWithCSRF(t, h)
	homeBefore, labBefore := wireOf(t, h, session, "home"), wireOf(t, h, session, "lab")
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("move", []string{"b"}, ""), session, csrf); code != http.StatusOK {
		t.Fatalf("move: %d %v", code, body)
	}
	// The name is made too long after the move (the move itself is refused once it is: see below), and stays so for
	// the undo's copy of the dashboard as it was.
	setStored(t, r, `UPDATE dashboards SET name = '`+long+`' WHERE id = 'lab'`)
	labBefore["name"] = long
	moved := tablesDump(t, db)
	code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer/undo", wireUndoBody(homeBefore, labBefore, 2, 2, ""), session, csrf)
	want := `Dashboard "` + long[:57] + `…": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 ` +
		`characters or fewer (in edit mode on that dashboard, click Dashboard in the bar at the bottom), then try again.`
	if code != http.StatusBadRequest || fmt.Sprint(body["error"]) != want {
		t.Fatalf("%d %v\nwant %q", code, body, want)
	}
	if tablesDump(t, db) != moved {
		t.Fatal("a refused undo changed something")
	}
}

// Move or copy to… into, or out of, a dashboard whose stored name (or a tab's) is longer than HOPS allows: refused in
// the same words as its Undo and the editor's Save, naming that dashboard and where its name is changed; nothing is
// written (b13e: one rule for the move and its Undo).
func TestTransferWithANameTooLong(t *testing.T) {
	longDash := strings.Repeat("Lab ", 60) + "end" // 243 characters
	longTab := strings.Repeat("Tab ", 60) + "end"
	where := `: its name is longer than 200 characters, the most HOPS allows; shorten it to 200 characters or fewer ` +
		`(in edit mode on that dashboard, click `
	for _, tc := range []struct {
		name, mode, stmt, dashboardID, want string
	}{
		{"move into", "move", `UPDATE dashboards SET name = '` + longDash + `' WHERE id = 'lab'`, "lab",
			`Dashboard "` + longDash[:57] + `…"` + where + `Dashboard in the bar at the bottom), then try again.`},
		{"copy into", "copy", `UPDATE dashboards SET name = '` + longDash + `' WHERE id = 'lab'`, "lab",
			`Dashboard "` + longDash[:57] + `…"` + where + `Dashboard in the bar at the bottom), then try again.`},
		{"copy out of, a tab", "copy", `UPDATE tabs SET name = '` + longTab + `' WHERE id = 'home-b'`, "home",
			`Dashboard "Home", tab "` + longTab[:57] + `…"` + where + `the pencil next to the tab's name), then try again.`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, h, db := tablesInstall(t, "v2_basic.v31.json")
			seedTransfer(t, r)
			setStored(t, r, tc.stmt)
			session, csrf := loginTestUserWithCSRF(t, h)
			before := tablesDump(t, db)
			code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody(tc.mode, []string{"b"}, ""), session, csrf)
			if code != http.StatusBadRequest || fmt.Sprint(body["error"]) != tc.want || body["dashboardId"] != tc.dashboardID {
				t.Fatalf("%d %v\nwant %q (dashboardId %q)", code, body, tc.want, tc.dashboardID)
			}
			if tablesDump(t, db) != before {
				t.Fatal("a refused " + tc.mode + " changed something")
			}
		})
	}
}

// Phase 3.9 b13f (6): the Edit dashboard dialog (Settings › Dashboards › Edit) saving a dashboard whose stored name is
// longer than HOPS allows: refused, pointing at the dialog's own Dashboard name field, which is in front of the reader;
// never at edit mode. A tab's name the dialog doesn't show still says where it is changed. Nothing is written.
func TestEditDashboardDialogNameTooLongPointsAtItsField(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	long := strings.Repeat("Lab ", 60) + "end" // 243 characters
	setStored(t, r, `UPDATE dashboards SET name = '`+long+`' WHERE id = 'd1'`)
	session, csrf := loginTestUserWithCSRF(t, h)
	before := tablesDump(t, db)
	d := wireOf(t, h, session, "d1")
	body := saveBody(d, d["revision"])
	body["from"] = "edit-dashboard-dialog"
	code, got := send(t, h, http.MethodPut, "/api/dashboards/d1", body, session, csrf)
	want := `Dashboard "` + long[:57] + `…": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 ` +
		`characters or fewer (in Dashboard name, under Name in this dialog), then try again.`
	if code != http.StatusBadRequest || fmt.Sprint(got["error"]) != want {
		t.Fatalf("%d %v\nwant %q", code, got, want)
	}
	// The editor's Save of the same dashboard (no "from"): where its name is changed in edit mode.
	code, got = send(t, h, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf)
	want = `Dashboard "` + long[:57] + `…": its name is longer than 200 characters, the most HOPS allows; shorten it to 200 ` +
		`characters or fewer (in edit mode on that dashboard, click Dashboard in the bar at the bottom), then try again.`
	if code != http.StatusBadRequest || fmt.Sprint(got["error"]) != want {
		t.Fatalf("the editor's save: %d %v\nwant %q", code, got, want)
	}
	if tablesDump(t, db) != before {
		t.Fatal("a refused save changed something")
	}
}

// Task 7.27: a tab copied to a dashboard that already has a tab by its name is renamed "… (Copy)". When that would make
// the name too long, its own part is shortened, as Duplicate's is for a dashboard, so the copy is never refused for the
// ending HOPS adds.
func TestCopiedTabWithALongNameFits(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	session, csrf := loginTestUserWithCSRF(t, h)
	long := strings.Repeat("n", MaxDashboardNameRunes)
	setStored(t, r, `UPDATE tabs SET name = '`+long+`' WHERE id IN ('home-a', 'lab-main')`)
	code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", map[string]any{"format": store.ReadFormat, "mode": "copy",
		"sourceId": "home", "sourceRevision": 1, "tabIds": []string{"home-a"}, "targetId": "lab", "targetRevision": 1}, session, csrf)
	if code != http.StatusOK {
		t.Fatalf("copy a tab: %d %v", code, body)
	}
	lab := assembled(t, r, "lab")
	if got, want := lab.Tabs[len(lab.Tabs)-1].Name, long[:MaxDashboardNameRunes-len(" (Copy)")]+" (Copy)"; got != want {
		t.Fatalf("the copy is called %q, want %q", got, want)
	}
}
