package store

import (
	"strings"
	"testing"
)

// Owner, 2026-12-09 ("ok"): HOPS 3.2 no longer ships the app icon "chrome-devtools" (an empty picture that drew
// nothing). A tile of released data that used it is made plain by the existing missing-icon handling, and its report
// line says so, like any other built-in icon this HOPS doesn't have: nothing new.
func TestATileWithTheRemovedChromeDevtoolsIconIsMadePlainAndSaid(t *testing.T) {
	if _, ok, err := BuiltInIcon(appPrefix + "chrome-devtools"); err != nil || ok {
		t.Fatalf("app icon chrome-devtools: built in %v (%v)", ok, err)
	}
	items := link("c", "0", `"iconUrl": "/api/icons/dashboard/chrome-devtools.svg"`)
	got := mustConvert(t, doc3(t, items, ""), nil)
	var c Change
	for _, ch := range got.conv.Changes {
		if ch.ID == "c" && ch.Field == "iconUrl" && ch.Kind == ChangeBuiltInMissing {
			c = ch
		}
	}
	const want = `Dashboard "Home", tab "Main": the tile "C" has an icon HOPS 3.2.0 doesn't have, so it couldn't be shown and ` +
		`HOPS now shows its plain icon. To choose another: open the dashboard, click the pencil in the top bar, then the ` +
		`tile's pencil, and pick an icon`
	if c.Words() != want {
		t.Fatalf("the tile's line: %q\nwant %q", c.Words(), want)
	}
	if !strings.Contains(c.Detail(), "app:chrome-devtools") {
		t.Fatalf("Details %q don't name the icon", c.Detail())
	}
	for _, d := range got.conv.Dashboards {
		d.Walk(func(_ *Tab, _ []*Item, it *Item) {
			if it.ID == "c" && it.Icon != "" {
				t.Fatalf("the tile still points at %q", it.Icon)
			}
		})
	}
}
