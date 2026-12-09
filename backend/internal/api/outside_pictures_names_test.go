package api

import (
	"context"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Owner, 2026-12-09, on a copied icon named "icon_auto" for the tile "Riverside Rovers": "is icon_auto the best
// name we could come up with? was there a filename, if not tilename". The one-time copy of a website picture (Task
// 195's pass) names the copy after the tile, folder, tab or dashboard that uses it, the first in screen order when
// several do; only when that place has no name is the copy named after its address. (The icon dialog's own From
// address keeps its naming.)
func TestOutsidePass_NamesTheCopyAfterWhereItIsUsed(t *testing.T) {
	site := newPicSite(t)
	dir := t.TempDir()
	r, _, db := setupTestRouterInDir(t, dir)
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": []any{legacyDashWithID("a", "First"), legacyDashWithID("b", "Second")}})
	if err != nil {
		t.Fatal(err)
	}
	dashes := doc["dashboards"].([]any)
	first, second := dashes[0].(configdoc.Obj), dashes[1].(configdoc.Obj)
	// The moon: the tile "Riverside Rovers" on the first dashboard, and the second dashboard's own icon (listed
	// before the tile by the usage walk, but after it on the screens).
	tile := firstTileOf(doc)
	tile["name"], tile["iconUrl"] = "Riverside Rovers", site.url("/moon.png")
	second["iconUrl"] = site.url("/moon.png")
	// The sky as a background: the folder "Group" on the first dashboard, and the second dashboard's background.
	firstFolderOf(doc)["background"] = configdoc.Obj{"type": "image", "value": site.url("/sky.png")}
	second["background"] = configdoc.Obj{"type": "image", "value": site.url("/sky.png")}
	// The sky as an icon: only a tab with no name uses it, so the copy is named after its address.
	tab := second["tabs"].([]any)[0].(configdoc.Obj)
	tab["name"], tab["iconUrl"] = "", site.url("/sky.png")
	_ = first

	f := newOutsideFound()
	findOutsideInDoc(doc, f)
	r.copyOutside(context.Background(), f, copyMode{fetch: true, bgBudget: 10 * time.Second, iconBudget: 10 * time.Second})

	icons := map[string]bool{}
	rows, err := db.Query("SELECT name FROM icons WHERE image_url LIKE '/icons/addr-%' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		icons[n] = true
	}
	rows.Close()
	if len(icons) != 2 || !icons["Riverside Rovers"] || !icons["sky"] {
		t.Errorf("copied icons named %v, want \"Riverside Rovers\" (its tile) and \"sky\" (a tab with no name)", icons)
	}
	r.bgMu.Lock()
	bg, err := r.loadBackgroundData()
	r.bgMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, im := range bg.Images {
		names = append(names, im.Name)
	}
	if len(names) != 1 || names[0] != "Group" {
		t.Errorf("copied backgrounds named %v, want [Group] (the first folder using it)", names)
	}
}
