package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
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
	setStored(t, r, `UPDATE dashboards SET name = '`+long+`' WHERE id = 'lab'`)
	session, csrf := loginTestUserWithCSRF(t, h)
	homeBefore, labBefore := wireOf(t, h, session, "home"), wireOf(t, h, session, "lab")
	if code, body := send(t, h, http.MethodPost, "/api/dashboards/transfer", wireMoveBody("move", []string{"b"}, ""), session, csrf); code != http.StatusOK {
		t.Fatalf("move: %d %v", code, body)
	}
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
