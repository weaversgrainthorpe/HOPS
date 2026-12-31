package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A name with an accent and its own quote marks reads as it was typed in the messages people meet most, never as code
// (`Café \"Süd\"`; Task 9.43, A21-16).
func TestANameReadsAsItWasTyped(t *testing.T) {
	const cafe = `Café "Süd"`
	did := newImportSummary()
	did.add(cafe, "")
	did.keep("Home", cafe+" (2)", "")
	leftOut := []addressLeftOut{{dashboard: cafe, tile: cafe, why: "its address isn't one HOPS can open"}}
	at := store.ImportPlaced{ImportTaken: store.ImportTaken{NameTaken: true, NameTakenBy: cafe}, Name: cafe + " (2)", Path: "/cafe-2"}
	dash := func(name, size, color string) configdoc.Obj {
		return configdoc.Obj{"id": "d1", "name": cafe, "path": "/cafe", "newItemSize": size,
			"tabs": []any{configdoc.Obj{"id": "t1", "name": name, "color": color, "items": []any{}}}}
	}
	undo := func(ae *apiError) string {
		if ae == nil {
			return "not refused"
		}
		return fmt.Sprint(ae.body["error"])
	}
	for _, c := range []struct{ what, got, want string }{
		{"an import's summary", did.line(), `Added 1 dashboard, "Café "Süd""; kept both, the new one is "Café "Süd" (2)"`},
		{"a place an import names", placeLabel("tile", cafe, cafe, 2), `tile "Café "Süd"" (on "Café "Süd"")`},
		{"a tile left out of an import", strings.Join(addressLines(leftOut, nil, 2), "\n"),
			`"Café "Süd"" (on "Café "Süd""): its address isn't one HOPS can open`},
		{"why an import gives another name", addsAsWords(cafe, "/cafe", at),
			`You already have a dashboard called "Café "Süd"", so it will be "Café "Süd" (2)" at /cafe-2.`},
		{"an undo of a move of tiles", undo(undoOnlyItemsDiffer(dash(cafe, "small", "red"), dash(cafe, "small", "blue"))),
			`it would change the colours of the tab "Café "Süd"" of the dashboard "Café "Süd"", which a move never changes.`},
		{"a tab with no name", undo(undoOnlyItemsDiffer(dash("", "small", "red"), dash("", "small", "blue"))),
			`it would change the colours of the tab "Untitled" of the dashboard "Café "Süd"", which a move never changes.`},
	} {
		if !strings.Contains(c.got, c.want) {
			t.Errorf("%s:\n%s\nwant in it\n%s", c.what, c.got, c.want)
		}
	}
	if got := quoted([]string{cafe}); !slices.Equal(got, []string{`"Café "Süd""`}) {
		t.Errorf("quoted: %s", got)
	}
}

// The same through the page's own request: moving every tab off a dashboard names it as it was typed.
func TestMovingEveryTabNamesTheDashboardAsItWasTyped(t *testing.T) {
	r, h, db := tablesInstall(t, "v2_basic.v31.json")
	seedTransfer(t, r)
	if _, err := db.Exec(`UPDATE dashboards SET name = ? WHERE id = 'home'`, `Café "Süd"`); err != nil {
		t.Fatal(err)
	}
	var tabs []string
	for _, tab := range assembled(t, r, "home").Tabs {
		tabs = append(tabs, tab.ID)
	}
	session, csrf := loginTestUserWithCSRF(t, h)
	code, body := send(t, h, "POST", "/api/dashboards/transfer", map[string]any{"format": store.ReadFormat, "mode": "move",
		"sourceId": "home", "sourceRevision": 1, "tabIds": tabs, "targetId": "lab", "targetRevision": 1}, session, csrf)
	if want := `Can't move every tab off the dashboard "Café "Süd"": a dashboard needs at least one tab. Nothing was moved.`; code != 400 || body["error"] != want {
		t.Errorf("%d %v, want %s", code, body["error"], want)
	}
}
