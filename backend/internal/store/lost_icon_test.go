package store

import (
	"encoding/json"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 6.1, R5-2: after an upgrade, a folder or tab that lost its icon keeps none (nothing chosen, which the page draws
// as no icon), and a tile keeps none too, which the page draws as HOPS's plain icon: each place's line says its own.
func TestAnUpgradeSaysWhatAPlaceThatLostItsIconShows(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "")
	doc := rawFixture(t, "configdoc/testdata/v2_basic.v31.json")
	tab := doc["dashboards"].([]any)[0].(configdoc.Obj)["tabs"].([]any)[0].(configdoc.Obj)
	folder := tab["root"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj)
	tile := folder["content"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj)
	if tab["name"] != "Main" || folder["name"] != "Full" || tile["name"] != "A" {
		t.Fatalf("the fixture: tab %v, folder %v, tile %v", tab["name"], folder["name"], tile["name"])
	}
	tab["icon"], folder["icon"], tile["icon"] = "logos:docker", "mdi:not-an-icon-r52", "mdi:not-an-icon-r52"
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, in.db, `INSERT INTO config (id, data) VALUES (1, ?)`, string(raw))
	in.mustUpgrade()
	wantRows(t, in.db, `SELECT name || ' ' || coalesce(icon_choice, '(nothing chosen)') FROM items WHERE name IN ('Full', 'A')
		UNION ALL SELECT 'tab ' || name || ' ' || coalesce(icon_choice, '(nothing chosen)') FROM tabs WHERE name = 'Main' ORDER BY 1`,
		"A (nothing chosen)", "Full (nothing chosen)", "tab Main (nothing chosen)")
	for _, want := range []string{
		`the tab used an icon that HOPS 3.1.0 fetched from the internet, which HOPS never does now, so the tab now has no icon. To choose another:`,
		`the folder "Full" has an icon HOPS 3.2.0 doesn't have, so it couldn't be shown and the folder now has no icon. To choose another:`,
		`the tile "A" in the folder "Full" has an icon HOPS 3.2.0 doesn't have, so it couldn't be shown and HOPS now shows its plain icon. To choose another:`,
	} {
		if !listed(t, in.db, want) {
			t.Errorf("not listed: %s\nthe list: %q", want, listing(t, in.db))
		}
	}
	checkUpgraded(t, in)
}

// The lines of a picture that is gone (the upgrade's and a restore's): what the place itself now shows, and several
// named alike said together.
func TestLinesOfALostIconSayWhatThePlaceShows(t *testing.T) {
	folder := Place{Kind: KindFolder, Name: "Tools", Dashboard: "Home", Tab: "Apps"}
	tab := Place{Kind: PlaceTab, Dashboard: "Home", Tab: "Apps"}
	const to = "To choose another: open the dashboard, click the pencil in the top bar, then "
	wantLine(t, Change{Kind: ChangePictureMissing, Place: folder, Field: "iconUrl", ShowsNow: reasonGenericIcon},
		`Dashboard "Home", tab "Apps": the folder "Tools" used a picture as its icon that HOPS couldn't find among its files, `+
			`so it was removed and the folder now has no icon. `+to+`the folder's pencil, and pick an icon.`)
	wantLine(t, Change{Kind: ChangeOutsideRemoved, Place: tab, Field: "iconUrl", Reason: removalUnreached, ShowsNow: reasonGenericIcon},
		`Dashboard "Home", tab "Apps": the tab used a picture from a website as its icon, and HOPS couldn't copy it (HOPS `+
			`couldn't reach the website), so it was removed and the tab now has no icon. Its old address is on Settings › Database › `+
			`Removed pictures. `+to+`the pencil next to the tab's name, and pick an icon.`)
	c := Change{Kind: ChangePictureMissing, Place: folder, Field: "iconUrl", ShowsNow: reasonGenericIcon}
	if got, want := manyThingsWords(c, WordsFor(c), 2, true), `Dashboard "Home", tab "Apps": each of the 2 folders named "Tools" `+
		`used a picture as its icon that HOPS couldn't find among its files, so it was removed and each now has no icon. To choose `+
		`others: open the dashboard, click the pencil in the top bar, then each folder's pencil, and pick an icon`; got != want {
		t.Errorf("several:\n got %q\nwant %q", got, want)
	}
	wantLine(t, Change{Kind: ChangePictureUseLost, Field: IconCategories, Old: "Media"},
		`Icons: your icon category "Media" used a picture HOPS couldn't keep, so it now has no icon. To choose another: `+
			manageCategories(IconCategories)+`, then click Edit… on its row.`)
}
