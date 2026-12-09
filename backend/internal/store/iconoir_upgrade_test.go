package store

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task R3.6c-IC (owner, 2026-12-09: "why did we drop iconoir?" … "i suggest we include it"): Iconoir is built into
// HOPS, so a 3.1 folder's iconoir:internet (which 3.1 fetched from the internet) is kept and shows, with no "plain
// icon" line. An icon from a set HOPS doesn't include is still made plain, and its line says the true reason: HOPS 3.1
// fetched it from the internet, which HOPS never does now.
func TestUpgradeFrom31KeepsIconoirIcons(t *testing.T) {
	shortBudget(t)
	in := oldInstall(t, "v3.1.0", "")
	doc := rawFixture(t, "configdoc/testdata/v2_basic.v31.json")
	folder := doc["dashboards"].([]any)[0].(configdoc.Obj)["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj)
	if folder["name"] != "Full" {
		t.Fatalf("the fixture's first folder is %v", folder["name"])
	}
	folder["icon"] = "iconoir:internet"
	tile := folder["content"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj)
	if tile["name"] != "A" {
		t.Fatalf("the fixture's first tile is %v", tile["name"])
	}
	tile["icon"] = "logos:docker"
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, in.db, `INSERT INTO config (id, data) VALUES (1, ?)`, string(raw))
	in.mustUpgrade()
	wantRows(t, in.db, `SELECT it.name || ' ' || coalesce(ic.builtin_key, '(plain)') FROM items it
		LEFT JOIN icons ic ON ic.id = it.icon_id WHERE it.name IN ('Full', 'A') ORDER BY it.name`,
		"A (plain)", "Full iconoir:internet")
	for _, l := range listing(t, in.db) {
		if strings.Contains(l, `tab "Main": the folder "Full" `) && strings.Contains(l, "icon") {
			t.Errorf("the Iconoir icon is listed: %q", l)
		}
		if strings.Contains(l, "since 3.0") {
			t.Errorf("a line claims when a set stopped being included: %q", l)
		}
	}
	if !listed(t, in.db, `the tile "A" in the folder "Full" used an icon that HOPS 3.1 fetched from the internet, which HOPS never does now, so it shows its plain icon. To choose another:`) {
		t.Fatalf("the unknown set's line: %q", listing(t, in.db))
	}
	checkUpgraded(t, in)
}
